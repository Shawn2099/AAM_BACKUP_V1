package web

// View models for the status page: the hero (17 s6.7.1), the 30-night strip (17 s6.7.2) and the
// running and queued progress lines (17 s6.7.4). Every function here is pure. The caller loads the
// snapshot (runs, open incidents, settings) and passes the clock in; nothing reads the database,
// the filesystem or time.Now.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/store"
)

// OverdueGrace is added to period + max_hours before a row turns red as overdue (17 s6.7.1 rule 4).
// The value is the GO_ARCHITECTURE_V3 constants table entry "Overdue grace 2 h".
const OverdueGrace = 2 * time.Hour

// Colour is the hero row colour (17 s6.7.1).
type Colour string

const (
	ColourGreen Colour = "green"
	ColourAmber Colour = "amber"
	ColourRed   Colour = "red"
	// ColourOff greys the row of a destination that is switched off (P183). It ranks like green: an off
	// destination never makes the overall answer worse.
	ColourOff Colour = "off"
)

// colourRank orders the colours for "worst of".
func colourRank(c Colour) int {
	switch c {
	case ColourRed:
		return 2
	case ColourAmber:
		return 1
	}
	return 0
}

func worseColour(a, b Colour) Colour {
	if colourRank(b) > colourRank(a) {
		return b
	}
	return a
}

// HeroTarget is one job-table target as the hero needs it.
type HeroTarget struct {
	Name       string    // "cloud" | "nas"
	SourcePath string    // config source.path, for "Whole Drive (<path>)"
	Schedule   string    // schedule spec, e.g. "daily 18:00"
	MaxHours   int       // target max_hours config key
	Off        bool      // schedule "off" (P165): one grey "Off since" row, left out of the overall answer
	OffSince   time.Time // when the scheduler first saw it off; zero when not recorded yet
}

// HeroInput is the loaded snapshot (17 s6.7). BuildHero is pure over it.
type HeroInput struct {
	Now       time.Time
	Targets   []HeroTarget      // job-table order: cloud first, then nas
	Settings  map[string]string // raw stored values keyed by store.KeyBaselineSince(target) etc.
	Runs      []store.Run       // job "backup" rows of all targets, any FY, incl QUEUED/RUNNING
	Incidents []store.Incident  // open incidents
}

// HeroRow is one hero line. Kind is "whole_drive" (FY "") or "fy".
type HeroRow struct {
	Target  string
	Kind    string
	FY      string // "FY26-27" or ""
	Label   string // "Whole Drive (<path>)" or "FY26-27 (This Year)"
	Colour  Colour
	Text    string
	DataAge string // "Data age 20 h (target: every 24 h)"; "" when no good row
	// ByIncident: the red comes only from an open ACTION incident; the latest run did not fail.
	ByIncident bool
}

// Hero is the status hero.
type Hero struct {
	Overall string
	Rows    []HeroRow
}

// Overall answers above the hero rows (17 s6.7.1).
const (
	overallAllGreen      = "Yes. All backups are up to date."
	overallFirstUpload   = "Not yet. AAM Backup is still making the first backup of your files."
	overallAmber         = "Yes, but something needs your attention. Read the rows below."
	overallRed           = "No. You must do something. Read the rows below."
	firstUploadStartText = "AAM Backup starts the first backup soon"
	overallAllOff        = "No. All destinations (NAS and cloud) are turned off."
)

// BuildHero derives the hero with the current FY row only. Callers that have the fy config use
// buildHeroFY, which adds the previous and next FY rows and the retired lines.
func BuildHero(in HeroInput) Hero {
	return buildHeroFY(heroFYInput{HeroInput: in}).Hero
}

