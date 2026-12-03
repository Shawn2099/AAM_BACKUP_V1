package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/tempenv"
)

// M4-C11 (spec 07 s6.8.6 step 4 FY retirement in the terminal tx, spec 05 s6.6 OnGoodRun,
// spec 07 s6.10 continuation with MISSED budget). Covers RUN-162, RUN-163, RUN-164, RUN-204,
// RUN-290 and RUN-292.
//
// Red by design where the behaviour is not wired yet: the runner does not call fy.OnGoodRun and
// does not put Change.Writes into the terminal tx (grep for OnGoodRun in core/runner is empty).
// Every assertion that needs the retirement fails with a t.Fatalf/t.Errorf on the stored value,
// never with a compile error. The helpers of multipass_test.go, budget_test.go, firstupload_test.go
// and nas_pass_test.go are reused unchanged.

// fsCloudBlip is a cloud transfer that exits 1 with a network line classified as AAM-CLD-01
// (retryable): the one transport blip of RUN-292.
func fsCloudBlip() rclone.Result {
	return rclone.Result{
		Exit:        1,
		StderrLines: []string{"read tcp 10.0.0.1:443: connection reset by peer"},
		Stats:       &rclone.Stats{Transfers: 0},
	}
}

// fsTransfer is a cloud transfer with the given exit code and one copied file.
func fsTransfer(exit int) rclone.Result {
	return rclone.Result{
		Exit:    exit,
		Stats:   &rclone.Stats{Transfers: 1, Bytes: 100},
		Summary: rclone.Summary{CopiedCount: 1},
	}
}

// fsTool is the rclone runner of the FY-state tests. Every call is recorded in steps. A transfer
// call takes the next queued result when one is left; otherwise it falls through to inner, whose
// transfer exits 0. advance moves the fake clock once, when the named step starts.
type fsTool struct {
	inner     *stepFakeTool
	clk       *fakeclock.Clock
	advance   map[string]time.Duration
	transfers []rclone.Result
	steps     []bdStep
}

func (f *fsTool) CheckVersion(ctx context.Context, dir string) (string, string) {
	return f.inner.CheckVersion(ctx, dir)
}

func (f *fsTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	f.steps = append(f.steps, bdStep{Name: req.Step, Limit: req.Limit, Args: req.Args})
	if d, ok := f.advance[req.Step]; ok {
		delete(f.advance, req.Step)
		f.clk.Advance(d)
	}
	if req.Step == "transfer" && len(f.transfers) > 0 {
		res := f.transfers[0]
		f.transfers = f.transfers[1:]
		res.Step = "transfer"
		return res, nil
	}
	return f.inner.Run(ctx, req)
}

// count returns how many calls of step were recorded.
func (f *fsTool) count(step string) int {
	n := 0
	for _, s := range f.steps {
		if s.Name == step {
			n++
		}
	}
	return n
}

// fsNotifier records the RunEndInfo of every OnRunEnd call by run id.
type fsNotifier struct {
	ended map[int64]notify.RunEndInfo
}

func (f *fsNotifier) OnRunEnd(_ context.Context, r store.Run, info notify.RunEndInfo) error {
	f.ended[r.ID] = info
	return nil
}
func (f *fsNotifier) Raise(context.Context, notify.Event) error { return nil }
func (f *fsNotifier) CloseKey(context.Context, string, string) error {
	return nil
}
func (f *fsNotifier) CloseFor(context.Context, string, string, []string, string) ([]string, error) {
	return nil, nil
}
func (f *fsNotifier) Flush(context.Context) error           { return nil }
func (f *fsNotifier) Ping(context.Context, notify.PingKind) {}

// fsRunner builds a fy-mode guarded runner for the cloud target on the fake clock bdT0 and
// returns its RunEndInfo recorder. The cloud marker is adopted so the guards pass.
func fsRunner(t *testing.T, tool *fsTool, src string) (*runner.Runner, *tempenv.Env, *fsNotifier) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: bdT0})
	tool.clk = env.Clock
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = src
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 100
	ntf := &fsNotifier{ended: map[int64]notify.RunEndInfo{}}
	r, err := runner.New(runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         withLog(tool),
		Targets:      map[string]target.Target{mpTarget: realStubTarget{name: mpTarget}},
		Notify:       ntf,
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		BootID:       "b1",
		PID:          1,
		EnableGuards: true,
		// Phase B: a candidate the program cannot open at the source is skipped by the rerun.
		ProbeSource: func(string, string, bool) (bool, string) { return false, "locked" },
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(mpTarget), "m1"); err != nil {
		t.Fatalf("adopt marker: %v", err)
	}
	return r, env, ntf
}

