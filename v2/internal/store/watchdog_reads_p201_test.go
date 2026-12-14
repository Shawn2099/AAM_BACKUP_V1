package store_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/store"
)

// P201: a MISSED budget row has no started_at, so BackupRowsSince returns it by its scheduled time (an older
// one is left out), and BackupRowsNewestFirstWithMissed keeps MISSED rows that BackupRowsNewestFirst drops.
func TestP201_MissedRowsRead(t *testing.T) {
	ctx := context.Background()
	now := istT(2026, 12, 3, 7, 0)
	db := openTestDB(t, t.TempDir(), now)
	due := istT(2026, 12, 3, 3, 0)
	reason := "budget"
	var current, older int64
	err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		if current, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY25-26", PassOrder: 2, Trigger: "scheduled", ScheduledFor: due, Status: string(status.Missed), StatusReason: &reason}); err != nil {
			return err
		}
		older, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY25-26", PassOrder: 2, Trigger: "scheduled", ScheduledFor: due.Add(-24 * time.Hour), Status: string(status.Missed), StatusReason: &reason})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.BackupRowsSince(ctx, "cloud", due)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != current {
		t.Fatalf("rows = %+v, want only the MISSED row %d (not %d)", rows, current, older)
	}
	if r, _ := db.BackupRowsNewestFirst(ctx, "cloud", "FY25-26", 0); len(r) != 0 {
		t.Fatalf("BackupRowsNewestFirst returned MISSED rows: %+v", r)
	}
	if r, err := db.BackupRowsNewestFirstWithMissed(ctx, "cloud", "FY25-26", 0); err != nil || len(r) != 2 || r[0].ID != older && r[0].ID != current {
		t.Fatalf("WithMissed = %+v, %v, want both MISSED rows", r, err)
	}
}
