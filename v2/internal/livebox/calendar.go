//go:build livebox

package livebox

import (
	"fmt"
	"sort"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
	"aam/internal/core/verify"
)

// Job names the calendar reports. Target is TargetCloud or TargetNAS for the per-target jobs, "" otherwise.
// JobWeeklyAudit is never scheduled: weekly_audit rows come only from "Verify Now", and the weekly full check
// runs inside the backup on check nights (P118, P120). The name stays for the NAS spy oracles.
const (
	JobBackup        = "backup"
	JobWeeklyAudit   = "weekly_audit"
	JobMaintenance   = "maintenance"
	JobWeeklyReport  = "weekly_report"
	JobMonthlyReport = "monthly_report"
	JobProbe0900     = "probe_0900"
	JobProbe2330     = "probe_2330"
)

// Target names (the two backup legs).
const (
	TargetCloud = "cloud"
	TargetNAS   = "nas"
)

// Allowed statuses of an expected pass on a healthy lane (the Go run status vocabulary; no NO_CHANGES).
const (
	StatusSuccess  = "SUCCESS"
	StatusVerified = "VERIFIED"
	StatusPending  = "PENDING_BACKUP"
)

// Healthy results of a check night's detail.full_check: the check compared at least one file and found no
// difference, or the year folder is empty at both ends (a next-FY folder from 1 Jan, P181).
var HealthyFullCheck = []string{verify.FullVerified, verify.FullNothingToCompare}

// Expected mail labels. Both report labels are stored as notifications.kind REPORT (notify.SendReport);
// the label only tells weekly from monthly. The first-upload INFO (AAM-RUN-07) is no longer mailed (P201).
const (
	MailReportWeekly  = "REPORT_WEEKLY"
	MailReportMonthly = "REPORT_MONTHLY"
	MailFirstUpload   = "INFO"
	CodeFirstUpload   = "AAM-RUN-07"
	AudienceReports   = "reports"
	AudienceAlerts    = "alerts"
)

// LaneConfig is the part of the lane config the calendar reads (C14 writes it, section 4 lane config).
type LaneConfig struct {
	CloudSchedule   string // cloud.schedule
	NASSchedule     string // nas.schedule
	ActivateOn      string // fy.overlap_activate_on, MM-DD
	OldYearDeadline string // fy.old_year_deadline, MM-DD
}

// DefaultLaneConfig is the S14 / A2R lane config of the test matrix (section 4).
func DefaultLaneConfig() LaneConfig {
	return LaneConfig{
		CloudSchedule:   "daily 02:01",
		NASSchedule:     "daily 21:01",
		ActivateOn:      "01-01", // P181
		OldYearDeadline: "04-30",
	}
}

// Event is one scheduled instant of the day (the box job table, section 2).
type Event struct {
	At     time.Time
	Job    string
	Target string
}

// PassExpect is one expected pass of a backup occurrence (fy.ExpectedPasses output).
// At identifies the occurrence; Order is fy.PassOrderCurrent (0), Previous (1) or Next (2). FullCheck is true on
// the target's check night (verify.IsCheckNight: NAS Saturday night, cloud Sunday night, the night being the
// run time minus 12 hours), and on the previous year's pass on any night (its final backup, P84,
// fy.FinalCompareRequired): the backup row then carries detail.full_check with a HealthyFullCheck result.
type PassExpect struct {
	At        time.Time
	Job       string
	Target    string
	FY        string
	Order     int
	Allowed   []string
	FullCheck bool
}

// MailExpect is one expected mail of the day. Kind is the calendar label (see the Mail* constants).
// Target is set for the per-target first-upload INFO.
type MailExpect struct {
	Kind     string
	Code     string
	Audience string
	Count    int
	Target   string
}

// DayFlags are the calendar flags of one day.
type DayFlags struct {
	Sunday        bool
	Monday        bool
	FirstOfMonth  bool
	LeapDay       bool
	FirstRun      bool
	ActivationDay bool // first day a next-FY pass (order 2) exists
	SwitchDay     bool // first day of the new date FY (1 Apr)
	OverlapEnd    bool // a next-FY pass is activated at the end of the day
}

