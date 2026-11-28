package status_test

import (
	"testing"

	"aam/internal/core/status"
)

func TestSTA015_034_ClosesIncident(t *testing.T) {
	cases := []struct {
		name  string
		inc   status.Incident
		out   status.Outcome
		close bool
		note  string
	}{
		{
			name:  "STA-015 run_failed backup good same target+fy",
			inc:   status.Incident{Class: "run_failed", Job: "backup", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success},
			close: true, note: "good_run",
		},
		{
			name:  "STA-016 run_failed backup copy_only also good",
			inc:   status.Incident{Class: "run_failed", Job: "backup", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.CopyOnly},
			close: true, note: "good_run",
		},
		{
			name:  "STA-017 run_failed backup different fy does not close",
			inc:   status.Incident{Class: "run_failed", Job: "backup", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY25-26", Status: status.Success},
			close: false,
		},
		{
			name:  "STA-018 run_failed backup empty fy closes on same target",
			inc:   status.Incident{Class: "run_failed", Job: "backup", Target: "cloud", FY: ""},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.LockedFiles},
			close: true, note: "good_run",
		},
		{
			name:  "STA-019 run_failed non-backup job requires same job Success",
			inc:   status.Incident{Class: "run_failed", Job: "maintenance"},
			out:   status.Outcome{Job: "maintenance", Status: status.Success},
			close: true, note: "good_run",
		},
		{
			name:  "STA-020 blocked TARGET closes on TARGET PASS or ADOPTED",
			inc:   status.Incident{Class: "blocked", Guard: "TARGET", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY25-26", Status: status.Failed, Verdicts: []status.Verdict{{Guard: "TARGET", Verdict: "ADOPTED"}}},
			close: true, note: "guard_passed",
		},
		{
			name:  "STA-021 blocked G1 requires same target+fy and G1 PASS",
			inc:   status.Incident{Class: "blocked", Guard: "G1", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success, Verdicts: []status.Verdict{{Guard: "G1", Verdict: "PASS"}}},
			close: true, note: "guard_passed",
		},
		{
			name:  "STA-022 blocked G1 wrong fy does not close",
			inc:   status.Incident{Class: "blocked", Guard: "G1", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY25-26", Status: status.Success, Verdicts: []status.Verdict{{Guard: "G1", Verdict: "PASS"}}},
			close: false,
		},
		{
			name:  "STA-023 blocked BACKSTOP closes on BACKSTOP PASS",
			inc:   status.Incident{Class: "blocked", Guard: "BACKSTOP", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success, Verdicts: []status.Verdict{{Guard: "BACKSTOP", Verdict: "PASS"}}},
			close: true, note: "guard_passed",
		},
		{
			name:  "STA-024 copy_only closes on SYNC good",
			inc:   status.Incident{Class: "copy_only", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success, Mode: "SYNC"},
			close: true, note: "sync_good",
		},
		{
			name:  "STA-025 copy_only COPY_ONLY good does not close",
			inc:   status.Incident{Class: "copy_only", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.CopyOnly, Mode: "COPY_ONLY"},
			close: false,
		},
		{
			name:  "STA-026 crash_loop closes on good same target+fy",
			inc:   status.Incident{Class: "crash_loop", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success},
			close: true, note: "good_run",
		},
		{
			name:  "STA-027 stale closes on good same target",
			inc:   status.Incident{Class: "stale", Target: "cloud"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Success},
			close: true, note: "good_run",
		},
		{
			name:  "STA-028 audit closes on weekly_audit Verified/PendingBackup",
			inc:   status.Incident{Class: "audit", Target: "cloud"},
			out:   status.Outcome{Job: "weekly_audit", Target: "cloud", Status: status.PendingBackup},
			close: true, note: "audit_ok",
		},
		{
			name:  "STA-030 unknown class does not close",
			inc:   status.Incident{Class: "clock", Target: "cloud"},
			out:   status.Outcome{Job: "backup", Target: "cloud", Status: status.Success},
			close: false,
		},
		{
			name:  "STA-033 different target never closes",
			inc:   status.Incident{Class: "stale", Target: "nas"},
			out:   status.Outcome{Job: "backup", Target: "cloud", Status: status.Success},
			close: false,
		},
		{
			name:  "STA-034 failed outcome does not close run_failed",
			inc:   status.Incident{Class: "run_failed", Job: "backup", Target: "cloud", FY: "FY26-27"},
			out:   status.Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: status.Failed},
			close: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotClose, gotNote := status.ClosesIncident(tc.inc, tc.out)
			if gotClose != tc.close || gotNote != tc.note {
				t.Fatalf("got (%v, %q), want (%v, %q)", gotClose, gotNote, tc.close, tc.note)
			}
		})
	}
}
