//go:build livebox

package livebox

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// Oracle rules for the 2.1 wave 1 behaviour (issue #102) and for the whole-drive lane. Everything here is pure:
// rows, mails and page text go in, a Check comes out.

// reportMaxRetryRows is the most retry rows one report occurrence may hold: the first try is the planned row, each
// failed mail send gets one retry row 30 minutes later, and the tries stop at report.MailRetryMax (6, #56). The
// issue allows six retry rows, one more than the product ever writes.
const reportMaxRetryRows = 6

// reportRetryGap is the wait between two tries of a report mail (report.MailRetryDelay).
const reportRetryGap = 30 * time.Minute

func isReportJobName(job string) bool { return job == "weekly_report" || job == "monthly_report" }

func isMailFault(code *string) bool {
	return code != nil && (*code == faults.CodeMAIL01 || *code == faults.CodeMAIL02)
}

// matchReportRows is matchPassRows for a report job (2.1 #56). A report mail that fails is tried again 30 minutes
// later as a retry row: the same scheduled_for, trigger "retry", reason "mail". One planned pass is one
// occurrence. Its rows may be a first try, then up to reportMaxRetryRows retry rows, every row but the last
// FAILED with a mail fault. The last row decides: its status must be in Allowed, or it is a QUEUED retry that is
// not due yet (a lane that ends within 2.5 h of a failed send leaves one). A last row FAILED with a mail fault is
// a report that never went out, and fails the oracle; lanes that break the mail server on purpose excuse it.
func matchReportRows(job, day string, passes []PlannedPass, runs []store.Run, now time.Time) (violations, expected, observed []string) {
	mine := dayRunsOf(runs, job, day)
	var groups [][]store.Run
	for _, r := range mine {
		n := len(groups)
		if n > 0 && groups[n-1][0].ScheduledFor.Equal(r.ScheduledFor) {
			groups[n-1] = append(groups[n-1], r)
			continue
		}
		groups = append(groups, []store.Run{r})
	}
	for _, g := range groups {
		sort.SliceStable(g, func(i, j int) bool { return g[i].ID < g[j].ID })
	}
	for i, p := range passes {
		expected = append(expected, fmt.Sprintf("%s %s (retries allowed)", passKey(p.Target, p.FY, p.Order), strings.Join(p.Allowed, "|")))
		if i >= len(groups) {
			violations = append(violations, fmt.Sprintf("%s: no %s row for %s", day, job, passKey(p.Target, p.FY, p.Order)))
		}
	}
	for i, g := range groups {
		for _, r := range g {
			observed = append(observed, fmt.Sprintf("%s %s %s", passKey(r.Target, r.FY, r.PassOrder), r.Trigger, r.Status))
		}
		if i >= len(passes) {
			violations = append(violations, fmt.Sprintf("%s: unexpected %s occurrence at %s (%d rows)", day, job, g[0].ScheduledFor.Format(time.RFC3339), len(g)))
			continue
		}
		violations = append(violations, reportOccurrenceViolations(job, day, passes[i].Allowed, g, now)...)
	}
	return violations, expected, observed
}