// buildHeroFY derives the hero from the snapshot (17 s6.7.1): per target the whole-drive row, then the
// FY rows of heroFYLines, then the overall answer over every row. A retired previous FY has no row.
func buildHeroFY(in heroFYInput) heroFYResult {
	var out heroFYResult
	var results []rowResult
	anyOff := false
	offTargets := make(map[string]bool)
	matched := make([]bool, len(in.Incidents))
	cur := fy.Of(in.Now).Name()
	for _, t := range in.Targets {
		if t.Off {
			anyOff = true
			offTargets[t.Name] = true
			out.Rows = append(out.Rows, HeroRow{
				Target: t.Name, Kind: "off", Label: "Whole Drive (" + t.SourcePath + ")",
				Colour: ColourOff, Text: OffSinceText(t.OffSince) + ": AAM Backup makes no backups and no checks",
			})
			continue
		}
		baseline := parseBaseline(in.Settings[store.KeyBaselineSince(t.Name)])
		firstUpload := inFirstUpload(t.Name, baseline, in.Runs)
		period := periodOf(t.Schedule, in.Now)
		maxH := time.Duration(t.MaxHours) * time.Hour
		opt := rowOpts{manual: schedule.DestModeOf(t.Schedule) == schedule.ModeManual}

		// Year mode shows year rows only: a "Whole drive ... Protected" line would claim more than the
		// year folders prove (P212). The hidden row also stays out of the overall answer (#52), so the
		// answer and the visible rows always agree.
		if in.FY.Mode != fy.ModeFY {
			whole := scope{target: t.Name, anyFY: true}
			wopt := opt
			// In whole-folder mode this row is the only one: an empty source is its "empty current year" (#98).
			wopt.current = in.FY.Mode == fy.ModeWholeDrive
			res := evalRow(in.Now, whole, in.Runs, firstUpload, false, period, maxH, wopt)
			raiseRow(&res, t.Name, "", in.Incidents, matched)
			results = append(results, res)
			out.Rows = append(out.Rows, HeroRow{
				Target: t.Name, Kind: "whole_drive", Label: "Whole Drive (" + t.SourcePath + ")",
				Colour: res.colour, Text: res.text, DataAge: res.dataAge, ByIncident: res.byIncident,
			})
		}

		for _, line := range heroFYLines(in, t.Name) {
			sc := scope{target: t.Name, fy: line.name}
			lopt := opt
			lopt.current = line.name == cur
			res := evalRow(in.Now, sc, in.Runs, firstUpload, line.held, period, maxH, lopt)
			raiseRow(&res, t.Name, line.name, in.Incidents, matched)
			results = append(results, res)
			out.Rows = append(out.Rows, HeroRow{
				Target: t.Name, Kind: "fy", FY: line.name, Label: line.label,
				Colour: res.colour, Text: res.text, DataAge: res.dataAge, ByIncident: res.byIncident,
			})
		}
	}
	// An open incident that no visible row matched (no destination, or a year that has no row) is a row of
	// its own, so a green page never hides it (#45).
	for i, inc := range in.Incidents {
		if matched[i] || offTargets[inc.Target] {
			continue
		}
		var c Colour
		switch {
		case inc.Kind == "ACTION" && faults.IsNotice(inc.FaultCode):
			// A notice: the backups copy; it asks for a check (P306).
			c = ColourAmber
		case inc.Kind == "ACTION":
			c = ColourRed
		case inc.Kind == "WARNING":
			c = ColourAmber
		case inc.Class == "mail":
			// A report that could not be mailed (#56) is a dashboard-only incident (kind NONE): amber (#99).
			c = ColourAmber
		default:
			continue
		}
		out.Rows = append(out.Rows, HeroRow{
			Target: "", Kind: "problem", Label: "Open Problem", Colour: c, Text: incidentTitle(inc),
		})
		results = append(results, rowResult{colour: c})
	}
	out.Overall = overallAnswer(results)
	if len(results) == 0 && anyOff {
		out.Overall = overallAllOff
	}
	return out
}

// incidentTitle is the line of an open-problem row: the fault title, else the incident class, with the
// destination when the incident names one.
func incidentTitle(inc store.Incident) string {
	title := incidentTitleBare(inc)
	if inc.Target != "" {
		title += " (" + destName(inc.Target) + ")"
	}
	return title
}

