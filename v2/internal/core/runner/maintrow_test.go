package runner_test

import (
	"context"
	"encoding/json"
	"testing"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/maint"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// fakeMaint is a runner.MaintRunner that returns res and records the rows it was given. When
// cancel is set, it cancels the run context before it returns, which models a stop during the job.
type fakeMaint struct {
	res    maint.Result
	cancel context.CancelFunc
	rows   []store.Run
}

func (f *fakeMaint) Run(_ context.Context, row store.Run) maint.Result {
	f.rows = append(f.rows, row)
	if f.cancel != nil {
		f.cancel()
	}
	return f.res
}

// newMaintRunner builds a runner with Deps.Maint set to m and no clock gate.
func newMaintRunner(t *testing.T, m runner.MaintRunner) (*runner.Runner, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Path = env.SourceDir
	cfg.Source.Mode = "whole_drive"
	cfg.Cloud.Bucket = "bucket"
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Notify:   &fakeNotifier{},
		Config:   func() *config.Config { return &cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      applog.Discard(),
		BootID:   "2026-11-28T00:00:00+05:30",
		PID:      1234,
		Maint:    m,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, env
}

// runMaintRow enqueues one maintenance row and runs it in the foreground.
func runMaintRow(ctx context.Context, t *testing.T, r *runner.Runner, env *tempenv.Env) store.Run {
	t.Helper()
	fg, err := r.RunForeground(ctx, runner.ManualRequest{Job: "maintenance", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground rows = %v, want one maintenance row", fg.RowIDs)
	}
	row, err := env.DB.GetRun(context.Background(), fg.RowIDs[0])
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return row
}

// M4-C18 wiring: a maintenance row runs through Deps.Maint, and its Result sets the terminal row.
func TestM4MaintRow_SuccessWritesClockDetail(t *testing.T) {
	m := &fakeMaint{res: maint.Result{
		Status: maint.StatusSuccess,
		Clock:  clockcheck.Result{Kind: clockcheck.KindOK, Source: "google"},
	}}
	r, env := newMaintRunner(t, m)

	row := runMaintRow(context.Background(), t, r, env)
	if len(m.rows) != 1 || m.rows[0].Job != "maintenance" {
		t.Fatalf("maint calls = %+v, want one maintenance row", m.rows)
	}
	if row.Status != string(status.Success) {
		t.Fatalf("status = %q, want SUCCESS", row.Status)
	}
	if row.FaultCode != nil {
		t.Fatalf("fault = %q, want none", *row.FaultCode)
	}
	var detail struct {
		Clock struct {
			Result string `json:"result"`
		} `json:"clock"`
	}
	if err := json.Unmarshal([]byte(row.DetailJSON), &detail); err != nil {
		t.Fatalf("detail_json %q: %v", row.DetailJSON, err)
	}
	if detail.Clock.Result != string(clockcheck.KindOK) {
		t.Fatalf("detail.clock.result = %q, want OK (detail %s)", detail.Clock.Result, row.DetailJSON)
	}
}

// A FAILED Result ends the row FAILED with its fault code and reason fault.
func TestM4MaintRow_FailedKeepsFault(t *testing.T) {
	m := &fakeMaint{res: maint.Result{
		Status: maint.StatusFailed,
		Fault:  faults.CodeCLK03,
		Clock:  clockcheck.Result{Kind: clockcheck.KindSkewed, Source: "google"},
	}}
	r, env := newMaintRunner(t, m)

	row := runMaintRow(context.Background(), t, r, env)
	if row.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED", row.Status)
	}
	if row.FaultCode == nil || *row.FaultCode != faults.CodeCLK03 {
		t.Fatalf("fault = %v, want %s", row.FaultCode, faults.CodeCLK03)
	}
	if row.StatusReason == nil || *row.StatusReason != "fault" {
		t.Fatalf("reason = %v, want fault", row.StatusReason)
	}
}

// A FAILED Result without a fault code falls back to AAM-SYS-13 (07 s6.14).
func TestM4MaintRow_FailedWithoutFaultIsSYS13(t *testing.T) {
	m := &fakeMaint{res: maint.Result{Status: maint.StatusFailed, Clock: clockcheck.Result{Kind: clockcheck.KindOK}}}
	r, env := newMaintRunner(t, m)

	row := runMaintRow(context.Background(), t, r, env)
	if row.Status != string(status.Failed) || row.FaultCode == nil || *row.FaultCode != faults.CodeSYS13 {
		t.Fatalf("row = status %q fault %v, want FAILED %s", row.Status, row.FaultCode, faults.CodeSYS13)
	}
}

// A stop during the job ends the row ABANDONED with the stop reason and no fault (07 s6.13, s6.14).
func TestM4MaintRow_StopIsAbandoned(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &fakeMaint{cancel: cancel, res: maint.Result{Status: maint.StatusSuccess, Clock: clockcheck.Result{Kind: clockcheck.KindOK}}}
	r, env := newMaintRunner(t, m)

	row := runMaintRow(ctx, t, r, env)
	if row.Status != string(status.Abandoned) {
		t.Fatalf("status = %q, want ABANDONED", row.Status)
	}
	if row.StatusReason == nil || *row.StatusReason != "stop" {
		t.Fatalf("reason = %v, want stop", row.StatusReason)
	}
	if row.FaultCode != nil {
		t.Fatalf("fault = %q, want none", *row.FaultCode)
	}
}
