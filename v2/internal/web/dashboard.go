package web

// View model of the 2.1.1 dashboard (GET /status): headline, problem cards, the map (source card, wires,
// destination cards), This week and the last backups. Every function here is pure. It decides no new status:
// it reads the hero of view.go, the open incidents, the prompts and the run rows of the same snapshot.

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/store"
)

// dashTargets orders the destinations for the page: the NAS first (P253). targetNames stays as it is.
func dashTargets(targets []string) []string {
	out := slices.Clone(targets)
	sort.SliceStable(out, func(i, j int) bool { return out[i] == "nas" && out[j] != "nas" })
	return out
}

// chip is a status word with its colour class and icon.
type chip struct {
	Tone string // "ok", "warn", "bad", "run" or "" (grey)
	Icon string // "ok", "warn", "bad", "run", "off" or "" (no icon)
	Word string
}

func colourChip(c Colour) chip {
	switch c {
	case ColourGreen:
		return chip{"ok", "ok", "Safe"}
	case ColourAmber:
		return chip{"warn", "warn", "Needs Attention"}
	case ColourRed:
		return chip{"bad", "bad", "Failed"}
	}
	return chip{"", "off", "Off"}
}

// needsActionChip is the red chip of a row or card that is red only because of an open ACTION incident.
var needsActionChip = chip{"bad", "warn", "Needs Action"}

var notYetChip = chip{"", "off", "Not Backed Up Yet"}

// destFacts is what the headline, the cards and the wires read about one destination.
type destFacts struct {
	Target      string
	Off         bool
	Manual      bool
	Worst       Colour
	IncidentRed bool   // Worst is red and every red row is red only because of an open incident
	CurrentRed  bool   // the row that receives new files (this year, or the whole folder) was tried and is red
	GetsNew     bool   // the row that receives new files is not red and has a good backup
	HasGood     bool   // at least one good backup
	Tried       bool   // at least one finished backup row
	Untried     bool   // a folder that no backup has tried yet; its row does not make the destination "Failed"
	Backup      string // "RUNNING", "QUEUED" or ""
	Audit       string
}

// notYet is a destination with no good backup and no failed try either.
func (f destFacts) notYet() bool { return !f.HasGood && !f.Tried }

func destFactsOf(t string, cfg *config.Config, now time.Time, hero Hero, runs []store.Run) destFacts {
	f := destFacts{Target: t, Worst: ColourGreen}
	if mode, ok := cfg.DestMode(t); ok {
		f.Manual = mode == schedule.ModeManual
	}
	cur := fy.Of(now).Name()
	sawRunRed, sawIncRed := false, false
	for _, r := range hero.Rows {
		if r.Target != t {
			continue
		}
		if r.Kind == "off" {
			f.Off, f.Worst = true, ColourOff
			continue
		}
		if untried(r, runs) {
			f.Untried = true
			continue
		}
		f.Worst = worseColour(f.Worst, r.Colour)
		if r.Colour == ColourRed {
			if r.ByIncident {
				sawIncRed = true
			} else {
				sawRunRed = true
			}
		}
		current := r.Kind == "whole_drive" || r.FY == cur
		if current && r.Colour != ColourRed &&
			latestGood(scope{target: t, fy: r.FY, anyFY: r.Kind != "fy"}, runs) != nil {
			f.GetsNew = true
		}
		// A year that no backup has tried yet (1 April) is not a failure to copy.
		if r.Colour == ColourRed && current &&
			newestTerminal(scope{target: t, fy: r.FY, anyFY: r.Kind != "fy"}, runs) != nil {
			f.CurrentRed = true
		}
	}
	sc := scope{target: t, anyFY: true}
	f.HasGood = latestGood(sc, runs) != nil
	f.Tried = newestTerminal(sc, runs) != nil
	for _, r := range runs {
		s := status.Status(r.Status)
		if r.Target != t || (s != status.Running && s != status.Queued) {
			continue
		}
		switch r.Job {
		case "backup":
			if f.Backup != string(status.Running) {
				f.Backup = r.Status
			}
		case "weekly_audit":
			if f.Audit != string(status.Running) {
				f.Audit = r.Status
			}
		}
	}
	f.IncidentRed = f.Worst == ColourRed && sawIncRed && !sawRunRed
	return f
}

