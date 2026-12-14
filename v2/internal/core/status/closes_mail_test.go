package status

import "testing"

// #56: a report that could not be mailed (class "mail", job weekly_report or monthly_report) closes only when a
// later report of the same kind is sent.
func TestClosesIncidentReportMail(t *testing.T) {
	for _, tc := range []struct {
		name string
		inc  Incident
		out  Outcome
		want bool
	}{
		{"weekly, weekly sent", Incident{Class: "mail", Job: "weekly_report"}, Outcome{Job: "weekly_report", Status: Success}, true},
		{"monthly, monthly sent", Incident{Class: "mail", Job: "monthly_report"}, Outcome{Job: "monthly_report", Status: Success}, true},
		{"weekly, monthly sent", Incident{Class: "mail", Job: "weekly_report"}, Outcome{Job: "monthly_report", Status: Success}, false},
		{"weekly, weekly failed again", Incident{Class: "mail", Job: "weekly_report"}, Outcome{Job: "weekly_report", Status: Failed}, false},
		{"weekly, good backup", Incident{Class: "mail", Job: "weekly_report"}, Outcome{Job: "backup", Target: "cloud", Status: Success}, false},
		{"mail fault without a report job", Incident{Class: "mail"}, Outcome{Job: "weekly_report", Status: Success}, false},
	} {
		got, note := ClosesIncident(tc.inc, tc.out)
		if got != tc.want || (got && note != "report_sent") {
			t.Errorf("%s: closes=%v note=%q, want %v", tc.name, got, note, tc.want)
		}
	}
}
