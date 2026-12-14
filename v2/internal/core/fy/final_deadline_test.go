package fy_test

import (
	"errors"
	"testing"
	"time"

	"aam/internal/core/fy"
)

// Tests for the deadline, extend and retire transitions of the previous-FY state machine (05 s6.7-s6.9,
// s13.3 FY-213..224). Fixtures (tNAS, finalCfg, storedActive, checkWrites, ...) are in final_test.go.

// TestFY213_OnDeadlineOnDeadlineDay covers the deadline day itself (23:59:59 IST): still runs, no change.
func TestFY213_OnDeadlineOnDeadlineDay(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 2, 6, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	e2, ch := fy.OnDeadline(e, tNAS, istTime(2027, time.April, 30, 23, 59, 59), true, false)
	if e2.State != fy.StateActive {
		t.Errorf("State = %q, want active on the deadline day", e2.State)
	}
	checkNoChange(t, "OnDeadline", ch)
}

// TestFY214_OnDeadlineNextDay covers deadline + 1 day 06:00 (P84) without a good run: held, one CRITICAL
// (Held=true, the caller raises AAM-FY-01), write fy_state=held and no incident is closed.
func TestFY214_OnDeadlineNextDay(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 2, 6, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	e2, ch := fy.OnDeadline(e, tNAS, istTime(2027, time.May, 1, 6, 0, 0), true, false)
	if e2.State != fy.StateHeld {
		t.Errorf("State = %q, want held", e2.State)
	}
	if !ch.Held || ch.Retired {
		t.Errorf("Held = %v, Retired = %v, want true, false", ch.Held, ch.Retired)
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{kState: "held"})
	if ch.CloseFinal != "" {
		t.Errorf("CloseFinal = %q, want empty (nothing closed by a hold)", ch.CloseFinal)
	}
}

// TestFY215_OnDeadlineClockNotAllowed covers deadline + 5 days with clockAllows false: no change.
func TestFY215_OnDeadlineClockNotAllowed(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 2, 6, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	e2, ch := fy.OnDeadline(e, tNAS, istTime(2027, time.May, 5, 6, 0, 0), false, false)
	if e2.State != fy.StateActive {
		t.Errorf("State = %q, want active (clock not allowed)", e2.State)
	}
	checkNoChange(t, "OnDeadline", ch)
}

// TestFY216_OnDeadlineQualifyingGood covers the repair path: past the deadline but a qualifying good
// backup exists, so the FY is retired with CloseFinal good_run instead of held.
func TestFY216_OnDeadlineQualifyingGood(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 2, 6, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	now := istTime(2027, time.May, 5, 6, 0, 0)
	e2, ch := fy.OnDeadline(e, tNAS, now, true, true)
	if e2.State != fy.StateRetired {
		t.Errorf("State = %q, want retired (repair path)", e2.State)
	}
	if !ch.Retired || ch.Held {
		t.Errorf("Retired = %v, Held = %v, want true, false", ch.Retired, ch.Held)
	}
	if ch.CloseFinal != "good_run" {
		t.Errorf("CloseFinal = %q, want good_run", ch.CloseFinal)
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{
		kState: "retired",
		kRetAt: "2027-05-05T06:00:00+05:30",
	})
}

// TestFY217_OnDeadlineHeldOrRetired covers an FY already held or retired: no change, in particular no
// second CRITICAL, whether or not a qualifying good run exists.
func TestFY217_OnDeadlineHeldOrRetired(t *testing.T) {
	cfg := finalCfg(t)
	installed := istTime(2026, time.November, 27, 10, 0, 0)
	now := istTime(2027, time.May, 5, 6, 0, 0)

	held := storedActive()
	held.State = "held"
	retired := storedActive()
	retired.State = "retired"
	retired.RetiredAt = "2027-05-01T10:00:00+05:30"

	cases := []struct {
		name  string
		st    fy.Stored
		state fy.State
		good  bool
	}{
		{"held, no good run", held, fy.StateHeld, false},
		{"held, qualifying good run", held, fy.StateHeld, true},
		{"retired, no good run", retired, fy.StateRetired, false},
		{"retired, qualifying good run", retired, fy.StateRetired, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := fy.EffectivePrev(tNAS, istTime(2027, time.May, 1, 8, 0, 0), c.st, installed, cfg)
			e2, ch := fy.OnDeadline(e, tNAS, now, true, c.good)
			if e2.State != c.state {
				t.Errorf("State = %q, want %q", e2.State, c.state)
			}
			checkNoChange(t, "OnDeadline", ch)
		})
	}
}

