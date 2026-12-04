package cli

// D-214 and D-231 tests (M6-C18 follow-up). Package cli (not cli_test) so the tests reach printConfigProblems
// and openVerbLog, and reuse the restoreWin / newRestoreRig / restoreCfgTOML fixtures of cmd_restore_test.go.
//
// D-214: printConfigProblems (cmd_restore.go) prints each error-level problem of a *config.Invalid as
// "<key> (line N): <msg>" on the given writer and returns the first problem's message for the Event Log.
// cmd_run.go and cmd_mailtest.go use it; an Invalid config keeps exit 5 (ExitConfig) and one Event Log 190.
//
// D-231: Run (main.go) opens the app log once for every verb except version, after the elevation gate, puts it in
// Env.Log and closes it when Run returns. With no Root (zero Paths) no log is opened and no ./logs is created.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/restore"
)

// d214BogusCfg returns a valid restore config with one unknown key at the top level (before any [table], so the key
// is "bogus_key" and not "notifications.bogus_key"), and the line that key is on.
func d214BogusCfg(t *testing.T) (string, int) {
	t.Helper()
	return "bogus_key = 1\n" + restoreCfgTOML(t, "smtp.example.test", 587), 1
}

// d214Count returns how many times id occurs in ids.
func d214Count(ids []int, id int) int {
	n := 0
	for _, x := range ids {
		if x == id {
			n++
		}
	}
	return n
}

// TestD214_PrintConfigProblemsFormatsErrors checks the printer directly: every problem of an *config.Invalid is
// one "key (line N): msg" line, in order, and the returned message is the first problem's message.
func TestD214_PrintConfigProblemsFormatsErrors(t *testing.T) {
	var buf bytes.Buffer
	err := &config.Invalid{Problems: []config.Problem{
		{Key: "cloud.bucket", Line: 4, Severity: config.SevError, Msg: "bucket is required"},
		{Key: "nas.path", Line: 9, Severity: config.SevError, Msg: "nas.path is not a folder"},
	}}
	msg := printConfigProblems(&buf, err)
	want := "cloud.bucket (line 4): bucket is required\nnas.path (line 9): nas.path is not a folder\n"
	if buf.String() != want {
		t.Errorf("printed %q, want %q", buf.String(), want)
	}
	if msg != "bucket is required" {
		t.Errorf("returned message %q, want the first problem's message", msg)
	}
}

// TestD214_PrintConfigProblemsOtherErrors: an error that is not *config.Invalid prints nothing and is returned as
// its own text; a wrapped *config.Invalid is still found (errors.As).
func TestD214_PrintConfigProblemsOtherErrors(t *testing.T) {
	var buf bytes.Buffer
	if msg := printConfigProblems(&buf, errors.New("disk on fire")); msg != "disk on fire" {
		t.Errorf("plain error: message %q, want its own text", msg)
	}
	if buf.Len() != 0 {
		t.Errorf("plain error printed %q, want nothing", buf.String())
	}

	buf.Reset()
	wrapped := errors.Join(errors.New("load"), &config.Invalid{Problems: []config.Problem{
		{Key: "guards.max_delete_percent", Line: 2, Severity: config.SevError, Msg: "must be 0..100"},
	}})
	if msg := printConfigProblems(&buf, wrapped); msg != "must be 0..100" {
		t.Errorf("wrapped Invalid: message %q, want %q", msg, "must be 0..100")
	}
	if want := "guards.max_delete_percent (line 2): must be 0..100\n"; buf.String() != want {
		t.Errorf("wrapped Invalid printed %q, want %q", buf.String(), want)
	}
}

// TestD214_RestoreInvalidConfigPrintsProblem: `restore` with an unknown key prints "key (line N): msg" on
// Stderr, exits ExitConfig (5), writes Event Log 190 once and never reaches restore.Run.
func TestD214_RestoreInvalidConfigPrintsProblem(t *testing.T) {
	cfg, line := d214BogusCfg(t)
	rig := newRestoreRig(t, true, cfg)
	calls := fakeRestore(t, ExitOK)

	if code := Run(rig.env, []string{"restore"}); code != ExitConfig {
		t.Fatalf("exit=%d, want %d (stderr=%q)", code, ExitConfig, rig.errb.String())
	}
	if ExitConfig != 5 {
		t.Errorf("ExitConfig = %d, want 5", ExitConfig)
	}
	wantLine := "bogus_key (line " + strconv.Itoa(line) + "): unknown setting bogus_key\n"
	if !strings.Contains(rig.errb.String(), wantLine) {
		t.Errorf("stderr lacks %q; stderr=%q", wantLine, rig.errb.String())
	}
	if n := d214Count(rig.win.eventIDs, 190); n != 1 {
		t.Errorf("Event Log 190 count = %d, want 1 (ids=%v)", n, rig.win.eventIDs)
	}
	if len(*calls) != 0 {
		t.Errorf("restore.Run called %d times with an invalid config, want 0", len(*calls))
	}
}

