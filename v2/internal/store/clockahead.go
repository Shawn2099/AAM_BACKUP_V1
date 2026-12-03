package store

import (
	"context"
	"fmt"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

// Rows dated in the future by a clock that was ahead (ARCHITECTURE s11, TIME-5, R3). The scheduler marks them
// with detail.clock_ahead once it sees them later than now plus schedule.FutureTolerance; a marked row is kept
// for the record but never counts in HasRowsFor or NewestScheduledFor again, also once real time reaches its
// date. No migration: the marker lives in detail_json.

// notClockAhead is the SQL condition that leaves out rows marked clock_ahead.
const notClockAhead = `json_extract(detail_json, '$.clock_ahead') IS NULL`

// ClockAheadPatch is the detail_json patch that marks a row: when the scheduler saw it and the limit it was
// later than.
func ClockAheadPatch(seenAt, limit time.Time) string {
	return fmt.Sprintf(`{"clock_ahead":{"seen_at":%q,"limit":%q}}`, buildinfo.TS(seenAt), buildinfo.TS(limit))
}

// FutureDatedRows returns the rows of any job with scheduled_for later than limit that are not marked yet, in
// id order.
func (d *DB) FutureDatedRows(ctx context.Context, limit time.Time) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `SELECT `+runSelectCols+` FROM runs WHERE scheduled_for > ? AND `+notClockAhead+` ORDER BY id`,
		buildinfo.TS(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// EndClockAhead ends the QUEUED row id with status st and reason clock_ahead, and marks it with patch. A row
// that is no longer QUEUED (the runner took it meanwhile) is left alone: ok is false.
func (tx *Tx) EndClockAhead(ctx context.Context, id int64, st status.Status, patch string, endedAt time.Time) (ok bool, err error) {
	if !status.IsTerminal(st) || !status.ReasonAllowed(st, status.ReasonClockAhead) {
		return false, fmt.Errorf("%w: EndClockAhead status %q", ErrBadStatus, st)
	}
	var job string
	if err := tx.tx.QueryRowContext(ctx, `SELECT job FROM runs WHERE id = ?`, id).Scan(&job); err != nil {
		return false, err
	}
	if !status.Allowed(job, st) {
		return false, fmt.Errorf("%w: EndClockAhead job=%s status=%s", ErrBadStatus, job, st)
	}
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET status = ?, status_reason = ?, ended_at = ?, detail_json = json_patch(detail_json, ?)
		WHERE id = ? AND status = 'QUEUED'`,
		string(st), status.ReasonClockAhead, buildinfo.TS(endedAt), patch, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// MarkClockAhead marks the finished row id with patch; its status stays. QUEUED and RUNNING rows and rows
// already marked are left alone: ok is false.
func (tx *Tx) MarkClockAhead(ctx context.Context, id int64, patch string) (ok bool, err error) {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET detail_json = json_patch(detail_json, ?)
		WHERE id = ? AND status NOT IN ('QUEUED', 'RUNNING') AND `+notClockAhead, patch, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
