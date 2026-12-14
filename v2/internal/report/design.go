package report

// Design helpers of the 2.1.1 report (W11, docs/ui/REPORT_DESIGN.md). Pure functions of the Model: the levels,
// the night strips, the week rows, the tiles. The PDF renderer (pdf.go) and the mail renderer (email.go) both
// read them, so the two look the same and say the same. They read no clock and no file.

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
)

// Level is how bad a thing is, as one of four colours. Every level has its own word and icon shape too, so a
// black and white print reads the same.
type Level string

const (
	LevelOK    Level = "ok"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
	LevelOff   Level = "off"
)

// badgeLevel is the level of a badge: Safe is ok, Needs Attention is warn, At Risk is error, Not Set Up Yet is off.
func badgeLevel(b Badge) Level {
	switch b {
	case BadgeProtected:
		return LevelOK
	case BadgeAttentionNeeded:
		return LevelWarn
	case BadgeAtRisk:
		return LevelError
	}
	return LevelOff
}

// levelBadgeWord is the status word of a level: Safe, Needs Attention, At Risk.
func levelBadgeWord(l Level) string {
	switch l {
	case LevelOK:
		return string(BadgeProtected)
	case LevelWarn:
		return string(BadgeAttentionNeeded)
	case LevelError:
		return string(BadgeAtRisk)
	}
	return string(BadgeNotInstalled)
}

// verdictLevel is the level of the verdict band.
func verdictLevel(m Model) Level { return badgeLevel(m.Badge) }

// problemLevel is the level of the Open Problems box. It is the level of the verdict band, so the report never
// shows an amber band over a red box. One case differs: a Safe report that still has an open problem that no
// badge rule counts. The band stays Safe (the badge says so) and the problem rows are warn, never ok.
func problemLevel(m Model) Level {
	l := verdictLevel(m)
	if l == LevelOK && len(m.OpenFaults)+len(m.OpenDecisions) > 0 {
		return LevelWarn
	}
	return l
}

// targetLevel is the level of one destination card, from the same facts as the badge rules, for this
// destination only: no good night at all, differences left by the weekly check or an open action problem is error;
// a night that was not good, a late or unfinished weekly check, an empty year folder, a first backup that is not
// finished or any open problem is warn.
func targetLevel(m Model, t TargetSummary) Level {
	if !t.FirstUpload && t.NightsTotal > 0 && t.NightsGood == 0 {
		return LevelError
	}
	if m.NoBackups && !t.FirstUpload && !t.ManualOnly {
		return LevelError // the badge says At Risk because of this
	}
	for _, c := range t.LastChecks {
		if c.State == CheckDifferences {
			return LevelError
		}
	}
	for _, o := range append(append([]OpenItem(nil), m.OpenFaults...), m.OpenDecisions...) {
		if o.Target == t.Target && atRiskIncidentClasses[o.Class] {
			return LevelError
		}
	}
	level := LevelOK
	switch {
	case t.NightsGood < t.NightsTotal, t.CheckOverdue, t.EmptyYear != "", t.FirstUpload,
		t.LastGoodAt == nil && !t.ManualOnly: // no good backup yet
		level = LevelWarn
	}
	for _, c := range t.LastChecks {
		if c.State == CheckNotFinished {
			level = LevelWarn
		}
	}
	for _, o := range append(append([]OpenItem(nil), m.OpenFaults...), m.OpenDecisions...) {
		if o.Target == t.Target {
			level = LevelWarn
		}
	}
	return level
}

// nightLevel is the level of a night state: safe is ok, skipped files warn, not good error, none off.
func nightLevel(s NightState) Level {
	switch s {
	case NightSafe:
		return LevelOK
	case NightSkipped:
		return LevelWarn
	case NightNotGood:
		return LevelError
	}
	return LevelOff
}

// checkLevel is the level of a weekly check state.
func checkLevel(s CheckState) Level {
	switch s {
	case CheckPassed:
		return LevelOK
	case CheckDifferences:
		return LevelError
	}
	return LevelWarn
}

// nightShort is the short word under the icon of a night cell: three words fit a 20 mm cell.
func nightShort(n Night) string {
	switch n.State {
	case NightSafe:
		return "Safe"
	case NightSkipped:
		return "Files skipped"
	case NightNone:
		return "No night due"
	}
	if strings.HasPrefix(n.Label, "Did not run") {
		return "Did not run"
	}
	if n.Label == "Failed" {
		return "Failed"
	}
	return "Not good"
}

// StripCell is one night of one destination in a strip or the calendar.
type StripCell struct {
	Date      time.Time
	Letter    string // weekday letter M T W T F S S
	Day       int
	Night     Night
	MondayGap bool // the strip leaves a small gap before this cell (a Monday that is not the first cell)
}

