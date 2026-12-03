package status

import "testing"

// AAM-FY-05 / AAM-FY-06 (P78, P192): one incident per year without a target, closed by a backup pass of the year
// on any destination that found its one folder.
func TestClosesYearFolder(t *testing.T) {
	inc := Incident{Class: "yearfolder", FY: "FY26-27", Job: "backup", Fault: "AAM-FY-05"}
	g1 := func(v string) []Verdict {
		return []Verdict{{Guard: "TARGET", Verdict: "PASS"}, {Guard: "G1", Verdict: v}}
	}
	for _, tc := range []struct {
		name string
		out  Outcome
		want bool
	}{
		{"good row of the year on the NAS", Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: Success}, true},
		{"good row on the cloud", Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: Success}, true},
		{"folder found but the copy failed", Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: Failed, Verdicts: g1("PASS")}, true},
		{"folder found empty, blocked", Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: Blocked, Verdicts: g1("BLOCK")}, true},
		{"still missing", Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: Failed, Verdicts: []Verdict{{Guard: "FY", Verdict: "FAIL"}}}, false},
		{"source root gone", Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: Failed, Verdicts: g1("FAIL")}, false},
		{"another year", Outcome{Job: "backup", Target: "nas", FY: "FY27-28", Status: Success}, false},
		{"not a backup", Outcome{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: Verified}, false},
	} {
		if got, _ := ClosesIncident(inc, tc.out); got != tc.want {
			t.Errorf("%s: closes = %v, want %v", tc.name, got, tc.want)
		}
	}
}
