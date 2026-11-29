package report

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// Tests for report periods (spec 16 s3, s6.1). Half-open [Start, End) in IST.
// Rows: RPT-001..006 as assigned to M6-C10. RPT-002a is covered here (pure period membership).
// RPT-006 is NOT here: it is a nights test (16 s6.2) and belongs to Model.Build (M6-C11).
// The COMPILE-ONLY STUB at the bottom of this file is deleted by the code writer (M6-C10-C), nothing else.

// ist returns a wall-clock time in IST (fixed +05:30, no DST).
func ist(y int, mo time.Month, d, h, mi int) time.Time {
	return time.Date(y, mo, d, h, mi, 0, 0, buildinfo.IST())
}

// istNano is ist with seconds and nanoseconds, for the last instant of a day.
func istNano(y int, mo time.Month, d, h, mi, s, ns int) time.Time {
	return time.Date(y, mo, d, h, mi, s, ns, buildinfo.IST())
}

func fmtIST(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2006-01-02 15:04:05.999999999 Z07:00")
}

// mustWeekday guards the fixtures: a wrong date in a test is a test bug, not a production result.
func mustWeekday(t *testing.T, day time.Time, want time.Weekday) {
	t.Helper()
	if got := day.In(buildinfo.IST()).Weekday(); got != want {
		t.Fatalf("fixture %s is a %s, want %s", fmtIST(day), got, want)
	}
}

func checkPeriod(t *testing.T, got Period, wantKind Kind, wantStart, wantEnd time.Time, wantID, wantLabel string) {
	t.Helper()
	if got.Kind != wantKind {
		t.Errorf("Kind = %q, want %q", got.Kind, wantKind)
	}
	if !got.Start.Equal(wantStart) {
		t.Errorf("Start = %s, want %s", fmtIST(got.Start), fmtIST(wantStart))
	}
	if !got.End.Equal(wantEnd) {
		t.Errorf("End = %s, want %s", fmtIST(got.End), fmtIST(wantEnd))
	}
	if id := got.ID(); id != wantID {
		t.Errorf("ID() = %q, want %q", id, wantID)
	}
	if label := got.Label(); label != wantLabel {
		t.Errorf("Label() = %q, want %q", label, wantLabel)
	}
}

// RPT-001: the report Monday 08:00 covers Tue 00:00 .. next Tue 00:00 IST.
func TestRPT001_WeeklyFromMondayEightAM(t *testing.T) {
	sched := ist(2026, 11, 23, 8, 0)
	mustWeekday(t, sched, time.Monday)
	checkPeriod(t, Weekly(sched), "weekly",
		ist(2026, 11, 17, 0, 0), ist(2026, 11, 24, 0, 0),
		"2026-11-23", "2026-11-17..2026-11-23")
}

// RPT-001: year rollover. Report Monday 2027-01-04 covers Tue 2026-12-29 .. Mon 2027-01-04.
func TestRPT001_WeeklyYearRollover(t *testing.T) {
	sched := ist(2027, 1, 4, 8, 0)
	mustWeekday(t, sched, time.Monday)
	checkPeriod(t, Weekly(sched), "weekly",
		ist(2026, 12, 29, 0, 0), ist(2027, 1, 5, 0, 0),
		"2027-01-04", "2026-12-29..2027-01-04")
}

