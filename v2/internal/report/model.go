package report

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/store"
)

// Badge is the report badge (16 s6.5).
type Badge string

const (
	BadgeProtected       Badge = "Safe"
	BadgeAttentionNeeded Badge = "Needs Attention"
	BadgeAtRisk          Badge = "At Risk"
	// BadgeNotInstalled is a period that ended before the install (UI-M1): nothing could be backed up in it, so
	// it is neither at risk nor protected.
	BadgeNotInstalled Badge = "Not Set Up Yet"
)

// Input is everything Build reads. run.go fills it from the store; Build does no I/O (16 s3).
type Input struct {
	Kind          Kind
	Period        Period
	FirmName      string
	GeneratedAt   time.Time
	AppVersion    string
	Targets       []TargetInput
	OpenIncidents []store.Incident
	Notifications []store.Notification
	// DashboardURL is the public dashboard base address (notify.DashboardURL, no trailing slash).
	// The HTML body links to DashboardURL + "/status" and shows its host in the footer (16 s6.7).
	DashboardURL string
	// OffTargets are the configured destinations whose schedule is "off" (P165). They are not in Targets: no
	// nights, no checks, no badge rules; the report only says they are off and since when.
	OffTargets []OffTargetInput
	// InstalledAt is when the program was installed (zero when unknown). A destination never checked warns
	// about a missing full check only once the install is verify.CheckOverdueAge old.
	InstalledAt time.Time
	// WholeFolder is true in whole-folder mode (source.mode whole_drive): the backup rows have no year, and the
	// empty-source line reads the newest row with no year instead of the current year's (#98).
	WholeFolder bool
	// Audit are the audit rows of the period, for "Who Did What" (P281).
	Audit []store.AuditEvent
	// WeeklyReportOn says that jobs.weekly_report is on, so that the footer may promise the weekly report.
	WeeklyReportOn bool
}

// OffTargetInput is one destination that is turned off (P165). Since is when the service first saw it off
// (store.KeyDestModeSince), nil when not known.
type OffTargetInput struct {
	Target string
	Since  *time.Time
}

// TargetInput is one enabled target's rows for the period (16 s3).
type TargetInput struct {
	Target      string
	FirstUpload bool
	// ManualOnly is a destination whose schedule is "manual" (P165): it has no nights, only Run now.
	ManualOnly bool
	// BaselineSince is store.KeyBaselineSince of the target (zero when not set): when this destination's
	// backups started. With the install time, the later one starts the 14-day clock of a never-checked
	// destination, so a NAS added to an old install does not warn at once.
	BaselineSince time.Time
	BackupRows    []store.Run
	AuditRows     []store.Run
	// CheckRows are the candidates for the last full check of each year, of any age: the newest terminal
	// weekly_audit row ("Verify Now") and the newest backup row whose detail.full_check records a check that ran
	// (check nights, P118, P120). Build keeps the newest per year.
	CheckRows       []store.Run
	NewestGoodPerFY []store.Run
	LastGood        *store.Run
}

// Model is the pure report model (16 s3).
type Model struct {
	Kind           Kind
	Period         Period
	WeeklyReportOn bool // jobs.weekly_report is on: the footer promises the weekly report
	FirmName       string
	GeneratedAt    time.Time
	AppVersion     string
	Badge          Badge
	BadgeReasons   []string
	NoBackups      bool
	Targets        []TargetSummary
	OpenDecisions  []OpenItem
	// OpenFaults are the incidents still open at GeneratedAt that OpenDecisions does not list, oldest first
	// (P164: open faults are listed in the weekly report rather than mailed again).
	OpenFaults []OpenItem
	// OffTargets are the destinations that are turned off (P165).
	OffTargets []OffTarget
	Exceptions []Exception
	Mail       MailLine
	Timeline   []TimelineDay
	// NotInstalled is a period that ended at or before Input.InstalledAt (UI-M1): Badge is BadgeNotInstalled and
	// no badge rule applies; Run sends no mail for it.
	NotInstalled bool
	// DashboardURL is copied from Input (16 s3); the renderers read it, Build does not use it.
	DashboardURL string
	// People are the actions of people in the period (P281); PeopleMore is the number of those not listed.
	People     []PersonAction
	PeopleMore int
}

