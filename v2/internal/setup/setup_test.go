package setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

	svcSpec    winsys.InstallSpec
	recovery   []winsys.RecoveryAction
	reset      time.Duration
	onNonCrash bool
	userErr    error // UserExists fails

	// P245 long paths: the fake registry value, a scripted write error, and the writes made.
	longPaths    bool
	longPathsErr error
	lpWrites     int
}

func (f *fakeWin) LongPathsEnabled() (bool, error) { return f.longPaths, nil }
func (f *fakeWin) EnableLongPaths() error {
	f.lpWrites++
	if f.longPathsErr != nil {
		return f.longPathsErr
	}
	f.longPaths = true
	return nil
}

func (f *fakeWin) IsElevated() bool { return f.elevated }

// UserExists is the only account call setup has: AAM never deletes a Windows account (P248).
func (f *fakeWin) UserExists(a string) (bool, error) {
	if f.userErr != nil {
		return false, f.userErr
	}
	return f.users[a], nil
}
func (f *fakeWin) ApplyACL(context.Context, [][]string) error { return nil }
func (f *fakeWin) RegisterEventSource(string) error           { return nil }
func (f *fakeWin) RemoveEventSource(string) error             { return nil }
func (f *fakeWin) InstallService(sp winsys.InstallSpec) error { f.svcSpec = sp; return nil }
func (f *fakeWin) SetRecovery(_ string, a []winsys.RecoveryAction, r time.Duration, b bool) error {
	f.recovery, f.reset, f.onNonCrash = a, r, b
	return nil
}
func (f *fakeWin) StartService(string) error { f.svcState = winsys.StateRunning; return nil }
func (f *fakeWin) StopService(string, time.Duration) error {
	f.svcState = winsys.StateStopped
	return nil
}
func (f *fakeWin) DeleteService(string) error { f.svcState = winsys.StateNotInstalled; return nil }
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

func (f *fakeWin) QueryServiceConfig(string) (winsys.ServiceConfig, error) {
	return winsys.ServiceConfig{}, winsys.ErrNotInstalled
}
func (f *fakeWin) QueryTask(string) (winsys.TaskInfo, error) { return winsys.TaskInfo{}, nil }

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
		AdminPassword: testAdminPW,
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
	resNoElev := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec, Probes: okProbes}, setup.Options{AnswersPath: ansPath})
	if resNoElev.Exit != 3 {
		t.Fatalf("expected exit 3 when not elevated, got %+v", resNoElev)
	}

	// Elevated install
	fw.elevated = true
	res := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec, Probes: okProbes}, setup.Options{AnswersPath: ansPath})
	if res.Exit != 0 {
		t.Fatalf("Install failed: %+v", res)
	}
	if _, err := os.Stat(ansPath); !os.IsNotExist(err) {
		t.Fatalf("expected answers file deleted, stat err=%v", err)
	}
	if !fw.taskReg || fw.svcState != winsys.StateRunning || !fw.fwExists {
		t.Fatalf("expected task/service/firewall provisioned, got %+v", fw)
	}

	// P52 / P94: Local System with no password, and 3 restarts then no action.
	if fw.svcSpec.Account != "LocalSystem" || fw.svcSpec.Password != "" {
		t.Fatalf("service spec = %+v, want Account LocalSystem and no password", fw.svcSpec)
	}
	wantRec := []winsys.RecoveryAction{
		{Type: "restart", Delay: time.Minute},
		{Type: "restart", Delay: 5 * time.Minute},
		{Type: "restart", Delay: 15 * time.Minute},
		{Type: "none"},
	}
	if !reflect.DeepEqual(fw.recovery, wantRec) || fw.reset != 24*time.Hour || !fw.onNonCrash {
		t.Fatalf("recovery = %+v reset=%v nonCrash=%v, want %+v / 24h / true", fw.recovery, fw.reset, fw.onNonCrash, wantRec)
	}

	// Re-run without answers (idempotent)
	res2 := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec, Probes: okProbes}, setup.Options{})
	if res2.Exit != 0 {
		t.Fatalf("Idempotent re-run failed: %+v", res2)
	}
	// P245: the re-run without answers (what RUNBOOK and doctor advise after an old-binary upgrade) also sets
	// long paths when they are off.
	fw.longPaths, fw.lpWrites = false, 0
	res3 := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec, Probes: okProbes}, setup.Options{})
	if res3.Exit != 0 || fw.lpWrites != 1 || !strings.Contains(res3.Report, "long_paths: done") {
		t.Fatalf("re-run without answers: exit %d, writes %d, report:\n%s", res3.Exit, fw.lpWrites, res3.Report)
	}

	// Uninstall
	uRes := setup.Uninstall(context.Background(), setup.Deps{Win: fw, Paths: p}, true, false)
	if uRes.Exit != 0 || fw.taskReg || fw.svcState != winsys.StateNotInstalled {
		t.Fatalf("Uninstall failed: %+v fw=%+v", uRes, fw)
	}
}

// TestUninstallPurgeLeavesLegacyAccount (P248): a purge never deletes the AamBackupSvc account an older install
// may have left (WinOps has no delete call at all); it only reports it when it exists.
func TestUninstallPurgeLeavesLegacyAccount(t *testing.T) {
	const line = `legacy_service_account: kept (left in place: .\AamBackupSvc (not created by this installer))`
	for _, tc := range []struct {
		name    string
		users   map[string]bool
		userErr error
		want    bool
	}{
		{"present", map[string]bool{`.\AamBackupSvc`: true}, nil, true},
		{"absent", map[string]bool{}, nil, false},
		{"lookup fails", map[string]bool{}, errors.New("access denied"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := paths.Paths{Root: filepath.Join(t.TempDir(), "root")}
			if err := os.MkdirAll(p.RunDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			fw := &fakeWin{elevated: true, users: tc.users, userErr: tc.userErr, svcState: winsys.StateStopped}
			res := setup.Uninstall(context.Background(), setup.Deps{Win: fw, Paths: p}, false, true)
			if res.Exit != 0 {
				t.Fatalf("Uninstall purge: %+v", res)
			}
			if got := strings.Contains(res.Report, line); got != tc.want {
				t.Fatalf("report line %q present = %v, want %v:\n%s", line, got, tc.want, res.Report)
			}
			if tc.want && !fw.users[`.\AamBackupSvc`] {
				t.Fatal("the account is gone")
			}
		})
	}
}
