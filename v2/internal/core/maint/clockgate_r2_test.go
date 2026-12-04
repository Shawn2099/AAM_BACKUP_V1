package maint

import (
	"context"
	"testing"
	"time"
)

// R2-3: the retention purge needs a clock confirmed by internet time (same gate as the NAS purge,
// guard.PurgeAllowed). An offline (UNVERIFIED) clock backs up but purges nothing.
func TestR2_3_RetentionNeedsConfirmedClock(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 6, 1, 5, 0), mtClockOffline)
	r.seedInstalled()
	ctx := context.Background()
	r.goodRun("cloud", "FY26-27", mtAt(2026, 1, 1, 9, 0))
	r.goodRun("cloud", "FY26-27", mtAt(2026, 1, 2, 9, 0))
	purged := 0
	r.job.d.Purge = func(string, time.Duration, time.Time) ([]string, error) {
		purged++
		return nil, nil
	}
	r.run(mtAt(2026, 6, 1, 5, 0))
	after, err := r.env.DB.BackupRowsNewestFirst(ctx, "cloud", "FY26-27", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 2 || purged != 0 {
		t.Fatalf("offline clock: %d rows left and %d log purges, want 2 and 0", len(after), purged)
	}
	if len(backupNames(t, r)) != 1 {
		t.Fatal("no DB backup written")
	}
}

// R2-11: old daily database backups are pruned only under the same gate, so future-dated files from a jumped
// clock cannot push the real ones out. The backup itself is still written.
func TestR2_11_DBBackupPruneNeedsConfirmedClock(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 6, 1, 5, 0), mtClockOffline)
	r.seedInstalled()
	for d := 1; d <= 10; d++ {
		r.run(mtAt(2026, 6, d, 5, 0))
	}
	if got := backupNames(t, r); len(got) != 10 {
		t.Fatalf("offline clock: %d backups, want all 10 kept: %v", len(got), got)
	}
}
