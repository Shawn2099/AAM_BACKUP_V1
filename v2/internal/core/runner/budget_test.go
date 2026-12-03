package runner_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/tempenv"
)

// M4-C10 (spec 07 s6.4 budget, s6.7-s6.8 step caps, s6.6 step 7 FY folder creation).
// Covers RUN-043, RUN-044, RUN-046, RUN-084, RUN-085, RUN-086 and the shared-deadline /
// later-pass MISSED-on-budget behaviour of one occurrence.

// bdHardKillGrace is HardKillGrace. 07 s6.4 uses the name only; the value 30 min comes from
// GO_ARCHITECTURE_V3 (R3). The test relies on it only to place the step-cap boundary.
const bdHardKillGrace = 30 * time.Minute

// bdT0 is the fake start time of every budget test (Sunday 29 Nov 2026, FY26-27).
var bdT0 = time.Date(2026, time.November, 29, 10, 0, 0, 0, time.UTC)

// bdStep is one Tool.Run call seen by bdTool.
type bdStep struct {
	Name  string
	Limit time.Duration
	Args  []string
}

// bdTool wraps stepFakeTool. Before a named step returns it can advance the fake clock
// (simulating rclone time spent in that step), and the first call of failOnce returns a Go
// error (a FAILED pass, not a retry). Every call is recorded in steps.
type bdTool struct {
	inner    *stepFakeTool
	clk      *fakeclock.Clock
	advance  map[string]time.Duration // applied once, when the named step starts
	failOnce string
	failed   bool
	steps    []bdStep
}

func (b *bdTool) CheckVersion(ctx context.Context, dir string) (string, string) {
	return b.inner.CheckVersion(ctx, dir)
}

func (b *bdTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	b.steps = append(b.steps, bdStep{Name: req.Step, Limit: req.Limit, Args: req.Args})
	if d, ok := b.advance[req.Step]; ok {
		delete(b.advance, req.Step)
		b.clk.Advance(d)
	}
	if req.Step == b.failOnce && !b.failed {
		b.failed = true
		return rclone.Result{}, errors.New("injected transfer failure")
	}
	return b.inner.Run(ctx, req)
}

// first returns the first recorded call of step.
func (b *bdTool) first(step string) (bdStep, bool) {
	for _, s := range b.steps {
		if s.Name == step {
			return s, true
		}
	}
	return bdStep{}, false
}

// count returns how many calls of step were recorded.
func (b *bdTool) count(step string) int {
	n := 0
	for _, s := range b.steps {
		if s.Name == step {
			n++
		}
	}
	return n
}

// lastMaxDuration returns the --max-duration value of the last transfer call, or "" if none.
func (b *bdTool) lastMaxDuration() string {
	for i := len(b.steps) - 1; i >= 0; i-- {
		if b.steps[i].Name != "transfer" {
			continue
		}
		args := b.steps[i].Args
		for j := 0; j+1 < len(args); j++ {
			if args[j] == "--max-duration" {
				return args[j+1]
			}
		}
		return ""
	}
	return ""
}

// bdGuardTool answers the cloud guard path for an adopted target "m1" with a non-empty source
// and a non-empty destination, a dry run that copies one file and no deletes, and a clean check.
func bdGuardTool() *stepFakeTool {
	return &stepFakeTool{
		probeStdout:  `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`,
		markerStdout: `{"marker_id":"m1"}`,
		sizeStdout:   `{"count":5,"bytes":500}`,
		dryCopies:    1,
		dryBytes:     1000,
		checkExit:    0,
	}
}

// bdSource returns a temp source folder with doc.txt at its root and in each named folder.
func bdSource(t *testing.T, folders ...string) string {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "doc.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	for _, name := range folders {
		dir := filepath.Join(src, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "doc.txt"), []byte("hi"), 0o644); err != nil {
			t.Fatalf("write %s: %v", dir, err)
		}
	}
	return src
}