// incidentTitleBare is incidentTitle without the destination, for a line that already sits in its card.
func incidentTitleBare(inc store.Incident) string {
	title := inc.Class
	if f, ok := faults.Lookup(inc.FaultCode); ok && f.Title != "" {
		title = f.Title
	}
	if title == "" {
		title = "see Backup History"
	}
	return title
}

// fyLine is one FY row of a target. held marks the previous FY in state held (rule 2).
type fyLine struct {
	name  string
	label string
	held  bool
}

// heroFYInput is HeroInput plus what the previous and next FY rows need (17 s6.7.1, 05 s6.5): the fy
// config and the install date (the install floor when fy_state is absent).
type heroFYInput struct {
	HeroInput
	FY          fy.Config
	InstalledAt time.Time
}

// heroFYResult is the hero as built from the FY rows (17 s6.7.1).
type heroFYResult struct {
	Hero
}

// heroFYLines lists the FY rows of target in order: the current FY, the previous FY when its effective
// state is active or held ("FY25-26 (Last Year)"), and the next FY when its pass is active
// ("FY27-28 (Next Year)"). A retired previous FY is not listed: the
// dashboard shows only the folders that are backed up now. Only fy mode has
// previous and next passes (05 s6.2), so whole_drive and an absent fy config give the current row alone.
func heroFYLines(in heroFYInput, target string) []fyLine {
	cur := fy.Of(in.Now)
	if in.FY.Mode == fy.ModeWholeDrive {
		// Whole-drive mode has no year folders: a "this year" row would match no run and read red (#38).
		return nil
	}
	lines := []fyLine{{name: cur.Name(), label: cur.Name() + " (This Year)"}}
	if in.FY.Mode != fy.ModeFY {
		return lines
	}

	prev := cur.Prev()
	st := fy.Stored{
		State:         in.Settings[store.KeyFYState(target, prev.Name())],
		ActiveSince:   in.Settings[store.KeyFYActiveSince(target, prev.Name())],
		FinalDeadline: in.Settings[store.KeyFinalDeadline(target, prev.Name())],
		RetiredAt:     in.Settings[store.KeyFYRetiredAt(target, prev.Name())],
	}
	// The Problems and Init of the effective state are for the caller's writer and log, not the view.
	e := fy.EffectivePrev(target, in.Now, st, in.InstalledAt, in.FY)
	switch e.State {
	case fy.StateActive, fy.StateHeld:
		lines = append(lines, fyLine{
			name: prev.Name(), label: prev.Name() + " (Last Year)", held: e.State == fy.StateHeld,
		})
	}
	if fy.NextActive(in.FY, in.Now) {
		next := cur.Next()
		lines = append(lines, fyLine{name: next.Name(), label: next.Name() + " (Next Year)"})
	}
	return lines
}

// rowResult is one evaluated hero row before the rows are assembled.
type rowResult struct {
	colour      Colour
	text        string
	dataAge     string
	firstUpload bool // amber from rule 1 alone (before any incident)
	byIncident  bool // red only because of an open ACTION incident (the run itself was not red)
}

// rowOpts are the per-row facts evalRow needs besides the runs: manual is a destination that only runs on
// Run now (#47); current is the current-year row, or the whole-drive row in whole-folder mode (#36, #98).
type rowOpts struct {
	manual  bool
	current bool
}

// manualOldAfter is the age of the last good copy of a manual destination after which its row is an amber
// reminder (CFG-2). It is the same 7 days after which the first Run now does the full check.
const manualOldAfter = 7 * 24 * time.Hour

