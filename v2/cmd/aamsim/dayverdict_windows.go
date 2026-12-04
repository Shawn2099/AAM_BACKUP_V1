//go:build sim && windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/sim/journal"
	"aam/internal/sim/labdb"
	"aam/internal/sim/oversee"
	"aam/internal/sim/scenario"
	"aam/internal/sim/timeline"
	"aam/internal/sim/trace"
)

// The per-day verdict and the overseer's day check (L20, docs/HARNESS.md sections 4a and 7a).

// faultTitles maps a fault title to its code, from the product's fault catalogue (data, no decision).
func faultTitles() map[string]string {
	out := map[string]string{}
	add := func(title, code string) {
		if _, dup := out[title]; dup {
			out[title] += "|" + code
			return
		}
		out[title] = code
	}
	for _, f := range faults.All() {
		add(f.Title, f.Code)
		if f.TitleDest {
			// The subject carries the destination (P212): " (NAS)", " (cloud)", " (NAS and cloud)".
			for _, d := range []string{" (NAS)", " (cloud)", " (NAS and cloud)", " (cloud and NAS)"} {
				add(f.Title+d, f.Code)
			}
		}
	}
	return out
}

// evidenceDir is the lane's evidence folder on the share (next to the lane folder, \\host\share\<lane>_evidence).
func (c *controller) evidenceDir() string {
	if !c.plan.NASRemote {
		return ""
	}
	return c.plan.NASDir + "_evidence"
}