// TargetSummary is one target's part of the model (16 s3).
type TargetSummary struct {
	Target, Label           string
	NightsGood, NightsTotal int
	LastGoodAt              *time.Time
	Data                    []FYData
	LastChecks              []CheckLine // the last full check of each year, in FY order
	FirstUpload             bool
	ManualOnly              bool // the schedule is "manual" (P165)
	// LastFinishedCheck is the newest full check of any year that finished (verify.CheckFinished), nil if none.
	LastFinishedCheck *time.Time
	// CheckOverdue: no finished full check for verify.CheckOverdueAge (P165). Never during the first upload.
	CheckOverdue bool
	// EmptyYear is status.EmptyYearText when the newest finished row of the current year found its folder empty
	// (status.EmptyCurrentYear, #36); "" otherwise.
	EmptyYear string
	// FilesSeries is the number of files protected at the end of each day of the period that had a good backup
	// (the monthly trend). Built from the run rows only (dest_files + transferred - deleted, summed over the years).
	FilesSeries []FilesPoint
	// PeriodChecks is every weekly check that ended in the period, oldest first (Week By Week).
	PeriodChecks []CheckLine
}

// FilesPoint is the files protected on one IST day ("2006-01-02").
type FilesPoint struct {
	Date  string
	Files int64
}

// CheckState is the result of a weekly check as a state for the renderers (pill colour and icon).
type CheckState string

const (
	CheckPassed      CheckState = "passed"      // the copy matched, or AAM Backup repaired the differences
	CheckDifferences CheckState = "differences" // differences remain
	CheckNotFinished CheckState = "notfinished" // the check did not finish, could not run, or the row failed
)

// NightState is what one night of one destination looks like in the strips and the calendar. Four shapes: circle
// with a tick, triangle, circle with a cross, dash.
type NightState string

const (
	NightSafe    NightState = "safe"    // a good night
	NightSkipped NightState = "skipped" // a good night, but AAM Backup skipped some files (SKIPPED_FILES)
	NightNotGood NightState = "notgood" // not good: did not run (a gap) or ran and did not end good (failed, partial...)
	NightNone    NightState = "none"    // no night was due, or none was recorded
)

// Night is one cell of the timeline: the state, how many nights the cell stands for (a gap row can stand for
// several, but Build has no schedule to place them on other days) and the status label.
type Night struct {
	State NightState
	Count int
	Label string
}

// OffTarget is one destination that is turned off (P165).
type OffTarget struct {
	Target, Label string
	Since         *time.Time // nil when not known
}

// FYData is the data protected for one FY (16 s3).
type FYData struct {
	FY    string
	Files int64
	Bytes *int64
}

// CheckLine is the last full check of one year: a weekly_audit row ("Verify Now") or a backup row of a check
// night with detail.full_check, whichever is newer.
type CheckLine struct {
	FY     string
	Label  string    // for example "Correct", "AAM Backup repaired 3 files", "Differences remain (2 files)", "Not finished"
	At     time.Time // when the row ended
	Result string    // a verify.Full* result; "" for a weekly_audit status without one (FAILED, MISSED)
	RunID  int64
	State  CheckState
}

// OpenItem is one open decision (16 s3).
type OpenItem struct {
	Title, Target, FY, Code string
	Since                   time.Time
	Class                   string
}

// Exception is one attention or action row (16 s3).
type Exception struct {
	Date                                 string
	Target, FY, StatusLabel, Code, Title string
	RunID                                int64
	// Action is true for a row that needs action (failed, missed, stopped...), false for one that needs attention
	// (some files skipped, not complete...). The renderers draw a cross for the first and a triangle for the second.
	Action bool
}

// MailLine is the mail-delivery line (16 s3).
type MailLine struct {
	Sent, Failed int
	Text         string
}

// TimelineDay is one IST date of the period (16 s3).
type TimelineDay struct {
	Date  string
	Cells map[string]string
	// Nights has the state of each destination's night, next to the label in Cells.
	Nights map[string]Night
}

// Vocabulary of the rows and incidents Build reads (03 s3.2, s3.4, s7.3).
const (
	jobBackup           = "backup"
	jobWeeklyAudit      = "weekly_audit"
	triggerScheduled    = "scheduled"
	triggerRetry        = "retry"
	reasonFirstUpload   = "first_upload"
	incidentKindAction  = "ACTION"
	incidentKindWarning = "WARNING"
	mailSent            = "SENT"
	mailFailedTemp      = "FAILED_TEMP"
	mailFailedPerm      = "FAILED_PERM"
	mailNoRecipients    = "NO_RECIPIENTS"
)

// Fixed texts (16 s6.4, s6.5).
const (
	reasonNoBackups = "No backups recorded in this period"
	// reasonNotInstalled is followed by the install date (UI-M1).
	reasonNotInstalled = "AAM Backup was not installed in this period. Install date: "
	mailWorkingText    = "No email failed in this period."
	mailProblemsFmt    = "Email problems: AAM Backup could not send %d of %s in this period. Open the dashboard."
	noNightCell        = "-"
)

