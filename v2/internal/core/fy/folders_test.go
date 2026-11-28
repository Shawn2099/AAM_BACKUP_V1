package fy_test

import (
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
)

// foldTime returns an IST wall-clock instant for the M4-C05 folder tests.
func foldTime(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, buildinfo.IST())
}

// foldNames joins the FY names of fys with commas so slices can be compared in one check.
func foldNames(fys []fy.FY) string {
	names := make([]string, 0, len(fys))
	for _, f := range fys {
		names = append(names, f.Name())
	}
	return strings.Join(names, ",")
}

// TestFY107_111_112_NextActive covers the step 6 activation condition (05 s6.3) at the
// activation instant and at the day before, for each overlap_activate_on shape, plus
// the out-of-bounds cases that must return false (no error is possible for a bool).
func TestFY107_111_112_NextActive(t *testing.T) {
	dec31 := fy.MonthDay{Month: time.December, Day: 31}
	fyCfg := func(overlap fy.MonthDay) fy.Config {
		return fy.Config{Mode: "fy", OverlapActivateOn: overlap, OldYearDeadline: fy.MonthDay{Month: time.April, Day: 30}}
	}
	cases := []struct {
		id   string
		cfg  fy.Config
		now  time.Time
		want bool
	}{
		// FY-107 activation day 12-31: one second before, exact instant, one day after
		{"FY-107 activation -1s", fyCfg(dec31), foldTime(2026, time.December, 30, 23, 59, 59), false},
		{"FY-107 activation exact", fyCfg(dec31), foldTime(2026, time.December, 31, 0, 0, 0), true},
		{"FY-107 activation +1 day", fyCfg(dec31), foldTime(2027, time.January, 1, 0, 0, 0), true},

		// FY-111 overlap 03-31 (activation falls in the calendar year after the FY start)
		{"FY-111 overlap 03-31, 2027-03-30", fyCfg(fy.MonthDay{Month: time.March, Day: 31}), foldTime(2027, time.March, 30, 12, 0, 0), false},
		{"FY-111 overlap 03-31, 2027-03-31T00:00", fyCfg(fy.MonthDay{Month: time.March, Day: 31}), foldTime(2027, time.March, 31, 0, 0, 0), true},

		// FY-112 overlap 10-01 (activation in the FY start year, October)
		{"FY-112 overlap 10-01, 2026-09-30T23:59:59", fyCfg(fy.MonthDay{Month: time.October, Day: 1}), foldTime(2026, time.September, 30, 23, 59, 59), false},
		{"FY-112 overlap 10-01, 2026-10-01T00:00", fyCfg(fy.MonthDay{Month: time.October, Day: 1}), foldTime(2026, time.October, 1, 0, 0, 0), true},

		// extra: overlap 01-01 (January of the calendar year after the FY start)
		{"FY-107 extra overlap 01-01, 2027-12-31T23:59:59", fyCfg(fy.MonthDay{Month: time.January, Day: 1}), foldTime(2027, time.December, 31, 23, 59, 59), false},
		{"extra overlap 01-01, 2028-01-15 (FY-109 shape)", fyCfg(fy.MonthDay{Month: time.January, Day: 1}), foldTime(2028, time.January, 15, 0, 0, 0), true},

		// extra: overlap 02-29 in a non-leap activation year normalises to 03-01 00:00 (FY-014)
		{"FY-014 extra overlap 02-29, 2027-02-28T23:59:59", fyCfg(fy.MonthDay{Month: time.February, Day: 29}), foldTime(2027, time.February, 28, 23, 59, 59), false},
		{"FY-014 extra overlap 02-29, 2027-03-01T00:00", fyCfg(fy.MonthDay{Month: time.February, Day: 29}), foldTime(2027, time.March, 1, 0, 0, 0), true},

		// decision: out-of-bounds overlap or non-fy mode gives false (no next FY is ever activated)
		{"decision overlap 06-15 (out of bounds)", fyCfg(fy.MonthDay{Month: time.June, Day: 15}), foldTime(2026, time.December, 31, 0, 0, 0), false},
		{"decision whole_drive has no next FY", fy.Config{Mode: "whole_drive", OverlapActivateOn: dec31}, foldTime(2026, time.December, 31, 0, 0, 0), false},
		{"decision bad mode fyx", fy.Config{Mode: "fyx", OverlapActivateOn: dec31}, foldTime(2026, time.December, 31, 0, 0, 0), false},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			if got := fy.NextActive(c.cfg, c.now); got != c.want {
				t.Errorf("NextActive(%s) = %v, want %v", c.now.Format(time.RFC3339), got, c.want)
			}
		})
	}
}

// TestFY113_118_FoldersToCreate covers 05 s6.4: whole_drive creates nothing, fy mode creates
// the current FY and the next FY once NextActive is true, and never the previous FY.
// FY-113..117 are proposed IDs (05 s13.2 has no FoldersToCreate row); FY-118 rows are decisions.
func TestFY113_118_FoldersToCreate(t *testing.T) {
	dec31 := fy.MonthDay{Month: time.December, Day: 31}
	fyCfg := func(overlap fy.MonthDay) fy.Config {
		return fy.Config{Mode: "fy", OverlapActivateOn: overlap, OldYearDeadline: fy.MonthDay{Month: time.April, Day: 30}}
	}
	cases := []struct {
		id   string
		cfg  fy.Config
		now  time.Time
		want string // comma-separated FY names in result order; "" means no folders
	}{
		{"FY-113 whole_drive, activation day (nothing created)", fy.Config{Mode: "whole_drive", OverlapActivateOn: dec31}, foldTime(2027, time.January, 1, 0, 0, 0), ""},
		{"FY-114 fy mid-year before activation", fyCfg(dec31), foldTime(2026, time.November, 27, 12, 0, 0), "FY26-27"},
		{"FY-115 fy activation exact instant", fyCfg(dec31), foldTime(2026, time.December, 31, 0, 0, 0), "FY26-27,FY27-28"},
		{"FY-116 fy April 1, previous FY never listed", fyCfg(dec31), foldTime(2027, time.April, 1, 0, 0, 0), "FY27-28"},
		{"FY-117 fy March 31 23:59:59, next already active", fyCfg(dec31), foldTime(2027, time.March, 31, 23, 59, 59), "FY26-27,FY27-28"},
		{"FY-118 decision bad mode fyx gives nothing", fy.Config{Mode: "fyx", OverlapActivateOn: dec31}, foldTime(2026, time.November, 27, 12, 0, 0), ""},
		{"FY-118 decision out-of-bounds overlap keeps current only", fyCfg(fy.MonthDay{Month: time.June, Day: 15}), foldTime(2026, time.November, 27, 12, 0, 0), "FY26-27"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			got := fy.FoldersToCreate(c.cfg, c.now)
			if names := foldNames(got); names != c.want {
				t.Errorf("FoldersToCreate(%s) = [%s], want [%s]", c.now.Format(time.RFC3339), names, c.want)
			}
		})
	}
}
