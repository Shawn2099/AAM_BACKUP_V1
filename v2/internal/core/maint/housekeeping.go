package maint

// Daily database backup and retention (spec 07 s6.15 steps 2 and 3).

import (
	"context"
	"errors"
	"time"

	"aam/internal/core/faults"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/winsys"
)

const (
	retentionDays       = 90      // RetentionDays (03 s9)
	dbBackupsKept       = 7       // DBBackupsKept (03 s9)
	minFreeRuntimeBytes = 1 << 30 // MinFreeRuntimeBytes (03 s9)
	stepDBBackup        = "db_backup"
	stepRetention       = "retention"
)

// backupDB writes aam.db.bak-<IST date> (a second run the same day refreshes it) and keeps the newest
// dbBackupsKept. Writing the backup is not gated on the clock; pruning old ones is (prune): the file names carry
// the date, so a clock that jumped forward would push the real backups out (R2-11). It returns the fault code of
// a failed backup.
func (j *Job) backupDB(ctx context.Context, now time.Time, prune bool) (string, error) {
	if j.d.Paths.Root == "" {
		return faults.CodeSYS13, errors.New("maint: no data folder configured")
	}
	if err := j.d.Store.VacuumInto(ctx, j.d.Paths.DBBackup(now)); err != nil {
		free := j.d.DiskFree
		if free == nil {
			free = winsys.DiskFreeBytes
		}
		if n, ferr := free(j.d.Paths.Root); ferr == nil && n < minFreeRuntimeBytes {
			return faults.CodeSYS05, err
		}
		return faults.CodeSYS13, err
	}
	if !prune {
		return "", nil
	}
	if _, err := store.PruneBackups(j.d.Paths.Root, dbBackupsKept); err != nil {
		j.log().Warn("db_backup_prune_failed", "err", err.Error())
	}
	return "", nil
}

// purgeOld deletes records, run folders and log files older than retentionDays. Every purge is tried;
// the errors are joined.
func (j *Job) purgeOld(ctx context.Context, now time.Time) error {
	const age = retentionDays * 24 * time.Hour
	before := now.Add(-age)
	var runs, notifications, incidents, decisions, changes int
	dbErr := j.d.Store.Write(ctx, func(tx *store.Tx) error {
		var err error
		if runs, err = tx.PurgeRuns(ctx, before); err != nil {
			return err
		}
		if notifications, err = tx.PurgeNotifications(ctx, before); err != nil {
			return err
		}
		if incidents, err = tx.PurgeIncidents(ctx, before); err != nil {
			return err
		}
		if decisions, err = tx.PurgeDecisions(ctx, before); err != nil {
			return err
		}
		changes, err = tx.PurgeConfigChanges(ctx, before)
		return err
	})
	purge := j.d.Purge
	if purge == nil {
		purge = runlog.PurgeOlderThan
	}
	folders, folderErr := purge(j.d.Paths.RunLogsDir(), age, now)
	logs, logErr := purge(j.d.Paths.LogsDir(), age, now)
	j.log().Info("retention", "runs", runs, "notifications", notifications, "incidents", incidents,
		"decisions", decisions, "config_changes", changes, "run_folders", len(folders), "log_files", len(logs))
	return errors.Join(dbErr, folderErr, logErr)
}
