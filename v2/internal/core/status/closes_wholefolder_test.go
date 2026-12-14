package status

import "testing"

// #114: in whole-folder mode a row has no year and covers the whole source folder, so an incident that was opened
// with a year in year-folder mode (before the owner switched) closes like one with no year. In year mode nothing
// changes: the year must match.
func TestClosesIncidentWholeFolderIgnoresIncidentYear(t *testing.T) {
	good := Outcome{Job: "backup", Target: "nas", Status: Success}
	g1 := []Verdict{{Guard: "G1", Verdict: "PASS"}}
	whole := func(o Outcome) Outcome { o.WholeFolder = true; return o }
	for _, tc := range []struct {
		name  string
		inc   Incident
		out   Outcome
		close bool
		note  string
	}{
		{"run_failed year incident, good whole-folder row", Incident{Class: "run_failed", Job: "backup", Target: "nas", FY: "FY26-27"}, whole(good), true, "good_run"},
		{"run_failed year incident, good year-mode row of another year", Incident{Class: "run_failed", Job: "backup", Target: "nas", FY: "FY26-27"},
			Outcome{Job: "backup", Target: "nas", FY: "FY25-26", Status: Success}, false, ""},
		{"run_failed year incident, whole-folder row failed", Incident{Class: "run_failed", Job: "backup", Target: "nas", FY: "FY26-27"},
			whole(Outcome{Job: "backup", Target: "nas", Status: Failed}), false, ""},
		{"run_failed year incident, whole-folder row of the other target", Incident{Class: "run_failed", Job: "backup", Target: "cloud", FY: "FY26-27"}, whole(good), false, ""},
		{"crash loop year incident", Incident{Class: "crash_loop", Target: "nas", FY: "FY26-27"}, whole(good), true, "good_run"},
		{"G1 block year incident", Incident{Class: "blocked", Guard: "G1", Target: "nas", FY: "FY26-27"},
			whole(Outcome{Job: "backup", Target: "nas", Status: Success, Verdicts: g1}), true, "guard_passed"},
		{"G1 block year incident, year mode", Incident{Class: "blocked", Guard: "G1", Target: "nas", FY: "FY26-27"},
			Outcome{Job: "backup", Target: "nas", Status: Success, Verdicts: g1}, false, ""},
		{"audit year incident, clean whole-folder check", Incident{Class: "audit", Target: "nas", FY: "FY26-27"},
			whole(Outcome{Job: "backup", Target: "nas", Status: Success, FullCheckClean: true}), true, "check_ok"},
		{"audit year incident, whole-folder row without a check", Incident{Class: "audit", Target: "nas", FY: "FY26-27"}, whole(good), false, ""},
		{"year-folder incident, good whole-folder row", Incident{Class: "yearfolder", FY: "FY26-27"}, whole(good), true, "AAM Backup now backs up the whole folder, so this year-folder problem no longer applies."},
	} {
		closes, note := ClosesIncident(tc.inc, tc.out)
		if closes != tc.close || note != tc.note {
			t.Errorf("%s: ClosesIncident = (%v, %q), want (%v, %q)", tc.name, closes, note, tc.close, tc.note)
		}
	}
}

func TestSameYear(t *testing.T) {
	for _, tc := range []struct {
		incFY, rowFY string
		whole, want  bool
	}{
		{"FY26-27", "FY26-27", false, true},
		{"FY26-27", "FY25-26", false, false},
		{"FY26-27", "", false, false},
		{"", "", false, true},
		{"FY26-27", "", true, true},
		{"", "", true, true},
	} {
		if got := SameYear(tc.incFY, tc.rowFY, tc.whole); got != tc.want {
			t.Errorf("SameYear(%q, %q, %v) = %v, want %v", tc.incFY, tc.rowFY, tc.whole, got, tc.want)
		}
	}
}
