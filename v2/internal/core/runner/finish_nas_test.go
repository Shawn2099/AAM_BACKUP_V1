package runner_test

import (
	"context"
	"encoding/json"
	"strings"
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
	"aam/internal/testsupport/tempenv"
)

// M3-C15: occurrence end and NAS Finish (spec 07 s6.11, spec 03 s18.14, spec 12 s3).
// Rows covered: RUN-250..256, RUN-266, RUN-291. The runner side is tested here through the public
// ExecuteRowForTest path. The shutdown decision itself (shutdown_off, not_woken_by_us, ...) belongs
// to the NAS target (spec 12 s3); these tests make the fake target return the result the real
// target would give, and check what the runner does with it: the call inputs, the flag and counter
// writes, the Raise, the CloseKey and the detail.shutdown record.

// finishNASTarget is a runner-side NAS fake. Prepare, FreeBytes and VersionsDir come from
// nasPassTarget. FinishOccurrence returns result and resultErr and records every call.
type finishNASTarget struct {
	nasPassTarget
	result    target.OccurrenceFinishResult
	resultErr error
	calls     []target.OccurrenceFinishInput
}

func (t *finishNASTarget) FinishOccurrence(_ context.Context, in target.OccurrenceFinishInput) (target.OccurrenceFinishResult, error) {
	t.calls = append(t.calls, in)
	return t.result, t.resultErr
}

var _ target.OccurrenceFinisher = (*finishNASTarget)(nil)

// finishNotifier records Raise and CloseKey on top of the no-op fakeNotifier.
type finishNotifier struct {
	fakeNotifier
	raised []notify.Event
	closed []string // "key|note"
}

func (n *finishNotifier) Raise(_ context.Context, ev notify.Event) error {
	n.raised = append(n.raised, ev)
	return nil
}

func (n *finishNotifier) CloseKey(_ context.Context, key, note string) error {
	n.closed = append(n.closed, key+"|"+note)
	return nil
}

// finishRunner builds a runner over the given targets with a recording notifier. Guards are off,
// as in RUN-190, so the NAS free-space step is not in the way.
func finishRunner(t *testing.T, tool runner.RcloneRunner, targets map[string]target.Target, src string) (*runner.Runner, *tempenv.Env, *finishNotifier) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "fy" // every row here names a year (#44: a year row does not run in whole-folder mode)
	nasRetryFYMode(t, src)
	cfg.Source.Path = src
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 100

	n := &finishNotifier{}
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    env.DB,
		Tool:     withLog(tool),
		Targets:  targets,
		Notify:   n,
		Config:   func() *config.Config { return &cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Sleep:    env.Clock.Sleep,
		BootID:   "b1",
		PID:      1,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return r, env, n
}

// finishTransportResult is a NAS transfer that fails on a transport line (retry row, RUN-190).
func finishTransportResult() rclone.Result {
	return rclone.Result{
		Exit:        1,
		StderrLines: []string{nasRetryNetPhrase},
		Stats:       &rclone.Stats{Transfers: 0},
	}
}

// finishFailResult is a NAS transfer that fails without a transport line: the row is FAILED and
// no retry row is written.
func finishFailResult() rclone.Result {
	return rclone.Result{Exit: 1, Stats: &rclone.Stats{Transfers: 0}}
}

// finishSettingValue reads a settings key ("" when absent).
func finishSettingValue(t *testing.T, env *tempenv.Env, key string) string {
	t.Helper()
	v, _, err := env.DB.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatalf("get setting %s: %v", key, err)
	}
	return v
}

// finishFailNights reads nas_shutdown_fail_nights (0 when absent).
func finishFailNights(t *testing.T, env *tempenv.Env) int {
	t.Helper()
	n, _, err := env.DB.GetInt(context.Background(), store.KeyNASShutdownFailNights)
	if err != nil {
		t.Fatalf("get %s: %v", store.KeyNASShutdownFailNights, err)
	}
	return n
}

// finishOccurrence returns the rows of the NAS backup occurrence scheduled at sched.
func finishOccurrence(t *testing.T, env *tempenv.Env, sched time.Time) []store.Run {
	t.Helper()
	rows, err := env.DB.RowsForOccurrence(context.Background(), "backup", "nas", sched)
	if err != nil {
		t.Fatalf("rows for occurrence: %v", err)
	}
	if len(rows) == 0 {
		t.Fatalf("occurrence at %s has no rows", sched)
	}
	return rows
}

