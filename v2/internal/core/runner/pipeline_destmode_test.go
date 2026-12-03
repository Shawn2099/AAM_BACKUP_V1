package runner_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/store"
)

// runNow queues a "Run now" of target through the real Enqueue and runs it.
func (g *pipeRig) runNow(target string) store.Run {
	g.t.Helper()
	ctx := context.Background()
	if _, err := g.r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: target, Actor: "web:admin"}); err != nil {
		g.t.Fatal(err)
	}
	next, err := g.env.DB.NextRunnable(ctx, []string{"backup"}, g.env.Clock.Now())
	if err != nil || next == nil {
		g.t.Fatalf("queued row: %v %v", next, err)
	}
	g.run(ctx, *next)
	return *next
}

// P165: a manual-only destination has no check nights; its Run now does the full check when the last finished
// check of the year is 7 or more days old, and not otherwise.
func TestPipe_ManualOnlyDestinationChecksWhenStale(t *testing.T) {
	g := newPipeRig(t, pipeOpts{clockOK: true, nightRule: func(string, time.Time) bool { return true }})
	g.cfg.Cloud.Schedule = "manual"

	// First Run now: no check recorded yet. The check-night rule (true for every night here) is not used.
	row := g.runNow("cloud")
	g.wantStatus(row.ID, "SUCCESS", "*", "")
	if n := len(g.tool.steps("full_check")); n != 1 {
		t.Fatalf("first manual run: %d full checks, want 1", n)
	}
	if due := g.detail(row.ID)["full_check_due"]; due != verify.DueManualNoCheck {
		t.Fatalf("full_check_due = %v", due)
	}

	// The next Run now: the check is recent, no check.
	row = g.runNow("cloud")
	g.wantStatus(row.ID, "SUCCESS", "*", "")
	if n := len(g.tool.steps("full_check")); n != 1 {
		t.Fatalf("manual run right after a check: %d full checks, want 1", n)
	}
	if _, ok := g.detail(row.ID)["full_check"]; ok {
		t.Fatalf("detail records a check: %v", g.detail(row.ID))
	}
	g.wantNoSnapshotLeft()
}

// P165: the last finished check (a scheduled night's or a Verify now) decides; 7 days or older checks again,
// an incomplete check does not count.
func TestPipe_ManualOnlyDestinationCheckAge(t *testing.T) {
	cases := []struct {
		name      string
		seed      func(g *pipeRig)
		wantCheck bool
		wantDue   string
	}{
		{"check night 6 days ago", func(g *pipeRig) { g.seedBackupCheck(6*24*time.Hour, verify.FullVerified) }, false, ""},
		{"check night 7 days ago", func(g *pipeRig) { g.seedBackupCheck(7*24*time.Hour, verify.FullRepaired) }, true, verify.DueManualStale},
		{"only an incomplete check 1 day ago", func(g *pipeRig) { g.seedBackupCheck(24*time.Hour, verify.FullIncomplete) }, true, verify.DueManualNoCheck},
		{"verify now 2 days ago", func(g *pipeRig) { g.seedAudit(2*24*time.Hour, "VERIFIED") }, false, ""},
		{"verify now 8 days ago", func(g *pipeRig) { g.seedAudit(8*24*time.Hour, "AUDIT_FAILED") }, true, verify.DueManualStale},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{clockOK: true, nightRule: func(string, time.Time) bool { return false }})
			g.cfg.Cloud.Schedule = "manual"
			c.seed(g)
			row := g.runNow("cloud")
			g.wantStatus(row.ID, "SUCCESS", "*", "")
			if got := len(g.tool.steps("full_check")) == 1; got != c.wantCheck {
				t.Fatalf("checked = %v, want %v", got, c.wantCheck)
			}
			if due, _ := g.detail(row.ID)["full_check_due"].(string); due != c.wantDue {
				t.Fatalf("full_check_due = %q, want %q", due, c.wantDue)
			}
		})
	}
}

// seedBackupCheck stores a finished scheduled backup row of cloud FY26-27, age before now, whose full check
// recorded result.
func (g *pipeRig) seedBackupCheck(age time.Duration, result string) {
	g.t.Helper()
	at := g.env.Clock.Now().Add(-age)
	ended := at.Add(time.Hour)
	g.seedRow(store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: at,
		Status: "SUCCESS", AppVersion: "test", EndedAt: &ended,
		DetailJSON: `{"full_check":{"ran":true,"result":"` + result + `"}}`})
}

// seedAudit stores a terminal Verify now row of cloud FY26-27 that ended age before now.
func (g *pipeRig) seedAudit(age time.Duration, status string) {
	g.t.Helper()
	ended := g.env.Clock.Now().Add(-age)
	g.seedRow(store.NewRun{Job: "weekly_audit", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "manual",
		ScheduledFor: ended.Add(-time.Hour), Status: status, AppVersion: "test", EndedAt: &ended})
}

func (g *pipeRig) seedRow(nr store.NewRun) {
	g.t.Helper()
	if err := g.env.DB.Write(context.Background(), func(tx *store.Tx) error {
		_, err := tx.InsertRun(context.Background(), nr)
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
}

// P165: an "off" destination refuses Run now and Verify now; Verify now of all targets skips it.
func TestEnqueueRefusesOffDestination(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}, nasTarget()}})
	g.cfg.Cloud.Schedule = "off"
	ctx := context.Background()
	for _, job := range []string{"backup", "weekly_audit"} {
		if _, err := g.r.Enqueue(ctx, runner.ManualRequest{Job: job, Target: "cloud", Actor: "web:admin"}); !errors.Is(err, runner.ErrTargetOff) {
			t.Fatalf("%s cloud: err = %v, want ErrTargetOff", job, err)
		}
	}
	res, err := g.r.Enqueue(ctx, runner.ManualRequest{Job: "weekly_audit", Actor: "web:admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range res {
		for _, id := range o.RowIDs {
			r, _ := g.env.DB.GetRun(ctx, id)
			if r.Target == "cloud" {
				t.Fatalf("Verify now queued the off destination: %+v", r)
			}
		}
	}
	g.cfg.Cloud.Schedule = "manual"
	if _, err := g.r.Enqueue(ctx, runner.ManualRequest{Job: "weekly_audit", Target: "cloud", Actor: "web:admin"}); err != nil {
		t.Fatalf("Verify now of a manual-only destination: %v", err)
	}
}
