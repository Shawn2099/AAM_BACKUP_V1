package runner_test

// M6-C07-T: tests for the weekly_audit and report dispatch of the runner (spec 07 s3.1, s6.3, s6.3a,
// s6.14, s13: RUN-012, RUN-275..277, RUN-280). The tests use real SQLite (tempenv) and fake the
// rclone tool, the target, the audit notifier, the report function and the clock. The audit driver
// (core/audit) is the real one; the runner implements its RowWriter.
//
// The two seams are the real Deps.Audit (a *audit.Job) and Deps.Report (a ReportRunner, here a fake).

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/audit"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

// auDispTarget is a target.Target whose Prepare returns prepareErr and counts its calls. With a
// non-retryable prepare fault an audit row ends AUDIT_INCOMPLETE (spec 13 s6.4 step 2b) before any
// rclone call, so no fake rclone is needed for the audit tests.
type auDispTarget struct {
	name       string
	kind       string
	prepareErr error

	mu       sync.Mutex
	prepares int
}

func (f *auDispTarget) Name() string                             { return f.name }
func (f *auDispTarget) Kind() string                             { return f.kind }
func (f *auDispTarget) Root() string                             { return "aam_gcs:bucket" }
func (f *auDispTarget) Remote(target.Pass) string                { return "aam_gcs:bucket" }
func (f *auDispTarget) Env() []string                            { return nil }
func (f *auDispTarget) RedactValues() []string                   { return nil }
func (f *auDispTarget) FreeBytes(context.Context) (int64, error) { return -1, nil }
func (f *auDispTarget) DestIsLocal(context.Context, string) (bool, error) {
	return false, nil
}
func (f *auDispTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{}, nil
}
func (f *auDispTarget) Prepare(context.Context, *slog.Logger, target.PrepareOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prepares++
	return f.prepareErr
}
func (f *auDispTarget) prepareCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prepares
}

// auDispAuditEnd is one AuditEnd call seen by the audit driver.
type auDispAuditEnd struct {
	target    string
	allOK     bool
	lastRunID int64
}

// auDispAuditNotifier implements audit.Notifier and records every call.
type auDispAuditNotifier struct {
	mu   sync.Mutex
	ends []auDispAuditEnd
}

func (n *auDispAuditNotifier) Raise(context.Context, notify.Event) error { return nil }
func (n *auDispAuditNotifier) AuditEnd(_ context.Context, tgt string, allOK bool, lastRunID int64) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ends = append(n.ends, auDispAuditEnd{target: tgt, allOK: allOK, lastRunID: lastRunID})
	return nil
}
func (n *auDispAuditNotifier) endCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.ends)
}
func (n *auDispAuditNotifier) snapshot() []auDispAuditEnd {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]auDispAuditEnd(nil), n.ends...)
}

// auDispReportCall is one call of the report function seen by the runner.
type auDispReportCall struct {
	kind         report.Kind
	scheduledFor time.Time
}

// auDispReport is the fake report function. It returns (status, fault) and records its calls.
type auDispReport struct {
	status string
	fault  string

	mu    sync.Mutex
	calls []auDispReportCall
}

func (f *auDispReport) run(_ context.Context, kind report.Kind, scheduledFor time.Time) (string, string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, auDispReportCall{kind: kind, scheduledFor: scheduledFor})
	return f.status, f.fault, ""
}
func (f *auDispReport) callList() []auDispReportCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]auDispReportCall(nil), f.calls...)
}

// ---------------------------------------------------------------------------
// Builders
// ---------------------------------------------------------------------------

// auDispConfig is the validated config snapshot used by the dispatch tests: whole_drive source, a
// cloud bucket and a NAS block (so the nas target is configured).
func auDispConfig(env *tempenv.Env) config.Config {
	cfg := config.Default()
	cfg.Source.Path = env.SourceDir
	cfg.Source.Mode = "whole_drive"
	cfg.Cloud.Bucket = "bucket"
	cfg.NAS = &config.NAS{MaxHours: 12}
	return cfg
}

