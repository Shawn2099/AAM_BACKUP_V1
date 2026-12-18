package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWriteSecretFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.json")
	if err := WriteSecretFile(p, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "x" {
		t.Error("content")
	}
	if runtime.GOOS != "windows" {
		return
	}
	out, err := exec.Command("icacls", p).CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, bad := range []string{"Everyone", "BUILTIN\\Users", "Authenticated Users", "(I)"} {
		if strings.Contains(s, bad) {
			t.Errorf("ACL still has %s:\n%s", bad, s)
		}
	}
	// The administrators of the PC can read it (the installer may run as another administrator account), by SID.
	sd, err := exec.Command("icacls", p, "/save", filepath.Join(filepath.Dir(p), "acl.txt")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, sd)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "acl.txt"))
	acl := strings.ReplaceAll(string(raw), "\x00", "") // icacls /save writes UTF-16
	if !strings.Contains(acl, ";;;BA)") {
		t.Errorf("the Administrators group (BA) has no entry: %q", acl)
	}
	if n := strings.Count(acl, "(A;"); n != 2 {
		t.Errorf("want exactly 2 entries (the user and Administrators), got %d: %q", n, acl)
	}
}
