//go:build sim

package scenario

import (
	"sort"
	"time"
)

// Span is a lab interval.
type Span struct {
	From, To time.Time
	What     string
}

// ServerOffSpans returns the lab intervals in which the scenario has the server off: each "server off" state
// from its start to its end, or to an earlier "server on". The harness-timing check uses them so that rows due
// while the server is off are not called late, also across a resume (they come from the scenario, not from
// what one aamsim process saw).
func (s *Scenario) ServerOffSpans() []Span {
	var ons []time.Time
	for _, e := range s.Events {
		if e.Actor == "server" && e.Event == "on" {
			ons = append(ons, s.eventTimes(e)...)
		}
	}
	sort.Slice(ons, func(i, j int) bool { return ons[i].Before(ons[j]) })
	var out []Span
	for _, e := range s.Events {
		if e.Actor != "server" || e.Event != "off" {
			continue
		}
		first, _, err := s.EventDays(e.Day, e.Days)
		if err != nil {
			continue
		}
		from, to, ok := s.Window(e, first)
		if !ok {
			continue
		}
		for _, on := range ons {
			if on.After(from) && on.Before(to) {
				to = on
				break
			}
		}
		out = append(out, Span{From: from, To: to, What: "server off"})
	}
	return out
}

// ClockSpans returns the lab intervals in which the scenario makes the program's clock or its internet time
// wrong: every nettime state event (down, wrong, slow, no_date, bad_cert) from start to end, and every clock
// event other than ok and fix until the next clock ok or fix (or the end of the lane). The program pauses its
// backups in a clock episode (P188), so the rows of such a night start late by the product's own rule.
func (s *Scenario) ClockSpans() []Span {
	var fixes []time.Time
	for _, e := range s.Events {
		if e.Actor == "clock" && (e.Event == "ok" || e.Event == "fix") {
			fixes = append(fixes, s.eventTimes(e)...)
		}
	}
	sort.Slice(fixes, func(i, j int) bool { return fixes[i].Before(fixes[j]) })
	end := s.DayDate(s.Lane.Days + 2)
	var out []Span
	for _, e := range s.Events {
		switch {
		case e.Actor == "nettime" && e.Event != "ok":
			first, _, err := s.EventDays(e.Day, e.Days)
			if err != nil {
				continue
			}
			if from, to, ok := s.Window(e, first); ok {
				out = append(out, Span{From: from, To: to, What: "nettime " + e.Event})
			}
		case e.Actor == "clock" && e.Event != "ok" && e.Event != "fix":
			for _, at := range s.eventTimes(e) {
				to := end
				for _, f := range fixes {
					if !f.Before(at) {
						to = f
						break
					}
				}
				out = append(out, Span{From: at, To: to, What: "clock " + e.Event})
			}
		}
	}
	return out
}

// eventTimes returns the start of a point event on each day of its range.
func (s *Scenario) eventTimes(e Event) []time.Time {
	first, last, err := s.EventDays(e.Day, e.Days)
	if err != nil {
		return nil
	}
	var out []time.Time
	for n := first; n <= last; n++ {
		if from, _, ok := s.Window(e, n); ok {
			out = append(out, from)
		}
	}
	return out
}
