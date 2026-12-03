package watchdog

import (
	"strings"
	"testing"
	"time"

	"aam/internal/core/status"
)

// P201: the morning check looks at every open year of a destination. A destination is fine only if every open
// year progressed: a good row, a PARTIAL time_limit row or a MISSED budget row. One AAM-SYS-03 mail per morning
// names the years that did not.
func TestP201_EvaluateDestPerYear(t *testing.T) {
	now := ist(2026, 12, 3, 7, 5)
	daily := "daily 23:00"
	due := ist(2026, 12, 2, 23, 0)
	started := due.Add(5 * time.Minute)
	row := func(fy, st, reason string) RunRow {
		return RunRow{FY: fy, Status: st, Reason: reason, StartedAt: started, ScheduledFor: due}
	}
	// A MISSED budget row never started: only its scheduled time is set.
	missedBudget := func(fy string) RunRow {
		return RunRow{FY: fy, Status: string(status.Missed), Reason: "budget", ScheduledFor: due}
	}
	partial := string(status.Partial)

	cases := []struct {
		name      string
		rows      []RunRow
		alive     bool
		missed    bool
		wantYears string // comma-joined
	}{
		{name: "two years, both good", rows: []RunRow{row("FY26-27", good(), ""), row("FY25-26", good(), "")}},
		{name: "two years, one good and one missed budget: fine", rows: []RunRow{row("FY26-27", good(), ""), missedBudget("FY25-26")}},
		{name: "two years, one good and one partial time_limit: fine", rows: []RunRow{row("FY26-27", good(), ""), row("FY25-26", partial, "time_limit")}},
		{name: "two years, one good and one partial errors: missed, names that year", rows: []RunRow{row("FY26-27", good(), ""), row("FY25-26", partial, "errors")},
			missed: true, wantYears: "FY25-26"},
		{name: "two years, one good and one failed: missed, names that year", rows: []RunRow{row("FY26-27", good(), ""), row("FY25-26", string(status.Failed), "")},
			missed: true, wantYears: "FY25-26"},
		{name: "two years, both failed: names both", rows: []RunRow{row("FY26-27", string(status.Failed), ""), row("FY25-26", string(status.Failed), "")},
			missed: true, wantYears: "FY25-26,FY26-27"},
		{name: "single year, time-limit night: no mail", rows: []RunRow{row("FY26-27", partial, "time_limit")}},
		{name: "single year, MISSED budget night: no mail", rows: []RunRow{missedBudget("FY26-27")}},
		{name: "single year, partial errors: missed", rows: []RunRow{row("FY26-27", partial, "errors")}, missed: true, wantYears: "FY26-27"},
		{name: "a retry that is good after a partial errors pass: year progressed", rows: []RunRow{row("FY26-27", partial, "errors"), row("FY26-27", good(), "")}},
		{name: "second year still running, service alive: fine", rows: []RunRow{row("FY26-27", good(), ""), {FY: "FY25-26", Status: string(status.Running), StartedAt: started}}, alive: true},
		{name: "second year RUNNING but service frozen: missed", rows: []RunRow{row("FY26-27", good(), ""), {FY: "FY25-26", Status: string(status.Running), StartedAt: started}},
			missed: true, wantYears: "FY25-26"},
		{name: "second year queued behind another job, service alive: fine", rows: []RunRow{row("FY26-27", good(), ""), {FY: "FY25-26", Status: string(status.Queued), ScheduledFor: due}}, alive: true},
		{name: "a retired year is not open", rows: []RunRow{row("FY26-27", good(), ""), row("FY25-26", string(status.Failed), ""), {FY: "FY25-26", Status: string(status.Retired), ScheduledFor: due}}},
		{name: "a good row before the due time does not count", rows: []RunRow{{FY: "FY26-27", Status: good(), StartedAt: due.Add(-time.Hour)}, row("FY25-26", good(), "")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := EvaluateDest(DestInput{Name: "nas", Schedule: daily, Rows: c.rows}, now, time.Time{}, c.alive)
			if r.Missed != c.missed || strings.Join(r.MissedYears, ",") != c.wantYears {
				t.Fatalf("result = %+v, want missed=%v years=%q", r, c.missed, c.wantYears)
			}
		})
	}
}

// Manual and off destinations are never evaluated (the caller leaves them out, P165); the mail names the years.
func TestP201_MissedVarsNamesYears(t *testing.T) {
	due := ist(2026, 12, 2, 23, 0)
	v := MissedVars([]DestResult{{Name: "nas", Due: due, Missed: true, MissedYears: []string{"FY25-26"}}})
	if v["target"] != "nas" || !strings.Contains(v["last_good"], "FY25-26") {
		t.Fatalf("vars = %v", v)
	}
	v = MissedVars([]DestResult{
		{Name: "cloud", Due: due, Missed: true, MissedYears: []string{"FY25-26", "FY26-27"}},
		{Name: "nas", Due: due, Missed: true},
	})
	if v["target"] != "cloud,nas" || !strings.Contains(v["last_good"], "FY25-26, FY26-27") {
		t.Fatalf("combined vars = %v", v)
	}
}

// The alert closes only when every year seen since the recorded due time has a good row.
func TestP201_StillMissedPerYear(t *testing.T) {
	due := ist(2026, 12, 2, 23, 0)
	next := due.Add(24 * time.Hour)
	rec := map[string]time.Time{"nas": due}
	cfg := map[string]bool{"nas": true}
	g := func(fy string) RunRow { return RunRow{FY: fy, Status: good(), StartedAt: next, ScheduledFor: next} }
	budget := RunRow{FY: "FY25-26", Status: string(status.Missed), Reason: "budget", ScheduledFor: next}

	if left := StillMissed(rec, map[string][]RunRow{"nas": {g("FY26-27"), g("FY25-26")}}, cfg); len(left) != 0 {
		t.Fatalf("both years good: still missed = %v", left)
	}
	if left := StillMissed(rec, map[string][]RunRow{"nas": {g("FY26-27"), budget}}, cfg); len(left) != 1 {
		t.Fatalf("one year only hit its budget: still missed = %v, want the alert held open", left)
	}
	if left := StillMissed(rec, map[string][]RunRow{"nas": {budget}}, cfg); len(left) != 1 {
		t.Fatalf("no good row at all: still missed = %v", left)
	}
}
