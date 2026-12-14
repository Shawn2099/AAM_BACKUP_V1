package notify

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
)

var rfc3339Re = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}`)

// Every alert mail kind renders the new layout, shows no raw timestamp, and has a text part with the same facts.
func TestAlertMailDesignKinds(t *testing.T) {
	cfg := &config.Config{FirmName: "Sample Firm"}
	cfg.Dashboard.PublicURL = "https://mainserver:8443"
	cfg.Jobs.WeeklyReport = true
	runID := int64(42)
	vars := map[string]string{"target": "nas", "fy": "FY26-27", "last_good": "30 Nov 2026 22:10"}
	cases := []struct {
		name, kind string
		critical   bool
		want       []string // in both the HTML and the text
	}{
		{"action", "ACTION", false, []string{"Needs Action", "Action needed.", "What To Do", "Open The Dashboard", "Last Good Backup", "Open Since", "1 Dec 2026, 21:45"}},
		{"critical", "ACTION", true, []string{"Critical", "Action needed now.", "What To Do"}},
		{"warning", "WARNING", false, []string{"Warning", "Please look at this."}},
		{"info", "INFO", false, []string{"Info", "Information only."}},
		{"resolved", "RESOLVED", false, []string{"Fixed", "This problem is fixed. You do not need to do anything.", "Open For", "3 days 1 hour", "Fixed By"}},
	}
	for _, c := range cases {
		m := composeAlertMail(cfg, URLEnv{}, "alerts", c.kind, c.critical, faults.CodeNAS02, vars, "nas", "FY26-27", &runID, "Reminder: this problem is still open.", "2026-12-01T21:45:00+05:30", "", nil, alertExtra{OpenFor: "3 days 1 hour"})
		for _, part := range []struct{ name, body string }{{"HTML", m.HTML}, {"Text", m.Text}} {
			if rfc3339Re.MatchString(part.body) {
				t.Errorf("%s %s has a raw RFC3339 time", c.name, part.name)
			}
			if strings.Contains(part.body, "ZgotmplZ") {
				t.Errorf("%s %s: template filtered a value", c.name, part.name)
			}
			for _, w := range c.want {
				if c.name != "action" && (w == "Last Good Backup" || w == "Open Since" || w == "1 Dec 2026, 21:45") {
					continue
				}
				if !strings.Contains(part.body, w) {
					t.Errorf("%s %s lacks %q", c.name, part.name, w)
				}
			}
			if !strings.Contains(part.body, "Fault Code") || !strings.Contains(part.body, "What Happened") {
				t.Errorf("%s %s lacks the fault code or the details", c.name, part.name)
			}
		}
		if !strings.Contains(m.HTML, "max-width:100%") || strings.Contains(m.HTML, "<script") {
			t.Errorf("%s HTML is not mail safe", c.name)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	for _, c := range []struct {
		s    string
		want string
	}{{"30s", "less than 1 minute"}, {"20m", "20 minutes"}, {"3h", "3 hours"}, {"49h", "2 days 1 hour"}, {"200h", "8 days"}} {
		d, _ := time.ParseDuration(c.s)
		if got := humanDuration(d); got != c.want {
			t.Errorf("%s: %q want %q", c.s, got, c.want)
		}
	}
}

// The watchdog's overdue mail (SYS-03) fills last_good with a phrase about the scheduled time. It is not a last
// good backup, so no "Last Good Backup" tile may show it; real dates still make a tile.
func TestLastGoodTileOnlyForDates(t *testing.T) {
	for _, c := range []struct {
		in, want string
		ok       bool
	}{
		{"14 Dec 2026 21:00", "14 Dec 2026, 21:00", true},
		{"30 Apr 2027", "30 Apr 2027", true},
		{"its scheduled time (14 Dec 2026 21:00 IST)", "", false},
		{"their scheduled times (NAS: 14 Dec 2026 21:46 IST; cloud: 14 Dec 2026 21:45 IST)", "", false},
		{"its scheduled time (its schedule could not be read)", "", false},
		{"", "", false},
	} {
		got, ok := lastGoodTile(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("lastGoodTile(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