// auDispDeps is the base runner.Deps of the dispatch tests (no audit job, no report function).
func auDispDeps(env *tempenv.Env, cfg *config.Config, targets map[string]target.Target, ntf runner.Notifier) runner.Deps {
	return runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Tool:     fakeTool{},
		Targets:  targets,
		Notify:   ntf,
		Config:   func() *config.Config { return cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      applog.Discard(),
		BootID:   "2026-11-28T00:00:00+05:30",
		PID:      1234,
	}
}

// auDispAuditJob builds the real audit driver over the real store and the fakes for the rest.
// Its rclone tool is never used: every row stops at the Target.Prepare fault.
func auDispAuditJob(env *tempenv.Env, cfg *config.Config, targets map[string]target.Target, n audit.Notifier) *audit.Job {
	return audit.New(audit.Deps{
		Store:   env.DB,
		Targets: targets,
		Notify:  n,
		Config:  func() *config.Config { return cfg },
		Now:     env.Clock.Now,
		Log:     applog.Discard(),
	})
}

// auDispAuditRow is one QUEUED weekly_audit row of cloud for an occurrence.
func auDispAuditRow(pass int, scheduled, deadline time.Time) store.NewRun {
	dl := deadline
	return store.NewRun{
		Job:          "weekly_audit",
		Target:       "cloud",
		FY:           "",
		PassOrder:    pass,
		Trigger:      "scheduled",
		ScheduledFor: scheduled,
		DeadlineAt:   &dl,
		Status:       string(status.Queued),
		AppVersion:   "test",
	}
}

// auDispInsertOccurrence writes the rows of one occurrence (two audit rows, same scheduled_for)
// in one transaction and returns their ids in id order.
func auDispInsertOccurrence(t *testing.T, env *tempenv.Env, rows ...store.NewRun) []int64 {
	t.Helper()
	ctx := context.Background()
	var ids []int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		ids, err = tx.InsertOccurrence(ctx, rows)
		return err
	}); err != nil {
		t.Fatalf("insert occurrence: %v", err)
	}
	return ids
}

// auDispStartWorkers starts the heavy and light workers and returns a stop function that cancels
// them and waits until Run has returned. The stop function is also registered as a cleanup.
func auDispStartWorkers(t *testing.T, r *runner.Runner) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Run(ctx)
	}()
	stop := func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

// auDispWaitAuditDone polls until every row is terminal and the audit driver has called AuditEnd
// once, or until 5 s pass. It does not fail on timeout: the assertions then report what is wrong.
func auDispWaitAuditDone(env *tempenv.Env, ids []int64, aud *auDispAuditNotifier) {
	ctx := context.Background()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		open := false
		for _, id := range ids {
			row, err := env.DB.GetRun(ctx, id)
			if err != nil || row.Status == string(status.Queued) || row.Status == string(status.Running) {
				open = true
			}
		}
		if !open && aud.endCount() >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// auDispRows reads the rows of ids in order.
func auDispRows(t *testing.T, env *tempenv.Env, ids []int64) []store.Run {
	t.Helper()
	out := make([]store.Run, 0, len(ids))
	for _, id := range ids {
		row, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			t.Fatalf("GetRun %d: %v", id, err)
		}
		out = append(out, row)
	}
	return out
}

// auDispFault returns the fault code of a row ("" when none).
func auDispFault(row store.Run) string {
	if row.FaultCode == nil {
		return ""
	}
	return *row.FaultCode
}

// ---------------------------------------------------------------------------
// RUN-012: Enqueue weekly_audit with target "" makes one occurrence per configured target
// ---------------------------------------------------------------------------

