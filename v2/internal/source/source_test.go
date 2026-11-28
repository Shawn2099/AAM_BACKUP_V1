package source_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"aam/internal/source"
)

var defaultIgnore = []string{
	"thumbs.db",
	"desktop.ini",
	"system volume information",
	"readme_fy.txt",
	".aam_target_mounted",
}

func writeFile(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", p, err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", p, err)
	}
}

func TestGRD201_209_FirstRegularFile(t *testing.T) {
	ctx := context.Background()

	t.Run("GRD-201 missing root", func(t *testing.T) {
		_, err := source.FirstRegularFile(ctx, filepath.Join(t.TempDir(), "missing"), defaultIgnore)
		if !errors.Is(err, source.ErrSourceMissing) {
			t.Fatalf("got %v, want ErrSourceMissing", err)
		}
	})

	t.Run("GRD-202 root is a file", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "file.txt")
		writeFile(t, f, []byte("x"))
		_, err := source.FirstRegularFile(ctx, f, defaultIgnore)
		if !errors.Is(err, source.ErrSourceUnreadable) {
			t.Fatalf("got %v, want ErrSourceUnreadable", err)
		}
	})

	t.Run("GRD-203 only empty folders", func(t *testing.T) {
		root := t.TempDir()
		_ = os.MkdirAll(filepath.Join(root, "a", "b"), 0o755)
		res, err := source.FirstRegularFile(ctx, root, defaultIgnore)
		if err != nil || res.FirstFile != "" {
			t.Fatalf("got (%+v, %v)", res, err)
		}
	})

	t.Run("GRD-204 ignore names case-insensitive at depth", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "sub", "Thumbs.DB"), []byte("1"))
		writeFile(t, filepath.Join(root, "desktop.ini"), []byte("1"))
		writeFile(t, filepath.Join(root, "System Volume Information", "x.txt"), []byte("1"))
		writeFile(t, filepath.Join(root, "README_FY.txt"), []byte("1"))
		writeFile(t, filepath.Join(root, ".AAM_TARGET_MOUNTED"), []byte("1"))

		res, err := source.FirstRegularFile(ctx, root, defaultIgnore)
		if err != nil || res.FirstFile != "" {
			t.Fatalf("got (%+v, %v)", res, err)
		}
	})

	t.Run("GRD-205 zero-byte file deep down", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "a", "b", "empty.pdf"), nil)
		res, err := source.FirstRegularFile(ctx, root, defaultIgnore)
		if err != nil || res.FirstFile != filepath.Join("a", "b", "empty.pdf") {
			t.Fatalf("got (%+v, %v)", res, err)
		}
	})

	t.Run("GRD-206 deterministic first file", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "a", "z.txt"), []byte("1"))
		writeFile(t, filepath.Join(root, "b.txt"), []byte("1"))
		res, err := source.FirstRegularFile(ctx, root, defaultIgnore)
		if err != nil || res.FirstFile != "b.txt" {
			t.Fatalf("got (%+v, %v), want b.txt", res, err)
		}
	})

	t.Run("GRD-207 unreadable sub-folder", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("chmod 000 does not block owner on Windows; covered by INT-GRD-203")
		}
		root := t.TempDir()
		sub := filepath.Join(root, "locked")
		writeFile(t, filepath.Join(sub, "secret.txt"), []byte("1"))
		if err := os.Chmod(sub, 0o000); err != nil {
			t.Fatalf("Chmod: %v", err)
		}
		defer func() { _ = os.Chmod(sub, 0o755) }()

		res, err := source.FirstRegularFile(ctx, root, defaultIgnore)
		if err != nil || res.SkippedDirs != 1 || res.FirstFile != "" {
			t.Fatalf("got (%+v, %v)", res, err)
		}
	})

	t.Run("GRD-208 ctx cancelled", func(t *testing.T) {
		root := t.TempDir()
		// Create >1000 ignored files so ctx check triggers inside walk.
		for i := 0; i < 1050; i++ {
			sub := filepath.Join(root, "System Volume Information")
			if i == 0 {
				_ = os.MkdirAll(sub, 0o755)
			}
			_ = os.WriteFile(filepath.Join(root, "desktop.ini"), []byte("x"), 0o644)
			_ = os.MkdirAll(filepath.Join(root, "d", string(rune('a'+i%26))), 0o755)
			_ = os.WriteFile(filepath.Join(root, "d", string(rune('a'+i%26)), "Thumbs.db"), []byte("x"), 0o644)
		}
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		// Note: 1000-entry check triggers on entry 1000; create 1005 empty dirs to guarantee >=1000 entries.
		root2 := t.TempDir()
		for i := 0; i < 1005; i++ {
			_ = os.Mkdir(filepath.Join(root2, filepath.Base(t.Name())+"_"+string(rune('0'+i/1000))+string(rune('0'+(i/100)%10))+string(rune('0'+(i/10)%10))+string(rune('0'+i%10))), 0o755)
		}
		_, err := source.FirstRegularFile(cctx, root2, defaultIgnore)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	})

	t.Run("GRD-209 symlink to folder with files is not followed", func(t *testing.T) {
		targetDir := t.TempDir()
		writeFile(t, filepath.Join(targetDir, "real.txt"), []byte("1"))
		root := t.TempDir()
		if err := os.Symlink(targetDir, filepath.Join(root, "link")); err != nil {
			t.Skipf("os.Symlink not permitted: %v", err)
		}
		res, err := source.FirstRegularFile(ctx, root, defaultIgnore)
		if err != nil || res.FirstFile != "" {
			t.Fatalf("got (%+v, %v)", res, err)
		}
	})
}

func TestGRD240_Mtimes(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "sub", "a.txt")
	writeFile(t, p, []byte("hello"))
	wantTime := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, wantTime, wantTime); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	got := source.Mtimes(root, []string{"sub/a.txt", "sub/missing.txt"})
	if got["sub/a.txt"].Missing || got["sub/a.txt"].Err != nil || !got["sub/a.txt"].T.Equal(wantTime) {
		t.Fatalf("hit mismatch: %+v", got["sub/a.txt"])
	}
	if !got["sub/missing.txt"].Missing || got["sub/missing.txt"].Err != nil {
		t.Fatalf("missing mismatch: %+v", got["sub/missing.txt"])
	}
}
