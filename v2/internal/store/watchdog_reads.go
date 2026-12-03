package store

import (
	"context"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

// BackupRowsSince returns the backup rows of target that started at or after since, every backup row of target
// that is RUNNING now (whenever it started), and every QUEUED backup row of target scheduled at or after since
// (an occurrence waiting behind another job; review finding B), ordered by id. Read-only; used by the watchdog's
// morning check, which decides in pure code which rows count as good or in progress. started_at and
// scheduled_for are IST RFC3339 text written with buildinfo.TS, so the text comparison is the time order.
func (d *DB) BackupRowsSince(ctx context.Context, target string, since time.Time) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ?
		  AND ((started_at IS NOT NULL AND started_at <> '' AND started_at >= ?)
		       OR status = ?
		       OR (status = ? AND scheduled_for >= ?))
		ORDER BY id`,
		target, buildinfo.TS(since), string(status.Running), string(status.Queued), buildinfo.TS(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}
