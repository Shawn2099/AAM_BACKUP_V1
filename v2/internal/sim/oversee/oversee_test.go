//go:build sim

package oversee

import (
	"strings"
	"testing"
	"time"

	"aam/internal/sim/journal"
)

var day = time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)

func at(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }

func TestCheckDayCatchesMissingWorkAndEvents(t *testing.T) {
	in := DayInput{Day: 32, Date: day, Workday: true,
		Planned:  []PlannedEvent{{Name: "day 32 events[1] mail down", At: at(21)}, {Name: "day 32 events[2] server power_cut", Trig: true}},
		OfficeEv: []string{"mass_delete"},
	}
	h := CheckDay(in)
	line := h.Line()
	for _, want := range []string{"no staff file action", "office event mass_delete planned but not seen"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %q", want, line)
		}
	}
	// F1: an event that did not fire, timed or triggered by the trace, makes the day invalid (it was a
	// warning, and a trigger that never fired was no finding at all).
	if len(h.Invalid) != 2 || !strings.HasPrefix(line, "INVALID: ") || !strings.Contains(line, "event did not fire: day 32 events[1] mail down") ||
		!strings.Contains(line, "event did not fire: day 32 events[2] server power_cut") {
		t.Errorf("missed events must be invalid: %q", line)
	}
	// Arming a trigger is not firing it.
	in.Fired = []string{"day 32 events[1] mail down", "day 32 events[2] server power_cut (armed)"}
	if h := CheckDay(in); len(h.Invalid) != 1 || !strings.Contains(h.Invalid[0], "power_cut") {
		t.Errorf("an armed trigger that never fired: %v", h.Invalid)
	}
	// The same day done right.
	in.Recs = []journal.Rec{
		{T: at(10), Op: journal.OpWrite, Kind: "create", Actor: "staff1", Path: "FY26-27/a.pdf"},
		{T: at(11), Op: journal.OpNote, Actor: "event", Note: "event day 32: office mass_delete map[]"},
	}
	in.Fired = []string{"day 32 events[1] mail down", "day 32 events[2] server power_cut"}
	if h := CheckDay(in); h.Line() != "ok" {
		t.Fatalf("good day: %q", h.Line())
	}
}

// F1: an event that returned an error is invalid once (not also "did not fire"), and so is an error of an event
// that is not on the plan (the end of a state).
func TestCheckDayEventErrors(t *testing.T) {
	for _, c := range []struct {
		name    string
		fired   []string
		failed  []string
		invalid int
		want    string
	}{
		{"ok", []string{"day 13 events[4] server internet_down"}, nil, 0, ""},
		{"errored", nil, []string{`day 13 events[4] server internet_down: ledger: path "F:\x" is outside the lane's lab folders`}, 1, "event failed: day 13 events[4] server internet_down: ledger"},
		{"end of state errored", []string{"day 13 events[4] server internet_down"}, []string{"day 13 events[4] server internet_down ends: firewall"}, 1, "event failed: day 13 events[4] server internet_down ends"},
		{"resumed", []string{"day 13 events[4] server internet_down (resumed)"}, nil, 0, ""},
		{"never played (a crash before the state kept it)", nil, nil, 1, "event did not fire: day 13 events[4] server internet_down"},
	} {
		h := CheckDay(DayInput{Day: 13, Date: day, Planned: []PlannedEvent{{Name: "day 13 events[4] server internet_down", At: at(12)}},
			Fired: c.fired, Failed: c.failed})
		if len(h.Invalid) != c.invalid || (c.want != "" && !strings.Contains(h.Line(), c.want)) {
			t.Errorf("%s: %v", c.name, h.Invalid)
		}
		if c.invalid > 0 && !strings.HasPrefix(h.Line(), "INVALID") {
			t.Errorf("%s: health must not read ok or warn: %q", c.name, h.Line())
		}
	}
}

func TestCheckDayClockAndDayOff(t *testing.T) {
	in := DayInput{Date: day, MorningAt: at(31), JudgedAt: at(33)}
	for i := 0; i < 25; i++ {
		in.Recs = append(in.Recs, journal.Rec{T: at(12), Op: journal.OpWrite, Actor: "staff1"})
	}
	l := CheckDay(in).Line()
	if !strings.Contains(l, "day off with 25") || !strings.Contains(l, "morning judgment ran 2h0m0s") {
		t.Fatal(l)
	}
}

