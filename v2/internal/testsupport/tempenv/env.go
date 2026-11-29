// Package tempenv creates isolated temporary AAM environments for component tests.
package tempenv

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/fakeclock"
)

type testCipher struct{}

func (testCipher) Protect(plain []byte) ([]byte, error) {
	out := make([]byte, len("TESTCIPHER:")+len(plain))
	copy(out, "TESTCIPHER:")
	copy(out[len("TESTCIPHER:"):], plain)
	return out, nil
}

func (testCipher) Unprotect(blob []byte) ([]byte, error) {
	const prefix = "TESTCIPHER:"
	if len(blob) < len(prefix) || string(blob[:len(prefix)]) != prefix {
		return nil, os.ErrInvalid
	}
	out := make([]byte, len(blob)-len(prefix))
	copy(out, blob[len(prefix):])
	return out, nil
}

// Options configures New.
type Options struct {
	ConfigTOML string
	NoDB       bool
	Secrets    map[string]string
	Now        time.Time
}

// Env holds an isolated temporary AAM environment.
type Env struct {
	Paths     paths.Paths
	Config    *config.Config
	DB        *store.DB
	Secrets   *secrets.Store
	Clock     *fakeclock.Clock
	SourceDir string
}

// New creates a temporary Root, Bin, SourceDir, and optionally Config and DB.
func New(t testing.TB, o Options) *Env {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "root")
	bin := filepath.Join(base, "bin")
	src := filepath.Join(base, "src")
	for _, d := range []string{root, bin, src} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatalf("tempenv mkdir %s: %v", d, err)
		}
	}
	p := paths.New(root, bin)
	if err := p.EnsureDirs(); err != nil {
		t.Fatalf("tempenv EnsureDirs: %v", err)
	}

	now := o.Now
	if now.IsZero() {
		now = time.Date(2026, time.November, 28, 18, 0, 0, 0, buildinfo.IST())
	}
	clk := fakeclock.New(now)

	var cfg *config.Config
	if o.ConfigTOML != "" {
		if err := os.WriteFile(p.Config(), []byte(o.ConfigTOML), 0o600); err != nil {
			t.Fatalf("tempenv write config: %v", err)
		}
		var err error
		cfg, err = config.Load(p.Config())
		if err != nil {
			t.Fatalf("tempenv config.Load: %v", err)
		}
	}

	var db *store.DB
	if !o.NoDB {
		var err error
		db, _, err = store.Open(context.Background(), store.OpenOptions{
			Mode: store.ModeCreate,
			Root: p.Root,
			Now:  clk.Now,
		})
		if err != nil {
			t.Fatalf("tempenv store.Open: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
	}

	sec := secrets.Open(p.Secrets(), testCipher{})
	if len(o.Secrets) > 0 {
		if err := sec.Create(); err != nil {
			t.Fatalf("tempenv secrets.Create: %v", err)
		}
	}
	for k, v := range o.Secrets {
		if _, err := sec.Set(k, []byte(v)); err != nil {
			t.Fatalf("tempenv secrets.Set(%q): %v", k, err)
		}
	}

	return &Env{
		Paths:     p,
		Config:    cfg,
		DB:        db,
		Secrets:   sec,
		Clock:     clk,
		SourceDir: src,
	}
}

// WriteSource writes a file under SourceDir with the given mtime.
func (e *Env) WriteSource(t testing.TB, rel, content string, mtime time.Time) string {
	t.Helper()
	full := filepath.Join(e.SourceDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("WriteSource mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteSource write: %v", err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(full, mtime, mtime); err != nil {
			t.Fatalf("WriteSource chtimes: %v", err)
		}
	}
	return full
}
