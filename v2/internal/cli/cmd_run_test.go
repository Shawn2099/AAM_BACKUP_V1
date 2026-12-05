package cli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// A4-T tests: `aam run <job> [--target t]` (22 s6.1 steps 1-8, s6.2, s5 mode table).
// Written before the implementation; they stay red until cmd_run.go is replaced (the cmdRun stub panics).
// File name sorts after cmd_decide_test.go; helpers cfgForDecide and runCLI come from that file and cli_test.go.

const runActor = `cli:HOST\admin` // fakeWin.CurrentUser() is HOST\admin (cli_test.go)

// runWin is a WinOps fake with a settable service state and a recorded Event Log (22 s3, 21 s3).
type runWin struct {
	elevated  bool
	state     string
	stateName string
	eventIDs  []int
}

func (w *runWin) IsWindowsService() (bool, error) { return false, nil }
func (w *runWin) IsElevated() bool                { return w.elevated }
func (w *runWin) CurrentUser() string             { return `HOST\admin` }
func (w *runWin) RunService(context.Context) int  { return 0 }
func (w *runWin) ServiceState(name string) (string, error) {
	w.stateName = name
	return w.state, nil
}
func (w *runWin) EventLog(id int, _, _ string) error {
	w.eventIDs = append(w.eventIDs, id)
	return nil
}

// fakeRunOps records every call in order so that lock/foreground/enqueue ordering can be asserted.
type fakeRunOps struct {
	calls      []string // "enqueue", "lock", "foreground", "rowinfo", "release"
	enqueued   []runner.ManualRequest
	foreground []runner.ManualRequest
	rowIDs     []int64 // row ids returned by Enqueue
	enqErr     error
	lockErr    error
	fgRes      runner.ForegroundResult
	fgErr      error
	row        cli.RunRowInfo
}

func (f *fakeRunOps) Enqueue(_ context.Context, m runner.ManualRequest) ([]runner.OccurrenceResult, error) {
	f.calls = append(f.calls, "enqueue")
	f.enqueued = append(f.enqueued, m)
	if f.enqErr != nil {
		return nil, f.enqErr
	}
	return []runner.OccurrenceResult{{RowIDs: f.rowIDs, Passes: []runner.PassSpec{{FY: "FY26-27", Order: 1}}}}, nil
}

func (f *fakeRunOps) AcquireLock() (cli.RunLock, error) {
	f.calls = append(f.calls, "lock")
	if f.lockErr != nil {
		return nil, f.lockErr
	}
	return &fakeRunLock{f: f}, nil
}

func (f *fakeRunOps) RunForeground(_ context.Context, m runner.ManualRequest) (runner.ForegroundResult, error) {
	f.calls = append(f.calls, "foreground")
	f.foreground = append(f.foreground, m)
	if f.fgErr != nil {
		return runner.ForegroundResult{}, f.fgErr
	}
	return f.fgRes, nil
}

func (f *fakeRunOps) RowInfo(_ context.Context, _ int64) (cli.RunRowInfo, error) {
	f.calls = append(f.calls, "rowinfo")
	return f.row, nil
}

type fakeRunLock struct{ f *fakeRunOps }

func (l *fakeRunLock) Release() error {
	l.f.calls = append(l.f.calls, "release")
	return nil
}

func countCall(calls []string, name string) int {
	n := 0
	for _, c := range calls {
		if c == name {
			n++
		}
	}
	return n
}

type runHarness struct {
	env  cli.Env
	out  *bytes.Buffer
	errb *bytes.Buffer
	win  *runWin
	ops  *fakeRunOps
	tenv *tempenv.Env
}

// newRunHarness builds a temp env with a valid config ("" = cfgForDecide: cloud enabled, NAS absent),
// an elevated WinOps fake in the given service state, and a fakeRunOps.
func newRunHarness(t *testing.T, cfgTOML, state string) *runHarness {
	t.Helper()
	if cfgTOML == "" {
		cfgTOML = cfgForDecide(t)
	}
	te := tempenv.New(t, tempenv.Options{ConfigTOML: cfgTOML})
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}
	win := &runWin{elevated: true, state: state}
	ops := &fakeRunOps{rowIDs: []int64{7}}
	return &runHarness{
		env: cli.Env{
			Stdout: out,
			Stderr: errb,
			Paths:  te.Paths,
			Win:    win,
			Run:    ops,
		},
		out:  out,
		errb: errb,
		win:  win,
		ops:  ops,
		tenv: te,
	}
}

