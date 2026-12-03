//go:build livebox

package app

// C15 of docs/v2-lean/plan/LIVEBOX_GO_TESTMATRIX_2026-11-29.md: TestLiveboxLane, the lane runner of the Go live-box
// harness. Per simulated day it sets the fake clock, applies the source churn, runs the real scheduler tick at every
// calendar instant and every full hour, lets the real runner drain the queue (advancing the clock to a retry's
// not_before when it falls before the next instant), runs the user probes through the real dashboard handler, and then
// runs every oracle of package livebox and writes the evidence. No product code is changed.
//
// Run (the box): livebox.test.exe -test.run ^TestLiveboxLane$ -test.timeout 0 -test.v -lb.lane s14 -lb.stamp x1 ...

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/core/fy"
	"aam/internal/livebox"
	"aam/internal/store"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

var lbProdLock = flag.String("lb.prod-lock", `C:\AAMBackup\runtime\backup.lock`, "production backup.lock path (S-GO-10 pauses while it exists)")

const lbWatchdogGrace = 2 * time.Hour

// lbCO is the first COPY_ONLY row of one (target, FY) and what the user did about it (GO-USR-01).
type lbCO struct {
	FirstDay    string `json:"first_day"`
	FirstIdx    int    `json:"first_idx"`
	RowID       int64  `json:"row_id"`
	Approved    bool   `json:"approved"`
	ApprovedDay string `json:"approved_day,omitempty"`
	Done        bool   `json:"done"`
}

// lbFrozen are the two snapshots of a retired (target, FY) copy: cheap for ordinary days, full for special days.
type lbFrozen struct {
	Cheap livebox.TreeSnapshot `json:"cheap"`
	Full  livebox.TreeSnapshot `json:"full"`
}

// lbState is state.json: what a resume needs besides the database and the evidence.
type lbState struct {
	LastDay  string               `json:"last_day"`
	DaysDone int                  `json:"days_done"`
	CopyOnly map[string]*lbCO     `json:"copy_only"`
	Frozen   map[string]*lbFrozen `json:"frozen"`
	RetKnown bool                 `json:"ret_known"`
	LastReal string               `json:"last_real_update"`
	Seeded   map[string]bool      `json:"seeded"`
}

type lbMailRow struct {
	Day       string   `json:"day"`
	Subject   string   `json:"subject"`
	To        []string `json:"to"`
	MessageID string   `json:"message_id"`
}

type lbLane struct {
	t    *testing.T
	ctx  context.Context
	env  *lbEnv
	conf lbConf
	ev   *livebox.Evidence
	cal  []livebox.Day
	st   lbState

	// per day
	day            livebox.Day
	dayIdx         int
	dayKey         string
	checks         []livebox.Check
	events         int
	nasOccs        []livebox.NASOccurrence
	nasCalls       []livebox.NASCall
	spyRows        []any
	passCount      map[string]int
	everActive     map[string]map[string]bool
	versionsBefore []string
	mailsWritten   int
	lastProcs      []livebox.LiveProcess
	selfProcs      int
	inject         []time.Time

	faults map[string]string // YYYY-MM-DD -> fault name
	flt    *lbFault          // the fault active today
}

func (l *lbLane) add(cs ...livebox.Check) {
	for _, c := range cs {
		if c.Day == "" {
			c.Day = l.dayKey
		}
		l.excuse(&c)
		l.checks = append(l.checks, c)
	}
}

func (l *lbLane) harnessFail(format string, a ...any) {
	l.add(livebox.Check{ID: "LB-HARNESS", Verdict: livebox.Fail, Observed: fmt.Sprintf(format, a...)})
}

func lbIsIdle(d fy.Date) bool {
	return d.M == time.August && d.D >= 1 && d.D <= 7
}

// lbPlanned converts a calendar day to the oracle input (Idle = Sunday or 1-7 Aug; passes drop At; mails drop Target).
func lbPlanned(d livebox.Day) livebox.PlannedDay {
	pd := livebox.PlannedDay{
		Date:      d.Date.Start(),
		Idle:      (d.Flags.Sunday || lbIsIdle(d.Date)) && !(d.Date.M == time.January && d.Date.D == 3),
		FYFolders: d.FYFolders,
	}
	for _, p := range d.Passes {
		pd.Passes = append(pd.Passes, livebox.PlannedPass{Job: p.Job, Target: p.Target, FY: p.FY, Order: p.Order, Allowed: p.Allowed})
	}
	for _, e := range d.Events {
		switch e.Job {
		case livebox.JobMaintenance, livebox.JobWeeklyReport, livebox.JobMonthlyReport:
			pd.Passes = append(pd.Passes, livebox.PlannedPass{Job: e.Job, Allowed: []string{livebox.StatusSuccess}})
		}
	}
	for _, m := range d.Mails {
		pm := livebox.PlannedMail{Kind: m.Kind, Code: m.Code, Audience: m.Audience, Count: m.Count}
		switch m.Kind {
		case livebox.MailReportWeekly:
			pm.Kind, pm.Code = "REPORT", "weekly"
		case livebox.MailReportMonthly:
			pm.Kind, pm.Code = "REPORT", "monthly"
		}
		pd.Mails = append(pd.Mails, pm)
	}
	return pd
}

func lbDirSize(root string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, e := d.Info(); e == nil {
			n += info.Size()
		}
		return nil
	})
	return n
}