// evalRow applies the first-match rule table of 17 s6.7.1. held is rule 2: the previous FY row in state
// held. It is evaluated after rule 1 and before rule 3, as the table orders them.
func evalRow(now time.Time, sc scope, runs []store.Run, firstUpload, held bool, period, maxH time.Duration, opt rowOpts) rowResult {
	good := latestGood(sc, runs)
	var res rowResult
	if good != nil {
		age := now.Sub(*good.StartedAt)
		last := "Last backup"
		if nt := newestTerminal(sc, runs); nt != nil && nt.ID != good.ID {
			last = "Last good backup" // a newer backup ran, but it was not good: the age counts from the good one
		}
		if opt.manual {
			res.dataAge = fmt.Sprintf("%s %s ago (this destination runs only when you press Run Backup Now)", last, ageWords(age))
		} else {
			res.dataAge = fmt.Sprintf("%s %s ago (AAM Backup backs up every %s)", last, ageWords(age), ageWords(period))
		}
	}

	// Rule 1: first-upload state (target level).
	if firstUpload {
		res.colour = ColourAmber
		res.text = firstUploadText(sc, runs)
		res.firstUpload = true
		return res
	}
	// Rule 2: the previous FY is held; its final backup never succeeded.
	if held {
		res.colour, res.text = ColourRed, "The final backup of "+sc.fy+" did not succeed. You must decide what to do."
		return res
	}
	// Rule 3: no good row for this (target, fy).
	if good == nil {
		res.colour, res.text = ColourRed, "Not Backed Up Yet"
		return res
	}
	// Rule 4: overdue. Age is measured from the started_at of the latest good row.
	age := now.Sub(*good.StartedAt)
	// A copy whose daily check found differences did copy the files (the weekly check corrects the rest): it
	// is a recent backup for this rule, not a missing one. The age of the last good backup stays as it is.
	fresh := age
	if nt := newestTerminal(sc, runs); nt != nil && nt.StartedAt != nil && checkFoundDifferences(*nt) && nt.StartedAt.After(*good.StartedAt) {
		fresh = now.Sub(*nt.StartedAt)
	}
	// A manual destination has no period, so it is never overdue (#47); an old copy is a reminder below.
	if !opt.manual && fresh > period+maxH+OverdueGrace {
		res.colour, res.text = ColourRed, overdueText(age, good, newestTerminal(sc, runs))
		return res
	}
	// Rules 5 and 6: category of the newest terminal row.
	if nt := newestTerminal(sc, runs); nt != nil {
		d := parseDetail(nt.DetailJSON)
		switch status.Category(status.Status(nt.Status)) {
		case status.CatAction:
			if checkFoundDifferences(*nt) {
				// The copy worked; the weekly check corrects the differences by itself ("Do nothing"): amber, not red.
				res.colour, res.text = ColourAmber, "Copied. The daily check found differences. The weekly check corrects them."
				return res
			}
			res.colour, res.text = ColourRed, failureText(*nt, d)
			return res
		case status.CatAttention:
			res.colour, res.text = ColourAmber, runLabel(*nt, d)
			return res
		}
		// An empty current-year folder is not protection (#36).
		if opt.current {
			reason := ""
			if nt.StatusReason != nil {
				reason = *nt.StatusReason
			}
			if status.EmptyCurrentYear(status.Status(nt.Status), reason) {
				res.colour, res.text = ColourAmber, status.EmptyYearText(sc.fy)
				return res
			}
		}
	}
	if opt.manual && age > manualOldAfter {
		res.colour, res.text = ColourAmber, "The last backup is "+ageWords(age)+" old. Press Run Backup Now."
		return res
	}
	// Rule 7.
	res.colour, res.text = ColourGreen, "Safe"
	return res
}

// overallAnswer picks the answer above the rows (17 s6.7.1).
func overallAnswer(results []rowResult) string {
	worst := ColourGreen
	for _, r := range results {
		worst = worseColour(worst, r.colour)
	}
	switch worst {
	case ColourRed:
		return overallRed
	case ColourAmber:
		for _, r := range results {
			if r.colour == ColourAmber && !r.firstUpload {
				return overallAmber
			}
		}
		return overallFirstUpload
	}
	return overallAllGreen
}