// RPT-002: boundaries of the week. The period is decided by the IST date of scheduled_for,
// and the Monday night belongs to the Monday report.
func TestRPT002_WeeklyBoundaries(t *testing.T) {
	cases := []struct {
		name               string
		sched              time.Time
		wantStart, wantEnd time.Time
		wantID, wantLabel  string
	}{
		{
			name:      "Monday 23:59:59.999999999 IST is the last instant of the previous report",
			sched:     istNano(2026, 11, 16, 23, 59, 59, 999999999),
			wantStart: ist(2026, 11, 10, 0, 0), wantEnd: ist(2026, 11, 17, 0, 0),
			wantID: "2026-11-16", wantLabel: "2026-11-10..2026-11-16",
		},
		{
			name:      "Monday 00:00 IST opens the report Monday",
			sched:     ist(2026, 11, 23, 0, 0),
			wantStart: ist(2026, 11, 17, 0, 0), wantEnd: ist(2026, 11, 24, 0, 0),
			wantID: "2026-11-23", wantLabel: "2026-11-17..2026-11-23",
		},
		{
			name:      "Monday 23:59:59.999999999 IST is still the Monday report",
			sched:     istNano(2026, 11, 23, 23, 59, 59, 999999999),
			wantStart: ist(2026, 11, 17, 0, 0), wantEnd: ist(2026, 11, 24, 0, 0),
			wantID: "2026-11-23", wantLabel: "2026-11-17..2026-11-23",
		},
		{
			name:      "Monday 08:00 IST (the scheduled_for of the Monday report) maps to the same period",
			sched:     ist(2026, 11, 23, 8, 0),
			wantStart: ist(2026, 11, 17, 0, 0), wantEnd: ist(2026, 11, 24, 0, 0),
			wantID: "2026-11-23", wantLabel: "2026-11-17..2026-11-23",
		},
		{
			name:      "Tuesday 00:00 IST opens the next period (first instant of the week)",
			sched:     ist(2026, 11, 17, 0, 0),
			wantStart: ist(2026, 11, 17, 0, 0), wantEnd: ist(2026, 11, 24, 0, 0),
			wantID: "2026-11-23", wantLabel: "2026-11-17..2026-11-23",
		},
		{
			name:      "Sun 2026-11-22 20:00 UTC is Mon 01:30 IST: the IST date decides",
			sched:     time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC),
			wantStart: ist(2026, 11, 17, 0, 0), wantEnd: ist(2026, 11, 24, 0, 0),
			wantID: "2026-11-23", wantLabel: "2026-11-17..2026-11-23",
		},
		{
			name:      "Mon 2026-11-16 18:29:59 UTC is Mon 23:59:59 IST: still the previous report",
			sched:     time.Date(2026, 11, 16, 18, 29, 59, 0, time.UTC),
			wantStart: ist(2026, 11, 10, 0, 0), wantEnd: ist(2026, 11, 17, 0, 0),
			wantID: "2026-11-16", wantLabel: "2026-11-10..2026-11-16",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkPeriod(t, Weekly(tc.sched), "weekly", tc.wantStart, tc.wantEnd, tc.wantID, tc.wantLabel)
		})
	}

	t.Run("every scheduled day Tue..Mon of one week maps to the same report Monday", func(t *testing.T) {
		first := ist(2026, 11, 17, 12, 0)
		mustWeekday(t, first, time.Tuesday)
		for i := 0; i < 7; i++ {
			day := first.AddDate(0, 0, i)
			if id := Weekly(day).ID(); id != "2026-11-23" {
				t.Errorf("Weekly(%s).ID() = %q, want %q", fmtIST(day), id, "2026-11-23")
			}
		}
	})

	t.Run("consecutive periods share no instant and leave no gap", func(t *testing.T) {
		prev := Weekly(ist(2026, 11, 16, 23, 59))
		cur := Weekly(ist(2026, 11, 17, 0, 0))
		if !prev.End.Equal(cur.Start) {
			t.Errorf("previous End %s != current Start %s", fmtIST(prev.End), fmtIST(cur.Start))
		}
	})
}

// RPT-002: every weekly period from 2026 to 2027 is exactly 168 h and starts at IST midnight
// on a Tuesday. Catches any local-time or DST arithmetic.
func TestRPT002_EveryWeekIsSevenDaysAtIST(t *testing.T) {
	const week = 7 * 24 * time.Hour
	sched := ist(2026, 1, 5, 8, 0)
	mustWeekday(t, sched, time.Monday)
	end := ist(2028, 1, 1, 0, 0)
	for ; sched.Before(end); sched = sched.Add(week) {
		p := Weekly(sched)
		if span := p.End.Sub(p.Start); span != week {
			t.Errorf("Weekly(%s): span %s, want %s", fmtIST(sched), span, week)
			return
		}
		if s := p.Start.In(buildinfo.IST()); s.Hour() != 0 || s.Minute() != 0 || s.Weekday() != time.Tuesday {
			t.Errorf("Weekly(%s): Start %s is not Tuesday 00:00 IST", fmtIST(sched), fmtIST(p.Start))
			return
		}
		if want := sched.Format("2006-01-02"); p.ID() != want {
			t.Errorf("Weekly(%s).ID() = %q, want %q", fmtIST(sched), p.ID(), want)
			return
		}
	}
}

