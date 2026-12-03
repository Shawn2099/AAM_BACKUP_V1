package fy

import (
	"strings"
	"testing"
	"time"
)

// Absent dates of a retired FY are left alone; malformed ones, and any absent one of an active FY,
// are repaired and noted.
func TestEffectivePrevRepairsStoredDates(t *testing.T) {
	now := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	cfg := Config{Mode: ModeFY, OldYearDeadline: MonthDay{time.April, 30}}
	run := func(st Stored) string {
		return strings.Join(EffectivePrev("nas", now, st, time.Time{}, cfg).Problems, "; ")
	}
	retired := Stored{State: string(StateRetired), RetiredAt: "2026-04-02T02:00:00+05:30"}
	if got := run(retired); got != "" {
		t.Errorf("retired, no dates: problems %q, want none", got)
	}
	bad := retired
	bad.ActiveSince, bad.FinalDeadline = "junk", "junk"
	if got := run(bad); !strings.Contains(got, `fy_active_since "junk" unparsable`) || !strings.Contains(got, `final_deadline "junk" unparsable`) {
		t.Errorf("retired, malformed: %q", got)
	}
	if got := run(Stored{State: string(StateActive)}); !strings.Contains(got, "fy_active_since missing") || !strings.Contains(got, "final_deadline missing") {
		t.Errorf("active, no dates: %q", got)
	}
}