// CLI-001 / CLI-002 (run rows): bad flag and missing job -> exit 2 with usage on Stderr; `run -h` -> exit 0, usage on Stdout.
func TestCLI001_002_RunUsageAndHelp(t *testing.T) {
	h := newRunHarness(t, "", "stopped")

	for _, args := range [][]string{{"run"}, {"run", "--nope"}, {"run", "backup", "--nope"}} {
		h.out.Reset()
		h.errb.Reset()
		if code := runCLI(t, h.env, args...); code != cli.ExitUsage {
			t.Errorf("%v: exit=%d, want %d (stderr=%q)", args, code, cli.ExitUsage, h.errb.String())
		}
		if h.errb.Len() == 0 {
			t.Errorf("%v: nothing on Stderr", args)
		}
	}

	h.out.Reset()
	h.errb.Reset()
	if code := runCLI(t, h.env, "run", "-h"); code != cli.ExitOK {
		t.Errorf("run -h: exit=%d, want 0", code)
	}
	if !strings.Contains(h.out.String(), "Usage") {
		t.Errorf("run -h: usage not on Stdout, stdout=%q", h.out.String())
	}
	if len(h.ops.calls) != 0 {
		t.Errorf("usage paths called the runner: %v", h.ops.calls)
	}
}

// CLI-004 (run row): not elevated -> exit 3, nothing else runs (no config, DB, lock or runner call).
func TestCLI004_RunNotElevated(t *testing.T) {
	h := newRunHarness(t, "", "running")
	h.win.elevated = false

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitNotElevated {
		t.Fatalf("exit=%d, want %d (stderr=%q)", code, cli.ExitNotElevated, h.errb.String())
	}
	if len(h.ops.calls) != 0 {
		t.Errorf("runner called without elevation: %v", h.ops.calls)
	}
	if len(h.win.eventIDs) != 0 {
		t.Errorf("Event Log written without elevation: %v", h.win.eventIDs)
	}
}

// CLI-005 (run row): unknown config key -> exit 5, problem printed, Event Log 190 once, runner untouched.
func TestCLI005_RunConfigInvalid(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	// tempenv loads the config itself, so the invalid file is written after the env exists.
	bad := cfgForDecide(t) + "\nbogus_key = 1\n"
	if err := os.WriteFile(h.env.Paths.Config(), []byte(bad), 0o600); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitConfig {
		t.Fatalf("exit=%d, want %d (stderr=%q)", code, cli.ExitConfig, h.errb.String())
	}
	if n := countEvent(h.win.eventIDs, 190); n != 1 {
		t.Errorf("Event Log 190 written %d times, want once (ids=%v)", n, h.win.eventIDs)
	}
	if len(h.ops.calls) != 0 {
		t.Errorf("runner called with invalid config: %v", h.ops.calls)
	}
}

// CLI-006 (run row): argument rules -> exit 2 each, nothing runs. NAS is not enabled in the config.
func TestCLI006_RunArgRules(t *testing.T) {
	cases := [][]string{
		{"backup"},                               // backup needs --target
		{"weekly_audit"},                         // weekly_audit needs --target (22 s6.2 step 1)
		{"maintenance", "--target", "cloud"},     // light job forbids --target
		{"weekly_report", "--target", "cloud"},   // light job forbids --target
		{"monthly_report", "--target", "cloud"},  // light job forbids --target
		{"backup", "--target", "nas"},            // NAS target not enabled in config
		{"backup", "--target", "bogus"},          // unknown target
		{"bogus", "--target", "cloud"},           // unknown job
		{"backup", "--target", "cloud", "extra"}, // unexpected positional argument
	}
	for _, c := range cases {
		for _, state := range []string{"stopped", "running"} {
			h := newRunHarness(t, "", state)
			if code := runCLI(t, h.env, append([]string{"run"}, c...)...); code != cli.ExitUsage {
				t.Errorf("run %v (state %s): exit=%d, want %d (stderr=%q)", c, state, code, cli.ExitUsage, h.errb.String())
			}
			if len(h.ops.calls) != 0 {
				t.Errorf("run %v (state %s): runner called: %v", c, state, h.ops.calls)
			}
		}
	}
}

