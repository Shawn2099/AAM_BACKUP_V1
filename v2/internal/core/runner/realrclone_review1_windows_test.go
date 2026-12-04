//go:build windows

package runner_test

// Production review 1 with the real rclone 1.76.0 (gated: AAM_TEST_RCLONE=<path to rclone.exe>).
//
// Run: AAM_TEST_RCLONE=...\rclone.exe go test ./internal/core/runner/ -run TestRealRclone_R1 -v

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/nas"
	"aam/internal/rclone"
	"aam/internal/source"
)

// R1-1 oracle: rclone itself, with the product's tree filter (rclone size of BuildSize), decides which entries the
// sync copies. Whenever rclone sees no file, the G1 walk must see none either (the walk ignores at least what the
// sync excludes); a file rclone copies must be found by the walk.
func TestRealRclone_R1_1_WalkIgnoresWhatSyncExcludes(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("AAM_TEST_RCLONE not set")
	}
	entries := []string{
		"~$a.xlsx", "~WRL0001.tmp", "~wrl9.TMP", "THUMBS.DB", "Desktop.INI", `sub\~$b.docx`, `sub\deep\~WRL1.tmp`,
		"a~$b.xlsx", `~$dir\inner.xlsx`, `$RECYCLE.BIN\S-1-5\x.txt`, `$Recycle.Bin\y.txt`, `System Volume Information\z.dat`,
		"pagefile.sys", "PAGEFILE.SYS", `sub\pagefile.sys`, "hiberfil.sys", "swapfile.sys", "DumpStack.log.tmp", "ledger.xlsx",
		".AAM_TARGET_MOUNTED",
	}
	for _, whole := range []bool{false, true} {
		for _, rel := range entries {
			root := filepath.Join(t.TempDir(), "src")
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			runDir := t.TempDir()
			args, err := rclone.BuildSize(rclone.KindSMB, root, runDir, rclone.TreeOpts{WholeDrive: whole})
			if err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(exe, args...).Output()
			if err != nil {
				t.Fatalf("%s: rclone size: %v", rel, err)
			}
			so, err := rclone.ParseSizeJSON(out)
			if err != nil {
				t.Fatalf("%s: %v (%s)", rel, err, out)
			}
			res, err := source.FirstRegularFile(context.Background(), root, runner.G1Ignore(whole))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("whole=%v %-35s rclone files=%d walk=%q", whole, rel, so.Count, res.FirstFile)
			if so.Count == 0 && res.FirstFile != "" {
				t.Errorf("whole=%v %s: rclone copies nothing but the walk found %q (R1-1)", whole, rel, res.FirstFile)
			}
			if so.Count > 0 && res.FirstFile == "" && !inG1Names(rel) {
				t.Errorf("whole=%v %s: rclone copies %d file(s) but the walk found none", whole, rel, so.Count)
			}
		}
	}
}

