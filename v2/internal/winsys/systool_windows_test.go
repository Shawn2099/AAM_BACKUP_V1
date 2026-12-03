//go:build windows

package winsys

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestRunSystemToolFullPath runs read-only tools through the runner: started by full path under the
// system folder (B12), output captured, values passed to PowerShell only through the environment.
func TestRunSystemToolFullPath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	res := RunSystemTool(ctx, "icacls", []string{dir}, 30*time.Second)
	if res.SpawnErr != nil || res.Exit != 0 || !strings.Contains(strings.ToLower(res.Stdout), strings.ToLower(dir)) {
		t.Fatalf("icacls = %+v", res)
	}
	value := `E:\x'; Write-Output "injected"; '` + "\u0d15"
	res = RunPowerShell(ctx, `[Console]::OutputEncoding = [Text.Encoding]::UTF8; Write-Output ('v=' + $env:AAM_TEST_VALUE)`, []string{"AAM_TEST_VALUE=" + value}, time.Minute)
	if res.SpawnErr != nil || res.Exit != 0 || strings.TrimSpace(res.Stdout) != "v="+value {
		t.Fatalf("powershell = %+v", res)
	}
	if res := RunSystemTool(ctx, "cmd", []string{"/c", "echo x"}, time.Second); res.SpawnErr == nil {
		t.Fatal("cmd is not on the allow-list")
	}
}
