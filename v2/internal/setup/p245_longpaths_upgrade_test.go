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
)

// p245UpgradeRig is an installed system (config.toml, old binaries) with a staged new build.
func p245UpgradeRig(t *testing.T) (paths.Paths, string) {
	t.Helper()
	root := t.TempDir()
	newBin := t.TempDir()
	p := paths.Paths{Root: root, Bin: filepath.Join(root, "bin")}
	files := map[string]string{
		p.Config():                          testMinimalConfig,
		p.AamExe():                          "old-aam",
		p.RcloneExe():                       "old-rclone",
		filepath.Join(newBin, "aam.exe"):    "new-aam",
		filepath.Join(newBin, "rclone.exe"): "new-rclone",
	}
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return p, newBin
}

// P245 on an upgrade: the upgrade (run by the installed aam.exe with the same `install --upgrade --new-bin`
// command line as before; no new flag) enables long paths after the Windows objects, and a failed write is a
// warning step that never aborts or rolls back the upgrade.
func TestP245_UpgradeEnablesLongPathsWarnOnly(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lpErr     error
		wantState string
		wantWarn  bool
	}{
		{"write ok", nil, "done", false},
		{"write refused", errors.New("Access is denied."), "warning", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, newBin := p245UpgradeRig(t)
			fw := &lifecycleFakeWin{elevated: true, lpErr: tc.lpErr}
			res := Upgrade(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, UpgradeOptions{NewBinDir: newBin, Quiet: true})
			if res.Exit != 0 {
				t.Fatalf("Upgrade exit = %d, want 0; report:\n%s", res.Exit, res.Report)
			}
			if res.Warned != tc.wantWarn {
				t.Errorf("Warned = %v, want %v", res.Warned, tc.wantWarn)
			}
			if !strings.Contains(strings.Join(fw.ops, ","), "long_paths_write") {
				t.Errorf("ops = %v, want a long-path write", fw.ops)
			}
			if !strings.Contains(res.Report, "long_paths: "+tc.wantState) {
				t.Errorf("report has no long_paths: %s line:\n%s", tc.wantState, res.Report)
			}
			if got, _ := os.ReadFile(p.AamExe()); string(got) != "new-aam" {
				t.Errorf("aam.exe = %q, want new-aam (the upgrade must complete)", got)
			}
			if !strings.Contains(res.Report, "start_service: done") {
				t.Errorf("service not started after the long-path step:\n%s", res.Report)
			}
		})
	}
}
