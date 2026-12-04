package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// nasRetryNetPhrase is an SMB line that rclone.TransportFault maps to AAM-NAS-07 (retryable).
const nasRetryNetPhrase = "The specified network name is no longer available."

// nasRetryBudgetMinRemaining mirrors BudgetMinRemaining (spec 07 s6.4, PROPOSED-ADD 60 s).
const nasRetryBudgetMinRemaining = 60 * time.Second

// nasRetryTool wraps stepFakeTool: the transfer is scripted here, every other
// step is delegated to base so the guard steps (probe, marker, size, check) keep their behaviour.
// copied are the paths a simulated rclone reports through rclone.Request.Handler (one "Copied"
// line each); the runner is expected to supply that handler.
type nasRetryTool struct {
	base      *stepFakeTool
	transfer  rclone.Result
	copied    []string
	transfers int
	runDir    string
	// second, when set, is the result of the second and later transfers (no copied paths).
	second *rclone.Result
}

func (f *nasRetryTool) CheckVersion(ctx context.Context, bin string) (string, string) {
	return f.base.CheckVersion(ctx, bin)
}

func (f *nasRetryTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	switch req.Step {
	case "transfer":
		f.transfers++
		f.runDir = req.RunDir
		if req.Handler != nil && (f.second == nil || f.transfers == 1) {
			for _, p := range f.copied {
				req.Handler.Copied(p)
			}
		}
		res := f.transfer
		if f.second != nil && f.transfers > 1 {
			res = *f.second
		}
		res.Step = "transfer"
		return res, nil
	}
	return f.base.Run(ctx, req)
}

// nasRetryNotifier records the RunEndInfo of every terminal row (for RunEndInfo.Followup).
type nasRetryNotifier struct {
	fakeNotifier
	runs  []store.Run
	infos []notify.RunEndInfo
}

func (n *nasRetryNotifier) OnRunEnd(ctx context.Context, r store.Run, info notify.RunEndInfo) error {
	n.runs = append(n.runs, r)
	n.infos = append(n.infos, info)
	return n.fakeNotifier.OnRunEnd(ctx, r, info)
}

// nasRetryPurgeTarget is a NAS fake that also implements target.VersionsPurger (spec 07 s6.8.6).
type nasRetryPurgeTarget struct {
	nasPassTarget
	purgeCalls int
	purgeErr   error
}

func (t *nasRetryPurgeTarget) PurgeVersions(context.Context) error {
	t.purgeCalls++
	return t.purgeErr
}

var _ target.VersionsPurger = (*nasRetryPurgeTarget)(nil)

// nasRetryRunner builds a runner with the NAS target "nas" as its only target, like
// newNASPassRunner, but with a notifier that records RunEndInfo.
func nasRetryRunner(t *testing.T, tool runner.RcloneRunner, tgt target.Target, src string, guards bool, opts ...func(*tempenv.Env, *runner.Deps)) (*runner.Runner, *tempenv.Env, *nasRetryNotifier) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	cfg.Source.Path = src
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 100

	n := &nasRetryNotifier{}
	d := runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         withLog(tool),
		Targets:      map[string]target.Target{"nas": tgt},
		Notify:       n,
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		Sleep:        env.Clock.Sleep,
		BootID:       "b1",
		PID:          1,
		EnableGuards: guards,
	}
	for _, o := range opts {
		o(env, &d)
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return r, env, n
}

