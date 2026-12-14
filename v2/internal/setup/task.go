package setup

import (
	"time"

	"aam/internal/lab"
	"aam/internal/winsys"
)

const (
	WatchdogEvery     = 10 * time.Minute
	WatchdogBootDelay = 5 * time.Minute
	WatchdogTimeLimit = 5 * time.Minute
)

// EnsureWatchdogTask registers or updates the \AAM\Watchdog scheduled task.
// In a lab the task has its lab name and passes the lab file first ("--lab-file <path> watchdog"): a
// scheduled task has no environment of its own.
func EnsureWatchdogTask(w WinOps, exePath, tempDir string, now time.Time) error {
	args := []string{"watchdog"}
	if s := lab.Active(); s != nil {
		args = append(append([]string(nil), s.TaskArgs...), args...)
	}
	return w.RegisterTask(winsys.TaskSpec{
		Name:          winsys.TaskName,
		Exe:           exePath,
		Args:          args,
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
