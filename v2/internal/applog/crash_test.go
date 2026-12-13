package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenCrashFileNamesAndPrunesEmptyOnes(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	f, err := OpenCrashFile(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	base := filepath.Base(f.Name())
	if !strings.HasPrefix(base, "crash-2026-12-14-160000-") || !strings.HasSuffix(base, ".txt") {
		t.Fatalf("crash file name %q: want crash-<IST date>-<IST time>-<pid>.txt", base)
	}
	empty := filepath.Join(dir, "crash-2026-12-13-100000-1.txt")
	full := filepath.Join(dir, "crash-2026-12-13-110000-2.txt")
	other := filepath.Join(dir, "aam-2026-12-13.jsonl")
	for p, data := range map[string]string{empty: "", full: "fatal error", other: ""} {
		if err := os.WriteFile(p, []byte(data), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	PruneEmptyCrashFiles(dir, base)
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Errorf("an empty older crash file must be removed")
	}
	for _, keep := range []string{full, other, f.Name()} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s must stay: %v", keep, err)
		}
	}
}

func TestMarkerLinesCarryOwnEventAndPid(t *testing.T) {
	dir := t.TempDir()
	old := MaxDayFileBytes
	MaxDayFileBytes = 300
	defer func() { MaxDayFileBytes = old }()
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	lg, c, err := Open(dir, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		lg.Info("filler line to pass the cap", "n", i)
	}
	_ = c.Close()
	raw, _ := os.ReadFile(filepath.Join(dir, "aam-2026-12-14.jsonl"))
	if !strings.Contains(string(raw), `"event":"log_cap"`) || !strings.Contains(string(raw), `"pid":`) {
		t.Fatalf("cap marker lacks event log_cap and pid: %s", raw)
	}
	if strings.Contains(string(raw), `"event":"startup_step"`) {
		t.Fatalf("cap marker still carries startup_step")
	}
}