// CLI-007 (run row, 22 s5 row 1): service running -> Enqueue manual with actor cli:DOMAIN\user; exit 0; no lock.
func TestCLI007_RunServiceRunningEnqueues(t *testing.T) {
	h := newRunHarness(t, "", "running")

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitOK {
		t.Fatalf("backup cloud: exit=%d (stderr=%q)", code, h.errb.String())
	}
	if h.win.stateName != winsys.ServiceName {
		t.Errorf("ServiceState asked for %q, want %q", h.win.stateName, winsys.ServiceName)
	}
	want := runner.ManualRequest{Job: "backup", Target: "cloud", Actor: runActor}
	if len(h.ops.enqueued) != 1 || h.ops.enqueued[0] != want {
		t.Fatalf("Enqueue calls = %+v, want [%+v]", h.ops.enqueued, want)
	}
	if countCall(h.ops.calls, "lock") != 0 || countCall(h.ops.calls, "foreground") != 0 {
		t.Errorf("service running but lock or foreground used: %v", h.ops.calls)
	}
	if !strings.Contains(h.out.String(), "Queued backup cloud (1 passes, first row 7)") ||
		!strings.Contains(h.out.String(), "The job is in the queue. AAM Backup starts it in about 1 minute. To see the progress, use the dashboard or `aam status`.") {
		t.Errorf("stdout = %q, want the Queued line and the M2 line (where to follow the run)", h.out.String())
	}

	// Light job and weekly_audit go through the same enqueue path (22 s5 row 1 "any").
	for _, c := range []struct {
		args   []string
		target string
	}{
		{[]string{"maintenance"}, ""},
		{[]string{"weekly_audit", "--target", "cloud"}, "cloud"},
	} {
		h2 := newRunHarness(t, "", "running")
		if code := runCLI(t, h2.env, append([]string{"run"}, c.args...)...); code != cli.ExitOK {
			t.Fatalf("run %v running: exit=%d (stderr=%q)", c.args, code, h2.errb.String())
		}
		job := c.args[0]
		want := runner.ManualRequest{Job: job, Target: c.target, Actor: runActor}
		if len(h2.ops.enqueued) != 1 || h2.ops.enqueued[0] != want {
			t.Errorf("run %v running: Enqueue calls = %+v, want [%+v]", c.args, h2.ops.enqueued, want)
		}
		if countCall(h2.ops.calls, "lock") != 0 || countCall(h2.ops.calls, "foreground") != 0 {
			t.Errorf("run %v running: lock or foreground used: %v", c.args, h2.ops.calls)
		}
	}
}

// CLI-008 (run row): runner.ErrBusy -> exit 1, message names the job and says nothing was queued (22 s6.2 step 3).
func TestCLI008_RunAlreadyQueued(t *testing.T) {
	h := newRunHarness(t, "", "running")
	h.ops.enqErr = runner.ErrBusy

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitFail {
		t.Fatalf("exit=%d, want %d", code, cli.ExitFail)
	}
	msg := h.out.String() + h.errb.String()
	if !strings.Contains(msg, "already waiting or running") || !strings.Contains(msg, "did not queue a second one") {
		t.Errorf("message = %q, want the already-queued text", msg)
	}
	if countCall(h.ops.calls, "lock") != 0 || countCall(h.ops.calls, "foreground") != 0 {
		t.Errorf("ErrBusy must not fall through to the foreground path: %v", h.ops.calls)
	}
}

// F-6 (scale test F2): with the service stopped, a QUEUED row of the same (job, target) (for example the
// transport retry a failed foreground run leaves for the service, 07 s6.17) makes RunForeground return ErrBusy.
// That refusal is by design (no second run beside a queued one); the CLI maps it to the already-queued text and
// says the service runs the waiting row (07 s6.17 "the cli maps it to already queued"), not a raw runner error.
func TestF6_RunForegroundBusyIsAlreadyQueued(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	h.ops.fgErr = runner.ErrBusy

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitFail {
		t.Fatalf("exit=%d, want %d", code, cli.ExitFail)
	}
	msg := h.out.String() + h.errb.String()
	for _, want := range []string{"A backup of cloud is already waiting or running. AAM Backup did not run a second one.", "start AAM Backup (sc start"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message = %q, want %q", msg, want)
		}
	}
	if strings.Contains(msg, "runner:") || strings.Contains(msg, runner.ErrBusy.Error()) {
		t.Errorf("raw runner error printed: %q", msg)
	}
}

