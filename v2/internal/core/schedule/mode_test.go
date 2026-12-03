package schedule

import "testing"

func TestDestModeOf(t *testing.T) {
	cases := []struct {
		spec      string
		mode      DestMode
		runs      bool
		scheduled bool
	}{
		{"daily 01:00", ModeScheduled, true, true},
		{"weekly sat 22:00", ModeScheduled, true, true},
		{"", ModeScheduled, true, true}, // not a word: Parse rejects it later
		{"manual", ModeManual, true, false},
		{"off", ModeOff, false, false},
		{"Manual", ModeScheduled, true, true}, // words are lowercase only, like schedules
		{" off", ModeScheduled, true, true},
	}
	for _, c := range cases {
		m := DestModeOf(c.spec)
		if m != c.mode || m.Runs() != c.runs || m.Scheduled() != c.scheduled {
			t.Errorf("DestModeOf(%q) = %q runs=%v scheduled=%v, want %q %v %v", c.spec, m, m.Runs(), m.Scheduled(), c.mode, c.runs, c.scheduled)
		}
	}
	for _, w := range []string{WordManual, WordOff} {
		if _, err := Parse(w); err == nil {
			t.Errorf("Parse(%q) accepted a mode word; callers must ask DestModeOf first", w)
		}
	}
}
