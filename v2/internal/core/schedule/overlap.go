package schedule

import (
	"time"

	"aam/internal/buildinfo"
)

// Window is a half-open time interval [Start, End) in IST.
type Window struct {
	Start, End time.Time
}

// Overlap records two overlapping windows.
type Overlap struct {
	A, B Window
}

// Windows returns all execution windows of s (each of length hours) whose Start is in [from, to).
func Windows(s Spec, hours int, from, to time.Time) []Window {
	if !from.Before(to) {
		return nil
	}
	dur := time.Duration(hours) * time.Hour
	var o time.Time
	if l := Latest(s, from); l.Equal(from) {
		o = l
	} else {
		o = Next(s, from)
	}
	var out []Window
	for o.Before(to) {
		out = append(out, Window{Start: o, End: o.Add(dur)})
		o = Next(s, o)
	}
	return out
}

// FirstOverlap checks whether two schedules with the given hour budgets ever overlap.
func FirstOverlap(a Spec, aHours int, b Spec, bHours int) (Overlap, bool) {
	ist := buildinfo.IST()
	ref := time.Date(2027, 1, 4, 0, 0, 0, 0, ist) // Monday
	end := ref.AddDate(0, 0, 400)
	maxH := aHours
	if bHours > maxH {
		maxH = bHours
	}
	from := ref.Add(-time.Duration(maxH) * time.Hour)

	wa := Windows(a, aHours, from, end)
	wb := Windows(b, bHours, from, end)
	for _, x := range wa {
		for _, y := range wb {
			if x.Start.Before(y.End) && y.Start.Before(x.End) {
				return Overlap{A: x, B: y}, true
			}
		}
	}
	return Overlap{}, false
}
