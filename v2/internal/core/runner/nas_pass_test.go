package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// nasPassMinFreeBytes mirrors MinFreeNASBytes (spec 07 s9): 5 GiB of headroom on the NAS.
const nasPassMinFreeBytes = int64(5) << 30

// nasPassConnectRetryWait is ConnectRetryWait (spec 07 s9): 30 s between Prepare attempts.
const nasPassConnectRetryWait = 30 * time.Second

// nasPassTarget is a runner-side fake NAS target implementing core/target.Target.
// Prepare returns prepErrs[i] on its i-th call (nil or past the end means success).
// FreeBytes returns free, or freeErr when set.
type nasPassTarget struct {
	prepErrs  []error
	prepCalls int
	free      int64
	freeErr   error
}

func (t *nasPassTarget) Name() string { return "nas" }
func (t *nasPassTarget) Kind() string { return "nas" }
func (t *nasPassTarget) Root() string { return `\\nas.invalid\aam` }

func (t *nasPassTarget) Remote(target.Pass) string { return `\\nas.invalid\aam` }
func (t *nasPassTarget) Env() []string             { return nil }
func (t *nasPassTarget) RedactValues() []string    { return nil }

func (t *nasPassTarget) Prepare(context.Context, *slog.Logger, target.PrepareOptions) error {
	i := t.prepCalls
	t.prepCalls++
	if i < len(t.prepErrs) {
		return t.prepErrs[i]
	}
	return nil
}

func (t *nasPassTarget) FreeBytes(context.Context) (int64, error) { return t.free, t.freeErr }