// applyIncidents raises a row colour from open incidents (17 s6.7.1 incident rule). An ACTION incident
// raises the row to red, except a notice fault (faults.Fault.Notice, P306), which, like a WARNING, raises it
// to amber. A TARGET-guard incident and a stale incident
// match every row of the target. Any other incident matches only the row of its own FY.
func applyIncidents(colour Colour, target, rowFY string, incs []store.Incident, matched []bool) Colour {
	for i, inc := range incs {
		if inc.Target != target {
			continue
		}
		guardTarget := inc.Guard != nil && *inc.Guard == "TARGET"
		if !guardTarget && inc.Class != "stale" && inc.FY != rowFY {
			continue
		}
		if matched != nil {
			matched[i] = true
		}
		switch inc.Kind {
		case "ACTION":
			if faults.IsNotice(inc.FaultCode) {
				// A notice about a backup that copied (CHK-01: the weekly check corrects it; DEL-01: deletions
				// applied as designed): amber, so the destination still counts as getting the new files (P306).
				// SRC-05 is not a notice and stays red (P307).
				colour = worseColour(colour, ColourAmber)
				continue
			}
			colour = worseColour(colour, ColourRed)
		case "WARNING":
			colour = worseColour(colour, ColourAmber)
		}
	}
	return colour
}

// raiseRow applies the open incidents to a row. A row that an incident makes amber or red does not still say
// "Safe": it names the open problem.
func raiseRow(res *rowResult, target, rowFY string, incs []store.Incident, matched []bool) {
	was := res.colour
	res.colour = applyIncidents(was, target, rowFY, incs, matched)
	res.byIncident = res.colour == ColourRed && was != ColourRed
	if res.byIncident && res.text != "Safe" {
		// The card is red because of an open problem, while the row is one night. Say why, in one line (D2).
		for _, inc := range incs {
			if inc.FaultCode == faults.CodeLCK01 && applyIncidents(was, target, rowFY, []store.Incident{inc}, nil) == ColourRed {
				res.text = strings.TrimSuffix(res.text, ".") + ". Files were skipped on 3 or more nights in a row."
				break
			}
		}
	}
	if res.colour == was || res.text != "Safe" {
		return
	}
	for i, inc := range incs {
		one := incs[i : i+1]
		if applyIncidents(was, target, rowFY, one, nil) == res.colour {
			res.text = "Open problem: " + incidentTitleBare(inc)
			return
		}
	}
}

// firstUploadText is rule 1's text: the bytes left from the newest row that carries
// detail.first_upload, else from the RUNNING progress of the scope.
func firstUploadText(sc scope, runs []store.Run) string {
	left, ok := firstUploadLeft(sc, runs)
	if !ok {
		return firstUploadStartText
	}
	return "AAM Backup is making the first backup. " + faults.FormatBytes(left) + " is left to copy."
}

func firstUploadLeft(sc scope, runs []store.Run) (int64, bool) {
	var best *store.Run
	var bestLeft int64
	for i := range runs {
		r := &runs[i]
		if !sc.match(*r) {
			continue
		}
		d := parseDetail(r.DetailJSON)
		if d.FirstUpload == nil || d.FirstUpload.BytesTotal <= 0 {
			continue
		}
		if best == nil || r.ID > best.ID {
			best = r
			bestLeft = clampZero(d.FirstUpload.BytesTotal - d.FirstUpload.BytesDone)
		}
	}
	if best != nil {
		return bestLeft, true
	}
	best = nil
	for i := range runs {
		r := &runs[i]
		if !sc.match(*r) || r.Status != string(status.Running) {
			continue
		}
		d := parseDetail(r.DetailJSON)
		if d.Progress == nil || d.Progress.TotalBytes <= 0 {
			continue
		}
		if best == nil || r.ID > best.ID {
			best = r
			bestLeft = clampZero(d.Progress.TotalBytes - d.Progress.Bytes)
		}
	}
	if best != nil {
		return bestLeft, true
	}
	return 0, false
}

func clampZero(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}

// scope selects the backup rows one hero row or one strip is built from. With anyFY the FY is not
// compared (the whole-drive row).
type scope struct {
	target string
	fy     string
	anyFY  bool
}

func (s scope) match(r store.Run) bool {
	return r.Job == "backup" && r.Target == s.target && (s.anyFY || r.FY == s.fy)
}