// RPT-002a: the Monday 01:00 night is inside the Monday report and not inside the next one.
// Every instant of three weeks belongs to exactly one weekly period (no gap, no overlap).
func TestRPT002a_MondayOneAMNightInOwnPeriod(t *testing.T) {
	night := ist(2026, 11, 23, 1, 0)
	if p := Weekly(ist(2026, 11, 23, 8, 0)); !p.Contains(night) {
		t.Errorf("Monday 08:00 report period %s..%s does not contain Monday 01:00 night",
			fmtIST(p.Start), fmtIST(p.End))
	}
	if p := Weekly(ist(2026, 11, 30, 8, 0)); p.Contains(night) {
		t.Errorf("next week's period contains the Monday 01:00 night (must be in exactly one report)")
	}
	if p := Weekly(ist(2026, 11, 16, 8, 0)); p.Contains(night) {
		t.Errorf("previous week's period contains the Monday 01:00 night")
	}
}

func TestRPT002a_NoGapNoOverlapAcrossWeeks(t *testing.T) {
	const day = 24 * time.Hour
	const step = 30 * time.Minute
	end := ist(2026, 12, 15, 0, 0)
	for ts := ist(2026, 11, 17, 0, 0); ts.Before(end); ts = ts.Add(step) {
		hits := 0
		for _, rep := range []time.Time{ts.Add(-7 * day), ts, ts.Add(7 * day)} {
			if Weekly(rep).Contains(ts) {
				hits++
			}
		}
		if hits != 1 {
			t.Fatalf("instant %s is in %d weekly periods, want exactly 1", fmtIST(ts), hits)
		}
	}
}

// RPT-003: monthly periods are calendar months in IST, including January, February (28/29 days),
// and the December-to-January rollover.
func TestRPT003_MonthlyCalendarMonths(t *testing.T) {
	cases := []struct {
		name               string
		sched              time.Time
		wantStart, wantEnd time.Time
		wantDays           int
		wantID, wantLabel  string
	}{
		{
			name:  "Jan 1 2027 08:30 reports December 2026 (year rollover)",
			sched: ist(2027, 1, 1, 8, 30), wantStart: ist(2026, 12, 1, 0, 0), wantEnd: ist(2027, 1, 1, 0, 0),
			wantDays: 31, wantID: "2026-12", wantLabel: "Dec 2026",
		},
		{
			name:  "Mar 1 2026 08:30 reports February 2026 (28 days)",
			sched: ist(2026, 3, 1, 8, 30), wantStart: ist(2026, 2, 1, 0, 0), wantEnd: ist(2026, 3, 1, 0, 0),
			wantDays: 28, wantID: "2026-02", wantLabel: "Feb 2026",
		},
		{
			name:  "Mar 1 2028 08:00 reports February 2028 (leap year, 29 days)",
			sched: ist(2028, 3, 1, 8, 0), wantStart: ist(2028, 2, 1, 0, 0), wantEnd: ist(2028, 3, 1, 0, 0),
			wantDays: 29, wantID: "2028-02", wantLabel: "Feb 2028",
		},
		{
			name:  "Dec 1 2026 00:00 opens the November report (30 days)",
			sched: ist(2026, 12, 1, 0, 0), wantStart: ist(2026, 11, 1, 0, 0), wantEnd: ist(2026, 12, 1, 0, 0),
			wantDays: 30, wantID: "2026-11", wantLabel: "Nov 2026",
		},
		{
			name:      "Nov 30 2026 23:59:59 IST is still the October report (31 days)",
			sched:     time.Date(2026, 11, 30, 23, 59, 59, 0, buildinfo.IST()),
			wantStart: ist(2026, 10, 1, 0, 0), wantEnd: ist(2026, 11, 1, 0, 0),
			wantDays: 31, wantID: "2026-10", wantLabel: "Oct 2026",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Monthly(tc.sched)
			checkPeriod(t, got, "monthly", tc.wantStart, tc.wantEnd, tc.wantID, tc.wantLabel)
			if span := got.End.Sub(got.Start); span != time.Duration(tc.wantDays)*24*time.Hour {
				t.Errorf("span = %s, want %d days", span, tc.wantDays)
			}
		})
	}
}

