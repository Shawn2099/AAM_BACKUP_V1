//go:build sim

package timelapse

import (
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

var ist = buildinfo.IST()

func lab(h, m int) time.Time { return time.Date(2026, 12, 22, h, m, 0, 0, ist) }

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
	written []time.Duration // program offsets written
	trues   []time.Duration // true offsets written with them
	obs     Observation
	sleeps  time.Duration
}

func (f *fakeEnv) env(points []Point) Env {
	return Env{
		RealNow: func() time.Time { return f.real },
		Sleep:   func(d time.Duration) { f.real = f.real.Add(d); f.sleeps += d },
		WriteOffset: func(d, tr time.Duration) error {
			f.written, f.trues = append(f.written, d), append(f.trues, tr)
			return nil
		},
		Observe: func() Observation { return f.obs },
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

// TestOffsetFileCarriesTrueOffset (H2): every write carries the true offset with the program offset. A skip
// moves both by the same amount; a clock event (jump, cmos, drift) and a fix move only the program offset.
func TestOffsetFileCarriesTrueOffset(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(f.env(nil), lab(9, 0), false)
	last := func() (prog, tr time.Duration) { return f.written[len(f.written)-1], f.trues[len(f.trues)-1] }
	p0, t0 := last()
	if p0 != t0 {
		t.Fatalf("start: program %v true %v", p0, t0)
	}
	c.SleepUntil(lab(19, 0))
	p1, t1 := last()
	if t1-t0 != 10*time.Hour || p1-p0 != 10*time.Hour {
		t.Fatalf("skip of 10 h moved program %v true %v", p1-p0, t1-t0)
	}
	for _, j := range []time.Duration{30 * 24 * time.Hour, -2 * 24 * time.Hour} {
		_ = c.Jump(j)
		p, tr := last()
		if tr != t1 || p != t1+j {
			t.Fatalf("jump %v: program %v true %v (true before %v)", j, p, tr, t1)
		}
		_ = c.Fix()
		if p, tr = last(); tr != t1 || p != t1 {
			t.Fatalf("fix after %v: program %v true %v", j, p, tr)
		}
	}
	_ = c.SetProgramDate(time.Date(2019, 1, 1, 0, 0, 0, 0, ist))
	if _, tr := last(); tr != t1 {
		t.Fatalf("cmos moved the true offset: %v", tr)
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

// A program time inside a skip (never lived, e.g. a row's 06:00 deadline) is still on the lab timeline: the skew
// is the same on both sides. Inside a clock event's change of skew it is not.
func TestProgramToLabInsideSkip(t *testing.T) {
	r0 := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	h := []HistoryEntry{
		{Real: r0, TrueOffset: time.Hour, ProgOffset: time.Hour},
		{Real: r0.Add(10 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5 * time.Hour},
		{Real: r0.Add(20 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5*time.Hour + 30*24*time.Hour},
	}
	// The skip at r0+10m jumped the lab from r0+1h10m to r0+5h10m: lab r0+3h was never lived.
	in := r0.Add(3 * time.Hour)
	if l, ok := ProgramToLab(h, in); !ok || !l.Equal(in) {
		t.Fatalf("inside the skip: %v %v", l, ok)
	}
	// The clock jump at r0+20m: a program time between the two sides is not explained.
	if l, ok := ProgramToLab(h, r0.Add(5*time.Hour+20*time.Minute+15*24*time.Hour)); ok {
		t.Fatalf("inside a clock jump mapped to %v", l)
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