// nasRetryInsert inserts one QUEUED manual backup row for the NAS target.
func nasRetryInsert(t *testing.T, env *tempenv.Env, fy string, passOrder int, scheduled time.Time, deadline *time.Time) store.Run {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       "nas",
			FY:           fy,
			PassOrder:    passOrder,
			Trigger:      "manual",
			ScheduledFor: scheduled,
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

// nasRetryTransportRows returns the retry rows whose reason is "transport" (spec 07 s6.9).
func nasRetryTransportRows(t *testing.T, env *tempenv.Env) []store.Run {
	t.Helper()
	var out []store.Run
	for _, rw := range nasPassRetryRows(t, env, "nas") {
		if rw.Reason != nil && *rw.Reason == "transport" {
			out = append(out, rw)
		}
	}
	return out
}

func nasRetryFault(row store.Run) string {
	if row.FaultCode == nil {
		return ""
	}
	return *row.FaultCode
}

// nasRetryVerifySkipped returns detail.verify.skipped of a row ("" when absent).
func nasRetryVerifySkipped(t *testing.T, row store.Run) string {
	t.Helper()
	var d struct {
		Verify struct {
			Skipped string `json:"skipped"`
		} `json:"verify"`
	}
	if err := json.Unmarshal([]byte(row.DetailJSON), &d); err != nil {
		t.Fatalf("detail json %q: %v", row.DetailJSON, err)
	}
	return d.Verify.Skipped
}

// RUN-126 (M3 half): exit 10 while the target is in first-upload state is PARTIAL first_upload
// with no fault. A first-upload pass is not an error, so nothing is retried for it here.
func TestRUN126_FirstUploadExit10PartialNoFault(t *testing.T) {
	ctx := context.Background()
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	tool := &nasRetryTool{
		base:     &stepFakeTool{},
		transfer: rclone.Result{Exit: 10, Stats: &rclone.Stats{Transfers: 1, Bytes: 100}},
	}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, false)

	// First-upload state: baseline_since set and no good backup since then (spec 07 s6.10.1).
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("nas"), env.Clock.Now().Add(-24*time.Hour))
	}); err != nil {
		t.Fatalf("set baseline: %v", err)
	}
	row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)

	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Partial) {
		t.Fatalf("status=%s, want PARTIAL", got.Status)
	}
	if got.StatusReason == nil || *got.StatusReason != "first_upload" {
		t.Fatalf("status_reason=%v, want first_upload", got.StatusReason)
	}
	if f := nasRetryFault(got); f != "" {
		t.Fatalf("fault=%s on a first-upload PARTIAL, want none", f)
	}
}

// RUN-128: the NAS transfer writes copied.txt in the run folder, one UTF-8 path per line for each
// "Copied (new)" line of the transfer.
func TestRUN128_CopiedTxtListsCopiedPathsUTF8(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	copied := []string{"doc.txt", "നമസ്കാരം.txt"}
	tool := &nasRetryTool{
		base: &stepFakeTool{},
		transfer: rclone.Result{
			Exit:    0,
			Stats:   &rclone.Stats{Transfers: int64(len(copied)), Bytes: 200},
			Summary: rclone.Summary{CopiedCount: int64(len(copied))},
		},
		copied: copied,
	}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, false)
	row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)

	runNASRow(t, r, env, row)

	if tool.transfers != 1 {
		t.Fatalf("transfer calls = %d, want 1", tool.transfers)
	}
	if got := nasPassRow(t, env, row.ID); got.Status != string(status.Success) {
		t.Errorf("status=%s, want SUCCESS", got.Status)
	}
	b, err := os.ReadFile(filepath.Join(tool.runDir, "copied.txt"))
	if err != nil {
		t.Fatalf("copied.txt missing in run folder: %v", err)
	}
	if !utf8.Valid(b) {
		t.Fatalf("copied.txt is not valid UTF-8")
	}
	lines := map[string]bool{}
	for _, ln := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if ln != "" {
			lines[ln] = true
		}
	}
	for _, p := range copied {
		if !lines[p] {
			t.Errorf("copied.txt lines %q do not list %q", string(b), p)
		}
	}
}

// RUN-144: NAS pass, nothing copied and no transfers: the daily check is skipped with
// nothing_copied and the row stays SUCCESS.
func TestRUN144_NASNothingCopiedSkipsCheck(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	base := nasPassGuardTool()
	tool := &nasRetryTool{
		base: base,
		transfer: rclone.Result{
			Exit:    0,
			Stats:   &rclone.Stats{Transfers: 0, Bytes: 0, Deletes: 0},
			Summary: rclone.Summary{CopiedCount: 0},
		},
	}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, true)
	nasPassAdoptNAS(t, env)
	row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)

	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Success) {
		t.Errorf("status=%s fault=%s, want SUCCESS", got.Status, nasRetryFault(got))
	}
	if n := countCalls(base.calls, "check"); n != 0 {
		t.Errorf("check calls = %d, want 0 (skipped nothing_copied)", n)
	}
	if s := nasRetryVerifySkipped(t, got); s != "nothing_copied" {
		t.Errorf("detail.verify.skipped=%q, want nothing_copied (detail=%s)", s, got.DetailJSON)
	}
}

