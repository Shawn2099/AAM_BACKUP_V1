//go:build testseams

package setup

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/lab"
	"aam/internal/winsys"
)

type labWin struct {
	svc  winsys.InstallSpec
	task winsys.TaskSpec
}

func (*labWin) IsElevated() bool                                { return true }
func (*labWin) LongPathsEnabled() (bool, error)                 { return false, nil }
func (*labWin) EnableLongPaths() error                          { panic("a lab install must not write the long-path setting") }
func (*labWin) UserExists(string) (bool, error)                 { panic("a lab must not look up the legacy account") }
func (*labWin) ApplyACL(context.Context, [][]string) error      { return nil }
func (*labWin) RegisterEventSource(string) error                { return nil }
func (*labWin) RemoveEventSource(string) error                  { return nil }
func (w *labWin) InstallService(sp winsys.InstallSpec) error    { w.svc = sp; return nil }
func (*labWin) StartService(string) error                       { return nil }
func (*labWin) StopService(string, time.Duration) error         { return nil }
func (*labWin) DeleteService(string) error                      { return nil }
func (*labWin) QueryService(string) (winsys.ServiceInfo, error) { return winsys.ServiceInfo{}, nil }
func (*labWin) QueryServiceConfig(string) (winsys.ServiceConfig, error) {
	return winsys.ServiceConfig{}, winsys.ErrNotInstalled
}
func (*labWin) QueryTask(string) (winsys.TaskInfo, error) { return winsys.TaskInfo{}, nil }
func (w *labWin) RegisterTask(ts winsys.TaskSpec) error   { w.task = ts; return nil }
func (*labWin) DeleteTask(string) error                   { return nil }
func (*labWin) QueryFirewall(string) (winsys.FirewallRuleInfo, error) {
	return winsys.FirewallRuleInfo{}, nil
}
func (*labWin) SetRecovery(string, []winsys.RecoveryAction, time.Duration, bool) error {
	return nil
}
func (*labWin) RunSystemTool(context.Context, string, []string, time.Duration) winsys.ToolResult {
	return winsys.ToolResult{}
}

// TestLabInstall_ServiceEnvironmentAndTaskArgs: in a lab the service gets the lab file in its own
// environment and the watchdog task passes it on its command line (a task has no environment).
func TestLabInstall_ServiceEnvironmentAndTaskArgs(t *testing.T) {
	base := filepath.Join(t.TempDir(), "aam_lab", "L02")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	q := strconv.Quote
	path := filepath.Join(base, "lab.toml")
	body := strings.Join([]string{
		`lane = "L02_x"`, `service_name = "AamLab_L02"`, `task_name = "AamLabWatchdog_L02"`,
		"home = " + q(filepath.Join(base, "home")), "dashboard_port = 18402",
		"clock_offset_file = " + q(filepath.Join(base, "clock_offset.txt")),
		`nettime_url = ""`, `nettime_ca = ""`, "nas_local_ok = false", `shutdown_exe = ""`, `wake_addr = ""`,
		`cloud_root = ""`, `mail_ca = ""`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, restore, err := lab.UseForTest(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)

	var envName string
	var env []string
	prev := labServiceEnv
	labServiceEnv = func(name string, e []string) error { envName, env = name, e; return nil }
	t.Cleanup(func() { labServiceEnv = prev })

	w := &labWin{}
	if err := EnsureService(w, `C:\aam_lab\L02\bin\aam.exe`); err != nil {
		t.Fatal(err)
	}
	if envName != winsys.ServiceName || len(env) != 1 || env[0] != s.EnvLine || !strings.HasSuffix(env[0], "="+path) {
		t.Fatalf("service environment %s = %q, want [%s]", envName, env, s.EnvLine)
	}
	if !strings.Contains(w.svc.DisplayName, "LAB") {
		t.Errorf("service display name %q does not say LAB", w.svc.DisplayName)
	}
	if err := EnsureWatchdogTask(w, `C:\aam_lab\L02\bin\aam.exe`, base, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(w.task.Args, " "); got != "--lab-file "+path+" watchdog" {
		t.Fatalf("task args %q", got)
	}
}

// TestLabSkipsStaleRemoval: in a lab nothing old is removed and the report says so (P211, lab safety).
func TestLabSkipsStaleRemoval(t *testing.T) {
	base := filepath.Join(t.TempDir(), "aam_lab", "L03")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	q := strconv.Quote
	path := filepath.Join(base, "lab.toml")
	body := strings.Join([]string{
		`lane = "L03_x"`, `service_name = "AamLab_L03"`, `task_name = "AamLabWatchdog_L03"`,
		"home = " + q(filepath.Join(base, "home")), "dashboard_port = 18403",
		"clock_offset_file = " + q(filepath.Join(base, "clock_offset.txt")),
		`nettime_url = ""`, `nettime_ca = ""`, "nas_local_ok = false", `shutdown_exe = ""`, `wake_addr = ""`,
		`cloud_root = ""`, `mail_ca = ""`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, restore, err := lab.UseForTest(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)
	steps, warned := RemoveStale(&labWin{})
	if warned || len(steps) != 1 || steps[0].Detail != "skipped (lab)" || steps[0].State != "skipped" {
		t.Fatalf("steps %+v warned %v", steps, warned)
	}
	// P245: a lab build does not change the machine-wide long-path setting (labWin panics on a write).
	if st, w := EnsureLongPaths(&labWin{}); w || st.State != "skipped" || st.Detail != "skipped (lab)" {
		t.Fatalf("long paths in a lab: %+v warned %v", st, w)
	}
}
