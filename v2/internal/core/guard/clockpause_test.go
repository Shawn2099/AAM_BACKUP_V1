package guard

import (
	"testing"
	"time"
)

func TestDecideClockGate(t *testing.T) {
	cases := []struct {
		kind  string
		want  ClockGate
		label string
	}{
		{ClockOK, ClockGate{Run: true}, "confirmed runs"},
		{ClockSkewed, ClockGate{Paused: true, Reason: "clock_wrong", RaiseWrong: true}, "wrong: paused, critical mail (P29)"},
		{ClockUnverified, ClockGate{Run: true}, "no internet time: runs (P166 (7) replaces P55, P72)"},
		{ClockOff, ClockGate{Run: true}, "5 min to 1 h off: runs (P188)"},
		{"", ClockGate{Paused: true, Reason: "clock_cannot_check"}, "no result is never fine"},
		{"odd", ClockGate{Paused: true, Reason: "clock_cannot_check"}, "unknown kind"},
	}
	for _, c := range cases {
		if got := DecideClockGate(c.kind); got != c.want {
			t.Errorf("%s: DecideClockGate(%q) = %+v want %+v", c.label, c.kind, got, c.want)
		}
	}
}

func TestReuseConfirmed(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC)
	cases := []struct {
		kind string
		at   time.Time
		want bool
	}{
		{ClockOK, now.Add(-9 * time.Minute), true},
		{ClockOK, now, true},
		{ClockOK, now.Add(-10 * time.Minute), false},
		{ClockOK, now.Add(-time.Hour), false},
		{ClockOK, now.Add(time.Minute), false}, // stored in the future: the clock went back
		{ClockOK, time.Time{}, false},
		{ClockUnverified, now.Add(-time.Minute), false},
		{ClockSkewed, now.Add(-time.Minute), false},
	}
	for _, c := range cases {
		if got := ReuseConfirmed(c.kind, c.at, now); got != c.want {
			t.Errorf("ReuseConfirmed(%s, %v) = %v want %v", c.kind, c.at, got, c.want)
		}
	}
}

func TestNextClockPause(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Minute)
	rc := t1.Add(ClockRecheck)
	// Since P166 only a clock judged wrong (SKEWED) or an unreadable result ("") pauses; UNVERIFIED runs.
	paused := &ClockPause{Paused: true, Since: t0, Kind: ClockSkewed, LastCheck: t0}
	ended := &ClockPause{Since: t0, Kind: ClockOK, LastCheck: t0}
	cases := []struct {
		name           string
		prev           *ClockPause
		kind           string
		wantNil        bool
		wantPaused     bool
		wantSince      time.Time
		started, ended bool
	}{
		{"confirmed, no pause: nothing stored", nil, ClockOK, true, false, time.Time{}, false, false},
		{"confirmed after an ended pause: nothing new", ended, ClockOK, true, false, time.Time{}, false, false},
		{"no internet time: nothing stored (P166 (7))", nil, ClockUnverified, true, false, time.Time{}, false, false},
		{"unreadable result starts the pause", nil, "", false, true, t1, true, false},
		{"first wrong check starts the pause", nil, ClockSkewed, false, true, t1, true, false},
		{"a pause that ended starts again", ended, ClockSkewed, false, true, t1, true, false},
		{"still unreadable keeps since", paused, "", false, true, t0, false, false},
		{"no internet time ends the pause", paused, ClockUnverified, false, false, t0, false, true},
		{"off below the DC limit ends the pause", paused, ClockOff, false, false, t0, false, true},
		{"kind changes, since kept", paused, ClockSkewed, false, true, t0, false, false},
		{"confirmed ends the pause", paused, ClockOK, false, false, t0, false, true},
		{"since in the future restarts", &ClockPause{Paused: true, Since: t1.Add(time.Hour)}, ClockSkewed, false, true, t1, true, false},
	}
	for _, c := range cases {
		got, st, en := NextClockPause(c.prev, c.kind, t1, rc)
		if c.wantNil {
			if got != nil || st || en {
				t.Errorf("%s: got %+v %v %v, want nil", c.name, got, st, en)
			}
			continue
		}
		if got == nil {
			t.Fatalf("%s: nil", c.name)
		}
		if got.Paused != c.wantPaused || !got.Since.Equal(c.wantSince) || st != c.started || en != c.ended || got.Kind != c.kind || !got.LastCheck.Equal(t1) {
			t.Errorf("%s: got %+v started=%v ended=%v", c.name, got, st, en)
		}
		if got.Paused && (got.RecheckAt == nil || !got.RecheckAt.Equal(rc) || got.Reason == "") {
			t.Errorf("%s: recheck/reason %+v", c.name, got)
		}
		if c.ended && (got.EndedAt == nil || !got.EndedAt.Equal(t1)) {
			t.Errorf("%s: ended_at %v", c.name, got.EndedAt)
		}
	}
}

func TestPauseRecheckAt(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { x := now.Add(d); return &x }
	cases := []struct {
		deadline *time.Time
		want     time.Time
	}{
		{nil, now.Add(ClockRecheck)},
		{at(7 * time.Hour), now.Add(ClockRecheck)},
		{at(2 * time.Minute), now.Add(2 * time.Minute)},
		{at(-time.Minute), now.Add(ClockRecheck)}, // #41: past the deadline, still paused: wait for the next check
		{at(0), now.Add(ClockRecheck)},
	}
	for _, c := range cases {
		if got := PauseRecheckAt(now, c.deadline); !got.Equal(c.want) {
			t.Errorf("PauseRecheckAt(%v) = %v want %v", c.deadline, got, c.want)
		}
	}
}
