package status_test

import (
	"testing"

	"aam/internal/core/status"
)

// Audit-related incident closing (03 s7.3 run-based rows R1 and R8, 03 s4.1, 03 s18.11).
// Expected values are written from the spec text, not from closes.go.

// TestSTA029_AuditClosesOnPendingBackup covers the three outcomes listed for STA-029:
// a weekly_audit PENDING_BACKUP closes an open audit incident, an AUDIT_INCOMPLETE audit
// and a backup SUCCESS do not. The audit class is target-wide, so FY is ignored (R8).
func TestSTA029_AuditClosesOnPendingBackup(t *testing.T) {
	inc := status.Incident{Class: "audit", Target: "nas", Job: "weekly_audit"}
	cases := []struct {
		name  string
		out   status.Outcome
		close bool
		note  string
	}{
		{
			name:  "STA-029 weekly_audit PENDING_BACKUP closes audit incident (FY ignored)",
			out:   status.Outcome{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: status.PendingBackup},
			close: true,
			note:  "audit_ok",
		},
		{
			name:  "STA-029 weekly_audit AUDIT_INCOMPLETE does not close audit incident",
			out:   status.Outcome{Job: "weekly_audit", Target: "nas", Status: status.AuditIncomplete},
			close: false,
		},
		{
			name:  "STA-029 backup SUCCESS does not close audit incident",
			out:   status.Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: status.Success},
			close: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, note := status.ClosesIncident(inc, c.out)
			if got != c.close || note != c.note {
				t.Fatalf("ClosesIncident(audit) = (%v, %q), want (%v, %q)", got, note, c.close, c.note)
			}
		})
	}
}

// TestSTA031_RunFailedWeeklyAuditClosesOnGoodBackup: a run_failed incident raised by a
// weekly_audit row (R1: job is not one of the report/maintenance jobs) is closed by a good
// backup run of the same target and the same FY. Negative cases keep the rule narrow.
func TestSTA031_RunFailedWeeklyAuditClosesOnGoodBackup(t *testing.T) {
	inc := status.Incident{Class: "run_failed", Job: "weekly_audit", Target: "nas", FY: "FY26-27"}
	cases := []struct {
		name  string
		out   status.Outcome
		close bool
		note  string
	}{
		{
			name:  "STA-031 backup SUCCESS same target and fy closes",
			out:   status.Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: status.Success},
			close: true,
			note:  "good_run",
		},
		{
			name:  "STA-031 backup FAILED same target and fy does not close",
			out:   status.Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: status.Failed},
			close: false,
		},
		{
			name:  "STA-031 backup SUCCESS other target does not close",
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success},
			close: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, note := status.ClosesIncident(inc, c.out)
			if got != c.close || note != c.note {
				t.Fatalf("ClosesIncident(run_failed/weekly_audit) = (%v, %q), want (%v, %q)", got, note, c.close, c.note)
			}
		})
	}
}

// TestSTA032_WeeklyAuditVerifiedDoesNotCloseRunFailed: a weekly_audit VERIFIED row never
// closes a run_failed incident, whatever the incident's job (R1 requires out.Job == backup).
func TestSTA032_WeeklyAuditVerifiedDoesNotCloseRunFailed(t *testing.T) {
	out := status.Outcome{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: status.Verified}
	for _, incJob := range []string{"", "backup", "weekly_audit"} {
		inc := status.Incident{Class: "run_failed", Job: incJob, Target: "nas", FY: "FY26-27"}
		t.Run("STA-032 run_failed job="+incJob, func(t *testing.T) {
			got, note := status.ClosesIncident(inc, out)
			if got || note != "" {
				t.Fatalf("ClosesIncident(run_failed job=%q, weekly_audit VERIFIED) = (%v, %q), want (false, \"\")", incJob, got, note)
			}
		})
	}
}
