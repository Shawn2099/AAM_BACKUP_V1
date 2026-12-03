package report

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
)

// Badge is the report badge (16 s6.5).
type Badge string

const (
	BadgeProtected       Badge = "PROTECTED"
	BadgeAttentionNeeded Badge = "ATTENTION NEEDED"
	BadgeAtRisk          Badge = "AT RISK"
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
}

// TargetInput is one enabled target's rows for the period (16 s3).
type TargetInput struct {
	Target          string
	FirstUpload     bool
	BackupRows      []store.Run
	AuditRows       []store.Run
	LastAudit       *store.Run
	NewestGoodPerFY []store.Run
	LastGood        *store.Run
}

// Model is the pure report model (16 s3).
type Model struct {
	Kind          Kind
	Period        Period
	FirmName      string
	GeneratedAt   time.Time
	AppVersion    string
	Badge         Badge
	BadgeReasons  []string
	NoBackups     bool
	Targets       []TargetSummary
	OpenDecisions []OpenItem
	Exceptions    []Exception
	Mail          MailLine
	Timeline      []TimelineDay
	// DashboardURL is copied from Input (16 s3); the renderers read it, Build does not use it.
	DashboardURL string
}

// TargetSummary is one target's part of the model (16 s3).
type TargetSummary struct {
	Target, Label           string
	NightsGood, NightsTotal int
	LastGoodAt              *time.Time
	Data                    []FYData
	LastAudit               *AuditLine
	FirstUpload             bool
}

// FYData is the data protected for one FY (16 s3).
type FYData struct {
	FY    string
	Files int64
	Bytes *int64
}

// AuditLine is the last audit verdict line (16 s3).
type AuditLine struct {
	StatusLabel string
	At          time.Time
	Status      string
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
}

// Vocabulary of the rows and incidents Build reads (03 s3.2, s3.4, s7.3).
const (
	jobBackup           = "backup"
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
	mailWorkingText = "Alert mail is working: you are reading this report."
	mailProblemsFmt = "Mail problems: %d of %d mails could not be sent in this period. Open the dashboard."
	noNightCell     = "-"
)

var (
	// AT RISK rule 3: ACTION incidents of these classes.
	atRiskIncidentClasses = map[string]bool{
		"run_failed": true, "blocked": true, "crash_loop": true, "stale": true,
		"clock": true, "final": true, "audit": true,
	}
	// ATTENTION rule 6: these classes, or any WARNING incident. copy_only (P43) and retired_changed (P13)
	// are gone; migration 002 closes their open incidents.
	attentionIncidentClasses = map[string]bool{
		"locked": true, "shutdown": true,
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
}

// targetCheck is what Build keeps per target for the badge rules and the timeline.
type targetCheck struct {
	sum         TargetSummary
	newestAudit *store.Run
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
		Kind: in.Kind, Period: in.Period, FirmName: in.FirmName,
		GeneratedAt: in.GeneratedAt, AppVersion: in.AppVersion, DashboardURL: in.DashboardURL,
	}

	open := openIncidents(in.OpenIncidents, in.GeneratedAt)
	m.OpenDecisions = openDecisions(open)
	m.Mail = mailLine(in.Notifications, in.Period)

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
		if ti.LastAudit != nil {
			sum.LastAudit = &AuditLine{
				StatusLabel: rowLabel(*ti.LastAudit),
				At:          runAt(*ti.LastAudit),
				Status:      ti.LastAudit.Status,
			}
		}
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
		checks = append(checks, targetCheck{sum: sum, newestAudit: newestRun(audits), groups: groups})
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
		})
	}

	m.Timeline = timeline(in.Period, checks, loc)
	m.NoBackups = noBackups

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
			parts = append(parts, c.sum.Label+": no night in this period was good")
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
		add("Open action needed: "+strings.Join(parts, "; "), true)
	}

	// Rule 4: newest audit row of a target is AUDIT_FAILED.
	parts = nil
	for _, c := range checks {
		if c.newestAudit != nil && status.Status(c.newestAudit.Status) == status.AuditFailed {
			parts = append(parts, c.sum.Label)
		}
	}
	if len(parts) > 0 {
		add("Newest weekly audit found differences: "+strings.Join(parts, "; "), true)
	}

	// Rule 5: a target with a night that was not good.
	parts = nil
	for _, c := range checks {
		if c.sum.NightsGood < c.sum.NightsTotal {
			parts = append(parts, fmt.Sprintf("%s: %d of %d nights were not good",
				c.sum.Label, c.sum.NightsTotal-c.sum.NightsGood, c.sum.NightsTotal))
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
		add("Open decision or warning: "+strings.Join(parts, "; "), false)
	}

	// Rule 7: any exception row in the period.
	if n := len(m.Exceptions); n > 0 {
		add(fmt.Sprintf("%d run or audit row(s) need attention in this period", n), false)
	}

	// Rule 8: newest audit row of a target is AUDIT_INCOMPLETE.
	parts = nil
	for _, c := range checks {
		if c.newestAudit != nil && status.Status(c.newestAudit.Status) == status.AuditIncomplete {
			parts = append(parts, c.sum.Label)
		}
	}
	if len(parts) > 0 {
		add("Weekly audit could not finish: "+strings.Join(parts, "; "), false)
	}

	// Rule 9: a mail of the period failed.
	if m.Mail.Failed > 0 {
		add(fmt.Sprintf("%d mail(s) could not be sent in this period", m.Mail.Failed), false)
	}

	// Rule 10: a target is still in its first upload.
	parts = nil
	for _, c := range checks {
		if c.sum.FirstUpload {
			parts = append(parts, c.sum.Label)
		}
	}
	if len(parts) > 0 {
		add("First upload not finished: "+strings.Join(parts, "; "), false)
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

// inPeriod keeps the rows whose scheduled_for is inside the period (half-open).
func inPeriod(rows []store.Run, p Period) []store.Run {
	var out []store.Run
	for _, r := range rows {
		if p.Contains(r.ScheduledFor) {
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
		ml.Text = fmt.Sprintf(mailProblemsFmt, ml.Failed, ml.Sent+ml.Failed)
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
			out = append(out, nightGroup{scheduledFor: at, count: n, label: missedLabel(n)})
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
		allOK, anyGood := true, false
		for _, p := range latestPerFY {
			st := status.Status(p.Status)
			switch {
			case status.IsGood(jobBackup, st):
				anyGood = true
			case st == status.Retired:
			default:
				allOK = false
			}
		}

		out = append(out, nightGroup{
			scheduledFor: at,
			count:        1,
			good:         allOK && anyGood,
			label:        rowLabel(latestRun(passes)),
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
	for _, c := range checks {
		for _, g := range c.groups {
			key := dayKey(g.scheduledFor, loc)
			if labels[key] == nil {
				labels[key] = map[string]string{}
			}
			labels[key][c.sum.Target] = g.label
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
		for _, c := range checks {
			lbl, ok := labels[key][c.sum.Target]
			if !ok {
				lbl = noNightCell
			}
			cells[c.sum.Target] = lbl
		}
		days = append(days, TimelineDay{Date: key, Cells: cells})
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
		return label + " (1 occurrence)"
	}
	return fmt.Sprintf("%s (%d occurrences)", label, n)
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

// newestRun returns the row with the latest scheduled_for, then highest id, or nil for no rows.
func newestRun(rows []store.Run) *store.Run {
	var best *store.Run
	for i := range rows {
		r := rows[i]
		if best == nil || runBefore(*best, r) {
			best = &r
		}
	}
	return best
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