func TestOpenHandles(t *testing.T) {
	recs := []journal.Rec{
		{T: at(10), Op: journal.OpLock, Handle: "h1", Kind: "exclusive", Path: "a"},
		{T: at(10), Op: journal.OpDeny, Handle: "h2", Path: "b"},
		{T: at(11), Op: journal.OpLock, Handle: "h3", Path: "c"},
		{T: at(12), Op: journal.OpUnlock, Handle: "h3"},
	}
	h := OpenHandles(recs, at(60), 30*time.Hour, func(r journal.Rec) bool { return r.Path == "b" })
	if len(h.Warn) != 1 || !strings.Contains(h.Warn[0], "on a ") {
		t.Fatalf("%+v", h)
	}
}

func TestCheckSizes(t *testing.T) {
	b := DefaultBudget
	ok := Sizes{Source: 300 << 20, NAS: 400 << 20, Cloud: 300 << 20, NASFree: 9 << 30, BoxFree: 100 << 30}
	if l := CheckSizes(ok, b).Line(); l != "ok" {
		t.Fatal(l)
	}
	big := ok
	big.NAS = 1300 << 20
	if h := CheckSizes(big, b); len(h.Hard) != 1 || !strings.Contains(h.Hard[0], "NAS lane folder") {
		t.Fatalf("%+v", h)
	}
	near := ok
	near.NASFree = 6 << 30
	if h := CheckSizes(near, b); len(h.Hard) != 0 || len(h.Warn) != 1 {
		t.Fatalf("%+v", h)
	}
	floor := ok
	floor.NASFree = 5 << 30
	if h := CheckSizes(floor, b); len(h.Hard) != 0 || len(h.Pause) != 1 {
		t.Fatalf("%+v", h)
	}
	if PauseOver(floor, b) || !PauseOver(ok, b) {
		t.Fatal("PauseOver")
	}
	box := ok
	box.BoxFree = 1 << 30
	if h := CheckSizes(box, b); len(h.Pause) != 1 || !strings.HasPrefix(h.Line(), "PAUSE") {
		t.Fatalf("%+v", h)
	}
	unknown := ok
	unknown.NASFree, unknown.BoxFree = -1, -1
	if l := CheckSizes(unknown, b).Line(); l != "ok" {
		t.Fatal(l)
	}
}

func TestCheckLive(t *testing.T) {
	now := time.Date(2026, 12, 5, 1, 0, 0, 0, time.UTC)
	l := Liveness{Now: now, LogChanged: now.Add(-50 * time.Minute), HarnessAlive: true, LauncherAlive: true}
	if h := CheckLive(l, 30*time.Minute); len(h.Warn) != 1 || !strings.Contains(h.Warn[0], "stall") {
		t.Fatalf("%+v", h)
	}
	l.Held = true
	if h := CheckLive(l, 30*time.Minute); len(h.Warn) != 0 {
		t.Fatalf("a hold is no stall: %+v", h)
	}
	l.LauncherAlive, l.RcloneAge = false, 4*time.Hour
	if h := CheckLive(l, 30*time.Minute); len(h.Warn) != 2 {
		t.Fatalf("%+v", h)
	}
}

func TestBudgetForLocalLaneHasNoSizeCap(t *testing.T) {
	big := Sizes{Source: 4 << 30, NAS: 4 << 30, Cloud: 4 << 30, NASFree: -1, BoxFree: 100 << 30}
	if h := CheckSizes(big, BudgetFor(false)); len(h.Hard) > 0 || len(h.Pause) > 0 {
		t.Fatalf("local lane: want no hard/pause, got %+v", h)
	}
	if h := CheckSizes(big, BudgetFor(true)); len(h.Hard) == 0 {
		t.Fatalf("remote lane: want the L20 size cap to stop it, got %+v", h)
	}
	low := Sizes{NASFree: -1, BoxFree: 1 << 30}
	if h := CheckSizes(low, BudgetFor(false)); len(h.Pause) == 0 {
		t.Fatalf("local lane: want a pause on low box free space, got %+v", h)
	}
}