var (
	// AT RISK rule 3: ACTION incidents of these classes.
	atRiskIncidentClasses = map[string]bool{
		"run_failed": true, "blocked": true, "crash_loop": true, "stale": true,
		"clock": true, "final": true, "audit": true, "yearfolder": true,
		"serial": true, "snapshot": true, "deletion": true, // 2.1 #45: critical report-only incidents
	}
	// ATTENTION rule 6: these classes, or any WARNING incident. copy_only (P43) and retired_changed (P13)
	// are gone; migration 002 closes their open incidents.
	attentionIncidentClasses = map[string]bool{
		"locked": true, "shutdown": true, "names": true,
		"mail": true, // #99: a report that could not be mailed (#56), a dashboard-only incident of kind NONE
	}
	// Open decisions listed for the owner (16 s6.4).
	decisionClasses = map[string]bool{
		"blocked": true, "locked": true, "final": true,
	}
)

// runDetail is the part of runs.detail_json that the report reads (03 s3.6). A key that is missing
// or has the wrong type stays zero, so a malformed detail never fails the build.
type runDetail struct {
	MissedCount *int `json:"missed_count"`
	LockedCount int  `json:"locked_count"`
	DestSize    *struct {
		Bytes *int64 `json:"bytes"`
	} `json:"dest_size"`
}

// nightGroup is one scheduled occurrence of a target (16 s6.2). A gap row stands for count nights.
type nightGroup struct {
	scheduledFor time.Time
	count        int
	good         bool
	label        string
	state        NightState
}

// targetCheck is what Build keeps per target for the badge rules and the timeline.
type targetCheck struct {
	sum         TargetSummary
	periodCheck []CheckLine // the newest check of each year among the period's rows
	groups      []nightGroup
}

// taggedRun is an exception row with its target, before sorting.
type taggedRun struct {
	target string
	run    store.Run
}