// TestFY218_OnExtendFromHeldPastDeadline covers an extend from held, decided after the deadline:
// deadline = max(04-30, 05-03) + 7 = 05-10, active, ActiveSince = now, close final and retired_changed
// (decision, no RESOLVED). Writes are the three keys of 05 s6.8.
func TestFY218_OnExtendFromHeldPastDeadline(t *testing.T) {
	cfg := finalCfg(t)
	held := storedActive()
	held.State = "held"
	now := istTime(2027, time.May, 3, 10, 0, 0)
	e := fy.EffectivePrev(tNAS, now, held, istTime(2026, time.November, 27, 10, 0, 0), cfg)

	e2, ch, err := fy.OnExtend(e, tNAS, now)
	if err != nil {
		t.Fatalf("OnExtend: %v", err)
	}
	if e2.State != fy.StateActive {
		t.Errorf("State = %q, want active", e2.State)
	}
	if got := effActiveSince(e2); !got.Equal(now) {
		t.Errorf("ActiveSince = %s, want now %s", istRFC3339(got), istRFC3339(now))
	}
	if got := effDeadline(e2); got != "2027-05-10" {
		t.Errorf("FinalDeadline = %s, want 2027-05-10", got)
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{
		kState:    "active",
		kActive:   "2027-05-03T10:00:00+05:30",
		kDeadline: "2027-05-10",
	})
	if ch.CloseFinal != "decision" || !ch.CloseRetiredChanged {
		t.Errorf("CloseFinal = %q, CloseRetiredChanged = %v, want decision, true", ch.CloseFinal, ch.CloseRetiredChanged)
	}
	if ch.Retired || ch.Held {
		t.Errorf("Retired = %v, Held = %v, want false, false", ch.Retired, ch.Held)
	}
}

// TestFY219_OnExtendDeadlineInFuture covers an extend before the deadline: base is the deadline, so
// 04-30 + 7 = 05-07.
func TestFY219_OnExtendDeadlineInFuture(t *testing.T) {
	cfg := finalCfg(t)
	now := istTime(2027, time.April, 20, 10, 0, 0)
	e := fy.EffectivePrev(tNAS, now, storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)

	e2, ch, err := fy.OnExtend(e, tNAS, now)
	if err != nil {
		t.Fatalf("OnExtend: %v", err)
	}
	if got := effDeadline(e2); got != "2027-05-07" {
		t.Errorf("FinalDeadline = %s, want 2027-05-07", got)
	}
	if got := initValue(ch.Writes, kDeadline); got != "2027-05-07" {
		t.Errorf("Writes %s = %q, want 2027-05-07", kDeadline, got)
	}
}