// reportOccurrenceViolations checks the rows of one report occurrence (oldest first).
func reportOccurrenceViolations(job, day string, allowed []string, g []store.Run, now time.Time) []string {
	var v []string
	if len(g)-1 > reportMaxRetryRows {
		v = append(v, fmt.Sprintf("%s: %s has %d retry rows, at most %d", day, job, len(g)-1, reportMaxRetryRows))
	}
	for i, r := range g {
		last := i == len(g)-1
		if i > 0 {
			if r.Trigger != "retry" || r.Reason == nil || *r.Reason != "mail" {
				v = append(v, fmt.Sprintf("%s: %s row %d is try %d but has trigger %q reason %v, want retry/mail", day, job, r.ID, i+1, r.Trigger, deref(r.Reason)))
			}
			prev := g[i-1]
			if prev.EndedAt != nil && r.NotBefore != nil {
				if gap := r.NotBefore.Sub(*prev.EndedAt); gap != reportRetryGap {
					v = append(v, fmt.Sprintf("%s: %s retry row %d is set %s after the failed try, want %s", day, job, r.ID, gap, reportRetryGap))
				}
			}
		}
		if !last {
			if r.Status != "FAILED" || !isMailFault(r.FaultCode) {
				v = append(v, fmt.Sprintf("%s: %s row %d has a retry after it but is %s (fault %v), want FAILED with a mail fault", day, job, r.ID, r.Status, deref(r.FaultCode)))
			}
			continue
		}
		switch {
		case containsString(allowed, r.Status):
		case r.Status == "QUEUED" && i > 0 && r.NotBefore != nil && r.NotBefore.After(now):
			// the lane ended while the next try was still waiting (GO-ROWS-03 does not count it either)
		default:
			v = append(v, fmt.Sprintf("%s: %s last row %d is %s (fault %v), want %v or a QUEUED retry not yet due", day, job, r.ID, r.Status, deref(r.FaultCode), allowed))
		}
	}
	return v
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// CheckReportRetryChain (GO-ROWS-06) judges the retry rows of every report occurrence of one day on their own:
// the chain shape of #56, whatever the planned passes say. It is the record of what the retry did.
func CheckReportRetryChain(day string, runs []store.Run, now time.Time) Check {
	var v, seen []string
	for _, job := range []string{"weekly_report", "monthly_report"} {
		mine := dayRunsOf(runs, job, day)
		byAt := map[time.Time][]store.Run{}
		var ats []time.Time
		for _, r := range mine {
			if _, ok := byAt[r.ScheduledFor]; !ok {
				ats = append(ats, r.ScheduledFor)
			}
			byAt[r.ScheduledFor] = append(byAt[r.ScheduledFor], r)
		}
		for _, at := range ats {
			g := byAt[at]
			sort.SliceStable(g, func(i, j int) bool { return g[i].ID < g[j].ID })
			if len(g) > 1 {
				seen = append(seen, fmt.Sprintf("%s %s: %d tries", job, at.Format("15:04"), len(g)))
			}
			// the chain shape only: allowed is the healthy status list, so a FAILED last row stays a violation
			v = append(v, reportOccurrenceViolations(job, day, []string{"SUCCESS"}, g, now)...)
		}
	}
	return newOracleResult("GO-ROWS-06", day, "report retry rows: retry/mail trigger, 30 min apart, at most 6, last row decides", seen, v)
}

// ------------------------------------------------------------------ status page (#36 #38 #45 #47 #52)

var (
	statRowRE   = regexp.MustCompile(`<li class="row (green|amber|red|off|grey)"><span class="row-label">([^<]*)</span>: <span class="row-text">([^<]*)</span>`)
	statHeroRE  = regexp.MustCompile(`<section class="hero (green|amber|red|off|grey)"`)
	statNoThisY = "(this year)"
)

// StatusRow is one hero row of the status page.
type StatusRow struct {
	Colour, Label, Text string
}

// StatusRows lists the hero rows of a /status page in page order.
func StatusRows(body string) []StatusRow {
	var out []StatusRow
	for _, m := range statRowRE.FindAllStringSubmatch(body, -1) {
		out = append(out, StatusRow{Colour: m[1], Label: m[2], Text: m[3]})
	}
	return out
}

// StatusHero is the colour of the hero ("" when the page has none).
func StatusHero(body string) string {
	if m := statHeroRE.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// ExpectedHeroRows is the hero row count of a healthy page: in year mode one row per year pass of each target
// (the whole-drive row is no longer shown, P212); in whole-drive mode one whole-drive row per target and no year
// row (#38). yearPasses is the pass count per target of the last occurrence.
func ExpectedHeroRows(wholeDrive bool, targets int, yearPasses map[string]int) int {
	if wholeDrive {
		return targets
	}
	n := 0
	for _, c := range yearPasses {
		n += c
	}
	return n
}

// CheckStatusWholeDrive (GO-STAT-04) judges the status page of a healthy whole-drive night (#38): green, one
// "Whole drive" row per target, no "(this year)" row, no "Open problem" row.
func CheckStatusWholeDrive(code int, body string, targets int) Check {
	c := Check{ID: "GO-STAT-04", Expected: fmt.Sprintf("HTTP 200, hero green, %d Whole drive rows, no (this year) row, no Open problem row", targets)}
	rows := StatusRows(body)
	var labels []string
	var problems []string
	whole := 0
	for _, r := range rows {
		labels = append(labels, r.Colour+":"+r.Label)
		switch {
		case strings.HasPrefix(r.Label, "Whole drive"):
			whole++
			if r.Colour != "green" {
				problems = append(problems, fmt.Sprintf("row %q is %s (%s)", r.Label, r.Colour, r.Text))
			}
		case strings.Contains(r.Label, statNoThisY):
			problems = append(problems, fmt.Sprintf("a year row %q in whole-drive mode (#38)", r.Label))
		case r.Label == "Open problem":
			problems = append(problems, fmt.Sprintf("an Open problem row on a healthy night: %s", r.Text))
		default:
			problems = append(problems, fmt.Sprintf("unexpected row %q", r.Label))
		}
	}
	c.Observed = fmt.Sprintf("code=%d hero=%s rows=%v", code, StatusHero(body), labels)
	if code != 200 {
		problems = append(problems, fmt.Sprintf("HTTP %d, want 200", code))
	}
	if StatusHero(body) != "green" {
		problems = append(problems, "hero is "+StatusHero(body)+", want green")
	}
	if whole != targets {
		problems = append(problems, fmt.Sprintf("%d Whole drive rows, want %d", whole, targets))
	}
	return statVerdict(c, problems)
}

// CheckStatusProblemRow (GO-STAT-05) judges a page that must show a problem (#45, #52): the hero is not green,
// and a row of the wanted colour mentions text (an incident title, matched case-insensitively). A hidden problem
// behind a green page is the bug the "Open problem" row removed.
func CheckStatusProblemRow(body, wantColour, text string) Check {
	c := Check{ID: "GO-STAT-05", Expected: fmt.Sprintf("hero not green and a %s row mentioning %q", wantColour, text)}
	rows := StatusRows(body)
	var problems []string
	found := false
	var seen []string
	for _, r := range rows {
		seen = append(seen, r.Colour+":"+r.Label+": "+r.Text)
		if r.Colour == wantColour && strings.Contains(strings.ToLower(r.Label+" "+r.Text), strings.ToLower(text)) {
			found = true
		}
	}
	c.Observed = fmt.Sprintf("hero=%s rows=%v", StatusHero(body), seen)
	if StatusHero(body) == "green" || StatusHero(body) == "" {
		problems = append(problems, "hero is "+StatusHero(body)+" while a problem is open")
	}
	if !found {
		problems = append(problems, fmt.Sprintf("no %s row mentions %q", wantColour, text))
	}
	return statVerdict(c, problems)
}

// ------------------------------------------------------------------ mail rules (#56 #57, AAM-DEL-01)

// SentMail is one SENT notification with the fault code of its incident ("" when it has none).
type SentMail struct {
	Kind, Code, Subject string
	At                  time.Time
	IncidentKey         string
}

// CountMails counts mails of kind and code ("" = any code) between from (inclusive) and to (exclusive).
func CountMails(mails []SentMail, kind, code string, from, to time.Time) int {
	n := 0
	for _, m := range mails {
		if m.Kind == kind && (code == "" || m.Code == code) && !m.At.Before(from) && m.At.Before(to) {
			n++
		}
	}
	return n
}

// CheckDeletionNoticeResolved (GO-MAIL-02) judges the night after a large-deletion notice (AAM-DEL-01 is a notice,
// not a fault): the incident closes on the next good night and sends one RESOLVED mail for it. dayAfter is that
// night's IST day, noticeSent how many AAM-DEL-01 ACTION mails went out the day before, and resolved how many
// RESOLVED mails for AAM-DEL-01 went out on dayAfter.
func CheckDeletionNoticeResolved(dayAfter string, noticeSent, resolved int) Check {
	c := Check{ID: "GO-MAIL-02", Day: dayAfter, Expected: "one RESOLVED mail for AAM-DEL-01 per notice, on the night after it", Observed: fmt.Sprintf("notices=%d resolved=%d", noticeSent, resolved)}
	if noticeSent == 0 {
		c.Verdict, c.Observed = NotRun, "no large-deletion notice the day before"
		return c
	}
	var p []string
	if resolved != noticeSent {
		p = append(p, fmt.Sprintf("%d AAM-DEL-01 notice mail(s) the day before, %d RESOLVED mail(s), want equal", noticeSent, resolved))
	}
	return statVerdict(c, p)
}

// ListAllRuns reads every runs row, newest first (the lane's whole-drive oracles read the whole table).
func ListAllRuns(ctx context.Context, db *store.DB) ([]store.Run, error) { return listAllRuns(ctx, db) }
