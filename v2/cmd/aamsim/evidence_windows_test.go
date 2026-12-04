//go:build sim && windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyEvidenceIncrementalNoSecrets(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "results", "mail"), 0o755))
	must(os.WriteFile(filepath.Join(src, "results", "day-01.json"), []byte("{}"), 0o644))
	must(os.WriteFile(filepath.Join(src, "results", "mail", "mail-000001.eml"), []byte("Subject: x"), 0o644))
	must(os.WriteFile(filepath.Join(src, "results", "lab_secrets.json"), []byte("pw"), 0o644))
	must(os.WriteFile(filepath.Join(src, "results", "big.log"), make([]byte, 2<<20), 0o644))
	sources := map[string]string{"results": filepath.Join(src, "results")}
	n, _, err := copyEvidence(sources, dst)
	must(err)
	if n != 3 {
		t.Fatalf("copied %d, want 3 (no secrets)", n)
	}
	if _, err := os.Stat(filepath.Join(dst, "results", "lab_secrets.json")); err == nil {
		t.Fatal("a secrets file was copied")
	}
	if _, err := os.Stat(filepath.Join(dst, "results", "big.log.gz")); err != nil {
		t.Fatal("a file over 1 MB must be stored gzipped")
	}
	// Nothing changed: nothing copied again. One file grows: only it.
	if n, _, _ := copyEvidence(sources, dst); n != 0 {
		t.Fatalf("second copy %d, want 0", n)
	}
	must(os.WriteFile(filepath.Join(src, "results", "day-01.json"), []byte("{\"x\":1}"), 0o644))
	if n, _, _ := copyEvidence(sources, dst); n != 1 {
		t.Fatalf("third copy %d, want 1", n)
	}
	// The copy never deletes: a file gone at the box stays in the evidence.
	must(os.Remove(filepath.Join(src, "results", "mail", "mail-000001.eml")))
	_, _, _ = copyEvidence(sources, dst)
	if _, err := os.Stat(filepath.Join(dst, "results", "mail", "mail-000001.eml")); err != nil {
		t.Fatal("evidence was deleted")
	}
}