// RPT-003: every month of 2026..2028 is the previous calendar month, with its exact day count.
func TestRPT003_EveryMonthIn2026To2028(t *testing.T) {
	loc := buildinfo.IST()
	for y := 2026; y <= 2028; y++ {
		for m := time.January; m <= time.December; m++ {
			sched := time.Date(y, m, 1, 8, 0, 0, 0, loc)
			prevFirst := time.Date(y, m-1, 1, 0, 0, 0, 0, loc) // Go normalises month 0 to December of y-1
			wantEnd := time.Date(y, m, 1, 0, 0, 0, 0, loc)
			wantDays := time.Date(y, m, 0, 0, 0, 0, 0, loc).Day() // last day of the previous month
			got := Monthly(sched)
			if !got.Start.Equal(prevFirst) || !got.End.Equal(wantEnd) {
				t.Errorf("Monthly(%s) = [%s, %s), want [%s, %s)", fmtIST(sched),
					fmtIST(got.Start), fmtIST(got.End), fmtIST(prevFirst), fmtIST(wantEnd))
				continue
			}
			if span := got.End.Sub(got.Start); span != time.Duration(wantDays)*24*time.Hour {
				t.Errorf("Monthly(%s): span %s, want %d days", fmtIST(sched), span, wantDays)
			}
			if got.ID() != prevFirst.Format("2006-01") {
				t.Errorf("Monthly(%s).ID() = %q, want %q", fmtIST(sched), got.ID(), prevFirst.Format("2006-01"))
			}
		}
	}
}

// RPT-004: ParsePeriod accepts a weekly ID only when it is a Monday, and a monthly ID only as YYYY-MM.
func TestRPT004_ParsePeriod(t *testing.T) {
	t.Run("weekly report Monday parses to its period", func(t *testing.T) {
		got, err := ParsePeriod("weekly", "2026-11-23")
		if err != nil {
			t.Fatalf("ParsePeriod(weekly, 2026-11-23): unexpected error %v", err)
		}
		checkPeriod(t, got, "weekly", ist(2026, 11, 17, 0, 0), ist(2026, 11, 24, 0, 0),
			"2026-11-23", "2026-11-17..2026-11-23")
	})

	t.Run("weekly ID round-trips for Weekly periods", func(t *testing.T) {
		for _, sched := range []time.Time{ist(2026, 11, 23, 8, 0), ist(2027, 1, 4, 8, 0)} {
			want := Weekly(sched)
			got, err := ParsePeriod("weekly", want.ID())
			if err != nil {
				t.Fatalf("ParsePeriod(weekly, %q): unexpected error %v", want.ID(), err)
			}
			if !got.Start.Equal(want.Start) || !got.End.Equal(want.End) || got.ID() != want.ID() {
				t.Errorf("ParsePeriod(weekly, %q) = [%s, %s), want [%s, %s)", want.ID(),
					fmtIST(got.Start), fmtIST(got.End), fmtIST(want.Start), fmtIST(want.End))
			}
		}
	})

	t.Run("monthly YYYY-MM parses to its calendar month", func(t *testing.T) {
		got, err := ParsePeriod("monthly", "2026-11")
		if err != nil {
			t.Fatalf("ParsePeriod(monthly, 2026-11): unexpected error %v", err)
		}
		checkPeriod(t, got, "monthly", ist(2026, 11, 1, 0, 0), ist(2026, 12, 1, 0, 0),
			"2026-11", "Nov 2026")
	})

	t.Run("monthly leap February 2028 parses to 29 days", func(t *testing.T) {
		got, err := ParsePeriod("monthly", "2028-02")
		if err != nil {
			t.Fatalf("ParsePeriod(monthly, 2028-02): unexpected error %v", err)
		}
		checkPeriod(t, got, "monthly", ist(2028, 2, 1, 0, 0), ist(2028, 3, 1, 0, 0),
			"2028-02", "Feb 2028")
	})

	errCases := []struct {
		name string
		kind Kind
		id   string
	}{
		{"weekly on a Tuesday is rejected", "weekly", "2026-11-17"},
		{"weekly impossible date is rejected", "weekly", "2026-02-30"},
		{"weekly with month-only form is rejected", "weekly", "2026-11"},
		{"weekly empty ID is rejected", "weekly", ""},
		{"monthly month 13 is rejected", "monthly", "2026-13"},
		{"monthly month 00 is rejected", "monthly", "2026-00"},
		{"monthly with a day is rejected", "monthly", "2026-11-01"},
		{"unknown kind is rejected", "daily", "2026-11-23"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParsePeriod(tc.kind, tc.id); err == nil {
				t.Errorf("ParsePeriod(%q, %q): want error, got nil", tc.kind, tc.id)
			}
		})
	}
}