// Day is one simulated day. FYFolders is fy.FoldersToCreate at the 05:00 maintenance of the day.
type Day struct {
	Date      fy.Date
	Weekday   time.Weekday
	FY        string
	Flags     DayFlags
	Events    []Event
	Passes    []PassExpect
	Mails     []MailExpect
	FYFolders []string
}

// BuildCalendar returns the healthy-lane calendar for days days from start (IST), with the Go FY deltas of
// the test matrix section 2:
//   - the next pass (order 2) is present from 00:00 of the activation day (fy.ActivationTime), so it is
//     present at the 02:01 cloud run of 1 Jan as well (P181; LB-CAL-10: that pass creates FY<next> itself, see
//     the calendar note in the report);
//   - the previous pass (order 1) of a target is active from 1 Apr 00:00 and is retired by that target's
//     first SUCCESS pass (OnGoodRun, the run started after ActiveSince, with the clean full comparison that
//     pass always runs, P84: that pass has FullCheck set on any night), so on 1 Apr both targets have two
//     passes and from 2 Apr one (healthy); a previous pass still active after the old-year deadline is held
//     at the 05:00 maintenance and then drops out;
//   - no rollover job, no final rows, no activation or announce mails (GO-MAIL-01);
//   - monthly report at 08:00 on the 1st (sched.MonthlyReportSchedule);
//   - no scheduled weekly_audit: the weekly full check runs inside the backup on check nights, and those
//     backup passes have FullCheck set (P118, P120).
//
// The result is pure and deterministic. days < 0 is an error.
func BuildCalendar(lane LaneConfig, start fy.Date, days int) ([]Day, error) {
	if days < 0 {
		return nil, fmt.Errorf("livebox: calendar days must be >= 0, got %d", days)
	}
	cloud, err := schedule.Parse(lane.CloudSchedule)
	if err != nil {
		return nil, fmt.Errorf("livebox: cloud schedule: %w", err)
	}
	nas, err := schedule.Parse(lane.NASSchedule)
	if err != nil {
		return nil, fmt.Errorf("livebox: nas schedule: %w", err)
	}
	maint, err := schedule.Parse(sched.MaintenanceSchedule)
	if err != nil {
		return nil, fmt.Errorf("livebox: maintenance schedule: %w", err)
	}
	weekly, err := schedule.Parse(sched.WeeklyReportSchedule)
	if err != nil {
		return nil, fmt.Errorf("livebox: weekly report schedule: %w", err)
	}
	monthly, err := schedule.Parse(sched.MonthlyReportSchedule)
	if err != nil {
		return nil, fmt.Errorf("livebox: monthly report schedule: %w", err)
	}
	activate, err := fy.ParseMonthDay(lane.ActivateOn)
	if err != nil {
		return nil, fmt.Errorf("livebox: fy.overlap_activate_on: %w", err)
	}
	deadline, err := fy.ParseMonthDay(lane.OldYearDeadline)
	if err != nil {
		return nil, fmt.Errorf("livebox: fy.old_year_deadline: %w", err)
	}

	c := &calendar{
		cfg:        fy.Config{Mode: fy.ModeFY, OverlapActivateOn: activate, OldYearDeadline: deadline},
		deadlineMD: deadline,
		installed:  start.Start(),
		cloud:      cloud,
		nas:        nas,
		maint:      maint,
		weekly:     weekly,
		monthly:    monthly,
		recs:       map[prevKey]*prevRec{},
		checks:     map[string]*checkHist{},
	}

	out := make([]Day, 0, days)
	var prev *Day
	for i := 0; i < days; i++ {
		d := start.AddDays(i)
		day, err := c.buildDay(i, d, prev)
		if err != nil {
			return nil, err
		}
		out = append(out, day)
		cp := day
		prev = &cp
	}
	return out, nil
}

