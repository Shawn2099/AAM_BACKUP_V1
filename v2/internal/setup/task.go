package setup

import (
	"time"

	"aam/internal/winsys"
)

const (
	WatchdogEvery     = 10 * time.Minute
	WatchdogBootDelay = 5 * time.Minute
	WatchdogTimeLimit = 5 * time.Minute
)

// EnsureWatchdogTask registers or updates the \AAM\Watchdog scheduled task.
func EnsureWatchdogTask(w WinOps, exePath, tempDir string, now time.Time) error {
	return w.RegisterTask(winsys.TaskSpec{
		Name:          winsys.TaskName,
		Exe:           exePath,
		Args:          []string{"watchdog"},
		Every:         WatchdogEvery,
		BootDelay:     WatchdogBootDelay,
		TimeLimit:     WatchdogTimeLimit,
		StartBoundary: now,
		TempDir:       tempDir,
	})
}

// RemoveWatchdogTask deletes the \AAM\Watchdog scheduled task.
func RemoveWatchdogTask(w WinOps) error {
	return w.DeleteTask(winsys.TaskName)
}
