//go:build sim && windows

package office

import (
	"strings"
	"testing"
	"time"

	"aam/internal/sim/scenario"
)

// TestEventsPickOpenYears: in year mode, deny_file (and the other events that pick a random file) pick
// from the lane's open years only, the judge's ClosedBefore rule. L00d's deny_file landed in the closed
// FY25-26, so the product never read it and the event showed nothing.
func TestEventsPickOpenYears(t *testing.T) {
	s, err := scenario.Parse([]byte(strings.Replace(testLane, `mode = "whole"`, `mode = "year"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if s.ClosedBefore() != 2026 {
		t.Fatalf("ClosedBefore = %d, want 2026", s.ClosedBefore())
	}
	f := newFixture(t, s)
	if err := f.a.Seed(); err != nil {
		t.Fatal(err)
	}
	f.a.started = true
	closed := 0
	for _, p := range f.a.files {
		if strings.HasPrefix(p, "FY25-26/") {
			closed++
		}
	}
	if closed == 0 {
		t.Fatal("test setup: no files seeded in the closed year")
	}
	for i := 0; i < 300; i++ {
		if p := f.a.pickOpenFile(nil); !strings.HasPrefix(p, "FY26-27/") {
			t.Fatalf("pickOpenFile = %q, want a file in FY26-27", p)
		}
	}
	at := dayStart(s).Add(11 * time.Hour)
	for k := 0; k < 20; k++ {
		e := scenario.Event{Day: 1, At: "11:00", Actor: "office", Event: "deny_file", Params: map[string]any{"hours": 1.0}}
		if err := f.a.officeEvent(e, 1, 1, 1, at); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.a.denied) == 0 {
		t.Fatal("deny_file denied nothing")
	}
	for _, d := range f.a.denied {
		if !strings.HasPrefix(d.rel, "FY26-27/") {
			t.Fatalf("deny_file picked %q in a closed year", d.rel)
		}
	}

	// Whole mode keeps every year open.
	w := lane(t)
	if w.ClosedBefore() != 0 || !w.OpenYear("FY25-26") {
		t.Fatalf("whole mode: ClosedBefore %d, OpenYear(FY25-26) %v", w.ClosedBefore(), w.OpenYear("FY25-26"))
	}
}
