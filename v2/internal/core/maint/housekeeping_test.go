package maint

import (
	"context"
	"os"
	"testing"
	"time"

	"aam/internal/store"
)

func backupNames(t *testing.T, r *mtRig) []string {
	t.Helper()
	baks, err := store.ListBackups(r.env.Paths.Root)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range baks {
		out = append(out, b.Name)
	}
	return out
}

// Spec 07 s6.15 step 2: a daily backup, only the newest 7 kept.
func TestMaintDailyBackupKeepsSeven(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 6, 1, 5, 0), mtClockOK)
	r.seedInstalled()
	for d := 1; d <= 10; d++ {
		mtWantStatus(t, "run", r.run(mtAt(2026, 6, d, 5, 0)), StatusSuccess)
	}
	got := backupNames(t, r)
	if len(got) != 7 || got[0] != "aam.db.bak-2026-06-10" || got[6] != "aam.db.bak-2026-06-04" {
		t.Fatalf("backups = %v, want 06-10 .. 06-04", got)
	}
	if fi, err := os.Stat(r.env.Paths.DBBackup(mtAt(2026, 6, 10, 5, 0))); err != nil || fi.Size() == 0 {
		t.Fatalf("backup file: %v %v", fi, err)
	}
}

// Step 3: records older than 90 days are purged; a SKEWED clock backs up but never purges.
func TestMaintRetention(t *testing.T) {
	for _, tc := range []struct {
		clock mtClock
		kept  bool
	}{{mtClockOK, false}, {mtClockSkewed, true}} {
		r := mtNewRig(t, mtAt(2026, 6, 1, 5, 0), tc.clock)
		r.seedInstalled()
		ctx := context.Background()
		// Two old good rows: the newest good row per (target, fy) is always kept.
		r.goodRun("cloud", "FY26-27", mtAt(2026, 1, 1, 9, 0))
		r.goodRun("cloud", "FY26-27", mtAt(2026, 1, 2, 9, 0))
		before, err := r.env.DB.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 0)
		if err != nil || len(before) != 2 {
			t.Fatalf("seed: %d rows, %v", len(before), err)
		}
		var purged []string
		r.job.d.Purge = func(dir string, _ time.Duration, _ time.Time) ([]string, error) {
			purged = append(purged, dir)
			return nil, nil
		}
		r.run(mtAt(2026, 6, 1, 5, 0))
		after, err := r.env.DB.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 0)
		if err != nil {
			t.Fatal(err)
		}
		wantRows, wantDirs := 1, 3 // run_logs, logs, trace
		if tc.kept {
			wantRows, wantDirs = 2, 0
		}
		if len(after) != wantRows || len(purged) != wantDirs {
			t.Errorf("clock %v: %d rows and %d folder purges, want %d and %d", tc.clock, len(after), len(purged), wantRows, wantDirs)
		}
		if len(backupNames(t, r)) != 1 {
			t.Errorf("clock %v: no DB backup written", tc.clock)
		}
	}
}