// dirBytes sums the file sizes under dir (0 when it is missing).
func dirBytes(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (c *controller) isWorkday(d time.Time) bool {
	key := d.Format("2006-01-02")
	for _, h := range c.sc.Staff.Holidays {
		if h == key {
			return false
		}
	}
	wd := strings.ToLower(d.Weekday().String()[:3])
	for _, w := range c.sc.Staff.WorkDays {
		if strings.EqualFold(w, wd) {
			return true
		}
	}
	return len(c.sc.Staff.WorkDays) == 0 && d.Weekday() != time.Sunday
}

// plannedFor lists the harness events (non-office) and the office events planned on lab day n.
func (c *controller) plannedFor(n int) (planned []oversee.PlannedEvent, office []string) {
	for i, e := range c.sc.Events {
		first, last, err := c.sc.EventDays(e.Day, e.Days)
		if err != nil || n < first || n > last {
			continue
		}
		if e.Actor == "office" {
			office = append(office, e.Event)
			continue
		}
		fs, _, ok := c.sc.Window(e, n)
		if !ok {
			continue
		}
		planned = append(planned, oversee.PlannedEvent{Name: fmt.Sprintf("day %d events[%d] %s %s", n, i, e.Actor, e.Event), At: fs,
			Trig: e.ParamString("after_step", "") != ""})
	}
	for i, a := range c.sc.Operator.Actions {
		if a.Day == n {
			planned = append(planned, oversee.PlannedEvent{Name: fmt.Sprintf("day %d operator[%d] %s", n, i, a.Action)})
		}
	}
	return planned, office
}

// fillVerdict completes a day row: mails by code against the expected set, statuses against the expected
// ones, the program's step durations, the overseer's line and the real time the day took.
func (c *controller) fillVerdict(n int, row *timeline.DayRow, night []trace.Rec, jrecs []journal.Rec) {
	titles := faultTitles()
	for _, s := range row.Mails {
		row.MailLabels = append(row.MailLabels, timeline.MailLabel(s, titles))
	}
	var scMails []string
	expStatus := map[string]string{}
	expYears := map[string]string{}
	for _, x := range c.sc.Expectations {
		if f, l, err := c.sc.EventDays(x.Day, x.Days); err == nil && n+1 >= f && n+1 <= l {
			scMails = append(scMails, x.Mails...)
			for k, v := range x.Statuses {
				expStatus[k] = v
			}
			for k, v := range x.Years {
				expYears[k] = v
			}
		}
	}
	plain, late := timeline.SplitLate(scMails)
	exp, judged := timeline.ExpectedMails(timeline.ReportsDue(c.sc.DayDate(n)), plain)
	row.MailsExpected = exp
	for _, l := range late {
		row.MailsExpected = append(row.MailsExpected, "~"+l)
	}
	for _, l := range c.state.MailCarry {
		row.MailsExpected = append(row.MailsExpected, "~"+l+" (from the row before)")
	}
	if judged {
		// Owner, 2026-12-04: only a missing alert mail is a difference; extra, duplicate or late mails are notes.
		row.MailVerdict, c.state.MailCarry = timeline.JudgeMails(exp, late, c.state.MailCarry, row.MailLabels)
	} else {
		// A "?" row still owes the alerts carried from the row before (P8).
		row.MailVerdict = timeline.UnjudgedRow(c.state.MailCarry, row.MailLabels)
		c.state.MailCarry = nil
	}
	if n == c.sc.Lane.Days {
		row.MailVerdict = timeline.LaneEnd(row.MailVerdict, c.state.MailCarry)
	}
	row.StatusVerdict = map[string]string{}
	dayOK := !strings.HasPrefix(row.MailVerdict, "diff")
	for _, t := range row.Targets {
		v := timeline.CompareStatus(expStatus[t.Name], t.Statuses)
		row.StatusVerdict[t.Name] = v
		if strings.HasPrefix(v, "diff") || strings.HasPrefix(t.Judge, "fail") || strings.HasPrefix(t.Judge, "error") ||
			strings.HasPrefix(t.Skipped, "diff") {
			dayOK = false
		}
	}
	// The year-state oracle (F9): a failed expectation is DAY DIFF; facts that could not be read, DAY INVALID.
	if len(expYears) > 0 {
		v, inv := c.yearOracle(expYears)
		row.Years = v
		if inv != "" {
			row.Invalid = append(row.Invalid, inv)
		}
		if strings.HasPrefix(v, "diff") {
			dayOK = false
		}
	}
	// What makes the day invalid evidence whatever the product did (one list, DayRow.Invalid; F1, F2, F3, F7).
	// The overseer's day check first: events that failed or did not fire (F1).
	planned, office := c.plannedFor(n)
	c.mu.Lock()
	fired := append([]string(nil), c.fired[n]...)
	failedEv := append([]string(nil), c.notes[n]...)
	c.mu.Unlock()
	h := oversee.CheckDay(oversee.DayInput{Day: n, Date: c.sc.DayDate(n), Workday: c.isWorkday(c.sc.DayDate(n)), Recs: jrecs,
		Planned: planned, Fired: fired, Failed: failedEv, OfficeEv: office,
		MorningAt: c.sc.DayDate(n + 1).Add(c.sc.JudgeAtDuration()), JudgedAt: c.tl.Now()})
	row.Invalid = append(row.Invalid, h.Invalid...)
	// The harness-timing check (audit F2): a late row is the harness's fault.
	for _, l := range c.timingCheck() {
		row.Invalid = append(row.Invalid, "harness timing: "+l)
	}
	// The clock-seam check (F3).
	row.Invalid = append(row.Invalid, c.clockSeamCheck(n)...)
	// The judge floor (F7).
	for _, t := range row.Targets {
		if strings.HasPrefix(t.Judge, "invalid: ") {
			row.Invalid = append(row.Invalid, strings.TrimPrefix(t.Judge, "invalid: "))
		}
	}
	row.Verdict = timeline.DayVerdict(dayOK, row.Invalid)
	for _, l := range row.Invalid {
		c.report.Differences = append(c.report.Differences, timeline.Difference{Day: n, T: c.tl.Now(), What: "day invalid: " + l})
	}
	row.Steps = timeline.StepDurations(night)

	// Real time of the day: from the previous morning judgment (or the chunk start) to this one.
	if c.dayRealStart.IsZero() {
		c.dayRealStart = c.chunkStart
	}
	row.RealMin = time.Since(c.dayRealStart).Minutes()
	c.dayRealStart = time.Now()
	if c.tl != nil {
		row.Boundary = fmt.Sprintf("chunk %d; holds so far in this chunk %d (%v real)", c.state.Chunks, c.tl.Holds, c.tl.Held.Round(time.Second))
	}

	// The rest of the overseer's day check.
	long := c.longStates()
	h = oversee.Merge(h, oversee.OpenHandles(jrecs, c.tl.Now(), 40*time.Hour, func(r journal.Rec) bool {
		// Denies and the locks of dated office events (lock_file, F6) may last days by design.
		return long[r.Path] || r.Op == journal.OpDeny || r.Actor == "event"
	}))
	sz := oversee.Sizes{Source: dirBytes(c.plan.Source), NAS: dirBytes(c.plan.NASDir), Cloud: dirBytes(c.plan.CloudRoot), NASFree: -1, BoxFree: -1}
	if ev := c.evidenceDir(); ev != "" {
		sz.Evidence = dirBytes(ev)
	}
	if c.plan.NASRemote {
		if free, _, err := win.FreeBytes(c.plan.NASShareRoot + `\`); err == nil {
			sz.NASFree = int64(free)
		}
	}
	if free, _, err := win.FreeBytes(filepath.VolumeName(c.plan.Base) + `\`); err == nil {
		sz.BoxFree = int64(free)
	}
	h = oversee.Merge(h, oversee.CheckSizes(sz, oversee.BudgetFor(c.plan.NASRemote)))
	row.Health = h.Line()
	line := fmt.Sprintf("%s day %d (%s) %s | %s | sizes MB: source %d, NAS %d, cloud %d, evidence %d, NAS free %d, box free %d | real %.1f min",
		time.Now().Format("2006-01-02 15:04:05"), n, row.Date, row.Verdict, row.Health,
		sz.Source>>20, sz.NAS>>20, sz.Cloud>>20, sz.Evidence>>20, sz.NASFree>>20, sz.BoxFree>>20, row.RealMin)
	appendLine(filepath.Join(c.plan.Results, "overseer.log"), line)
	b, _ := json.Marshal(map[string]any{"day": n, "date": row.Date, "verdict": row.Verdict, "health": h, "sizes": sz, "real_min": row.RealMin})
	appendLine(filepath.Join(c.plan.Results, "health.jsonl"), string(b))
	switch {
	case len(h.Hard) > 0:
		// Stop cleanly: the play loop ends after this morning; the launcher sees stop.request and stops.
		_ = os.WriteFile(filepath.Join(c.plan.Base, "stop.request"), []byte(line+"\n"), 0o644)
		c.logf("OVERSEER: hard problem, the lane stops cleanly: %s", row.Health)
		c.stop.Store(true)
	case len(h.Pause) > 0:
		_ = os.WriteFile(filepath.Join(c.plan.Base, "hold.oversee"), []byte(line+"\n"), 0o644)
		c.logf("OVERSEER: pause asked: %s", row.Health)
	default:
		if oversee.PauseOver(sz, oversee.BudgetFor(c.plan.NASRemote)) {
			_ = os.Remove(filepath.Join(c.plan.Base, "hold.oversee"))
		}
	}
}

// yearOracle is the year-state oracle of the morning (audit F9): it lists the top-level folders of the places
// the expectation names (source, NAS main, cloud root) itself and reads the product's year states read-only
// through the store. It returns the verdict (timeline.CompareYears), or invalid when a place could not be
// listed or the database could not be read: then the day is DAY INVALID, never judged without the facts.
func (c *controller) yearOracle(exp map[string]string) (verdict, invalid string) {
	if c.dry {
		return "not judged (dry run: no product)", ""
	}
	places, keys := timeline.YearReads(exp)
	obs := timeline.YearObs{Folders: map[string][]string{}}
	for _, pl := range places {
		dir := map[string]string{"source": c.plan.Source, "nas": c.plan.NASMain, "cloud": c.plan.CloudRoot}[pl]
		ents, err := os.ReadDir(dir)
		if err != nil {
			return "", fmt.Sprintf("year states: the %s folders could not be listed: %v", pl, err)
		}
		for _, e := range ents {
			if e.IsDir() {
				obs.Folders[pl] = append(obs.Folders[pl], e.Name())
			}
		}
	}
	if len(keys) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := labdb.ReadYearStates(ctx, c.plan.Home, c.tl.ProgramNow(), keys)
		if err != nil {
			return "", "year states: the lab database could not be read: " + err.Error()
		}
		obs.States = st
	}
	return timeline.CompareYears(exp, obs), ""
}

// checkSkippedNamed fills t.Skipped on a night expected SKIPPED_FILES (P70, F6): every file the journal shows
// held under an exclusive or byte-range lock from before the run start (start) to after its end must be named
// by the product as skipped for this target on this night (night, the lab date). It returns a DAY INVALID line
// when the product's skipped list could not be read.
func (c *controller) checkSkippedNamed(t *timeline.Target, j *journal.Journal, night string, start, end time.Time) string {
	var held []string
	fys := map[string]bool{}
	for _, h := range j.Locks() {
		if (h.Kind == journal.LockExclusive || h.Kind == journal.LockRange) && !start.IsZero() && h.From.Before(start) && (h.To.IsZero() || h.To.After(end)) {
			held = append(held, h.Path)
			top, _, _ := strings.Cut(h.Path, "/")
			if y := scenario.YearStartOf(top); y != 0 {
				fys[scenario.FYName(y)] = true
			}
		}
	}
	var named []timeline.Named
	if len(fys) > 0 {
		var list []string
		for fy := range fys {
			list = append(list, fy)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sk, err := labdb.ReadSkipped(ctx, c.plan.Home, c.tl.ProgramNow(), list)
		if err != nil {
			return "skipped names: the lab database could not be read: " + err.Error()
		}
		for _, s := range sk {
			named = append(named, timeline.Named{Target: s.Target, FY: s.FY, Path: s.Path, LastNight: s.LastNight})
		}
	}
	t.Skipped = timeline.CompareSkipped(t.Name, night, held, named)
	return ""
}

// longStates are the paths of the scenario's long office holds (deny or lock events of more than a day),
// which may stay open past the overseer's handle age.
func (c *controller) longStates() map[string]bool {
	out := map[string]bool{}
	for _, e := range c.sc.Events {
		if e.Actor == "office" && e.ParamFloat("hours", 0) > 30 {
			if p := e.ParamString("path", ""); p != "" {
				out[p] = true
			}
		}
	}
	return out
}

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

// writeDayTable writes the compact day table next to the report.
func (c *controller) writeDayTable() {
	_ = os.WriteFile(filepath.Join(c.plan.Results, "daytable.md"), []byte(timeline.DayTable(c.report)), 0o644)
}

var _ = buildinfo.TS
var _ = scenario.KindState
