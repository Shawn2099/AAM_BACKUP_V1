//go:build testseams && windows

package winsys

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLabShutdownNeverReal: with a lab file named, "shutdown" is refused without a stand-in and starts the
// stand-in (with the same arguments) when one is set. The real shutdown.exe is never started by this test:
// the cases that would reach it are checked on labTool only.
func TestLabShutdownNeverReal(t *testing.T) {
	prev := labShutdownExe
	t.Cleanup(func() { labShutdownExe = prev })

	t.Setenv("AAM_LAB_FILE", `C:\aam_sim\L00\lab.toml`)
	SetLabShutdown("")
	res := RunSystemTool(context.Background(), "shutdown", []string{"/m", `\192.0.2.10`, "/s", "/t", "60"}, 5*time.Second)
	if res.SpawnErr == nil || !strings.Contains(res.SpawnErr.Error(), "LAB BUILD") {
		t.Fatalf("no stand-in: result %+v, want a LAB BUILD refusal", res)
	}

	SetLabShutdown(`C:\Windows\System32\shutdown.exe`)
	if _, _, err := labTool("shutdown"); err == nil {
		t.Fatal("the real shutdown.exe was accepted as the stand-in")
	}

	missing := filepath.Join(t.TempDir(), "aamsim-nasoff.exe")
	SetLabShutdown(missing)
	res = RunSystemTool(context.Background(), "shutdown", []string{"/m", `\192.0.2.10`, "/s"}, 5*time.Second)
	if res.SpawnErr == nil || !strings.Contains(res.SpawnErr.Error(), "aamsim-nasoff.exe") {
		t.Fatalf("stand-in: result %+v, want a spawn error naming the stand-in (it does not exist)", res)
	}
	if exe, use, err := labTool("netsh"); use || err != nil || exe != "" {
		t.Fatalf("labTool(netsh) = %q, %v, %v; other tools are not redirected", exe, use, err)
	}

	os.Unsetenv("AAM_LAB_FILE")
	if _, use, err := labTool("shutdown"); use || err != nil {
		t.Fatalf("no lab file named: labTool(shutdown) = %v, %v; want the normal tool", use, err)
	}
}