// prevKey identifies the previous-FY record of one target (fy_state:<target>:<FY>).
type prevKey struct {
	target string
	prev   string
}

// prevRec is the stored previous-FY state of one target.
type prevRec struct {
	state    fy.State
	deadline fy.Date
}

type calendar struct {
	cfg        fy.Config
	deadlineMD fy.MonthDay
	installed  time.Time // lane install (start 00:00 IST)
	cloud      schedule.Spec
	nas        schedule.Spec
	maint      schedule.Spec
	weekly     schedule.Spec
	monthly    schedule.Spec
	recs       map[prevKey]*prevRec
	checks     map[string]*checkHist // planned full checks per target and year (P224: FullCheckDue input)
}

// checkHist is what the planned healthy lane has recorded so far for one target and year: the full checks that
// run and the first backup row, the facts verify.FullCheckDue reads.
type checkHist struct {
	first time.Time
	recs  []verify.FullCheckRecord
}

type occurrence struct {
	at     time.Time
	job    string
	target string
}

// recFor returns the previous-FY record of target for the FY of at, creating it on first use the way
// fy.EffectivePrev does (05 s6.5 step 1): installed at or after the current FY start is an install floor
// (retired), otherwise the previous FY is active.
func (c *calendar) recFor(target string, at time.Time) *prevRec {
	cur := fy.Of(at)
	key := prevKey{target: target, prev: cur.Prev().Name()}
	if r, ok := c.recs[key]; ok {
		return r
	}
	r := &prevRec{deadline: fy.DefaultDeadline(cur, c.deadlineMD)}
	if !c.installed.Before(cur.Start()) {
		r.state = fy.StateRetired
	} else {
		r.state = fy.StateActive
	}
	c.recs[key] = r
	return r
}

// passesFor returns the expected passes of a target at at, from fy.ExpectedPasses.
func (c *calendar) passesFor(target string, at time.Time) ([]fy.Pass, error) {
	r := c.recFor(target, at)
	ps, err := fy.ExpectedPasses(c.cfg, at, fy.Effective{FY: fy.Of(at).Prev(), State: r.state, FinalDeadline: r.deadline})
	if err != nil {
		return nil, fmt.Errorf("livebox: expected passes %s at %s: %w", target, at.Format(time.RFC3339), err)
	}
	return ps, nil
}

func istAt(d fy.Date, hh, mm int) time.Time {
	return time.Date(d.Y, d.M, d.D, hh, mm, 0, 0, buildinfo.IST())
}

// occursOn returns the instant of s on day d when s fires that day.
func occursOn(s schedule.Spec, d fy.Date) (time.Time, bool) {
	t := istAt(d, s.Hour, s.Minute)
	return t, s.Matches(t)
}

func hasOrder(ps []fy.Pass, order int) bool {
	for _, p := range ps {
		if p.Order == order {
			return true
		}
	}
	return false
}