// RPT-005: periods are half-open [Start, End). A row at End belongs to the next period.
func TestRPT005_HalfOpenMembership(t *testing.T) {
	weekly := Weekly(ist(2026, 11, 23, 8, 0)) // period [Tue 11-17 00:00, Tue 11-24 00:00)
	weeklyCases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"Start (Tue 11-17 00:00 IST) is inside", ist(2026, 11, 17, 0, 0), true},
		{"one nanosecond before Start is outside", istNano(2026, 11, 16, 23, 59, 59, 999999999), false},
		{"one nanosecond before End is inside", istNano(2026, 11, 23, 23, 59, 59, 999999999), true},
		{"row scheduled_for == End (Tue 11-24 00:00 IST) is excluded", ist(2026, 11, 24, 0, 0), false},
		{"row scheduled_for == End given in UTC (Mon 18:30 UTC) is excluded",
			time.Date(2026, 11, 23, 18, 30, 0, 0, time.UTC), false},
	}
	for _, tc := range weeklyCases {
		t.Run("weekly: "+tc.name, func(t *testing.T) {
			if got := weekly.Contains(tc.at); got != tc.want {
				t.Errorf("Contains(%s) = %v, want %v", fmtIST(tc.at), got, tc.want)
			}
		})
	}

	// October report (mailed 1 Nov 08:00): the 1 Nov 00:00 and 01:00 nights are not October's.
	oct := Monthly(ist(2026, 11, 1, 8, 0))
	t.Run("monthly: last nanosecond of October is inside", func(t *testing.T) {
		if at := istNano(2026, 10, 31, 23, 59, 59, 999999999); !oct.Contains(at) {
			t.Errorf("October period does not contain %s", fmtIST(at))
		}
	})
	t.Run("monthly: row scheduled_for == End (1 Nov 00:00 IST) is excluded", func(t *testing.T) {
		if at := ist(2026, 11, 1, 0, 0); oct.Contains(at) {
			t.Errorf("October period contains %s (End must be excluded)", fmtIST(at))
		}
	})
	t.Run("monthly: the 1 Nov 01:00 night is in the November report, not October", func(t *testing.T) {
		night := ist(2026, 11, 1, 1, 0)
		if oct.Contains(night) {
			t.Errorf("October period contains the 1 Nov 01:00 night")
		}
		if nov := Monthly(ist(2026, 12, 1, 8, 0)); !nov.Contains(night) {
			t.Errorf("November period (report 1 Dec 08:00) does not contain the 1 Nov 01:00 night")
		}
	})
}
