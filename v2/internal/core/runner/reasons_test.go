package runner

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/rclone"
	"aam/internal/store"
)

// Every outcome ClassifyPass can give, mapped by storedPassOutcome, is accepted by the real store's terminal
// write (status and reason vocabulary of 03 s4.1). A refused pair would be rewritten to FAILED AAM-SYS-13.
func TestStoredPassOutcomeAcceptedByStore(t *testing.T) {
	type in struct{ st, reason string }
	outcomes := []in{
		{"FAILED", "fault"},          // P-spawn, P-killed, P-source, P-exit7, P-transport, P-other, P-rerun-exit7
		{"ABANDONED", "stop"},        // P-stop
		{"PARTIAL", "first_upload"},  // P-time-first
		{"PARTIAL", "time_limit"},    // P-time
		{"SUCCESS", ""},              // P-success
		{"SUCCESS", "no_changes"},    // P-success, nothing changed
		{"FAILED", "unproven"},       // P-exit0
		{"FAILED", "snapshot_lost"},  // P-source, P-rerun-source
		{"FAILED", "source_root"},    // P-source
		{"PARTIAL", "rerun_not_run"}, // P-rerun-missing
		{"PARTIAL", "rerun_unproven"},
		{"PARTIAL", "no_skipped"},
		{"SKIPPED_FILES", "skipped"}, // P-skipped
		{"PARTIAL", "rerun_failed"},
		{"PARTIAL", "errors"}, // P-errors
	}
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: t.TempDir(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	for i, o := range outcomes {
		st, reason := storedPassOutcome(rclone.PassOutcome{Status: status.Status(o.st), Reason: o.reason})
		var id int64
		if err := db.Write(ctx, func(tx *store.Tx) error {
			var err error
			id, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "manual",
				ScheduledFor: time.Date(2026, 12, 3, 23, i, 0, 0, time.UTC), Status: "QUEUED", AppVersion: "t"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Write(ctx, func(tx *store.Tx) error {
			return tx.Finish(ctx, id, store.Terminal{Status: string(st), StatusReason: reason, EndedAt: time.Now()})
		}); err != nil {
			t.Errorf("%s/%s mapped to %s/%q: store refused: %v", o.st, o.reason, st, reason, err)
		}
		if st != status.Status(o.st) {
			t.Errorf("%s/%s changed status to %s", o.st, o.reason, st)
		}
	}
}
