package status_test

import (
	"testing"

	"aam/internal/core/status"
)

// TestAuditClosesOnCleanFullCheck: the weekly full check now runs inside the backup on check nights and writes
// detail.full_check on the backup row (P118, P120). An open audit incident closes on a backup row whose check
// ran to the end clean, for the same destination and year; it stays open on an incomplete check, on differences
// left, on a check that did not run, and on a clean check of another year or destination.
func TestAuditClosesOnCleanFullCheck(t *testing.T) {
	inc := status.Incident{Class: "audit", Target: "nas", FY: "FY26-27", Job: "weekly_audit"}
	backup := func(target, fy string, clean bool) status.Outcome {
		return status.Outcome{Job: "backup", Target: target, FY: fy, Status: status.Success, FullCheckClean: clean}
	}
	cases := []struct {
		name  string
		out   status.Outcome
		close bool
		note  string
	}{
		{"clean check (verified, repaired or nothing to compare) closes", backup("nas", "FY26-27", true), true, "check_ok"},
		{"clean check on a SKIPPED_FILES row closes",
			status.Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: status.SkippedFiles, FullCheckClean: true}, true, "check_ok"},
		{"incomplete, differences, could not check or not run: does not close", backup("nas", "FY26-27", false), false, ""},
		{"clean check of another year does not close", backup("nas", "FY25-26", true), false, ""},
		{"clean check of another destination does not close", backup("cloud", "FY26-27", true), false, ""},
		{"a weekly_audit row with the flag set still needs VERIFIED or PENDING_BACKUP",
			status.Outcome{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: status.AuditIncomplete, FullCheckClean: true}, false, ""},
		{"weekly_audit VERIFIED still closes", status.Outcome{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: status.Verified}, true, "audit_ok"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, note := status.ClosesIncident(inc, c.out)
			if got != c.close || note != c.note {
				t.Fatalf("ClosesIncident(audit, %+v) = (%v, %q), want (%v, %q)", c.out, got, note, c.close, c.note)
			}
		})
	}

	// A clean check closes nothing but audit incidents: a run_failed CHK01 of the same year follows its own rule.
	runFailed := status.Incident{Class: "run_failed", Target: "nas", FY: "FY26-27", Job: "backup"}
	if got, _ := status.ClosesIncident(runFailed, backup("nas", "FY26-27", true)); !got {
		t.Fatalf("run_failed closes on a good backup row, with or without a check")
	}
}