// untried reports a "Not Backed Up Yet" row with no finished backup in its scope (a new year on 1 April).
func untried(r HeroRow, runs []store.Run) bool {
	sc := scope{target: r.Target, fy: r.FY, anyFY: r.Kind != "fy"}
	return r.Text == "Not Backed Up Yet" && latestGood(sc, runs) == nil && newestTerminal(sc, runs) == nil
}

// headline is the answer at the top of the page.
type headline struct {
	Title string
	Sub   string
	Tone  string // "ok", "warn", "bad", "run"
}

// Headlines of the dashboard.
const (
	headAllOff     = "All destinations (NAS and cloud) are turned off"
	headPaused     = "Backups are paused"
	headNothing    = "Nothing is backed up yet"
	headFirstRuns  = "The first backup runs now"
	headFirstOpen  = "The first backup is not complete yet"
	headNoCopy     = "AAM Backup does not copy your new files"
	headAttention  = "Your backups work, but something needs your attention"
	headSomeNot    = "A backup has a problem"
	headNotSafe    = "Your files are not safe"
	headRuns       = "Backup is running now"
	headCheckRuns  = "Weekly check is running now"
	headSafeTwo    = "Your files are safe in 2 places"
	headSafeOne    = "Your files are safe in 1 place"
	subNothingDo   = "You do not need to do anything."
	subReadAbove   = "Your backups work. Read the message above."
	subDoSteps     = "Do the steps below."
	subStepsClosed = "The steps come back after the next backup or after 24 hours if the problem is still there."
	subLook        = "Look at the destinations below."
	subKeepOn      = "Do not turn off the main server during the backup."
)

// headlineFor maps the status result (hero answer and row colours) to the headline. paused is the stored
// clock pause; steps says that the page shows at least one card with something to do.
func headlineFor(overall string, dests []destFacts, paused, steps bool) headline {
	do := subLook
	if steps {
		do = subDoSteps
	}
	on, withGood := 0, 0
	anyCurrentRed, getsNew, backupRuns, checkRuns := false, false, false, false
	for _, d := range dests {
		backupRuns = backupRuns || d.Backup == string(status.Running)
		checkRuns = checkRuns || d.Audit == string(status.Running)
		if d.HasGood {
			withGood++
		}
		if !d.Off {
			on++
			anyCurrentRed = anyCurrentRed || d.CurrentRed
			getsNew = getsNew || d.GetsNew
		}
	}

	switch {
	case overall == overallAllOff || on == 0:
		return headline{headAllOff, do, "bad"}
	case paused:
		return headline{headPaused, "AAM Backup runs no backups until it confirms the clock of the main server.", "bad"}
	case withGood == 0:
		switch {
		case backupRuns:
			return headline{headFirstRuns, subKeepOn, "run"}
		case overall == overallRed:
			return headline{headNothing, do, "bad"}
		}
		return headline{headNothing, subLook, "warn"}
	case overall == overallRed && anyCurrentRed && !getsNew:
		return headline{headNoCopy, "The backup that you have stays safe. " + do, "bad"}
	case overall == overallRed || overall == overallAmber:
		// Red with a destination that still gets new files is "needs attention" (SCENARIOS.md section 3).
		if overall == overallRed {
			return headline{headSomeNot, do, "warn"}
		}
		return headline{headAttention, do, "warn"}
	case overall == overallFirstUpload:
		if backupRuns {
			return headline{headFirstRuns, subKeepOn, "run"}
		}
		return headline{headFirstOpen, "AAM Backup continues the first backup in the next backup.", "warn"}
	case overall != overallAllGreen:
		return headline{headNotSafe, do, "bad"}
	case backupRuns:
		return headline{headRuns, subKeepOn, "run"}
	case checkRuns:
		return headline{headCheckRuns, "AAM Backup compares the backup with your files.", "run"}
	case on > 1:
		return headline{headSafeTwo, subNothingDo, "ok"}
	}
	return headline{headSafeOne, subNothingDo, "ok"}
}

// clockPaused reads the stored clock pause. An unreadable value is not a pause (the clock banner still shows).
func clockPaused(raw string) bool {
	var p guard.ClockPause
	return raw != "" && json.Unmarshal([]byte(raw), &p) == nil && p.Paused
}

// ---- problem cards ----------------------------------------------------------

// problemView is one open problem that has no decision prompt.
type problemView struct {
	Key    string // names the item in /status?open=
	Target string
	Title  string
	Scope  string // "The NAS · FY26-27 · Since 1 Dec"
	Tone   string // "bad" or "warn"
	What   string
	Risk   string
	Steps  []string
	Code   string
	Run    string // link to the backup that raised it, or ""
}