// bdRunner builds a guarded runner whose only target is cloud, with the fake clock at bdT0.
// The tool's clock is set here so bdTool can advance the same clock the runner reads.
func bdRunner(t *testing.T, tool *bdTool, src, mode string) (*runner.Runner, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: bdT0})
	tool.clk = env.Clock
	cfg := config.Default()
	cfg.Source.Mode = mode
	cfg.Source.Path = src
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 100
	r, err := runner.New(runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         withLog(tool),
		Targets:      map[string]target.Target{"cloud": realStubTarget{name: "cloud"}},
		Notify:       &fakeNotifier{},
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		BootID:       "b1",
		PID:          1,
		EnableGuards: true,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID("cloud"), "m1"); err != nil {
		t.Fatalf("adopt marker: %v", err)
	}
	return r, env
}

// bdWrite writes one scheduled cloud backup occurrence with the given passes and one caller
// deadline. The deadline is the occurrence's shared deadline_at (07 s6.1). It returns the
// written rows in id order.
func bdWrite(t *testing.T, r *runner.Runner, env *tempenv.Env, deadline time.Time, passes ...runner.PassSpec) []store.Run {
	t.Helper()
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{
			Job:          "backup",
			Target:       "cloud",
			ScheduledFor: bdT0,
			Trigger:      "scheduled",
			Passes:       passes,
			DeadlineAt:   &deadline,
			EnqueuedAt:   bdT0,
		})
		return err
	}); err != nil {
		t.Fatalf("WriteOccurrence: %v", err)
	}
	rows := make([]store.Run, 0, len(res.RowIDs))
	for _, id := range res.RowIDs {
		rows = append(rows, nasPassRow(t, env, id))
	}
	return rows
}

// bdExec runs one QUEUED row synchronously through the runner.
func bdExec(r *runner.Runner, row store.Run) {
	r.ExecuteRowForTest(context.Background(), row)
}

// bdWantMissedBudget asserts the row is MISSED with StatusReason budget and fault AAM-RUN-03.
func bdWantMissedBudget(t *testing.T, row store.Run) {
	t.Helper()
	if row.Status != string(status.Missed) {
		t.Fatalf("status = %s (reason %v, fault %v), want MISSED", row.Status, bdPtr(row.StatusReason), bdPtr(row.FaultCode))
	}
	if row.StatusReason == nil || *row.StatusReason != "budget" {
		t.Fatalf("status_reason = %v, want budget", bdPtr(row.StatusReason))
	}
	if row.FaultCode == nil || *row.FaultCode != faults.CodeRUN03 {
		t.Fatalf("fault = %v, want %s", bdPtr(row.FaultCode), faults.CodeRUN03)
	}
}

func bdPtr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// bdFYs returns the names of the current, previous and next FY at bdT0.
func bdFYs() (cur, prev, next string) {
	f := fy.Of(bdT0)
	return f.Name(), f.Prev().Name(), f.Next().Name()
}

