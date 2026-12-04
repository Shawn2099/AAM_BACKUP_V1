package runner_test

// D-238 (spec 07 s6.4, s6.1 T9, 03 s4.1): an overdue light row (weekly_report, monthly_report,
// maintenance) is not written MISSED at its head check. It runs late and ends SUCCESS. Backup and
// weekly_audit rows past their deadline still end MISSED/budget. A terminal the store refuses ends
// FAILED with AAM-SYS-13 and an error is logged.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/maint"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// d238Rig is one runner over a real store with the fake report, maintenance and notifier wired in.
type d238Rig struct {
	r    *runner.Runner
	env  *tempenv.Env
	rep  *auDispReport
	mt   *fakeMaint
	logs *bytes.Buffer
}

func newD238Rig(t *testing.T) *d238Rig {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	rep := &auDispReport{status: "SUCCESS"}
	mt := &fakeMaint{res: maint.Result{Status: maint.StatusSuccess}}
	logs := &bytes.Buffer{}
	// The cloud target exists: since #41 a backup row's budget is judged after the clock gate, and a row whose
	// target is not configured fails before it (AAM-SYS-13) whatever its deadline.
	d := auDispDeps(env, &cfg, map[string]target.Target{"cloud": realStubTarget{name: "cloud"}}, &fakeNotifier{})
	d.Report = rep.run
	d.Maint = mt
	d.Log = slog.New(slog.NewTextHandler(logs, nil))
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	return &d238Rig{r: r, env: env, rep: rep, mt: mt, logs: logs}
}

// insert writes one QUEUED scheduled row with the given scheduled_for and deadline and returns it.
func (g *d238Rig) insert(t *testing.T, job, target string, sched, deadline time.Time) store.Run {
	t.Helper()
	dl := deadline
	ids := auDispInsertOccurrence(t, g.env, store.NewRun{
		Job: job, Target: target, Trigger: "scheduled", ScheduledFor: sched, DeadlineAt: &dl,
		Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
	})
	return auDispRows(t, g.env, ids)[0]
}

