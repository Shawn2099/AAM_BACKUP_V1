// Package fy implements Indian financial-year math (April 1 - March 31 IST).
package fy

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"aam/internal/buildinfo"
)

// ErrBadName is returned when an FY folder name is not valid FYyy-yy.
var ErrBadName = errors.New("fy: invalid financial year name")

var fyNameRe = regexp.MustCompile(`^FY([0-9]{2})-([0-9]{2})$`)

// FY represents an Indian financial year starting on April 1 of StartYear.
type FY struct {
	StartYear int
}

// Of returns the financial year containing t in IST.
func Of(t time.Time) FY {
	ist := t.In(buildinfo.IST())
	yr := ist.Year()
	if ist.Month() < time.April {
		yr--
	}
	return FY{StartYear: yr}
}

// Name formats FY as "FYyy-yy".
func (f FY) Name() string {
	y1 := f.StartYear % 100
	y2 := (f.StartYear + 1) % 100
	return fmt.Sprintf("FY%02d-%02d", y1, y2)
}

// Prev returns the preceding financial year.
func (f FY) Prev() FY { return FY{StartYear: f.StartYear - 1} }

// Next returns the following financial year.
func (f FY) Next() FY { return FY{StartYear: f.StartYear + 1} }

// Start returns April 1 00:00:00 IST of StartYear.
func (f FY) Start() time.Time {
	return time.Date(f.StartYear, time.April, 1, 0, 0, 0, 0, buildinfo.IST())
}

// End returns the exclusive end (Next().Start()).
func (f FY) End() time.Time {
	return f.Next().Start()
}

// Contains reports whether t falls within [Start, End).
func (f FY) Contains(t time.Time) bool {
	return !t.Before(f.Start()) && t.Before(f.End())
}

// Parse parses a canonical "FYyy-yy" string (assuming 20xx century).
func Parse(name string) (FY, error) {
	m := fyNameRe.FindStringSubmatch(name)
	if len(m) != 3 {
		return FY{}, fmt.Errorf("%w: %q", ErrBadName, name)
	}
	y1, _ := strconv.Atoi(m[1])
	y2, _ := strconv.Atoi(m[2])
	if (y1+1)%100 != y2 {
		return FY{}, fmt.Errorf("%w: %q", ErrBadName, name)
	}
	return FY{StartYear: 2000 + y1}, nil
}
