//go:build sim

package scenario

import "testing"

func TestYearStartOfAndOpenYear(t *testing.T) {
	for name, want := range map[string]int{"FY26-27": 2026, "fy 2025-26": 2025, "FY_27_28": 2027, "Admin": 0, "": 0} {
		if got := YearStartOf(name); got != want {
			t.Errorf("YearStartOf(%q) = %d, want %d", name, got, want)
		}
	}
	s := &Scenario{}
	s.Lane.Start = "2026-12-30"
	s.Program.Mode = "year"
	if s.ClosedBefore() != 2026 {
		t.Fatalf("ClosedBefore = %d", s.ClosedBefore())
	}
	for name, want := range map[string]bool{"FY25-26": false, "FY26-27": true, "FY27-28": true, "Admin": true} {
		if got := s.OpenYear(name); got != want {
			t.Errorf("year mode OpenYear(%q) = %v, want %v", name, got, want)
		}
	}
	s.Program.Mode = "whole"
	if s.ClosedBefore() != 0 || !s.OpenYear("FY25-26") {
		t.Error("whole mode must keep every year open")
	}
}
