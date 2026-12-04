//go:build sim

package timelapse

import (
	"path/filepath"
	"testing"
	"time"

	labbuild "aam/internal/lab"
	"aam/internal/sim/labfile"
)

// TestH2OffsetsWriterAndReader drives the real path of H2: the controller writes the offset file through
// labfile.WriteOffsets (as cmd/aamsim does), and the lab build's reader (lab.Settings, as the lab service
// does) turns it into Now and Mono. A skip of N lab hours advances Mono by N hours; a clock event (jump +30d,
// back -2d) and a fix move Now and leave Mono alone.
func TestH2OffsetsWriterAndReader(t *testing.T) {
	off := filepath.Join(t.TempDir(), "clock_offset.txt")
	env := Env{
		RealNow:     time.Now,
		Sleep:       time.Sleep,
		WriteOffset: func(d, tr time.Duration) error { return labfile.WriteOffsets(off, d, tr) },
		Observe:     func() Observation { return Observation{} }, // idle: every wait is skipped
	}
	start := time.Date(2026, 4, 1, 9, 0, 0, 0, ist)
	c, err := New(env, start, false)
	if err != nil {
		t.Fatal(err)
	}
	s := &labbuild.Settings{ClockOffsetFile: off}
	mono := s.MonoFunc()
	settle := func() { time.Sleep(150 * time.Millisecond) } // past the reader's 100 ms cache
	near := func(what string, got, want time.Duration) {
		t.Helper()
		if got < want-time.Second || got > want+time.Second {
			t.Fatalf("%s: %v, want %v (+-1s)", what, got, want)
		}
	}
	m0, n0 := mono(), s.Now()
	// New truncates the offset to whole seconds, so compare with the controller's program date, not start.
	near("program date at start", n0.Sub(c.ProgramNow()), 0)

	// Skip 10 lab hours.
	c.SleepUntil(start.Add(10 * time.Hour))
	if c.Skipped < 10*time.Hour-2*time.Second { // less the truncation residue of New and the real time spent
		t.Fatalf("the controller did not skip: %v", c.Skipped)
	}
	settle()
	near("Now after a 10 h skip", s.Now().Sub(n0), 10*time.Hour)
	near("Mono after a 10 h skip", mono()-m0, 10*time.Hour)

	const day = 24 * time.Hour
	for _, j := range []time.Duration{30 * day, -2 * day} {
		m1, n1 := mono(), s.Now()
		if err := c.Jump(j); err != nil {
			t.Fatal(err)
		}
		settle()
		near("Now after jump "+j.String(), s.Now().Sub(n1), j)
		near("Mono after jump "+j.String(), mono()-m1, 0)
		o, err := labfile.ReadOffsets(off)
		if err != nil || !o.HasTrue || o.Program-o.True != j {
			t.Fatalf("offset file after jump %v: %+v %v", j, o, err)
		}
		m2, n2 := mono(), s.Now()
		if err := c.Fix(); err != nil {
			t.Fatal(err)
		}
		settle()
		near("Now after fix", s.Now().Sub(n2), -j)
		near("Mono after fix", mono()-m2, 0)
	}
	// Over the whole test Mono advanced by the skip plus the real time, never by a clock event.
	near("Mono in total", mono()-m0, c.Now().Sub(start))
}
