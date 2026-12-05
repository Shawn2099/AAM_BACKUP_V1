package setup

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/winsys"
)

// k2RollbackFixture is an installed program after an upgrade: aam.exe (the new one), aam.exe.prev (the old one)
// and config.toml with body.
func k2RollbackFixture(t *testing.T, body string) (paths.Paths, *lifecycleFakeWin) {
	t.Helper()
	p, _ := upgradeFixture(t)
	writeFile(t, p.AamExePrev(), "prev-aam")
	writeFile(t, p.Config(), body)
	return p, &lifecycleFakeWin{elevated: true, started: true}
}

func k2Rollback(p paths.Paths, fw *lifecycleFakeWin) Result {
	return Rollback(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, RollbackOptions{})
}

// wantUntouched checks that a refused rollback changed nothing: the service was not stopped, the binaries were
// not swapped, no maintenance flag is left and config.toml is as it was.
func wantUntouched(t *testing.T, p paths.Paths, fw *lifecycleFakeWin, body string) {
	t.Helper()
	for _, op := range fw.ops {
		if op == "stop_service" || op == "start_service" {
			t.Errorf("service was touched: ops %v", fw.ops)
		}
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("aam.exe = %q, want the current one (old-aam) still in place", got)
	}
	if got := readStr(t, p.AamExePrev()); got != "prev-aam" {
		t.Errorf("aam.exe.prev = %q, want prev-aam", got)
	}
	if _, err := os.Stat(p.MaintenanceFlag()); err == nil {
		t.Errorf("maintenance flag left behind")
	}
	if got := readStr(t, p.Config()); got != body {
		t.Errorf("config.toml changed:\n%s", got)
	}
}

// K2, plan section 3 (rollback): a setting 2.0.3 refuses stops the rollback before anything is touched, and the
// report names each key and how to set it back.
func TestK2_RollbackRefusedWithA21Key(t *testing.T) {
	body := testMinimalConfig + "\n[window]\nstart = \"22:00\"\n\n[network]\nproxy = \"http://proxy.example.test:3128\"\n"
	p, fw := k2RollbackFixture(t, body)
	res := k2Rollback(p, fw)
	if res.Exit == 0 {
		t.Fatalf("rollback went on with 2.1 keys set:\n%s", res.Report)
	}
	for _, want := range []string{"config_203: failed", "window.start: " + reset203["window.start"], "network.proxy: " + reset203["network.proxy"], "Setup changed nothing"} {
		if !strings.Contains(res.Report, want) {
			t.Errorf("report lacks %q:\n%s", want, res.Report)
		}
	}
	if strings.Contains(res.Report, "window.end") {
		t.Errorf("report names window.end, which is at its default:\n%s", res.Report)
	}
	wantUntouched(t, p, fw, body)
}

// Port 465 and a sender that differs from the user (2.1 allows both; 2.0.3 refused them) are refused too.
func TestK2_RollbackRefusedWithA21Value(t *testing.T) {
	body := strings.Replace(strings.Replace(testMinimalConfig, "smtp_port = 587", "smtp_port = 465", 1),
		`sender = "alerts@example.test"`, `sender = "backup@example.test"`, 1)
	p, fw := k2RollbackFixture(t, body)
	res := k2Rollback(p, fw)
	if res.Exit == 0 || !strings.Contains(res.Report, "notifications.smtp_port: ") || !strings.Contains(res.Report, "notifications.sender: ") {
		t.Fatalf("exit %d, want a refusal naming smtp_port and sender:\n%s", res.Exit, res.Report)
	}
	wantUntouched(t, p, fw, body)
}

// A config.toml that does not load is refused with the problem; nothing is touched.
func TestK2_RollbackRefusedWithAnUnreadableConfig(t *testing.T) {
	body := testMinimalConfig + "\nunknown_key = 1\n"
	p, fw := k2RollbackFixture(t, body)
	res := k2Rollback(p, fw)
	if res.Exit == 0 || !strings.Contains(res.Report, "AAM Backup cannot read config.toml") {
		t.Fatalf("exit %d, want a refusal for the unreadable file:\n%s", res.Exit, res.Report)
	}
	wantUntouched(t, p, fw, body)
}

