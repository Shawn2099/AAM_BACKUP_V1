package cli

// D-239 tests (M6 restore fixes, B1 and M2). Package cli so the tests can swap the consoleOwnedByThisProcess seam and
// reuse the restoreWin / newRestoreRig / restoreCfgTOML / d231Logs fixtures.
//
// B1: cmdRestore runs restoreVerb, then waitBeforeClose prints "Press Enter to close." and reads one line, only when
// this process owns its console. Every exit path of restore is covered (success, error, invalid config, usage).
// M2: Run does not open the app log for `restore` when not elevated (no WARN before the UAC prompt).

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"aam/internal/restore"
)

// d239Owned replaces the consoleOwnedByThisProcess seam with a fixed answer for the duration of the test.
func d239Owned(t *testing.T, owned bool) {
	t.Helper()
	prev := consoleOwnedByThisProcess
	consoleOwnedByThisProcess = func() bool { return owned }
	t.Cleanup(func() { consoleOwnedByThisProcess = prev })
}

// d239Reader counts Read calls so a test can see whether the wait read from stdin.
type d239Reader struct {
	r     io.Reader
	reads int
}

func (d *d239Reader) Read(p []byte) (int, error) {
	d.reads++
	return d.r.Read(p)
}

const d239Prompt = "Press Enter to close."

// d239RestoreRun installs a restoreRun seam that writes doneText to Env.Out (when non-empty) and returns ret.
func d239RestoreRun(t *testing.T, ret int, doneText string) {
	t.Helper()
	prev := restoreRun
	restoreRun = func(_ context.Context, e restore.Env) int {
		if doneText != "" {
			_, _ = io.WriteString(e.Out, doneText)
		}
		return ret
	}
	t.Cleanup(func() { restoreRun = prev })
}

// TestD239_WaitPrintedAndReadWhenConsoleOwned: on success, error, invalid config and usage, the prompt is printed
// once after the verb's own output, stdin is read, and the exit code is still the verb's code.
func TestD239_WaitPrintedAndReadWhenConsoleOwned(t *testing.T) {
	d239Owned(t, true)
	cases := []struct {
		name     string
		cfg      string
		args     []string
		ret      int
		wantCode int
		doneText string
	}{
		{"success", restoreCfgTOML(t, "smtp.gmail.com", 587), []string{"restore"}, ExitOK, ExitOK, "restore done\n"},
		{"error", restoreCfgTOML(t, "smtp.gmail.com", 587), []string{"restore"}, ExitFail, ExitFail, "restore failed\n"},
		{"invalid_config", "this is = not [valid\n", []string{"restore"}, ExitOK, ExitConfig, ""},
		{"usage_positional", restoreCfgTOML(t, "smtp.gmail.com", 587), []string{"restore", "extra"}, ExitOK, ExitUsage, ""},
		{"usage_bad_flag", restoreCfgTOML(t, "smtp.gmail.com", 587), []string{"restore", "-nope"}, ExitOK, ExitUsage, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newRestoreRig(t, true, tc.cfg)
			d239RestoreRun(t, tc.ret, tc.doneText)
			rd := &d239Reader{r: strings.NewReader("\n")}
			rig.env.Stdin = rd

			if code := Run(rig.env, tc.args); code != tc.wantCode {
				t.Fatalf("exit=%d, want %d (stdout=%q stderr=%q)", code, tc.wantCode, rig.out.String(), rig.errb.String())
			}
			out := rig.out.String()
			all := out + rig.errb.String()
			if strings.Count(all, d239Prompt) != 1 {
				t.Errorf("prompt count = %d, want 1; stdout=%q stderr=%q", strings.Count(all, d239Prompt), out, rig.errb.String())
			}
			if tc.doneText != "" && strings.Index(out, tc.doneText) > strings.Index(out, d239Prompt) {
				t.Errorf("prompt printed before the verb's output; stdout=%q", out)
			}
			if rd.reads == 0 {
				t.Errorf("stdin was not read: the verb must wait for Enter")
			}
		})
	}
}

