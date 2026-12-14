package maint

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// R3-2 and R3-8: the trace folder is purged like the other logs; support zips and aam.db.corrupt-* copies
// older than the retention go, the newest of each stays.
func TestMaintRetentionTraceZipsCorrupt(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 6, 1, 5, 0), mtClockOK)
	r.seedInstalled()
	var dirs []string
	r.job.d.Purge = func(dir string, _ time.Duration, _ time.Time) ([]string, error) {
		dirs = append(dirs, dir)
		return nil, nil
	}
	root := r.env.Paths.Root
	sup := r.env.Paths.SupportDir()
	if err := os.MkdirAll(sup, 0o750); err != nil {
		t.Fatal(err)
	}
	now := mtAt(2026, 6, 1, 5, 0)
	mk := func(path string, ageDays int) {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.AddDate(0, 0, -ageDays)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	mk(filepath.Join(sup, "old1.zip"), 200)
	mk(filepath.Join(sup, "old2.zip"), 150)
	mk(filepath.Join(sup, "fresh.zip"), 1)
	mk(filepath.Join(root, "aam.db.corrupt-20250101-000000"), 300)
	mk(filepath.Join(root, "aam.db.corrupt-20250101-000000-wal"), 300)
	mk(filepath.Join(root, "aam.db.corrupt-20250201-000000"), 250)
	r.run(now)

	has := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if has(filepath.Join(sup, "old1.zip")) || has(filepath.Join(sup, "old2.zip")) || !has(filepath.Join(sup, "fresh.zip")) {
		t.Error("zip purge wrong")
	}
	if has(filepath.Join(root, "aam.db.corrupt-20250101-000000")) || has(filepath.Join(root, "aam.db.corrupt-20250101-000000-wal")) {
		t.Error("oldest corrupt copy (with its wal) should be gone")
	}
	if !has(filepath.Join(root, "aam.db.corrupt-20250201-000000")) {
		t.Error("newest corrupt copy must be kept even when older than the retention")
	}
	found := false
	for _, d := range dirs {
		if d == r.env.Paths.TraceDir() {
			found = true
		}
	}
	if !found {
		t.Errorf("trace dir not purged: %v", dirs)
	}
}