// Build turns the period's rows into the report model (16 s6.2 to s6.5). It is pure: it reads
// only its input. The caller filters the rows, and Build filters them again: backup and audit rows
// by Period.Contains(scheduled_for), notifications by Period.Contains(created_at), and incidents to
// the ones still open at GeneratedAt.
func Build(in Input) Model {
	loc := buildinfo.IST()
	m := Model{
		Kind: in.Kind, Period: in.Period, FirmName: in.FirmName, WeeklyReportOn: in.WeeklyReportOn,
		GeneratedAt: in.GeneratedAt, AppVersion: in.AppVersion, DashboardURL: in.DashboardURL,
	}

	open := openIncidents(in.OpenIncidents, in.GeneratedAt)
	m.OpenDecisions = openDecisions(open)
	m.OpenFaults = openFaults(open)
	m.Mail = mailLine(in.Notifications, in.Period)
	for _, o := range in.OffTargets {
		m.OffTargets = append(m.OffTargets, OffTarget{Target: o.Target, Label: faults.TargetPhrase(o.Target), Since: o.Since})
	}

	m.People, m.PeopleMore = peopleActions(in.Audit, in.Period)

	noBackups := true
	var checks []targetCheck
	var tagged []taggedRun
	for _, ti := range in.Targets {
		backup := inPeriod(ti.BackupRows, in.Period)
		audits := inPeriod(ti.AuditRows, in.Period)
		if len(backup) > 0 {
			noBackups = false
		}

		groups := buildNights(backup)
		sum := TargetSummary{
			Target:      ti.Target,
			Label:       faults.TargetPhrase(ti.Target),
			FirstUpload: ti.FirstUpload,
			Data:        fyData(ti.NewestGoodPerFY),
		}
		for _, g := range groups {
			sum.NightsTotal += g.count
			if g.good {
				sum.NightsGood++
			}
		}
		if ti.LastGood != nil {
			at := runAt(*ti.LastGood)
			sum.LastGoodAt = &at
		}
		sum.LastChecks = newestChecks(ti.CheckRows)
		sum.PeriodChecks = periodChecks(audits, backup)
		sum.FilesSeries = filesSeries(backup, loc)
		sum.ManualOnly = ti.ManualOnly
		sum.LastFinishedCheck = newestFinishedCheck(ti.CheckRows)
		checkSince := in.InstalledAt
		if ti.BaselineSince.After(checkSince) {
			checkSince = ti.BaselineSince
		}
		sum.CheckOverdue = !ti.FirstUpload && verify.CheckOverdue(in.GeneratedAt, sum.LastFinishedCheck, checkSince)
		year := fy.Of(in.GeneratedAt).Name()
		if in.WholeFolder {
			year = "" // whole-folder rows have no year (#98)
		}
		sum.EmptyYear = emptyCurrentYear(backup, year)
		for _, r := range backup {
			if isException(r) {
				tagged = append(tagged, taggedRun{target: ti.Target, run: r})
			}
		}
		for _, r := range audits {
			if isException(r) {
				tagged = append(tagged, taggedRun{target: ti.Target, run: r})
			}
		}

		m.Targets = append(m.Targets, sum)
		checks = append(checks, targetCheck{sum: sum, periodCheck: newestChecks(append(append([]store.Run(nil), audits...), backup...)), groups: groups})
	}

	sort.SliceStable(tagged, func(i, j int) bool { return runBefore(tagged[i].run, tagged[j].run) })
	for _, t := range tagged {
		r := t.run
		code := derefStr(r.FaultCode)
		m.Exceptions = append(m.Exceptions, Exception{
			Date:        dayKey(r.ScheduledFor, loc),
			Target:      t.target,
			FY:          r.FY,
			StatusLabel: rowLabel(r),
			Code:        code,
			Title:       faultTitle(code),
			RunID:       r.ID,
			Action:      status.Category(status.Status(r.Status)) == status.CatAction,
		})
	}

	m.Timeline = timeline(in.Period, checks, loc)
	m.NoBackups = noBackups

	// UI-M1: a period that ended before the install is not "at risk": the program did not exist yet.
	if !in.InstalledAt.IsZero() && !in.Period.End.After(in.InstalledAt) {
		m.NotInstalled = true
		m.NoBackups = false // no AAM-RPT-01 banner: there was nothing to back up with
		m.Badge = BadgeNotInstalled
		m.BadgeReasons = []string{reasonNotInstalled + in.InstalledAt.In(loc).Format(dateLayout) + "."}
		return m
	}

	// Badge rules (16 s6.5). Every matching rule adds its reason, AT RISK rules and ATTENTION rules
	// alike, in rule order.
	var reasons []string
	var atRisk, attention bool
	add := func(text string, risk bool) {
		reasons = append(reasons, text)
		if risk {
			atRisk = true
		} else {
			attention = true
		}
	}

	// Rule 1: no backup rows for any enabled target.
	if noBackups {
		add(reasonNoBackups, true)
	}

	// Rule 2: a non-first-upload target with nights in the period, none of them good.
	var parts []string
	for _, c := range checks {
		if !c.sum.FirstUpload && c.sum.NightsTotal > 0 && c.sum.NightsGood == 0 {
			parts = append(parts, c.sum.Label+": there was no good night in this period")
		}
	}
	if len(parts) > 0 {
		add(strings.Join(parts, "; "), true)
	}

	// Rule 3: open ACTION incident of an AT RISK class.
	parts = nil
	for _, inc := range open {
		if inc.Kind == incidentKindAction && atRiskIncidentClasses[inc.Class] {
			parts = append(parts, incidentTitle(inc))
		}
	}
	if len(parts) > 0 {
		add("An action is open: "+strings.Join(parts, "; "), true)
	}

	// Rule 4: the newest full check of a year in the period left differences (an AUDIT_FAILED weekly_audit row,
	// or a check night's detail.full_check "differences").
	if parts = checksWith(checks, verify.FullDifferences); len(parts) > 0 {
		add("The newest weekly check found differences: "+strings.Join(parts, "; "), true)
	}

	// Rule 5: a target with a night that was not good.
	parts = nil
	for _, c := range checks {
		if c.sum.NightsGood < c.sum.NightsTotal {
			bad := c.sum.NightsTotal - c.sum.NightsGood
			verb := "were"
			if bad == 1 {
				verb = "was"
			}
			noun := "nights"
			if c.sum.NightsTotal == 1 {
				noun = "night"
			}
			parts = append(parts, fmt.Sprintf("%s: %d of %d %s %s not good",
				destCapital(c.sum.Target), bad, c.sum.NightsTotal, noun, verb))
		}
	}
	if len(parts) > 0 {
		add(strings.Join(parts, "; "), false)
	}

	// Rule 6: open incident of an ATTENTION class, or any open WARNING.
	parts = nil
	for _, inc := range open {
		if attentionIncidentClasses[inc.Class] || inc.Kind == incidentKindWarning {
			parts = append(parts, incidentTitle(inc))
		}
	}
	if len(parts) > 0 {
		add("Open problem: "+strings.Join(parts, "; "), false)
	}

	// Rule 7: any exception row in the period.
	if n := len(m.Exceptions); n > 0 {
		add(runsAttentionText(n, m.Kind), false)
	}

	// Rule 8: the newest full check of a year in the period did not finish.
	if parts = checksWith(checks, verify.FullIncomplete); len(parts) > 0 {
		add("The weekly check did not finish: "+strings.Join(parts, "; "), false)
	}

	// Rule 9: a mail of the period failed.
	if m.Mail.Failed > 0 {
		add("AAM Backup could not send "+countText(m.Mail.Failed, "email", "emails")+" in this period", false)
	}

	// Rule 10: a target is still in its first upload.
	parts = nil
	for _, c := range checks {
		if c.sum.FirstUpload {
			parts = append(parts, c.sum.Label)
		}
	}
	if len(parts) > 0 {
		add("The first backup is not finished: "+strings.Join(parts, "; "), false)
	}

	// Rule 11 (P165): a destination that is not off has had no finished full check for 14 days.
	parts = nil
	for _, c := range checks {
		if !c.sum.CheckOverdue {
			continue
		}
		last := "never"
		if c.sum.LastFinishedCheck != nil {
			last = "last on " + faults.FormatDate(*c.sum.LastFinishedCheck)
		}
		parts = append(parts, c.sum.Label+" ("+last+")")
	}
	if len(parts) > 0 {
		add("AAM Backup had no weekly check for 14 days or more: "+strings.Join(parts, "; "), false)
	}

	// Rule 12 (#36): the current year's folder was empty on the newest finished night, as the status page shows.
	for _, c := range checks {
		if c.sum.EmptyYear != "" {
			add(c.sum.Label+": "+c.sum.EmptyYear, false)
		}
	}

	switch {
	case atRisk:
		m.Badge = BadgeAtRisk
	case attention:
		m.Badge = BadgeAttentionNeeded
	default:
		m.Badge = BadgeProtected
	}
	m.BadgeReasons = reasons
	return m
}

