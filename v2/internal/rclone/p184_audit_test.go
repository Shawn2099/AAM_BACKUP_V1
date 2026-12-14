package rclone

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// P184: BuildAudit carries the exclude file, after the tree filter and before the target flags, and nothing
// when the path is empty.
func TestP184BuildAuditCarriesExclude(t *testing.T) {
	runDir := t.TempDir()
	ex := filepath.Join(runDir, "exclude.txt")
	for _, k := range []struct {
		kind   Kind
		remote string
		x      []string
	}{{KindGCS, "aam_gcs:bkt/pfx", c04CloudX}, {KindSMB, `\\nas\b\Data`, c04NasX}} {
		got, err := BuildAudit(k.kind, `D:\Src`, k.remote, runDir, TreeOpts{}, false, ex)
		if err != nil {
			t.Fatal(err)
		}
		head := []string{"check", `D:\Src`, k.remote, "--combined", filepath.Join(runDir, "diff.txt")}
		want := c04Concat(head, c04Log(runDir, "audit"), c04Stats, c04NetTransfer, c04Tree, []string{"--exclude-from", ex}, k.x)
		c04AssertArgv(t, string(k.kind), got, want)
	}
}

// With a real rclone on Windows (AAM_TEST_RCLONE): the weekly check of a source with names ending in a dot or a
// space fails without the exclude list, passes with the list the rerun uses, and still fails on a real difference.
func TestP184AuditWithRealRclone(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("AAM_TEST_RCLONE not set")
	}
	if runtime.GOOS != "windows" {
		t.Skip("Windows names")
	}
	root := t.TempDir()
	src, dst, runDir := filepath.Join(root, "src"), filepath.Join(root, "dst"), filepath.Join(root, "run")
	long := func(p string) string { return `\\?\` + p }
	write := func(p, s string) {
		if err := os.WriteFile(long(p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{src, dst, runDir, filepath.Join(src, "dir space ")} {
		if err := os.MkdirAll(long(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(src, "plain.txt"), "a")
	write(filepath.Join(src, "trailing dot."), "b")
	write(filepath.Join(src, "trailing space.txt "), "c")
	write(filepath.Join(src, "dir space ", "in.txt"), "e")
	write(filepath.Join(dst, "plain.txt"), "a")
	st, err := os.Stat(filepath.Join(src, "plain.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dst, "plain.txt"), st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}

	list, err := BuildExcludeList([]SkipCandidate{
		{Path: "trailing dot.", Kind: SkipFile}, {Path: "trailing space.txt ", Kind: SkipFile}, {Path: "dir space ", Kind: SkipFolder}})
	if err != nil {
		t.Fatal(err)
	}
	ex := filepath.Join(root, "ex.txt")
	if err := os.WriteFile(ex, list, 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(excludeFrom string) (int, string) {
		args, err := BuildAudit(KindSMB, src, dst, runDir, TreeOpts{}, false, excludeFrom)
		if err != nil {
			t.Fatal(err)
		}
		runErr := exec.Command(exe, args...).Run()
		exit := 0
		if ee, ok := runErr.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else if runErr != nil {
			t.Fatal(runErr)
		}
		d, _ := os.ReadFile(filepath.Join(runDir, "diff.txt"))
		return exit, string(d)
	}
	if exit, d := check(""); exit == 0 {
		t.Fatalf("without the list the check passed: %q", d)
	}
	if exit, d := check(ex); exit != 0 {
		t.Fatalf("with the list the check exit %d: %q", exit, d)
	}
	write(filepath.Join(dst, "plain.txt"), "changed!")
	if exit, d := check(ex); exit == 0 || !strings.Contains(d, "plain.txt") {
		t.Fatalf("a real difference passed: exit %d %q", exit, d)
	}
}