// VersionsDir is the NAS-only hook the runner type-asserts for the SMB --backup-dir
// (spec 07 s6.8 transfer; spec 12 owns the layout). The path is a placeholder, never touched.
func (t *nasPassTarget) VersionsDir(fy string, _ time.Time) string {
	return `\\nas.invalid\aam\_versions\` + fy
}

func (t *nasPassTarget) DestIsLocal(context.Context, string) (bool, error) { return false, nil }

func (t *nasPassTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{}, nil
}

func nasPassFault(code string, retryable bool) error {
	return &target.FaultError{Code: code, Retryable: retryable, Detail: "test fault"}
}

func nasPassSourceDir(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "doc.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	return src
}

// newNASPassRunner builds a runner whose only target is tgt (name "nas"). guards turns on the
// M2 guard path, which is needed for the NAS free-space check (spec 07 s6.6 step 6).
func newNASPassRunner(t *testing.T, tool runner.RcloneRunner, tgt target.Target, src string, guards bool) (*runner.Runner, *tempenv.Env) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	cfg.Source.Path = src
	// Floor and cap both 100: the G3 limit is 100 whatever the destination count, so the
	// allowance is exactly 100 minus the already-deleted sum (RUN-106).
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 100

	r, err := runner.New(runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         tool,
		Targets:      map[string]target.Target{"nas": tgt},
		Notify:       &fakeNotifier{},
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		Sleep:        env.Clock.Sleep,
		BootID:       "b1",
		PID:          1,
		EnableGuards: guards,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return r, env
}

// nasPassGuardTool answers the guard steps for a NAS whose marker is present and adopted
// ("m1"): probe, marker read, size 5 files / 500 bytes, dry run copying 1000 bytes, no deletes.
func nasPassGuardTool() *stepFakeTool {
	return &stepFakeTool{
		probeStdout:  `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`,
		markerStdout: `{"marker_id":"m1"}`,
		sizeStdout:   `{"count":5,"bytes":500}`,
		dryCopies:    1,
		dryBytes:     1000,
		transferExit: 0,
		checkExit:    0,
	}
}

func nasPassAdoptNAS(t *testing.T, env *tempenv.Env) {
	t.Helper()
	if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID("nas"), "m1"); err != nil {
		t.Fatalf("adopt marker: %v", err)
	}
}

func nasPassInsertRow(t *testing.T, env *tempenv.Env, job, tgtName string, scheduled time.Time, notBefore, deadline *time.Time) store.Run {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job:          job,
			Target:       tgtName,
			FY:           "",
			PassOrder:    0,
			Trigger:      "manual",
			ScheduledFor: scheduled,
			NotBefore:    notBefore,
			DeadlineAt:   deadline,
			Status:       string(status.Queued),
			AppVersion:   "test",
		})
		return err
	}); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	return nasPassRow(t, env, id)
}

func nasPassRow(t *testing.T, env *tempenv.Env, id int64) store.Run {
	t.Helper()
	row, err := env.DB.GetRun(context.Background(), id)
	if err != nil {
		t.Fatalf("get run %d: %v", id, err)
	}
	return row
}

// nasPassRetryRows returns the retry follow-up rows written for target tgtName.
func nasPassRetryRows(t *testing.T, env *tempenv.Env, tgtName string) []store.Run {
	t.Helper()
	rows, err := env.DB.ListRuns(context.Background(), store.RunFilter{Target: &tgtName})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	var out []store.Run
	for _, rw := range rows {
		if rw.Trigger == "retry" {
			out = append(out, rw)
		}
	}
	return out
}

// runNASRow runs row synchronously through the runner. While the row is blocked on the fake
// clock (a Prepare connectivity wait), it advances the clock one second at a time, so a wait of
// d on the fake clock costs exactly d of advancement. It returns the total fake time advanced.
// A 15 s real-time cap stops a row that waits on a real timer instead; the caller then fails on
// its assertions rather than hanging.
func runNASRow(t *testing.T, r *runner.Runner, env *tempenv.Env, row store.Run) time.Duration {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.ExecuteRowForTest(ctx, row)
	}()
	var elapsed time.Duration
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return elapsed
		case <-tick.C:
			if env.Clock.Pending() > 0 {
				env.Clock.Advance(time.Second)
				elapsed += time.Second
			}
		}
	}
}

func nasPassWaitStatus(t *testing.T, env *tempenv.Env, id int64, want string) store.Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		row := nasPassRow(t, env, id)
		if row.Status == want {
			return row
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %d: status=%s phase=%s started=%v, want %s", id, row.Status, row.Phase, row.StartedAt, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// RUN-005: a backup occurrence written while the target is in first-upload state gets the
// first-upload budget (scheduled + 10 h) and detail.first_upload.session 1.
func TestRUN005_DeadlineFirstUploadNAS(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	r, env := newNASPassRunner(t, &stepFakeTool{}, tgt, src, false)

	// First-upload state: baseline_since set and no good backup since then (spec 07 s6.10.1).
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("nas"), env.Clock.Now().Add(-24*time.Hour))
	}); err != nil {
		t.Fatalf("set baseline: %v", err)
	}

	res, err := r.Enqueue(ctx, runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if len(res) != 1 || len(res[0].RowIDs) != 1 {
		t.Fatalf("occurrence rows = %+v, want one backup row", res)
	}
	row := nasPassRow(t, env, res[0].RowIDs[0])

	if row.DeadlineAt == nil {
		t.Fatalf("deadline_at is NULL, want scheduled_for + 10 h")
	}
	if got := row.DeadlineAt.Sub(row.ScheduledFor); got != 10*time.Hour {
		t.Fatalf("deadline - scheduled = %s, want 10h0m0s", got)
	}

	var detail struct {
		FirstUpload struct {
			Session int `json:"session"`
		} `json:"first_upload"`
	}
	if err := json.Unmarshal([]byte(row.DetailJSON), &detail); err != nil {
		t.Fatalf("detail json %q: %v", row.DetailJSON, err)
	}
	if detail.FirstUpload.Session != 1 {
		t.Fatalf("detail.first_upload.session = %d, want 1 (detail=%s)", detail.FirstUpload.Session, row.DetailJSON)
	}
}

// RUN-021: a QUEUED row with a future not_before is skipped while other rows run, and runs
// once the fake time passes not_before. Rows 1, 2 and 4 are runnable; row 3 waits 30 min.
func TestRUN021_NotBeforeSkip(t *testing.T) {
	src := nasPassSourceDir(t)
	r, env := newNASPassRunner(t, &stepFakeTool{}, &nasPassTarget{}, src, false)
	now := env.Clock.Now()
	nb := now.Add(30 * time.Minute)

	// Light (non-backup) rows: they complete without a transfer, so the only gate is not_before.
	row1 := nasPassInsertRow(t, env, "maintenance", "", now, nil, nil)
	row2 := nasPassInsertRow(t, env, "maintenance", "", now, nil, nil)
	row3 := nasPassInsertRow(t, env, "maintenance", "", now, &nb, nil)
	row4 := nasPassInsertRow(t, env, "maintenance", "", now, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = r.Run(ctx)
	}()
	defer func() {
		cancel()
		<-runDone
	}()

	for _, id := range []int64{row1.ID, row2.ID, row4.ID} {
		nasPassWaitStatus(t, env, id, string(status.Success))
	}
	// Give the worker time to look at row 3 again with the fake time before not_before.
	time.Sleep(200 * time.Millisecond)
	got := nasPassRow(t, env, row3.ID)
	if got.Status != string(status.Queued) || got.StartedAt != nil {
		t.Fatalf("row 3 before not_before: status=%s started=%v, want QUEUED and not started", got.Status, got.StartedAt)
	}

	env.Clock.Advance(30 * time.Minute)
	r.Wake()
	nasPassWaitStatus(t, env, row3.ID, string(status.Success))
}

// RUN-057: Prepare fails with a retryable NAS-01 three times, then succeeds. Four attempts,
// three 30 s waits on the fake clock, and the pass continues to a transfer.
func TestRUN057_PrepareRetriesThenContinues(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{
		prepErrs: []error{
			nasPassFault(faults.CodeNAS01, true),
			nasPassFault(faults.CodeNAS01, true),
			nasPassFault(faults.CodeNAS01, true),
		},
		free: 1 << 40,
	}
	tool := &stepFakeTool{transferExit: 0}
	r, env := newNASPassRunner(t, tool, tgt, src, false)
	row := nasPassInsertRow(t, env, "backup", "nas", env.Clock.Now(), nil, nil)

	elapsed := runNASRow(t, r, env, row)

	if tgt.prepCalls != 4 {
		t.Fatalf("Prepare attempts = %d, want 4 (1 + ConnectRetries 3)", tgt.prepCalls)
	}
	if want := 3 * nasPassConnectRetryWait; elapsed != want {
		t.Fatalf("fake time spent waiting = %s, want %s (3 waits of 30 s)", elapsed, want)
	}
	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Success) {
		t.Fatalf("status=%s fault=%v detail=%s, want SUCCESS after the 4th attempt", got.Status, got.FaultCode, got.DetailJSON)
	}
	if got.FaultCode != nil {
		t.Fatalf("fault=%s on a SUCCESS row", *got.FaultCode)
	}
	if n := countCalls(tool.calls, "transfer"); n != 1 {
		t.Fatalf("transfer calls = %d, want 1 (pass continued)", n)
	}
}

// RUN-058: Prepare keeps failing with retryable NAS-01 (4 attempts in total). The row ends
// FAILED with that code and one retry row is written.
func TestRUN058_PrepareExhaustedWritesRetryRow(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{
		prepErrs: []error{
			nasPassFault(faults.CodeNAS01, true),
			nasPassFault(faults.CodeNAS01, true),
			nasPassFault(faults.CodeNAS01, true),
			nasPassFault(faults.CodeNAS01, true),
		},
		free: 1 << 40,
	}
	tool := &stepFakeTool{transferExit: 0}
	r, env := newNASPassRunner(t, tool, tgt, src, false)
	row := nasPassInsertRow(t, env, "backup", "nas", env.Clock.Now(), nil, nil)

	elapsed := runNASRow(t, r, env, row)

	if tgt.prepCalls != 4 {
		t.Fatalf("Prepare attempts = %d, want 4", tgt.prepCalls)
	}
	if want := 3 * nasPassConnectRetryWait; elapsed != want {
		t.Fatalf("fake time spent waiting = %s, want %s", elapsed, want)
	}
	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) {
		t.Fatalf("status=%s, want FAILED", got.Status)
	}
	if got.FaultCode == nil || *got.FaultCode != faults.CodeNAS01 {
		t.Fatalf("fault=%v, want %s", got.FaultCode, faults.CodeNAS01)
	}
	if n := countCalls(tool.calls, "transfer"); n != 0 {
		t.Fatalf("transfer calls = %d, want 0 after Prepare failed", n)
	}
	if retries := nasPassRetryRows(t, env, "nas"); len(retries) != 1 {
		t.Fatalf("retry rows = %d, want 1", len(retries))
	}
}

// RUN-059: a non-retryable NAS-03 (login refused) is tried once, FAILED with that code, and
// writes no retry row.
func TestRUN059_PrepareNonRetryableNoRetry(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{
		prepErrs: []error{nasPassFault(faults.CodeNAS03, false)},
		free:     1 << 40,
	}
	tool := &stepFakeTool{transferExit: 0}
	r, env := newNASPassRunner(t, tool, tgt, src, false)
	row := nasPassInsertRow(t, env, "backup", "nas", env.Clock.Now(), nil, nil)

	elapsed := runNASRow(t, r, env, row)

	if tgt.prepCalls != 1 {
		t.Fatalf("Prepare attempts = %d, want 1", tgt.prepCalls)
	}
	if elapsed != 0 {
		t.Fatalf("fake time spent waiting = %s, want 0", elapsed)
	}
	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) {
		t.Fatalf("status=%s, want FAILED", got.Status)
	}
	if got.FaultCode == nil || *got.FaultCode != faults.CodeNAS03 {
		t.Fatalf("fault=%v, want %s", got.FaultCode, faults.CodeNAS03)
	}
	if retries := nasPassRetryRows(t, env, "nas"); len(retries) != 0 {
		t.Fatalf("retry rows = %d, want 0", len(retries))
	}
}

// RUN-106: the G3 allowance of a row subtracts what earlier rows of the same occurrence and
// FY already deleted. Earlier row A finished with files_deleted 7. Earlier row B was a killed
// SYNC transfer with NULL files_deleted, so its plan max_delete 30 counts (fail-safe). already
// is 37, the limit is 100, so the allowance recorded in the row plan is 63.
func TestRUN106_AllowanceSubtractsRetriedRows(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	tool := nasPassGuardTool()
	tgt := &nasPassTarget{free: 1 << 40}
	r, env := newNASPassRunner(t, tool, tgt, src, true)
	nasPassAdoptNAS(t, env)
	scheduled := env.Clock.Now()

	// Earlier row A: SUCCESS with 7 files deleted.
	a := nasPassInsertRow(t, env, "backup", "nas", scheduled, nil, nil)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.MarkRunning(ctx, a.ID, store.RunStart{StartedAt: scheduled, BootID: "b1", PID: 1, RunDir: t.TempDir()}); err != nil {
			return err
		}
		seven := int64(7)
		return tx.Finish(ctx, a.ID, store.Terminal{Status: string(status.Success), EndedAt: scheduled, FilesDeleted: &seven})
	}); err != nil {
		t.Fatalf("seed row A: %v", err)
	}

	// Earlier row B: SYNC transfer killed before final stats (files_deleted NULL), max_delete 30.
	b := nasPassInsertRow(t, env, "backup", "nas", scheduled, nil, nil)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.MarkRunning(ctx, b.ID, store.RunStart{StartedAt: scheduled, BootID: "b1", PID: 1, RunDir: t.TempDir()}); err != nil {
			return err
		}
		if err := tx.StartTransfer(ctx, b.ID, scheduled); err != nil {
			return err
		}
		if err := tx.SetMode(ctx, b.ID, "SYNC", nil); err != nil {
			return err
		}
		if err := tx.MergeDetail(ctx, b.ID, `{"plan":{"max_delete":30}}`); err != nil {
			return err
		}
		return tx.Finish(ctx, b.ID, store.Terminal{Status: string(status.Abandoned), StatusReason: "stop", EndedAt: scheduled})
	}); err != nil {
		t.Fatalf("seed row B: %v", err)
	}

	row := nasPassInsertRow(t, env, "backup", "nas", scheduled, nil, nil)
	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	var detail struct {
		Plan struct {
			Allowance *int64 `json:"allowance"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(got.DetailJSON), &detail); err != nil {
		t.Fatalf("detail json %q: %v", got.DetailJSON, err)
	}
	if detail.Plan.Allowance == nil {
		t.Fatalf("detail.plan.allowance missing; status=%s detail=%s", got.Status, got.DetailJSON)
	}
	if *detail.Plan.Allowance != 63 {
		t.Fatalf("allowance = %d, want 63 (limit 100 - already 37)", *detail.Plan.Allowance)
	}
}

