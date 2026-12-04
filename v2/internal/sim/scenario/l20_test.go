//go:build sim

package scenario

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
)

// TestL20Calendar checks the two-year lane's file beyond Validate: every expected mail label and status code
// is a real fault code (a typo would give hundreds of false DAY DIFF rows), every event on the real NAS is one
// the harness plays there, no event is "not available", and stage 1 (days 1-14) carries the mix the owner
// asked for.
// L20Files are the generated two-year lanes (tools/harness/l20_calendar.py): L20 and its fresh rerun L20b.
var L20Files = []string{"L20_two_year_remote.toml", "L20b_two_year_remote.toml"}

func TestL20Calendar(t *testing.T) {
	for _, name := range L20Files {
		t.Run(name, func(t *testing.T) { checkL20Calendar(t, name) })
	}
}

func checkL20Calendar(t *testing.T, name string) {
	s, err := Load(filepath.Join("..", "scenarios", name))
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for _, f := range faults.All() {
		codes[f.Code] = true
	}
	codeRe := regexp.MustCompile(`AAM-[A-Z]+-[0-9]{2}`)
	for i, x := range s.Expectations {
		if x.Day < 2 || x.Day > s.Lane.Days+1 {
			t.Errorf("expectations[%d]: day %d outside 2..%d", i, x.Day, s.Lane.Days+1)
		}
		for _, m := range x.Mails {
			l := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(m, "~"), "-"), "RESOLVED:")
			switch {
			case l == "?", l == "report:weekly", l == "report:monthly":
			case codeRe.MatchString(l) && codes[l]:
			default:
				t.Errorf("expectations[%d]: mail label %q is not a fault code or report", i, m)
			}
		}
		for tg, st := range x.Statuses {
			if codeRe.MatchString(st) && !codes[st] {
				t.Errorf("expectations[%d].%s: %q is not a fault code", i, tg, st)
			}
		}
	}
	if na := s.NotImplemented(); len(na) > 0 && !(len(na) == 1 && strings.HasPrefix(na[0], "expectations")) {
		t.Errorf("events not available: %v", na)
	}
	stage1 := map[string]bool{}
	for _, e := range s.Events {
		if e.Actor == "nas" && e.Event != "unreachable" && e.Event != "damage" {
			t.Errorf("day %d: nas %s is not played on the real share", e.Day, e.Event)
		}
		if e.Day >= 1 && e.Day <= 14 {
			stage1[e.Actor+" "+e.Event] = true
		}
	}
	for _, want := range []string{"server power_cut", "mail down", "nas unreachable", "office deny_file", "office mass_delete", "clock jump", "nettime wrong", "server internet_down", "cloud object_changed"} {
		if !stage1[want] {
			t.Errorf("stage 1 (days 1-14) has no %s", want)
		}
	}
	checkL20F6(t, s)
	checkL20Years(t, s)
	// F13: the CMOS boot is the first clock episode across a morning judgment; the clock-seam and timing checks
	// excuse it through its clock span, which must run from the boot to the fix a day later.
	cmos := 0
	for _, sp := range s.ClockSpans() {
		if sp.What == "clock cmos" {
			cmos++
			if sp.To.Sub(sp.From) < 24*time.Hour || sp.To.Sub(sp.From) > 26*time.Hour {
				t.Errorf("cmos span %v..%v: want the fix about a day later", sp.From, sp.To)
			}
		}
	}
	if cmos != 1 {
		t.Errorf("want one CMOS boot, got %d", cmos)
	}
}

// F6 (triage 2026-12-04): a deny cannot make a file unreadable to the service, so the only deny_file is the
// day-4 regression guard expecting SUCCESS; every lock_file lies inside a vss_disabled span (without VSS off the
// snapshot reads the locked file) and its nights expect SKIPPED_FILES on both destinations.
func checkL20F6(t *testing.T, s *Scenario) {
	var vss [][2]time.Time
	for _, e := range s.Events {
		if e.Actor == "server" && e.Event == "vss_disabled" {
			from, to, _ := s.Window(e, e.Day)
			vss = append(vss, [2]time.Time{from, to})
		}
	}
	locks := 0
	for _, e := range s.Events {
		switch {
		case e.Actor == "office" && e.Event == "deny_file":
			if e.Day != 4 {
				t.Errorf("day %d: deny_file outside the day-4 regression guard", e.Day)
			}
			if st := s.expectedOn(e.Day + 1); (st["nas"] != "" && st["nas"] != "ok") || (st["cloud"] != "" && st["cloud"] != "ok") {
				t.Errorf("day %d: the deny_file guard must expect SUCCESS (ok), got %v", e.Day, st)
			}
		case e.Actor == "office" && e.Event == "lock_file":
			locks++
			from, _, _ := s.Window(e, e.Day)
			to := from.Add(time.Duration(e.ParamFloat("hours", 0) * float64(time.Hour)))
			inside := false
			for _, v := range vss {
				inside = inside || (!v[0].After(from) && !v[1].Before(to.Add(-10*time.Minute)))
			}
			if !inside {
				t.Errorf("day %d: lock_file %v..%v is not inside a vss_disabled span %v", e.Day, from, to, vss)
			}
			if st := s.expectedOn(e.Day + 1); st["nas"] != "SKIPPED_FILES" || st["cloud"] != "SKIPPED_FILES" {
				t.Errorf("day %d: the first locked night must expect SKIPPED_FILES on both, got %v", e.Day, st)
			}
		}
	}
	if locks < 2 || len(vss) < 2 {
		t.Errorf("want the two F6 lock nights (Feb 2027, April 2028): locks %d, vss_disabled %d", locks, len(vss))
	}
}

// F9: the year-state oracle has expectations at New Year 2027 and 2028 (the next folder once at the source)
// and in April and May 2027 (the cloud retired on 1 April, the NAS held on 2 May).
func checkL20Years(t *testing.T, s *Scenario) {
	day := func(d string) int {
		dd, _ := time.ParseInLocation("2006-01-02", d, s.DayDate(1).Location())
		return int(dd.Sub(s.DayDate(1)).Hours()/24+0.5) + 1
	}
	want := map[string][2]string{ // row date -> key, words
		"2027-01-01": {"FY27-28/source", "folder"},
		"2027-01-04": {"FY27-28/cloud", "folder"},
		"2027-04-01": {"FY26-27/cloud", "retired"},
		"2027-04-30": {"FY26-27/nas", "active"},
		"2027-05-01": {"FY26-27/nas", "held"},
		"2027-05-04": {"FY26-27/nas", "retired"},
		"2028-01-02": {"FY28-29/source", "folder"},
		"2028-05-01": {"FY27-28/cloud", "held"},
	}
	for d, kv := range want {
		got := ""
		for _, x := range s.Expectations {
			if x.Day == day(d)+1 {
				got = x.Years[kv[0]]
			}
		}
		if got != kv[1] {
			t.Errorf("row %s: years %s = %q, want %q", d, kv[0], got, kv[1])
		}
	}
}

// expectedOn returns the expected statuses of the expectation for the morning of day m.
func (s *Scenario) expectedOn(m int) map[string]string {
	for _, x := range s.Expectations {
		if x.Day == m {
			return x.Statuses
		}
	}
	return nil
}