// fsSetBaseline writes baseline_since for the cloud target (spec 07 s6.10.1).
func fsSetBaseline(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince(mpTarget), at)
	}); err != nil {
		t.Fatalf("set baseline: %v", err)
	}
}

// fsWantRetired asserts the previous FY is retired by the good run of row id: fy_state retired,
// fy_retired_at equal to the terminal time (the fake clock does not move during the pass) and
// RunEndInfo.RetiredFY naming the previous FY (spec 05 s6.6 step 3, 07 s6.8.6 step 4).
func fsWantRetired(t *testing.T, env *tempenv.Env, ntf *fsNotifier, id int64) {
	t.Helper()
	if v, _ := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY)); v != "retired" {
		t.Fatalf("fy_state = %q, want retired after a good previous-FY pass", v)
	}
	if got := mpGetStamp(t, env, store.KeyFYRetiredAt(mpTarget, mpPrevFY)); !got.Equal(bdT0) {
		t.Fatalf("fy_retired_at = %s, want %s (terminal time of the good run)", got, bdT0)
	}
	if info := ntf.ended[id]; info.RetiredFY != mpPrevFY {
		t.Fatalf("RunEndInfo.RetiredFY = %q, want %q", info.RetiredFY, mpPrevFY)
	}
}

// fsWantUnchanged asserts a non-good pass or another pass left the previous FY alone: fy_state is
// wantState, no fy_retired_at was written and RunEndInfo.RetiredFY is empty.
func fsWantUnchanged(t *testing.T, env *tempenv.Env, ntf *fsNotifier, id int64, wantState string) {
	t.Helper()
	v, ok := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY))
	if !ok || v != wantState {
		t.Fatalf("fy_state = %q (set=%v), want %q unchanged", v, ok, wantState)
	}
	if _, ok := mpGetSetting(t, env, store.KeyFYRetiredAt(mpTarget, mpPrevFY)); ok {
		t.Fatalf("fy_retired_at written, want none")
	}
	if info := ntf.ended[id]; info.RetiredFY != "" {
		t.Fatalf("RunEndInfo.RetiredFY = %q, want empty", info.RetiredFY)
	}
}

// RUN-162: a previous-FY pass (order 1) that ends SUCCESS, started at or after fy_active_since with
// a valid clock, retires the FY in the same terminal tx: fy_state retired, fy_retired_at set and
// RunEnd.RetiredFY naming the FY.
func TestRUN162_PrevFYGoodRunRetiresPrevFY(t *testing.T) {
	cur, prev, _ := bdFYs()
	tool := &fsTool{inner: bdGuardTool()}
	r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
	mpSeed(t, env, mpStored("active", ""))
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
	bdExec(r, rows[0])

	row := nasPassRow(t, env, rows[0].ID)
	if row.Status != string(status.Success) {
		t.Fatalf("precondition: status = %s (reason %v, fault %v), want SUCCESS",
			row.Status, bdPtr(row.StatusReason), bdPtr(row.FaultCode))
	}
	fsWantRetired(t, env, ntf, rows[0].ID)
}

