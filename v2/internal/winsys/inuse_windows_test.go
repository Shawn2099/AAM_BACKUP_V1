//go:build windows

package winsys

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestIsFileInUse(t *testing.T) {
	if !IsFileInUse(fmt.Errorf("wrap: %w", windows.ERROR_SHARING_VIOLATION)) {
		t.Fatal("sharing violation not detected")
	}
	if IsFileInUse(windows.ERROR_ACCESS_DENIED) || IsFileInUse(os.ErrNotExist) || IsFileInUse(nil) {
		t.Fatal("other errors must not count as in use")
	}
	p := filepath.Join(t.TempDir(), "x.txt")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.Remove(p); !IsFileInUse(err) {
		t.Fatalf("removing an open file: err=%v, want sharing violation", err)
	}
}
