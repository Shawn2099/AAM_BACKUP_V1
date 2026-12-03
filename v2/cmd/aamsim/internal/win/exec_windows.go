//go:build sim && windows

// Package win is the harness's only door to Windows: system tools by full path, processes, services,
// disks. Every function that changes something takes a name or a path the caller has already passed
// through the cleanup ledger's guard; the functions here add their own last checks (lab prefixes, the
// lab service name, recorded snapshot IDs) so a bug in a caller cannot reach production objects.
package win

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// System32 returns %SystemRoot%\System32.
func System32() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32")
}

// Tool returns the full path of a system tool (never resolved through PATH).
func Tool(name string) string {
	if name == "powershell.exe" {
		return filepath.Join(System32(), "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	return filepath.Join(System32(), name)
}

// Result is a finished command.
type Result struct {
	Out  string
	Exit int
}

// Run runs a system tool by full path with a time limit and returns its combined output.
func Run(timeout time.Duration, tool string, args ...string) (Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, Tool(tool), args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	r := Result{Out: strings.TrimSpace(out.String())}
	if ee, ok := err.(*exec.ExitError); ok {
		r.Exit = ee.ExitCode()
		return r, fmt.Errorf("%s %s: exit %d: %s", tool, strings.Join(args, " "), r.Exit, lastLines(r.Out, 4))
	}
	if err != nil {
		return r, fmt.Errorf("%s: %w", tool, err)
	}
	return r, nil
}

// PS runs a Windows PowerShell 5.1 script. Values must be quoted with Q by the caller.
func PS(timeout time.Duration, script string) (string, error) {
	r, err := Run(timeout, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", "$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; try { "+script+" } catch { Write-Output $_; exit 1 }; exit 0")
	return r.Out, err
}

// Q quotes a value for PowerShell as a single-quoted literal.
func Q(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, " | ")
}

// IsAdmin reports whether the process runs elevated (it can create shares, rules and users).
func IsAdmin() bool {
	_, err := Run(20*time.Second, "net.exe", "session")
	return err == nil
}
