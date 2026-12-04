//go:build sim

package scenario

import (
	"path/filepath"
	"strings"
	"testing"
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
		// The program acts at the event's time: kept.
		{"server", "on", true},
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
		{"no-such", "event", true},
		// The program meets it at its next own action: no window.
		{"nas", "unreachable", false},
		{"nas", "damage", false},
		{"cloud", "object_changed", false},
		{"mail", "down", false},
		{"mail", "login_refused", false},
		{"server", "off", false},
		{"server", "internet_down", false},
	}
	for _, c := range cases {
		need, why := NeedsWindow(c.actor, c.event)
		if need != c.need || (!need && why == "") {
			t.Errorf("%s %s: need %v (%q), want %v", c.actor, c.event, need, why, c.need)
		}
	}
}

// TestL20Windows pins which L20 events lose their real-speed window, so a calendar change that adds a new kind
// is looked at here.
func TestL20Windows(t *testing.T) {
	s, err := Load(filepath.Join("..", "scenarios", "L20_two_year_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, e := range s.Events {
		if e.Actor == "office" || e.ParamString("after_step", "") != "" {
			continue // never a time-lapse point
		}
		if need, _ := NeedsWindow(e.Actor, e.Event); !need {
			got[e.Actor+" "+e.Event]++
		}
	}
	want := map[string]int{
		"mail down": 2, "mail login_refused": 1, "nas unreachable": 3, "nas damage": 3, "cloud object_changed": 3,
		"server internet_down": 4, "server off": 4,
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
