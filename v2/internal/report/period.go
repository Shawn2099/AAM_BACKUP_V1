package report

import (
	"fmt"
	"time"

	"aam/internal/buildinfo"
)

// Kind names a report period type (spec 16 s3).
type Kind string

const (
	KindWeekly  Kind = "weekly"
	KindMonthly Kind = "monthly"
)

// Calendar constants for period math (spec 16 s6.1).
const (
	daysPerWeek = 7
	// A weekly period ends at its report Monday 00:00, so its last day is the Sunday before.
	lastDayOffset = 6
)

const (
	idLayoutWeekly   = "2006-01-02"
	idLayoutMonthly  = "2006-01"
	dateLayout       = "2006-01-02"
	monthLabelLayout = "Jan 2006"
)

// Period is a half-open interval [Start, End) in IST (spec 16 s3).
type Period struct {
	Kind       Kind
	Start, End time.Time
}

// Weekly returns the weekly period of the report Monday on or before scheduledFor (2.1 #43, spec 16 s6.1).
// A weekly period is the seven days before that Monday: Monday 00:00 IST a week earlier up to the report
// Monday 00:00 IST. Its ID is the report Monday, which is the End date, so the Sunday-night and Monday-night
// backups of the week are in it, and nothing in it lies after the report is made.
func Weekly(scheduledFor time.Time) Period {
	loc := buildinfo.IST()
	t := scheduledFor.In(loc)
	y, m, d := t.Date()
	sinceMonday := (int(t.Weekday()) + daysPerWeek - int(time.Monday)) % daysPerWeek
	end := time.Date(y, m, d-sinceMonday, 0, 0, 0, 0, loc)
	start := time.Date(y, m, d-sinceMonday-daysPerWeek, 0, 0, 0, 0, loc)
	return Period{Kind: KindWeekly, Start: start, End: end}
}

// Monthly returns the calendar month before the month of scheduledFor, in IST (spec 16 s6.1).
func Monthly(scheduledFor time.Time) Period {
	loc := buildinfo.IST()
	t := scheduledFor.In(loc)
	y, m, _ := t.Date()
	start := time.Date(y, m-1, 1, 0, 0, 0, 0, loc)
	end := time.Date(y, m, 1, 0, 0, 0, 0, loc)
	return Period{Kind: KindMonthly, Start: start, End: end}
}

// ParsePeriod parses a period ID (spec 16 s6.1). A weekly ID is the report Monday "YYYY-MM-DD";
// a monthly ID is "YYYY-MM". Anything else fails closed with an error.
func ParsePeriod(kind Kind, id string) (Period, error) {
	loc := buildinfo.IST()
	switch kind {
	case KindWeekly:
		day, err := time.ParseInLocation(idLayoutWeekly, id, loc)
		if err != nil {
			return Period{}, fmt.Errorf("report: weekly period id %q is not YYYY-MM-DD: %w", id, err)
		}
		if day.Weekday() != time.Monday {
			return Period{}, fmt.Errorf("report: weekly period id %q is not a Monday", id)
		}
		return Weekly(day), nil
	case KindMonthly:
		first, err := time.ParseInLocation(idLayoutMonthly, id, loc)
		if err != nil {
			return Period{}, fmt.Errorf("report: monthly period id %q is not YYYY-MM: %w", id, err)
		}
		return Monthly(first.AddDate(0, 1, 0)), nil
	default:
		return Period{}, fmt.Errorf("report: unknown period kind %q", kind)
	}
}

// ID returns the period ID: the report Monday "YYYY-MM-DD" for weekly, "YYYY-MM" for monthly.
func (p Period) ID() string {
	switch p.Kind {
	case KindWeekly:
		return p.End.In(buildinfo.IST()).Format(dateLayout)
	case KindMonthly:
		return p.Start.In(buildinfo.IST()).Format(idLayoutMonthly)
	default:
		return ""
	}
}

// Label returns the human label: "17 Nov to 23 Nov 2026" for weekly, "Nov 2026" for monthly.
func (p Period) Label() string {
	switch p.Kind {
	case KindWeekly:
		first := p.Start.In(buildinfo.IST())
		last := first.AddDate(0, 0, lastDayOffset)
		if first.Year() != last.Year() {
			return first.Format("2 Jan 2006") + " to " + last.Format("2 Jan 2006")
		}
		return first.Format("2 Jan") + " to " + last.Format("2 Jan 2006")
	case KindMonthly:
		return p.Start.In(buildinfo.IST()).Format(monthLabelLayout)
	default:
		return ""
	}
}

// Contains reports whether t is inside the half-open interval [Start, End).
func (p Period) Contains(t time.Time) bool {
	return !t.Before(p.Start) && t.Before(p.End)
}