// execute runs one row synchronously, as the worker would, and returns it re-read.
func (g *d238Rig) execute(t *testing.T, row store.Run) store.Run {
	t.Helper()
	g.r.ExecuteRowForTest(context.Background(), row)
	after, err := g.env.DB.GetRun(context.Background(), row.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return after
}

// d238Overdue returns a scheduled time 30 h before now and a deadline 1 h before now.
func d238Overdue(now time.Time) (time.Time, time.Time) {
	return now.Add(-30 * time.Hour), now.Add(-time.Hour)
}

// TestD238_OverdueWeeklyReportRunsLateToSuccess: the weekly report past its deadline runs, the report
// function is called once, and the row ends SUCCESS (not MISSED, not left QUEUED).
func TestD238_OverdueWeeklyReportRunsLateToSuccess(t *testing.T) {
	g := newD238Rig(t)
	sched, dl := d238Overdue(g.env.Clock.Now())
	row := g.insert(t, "weekly_report", "", sched, dl)

	after := g.execute(t, row)

	if after.Status != string(status.Success) {
		t.Fatalf("status = %q (reason %v, fault %v), want SUCCESS", after.Status, after.StatusReason, after.FaultCode)
	}
	if after.StartedAt == nil {
		t.Fatalf("started_at not set: the row never ran")
	}
	if calls := g.rep.callList(); len(calls) != 1 || calls[0].kind != "weekly" {
		t.Fatalf("report calls = %+v, want one weekly call", calls)
	}
}

// TestD238_OverdueMonthlyReportRunsLateToSuccess: same for monthly_report.
func TestD238_OverdueMonthlyReportRunsLateToSuccess(t *testing.T) {
	g := newD238Rig(t)
	sched, dl := d238Overdue(g.env.Clock.Now())
	row := g.insert(t, "monthly_report", "", sched, dl)

	after := g.execute(t, row)

	if after.Status != string(status.Success) {
		t.Fatalf("status = %q (reason %v, fault %v), want SUCCESS", after.Status, after.StatusReason, after.FaultCode)
	}
	if calls := g.rep.callList(); len(calls) != 1 || calls[0].kind != "monthly" {
		t.Fatalf("report calls = %+v, want one monthly call", calls)
	}
}

// TestD238_OverdueMaintenanceRunsLateToSuccess: an overdue maintenance row runs maint.Run and ends
// SUCCESS.
func TestD238_OverdueMaintenanceRunsLateToSuccess(t *testing.T) {
	g := newD238Rig(t)
	sched, dl := d238Overdue(g.env.Clock.Now())
	row := g.insert(t, "maintenance", "", sched, dl)

	after := g.execute(t, row)

	if after.Status != string(status.Success) {
		t.Fatalf("status = %q (reason %v, fault %v), want SUCCESS", after.Status, after.StatusReason, after.FaultCode)
	}
	if len(g.mt.rows) != 1 {
		t.Fatalf("maintenance Run calls = %d, want 1", len(g.mt.rows))
	}
}

// TestD238_OverdueBackupStillMissedBudget: regression lock. A backup row past its deadline is MISSED
// with reason budget and fault AAM-RUN-03, and no phase runs.
func TestD238_OverdueBackupStillMissedBudget(t *testing.T) {
	g := newD238Rig(t)
	sched, dl := d238Overdue(g.env.Clock.Now())
	row := g.insert(t, "backup", "cloud", sched, dl)

	after := g.execute(t, row)

	d238WantMissedBudget(t, after)
	if after.StartedAt != nil {
		t.Fatalf("started_at = %v, want NULL (no phase ran)", after.StartedAt)
	}
}

// TestD238_OverdueWeeklyAuditStillMissedBudget: regression lock. A weekly_audit row past its deadline
// (no audit driver wired) is MISSED with reason budget and fault AAM-RUN-03, and no report runs.
func TestD238_OverdueWeeklyAuditStillMissedBudget(t *testing.T) {
	g := newD238Rig(t)
	sched, dl := d238Overdue(g.env.Clock.Now())
	row := g.insert(t, "weekly_audit", "cloud", sched, dl)

	after := g.execute(t, row)

	d238WantMissedBudget(t, after)
	if n := len(g.rep.callList()); n != 0 {
		t.Fatalf("report calls = %d, want 0 for an audit row", n)
	}
}

func d238WantMissedBudget(t *testing.T, row store.Run) {
	t.Helper()
	if row.Status != string(status.Missed) {
		t.Fatalf("status = %q, want MISSED", row.Status)
	}
	if row.StatusReason == nil || *row.StatusReason != "budget" {
		t.Fatalf("status_reason = %v, want budget", row.StatusReason)
	}
	if got := auDispFault(row); got != faults.CodeRUN03 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeRUN03)
	}
}

// TestD238_RefusedTerminalEndsFailedSYS13AndLogs: the store refuses MISSED/budget for weekly_report
// (03 s4.1). finishTerminalRetry logs the refusal at error level and writes FAILED/fault with
// AAM-SYS-13, so the row does not stay QUEUED. The refusal is still returned to the caller.
func TestD238_RefusedTerminalEndsFailedSYS13AndLogs(t *testing.T) {
	g := newD238Rig(t)
	sched, dl := d238Overdue(g.env.Clock.Now())
	row := g.insert(t, "weekly_report", "", sched, dl)

	refused := store.Terminal{
		Status:       string(status.Missed),
		StatusReason: "budget",
		EndedAt:      g.env.Clock.Now(),
	}
	err := g.r.FinishTerminalRetryForTest(context.Background(), row, refused)

	if !errors.Is(err, store.ErrBadStatus) {
		t.Fatalf("returned err = %v, want store.ErrBadStatus", err)
	}
	after, gerr := g.env.DB.GetRun(context.Background(), row.ID)
	if gerr != nil {
		t.Fatalf("GetRun: %v", gerr)
	}
	if after.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED (not left QUEUED)", after.Status)
	}
	if after.StatusReason == nil || *after.StatusReason != "fault" {
		t.Fatalf("status_reason = %v, want fault", after.StatusReason)
	}
	if got := auDispFault(after); got != faults.CodeSYS13 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS13)
	}
	logged := g.logs.String()
	if !strings.Contains(logged, "level=ERROR") || !strings.Contains(logged, "finish terminal row failed") {
		t.Fatalf("app log has no error line for the refused write:\n%s", logged)
	}
}