// periodChecks is every weekly check among the rows, oldest first.
func periodChecks(audits, backup []store.Run) []CheckLine {
	var out []CheckLine
	for _, r := range append(append([]store.Run(nil), audits...), backup...) {
		if c, ok := checkOf(r); ok {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At.Equal(out[j].At) {
			return out[i].RunID < out[j].RunID
		}
		return out[i].At.Before(out[j].At)
	})
	return out
}

// filesSeries is the files protected at the end of each day that had a good backup row: per year the newest good
// row of the day (highest id), with each year's last value carried to the next days, summed over the years.
func filesSeries(backup []store.Run, loc *time.Location) []FilesPoint {
	type dayFY struct {
		day, fy string
	}
	best := map[dayFY]store.Run{}
	var days []string
	seenDay := map[string]bool{}
	for _, r := range backup {
		if r.Job != jobBackup || !status.IsGood(jobBackup, status.Status(r.Status)) {
			continue
		}
		k := dayFY{day: dayKey(runAt(r), loc), fy: r.FY}
		if cur, ok := best[k]; !ok || r.ID > cur.ID {
			best[k] = r
		}
		if !seenDay[k.day] {
			seenDay[k.day] = true
			days = append(days, k.day)
		}
	}
	sort.Strings(days)
	current := map[string]int64{}
	var out []FilesPoint
	for _, day := range days {
		for k, r := range best {
			if k.day != day {
				continue
			}
			files := derefInt64(r.DestFiles) + derefInt64(r.FilesTransferred) - derefInt64(r.FilesDeleted)
			if files < 0 {
				files = 0
			}
			current[k.fy] = files
		}
		var sum int64
		for _, v := range current {
			sum += v
		}
		out = append(out, FilesPoint{Date: day, Files: sum})
	}
	return out
}

// emptyCurrentYear returns status.EmptyYearText(cur) when the newest finished backup row of year cur ("": the
// whole-folder rows, #98) ended as an empty current-year folder (status.EmptyCurrentYear, #36), "" otherwise.
func emptyCurrentYear(rows []store.Run, cur string) string {
	var newest *store.Run
	for i := range rows {
		r := &rows[i]
		if r.FY != cur || !status.IsTerminal(status.Status(r.Status)) {
			continue
		}
		if newest == nil || runBefore(*newest, *r) {
			newest = r
		}
	}
	if newest == nil || !status.EmptyCurrentYear(status.Status(newest.Status), derefStr(newest.StatusReason)) {
		return ""
	}
	return status.EmptyYearText(cur)
}

// inPeriod keeps the rows whose scheduled_for is inside the period (half-open).
func inPeriod(rows []store.Run, p Period) []store.Run {
	var out []store.Run
	for _, r := range rows {
		// A row ended because its destination was switched off is no night and no exception (P183).
		if p.Contains(r.ScheduledFor) && !status.EndedDestOff(status.Status(r.Status), derefStr(r.StatusReason)) {
			out = append(out, r)
		}
	}
	return out
}

// openIncidents keeps the incidents open at the given instant, ordered by opened_at.
func openIncidents(incs []store.Incident, at time.Time) []store.Incident {
	var out []store.Incident
	for _, inc := range incs {
		if inc.ClosedAt == nil || inc.ClosedAt.After(at) {
			out = append(out, inc)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].OpenedAt.Before(out[j].OpenedAt) })
	return out
}