// CLI-009 (run row, 22 s6.2 steps 4, 6, 7): service stopped, backup -> AcquireLock, RunForeground (no Enqueue
// from the CLI), one per-row line, exit 0, lock released. The Sweep-before-Enqueue order inside RunForeground
// is the runner's test (07 s6.17), not visible here.
func TestCLI009_RunForegroundGood(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	h.ops.fgRes = runner.ForegroundResult{RowIDs: []int64{7}, AllGood: true}
	h.ops.row = cli.RunRowInfo{Scope: "FY26-27", Status: "SUCCESS", Files: 3, Bytes: 1024}

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitOK {
		t.Fatalf("exit=%d, want 0 (stderr=%q)", code, h.errb.String())
	}
	if len(h.ops.calls) < 2 || h.ops.calls[0] != "lock" || h.ops.calls[1] != "foreground" {
		t.Errorf("call order = %v, want lock then foreground", h.ops.calls)
	}
	want := runner.ManualRequest{Job: "backup", Target: "cloud", Actor: runActor}
	if len(h.ops.foreground) != 1 || h.ops.foreground[0] != want {
		t.Errorf("RunForeground calls = %+v, want [%+v]", h.ops.foreground, want)
	}
	if countCall(h.ops.calls, "enqueue") != 0 {
		t.Errorf("CLI enqueued in the foreground path: %v", h.ops.calls)
	}
	if countCall(h.ops.calls, "release") != 1 || h.ops.calls[len(h.ops.calls)-1] != "release" {
		t.Errorf("lock not released once and last: %v", h.ops.calls)
	}
	label := status.Label(status.Status("SUCCESS"), "", 0)
	line := h.out.String()
	if !strings.Contains(line, "FY26-27: ") || !strings.Contains(line, label) || !strings.Contains(line, "3 files") {
		t.Errorf("stdout = %q, want a per-row line with scope FY26-27, label %q and 3 files", line, label)
	}
}

// CLI-010 (run row, 22 s6.2 step 7): not good -> exit 1; a RunForeground error also -> exit 1; lock released both times.
func TestCLI010_RunForegroundNotGood(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	h.ops.fgRes = runner.ForegroundResult{RowIDs: []int64{7}, AllGood: false}
	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitFail {
		t.Errorf("not good: exit=%d, want %d", code, cli.ExitFail)
	}
	if countCall(h.ops.calls, "release") != 1 {
		t.Errorf("not good: lock released %d times, want 1 (%v)", countCall(h.ops.calls, "release"), h.ops.calls)
	}

	h2 := newRunHarness(t, "", "stopped")
	h2.ops.fgErr = errors.New("runner: pass failed")
	if code := runCLI(t, h2.env, "run", "backup", "--target", "cloud"); code != cli.ExitFail {
		t.Errorf("foreground error: exit=%d, want %d", code, cli.ExitFail)
	}
	if countCall(h2.ops.calls, "release") != 1 {
		t.Errorf("foreground error: lock released %d times, want 1 (%v)", countCall(h2.ops.calls, "release"), h2.ops.calls)
	}
}

// CLI-011 (run row): another holder of backup.lock -> exit 4, message, no Enqueue, no RunForeground.
func TestCLI011_RunLockHeld(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	h.ops.lockErr = runner.ErrLockHeld

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitLockHeld {
		t.Fatalf("exit=%d, want %d (stderr=%q)", code, cli.ExitLockHeld, h.errb.String())
	}
	if !strings.Contains(h.out.String()+h.errb.String(), "Another AAM Backup process holds the backup lock") {
		t.Errorf("message missing lock-held text: out=%q err=%q", h.out.String(), h.errb.String())
	}
	if countCall(h.ops.calls, "enqueue") != 0 || countCall(h.ops.calls, "foreground") != 0 {
		t.Errorf("lock held but runner used: %v", h.ops.calls)
	}
}

// CLI-012 (run row, 22 s6.2 step 4): light jobs run in the foreground without taking the lock, even when it is held.
func TestCLI012_RunLightJobNoLock(t *testing.T) {
	for _, c := range []struct {
		job  string
		args []string
	}{
		{"maintenance", []string{"maintenance"}},
		{"weekly_report", []string{"weekly_report"}},
	} {
		h := newRunHarness(t, "", "stopped")
		h.ops.lockErr = runner.ErrLockHeld // would turn into exit 4 if the CLI tried the lock
		h.ops.fgRes = runner.ForegroundResult{AllGood: true}

		if code := runCLI(t, h.env, append([]string{"run"}, c.args...)...); code != cli.ExitOK {
			t.Errorf("%s: exit=%d, want 0 (stderr=%q)", c.job, code, h.errb.String())
		}
		if countCall(h.ops.calls, "lock") != 0 || countCall(h.ops.calls, "release") != 0 {
			t.Errorf("%s: lock used for a light job: %v", c.job, h.ops.calls)
		}
		want := runner.ManualRequest{Job: c.job, Target: "", Actor: runActor}
		if len(h.ops.foreground) != 1 || h.ops.foreground[0] != want {
			t.Errorf("%s: RunForeground calls = %+v, want [%+v]", c.job, h.ops.foreground, want)
		}
	}
}

