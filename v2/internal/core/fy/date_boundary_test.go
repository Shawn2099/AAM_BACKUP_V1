package fy

import (
	"testing"
	"time"
)

func TestDateAfterAndParseBounds(t *testing.T) {
	d := Date{Y: 2026, M: time.June, D: 15}
	if d.After(d) {
		t.Error("a date is after itself")
	}
	if !(Date{2027, time.January, 1}).After(d) || !(Date{2026, time.July, 1}).After(d) || !(Date{2026, time.June, 16}).After(d) {
		t.Error("later dates are not After")
	}
	for s, ok := range map[string]bool{
		"2026-01-01": true, "2026-12-31": true, "2028-02-29": true,
		"2026-00-10": false, "2026-13-01": false, "2026-01-00": false, "2026-04-31": false,
	} {
		if _, err := ParseDate(s); (err == nil) != ok {
			t.Errorf("ParseDate(%s): %v, want ok=%v", s, err, ok)
		}
	}
}

// The next FY may only be activated between October and March.
func TestNextActiveOverlapBounds(t *testing.T) {
	now := time.Date(2027, time.March, 31, 12, 0, 0, 0, time.UTC)
	for md, want := range map[MonthDay]bool{
		{time.April, 1}: false, {time.September, 30}: false, {time.October, 1}: true, {time.March, 31}: true,
	} {
		if got := NextActive(Config{Mode: ModeFY, OverlapActivateOn: md}, now); got != want {
			t.Errorf("overlap %v: %v, want %v", md, got, want)
		}
	}
}
