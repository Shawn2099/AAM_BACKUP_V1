//go:build integration && windows

package paths_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/paths"
)

func TestINT_PTH_001_ResolveWindows(t *testing.T) {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		t.Fatal("ProgramData env var is empty on Windows")
	}
	p, err := paths.Resolve()
	if err != nil {
		t.Fatalf("paths.Resolve(): %v", err)
	}
	wantRoot := filepath.Join(pd, "AAM")
	if !strings.EqualFold(p.Root, wantRoot) {
		t.Fatalf("Root = %q, want %q", p.Root, wantRoot)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	wantBin := filepath.Dir(exe)
	if !strings.EqualFold(p.Bin, wantBin) {
		t.Fatalf("Bin = %q, want %q", p.Bin, wantBin)
	}
}
