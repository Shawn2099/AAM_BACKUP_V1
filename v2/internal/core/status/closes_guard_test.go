package status

import "testing"

// Only the incident's own guard passing closes it.
func TestClosesIncidentNeedsItsOwnGuard(t *testing.T) {
	inc := Incident{Class: "blocked", Guard: "TARGET", Target: "cloud"}
	for _, v := range []Verdict{{Guard: "G1", Verdict: "PASS"}, {Guard: "G1", Verdict: "ADOPTED"}, {Guard: "TARGET", Verdict: "BLOCK"}} {
		if closes, _ := ClosesIncident(inc, Outcome{Job: "backup", Target: "cloud", Verdicts: []Verdict{v}}); closes {
			t.Errorf("closed by %+v", v)
		}
	}
}
