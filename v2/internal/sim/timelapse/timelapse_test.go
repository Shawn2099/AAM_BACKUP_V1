//go:build sim

package timelapse

import (
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

var ist = buildinfo.IST()

func lab(h, m int, s ...int) time.Time {
	sec := 0
	if len(s) > 0 {
		sec = s[0]
	}
	return time.Date(2026, 12, 22, h, m, sec, 0, ist)
}

func TestDecide(t *testing.T) {
	real := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	pts := []Point{{At: lab(21, 30), What: "nas"}, {At: lab(23, 30), What: "cloud"}}
	cases := []struct {
		name      string
		now, till time.Time
		obs       Observation
		skip      bool
		to        time.Time
		reason    string
	}{
		{"idle day skips to five minutes before the point", lab(10, 0), lab(23, 59), Observation{}, true, lab(21, 25), "idle"},
		{"idle skip stops at until", lab(10, 0), lab(12, 0), Observation{}, true, lab(12, 0), "idle"},
		{"within five minutes before a point", lab(21, 26), lab(23, 0), Observation{}, false, time.Time{}, "near nas"},
		{"within five minutes after a point", lab(21, 34), lab(23, 0), Observation{}, false, time.Time{}, "near nas"},
		{"after the point and quiet: skip to the next", lab(21, 36), lab(23, 59), Observation{}, true, lab(23, 25), "idle"},
		{"working by trace", lab(22, 0), lab(23, 0), Observation{LastTrace: real.Add(-10 * time.Second)}, false, time.Time{}, "working: trace"},
		{"stale trace is not working", lab(22, 0), lab(23, 0), Observation{LastTrace: real.Add(-10 * time.Minute)}, true, lab(23, 0), "idle"},
		{"working by rclone", lab(22, 0), lab(23, 0), Observation{RcloneRunning: true}, false, time.Time{}, "working: rclone"},
		{"working by RUNNING row", lab(22, 0), lab(23, 0), Observation{RunningRow: true}, false, time.Time{}, "working: RUNNING"},
		{"already there", lab(22, 0), lab(21, 0), Observation{}, false, time.Time{}, "already"},
	}
	for _, c := range cases {
		d := Decide(c.now, real, c.till, pts, c.obs, DefaultNear, DefaultQuiet)
		if d.Skip != c.skip || (c.skip && !d.To.Equal(c.to)) || !strings.HasPrefix(d.Reason, c.reason) {
			t.Errorf("%s: got %+v", c.name, d)
		}
	}
}

func TestSchedulePointsWithSkew(t *testing.T) {
	from, to := lab(0, 0), lab(0, 0).AddDate(0, 0, 2)
	p := SchedulePoints(from, to, []string{"21:30", "23:30"}, "backup", 0)
	if len(p) != 4 || !p[0].At.Equal(lab(21, 30)) || !p[3].At.Equal(lab(23, 30).AddDate(0, 0, 1)) {
		t.Fatalf("points: %+v", p)
	}
	// A program clock 10 minutes fast starts its 21:30 work at lab 21:20.
	p = SchedulePoints(from, to, []string{"21:30"}, "backup", 10*time.Minute)
	if len(p) != 2 || !p[0].At.Equal(lab(21, 20)) {
		t.Fatalf("skewed points: %+v", p)
	}
}

// fakeEnv is a fake real clock: Sleep advances it.
type fakeEnv struct {
	real    time.Time
	written []time.Duration
	obs     Observation
	sleeps  time.Duration
}

func (f *fakeEnv) env(points []Point) Env {
	return Env{
		RealNow:     func() time.Time { return f.real },
		Sleep:       func(d time.Duration) { f.real = f.real.Add(d); f.sleeps += d },
		WriteOffset: func(d time.Duration) error { f.written = append(f.written, d); return nil },
		Observe:     func() Observation { return f.obs },
		Points: func(a, b time.Time) []Point {
			var out []Point
			for _, p := range points {
				if !p.At.Before(a) && p.At.Before(b) {
					out = append(out, p)
				}
			}
			return out
		},
	}
}

func TestControllerSkipsIdleAndRunsNearPoints(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	pts := []Point{{At: lab(21, 30), What: "nas"}}
	c, err := New(f.env(pts), lab(9, 0), false)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Now().Equal(lab(9, 0)) {
		t.Fatalf("lab now %v", c.Now())
	}
	c.SleepUntil(lab(22, 0))
	if !c.Now().Equal(lab(22, 0)) {
		t.Fatalf("lab now %v", c.Now())
	}
	// Real time spent: only the ten minutes around the point (21:25 .. 21:35), then a skip to 22:00.
	if f.sleeps != 10*time.Minute {
		t.Fatalf("real time slept %v, want 10m", f.sleeps)
	}
	if c.Skipped != 13*time.Hour-10*time.Minute {
		t.Fatalf("skipped %v", c.Skipped)
	}
	// The offset file always holds the program offset, which equals the true offset with no skew.
	tr, _, _, _ := c.Offsets()
	if f.written[len(f.written)-1] != tr {
		t.Fatalf("file %v, true %v", f.written[len(f.written)-1], tr)
	}
}

func TestControllerWorkingHoldsRealSpeed(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(f.env(nil), lab(1, 0), false)
	f.obs = Observation{RcloneRunning: true}
	done := make(chan struct{})
	go func() { c.SleepUntil(lab(1, 1)); close(done) }()
	<-done
	if f.sleeps != time.Minute {
		t.Fatalf("while working the minute must pass in real time, slept %v", f.sleeps)
	}
}

func TestClockEvents(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(f.env(nil), lab(9, 0), false)
	if err := c.Jump(30 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := c.ProgramNow().Sub(c.Now()); got != 30*24*time.Hour {
		t.Fatalf("jump: program-lab %v", got)
	}
	if !c.Now().Equal(lab(9, 0)) {
		t.Fatal("a clock event moved the true lab date")
	}
	_ = c.Fix()
	if c.Skew() != 0 {
		t.Fatal("fix left a skew")
	}
	_ = c.Drift(3 * time.Minute)
	c.SleepUntil(lab(9, 0).AddDate(0, 0, 2))
	if s := c.Skew(); s < 5*time.Minute+59*time.Second || s > 6*time.Minute+time.Second {
		t.Fatalf("drift of 3m/day over two days: skew %v", s)
	}
	cmos := time.Date(2019, 1, 1, 0, 0, 0, 0, ist)
	_ = c.SetProgramDate(cmos)
	if d := c.ProgramNow().Sub(cmos); d < 0 || d > time.Second {
		t.Fatalf("cmos: program now %v", c.ProgramNow())
	}
	last := f.written[len(f.written)-1]
	tr, sk, _, _ := c.Offsets()
	if last != (tr + sk).Truncate(time.Second) {
		t.Fatalf("file %v != true+skew %v", last, tr+sk)
	}
}

func TestRealTimeDoesNothing(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(f.env([]Point{{At: f.real.Add(time.Hour)}}), time.Time{}, true)
	c.SleepUntil(f.real.Add(3 * time.Hour))
	if c.Skipped != 0 || f.sleeps != 3*time.Hour {
		t.Fatalf("real-time lane skipped %v, slept %v", c.Skipped, f.sleeps)
	}
	for _, w := range f.written {
		if w != 0 {
			t.Fatal("real-time lane wrote a non-zero offset")
		}
	}
	if err := c.Jump(time.Hour); err == nil {
		t.Fatal("clock event accepted in a real-time lane")
	}
}

func TestProgramToLab(t *testing.T) {
	r0 := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	h := []HistoryEntry{
		{Real: r0, TrueOffset: time.Hour, ProgOffset: time.Hour},
		{Real: r0.Add(10 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5 * time.Hour},
		{Real: r0.Add(20 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5*time.Hour + 30*24*time.Hour},
	}
	// A record written 5 minutes in (program time r0+5m+1h) is lab r0+5m+1h.
	if l, ok := ProgramToLab(h, r0.Add(5*time.Minute+time.Hour)); !ok || !l.Equal(r0.Add(5*time.Minute+time.Hour)) {
		t.Fatalf("segment 0: %v %v", l, ok)
	}
	// After the jump the program is 30 days ahead; the lab time is 30 days earlier.
	p := r0.Add(25*time.Minute + 5*time.Hour + 30*24*time.Hour)
	if l, ok := ProgramToLab(h, p); !ok || !l.Equal(r0.Add(25*time.Minute+5*time.Hour)) {
		t.Fatalf("after jump: %v %v", l, ok)
	}
}

// Inert points (a destination damaged in the afternoon, a mail server going down before the night) get no
// real-speed window: a skip stops exactly at them and goes on; kept points keep their lead and after margins.
func TestDecideInertAndKeptPoints(t *testing.T) {
	real := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lead, after := 65*time.Second, 20*time.Second
	kept := Point{At: lab(23, 0), What: "schedule 23:00"}
	inert := Point{At: lab(15, 0), What: "nas damage", Inert: true}
	late := Point{At: lab(22, 59, 30), What: "mail down", Inert: true} // inside the kept point's lead
	pts := []Point{kept, inert, late}
	cases := []struct {
		name   string
		now    time.Time
		obs    Observation
		skip   bool
		to     time.Time
		reason string
	}{
		{"skip stops exactly at an inert point (no lead)", lab(10, 0), Observation{}, true, lab(15, 0), "idle"},
		{"at the inert point: skip on to the kept point's lead", lab(15, 0), Observation{}, true, lab(23, 0).Add(-lead), "idle"},
		{"just before the inert point: no real speed", lab(14, 59), Observation{}, true, lab(15, 0), "idle"},
		{"just after the inert point: no after margin", lab(15, 0, 10), Observation{}, true, lab(23, 0).Add(-lead), "idle"},
		{"inside the kept lead: real speed (the inert point there changes nothing)", lab(22, 59), Observation{}, false, time.Time{}, "near schedule"},
		{"inside the kept after margin: real speed", lab(23, 0, 15), Observation{}, false, time.Time{}, "near schedule"},
		{"after the kept after margin, quiet: skip to until", lab(23, 0, 30), Observation{}, true, lab(23, 59), "idle"},
		{"working at an inert point: real speed", lab(15, 0), Observation{RcloneRunning: true}, false, time.Time{}, "working"},
	}
	for _, c := range cases {
		d := DecideLA(c.now, real, lab(23, 59), pts, c.obs, lead, after, DefaultQuiet)
		if d.Skip != c.skip || (c.skip && !d.To.Equal(c.to)) || !strings.HasPrefix(d.Reason, c.reason) {
			t.Errorf("%s: got %+v", c.name, d)
		}
	}
	// The same points without the flag: each holds real speed around it (the old behaviour).
	old := []Point{kept, {At: inert.At, What: inert.What}}
	for _, now := range []time.Time{lab(14, 59, 30), lab(15, 0, 10)} {
		if d := DecideLA(now, real, lab(23, 59), old, Observation{}, lead, after, DefaultQuiet); d.Skip {
			t.Errorf("kept point at 15:00, now %s: got %+v", now.Format("15:04:05"), d)
		}
	}
}

func TestControllerInertPointsCostNoRealTime(t *testing.T) {
	const lead, after = 65 * time.Second, 20 * time.Second
	for _, tc := range []struct {
		name  string
		inert bool
		want  time.Duration // real time slept
	}{
		{"inert: only the schedule window", true, lead + after},
		{"kept: one window more", false, 2 * (lead + after)},
	} {
		f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
		pts := []Point{{At: lab(15, 0), What: "cloud object_changed", Inert: tc.inert}, {At: lab(23, 0), What: "schedule 23:00"}}
		c, err := New(f.env(pts), lab(9, 0), false)
		if err != nil {
			t.Fatal(err)
		}
		c.Near, c.After, c.Poll = lead, after, time.Second
		// The harness stops at the event's lab time, applies it, then waits on.
		c.SleepUntil(lab(15, 0))
		if !c.Now().Equal(lab(15, 0)) {
			t.Fatalf("%s: lab now %v, want 15:00 exactly", tc.name, c.Now())
		}
		c.SleepUntil(lab(23, 30))
		if f.sleeps != tc.want {
			t.Errorf("%s: real time slept %v, want %v", tc.name, f.sleeps, tc.want)
		}
		if !c.Now().Equal(lab(23, 30)) {
			t.Errorf("%s: lab now %v", tc.name, c.Now())
		}
	}
}

func TestRestoreKeepsHistory(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(f.env(nil), lab(9, 0), false)
	_ = c.Jump(24 * time.Hour)
	tr, sk, dr, df := c.Offsets()
	r, err := Restore(f.env(nil), tr, sk, dr, df, false, c.History())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.History()) != len(c.History())+1 || r.Skew() != 24*time.Hour || !r.Now().Equal(c.Now()) {
		t.Fatalf("restored: history %d (was %d), skew %v", len(r.History()), len(c.History()), r.Skew())
	}
}
