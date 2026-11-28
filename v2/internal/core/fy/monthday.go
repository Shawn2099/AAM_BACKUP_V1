package fy

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"aam/internal/buildinfo"
)

var (
	monthDayRe = regexp.MustCompile(`^([0-9]{2})-([0-9]{2})$`)
	dateRe     = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})-([0-9]{2})$`)
)

// leapYear is used to bound MonthDay days, so 02-29 is a valid config value (03 s6.1 step 6).
const leapYear = 2028

// MonthDay is a config "MM-DD" value.
type MonthDay struct {
	Month time.Month
	Day   int
}

// valid reports whether md is a real month and day of the calendar (leap year bound).
func (md MonthDay) valid() bool {
	if md.Month < time.January || md.Month > time.December {
		return false
	}
	return md.Day >= 1 && md.Day <= daysIn(leapYear, md.Month)
}

// ParseMonthDay parses a config "MM-DD" value (05 s6.1 step 6).
func ParseMonthDay(s string) (MonthDay, error) {
	m := monthDayRe.FindStringSubmatch(s)
	if m == nil {
		return MonthDay{}, fmt.Errorf("%w: %q", ErrBadMonthDay, s)
	}
	mo, _ := strconv.Atoi(m[1])
	d, _ := strconv.Atoi(m[2])
	md := MonthDay{Month: time.Month(mo), Day: d}
	if !md.valid() {
		return MonthDay{}, fmt.Errorf("%w: %q", ErrBadMonthDay, s)
	}
	return md, nil
}

// Date is an IST calendar date.
type Date struct {
	Y int
	M time.Month
	D int
}

// DateOf returns the IST calendar date of t.
func DateOf(t time.Time) Date {
	y, m, d := t.In(buildinfo.IST()).Date()
	return Date{Y: y, M: m, D: d}
}

// ParseDate parses a "YYYY-MM-DD" calendar date and rejects impossible dates such as 2027-02-29.
func ParseDate(s string) (Date, error) {
	m := dateRe.FindStringSubmatch(s)
	if m == nil {
		return Date{}, fmt.Errorf("%w: %q", ErrBadDate, s)
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	if mo < int(time.January) || mo > int(time.December) || d < 1 || d > daysIn(y, time.Month(mo)) {
		return Date{}, fmt.Errorf("%w: %q", ErrBadDate, s)
	}
	return Date{Y: y, M: time.Month(mo), D: d}, nil
}

// String formats d as "YYYY-MM-DD".
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Y, int(d.M), d.D)
}

// AddDays returns the date n civil days after d (n may be negative).
func (d Date) AddDays(n int) Date {
	t := time.Date(d.Y, d.M, d.D+n, 0, 0, 0, 0, time.UTC)
	return Date{Y: t.Year(), M: t.Month(), D: t.Day()}
}

// After reports whether d is strictly later than o.
func (d Date) After(o Date) bool {
	if d.Y != o.Y {
		return d.Y > o.Y
	}
	if d.M != o.M {
		return d.M > o.M
	}
	return d.D > o.D
}

// Start returns 00:00:00 IST of d.
func (d Date) Start() time.Time {
	return time.Date(d.Y, d.M, d.D, 0, 0, 0, 0, buildinfo.IST())
}

// ActivationTime returns midnight IST of the overlap activation day for the FY cur (03 s6.1 step 7).
// Oct-Dec fall in cur.StartYear, Jan-Mar in cur.StartYear+1. A 02-29 in a non-leap year normalises
// to March 1 00:00. The caller validates overlapOn (ExpectedPasses does).
func ActivationTime(cur FY, overlapOn MonthDay) time.Time {
	year := cur.StartYear + 1
	if overlapOn.Month >= time.October {
		year = cur.StartYear
	}
	return time.Date(year, overlapOn.Month, overlapOn.Day, 0, 0, 0, 0, buildinfo.IST())
}

// daysIn returns the number of days of month m in year. m may be 13 (January of the next year)
// because time.Date normalises it; callers range-check m first.
func daysIn(year int, m time.Month) int {
	return time.Date(year, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
