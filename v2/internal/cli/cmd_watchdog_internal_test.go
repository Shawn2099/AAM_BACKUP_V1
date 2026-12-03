package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"aam/internal/paths"
	"aam/internal/watchdog"
)

// The production Windows interface must be able to start and kill the service (R1).
var _ watchdog.WinOps = defaultWinOps{}

func testEnv(t *testing.T, w WinOps) Env {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	return Env{Stdout: &out, Stderr: &errBuf, Paths: p, Win: w}
}

// TestWatchdogWiring checks what the verb really passes (R1, R2): the Windows interface, the secrets and the
// mail sender. The pass itself is captured, so nothing touches the real service manager.
func TestWatchdogWiring(t *testing.T) {
	var got watchdog.Deps
	old := watchdogRun
	watchdogRun = func(_ context.Context, d watchdog.Deps) error { got = d; return nil }
	t.Cleanup(func() { watchdogRun = old })

	env := testEnv(t, defaultWinOps{})
	if code := cmdWatchdog(env, nil); code != ExitOK {
		t.Fatalf("code = %d", code)
	}
	if _, ok := got.Win.(defaultWinOps); !ok {
		t.Fatalf("Win = %T, want the real Windows interface", got.Win)
	}
	if got.Secrets == nil || got.MailSend == nil || got.EventLog == nil || got.Fallback == nil {
		t.Fatalf("mail wiring missing: secrets=%v send=%v eventlog=%v fallback=%v",
			got.Secrets != nil, got.MailSend != nil, got.EventLog != nil, got.Fallback != nil)
	}
	if got.Notify != nil {
		t.Fatal("the verb must build the real notifier, not pass a seam")
	}
	if got.Paths != env.Paths {
		t.Fatal("paths not passed")
	}
}

// A Windows interface that cannot start or kill is a wiring fault, reported as a failure, never a quiet pass.
func TestWatchdogWithoutServiceControlFails(t *testing.T) {
	var got watchdog.Deps
	old := watchdogRun
	watchdogRun = func(ctx context.Context, d watchdog.Deps) error { got = d; return watchdog.Run(ctx, d) }
	t.Cleanup(func() { watchdogRun = old })

	env := testEnv(t, wrapCLIOnly{})
	if code := cmdWatchdog(env, nil); code != ExitFail {
		t.Fatalf("code = %d, want ExitFail", code)
	}
	if got.Win != nil {
		t.Fatalf("Win = %T, want nil", got.Win)
	}
}

// wrapCLIOnly has only the cli.WinOps methods.
type wrapCLIOnly struct{}

func (wrapCLIOnly) IsWindowsService() (bool, error)     { return false, nil }
func (wrapCLIOnly) IsElevated() bool                    { return true }
func (wrapCLIOnly) CurrentUser() string                 { return "test" }
func (wrapCLIOnly) ServiceState(string) (string, error) { return "stopped", nil }
func (wrapCLIOnly) EventLog(int, string, string) error  { return nil }
func (wrapCLIOnly) RunService(context.Context) int      { return 0 }
