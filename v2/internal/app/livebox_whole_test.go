//go:build livebox

package app

// The whole-drive lane (2.1 package LB, scope A3): TestLiveboxLane with -lb.mode whole_drive. The real composed app
// runs a few simulated days with source.mode = "whole_drive": the source folder is mirrored as it is, with no year
// folders. The days are fixed by their number from the start, so a lane of fewer days runs fewer of them:
//
//	day 0  an ordinary night (the first upload)
//	day 1  a locked file and a bad name: AAM-LCK-01 and AAM-NAM-01 (#37)
//	day 2  a year row left over from before a switch of layout is planted: it runs no rclone and no year row runs (#44)
//	day 3  the layout is switched to year folders by hand: BLOCKED AAM-DST-15 on both targets, nothing moved (#19)
//	day 4  still switched: blocked again, the one ACTION mail per target stands, no RESOLVED mail (#19, review fix)
//	day 5  the owner puts the layout back: the backups go on and the incident closes
//
// Every day the status page is judged against the open incidents (#38, #45, #52). A source at a drive root is not
// simulated: it needs a second volume and the shadow copy service (docs/plans/2.1_PLAN.md, whole-drive pipeline case
// 6c on the trial box).

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/livebox"
	"aam/internal/store"
)

// lbWholeScn is what happens on one day of the whole-drive lane.
type lbWholeScn struct {
	lock, badName, leftover, switched, revert bool
}

func (l *lbLane) wholeScenario() lbWholeScn {
	switch l.dayIdx {
	case 1:
		return lbWholeScn{lock: true, badName: true}
	case 2:
		return lbWholeScn{lock: true, leftover: true}
	case 3:
		return lbWholeScn{lock: true} // the third night in a row: AAM-LCK-01 is mailed
	case lbWholeSwitchDay, lbWholeSwitchDay + 1:
		return lbWholeScn{switched: true}
	case lbWholeSwitchDay + 2:
		return lbWholeScn{revert: true}
	}
	return lbWholeScn{}
}

// lbWholeSwitchDay is the day on which the layout is switched by hand; the lane then has two blocked nights and,
// when it runs long enough, a day on which the owner puts it back.
const lbWholeSwitchDay = 4

const (
	lbWholeYear    = "FY26-27" // the year folder of the switch days (the lane runs in December 2026)
	lbWholeLocked  = "Client_000/open_ledger.xlsx"
	lbWholeBadName = "Client_000/bad name."
)

