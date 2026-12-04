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
	for _, want := range []string{"no staff file action", "office event mass_delete planned but not seen", "event not fired: day 32 events[1] mail down"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %q", want, line)
		}
	}
	if strings.Contains(line, "power_cut") {
		t.Errorf("a triggered event that did not fire is no warning: %q", line)
	}
	// The same day done right.
	in.Recs = []journal.Rec{
		{T: at(10), Op: journal.OpWrite, Kind: "create", Actor: "staff1", Path: "FY26-27/a.pdf"},
		{T: at(11), Op: journal.OpNote, Actor: "event", Note: "event day 32: office mass_delete map[]"},
	}
	in.Fired = []string{"day 32 events[1] mail down"}
	if h := CheckDay(in); h.Line() != "ok" {
		t.Fatalf("good day: %q", h.Line())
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