// TestFY220_OnExtendFromRetiredOldGoodRun covers an extend from retired (H18): the FY becomes active
// again, and a good run that started before the extend does not retire it (E-07). A run that started
// after the extend does.
func TestFY220_OnExtendFromRetiredOldGoodRun(t *testing.T) {
	cfg := finalCfg(t)
	st := storedActive()
	st.State = "retired"
	st.RetiredAt = "2027-05-01T10:00:00+05:30"
	now := istTime(2027, time.May, 3, 10, 0, 0)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.May, 2, 9, 0, 0), st, istTime(2026, time.November, 27, 10, 0, 0), cfg)

	e2, _, err := fy.OnExtend(e, tNAS, now)
	if err != nil {
		t.Fatalf("OnExtend: %v", err)
	}
	if e2.State != fy.StateActive {
		t.Fatalf("State after extend = %q, want active", e2.State)
	}
	if got := effActiveSince(e2); !got.Equal(now) {
		t.Errorf("ActiveSince = %s, want now %s", istRFC3339(got), istRFC3339(now))
	}

	t.Run("run started before the extend does not retire", func(t *testing.T) {
		e3, ch := fy.OnGoodRun(e2, tNAS, istTime(2027, time.May, 2, 9, 0, 0), istTime(2027, time.May, 4, 9, 0, 0), true)
		if e3.State != fy.StateActive {
			t.Errorf("State = %q, want active", e3.State)
		}
		checkNoChange(t, "OnGoodRun", ch)
	})
	t.Run("run started after the extend retires", func(t *testing.T) {
		e3, ch := fy.OnGoodRun(e2, tNAS, istTime(2027, time.May, 3, 11, 0, 0), istTime(2027, time.May, 4, 9, 0, 0), true)
		if e3.State != fy.StateRetired {
			t.Errorf("State = %q, want retired", e3.State)
		}
		if ch.CloseFinal != "good_run" {
			t.Errorf("CloseFinal = %q, want good_run", ch.CloseFinal)
		}
	})
}

// TestFY221_NotPreviousFY covers OnExtend and OnRetire on an FY that is not the previous one (ER-13):
// ErrNotPreviousFY, nothing to write.
func TestFY221_NotPreviousFY(t *testing.T) {
	cfg := finalCfg(t)
	// FY24-25 is two FYs back at 2026-11-27 (previous is FY25-26).
	e := fy.EffectivePrev(tNAS, istTime(2025, time.June, 1, 8, 0, 0), fy.Stored{}, istTime(2024, time.November, 1, 10, 0, 0), cfg)
	if e.FY.Name() != "FY24-25" {
		t.Fatalf("precondition: FY = %s, want FY24-25", e.FY.Name())
	}
	now := istTime(2026, time.November, 27, 12, 0, 0)

	t.Run("OnExtend", func(t *testing.T) {
		_, ch, err := fy.OnExtend(e, tNAS, now)
		if !errors.Is(err, fy.ErrNotPreviousFY) {
			t.Errorf("err = %v, want ErrNotPreviousFY", err)
		}
		checkNoChange(t, "OnExtend", ch)
	})
	t.Run("OnRetire", func(t *testing.T) {
		_, ch, err := fy.OnRetire(e, tNAS, now)
		if !errors.Is(err, fy.ErrNotPreviousFY) {
			t.Errorf("err = %v, want ErrNotPreviousFY", err)
		}
		checkNoChange(t, "OnRetire", ch)
	})
}

// TestFY222_OnRetireFromActive covers a retire decision on an active FY: retired at now, close final
// (decision, no RESOLVED), and no retired_changed close (that one belongs to extend).
func TestFY222_OnRetireFromActive(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	now := istTime(2027, time.June, 2, 9, 0, 0)

	e2, ch, err := fy.OnRetire(e, tNAS, now)
	if err != nil {
		t.Fatalf("OnRetire: %v", err)
	}
	if e2.State != fy.StateRetired {
		t.Errorf("State = %q, want retired", e2.State)
	}
	if got := effRetiredAt(e2); !got.Equal(now) {
		t.Errorf("RetiredAt = %s, want now %s", istRFC3339(got), istRFC3339(now))
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{
		kState: "retired",
		kRetAt: "2027-06-02T09:00:00+05:30",
	})
	if !ch.Retired || ch.Held {
		t.Errorf("Retired = %v, Held = %v, want true, false", ch.Retired, ch.Held)
	}
	if ch.CloseFinal != "decision" {
		t.Errorf("CloseFinal = %q, want decision", ch.CloseFinal)
	}
	if ch.CloseRetiredChanged {
		t.Errorf("CloseRetiredChanged = true, want false (only OnExtend closes it)")
	}
}

