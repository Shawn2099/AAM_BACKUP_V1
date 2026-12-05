package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/paths"
	"aam/internal/winsys"
)

// upgradeFakeWin fails InstallService (a late upgrade step) and, optionally, every StartService.
type upgradeFakeWin struct {
	lifecycleFakeWin
	installErr  error
	startAlways error
}

func (f *upgradeFakeWin) InstallService(sp winsys.InstallSpec) error {
	if f.installErr != nil {
		f.ops = append(f.ops, "install_service")
		return f.installErr
	}
	return f.lifecycleFakeWin.InstallService(sp)
}

func (f *upgradeFakeWin) StartService(n string) error {
	if f.startAlways != nil {
		f.ops = append(f.ops, "start_service")
		return f.startAlways
	}
	return f.lifecycleFakeWin.StartService(n)
}

func upgradeFixture(t *testing.T) (paths.Paths, string) {
	t.Helper()
	root := t.TempDir()
	newBin := t.TempDir()
	p := paths.Paths{Root: root, Bin: filepath.Join(root, "bin")}
	for path, body := range map[string]string{
		p.Config():                          testMinimalConfig,
		p.AamExe():                          "old-aam",
		p.RcloneExe():                       "old-rclone",
		filepath.Join(newBin, "aam.exe"):    "new-aam",
		filepath.Join(newBin, "rclone.exe"): "new-rclone",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return p, newBin
}

func readStr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func doUpgrade(p paths.Paths, w WinOps, newBin string) Result {
	return Upgrade(context.Background(), Deps{Paths: p, Win: w, Now: time.Now}, UpgradeOptions{NewBinDir: newBin, Quiet: true})
}

// R4-1: a failure at a late step rolls back to .prev, starts the old service, removes the flag, exits non-zero.
func TestUpgradeLateFailureRollsBackAndStartsOldService(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &upgradeFakeWin{lifecycleFakeWin: lifecycleFakeWin{elevated: true}, installErr: errors.New("scm busy")}
	res := doUpgrade(p, fw, newBin)
	if res.Exit == 0 {
		t.Fatalf("exit 0 on a failed upgrade; report:\n%s", res.Report)
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("aam.exe = %q, want old-aam restored", got)
	}
	if got := readStr(t, p.RcloneExe()); got != "old-rclone" {
		t.Errorf("rclone.exe = %q, want old-rclone restored", got)
	}
	if n := len(fw.ops); n == 0 || fw.ops[n-1] != "start_service" {
		t.Errorf("ops = %v, want the old service started last", fw.ops)
	}
	if _, err := os.Stat(p.MaintenanceFlag()); !os.IsNotExist(err) {
		t.Errorf("maintenance.flag still present (err=%v)", err)
	}
	if !strings.Contains(res.Report, "installed the previous version again") {
		t.Errorf("report does not say the rollback happened:\n%s", res.Report)
	}
}

// R4-1: the new service fails to start; the old binaries come back and the old service is started.
func TestUpgradeStartFailureRollsBack(t *testing.T) {
	p, newBin := upgradeFixture(t)
	calls := 0
	w := &startFailOnce{lifecycleFakeWin: &lifecycleFakeWin{elevated: true}, calls: &calls}
	res := doUpgrade(p, w, newBin)
	if res.Exit == 0 {
		t.Fatalf("exit 0; report:\n%s", res.Report)
	}
	if calls != 2 {
		t.Errorf("StartService calls = %d, want 2 (new, then old after rollback)", calls)
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("aam.exe = %q, want old-aam", got)
	}
	if _, err := os.Stat(p.MaintenanceFlag()); !os.IsNotExist(err) {
		t.Errorf("maintenance.flag still present")
	}
}

type startFailOnce struct {
	*lifecycleFakeWin
	calls *int
}

func (s *startFailOnce) StartService(string) error {
	*s.calls++
	if *s.calls == 1 {
		return errors.New("service did not start")
	}
	return nil
}

// R4-1: when the rollback cannot start the service either, the report says so and the flag is still removed.
func TestUpgradeRollbackAlsoFails(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &upgradeFakeWin{lifecycleFakeWin: lifecycleFakeWin{elevated: true}, installErr: errors.New("boom"), startAlways: errors.New("cannot start")}
	res := doUpgrade(p, fw, newBin)
	if res.Exit == 0 {
		t.Fatal("exit 0")
	}
	if !strings.Contains(res.Report, "UNKNOWN STATE") || !strings.Contains(res.Report, "cannot start") {
		t.Errorf("report must state the machine state:\n%s", res.Report)
	}
	if _, err := os.Stat(p.MaintenanceFlag()); !os.IsNotExist(err) {
		t.Errorf("maintenance.flag must be removed so the watchdog can alarm")
	}
}

// R4-5: running the same upgrade twice must keep the original .prev, so rollback returns to the old good build.
func TestUpgradeTwiceKeepsGoodPrev(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &lifecycleFakeWin{elevated: true}
	for i := 0; i < 2; i++ {
		if res := doUpgrade(p, fw, newBin); res.Exit != 0 {
			t.Fatalf("upgrade %d exit %d:\n%s", i, res.Exit, res.Report)
		}
	}
	if got := readStr(t, p.AamExe()); got != "new-aam" {
		t.Errorf("aam.exe = %q", got)
	}
	if got := readStr(t, p.AamExe()+".prev"); got != "old-aam" {
		t.Errorf("aam.exe.prev = %q, want old-aam kept", got)
	}
	if got := readStr(t, p.RcloneExe()+".prev"); got != "old-rclone" {
		t.Errorf("rclone.exe.prev = %q, want old-rclone kept", got)
	}
	if rb := Rollback(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, RollbackOptions{}); rb.Exit != 0 {
		t.Fatalf("rollback: %s", rb.Report)
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("after rollback aam.exe = %q, want old-aam", got)
	}
}
