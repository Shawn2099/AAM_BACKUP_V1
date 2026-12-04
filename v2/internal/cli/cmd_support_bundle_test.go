package cli

// M6-C19-T tests (test writer) for the `aam support-bundle [--out DIR] [--no-filenames]` verb.
// Spec: 22 s6.1 step 5 (elevation: every verb except version, support-bundle listed; exit 3, nothing else runs), 22 s6.1
// table ("needs config: no", support.Build), 22 s6 support-bundle line (prints "Support bundle written: <path>", exit 0;
// error exit 1; --out default Root\support), 22 s13 CLI-004 (support row) and CLI-039 (default out path under Root\support),
// 24 s3 (Env: store opened with store.ModeTool; Options: OutDir, NoFileNames), 24 s6 step 0, 24 s11 and 24 s6.9-step 3.9
// (the client-file-names warning is printed when the names are included).
//
// Flag spelling: spec 24 s3, s6 step 3.9 and s11 name the flag `--no-filenames`; this file uses that spelling. See the
// report for the conflicting spelling in the milestone brief.
//
// Seam: the verb calls the package-level var `supportBuild` (same idea as restoreRun in cmd_restore.go). The tests
// replace it with a recorder. The COMPILE-ONLY STUB block at the bottom declares the seam; the code writer (M6-C19-C)
// deletes EXACTLY that block and declares the same name in cmd_support_bundle.go. Nothing above the stub may change.
//
// Red expected now: `support-bundle` is not in the verb switch of main.go, so every Run call returns exit 2 (unknown).

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/support"
)

// sbWrittenPrefix is the start of the success line of the verb (22 s6).
const sbWrittenPrefix = "Support bundle written: "

// sbNamesWarning is the warning printed on every run that includes client file names (24 s6 step 3.9).
const sbNamesWarning = "This bundle can contain the names of client files and folders, and it contains the e-mail addresses from the settings. Send it only to support."

// sbWin is a WinOps fake: elevation is settable and Event Log ids are recorded.
type sbWin struct {
	elevated bool
	eventIDs []int
}

func (w *sbWin) IsWindowsService() (bool, error)     { return false, nil }
func (w *sbWin) IsElevated() bool                    { return w.elevated }
func (w *sbWin) CurrentUser() string                 { return `HOST\admin` }
func (w *sbWin) ServiceState(string) (string, error) { return "stopped", nil }
func (w *sbWin) RunService(context.Context) int      { return 0 }
func (w *sbWin) EventLog(id int, _ string, _ string) error {
	w.eventIDs = append(w.eventIDs, id)
	return nil
}

// sbRig is one CLI invocation: temp Root and Bin (EnsureDirs), an optional config.toml, the fake WinOps and the buffers.
type sbRig struct {
	env       Env
	p         paths.Paths
	win       *sbWin
	out, errb *bytes.Buffer
}

func newSBRig(t *testing.T, elevated bool, cfgTOML string) *sbRig {
	t.Helper()
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if cfgTOML != "" {
		sbWriteFile(t, p.Config(), cfgTOML)
	}
	win := &sbWin{elevated: elevated}
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}
	fixed := time.Date(2026, time.November, 29, 9, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	return &sbRig{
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

// sbCall is one call of the support.Build seam: the Env and Options the verb built.
type sbCall struct {
	env  support.Env
	opts support.Options
}

// fakeSupportBuild installs a recorder as the supportBuild seam. It returns path and ret. The seam is restored at cleanup.
func fakeSupportBuild(t *testing.T, path string, ret error) *[]sbCall {
	t.Helper()
	var calls []sbCall
	prev := supportBuild
	supportBuild = func(_ context.Context, e support.Env, o support.Options) (string, error) {
		calls = append(calls, sbCall{env: e, opts: o})
		return path, ret
	}
	t.Cleanup(func() { supportBuild = prev })
	return &calls
}

// sbPrintedPath returns the path of the "Support bundle written: <path>" line of the output.
func sbPrintedPath(stdout string) (string, bool) {
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, sbWrittenPrefix) {
			return strings.TrimPrefix(line, sbWrittenPrefix), true
		}
	}
	return "", false
}

// sbWriteFile writes content to path with 0600, failing the test on error.
func sbWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sbCreateDB creates a migrated aam.db in p.Root, optionally writes a backup of it, and closes it.
func sbCreateDB(t *testing.T, p paths.Paths, now time.Time, withBackup bool) {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: p.Root, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("store.Open ModeCreate: %v", err)
	}
	if withBackup {
		if err := db.VacuumInto(context.Background(), p.DBBackup(now)); err != nil {
			_ = db.Close()
			t.Fatalf("VacuumInto backup: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close aam.db: %v", err)
	}
}