// RUN-163: the previous FY is not retired by a pass that is not a qualifying good run. Each case
// is a regression guard: the state must stay as it was. The ForwardSuspect case is skipped (see
// its comment).
func TestRUN163_PrevFYNotRetiredWithoutQualifyingGoodRun(t *testing.T) {
	cur, prev, _ := bdFYs()

	t.Run("started_before_active_since", func(t *testing.T) {
		tool := &fsTool{inner: bdGuardTool(), transfers: []rclone.Result{fsTransfer(0)}}
		r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
		kv := mpStored("active", "")
		// The pass starts at bdT0; the FY was (re)activated one hour later (E-07).
		kv[store.KeyFYActiveSince(mpTarget, mpPrevFY)] = bdT0.Add(time.Hour).Format(time.RFC3339)
		mpSeed(t, env, kv)
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Success) {
			t.Fatalf("precondition: status = %s, want SUCCESS", row.Status)
		}
		fsWantUnchanged(t, env, ntf, rows[0].ID, "active")
	})

	t.Run("partial_pass", func(t *testing.T) {
		tool := &fsTool{inner: bdGuardTool(), transfers: []rclone.Result{fsTransfer(10)}}
		r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Partial) {
			t.Fatalf("precondition: status = %s, want PARTIAL", row.Status)
		}
		fsWantUnchanged(t, env, ntf, rows[0].ID, "active")
	})

	// R5: a SKIPPED_FILES pass is good but left files out, so it must not retire the previous FY
	// (ARCHITECTURE s13: only SUCCESS is final).
	t.Run("skipped_files_pass", func(t *testing.T) {
		skipped := rclone.Result{
			Exit:  1,
			Stats: &rclone.Stats{Transfers: 1, Bytes: 100, Errors: 1},
			Summary: rclone.Summary{
				CopiedCount: 1, FinalErrorCount: 1, FinalNonLockedCount: 0,
				LockedPaths: []string{"Ledger.xlsx"},
			},
		}
		tool := &fsTool{inner: bdGuardTool(), transfers: []rclone.Result{skipped}}
		r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.SkippedFiles) {
			t.Fatalf("precondition: status = %s (fault %v), want SKIPPED_FILES", row.Status, bdPtr(row.FaultCode))
		}
		fsWantUnchanged(t, env, ntf, rows[0].ID, "active")
	})

	t.Run("failed_pass", func(t *testing.T) {
		tool := &fsTool{inner: bdGuardTool(), transfers: []rclone.Result{fsTransfer(2)}}
		r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if status.IsGood("backup", status.Status(row.Status)) {
			t.Fatalf("precondition: status = %s, want a non-good status", row.Status)
		}
		fsWantUnchanged(t, env, ntf, rows[0].ID, "active")
	})

	t.Run("current_fy_pass_writes_nothing", func(t *testing.T) {
		tool := &fsTool{inner: bdGuardTool()}
		r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Success) {
			t.Fatalf("precondition: status = %s, want SUCCESS", row.Status)
		}
		fsWantUnchanged(t, env, ntf, rows[0].ID, "active")
	})

	t.Run("forward_suspect", func(t *testing.T) {
		// Not runnable yet: the runner never calls clockcheck (D-076 leaves the FY clock gate
		// open, M4-C16), so there is no seam that makes a pass forward-suspect. Once the gate is
		// wired, a ForwardSuspect clock must leave the state active after a SUCCESS pass.
		t.Skip("ForwardSuspect needs the FY clock gate (D-076, M4-C16); no injection seam yet")
	})
}

// RUN-164: a previous-FY pass queued while the FY was active, then fy_state set to held by
// maintenance before the pass runs, ends SUCCESS: the FY is retired (spec 05 s6.6 applies from
// held, F01/F02).
func TestRUN164_HeldThenGoodQueuedRowRetires(t *testing.T) {
	cur, prev, _ := bdFYs()
	tool := &fsTool{inner: bdGuardTool()}
	r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
	mpSeed(t, env, mpStored("active", ""))
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})

	mpSeed(t, env, mpStored("held", ""))
	if v, _ := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY)); v != "held" {
		t.Fatalf("precondition: fy_state = %q, want held", v)
	}
	bdExec(r, rows[0])

	row := nasPassRow(t, env, rows[0].ID)
	if row.Status != string(status.Success) {
		t.Fatalf("precondition: status = %s (fault %v), want SUCCESS", row.Status, bdPtr(row.FaultCode))
	}
	fsWantRetired(t, env, ntf, rows[0].ID)
}

