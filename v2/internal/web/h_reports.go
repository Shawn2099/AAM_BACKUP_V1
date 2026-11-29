package web

// GET /reports (17 s6.13, viewer): the completed weekly and monthly report periods, newest first, each with
// its .html and .csv link. The download route /reports/{kind}/{file} is M6 and is not registered here.
//
// The period math (16 s6.1) is kept here as pure functions until package report exists. All times are IST.

import (
	"net/http"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// reportRetentionDays is the period window of the list (03 s9 RetentionDays): a period is listed only when
// it starts within this many days before now.
const reportRetentionDays = 90

// reportWeeklyShown caps the weekly list at the last 12 completed weeks (the list of WEB-805 holds 12 weeks
// at 2026-11-27; the 90-day window alone can give 13).
const reportWeeklyShown = 12

// reportPeriod is one report period, half-open [Start, End) in IST (16 s6.1).
type reportPeriod struct {
	ID    string // weekly: the report Monday "2026-11-23"; monthly: "2026-10"
	Label string
	Start time.Time
	End   time.Time
}

// reportsPage is the data of reports.html.
type reportsPage struct {
	layoutData
	Weekly  []reportPeriod
	Monthly []reportPeriod
}

// reportsHandler is GET /reports (17 s6.13).
func reportsHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		now := clockOf(d)()
		raw, _, err := d.Store.GetSetting(r.Context(), store.KeyInstalledAt)
		if err != nil {
			log.Error("reports_page", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		weekly, monthly := completedReportPeriods(now, parseInstalledAt(raw))
		body, err := renderPage("reports", reportsPage{
			layoutData: layoutData{Title: "Reports", Nav: navFor(roleOf(r.Context()))},
			Weekly:     weekly,
			Monthly:    monthly,
		})
		if err != nil {
			log.Error("render", "page", "reports", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// reportMondayOf returns the report Monday of the week that contains t: the IST date of t, moved back to its
// Monday, at 00:00 IST (16 s6.1 Weekly, mon = d - ((weekday(d)+6) mod 7)).
func reportMondayOf(t time.Time) time.Time {
	ist := t.In(buildinfo.IST())
	d := time.Date(ist.Year(), ist.Month(), ist.Day(), 0, 0, 0, 0, buildinfo.IST())
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// weeklyPeriodOf is the weekly period of the report Monday mon: Start is the Tuesday before it (00:00 IST),
// End is the Tuesday after it (00:00 IST) (16 s6.1 Weekly).
func weeklyPeriodOf(mon time.Time) reportPeriod {
	start := mon.AddDate(0, 0, -6)
	end := mon.AddDate(0, 0, 1)
	return reportPeriod{
		ID:    mon.Format("2006-01-02"),
		Label: start.Format("2006-01-02") + ".." + mon.Format("2006-01-02"),
		Start: start,
		End:   end,
	}
}

// monthlyPeriodOf is the calendar month that starts at first (00:00 IST, the 1st). ID is the month of Start
// (16 s6.1 Monthly).
func monthlyPeriodOf(first time.Time) reportPeriod {
	return reportPeriod{
		ID:    first.Format("2006-01"),
		Label: first.Format("Jan 2006"),
		Start: first,
		End:   first.AddDate(0, 1, 0),
	}
}

// completedReportPeriods returns the completed weekly periods (newest first, at most reportWeeklyShown) and
// the completed monthly periods, both starting within reportRetentionDays before now and on or after the
// install time. A zero installedAt (no installed_at setting) applies no install cut. A period is completed
// when its End is not after now.
func completedReportPeriods(now, installedAt time.Time) (weekly, monthly []reportPeriod) {
	windowStart := now.AddDate(0, 0, -reportRetentionDays)
	// keep reports whether p is listed; stop reports that p and every older period are out of the window.
	keep := func(p reportPeriod) (listed, stop bool) {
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

	mon := reportMondayOf(now)
	for i := 0; len(weekly) < reportWeeklyShown; i++ {
		p := weeklyPeriodOf(mon.AddDate(0, 0, -7*i))
		listed, stop := keep(p)
		if stop {
			break
		}
		if listed {
			weekly = append(weekly, p)
		}
	}

	ist := now.In(buildinfo.IST())
	first := time.Date(ist.Year(), ist.Month(), 1, 0, 0, 0, 0, buildinfo.IST())
	for i := 0; ; i++ {
		p := monthlyPeriodOf(first.AddDate(0, -i, 0))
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
