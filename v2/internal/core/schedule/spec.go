// Package schedule parses AAM plain-English schedules and computes due times in IST.
package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

// Kind identifies the recurrence cadence of a schedule.
type Kind string

const (
	KindDaily   Kind = "daily"
	KindWeekly  Kind = "weekly"
	KindMonthly Kind = "monthly"
)

// Spec is a parsed schedule in IST.
type Spec struct {
	Kind    Kind
	Weekday time.Weekday
	Day     int
	Hour    int
	Minute  int
}

// ErrInvalid is wrapped by every error returned from Parse.
var ErrInvalid = errors.New("invalid schedule")

var weekdayNames = map[string]time.Weekday{
	"mon": time.Monday,
	"tue": time.Tuesday,
	"wed": time.Wednesday,
	"thu": time.Thursday,
	"fri": time.Friday,
	"sat": time.Saturday,
	"sun": time.Sunday,
}

var weekdayStrings = map[time.Weekday]string{
	time.Monday:    "mon",
	time.Tuesday:   "tue",
	time.Wednesday: "wed",
	time.Thursday:  "thu",
	time.Friday:    "fri",
	time.Saturday:  "sat",
	time.Sunday:    "sun",
}

func quoteTrunc(s string) string {
	r := []rune(s)
	if len(r) > 40 {
		s = string(r[:40]) + "..."
	}
	return fmt.Sprintf("%q", s)
}

func parseErr(msg string) error {
	return fmt.Errorf("%w: %s", ErrInvalid, msg)
}

// Parse parses a schedule string according to 03 s8.2.
func Parse(s string) (Spec, error) {
	// P1
	if s == "" {
		return Spec{}, parseErr(`schedule is empty: use "daily HH:MM", "weekly <day> HH:MM" or "monthly <1-28> HH:MM"`)
	}
	in := quoteTrunc(s)

	// P3 (checked before P2)
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: use lowercase letters, for example "daily 01:00"`, in))
		}
	}

	// P2
	if strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") || strings.Contains(s, "  ") {
		return Spec{}, parseErr(fmt.Sprintf(`schedule %s: use single spaces between the parts and no spaces at the start or end`, in))
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == ':' || r == ' ') {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: use single spaces between the parts and no spaces at the start or end`, in))
		}
	}

	// P4
	parts := strings.Split(s, " ")
	var sp Spec
	var timeWord string
	switch parts[0] {
	case string(KindDaily):
		if len(parts) != 2 {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: must be "daily HH:MM", "weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM" or "monthly <1-28> HH:MM"`, in))
		}
		sp.Kind = KindDaily
		timeWord = parts[1]
	case string(KindWeekly):
		if len(parts) != 3 {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: must be "daily HH:MM", "weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM" or "monthly <1-28> HH:MM"`, in))
		}
		sp.Kind = KindWeekly
		// P5
		wd, ok := weekdayNames[parts[1]]
		if !ok {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: unknown day %q: use mon, tue, wed, thu, fri, sat or sun`, in, parts[1]))
		}
		sp.Weekday = wd
		timeWord = parts[2]
	case string(KindMonthly):
		if len(parts) != 3 {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: must be "daily HH:MM", "weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM" or "monthly <1-28> HH:MM"`, in))
		}
		sp.Kind = KindMonthly
		// P6
		dayWord := parts[1]
		if !isValidMonthDayWord(dayWord) {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: day of month must be 1 to 28 (no leading zero), got %q`, in, dayWord))
		}
		day, _ := strconv.Atoi(dayWord)
		if day < 1 || day > 28 {
			return Spec{}, parseErr(fmt.Sprintf(`schedule %s: day of month must be 1 to 28 (no leading zero), got %q`, in, dayWord))
		}
		sp.Day = day
		timeWord = parts[2]
	default:
		return Spec{}, parseErr(fmt.Sprintf(`schedule %s: must be "daily HH:MM", "weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM" or "monthly <1-28> HH:MM"`, in))
	}

	// P7
	if !isHHMM(timeWord) {
		return Spec{}, parseErr(fmt.Sprintf(`schedule %s: time must be HH:MM with two digits each (24-hour clock), got %q`, in, timeWord))
	}
	hhStr, mmStr := timeWord[:2], timeWord[3:]
	hh, _ := strconv.Atoi(hhStr)
	mm, _ := strconv.Atoi(mmStr)
	// P8
	if hh > 23 {
		return Spec{}, parseErr(fmt.Sprintf(`schedule %s: hour must be 00 to 23, got %q`, in, hhStr))
	}
	// P9
	if mm > 59 {
		return Spec{}, parseErr(fmt.Sprintf(`schedule %s: minute must be 00 to 59, got %q`, in, mmStr))
	}
	sp.Hour = hh
	sp.Minute = mm
	return sp, nil
}

func isValidMonthDayWord(w string) bool {
	if len(w) < 1 || len(w) > 2 {
		return false
	}
	if w[0] < '1' || w[0] > '9' {
		return false
	}
	if len(w) == 2 && (w[1] < '0' || w[1] > '9') {
		return false
	}
	return true
}

func isHHMM(w string) bool {
	if len(w) != 5 || w[2] != ':' {
		return false
	}
	return isDigit(w[0]) && isDigit(w[1]) && isDigit(w[3]) && isDigit(w[4])
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// String returns the canonical schedule representation.
func (s Spec) String() string {
	switch s.Kind {
	case KindDaily:
		return fmt.Sprintf("daily %02d:%02d", s.Hour, s.Minute)
	case KindWeekly:
		return fmt.Sprintf("weekly %s %02d:%02d", weekdayStrings[s.Weekday], s.Hour, s.Minute)
	case KindMonthly:
		return fmt.Sprintf("monthly %d %02d:%02d", s.Day, s.Hour, s.Minute)
	default:
		return ""
	}
}

// Matches reports whether t (in IST) is an exact occurrence of s.
func (s Spec) Matches(t time.Time) bool {
	l := t.In(buildinfo.IST())
	if l.Second() != 0 || l.Nanosecond() != 0 || l.Hour() != s.Hour || l.Minute() != s.Minute {
		return false
	}
	switch s.Kind {
	case KindDaily:
		return true
	case KindWeekly:
		return l.Weekday() == s.Weekday
	case KindMonthly:
		return l.Day() == s.Day
	default:
		return false
	}
}