// RUN-012 (component, M6): weekly_audit with Target "" enqueues cloud, then nas. Each occurrence
// has one QUEUED row with the audit deadline (spec 07 s6.1 step 6, s6.2). Note: this behaviour is
// already present in resolveTargets and WriteOccurrence, so this test may pass on the current code.
func TestRUN012_EnqueueAuditAllTargets(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	targets := map[string]target.Target{
		"cloud": &auDispTarget{name: "cloud", kind: "cloud"},
		"nas":   &auDispTarget{name: "nas", kind: "nas"},
	}
	r, err := runner.New(auDispDeps(env, &cfg, targets, &fakeNotifier{}))
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	res, err := r.Enqueue(ctx, runner.ManualRequest{Job: "weekly_audit", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("Enqueue results = %d, want 2 (cloud, nas)", len(res))
	}

	now := env.Clock.Now()
	wantDeadline := now.Add(time.Duration(cfg.Jobs.AuditMaxHours) * time.Hour)
	wantTargets := []string{"cloud", "nas"}
	var prevID int64
	for i, want := range wantTargets {
		if len(res[i].RowIDs) != 1 {
			t.Fatalf("occurrence %d (%s) rows = %v, want one row", i, want, res[i].RowIDs)
		}
		row, err := env.DB.GetRun(ctx, res[i].RowIDs[0])
		if err != nil {
			t.Fatalf("GetRun: %v", err)
		}
		if row.Job != "weekly_audit" || row.Target != want {
			t.Fatalf("row %d = job %q target %q, want weekly_audit %s", row.ID, row.Job, row.Target, want)
		}
		if row.Status != string(status.Queued) || row.Trigger != "manual" {
			t.Fatalf("row %d = status %q trigger %q, want QUEUED manual", row.ID, row.Status, row.Trigger)
		}
		if !row.ScheduledFor.Equal(now) {
			t.Fatalf("row %d scheduled_for = %v, want %v", row.ID, row.ScheduledFor, now)
		}
		if row.DeadlineAt == nil || !row.DeadlineAt.Equal(wantDeadline) {
			t.Fatalf("row %d deadline = %v, want %v (audit_max_hours)", row.ID, row.DeadlineAt, wantDeadline)
		}
		if row.ID <= prevID {
			t.Fatalf("row ids not increasing: %d after %d (cloud occurrence must come first)", row.ID, prevID)
		}
		prevID = row.ID
	}
}

// ---------------------------------------------------------------------------
// RUN-275..277: light worker dispatch of weekly_report through the report function
// ---------------------------------------------------------------------------

// auDispRunReport runs one weekly_report row in the foreground with the fake report function wired in.
func auDispRunReport(t *testing.T, fn *auDispReport) (store.Run, runner.ForegroundResult) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	d := auDispDeps(env, &cfg, nil, &fakeNotifier{})
	d.Report = fn.run
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground rows = %v, want one weekly_report row", fg.RowIDs)
	}
	row, err := env.DB.GetRun(context.Background(), fg.RowIDs[0])
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return row, fg
}

// RUN-275 (component, M6): the report is sent. The light worker calls the report function once for
// the weekly report of the occurrence and the row ends SUCCESS. The SMTP exchange itself is the
// report package's job (spec 16, RPT tests); the runner only maps the returned status.
// Fails on the current code: the weekly_report row is a stub that never calls the report function.
func TestRUN275_ReportSentSucceeds(t *testing.T) {
	fn := &auDispReport{status: "SUCCESS"}
	row, fg := auDispRunReport(t, fn)

	calls := fn.callList()
	if len(calls) != 1 {
		t.Fatalf("report calls = %d, want 1", len(calls))
	}
	if calls[0].kind != report.KindWeekly {
		t.Fatalf("report kind = %q, want %q", calls[0].kind, report.KindWeekly)
	}
	if !calls[0].scheduledFor.Equal(row.ScheduledFor) {
		t.Fatalf("report scheduled_for = %v, want the row's %v", calls[0].scheduledFor, row.ScheduledFor)
	}
	if row.Status != string(status.Success) {
		t.Fatalf("row status = %q, want SUCCESS", row.Status)
	}
	if row.FaultCode != nil {
		t.Fatalf("row fault = %q, want none", *row.FaultCode)
	}
	if !fg.AllGood {
		t.Fatalf("ForegroundResult.AllGood = false, want true")
	}
}

// RUN-276 (component, M6): the SMTP outcome 535 comes back from the report function as
// AAM-MAIL-01. The row ends FAILED with that fault code (spec 07 s6.14), and the foreground run is not good.
func TestRUN276_ReportAuthFailureFailsRow(t *testing.T) {
	fn := &auDispReport{status: "FAILED", fault: faults.CodeMAIL01}
	row, fg := auDispRunReport(t, fn)

	if len(fn.callList()) != 1 {
		t.Fatalf("report calls = %d, want 1", len(fn.callList()))
	}
	if row.Status != string(status.Failed) {
		t.Fatalf("row status = %q, want FAILED", row.Status)
	}
	if got := auDispFault(row); got != faults.CodeMAIL01 {
		t.Fatalf("row fault = %q, want %s", got, faults.CodeMAIL01)
	}
	if fg.AllGood {
		t.Fatalf("ForegroundResult.AllGood = true, want false")
	}
}

