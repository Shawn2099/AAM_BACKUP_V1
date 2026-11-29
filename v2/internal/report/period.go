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
	// The report Monday is the last day of a Tue..Mon period, i.e. six days after its Tuesday start.
	reportMondayOffset = 6
	// Days since the period's Tuesday start, for a Go weekday (Sunday=0 .. Saturday=6).
	tuesdayOffsetAdd = 5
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

// Weekly returns the weekly period that contains scheduledFor (R3 I, spec 16 s6.1).
// A weekly period runs Tuesday 00:00 IST to the next Tuesday 00:00 IST. Its ID is the report
// Monday, which is the last day of the period, so the Monday 01:00 night belongs to the Monday report.
func Weekly(scheduledFor time.Time) Period {
	loc := buildinfo.IST()
	t := scheduledFor.In(loc)
	y, m, d := t.Date()
	sinceTuesday := (int(t.Weekday()) + tuesdayOffsetAdd) % daysPerWeek
	start := time.Date(y, m, d-sinceTuesday, 0, 0, 0, 0, loc)
	end := time.Date(y, m, d-sinceTuesday+daysPerWeek, 0, 0, 0, 0, loc)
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
		return p.Start.In(buildinfo.IST()).AddDate(0, 0, reportMondayOffset).Format(dateLayout)
	case KindMonthly:
		return p.Start.In(buildinfo.IST()).Format(idLayoutMonthly)
	default:
		return ""
	}
}

// Label returns the human label: "2026-11-17..2026-11-23" for weekly, "Nov 2026" for monthly.
func (p Period) Label() string {
	switch p.Kind {
	case KindWeekly:
		first := p.Start.In(buildinfo.IST())
		last := first.AddDate(0, 0, reportMondayOffset)
		return first.Format(dateLayout) + ".." + last.Format(dateLayout)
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
