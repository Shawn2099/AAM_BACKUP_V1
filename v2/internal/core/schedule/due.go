package schedule

import (
	"time"

	"aam/internal/buildinfo"
)

// Latest returns the newest occurrence of s at or before now, in IST.
func Latest(s Spec, now time.Time) time.Time {
	ist := buildinfo.IST()
	l := now.In(ist)
	switch s.Kind {
	case KindDaily:
		c := time.Date(l.Year(), l.Month(), l.Day(), s.Hour, s.Minute, 0, 0, ist)
		if c.After(l) {
			c = c.AddDate(0, 0, -1)
		}
		return c
	case KindWeekly:
		c := time.Date(l.Year(), l.Month(), l.Day(), s.Hour, s.Minute, 0, 0, ist)
		back := (int(l.Weekday()) - int(s.Weekday) + 7) % 7
		c = c.AddDate(0, 0, -back)
		if c.After(l) {
			c = c.AddDate(0, 0, -7)
		}
		return c
	case KindMonthly:
		c := time.Date(l.Year(), l.Month(), s.Day, s.Hour, s.Minute, 0, 0, ist)
		if c.After(l) {
			c = time.Date(l.Year(), l.Month()-1, s.Day, s.Hour, s.Minute, 0, 0, ist)
		}
		return c
	default:
		return time.Time{}
	}
}

// Next returns the oldest occurrence of s strictly after now, in IST.
func Next(s Spec, now time.Time) time.Time {
	p := Latest(s, now)
	switch s.Kind {
	case KindDaily:
		return p.AddDate(0, 0, 1)
	case KindWeekly:
		return p.AddDate(0, 0, 7)
	case KindMonthly:
		return time.Date(p.Year(), p.Month()+1, s.Day, s.Hour, s.Minute, 0, 0, buildinfo.IST())
	default:
		return time.Time{}
	}
}

// Between returns the first occurrence and total count of occurrences o with a < o < b.
func Between(s Spec, a, b time.Time) (first time.Time, n int) {
	if !a.Before(b) {
		return time.Time{}, 0
	}
	o := Next(s, a)
	for o.Before(b) {
		if n == 0 {
			first = o
		}
		n++
		o = Next(s, o)
	}
	return first, n
}