// CLI-013 (run row): Ctrl+C / cancel during a foreground run -> "Stopped." and exit 1, lock released.
// Only the CLI mapping of a cancelled context is tested here. The real console handler and the ABANDONED
// `stop` row (03 s5 row 2) are not testable with this seam.
func TestCLI013_RunCtrlCStopped(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	h.ops.fgErr = context.Canceled

	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitFail {
		t.Fatalf("exit=%d, want %d", code, cli.ExitFail)
	}
	if !strings.Contains(h.out.String()+h.errb.String(), "Stopped.") {
		t.Errorf("missing \"Stopped.\": out=%q err=%q", h.out.String(), h.errb.String())
	}
	if countCall(h.ops.calls, "release") != 1 {
		t.Errorf("lock not released after stop (%v)", h.ops.calls)
	}
}

// CLI-014 (run rows, 22 s5): every state other than running takes the foreground path; start_pending and
// stop_pending with the lock held -> exit 4.
func TestCLI014_RunStateTable(t *testing.T) {
	for _, state := range []string{"stopped", "not_installed", "start_pending", "stop_pending"} {
		h := newRunHarness(t, "", state)
		h.ops.fgRes = runner.ForegroundResult{RowIDs: []int64{7}, AllGood: true}
		if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitOK {
			t.Errorf("state %s, lock free: exit=%d, want 0 (stderr=%q)", state, code, h.errb.String())
		}
		if countCall(h.ops.calls, "lock") != 1 || len(h.ops.foreground) != 1 {
			t.Errorf("state %s: want one lock and one foreground run, got %v", state, h.ops.calls)
		}
		if countCall(h.ops.calls, "enqueue") != 0 {
			t.Errorf("state %s: enqueued instead of foreground: %v", state, h.ops.calls)
		}
	}
	for _, state := range []string{"start_pending", "stop_pending"} {
		h := newRunHarness(t, "", state)
		h.ops.lockErr = runner.ErrLockHeld
		if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitLockHeld {
			t.Errorf("state %s, lock held: exit=%d, want %d", state, code, cli.ExitLockHeld)
		}
	}
}

// CLI-041 (run row, 22 s6.1 step 8): store.ErrReaderVersion from the enqueue path or the foreground path ->
// exit 6, Event Log 191, "needs a newer version" text.
func TestCLI041_RunNewerDatabase(t *testing.T) {
	h := newRunHarness(t, "", "running")
	h.ops.enqErr = store.ErrReaderVersion
	if code := runCLI(t, h.env, "run", "backup", "--target", "cloud"); code != cli.ExitDBNewer {
		t.Errorf("enqueue path: exit=%d, want %d (stderr=%q)", code, cli.ExitDBNewer, h.errb.String())
	}
	if countEvent(h.win.eventIDs, 191) != 1 {
		t.Errorf("enqueue path: Event Log 191 count != 1 (ids=%v)", h.win.eventIDs)
	}
	if !strings.Contains(h.out.String()+h.errb.String(), "needs a newer version") {
		t.Errorf("enqueue path: missing newer-version text")
	}

	h2 := newRunHarness(t, "", "stopped")
	h2.ops.fgErr = store.ErrReaderVersion
	if code := runCLI(t, h2.env, "run", "backup", "--target", "cloud"); code != cli.ExitDBNewer {
		t.Errorf("foreground path: exit=%d, want %d (stderr=%q)", code, cli.ExitDBNewer, h2.errb.String())
	}
	if countEvent(h2.win.eventIDs, 191) != 1 {
		t.Errorf("foreground path: Event Log 191 count != 1 (ids=%v)", h2.win.eventIDs)
	}
}

func countEvent(ids []int, id int) int {
	n := 0
	for _, got := range ids {
		if got == id {
			n++
		}
	}
	return n
}

// 2.1 #78: a report row that ended SUCCESS not_installed (its period ended before the install) prints that reason's
// label on the `aam run` row line, not a bare "Completed".
func TestR1_78_RunPrintsNotInstalledLabel(t *testing.T) {
	h := newRunHarness(t, "", "stopped")
	h.ops.fgRes = runner.ForegroundResult{RowIDs: []int64{9}, AllGood: true}
	h.ops.row = cli.RunRowInfo{Scope: "weekly_report", Status: "SUCCESS", Reason: "not_installed"}
	if code := runCLI(t, h.env, "run", "weekly_report"); code != cli.ExitOK {
		t.Fatalf("exit=%d, want 0 (stderr=%q)", code, h.errb.String())
	}
	if want := "weekly_report: No report. This period ended before AAM Backup was installed"; !strings.Contains(h.out.String(), want) {
		t.Errorf("stdout = %q, want %q", h.out.String(), want)
	}
}