// RUN-107: the NAS free-space check fails when free < planned bytes + 5 GiB. The planned bytes
// are 1000, so the boundary is free = 1000 + 5 GiB. -1 means the space cannot be measured.
func TestRUN107_NASFreeSpaceBoundary(t *testing.T) {
	const planned = int64(1000)
	cases := []struct {
		name     string
		free     int64
		wantPass bool
	}{
		{name: "exact boundary continues", free: planned + nasPassMinFreeBytes, wantPass: true},
		{name: "one byte short fails DST-11", free: planned + nasPassMinFreeBytes - 1, wantPass: false},
		{name: "unmeasurable -1 fails DST-11", free: -1, wantPass: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := nasPassSourceDir(t)
			tool := nasPassGuardTool()
			tgt := &nasPassTarget{free: c.free}
			r, env := newNASPassRunner(t, tool, tgt, src, true)
			nasPassAdoptNAS(t, env)
			row := nasPassInsertRow(t, env, "backup", "nas", env.Clock.Now(), nil, nil)

			runNASRow(t, r, env, row)

			got := nasPassRow(t, env, row.ID)
			if c.wantPass {
				if got.Status != string(status.Success) || got.FaultCode != nil {
					t.Fatalf("status=%s fault=%s reason=%s detail=%s, want SUCCESS", got.Status, nasPassCode(got.FaultCode), nasPassCode(got.StatusReason), got.DetailJSON)
				}
				if n := countCalls(tool.calls, "transfer"); n != 1 {
					t.Fatalf("transfer calls = %d, want 1", n)
				}
				return
			}
			if got.Status != string(status.Failed) {
				t.Fatalf("status=%s, want FAILED", got.Status)
			}
			if got.FaultCode == nil || *got.FaultCode != faults.CodeDST11 {
				t.Fatalf("fault=%v, want %s", got.FaultCode, faults.CodeDST11)
			}
			if n := countCalls(tool.calls, "transfer"); n != 0 {
				t.Fatalf("transfer calls = %d, want 0 (blocked before transfer)", n)
			}
		})
	}
}