// finishNewest returns the row with the highest id ("newest row" of spec 03 s18.14).
func finishNewest(rows []store.Run) store.Run {
	best := rows[0]
	for _, rw := range rows[1:] {
		if rw.ID > best.ID {
			best = rw
		}
	}
	return best
}

// finishShutdown is detail.shutdown of a row (spec 07 s6.11 step 6).
type finishShutdown struct {
	Present   bool
	Attempted bool
	Verified  bool
	Skipped   string
	Error     string
}

func finishDetailShutdown(t *testing.T, row store.Run) finishShutdown {
	t.Helper()
	if row.DetailJSON == "" {
		return finishShutdown{}
	}
	var d struct {
		Shutdown *struct {
			Attempted bool   `json:"attempted"`
			Verified  bool   `json:"verified"`
			Skipped   string `json:"skipped"`
			Error     string `json:"error"`
		} `json:"shutdown"`
	}
	if err := json.Unmarshal([]byte(row.DetailJSON), &d); err != nil {
		t.Fatalf("detail json %q: %v", row.DetailJSON, err)
	}
	if d.Shutdown == nil {
		return finishShutdown{}
	}
	return finishShutdown{
		Present:   true,
		Attempted: d.Shutdown.Attempted,
		Verified:  d.Shutdown.Verified,
		Skipped:   d.Shutdown.Skipped,
		Error:     d.Shutdown.Error,
	}
}

// finishClosedOK reports whether the shutdown incident was closed with note shutdown_ok.
func finishClosedOK(n *finishNotifier) bool {
	for _, e := range n.closed {
		if strings.Contains(e, "shutdown") && strings.HasSuffix(e, "|shutdown_ok") {
			return true
		}
	}
	return false
}

// finishRaised counts the Raise calls of AAM-NAS-06 for target nas.
func finishRaised(n *finishNotifier) int {
	c := 0
	for _, ev := range n.raised {
		if ev.Code == faults.CodeNAS06 && ev.Target == "nas" {
			c++
		}
	}
	return c
}

func finishWantCalls(t *testing.T, tgt *finishNASTarget, want int) {
	t.Helper()
	if len(tgt.calls) != want {
		t.Fatalf("FinishOccurrence calls = %d, want %d", len(tgt.calls), want)
	}
}

// RUN-250: the original pass row is FAILED and its transport retry is SUCCESS, so the occurrence
// outcome is good (spec 03 s18.1, newest row per fy). The unit name occurrenceOutcome is
// unexported; this test reaches the same rule through the runner.
func TestRUN250_OccurrenceOutcomeHealedByRetryIsAllGood(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{nasPassTarget: nasPassTarget{free: 1 << 40}}
	tool := &nasRetryTool{base: &stepFakeTool{}, transfer: finishTransportResult()}
	r, env, _ := finishRunner(t, tool, map[string]target.Target{"nas": tgt}, src)
	deadline := env.Clock.Now().Add(10 * time.Hour)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), &deadline)

	r.ExecuteRowForTest(context.Background(), row)
	retries := nasRetryTransportRows(t, env)
	if len(retries) != 1 {
		t.Fatalf("transport retry rows = %d, want 1", len(retries))
	}
	env.Clock.Advance(runner.RetryAfter)
	tool.transfer = fuGoodTool().transfer
	tool.copied = fuGoodTool().copied
	r.ExecuteRowForTest(context.Background(), retries[0])

	orig := nasPassRow(t, env, row.ID)
	if orig.Status != string(status.Failed) {
		t.Errorf("original status=%s, want FAILED (healed by the retry, not rewritten)", orig.Status)
	}
	retry := nasPassRow(t, env, retries[0].ID)
	if retry.Status != string(status.Success) {
		t.Fatalf("retry status=%s, want SUCCESS", retry.Status)
	}
	finishWantCalls(t, tgt, 1)
	if !tgt.calls[0].AllPassesGood {
		t.Errorf("AllPassesGood=false, want true (newest row per fy is SUCCESS)")
	}
	if tgt.calls[0].RetryPending {
		t.Errorf("RetryPending=true, want false (the runner calls only when no retry is pending)")
	}
}

