//go:build !testseams

package config

import (
	"os"
	"path/filepath"
	"testing"

	"aam/internal/lab"
)

// TestReleaseBuildRefusesLabNASAddr: in a release build (no testseams tag) a lab file that asks for the
// exception (nas_local_ok = true, named by the lab variable) changes nothing: a NAS on 192.0.2.x that is on
// this machine is still refused. (The lab package's own release test proves the variable is not even read.)
func TestReleaseBuildRefusesLabNASAddr(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aam_lab", "L02", "lab.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "lane = \"L02_x\"\nnas_local_ok = true\nshutdown_exe = 'C:\\x\\aamsim-nasoff.exe'\nwake_addr = \"127.0.0.1:18702\"\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AAM_"+"LAB_FILE", path)
	if s := lab.Active(); s != nil {
		t.Fatalf("a release build has an active lab: %+v", s)
	}
	if natProblem("192.0.2.10", labNASEnv()) == "" {
		t.Fatal("release build accepted a NAS on the lab address although it is on this machine")
	}
}
