//go:build sim

package timeline

import (
	"strings"
	"testing"
)

// F4: statuses are the product's run rows; F5: a night with no run is never OK unless the row says none.
func TestCompareStatusRunRows(t *testing.T) {
	success := []string{"FY26-27 SUCCESS - -", "FY27-28 SUCCESS - nothing_to_do"}
	skipped := []string{"FY26-27 SKIPPED_FILES - -"}
	nas01 := []string{"FY26-27 FAILED AAM-NAS-01 port_closed"}
	missed := []string{"FY26-27 MISSED AAM-RUN-03 budget"}
	offNight := []string{"FY26-27 MISSED - server_was_off"}
	queued := []string{"- QUEUED - -"}
	cases := []struct {
		exp  string
		st   []string
		want string
	}{
		{"", success, "match"},
		{"ok", skipped, "diff"}, // SKIPPED_FILES is not SUCCESS: the old trace word "ok" hid this
		{"SKIPPED_FILES", skipped, "match"},
		{"SKIPPED_FILES", success, "diff"},
		{"ok", missed, "diff"},
		{"ok", queued, "diff"}, // a row still waiting at the morning is no success
		{"MISSED", missed, "match"},
		{"MISSED budget", missed, "match"},
		{"budget", missed, "match"},
		{"MISSED budget", offNight, "diff"},
		{"AAM-NAS-01", nas01, "match"},
		{"AAM-NAS-01", success, "diff"},
		{"FAILED", missed, "diff"},
		{"fail", nas01, "match"},
		{"fail", missed, "diff"}, // a missed night did not run, so it did not fail
		{"none", nil, "match"},
		{"none", offNight, "match"}, // the product's record of a night it could not run is no run
		{"none", success, "diff"},
		// F5: "any" judges no outcome, but a night on which no row ran is a difference.
		{"any", nil, "diff"},
		{"?", nil, "diff"},
		{"any", offNight, "diff"}, // MISSED only: no run
		{"any", missed, "diff"},
		{"any", nas01, "not judged"},
		{"", nil, "diff"},
	}
	for _, c := range cases {
		if got := CompareStatus(c.exp, c.st); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q %v: %q, want %s", c.exp, c.st, got, c.want)
		}
	}
}

// F1/F2/F3/F7: one INVALID path; the product verdict is kept in the text, never reported as OK.
func TestDayVerdict(t *testing.T) {
	if v := DayVerdict(true, nil); v != "DAY OK" {
		t.Fatal(v)
	}
	if v := DayVerdict(false, nil); v != "DAY DIFF" {
		t.Fatal(v)
	}
	v := DayVerdict(true, []string{"event failed: day 13 events[4] server internet_down: ledger", "harness timing: row 3 late", "event did not fire: x"})
	if !strings.HasPrefix(v, "DAY INVALID (event failed: 1, harness timing: 1, event did not fire: 1; product verdict would be DAY OK)") {
		t.Fatal(v)
	}
}

// F8: the lane summary counts each verdict and the days with something not judged.
func TestSummary(t *testing.T) {
	r := &Report{Rows: []DayRow{
		{Day: 1, Verdict: "DAY OK", MailVerdict: "match", Targets: []Target{{Name: "nas", Judge: "pass"}}, StatusVerdict: map[string]string{"nas": "match"}},
		{Day: 2, Verdict: "DAY DIFF", MailVerdict: "not judged (scenario: ?)", Targets: []Target{{Name: "nas", Judge: "fail: x"}}, StatusVerdict: map[string]string{"nas": "not judged"}},
		{Day: 3, Verdict: "DAY INVALID (event failed: 1; product verdict would be DAY OK)", MailVerdict: "match", Targets: []Target{{Name: "nas", Judge: "invalid: judge floor"}}},
		{Day: 4, Verdict: "DAY OK", MailVerdict: "match", Targets: []Target{{Name: "nas", Judge: "not judged: x"}}},
	}}
	s := r.Summary()
	if s != "days 4: OK 2, DIFF 1, INVALID 1; days with something not judged 2 (mail 1, nas files 1, nas status 1)" {
		t.Fatal(s)
	}
	if !strings.Contains(r.Markdown(), "**Lane summary:** "+s) || !strings.Contains(DayTable(r), "**Lane summary:** "+s) {
		t.Fatal("summary missing from the report or the day table")
	}
}
