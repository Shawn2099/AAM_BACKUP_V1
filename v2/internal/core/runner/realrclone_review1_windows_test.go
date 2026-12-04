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

	"aam/internal/core/runner"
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
