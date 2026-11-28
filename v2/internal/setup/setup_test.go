package setup_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

type fakeWin struct {
	elevated bool
	users    map[string]bool
	svcState winsys.State
	taskReg  bool
	fwExists bool
}

func (f *fakeWin) IsElevated() bool                         { return f.elevated }
func (f *fakeWin) UserExists(a string) (bool, error)        { return f.users[a], nil }
func (f *fakeWin) CreateLocalUser(a, _, _ string) error     { f.users[a] = true; return nil }
func (f *fakeWin) SetLocalPassword(string, string) error    { return nil }
func (f *fakeWin) DeleteLocalUser(a string) error           { delete(f.users, a); return nil }
func (f *fakeWin) AddAccountRight(string, string) error     { return nil }
func (f *fakeWin) VerifyLogon(string, string) error         { return nil }
func (f *fakeWin) AccountSID(string) (string, error)        { return "S-1-5-21-999", nil }
func (f *fakeWin) ApplyACL(context.Context, [][]string) error { return nil }
func (f *fakeWin) RegisterEventSource(string) error         { return nil }
func (f *fakeWin) RemoveEventSource(string) error           { return nil }
func (f *fakeWin) InstallService(winsys.InstallSpec) error  { return nil }
func (f *fakeWin) SetRecovery(string, []winsys.RecoveryAction, time.Duration, bool) error {
	return nil
}
func (f *fakeWin) StartService(string) error                { f.svcState = winsys.StateRunning; return nil }
func (f *fakeWin) StopService(string, time.Duration) error  { f.svcState = winsys.StateStopped; return nil }
func (f *fakeWin) DeleteService(string) error               { f.svcState = winsys.StateNotInstalled; return nil }
func (f *fakeWin) QueryService(string) (winsys.ServiceInfo, error) {
	return winsys.ServiceInfo{State: f.svcState}, nil
}
func (f *fakeWin) RegisterTask(winsys.TaskSpec) error { f.taskReg = true; return nil }
func (f *fakeWin) DeleteTask(string) error            { f.taskReg = false; return nil }
func (f *fakeWin) QueryFirewall(string) (winsys.FirewallRuleInfo, error) {
	return winsys.FirewallRuleInfo{Exists: f.fwExists, Enabled: f.fwExists}, nil
}
func (f *fakeWin) RunSystemTool(context.Context, string, []string, time.Duration) winsys.ToolResult {
	f.fwExists = true
	return winsys.ToolResult{Exit: 0}
}

type fakeCipher struct{}

func (fakeCipher) Protect(b []byte) ([]byte, error)   { return append([]byte("T:"), b...), nil }
func (fakeCipher) Unprotect(b []byte) ([]byte, error) { return b[2:], nil }

func TestSET_InstallAndUninstall(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	src := filepath.Join(base, "Data")
	_ = os.MkdirAll(src, 0o750)

	ansPath := filepath.Join(base, "answers.json")
	ansBytes, _ := json.Marshal(setup.Answers{
		FirmName:      "Test Firm",
		SourceMode:    "whole_drive",
		SourcePath:    src,
		CloudBucket:   "aam-test",
		SMTPUsername:  "a@example.test",
		Alerts:        []string{"ops@example.test"},
		SMTPPassword:  "app-secret-1234",
	})
	if err := os.WriteFile(ansPath, ansBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	fw := &fakeWin{elevated: false, users: map[string]bool{}, svcState: winsys.StateStopped}
	sec := secrets.Open(p.Secrets(), fakeCipher{})

	// Not elevated -> exit 3
	resNoElev := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec}, setup.Options{AnswersPath: ansPath})
	if resNoElev.Exit != 3 {
		t.Fatalf("expected exit 3 when not elevated, got %+v", resNoElev)
	}

	// Elevated install
	fw.elevated = true
	res := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec}, setup.Options{AnswersPath: ansPath})
	if res.Exit != 0 {
		t.Fatalf("Install failed: %+v", res)
	}
	if _, err := os.Stat(ansPath); !os.IsNotExist(err) {
		t.Fatalf("expected answers file deleted, stat err=%v", err)
	}
	if !fw.taskReg || fw.svcState != winsys.StateRunning || !fw.fwExists {
		t.Fatalf("expected task/service/firewall provisioned, got %+v", fw)
	}

	// Re-run without answers (idempotent)
	res2 := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec}, setup.Options{})
	if res2.Exit != 0 {
		t.Fatalf("Idempotent re-run failed: %+v", res2)
	}

	// Uninstall
	uRes := setup.Uninstall(context.Background(), setup.Deps{Win: fw, Paths: p}, true, false)
	if uRes.Exit != 0 || fw.taskReg || fw.svcState != winsys.StateNotInstalled {
		t.Fatalf("Uninstall failed: %+v fw=%+v", uRes, fw)
	}
}
