package setup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/paths"
	"aam/internal/winsys"
)

const testMinimalConfig = `schema_version = 1
firm_name = "Test Firm"

[source]
mode = "fy"
path = "C:\\Data"

[cloud]
bucket = "test-bucket"

[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "alerts@example.test"
sender = "alerts@example.test"
alerts = ["ops@example.test"]
reports = ["ops@example.test"]
`

type lifecycleFakeWin struct {
	RealWin
	elevated bool
	ops      []string
	queryErr error
	stopErr  error
	startErr error
	lastSvc  winsys.InstallSpec
	recovery []winsys.RecoveryAction
	running  bool  // QueryService reports Running (an SCM restart fired mid-swap)
	lpErr    error // scripted EnableLongPaths error (P245)
	// started is set by a successful StartService and cleared by a successful StopService: a started service
	// reports Running (#58 start check). crashStarts makes the first crashStarts starts end STOPPED at once
	// (a new exe that crashes at boot); starts counts the successful starts.
	started     bool
	crashStarts int
	starts      int
	queries     int
}

func (f *lifecycleFakeWin) IsElevated() bool { return f.elevated }

// The long-path methods are overridden so the embedded RealWin never reads or writes the real registry (P245).
func (f *lifecycleFakeWin) LongPathsEnabled() (bool, error) {
	f.ops = append(f.ops, "long_paths_read")
	return false, nil
}
func (f *lifecycleFakeWin) EnableLongPaths() error {
	f.ops = append(f.ops, "long_paths_write")
	return f.lpErr
}
func (f *lifecycleFakeWin) ApplyACL(context.Context, [][]string) error {
	return nil
}
func (f *lifecycleFakeWin) RegisterEventSource(string) error { return nil }
func (f *lifecycleFakeWin) RemoveEventSource(string) error   { return nil }
func (f *lifecycleFakeWin) QueryFirewall(string) (winsys.FirewallRuleInfo, error) {
	return winsys.FirewallRuleInfo{Exists: true, Enabled: true}, nil
}
func (f *lifecycleFakeWin) RunSystemTool(context.Context, string, []string, time.Duration) winsys.ToolResult {
	return winsys.ToolResult{Exit: 0}
}
func (f *lifecycleFakeWin) SetRecovery(_ string, a []winsys.RecoveryAction, _ time.Duration, _ bool) error {
	f.recovery = a
	return nil
}
func (f *lifecycleFakeWin) RegisterTask(winsys.TaskSpec) error { return nil }

func (f *lifecycleFakeWin) QueryService(name string) (winsys.ServiceInfo, error) {
	f.queries++
	if f.queryErr != nil {
		return winsys.ServiceInfo{}, f.queryErr
	}
	if f.running || (f.started && f.starts > f.crashStarts) {
		return winsys.ServiceInfo{State: winsys.StateRunning}, nil
	}
	return winsys.ServiceInfo{State: winsys.StateStopped}, nil
}

func (f *lifecycleFakeWin) StopService(name string, wait time.Duration) error {
	f.ops = append(f.ops, "stop_service")
	if f.stopErr == nil {
		f.started = false
	}
	return f.stopErr
}

func (f *lifecycleFakeWin) StartService(name string) error {
	f.ops = append(f.ops, "start_service")
	if f.startErr == nil {
		f.started = true
		f.starts++
	}
	return f.startErr
}

func (f *lifecycleFakeWin) DeleteService(name string) error {
	f.ops = append(f.ops, "delete_service")
	return nil
}

func (f *lifecycleFakeWin) DeleteTask(name string) error {
	f.ops = append(f.ops, "delete_task")
	return nil
}

func (f *lifecycleFakeWin) InstallService(sp winsys.InstallSpec) error {
	f.lastSvc = sp
	f.ops = append(f.ops, "install_service")
	return nil
}

func TestUpgradeAndRollback(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	newBin := t.TempDir()
	p := paths.Paths{Root: root, Bin: bin}

	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Config(), []byte(testMinimalConfig), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.AamExe(), []byte("old-aam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.RcloneExe(), []byte("old-rclone"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newBin, "aam.exe"), []byte("new-aam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newBin, "rclone.exe"), []byte("new-rclone"), 0o755); err != nil {
		t.Fatal(err)
	}

	fw := &lifecycleFakeWin{elevated: true}
	res := Upgrade(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, UpgradeOptions{
		NewBinDir: newBin,
		Quiet:     true,
		DoctorQuick: func(context.Context) (string, error) {
			return "all ok", nil
		},
	})
	if res.Exit != 0 {
		t.Fatalf("Upgrade exit = %d, want 0; report:\n%s", res.Exit, res.Report)
	}
	// STATUS I5: an upgrade sets the account to Local System (no password) and re-applies 3 restarts then none.
	if fw.lastSvc.Account != "LocalSystem" || fw.lastSvc.Password != "" {
		t.Errorf("Upgrade service spec = %+v, want Account LocalSystem and no password", fw.lastSvc)
	}
	if n := len(fw.recovery); n != 4 || fw.recovery[3].Type != "none" || fw.recovery[2].Type != "restart" {
		t.Errorf("Upgrade recovery = %+v, want 3 restarts then none", fw.recovery)
	}
	if got, _ := os.ReadFile(p.AamExe()); string(got) != "new-aam" {
		t.Errorf("aam.exe = %q, want new-aam", got)
	}
	if got, _ := os.ReadFile(p.AamExe() + ".prev"); string(got) != "old-aam" {
		t.Errorf("aam.exe.prev = %q, want old-aam", got)
	}
	if _, err := os.Stat(p.Config() + ".bak"); err != nil {
		t.Errorf("config.toml.bak missing: %v", err)
	}

	// Now Rollback: schema_version unchanged, so config.toml is preserved and old-aam is restored.
	rb := Rollback(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, RollbackOptions{})
	if rb.Exit != 0 {
		t.Fatalf("Rollback exit = %d, want 0; report:\n%s", rb.Exit, rb.Report)
	}
	if got, _ := os.ReadFile(p.AamExe()); string(got) != "old-aam" {
		t.Errorf("after rollback aam.exe = %q, want old-aam", got)
	}
}

func TestUninstallTaskBeforeServiceAndKeepData(t *testing.T) {
	root := t.TempDir()
	p := paths.Paths{Root: root, Bin: filepath.Join(root, "bin")}
	if err := os.WriteFile(p.Config(), []byte(testMinimalConfig), 0o640); err != nil {
		t.Fatal(err)
	}
	fw := &lifecycleFakeWin{elevated: true}
	res := Uninstall(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, true, false)
	if res.Exit != 0 {
		t.Fatalf("Uninstall exit = %d, want 0; report:\n%s", res.Exit, res.Report)
	}
	joined := strings.Join(fw.ops, ",")
	if !strings.Contains(joined, "delete_task,stop_service,delete_service") {
		t.Errorf("expected delete_task before stop_service/delete_service, got %v", fw.ops)
	}
	if _, err := os.Stat(p.Config()); err != nil {
		t.Errorf("keepData=true should preserve config.toml: %v", err)
	}
}
