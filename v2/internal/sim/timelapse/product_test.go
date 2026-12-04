//go:build sim

package timelapse

import (
	"strings"
	"testing"
	"time"
)

// TestPointKinds: one table row per new kind of real-speed point (H1). Each kind comes in as a program-time
// timer or a job spec and must give a lab-time point, shifted by the program clock's skew, kept only inside
// [from, to).
func TestPointKinds(t *testing.T) {
	from, to := lab(0, 0), lab(0, 0).AddDate(0, 0, 1)
	cases := []struct {
		name  string
		timer Timer
		skew  time.Duration
		want  time.Time // zero: no point
	}{
		{"retry not_before (end + 30 min)", Timer{At: lab(23, 31), What: "backup nas not_before"}, 0, lab(23, 31)},
		{"06:00 stop of a waiting row (deadline_at)", Timer{At: lab(6, 0), What: "backup nas deadline"}, 0, lab(6, 0)},
		{"held mail release (held_until + 1 s)", Timer{At: lab(1, 31).Add(time.Second), What: "held mail released"}, 0, lab(1, 31).Add(time.Second)},
		{"failed mail resend (attempt + 30 min)", Timer{At: lab(21, 30), What: "mail resent"}, 0, lab(21, 30)},
		{"critical reminder (last mail + 7 days)", Timer{At: lab(9, 0), What: "reminder"}, 0, lab(9, 0)},
		{"program clock 30 days ahead: a retry it stamped acts at lab time - skew", Timer{At: lab(23, 31).AddDate(0, 0, 30), What: "retry"}, 30 * 24 * time.Hour, lab(23, 31)},
		{"program clock 10 min fast", Timer{At: lab(5, 0), What: "x"}, 10 * time.Minute, lab(4, 50)},
		{"outside the range", Timer{At: lab(5, 0).AddDate(0, 0, 2), What: "x"}, 0, time.Time{}},
		{"zero time is no timer", Timer{What: "x"}, 0, time.Time{}},
	}
	for _, c := range cases {
		got := TimerPoints([]Timer{c.timer}, from, to, c.skew)
		if c.want.IsZero() {
			if len(got) != 0 {
				t.Errorf("%s: got %+v, want none", c.name, got)
			}
			continue
		}
		if len(got) != 1 || !got[0].At.Equal(c.want) || got[0].What != c.timer.What {
			t.Errorf("%s: got %+v, want %v", c.name, got, c.want)
		}
	}
}

// TestJobPoints: the program's light jobs from their specs (sched.Jobs gives the specs in the harness).
// 2026-12-22 is a Tuesday; 2026-12-28 a Monday; 2027-01-01 the 1st.
func TestJobPoints(t *testing.T) {
	jobs := []Job{{"maintenance", "daily 05:00"}, {"weekly_report", "weekly mon 08:00"}, {"monthly_report", "monthly 1 08:00"}}
	cases := []struct {
		name     string
		from, to time.Time
		skew     time.Duration
		want     []time.Time
	}{
		{"one Tuesday: maintenance only", lab(0, 0), lab(0, 0).AddDate(0, 0, 1), 0, []time.Time{lab(5, 0)}},
		{"a point at from is kept", lab(5, 0), lab(6, 0), 0, []time.Time{lab(5, 0)}},
		{"Monday: maintenance and the weekly report", lab(0, 0).AddDate(0, 0, 6), lab(0, 0).AddDate(0, 0, 7), 0,
			[]time.Time{lab(5, 0).AddDate(0, 0, 6), lab(8, 0).AddDate(0, 0, 6)}},
		{"the 1st: maintenance and the monthly report", lab(0, 0).AddDate(0, 0, 10), lab(0, 0).AddDate(0, 0, 11), 0,
			[]time.Time{lab(5, 0).AddDate(0, 0, 10), lab(8, 0).AddDate(0, 0, 10)}},
		{"program clock 1 h fast: 05:00 program is 04:00 lab", lab(0, 0), lab(0, 0).AddDate(0, 0, 1), time.Hour, []time.Time{lab(4, 0)}},
	}
	for _, c := range cases {
		got, errs := JobPoints(jobs, c.from, c.to, c.skew)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", c.name, errs)
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: got %+v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if !got[i].At.Equal(c.want[i]) {
				t.Errorf("%s: point %d at %v, want %v", c.name, i, got[i].At, c.want[i])
			}
		}
	}
	// The startup grace: a service process started at lab 23:01 is in grace (sched.StartupGrace, lab wall time)
	// until 23:04; the point holds real speed until a tick after it (heartbeat at or after 23:04).
	g := GracePoint(lab(23, 1), 3*time.Minute)
	if !g.At.Equal(lab(23, 4)) || !strings.Contains(g.What, "startup grace") {
		t.Fatalf("grace point %+v", g)
	}
	seen := &Seen{Heartbeat: labs(23, 4, 30), TickDone: labs(23, 3, 30)}
	if !seen.Waiting(g, labs(23, 4, 40)) {
		t.Fatal("a tick during the grace must not close the grace point")
	}
	if (&Seen{Heartbeat: labs(23, 5, 30), TickDone: labs(23, 4, 30)}).Waiting(g, labs(23, 5, 40)) {
		t.Fatal("the first tick after the grace, once returned, closes it")
	}
	if _, errs := JobPoints([]Job{{"bad", "every full moon"}}, lab(0, 0), lab(1, 0), 0); len(errs) != 1 {
		t.Fatal("an unreadable spec must be reported")
	}
}