// inFirstUpload is rule 1's target-level test: no good backup row of target started at or after the
// baseline. A missing or unreadable baseline counts as first-upload state.
func inFirstUpload(target string, baseline *time.Time, runs []store.Run) bool {
	if baseline == nil {
		return true
	}
	sc := scope{target: target, anyFY: true}
	for i := range runs {
		r := runs[i]
		if !sc.match(r) || r.StartedAt == nil || !status.IsGood(r.Job, status.Status(r.Status)) {
			continue
		}
		if !r.StartedAt.Before(*baseline) {
			return false
		}
	}
	return true
}

// parseBaseline reads a baseline_since setting. Empty or unparsable values give nil.
func parseBaseline(raw string) *time.Time {
	if raw == "" {
		return nil
	}
	t, err := buildinfo.ParseTS(raw)
	if err != nil {
		return nil
	}
	return &t
}

// periodOf is the schedule period at now: Next - Latest in IST (17 s6.7.1 definitions). An invalid
// schedule gives 0; config validation rejects those before they reach here.
func periodOf(spec string, now time.Time) time.Duration {
	s, err := schedule.Parse(spec)
	if err != nil {
		return 0
	}
	return schedule.Next(s, now).Sub(schedule.Latest(s, now))
}

// latestGood is the good backup row of the scope with the latest started_at (ID breaks ties).
func latestGood(sc scope, runs []store.Run) *store.Run {
	var best *store.Run
	for i := range runs {
		r := &runs[i]
		if !sc.match(*r) || r.StartedAt == nil || !status.IsGood(r.Job, status.Status(r.Status)) {
			continue
		}
		if best == nil || r.StartedAt.After(*best.StartedAt) ||
			(r.StartedAt.Equal(*best.StartedAt) && r.ID > best.ID) {
			best = r
		}
	}
	return best
}

// newestTerminal is the terminal backup row of the scope with the highest ID. The list order of the
// runs is not relied on.
func newestTerminal(sc scope, runs []store.Run) *store.Run {
	var best *store.Run
	for i := range runs {
		r := &runs[i]
		if !sc.match(*r) || !status.IsTerminal(status.Status(r.Status)) || endedDestOff(*r) {
			continue
		}
		if best == nil || r.ID > best.ID {
			best = r
		}
	}
	return best
}

// runDetail is the part of runs.detail_json the views read (07 s3.6 keys).
type runDetail struct {
	FirstUpload *firstUploadDetail `json:"first_upload"`
	Progress    *progressDetail    `json:"progress"`
	LockedCount int64              `json:"locked_count"`
}

type firstUploadDetail struct {
	BytesDone  int64 `json:"bytes_done"`
	BytesTotal int64 `json:"bytes_total"`
}

type progressDetail struct {
	Bytes          int64  `json:"bytes"`
	TotalBytes     int64  `json:"total_bytes"`
	Transfers      int64  `json:"transfers"`
	TotalTransfers int64  `json:"total_transfers"`
	UpdatedAt      string `json:"updated_at"`
}

// parseDetail reads detail_json. A missing or malformed value reads as empty.
func parseDetail(s string) runDetail {
	var d runDetail
	if s == "" {
		return d
	}
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		return runDetail{}
	}
	return d
}

// runLabel is the status label of a row (status.Label with its reason and locked count).
func runLabel(r store.Run, d runDetail) string {
	reason := ""
	if r.StatusReason != nil {
		reason = *r.StatusReason
	}
	if status.Status(r.Status) == status.Partial && reason == "time_limit" {
		return "Not complete: the backup ran out of time. It continues in the next backup."
	}
	return status.Label(status.Status(r.Status), reason, int(d.LockedCount))
}

// checkFoundDifferences reports a daily check that found differences (AAM-CHK-01) after a good copy. A check that
// did not run (AAM-CHK-02, reason could_not_check) is not one: it stays as it is.
func checkFoundDifferences(r store.Run) bool {
	if status.Status(r.Status) != status.CheckFailed {
		return false
	}
	if r.FaultCode != nil && *r.FaultCode == faults.CodeCHK02 {
		return false
	}
	return r.StatusReason == nil || *r.StatusReason != "could_not_check"
}

