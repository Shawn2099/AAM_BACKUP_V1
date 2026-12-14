package cli

// M6-C18-T tests (test writer). Scope: the `restore` verb wiring (22 s6.1 table, 23 s3) and the M6 half of CLI-034
// (`mail-test --samples`, 22 s13). CLI-039 (Start-menu shortcut) is NOT written here: see the report.
//
// This file is in package cli (not cli_test) on purpose, same as core/verify/audit_test.go: the COMPILE-ONLY STUB
// block at the bottom declares the seams the code writer must provide (restoreRun, restoreStopGrace, mailRootCAs).
// The code writer (M6-C18-C) deletes EXACTLY THAT BLOCK and replaces it with the production declarations in
// cmd_restore.go / cmd_mailtest.go. Nothing above the stub block may be changed by the code writer.
//
// Red expected now: `restore` is an unknown verb (exit 2); the restoreStopGrace stub is 0; mail-test fails its first
// send (FAILED_PERM) because the mailRootCAs stub is nil, so the sink's CA is not trusted; once that is wired, the
// CRITICAL sample is still missing (5 mails instead of 6).

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/app"
	"aam/internal/paths"
	"aam/internal/restore"
	"aam/internal/testsupport/smtpsink"
)

// restoreWin is a WinOps fake for the restore and mail-test tests: elevation is settable, Event Log ids are recorded.
type restoreWin struct {
	elevated bool
	eventIDs []int
}

func (w *restoreWin) IsWindowsService() (bool, error)     { return false, nil }
func (w *restoreWin) IsElevated() bool                    { return w.elevated }
func (w *restoreWin) CurrentUser() string                 { return `HOST\admin` }
func (w *restoreWin) ServiceState(string) (string, error) { return "stopped", nil }
func (w *restoreWin) RunService(context.Context) int      { return 0 }
func (w *restoreWin) EventLog(id int, _ string, _ string) error {
	w.eventIDs = append(w.eventIDs, id)
	return nil
}

// restoreRig is one CLI invocation environment: temp Root and Bin, a config.toml, the fake WinOps and the stdout/stderr buffers.
type restoreRig struct {
	env  Env
	p    paths.Paths
	win  *restoreWin
	out  *bytes.Buffer
	errb *bytes.Buffer
}

// newRestoreRig writes cfgTOML to Root\config.toml (when non-empty) and returns the rig. now is fixed.
func newRestoreRig(t *testing.T, elevated bool, cfgTOML string) *restoreRig {
	t.Helper()
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if cfgTOML != "" {
		writeTestFile(t, p.Config(), cfgTOML)
	}
	win := &restoreWin{elevated: elevated}
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}
	fixed := time.Date(2026, time.November, 29, 9, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	return &restoreRig{
		env: Env{
			Stdin:  strings.NewReader(""),
			Stdout: out,
			Stderr: errb,
			Paths:  p,
			Now:    func() time.Time { return fixed },
			Win:    win,
		},
		p:    p,
		win:  win,
		out:  out,
		errb: errb,
	}
}

// fakeRestore installs ret as the restoreRun seam and records every restore.Env it receives. The seam is restored at cleanup.
func fakeRestore(t *testing.T, ret int) *[]restore.Env {
	t.Helper()
	var calls []restore.Env
	prev := restoreRun
	restoreRun = func(_ context.Context, e restore.Env) int {
		calls = append(calls, e)
		return ret
	}
	t.Cleanup(func() { restoreRun = prev })
	return &calls
}