// RUN-043: no time at transfer start. The guards phase ends with exactly BudgetMinRemaining left,
// so the pass is MISSED/budget in phase guards with no transfer call. One second more runs. (The dry
// run and its plan phase are gone, P43; the size step is the last timed step before the transfer.)
func TestRUN043_NoTimeAtTransferStartIsMissedBudget(t *testing.T) {
	t.Run("60 s left at transfer start is MISSED budget, no transfer", func(t *testing.T) {
		// Deadline 5 min after bdT0; the size step takes 4 min, leaving 60 s.
		tool := &bdTool{inner: bdGuardTool(), advance: map[string]time.Duration{"size": 4 * time.Minute}}
		r, env := bdRunner(t, tool, bdSource(t), "whole_drive")
		rows := bdWrite(t, r, env, bdT0.Add(5*time.Minute), runner.PassSpec{Order: 0})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		bdWantMissedBudget(t, row)
		if row.Phase != "guards" {
			t.Fatalf("phase = %q, want guards", row.Phase)
		}
		if n := tool.count("transfer"); n != 0 {
			t.Fatalf("transfer calls = %d, want 0 (no time at transfer start)", n)
		}
		if row.EndedAt == nil {
			t.Fatalf("ended_at not set on MISSED row")
		}
	})

	t.Run("61 s left at transfer start runs with max-duration 61s", func(t *testing.T) {
		tool := &bdTool{inner: bdGuardTool(), advance: map[string]time.Duration{"size": 239 * time.Second}}
		r, env := bdRunner(t, tool, bdSource(t), "whole_drive")
		rows := bdWrite(t, r, env, bdT0.Add(5*time.Minute), runner.PassSpec{Order: 0})
		bdExec(r, rows[0])

		if n := tool.count("transfer"); n != 1 {
			t.Fatalf("transfer calls = %d, want 1", n)
		}
		if got := tool.lastMaxDuration(); got != "61s" {
			t.Fatalf("--max-duration = %q, want 61s", got)
		}
		if row := nasPassRow(t, env, rows[0].ID); row.Status == string(status.Missed) {
			t.Fatalf("status = MISSED with 61 s left, want the pass to run")
		}
	})
}

// RUN-044: step caps. Every step before transfer is capped at min(own limit,
// deadline_at + HardKillGrace - now); a cap <= 0 before a step starts is MISSED/budget.
func TestRUN044_StepCapFromDeadlinePlusGrace(t *testing.T) {
	t.Run("cap is deadline plus grace minus now (10 min)", func(t *testing.T) {
		// Deadline 30 min after bdT0. The probe runs 50 min, so at the size step
		// deadline + grace - now = 60 - 50 = 10 min, which is below StepLimitSize (60 min).
		deadline := bdT0.Add(30 * time.Minute)
		tool := &bdTool{inner: bdGuardTool(), advance: map[string]time.Duration{
			"probe": deadline.Add(bdHardKillGrace - 10*time.Minute).Sub(bdT0),
		}}
		r, env := bdRunner(t, tool, bdSource(t), "whole_drive")
		rows := bdWrite(t, r, env, deadline, runner.PassSpec{Order: 0})
		bdExec(r, rows[0])

		size, ok := tool.first("size")
		if !ok {
			t.Fatalf("size not called; steps=%v", tool.steps)
		}
		if size.Limit != 10*time.Minute {
			t.Fatalf("size limit = %v, want 10m0s", size.Limit)
		}
	})

	t.Run("own limit StepLimitSize wins when the budget is large", func(t *testing.T) {
		deadline := bdT0.Add(10 * time.Hour)
		tool := &bdTool{inner: bdGuardTool()}
		r, env := bdRunner(t, tool, bdSource(t), "whole_drive")
		rows := bdWrite(t, r, env, deadline, runner.PassSpec{Order: 0})
		bdExec(r, rows[0])

		size, ok := tool.first("size")
		if !ok {
			t.Fatalf("size not called; steps=%v", tool.steps)
		}
		if size.Limit != rclone.StepLimitSize {
			t.Fatalf("size limit = %v, want StepLimitSize %v", size.Limit, rclone.StepLimitSize)
		}
	})

	t.Run("cap zero before the next step is MISSED budget and the step is not called", func(t *testing.T) {
		// The probe runs until deadline + grace: the next step has a cap of 0.
		deadline := bdT0.Add(30 * time.Minute)
		tool := &bdTool{inner: bdGuardTool(), advance: map[string]time.Duration{
			"probe": deadline.Add(bdHardKillGrace).Sub(bdT0),
		}}
		r, env := bdRunner(t, tool, bdSource(t), "whole_drive")
		rows := bdWrite(t, r, env, deadline, runner.PassSpec{Order: 0})
		bdExec(r, rows[0])

		if len(tool.steps) != 1 || tool.steps[0].Name != "probe" {
			t.Fatalf("steps after cap 0 = %v, want only probe", tool.steps)
		}
		bdWantMissedBudget(t, nasPassRow(t, env, rows[0].ID))
	})
}