// overdueText is the text of an overdue row (rule 4). When a backup ran after the last good one and failed with a
// known fault, the row names that fault: the server was on, so "keep the server on" would be wrong advice (for
// example AAM-DST-11, NAS is full). When no backup ran after the good one, or the newest row has no known fault
// (MISSED, ABANDONED: the server or the service was off), the cause is most likely that the server was off.
func overdueText(age time.Duration, good, newest *store.Run) string {
	head := "Not backed up for " + ageWords(age) + ". "
	if newest != nil && good != nil && newest.ID != good.ID && newest.FaultCode != nil && *newest.FaultCode != "" {
		if f, ok := faults.Lookup(*newest.FaultCode); ok {
			return head + "The last backup did not complete: " + f.Title + "."
		}
	}
	return head + "Make sure that the main server stays on at night. Then press Run Backup Now."
}

// failureText is "<status label>: <fault title>" for an action row; the label alone when the row has no
// known fault code (MISSED, ABANDONED and similar).
func failureText(r store.Run, d runDetail) string {
	label := runLabel(r, d)
	if r.FaultCode != nil && *r.FaultCode != "" {
		if f, ok := faults.Lookup(*r.FaultCode); ok {
			return label + ": " + f.Title
		}
	}
	return label
}

// ageText renders an age: "<n> min" below 1 h, "<n> h" below 48 h, else "<n> days", each floored.
func ageText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d days", int(d/(24*time.Hour)))
}

// ageWords is ageText in full words for a sentence: "1 minute", "5 hours", "3 days".
func ageWords(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	n, unit := int(d/(24*time.Hour)), "day"
	switch {
	case d < time.Hour:
		n, unit = int(d/time.Minute), "minute"
	case d < 48*time.Hour:
		n, unit = int(d/time.Hour), "hour"
	}
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// BoxState is the state of one strip box.
type BoxState string

const (
	BoxNone      BoxState = "none"
	BoxOK        BoxState = "ok"
	BoxAttention BoxState = "attention"
	BoxAction    BoxState = "action"
)

// StripBox is one of the 30 day boxes (17 s6.7.2).
type StripBox struct {
	Date  string // IST day, "2006-01-02"
	State BoxState
	Title string // "27 Nov: <label of worst row>"; "27 Nov" when no rows
	Href  string // "/runs?target=<t>"
}

// StripRow is the 30-night strip of one target, oldest first.
type StripRow struct {
	Target string
	Boxes  []StripBox
}

// StripInput is the strip snapshot. Runs may hold any job, target or status.
type StripInput struct {
	Now     time.Time
	Targets []string
	Runs    []store.Run
}

const stripDays = 30

// BuildStrip derives the 30-night strip per target (17 s6.7.2). Targets keep the given order.
func BuildStrip(in StripInput) []StripRow {
	ist := buildinfo.IST()
	today := in.Now.In(ist)
	days := make([]time.Time, stripDays)
	index := make(map[string]int, stripDays)
	for i := range days {
		d := time.Date(today.Year(), today.Month(), today.Day()-(stripDays-1-i), 0, 0, 0, 0, ist)
		days[i] = d
		index[d.Format("2006-01-02")] = i
	}

	rows := make([]StripRow, 0, len(in.Targets))
	for _, target := range in.Targets {
		worst := make([]*store.Run, stripDays)
		for i := range in.Runs {
			r := &in.Runs[i]
			if r.Job != "backup" || r.Target != target {
				continue
			}
			st := status.Status(r.Status)
			if !status.IsTerminal(st) || status.Category(st) == status.CatIdle || endedDestOff(*r) {
				continue
			}
			when := r.ScheduledFor
			if r.StartedAt != nil {
				when = *r.StartedAt
			}
			slot, ok := index[when.In(ist).Format("2006-01-02")]
			if !ok {
				continue
			}
			if worst[slot] == nil || rankOfRun(*r) > rankOfRun(*worst[slot]) ||
				(rankOfRun(*r) == rankOfRun(*worst[slot]) && r.ID > worst[slot].ID) {
				worst[slot] = r
			}
		}

		boxes := make([]StripBox, stripDays)
		href := "/runs?target=" + url.QueryEscape(target)
		for i, d := range days {
			day := d.Format("2 Jan")
			box := StripBox{Date: d.Format("2006-01-02"), State: BoxNone, Title: day, Href: href}
			if w := worst[i]; w != nil {
				box.State = stripState(status.Category(status.Status(w.Status)))
				box.Title = day + ": " + runLabel(*w, parseDetail(w.DetailJSON))
			}
			boxes[i] = box
		}
		rows = append(rows, StripRow{Target: target, Boxes: boxes})
	}
	return rows
}

// rankOfRun orders strip categories for "worst of the day": action > attention > ok.
func rankOfRun(r store.Run) int {
	switch status.Category(status.Status(r.Status)) {
	case status.CatAction:
		return 3
	case status.CatAttention:
		return 2
	case status.CatOK:
		return 1
	}
	return 0
}

func stripState(c status.Cat) BoxState {
	switch c {
	case status.CatAction:
		return BoxAction
	case status.CatAttention:
		return BoxAttention
	case status.CatOK:
		return BoxOK
	}
	return BoxNone
}

// ProgressRow is one running or queued line of the status page (17 s6.7.4).
type ProgressRow struct {
	Running bool
	Heading string // "cloud FY26-27: Copying", or "Waiting: backup cloud FY26-27 (queued 28 Nov 17:30)"
	Detail  string // "1.0 GiB of 4.0 GiB (25%), 12 of 40 files, updated 20 s ago"; "" without detail.progress
}

// BuildProgress lists the RUNNING and QUEUED rows, oldest ID first.
func BuildProgress(runs []store.Run, now time.Time) []ProgressRow {
	sorted := make([]store.Run, len(runs))
	copy(sorted, runs)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })

	ist := buildinfo.IST()
	var out []ProgressRow
	for _, r := range sorted {
		switch status.Status(r.Status) {
		case status.Running:
			d := parseDetail(r.DetailJSON)
			row := ProgressRow{Running: true, Heading: joinParts(destShort(r.Target), r.FY) + ": " + phaseLabel(r.Phase)}
			if d.Progress != nil {
				row.Detail = progressText(*d.Progress, now)
			}
			out = append(out, row)
		case status.Queued:
			queued := r.EnqueuedAt.In(ist).Format("2 Jan 15:04")
			out = append(out, ProgressRow{
				Heading: "Waiting: " + jobFor(r.Job, r.Target) + queuedFY(r.FY) + " (queued " + queued + ")",
			})
		}
	}
	return out
}