// RUN-145: NAS pass, copied count 0 but the transfer reports 3 transfers: the check cannot be
// trusted, so the row ends CHECK_FAILED could_not_check AAM-CHK-02 and no check runs.
func TestRUN145_NASEmptyCopiedWithTransfersCouldNotCheck(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	base := nasPassGuardTool()
	tool := &nasRetryTool{
		base: base,
		transfer: rclone.Result{
			Exit:    0,
			Stats:   &rclone.Stats{Transfers: 3, Bytes: 100},
			Summary: rclone.Summary{CopiedCount: 0},
		},
	}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, true)
	nasPassAdoptNAS(t, env)
	row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)

	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.CheckFailed) {
		t.Errorf("status=%s, want CHECK_FAILED", got.Status)
	}
	if got.StatusReason == nil || *got.StatusReason != "could_not_check" {
		t.Errorf("status_reason=%v, want could_not_check", got.StatusReason)
	}
	if f := nasRetryFault(got); f != faults.CodeCHK02 {
		t.Errorf("fault=%q, want %s", f, faults.CodeCHK02)
	}
	if n := countCalls(base.calls, "check"); n != 0 {
		t.Errorf("check calls = %d, want 0 (precheck could not check)", n)
	}
}

// RUN-161: the run calls PurgeVersions once, after its passes, on a confirmed clock (phase B: once per run, not per
// pass; ARCHITECTURE s7, s11). A purge error is only logged, so the row stays SUCCESS.
func TestRUN161_VersionsPurgeInPostLogsErrorOnly(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasRetryPurgeTarget{
		nasPassTarget: nasPassTarget{free: 1 << 40},
		purgeErr:      errors.New("purge failed (test)"),
	}
	tool := &stepFakeTool{transferExit: 0}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, false, func(env *tempenv.Env, d *runner.Deps) {
		d.Clock = fcChecker(t, env.Clock.Now())
	})
	row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)

	runNASRow(t, r, env, row)

	if tgt.purgeCalls != 1 {
		t.Errorf("PurgeVersions calls = %d, want 1 (post phase)", tgt.purgeCalls)
	}
	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Success) {
		t.Errorf("status=%s, want SUCCESS (purge error must not change status)", got.Status)
	}
}

// RUN-190: a transfer that exits 1 with a retryable NAS-07 writes one QUEUED retry row with
// reason transport, same identity as the failed row, not_before = ended_at + 30 min.
func TestRUN190_TransportFailureWritesOneRetryRow(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	tool := &nasRetryTool{
		base: &stepFakeTool{},
		transfer: rclone.Result{
			Exit:        1,
			StderrLines: []string{nasRetryNetPhrase},
			Stats:       &rclone.Stats{Transfers: 0},
		},
	}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, false, nasRetryFYMode(t, src))
	deadline := env.Clock.Now().Add(10 * time.Hour)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), &deadline)

	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) || nasRetryFault(got) != faults.CodeNAS07 {
		t.Fatalf("status=%s fault=%s, want FAILED %s", got.Status, nasRetryFault(got), faults.CodeNAS07)
	}
	if got.EndedAt == nil {
		t.Fatalf("ended_at is NULL on a terminal row")
	}
	retries := nasPassRetryRows(t, env, "nas")
	if len(retries) != 1 {
		t.Fatalf("retry rows = %d, want 1", len(retries))
	}
	rw := retries[0]
	if rw.Reason == nil || *rw.Reason != "transport" {
		reason := "NULL"
		if rw.Reason != nil {
			reason = *rw.Reason
		}
		t.Errorf("retry reason=%s, want transport", reason)
	}
	if rw.Job != row.Job || rw.Target != row.Target || rw.FY != row.FY || rw.PassOrder != row.PassOrder {
		t.Errorf("retry identity job=%s target=%s fy=%q pass=%d, want job=%s target=%s fy=%q pass=%d",
			rw.Job, rw.Target, rw.FY, rw.PassOrder, row.Job, row.Target, row.FY, row.PassOrder)
	}
	if !rw.ScheduledFor.Equal(row.ScheduledFor) {
		t.Errorf("retry scheduled_for=%s, want %s", rw.ScheduledFor, row.ScheduledFor)
	}
	if rw.DeadlineAt == nil || row.DeadlineAt == nil || !rw.DeadlineAt.Equal(*row.DeadlineAt) {
		t.Errorf("retry deadline_at=%v, want %v", rw.DeadlineAt, row.DeadlineAt)
	}
	wantNB := got.EndedAt.Add(runner.RetryAfter)
	if rw.NotBefore == nil || !rw.NotBefore.Equal(wantNB) {
		t.Errorf("retry not_before=%v, want ended_at + 30 min = %s", rw.NotBefore, wantNB)
	}
}

