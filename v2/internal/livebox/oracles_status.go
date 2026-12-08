//go:build livebox

package livebox

import (
	"fmt"
	"strings"
	"time"

	"aam/internal/watchdog"
)

// Markup anchors of the /status page. They come from web/templates/status.html and layout.html, and the
// oracle reads them as plain strings, so a template change that moves one fails the check loudly.
const (
	// statAnchorWeek: the "This week" section, present on every healthy status page.
	statAnchorWeek = `id="week-title"`
	// statAnchorHero: hero colour "green" (h_status.go: worst colour of the hero rows).
	statAnchorHero = `<section class="hero green"`
	// statAnchorBanner: a banner at the top (mail, clock, restore). None on a healthy day.
	statAnchorBanner = `<div class="banner `
	// statAnchorPrompt: "Decisions for you". None on a healthy day.
	statAnchorPrompt = `<article class="prompt">`
	// statAnchorRow: one hero row, per target x expected FY pass.
	statAnchorRow = `<li class="row `
	// statAnchorWeekRow: one week row per destination.
	statAnchorWeekRow = `<th scope="row">`
	// statAnchorWeekCell: one day cell of a week row.
	statAnchorWeekCell = `<span class="dash-day">`
	// statWeekDays is the number of cells in one week row (Monday to Sunday).
	statWeekDays = 7
	// statErrorTitle and statErrorCode mark the program-error pages (gate.go gateBroken).
	statErrorTitle = "AAM Backup cannot read the backup database"
	statErrorCode  = "AAM-SYS-"
)

// CheckStatusPage (GO-STAT-01): one GET /status as viewer on a healthy day. code is the HTTP status,
// body the HTML. expectedRows is targets x expected FY passes (hero rows); expectedWeekRows is the number of
// targets (the template draws one "This week" row per target, each with 7 day cells).
func CheckStatusPage(code int, body string, expectedRows, expectedWeekRows int) Check {
	c := Check{
		ID: "GO-STAT-01",
		Expected: fmt.Sprintf("HTTP 200, status page, hero green, no banner or prompt, %d hero rows, %d week rows of %d days",
			expectedRows, expectedWeekRows, statWeekDays),
	}
	rows := strings.Count(body, statAnchorRow)
	weekRows := strings.Count(body, statAnchorWeekRow)
	days := strings.Count(body, statAnchorWeekCell)
	banners := strings.Count(body, statAnchorBanner)
	prompts := strings.Count(body, statAnchorPrompt)
	c.Observed = fmt.Sprintf("code=%d rows=%d weekrows=%d days=%d banners=%d prompts=%d",
		code, rows, weekRows, days, banners, prompts)

	var problems []string
	if code != 200 {
		problems = append(problems, fmt.Sprintf("HTTP %d, want 200", code))
	}
	if !strings.Contains(body, statAnchorWeek) {
		problems = append(problems, "page has no week section (not the status page)")
	}
	if !strings.Contains(body, statAnchorHero) {
		problems = append(problems, "hero is not green")
	}
	if banners != 0 {
		problems = append(problems, fmt.Sprintf("%d banner(s) shown", banners))
	}
	if prompts != 0 {
		problems = append(problems, fmt.Sprintf("%d decision prompt(s) shown", prompts))
	}
	if rows != expectedRows {
		problems = append(problems, fmt.Sprintf("%d hero rows, want %d", rows, expectedRows))
	}
	if weekRows != expectedWeekRows {
		problems = append(problems, fmt.Sprintf("%d week rows, want %d", weekRows, expectedWeekRows))
	}
	if want := expectedWeekRows * statWeekDays; days != want {
		problems = append(problems, fmt.Sprintf("%d week days, want %d", days, want))
	}
	return statVerdict(c, problems)
}

// CheckStatusFetch (GO-STAT-02): login and GET /status answered. code is the final HTTP status and body
// the response. No 5xx, and no program-error page.
func CheckStatusFetch(code int, body string) Check {
	c := Check{ID: "GO-STAT-02", Expected: "login and GET /status answer below 500, no program-error page"}
	c.Observed = fmt.Sprintf("code=%d bytes=%d", code, len(body))
	var problems []string
	if code < 200 || code >= 500 {
		problems = append(problems, fmt.Sprintf("HTTP %d", code))
	}
	if strings.Contains(body, statErrorTitle) || strings.Contains(body, statErrorCode) {
		problems = append(problems, "program-error page in response")
	}
	return statVerdict(c, problems)
}

// CheckWatchdog (GO-STAT-03): watchdog.EvaluateDest per destination at now (run it at both probes, 09:00
// and 23:30). On a healthy day no destination missed its last due backup. installedAt and serviceAlive are
// passed to the rule as the watchdog passes them.
func CheckWatchdog(dests []watchdog.DestInput, now, installedAt time.Time, serviceAlive bool) Check {
	c := Check{
		ID:       "GO-STAT-03",
		Expected: fmt.Sprintf("no destination missed its last due backup at %s", now.Format(time.RFC3339)),
	}
	if len(dests) == 0 {
		c.Verdict = NotRun
		c.Observed = "no targets"
		return c
	}
	var missed []string
	seen := make([]string, 0, len(dests))
	for _, d := range dests {
		res := watchdog.EvaluateDest(d, now, installedAt, serviceAlive)
		seen = append(seen, fmt.Sprintf("%s=%t", d.Name, res.Missed))
		if res.Missed {
			missed = append(missed, fmt.Sprintf("%s missed: %s", d.Name, res.Why))
		}
	}
	c.Observed = strings.Join(seen, " ")
	return statVerdict(c, missed)
}

// statVerdict sets PASS when there are no problems, FAIL with the problems as evidence otherwise.
func statVerdict(c Check, problems []string) Check {
	if len(problems) == 0 {
		c.Verdict = Pass
		return c
	}
	c.Verdict = Fail
	c.Evidence = problems
	return c
}