// queuedFY is ", FY26-27" for a queued row, or nothing when it has no FY.
func queuedFY(fyName string) string {
	if fyName == "" {
		return ""
	}
	return ", " + fyName
}

// phaseLabel maps a run phase to its label (17 s6.7.4). An unknown or empty phase reads "Running".
func phaseLabel(phase string) string {
	switch phase {
	case "prepare":
		return "Preparing"
	case "guards":
		return "Checking Before The Copy"
	case "plan":
		return "Finding The Changes"
	case "transfer":
		return "Copying Files"
	case "verify":
		return "Checking The Copy"
	case "post":
		return "Finishing"
	case "check":
		return "Weekly Check"
	}
	return "Running"
}

// progressText renders detail.progress: bytes (with percent when total_bytes > 0), files, and the age
// of the last update when the progress carries updated_at.
func progressText(p progressDetail, now time.Time) string {
	s := faults.FormatBytes(p.Bytes) + " of " + faults.FormatBytes(p.TotalBytes)
	if p.TotalBytes > 0 {
		s += fmt.Sprintf(" (%d%%)", 100*p.Bytes/p.TotalBytes)
	}
	s += ", " + faults.FormatCount(p.Transfers) + " of " + faults.FormatCount(p.TotalTransfers) + " files"
	if at, err := buildinfo.ParseTS(p.UpdatedAt); err == nil {
		s += ", updated " + shortAgeText(now.Sub(at)) + " ago"
	}
	return s
}

// shortAgeText is ageText with seconds below one minute.
func shortAgeText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return ageText(d)
}

func joinParts(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += " "
		}
		out += p
	}
	return out
}
