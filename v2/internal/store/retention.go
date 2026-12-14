package store

import (
	"context"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

// PurgeRuns deletes terminal runs older than cutoff, keeping the newest good row per (target, fy),
// the newest scheduled row per (job, target), and any row referenced by an open incident.
func (tx *Tx) PurgeRuns(ctx context.Context, cutoff time.Time) (int, error) {
	good := status.GoodStatuses()
	ph := make([]string, len(good))
	args := make([]any, 0, len(good)+1)
	args = append(args, buildinfo.TS(cutoff))
	for i, s := range good {
		ph[i] = "?"
		args = append(args, string(s))
	}
	goodIn := strings.Join(ph, ",")

	query := `
		DELETE FROM runs
		WHERE status NOT IN ('QUEUED', 'RUNNING')
		  AND COALESCE(ended_at, scheduled_for) < ?
		  AND id NOT IN (
		    SELECT id FROM (
		      SELECT id, ROW_NUMBER() OVER (PARTITION BY target, fy ORDER BY started_at DESC, id DESC) AS rn
		      FROM runs
		      WHERE job = 'backup' AND status IN (` + goodIn + `)
		    ) WHERE rn = 1
		  )
		  AND id NOT IN (
		    SELECT id FROM (
		      SELECT id, ROW_NUMBER() OVER (PARTITION BY job, target ORDER BY scheduled_for DESC, id DESC) AS rn
		      FROM runs
		      WHERE "trigger" = 'scheduled'
		    ) WHERE rn = 1
		  )
		  AND id NOT IN (
		    SELECT last_run_id FROM incidents WHERE closed_at IS NULL AND last_run_id IS NOT NULL
		    UNION
		    SELECT followup_run_id FROM incidents WHERE closed_at IS NULL AND followup_run_id IS NOT NULL
		  )`

	res, err := tx.tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeRuns purges runs in its own transaction.
func (d *DB) PurgeRuns(ctx context.Context, cutoff time.Time) (int, error) {
	var n int
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		n, err = tx.PurgeRuns(ctx, cutoff)
		return err
	})
	return n, err
}

// PurgeNotifications deletes notifications created strictly before cutoff.
func (tx *Tx) PurgeNotifications(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `DELETE FROM notifications WHERE created_at < ?`, buildinfo.TS(cutoff))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeIncidents deletes closed incidents with closed_at strictly before cutoff.
func (tx *Tx) PurgeIncidents(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `DELETE FROM incidents WHERE closed_at IS NOT NULL AND closed_at < ?`, buildinfo.TS(cutoff))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeDecisions deletes non-OPEN decisions older than cutoff that are not referenced by any kept run.
func (tx *Tx) PurgeDecisions(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `
		DELETE FROM decisions
		WHERE state <> 'OPEN'
		  AND COALESCE(expires_at, created_at) < ?
		  AND id NOT IN (SELECT decision_id FROM runs WHERE decision_id IS NOT NULL)`, buildinfo.TS(cutoff))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeConfigChanges deletes config_changes rows with at strictly before cutoff.
func (tx *Tx) PurgeConfigChanges(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `DELETE FROM config_changes WHERE at < ?`, buildinfo.TS(cutoff))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeSnapshots deletes ledger rows that are finished ('deleted' or 'abandoned') and older than cutoff.
// 'creating' and 'active' rows are never removed: they are still needed to delete or report a snapshot.
func (tx *Tx) PurgeSnapshots(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `
		DELETE FROM snapshots
		WHERE state IN ('deleted', 'abandoned')
		  AND COALESCE(deleted_at, created_at, intent_at) < ?`, buildinfo.TS(cutoff))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeSkippedPaths deletes skipped-path rows last skipped on a night before the IST date of cutoff. A path
// that old has no running streak, so no skip rule reads it any more.
func (tx *Tx) PurgeSkippedPaths(ctx context.Context, cutoff time.Time) (int, error) {
	night := cutoff.In(buildinfo.IST()).Format("2006-01-02")
	res, err := tx.tx.ExecContext(ctx, `DELETE FROM skipped_paths WHERE last_night < ?`, night)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