// RUN-251: two passes of one occurrence, both good, woken by us. Finish runs once, after the last
// pass; a verified shutdown clears nas_woken_by_us, resets the fail counter, closes the shutdown
// incident with shutdown_ok and records detail.shutdown on the newest row.
func TestRUN251_NASShutdownVerified(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		result:        target.OccurrenceFinishResult{Attempted: true, Verified: true, Exit: 0},
	}
	tool := fuGoodTool()
	r, env, n := finishRunner(t, tool, map[string]target.Target{"nas": tgt}, src)
	ctx := context.Background()
	if err := env.DB.SetSetting(ctx, store.KeyNASWokenByUs, "2026-11-29T00:00:00Z"); err != nil {
		t.Fatalf("set woken: %v", err)
	}
	if err := env.DB.SetSetting(ctx, store.KeyNASShutdownFailNights, "2"); err != nil {
		t.Fatalf("set fail nights: %v", err)
	}
	sched := env.Clock.Now()
	rowA := nasRetryInsert(t, env, "FY26-27", 1, sched, nil)
	rowB := nasRetryInsert(t, env, "FY27-28", 2, sched, nil)

	// Phase B: both passes of the occurrence run as one run; Finish runs once, after the last pass.
	r.ExecuteRowForTest(ctx, rowA)
	finishWantCalls(t, tgt, 1)
	in := tgt.calls[0]
	if !in.AllPassesGood || in.RetryPending {
		t.Errorf("FinishInput AllPassesGood=%v RetryPending=%v, want true false", in.AllPassesGood, in.RetryPending)
	}
	last := nasPassRow(t, env, rowB.ID)
	if last.RunDir == nil || *last.RunDir == "" {
		t.Fatalf("last pass run_dir is empty")
	}
	if in.RunDir != *last.RunDir {
		t.Errorf("FinishInput RunDir=%q, want the last pass run_dir %q", in.RunDir, *last.RunDir)
	}

	if w := finishSettingValue(t, env, store.KeyNASWokenByUs); w != "" {
		t.Errorf("nas_woken_by_us=%q, want cleared after a verified shutdown", w)
	}
	if fn := finishFailNights(t, env); fn != 0 {
		t.Errorf("nas_shutdown_fail_nights=%d, want 0 after a verified shutdown", fn)
	}
	if !finishClosedOK(n) {
		t.Errorf("shutdown incident not closed with shutdown_ok; closed=%v", n.closed)
	}
	newest := finishNewest(finishOccurrence(t, env, sched))
	sd := finishDetailShutdown(t, newest)
	if !sd.Present || !sd.Attempted || !sd.Verified {
		t.Errorf("newest row detail.shutdown=%+v, want present attempted verified", sd)
	}
}

// RUN-252: the NAS was not woken by us (nas_woken_by_us is empty). The target still decides in Finish
// (spec 07 s6.11 step 4), and it reports no attempt. The runner must not count a failed night,
// must not close the incident as shutdown_ok, and must record attempted false.
func TestRUN252_NotWokenNoShutdown(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		result:        target.OccurrenceFinishResult{Attempted: false, Skipped: "not_woken_by_us"},
	}
	r, env, n := finishRunner(t, fuGoodTool(), map[string]target.Target{"nas": tgt}, src)
	ctx := context.Background()
	sched := env.Clock.Now()
	row := nasRetryInsert(t, env, "FY26-27", 1, sched, nil)

	r.ExecuteRowForTest(ctx, row)

	finishWantCalls(t, tgt, 1)
	if w := finishSettingValue(t, env, store.KeyNASWokenByUs); w != "" {
		t.Errorf("nas_woken_by_us=%q, want still empty", w)
	}
	if fn := finishFailNights(t, env); fn != 0 {
		t.Errorf("nas_shutdown_fail_nights=%d, want 0 (a skipped Finish does not count)", fn)
	}
	if finishClosedOK(n) {
		t.Errorf("shutdown incident closed as shutdown_ok without a verified shutdown: %v", n.closed)
	}
	sd := finishDetailShutdown(t, finishNewest(finishOccurrence(t, env, sched)))
	if sd.Attempted || sd.Verified || sd.Skipped != "not_woken_by_us" {
		t.Errorf("detail.shutdown=%+v, want attempted false, verified false, skipped not_woken_by_us", sd)
	}
}

