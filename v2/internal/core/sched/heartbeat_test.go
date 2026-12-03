package sched

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/paths"
)

func TestReadHeartbeatRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	if _, err := ReadHeartbeat(p); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: err = %v, want not-exist", err)
	}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, buildinfo.IST())
	if err := WriteHeartbeat(p, now, 77, "boot-x"); err != nil {
		t.Fatal(err)
	}
	hb, err := ReadHeartbeat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !hb.At.Equal(now) || hb.PID != 77 || hb.BootID != "boot-x" {
		t.Fatalf("read back %+v", hb)
	}
	if err := os.WriteFile(p.Heartbeat(), []byte("2026-12-03T10:00:00+05:30"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadHeartbeat(p); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("bare timestamp: err = %v, want a format error", err)
	}
}