// TestD239_NoWaitWhenConsoleNotOwned: a console shared with a shell (or none) gets no prompt and no read.
func TestD239_NoWaitWhenConsoleNotOwned(t *testing.T) {
	d239Owned(t, false)
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.gmail.com", 587))
	d239RestoreRun(t, ExitFail, "restore failed\n")
	rd := &d239Reader{r: strings.NewReader("\n")}
	rig.env.Stdin = rd

	if code := Run(rig.env, []string{"restore"}); code != ExitFail {
		t.Fatalf("exit=%d, want %d", code, ExitFail)
	}
	if strings.Contains(rig.out.String(), d239Prompt) || strings.Contains(rig.errb.String(), d239Prompt) {
		t.Errorf("prompt printed with a shared console; stdout=%q stderr=%q", rig.out.String(), rig.errb.String())
	}
	if rd.reads != 0 {
		t.Errorf("stdin read %d times with a shared console, want 0", rd.reads)
	}
}

// TestD239_ClosedStdinReturnsPromptly: EOF and a read error on stdin both end the wait at once (no hang).
func TestD239_ClosedStdinReturnsPromptly(t *testing.T) {
	d239Owned(t, true)

	eofR, eofW := io.Pipe()
	_ = eofW.Close()
	errR, errW := io.Pipe()
	_ = errW.CloseWithError(errors.New("stdin closed"))

	for name, in := range map[string]io.Reader{"eof": eofR, "read_error": errR} {
		t.Run(name, func(t *testing.T) {
			rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.gmail.com", 587))
			d239RestoreRun(t, ExitOK, "")
			rig.env.Stdin = in

			done := make(chan int, 1)
			go func() { done <- Run(rig.env, []string{"restore"}) }()
			select {
			case code := <-done:
				if code != ExitOK {
					t.Errorf("exit=%d, want %d", code, ExitOK)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("restore hung waiting for Enter on a closed stdin")
			}
			if !strings.Contains(rig.out.String(), d239Prompt) {
				t.Errorf("prompt not printed; stdout=%q", rig.out.String())
			}
		})
	}
}

// TestD239_NilStdinNoPanic: a nil Stdin skips the read and still prints the prompt.
func TestD239_NilStdinNoPanic(t *testing.T) {
	d239Owned(t, true)
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.gmail.com", 587))
	d239RestoreRun(t, ExitOK, "")
	rig.env.Stdin = nil
	if code := Run(rig.env, []string{"restore"}); code != ExitOK {
		t.Fatalf("exit=%d, want %d", code, ExitOK)
	}
	if !strings.Contains(rig.out.String(), d239Prompt) {
		t.Errorf("prompt not printed with nil stdin; stdout=%q", rig.out.String())
	}
}

// TestD239_NotElevatedRestoreOpensNoLog: restore run by a standard user opens no app log and prints no WARN before
// the elevation prompt; restore.Run receives a non-nil logger (a discarding one).
func TestD239_NotElevatedRestoreOpensNoLog(t *testing.T) {
	d239Owned(t, false)
	rig := newRestoreRig(t, false, restoreCfgTOML(t, "smtp.gmail.com", 587))
	var gotNil bool
	prev := restoreRun
	restoreRun = func(_ context.Context, e restore.Env) int {
		gotNil = e.Log == nil
		return ExitNotElevated
	}
	t.Cleanup(func() { restoreRun = prev })

	if code := Run(rig.env, []string{"restore"}); code != ExitNotElevated {
		t.Fatalf("exit=%d, want %d (stderr=%q)", code, ExitNotElevated, rig.errb.String())
	}
	if got := d231Logs(t, rig.p); len(got) != 0 {
		t.Errorf("not elevated restore opened app log(s) %v, want none", got)
	}
	if strings.Contains(rig.errb.String(), "WARN") {
		t.Errorf("WARN printed before elevation; stderr=%q", rig.errb.String())
	}
	if gotNil {
		t.Errorf("restore.Run got a nil Log; want a discarding logger")
	}
}

// TestD239_ElevatedRestoreStillOpensLog: the elevated copy opens the app log as before.
func TestD239_ElevatedRestoreStillOpensLog(t *testing.T) {
	d239Owned(t, false)
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.gmail.com", 587))
	d239RestoreRun(t, ExitOK, "")
	if code := Run(rig.env, []string{"restore"}); code != ExitOK {
		t.Fatalf("exit=%d, want %d", code, ExitOK)
	}
	if got := d231Logs(t, rig.p); len(got) != 1 {
		t.Errorf("elevated restore app logs = %v, want exactly one", got)
	}
}