// CLI-004 (support-bundle row, 22 s6.1 step 5): not elevated -> exit 3, the message of the elevation table, support.Build
// never called, nothing written (no zip, no log, no database).
func TestCLI004_SupportBundleNotElevatedExit3NothingRuns(t *testing.T) {
	rig := newSBRig(t, false, "")
	calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)

	code := Run(rig.env, []string{"support-bundle"})
	if code != ExitNotElevated {
		t.Fatalf("support-bundle not elevated: exit=%d, want %d (stderr=%q)", code, ExitNotElevated, rig.errb.String())
	}
	if !strings.Contains(rig.errb.String(), "needs administrator rights") {
		t.Errorf("support-bundle not elevated: stderr=%q, want the elevation message", rig.errb.String())
	}
	if len(*calls) != 0 {
		t.Errorf("support-bundle not elevated: support.Build called %d times, want 0", len(*calls))
	}
	if _, err := os.Stat(rig.p.DB()); !os.IsNotExist(err) {
		t.Errorf("support-bundle not elevated: aam.db exists or stat failed: %v", err)
	}
	if entries, _ := os.ReadDir(rig.p.LogsDir()); len(entries) != 0 {
		t.Errorf("support-bundle not elevated: %d log files written, want 0", len(entries))
	}
	if entries, _ := os.ReadDir(rig.p.SupportDir()); len(entries) != 0 {
		t.Errorf("support-bundle not elevated: %d files in Root\\support, want 0", len(entries))
	}
}

