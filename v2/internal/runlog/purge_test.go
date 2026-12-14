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

func TestLOG108_111_PurgeOlderThan(t *testing.T) {
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, ist)
	today := time.Date(2026, 11, 28, 0, 0, 0, 0, ist)

	// LOG-110: missing dir -> nil error
	if rem, err := runlog.PurgeOlderThan(filepath.Join(t.TempDir(), "missing"), 90*24*time.Hour, now); err != nil || len(rem) != 0 {
		t.Fatalf("missing dir: rem=%v err=%v", rem, err)
	}

	// LOG-111: age not whole days -> error
	if _, err := runlog.PurgeOlderThan(t.TempDir(), 36*time.Hour, now); err == nil {
		t.Fatal("expected error for 36h age")
	}

	// LOG-108: run_logs boundary (89, 90, 91 days)
	runLogs := t.TempDir()
	d89 := today.AddDate(0, 0, -89).Format("2006-01-02")
	d90 := today.AddDate(0, 0, -90).Format("2006-01-02")
	d91 := today.AddDate(0, 0, -91).Format("2006-01-02")
	for _, d := range []string{d89, d90, d91, "keep_other"} {
		if err := os.MkdirAll(filepath.Join(runLogs, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	rem, err := runlog.PurgeOlderThan(runLogs, 90*24*time.Hour, now)
	if err != nil {
		t.Fatalf("PurgeOlderThan runLogs: %v", err)
	}
	if !slices.Equal(rem, []string{d91}) {
		t.Fatalf("removed = %v, want [%s]", rem, d91)
	}
	for _, keep := range []string{d89, d90, "keep_other"} {
		if _, err := os.Stat(filepath.Join(runLogs, keep)); err != nil {
			t.Fatalf("expected %s to remain: %v", keep, err)
		}
	}

	// LOG-109: logs dir aam-, watchdog-, other.txt
	logsDir := t.TempDir()
	oldAam := "aam-" + d91 + ".jsonl"
	oldWdg := "watchdog-" + d91 + ".jsonl"
	curAam := "aam-" + d90 + ".jsonl"
	for _, f := range []string{oldAam, oldWdg, curAam, "other.txt"} {
		if err := os.WriteFile(filepath.Join(logsDir, f), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	remLogs, err := runlog.PurgeOlderThan(logsDir, 90*24*time.Hour, now)
	if err != nil {
		t.Fatalf("PurgeOlderThan logsDir: %v", err)
	}
	slices.Sort(remLogs)
	want := []string{oldAam, oldWdg}
	slices.Sort(want)
	if !slices.Equal(remLogs, want) {
		t.Fatalf("removed logs = %v, want %v", remLogs, want)
	}
	for _, keep := range []string{curAam, "other.txt"} {
		if _, err := os.Stat(filepath.Join(logsDir, keep)); err != nil {
			t.Fatalf("expected %s to remain: %v", keep, err)
		}
	}
}

func TestPurgeRemovesOldCrashFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, buildinfo.IST())
	oldName := "crash-2026-08-01-100000-12.txt"
	newName := "crash-2026-12-13-100000-12.txt"
	for _, n := range []string{oldName, newName} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := runlog.PurgeOlderThan(dir, 90*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != oldName {
		t.Fatalf("removed %v, want only %s", removed, oldName)
	}
}

// An old crash file that the running service still holds open (an uptime longer than the retention) cannot be
// removed on Windows. The purge must not report that as an error: housekeeping would end the maintenance row
// FAILED (AAM-SYS-13) every day until the next restart.
func TestPurgeOpenCrashFileIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, buildinfo.IST())
	openName := "crash-2026-08-01-100000-12.txt"
	f, err := os.OpenFile(filepath.Join(dir, openName), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := runlog.PurgeOlderThan(dir, 90*24*time.Hour, now); err != nil {
		t.Fatalf("purge with an open crash file: %v", err)
	}
	// Other old files still report a failed removal; only crash files are exempt.
}