// TestD214_RunAndMailTestPrintProblem: `run` and `mail-test` with the same invalid config print the same line,
// exit ExitConfig and write Event Log 190 once each.
func TestD214_RunAndMailTestPrintProblem(t *testing.T) {
	cfg, line := d214BogusCfg(t)
	wantLine := "bogus_key (line " + strconv.Itoa(line) + "): unknown setting bogus_key\n"

	for _, args := range [][]string{{"run", "backup", "--target", "cloud"}, {"mail-test"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			rig := newRestoreRig(t, true, cfg)
			if code := Run(rig.env, args); code != ExitConfig {
				t.Fatalf("exit=%d, want %d (stderr=%q)", code, ExitConfig, rig.errb.String())
			}
			if !strings.Contains(rig.errb.String(), wantLine) {
				t.Errorf("stderr lacks %q; stderr=%q", wantLine, rig.errb.String())
			}
			if n := d214Count(rig.win.eventIDs, 190); n != 1 {
				t.Errorf("Event Log 190 count = %d, want 1 (ids=%v)", n, rig.win.eventIDs)
			}
		})
	}
}

// d231Logs returns the names of the app log files in the rig's logs directory.
func d231Logs(t *testing.T, p paths.Paths) []string {
	t.Helper()
	ents, err := os.ReadDir(p.LogsDir())
	if err != nil {
		t.Fatalf("read logs dir: %v", err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "aam-") && strings.HasSuffix(e.Name(), ".jsonl") {
			out = append(out, e.Name())
		}
	}
	return out
}

// TestD231_VersionOpensNoLog: the version verb opens no app log.
func TestD231_VersionOpensNoLog(t *testing.T) {
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.example.test", 587))
	if code := Run(rig.env, []string{"version"}); code != ExitOK {
		t.Fatalf("version exit=%d, want 0 (stderr=%q)", code, rig.errb.String())
	}
	if got := d231Logs(t, rig.p); len(got) != 0 {
		t.Errorf("version opened app log(s) %v, want none", got)
	}
}

// TestD231_VerbOpensOneLogSharedWithRestore: restore opens exactly one app log, puts it in Env.Log (the fake
// restore.Run writes a probe through it, and the probe lands in that file), and the file is closed when Run returns
// (the handle is released, so the file can be removed on Windows).
func TestD231_VerbOpensOneLogSharedWithRestore(t *testing.T) {
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.example.test", 587))
	const probe = "d231-probe-line"
	var gotLog bool
	prev := restoreRun
	restoreRun = func(_ context.Context, e restore.Env) int {
		gotLog = e.Log != nil
		if e.Log != nil {
			e.Log.Info(probe)
		}
		return ExitOK
	}
	t.Cleanup(func() { restoreRun = prev })

	if code := Run(rig.env, []string{"restore"}); code != ExitOK {
		t.Fatalf("restore exit=%d, want 0 (stderr=%q)", code, rig.errb.String())
	}
	if !gotLog {
		t.Fatal("restore.Run got a nil Log; Run must pass the app log down")
	}
	logs := d231Logs(t, rig.p)
	if len(logs) != 1 {
		t.Fatalf("app logs after restore = %v, want exactly one file", logs)
	}
	data, err := os.ReadFile(filepath.Join(rig.p.LogsDir(), logs[0]))
	if err != nil {
		t.Fatalf("read app log: %v", err)
	}
	if !strings.Contains(string(data), probe) {
		t.Errorf("probe written through Env.Log is not in %s", logs[0])
	}
	if err := os.Remove(filepath.Join(rig.p.LogsDir(), logs[0])); err != nil {
		t.Errorf("app log not released after Run returned: %v", err)
	}
}

// TestD231_ZeroRootCreatesNoLogsDir: with zero Paths (no Root), openVerbLog returns a discarding logger and creates
// no logs directory under the working directory, and a full Run of a verb does not create ./logs either.
func TestD231_ZeroRootCreatesNoLogsDir(t *testing.T) {
	wd := t.TempDir()
	prevWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(wd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prevWD) })

	env := Env{Paths: paths.Paths{}, Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}}
	log, closer := openVerbLog(env, env.Stderr)
	if log == nil {
		t.Fatal("openVerbLog returned a nil logger for zero Paths")
	}
	log.Info("nothing should be written")
	closer()
	if _, err := os.Stat(filepath.Join(wd, "logs")); !os.IsNotExist(err) {
		t.Errorf("./logs exists after openVerbLog with zero Paths (err=%v)", err)
	}

	fakeRestore(t, ExitOK)
	rig := newRestoreRig(t, true, restoreCfgTOML(t, "smtp.example.test", 587))
	rig.env.Paths = paths.Paths{}
	_ = Run(rig.env, []string{"restore"})
	if _, err := os.Stat(filepath.Join(wd, "logs")); !os.IsNotExist(err) {
		t.Errorf("./logs exists after Run with zero Paths (err=%v)", err)
	}
}
