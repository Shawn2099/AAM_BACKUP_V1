package app

// S5 (pilot review), P251: the dashboard's settings save ends in the function the app hands the web server as
// SetConfig (webDeps().SetConfig, called in web/h_settings.go after the 422/409 checks). This composed test takes
// that exact function from the real App and shows that the NEXT run reads the new source folder, with no
// restart: the first audit compares the old folder, the second the new one. The HTTP form and its checks are
// tested in the web package (h_settings_p251_test.go) with the same SetConfig seam.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/testsupport"
)

func TestS5_SourcePathSaveReadByNextRunWithoutRestart(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	oldSrc := env.SourceDir
	e2eAPlaceSource(t, env, e2eAOld, time.Hour)
	a := e2eACompose(t, env, sink, &c20cTarget{})

	check := func(label string) []string {
		id, diff := e2eAInsertAudit(t, env)
		calls := c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
			Cmd: "check", Exit: 0, WriteFiles: []testsupport.FileSpec{{Path: diff, Body: "= a.txt\n"}},
		}))
		row := e2eARunUntil(t, env, a, id, nil)
		if row.Status != string(status.Verified) {
			t.Fatalf("%s: row %d status = %q fault=%v, want VERIFIED", label, id, row.Status, row.FaultCode)
		}
		argv := e2eACheckArgv(t, calls)
		if len(argv) != 1 {
			t.Fatalf("%s: check calls = %d, want 1", label, len(argv))
		}
		return argv[0]
	}
	hasUnder := func(argv []string, dir string) bool {
		for _, x := range argv {
			if strings.HasPrefix(filepath.Clean(x), filepath.Clean(dir)) {
				return true
			}
		}
		return false
	}

	first := check("before the save")
	if !hasUnder(first, oldSrc) {
		t.Fatalf("first check argv %v does not read the old source %s", first, oldSrc)
	}

	// The dashboard save: the web server's SetConfig with a copy of the live config and a new source folder.
	newSrc := t.TempDir()
	next := *a.Config()
	next.Source.Path = newSrc
	a.webDeps().SetConfig(&next)
	if got := a.Config().Source.Path; got != newSrc {
		t.Fatalf("live source.path = %q, want %q", got, newSrc)
	}

	second := check("after the save")
	if !hasUnder(second, newSrc) || hasUnder(second, oldSrc) {
		t.Fatalf("second check argv %v does not read only the new source %s", second, newSrc)
	}
}