// CLI-004 / 22 s3.1 (support row): elevated, no config and no database: support.Build is called once with the
// support.Env of the cli (Paths = the cli Paths, Store set) and the default Options (default out, no names skipped);
// the verb exits 0 and prints "Support bundle written: <path>" with the path Build returned.
func TestCLI004_SupportBundleElevatedCallsBuildWithCliEnv(t *testing.T) {
	rig := newSBRig(t, true, "")
	written := filepath.Join(rig.p.SupportDir(), "aam-support-20261129-090000.zip")
	calls := fakeSupportBuild(t, written, nil)

	code := Run(rig.env, []string{"support-bundle"})
	if code != ExitOK {
		t.Fatalf("support-bundle elevated: exit=%d, want %d (stdout=%q stderr=%q)", code, ExitOK, rig.out.String(), rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("support.Build called %d times, want 1", len(*calls))
	}
	c := (*calls)[0]
	if !reflect.DeepEqual(c.env.Paths, rig.p) {
		t.Errorf("support.Env.Paths = %+v, want the cli paths %+v", c.env.Paths, rig.p)
	}
	if c.env.Store == nil {
		t.Errorf("support.Env.Store is nil; the verb must open the database for support (ModeTool)")
	}
	if c.opts.NoFileNames {
		t.Errorf("default run: Options.NoFileNames = true, want false (client names are included unless --no-filenames)")
	}
	printed, ok := sbPrintedPath(rig.out.String())
	if !ok {
		t.Fatalf("stdout has no %q line: %q", sbWrittenPrefix, rig.out.String())
	}
	if printed != written {
		t.Errorf("printed path = %q, want the path Build returned %q", printed, written)
	}
}

// CLI-039 (22 s13): without --out the bundle goes under Root\support. This runs the real support.Build (no seam), so
// the zip is really written: the printed path is in Root\support, the file exists and it is a readable zip, exit 0.
func TestCLI039_SupportBundleDefaultOutIsRootSupportRealBuild(t *testing.T) {
	rig := newSBRig(t, true, "")

	code := Run(rig.env, []string{"support-bundle"})
	if code != ExitOK {
		t.Fatalf("support-bundle default out: exit=%d, want %d (stdout=%q stderr=%q)", code, ExitOK, rig.out.String(), rig.errb.String())
	}
	printed, ok := sbPrintedPath(rig.out.String())
	if !ok {
		t.Fatalf("stdout has no %q line: %q", sbWrittenPrefix, rig.out.String())
	}
	if filepath.Dir(printed) != filepath.Clean(rig.p.SupportDir()) {
		t.Errorf("default bundle written to %s, want directly under %s", printed, rig.p.SupportDir())
	}
	zr, err := zip.OpenReader(printed)
	if err != nil {
		t.Fatalf("bundle %s is not a readable zip: %v", printed, err)
	}
	_ = zr.Close()
}

// 22 s6 (--out DIR): the value of --out reaches Options.OutDir unchanged; the exit code and the printed path follow Build.
func TestCLI_SupportBundleOutFlagReachesOptions(t *testing.T) {
	rig := newSBRig(t, true, "")
	outDir := t.TempDir()
	written := filepath.Join(outDir, "aam-support-20261129-090000.zip")
	calls := fakeSupportBuild(t, written, nil)

	code := Run(rig.env, []string{"support-bundle", "--out", outDir})
	if code != ExitOK {
		t.Fatalf("support-bundle --out: exit=%d, want %d (stderr=%q)", code, ExitOK, rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("support.Build called %d times, want 1", len(*calls))
	}
	if got := (*calls)[0].opts.OutDir; got != outDir {
		t.Errorf("Options.OutDir = %q, want %q", got, outDir)
	}
	if printed, ok := sbPrintedPath(rig.out.String()); !ok || printed != written {
		t.Errorf("printed path = %q (found %v), want %q", printed, ok, written)
	}
}

// 22 s6 (--no-filenames, 24 s3 and s6 step 3.9): the flag sets Options.NoFileNames.
func TestCLI_SupportBundleNoFilenamesFlagSetsOption(t *testing.T) {
	rig := newSBRig(t, true, "")
	calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)

	code := Run(rig.env, []string{"support-bundle", "--no-filenames"})
	if code != ExitOK {
		t.Fatalf("support-bundle --no-filenames: exit=%d, want %d (stderr=%q)", code, ExitOK, rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("support.Build called %d times, want 1", len(*calls))
	}
	if !(*calls)[0].opts.NoFileNames {
		t.Errorf("Options.NoFileNames = false with --no-filenames, want true")
	}
	// L7 (CLI flow findings 2026-12-04): config.toml is still in the bundle, so the addresses are named.
	if !strings.Contains(rig.out.String(), "e-mail addresses from the settings") {
		t.Errorf("--no-filenames run does not warn about the e-mail addresses; stdout=%q", rig.out.String())
	}
	if strings.Contains(rig.out.String(), "names of client files") {
		t.Errorf("--no-filenames run warns about client file names; stdout=%q", rig.out.String())
	}
}

// 24 s6 step 3.9 and s11: without --no-filenames the bundle can hold client names, so the verb prints the warning on
// the run. The warning may go to stdout or stderr; both are searched.
func TestCLI_SupportBundleWarnsAboutClientFileNamesWhenIncluded(t *testing.T) {
	rig := newSBRig(t, true, "")
	fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)

	code := Run(rig.env, []string{"support-bundle"})
	if code != ExitOK {
		t.Fatalf("support-bundle: exit=%d, want %d (stderr=%q)", code, ExitOK, rig.errb.String())
	}
	if all := rig.out.String() + rig.errb.String(); !strings.Contains(all, sbNamesWarning) {
		t.Errorf("client file names warning not printed; stdout=%q stderr=%q", rig.out.String(), rig.errb.String())
	}
}

// 22 s6.1 table (support-bundle: needs config = no) and 24 s1 (the bundle must work when config is broken): an invalid
// config.toml does not stop the verb. No config error exit (5), no Event Log 190, support.Build is called, exit 0.
func TestCLI_SupportBundleDoesNotNeedConfig(t *testing.T) {
	rig := newSBRig(t, true, "this is = not [valid\n")
	calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)

	code := Run(rig.env, []string{"support-bundle"})
	if code != ExitOK {
		t.Fatalf("support-bundle with invalid config: exit=%d, want %d (stderr=%q)", code, ExitOK, rig.errb.String())
	}
	if len(*calls) != 1 {
		t.Errorf("support.Build called %d times with invalid config, want 1", len(*calls))
	}
	for _, id := range rig.win.eventIDs {
		if id == 190 {
			t.Errorf("Event Log 190 written for support-bundle; the verb does not load config")
		}
	}
}