// promptCovers reports whether a decision prompt already stands for the incident.
func promptCovers(prompts []Prompt, inc store.Incident) bool {
	for _, p := range prompts {
		if p.Target != inc.Target {
			continue
		}
		if p.Code == "P8" {
			return true
		}
		if p.FY == inc.FY && (p.Fault == inc.FaultCode ||
			(p.Code == "P5" && (inc.FaultCode == faults.CodeFY01 || inc.FaultCode == faults.CodeFY04))) {
			return true
		}
	}
	return false
}

// buildProblems lists the open ACTION, WARNING and mail incidents that no prompt covers, worst first.
func buildProblems(in PromptInput, prompts []Prompt) (out []problemView) {
	var open []store.Incident
	for _, inc := range in.Incidents {
		if _, off := in.OffTargets[inc.Target]; off {
			continue
		}
		if inc.Kind != "ACTION" && inc.Kind != "WARNING" && inc.Class != "mail" {
			continue
		}
		if !promptCovers(prompts, inc) {
			open = append(open, inc)
		}
	}
	rank := func(i store.Incident) int {
		switch {
		case i.Kind == "ACTION" && i.Critical:
			return 2
		case i.Kind == "ACTION":
			return 1
		}
		return 0
	}
	sort.SliceStable(open, func(i, j int) bool {
		if rank(open[i]) != rank(open[j]) {
			return rank(open[i]) > rank(open[j])
		}
		return open[i].OpenedAt.Before(open[j].OpenedAt)
	})
	for _, inc := range open {
		out = append(out, problemOf(in, inc))
	}
	return out
}

func problemOf(in PromptInput, inc store.Incident) problemView {
	p := problemView{Key: inc.Key, Target: inc.Target, Title: incidentTitle(inc), Tone: "warn"}
	if inc.Kind == "ACTION" {
		p.Tone = "bad"
	}
	var who, since string
	if inc.Target != "" {
		who = destHeading(inc.Target)
	}
	if !inc.OpenedAt.IsZero() {
		since = "Since " + inc.OpenedAt.In(buildinfo.IST()).Format("2 Jan")
	}
	p.Scope = dotted(who, inc.FY, since)
	if f, ok := faults.Lookup(inc.FaultCode); ok {
		// The same variables and texts as the email of the incident.
		r := faults.RenderFor(inc.FaultCode, incidentVars(in, inc), faults.SurfaceWeb)
		p.Title, p.Code, p.Steps = r.Title, f.Code, r.Steps
		p.What, p.Risk = capFirst(r.What), capFirst(r.Risk)
	}
	if inc.LastRunID != nil {
		p.Run = "/runs/" + strconv.FormatInt(*inc.LastRunID, 10)
	}
	return p
}