// inG1Names reports whether a component of rel is one of G1IgnoreNames, which the walk skips at any depth on
// purpose (03 s9) even where the sync copies it: the guard is then stricter than the sync, the safe direction.
func inG1Names(rel string) bool {
	for _, part := range strings.Split(rel, `\`) {
		for _, n := range runner.G1IgnoreNames {
			if strings.EqualFold(part, n) {
				return true
			}
		}
	}
	return false
}

// R1-1 end to end: the year's files are deleted and one Office lock file stays behind. The NAS night is BLOCKED
// AAM-SRC-03 and the backup keeps every file in main (nothing moved to `_versions`).
func TestRealRclone_R1_1_LockFileOnlySourceKeepsBackup(t *testing.T) {
	g := newRealRig(t)
	yd := filepath.Join(g.src, "FY26-27")
	for _, n := range []string{"f1.xlsx", "f2.xlsx", "f3.xlsx"} {
		writeFile(t, filepath.Join(yd, "ClientA", n), "data "+n)
	}
	wantRow(t, g.night("nas"), "SUCCESS")
	if err := os.RemoveAll(filepath.Join(yd, "ClientA")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(yd, "~$ledger.xlsx"), "lock")
	row := g.night("nas")
	wantRow(t, row, "BLOCKED")
	if deref(row.FaultCode) != "AAM-SRC-03" {
		t.Fatalf("fault = %q, want AAM-SRC-03", deref(row.FaultCode))
	}
	for _, n := range []string{"f1.xlsx", "f2.xlsx", "f3.xlsx"} {
		if !exists(filepath.Join(g.nasRoot, "FY26-27", "ClientA", n)) {
			t.Fatalf("%s left NAS main", n)
		}
	}
	if exists(filepath.Join(g.nasRoot, "_versions")) {
		ents, _ := os.ReadDir(filepath.Join(g.nasRoot, "_versions"))
		if len(ents) > 0 {
			t.Fatalf("_versions holds %d folder(s) after a blocked night", len(ents))
		}
	}
}

// minuteNAS is the NAS stand-in with the product's `_versions` names (nas.VersionsDir: minute stamps in IST), so a
// repair in the sync's minute meets the sync's folder as in production.
type minuteNAS struct{ pipeTarget }

func (t *minuteNAS) VersionsDir(fy string, at time.Time) string {
	return nas.VersionsDir(t.root, nas.ModeFY, fy, at)
}

// hookTool runs before[step] once, just before that rclone step starts.
type hookTool struct {
	inner  runner.RcloneRunner
	before map[string]func()
}

func (h *hookTool) CheckVersion(ctx context.Context, runDir string) (string, string) {
	return h.inner.CheckVersion(ctx, runDir)
}

func (h *hookTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	if f := h.before[req.Step]; f != nil {
		delete(h.before, req.Step)
		f()
	}
	return h.inner.Run(ctx, req)
}

// R1-4 with the real rclone: a check night; ledger.dat changed today, so the sync moves yesterday's good copy into
// `_versions`; then tonight's new copy on the NAS is damaged before the full check. The repair puts the right file
// back in main, and yesterday's good version must still be in `_versions` (CORE-6, P46).
func TestRealRclone_R1_4_RepairKeepsYesterdaysVersion(t *testing.T) {
	g := newRealRig(t)
	g.r = rebuildWith(t, g, func(d *runner.Deps) {
		d.Targets["nas"] = &minuteNAS{pipeTarget{name: "nas", kind: "nas", root: g.nasRoot}}
	})
	src := filepath.Join(g.src, "FY26-27", "ledger.dat")
	writeFile(t, src, "v1 good old version")
	wantRow(t, g.night("nas"), "SUCCESS")
	writeFile(t, src, "v2 the new version!")
	dst := filepath.Join(g.nasRoot, "FY26-27", "ledger.dat")
	g.r = rebuildWith(t, g, func(d *runner.Deps) {
		d.Targets["nas"] = &minuteNAS{pipeTarget{name: "nas", kind: "nas", root: g.nasRoot}}
		d.CheckNight = func(string, time.Time) bool { return true }
		d.Clock = fcChecker(t, time.Now())
		d.Tool = &hookTool{inner: d.Tool, before: map[string]func(){"full_check": func() {
			st, err := os.Stat(dst)
			if err != nil {
				t.Errorf("NAS copy missing before the check: %v", err)
				return
			}
			writeFile(t, dst, "XX damaged copy XXX")
			_ = os.Chtimes(dst, st.ModTime(), st.ModTime())
		}}}
	})
	row := g.night("nas")
	wantRow(t, row, "SUCCESS")
	if fc := detailOf(t, row)["full_check"].(map[string]any); fc["result"] != "repaired" {
		t.Fatalf("full_check = %v", fc)
	}
	if got := readFile(t, dst); got != "v2 the new version!" {
		t.Fatalf("NAS main = %q after the repair", got)
	}
	found := false
	_ = filepath.WalkDir(filepath.Join(g.nasRoot, "_versions"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "ledger.dat" {
			b, _ := os.ReadFile(p)
			t.Logf("%s = %q", p, b)
			if string(b) == "v1 good old version" {
				found = true
			}
		}
		return nil
	})
	if !found {
		t.Fatal("yesterday's good version is gone from _versions: the repair overwrote it")
	}
}
