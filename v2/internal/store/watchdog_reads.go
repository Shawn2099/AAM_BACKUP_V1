package store

import (
	"context"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

// BackupRowsSince returns the backup rows of target that started at or after since, every backup row of target
// that is RUNNING now (whenever it started), and every QUEUED backup row of target scheduled at or after since
// (an occurrence waiting behind another job; review finding B), and every MISSED row scheduled at or after since
// (a budget miss has no started_at; P201 counts it as progress for its year), ordered by id. Read-only; used by the watchdog's
// morning check, which decides in pure code which rows count as good or in progress. started_at and
// scheduled_for are IST RFC3339 text written with buildinfo.TS, so the text comparison is the time order.
func (d *DB) BackupRowsSince(ctx context.Context, target string, since time.Time) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ?
		  AND ((started_at IS NOT NULL AND started_at <> '' AND started_at >= ?)
		       OR (status = ? AND scheduled_for >= ?)
		       OR status = ?
		       OR (status = ? AND scheduled_for >= ?))
		ORDER BY id`,
		target, buildinfo.TS(since), string(status.Missed), buildinfo.TS(since), string(status.Running), string(status.Queued), buildinfo.TS(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// BackupRowsNewestFirstWithMissed is BackupRowsNewestFirst plus the MISSED rows (a night that ran out of time
// leaves one with no start; P201 counts it as a night without a full one). QUEUED, RUNNING and RETIRED rows
// stay out. Newest id first; limit <= 0 returns every matching row.
func (d *DB) BackupRowsNewestFirstWithMissed(ctx context.Context, target, fy string, limit int) ([]Run, error) {
	query := `SELECT ` + runSelectCols + ` FROM runs
		WHERE job = 'backup' AND target = ? AND fy = ?
		  AND status NOT IN ('QUEUED', 'RUNNING', 'RETIRED')
		ORDER BY id DESC`
	args := []any{target, fy}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := d.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}
