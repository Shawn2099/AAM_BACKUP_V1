package web

// The completed report periods that the dashboard offers for download and email (17 s6.13).
//
// The period math is package report (16 s6.1: Weekly, Monthly, ParsePeriod). The list window rules of 17
// s6.13 stay here: a period is listed when it has ended, starts within reportRetentionDays before now and
// does not start before the install time. All times are IST.

import (
	"time"

	"aam/internal/buildinfo"
	"aam/internal/report"
)

// reportRetentionDays is the period window of the list (03 s9 RetentionDays): a period is listed only when
// it starts within this many days before now.
const reportRetentionDays = 90

// reportWeeklyShown caps the weekly list at the last 12 completed weeks (the list of WEB-805 holds 12 weeks
// at 2026-11-27; the 90-day window alone can give 13).
const reportWeeklyShown = 12

// completedReportPeriods returns the completed weekly periods (newest first, at most reportWeeklyShown) and
// the completed monthly periods, both starting within reportRetentionDays before now and on or after the
// install time. A zero installedAt (no installed_at setting) applies no install cut. A period is completed
// when its End is not after now.
func completedReportPeriods(now, installedAt time.Time) (weekly, monthly []report.Period) {
	windowStart := now.AddDate(0, 0, -reportRetentionDays)
	// keep reports whether p is listed; stop reports that p and every older period are out of the window.
	keep := func(p report.Period) (listed, stop bool) {
		switch {
		case p.End.After(now):
			return false, false
		case p.Start.Before(windowStart):
			return false, true
		case !installedAt.IsZero() && p.Start.Before(installedAt):
			return false, true
		}
		return true, false
	}

	// report.Weekly(t) is the Monday-to-Sunday week that ends at the report Monday on or before t (2.1 #43); the
	// period before it is one week earlier.
	for i := 0; len(weekly) < reportWeeklyShown; i++ {
		p := report.Weekly(now.AddDate(0, 0, -7*i))
		listed, stop := keep(p)
		if stop {
			break
		}
		if listed {
			weekly = append(weekly, p)
		}
	}

	// report.Monthly(t) is the calendar month before the month of t. The anchor is the 1st of the month
	// (IST), so that the month arithmetic cannot overflow a short month.
	ist := now.In(buildinfo.IST())
	for i := 0; ; i++ {
		anchor := time.Date(ist.Year(), ist.Month()-time.Month(i), 1, 0, 0, 0, 0, buildinfo.IST())
		p := report.Monthly(anchor)
		listed, stop := keep(p)
		if stop {
			break
		}
		if listed {
			monthly = append(monthly, p)
		}
	}
	return weekly, monthly
}
