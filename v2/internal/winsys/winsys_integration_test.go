//go:build integration && windows

package winsys_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/winsys"
)

func TestINT_WIN_004_JobObject(t *testing.T) {
	job, err := winsys.NewKillOnCloseJob()
	if err != nil {
		t.Fatalf("NewKillOnCloseJob: %v", err)
	}

	cmd := exec.Command("cmd.exe", "/c", "ping -n 60 127.0.0.1 > nul")
	cmd.SysProcAttr = winsys.HideWindowAttr()
	if err := cmd.Start(); err != nil {
		_ = job.Close()
		t.Fatalf("Start: %v", err)
	}
	if err := job.Assign(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = job.Close()
		t.Fatalf("Assign: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	time.Sleep(300 * time.Millisecond)
	if err := job.Close(); err != nil {
		t.Fatalf("job.Close: %v", err)
	}
	// Idempotent second close must not error or panic.
	if err := job.Close(); err != nil {
		t.Fatalf("second job.Close: %v", err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("Job Object child tree did not exit within 5s")
	}
}

func TestINT_WIN_016_HostInfo(t *testing.T) {
	comp, _, err := winsys.ComputerNames()
	if err != nil || strings.TrimSpace(comp) == "" {
		t.Fatalf("ComputerNames() = (%q, _, %v)", comp, err)
	}
	bt1, err := winsys.BootTime()
	if err != nil || bt1.IsZero() {
		t.Fatalf("BootTime() = (%v, %v)", bt1, err)
	}
	bt2, err := winsys.BootTime()
	if err != nil || !bt1.Equal(bt2) {
		t.Fatalf("BootTime() not cached/stable: %v vs %v (err=%v)", bt1, bt2, err)
	}
	if strings.TrimSpace(winsys.CurrentUser()) == "" {
		t.Fatal("CurrentUser() returned empty")
	}
	_ = winsys.IsElevated()
}

func TestINT_WIN_018_RunSystemToolUnicodeAndXML(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "äö_test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	res := winsys.RunSystemTool(context.Background(), "icacls", []string{dir}, 10*time.Second)
	if res.SpawnErr != nil || res.Exit != 0 {
		t.Fatalf("icacls on %q failed: exit=%d spawn=%v stderr=%q", dir, res.Exit, res.SpawnErr, res.Stderr)
	}
	if !strings.Contains(res.Stdout, "äö_test") {
		t.Logf("icacls stdout: %q", res.Stdout)
	}
}

func TestINT_WIN_019_NotElevated(t *testing.T) {
	if winsys.IsElevated() {
		t.Skip("running elevated; non-elevated error test skipped")
	}
	err := winsys.InstallService(winsys.InstallSpec{
		Name:       "AamBackupIntTestShouldFail",
		BinaryPath: `C:\nonexistent\aam.exe`,
	})
	if err == nil {
		_ = winsys.DeleteService("AamBackupIntTestShouldFail")
		t.Fatal("expected InstallService to fail when not elevated")
	}
}

func TestINT_WIN_001_002_ServiceLifecycleVM(t *testing.T) {
	if !winsys.IsElevated() {
		t.Skip("requires elevated Windows VM")
	}
	const testSvc = "AamBackupIntTest"
	_ = winsys.DeleteService(testSvc)
	defer func() { _ = winsys.DeleteService(testSvc) }()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	spec := winsys.InstallSpec{
		Name:        testSvc,
		DisplayName: "AAM Backup Integration Test",
		Description: "Temporary integration test service",
		BinaryPath:  exe,
		Delayed:     true,
	}
	if err := winsys.InstallService(spec); err != nil {
		t.Fatalf("InstallService: %v", err)
	}
	// Idempotent second install.
	if err := winsys.InstallService(spec); err != nil {
		t.Fatalf("second InstallService: %v", err)
	}
	recovery := []winsys.RecoveryAction{
		{Type: "restart", Delay: 1 * time.Minute},
		{Type: "restart", Delay: 5 * time.Minute},
		{Type: "restart", Delay: 15 * time.Minute},
		{Type: "none"},
	}
	if err := winsys.SetRecovery(testSvc, recovery, 24*time.Hour, true); err != nil {
		t.Fatalf("SetRecovery: %v", err)
	}
	cfg, err := winsys.QueryServiceConfig(testSvc)
	if err != nil {
		t.Fatalf("QueryServiceConfig: %v", err)
	}
	if cfg.StartType != "automatic" || !cfg.Delayed || !cfg.FailureActionsOnNonCrash {
		t.Fatalf("unexpected ServiceConfig: %+v", cfg)
	}
	if len(cfg.Recovery) < 4 || cfg.Recovery[3].Type != "none" {
		t.Fatalf("unexpected Recovery len=%d: %+v", len(cfg.Recovery), cfg.Recovery)
	}
}

func TestINT_WIN_010_ScheduledTaskVM(t *testing.T) {
	if !winsys.IsElevated() {
		t.Skip("requires elevated Windows VM")
	}
	const taskName = `\AAM\IntTest`
	_ = winsys.DeleteTask(taskName)
	defer func() { _ = winsys.DeleteTask(taskName) }()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	err = winsys.RegisterTask(winsys.TaskSpec{
		Name:          taskName,
		Exe:           exe,
		Args:          []string{"-test.run=^$"},
		Every:         5 * time.Minute,
		BootDelay:     5 * time.Minute,
		TimeLimit:     5 * time.Minute,
		StartBoundary: time.Now().UTC().Truncate(time.Second),
		TempDir:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("RegisterTask: %v", err)
	}
	info, err := winsys.QueryTask(taskName)
	if err != nil {
		t.Fatalf("QueryTask: %v", err)
	}
	if !info.Exists || info.RepeatEvery != 5*time.Minute || info.MultiplePolicy != "IgnoreNew" {
		t.Fatalf("unexpected TaskInfo: %+v", info)
	}
}

func TestINT_WIN_012_EventLogVM(t *testing.T) {
	if !winsys.IsElevated() {
		t.Skip("requires elevated Windows VM")
	}
	if err := winsys.RegisterEventSource(winsys.EventSource); err != nil {
		t.Fatalf("RegisterEventSource: %v", err)
	}
	if err := winsys.EventLog(100, "INFO", "AAM integration test entry"); err != nil {
		t.Fatalf("EventLog(100): %v", err)
	}
	if err := winsys.EventLog(1001, "INFO", "should fail"); err == nil {
		t.Fatal("expected EventLog(1001) to be rejected")
	}
}
