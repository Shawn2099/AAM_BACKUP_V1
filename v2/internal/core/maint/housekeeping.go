package maint

// Daily database backup and retention (spec 07 s6.15 steps 2 and 3).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/buildinfo"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/winsys"
)

const (
	retentionDays       = 90      // RetentionDays (03 s9)
	auditRetentionDays  = 400     // audit events: more than a year, so a yearly audit finds the whole year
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

// purgeOld deletes records, run folders and log files older than retentionDays, and audit events older than
// auditRetentionDays. Every purge is tried; the errors are joined.
func (j *Job) purgeOld(ctx context.Context, now time.Time) error {
	const age = retentionDays * 24 * time.Hour
	before := now.Add(-age)
	var runs, notifications, incidents, decisions, changes, snaps, skipped, audit int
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
		if changes, err = tx.PurgeConfigChanges(ctx, before); err != nil {
			return err
		}
		if snaps, err = tx.PurgeSnapshots(ctx, before); err != nil {
			return err
		}
		if skipped, err = tx.PurgeSkippedPaths(ctx, before); err != nil {
			return err
		}
		audit, err = tx.PurgeAuditEvents(ctx, now.Add(-auditRetentionDays*24*time.Hour))
		return err
	})
	purge := j.d.Purge
	if purge == nil {
		purge = runlog.PurgeOlderThan
	}
	folders, folderErr := purge(j.d.Paths.RunLogsDir(), age, now)
	logs, logErr := purge(j.d.Paths.LogsDir(), age, now)
	traces, traceErr := purge(j.d.Paths.TraceDir(), age, now)
	zips, zipErr := pruneOldFiles(j.d.Paths.SupportDir(), "", ".zip", before)
	corrupt, corruptErr := pruneOldFiles(j.d.Paths.Root, "aam.db.corrupt-", "", before)
	j.log().Info("retention", "runs", runs, "notifications", notifications, "incidents", incidents,
		"decisions", decisions, "config_changes", changes, "run_folders", len(folders), "log_files", len(logs),
		"snapshots", snaps, "skipped_paths", skipped, "trace_files", len(traces),
		"support_zips", len(zips), "corrupt_copies", len(corrupt), "audit_events", audit)
	return errors.Join(dbErr, folderErr, logErr, traceErr, zipErr, corruptErr)
}

// pruneOldFiles removes files in dir named prefix*suffix whose newest modification time is before cutoff,
// always keeping the newest one. Files that differ only by a -wal or -shm tail belong to one copy (a moved-aside
// database), which is kept or removed as a whole. A missing dir is not an error. It returns the removed names.
func pruneOldFiles(dir, prefix, suffix string, cutoff time.Time) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type group struct {
		names []string
		mod   time.Time
	}
	groups := map[string]*group{}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(name, prefix) {
			continue
		}
		key := name
		if suffix == "" {
			key = strings.TrimSuffix(strings.TrimSuffix(name, "-wal"), "-shm")
		} else if !strings.HasSuffix(name, suffix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		t := info.ModTime()
		if prefix != "" {
			// A rename keeps the old mtime, so a name that carries its own IST stamp is dated by the name.
			if ts, perr := time.ParseInLocation("20060102-150405", strings.TrimPrefix(key, prefix), buildinfo.IST()); perr == nil {
				t = ts
			}
		}
		g := groups[key]
		if g == nil {
			g = &group{}
			groups[key] = g
		}
		g.names = append(g.names, name)
		if t.After(g.mod) {
			g.mod = t
		}
	}
	var newest *group
	for _, g := range groups {
		if newest == nil || g.mod.After(newest.mod) {
			newest = g
		}
	}
	var removed []string
	var firstErr error
	for _, g := range groups {
		if g == newest || !g.mod.Before(cutoff) {
			continue
		}
		for _, n := range g.names {
			if err := os.Remove(filepath.Join(dir, n)); err != nil {
				if firstErr == nil && !os.IsNotExist(err) {
					firstErr = err
				}
				continue
			}
			removed = append(removed, n)
		}
	}
	return removed, firstErr
}
