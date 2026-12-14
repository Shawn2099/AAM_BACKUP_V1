package status_test

import (
	"testing"

	"aam/internal/core/faults"
	"aam/internal/core/status"
)

// TestChk01ClosesOnlyOnCleanFullCheck: AAM-CHK-01 closes only when a later backup pass of the same target and
// year carries a full check that ran to the end clean. A good backup without a clean check, an incomplete check
// and a check of another target or year leave it open. Other run_failed incidents keep the good-run rule.
func TestChk01ClosesOnlyOnCleanFullCheck(t *testing.T) {
	if status.FaultCheckDifferences != faults.CodeCHK01 {
		t.Fatalf("status.FaultCheckDifferences = %q, want %q", status.FaultCheckDifferences, faults.CodeCHK01)
	}
	chk := status.Incident{Class: "run_failed", Target: "nas", FY: "FY26-27", Job: "backup", Fault: faults.CodeCHK01}
	other := status.Incident{Class: "run_failed", Target: "nas", FY: "FY26-27", Job: "backup", Fault: faults.CodeNAS01}
	row := func(job, target, fy string, st status.Status, clean bool) status.Outcome {
		return status.Outcome{Job: job, Target: target, FY: fy, Status: st, FullCheckClean: clean}
	}
	cases := []struct {
		name  string
		inc   status.Incident
		out   status.Outcome
		close bool
		note  string
	}{
		{"clean check closes", chk, row("backup", "nas", "FY26-27", status.Success, true), true, "check_ok"},
		{"clean check on SKIPPED_FILES closes", chk, row("backup", "nas", "FY26-27", status.SkippedFiles, true), true, "check_ok"},
		{"good backup without a clean check does not close", chk, row("backup", "nas", "FY26-27", status.Success, false), false, ""},
		{"SKIPPED_FILES backup without a clean check does not close", chk, row("backup", "nas", "FY26-27", status.SkippedFiles, false), false, ""},
		{"partial run does not close", chk, row("backup", "nas", "FY26-27", status.Partial, false), false, ""},
		{"CHECK_FAILED again does not close", chk, row("backup", "nas", "FY26-27", status.CheckFailed, false), false, ""},
		{"clean check of another target does not close", chk, row("backup", "cloud", "FY26-27", status.Success, true), false, ""},
		{"clean check of another year does not close", chk, row("backup", "nas", "FY25-26", status.Success, true), false, ""},
		{"weekly_audit VERIFIED does not close", chk, row("weekly_audit", "nas", "FY26-27", status.Verified, false), false, ""},
		{"weekly_audit row with the flag set does not close", chk, row("weekly_audit", "nas", "FY26-27", status.Verified, true), false, ""},
		{"other run_failed still closes on a good backup", other, row("backup", "nas", "FY26-27", status.Success, false), true, "good_run"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, note := status.ClosesIncident(c.inc, c.out)
			if got != c.close || note != c.note {
				t.Fatalf("ClosesIncident(%+v, %+v) = (%v, %q), want (%v, %q)", c.inc, c.out, got, note, c.close, c.note)
			}
		})
	}
}
