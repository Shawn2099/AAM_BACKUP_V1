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
	for _, bad := range []string{"Everyone", "BUILTIN\\Users", "Authenticated Users"} {
		if strings.Contains(s, bad) {
			t.Errorf("ACL still has %s:\n%s", bad, s)
		}
	}
}