// openDecisions lists the open incidents that need the owner's decision (16 s6.4).
func openDecisions(open []store.Incident) []OpenItem {
	var out []OpenItem
	for _, inc := range open {
		if !decisionClasses[inc.Class] {
			continue
		}
		out = append(out, OpenItem{
			Title:  incidentTitle(inc),
			Target: inc.Target,
			FY:     inc.FY,
			Code:   inc.FaultCode,
			Since:  inc.OpenedAt,
			Class:  inc.Class,
		})
	}
	return out
}

// openFaults lists the open incidents, oldest first (P164), except the ones openDecisions already lists under
// "These need your decision", so no fault appears twice.
func openFaults(open []store.Incident) []OpenItem {
	var out []OpenItem
	for _, inc := range open {
		if decisionClasses[inc.Class] {
			continue
		}
		out = append(out, OpenItem{
			Title:  incidentTitle(inc),
			Target: inc.Target,
			FY:     inc.FY,
			Code:   inc.FaultCode,
			Since:  inc.OpenedAt,
			Class:  inc.Class,
		})
	}
	return out
}

// newestFinishedCheck is the end time of the newest row among rows whose full check finished
// (verify.CheckFinished), or nil.
func newestFinishedCheck(rows []store.Run) *time.Time {
	var newest *time.Time
	for _, r := range rows {
		c, ok := checkOf(r)
		if !ok || !verify.CheckFinished(c.Result) {
			continue
		}
		if newest == nil || c.At.After(*newest) {
			at := c.At
			newest = &at
		}
	}
	return newest
}

// mailLine counts the alert mails created in the period (16 s6.4). HELD and SUPPRESSED are not mails.
func mailLine(ns []store.Notification, p Period) MailLine {
	var ml MailLine
	for _, n := range ns {
		if !p.Contains(n.CreatedAt) {
			continue
		}
		switch n.Outcome {
		case mailSent:
			ml.Sent++
		case mailFailedTemp, mailFailedPerm, mailNoRecipients:
			ml.Failed++
		}
	}
	if ml.Failed == 0 {
		ml.Text = mailWorkingText
	} else {
		ml.Text = fmt.Sprintf(mailProblemsFmt, ml.Failed, countText(ml.Sent+ml.Failed, "email", "emails"))
	}
	return ml
}

// buildNights groups the nights of one target by scheduled_for (16 s6.2). Manual rows and the
// first-upload continuation rows (retry with reason first_upload) are not nights. Groups are
// returned in scheduled_for order.
func buildNights(rows []store.Run) []nightGroup {
	byOccurrence := map[int64][]store.Run{}
	for _, r := range rows {
		if r.Trigger != triggerScheduled && r.Trigger != triggerRetry {
			continue
		}
		if r.Trigger == triggerRetry && derefStr(r.Reason) == reasonFirstUpload {
			continue
		}
		k := r.ScheduledFor.UnixNano()
		byOccurrence[k] = append(byOccurrence[k], r)
	}
	keys := make([]int64, 0, len(byOccurrence))
	for k := range byOccurrence {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	var out []nightGroup
	for _, k := range keys {
		rs := byOccurrence[k]
		at := rs[0].ScheduledFor

		var passes, gaps []store.Run
		for _, r := range rs {
			if status.Status(r.Status) == status.Missed {
				gaps = append(gaps, r)
			} else {
				passes = append(passes, r)
			}
		}

		// A gap row with no other row in its occurrence stands for its missed nights, none good.
		if len(passes) == 0 {
			n := 0
			for _, g := range gaps {
				n += missedCount(parseDetail(g.DetailJSON))
			}
			out = append(out, nightGroup{scheduledFor: at, count: n, label: missedLabel(n), state: NightNotGood})
			continue
		}

		// The pass outcome of each FY is its row with the highest id. The night is good when every
		// pass outcome is IsGood or RETIRED and at least one is IsGood.
		latestPerFY := map[string]store.Run{}
		for _, r := range passes {
			if cur, ok := latestPerFY[r.FY]; !ok || r.ID > cur.ID {
				latestPerFY[r.FY] = r
			}
		}
		allOK, anyGood, skipped := true, false, false
		for _, p := range latestPerFY {
			st := status.Status(p.Status)
			switch {
			case status.IsGood(jobBackup, st):
				anyGood = true
				if st == status.SkippedFiles {
					skipped = true
				}
			case st == status.Retired:
			default:
				allOK = false
			}
		}

		// 2.1 #42: a MISSED row in an occurrence that has other passes is a year that got no time. It is a
		// gap, so the night is not good, and the label says so.
		label := rowLabel(latestRun(passes))
		if len(gaps) > 0 {
			allOK = false
			label = rowLabel(latestRun(gaps))
		}
		good := allOK && anyGood
		state := NightNotGood
		switch {
		case good && skipped:
			state = NightSkipped
		case good:
			state = NightSafe
		}
		out = append(out, nightGroup{
			scheduledFor: at,
			count:        1,
			good:         good,
			label:        label,
			state:        state,
		})
	}
	return out
}

// fyData maps the newest good row of each FY to the data protected for that FY (16 s6.3).
// Files = dest_files + files_transferred - files_deleted, NULL as 0, floored at 0.
func fyData(rows []store.Run) []FYData {
	var out []FYData
	for _, r := range rows {
		d := parseDetail(r.DetailJSON)
		files := derefInt64(r.DestFiles) + derefInt64(r.FilesTransferred) - derefInt64(r.FilesDeleted)
		if files < 0 {
			files = 0
		}
		fd := FYData{FY: r.FY, Files: files}
		if d.DestSize != nil && d.DestSize.Bytes != nil {
			b := *d.DestSize.Bytes
			fd.Bytes = &b
		}
		out = append(out, fd)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FY < out[j].FY })
	return out
}