// lbProcesses lists rclone.exe and this test binary's processes (name and command line) through PowerShell.
func lbProcesses() ([]livebox.LiveProcess, int, error) {
	self := strings.ToLower(filepath.Base(os.Args[0]))
	script := `Get-CimInstance Win32_Process | Where-Object { $_.Name -ieq 'rclone.exe' -or $_.Name -ieq '` + self + `' } | Select-Object Name,CommandLine | ConvertTo-Json -Compress`
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if err != nil {
		return nil, 0, fmt.Errorf("process list: %w", err)
	}
	txt := strings.TrimSpace(string(out))
	type row struct{ Name, CommandLine string }
	var rows []row
	switch {
	case txt == "":
	case strings.HasPrefix(txt, "["):
		if err := json.Unmarshal([]byte(txt), &rows); err != nil {
			return nil, 0, err
		}
	default:
		var r row
		if err := json.Unmarshal([]byte(txt), &r); err != nil {
			return nil, 0, err
		}
		rows = append(rows, r)
	}
	var procs []livebox.LiveProcess
	count := 0
	for _, r := range rows {
		procs = append(procs, livebox.LiveProcess{Image: r.Name, CmdLine: r.CommandLine})
		if strings.EqualFold(r.Name, self) {
			count++
		}
	}
	return procs, count, nil
}

// safetyContext collects the facts of every S-GO rule.
func (l *lbLane) safetyContext(now time.Time) livebox.SafetyContext {
	e := l.env
	free, ferr := winsys.DiskFreeBytes(e.LaneRoot)
	laneBytes := lbDirSize(e.LaneRoot)
	var leaves []string
	if ents, err := os.ReadDir(e.SrcDir); err == nil {
		for _, d := range ents {
			if d.IsDir() {
				leaves = append(leaves, d.Name())
			}
		}
	}
	cloudType := ""
	for _, kv := range e.Cloud.Env() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasSuffix(strings.ToUpper(k), "_TYPE") {
			cloudType = v
		}
	}
	sc := livebox.SafetyContext{
		Dev:            e.Conf.Dev,
		BoxIP:          e.BoxIP,
		ExpectedCommit: e.Conf.ExpCommit,
		BuiltFrom:      livebox.BuiltFrom,
		BuiltDirty:     livebox.BuiltDirty,
		LaneRoot:       e.LaneRoot,
		SandboxPaths: map[string]string{
			"paths.root": e.Paths.Root, "paths.bin": e.Paths.Bin, "source.path": e.SrcDir,
			"bucket": e.BucketDir, "nas.path": e.NASPath, "evidence": e.EvDir,
		},
		ProductionRoots:       e.Conf.ProdRoots,
		ProgramDataAAM:        `C:\ProgramData\AAM`,
		FirstFY:               fy.Of(e.Conf.Start.Start().Add(12 * time.Hour)).Name(),
		FYLeaves:              leaves,
		AppConfigPath:         e.Paths.Config(),
		LaneConfigPath:        e.Paths.Config(),
		RcloneExePath:         e.LaneRclone,
		LaneRcloneExePath:     e.LaneRclone,
		RcloneSHA256:          e.RcloneSHA,
		ExpectedRcloneSHA256:  lbRcloneSHA256,
		AamBackupActions:      nil,
		AamBackupActionsKnown: true,
		SMTPHost:              e.Cfg.Notifications.SMTPHost,
		MailSeamSet:           e.Sinks != nil,
		Recipients:            append(append([]string{}, e.Cfg.Notifications.Alerts...), e.Cfg.Notifications.Reports...),
		HealthcheckURL:        e.Cfg.Notifications.HealthcheckURL,
		CloudIsHarnessAdapter: true,
		CloudRemoteType:       cloudType,
		CloudRoot:             e.BucketDir,
		EnvList:               append([]string{}, e.Cloud.Env()...),
		ClockURLs:             []string{e.ClockURL},
		NASPath:               e.Cfg.NAS.Path,
		OutboundDials:         e.Spies.DialedAddrs(),
		NASDeps:               e.NASDeps,
		SpyWitness:            e.Spies,
		ProductionLockPath:    *lbProdLock,
		LockExists:            func(p string) bool { _, err := os.Stat(p); return err == nil },
		Now:                   time.Now(), // production runs in real time: S-GO-11 looks at the real clock
		ProductionJobs: []livebox.SafetyProdJob{
			{Name: "cloud", Spec: "daily 02:01"}, {Name: "rollover", Spec: "daily 06:00"}, {Name: "lan", Spec: "daily 21:01"},
		},
		LaneRootBytes:    &laneBytes,
		LaneProcessCount: &l.selfProcs,
	}
	if ferr == nil {
		sc.FreeBytesC = &free
	}
	_ = now
	return sc
}

// safety runs the S-GO rules; a refusal returns an error, a production pause waits (not in dev mode).
func (l *lbLane) safety(now time.Time) error {
	var results []livebox.Result
	for waited := time.Duration(0); ; waited += time.Minute {
		results = livebox.RunSafety(l.safetyContext(now))
		pauses := livebox.SafetyPauses(results)
		if len(pauses) == 0 || l.conf.Dev {
			break
		}
		if waited > 90*time.Minute {
			return fmt.Errorf("production stayed busy for 90 minutes: %s", pauses[0].Message)
		}
		l.t.Logf("safety pause (%s), waiting a minute", pauses[0].Message)
		time.Sleep(time.Minute)
	}
	var refused error
	for _, r := range results {
		c := livebox.Check{ID: r.Rule, Verdict: livebox.Pass, Observed: r.Message}
		switch r.Status {
		case livebox.SafetyRefuse:
			c.Verdict = livebox.Fail
			if l.conf.Dev && r.Rule == "S-GO-1" {
				c.Verdict = livebox.Known
				c.Observed = "dev mode: " + r.Message
			} else if refused == nil {
				refused = fmt.Errorf("%s refused: %s", r.Rule, r.Message)
			}
		case livebox.SafetyPause:
			c.Verdict = livebox.Known
		}
		// Passing rules are written on the first day of the run only; failures and pauses always.
		if c.Verdict == livebox.Pass && l.dayIdx > l.firstIdx() {
			continue
		}
		l.add(c)
	}
	return refused
}