func (c *calendar) buildDay(i int, d fy.Date, prev *Day) (Day, error) {
	noon := istAt(d, 12, 0)
	day := Day{Date: d, Weekday: noon.Weekday(), FY: fy.Of(noon).Name()}
	day.Flags = DayFlags{
		Sunday:       day.Weekday == time.Sunday,
		Monday:       day.Weekday == time.Monday,
		FirstOfMonth: d.D == 1,
		LeapDay:      d.M == time.February && d.D == 29,
		FirstRun:     i == 0,
	}

	var occ []occurrence
	add := func(s schedule.Spec, job, target string) {
		if at, ok := occursOn(s, d); ok {
			occ = append(occ, occurrence{at: at, job: job, target: target})
		}
	}
	add(c.cloud, JobBackup, TargetCloud)
	add(c.nas, JobBackup, TargetNAS)
	add(c.maint, JobMaintenance, "")
	add(c.weekly, JobWeeklyReport, "")
	add(c.monthly, JobMonthlyReport, "")
	occ = append(occ,
		occurrence{at: istAt(d, 9, 0), job: JobProbe0900},
		occurrence{at: istAt(d, 23, 30), job: JobProbe2330},
	)
	sort.SliceStable(occ, func(a, b int) bool { return occ[a].at.Before(occ[b].at) })

	// Process in time order so that a retirement at 02:01 is seen by the later occurrences of the day.
	for _, o := range occ {
		day.Events = append(day.Events, Event{At: o.at, Job: o.job, Target: o.target})
		switch o.job {
		case JobBackup:
			ps, err := c.passesFor(o.target, o.at)
			if err != nil {
				return Day{}, err
			}
			for _, p := range ps {
				// P88, P224: planned through the runner's own rule, with the history this lane has made so far.
				h := c.checks[o.target+"|"+p.FY]
				if h == nil {
					h = &checkHist{}
					c.checks[o.target+"|"+p.FY] = h
				}
				checkNight, _ := verify.FullCheckDue(verify.FullCheckDueInput{Target: o.target, ScheduledFor: o.at,
					History: h.recs, FirstRow: h.first})
				// P84: the previous year's SUCCESS pass (its final backup) includes the full comparison on any night.
				full := checkNight || fy.FinalCompareRequired(fy.ModeFY, p.Order, p.FY, o.at, StatusSuccess)
				if h.first.IsZero() {
					h.first = o.at
				}
				if full {
					h.recs = append([]verify.FullCheckRecord{{ScheduledFor: o.at, Ran: true, Result: verify.FullVerified}}, h.recs...)
				}
				day.Passes = append(day.Passes, PassExpect{
					At: o.at, Job: o.job, Target: o.target, FY: p.FY, Order: p.Order,
					Allowed: []string{StatusSuccess}, FullCheck: full,
				})
			}
			// Healthy lane: the previous FY is retired by the target's first SUCCESS pass after ActiveSince.
			if hasOrder(ps, fy.PassOrderPrevious) {
				c.recFor(o.target, o.at).state = fy.StateRetired
			}
			// P201: the first good backup of a destination is not mailed (AAM-RUN-07 is dashboard-only), so the
			// calendar plans no mail for it.
		case JobMaintenance:
			// OnDeadline (clock allowed): an active previous FY past its deadline is held, which drops its pass.
			if r, ok := c.recs[prevKey{target: TargetCloud, prev: fy.Of(o.at).Prev().Name()}]; ok {
				if r.state == fy.StateActive && !o.at.Before(fy.FinalDeadlineAt(r.deadline)) {
					r.state = fy.StateHeld
				}
			}
			if r, ok := c.recs[prevKey{target: TargetNAS, prev: fy.Of(o.at).Prev().Name()}]; ok {
				if r.state == fy.StateActive && !o.at.Before(fy.FinalDeadlineAt(r.deadline)) {
					r.state = fy.StateHeld
				}
			}
		case JobWeeklyReport, JobMonthlyReport:
			// The period of a report due on day d ends at d 00:00 (16 s6.1). A period that ended at or before the
			// install is "not installed yet" and the job mails nothing (UI-M1): a lane that starts on a Monday or
			// on the 1st gets no report mail on its first day.
			if !istAt(d, 0, 0).After(c.installed) {
				break
			}
			kind := MailReportWeekly
			if o.job == JobMonthlyReport {
				kind = MailReportMonthly
			}
			day.Mails = append(day.Mails, MailExpect{Kind: kind, Audience: AudienceReports, Count: 1})
		}
	}

	for _, f := range fy.FoldersToCreate(c.cfg, istAt(d, 5, 0)) {
		day.FYFolders = append(day.FYFolders, f.Name())
	}

	endOfDay := time.Date(d.Y, d.M, d.D, 23, 59, 59, 0, buildinfo.IST())
	day.Flags.OverlapEnd = fy.NextActive(c.cfg, endOfDay)
	day.Flags.ActivationDay = day.Flags.OverlapEnd && (prev == nil || !prev.Flags.OverlapEnd)
	day.Flags.SwitchDay = prev != nil && prev.FY != day.FY
	return day, nil
}