// timeline has one entry per IST date of the period. A cell holds the label of the night whose
// scheduled_for falls on that date (the last one if there are several), or "-" if there is none.
func timeline(p Period, checks []targetCheck, loc *time.Location) []TimelineDay {
	labels := map[string]map[string]string{}
	nights := map[string]map[string]Night{}
	for _, c := range checks {
		for _, g := range c.groups {
			key := dayKey(g.scheduledFor, loc)
			if labels[key] == nil {
				labels[key] = map[string]string{}
				nights[key] = map[string]Night{}
			}
			labels[key][c.sum.Target] = g.label
			nights[key][c.sum.Target] = Night{State: g.state, Count: g.count, Label: g.label}
		}
	}

	var days []TimelineDay
	y, mo, d := p.Start.In(loc).Date()
	for i := 0; ; i++ {
		day := time.Date(y, mo, d+i, 0, 0, 0, 0, loc)
		if !day.Before(p.End) {
			break
		}
		key := day.Format(dateLayout)
		cells := make(map[string]string, len(checks))
		ns := make(map[string]Night, len(checks))
		for _, c := range checks {
			lbl, ok := labels[key][c.sum.Target]
			if !ok {
				lbl = noNightCell
				ns[c.sum.Target] = Night{State: NightNone, Label: noNightCell}
			} else {
				ns[c.sum.Target] = nights[key][c.sum.Target]
			}
			cells[c.sum.Target] = lbl
		}
		days = append(days, TimelineDay{Date: key, Cells: cells, Nights: ns})
	}
	return days
}

// isException reports whether a row is an attention or action row (16 s6.4).
func isException(r store.Run) bool {
	c := status.Category(status.Status(r.Status))
	return c == status.CatAttention || c == status.CatAction
}

// rowLabel is the status label of a row, with the occurrence count for a gap row and the locked
// count for a SKIPPED_FILES row.
func rowLabel(r store.Run) string {
	d := parseDetail(r.DetailJSON)
	st := status.Status(r.Status)
	if st == status.Missed {
		return missedLabel(missedCount(d))
	}
	return status.Label(st, derefStr(r.StatusReason), d.LockedCount)
}

// missedLabel is the label of a gap that stands for n occurrences.
func missedLabel(n int) string {
	label := status.Label(status.Missed, "", 0)
	if n == 1 {
		return label + " (1 time)"
	}
	return fmt.Sprintf("%s (%d times)", label, n)
}

// faultTitle is the catalogue title of a fault code, or "" when the code is empty or unknown.
func faultTitle(code string) string {
	if code == "" {
		return ""
	}
	f, ok := faults.Lookup(code)
	if !ok {
		return ""
	}
	return f.Title
}

// incidentTitle is the catalogue title of an incident, falling back to its code, then its class.
func incidentTitle(inc store.Incident) string {
	if t := faultTitle(inc.FaultCode); t != "" {
		return t
	}
	if inc.FaultCode != "" {
		return inc.FaultCode
	}
	return inc.Class
}

// checkOf is the full check a row records: a terminal weekly_audit row, or a backup row whose detail.full_check
// says the check ran. ok is false for any other row (a backup without a check, a check that waited).
func checkOf(r store.Run) (CheckLine, bool) {
	line := CheckLine{FY: r.FY, At: runAt(r), RunID: r.ID}
	switch r.Job {
	case jobWeeklyAudit:
		st := status.Status(r.Status)
		if !status.IsTerminal(st) {
			return CheckLine{}, false
		}
		switch st {
		case status.Verified:
			line.Result = verify.FullVerified
		case status.AuditFailed:
			line.Result = verify.FullDifferences
		case status.Success:
			if r.StatusReason != nil && *r.StatusReason == status.ReasonNothingToCompare {
				line.Result = verify.FullNothingToCompare
			}
		case status.AuditIncomplete:
			line.Result = verify.FullIncomplete
		}
		if line.Result != "" {
			line.Label = checkLabel(verify.FullCheckRecord{Ran: true, Result: line.Result})
		} else {
			line.Label = rowLabel(r)
		}
		line.State = checkStateOf(line.Result)
		return line, true
	case jobBackup:
		rec, ok := verify.ParseFullCheckRecord(r.ScheduledFor, r.DetailJSON)
		if !ok || !rec.Ran {
			return CheckLine{}, false
		}
		line.Result = rec.Result
		line.Label = checkLabel(rec)
		line.State = checkStateOf(rec.Result)
		return line, true
	}
	return CheckLine{}, false
}

