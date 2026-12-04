package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/core/target"
)

// TestI4_UpgradeOverRunningBackup pins what `aam install --upgrade` does today to a backup that is running
// (finding I4; the waiting half is not built, see FINDINGS_TRACKER). The upgrade writes maintenance.flag with
// purpose "upgrade" and stops the service, which cancels the run in the middle of the copy. The pass ends ABANDONED
// "upgrade" (not "crash", so it does not count toward the crash loop). When the new service starts and sweeps:
//   - within the night's time limit (deadline_at), a retry of the same night is queued with reason "upgrade",
//     5 seconds after start;
//   - past the time limit, no retry is queued (the night is caught up by the next night's sync).
func TestI4_UpgradeOverRunningBackup(t *testing.T) {
	for _, tc := range []struct {
		name      string
		startedIn time.Duration // time from the cut to the new service's sweep
		retry     bool
	}{
		{"new service starts within the time limit", time.Minute, true},
		{"new service starts after the time limit", 7 * time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: unreadable, clockOK: true,
				flag: func() string { return "upgrade" }})
			g.tool.on("transfer", pStep{killed: "stop", hook: cancel}) // the service stop arrives during the copy
			deadline := g.env.Clock.Now().Add(6 * time.Hour)
			rows := g.occurrence("nas", &deadline)
			g.run(ctx, rows[0])

			got := g.row(rows[0].ID)
			if got.Status != string(status.Abandoned) || deref(got.StatusReason) != "upgrade" {
				t.Fatalf("cut pass = %s/%s, want ABANDONED/upgrade", got.Status, deref(got.StatusReason))
			}
			if got.DeadlineAt == nil {
				t.Fatal("the cut pass has no deadline_at: the time-limit rule is not exercised")
			}
			g.wantNoSnapshotLeft()

			// The new service starts with the flag still present and sweeps.
			g.env.Clock.Advance(tc.startedIn)
			start := g.env.Clock.Now()
			rep, err := g.r.Sweep(context.Background(), "upgrade")
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.CrashLoops) != 0 {
				t.Fatalf("sweep = %+v: an upgrade cut counted as a crash loop", rep)
			}
			if !tc.retry {
				if len(rep.RetryRows) != 0 || len(rep.BudgetGone) != 1 {
					t.Fatalf("sweep = %+v, want no retry past the time limit", rep)
				}
				return
			}
			if len(rep.BudgetGone) != 0 || len(rep.RetryRows) != 1 {
				t.Fatalf("sweep = %+v, want one retry", rep)
			}
			retry := g.row(rep.RetryRows[0])
			if retry.Status != string(status.Queued) || deref(retry.Reason) != "upgrade" || retry.Trigger != "retry" {
				t.Fatalf("retry row = %s trigger %s reason %s", retry.Status, retry.Trigger, deref(retry.Reason))
			}
			if !retry.ScheduledFor.Equal(got.ScheduledFor) || retry.FY != got.FY {
				t.Fatalf("retry is for %v %s, want the cut night %v %s", retry.ScheduledFor, retry.FY, got.ScheduledFor, got.FY)
			}
			if retry.NotBefore == nil || retry.NotBefore.Sub(start) > 5*time.Second {
				t.Fatalf("retry not_before = %v, want within 5 s of the start %v", retry.NotBefore, start)
			}
		})
	}
}