// RUN-253: one pass of the occurrence FAILED. Finish is still called once, after the last pass,
// with AllPassesGood false. The target skips (not_all_good), so nas_woken_by_us stays set for a
// later night, no shutdown is recorded as attempted and no incident closes.
func TestRUN253_NotAllGoodKeepsWokenFlag(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		result:        target.OccurrenceFinishResult{Attempted: false, Skipped: "not_all_good"},
	}
	tool := fuGoodTool()
	r, env, n := finishRunner(t, tool, map[string]target.Target{"nas": tgt}, src)
	ctx := context.Background()
	if err := env.DB.SetSetting(ctx, store.KeyNASWokenByUs, "2026-11-29T00:00:00Z"); err != nil {
		t.Fatalf("set woken: %v", err)
	}
	sched := env.Clock.Now()
	rowA := nasRetryInsert(t, env, "FY26-27", 1, sched, nil)
	rowB := nasRetryInsert(t, env, "FY27-28", 2, sched, nil)

	// Phase B: both passes run as one run; the second transfer fails.
	fail := finishFailResult()
	tool.second = &fail
	r.ExecuteRowForTest(ctx, rowA)

	// The second pass in the night's alternating order (FY-11) is the one whose transfer failed.
	if got := nasPassRow(t, env, rowsInRunOrder([]store.Run{rowA, rowB})[1].ID); got.Status != string(status.Failed) {
		t.Fatalf("second pass status=%s, want FAILED", got.Status)
	}
	finishWantCalls(t, tgt, 1)
	if tgt.calls[0].AllPassesGood {
		t.Errorf("AllPassesGood=true, want false (one pass FAILED)")
	}
	if w := finishSettingValue(t, env, store.KeyNASWokenByUs); w == "" {
		t.Errorf("nas_woken_by_us cleared, want kept for a later night")
	}
	if finishClosedOK(n) {
		t.Errorf("shutdown incident closed as shutdown_ok on a not-good occurrence: %v", n.closed)
	}
	sd := finishDetailShutdown(t, finishNewest(finishOccurrence(t, env, sched)))
	if sd.Attempted {
		t.Errorf("detail.shutdown.attempted=true, want false")
	}
}

// RUN-254: a transport failure writes a retry row (not_before = ended + 30 min). Finish is
// postponed while that retry is QUEUED and runs once the retry has ended.
func TestRUN254_PendingRetryPostponesFinish(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		result:        target.OccurrenceFinishResult{Attempted: false, Skipped: "not_all_good"},
	}
	tool := &nasRetryTool{base: &stepFakeTool{}, transfer: finishTransportResult()}
	r, env, _ := finishRunner(t, tool, map[string]target.Target{"nas": tgt}, src)
	ctx := context.Background()
	deadline := env.Clock.Now().Add(10 * time.Hour)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), &deadline)

	r.ExecuteRowForTest(ctx, row)
	retries := nasRetryTransportRows(t, env)
	if len(retries) != 1 {
		t.Fatalf("transport retry rows = %d, want 1", len(retries))
	}
	finishWantCalls(t, tgt, 0)

	env.Clock.Advance(runner.RetryAfter)
	tool.transfer = fuGoodTool().transfer
	tool.copied = fuGoodTool().copied
	r.ExecuteRowForTest(ctx, retries[0])

	finishWantCalls(t, tgt, 1)
	if !tgt.calls[0].AllPassesGood || tgt.calls[0].RetryPending {
		t.Errorf("FinishInput AllPassesGood=%v RetryPending=%v, want true false", tgt.calls[0].AllPassesGood, tgt.calls[0].RetryPending)
	}
}

// RUN-255: three nights in a row where the shutdown is attempted but not verified. The counter
// goes 1, 2, 3, and AAM-NAS-06 is raised on the third night only (spec 12 s6.10).
func TestRUN255_FailNightsCountAndRaiseAtThree(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		result:        target.OccurrenceFinishResult{Attempted: true, Verified: false, Exit: 1, Error: "port 445 still open"},
	}
	r, env, n := finishRunner(t, fuGoodTool(), map[string]target.Target{"nas": tgt}, src)
	ctx := context.Background()
	base := env.Clock.Now()

	for night := 1; night <= 3; night++ {
		sched := base.Add(time.Duration(night) * 24 * time.Hour)
		row := nasRetryInsert(t, env, "FY26-27", 1, sched, nil)
		r.ExecuteRowForTest(ctx, row)

		if got := finishFailNights(t, env); got != night {
			t.Errorf("night %d: nas_shutdown_fail_nights=%d, want %d", night, got, night)
		}
		wantRaised := 0
		if night == 3 {
			wantRaised = 1
		}
		if got := finishRaised(n); got != wantRaised {
			t.Errorf("night %d: AAM-NAS-06 raised %d times, want %d", night, got, wantRaised)
		}
	}
	finishWantCalls(t, tgt, 3)
}