var weekdayLetters = [7]string{"S", "M", "T", "W", "T", "F", "S"} // time.Weekday order, Sunday first

// stripCells is the nights of one destination, one cell per day of the period. A hand-built model that has no
// Nights map reads the text: "-" is no night, any other text is a good night.
func stripCells(m Model, target string) []StripCell {
	loc := buildinfo.IST()
	out := make([]StripCell, 0, len(m.Timeline))
	for i, d := range m.Timeline {
		day, err := time.ParseInLocation(dateLayout, d.Date, loc)
		if err != nil {
			continue
		}
		n, ok := d.Nights[target]
		if !ok {
			n = Night{State: NightSafe, Count: 1, Label: d.Cells[target]}
			if l := d.Cells[target]; l == "" || l == noNightCell {
				n = Night{State: NightNone, Label: noNightCell}
			}
		}
		out = append(out, StripCell{
			Date: day, Letter: weekdayLetters[day.Weekday()], Day: day.Day(), Night: n,
			MondayGap: i > 0 && day.Weekday() == time.Monday,
		})
	}
	return out
}

// noNightsWhy is the one line that says why a destination shows only grey No Night Due cells: it is manual only,
// or its first backup is not finished. "" when the destination has nights (or none for another reason).
func noNightsWhy(t TargetSummary) string {
	switch {
	case t.ManualOnly:
		return "This destination is Manual Only. It makes a backup only when someone presses Run Backup Now."
	case t.FirstUpload:
		return "The first backup is not finished. AAM Backup counts the nights after it ends."
	}
	return ""
}

// goodNightsText is "7 of 7" or "No night due" when the destination had no night in the period.
func goodNightsText(t TargetSummary) string {
	if t.NightsTotal == 0 {
		return "No night due"
	}
	return fmt.Sprintf("%d of %d", t.NightsGood, t.NightsTotal)
}

// WeekRow is one week of the Week By Week table (monthly report): Monday to Sunday cut to the period, so the
// first and the last week of a month can be short. Every night of the month is in exactly one row.
type WeekRow struct {
	Start, End time.Time
	Good       map[string]int // good nights per target (safe and skipped)
	Total      map[string]int // nights per target (a gap counts its nights)
	Check      CheckState     // the worst weekly check that ended in the week
	HasCheck   bool
	Notes      string // "4 Nov: NAS, Some Files Skipped (2 files). 6 Nov: Cloud, Did not run (1 time)." or "-"
}

// Label is "2 Nov to 8 Nov", or "1 Nov" for a one-day week.
func (w WeekRow) Label() string {
	if w.Start.Equal(w.End) {
		return w.Start.Format("2 Jan")
	}
	return w.Start.Format("2 Jan") + " to " + w.End.Format("2 Jan")
}

// weekRows groups the timeline by Monday.
func weekRows(m Model) []WeekRow {
	loc := buildinfo.IST()
	var rows []WeekRow
	var cur *WeekRow
	for _, d := range m.Timeline {
		day, err := time.ParseInLocation(dateLayout, d.Date, loc)
		if err != nil {
			continue
		}
		if cur == nil || day.Weekday() == time.Monday {
			rows = append(rows, WeekRow{Start: day, Good: map[string]int{}, Total: map[string]int{}})
			cur = &rows[len(rows)-1]
		}
		cur.End = day
		for _, t := range m.Targets {
			cells := stripCellOf(d, t.Target)
			switch cells.State {
			case NightSafe, NightSkipped:
				cur.Good[t.Target]++
				cur.Total[t.Target] += max(cells.Count, 1)
			case NightNotGood:
				cur.Total[t.Target] += max(cells.Count, 1)
			}
		}
	}
	for i := range rows {
		w := &rows[i]
		var notes []string
		for _, e := range m.Exceptions {
			day, err := time.ParseInLocation(dateLayout, e.Date, loc)
			if err != nil || day.Before(w.Start) || day.After(w.End) {
				continue
			}
			note := day.Format("2 Jan") + ": " + headName(e.Target) + ", " + e.StatusLabel + "."
			if !slices.Contains(notes, note) { // two years of one night give the same note
				notes = append(notes, note)
			}
		}
		w.Notes = strings.Join(notes, " ")
		if w.Notes == "" {
			w.Notes = "-"
		}
		for _, t := range m.Targets {
			for _, c := range t.PeriodChecks {
				day := c.At.In(loc)
				day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
				if day.Before(w.Start) || day.After(w.End) {
					continue
				}
				if !w.HasCheck || checkRank(c.State) > checkRank(w.Check) {
					w.Check, w.HasCheck = c.State, true
				}
			}
		}
	}
	return rows
}

