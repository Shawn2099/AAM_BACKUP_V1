package setup

import (
	"aam/internal/lab"
)

// Long-path step details in the install report (P245).
const (
	LongPathsNoteAlready = "Windows long paths are already on"
	LongPathsNoteSet     = "Windows long paths are on (LongPathsEnabled = 1)"
	LongPathsNoteFailed  = "Setup could not turn on Windows long paths. Backups still work. An administrator can set HKLM\\SYSTEM\\CurrentControlSet\\Control\\FileSystem\\LongPathsEnabled to 1"
)

// EnsureLongPaths sets the Windows long-path setting to 1 when it is not already 1 (P245). It never stops an
// install or upgrade: a failed read or write is a warning step (P197). A lab build does not change this
// machine-wide setting (like RemoveStale, P211).
func EnsureLongPaths(w WinOps) (StepResult, bool) {
	const name = "long_paths"
	if lab.Active() != nil {
		return StepResult{Name: name, State: "skipped", Detail: "skipped (lab)"}, false
	}
	if on, err := w.LongPathsEnabled(); err == nil && on {
		return StepResult{Name: name, State: "unchanged", Detail: LongPathsNoteAlready}, false
	}
	if err := w.EnableLongPaths(); err != nil {
		return StepResult{Name: name, State: "warning", Detail: LongPathsNoteFailed + ": " + err.Error()}, true
	}
	return StepResult{Name: name, State: "done", Detail: LongPathsNoteSet}, false
}
