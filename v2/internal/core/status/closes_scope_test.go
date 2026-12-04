package status

import "testing"

// A good result of something else must never close an incident.
func TestClosesIncidentScope(t *testing.T) {
	pass := []Verdict{{Guard: "TARGET", Verdict: "PASS"}}
	for _, tc := range []struct {
		name string
		inc  Incident
		out  Outcome
	}{
		{"maintenance failure, other job succeeded", Incident{Class: "run_failed", Job: "maintenance"}, Outcome{Job: "weekly_report", Status: Success}},
		{"maintenance failure, maintenance failed again", Incident{Class: "run_failed", Job: "maintenance"}, Outcome{Job: "maintenance", Status: Failed}},
		{"cloud target block, nas passed", Incident{Class: "blocked", Guard: "TARGET", Target: "cloud"}, Outcome{Job: "backup", Target: "nas", Verdicts: pass}},
		{"cloud target block, no guard pass", Incident{Class: "blocked", Guard: "TARGET", Target: "cloud"}, Outcome{Job: "backup", Target: "cloud", Status: Failed}},
		{"layout block (DST-15), next night blocked by the layout again", Incident{Class: "blocked", Guard: "TARGET", Target: "cloud"},
			Outcome{Job: "backup", Target: "cloud", Status: Blocked, Verdicts: []Verdict{{Guard: "TARGET", Verdict: "PASS"}, {Guard: "LAYOUT", Verdict: "BLOCK"}}}},
		{"crash loop, same target failed", Incident{Class: "crash_loop", Target: "cloud", FY: "FY26-27"}, Outcome{Job: "backup", Target: "cloud", FY: "FY26-27", Status: Failed}},
		{"crash loop, other target good", Incident{Class: "crash_loop", Target: "cloud", FY: "FY26-27"}, Outcome{Job: "backup", Target: "nas", FY: "FY26-27", Status: Success}},
		{"crash loop, other FY good", Incident{Class: "crash_loop", Target: "cloud", FY: "FY26-27"}, Outcome{Job: "backup", Target: "cloud", FY: "FY25-26", Status: Success}},
	} {
		if closes, note := ClosesIncident(tc.inc, tc.out); closes {
			t.Errorf("%s: closed (%s)", tc.name, note)
		}
	}
}
