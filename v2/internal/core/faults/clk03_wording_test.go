package faults

import (
	"strings"
	"testing"
)

// Review 2026-12-04 s5 (3): Windows does not correct an error above 15 hours by itself, so for a date that far
// off (a dead CMOS battery) the clock mail must put "set the date and time by hand" before "Sync now".
func TestCLK03HandStepFirstForLargeSkew(t *testing.T) {
	f, ok := Lookup(CodeCLK03)
	if !ok || len(f.Steps) == 0 {
		t.Fatal("AAM-CLK-03 missing")
	}
	s := f.Steps[0]
	hand, sync, big := strings.Index(s, "by hand"), strings.Index(s, "Sync now"), strings.Index(s, "15 hours")
	if hand < 0 || sync < 0 || big < 0 || !(big < hand && hand < sync) {
		t.Fatalf("first step = %q: want the 15-hour case and the hand step before Sync now", s)
	}
}
