package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"unicode/utf16"

	"aam/internal/rclone"
)

// #97 with a real rclone (AAM_TEST_RCLONE=<path to rclone.exe>): a source file and a folder whose names hold a lone
// surrogate are missing at the destination, as after the nightly pass skipped them. The weekly check's exclude list,
// built by the production auditOddNames, makes `rclone check` find no difference; without it the check fails.
func TestW1FU_97_AuditExcludeSkipsLoneSurrogateWithRealRclone(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("AAM_TEST_RCLONE not set")
	}
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	for _, d := range []string{src, dst} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sur := func(before, after string) *uint16 {
		p := utf16.Encode([]rune(before))
		p = append(append(append(p, 0xD800), utf16.Encode([]rune(after))...), 0)
		return &p[0]
	}
	if err := syscall.CreateDirectory(sur(filepath.Join(src, "d"), "r"), nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []*uint16{sur(filepath.Join(src, "a"), "b.txt"), sur(filepath.Join(src, "d"), `r\in.txt`)} {
		h, err := syscall.CreateFile(f, syscall.GENERIC_WRITE, 0, nil, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		syscall.CloseHandle(h)
	}
	for _, d := range []string{src, dst} {
		if err := os.WriteFile(filepath.Join(d, "plain.txt"), []byte("same"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(extra ...string) int {
		err := exec.Command(exe, append([]string{"check", src, dst, "--one-way"}, extra...)...).Run()
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return 0
	}
	if exit := check(); exit == 0 {
		t.Fatalf("check without the exclude list: exit 0, want a failure (the names differ or cannot be read)")
	}
	odd, err := auditOddNames(context.Background(), src, true)
	if err != nil || len(odd) != 2 {
		t.Fatalf("auditOddNames = %+v (%v), want the file and the folder", odd, err)
	}
	list, err := rclone.BuildExcludeList(odd)
	if err != nil {
		t.Fatal(err)
	}
	ex := filepath.Join(root, "exclude.txt")
	if err := os.WriteFile(ex, list, 0o600); err != nil {
		t.Fatal(err)
	}
	if exit := check("--exclude-from", ex); exit != 0 {
		t.Fatalf("check with the exclude list %q: exit %d, want 0", list, exit)
	}

	// P273: a valid name that holds three U+FFFD characters is copied by the nightly pass, so the weekly check must
	// compare it. Missing at the destination, it is a difference even with the exclude list.
	fffd := filepath.Join(src, "x���y.txt")
	if err := os.WriteFile(fffd, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if odd, err = auditOddNames(context.Background(), src, true); err != nil || len(odd) != 2 {
		t.Fatalf("auditOddNames with the U+FFFD name = %+v (%v), want only the file and the folder", odd, err)
	}
	if list, err = rclone.BuildExcludeList(odd); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ex, list, 0o600); err != nil {
		t.Fatal(err)
	}
	if exit := check("--exclude-from", ex); exit == 0 {
		t.Fatalf("check with the exclude list %q and the U+FFFD name missing at the destination: exit 0, want a difference", list)
	}
	if err := os.WriteFile(filepath.Join(dst, filepath.Base(fffd)), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if exit := check("--exclude-from", ex); exit != 0 {
		t.Fatalf("check with the exclude list %q and the U+FFFD name copied: exit %d, want 0", list, exit)
	}
}
