//go:build integration && windows

package source_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/source"
)

func TestINT_GRD_201_JunctionSkipped(t *testing.T) {
	target := t.TempDir()
	writeFile(t, filepath.Join(target, "inside.txt"), []byte("hi"))

	root := t.TempDir()
	junc := filepath.Join(root, "junc")
	cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", junc, target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
	}

	res, err := source.FirstRegularFile(context.Background(), root, defaultIgnore)
	if err != nil || res.FirstFile != "" {
		t.Fatalf("expected junction skipped, got (%+v, %v)", res, err)
	}
}

func TestINT_GRD_204_LongPath(t *testing.T) {
	root := t.TempDir()
	// Build a path > 260 chars using Go's os package (which uses \\?\ automatically).
	deep := root
	seg := strings.Repeat("a", 40)
	for i := 0; i < 7; i++ {
		deep = filepath.Join(deep, seg)
	}
	file := filepath.Join(deep, "deep.txt")
	if len(file) <= 260 {
		t.Fatalf("expected path > 260 chars, got %d", len(file))
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatalf("MkdirAll long path: %v", err)
	}
	if err := os.WriteFile(file, []byte("ok"), 0o644); err != nil {
		t.Fatalf("WriteFile long path: %v", err)
	}

	res, err := source.FirstRegularFile(context.Background(), root, defaultIgnore)
	if err != nil || !strings.HasSuffix(res.FirstFile, "deep.txt") {
		t.Fatalf("got (%+v, %v)", res, err)
	}
}