// RUN-108: FreeBytes errors, so the NAS free space cannot be measured. The row ends FAILED
// AAM-NAS-05 with no transfer, and a retry row is written (NAS-05 is retryable).
func TestRUN108_NASFreeUnmeasurableFailsWithRetry(t *testing.T) {
	src := nasPassSourceDir(t)
	tool := nasPassGuardTool()
	tgt := &nasPassTarget{freeErr: errors.New("free space query timed out")}
	r, env := newNASPassRunner(t, tool, tgt, src, true)
	nasPassAdoptNAS(t, env)
	row := nasPassInsertRow(t, env, "backup", "nas", env.Clock.Now(), nil, nil)

	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) {
		t.Fatalf("status=%s detail=%s, want FAILED", got.Status, got.DetailJSON)
	}
	if got.FaultCode == nil || *got.FaultCode != faults.CodeNAS05 {
		t.Fatalf("fault=%v, want %s", got.FaultCode, faults.CodeNAS05)
	}
	if n := countCalls(tool.calls, "transfer"); n != 0 {
		t.Fatalf("transfer calls = %d, want 0", n)
	}
	if retries := nasPassRetryRows(t, env, "nas"); len(retries) != 1 {
		t.Fatalf("retry rows = %d, want 1", len(retries))
	}
}

func countCalls(calls []string, step string) int {
	n := 0
	for _, c := range calls {
		if c == step {
			n++
		}
	}
	return n
}

func nasPassCode(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}