// TestFY223_SecondExpiryAfterExtend covers an extend to 05-10 followed by no good run: the FY is held
// again with a new CRITICAL (Held=true). The last day of the extended deadline still runs.
func TestFY223_SecondExpiryAfterExtend(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.May, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	e1, _, err := fy.OnExtend(e, tNAS, istTime(2027, time.May, 3, 10, 0, 0))
	if err != nil {
		t.Fatalf("OnExtend: %v", err)
	}
	if got := effDeadline(e1); got != "2027-05-10" {
		t.Fatalf("precondition: FinalDeadline = %s, want 2027-05-10", got)
	}

	t.Run("on the extended deadline day no change", func(t *testing.T) {
		e2, ch := fy.OnDeadline(e1, tNAS, istTime(2027, time.May, 10, 23, 59, 59), true, false)
		if e2.State != fy.StateActive {
			t.Errorf("State = %q, want active", e2.State)
		}
		checkNoChange(t, "OnDeadline", ch)
	})
	t.Run("the day after the extended deadline holds again", func(t *testing.T) {
		e2, ch := fy.OnDeadline(e1, tNAS, istTime(2027, time.May, 11, 6, 0, 0), true, false)
		if e2.State != fy.StateHeld {
			t.Errorf("State = %q, want held", e2.State)
		}
		if !ch.Held || ch.Retired {
			t.Errorf("Held = %v, Retired = %v, want true, false", ch.Held, ch.Retired)
		}
		checkWrites(t, "Writes", ch.Writes, map[string]string{kState: "held"})
	})
}

// TestFY224_OnExtendLeapDay covers a deadline that ends on a leap day: 2028-02-25 + 7 = 2028-03-03
// (base is the deadline because it is after today). Pure test; 2028-02-25 is outside config bounds.
func TestFY224_OnExtendLeapDay(t *testing.T) {
	cfg := finalCfg(t)
	st := fy.Stored{State: "active", ActiveSince: istActiveSince, FinalDeadline: "2028-02-25"}
	now := istTime(2028, time.February, 20, 10, 0, 0)
	e := fy.EffectivePrev(tNAS, now, st, istTime(2026, time.November, 27, 10, 0, 0), cfg)

	e2, ch, err := fy.OnExtend(e, tNAS, now)
	if err != nil {
		t.Fatalf("OnExtend: %v", err)
	}
	if got := effDeadline(e2); got != "2028-03-03" {
		t.Errorf("FinalDeadline = %s, want 2028-03-03", got)
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{
		kState:    "active",
		kActive:   "2028-02-20T10:00:00+05:30",
		kDeadline: "2028-03-03",
	})
}

// TestOnDeadlineBoundaries pins P84: the last chance is the night of the deadline date, ending 06:00 IST
// the next morning. Held only from 06:00 on 1 May.
func TestOnDeadlineBoundaries(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 2, 6, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	cases := []struct {
		name string
		at   time.Time
		held bool
	}{
		{"30 Apr 23:59", istTime(2027, time.April, 30, 23, 59, 0), false},
		{"1 May 00:30", istTime(2027, time.May, 1, 0, 30, 0), false},
		{"1 May 05:59", istTime(2027, time.May, 1, 5, 59, 0), false},
		{"1 May 06:00", istTime(2027, time.May, 1, 6, 0, 0), true},
		{"2 May", istTime(2027, time.May, 2, 0, 0, 0), true},
	}
	for _, c := range cases {
		e2, ch := fy.OnDeadline(e, tNAS, c.at, true, false)
		if (e2.State == fy.StateHeld) != c.held || ch.Held != c.held {
			t.Errorf("%s: State=%q Held=%v, want held=%v", c.name, e2.State, ch.Held, c.held)
		}
	}
	if got, want := fy.FinalDeadlineAt(fy.Date{Y: 2027, M: time.April, D: 30}), istTime(2027, time.May, 1, 6, 0, 0); !got.Equal(want) {
		t.Errorf("FinalDeadlineAt = %v, want %v", got, want)
	}
}
