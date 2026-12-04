//go:build sim

package timelapse

import (
	"fmt"
	"sort"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/schedule"
)

// The program's own timers (H1, docs/reviews/2026-12-04_stage1_fixplan_review.md). The product acts on its
// own at times it stores itself: a retry's not_before, a held mail's release, the resend of a mail that did not
// go out, the critical reminder, the end of the night window, its light jobs, the end of its startup grace.
// Each is a real-speed point, so a skip never jumps over one. The values are read by the harness from the
// lab database (internal/sim/labdb); this file only turns them into lab-time points.

// Timer is one program-time instant at which the program does something on its own.
type Timer struct {
	At   time.Time // program time (the program's own clock, as stored in its database)
	What string
}

// TimerPoints converts program-time timers to lab-time points in [from, to). skew is the program clock's
// error now (program = lab + skew): the program acts when its own clock reaches the stored time, which is
// lab time At - skew, whatever clock wrote the value.
func TimerPoints(ts []Timer, from, to time.Time, skew time.Duration) []Point {
	var out []Point
	for _, t := range ts {
		if t.At.IsZero() {
			continue
		}
		at := t.At.Add(-skew)
		if !at.Before(from) && at.Before(to) {
			out = append(out, Point{At: at, What: t.What})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// Job is one scheduled program job by its schedule spec ("daily 05:00", "weekly mon 08:00", "monthly 1 08:00").
type Job struct {
	Name string
	Spec string
}

// JobPoints returns the lab-time points in [from, to) at which the program's own job schedule (in program
// time, skew = program - lab) comes due. Specs that do not parse are returned as errors and skipped.
func JobPoints(jobs []Job, from, to time.Time, skew time.Duration) ([]Point, []error) {
	var out []Point
	var errs []error
	pf, pt := from.Add(skew), to.Add(skew)
	for _, j := range jobs {
		sp, err := schedule.Parse(j.Spec)
		if err != nil {
			errs = append(errs, fmt.Errorf("job %s: %w", j.Name, err))
			continue
		}
		// Next is strictly after its argument; start one second before from so a point at from is kept.
		for at := schedule.Next(sp, pf.Add(-time.Second)); !at.IsZero() && at.Before(pt); at = schedule.Next(sp, at) {
			if !at.Before(pf) {
				out = append(out, Point{At: at.Add(-skew), What: j.Name + " " + j.Spec})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, errs
}

// LabAt converts a real time to the lab time it was then, from the offset history (the true offset in force
// at real). It returns false before the first entry.
func LabAt(h []HistoryEntry, real time.Time) (time.Time, bool) {
	for i := len(h) - 1; i >= 0; i-- {
		if !h[i].Real.After(real) {
			return real.Add(h[i].TrueOffset), true
		}
	}
	return time.Time{}, false
}

// ClockMoveMin is the smallest change of the program offset alone that counts as a move of the program's
// clock in Arrived (a drift writes the file by seconds; a clock event moves it by minutes or more).
const ClockMoveMin = time.Minute

// Arrived returns the real time of the newest offset change that moved a clock under the program: a skip, a
// hold's end, a rebase (the true offset changed) or a clock event (the program offset alone moved by at least
// ClockMoveMin). A heartbeat older than that was written before the move: it says nothing about whether the
// program is alive now, only that it has not ticked since (H3).
func Arrived(h []HistoryEntry) time.Time {
	for i := len(h) - 1; i >= 1; i-- {
		dt := h[i].TrueOffset - h[i-1].TrueOffset
		dp := h[i].ProgOffset - h[i-1].ProgOffset - dt
		if dt != 0 || dp >= ClockMoveMin || dp <= -ClockMoveMin {
			return h[i].Real
		}
	}
	if len(h) > 0 {
		return h[0].Real
	}
	return time.Time{}
}

// GracePoint is the lab time at which the program's startup grace ends for a service process that started at
// lab time started (the product's Uptime is lab wall time since its start, sched.StartupGrace).
func GracePoint(started time.Time, grace time.Duration) Point {
	return Point{At: started.Add(grace), What: "startup grace ends (service started " + buildinfo.TS(started) + ")"}
}
