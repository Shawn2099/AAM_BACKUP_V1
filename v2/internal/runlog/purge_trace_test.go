package runlog_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/runlog"
)

// R3-2: the flow trace folder holds bare YYYY-MM-DD.jsonl files; old ones are purged, recent ones kept.
func TestR32_PurgeBareTraceFiles(t *testing.T) {
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, ist)
	today := time.Date(2026, 11, 28, 0, 0, 0, 0, ist)
	dir := t.TempDir()
	oldF := today.AddDate(0, 0, -100).Format("2006-01-02") + ".jsonl"
	newF := today.AddDate(0, 0, -1).Format("2006-01-02") + ".jsonl"
	for _, f := range []string{oldF, newF, "notes.jsonl"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rem, err := runlog.PurgeOlderThan(dir, 90*24*time.Hour, now)
	if err != nil || !slices.Equal(rem, []string{oldF}) {
		t.Fatalf("removed = %v err %v, want [%s]", rem, err, oldF)
	}
	for _, keep := range []string{newF, "notes.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("%s should remain: %v", keep, err)
		}
	}
}