// RUN-204: the first pass of the occurrence ends PARTIAL first_upload (quiet, P76) and the second
// (previous FY) pass is MISSED budget. The first-upload session is gone (P58): no continuation
// occurrence is queued; the next scheduled night continues the upload.
func TestRUN204_FirstUploadQueuesNoContinuation(t *testing.T) {
	cur, prev, _ := bdFYs()
	tool := &fsTool{
		inner: bdGuardTool(),
		// The first transfer leaves 40 s of the shared 2 h deadline, so the second pass is below
		// BudgetMinRemaining at its head check.
		advance:   map[string]time.Duration{"transfer": 7160 * time.Second},
		transfers: []rclone.Result{fsTransfer(10)},
	}
	r, env, _ := fsRunner(t, tool, bdSource(t, cur, prev))
	fsSetBaseline(t, env, bdT0.Add(-24*time.Hour))
	mpSeed(t, env, mpStored("active", ""))
	ctx := context.Background()
	var res runner.OccurrenceResult
	deadline := bdT0.Add(2 * time.Hour)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{
			Job:          "backup",
			Target:       mpTarget,
			ScheduledFor: bdT0,
			Trigger:      "scheduled",
			Passes: []runner.PassSpec{
				{FY: cur, Order: 0},
				{FY: prev, Order: 1},
			},
			DeadlineAt: &deadline,
			EnqueuedAt: bdT0,
		})
		return err
	}); err != nil {
		t.Fatalf("WriteOccurrence: %v", err)
	}
	rows := make([]store.Run, 0, len(res.RowIDs))
	for _, id := range res.RowIDs {
		rows = append(rows, nasPassRow(t, env, id))
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}

	ordered := rowsInRunOrder(rows) // the night's alternating order (FY-11)
	bdExec(r, ordered[0])
	first := nasPassRow(t, env, ordered[0].ID)
	if first.Status != string(status.Partial) || first.StatusReason == nil || *first.StatusReason != "first_upload" {
		t.Fatalf("precondition: first pass status=%s reason=%v, want PARTIAL first_upload",
			first.Status, bdPtr(first.StatusReason))
	}
	bdExec(r, ordered[1])
	bdWantMissedBudget(t, nasPassRow(t, env, ordered[1].ID))

	job, tgt := "backup", mpTarget
	all, err := env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Target: &tgt})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("backup rows = %d, want 2 (no first_upload continuation)", len(all))
	}
	for _, rw := range all {
		if rw.Status == string(status.Queued) {
			t.Errorf("row %d QUEUED (reason %v), want no continuation", rw.ID, bdPtr(rw.Reason))
		}
	}
}

// RUN-290: a row whose fy is empty in fy mode cannot run: FAILED AAM-SYS-13 and no rclone call.
func TestRUN290_EmptyFYRowInFYModeFailsSYS13(t *testing.T) {
	cur, prev, _ := bdFYs()
	tool := &fsTool{inner: bdGuardTool()}
	r, env, _ := fsRunner(t, tool, bdSource(t, cur, prev))
	row := nasPassInsertRow(t, env, "backup", mpTarget, bdT0, nil, ptrTime(bdT0.Add(2*time.Hour)))
	if row.FY != "" {
		t.Fatalf("precondition: fy = %q, want empty", row.FY)
	}
	bdExec(r, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) {
		t.Fatalf("status = %s, want FAILED", got.Status)
	}
	if got.FaultCode == nil || *got.FaultCode != faults.CodeSYS13 {
		t.Fatalf("fault = %v, want %s", bdPtr(got.FaultCode), faults.CodeSYS13)
	}
	if n := len(tool.steps); n != 0 {
		t.Fatalf("rclone ran %d times for a row that cannot run", n)
	}
}

// ptrTime returns a pointer to t.
func ptrTime(t time.Time) *time.Time { return &t }

