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
	// The special writers (same_size_rewrite, mmap_write) with no path pick an open year too.
	for k := 0; k < 10; k++ {
		if err := f.a.sameSizeRewrite(""); err != nil {
			t.Fatal(err)
		}
		if err := f.a.mmapWrite(""); err != nil {
			t.Fatal(err)
		}
	}
	_ = f.jw.Sync()
	special := 0
	for _, l := range actionLines(t, f.jpath) {
		x := strings.Split(l, "|") // op|path|to|dir|kind|...
		if x[0] != "write" || (x[4] != "rewrite" && x[4] != "mmap") {
			continue
		}
		special++
		if !strings.HasPrefix(x[1], "FY26-27/") {
			t.Fatalf("a special writer changed a file outside the open year: %s", l)
		}
	}
	if special == 0 {
		t.Fatal("the special writers changed nothing")
	}
	if len(f.a.denied) == 0 {
		t.Fatal("deny_file denied nothing")
	}
	for _, d := range f.a.denied {
		if !strings.HasPrefix(d.rel, "FY26-27/") {
			t.Fatalf("deny_file picked %q in a closed year", d.rel)
		}
	}

	// deny_file with change saves the file first, so the next backup has to read it.
	for _, d := range f.a.denied {
		_ = f.a.allow(d)
	}
	e := scenario.Event{Day: 1, At: "11:00", Actor: "office", Event: "deny_file", Params: map[string]any{"hours": 1.0, "change": true}}
	if err := f.a.officeEvent(e, 1, 1, 1, at); err != nil {
		t.Fatal(err)
	}
	_ = f.jw.Sync()
	var denied string
	for _, d := range f.a.denied {
		denied = d.rel
	}
	if denied == "" {
		t.Fatal("deny_file with change denied nothing")
	}
	saved := false
	for _, l := range actionLines(t, f.jpath) {
		if x := strings.Split(l, "|"); x[0] == "write" && x[1] == denied && x[4] == "save" {
			saved = true
		}
	}
	if !saved {
		t.Fatalf("deny_file with change did not save %s before denying it", denied)
	}

	// Whole mode keeps every year open.
	w := lane(t)
	if w.ClosedBefore() != 0 || !w.OpenYear("FY25-26") {
		t.Fatalf("whole mode: ClosedBefore %d, OpenYear(FY25-26) %v", w.ClosedBefore(), w.OpenYear("FY25-26"))
	}
}