func checkRank(s CheckState) int {
	switch s {
	case CheckDifferences:
		return 2
	case CheckNotFinished:
		return 1
	}
	return 0
}

// stripCellOf is the night of target on one timeline day (the same fallback as stripCells).
func stripCellOf(d TimelineDay, target string) Night {
	if n, ok := d.Nights[target]; ok {
		return n
	}
	if l := d.Cells[target]; l != "" && l != noNightCell {
		return Night{State: NightSafe, Count: 1, Label: l}
	}
	return Night{State: NightNone, Label: noNightCell}
}

// KPI is one of the four tiles under the verdict.
type KPI struct {
	Label, Value, Unit, Note string
}

// thousands writes n with a comma between the groups of three digits: 18,510.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// fyPart is the data of one destination summed over its years.
type fyPart struct {
	Files    int64
	Bytes    *int64 // nil when the size of any year is unknown
	Years    string // "FY26-27" or "FY25-26 and FY26-27"
	HasBytes bool
}

// dataOf sums a destination's data over its years. ok is false when it has no data.
func dataOf(t TargetSummary) (fyPart, bool) {
	if len(t.Data) == 0 {
		return fyPart{}, false
	}
	p := fyPart{HasBytes: true}
	var total int64
	var years []string
	for _, d := range t.Data {
		p.Files += d.Files
		years = append(years, d.FY)
		if d.Bytes == nil {
			p.HasBytes = false
		} else {
			total += *d.Bytes
		}
	}
	if p.HasBytes {
		p.Bytes = &total
	}
	p.Years = strings.Join(years, " and ")
	return p, true
}

// dataProtected is the "Data protected" figure: the size of the backup set of the destination that holds the
// most (never the sum of the NAS and the cloud: they hold the same data). ok is false when no destination has data.
func dataProtected(m Model) (p fyPart, ok bool) {
	for _, t := range m.Targets {
		c, has := dataOf(t)
		if !has {
			continue
		}
		better := !ok
		if ok {
			switch {
			case c.Bytes != nil && p.Bytes != nil:
				better = *c.Bytes > *p.Bytes
			case c.Bytes != nil:
				better = true
			case p.Bytes != nil:
				better = false
			default:
				better = c.Files > p.Files
			}
		}
		if better {
			p, ok = c, true
		}
	}
	return p, ok
}

// newestGood is the newest last good backup over the destinations, and which destination it is.
func newestGood(m Model) (at time.Time, label string, ok bool) {
	for _, t := range m.Targets {
		if t.LastGoodAt != nil && (!ok || t.LastGoodAt.After(at)) {
			at, label, ok = *t.LastGoodAt, headName(t.Target), true
		}
	}
	return at, label, ok
}

// kpis are the four tiles: Good nights, Data protected, Last good backup, Email.
func kpis(m Model) []KPI {
	good, total := 0, 0
	var per []string
	for _, t := range m.Targets {
		good += t.NightsGood
		total += t.NightsTotal
		if t.NightsTotal == 0 {
			per = append(per, headName(t.Target)+" none due")
		} else {
			per = append(per, fmt.Sprintf("%s %s", headName(t.Target), goodNightsText(t)))
		}
	}
	nights := KPI{Label: "Good nights", Value: strconv.Itoa(good), Unit: fmt.Sprintf("of %d", total), Note: strings.Join(per, ", ")}
	if total == 0 {
		nights.Value, nights.Unit = "None", "due"
		if len(m.Targets) == 0 {
			nights.Note = "No destination is turned on"
		}
	}

	data := KPI{Label: "Data protected", Value: "None", Unit: "yet", Note: "No good backup yet"}
	if p, ok := dataProtected(m); ok {
		note := "About " + thousands(p.Files) + " files, " + p.Years
		if p.Bytes != nil {
			size := sizeText(p.Bytes)
			if i := strings.IndexByte(size, ' '); i > 0 {
				data.Value, data.Unit = size[:i], size[i+1:]
			}
			data.Note = note
		} else {
			data.Value, data.Unit, data.Note = thousands(p.Files), "files", p.Years+", size not known"
		}
	}

	last := KPI{Label: "Last good backup", Value: "Never", Note: "No good backup yet"}
	if at, label, ok := newestGood(m); ok {
		loc := buildinfo.IST()
		a := at.In(loc)
		last.Value = a.Format("2 Jan")
		if !m.GeneratedAt.IsZero() && a.Year() != m.GeneratedAt.In(loc).Year() {
			last.Value = a.Format("2 Jan 2006")
		}
		last.Unit, last.Note = a.Format("15:04"), label
	}

	mail := KPI{Label: "Email", Value: "None", Unit: "failed", Note: countText(m.Mail.Sent, "email", "emails") + " sent in this period"}
	if m.Mail.Failed > 0 {
		mail.Value = strconv.Itoa(m.Mail.Failed)
	}
	return []KPI{nights, data, last, mail}
}

