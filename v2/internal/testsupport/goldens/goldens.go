// Package goldens loads and compares golden fixtures under testdata/.
package goldens

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "update golden files")

// Read reads a golden file relative to v2/testdata/.
func Read(t testing.TB, rel string) []byte {
	t.Helper()
	p := filepath.Join(findTestdata(t), rel)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("goldens.Read(%q): %v", rel, err)
	}
	return b
}

// Compare compares got against testdata/<rel>, updating only when -update is set and CI!=1.
func Compare(t testing.TB, rel string, got []byte) {
	t.Helper()
	p := filepath.Join(findTestdata(t), rel)
	if *update {
		if os.Getenv("CI") == "1" {
			t.Fatalf("goldens.Compare(%q): -update is forbidden when CI=1", rel)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatalf("goldens.Compare mkdir: %v", err)
		}
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatalf("goldens.Compare write: %v", err)
		}
		return
	}
	want := Read(t, rel)
	if !bytes.Equal(got, want) {
		t.Fatalf("golden mismatch for %q:\ngot:\n%s\nwant:\n%s", rel, got, want)
	}
}

func findTestdata(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		cand := filepath.Join(dir, "testdata")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return filepath.Join(".", "testdata")
		}
		dir = parent
	}
}