// lbLongPath is the \\?\ form of a path (NTFS names that end in a dot or a space need it).
func lbLongPath(p string) string { return `\\?\` + p }

// wholeStart makes the day's world and returns the way back. It runs at midnight after the churn.
func (l *lbLane) wholeStart(sc lbWholeScn) (func(), error) {
	e := l.env
	var undo []func()
	back := func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		undo = nil
	}
	if sc.revert {
		cp := *e.App.Config()
		cp.Source.Mode = "whole_drive"
		e.App.SetConfig(&cp)
		if err := os.RemoveAll(filepath.Join(e.SrcDir, lbWholeYear)); err != nil {
			return back, err
		}
	}
	if sc.switched {
		if l.dayIdx == lbWholeSwitchDay {
			// the owner now keeps year folders: one year folder with a file, and a hand edit of source.mode
			dir := filepath.Join(e.SrcDir, lbWholeYear)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return back, err
			}
			if err := os.WriteFile(filepath.Join(dir, "ledger.txt"), []byte("year folder "+l.dayKey), 0o644); err != nil {
				return back, err
			}
			cp := *e.App.Config()
			cp.Source.Mode = "fy"
			e.App.SetConfig(&cp)
			for _, m := range []struct{ label, root string }{{"cloud mirror", e.BucketDir}, {"nas mirror", e.NASDir}} {
				snap, err := livebox.TakeTreeSnapshot(m.root, livebox.TreeFull)
				if err != nil {
					return back, fmt.Errorf("snapshot %s: %w", m.label, err)
				}
				l.wholeSnap[m.label] = snap
			}
		}
	}
	if sc.lock {
		p := filepath.Join(e.SrcDir, filepath.FromSlash(lbWholeLocked))
		if err := os.WriteFile(p, []byte("ledger "+l.dayKey), 0o644); err != nil {
			return back, err
		}
		name16, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			return back, err
		}
		h, err := syscall.CreateFile(name16, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			return back, err
		}
		undo = append(undo, func() { _ = syscall.CloseHandle(h) })
	}
	if sc.badName {
		p := lbLongPath(filepath.Join(e.SrcDir, filepath.FromSlash(lbWholeBadName)))
		if err := os.WriteFile(p, []byte("a name Windows cannot open "+l.dayKey), 0o644); err != nil {
			return back, err
		}
		undo = append(undo, func() { _ = os.Remove(p) })
	}
	return back, nil
}

// plantLeftover queues a year row for the cloud as an install that was switched from year folders would still hold
// it (#44): one pass of FY26-27 at 03:00, which is not a night the schedule makes.
func (l *lbLane) plantLeftover() error {
	e := l.env
	at := time.Date(l.day.Date.Y, l.day.Date.M, l.day.Date.D, 3, 0, 0, 0, lbIST())
	return e.DB.Write(l.ctx, func(tx *store.Tx) error {
		_, err := e.App.Runner.WriteOccurrence(l.ctx, tx, runner.OccurrenceSpec{
			Job: livebox.JobBackup, Target: livebox.TargetCloud, ScheduledFor: at, Trigger: "scheduled",
			Passes: []runner.PassSpec{{FY: lbWholeYear, Order: 0}}, EnqueuedAt: at,
		})
		return err
	})
}

// wholeProbe is probe() for the whole-drive lane: the page is judged against the open incidents, and a healthy page
// has one "Whole drive" row per target and no "this year" row (#38).
func (l *lbLane) wholeProbe(ev livebox.Event) {
	e := l.env
	name := "0900"
	if ev.Job == livebox.JobProbe2330 {
		name = "2330"
	}
	cookie, err := e.login("viewer")
	if err != nil {
		l.add(livebox.CheckStatusFetch(0, "login failed: "+err.Error()))
		return
	}
	code, body, _, _ := e.webDo(http.MethodGet, "/status", nil, cookie)
	if _, werr := l.ev.WriteStatus(l.dayKey, name, []byte(body)); werr != nil {
		l.harnessFail("write status snapshot: %v", werr)
	}
	l.add(livebox.CheckStatusFetch(code, body))
	if l.dayIdx == 0 && name == "0900" {
		return // the NAS has not had its first night yet
	}
	l.statusVerdict(code, body, 0, 2)
}

// wholeMails reads every SENT mail of the lane so far with the fault code of its incident and its body.
func (l *lbLane) wholeMails() ([]livebox.SentMail, map[string]string, error) {
	notes, err := l.env.DB.NotificationsBetween(l.ctx, l.conf.Start.Start(), l.env.Clock.Now().Add(time.Minute))
	if err != nil {
		return nil, nil, err
	}
	var out []livebox.SentMail
	for _, n := range notes {
		if n.Outcome != "SENT" {
			continue
		}
		m := livebox.SentMail{Kind: n.Kind, Subject: n.Subject, At: n.CreatedAt}
		if n.IncidentKey != nil {
			m.IncidentKey = *n.IncidentKey
			if inc, err := l.env.DB.GetIncident(l.ctx, *n.IncidentKey); err == nil && inc != nil {
				m.Code = inc.FaultCode
			}
		}
		out = append(out, m)
	}
	bodies := map[string]string{}
	for _, m := range l.env.Sinks.mails() {
		bodies[m.Subject] = m.Body
	}
	return out, bodies, nil
}

// wholeAllowed is the healthy status list of a target's backup row on the day.
func (sc lbWholeScn) allowed() []string {
	switch {
	case sc.switched:
		return []string{"BLOCKED"}
	case sc.lock || sc.badName:
		return []string{"SKIPPED_FILES"}
	}
	return []string{"SUCCESS"}
}

// wholePlanned is the day's plan for the rows oracles: the calendar's non-backup jobs and its check nights, with
// one whole-folder pass per target in place of the year passes.
func (l *lbLane) wholePlanned(sc lbWholeScn) livebox.PlannedDay {
	pd := lbPlanned(l.day)
	if sc.lock || sc.badName || sc.leftover || sc.switched || sc.revert {
		pd.Idle = false // the scenario itself plants the change; a Sunday is not an idle night here
	}
	var keep []livebox.PlannedPass
	for _, p := range pd.Passes {
		if p.Job != livebox.JobBackup {
			keep = append(keep, p)
		}
	}
	pass := func(tgt, year string, allowed []string) livebox.PlannedPass {
		p := livebox.PlannedPass{Job: livebox.JobBackup, Target: tgt, FY: year, Order: 0, Allowed: allowed}
		for _, c := range l.day.Passes {
			if c.Job == livebox.JobBackup && c.Target == tgt && c.Order == 0 {
				p.FullCheck = c.FullCheck
			}
		}
		return p
	}
	var rows []livebox.PlannedPass
	// scheduled order: cloud 02:01, the planted year row 03:00, nas 21:01
	year := ""
	if sc.switched {
		year = lbWholeYear // the hand-edited config runs year passes; the stored layout blocks them (#19)
	}
	rows = append(rows, pass(livebox.TargetCloud, year, sc.allowed()))
	if sc.leftover {
		rows = append(rows, livebox.PlannedPass{Job: livebox.JobBackup, Target: livebox.TargetCloud, FY: lbWholeYear, Order: 0, Allowed: []string{"FAILED"}})
	}
	rows = append(rows, pass(livebox.TargetNAS, year, sc.allowed()))
	pd.Passes = append(rows, keep...)
	pd.FYFolders = nil
	return pd
}

// wholeMailPlan is the day's planned mails: the reports of the calendar and what each scenario must raise. The
// layout incident of day 3 is one ACTION per target; day 4 sends nothing new; the lock and the bad name are one
// alert each per target; the leftover year row ends FAILED AAM-SYS-13 and raises that code for the cloud.
func (l *lbLane) wholeMailPlan(sc lbWholeScn, pd *livebox.PlannedDay) {
	add := func(kind, code string, n int) {
		pd.Mails = append(pd.Mails, livebox.PlannedMail{Kind: kind, Code: code, Audience: livebox.AudienceAlerts, Count: n})
	}
	switch {
	case l.dayIdx == 1:
		// AAM-NAM-01 is mailed from the first night (P159), one incident for the source folder (both targets);
		// AAM-LCK-01 needs three nights in a row, so day 1 has none.
		add("ACTION", faults.CodeNAM01, 1)
	case l.dayIdx == 3 && sc.lock:
		add("ACTION", faults.CodeLCK01, 2)
	case sc.leftover:
		add("ACTION", faults.CodeSYS13, 1)
		// the names are gone again: the incident closes with one RESOLVED mail, whatever the lock did to the row
		add("RESOLVED", faults.CodeNAM01, 1)
	case sc.revert:
		// the owner puts the layout back: both open incidents close, one RESOLVED mail per destination each
		add("RESOLVED", faults.CodeDST15, 2)
		add("RESOLVED", faults.CodeLCK01, 2)
	case l.dayIdx == lbWholeSwitchDay:
		add("ACTION", faults.CodeDST15, 2)
	}
}

// wholeJudge runs at the end of the day while the world is still as the scenario made it.
func (l *lbLane) wholeJudge(sc lbWholeScn) error {
	e := l.env
	runs, err := livebox.ListAllRuns(l.ctx, e.DB)
	if err != nil {
		return err
	}
	if !sc.switched { // on a blocked night the year rows are the hand-edited config's own, judged by CheckLayoutBlocked
		l.add(livebox.CheckWholeNoYearRows(l.dayKey, runs, sc.leftover))
	}
	targets := []string{livebox.TargetCloud, livebox.TargetNAS}
	if sc.switched {
		l.add(livebox.CheckLayoutBlocked(l.dayKey, runs, targets))
		for label, root := range map[string]string{"cloud mirror": e.BucketDir, "nas mirror": e.NASDir} {
			l.add(livebox.CheckFrozen(label+" (blocked night)", l.wholeSnap[label], root))
		}
		// the year folder stays out of both mirrors
		for _, root := range []string{e.BucketDir, e.NASDir} {
			if _, err := os.Stat(filepath.Join(root, lbWholeYear)); err == nil {
				l.add(livebox.Check{ID: "GO-WHL-02", Verdict: livebox.Fail, Expected: "no year folder written while blocked", Observed: filepath.Join(root, lbWholeYear)})
			}
		}
	}
	if sc.leftover {
		if _, err := os.Stat(filepath.Join(e.BucketDir, lbWholeYear)); err == nil {
			l.add(livebox.Check{ID: "GO-WHL-01", Verdict: livebox.Fail, Expected: "the leftover year row copied nothing", Observed: "cloud has " + lbWholeYear})
		}
	}
	mails, bodies, err := l.wholeMails()
	if err != nil {
		return err
	}
	if sc.lock || sc.badName {
		codes := []string{faults.CodeNAM01}
		if l.dayIdx != 1 {
			codes = nil // NAM-01 is mailed on the night the name appears; AAM-LCK-01 needs the third night in a row
		}
		if l.dayIdx == 3 {
			codes = []string{faults.CodeLCK01}
		}
		if len(codes) > 0 {
			l.add(livebox.CheckWholeSkipMails(l.dayKey, codes, mails, bodies))
		}
	}
	if l.dayIdx > lbWholeSwitchDay && sc.switched {
		l.add(livebox.CheckLayoutMails(l.cal[lbWholeSwitchDay].Date.Start(), l.day.Date.Start(), mails, 2))
	}
	if sc.revert {
		open, err := e.DB.OpenIncidents(l.ctx, nil)
		if err != nil {
			return err
		}
		var still []string
		for _, inc := range open {
			if inc.FaultCode == faults.CodeDST15 {
				still = append(still, inc.Key)
			}
		}
		v := livebox.Pass
		if len(still) > 0 {
			v = livebox.Fail
		}
		l.add(livebox.Check{ID: "GO-WHL-05", Verdict: v, Expected: "AAM-DST-15 closes on the first good night after the layout is put back", Observed: still})
	}
	return nil
}

func (l *lbLane) wholeChurn() error {
	midnight := l.day.Date.Start()
	if _, err := livebox.ApplyDay(l.env.SrcDir, midnight, l.env.Conf.Seed, livebox.RoleConfigured, "", l.env.Conf.LargeMB); err != nil {
		return fmt.Errorf("churn: %w", err)
	}
	return nil
}

func (l *lbLane) runWholeDay() error {
	e := l.env
	day := l.day
	midnight := day.Date.Start()
	e.Clock.Set(midnight)
	if _, count, err := lbProcesses(); err == nil {
		l.selfProcs = count
	}
	if err := l.safety(midnight); err != nil {
		return err
	}
	sc := l.wholeScenario()
	if err := l.wholeChurn(); err != nil {
		return err
	}
	undo, err := l.wholeStart(sc)
	if err != nil {
		undo()
		return fmt.Errorf("scenario: %w", err)
	}
	defer undo()

	byTime := map[time.Time][]livebox.Event{}
	for h := 1; h < 24; h++ {
		byTime[time.Date(day.Date.Y, day.Date.M, day.Date.D, h, 0, 0, 0, lbIST())] = nil
	}
	byTime[time.Date(day.Date.Y, day.Date.M, day.Date.D, 10, 0, 0, 0, lbIST())] = nil
	for _, ev := range day.Events {
		byTime[ev.At] = append(byTime[ev.At], ev)
	}
	times := make([]time.Time, 0, len(byTime))
	for t := range byTime {
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })

	endOfDay := time.Date(day.Date.Y, day.Date.M, day.Date.D, 23, 59, 0, 0, lbIST())
	planted := false
	for i, t := range times {
		e.Clock.Set(t)
		limit := endOfDay
		if i+1 < len(times) {
			limit = times[i+1]
		}
		if sc.leftover && !planted && t.Hour() == 3 {
			if err := l.plantLeftover(); err != nil {
				return fmt.Errorf("plant leftover year row: %w", err)
			}
			planted = true
		}
		evs := byTime[t]
		if err := l.instant(evs, limit); err != nil {
			return err
		}
		for _, ev := range evs {
			if ev.Job == livebox.JobProbe0900 || ev.Job == livebox.JobProbe2330 {
				l.wholeProbe(ev)
			}
		}
		e.Sinks.rotateIfDue()
	}
	e.Clock.Set(endOfDay)
	if err := l.wholeJudge(sc); err != nil {
		return fmt.Errorf("whole-drive oracle: %w", err)
	}
	undo()
	return l.endOfWholeDay(sc)
}

func (l *lbLane) endOfWholeDay(sc lbWholeScn) error {
	e := l.env
	ctx := l.ctx
	now := e.Clock.Now()
	planned := l.wholePlanned(sc)

	cs, err := livebox.RowsChecks(ctx, e.DB, planned, now)
	if err != nil {
		return fmt.Errorf("RowsChecks: %w", err)
	}
	l.add(cs...)
	if cs, err = livebox.MetricChecks(ctx, e.DB, planned); err != nil {
		return fmt.Errorf("MetricChecks: %w", err)
	}
	l.add(cs...)

	mp := planned
	l.wholeMailPlan(sc, &mp)
	var sink []livebox.SinkMail
	for _, m := range e.Sinks.mails() {
		id := strings.TrimSpace(m.Headers.Get("Message-Id"))
		bare := strings.Trim(id, "<>")
		sink = append(sink, livebox.SinkMail{MessageID: id, RcptTo: m.To}, livebox.SinkMail{MessageID: bare, RcptTo: m.To})
	}
	// Day 4 (and day 5, which closes the incident) are judged by GO-WHL-03; the generic equality rules
	// stay on for every day.
	rules := livebox.MailRules{AlertRcpts: e.Cfg.Notifications.Alerts, ReportRcpts: e.Cfg.Notifications.Reports,
		IgnoreCodes: l.ignoreCodes(), InjectionDays: l.wholeScenarioDays()}
	if cs, err = livebox.MailChecks(ctx, e.DB, mp, rules, sink); err != nil {
		return fmt.Errorf("MailChecks: %w", err)
	}
	l.add(cs...)

	if err := l.wholeTreeChecks(sc); err != nil {
		return err
	}
	l.add(
		livebox.CheckNASOccurrences("GO-SPY-01", livebox.JobBackup, l.wholeOccs()),
		livebox.CheckWakePerPass(l.nasOccs),
		livebox.CheckNASCallScope(l.nasCalls),
		livebox.CheckLockAbsent(e.Paths.Lock()),
	)
	runLogsDay := filepath.Join(e.Paths.RunLogsDir(), l.dayKey)
	if _, err := os.Stat(runLogsDay); err == nil {
		l.add(livebox.CheckNoShutdownBinary(runLogsDay, e.BoxIP), livebox.CheckArgvInLane(runLogsDay, e.LaneRoot, []string{e.BoxIP}))
	}
	if procs, selfCount, perr := lbProcesses(); perr != nil {
		l.harnessFail("%v", perr)
	} else {
		l.add(livebox.CheckNoOrphanRclone(e.LaneRoot, procs))
		l.lastProcs, l.selfProcs = procs, selfCount
	}
	l.retention()
	return nil
}

// wholeScenarioDays are the days whose scenario raises problem mail: the generic healthy-day rule (GO-M2) does not
// judge them or the day after.
func (l *lbLane) wholeScenarioDays() []time.Time {
	var out []time.Time
	for i, d := range l.cal {
		if i == 0 {
			continue
		}
		save := l.dayIdx
		l.dayIdx = i
		sc := l.wholeScenario()
		l.dayIdx = save
		if sc.lock || sc.badName || sc.leftover || sc.switched || sc.revert {
			out = append(out, d.Date.Start())
		}
	}
	return out
}

// wholeTreeChecks compares the source with each mirror that a SUCCESS pass wrote to. The locked and bad-named days
// and the blocked days do not compare (the source holds files that cannot be copied, or nothing was written).
func (l *lbLane) wholeTreeChecks(sc lbWholeScn) error {
	e := l.env
	rows, err := l.rowsOfDay()
	if err != nil {
		return err
	}
	if sc.lock || sc.badName || sc.switched {
		return nil
	}
	var copies []string
	nasOK := false
	for _, r := range rows {
		if r.Job != livebox.JobBackup || r.Status != "SUCCESS" || r.FY != "" {
			continue
		}
		switch r.Target {
		case livebox.TargetCloud:
			copies = append(copies, e.BucketDir)
		case livebox.TargetNAS:
			copies = append(copies, e.NASDir)
			nasOK = true
		}
	}
	if len(copies) == 0 {
		return nil
	}
	mode := livebox.TreeCheap
	if l.day.Flags.Sunday || l.dayIdx == 0 || sc.revert {
		mode = livebox.TreeFull
	}
	l.add(livebox.CheckTreeMatch(e.SrcDir, copies, mode))
	if nasOK {
		l.add(livebox.CheckEmptyDirs(e.SrcDir, e.NASDir))
	}
	return nil
}

// wholeOccs is the NAS occurrence list for GO-SPY-01 without the night after a blocked night: a blocked pass is not a
// good one, so AAM does not shut the NAS down, and the next occurrence finds it awake (WokeByUs false) and has
// nothing to wake. That is the rule working, not a missed wake.
func (l *lbLane) wholeOccs() []livebox.NASOccurrence {
	var out []livebox.NASOccurrence
	for _, o := range l.nasOccs {
		// l.nasOccs holds the day's occurrences only, so "after a blocked night" is the day number.
		if o.Job == livebox.JobBackup && l.dayIdx > lbWholeSwitchDay && !o.WokeByUs && o.WakeCalls == 0 {
			continue
		}
		out = append(out, o)
	}
	return out
}

// spyOccs is the NAS occurrence list the spy oracles judge: all of them, but in whole-drive mode without the
// occurrences that found the NAS still awake after a blocked night.
func (l *lbLane) spyOccs() []livebox.NASOccurrence {
	if l.conf.Mode == "whole_drive" {
		return l.wholeOccs()
	}
	return l.nasOccs
}
