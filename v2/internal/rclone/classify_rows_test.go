package rclone

import (
	"testing"

	"aam/internal/core/status"
)

func TestClassifySuccessAndPartialRows(t *testing.T) {
	st := func(errs int64) *Stats { return &Stats{Errors: errs} }
	for _, tc := range []struct {
		name   string
		in     ClassifyInput
		status status.Status
		reason string
		row    string
	}{
		{"nothing to do", ClassifyInput{R: Result{Stats: st(0)}}, status.Success, "no_changes", "7"},
		{"only a transfer", ClassifyInput{R: Result{Stats: &Stats{Transfers: 1}}}, status.Success, "", "7"},
		{"only a delete", ClassifyInput{R: Result{Stats: &Stats{Deletes: 1}}}, status.Success, "", "7"},
		{"only a rename", ClassifyInput{R: Result{Stats: &Stats{Renames: 1}}}, status.Success, "", "7"},
		{"only bytes", ClassifyInput{R: Result{Stats: &Stats{Bytes: 1}}}, status.Success, "", "7"},
		{"exit 0 without stats", ClassifyInput{R: Result{}}, status.Failed, "unproven", "8"},
		{"exit 0 with stat errors", ClassifyInput{R: Result{Stats: st(1)}}, status.Failed, "unproven", "8"},
		{"exit 0 with logged errors", ClassifyInput{R: Result{Stats: st(0), Summary: Summary{FinalErrorCount: 1, FinalNonLockedCount: 1}}}, status.Failed, "unproven", "8"},
		{"exit 1 with file errors", ClassifyInput{R: Result{Exit: 1, Stats: st(2)}}, status.Partial, "errors", "12"},
		{"exit 6 with file errors", ClassifyInput{R: Result{Exit: 6, Stats: st(2)}}, status.Partial, "errors", "12"},
		{"exit 4", ClassifyInput{R: Result{Exit: 4}}, status.Partial, "errors", "12"},
		{"exit 5", ClassifyInput{R: Result{Exit: 5}}, status.Partial, "errors", "12"},
		{"exit 1 without errors", ClassifyInput{R: Result{Exit: 1, Stats: st(0)}}, status.Failed, "fault", "13"},
		{"exit 1 without stats", ClassifyInput{R: Result{Exit: 1}}, status.Failed, "fault", "13"},
		{"exit 1 fatal", ClassifyInput{R: Result{Exit: 1, Stats: &Stats{Errors: 2, FatalError: true}}}, status.Failed, "fault", "13"},
		{"exit 2 with file errors", ClassifyInput{R: Result{Exit: 2, Stats: st(2)}}, status.Failed, "fault", "13"},
		{"exit 6 auth fault", ClassifyInput{R: Result{Exit: 6}, Transport: Fault{Code: "AAM-CLD-03"}}, status.Failed, "fault", "11a"},
		{"exit 2 auth fault", ClassifyInput{R: Result{Exit: 2}, Transport: Fault{Code: "AAM-CLD-03"}}, status.Failed, "fault", "13"},
	} {
		got := Classify(tc.in)
		if got.Status != string(tc.status) || got.Reason != tc.reason || got.Row != tc.row {
			t.Errorf("%s: %+v, want %s %q row %s", tc.name, got, tc.status, tc.reason, tc.row)
		}
	}
}
