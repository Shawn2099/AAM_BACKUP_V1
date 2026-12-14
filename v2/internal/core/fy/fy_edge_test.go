package fy_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
)

// istTime builds a wall-clock time in IST.
func istTime(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, buildinfo.IST())
}

// istRFC3339 renders t in IST so an assertion checks both the instant and the +05:30 offset.
func istRFC3339(t time.Time) string {
	return t.In(buildinfo.IST()).Format(time.RFC3339)
}

// TestFY010_ParseMonthDay covers config "MM-DD" parsing (05 s13.1 FY-010).
func TestFY010_ParseMonthDay(t *testing.T) {
	cases := []struct {
		in   string
		want fy.MonthDay
		err  bool
	}{
		{"12-31", fy.MonthDay{Month: time.December, Day: 31}, false},
		{"02-29", fy.MonthDay{Month: time.February, Day: 29}, false},
		{"04-31", fy.MonthDay{}, true},
		{"13-01", fy.MonthDay{}, true},
		{"1-01", fy.MonthDay{}, true},
		{"00-10", fy.MonthDay{}, true},
		// extra: day overflow for February (leap-year bound is 29, not 30)
		{"02-30", fy.MonthDay{}, true},
	}
	for _, c := range cases {
		t.Run("FY-010 "+c.in, func(t *testing.T) {
			got, err := fy.ParseMonthDay(c.in)
			if c.err {
				if !errors.Is(err, fy.ErrBadMonthDay) {
					t.Fatalf("ParseMonthDay(%q) err = %v, want ErrBadMonthDay", c.in, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMonthDay(%q) err = %v, want nil", c.in, err)
			}
			if got != c.want {
				t.Fatalf("ParseMonthDay(%q) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

// TestFY011_014_ActivationTime covers ActivationTime for Oct-Dec, Jan-Mar and Feb 29
// (05 s13.1 FY-011..014). Results must be midnight IST.
func TestFY011_014_ActivationTime(t *testing.T) {
	cases := []struct {
		id   string
		cur  fy.FY
		md   fy.MonthDay
		want string
	}{
		// FY-011 Oct-Dec: year = cur.StartYear
		{"FY-011 cur FY26-27 12-31", fy.FY{StartYear: 2026}, fy.MonthDay{Month: time.December, Day: 31}, "2026-12-31T00:00:00+05:30"},
		{"FY-011 cur FY26-27 10-01", fy.FY{StartYear: 2026}, fy.MonthDay{Month: time.October, Day: 1}, "2026-10-01T00:00:00+05:30"},
		// FY-012 Jan-Mar: year = cur.StartYear+1
		{"FY-012 cur FY26-27 01-01", fy.FY{StartYear: 2026}, fy.MonthDay{Month: time.January, Day: 1}, "2027-01-01T00:00:00+05:30"},
		{"FY-012 cur FY26-27 03-31", fy.FY{StartYear: 2026}, fy.MonthDay{Month: time.March, Day: 31}, "2027-03-31T00:00:00+05:30"},
		// FY-013 leap Feb 29 in a leap year (2028)
		{"FY-013 cur FY27-28 02-29", fy.FY{StartYear: 2027}, fy.MonthDay{Month: time.February, Day: 29}, "2028-02-29T00:00:00+05:30"},
		// FY-014 Feb 29 in non-leap 2027 normalises to March 1 00:00
		{"FY-014 cur FY26-27 02-29", fy.FY{StartYear: 2026}, fy.MonthDay{Month: time.February, Day: 29}, "2027-03-01T00:00:00+05:30"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			got := fy.ActivationTime(c.cur, c.md)
			if s := istRFC3339(got); s != c.want {
				t.Fatalf("ActivationTime(%s, %+v) = %s, want %s", c.cur.Name(), c.md, s, c.want)
			}
		})
	}
}

// TestFY015_DateHelpers covers ParseDate, Date.AddDays, Date.After, Date.Start, String
// and the IST basis of DateOf (05 s13.1 FY-015).
func TestFY015_DateHelpers(t *testing.T) {
	t.Run("FY-015 ParseDate 2028-02-29 ok", func(t *testing.T) {
		d, err := fy.ParseDate("2028-02-29")
		if err != nil {
			t.Fatalf("ParseDate(2028-02-29) err = %v, want nil", err)
		}
		if s := d.String(); s != "2028-02-29" {
			t.Fatalf("ParseDate(2028-02-29).String() = %q", s)
		}
	})

	t.Run("FY-015 ParseDate 2027-02-29 err", func(t *testing.T) {
		if _, err := fy.ParseDate("2027-02-29"); !errors.Is(err, fy.ErrBadDate) {
			t.Fatalf("ParseDate(2027-02-29) err = %v, want ErrBadDate", err)
		}
	})

	t.Run("FY-015 AddDays 2028-02-25 + 7 = 2028-03-03", func(t *testing.T) {
		base := fy.Date{Y: 2028, M: time.February, D: 25}
		want := fy.Date{Y: 2028, M: time.March, D: 3}
		if got := base.AddDays(7); got != want {
			t.Fatalf("AddDays(7) = %+v, want %+v", got, want)
		}
	})

	t.Run("FY-015 After is strict lexicographic", func(t *testing.T) {
		feb29 := fy.Date{Y: 2028, M: time.February, D: 29}
		mar3 := fy.Date{Y: 2028, M: time.March, D: 3}
		if !mar3.After(feb29) {
			t.Errorf("2028-03-03 After 2028-02-29 = false, want true")
		}
		if feb29.After(mar3) {
			t.Errorf("2028-02-29 After 2028-03-03 = true, want false")
		}
		if mar3.After(mar3) {
			t.Errorf("2028-03-03 After itself = true, want false")
		}
	})

	t.Run("FY-015 Date.Start is 00:00 IST", func(t *testing.T) {
		d := fy.Date{Y: 2028, M: time.February, D: 29}
		if s := istRFC3339(d.Start()); s != "2028-02-29T00:00:00+05:30" {
			t.Fatalf("Start() = %s, want 2028-02-29T00:00:00+05:30", s)
		}
	})

	t.Run("FY-015 DateOf uses IST civil date", func(t *testing.T) {
		// 2026-03-31T18:30Z is 2026-04-01 00:00 IST
		utc := time.Date(2026, time.March, 31, 18, 30, 0, 0, time.UTC)
		want := fy.Date{Y: 2026, M: time.April, D: 1}
		if got := fy.DateOf(utc); got != want {
			t.Fatalf("DateOf(2026-03-31T18:30Z) = %+v, want %+v", got, want)
		}
	})
}

// TestFY101_112_ExpectedPasses covers whole_drive, mode and overlap validation, the
// previous/next pass rules and the activation boundaries (05 s13.1 FY-101..112).
// Config overlap defaults to 12-31 unless the row says otherwise.
func TestFY101_112_ExpectedPasses(t *testing.T) {
	dec31 := fy.MonthDay{Month: time.December, Day: 31}
	oldYear := fy.MonthDay{Month: time.April, Day: 30}
	fyCfg := func(overlap fy.MonthDay) fy.Config {
		return fy.Config{Mode: "fy", OverlapActivateOn: overlap, OldYearDeadline: oldYear}
	}
	// prev builds the previous-FY state for the FY that starts in startYear.
	prev := func(startYear int, st fy.State) fy.Effective {
		return fy.Effective{FY: fy.FY{StartYear: startYear}, State: st}
	}
	pass := func(name string, order int) fy.Pass { return fy.Pass{FY: name, Order: order} }

	cases := []struct {
		id      string
		cfg     fy.Config
		now     time.Time
		prev    fy.Effective
		want    []fy.Pass
		wantErr error
	}{
		// FY-101 whole_drive: prev ignored, any now
		{"FY-101 whole_drive any now, prev retired", fy.Config{Mode: "whole_drive"}, istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "retired"), []fy.Pass{pass("", 0)}, nil},
		{"FY-101 whole_drive any now, prev active", fy.Config{Mode: "whole_drive"}, istTime(2027, time.June, 1, 12, 0, 0), prev(2026, "active"), []fy.Pass{pass("", 0)}, nil},

		// FY-102 bad mode
		{"FY-102 bad mode fyx", fy.Config{Mode: "fyx", OverlapActivateOn: dec31, OldYearDeadline: oldYear}, istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "retired"), nil, fy.ErrBadMode},

		// FY-103 overlap month out of range (April..September); 04-01 and 09-30 are extra boundary rows
		{"FY-103 overlap 06-15", fyCfg(fy.MonthDay{Month: time.June, Day: 15}), istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "retired"), nil, fy.ErrBadMonthDay},
		{"FY-103 overlap 04-01 (extra)", fyCfg(fy.MonthDay{Month: time.April, Day: 1}), istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "retired"), nil, fy.ErrBadMonthDay},
		{"FY-103 overlap 09-30 (extra)", fyCfg(fy.MonthDay{Month: time.September, Day: 30}), istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "retired"), nil, fy.ErrBadMonthDay},

		// FY-104 mid-year, previous retired: only current
		{"FY-104 mid-year prev retired", fyCfg(dec31), istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0)}, nil},

		// FY-105 April 1 00:00 IST with previous active: new current + previous
		{"FY-105 April 1 00:00 IST prev active", fyCfg(dec31), istTime(2027, time.April, 1, 0, 0, 0), prev(2026, "active"), []fy.Pass{pass("FY27-28", 0), pass("FY26-27", 1)}, nil},
		// extra: same instant expressed in UTC (2027-03-31T18:30Z), proves IST civil date is used
		{"FY-105 UTC instant of IST April 1 (extra)", fyCfg(dec31), time.Date(2027, time.March, 31, 18, 30, 0, 0, time.UTC), prev(2026, "active"), []fy.Pass{pass("FY27-28", 0), pass("FY26-27", 1)}, nil},

		// FY-106 March 31 23:59:59 with overlap 12-31: next already active
		{"FY-106 March 31 23:59:59 overlap 12-31", fyCfg(dec31), istTime(2027, time.March, 31, 23, 59, 59), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0), pass("FY27-28", 2)}, nil},

		// FY-107 activation day -1s / exactly / +1 day
		{"FY-107 activation -1s", fyCfg(dec31), istTime(2026, time.December, 30, 23, 59, 59), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0)}, nil},
		{"FY-107 activation exact", fyCfg(dec31), istTime(2026, time.December, 31, 0, 0, 0), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0), pass("FY27-28", 2)}, nil},
		{"FY-107 activation +1 day", fyCfg(dec31), istTime(2027, time.January, 1, 0, 0, 0), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0), pass("FY27-28", 2)}, nil},

		// FY-108 held gives no previous pass
		{"FY-108 prev held mid-year", fyCfg(dec31), istTime(2026, time.November, 27, 12, 0, 0), prev(2025, "held"), []fy.Pass{pass("FY26-27", 0)}, nil},
		// extra: held prev plus next active still gives next, no previous
		{"FY-108 prev held, next active (extra)", fyCfg(dec31), istTime(2027, time.January, 1, 0, 0, 0), prev(2025, "held"), []fy.Pass{pass("FY26-27", 0), pass("FY27-28", 2)}, nil},

		// FY-109 all three passes, order 0,1,2 (current, previous, next)
		{"FY-109 all three in order", fy.Config{Mode: "fy", OverlapActivateOn: fy.MonthDay{Month: time.January, Day: 1}, OldYearDeadline: oldYear}, istTime(2028, time.January, 15, 12, 0, 0), prev(2026, "active"), []fy.Pass{pass("FY27-28", 0), pass("FY26-27", 1), pass("FY28-29", 2)}, nil},

		// FY-110 stale Effective (previous is not cur.Prev())
		{"FY-110 stale prev FY24-25", fyCfg(dec31), istTime(2026, time.November, 27, 12, 0, 0), prev(2024, "active"), nil, fy.ErrNotPreviousFY},

		// FY-111 overlap 03-31
		{"FY-111 overlap 03-31 at 2027-03-30", fyCfg(fy.MonthDay{Month: time.March, Day: 31}), istTime(2027, time.March, 30, 12, 0, 0), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0)}, nil},
		{"FY-111 overlap 03-31 at 2027-03-31 00:00", fyCfg(fy.MonthDay{Month: time.March, Day: 31}), istTime(2027, time.March, 31, 0, 0, 0), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0), pass("FY27-28", 2)}, nil},

		// FY-112 overlap 10-01
		{"FY-112 overlap 10-01 at 2026-09-30 23:59:59", fyCfg(fy.MonthDay{Month: time.October, Day: 1}), istTime(2026, time.September, 30, 23, 59, 59), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0)}, nil},
		{"FY-112 overlap 10-01 at 2026-10-01 00:00", fyCfg(fy.MonthDay{Month: time.October, Day: 1}), istTime(2026, time.October, 1, 0, 0, 0), prev(2025, "retired"), []fy.Pass{pass("FY26-27", 0), pass("FY27-28", 2)}, nil},
	}

	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			got, err := fy.ExpectedPasses(c.cfg, c.now, c.prev)
			if c.wantErr != nil {
				if !errors.Is(err, c.wantErr) {
					t.Fatalf("ExpectedPasses err = %v, want %v", err, c.wantErr)
				}
				if got != nil {
					t.Fatalf("ExpectedPasses passes = %+v on error, want nil", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExpectedPasses err = %v, want nil", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ExpectedPasses = %+v, want %+v", got, c.want)
			}
		})
	}
}
