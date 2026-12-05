//go:build windows

package winsys

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"golang.org/x/sys/windows"
)

// toolWaitDelay bounds how long Wait keeps reading output after the tool exited or was killed, so a
// grandchild that inherited the output pipes cannot hold the caller.
const toolWaitDelay = 5 * time.Second

// RunSystemTool runs an allow-listed Windows built-in tool with HideWindowAttr and timeout. The tool is
// started by its full path under the system folder (B12).
func RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) ToolResult {
	return runTool(ctx, name, args, nil, limit)
}

// RunPowerShell runs a fixed script with Windows PowerShell 5.1 (by full path), without profile, without
// prompts and with execution policy Bypass. The script is passed as -EncodedCommand, so no quoting of the
// script text is involved. Values the script needs go through env ("NAME=value"), never into the script
// text. ctx cancellation or the limit kills powershell.exe; any child it started is killed with it (job
// object).
func RunPowerShell(ctx context.Context, script string, env []string, limit time.Duration) ToolResult {
	return runTool(ctx, "powershell", PowerShellArgs(script), env, limit)
}

// RunProgramVersion runs "<exe> version" for an AAM program file (an older aam.exe kept as aam.exe.prev) and
// returns its standard output. It is bounded by limit, hidden, and its children die with it. Only the version
// verb is ever passed.
func RunProgramVersion(ctx context.Context, exe string, limit time.Duration) (string, error) {
	if limit <= 0 {
		limit = 15 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(runCtx, exe, "version")
	cmd.SysProcAttr = HideWindowAttr()
	cmd.WaitDelay = toolWaitDelay
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		return "", err
	}
	if job, jerr := NewKillOnCloseJob(); jerr == nil {
		_ = job.Assign(cmd.Process)
		defer job.Close()
	}
	if err := cmd.Wait(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

func runTool(ctx context.Context, name string, args, env []string, limit time.Duration) ToolResult {
	if !AllowedTool(name) {
		return ToolResult{Exit: -1, SpawnErr: fmt.Errorf("winsys: tool %q not in allow-list", name)}
	}
	sysDir, err := windows.GetSystemDirectory()
	if err != nil {
		return ToolResult{Exit: -1, SpawnErr: fmt.Errorf("winsys: system folder: %w", err)}
	}
	exe, ok := systemToolPath(sysDir, name)
	if !ok {
		return ToolResult{Exit: -1, SpawnErr: fmt.Errorf("winsys: no path for tool %q", name)}
	}
	if labTool != nil {
		alt, use, lerr := labTool(name)
		if lerr != nil {
			return ToolResult{Exit: -1, SpawnErr: lerr}
		}
		if use {
			exe = alt
		}
	}
	if limit <= 0 {
		limit = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	cmd := exec.CommandContext(runCtx, exe, args...)
	cmd.SysProcAttr = HideWindowAttr()
	cmd.WaitDelay = toolWaitDelay
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return ToolResult{Exit: -1, SpawnErr: err}
	}
	// Children of the tool die with it: the job is closed when this call returns. A child started in the
	// moment before Assign is not covered; the tools used here start none.
	if job, jerr := NewKillOnCloseJob(); jerr == nil {
		_ = job.Assign(cmd.Process)
		defer job.Close()
	}
	err = cmd.Wait()
	res := ToolResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		TimedOut: errors.Is(runCtx.Err(), context.DeadlineExceeded),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.Exit = exitErr.ExitCode()
		} else {
			res.Exit = -1
			res.SpawnErr = err
		}
	}
	return res
}