// RUN-046: a failed pass does not stop the next pass of the same occurrence. Pass 0 FAILED,
// pass 1 runs. The passes share one deadline_at, so the last pass's --max-duration is all that is
// left after the first pass's size step used 100 s.
func TestRUN046_FailedPassDoesNotStopNextPass(t *testing.T) {
	cur, prev, _ := bdFYs()
	deadline := bdT0.Add(2 * time.Hour)
	tool := &bdTool{
		inner:    bdGuardTool(),
		failOnce: "transfer",
		advance:  map[string]time.Duration{"size": 100 * time.Second},
	}
	r, env := bdRunner(t, tool, bdSource(t, cur, prev), "fy")
	rows := bdWrite(t, r, env, deadline,
		runner.PassSpec{FY: cur, Order: 0},
		runner.PassSpec{FY: prev, Order: 1},
	)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].DeadlineAt == nil || rows[1].DeadlineAt == nil || !rows[0].DeadlineAt.Equal(*rows[1].DeadlineAt) {
		t.Fatalf("passes do not share one deadline_at: %v vs %v", rows[0].DeadlineAt, rows[1].DeadlineAt)
	}

	bdExec(r, rows[0])
	bdExec(r, rows[1])

	// The run's order alternates by night (FY-11): the first pass in that order fails, the second runs.
	ordered := rowsInRunOrder(rows)
	if got := nasPassRow(t, env, ordered[0].ID).Status; got != string(status.Failed) {
		t.Fatalf("first pass status = %s, want FAILED", got)
	}
	second := nasPassRow(t, env, ordered[1].ID)
	if second.StartedAt == nil || second.Status == string(status.Missed) {
		t.Fatalf("pass 1 did not run: status=%s started=%v", second.Status, second.StartedAt)
	}
	if n := tool.count("transfer"); n != 2 {
		t.Fatalf("transfer calls = %d, want 2 (pass 0 failed, pass 1 ran)", n)
	}
	if got := tool.lastMaxDuration(); got != "7100s" {
		t.Fatalf("pass 1 --max-duration = %q, want 7100s (shared deadline minus 100 s)", got)
	}
}

// Shared budget, later pass: pass 0's transfer leaves 40 s of the shared deadline. Pass 1's
// remaining budget is below BudgetMinRemaining, so it is written MISSED/budget and not run.
func TestBudget_LaterPassBelowMinimumIsMissedNotRun(t *testing.T) {
	cur, prev, _ := bdFYs()
	deadline := bdT0.Add(2 * time.Hour)
	tool := &bdTool{
		inner: bdGuardTool(),
		// The transfer of pass 0 starts with 7200 s left and ends at deadline - 40 s.
		advance: map[string]time.Duration{"transfer": 7160 * time.Second},
	}
	r, env := bdRunner(t, tool, bdSource(t, cur, prev), "fy")
	rows := bdWrite(t, r, env, deadline,
		runner.PassSpec{FY: cur, Order: 0},
		runner.PassSpec{FY: prev, Order: 1},
	)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}

	ordered := rowsInRunOrder(rows)
	bdExec(r, ordered[0])
	// The first of two passes gets half the time left (FY-11 time share).
	if got := tool.lastMaxDuration(); got != "3600s" {
		t.Fatalf("first pass --max-duration = %q, want 3600s", got)
	}
	before := len(tool.steps)

	bdExec(r, ordered[1])

	if len(tool.steps) != before {
		t.Fatalf("second pass made rclone calls %v, want none", tool.steps[before:])
	}
	row := nasPassRow(t, env, ordered[1].ID)
	bdWantMissedBudget(t, row)
	if row.StartedAt != nil || row.Phase != "" {
		t.Fatalf("MISSED budget before any phase: started=%v phase=%q, want NULL and empty", row.StartedAt, row.Phase)
	}
}

