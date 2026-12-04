//go:build sim

package scenario

import (
	"fmt"
	"sort"
	"time"
)

// The timer lint (H7, docs/reviews/2026-12-04_stage1_fixplan_review.md). The real world gives no order to two
// things in the same second, and neither does the lab: an event that starts or ends at a program timer (the
// schedule, 05:00 maintenance, the 06:00 stop, the 07:00 watchdog check, an 08:00 report) races the program,
// so a day's expectation would depend on which came first (stage 1: "internet up" at 08:00:03 against the
// program's check at 08:00:00.9). The harness applies state changes a few seconds early; the lint keeps
// scenarios from placing boundaries on timers at all, unless the event says the closeness is deliberate.

// TimerClashWindow is how close (either side) an event boundary may come to a program timer.
const TimerClashWindow = 2 * time.Minute

// Timer is one program timer instant in lab time.
type Timer struct {
	At   time.Time
	What string
}

// Clash is one event boundary too close to a program timer.
type Clash struct {
	Day      int
	Event    int // index in Events
	Boundary string
	At       time.Time
	Timer    Timer
}

func (c Clash) String() string {
	return fmt.Sprintf("day %d events[%d] %s at %s is %v from %s at %s", c.Day, c.Event, c.Boundary,
		c.At.Format("2006-01-02 15:04:05"), c.At.Sub(c.Timer.At), c.Timer.What, c.Timer.At.Format("15:04:05"))
}

// Boundary is one start or end of an event on a lab day.
type Boundary struct {
	Day   int
	Event int
	What  string
	At    time.Time
}

// Boundaries returns every event start and every state end in the lane, in time order. Events that wait for a
// trace step (after_step) are left out: they happen when the program reaches the step, not at a clock time.
func (s *Scenario) Boundaries() []Boundary {
	var out []Boundary
	for i, e := range s.Events {
		if e.ParamString("after_step", "") != "" {
			continue
		}
		first, last, err := s.EventDays(e.Day, e.Days)
		if err != nil {
			continue
		}
		sp, _ := Spec(e.Actor, e.Event)
		for n := first; n <= last; n++ {
			from, to, ok := s.Window(e, n)
			if !ok {
				continue
			}
			name := e.Actor + " " + e.Event
			out = append(out, Boundary{Day: n, Event: i, What: name + " starts", At: from})
			if sp.Kind == KindState {
				out = append(out, Boundary{Day: n, Event: i, What: name + " ends", At: to})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// TimerClashes returns every event boundary within TimerClashWindow of a program timer. timers returns the
// program's timers in [from, to) in lab time (built by the caller from the product's own job table, the
// lane's schedules and the watchdog's morning hour). Events marked deliberate are not reported.
func (s *Scenario) TimerClashes(timers func(from, to time.Time) []Timer) []Clash {
	var out []Clash
	for _, b := range s.Boundaries() {
		if s.Events[b.Event].Deliberate {
			continue
		}
		for _, t := range timers(b.At.Add(-TimerClashWindow), b.At.Add(TimerClashWindow+time.Second)) {
			if d := b.At.Sub(t.At); d <= TimerClashWindow && d >= -TimerClashWindow {
				out = append(out, Clash{Day: b.Day, Event: b.Event, Boundary: b.What, At: b.At, Timer: t})
			}
		}
	}
	return out
}

// ProgramTimers returns a timers function for TimerClashes from the lane itself: its schedules as the operator
// has set them by then, the end of its night window, and the extra daily times given as "HH:MM" plus the
// job specs evaluated by spec (from the product's job table; nil: none). The lab clock is assumed true (a
// clock event moves the program's timers, which no calendar can avoid).
func (s *Scenario) ProgramTimers(daily map[string]string, spec func(from, to time.Time) []Timer) func(from, to time.Time) []Timer {
	return func(from, to time.Time) []Timer {
		var out []Timer
		seen := map[Timer]bool{} // two destinations at the same time are one timer
		for day := s.dayStart(from); day.Before(to); day = day.AddDate(0, 0, 1) {
			add := func(hhmm, what string) {
				m, err := ParseHHMM(hhmm)
				if err != nil {
					return
				}
				at := day.Add(time.Duration(m) * time.Minute)
				if t := (Timer{At: at, What: what}); !at.Before(from) && at.Before(to) && !seen[t] {
					seen[t] = true
					out = append(out, t)
				}
			}
			for _, hhmm := range s.SchedulesAt(day.Add(12 * time.Hour)) {
				add(hhmm, "schedule "+hhmm)
			}
			if s.Program.Window.End != "" {
				add(s.Program.Window.End, "night window end "+s.Program.Window.End)
			}
			for what, hhmm := range daily {
				add(hhmm, what)
			}
		}
		if spec != nil {
			out = append(out, spec(from, to)...)
		}
		return out
	}
}

func (s *Scenario) dayStart(t time.Time) time.Time {
	l := t.In(s.DayDate(1).Location())
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, l.Location())
}
