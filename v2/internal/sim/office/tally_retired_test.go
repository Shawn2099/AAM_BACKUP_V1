//go:build sim && windows

package office

import (
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/scenario"
)

// TestTallyStaysInOpenYears: after the night of 1 April the old year is retired and never backed up again
// (P13, P253). The Tally actor must stop editing its company folder there (L03 triage, 2026-12-05: the
// edits on 2 April made main copy fail every night on both destinations) and start the new year's Tally
// data in the new year's folder, as staff do.
func TestTallyStaysInOpenYears(t *testing.T) {
	lane := strings.NewReplacer(`start = "2026-12-07"`, `start = "2027-03-30"`, `years = ["FY25-26", "FY26-27"]`, `years = ["FY26-27", "FY27-28"]`, `mode = "whole"`, `mode = "year"`).Replace(testLane)
	s, err := scenario.Parse([]byte(lane))
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, s)
	if err := f.a.Seed(); err != nil {
		t.Fatal(err)
	}
	f.a.started = true
	at := func(m time.Month, d, h int) time.Time {
		return time.Date(2027, m, d, h, 0, 0, 0, buildinfo.IST())
	}
	top := func(files []string) map[string]bool {
		out := map[string]bool{}
		for _, p := range files {
			out[topDir(p)] = true
		}
		return out
	}
	// 31 March and 1 April (before the final backup): the old year's Tally files.
	for _, d := range []time.Time{at(time.March, 31, 10), at(time.April, 1, 10)} {
		got := top(f.a.tallyFilesAt(d))
		if len(got) != 1 || !got["FY26-27"] {
			t.Fatalf("%v: tally years = %v, want FY26-27 only", d, got)
		}
	}
	// 2 April: FY26-27 is retired. No file of it may be offered; the new year gets its own Tally folder.
	d := at(time.April, 2, 10)
	if got := f.a.tallyFilesAt(d); len(got) != 0 {
		t.Fatalf("2 April: retired year's Tally files offered: %v", got)
	}
	if err := f.a.seedTallyNewYear(d); err != nil {
		t.Fatal(err)
	}
	got := top(f.a.tallyFilesAt(d))
	if len(got) != 1 || !got["FY27-28"] {
		t.Fatalf("2 April after seeding: tally years = %v, want FY27-28 only", got)
	}
	if n := len(f.a.tallyFilesAt(d)); n != 4 {
		t.Fatalf("new year's Tally files = %d, want 4", n)
	}
}