// restoreCfgTOML is a valid whole_drive config (same shape as cfgForDecide in cmd_decide_test.go) with the SMTP host and port given.
func restoreCfgTOML(t *testing.T, smtpHost string, smtpPort int) string {
	t.Helper()
	return `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "whole_drive"
path = ` + strconv.Quote(t.TempDir()) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 22:00"
[notifications]
smtp_host = ` + strconv.Quote(smtpHost) + `
smtp_port = ` + strconv.Itoa(smtpPort) + `
smtp_username = "alerts@example.test"
sender = "alerts@example.test"
alerts = ["ops@example.test"]
`
}

// CLI-004 (restore row, 22 s6.1 step 5): the cli does not refuse `restore` when not elevated. restore.Run self-elevates
// (23 s6.1); the exit code it returns (3 when the UAC prompt was declined) is passed through unchanged.
func TestCLI004_RestoreNotRefusedWhenNotElevated(t *testing.T) {
	rig := newRestoreRig(t, false, restoreCfgTOML(t, "smtp.gmail.com", 587))
	calls := fakeRestore(t, ExitNotElevated)

	code := Run(rig.env, []string{"restore"})
	if code != ExitNotElevated {
		t.Fatalf("restore not elevated: exit=%d, want %d passed through from restore.Run (stderr=%q)", code, ExitNotElevated, rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("restore not elevated: restore.Run called %d times, want 1", len(*calls))
	}
	if strings.Contains(rig.errb.String(), "needs administrator rights") {
		t.Errorf("restore not elevated: cli printed the elevation refusal; restore must not be refused by the cli (stderr=%q)", rig.errb.String())
	}
}

// CLI-004 (restore row, 22 s3.1): the verb builds restore.Env from the config, the secrets store, a rclone Tool, the real
// WinOps (restore.NewWinOps) and the cli's In, Out, Now and Paths, then calls restore.Run and returns its code.
func TestCLI004_RestoreBuildsEnvFromConfig(t *testing.T) {
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.gmail.com", 587))
	calls := fakeRestore(t, ExitOK)

	code := Run(rig.env, []string{"restore"})
	if code != ExitOK {
		t.Fatalf("restore elevated: exit=%d, want %d (stdout=%q stderr=%q)", code, ExitOK, rig.out.String(), rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("restore elevated: restore.Run called %d times, want 1", len(*calls))
	}
	e := (*calls)[0]

	if !reflect.DeepEqual(e.Paths, rig.p) {
		t.Errorf("Env.Paths = %+v, want the cli paths %+v", e.Paths, rig.p)
	}
	if e.In != rig.env.Stdin {
		t.Errorf("Env.In is not the cli Stdin")
	}
	if e.Out != rig.env.Stdout {
		t.Errorf("Env.Out is not the cli Stdout")
	}
	if e.Config == nil {
		t.Fatalf("Env.Config is nil; the verb must load config.toml (22 s6.1 table: restore needs config)")
	}
	if e.Config.Source.Mode != "whole_drive" || e.Config.FirmName != "Test Firm" {
		t.Errorf("Env.Config = mode %q firm %q, want the values of the config file", e.Config.Source.Mode, e.Config.FirmName)
	}
	if e.Secrets == nil {
		t.Errorf("Env.Secrets is nil; the verb must open the secrets store (DPAPI) under Root")
	}
	if e.Tool == nil {
		t.Errorf("Env.Tool is nil; the verb must build the rclone Tool for p.RcloneExe()")
	}
	if e.Win == nil || reflect.TypeOf(e.Win) != reflect.TypeOf(restore.NewWinOps()) {
		t.Errorf("Env.Win has type %T, want the production WinOps from restore.NewWinOps()", e.Win)
	}
	if e.Now == nil || !e.Now().Equal(rig.env.Now()) {
		t.Errorf("Env.Now does not return the cli clock")
	}
	if e.Log == nil {
		t.Errorf("Env.Log is nil; the verb must pass an app log (applog under Root\\logs)")
	}
}

// CLI-004 (restore row, 22 s6.1 step 7): an invalid config.toml stops the verb before restore.Run, exit 5,
// Event Log 190 (22 s6.1 step 7, same as the other verbs that need config).
func TestCLI004_RestoreInvalidConfigExit5(t *testing.T) {
	rig := newRestoreRig(t, true, "this is = not [valid\n")
	calls := fakeRestore(t, ExitOK)

	code := Run(rig.env, []string{"restore"})
	if code != ExitConfig {
		t.Fatalf("restore with invalid config: exit=%d, want %d (stderr=%q)", code, ExitConfig, rig.errb.String())
	}
	if len(*calls) != 0 {
		t.Errorf("restore with invalid config: restore.Run was called %d times, want 0", len(*calls))
	}
	n := 0
	for _, id := range rig.win.eventIDs {
		if id == 190 {
			n++
		}
	}
	if n != 1 {
		t.Errorf("restore with invalid config: Event Log 190 count = %d, want 1 (ids=%v)", n, rig.win.eventIDs)
	}
}

// CLI-004 (restore row): every code restore.Run returns reaches the process unchanged (0 restored, 1 failed, 3 elevation declined).
func TestCLI004_RestoreExitCodesPassThrough(t *testing.T) {
	for _, want := range []int{ExitOK, ExitFail, ExitNotElevated} {
		rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.gmail.com", 587))
		calls := fakeRestore(t, want)
		if got := Run(rig.env, []string{"restore"}); got != want {
			t.Errorf("restore.Run returned %d: cli exit=%d, want the same code", want, got)
		}
		if len(*calls) != 1 {
			t.Errorf("restore.Run returned %d: called %d times, want 1", want, len(*calls))
		}
	}
}

// CLI-004 (restore row, 23 s6.9): the rclone Tool used by restore gets a SHORT stop grace. Spec 23 s6.9 needs the copy
// killed within about 5 s of a console close, so the grace is at most 5 s and below the service grace app.StopGrace (20 s).
func TestCLI004_RestoreStopGraceIsShort(t *testing.T) {
	if restoreStopGrace <= 0 || restoreStopGrace > 5*time.Second {
		t.Errorf("restoreStopGrace = %v, want > 0 and <= 5 s (23 s6.9)", restoreStopGrace)
	}
	if restoreStopGrace >= app.StopGrace {
		t.Errorf("restoreStopGrace = %v must be shorter than app.StopGrace = %v", restoreStopGrace, app.StopGrace)
	}
}

// CLI-034 (M6 half, 22 s13): `mail-test --samples` sends the plain test mail and one sample per kind, including the
// CRITICAL one, all to the alerts list, and exits 0. Real SMTP through the loopback smtpsink with STARTTLS and AUTH.
// Expected count: 1 test mail (reports fall back to alerts, so no second test mail) + 5 samples (ACTION, CRITICAL,
// WARNING, RESOLVED, INFO) = 6. Spec 14 s6.15 lists only four samples; spec 22 says CRITICAL. See the report.
func TestCLI034_MailTestSamplesOnePerKindIncludingCritical(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	host, port := sink.Addr()

	prevCAs := mailRootCAs
	mailRootCAs = sink.CA()
	t.Cleanup(func() { mailRootCAs = prevCAs })

	rig := newRestoreRig(t, true, restoreCfgTOML(t, host, port))

	// Store the SMTP app password through the real verb (hidden input is read from Stdin when no console is attached).
	rig.env.Stdin = strings.NewReader("app-password\n")
	if code := Run(rig.env, []string{"set-secret", "smtp_password"}); code != ExitOK {
		t.Fatalf("set-secret smtp_password: exit=%d (stderr=%q)", code, rig.errb.String())
	}

	rig.env.Stdin = strings.NewReader("")
	rig.out.Reset()
	rig.errb.Reset()
	code := Run(rig.env, []string{"mail-test", "--samples"})
	if code != ExitOK {
		t.Fatalf("mail-test --samples: exit=%d, want 0 (stdout=%q stderr=%q)", code, rig.out.String(), rig.errb.String())
	}
	if n := strings.Count(rig.out.String(), "Email "); n != 6 {
		t.Errorf("mail-test --samples printed %d mail lines, want 6 (stdout=%q)", n, rig.out.String())
	}
	if strings.Contains(rig.out.String(), "FAILED") {
		t.Errorf("mail-test --samples printed FAILED (stdout=%q)", rig.out.String())
	}

	mails := sink.Mails()
	if len(mails) != 6 {
		t.Fatalf("smtpsink received %d mails, want 6 (1 test + 5 samples incl. CRITICAL)", len(mails))
	}
	critical := 0
	for i, m := range mails {
		if len(m.To) != 1 || m.To[0] != "ops@example.test" {
			t.Errorf("mail %d To = %v, want only the alerts list [ops@example.test]", i, m.To)
		}
		if strings.HasPrefix(m.Subject, "[AAM Backup CRITICAL] ") {
			critical++
		}
	}
	if critical != 1 {
		t.Errorf("mails with subject prefix [AAM Backup CRITICAL] = %d, want exactly 1 (subjects=%v)", critical, subjectsOf(mails))
	}
}

func subjectsOf(ms []smtpsink.Mail) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Subject)
	}
	return out
}

// writeTestFile writes content to path with 0600, failing the test on error.
func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// denyOwnRead makes path unreadable for the current user with an icacls deny ACE (the way a standard user meets
// Root, 03 s10.1) and checks that os.ReadFile now fails with fs.ErrPermission. It skips when icacls cannot do it
// here. The ACL is reset at cleanup, before t.TempDir removes the folder.
func denyOwnRead(t *testing.T, path string) {
	t.Helper()
	user := os.Getenv("USERNAME")
	if user == "" {
		t.Skip("USERNAME not set; cannot build a read-deny ACE")
	}
	if out, err := exec.Command("icacls", path, "/deny", user+":(R)").CombinedOutput(); err != nil {
		t.Skipf("icacls deny not available: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("icacls", path, "/reset").Run() })
	if _, err := os.ReadFile(path); !errors.Is(err, fs.ErrPermission) {
		t.Skipf("config.toml still readable after deny ACE (err=%v); cannot reach the permission path", err)
	}
}

// CLI-004 (restore row, 22 s6.1 step 5, D-215): not elevated and config.toml unreadable (access denied) -> the verb does
// not exit 3 itself and writes no Event Log 190. restoreRun is called with Config nil so restore.Run self-elevates, and
// its code is returned unchanged.
func TestCLI004_RestoreUnreadableConfigNotElevatedHandsToRun(t *testing.T) {
	rig := newRestoreRig(t, false, restoreCfgTOML(t, "smtp.gmail.com", 587))
	denyOwnRead(t, rig.p.Config())
	calls := fakeRestore(t, ExitOK)

	code := Run(rig.env, []string{"restore"})
	if code != ExitOK {
		t.Fatalf("unreadable config, not elevated: exit=%d, want %d passed through from restore.Run (stderr=%q)", code, ExitOK, rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("unreadable config, not elevated: restore.Run called %d times, want 1", len(*calls))
	}
	e := (*calls)[0]
	if e.Config != nil {
		t.Errorf("Env.Config = %+v, want nil so that restore.Run elevates before it needs the config", e.Config)
	}
	if e.Tool != nil || e.Secrets != nil {
		t.Errorf("Env.Tool/Secrets set (%v/%v), want nil on the not-elevated hand-over", e.Tool != nil, e.Secrets != nil)
	}
	if !reflect.DeepEqual(e.Paths, rig.p) {
		t.Errorf("Env.Paths = %+v, want the cli paths %+v", e.Paths, rig.p)
	}
	if e.In != rig.env.Stdin || e.Out != rig.env.Stdout {
		t.Errorf("Env.In/Out are not the cli Stdin/Stdout")
	}
	if e.Win == nil || reflect.TypeOf(e.Win) != reflect.TypeOf(restore.NewWinOps()) {
		t.Errorf("Env.Win has type %T, want the production WinOps from restore.NewWinOps()", e.Win)
	}
	if strings.Contains(rig.errb.String(), "needs administrator rights") {
		t.Errorf("cli printed its own elevation refusal (stderr=%q)", rig.errb.String())
	}
	for _, id := range rig.win.eventIDs {
		if id == 190 {
			t.Errorf("Event Log 190 written for an unreadable (not invalid) config; ids=%v", rig.win.eventIDs)
		}
	}
}

// CLI-004 (restore row, 22 s6.1 step 7): not elevated and config.toml invalid (not a permission error) -> exit 5 and
// Event Log 190 as before; restore.Run is not called.
func TestCLI004_RestoreInvalidConfigNotElevatedExit5(t *testing.T) {
	rig := newRestoreRig(t, false, "this is = not [valid\n")
	calls := fakeRestore(t, ExitOK)

	code := Run(rig.env, []string{"restore"})
	if code != ExitConfig {
		t.Fatalf("invalid config, not elevated: exit=%d, want %d (stderr=%q)", code, ExitConfig, rig.errb.String())
	}
	if len(*calls) != 0 {
		t.Errorf("invalid config, not elevated: restore.Run was called %d times, want 0", len(*calls))
	}
	n := 0
	for _, id := range rig.win.eventIDs {
		if id == 190 {
			n++
		}
	}
	if n != 1 {
		t.Errorf("invalid config, not elevated: Event Log 190 count = %d, want 1 (ids=%v)", n, rig.win.eventIDs)
	}
}
