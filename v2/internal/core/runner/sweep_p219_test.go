package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// TestP219_PastDeadlineRebootAndStopMailRun04: a row cut by a restart ("reboot", found RUNNING from an earlier boot)
// or by a clean stop ("stop"), found past its deadline, is not retried and mails AAM-RUN-04 at once (current
// behaviour, pinned).
func TestP219_PastDeadlineRebootAndStopMailRun04(t *testing.T) {
	const cur = "2026-12-04T09:00:00+05:30"
	const old = "2026-12-03T09:00:00+05:30"
	for _, reason := range []string{"reboot", "stop"} {
		t.Run(reason, func(t *testing.T) {
			env := tempenv.New(t, tempenv.Options{})
			mails := []string{}
			rig := newA1RigBoot(t, env, &mails, cur)
			ctx := context.Background()
			schedFor := env.Clock.Now()
			past := schedFor.Add(time.Hour)
			var id int64
			if err := env.DB.Write(ctx, func(tx *store.Tx) error {
				var err error
				id, err = tx.InsertRun(ctx, store.NewRun{
					Job: "backup", Target: "cloud", Trigger: "scheduled", ScheduledFor: schedFor, DeadlineAt: &past,
					Status: string(status.Queued), AppVersion: "2.0.0",
				})
				if err != nil {
					return err
				}
				if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: schedFor, BootID: old, PID: 9, RunDir: env.Paths.RunLogsDir()}); err != nil {
					return err
				}
				if reason == "stop" {
					// A clean stop at an earlier start already closed it "stop".
					_, err = tx.AbandonRunning(ctx, "stop", schedFor.Add(time.Minute))
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			env.Clock.Advance(2 * time.Hour)
			rep, err := rig.r.Sweep(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.BudgetGone) != 1 || len(rep.RetryRows) != 0 || len(rep.CrashLoops) != 0 {
				t.Fatalf("sweep = %+v, want one budget-gone row and no retry", rep)
			}
			row, err := env.DB.GetRun(ctx, id)
			if err != nil || row.StatusReason == nil || *row.StatusReason != reason {
				t.Fatalf("row = %+v err=%v, want reason %q", row, err, reason)
			}
			open, err := env.DB.OpenIncidents(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, inc := range open {
				if inc.FaultCode == faults.CodeRUN04 {
					found = true
					if inc.FirstMailedAt == nil {
						t.Fatalf("AAM-RUN-04 incident not mailed: %+v", inc)
					}
				}
			}
			if !found || len(mails) == 0 {
				t.Fatalf("AAM-RUN-04 incident open = %v, mails = %v; want it raised and mailed at once", found, mails)
			}
		})
	}
}