// RUN-277 (component, M6): a temporary SMTP failure comes back as AAM-MAIL-02. The row ends FAILED
// with that fault code (spec 07 s6.14).
func TestRUN277_ReportTempFailureFailsRow(t *testing.T) {
	fn := &auDispReport{status: "FAILED", fault: faults.CodeMAIL02}
	row, fg := auDispRunReport(t, fn)

	if len(fn.callList()) != 1 {
		t.Fatalf("report calls = %d, want 1", len(fn.callList()))
	}
	if row.Status != string(status.Failed) {
		t.Fatalf("row status = %q, want FAILED", row.Status)
	}
	if got := auDispFault(row); got != faults.CodeMAIL02 {
		t.Fatalf("row fault = %q, want %s", got, faults.CodeMAIL02)
	}
	if fg.AllGood {
		t.Fatalf("ForegroundResult.AllGood = true, want false")
	}
}

// ---------------------------------------------------------------------------
// RUN-280: the heavy worker calls audit.Run once with all QUEUED rows of one occurrence
// ---------------------------------------------------------------------------

// RUN-280 (component, M6): two weekly_audit rows of the same occurrence (cloud, passes 0 and 1) are
// QUEUED. The heavy worker collects both and calls audit.Run once with both rows (spec 07 s6.3
// step 4), so the audit driver calls AuditEnd once, with the id of the last row. Each row ends
// AUDIT_INCOMPLETE with AAM-AUD-02 because Target.Prepare fails (spec 13 s6.4 step 2b), and
// Target.Prepare runs once per row (spec 13 s6.4 step b).
// Fails on the current code: weekly_audit rows are stubbed to SUCCESS and audit.Run is never called.
func TestRUN280_AuditRowsOneCallPerOccurrence(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	tgt := &auDispTarget{
		name:       "cloud",
		kind:       "cloud",
		prepareErr: &target.FaultError{Code: faults.CodeCLD01, Retryable: false},
	}
	targets := map[string]target.Target{"cloud": tgt}
	aud := &auDispAuditNotifier{}
	job := auDispAuditJob(env, &cfg, targets, aud)

	now := env.Clock.Now()
	ids := auDispInsertOccurrence(t, env,
		auDispAuditRow(0, now, now.Add(8*time.Hour)),
		auDispAuditRow(1, now, now.Add(8*time.Hour)),
	)
	if len(ids) != 2 {
		t.Fatalf("inserted ids = %v, want two", ids)
	}

	d := auDispDeps(env, &cfg, targets, &fakeNotifier{})
	d.Audit = job
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	stop := auDispStartWorkers(t, r)
	auDispWaitAuditDone(env, ids, aud)
	stop()

	ends := aud.snapshot()
	if len(ends) != 1 {
		t.Fatalf("AuditEnd calls = %d (%+v), want exactly 1: one audit.Run for the occurrence", len(ends), ends)
	}
	if ends[0].target != "cloud" {
		t.Fatalf("AuditEnd target = %q, want cloud", ends[0].target)
	}
	if ends[0].lastRunID != ids[1] {
		t.Fatalf("AuditEnd lastRunID = %d, want the last row %d", ends[0].lastRunID, ids[1])
	}
	if n := tgt.prepareCount(); n != 2 {
		t.Fatalf("Target.Prepare calls = %d, want 2 (once per audit row)", n)
	}

	for _, row := range auDispRows(t, env, ids) {
		if row.Status != string(status.AuditIncomplete) {
			t.Fatalf("row %d status = %q, want AUDIT_INCOMPLETE", row.ID, row.Status)
		}
		if got := auDispFault(row); got != faults.CodeAUD02 {
			t.Fatalf("row %d fault = %q, want %s", row.ID, got, faults.CodeAUD02)
		}
	}
}