// checkStateOf maps a verify.Full* result to the state a renderer draws. "" (a failed or missed weekly_audit row)
// and every result that is not a finished, matching check are "not finished".
func checkStateOf(result string) CheckState {
	switch result {
	case verify.FullVerified, verify.FullNothingToCompare, verify.FullRepaired:
		return CheckPassed
	case verify.FullDifferences:
		return CheckDifferences
	}
	return CheckNotFinished
}

// checkLabel is the report wording of a full check result.
func checkLabel(rec verify.FullCheckRecord) string {
	switch rec.Result {
	case verify.FullVerified:
		return "Passed"
	case verify.FullNothingToCompare:
		return "Passed, nothing to compare"
	case verify.FullRepaired:
		return "AAM Backup repaired " + filesText(rec.Repaired)
	case verify.FullDifferences:
		if rec.Remaining > 0 {
			return "Differences remain (" + filesText(rec.Remaining) + ")"
		}
		return "Differences remain"
	case verify.FullIncomplete:
		return "Not finished"
	case verify.FullCouldNotCheck:
		return "AAM Backup could not check"
	}
	return rec.Result
}

// countText is "1 email" or "3 emails": the glossary has no "(s)" plurals.
func countText(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// runsAttentionText is the badge reason for n exception rows.
func runsAttentionText(n int, kind Kind) string {
	span := "this week"
	if kind == KindMonthly {
		span = "this month"
	}
	if n == 1 {
		return "1 backup or weekly check needs attention " + span
	}
	return fmt.Sprintf("%d backups or weekly checks need attention %s", n, span)
}

// destCapital is "NAS" or "Cloud" for a target name.
func destCapital(target string) string {
	switch target {
	case "nas":
		return "NAS"
	case "cloud":
		return "Cloud"
	}
	return "Backup"
}

func filesText(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// newestChecks keeps the newest check of each year among rows (by end time, then id), in FY order.
func newestChecks(rows []store.Run) []CheckLine {
	best := map[string]CheckLine{}
	for _, r := range rows {
		c, ok := checkOf(r)
		if !ok {
			continue
		}
		cur, seen := best[c.FY]
		if !seen || cur.At.Before(c.At) || (cur.At.Equal(c.At) && cur.RunID < c.RunID) {
			best[c.FY] = c
		}
	}
	out := make([]CheckLine, 0, len(best))
	for _, c := range best {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FY < out[j].FY })
	return out
}

// checksWith lists "<target> <FY>" for every year whose newest check in the period has result.
func checksWith(checks []targetCheck, result string) []string {
	var parts []string
	for _, c := range checks {
		for _, l := range c.periodCheck {
			if l.Result == result {
				parts = append(parts, c.sum.Label+" "+l.FY)
			}
		}
	}
	return parts
}

// latestRun returns the row with the highest id. rows must not be empty.
func latestRun(rows []store.Run) store.Run {
	best := rows[0]
	for _, r := range rows[1:] {
		if r.ID > best.ID {
			best = r
		}
	}
	return best
}

// runBefore orders rows by scheduled_for, then id.
func runBefore(a, b store.Run) bool {
	if a.ScheduledFor.Equal(b.ScheduledFor) {
		return a.ID < b.ID
	}
	return a.ScheduledFor.Before(b.ScheduledFor)
}

// runAt is when a row was last written: its end, or its scheduled time if it has no end yet.
func runAt(r store.Run) time.Time {
	if r.EndedAt != nil {
		return *r.EndedAt
	}
	return r.ScheduledFor
}

// dayKey is the IST date "2006-01-02" of t.
func dayKey(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(dateLayout)
}

// parseDetail reads the report keys of detail_json. A malformed detail yields the zero value.
func parseDetail(s string) runDetail {
	var d runDetail
	_ = json.Unmarshal([]byte(s), &d)
	return d
}

// missedCount is the number of nights a gap row stands for: detail.missed_count, default 1 (16 s6.2).
func missedCount(d runDetail) int {
	if d.MissedCount == nil || *d.MissedCount < 1 {
		return 1
	}
	return *d.MissedCount
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
