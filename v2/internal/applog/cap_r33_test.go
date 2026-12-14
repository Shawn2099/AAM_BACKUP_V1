package applog_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
)

// R3-3: a day file stops growing at the cap, keeps its first lines, gets one marker, and the next day
// reports the dropped count.
func TestR33_DailyFileSizeCap(t *testing.T) {
	old := applog.MaxDayFileBytes
	applog.MaxDayFileBytes = 2000
	defer func() { applog.MaxDayFileBytes = old }()
	dir := t.TempDir()
	now := time.Date(2026, time.November, 27, 12, 30, 0, 0, time.UTC)
	logger, closer, err := applog.Open(dir, applog.Options{Prefix: "aam", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	logger.Info("first line of the day")
	for i := 0; i < 200; i++ {
		logger.Info("loop", "i", i)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "aam-2026-11-27.jsonl"))
	if len(raw) > 2000+400 {
		t.Fatalf("file is %d bytes, cap not applied", len(raw))
	}
	s := string(raw)
	if !strings.Contains(s, "first line of the day") {
		t.Fatal("first line lost")
	}
	if strings.Count(s, "size cap reached") != 1 {
		t.Fatalf("want exactly one marker: %s", s)
	}
	now = now.Add(24 * time.Hour)
	logger.Info("next day")
	raw2, _ := os.ReadFile(filepath.Join(dir, "aam-2026-11-28.jsonl"))
	if !strings.Contains(string(raw2), "log records were dropped") || !strings.Contains(string(raw2), "next day") {
		t.Fatalf("next day file: %s", raw2)
	}
}
