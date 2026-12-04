package setup_test

import (
	"errors"
	"strings"
	"testing"

	"aam/internal/setup"
)

// P245: install sets LongPathsEnabled = 1 when it is not 1 and says so; an already-set value is not written
// again; a failed write is a warning in the report and never stops the install (P197). The registry is the
// fakeWin's; no unit test touches the real one.
func TestP245_InstallEnablesLongPaths(t *testing.T) {
	for _, tc := range []struct {
		name       string
		on         bool
		writeErr   error
		wantState  string
		wantDetail string
		wantWrites int
		wantWarned bool
	}{
		{"off is enabled", false, nil, "done", setup.LongPathsNoteSet, 1, false},
		{"already on is left alone", true, nil, "unchanged", setup.LongPathsNoteAlready, 0, false},
		{"write refused is a warning", false, errors.New("Access is denied."), "warning", setup.LongPathsNoteFailed, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstallFixture(t)
			f.fw.longPaths, f.fw.longPathsErr = tc.on, tc.writeErr
			res := f.install(t, f.minimalAnswers(), okProbes)
			if res.Exit != 0 {
				t.Fatalf("exit = %d, want 0; report:\n%s", res.Exit, res.Report)
			}
			if res.Warned != tc.wantWarned {
				t.Errorf("Warned = %v, want %v", res.Warned, tc.wantWarned)
			}
			if f.fw.lpWrites != tc.wantWrites {
				t.Errorf("registry writes = %d, want %d", f.fw.lpWrites, tc.wantWrites)
			}
			var got *setup.StepResult
			for i := range res.Steps {
				if res.Steps[i].Name == "long_paths" {
					got = &res.Steps[i]
				}
			}
			if got == nil {
				t.Fatalf("no long_paths step; report:\n%s", res.Report)
			}
			if got.State != tc.wantState || !strings.HasPrefix(got.Detail, tc.wantDetail) {
				t.Errorf("long_paths = %s (%s), want %s (%s...)", got.State, got.Detail, tc.wantState, tc.wantDetail)
			}
			if !strings.Contains(res.Report, "long_paths: "+tc.wantState) {
				t.Errorf("report has no long_paths line:\n%s", res.Report)
			}
			if tc.wantState == "warning" && !strings.Contains(res.Report, "start_service: done") {
				t.Errorf("install did not go on after the failed write:\n%s", res.Report)
			}
		})
	}
}