func (l *lbLane) firstIdx() int { return l.st.DaysDone }

// ---------------------------------------------------------------- churn

func (l *lbLane) churn() error {
	e := l.env
	midnight := l.day.Date.Start()
	cur := fy.Of(midnight.Add(12 * time.Hour))
	ents, err := os.ReadDir(e.SrcDir)
	if err != nil {
		return err
	}
	for _, d := range ents {
		if !d.IsDir() {
			continue
		}
		f, err := fy.Parse(d.Name())
		if err != nil {
			continue
		}
		role := livebox.RoleClosed
		switch {
		case f == cur:
			role = livebox.RoleConfigured
		case f == cur.Next():
			role = livebox.RoleNext
		}
		root := filepath.Join(e.SrcDir, d.Name())
		if role == livebox.RoleNext && !l.st.Seeded[d.Name()] {
			// The product creates the next-FY folder with a README only; the user starts to fill it.
			if _, err := livebox.SeedTree(root, e.Conf.Seed+":"+d.Name(), max(12, e.Conf.Scale/4), time.Time{}); err != nil {
				return fmt.Errorf("seed %s: %w", d.Name(), err)
			}
			l.st.Seeded[d.Name()] = true
		}
		adverse := ""
		if kind, ok := e.Conf.Inject[l.dayKey]; ok && role == livebox.RoleConfigured {
			adverse = kind
		}
		if _, err := livebox.ApplyDay(root, midnight, e.Conf.Seed, role, adverse, e.Conf.LargeMB); err != nil {
			return fmt.Errorf("churn %s: %w", d.Name(), err)
		}
	}
	return nil
}

// approvalAt is when the injected deletions are approved (10:00, ApproveDays after the first injection).
func (l *lbLane) approvalAt() time.Time {
	var first time.Time
	for _, d := range l.inject {
		if first.IsZero() || d.Before(first) {
			first = d
		}
	}
	return first.AddDate(0, 0, l.conf.ApproveDays).Add(10 * time.Hour)
}

// held is the expected deletions-held state of both targets today, from the injection flags alone.
func (l *lbLane) held() []livebox.HeldWindow {
	var first time.Time
	for day, kind := range l.env.Conf.Inject {
		d, err := fy.ParseDate(day)
		if err == nil && kind == "mass_delete" && (first.IsZero() || d.Start().Before(first)) {
			first = d.Start()
		}
	}
	if first.IsZero() {
		return nil
	}
	var out []livebox.HeldWindow
	for _, tgt := range []string{livebox.TargetCloud, livebox.TargetNAS} {
		out = append(out, livebox.ExpectHeld(tgt, l.day.Date.Start(), first, l.conf.ApproveDays))
	}
	return out
}

// ---------------------------------------------------------------- tick, drain

func (l *lbLane) tick() {
	rep := l.env.App.Sched.Tick(l.ctx)
	for _, err := range rep.Errors {
		l.harnessFail("sched tick at %s: %v", l.env.Clock.Now().Format(time.RFC3339), err)
	}
	l.env.App.Runner.Wake()
}

