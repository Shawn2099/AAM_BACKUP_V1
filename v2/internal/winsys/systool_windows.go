//go:build windows

package winsys

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// RunSystemTool runs an allow-listed Windows built-in tool with HideWindowAttr and timeout.
func RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) ToolResult {
	if !AllowedTool(name) {
		return ToolResult{Exit: -1, SpawnErr: fmt.Errorf("winsys: tool %q not in allow-list", name)}
	}
	if limit <= 0 {
		limit = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	cmd := exec.CommandContext(runCtx, name, args...)
	cmd.SysProcAttr = HideWindowAttr()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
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