// TestObservedWindow: with Seen set (product lanes) a passed point holds real speed until a tick that saw it
// has returned (TickDone at or after it), and new working signals (runnable row, pending pass) hold it too.
func TestObservedWindow(t *testing.T) {
	real := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	pts := []Point{{At: lab(23, 0), What: "schedule 23:00"}, {At: lab(5, 0).AddDate(0, 0, 1), What: "maintenance"}}
	lead := 65 * time.Second
	cases := []struct {
		name   string
		now    time.Time
		obs    Observation
		skip   bool
		to     time.Time
		reason string
	}{
		{"before the lead: skip to the lead", lab(22, 0), Observation{Seen: &Seen{}}, true, lab(23, 0).Add(-lead), "idle"},
		{"inside the lead", labs(22, 59, 30), Observation{Seen: &Seen{}}, false, time.Time{}, "near schedule"},
		{"point passed, no heartbeat since: wait", lab(23, 1), Observation{Seen: &Seen{Heartbeat: labs(22, 59, 50)}}, false, time.Time{}, "waiting for the program to see schedule"},
		// L20b day 5: the tick that saw the point wrote its heartbeat first and was still queueing its job (no
		// row in the database yet); a skip here landed inside the maintenance clock check.
		{"heartbeat at the point, its tick not returned: wait", labs(23, 0, 21), Observation{Seen: &Seen{Heartbeat: labs(23, 0, 20), TickDone: labs(22, 59, 20)}}, false, time.Time{}, "waiting for the program to see schedule"},
		{"tick at the point returned: window closed", labs(23, 1, 21), Observation{Seen: &Seen{Heartbeat: labs(23, 1, 20), TickDone: labs(23, 0, 20)}}, true, lab(5, 0).AddDate(0, 0, 1).Add(-lead), "idle"},
		{"window closed but a row is runnable", lab(23, 1), Observation{RunnableRow: true, Seen: &Seen{Heartbeat: labs(23, 1, 20), TickDone: labs(23, 0, 20)}}, false, time.Time{}, "working: runnable"},
		{"window closed but a row is RUNNING", lab(23, 1), Observation{RunningRow: true, Seen: &Seen{Heartbeat: labs(23, 1, 20), TickDone: labs(23, 0, 20)}}, false, time.Time{}, "working: RUNNING"},
		{"watchdog pass pending", lab(23, 1), Observation{PassPending: "after schedule", Seen: &Seen{Heartbeat: labs(23, 1, 20), TickDone: labs(23, 0, 20)}}, false, time.Time{}, "working: watchdog pass due"},
		{"server off: a passed point does not hold", lab(23, 1), Observation{Seen: &Seen{ServerOff: true}}, true, lab(5, 0).AddDate(0, 0, 1).Add(-lead), "idle"},
		{"no heartbeat for MaxOpen: the window is cut", lab(23, 0).Add(DefaultMaxOpen), Observation{Seen: &Seen{Heartbeat: lab(22, 59)}}, true, lab(5, 0).AddDate(0, 0, 1).Add(-lead), "idle"},
		{"no Seen (dry run): the fixed after margin", lab(23, 1), Observation{}, true, lab(5, 0).AddDate(0, 0, 1).Add(-lead), "idle"},
	}
	for _, c := range cases {
		d := DecideLA(c.now, real, lab(9, 0).AddDate(0, 0, 1), pts, c.obs, lead, 20*time.Second, DefaultQuiet)
		if d.Skip != c.skip || (c.skip && !d.To.Equal(c.to)) || !strings.HasPrefix(d.Reason, c.reason) {
			t.Errorf("%s: got %+v", c.name, d)
		}
	}
	// The cut is reported for the log.
	if d := DecideLA(lab(23, 0).Add(DefaultMaxOpen), real, lab(9, 0).AddDate(0, 0, 1), pts, Observation{Seen: &Seen{Heartbeat: lab(22, 59)}}, lead, 0, DefaultQuiet); d.Cut == "" {
		t.Errorf("cut window not reported: %+v", d)
	}
}

