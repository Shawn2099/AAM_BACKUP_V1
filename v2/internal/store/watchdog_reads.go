package store

import (
	"context"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

// BackupRowsSince returns the backup rows of target that started at or after since, plus every backup row of
// target that is RUNNING now (whenever it started), ordered by id. Read-only; used by the watchdog's morning
// check, which decides in pure code which rows count as good (status.IsGood). started_at is IST RFC3339 text
// written with buildinfo.TS, so the text comparison is the time order.
func (d *DB) BackupRowsSince(ctx context.Context, target string, since time.Time) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ?
		  AND ((started_at IS NOT NULL AND started_at <> '' AND started_at >= ?) OR status = ?)
		ORDER BY id`,
		target, buildinfo.TS(since), string(status.Running))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}
