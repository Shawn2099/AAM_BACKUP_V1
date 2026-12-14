//go:build testseams

package restore

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"aam/internal/lab"
)

// TestLabElevatedCopyKeepsLabFile: the UAC copy does not inherit the environment, so in a lab it gets the
// lab file on its command line; without a lab it is plain "restore".
func TestLabElevatedCopyKeepsLabFile(t *testing.T) {
	if got := strings.Join(elevatedArgs(), " "); got != "restore" {
		t.Fatalf("no lab: elevated args %q, want restore", got)
	}
	base := filepath.Join(t.TempDir(), "aam_sim", "L03")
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
		"cloud_root = " + q(filepath.Join(base, "cloud")), `mail_ca = ""`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, restore, err := lab.UseForTest(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)
	if got := strings.Join(elevatedArgs(), " "); got != "--lab-file "+path+" restore" {
		t.Fatalf("lab: elevated args %q", got)
	}
}
