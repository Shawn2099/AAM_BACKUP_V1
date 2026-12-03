package fy_test

import (
	"testing"
	"time"

	"aam/internal/core/fy"
)

// TestFinalCompareRequired: only a SUCCESS pass of the previous year in FY mode needs the full comparison of
// the final backup (P84); the current and next year keep the weekly rule, and a pass that cannot retire the year
// does not compare.
func TestFinalCompareRequired(t *testing.T) {
	april := istTime(2027, time.April, 10, 23, 0, 0) // FY27-28: the previous year is FY26-27
	cases := []struct {
		mode   string
		order  int
		fy     string
		status string
		want   bool
	}{
		{fy.ModeFY, fy.PassOrderPrevious, "FY26-27", "SUCCESS", true},
		{fy.ModeFY, fy.PassOrderPrevious, "FY26-27", "SKIPPED_FILES", false},
		{fy.ModeFY, fy.PassOrderPrevious, "FY26-27", "CHECK_FAILED", false},
		{fy.ModeFY, fy.PassOrderPrevious, "FY26-27", "FAILED", false},
		{fy.ModeFY, fy.PassOrderPrevious, "FY26-27", "PARTIAL", false},
		{fy.ModeFY, fy.PassOrderPrevious, "FY26-27", "", false},
		{fy.ModeFY, fy.PassOrderPrevious, "FY27-28", "SUCCESS", false}, // not the previous year at now
		{fy.ModeFY, fy.PassOrderPrevious, "FY25-26", "SUCCESS", false},
		{fy.ModeFY, fy.PassOrderPrevious, "", "SUCCESS", false},
		{fy.ModeFY, fy.PassOrderCurrent, "FY27-28", "SUCCESS", false},
		{fy.ModeFY, fy.PassOrderNext, "FY28-29", "SUCCESS", false},
		{fy.ModeWholeDrive, fy.PassOrderPrevious, "FY26-27", "SUCCESS", false},
		{fy.ModeWholeDrive, fy.PassOrderCurrent, "", "SUCCESS", false},
		{"", fy.PassOrderPrevious, "FY26-27", "SUCCESS", false},
	}
	for _, c := range cases {
		if got := fy.FinalCompareRequired(c.mode, c.order, c.fy, april, c.status); got != c.want {
			t.Errorf("FinalCompareRequired(%q, %d, %q, %q) = %v, want %v", c.mode, c.order, c.fy, c.status, got, c.want)
		}
	}
	// 31 March 23:00 is still FY26-27: its previous year is FY25-26.
	if fy.FinalCompareRequired(fy.ModeFY, fy.PassOrderPrevious, "FY26-27", istTime(2027, time.March, 31, 23, 0, 0), "SUCCESS") {
		t.Error("FY26-27 is the current year on 31 March, not the previous year")
	}
}

// TestOnGoodRunNeedsCleanFullCompare: a good run of the previous year without a clean full comparison never
// retires it (P84), whatever its start time; with one, the existing rule applies.
func TestOnGoodRunNeedsCleanFullCompare(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	now := istTime(2027, time.April, 2, 6, 0, 0)
	cases := []struct {
		name    string
		started time.Time
		clean   bool
		want    bool
	}{
		{"after 1 April, clean", istTime(2027, time.April, 1, 22, 0, 0), true, true},
		{"after 1 April, not clean", istTime(2027, time.April, 1, 22, 0, 0), false, false},
		{"before 1 April, clean", istTime(2027, time.March, 31, 22, 0, 0), true, false},
		{"before 1 April, not clean", istTime(2027, time.March, 31, 22, 0, 0), false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e2, ch := fy.OnGoodRun(e, tNAS, c.started, now, c.clean)
			if ch.Retired != c.want || (e2.State == fy.StateRetired) != c.want {
				t.Errorf("Retired = %v, State = %q, want retired %v", ch.Retired, e2.State, c.want)
			}
			if !c.want && len(ch.Writes) != 0 {
				t.Errorf("Writes = %v, want none", ch.Writes)
			}
		})
	}
	retired, _ := fy.OnGoodRun(e, tNAS, istTime(2027, time.April, 1, 22, 0, 0), now, true)
	if _, ch := fy.OnGoodRun(retired, tNAS, istTime(2027, time.April, 2, 22, 0, 0), now, false); ch.Retired || len(ch.Writes) != 0 {
		t.Errorf("retired year changed: %+v", ch)
	}
}

// TestOnEmptyFinal (P185): a final pass that found the old year empty holds an active year at once, with the
// fy_state write and Held set (the caller raises the hold mail); never retires; leaves held, retired and runs
// started before ActiveSince alone.
func TestOnEmptyFinal(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	after := istTime(2027, time.April, 1, 22, 0, 0)

	e2, ch := fy.OnEmptyFinal(e, tNAS, after)
	if e2.State != fy.StateHeld || !ch.Held || ch.Retired {
		t.Fatalf("State = %q, Held = %v, Retired = %v, want held", e2.State, ch.Held, ch.Retired)
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{kState: "held"})

	if _, ch := fy.OnEmptyFinal(e, tNAS, istTime(2027, time.March, 31, 22, 0, 0)); ch.Held || len(ch.Writes) != 0 {
		t.Errorf("run before ActiveSince changed the year: %+v", ch)
	}
	if _, ch := fy.OnEmptyFinal(e2, tNAS, after); ch.Held || len(ch.Writes) != 0 {
		t.Errorf("held year changed again: %+v", ch)
	}
	retired, _ := fy.OnGoodRun(e, tNAS, after, after, true)
	if _, ch := fy.OnEmptyFinal(retired, tNAS, after); ch.Held || len(ch.Writes) != 0 {
		t.Errorf("retired year changed: %+v", ch)
	}
}
