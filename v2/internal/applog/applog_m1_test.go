package applog_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
)

func TestLOG005_WatchdogPrefix(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, buildinfo.IST())
	log, closer, err := applog.Open(dir, applog.Options{
		Prefix: "watchdog",
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("applog.Open: %v", err)
	}
	log.Info("tick", applog.KeyEvent, applog.EvWatchdog)
	_ = closer.Close()

	wantFile := filepath.Join(dir, "watchdog-2026-11-28.jsonl")
	if _, err := os.Stat(wantFile); err != nil {
		t.Fatalf("expected %s: %v", wantFile, err)
	}
}