// A file in the 2.0.3 shape (what a save writes when no 2.1 setting is used) passes and is not rewritten.
func TestK2_RollbackPassesWithA203File(t *testing.T) {
	p, fw := k2RollbackFixture(t, testMinimalConfig)
	cfg, err := config.Load(p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(context.Background(), p.Config(), nil, cfg, "test", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	saved := readStr(t, p.Config())
	_ = os.Remove(p.Config() + ".bak")
	res := k2Rollback(p, fw)
	if res.Exit != 0 {
		t.Fatalf("exit %d, want 0:\n%s", res.Exit, res.Report)
	}
	if !strings.Contains(res.Report, "config_203: unchanged") || !strings.Contains(res.Report, "swap_binaries: done") {
		t.Errorf("report:\n%s", res.Report)
	}
	if got := readStr(t, p.Config()); got != saved {
		t.Errorf("config.toml was rewritten:\n%s", got)
	}
	if _, err := os.Stat(p.Config() + ".bak"); err == nil {
		t.Errorf("config.toml.bak written for a file that needed no change")
	}
	if got := readStr(t, p.AamExe()); got != "prev-aam" {
		t.Errorf("aam.exe = %q, want prev-aam", got)
	}
	if _, err := os.Stat(p.Config() + ".rollback-check"); err == nil {
		t.Errorf("side file left behind")
	}
}

// A hand-edited file with 2.1 keys at their default values loads to the same Config as a 2.0.3 file, so
// NotFor203 is empty, but 2.0.3 would refuse the unknown keys. The rollback saves the file again without them
// (same meaning; the old file is config.toml.bak) and goes on.
func TestK2_RollbackDropsHandEditedDefaultKeys(t *testing.T) {
	body := strings.Replace(testMinimalConfig, `reports = ["ops@example.test"]`, "reports = [\"ops@example.test\"]\ntime_limit_nights = 3", 1) +
		"\n[window]\nstart = \"23:00\"\nend = \"06:00\"\n\n[network]\nproxy = \"\"\n"
	p, fw := k2RollbackFixture(t, body)
	if cfg, err := config.Load(p.Config()); err != nil || len(config.NotFor203(cfg)) != 0 {
		t.Fatalf("fixture: load err %v, NotFor203 must be empty for default values", err)
	}
	res := k2Rollback(p, fw)
	if res.Exit != 0 {
		t.Fatalf("exit %d, want 0:\n%s", res.Exit, res.Report)
	}
	if !strings.Contains(res.Report, "config_203: done") {
		t.Errorf("report lacks the re-save step:\n%s", res.Report)
	}
	got := readStr(t, p.Config())
	for _, key := range []string{"[window]", "[network]", "time_limit_nights", "start =", "proxy ="} {
		if strings.Contains(got, key) {
			t.Errorf("config.toml still holds %q:\n%s", key, got)
		}
	}
	cfg, err := config.Load(p.Config())
	if err != nil {
		t.Fatalf("re-saved config does not load: %v", err)
	}
	if cfg.FirmName != "Test Firm" || cfg.Cloud.Bucket != "test-bucket" || cfg.Notifications.Alerts[0] != "ops@example.test" {
		t.Errorf("re-saved config lost settings: %+v", cfg)
	}
	if bak := readStr(t, p.Config()+".bak"); bak != body {
		t.Errorf("config.toml.bak is not the file as it was:\n%s", bak)
	}
	if got := readStr(t, p.AamExe()); got != "prev-aam" {
		t.Errorf("aam.exe = %q, want prev-aam", got)
	}
}

// Every key NotFor203 can name has a line saying how to set it back.
func TestK2_Reset203CoversNotFor203(t *testing.T) {
	cfg := config.Default()
	cfg.NightWindow.Start, cfg.NightWindow.End = "22:00", "05:00"
	cfg.Notifications.TimeLimitNights = 5
	cfg.Network.Proxy = "http://proxy.example.test:3128"
	cfg.Notifications.SMTPPort = 465
	cfg.Notifications.SMTPUsername = "backupuser"
	cfg.Notifications.Sender = "backup@example.test"
	keys := config.NotFor203(&cfg)
	if len(keys) != 7 {
		t.Fatalf("NotFor203 = %v, want all 7 keys (update this test when NotFor203 changes)", keys)
	}
	for _, k := range keys {
		if reset203[k] == "" {
			t.Errorf("no reset line for %s", k)
		}
	}
	if len(reset203) != len(keys) {
		t.Errorf("reset203 has %d lines, NotFor203 names %d keys", len(reset203), len(keys))
	}
}

// upgradeNetshFailWin fails the firewall rule during an upgrade (netsh exits 1).
type upgradeNetshFailWin struct{ *lifecycleFakeWin }

func (w upgradeNetshFailWin) RunSystemTool(_ context.Context, name string, _ []string, _ time.Duration) winsys.ToolResult {
	if name == "netsh" {
		return winsys.ToolResult{Exit: 1, Stderr: "The requested operation requires elevation."}
	}
	return winsys.ToolResult{}
}

// P197, B5 (K2 extra): a failed firewall rule during an upgrade is a warning; the upgrade goes on, exit 0.
func TestK2_UpgradeFirewallFailureWarns(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &lifecycleFakeWin{elevated: true}
	res := Upgrade(context.Background(), Deps{Paths: p, Win: upgradeNetshFailWin{fw}, Now: time.Now}, UpgradeOptions{NewBinDir: newBin, Quiet: true})
	if res.Exit != 0 || !res.Warned {
		t.Fatalf("exit %d warned %v, want 0 and warned:\n%s", res.Exit, res.Warned, res.Report)
	}
	if !strings.Contains(res.Report, "firewall: warning (Setup could not make the firewall rule. Other computers can fail to open the dashboard. Add an inbound rule for TCP port 8443") {
		t.Errorf("report lacks the firewall warning:\n%s", res.Report)
	}
	if !strings.Contains(res.Report, "windows_objects: done") || !strings.Contains(res.Report, "start_check: done") {
		t.Errorf("upgrade did not go on:\n%s", res.Report)
	}
	if got := readStr(t, p.AamExe()); got != "new-aam" {
		t.Errorf("aam.exe = %q, want new-aam (not rolled back)", got)
	}
}

// The golden file 2.0.3 wrote (config/testdata/config_203.toml) passes the guard and is not rewritten.
func TestK2_RollbackPassesWithThe203Golden(t *testing.T) {
	golden, err := os.ReadFile("../config/testdata/config_203.toml")
	if err != nil {
		t.Fatal(err)
	}
	p, fw := k2RollbackFixture(t, string(golden))
	res := k2Rollback(p, fw)
	if res.Exit != 0 || !strings.Contains(res.Report, "config_203: unchanged") {
		t.Fatalf("exit %d, want 0 with config_203 unchanged:\n%s", res.Exit, res.Report)
	}
	if got := readStr(t, p.Config()); got != string(golden) {
		t.Errorf("config.toml was rewritten:\n%s", got)
	}
}

// #111: the guard looks at the version of aam.exe.prev. A previous version that is 2.1 or newer reads every 2.1
// setting, so the rollback goes on with the file as it is. 2.0.3, an unknown version and a probe that fails
// keep the guard.
func TestK2_RollbackGuardFollowsPrevVersion(t *testing.T) {
	body := testMinimalConfig + "\n[window]\nstart = \"22:00\"\n\n[network]\nproxy = \"http://proxy.example.test:3128\"\n"
	cases := []struct {
		name   string
		banner string
		err    error
		wantOK bool
	}{
		{"2.1.1 previous", "aam 2.1.1 (commit abc, built x) (expected rclone v1.76.0)\n", nil, true},
		{"2.0.3 previous", "aam 2.0.3 (commit abc, built x)\n", nil, false},
		{"dev build previous", "aam 0.0.0-dev (commit unknown, built )\n", nil, false},
		{"garbage", "hello", nil, false},
		{"probe fails", "", errors.New("not an executable"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, fw := k2RollbackFixture(t, body)
			var probed string
			res := Rollback(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, RollbackOptions{
				PrevVersion: func(_ context.Context, path string) (string, error) { probed = path; return tc.banner, tc.err },
			})
			if probed != p.AamExePrev() {
				t.Errorf("probed %q, want %q", probed, p.AamExePrev())
			}
			if tc.wantOK {
				if res.Exit != 0 || !strings.Contains(res.Report, "config_203: skipped") {
					t.Fatalf("exit %d, want 0 with the guard skipped:\n%s", res.Exit, res.Report)
				}
				if got := readStr(t, p.Config()); got != body {
					t.Errorf("config.toml was changed:\n%s", got)
				}
				if got := readStr(t, p.AamExe()); got != "prev-aam" {
					t.Errorf("aam.exe = %q, want prev-aam", got)
				}
				return
			}
			if res.Exit == 0 || !strings.Contains(res.Report, "window.start") {
				t.Fatalf("exit %d, want the guard to refuse:\n%s", res.Exit, res.Report)
			}
			wantUntouched(t, p, fw, body)
		})
	}
}
