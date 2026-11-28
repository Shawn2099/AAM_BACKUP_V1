package testsupport_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/testsupport"
	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/tempenv"
)

func TestTSU_FakeClockAndTempenvAndFakerclone(t *testing.T) {
	// TSU-020..025: fakeclock
	start := time.Date(2026, time.November, 28, 12, 0, 0, 0, time.UTC)
	clk := fakeclock.New(start)
	done := make(chan error, 1)
	go func() {
		done <- clk.Sleep(context.Background(), 10*time.Minute)
	}()
	for clk.Pending() == 0 {
		time.Sleep(time.Millisecond)
	}
	clk.Advance(10 * time.Minute)
	if err := <-done; err != nil {
		t.Fatalf("fakeclock Sleep: %v", err)
	}
	if !clk.Now().Equal(start.Add(10 * time.Minute)) {
		t.Fatalf("Now = %v", clk.Now())
	}

	// TSU-040..042: tempenv
	env := tempenv.New(t, tempenv.Options{})
	if env.DB == nil {
		t.Fatal("tempenv DB is nil")
	}
	f := env.WriteSource(t, "a/b.txt", "hello", start)
	if f == "" {
		t.Fatal("WriteSource returned empty path")
	}

	// TSU-001..013: fakerclone build + run + calls
	exe := testsupport.BuildFakerclone(t)
	dir := t.TempDir()
	callsPath := filepath.Join(dir, "calls.jsonl")
	scriptPath := testsupport.Script{
		Rules: []testsupport.Rule{
			{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n", Times: 1},
			{Cmd: "version", Exit: 1, Stderr: "second call\n"},
		},
	}.Write(t, dir)

	cmd1 := exec.Command(exe, "version")
	cmd1.Env = append(cmd1.Environ(), "AAM_FAKERCLONE_SCRIPT="+scriptPath, "AAM_FAKERCLONE_CALLS="+callsPath)
	out1, err := cmd1.CombinedOutput()
	if err != nil || string(out1) != "rclone v1.76.0\n" {
		t.Fatalf("fakerclone call 1: err=%v out=%q", err, out1)
	}

	cmd2 := exec.Command(exe, "version")
	cmd2.Env = append(cmd2.Environ(), "AAM_FAKERCLONE_SCRIPT="+scriptPath, "AAM_FAKERCLONE_CALLS="+callsPath)
	if err := cmd2.Run(); err == nil {
		t.Fatal("fakerclone call 2 expected exit 1, got 0")
	}

	calls := testsupport.Calls(t, callsPath)
	if len(calls) != 2 || calls[0].Argv[0] != "version" {
		t.Fatalf("Calls = %+v", calls)
	}
}