func TestLabAtAndArrived(t *testing.T) {
	r0 := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	h := []HistoryEntry{
		{Real: r0, TrueOffset: time.Hour, ProgOffset: time.Hour, Why: "start"},
		{Real: r0.Add(10 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5 * time.Hour, Why: "skip"},
		{Real: r0.Add(20 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5*time.Hour + 2*time.Second, Why: "drift"},
	}
	if l, ok := LabAt(h, r0.Add(5*time.Minute)); !ok || !l.Equal(r0.Add(5*time.Minute+time.Hour)) {
		t.Fatalf("LabAt segment 0: %v %v", l, ok)
	}
	if l, ok := LabAt(h, r0.Add(15*time.Minute)); !ok || !l.Equal(r0.Add(15*time.Minute+5*time.Hour)) {
		t.Fatalf("LabAt segment 1: %v %v", l, ok)
	}
	if _, ok := LabAt(h, r0.Add(-time.Minute)); ok {
		t.Fatal("LabAt before the history")
	}
	// A drift write is not an arrival; the skip is.
	if a := Arrived(h); !a.Equal(r0.Add(10 * time.Minute)) {
		t.Fatalf("Arrived %v", a)
	}
	// A clock event (program offset alone moves 30 days) is an arrival.
	h = append(h, HistoryEntry{Real: r0.Add(30 * time.Minute), TrueOffset: 5 * time.Hour, ProgOffset: 5*time.Hour + 30*24*time.Hour, Why: "clock jump"})
	if a := Arrived(h); !a.Equal(r0.Add(30 * time.Minute)) {
		t.Fatalf("Arrived after a jump %v", a)
	}
}

// TestRetryAt30MinRunsAtRealSpeed: a run ends at 23:01 and the program queues its retry for 23:31
// (runner/terminal.go: end + 30 min). The retry's not_before is a point: the clock must arrive at it at real
// speed and stay there until the program has ticked past it, instead of skipping to the next morning (H1, rows
// 19, 23, 27, 31 of stage 1).
func TestRetryAt30MinRunsAtRealSpeed(t *testing.T) {
	f := &fakeEnv{real: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	retry := Timer{At: lab(23, 31), What: "backup nas not_before"}
	var c *Controller
	var realAtRetry time.Duration
	hbEvery := time.Minute // the program's tick writes a heartbeat once a real minute
	var lastHB time.Time
	var ticks Ticks
	env := f.env(nil)
	env.Points = func(a, b time.Time) []Point { return TimerPoints([]Timer{retry}, a, b, 0) }
	env.Observe = func() Observation {
		now := c.Now()
		if lastHB.IsZero() || now.Sub(lastHB) >= hbEvery {
			lastHB = now
		}
		if realAtRetry == 0 && !now.Before(retry.At) {
			realAtRetry = f.sleeps
		}
		ticks.See(lastHB)
		return Observation{Seen: &Seen{Heartbeat: ticks.Last, TickDone: ticks.Done}}
	}
	var err error
	c, err = New(env, lab(23, 2), false)
	if err != nil {
		t.Fatal(err)
	}
	c.Near = 65 * time.Second
	c.SleepUntil(lab(7, 0).AddDate(0, 0, 1))
	// Skipped to 23:29:55, then real speed through 23:31 until the tick that saw 23:31 has returned (the next
	// heartbeat after it).
	if realAtRetry == 0 || realAtRetry > c.Near+2*time.Second {
		t.Fatalf("the retry time was not reached at real speed: %v real before it", realAtRetry)
	}
	if f.sleeps < c.Near+time.Minute || f.sleeps > c.Near+3*time.Minute {
		t.Fatalf("real time %v, want the lead plus two or three ticks", f.sleeps)
	}
	if !c.Now().Equal(lab(7, 0).AddDate(0, 0, 1)) {
		t.Fatalf("lab now %v", c.Now())
	}
}

// labs is lab with seconds.
func labs(h, m, s int) time.Time { return time.Date(2026, 12, 22, h, m, s, 0, ist) }