// drain waits until no row is RUNNING or due-QUEUED. A retry whose not_before lies before limit is reached by
// moving the clock there. It fails after the real-time cap.
func (l *lbLane) drain(limit time.Time) error {
	deadline := time.Now().Add(l.conf.DrainCap)
	lastWake := time.Now()
	clk := l.env.Clock
	// A worker is still mailing and shutting the NAS down after its row turns terminal, so the clock
	// only moves once spy calls and mails have been quiet for a while.
	quietSince, seen := time.Now(), -1
	for {
		rows, err := l.env.DB.ListRuns(l.ctx, store.RunFilter{Limit: 200})
		if err != nil {
			return err
		}
		now := clk.Now()
		busy := false
		var nextNB *time.Time
		for _, r := range rows {
			switch r.Status {
			case "RUNNING":
				busy = true
			case "QUEUED":
				if r.NotBefore == nil || !r.NotBefore.After(now) {
					busy = true
				} else if nextNB == nil || r.NotBefore.Before(*nextNB) {
					nb := *r.NotBefore
					nextNB = &nb
				}
			}
		}
		if n := len(l.env.Spies.Calls()) + len(l.env.Sinks.mails()); busy || n != seen {
			seen, quietSince = n, time.Now()
		}
		if !busy && time.Since(quietSince) >= 750*time.Millisecond {
			if nextNB != nil && nextNB.Before(limit) {
				clk.Set(*nextNB)
				l.tick()
				continue
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("drain did not finish within %s of real time at sim %s", l.conf.DrainCap, now.Format(time.RFC3339))
		}
		if time.Since(lastWake) > time.Second {
			l.env.App.Runner.Wake()
			lastWake = time.Now()
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// ---------------------------------------------------------------- one instant

func (l *lbLane) instant(evs []livebox.Event, limit time.Time) error {
	e := l.env
	calls0 := len(e.Spies.Calls())
	l.tick()
	if err := l.drain(limit); err != nil {
		return err
	}
	calls := e.Spies.Calls()[calls0:]

	// Spy bookkeeping: which job and target the NAS calls of this instant belong to.
	jobAt, targetAt := "tick", ""
	for _, ev := range evs {
		if jobAt == "tick" || ev.Target == livebox.TargetNAS {
			jobAt, targetAt = ev.Job, ev.Target
		}
	}
	wake, shut := 0, 0
	prevUDP := false
	for _, c := range calls {
		l.spyRows = append(l.spyRows, map[string]any{"day": l.dayKey, "at": c.At.Format(time.RFC3339), "surface": c.Surface, "name": c.Name, "args": c.Args, "result": c.Result})
		switch {
		case c.Surface == "SendUDP" && strings.HasPrefix(c.Result, "magic packet"):
			// the product sends one burst of packets per wake; packets between two dials are one wake
			if !prevUDP {
				wake++
				l.nasCalls = append(l.nasCalls, livebox.NASCall{Op: "wake", Job: jobAt, Target: targetAt, Day: l.dayKey})
			}
		case c.Surface == "RunTool" && c.Name == "shutdown":
			if targetAt != livebox.TargetNAS && len(l.nasOccs) > 0 {
				last := &l.nasOccs[len(l.nasOccs)-1]
				last.ShutdownCalls++
				l.nasCalls = append(l.nasCalls, livebox.NASCall{Op: "shutdown", Job: last.Job, Target: "nas", Day: l.dayKey})
			} else {
				shut++
				l.nasCalls = append(l.nasCalls, livebox.NASCall{Op: "shutdown", Job: jobAt, Target: targetAt, Day: l.dayKey})
			}
		}
		if c.Surface == "SendUDP" {
			prevUDP = true
		} else if c.Surface == "Dial" {
			prevUDP = false // a new probe starts a new wake attempt
		}
	}
	for _, ev := range evs {
		if ev.Target != livebox.TargetNAS || (ev.Job != livebox.JobBackup && ev.Job != livebox.JobWeeklyAudit) {
			continue
		}
		rows, err := e.DB.RowsForOccurrence(l.ctx, ev.Job, "nas", ev.At)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			continue
		}
		occ := livebox.NASOccurrence{
			Job: ev.Job, Target: "nas", Day: l.dayKey, ShutdownAfterBackup: e.Cfg.NAS.ShutdownAfterBackup,
			WokeByUs: wake > 0, WakeCalls: wake, ShutdownCalls: shut,
		}
		for _, r := range rows {
			occ.PassStatuses = append(occ.PassStatuses, r.Status)
		}
		l.nasOccs = append(l.nasOccs, occ)
	}
	l.events++

	// Lock hygiene after every drain.
	if c := livebox.CheckLockAbsent(e.Paths.Lock()); c.Verdict != livebox.Pass {
		l.add(c)
	}
	// Backup passes seen: the status page shows the passes of the last occurrence (a retired previous FY is gone).
	for _, ev := range evs {
		if ev.Job != livebox.JobBackup {
			continue
		}
		n := 0
		for _, p := range l.day.Passes {
			if p.Job == livebox.JobBackup && p.Target == ev.Target && p.At.Equal(ev.At) && p.Order != fy.PassOrderPrevious {
				n++
			}
		}
		l.passCount[ev.Target] = n
	}
	return nil
}

// ---------------------------------------------------------------- user probes

func (l *lbLane) probe(ev livebox.Event) {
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
	rows := 0
	for _, tgt := range []string{livebox.TargetCloud, livebox.TargetNAS} {
		rows += 1 + l.passCount[tgt] // the whole-drive row and one row per FY pass
	}
	now := e.Clock.Now()
	l.add(livebox.CheckStatusFetch(code, body))
	// On Day 0 at 09:00, nas has not had its first 21:01 backup yet; on Dec 31, maintenance creates the next FY
	// at 06:00 after cloud's 02:01 backup, so the hero is not green until the next day's cloud backup.
	isDec31 := l.day.Date.M == time.December && l.day.Date.D == 31
	// Until the user has approved, a held target rightly makes the page not green.
	held := false
	for _, w := range l.held() {
		// Approval at 10:00 takes effect at each target's next run; the cloud's is 02:01 the next night.
		unapproved := l.conf.ApproveDays <= 0 || ev.At.Before(l.approvalAt().Add(17*time.Hour))
		held = held || (w.Incident && unapproved)
	}
	if !(l.dayIdx == 0 && name == "0900") && !isDec31 && !held {
		l.add(livebox.CheckStatusPage(code, body, rows, 2))
	}

	// Watchdog inputs as the product's overdue rule reads them.
	inst, _ := e.DB.GetTime(l.ctx, store.KeyInstalledAt)
	var installed time.Time
	if inst != nil {
		installed = *inst
	}
	var targets []watchdog.OverdueTarget
	for _, tgt := range []struct {
		name string
		max  int
	}{{"cloud", e.Cfg.Cloud.MaxHours}, {"nas", e.Cfg.NAS.MaxHours}} {
		var last time.Time
		if lg, err := e.DB.LastGoodForTarget(l.ctx, tgt.name); err == nil && lg != nil && lg.StartedAt != nil {
			last = *lg.StartedAt
		}
		open := false
		tn := tgt.name
		if incs, err := e.DB.OpenIncidents(l.ctx, &tn); err == nil {
			for _, inc := range incs {
				if inc.Kind == "ACTION" {
					open = true
				}
			}
		}
		targets = append(targets, watchdog.OverdueTarget{
			Name: tgt.name, LastGood: last, InstalledAt: installed, Period: 24 * time.Hour,
			MaxHours: time.Duration(tgt.max) * time.Hour, OpenIncident: open,
		})
	}
	l.add(livebox.CheckWatchdog(targets, now, lbWatchdogGrace))
}

// userSlot is 10:00: the user approves deletions after approve-del-after-days of copy-only (GO-USR-01).
func (l *lbLane) userSlot() {
	if l.conf.ApproveDays <= 0 {
		return
	}
	keys := make([]string, 0, len(l.st.CopyOnly))
	for k := range l.st.CopyOnly {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		co := l.st.CopyOnly[k]
		if co.Approved || l.dayIdx-co.FirstIdx < l.conf.ApproveDays {
			continue
		}
		target, fyName, _ := strings.Cut(k, "|")
		cookie, err := l.env.login("admin")
		if err != nil {
			l.add(livebox.Check{ID: "GO-USR-01", Verdict: livebox.Fail, Expected: "admin login", Observed: err.Error()})
			continue
		}
		// Like the dashboard, post the newest held row: an older one is refused as stale.
		newest, err := l.env.DB.NewestWithStatus(l.ctx, "backup", target, fyName, "COPY_ONLY")
		if err != nil {
			l.add(livebox.Check{ID: "GO-USR-01", Verdict: livebox.Fail, Expected: "newest COPY_ONLY row of " + k, Observed: err.Error()})
			continue
		}
		if newest != nil {
			co.RowID = newest.ID
		}
		form := url.Values{"kind": {"allow_deletes"}, "target": {target}, "fy": {fyName}, "from_run_id": {fmt.Sprint(co.RowID)}, "run_now": {"false"}}
		code, body, _, loc := l.env.webDo(http.MethodPost, "/decisions", form, cookie)
		if code != http.StatusSeeOther {
			l.add(livebox.Check{ID: "GO-USR-01", Verdict: livebox.Fail, Expected: "POST /decisions allow_deletes answers 303",
				Observed: fmt.Sprintf("HTTP %d for %s (%d bytes)", code, k, len(body))})
			co.Approved = true // do not retry every day; the failure is on record
			co.Done = true
			continue
		}
		co.Approved, co.ApprovedDay = true, l.dayKey
		l.t.Logf("day %s: approved deletions for %s (redirect %s)", l.dayKey, k, loc)
	}
}

// ---------------------------------------------------------------- end of day oracles

func (l *lbLane) rowsOfDay() ([]store.Run, error) {
	rows, err := l.env.DB.ListRuns(l.ctx, store.RunFilter{Limit: 400})
	if err != nil {
		return nil, err
	}
	var out []store.Run
	for _, r := range rows {
		if r.ScheduledFor.In(lbIST()).Format("2006-01-02") == l.dayKey {
			out = append(out, r)
		}
	}
	return out, nil
}

func (l *lbLane) endOfDay() error {
	e := l.env
	ctx := l.ctx
	now := e.Clock.Now()
	planned := livebox.ApplyHeld(lbPlanned(l.day), l.held())

	// Rows, metrics, FY.
	cs, err := livebox.RowsChecks(ctx, e.DB, planned, now)
	if err != nil {
		return fmt.Errorf("RowsChecks: %w", err)
	}
	l.add(cs...)
	if cs, err = livebox.MetricChecks(ctx, e.DB, planned); err != nil {
		return fmt.Errorf("MetricChecks: %w", err)
	}
	l.add(cs...)
	facts := livebox.FYFacts{
		Targets: []string{livebox.TargetCloud, livebox.TargetNAS}, SourceRoot: e.SrcDir, ConfigPath: e.Paths.Config(),
		ConfigSHA256: e.LaneCfgSHA, LaneStart: e.Conf.Start.Start(),
	}
	if cs, err = livebox.FYChecks(ctx, e.DB, planned, facts); err != nil {
		return fmt.Errorf("FYChecks: %w", err)
	}
	l.add(cs...)

	// Mail.
	var sink []livebox.SinkMail
	for _, m := range e.Sinks.mails() {
		id := strings.TrimSpace(m.Headers.Get("Message-Id"))
		bare := strings.Trim(id, "<>")
		sink = append(sink, livebox.SinkMail{MessageID: id, RcptTo: m.To}, livebox.SinkMail{MessageID: bare, RcptTo: m.To})
	}
	rules := livebox.MailRules{AlertRcpts: e.Cfg.Notifications.Alerts, ReportRcpts: e.Cfg.Notifications.Reports, InjectionDays: l.inject, Held: l.held()}
	if cs, err = livebox.MailChecks(ctx, e.DB, planned, rules, sink); err != nil {
		return fmt.Errorf("MailChecks: %w", err)
	}
	l.add(cs...)

	// Trees.
	if err := l.treeChecks(); err != nil {
		return err
	}

	// Spies, logs, lock, orphans.
	l.add(
		livebox.CheckNASOccurrences("GO-SPY-01", livebox.JobBackup, l.nasOccs),
		livebox.CheckNASOccurrences("GO-SPY-03", livebox.JobWeeklyAudit, l.nasOccs),
		livebox.CheckWakePerPass(l.nasOccs),
		livebox.CheckNASCallScope(l.nasCalls),
		livebox.CheckLockAbsent(e.Paths.Lock()),
	)
	runLogsDay := filepath.Join(e.Paths.RunLogsDir(), l.dayKey)
	if _, err := os.Stat(runLogsDay); err == nil {
		l.add(livebox.CheckNoShutdownBinary(runLogsDay, e.BoxIP), livebox.CheckArgvInLane(runLogsDay, e.LaneRoot, []string{e.BoxIP}))
	}
	procs, selfCount, perr := lbProcesses()
	if perr != nil {
		l.harnessFail("%v", perr)
	} else {
		l.add(livebox.CheckNoOrphanRclone(e.LaneRoot, procs))
		l.lastProcs, l.selfProcs = procs, selfCount
	}

	// User approval result, retention finding.
	if err := l.userChecks(); err != nil {
		return err
	}
	l.retention()
	return nil
}

func (l *lbLane) treeChecks() error {
	e := l.env
	rows, err := l.rowsOfDay()
	if err != nil {
		return err
	}
	full := l.day.Flags.Sunday || l.day.Flags.FirstOfMonth || l.day.Flags.LeapDay || l.day.Flags.ActivationDay || l.day.Flags.SwitchDay || l.dayIdx == 0
	mode := livebox.TreeCheap
	if full {
		mode = livebox.TreeFull
	}
	ents, err := os.ReadDir(e.SrcDir)
	if err != nil {
		return err
	}
	for _, d := range ents {
		if !d.IsDir() {
			continue
		}
		fyName := d.Name()
		var copies []string
		nasOK := false
		for _, r := range rows {
			if r.Job != livebox.JobBackup || r.Status != "SUCCESS" || r.FY != fyName {
				continue
			}
			switch r.Target {
			case livebox.TargetCloud:
				copies = append(copies, filepath.Join(e.BucketDir, fyName))
			case livebox.TargetNAS:
				copies = append(copies, filepath.Join(e.NASDir, fyName))
				nasOK = true
			}
		}
		if len(copies) == 0 {
			continue
		}
		src := filepath.Join(e.SrcDir, fyName)
		if l.day.Date.M == time.December && l.day.Date.D == 31 && fyName != fy.Of(l.day.Date.Start().Add(12*time.Hour)).Name() {
			continue // next-FY folder created at 06:00 Dec 31 by maintenance; first cloud/nas sync runs Jan 1
		}
		if sub, serr := os.ReadDir(src); serr == nil && (len(sub) == 0 || len(sub) == 1 && sub[0].Name() == "README_FY.txt") {
			continue // newly created FY folder, empty or with only the product's note: G1 says there is nothing to copy
		}
		l.add(livebox.CheckTreeMatch(src, copies, mode))
		if nasOK {
			l.add(livebox.CheckEmptyDirs(src, filepath.Join(e.NASDir, fyName)))
		}
	}

	// Versions placement and purge.
	cur := fy.Of(l.day.Date.Start().Add(12 * time.Hour)).Name()
	l.add(livebox.CheckVersionsPlacement(e.NASDir, filepath.Join(e.NASDir, cur)))
	l.add(livebox.CheckVersionsPurge(e.NASDir, l.versionsBefore, e.Conf.Retention, e.Clock.Now()))
	l.versionsBefore = l.versionsNow()

	// Frozen copies: a (target, FY) that had a pass earlier and has none today must not change.
	active := map[string]map[string]bool{livebox.TargetCloud: {}, livebox.TargetNAS: {}}
	for _, p := range l.day.Passes {
		if p.Job == livebox.JobBackup {
			active[p.Target][p.FY] = true
			l.everActive[p.Target][p.FY] = true
		}
	}
	for _, tgt := range []string{livebox.TargetCloud, livebox.TargetNAS} {
		base := e.BucketDir
		if tgt == livebox.TargetNAS {
			base = e.NASDir
		}
		var names []string
		for n := range l.everActive[tgt] {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if active[tgt][n] {
				continue
			}
			root := filepath.Join(base, n)
			if _, err := os.Stat(root); err != nil {
				continue
			}
			key := tgt + "|" + n
			fr := l.st.Frozen[key]
			if fr == nil {
				cheap, err1 := livebox.TakeTreeSnapshot(root, livebox.TreeCheap)
				fullS, err2 := livebox.TakeTreeSnapshot(root, livebox.TreeFull)
				if err1 != nil || err2 != nil {
					l.harnessFail("freeze snapshot %s: %v %v", key, err1, err2)
					continue
				}
				l.st.Frozen[key] = &lbFrozen{Cheap: cheap, Full: fullS}
				continue
			}
			snap := fr.Cheap
			if full {
				snap = fr.Full
			}
			l.add(livebox.CheckFrozen(key, snap, root))
		}
	}
	return nil
}

func (l *lbLane) versionsNow() []string {
	ents, err := os.ReadDir(filepath.Join(l.env.NASDir, "_versions"))
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range ents {
		if d.IsDir() {
			out = append(out, d.Name())
		}
	}
	return out
}

func (l *lbLane) userChecks() error {
	rows, err := l.rowsOfDay()
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Job != livebox.JobBackup {
			continue
		}
		key := r.Target + "|" + r.FY
		co := l.st.CopyOnly[key]
		switch {
		case r.Status == "COPY_ONLY" && co == nil:
			l.st.CopyOnly[key] = &lbCO{FirstDay: l.dayKey, FirstIdx: l.dayIdx, RowID: r.ID}
		case co != nil && co.Approved && !co.Done && r.DecisionID != nil:
			cap := l.env.Cfg.Guards.MaxDeleteFiles
			c := livebox.Check{ID: "GO-USR-01", Expected: fmt.Sprintf("%s after approval: decision_id set, SUCCESS, files_deleted <= %d", key, cap)}
			deleted := int64(0)
			if r.FilesDeleted != nil {
				deleted = *r.FilesDeleted
			}
			c.Observed = fmt.Sprintf("row %d status %s decision %d files_deleted %d", r.ID, r.Status, *r.DecisionID, deleted)
			if r.Status == "SUCCESS" && deleted <= cap {
				c.Verdict = livebox.Pass
			} else {
				c.Verdict = livebox.Fail
			}
			co.Done = true
			l.add(c)
		}
	}
	return nil
}

func (l *lbLane) retention() {
	entries, err := os.ReadDir(l.env.Paths.RunLogsDir())
	oldest := ""
	if err == nil {
		for _, d := range entries {
			if d.IsDir() && (oldest == "" || d.Name() < oldest) {
				oldest = d.Name()
			}
		}
	}
	var dbSize int64
	if fi, err := os.Stat(l.env.Paths.DB()); err == nil {
		dbSize = fi.Size()
	}
	c := livebox.Check{ID: "GO-RET-01", Verdict: livebox.Pass, Expected: "run_logs older than 90 days are purged (the product does not run that step)",
		Observed: map[string]any{"oldest_run_logs_day": oldest, "run_log_days": len(entries), "db_bytes": dbSize}}
	if oldest != "" {
		if t, err := time.ParseInLocation("2006-01-02", oldest, lbIST()); err == nil && l.env.Clock.Now().Sub(t) > 90*24*time.Hour {
			if l.st.RetKnown {
				c.Verdict = livebox.Known
			} else {
				c.Verdict = livebox.Finding
				c.Evidence = []string{"run_logs of " + oldest + " is older than 90 days and is still there: maint.Run does not call the purge steps"}
				l.st.RetKnown = true
			}
		}
	}
	l.add(c)
}

// ---------------------------------------------------------------- the day

func (l *lbLane) runDay() error {
	e := l.env
	day := l.day
	midnight := day.Date.Start()
	e.Clock.Set(midnight)

	if procs, count, err := lbProcesses(); err == nil {
		_ = procs
		l.selfProcs = count
	}
	if err := l.safety(midnight); err != nil {
		return err
	}
	if err := l.churn(); err != nil {
		return err
	}
	if err := l.faultStart(); err != nil {
		return fmt.Errorf("fault: %w", err)
	}
	defer l.faultRevert()

	// The instants of the day: every full hour, the calendar events, and the 10:00 user slot.
	byTime := map[time.Time][]livebox.Event{}
	for h := 1; h < 24; h++ {
		t := time.Date(day.Date.Y, day.Date.M, day.Date.D, h, 0, 0, 0, lbIST())
		byTime[t] = nil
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

	// Passes seen before the first backup of the day come from the day itself.
	for _, tgt := range []string{livebox.TargetCloud, livebox.TargetNAS} {
		if l.passCount[tgt] == 0 {
			n := 0
			for _, p := range day.Passes {
				if p.Job == livebox.JobBackup && p.Target == tgt && p.Order != fy.PassOrderPrevious {
					n++
				}
			}
			l.passCount[tgt] = n
		}
	}

	endOfDay := time.Date(day.Date.Y, day.Date.M, day.Date.D, 23, 59, 0, 0, lbIST())
	for i, t := range times {
		e.Clock.Set(t)
		limit := endOfDay
		if i+1 < len(times) {
			limit = times[i+1]
		}
		evs := byTime[t]
		if l.flt != nil && l.flt.name == "pc_off" {
			continue // the office PC is switched off: no tick, no user
		}
		if err := l.instant(evs, limit); err != nil {
			return err
		}
		for _, ev := range evs {
			if ev.Job == livebox.JobProbe0900 || ev.Job == livebox.JobProbe2330 {
				l.probe(ev)
			}
		}
		if t.Hour() == 10 && t.Minute() == 0 {
			l.userSlot()
		}
		e.Sinks.rotateIfDue()
	}
	e.Clock.Set(endOfDay)
	if err := l.faultJudge(); err != nil {
		return fmt.Errorf("fault oracle: %w", err)
	}
	l.faultRevert()
	return l.endOfDay()
}

func (l *lbLane) writeDayEvidence(realStart time.Time) error {
	fails := 0
	for _, c := range l.checks {
		if c.Verdict == livebox.Fail {
			fails++
		}
	}
	if err := l.ev.AppendChecks(l.dayKey, l.checks); err != nil {
		return err
	}
	all := l.env.Sinks.mails()
	var rows []any
	for _, m := range all[min(l.mailsWritten, len(all)):] {
		rows = append(rows, lbMailRow{Day: l.dayKey, Subject: m.Subject, To: m.To, MessageID: strings.TrimSpace(m.Headers.Get("Message-Id"))})
	}
	l.mailsWritten = len(all)
	if err := l.ev.AppendMails(rows...); err != nil {
		return err
	}
	if err := l.ev.AppendSpies(l.spyRows...); err != nil {
		return err
	}
	l.st.LastDay = l.dayKey
	l.st.DaysDone++
	l.st.LastReal = time.Now().Format(time.RFC3339)
	if err := l.ev.WriteState(l.st); err != nil {
		return err
	}
	return l.ev.AppendDay(livebox.DayRecord{
		Day: l.dayKey, RealSeconds: time.Since(realStart).Seconds(), Events: l.events, Fails: fails, Checks: len(l.checks),
	})
}

func (l *lbLane) resetDay() {
	l.checks, l.events, l.nasOccs, l.nasCalls, l.spyRows = nil, 0, nil, nil, nil
}

func TestLiveboxLane(t *testing.T) {
	if *lbLaneFlag == "" {
		t.Skip("no -lb.lane: the live-box lane runs only when asked for")
	}
	conf, err := lbParseFlags()
	if err != nil {
		t.Fatal(err)
	}
	cal, err := livebox.BuildCalendar(livebox.DefaultLaneConfig(), conf.Start, conf.Days)
	if err != nil {
		t.Fatalf("calendar: %v", err)
	}
	env, err := newLbEnv(t, conf)
	if err != nil {
		t.Fatalf("lane environment: %v", err)
	}
	ev, err := livebox.OpenEvidence(env.EvDir, conf.Resume)
	if err != nil {
		t.Fatalf("evidence: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runnerDone := make(chan struct{})
	go func() { defer close(runnerDone); _ = env.App.Runner.Run(ctx) }()
	defer func() { cancel(); <-runnerDone }()

	l := &lbLane{
		t: t, ctx: ctx, env: env, conf: conf, ev: ev, cal: cal,
		st:         lbState{CopyOnly: map[string]*lbCO{}, Frozen: map[string]*lbFrozen{}, Seeded: map[string]bool{}},
		passCount:  map[string]int{},
		everActive: map[string]map[string]bool{livebox.TargetCloud: {}, livebox.TargetNAS: {}},
	}
	for k := range conf.Inject {
		if d, err := fy.ParseDate(k); err == nil {
			l.inject = append(l.inject, d.Start())
		}
	}

	startIdx := 0
	if conf.Resume {
		if ok, err := ev.ReadState(&l.st); err != nil || !ok {
			t.Fatalf("resume: state.json: ok=%t err=%v", ok, err)
		}
		if l.st.CopyOnly == nil {
			l.st.CopyOnly = map[string]*lbCO{}
		}
		if l.st.Frozen == nil {
			l.st.Frozen = map[string]*lbFrozen{}
		}
		if l.st.Seeded == nil {
			l.st.Seeded = map[string]bool{}
		}
		last, ok, err := ev.LastCompleteDay()
		if err != nil || !ok {
			t.Fatalf("resume: no complete day (ok=%t err=%v)", ok, err)
		}
		for i, d := range cal {
			if d.Date.String() <= last {
				startIdx = i + 1
				for _, p := range d.Passes {
					if p.Job == livebox.JobBackup {
						l.everActive[p.Target][p.FY] = true
					}
				}
			}
		}
		l.st.DaysDone = 0 // the first day of this process prints the passing safety rules again
		t.Logf("resume after %s: continuing at day index %d of %d", last, startIdx, len(cal))
	} else {
		// A fresh lane: the user's first FY folder, seeded.
		first := fy.Of(conf.Start.Start().Add(12 * time.Hour)).Name()
		if _, err := livebox.SeedTree(filepath.Join(env.SrcDir, first), conf.Seed+":"+first, conf.Scale, time.Time{}); err != nil {
			t.Fatalf("seed %s: %v", first, err)
		}
	}
	l.versionsBefore = l.versionsNow()
	if l.faults, err = lbParseFaults(*lbFaultsFlag); err != nil {
		t.Fatal(err)
	}

	finish := func(reason string) {
		_ = ev.WriteSummary(map[string]any{
			"lane": conf.Lane, "stamp": conf.Stamp, "start": conf.Start.String(), "days_requested": conf.Days,
			"days_done": l.st.LastDay, "reason": reason, "dev": conf.Dev, "finished": time.Now().Format(time.RFC3339),
		})
		code, err := livebox.WriteReport(env.EvDir, "")
		if err != nil {
			t.Errorf("report: %v", err)
			return
		}
		if code != livebox.ExitPass {
			t.Errorf("lane finished with FAIL checks (report exit code %d): see %s", code, filepath.Join(env.EvDir, livebox.ReportFile))
		}
	}

	for i := startIdx; i < len(cal); i++ {
		l.day, l.dayIdx, l.dayKey = cal[i], i, cal[i].Date.String()
		l.resetDay()
		realStart := time.Now()
		runErr := l.runDay()
		if runErr != nil {
			l.harnessFail("%v", runErr)
			// Record the failing day's checks (not a day record: a resume repeats the day).
			_ = ev.AppendChecks(l.dayKey, l.checks)
			finish("aborted on " + l.dayKey)
			t.Fatalf("lane aborted on %s: %v", l.dayKey, runErr)
		}
		if err := l.writeDayEvidence(realStart); err != nil {
			finish("evidence error")
			t.Fatalf("evidence on %s: %v", l.dayKey, err)
		}
		t.Logf("day %s done: %d checks, %d events, %.1fs", l.dayKey, len(l.checks), l.events, time.Since(realStart).Seconds())
	}

	// The lane is over: checks that need the whole run.
	l.resetDay()
	l.dayKey = cal[len(cal)-1].Date.String()
	if len(l.st.CopyOnly) == 0 {
		l.add(livebox.Check{ID: "GO-USR-01", Verdict: livebox.NotRun, Observed: "no COPY_ONLY row happened in this lane"})
	}
	if err := ev.AppendChecks(l.dayKey, l.checks); err != nil {
		t.Errorf("final checks: %v", err)
	}
	finish("complete")
	if errors.Is(ctx.Err(), context.Canceled) {
		t.Log("context cancelled")
	}
}
