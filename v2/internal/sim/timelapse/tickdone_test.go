//go:build sim

package timelapse

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"aam/internal/clockcheck"
	labbuild "aam/internal/lab"
	"aam/internal/sim/labfile"
)

// TestSkipNotInsideTheTickThatSawThePoint reproduces the false clock verdict of lane L20b, lab day 5
// (2026-12-08), at the seam: the controller writes the offset file, the lab build reads it (lab.Settings, as
// the lab service does), and the product's own internet-time measurement (clockcheck, as clockwatch calls it)
// asks a stand-in internet time server that answers the true lab time.
//
// Evidence: the tick at lab 05:00:37.996 queued maintenance (real 14:50:35.996); the harness wrote "skip to
// 06:58:30" at real 14:50:36.135; maintenance's clock step had taken its time (05:00:38) before the skip and got
// the server's Date after it: "clock" SKEWED internet_far_off skew_s -7072, CLK-03 mailed, maintenance FAILED.
// The window of the 05:00 point had closed on the heartbeat the same tick writes first (core/sched Tick step
// 1), before it queued the row, so the harness saw no row and judged the program idle.
func TestSkipNotInsideTheTickThatSawThePoint(t *testing.T) {
	off := filepath.Join(t.TempDir(), "clock_offset.txt")
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, ist)
	at := func(h, m, s int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second) }
	pts := []Point{{At: at(5, 0, 0), What: "maintenance daily 05:00"}, {At: at(7, 0, 0), What: "watchdog morning check 07:00"}}

	// The harness has seen the tick before the point (04:59:38) and the tick at the point (05:00:37), which
	// wrote its heartbeat first and is still queueing maintenance: the database shows no row yet.
	var ticks Ticks
	ticks.See(at(4, 59, 38))
	ticks.See(at(5, 0, 37))

	stops := 0
	env := Env{
		RealNow:     time.Now,
		Sleep:       time.Sleep,
		WriteOffset: func(d, tr time.Duration) error { return labfile.WriteOffsets(off, d, tr) },
		Observe: func() Observation {
			return Observation{Seen: &Seen{Heartbeat: ticks.Last, TickDone: ticks.Done}}
		},
		Points: func(from, to time.Time) []Point {
			var out []Point
			for _, p := range pts {
				if !p.At.Before(from) && p.At.Before(to) {
					out = append(out, p)
				}
			}
			return out
		},
		Stop: func() bool { stops++; return stops > 1 }, // one decision of the controller, then return
	}
	c, err := New(env, at(5, 0, 38), false)
	if err != nil {
		t.Fatal(err)
	}
	c.Near, c.Poll = 90*time.Second, 10*time.Millisecond

	// Internet time: the lab's stand-in answers the true lab time.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", c.Now().UTC().Format(http.TimeFormat))
	}))
	defer srv.Close()

	s := &labbuild.Settings{ClockOffsetFile: off}
	// Maintenance's clock step takes the program's time ...
	realAtNow := time.Now()
	now := s.Now()
	// ... the harness decides once ...
	c.SleepUntil(at(7, 30, 0))
	time.Sleep(150 * time.Millisecond) // past the lab reader's 100 ms cache	// ... and the step asks internet time. Measure counts only the real time from its own start, so the real
	// time since now was taken (the decision, the cache wait, and any wait for the CPU under a loaded parallel
	// run) would show as a clock offset of that size. pre takes it out: what is left is the Date header's
	// whole seconds, and a skip inside the window would still show as hours.
	pre := time.Since(realAtNow)
	m := clockcheck.NewWithServer(srv.URL, nil, nil).Measure(context.Background(), now)
	if m.Err != "" {
		t.Fatalf("measure: %s", m.Err)
	}
	if off := m.Offset + pre; off < -2*time.Second || off > 2*time.Second {
		t.Fatalf("the clock check measured %v against internet time with no clock event (skipped %v while the tick that saw 05:00 was still at work)", m.Offset.Round(time.Second), c.Skipped)
	}
	if c.Skipped != 0 {
		t.Fatalf("skipped %v before the tick that saw the point returned", c.Skipped)
	}

	// Once the next tick's heartbeat shows the 05:00:37 tick returned, the window closes and the controller
	// skips towards 07:00 (rows the tick queued are then in the database and hold real speed themselves).
	ticks.See(at(5, 1, 37))
	stops = 0
	c.SleepUntil(at(7, 30, 0))
	if c.Skipped == 0 {
		t.Fatal("the window did not close after the tick that saw the point returned")
	}
}

// TestTicks: a newer heartbeat marks the previous one's tick as returned; repeats, older and zero readings
// change nothing.
func TestTicks(t *testing.T) {
	var k Ticks
	a, b := labs(5, 0, 37), labs(5, 1, 37)
	if !k.See(a) || !k.Done.IsZero() || !k.Last.Equal(a) {
		t.Fatalf("first heartbeat: %+v", k)
	}
	if k.See(a) || k.See(labs(4, 0, 0)) || k.See(time.Time{}) || !k.Done.IsZero() {
		t.Fatalf("repeat, older or zero heartbeat changed the state: %+v", k)
	}
	if !k.See(b) || !k.Done.Equal(a) || !k.Last.Equal(b) {
		t.Fatalf("second heartbeat: %+v", k)
	}
}