// RUN-084: the next pass (order 2) creates a missing FY folder with README_FY.txt under the
// existing source folder. The new folder is empty and the destination is empty, so G1 gives
// nothing_to_do: SUCCESS with no dry run and no transfer.
func TestRUN084_NextPassCreatesFYFolderThenNothingToDo(t *testing.T) {
	_, _, next := bdFYs()
	tool := &bdTool{inner: bdGuardTool()}
	tool.inner.sizeStdout = `{"count":0,"bytes":0}`
	src := bdSource(t)
	r, env := bdRunner(t, tool, src, "fy")
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: next, Order: 2})
	bdExec(r, rows[0])

	folder := filepath.Join(src, next)
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		t.Fatalf("FY folder %s not created: %v", folder, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "README_FY.txt")); err != nil {
		t.Fatalf("README_FY.txt not created: %v", err)
	}
	row := nasPassRow(t, env, rows[0].ID)
	if row.Status != string(status.Success) {
		t.Fatalf("status = %s (fault %v), want SUCCESS", row.Status, bdPtr(row.FaultCode))
	}
	if row.StatusReason == nil || *row.StatusReason != "nothing_to_do" {
		t.Fatalf("status_reason = %v, want nothing_to_do", bdPtr(row.StatusReason))
	}
	if tool.count("transfer") != 0 {
		t.Fatalf("nothing_to_do ran a transfer: steps=%v", tool.steps)
	}
}

// RUN-085: the previous FY folder (order 1) is never created. A missing one is FAILED AAM-SRC-01.
func TestRUN085_PrevFYFolderMissingIsFailedNotCreated(t *testing.T) {
	_, prev, _ := bdFYs()
	tool := &bdTool{inner: bdGuardTool()}
	src := bdSource(t)
	r, env := bdRunner(t, tool, src, "fy")
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
	bdExec(r, rows[0])

	if _, err := os.Stat(filepath.Join(src, prev)); !os.IsNotExist(err) {
		t.Fatalf("previous FY folder was created (stat err %v), want it left missing", err)
	}
	row := nasPassRow(t, env, rows[0].ID)
	if row.Status != string(status.Failed) {
		t.Fatalf("status = %s, want FAILED", row.Status)
	}
	if row.FaultCode == nil || *row.FaultCode != faults.CodeSRC01 {
		t.Fatalf("fault = %v, want %s", bdPtr(row.FaultCode), faults.CodeSRC01)
	}
	if tool.count("transfer") != 0 {
		t.Fatalf("transfer ran after a missing source folder")
	}
}

// RUN-086: the FY folder cannot be created, so the pass is FAILED AAM-SRC-04 before any walk.
// The parent is a regular file, a real OS refusal that makes the create fail in the same way
// as a denied parent ACL (ACL denial is not simulated on Windows).
func TestRUN086_FYFolderCreateFailureIsFailedSRC04(t *testing.T) {
	cur, _, _ := bdFYs()
	parent := filepath.Join(t.TempDir(), "source-parent-is-a-file")
	if err := os.WriteFile(parent, []byte("x"), 0o644); err != nil {
		t.Fatalf("write parent file: %v", err)
	}
	tool := &bdTool{inner: bdGuardTool()}
	r, env := bdRunner(t, tool, parent, "fy")
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
	bdExec(r, rows[0])

	row := nasPassRow(t, env, rows[0].ID)
	if row.Status != string(status.Failed) {
		t.Fatalf("status = %s, want FAILED", row.Status)
	}
	if row.FaultCode == nil || *row.FaultCode != faults.CodeSRC04 {
		t.Fatalf("fault = %v, want %s", bdPtr(row.FaultCode), faults.CodeSRC04)
	}
	if tool.count("transfer") != 0 {
		t.Fatalf("transfer ran after a failed folder create")
	}
}
