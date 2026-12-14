package applog_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
)

// TestLOG001_003_004_008_DailyFileFormatRedactionLevel verifies daily JSONL output, IST ms timestamp, secret redaction, and DEBUG filtering.
func TestLOG001_003_004_008_DailyFileFormatRedactionLevel(t *testing.T) {
	dir := t.TempDir()
	// 2026-11-27T12:30:00.123Z == 2026-11-27T18:00:00.123+05:30
	now := time.Date(2026, time.November, 27, 12, 30, 0, 123000000, time.UTC)

	logger, closer, err := applog.Open(dir, applog.Options{
		Prefix: "aam",
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("applog.Open: %v", err)
	}
	defer closer.Close()

	logger.Debug("should be dropped")
	logger.Info("backup started",
		applog.KeyEvent, applog.EvRunStart,
		applog.KeyRunID, 42,
		"smtp_password", "super-secret-value",
	)
	_ = closer.Close()

	logPath := filepath.Join(dir, "aam-2026-11-27.jsonl")
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read %s: %v", logPath, err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1 (DEBUG must be discarded): %q", len(lines), string(raw))
	}

	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("unmarshal log line: %v", err)
	}
	if rec["level"] != "INFO" || rec["msg"] != "backup started" || rec["event"] != "run_start" {
		t.Errorf("unexpected fields: %+v", rec)
	}
	if rec["smtp_password"] != "<redacted>" {
		t.Errorf("smtp_password = %v, want <redacted>", rec["smtp_password"])
	}
	timeStr, _ := rec["time"].(string)
	if !strings.HasSuffix(timeStr, "+05:30") || !strings.Contains(timeStr, ".123") {
		t.Errorf("time = %q, want +05:30 with .123 ms", timeStr)
	}
}

// TestLOG002_MidnightRotation verifies file rotation at IST midnight.
func TestLOG002_MidnightRotation(t *testing.T) {
	dir := t.TempDir()
	ist := buildinfo.IST()
	cur := time.Date(2026, time.November, 27, 23, 59, 59, 0, ist)

	logger, closer, err := applog.Open(dir, applog.Options{
		Prefix: "aam",
		Now:    func() time.Time { return cur },
	})
	if err != nil {
		t.Fatalf("applog.Open: %v", err)
	}
	defer closer.Close()

	logger.Info("before midnight")
	cur = time.Date(2026, time.November, 28, 0, 0, 0, 0, ist)
	logger.Info("after midnight")
	_ = closer.Close()

	for _, name := range []string{"aam-2026-11-27.jsonl", "aam-2026-11-28.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing rotated file %s: %v", name, err)
		}
	}
}

// TestLOG007_WithRunFileTee verifies records go to both app log and run.jsonl.
func TestLOG007_WithRunFileTee(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.November, 27, 18, 0, 0, 0, buildinfo.IST())
	base, baseCloser, err := applog.Open(dir, applog.Options{Prefix: "aam", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer baseCloser.Close()

	runFile := filepath.Join(dir, "run.jsonl")
	tee, runCloser, err := applog.WithRunFile(base, runFile)
	if err != nil {
		t.Fatal(err)
	}
	tee.Info("step done", applog.KeyEvent, applog.EvPhase)
	_ = runCloser.Close()
	_ = baseCloser.Close()

	b1, _ := os.ReadFile(filepath.Join(dir, "aam-2026-11-27.jsonl"))
	b2, _ := os.ReadFile(runFile)
	if !strings.Contains(string(b1), "step done") || !strings.Contains(string(b2), "step done") {
		t.Fatalf("tee mismatch:\nbase=%s\nrun=%s", b1, b2)
	}
}

// TestLOG007_RunFileUsesInjectedClock verifies run.jsonl is stamped with Options.Now, not real time.
func TestLOG007_RunFileUsesInjectedClock(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.December, 30, 21, 30, 5, 0, buildinfo.IST())
	base, baseCloser, err := applog.Open(dir, applog.Options{Prefix: "aam", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer baseCloser.Close()
	runFile := filepath.Join(dir, "run.jsonl")
	tee, runCloser, err := applog.WithRunFile(base.With("job", "j1"), runFile)
	if err != nil {
		t.Fatal(err)
	}
	tee.Info("step done")
	_ = runCloser.Close()
	b, _ := os.ReadFile(runFile)
	if !strings.Contains(string(b), `"time":"2026-12-30T21:30:05.000+05:30"`) {
		t.Fatalf("run file not stamped with injected clock: %s", b)
	}
}

// TestLOG009_ConcurrentWriters verifies 10 goroutines x 100 records produce 1000 valid JSON lines.
func TestLOG009_ConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.November, 27, 18, 0, 0, 0, buildinfo.IST())
	logger, closer, err := applog.Open(dir, applog.Options{Prefix: "aam", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				logger.Info("msg", "g", id, "i", i)
			}
		}(g)
	}
	wg.Wait()
	_ = closer.Close()

	raw, err := os.ReadFile(filepath.Join(dir, "aam-2026-11-27.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1000 {
		t.Fatalf("got %d lines, want 1000", len(lines))
	}
	for i, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("line %d invalid JSON: %v", i, err)
		}
	}
}