// RUN-256: shutdown_after_backup is off. The target reports shutdown_off and nothing is attempted.
// The flag stays as it was and the counter does not move.
func TestRUN256_ShutdownAfterBackupOffNoShutdown(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		result:        target.OccurrenceFinishResult{Attempted: false, Skipped: "shutdown_off"},
	}
	r, env, n := finishRunner(t, fuGoodTool(), map[string]target.Target{"nas": tgt}, src)
	ctx := context.Background()
	if err := env.DB.SetSetting(ctx, store.KeyNASWokenByUs, "2026-11-29T00:00:00Z"); err != nil {
		t.Fatalf("set woken: %v", err)
	}
	sched := env.Clock.Now()
	row := nasRetryInsert(t, env, "FY26-27", 1, sched, nil)

	r.ExecuteRowForTest(ctx, row)

	finishWantCalls(t, tgt, 1)
	if w := finishSettingValue(t, env, store.KeyNASWokenByUs); w == "" {
		t.Errorf("nas_woken_by_us cleared with shutdown_after_backup off, want kept")
	}
	if fn := finishFailNights(t, env); fn != 0 {
		t.Errorf("nas_shutdown_fail_nights=%d, want 0", fn)
	}
	if finishClosedOK(n) {
		t.Errorf("shutdown incident closed as shutdown_ok: %v", n.closed)
	}
	sd := finishDetailShutdown(t, finishNewest(finishOccurrence(t, env, sched)))
	if sd.Attempted || sd.Skipped != "shutdown_off" {
		t.Errorf("detail.shutdown=%+v, want attempted false, skipped shutdown_off", sd)
	}
}

// RUN-266: the stop arrives while Prepare waits to reconnect (ConnectRetryWait on the fake clock).
// The row is ABANDONED with reason stop in phase prepare. A stop writes no Finish (spec 07 s6.11
// and the stop path of s6.7).
func TestRUN266_StopDuringPrepareWaitAbandons(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &finishNASTarget{nasPassTarget: nasPassTarget{
		free:     1 << 40,
		prepErrs: []error{nasPassFault("AAM-NAS-01", true)},
	}}
	r, env, _ := finishRunner(t, fuGoodTool(), map[string]target.Target{"nas": tgt}, src)
	deadline := env.Clock.Now().Add(10 * time.Hour)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), &deadline)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.ExecuteRowForTest(ctx, row)
	}()

	waitUntil := time.Now().Add(10 * time.Second)
	for env.Clock.Pending() == 0 {
		if time.Now().After(waitUntil) {
			cancel()
			t.Fatalf("Prepare never entered its connectivity wait")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("ExecuteRowForTest did not return after the stop")
	}

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Abandoned) {
		t.Errorf("status=%s, want ABANDONED", got.Status)
	}
	if got.StatusReason == nil || *got.StatusReason != "stop" {
		t.Errorf("status_reason=%v, want stop", got.StatusReason)
	}
	if got.Phase != "prepare" {
		t.Errorf("phase=%q, want prepare", got.Phase)
	}
	finishWantCalls(t, tgt, 0)
}

// RUN-291: a NAS row is queued but no target named nas is configured (the NAS was removed from the
// config). The row fails with AAM-SYS-13.
func TestRUN291_NASRowWithoutNASTargetFailsSYS13(t *testing.T) {
	src := nasPassSourceDir(t)
	targets := map[string]target.Target{"gcs": realStubTarget{name: "gcs"}}
	r, env, _ := finishRunner(t, fuGoodTool(), targets, src)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), nil)

	r.ExecuteRowForTest(context.Background(), row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) {
		t.Errorf("status=%s, want FAILED", got.Status)
	}
	if fc := nasRetryFault(got); fc != faults.CodeSYS13 {
		t.Errorf("fault=%q, want %s", fc, faults.CodeSYS13)
	}
}
