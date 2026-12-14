//go:build testseams

package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"aam/internal/lab"
)

func useLab(t *testing.T, nasLocalOK bool) {
	t.Helper()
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
		`nettime_url = ""`, `nettime_ca = ""`, "nas_local_ok = " + strconv.FormatBool(nasLocalOK),
		"shutdown_exe = " + q(filepath.Join(base, "bin", "aamsim-nasoff.exe")), `wake_addr = ""`,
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
}

// TestLabNASAddrAcceptedInLabBuild: in a lab build with nas_local_ok, a NAS on the stand-in's 192.0.2.x
// address is accepted although the address is on this machine; loopback, the computer name and a
// non-lab address that is on this machine are still refused. Without nas_local_ok nothing changes.
func TestLabNASAddrAcceptedInLabBuild(t *testing.T) {
	useLab(t, true)
	env := labNASEnv()
	if p := natProblem("192.0.2.10", env); p != "" {
		t.Errorf("lab NAS address refused: %s", p)
	}
	for _, host := range []string{"127.0.0.1", "labbox", "192.168.1.50"} {
		if natProblem(host, env) == "" {
			t.Errorf("%s accepted although it is this machine", host)
		}
	}
}

func TestLabNASAddrRefusedWithoutNASLocalOK(t *testing.T) {
	useLab(t, false)
	if natProblem("192.0.2.10", labNASEnv()) == "" {
		t.Error("lab NAS address accepted without nas_local_ok")
	}
}