// mailSummary is the line of the Email section: the model's line, then how many were sent.
func mailSummary(m Model) string {
	if m.Mail.Failed > 0 {
		return m.Mail.Text
	}
	return m.Mail.Text + " " + countText(m.Mail.Sent, "email", "emails") + " sent."
}

// madeAt is "Made 14 Dec 2026 08:00 on mainserver".
func madeAt(m Model) string {
	s := "Made " + htmlTime(m.GeneratedAt)
	if u, ok := dashboardURL(m.DashboardURL); ok && u.Hostname() != "" {
		s += " on " + u.Hostname()
	}
	return s
}

// periodTitle is the second line of the header: "7 Dec to 13 Dec 2026" or "November 2026".
func periodTitle(m Model) string {
	if m.Kind == KindMonthly {
		return m.Period.Start.In(buildinfo.IST()).Format("January 2006")
	}
	return m.Period.Label()
}

// openDecisionHead is the bold line of a problem in the open-problem box. It follows the kind of the problem: a
// decision prompt says "Decide on the dashboard"; an action problem says its first What To Do step; a warning
// (or a problem with no known steps) says "Look at the dashboard".
func openDecisionHead(o OpenItem) string {
	f, ok := faults.Lookup(o.Code)
	if !ok {
		return "Decide on the dashboard"
	}
	switch {
	case f.Kind == faults.KindWarning:
		return "Look at the dashboard"
	case f.Class == "blocked" || f.Class == "final":
		return "Decide on the dashboard"
	}
	steps := faults.Render(o.Code, map[string]string{"target": o.Target, "fy": o.FY}).Steps
	if len(steps) > 0 && steps[0] != "" && !strings.ContainsAny(steps[0], "{}") {
		return steps[0]
	}
	return "Look at the dashboard"
}

// openLines is one open problem as two parts: the bold line and the text under it. A decision starts with
// the line of openDecisionHead.
func openLines(o OpenItem, decision bool) (head, body string) {
	body = o.Title
	if o.Code != "" {
		body += " (" + o.Code + ")."
	} else {
		body += "."
	}
	var where []string
	if o.Target != "" {
		where = append(where, headName(o.Target))
	}
	if o.FY != "" {
		where = append(where, o.FY)
	}
	where = append(where, "open since "+htmlTime(o.Since))
	body += " " + strings.Join(where, ", ") + "."
	if decision {
		return openDecisionHead(o), body
	}
	return o.Title, strings.TrimPrefix(body, o.Title)
}

// exceptionDest is "NAS, FY26-27".
func exceptionDest(e Exception) string {
	s := faults.TargetPhrase(e.Target)
	switch e.Target {
	case "nas":
		s = "NAS"
	case "cloud":
		s = "Cloud"
	}
	if e.FY != "" {
		s += ", " + e.FY
	}
	return s
}

// exceptionProblem is "Some files were in use (NAS-03)", or "-" when the row has neither title nor code.
func exceptionProblem(e Exception) string {
	s := e.Title
	if e.Code != "" {
		if s != "" {
			s += " (" + e.Code + ")"
		} else {
			s = e.Code
		}
	}
	if s == "" {
		return "-"
	}
	return s
}

// peopleRows is the "Who Did What" rows to draw and the number folded into "and N more". The monthly report
// shows at most 8 rows.
func peopleRows(m Model) ([]PersonAction, int) {
	rows, more := m.People, m.PeopleMore
	if m.Kind == KindMonthly && len(rows) > 8 {
		more += len(rows) - 8
		rows = rows[:8]
	}
	return rows, more
}

// peopleMoreText is "and 4 more. Full list: Audit Trail in the dashboard."
func peopleMoreText(n int) string {
	return fmt.Sprintf("and %d more. Full list: Audit Trail in the dashboard.", n)
}

// checkRow is one row of the Weekly Checks table: one row per year of the
// last full check of each destination; a destination with none has one row without a check.
type checkRow struct {
	Target string
	Check  *CheckLine
}

func checkRows(m Model) []checkRow {
	var out []checkRow
	for _, t := range m.Targets {
		if len(t.LastChecks) == 0 {
			out = append(out, checkRow{Target: t.Target})
			continue
		}
		cs := append([]CheckLine(nil), t.LastChecks...)
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].FY < cs[j].FY })
		for i := range cs {
			out = append(out, checkRow{Target: t.Target, Check: &cs[i]})
		}
	}
	return out
}