// RUN-292: a full night in fy mode with three cloud passes (current 0, previous 1, next 2). The
// first transfer is one transport blip (retryable AAM-CLD-01) that writes one transport retry row;
// the retry runs after the 30 min wait and succeeds. The terminal set is the table s5.1 set only,
// no row is left QUEUED or RUNNING, and the good previous-FY pass retires its FY.
func TestRUN292_FullNightThreePassesOneTransportBlip(t *testing.T) {
	cur, prev, next := bdFYs()
	inner := bdGuardTool()
	// The stub destination is empty: the new FY folder of the next pass has nothing to compare
	// (G1 would otherwise block an empty source against a non-empty destination, AAM-SRC-03).
	inner.sizeStdout = `{"count":0,"bytes":0}`
	tool := &fsTool{inner: inner, transfers: []rclone.Result{fsCloudBlip()}}
	r, env, ntf := fsRunner(t, tool, bdSource(t, cur, prev))
	mpSeed(t, env, mpStored("active", ""))
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour),
		runner.PassSpec{FY: cur, Order: 0},
		runner.PassSpec{FY: prev, Order: 1},
		runner.PassSpec{FY: next, Order: 2},
	)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}

	// The run takes the years in the night's alternating order (FY-11); the first transfer is the blip. The
	// next year's empty new folder may come first and need no transfer, so the blip row is found by status.
	ordered := rowsInRunOrder(rows)
	bdExec(r, ordered[0])
	var blip store.Run
	for _, rw := range ordered {
		if got := nasPassRow(t, env, rw.ID); got.Status == string(status.Failed) {
			blip = got
		}
	}
	if blip.Status != string(status.Failed) || blip.FaultCode == nil || *blip.FaultCode != faults.CodeCLD01 {
		t.Fatalf("precondition: current pass status=%s fault=%v, want FAILED %s",
			blip.Status, bdPtr(blip.FaultCode), faults.CodeCLD01)
	}
	bdExec(r, ordered[1])
	bdExec(r, ordered[2])

	job, tgt := "backup", mpTarget
	all, err := env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Target: &tgt})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	var retry []store.Run
	for _, rw := range all {
		if rw.Status == string(status.Queued) && rw.Reason != nil && *rw.Reason == "transport" {
			retry = append(retry, rw)
		}
	}
	if len(retry) != 1 {
		t.Fatalf("QUEUED transport retry rows = %d, want exactly 1", len(retry))
	}
	env.Clock.Advance(31 * time.Minute)
	bdExec(r, retry[0])

	ids := []int64{blip.ID, retry[0].ID}
	want := []string{string(status.Failed), string(status.Success)}
	for _, rw := range ordered {
		if rw.ID != blip.ID {
			ids = append(ids, rw.ID)
			want = append(want, string(status.Success))
		}
	}
	allowed := map[status.Status]bool{
		status.Success: true, status.SkippedFiles: true, status.Partial: true,
		status.Blocked: true, status.Failed: true, status.CheckFailed: true, status.Missed: true,
		status.Abandoned: true, status.Retired: true,
	}
	for i, id := range ids {
		got := nasPassRow(t, env, id)
		if !status.IsTerminal(status.Status(got.Status)) || !allowed[status.Status(got.Status)] {
			t.Errorf("row %d status = %s, not in the table s5.1 terminal set", id, got.Status)
		}
		if got.Status != want[i] {
			t.Errorf("row %d status = %s (reason %v, fault %v), want %s", id, got.Status, bdPtr(got.StatusReason), bdPtr(got.FaultCode), want[i])
		}
	}
	if n := len(all); n != 4 {
		t.Errorf("backup rows = %d, want 4 (three passes and one transport retry)", n)
	}
	// The previous year retires on its good pass: its own row, or the retry row when its pass took the blip.
	if blip.FY != prev {
		fsWantRetired(t, env, ntf, rows[1].ID)
		return
	}
	if v, _ := mpGetSetting(t, env, store.KeyFYState(mpTarget, mpPrevFY)); v != "retired" {
		t.Fatalf("fy_state = %q, want retired after the good retry of the previous FY", v)
	}
	good := nasPassRow(t, env, retry[0].ID)
	if got := mpGetStamp(t, env, store.KeyFYRetiredAt(mpTarget, mpPrevFY)); good.EndedAt == nil || !got.Equal(*good.EndedAt) {
		t.Fatalf("fy_retired_at = %s, want the retry's terminal time %v", got, good.EndedAt)
	}
	if info := ntf.ended[retry[0].ID]; info.RetiredFY != mpPrevFY {
		t.Fatalf("RunEndInfo.RetiredFY = %q, want %q", info.RetiredFY, mpPrevFY)
	}
}
