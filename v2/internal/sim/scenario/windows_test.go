//go:build sim

package scenario

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNeedsWindow(t *testing.T) {
	// Every listed event exists, and no clock, internet-time or office event is ever listed.
	for k := range noWindow {
		actor, event, _ := strings.Cut(k, " ")
		if _, ok := Catalogue[actor][event]; !ok {
			t.Errorf("noWindow %q: not in the catalogue", k)
		}
		if actor == "clock" || actor == "nettime" || actor == "office" {
			t.Errorf("noWindow %q: %s events always keep their window", k, actor)
		}
	}
	cases := []struct {
		actor, event string
		need         bool
	}{
		// The program acts at the event's time, or the window's ticks matter: kept.
		{"server", "on", true},
		{"server", "off", true},
		{"server", "power_cut", true},
		{"server", "update_restart", true},
		{"server", "crash", true},
		{"server", "hang", true},
		{"server", "busy_disk", true},
		{"clock", "jump", true},
		{"clock", "back", true},
		{"clock", "fix", true},
		{"clock", "drift", true},
		{"nettime", "wrong", true},
		{"nettime", "down", true},
		{"nas", "drop", true},
		{"nas", "off", true},
		{"cloud", "object_deleted", true}, // not checked against a calendar yet
		{"mail", "up", true},
		{"no-such", "event", true},
		// The program meets it at its next own action: no window.
		{"nas", "unreachable", false},
		{"nas", "damage", false},
		{"cloud", "object_changed", false},
		{"mail", "down", false},
		{"mail", "login_refused", false},
		{"server", "internet_down", false},
	}
	for _, c := range cases {
		need, why := NeedsWindow(c.actor, c.event)
		if need != c.need || (!need && why == "") {
			t.Errorf("%s %s: need %v (%q), want %v", c.actor, c.event, need, why, c.need)
		}
	}
}

// TestL20Windows pins which L20 events lose their real-speed window, so a calendar change that adds one is
// looked at here, and checks that none of them sits where its old window's ticks sent a report: a Monday (weekly)
// or a 1st (monthly) from the 08:00 due time to the end of its 12-hour queue span.
func TestL20Windows(t *testing.T) {
	s, err := Load(filepath.Join("..", "scenarios", "L20_two_year_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for i, e := range s.Events {
		if e.Actor == "office" || e.ParamString("after_step", "") != "" {
			continue // never a time-lapse point
		}
		if need, _ := NeedsWindow(e.Actor, e.Event); need {
			continue
		}
		got[e.Actor+" "+e.Event]++
		first, last, err := s.EventDays(e.Day, e.Days)
		if err != nil {
			t.Fatal(err)
		}
		for n := first; n <= last; n++ {
			at, _, ok := s.Window(e, n)
			if !ok {
				continue
			}
			d := s.DayDate(n)
			from, to := d.Add(8*time.Hour), d.Add(20*time.Hour)
			if (d.Weekday() == time.Monday || d.Day() == 1) && !at.Before(from) && !at.After(to) {
				t.Errorf("events[%d] %s %s on day %d (%s %s): inside a report's queue span; keep its window", i, e.Actor, e.Event, n, d.Format("Mon 2006-01-02"), at.Format("15:04"))
			}
		}
	}
	want := map[string]int{
		"mail down": 2, "mail login_refused": 1, "nas unreachable": 3, "nas damage": 3, "cloud object_changed": 3,
		"server internet_down": 4,
	}
	if len(got) != len(want) {
		t.Errorf("L20 events without a window: %v, want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("L20 %s: %d without a window, want %d", k, got[k], n)
		}
	}
}