// RUN-191: the retry row itself fails on transport. The rule is one transport retry per
// (occurrence, fy), so no second retry row is written.
func TestRUN191_RetryRowFailingOnTransportWritesNoSecond(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	tool := &nasRetryTool{
		base: &stepFakeTool{},
		transfer: rclone.Result{
			Exit:        1,
			StderrLines: []string{nasRetryNetPhrase},
			Stats:       &rclone.Stats{Transfers: 0},
		},
	}
	r, env, _ := nasRetryRunner(t, tool, tgt, src, false, nasRetryFYMode(t, src))
	deadline := env.Clock.Now().Add(10 * time.Hour)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), &deadline)

	runNASRow(t, r, env, row)
	first := nasPassRetryRows(t, env, "nas")
	if len(first) != 1 {
		t.Fatalf("after the first failure: retry rows = %d, want 1", len(first))
	}

	runNASRow(t, r, env, nasPassRow(t, env, first[0].ID))

	if got := nasPassRetryRows(t, env, "nas"); len(got) != 1 {
		t.Errorf("retry rows after the retry row failed on transport = %d, want 1 (no second retry row)", len(got))
	}
}

// RUN-192: the retry would start with 60 s of budget left (deadline - not_before = 60 s, which is
// not greater than BudgetMinRemaining). No retry row is written and the notifier gets no
// follow-up.
func TestRUN192_NoRetryWithoutBudget(t *testing.T) {
	src := nasPassSourceDir(t)
	tgt := &nasPassTarget{free: 1 << 40}
	tool := &nasRetryTool{
		base: &stepFakeTool{},
		transfer: rclone.Result{
			Exit:        1,
			StderrLines: []string{nasRetryNetPhrase},
			Stats:       &rclone.Stats{Transfers: 0},
		},
	}
	r, env, n := nasRetryRunner(t, tool, tgt, src, false, nasRetryFYMode(t, src))
	deadline := env.Clock.Now().Add(runner.RetryAfter + nasRetryBudgetMinRemaining)
	row := nasRetryInsert(t, env, "FY26-27", 1, env.Clock.Now(), &deadline)

	runNASRow(t, r, env, row)

	got := nasPassRow(t, env, row.ID)
	if got.Status != string(status.Failed) {
		t.Errorf("status=%s, want FAILED", got.Status)
	}
	if rows := nasPassRetryRows(t, env, "nas"); len(rows) != 0 {
		t.Errorf("retry rows = %d, want 0 (deadline - not_before = 60 s)", len(rows))
	}
	found := false
	for i, rw := range n.runs {
		if rw.ID != row.ID {
			continue
		}
		found = true
		if n.infos[i].Followup != nil {
			t.Errorf("RunEndInfo.Followup = %+v, want nil", *n.infos[i].Followup)
		}
	}
	if !found {
		t.Errorf("notifier got no OnRunEnd for row %d", row.ID)
	}
}

// Phase B: without a confirmed clock the run purges nothing (ARCHITECTURE s7, s11): no clock checker, and an
// unconfirmed (offline) clock, both skip the purge; the row is unaffected.
func TestRUN161b_NoPurgeWithoutConfirmedClock(t *testing.T) {
	for _, tc := range []struct {
		name string
		opt  func(*tempenv.Env, *runner.Deps)
	}{
		{"no clock checker", func(*tempenv.Env, *runner.Deps) {}},
		{"clock not confirmed", func(_ *tempenv.Env, d *runner.Deps) { d.Clock = fcOfflineChecker(t) }},
		{"clock wrong", func(env *tempenv.Env, d *runner.Deps) { d.Clock = fcChecker(t, env.Clock.Now().Add(48*time.Hour)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := nasPassSourceDir(t)
			tgt := &nasRetryPurgeTarget{nasPassTarget: nasPassTarget{free: 1 << 40}}
			r, env, _ := nasRetryRunner(t, &stepFakeTool{}, tgt, src, false, tc.opt)
			row := nasRetryInsert(t, env, "", 0, env.Clock.Now(), nil)
			runNASRow(t, r, env, row)
			if tgt.purgeCalls != 0 {
				t.Fatalf("PurgeVersions calls = %d, want 0", tgt.purgeCalls)
			}
		})
	}
}

// nasRetryFYMode runs the rig in fy mode with the year folders FY26-27 and FY27-28 in src, for tests whose rows
// name a year (#44: a year row does not run in whole-folder mode).
func nasRetryFYMode(t *testing.T, src string) func(*tempenv.Env, *runner.Deps) {
	t.Helper()
	for _, y := range []string{"FY26-27", "FY27-28"} {
		if err := os.MkdirAll(filepath.Join(src, y), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, y, "doc.txt"), []byte("hi"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return func(_ *tempenv.Env, d *runner.Deps) {
		base := d.Config
		d.Config = func() *config.Config {
			c := *base()
			c.Source.Mode = "fy"
			return &c
		}
	}
}