func dotted(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

// ---- the map ----------------------------------------------------------------

// sourceRow is one folder line of the navy source card.
type sourceRow struct {
	Name  string
	Note  string
	Count string // "14,820 files · 182 GB" of the newest good backup of the folder, or ""
	Wire  string // class of the line that leaves the folder
}

// destRow is one hero row on a destination card.
type destRow struct {
	HeroRow
	Chip chip
}

// destCard is one destination card.
type destCard struct {
	Target   string
	Name     string // "The NAS"
	Missing  bool   // not set up in the settings
	Off      bool
	Chip     chip
	Rows     []destRow
	LastGood string
	Next     string
	Check    string
	Backup   bool   // show "Run Backup Now"
	Verify   bool   // show "Verify Now"
	Wire     string // state of the line into the card
	Pill     string // word on a line that is not plainly good, or ""
	Place    string // "In the office" or "Away from the office"
	OffText  string // "The NAS backup is turned off in Settings." (and "Off since ...") of a destination that is turned off
	ShowRows bool   // a folder row needs attention: the rows show on the card, else under "More details"
	Progress []progressView
}

// progressView is a running or waiting job. Max is 0 when no size is known.
type progressView struct {
	ProgressRow
	Value, Max int64
}

// wire is one SVG path; Class is its state ("ok", "warn", "bad", "run", "none", "manual").
type wire struct {
	D     string
	Class string
}

type mapView struct {
	PathParts []string // the source path, cut after each backslash so that it wraps there
	ModeNote  string
	Sources   []sourceRow
	FanClass  string
	Fan       []wire // one line from each folder to the junction
	Split     []wire // one line from the junction to each destination
	Dests     []destCard
}

// trunkRank orders the line classes for the line that a folder shares between the destinations.
var trunkRank = map[string]int{"run": 5, "ok": 4, "manual": 3, "warn": 2, "bad": 1}

func wireClass(f destFacts, c Colour) string {
	switch {
	case f.Off || f.notYet() || (f.Untried && c == ColourGreen):
		return "none"
	case f.Backup == string(status.Running):
		return "run"
	case c == ColourRed:
		return "bad"
	case c == ColourAmber:
		return "warn"
	case f.Manual:
		return "manual"
	}
	return "ok"
}

func shortTime(t time.Time) string { return t.In(buildinfo.IST()).Format("2 Jan, 15:04") }

func scheduleOf(cfg *config.Config, target string) string {
	if target == "nas" {
		if cfg.NAS == nil {
			return ""
		}
		return cfg.NAS.Schedule
	}
	return cfg.Cloud.Schedule
}

// nextBackup is the next scheduled backup of a destination; zero when it has no schedule (off or manual).
func nextBackup(cfg *config.Config, target string, now time.Time) time.Time {
	s, err := schedule.Parse(scheduleOf(cfg, target))
	if err != nil {
		return time.Time{}
	}
	return schedule.Next(s, now)
}

func destCardOf(cfg *config.Config, now time.Time, f destFacts, hero Hero, runs []store.Run) destCard {
	c := destCard{Target: f.Target, Name: destHeading(f.Target), Off: f.Off, Chip: colourChip(f.Worst)}
	if f.IncidentRed {
		c.Chip = needsActionChip
	}
	switch {
	case f.Off:
	case f.Backup == string(status.Running):
		c.Chip = chip{"run", "run", "Running Now"}
	case f.Backup == string(status.Queued):
		c.Chip = chip{"run", "run", "Waiting"}
	case f.Audit == string(status.Running):
		c.Chip = chip{"run", "run", "Check Running Now"}
	case f.notYet() || (f.Untried && f.Worst == ColourGreen):
		c.Chip = notYetChip
	}
	for _, r := range hero.Rows {
		if r.Target != f.Target {
			continue
		}
		row := destRow{HeroRow: r, Chip: colourChip(r.Colour)}
		if r.ByIncident {
			row.Chip = needsActionChip
		}
		sc := scope{target: r.Target, fy: r.FY, anyFY: r.Kind != "fy"}
		if r.Colour != ColourOff && r.Colour != ColourGreen && latestGood(sc, runs) == nil && newestTerminal(sc, runs) == nil {
			row.Chip = notYetChip
		}
		c.Rows = append(c.Rows, row)
		switch r.Colour {
		case ColourOff:
			since, _, _ := strings.Cut(r.Text, ":")
			c.OffText = capFirst(destName(f.Target)) + " backup is turned off in Settings."
			if strings.HasPrefix(since, "Off since ") {
				c.OffText += " " + since + "."
			}
		case ColourAmber, ColourRed:
			c.ShowRows = true
		}
	}
	if len(c.Rows) > 1 {
		// The rows show a chip: the chip says "Failed", so the text does not start with it again (W-12).
		for i := range c.Rows {
			if rest, ok := strings.CutPrefix(c.Rows[i].Text, "Failed: "); ok && c.Rows[i].Chip.Word == "Failed" {
				c.Rows[i].Text = capFirst(rest)
			}
		}
	}
	c.Place = "Away from the office"
	if f.Target == "nas" {
		c.Place = "In the office"
	}
	c.Progress = progressOf(now, runs, func(r store.Run) bool { return r.Target == f.Target })
	if g := latestGood(scope{target: f.Target, anyFY: true}, runs); g != nil && g.StartedAt != nil {
		c.LastGood = shortTime(*g.StartedAt)
	}
	switch {
	case f.Off:
	case f.Manual:
		c.Next = "Manual Only"
	default:
		if n := nextBackup(cfg, f.Target, now); !n.IsZero() {
			c.Next = shortTime(n)
		}
	}
	var check *store.Run
	for i := range runs {
		r := &runs[i]
		if r.Job == "weekly_audit" && r.Target == f.Target && status.IsTerminal(status.Status(r.Status)) &&
			!endedDestOff(*r) && (check == nil || r.ID > check.ID) {
			check = r
		}
	}
	if check != nil {
		when := check.ScheduledFor
		if check.StartedAt != nil {
			when = *check.StartedAt
		}
		c.Check = when.In(buildinfo.IST()).Format("2 Jan") + ". " + runLabel(*check, parseDetail(check.DetailJSON))
	}
	return c
}

// progressOf is BuildProgress over the runs that keep selects, one row at a time, with the sizes for the bar.
func progressOf(now time.Time, runs []store.Run, keep func(store.Run) bool) []progressView {
	list := slices.Clone(runs)
	sort.SliceStable(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	var out []progressView
	for _, r := range list {
		if !keep(r) {
			continue
		}
		for _, row := range BuildProgress([]store.Run{r}, now) {
			v := progressView{ProgressRow: row}
			d := parseDetail(r.DetailJSON)
			switch {
			case !row.Running:
			case d.FirstUpload != nil && d.FirstUpload.BytesTotal > 0:
				v.Value, v.Max = d.FirstUpload.BytesDone, d.FirstUpload.BytesTotal
			case d.Progress != nil && d.Progress.TotalBytes > 0:
				v.Value, v.Max = d.Progress.Bytes, d.Progress.TotalBytes
			}
			out = append(out, v)
		}
	}
	return out
}

// folderCount is the size of a folder in its newest good backup, with the file rule of the reports (16 s6.3).
// A value that no run stored is left out.
func folderCount(sc scope, targets []destFacts, runs []store.Run) string {
	var best *store.Run
	for _, f := range targets {
		sc.target = f.Target
		g := latestGood(sc, runs)
		if g != nil && g.StartedAt != nil && (best == nil || g.StartedAt.After(*best.StartedAt)) {
			best = g
		}
	}
	if best == nil || best.DestFiles == nil {
		return ""
	}
	n := *best.DestFiles
	if best.FilesTransferred != nil {
		n += *best.FilesTransferred
	}
	if best.FilesDeleted != nil {
		n -= *best.FilesDeleted
	}
	if n <= 0 {
		return ""
	}
	text := faults.FormatCount(n) + " files"
	if n == 1 {
		text = "1 file"
	}
	var d struct {
		DestSize *struct {
			Bytes *int64 `json:"bytes"`
		} `json:"dest_size"`
	}
	if json.Unmarshal([]byte(best.DetailJSON), &d) == nil && d.DestSize != nil && d.DestSize.Bytes != nil {
		text += " · " + faults.FormatBytes(*d.DestSize.Bytes)
	}
	return text
}

func buildMap(cfg *config.Config, now time.Time, facts []destFacts, hero Hero, runs []store.Run,
	backup, audit []runNowView) mapView {
	m := mapView{PathParts: strings.SplitAfter(cfg.Source.Path, `\`)}
	switch cfg.Source.Mode {
	case fy.ModeWholeDrive:
		m.ModeNote = "AAM Backup copies the whole folder."
	case fy.ModeFY:
		m.ModeNote = "AAM Backup copies only FY folders."
	}

	// Source rows: the folders that have a hero row, the older year first.
	type key struct{ kind, fy string }
	var keys []key
	notes := map[key]string{}
	for _, r := range hero.Rows {
		if r.Kind != "fy" && r.Kind != "whole_drive" {
			continue
		}
		k := key{r.Kind, r.FY}
		if _, ok := notes[k]; ok {
			continue
		}
		note := ""
		if i := strings.Index(r.Label, " ("); r.Kind == "fy" && i >= 0 {
			note = capFirst(strings.Trim(r.Label[i+1:], "()"))
		}
		notes[k] = note
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool { return keys[i].fy < keys[j].fy })
	if len(keys) == 0 {
		keys = []key{{"whole_drive", ""}}
	}
	for _, k := range keys {
		row := sourceRow{Name: k.fy, Note: notes[k]}
		if k.kind != "fy" {
			row = sourceRow{Name: "Whole Folder"}
		}
		row.Count = folderCount(scope{fy: k.fy, anyFY: k.kind != "fy"}, facts, runs)
		m.Sources = append(m.Sources, row)
	}

	n := len(keys)
	m.FanClass = "dash-n" + strconv.Itoa(min(n, 3))
	for i, k := range keys {
		class := "none"
		for _, r := range hero.Rows {
			if r.Kind != k.kind || r.FY != k.fy {
				continue
			}
			for _, f := range facts {
				if f.Target != r.Target || untried(r, runs) {
					continue
				}
				// The shared line stays good when one destination gets the folder: a problem colours its own branch.
				if c := wireClass(f, r.Colour); trunkRank[c] > trunkRank[class] {
					class = c
				}
			}
		}
		y := strconv.Itoa((2*i + 1) * 50 / n) // the middle of the folder's row
		m.Sources[i].Wire = class
		m.Fan = append(m.Fan, wire{D: "M0 " + y + " C60 " + y + " 55 50 100 50", Class: class})
	}

	has := func(list []runNowView, t string) bool {
		return slices.ContainsFunc(list, func(v runNowView) bool { return v.Target == t })
	}
	byTarget := map[string]destFacts{}
	for _, f := range facts {
		byTarget[f.Target] = f
		c := destCardOf(cfg, now, f, hero, runs)
		c.Backup, c.Verify = has(backup, f.Target), has(audit, f.Target)
		m.Dests = append(m.Dests, c)
	}
	if _, ok := byTarget["nas"]; !ok {
		m.Dests = append([]destCard{{Target: "nas", Name: destHeading("nas"), Missing: true,
			Chip: chip{"", "off", "Not Set Up"}}}, m.Dests...)
	}

	// One line per destination card, to the middle of its row.
	for i := range m.Dests {
		c := &m.Dests[i]
		y := strconv.Itoa((2*i + 1) * 50 / len(m.Dests))
		if c.Missing {
			c.Wire = "none"
		} else {
			f := byTarget[c.Target]
			c.Wire = wireClass(f, f.Worst)
		}
		switch c.Wire {
		case "ok":
		case "manual":
			c.Pill = "Manual Only"
		default:
			c.Pill = c.Chip.Word
		}
		m.Split = append(m.Split, wire{D: "M0 50 C35 50 38 " + y + " 100 " + y, Class: c.Wire})
	}
	return m
}

// ---- This week --------------------------------------------------------------

type weekDay struct {
	Short  string // "Mon"
	Date   string // "11 Jan"
	Num    int    // day of the month
	Today  bool
	Future bool
}

type weekCell struct {
	Day  weekDay
	Chip chip
}

type weekRow struct {
	Label string
	Href  string
	Cells []weekCell
}

type weekView struct {
	Range string
	Days  []weekDay
	Rows  []weekRow
}

// weekResult is the cell of one finished backup (SCENARIOS.md section 2) and its rank for "worst of the day".
// A RETIRED row is no result.
func weekResult(s status.Status) (chip, int) {
	switch s {
	case status.Success, status.Verified:
		return chip{"ok", "ok", "Safe"}, 1
	case status.SkippedFiles, status.Partial, status.AuditIncomplete, status.CheckFailed, status.AuditFailed:
		return chip{"warn", "warn", "Needs Attention"}, 2
	case status.Retired:
		return chip{}, 0
	case status.PendingBackup:
		return chip{"run", "", "Next"}, 0
	}
	return chip{"bad", "bad", "Failed"}, 3
}

// buildWeek is Monday to Sunday of the IST week of now. A day shows the worst backup row of all folders of the
// destination, with the same day rule as BuildStrip (started_at, else scheduled_for).
func buildWeek(cfg *config.Config, now time.Time, facts []destFacts, runs []store.Run) weekView {
	ist := buildinfo.IST()
	local := now.In(ist)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, ist)
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	var w weekView
	var days []time.Time
	for i := range 7 {
		d := monday.AddDate(0, 0, i)
		days = append(days, d)
		w.Days = append(w.Days, weekDay{Short: d.Format("Mon"), Date: d.Format("2 Jan"), Num: d.Day(),
			Today: d.Equal(today), Future: d.After(today)})
	}
	w.Range = monday.Format("2 Jan") + " to " + days[6].Format("2 Jan 2006")
	day := func(t time.Time) string { return t.In(ist).Format("2006-01-02") }

	for _, f := range facts {
		row := weekRow{Label: destHeading(f.Target), Href: targetFilterHref(f.Target)}
		spec, specErr := schedule.Parse(scheduleOf(cfg, f.Target))
		var next time.Time
		if !f.Off && !f.Manual {
			next = nextBackup(cfg, f.Target, now)
		}
		for i, d := range days {
			var worst chip
			rank, active := -1, ""
			for _, r := range runs {
				if r.Job != "backup" || r.Target != f.Target {
					continue
				}
				s := status.Status(r.Status)
				if !status.IsTerminal(s) {
					if d.Equal(today) && active != string(status.Running) {
						active = r.Status
					}
					continue
				}
				when := r.ScheduledFor
				if r.StartedAt != nil {
					when = *r.StartedAt
				}
				if endedDestOff(r) || day(when) != day(d) {
					continue
				}
				if c, n := weekResult(s); c.Word != "" && n > rank {
					worst, rank = c, n
				}
			}
			cell := weekCell{Day: w.Days[i]}
			switch {
			case active == string(status.Running):
				cell.Chip = chip{"run", "run", "Running Now"}
			case active == string(status.Queued):
				cell.Chip = chip{"run", "run", "Waiting"}
			case rank >= 0:
				cell.Chip = worst
			case d.Before(today):
			case f.Off:
				cell.Chip = chip{"", "off", "Off"}
			case !next.IsZero() && day(next) == day(d):
				cell.Chip = chip{"run", "", "Next"}
			case f.Manual || (specErr == nil && !planned(spec, d)):
				cell.Chip = chip{Word: "Not Planned"}
			}
			row.Cells = append(row.Cells, cell)
		}
		w.Rows = append(w.Rows, row)
	}
	return w
}

// planned reports whether the schedule has an occurrence on the IST day that starts at d.
func planned(s schedule.Spec, d time.Time) bool {
	last := schedule.Latest(s, d.AddDate(0, 0, 1).Add(-time.Second))
	return !last.Before(d)
}

// ---- last backups, weekly check, step boxes ---------------------------------

type recentView struct {
	Href string
	Who  string // "The cloud · FY26-27"
	Text string
	When string
	Chip chip
}

const recentShown = 5

// buildRecent lists the newest finished backup of each destination and folder, newest first.
func buildRecent(runs []store.Run) []recentView {
	var list []store.Run
	for _, r := range runs {
		if r.Job == "backup" && r.StartedAt != nil && status.IsTerminal(status.Status(r.Status)) && !endedDestOff(r) {
			list = append(list, r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].StartedAt.After(*list[j].StartedAt) })
	var out []recentView
	seen := map[[2]string]bool{}
	for _, r := range list {
		k := [2]string{r.Target, r.FY}
		if seen[k] || len(out) == recentShown {
			continue
		}
		seen[k] = true
		who := destHeading(r.Target)
		if r.FY != "" {
			who += " · " + r.FY
		}
		text := runLabel(r, parseDetail(r.DetailJSON))
		if r.FilesTransferred != nil && *r.FilesTransferred > 0 {
			noun := " files copied"
			if *r.FilesTransferred == 1 {
				noun = " file copied"
			}
			text += " · " + faults.FormatCount(*r.FilesTransferred) + noun
			if r.BytesTransferred != nil {
				text += " (" + faults.FormatBytes(*r.BytesTransferred) + ")"
			}
		}
		if r.EndedAt != nil {
			if d := r.EndedAt.Sub(*r.StartedAt); d >= time.Minute {
				text += " · Took " + ageText(d)
			}
		}
		c, _ := weekResult(status.Status(r.Status))
		if status.Status(r.Status) == status.SkippedFiles {
			c.Word = "Some Files Skipped" // the word of Backup History (W-04)
		}
		out = append(out, recentView{
			Href: "/runs/" + strconv.FormatInt(r.ID, 10), Who: who, Text: text, When: shortTime(*r.StartedAt), Chip: c,
		})
	}
	return out
}

// checkLine is the last weekly check of every destination that has one, or "".
func checkLine(cards []destCard) string {
	var parts []string
	for _, c := range cards {
		if c.Check != "" {
			parts = append(parts, c.Name+": "+c.Check)
		}
	}
	return strings.Join(parts, " · ")
}

// numberedStep is one step box of an action card.
type numberedStep struct {
	N    int
	Text string
}

func numbered(steps []string) []numberedStep {
	var out []numberedStep
	for i, s := range steps {
		out = append(out, numberedStep{i + 1, s})
	}
	return out
}

// Numbered gives the template the step numbers.
func (p problemView) Numbered() []numberedStep { return numbered(p.Steps) }

// Numbered gives the template the step numbers.
func (p promptView) Numbered() []numberedStep { return numbered(p.Steps) }
