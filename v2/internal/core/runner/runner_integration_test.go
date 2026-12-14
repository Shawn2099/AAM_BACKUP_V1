//go:build integration && windows

package runner_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/winsys"
)

func newLockRunner(t *testing.T, root, bin string) (*runner.Runner, func()) {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeCreate,
		Root: root,
		Now:  time.Now,
	})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    db,
		Paths:    paths.New(root, bin),
		Now:      time.Now,
	})
	if err != nil {
		_ = db.Close()
		t.Fatalf("runner.New: %v", err)
	}
	return r, func() { _ = db.Close() }
}

// TestHelperFlockHolder is a subprocess helper for TestINT_RUN_001_FlockReleasedOnCrash.
// It acquires backup.lock, prints "LOCKED\n" to stdout, and blocks until terminated.
func TestHelperFlockHolder(t *testing.T) {
	if os.Getenv("AAM_INT_FLOCK_HELPER") != "1" {
		return
	}
	root := os.Getenv("AAM_INT_LOCK_ROOT")
	bin := os.Getenv("AAM_INT_LOCK_BIN")
	r, cleanup := newLockRunner(t, root, bin)
	defer cleanup()
	lk, err := r.AcquireLock()
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper AcquireLock failed: %v\n", err)
		os.Exit(2)
	}
	defer func() { _ = lk.Release() }()
	fmt.Println("LOCKED")
	time.Sleep(60 * time.Second)
}

// TestINT_RUN_001_FlockReleasedOnCrash verifies SPK-21:
// when a process holding backup.lock is forcefully terminated (TerminateProcess / kill -9),
// the OS releases the flock immediately so a new process can acquire it.
func TestINT_RUN_001_FlockReleasedOnCrash(t *testing.T) {
	root := t.TempDir()
	bin := t.TempDir()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestHelperFlockHolder$")
	cmd.Env = append(os.Environ(),
		"AAM_INT_FLOCK_HELPER=1",
		"AAM_INT_LOCK_ROOT="+root,
		"AAM_INT_LOCK_BIN="+bin,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start helper: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// Wait for helper to signal it holds backup.lock.
	sc := bufio.NewScanner(stdout)
	locked := false
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "LOCKED" {
			locked = true
			break
		}
	}
	if !locked {
		t.Fatalf("helper exited before acquiring lock (scan err=%v)", sc.Err())
	}

	r, cleanup := newLockRunner(t, root, bin)
	defer cleanup()
	if lk, err := r.AcquireLock(); !errors.Is(err, runner.ErrLockHeld) {
		if lk != nil {
			_ = lk.Release()
		}
		t.Fatalf("AcquireLock while holder alive: got %v, want ErrLockHeld", err)
	}

	// Simulate crash / kill -9 via TerminateProcess.
	if err := winsys.TerminateProcess(cmd.Process.Pid); err != nil {
		t.Fatalf("TerminateProcess(%d): %v", cmd.Process.Pid, err)
	}
	_ = cmd.Wait()

	// OS must have released the flock.
	lk, err := r.AcquireLock()
	if err != nil {
		t.Fatalf("AcquireLock after holder killed: %v", err)
	}
	_ = lk.Release()
}

// TestINT_RUN_002_JobObjectKillsChildTree verifies that closing a Job Object
// terminates an assigned child process tree promptly.
func TestINT_RUN_002_JobObjectKillsChildTree(t *testing.T) {
	job, err := winsys.NewKillOnCloseJob()
	if err != nil {
		t.Fatalf("NewKillOnCloseJob: %v", err)
	}

	cmd := exec.Command("cmd.exe", "/c", "ping -n 60 127.0.0.1 > nul")
	cmd.SysProcAttr = winsys.HideWindowAttr()
	if err := cmd.Start(); err != nil {
		_ = job.Close()
		t.Fatalf("Start cmd: %v", err)
	}
	if err := job.Assign(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = job.Close()
		t.Fatalf("job.Assign: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	// Give cmd a moment to spawn ping.
	time.Sleep(300 * time.Millisecond)

	if err := job.Close(); err != nil {
		t.Fatalf("job.Close: %v", err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("child process did not terminate within 5s after job.Close()")
	}
}