// CLI-039 / 22 s6.1 step 5 (store opened in store.ModeTool, 24 s3): the Store function the verb passes to support.Env
// opens the database read-only in effect (quick check only, no restore, no migration, never creates).
func TestCLI_SupportBundleStoreOpenedToolMode(t *testing.T) {
	ctx := context.Background()

	t.Run("no database: error and nothing created", func(t *testing.T) {
		rig := newSBRig(t, true, "")
		calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)
		if code := Run(rig.env, []string{"support-bundle"}); code != ExitOK {
			t.Fatalf("support-bundle: exit=%d (stderr=%q)", code, rig.errb.String())
		}
		if len(*calls) != 1 {
			t.Fatalf("support.Build called %d times, want 1", len(*calls))
		}
		db, err := (*calls)[0].env.Store(ctx)
		if err == nil {
			_ = db.Close()
			t.Fatalf("Store opened a database although aam.db is missing (ModeTool never creates)")
		}
		if _, statErr := os.Stat(rig.p.DB()); !os.IsNotExist(statErr) {
			t.Errorf("aam.db was created by the support store open: %v", statErr)
		}
	})

	t.Run("corrupt database with a good backup: not restored, not moved", func(t *testing.T) {
		rig := newSBRig(t, true, "")
		now := rig.env.Now()
		sbCreateDB(t, rig.p, now, true)
		garbage := []byte("this is not a sqlite database\x00\x01garbage")
		sbWriteFile(t, rig.p.DB(), string(garbage))
		backup, err := os.ReadFile(rig.p.DBBackup(now))
		if err != nil {
			t.Fatalf("read backup: %v", err)
		}
		calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)
		if code := Run(rig.env, []string{"support-bundle"}); code != ExitOK {
			t.Fatalf("support-bundle: exit=%d (stderr=%q)", code, rig.errb.String())
		}

		db, err := (*calls)[0].env.Store(ctx)
		if err == nil {
			_ = db.Close()
			t.Fatalf("Store opened a corrupt database; ModeTool must not repair it")
		}
		if got, _ := os.ReadFile(rig.p.DB()); !bytes.Equal(got, garbage) {
			t.Errorf("aam.db changed by the store open (%d bytes)", len(got))
		}
		if got, _ := os.ReadFile(rig.p.DBBackup(now)); !bytes.Equal(got, backup) {
			t.Errorf("backup changed by the store open")
		}
		if corrupt, _ := filepath.Glob(filepath.Join(rig.p.Root, "aam.db.corrupt-*")); len(corrupt) != 0 {
			t.Errorf("aam.db.corrupt-* created by the store open: %v", corrupt)
		}
	})

	t.Run("healthy database: opened", func(t *testing.T) {
		rig := newSBRig(t, true, "")
		sbCreateDB(t, rig.p, rig.env.Now(), false)
		calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)
		if code := Run(rig.env, []string{"support-bundle"}); code != ExitOK {
			t.Fatalf("support-bundle: exit=%d (stderr=%q)", code, rig.errb.String())
		}
		db, err := (*calls)[0].env.Store(ctx)
		if err != nil {
			t.Fatalf("Store on a healthy database: %v", err)
		}
		if db == nil {
			t.Fatalf("Store returned no database and no error")
		}
		_ = db.Close()
	})
}

// 22 s6.1 step 1-4 and s6 exit codes: build error -> exit 1 with the reason; usage errors -> exit 2 and no Build call;
// -h -> usage on stdout, exit 0, no Build call.
func TestCLI_SupportBundleExitCodes(t *testing.T) {
	t.Run("build error exit 1", func(t *testing.T) {
		rig := newSBRig(t, true, "")
		calls := fakeSupportBuild(t, "", errors.New("disk full while writing the bundle"))
		if code := Run(rig.env, []string{"support-bundle"}); code != ExitFail {
			t.Fatalf("exit=%d, want %d", code, ExitFail)
		}
		if len(*calls) != 1 {
			t.Errorf("support.Build called %d times, want 1", len(*calls))
		}
		if !strings.Contains(rig.errb.String(), "disk full") {
			t.Errorf("stderr=%q, want the build error text", rig.errb.String())
		}
	})

	for _, args := range [][]string{
		{"support-bundle", "--nope"},
		{"support-bundle", "extra-positional"},
		{"support-bundle", "--out"},
	} {
		args := args
		t.Run("usage "+strings.Join(args[1:], " "), func(t *testing.T) {
			rig := newSBRig(t, true, "")
			calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)
			if code := Run(rig.env, args); code != ExitUsage {
				t.Fatalf("exit=%d, want %d (stderr=%q)", code, ExitUsage, rig.errb.String())
			}
			if len(*calls) != 0 {
				t.Errorf("support.Build called %d times on a usage error, want 0", len(*calls))
			}
		})
	}

	t.Run("help exit 0", func(t *testing.T) {
		rig := newSBRig(t, true, "")
		calls := fakeSupportBuild(t, filepath.Join(rig.p.SupportDir(), "x.zip"), nil)
		if code := Run(rig.env, []string{"support-bundle", "-h"}); code != ExitOK {
			t.Fatalf("support-bundle -h: exit=%d, want %d (stderr=%q)", code, ExitOK, rig.errb.String())
		}
		if rig.out.Len() == 0 {
			t.Errorf("support-bundle -h printed nothing on stdout")
		}
		if len(*calls) != 0 {
			t.Errorf("support.Build called %d times for -h, want 0", len(*calls))
		}
	})
}
