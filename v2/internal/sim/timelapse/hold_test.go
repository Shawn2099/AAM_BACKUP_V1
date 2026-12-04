//go:build sim

package timelapse

import (
	"testing"
	"time"
)

func TestDecideLeadAfter(t *testing.T) {
	real := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	pts := []Point{{At: lab(23, 0), What: "nas"}}
	lead, after := 90*time.Second, 150*time.Second
	// 22:58:00 is before the lead: skip to 22:58:30.
	d := DecideLA(lab(22, 58), real, lab(23, 59), pts, Observation{}, lead, after, DefaultQuiet)
	if !d.Skip || !d.To.Equal(lab(23, 0).Add(-lead)) {
		t.Fatalf("before the lead: %+v", d)
	}
	// Inside the lead and inside the after margin: real speed.
	for _, now := range []time.Time{lab(22, 59), lab(23, 2)} {
		if d := DecideLA(now, real, lab(23, 59), pts, Observation{}, lead, after, DefaultQuiet); d.Skip {
			t.Fatalf("at %v: %+v", now, d)
		}
	}
	// After the after margin and quiet: skip.
	if d := DecideLA(lab(23, 3), real, lab(23, 59), pts, Observation{}, lead, after, DefaultQuiet); !d.Skip {
		t.Fatalf("after the margin: %+v", d)
	}
}

func TestHoldFreezesAndContinues(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	env := f.env(nil)
	var froze, thawed int
	var nowAtThaw, nowWhileFrozen time.Time
	var c *Controller
	end := time.Date(2025, 6, 1, 16, 0, 0, 0, time.UTC) // the hold lasts 4 real hours
	env.HoldRequested = func() bool {
		if c != nil && c.Frozen() {
			nowWhileFrozen = c.Now()
		}
		return f.real.Before(end)
	}
	env.Freeze = func() (bool, error) { froze++; return true, nil }
	env.Thaw = func() error { thawed++; nowAtThaw = c.Now(); return nil }
	c, _ = New(env, lab(9, 0), false)
	c.SleepUntil(lab(9, 30))
	if froze != 1 || thawed != 1 || c.Holds != 1 {
		t.Fatalf("froze %d thawed %d holds %d", froze, thawed, c.Holds)
	}
	if !nowWhileFrozen.Equal(lab(9, 0)) || !nowAtThaw.Equal(lab(9, 0)) {
		t.Fatalf("lab time while frozen %v, at thaw %v, want 09:00 both", nowWhileFrozen, nowAtThaw)
	}
	if c.Held < 4*time.Hour {
		t.Fatalf("held %v", c.Held)
	}
	if !c.Now().Equal(lab(9, 30)) {
		t.Fatalf("now %v", c.Now())
	}
	tr, _, _, _ := c.Offsets()
	if f.written[len(f.written)-1] != tr {
		t.Fatalf("file %v true %v", f.written[len(f.written)-1], tr)
	}
	// The program offset written at the thaw maps the real thaw instant to 09:00: never backwards.
	if got := end.Add(f.written[len(f.written)-1]); got.Before(lab(9, 0)) {
		t.Fatalf("program time after the thaw %v is before the freeze", got)
	}
	// H2: the lab service's running time is real running time plus the change in the written true offset.
	// Across the hold (4 real hours, service suspended) it must advance by exactly the lab time, 30 minutes.
	r0 := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	if mono := f.real.Sub(r0) + (f.trues[len(f.trues)-1] - f.trues[0]); mono != 30*time.Minute {
		t.Fatalf("running time across the hold %v, want 30m", mono)
	}
}

func TestHoldWaitsForIdleAndBacksOut(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	env := f.env(nil)
	f.obs = Observation{RcloneRunning: true}
	tries, holds, frozenCalls := 0, 0, 0
	var c *Controller
	env.HoldRequested = func() bool {
		if c.Frozen() {
			frozenCalls++
			return frozenCalls < 3
		}
		return holds == 0
	}
	env.Freeze = func() (bool, error) { tries++; return tries > 1, nil } // the first try backs out
	env.Thaw = func() error { holds++; return nil }
	c, _ = New(env, lab(1, 0), false)
	c.SleepUntil(lab(1, 0).Add(10 * time.Second)) // working: real speed, no hold attempted
	if tries != 0 {
		t.Fatalf("hold attempted while working: %d", tries)
	}
	f.obs = Observation{}
	c.SleepUntil(lab(2, 0))
	if tries != 2 || c.Holds != 1 {
		t.Fatalf("tries %d holds %d", tries, c.Holds)
	}
}

func TestHoldCutAtMax(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	env := f.env(nil)
	n := 0
	env.HoldRequested = func() bool { n++; return n < 100000 }
	env.Freeze = func() (bool, error) { return true, nil }
	env.Thaw = func() error { return nil }
	c, _ := New(env, lab(1, 0), false)
	c.MaxHold = time.Hour
	start := f.real
	c.SleepUntil(lab(1, 0).Add(time.Second))
	if c.Holds != 1 || f.real.Sub(start) > time.Hour+time.Minute {
		t.Fatalf("holds %d, real passed %v", c.Holds, f.real.Sub(start))
	}
}

func TestRebaseContinuesFromStop(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(f.env(nil), lab(7, 31), false)
	f.real = f.real.Add(3 * time.Hour) // a gap between chunks
	if err := c.Rebase(lab(7, 31), "resume after a clean stop"); err != nil {
		t.Fatal(err)
	}
	if !c.Now().Equal(lab(7, 31)) {
		t.Fatalf("now %v", c.Now())
	}
}
