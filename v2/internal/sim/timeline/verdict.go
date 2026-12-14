//go:build sim

package timeline

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"aam/internal/sim/trace"
)

// The per-day verdict of a long lane (L20): mails expected against mails sent, by code, and statuses
// expected against the passes seen in the trace. Expectations come from the scenario ([[expectations]],
// which cite the documents); a day with none is a normal day: every pass ok on each destination that runs,
// and only the reports the calendar calls for (weekly on Monday, monthly on the 1st, 08:00).

var subjectRe = regexp.MustCompile(`^\[AAM Backup ([A-Z]+)\] .*? - (.*)$`)

// MailLabel turns a mail subject into its label: "report:weekly", "report:monthly", the fault code of an
// alert ("AAM-NAS-01"), "RESOLVED:<code>" for a resolved mail; the title itself when the code is unknown.
// titles maps a fault title to its code (from the product's fault catalogue, which is data).
func MailLabel(subject string, titles map[string]string) string {
	m := subjectRe.FindStringSubmatch(strings.TrimSpace(subject))
	if m == nil {
		return "?" + subject
	}
	tag, title := m[1], strings.TrimSpace(m[2])
	if tag == "REPORT" {
		switch {
		case strings.Contains(title, "Weekly backup report"):
			return "report:weekly"
		case strings.Contains(title, "Monthly backup report"):
			return "report:monthly"
		}
		return "report:?"
	}
	if tag == "RESOLVED" {
		// 2.1.1: the subject of a RESOLVED mail says "Fixed: <title>" (notify.composeAlertMail).
		title = strings.TrimPrefix(title, "Fixed: ")
	}
	code, ok := titles[title]
	if !ok {
		code = "title:" + title
	}
	if tag == "RESOLVED" {
		return "RESOLVED:" + code
	}
	return code
}

// ReportsDue returns the report labels the calendar calls for in a day row: the row of lab day d holds the
// mails from day d's morning judgment to the next one, and the reports go at 08:00.
func ReportsDue(d time.Time) []string {
	var out []string
	if d.Weekday() == time.Monday {
		out = append(out, "report:weekly")
	}
	if d.Day() == 1 {
		out = append(out, "report:monthly")
	}
	return out
}

// ExpectedMails builds the expected label list of a day: the reports due, plus the scenario's list. A
// scenario entry "-report:weekly" removes a due report (the program was off at 08:00); "?" means the
// day's mail is not judged.
func ExpectedMails(due, scenario []string) (labels []string, judged bool) {
	judged = true
	out := append([]string(nil), due...)
	for _, s := range scenario {
		switch {
		case s == "?":
			judged = false
		case strings.HasPrefix(s, "-"):
			for i, x := range out {
				if x == s[1:] {
					out = append(out[:i], out[i+1:]...)
					break
				}
			}
		default:
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, judged
}

// CompareMails compares two label lists as multisets: "match", or "diff: missing [...] extra [...]".
func CompareMails(expected, actual []string) string {
	cnt := map[string]int{}
	for _, e := range expected {
		cnt[e]++
	}
	for _, a := range actual {
		cnt[a]--
	}
	var missing, extra []string
	for k, n := range cnt {
		for ; n > 0; n-- {
			missing = append(missing, k)
		}
		for ; n < 0; n++ {
			extra = append(extra, k)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return "match"
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return fmt.Sprintf("diff: missing %v extra %v", missing, extra)
}

// StepDurations sums, per occurrence, the program time between each step's start and end records
// ("nas@2026-12-05T23:00 S1 0s S6 12s S7 41s total 1m3s"), so the product's own work can be told from the
// harness's waiting.
func StepDurations(recs []trace.Rec) []string {
	type key struct{ occ, step string }
	start := map[key]time.Time{}
	dur := map[string]map[string]time.Duration{}
	first, last := map[string]time.Time{}, map[string]time.Time{}
	var occs []string
	for _, r := range recs {
		if r.Occ == "" {
			continue
		}
		if _, ok := dur[r.Occ]; !ok {
			dur[r.Occ] = map[string]time.Duration{}
			occs = append(occs, r.Occ)
			first[r.Occ] = r.TS
		}
		if r.TS.After(last[r.Occ]) {
			last[r.Occ] = r.TS
		}
		k := key{r.Occ, r.Step}
		switch r.Edge {
		case trace.Start:
			start[k] = r.TS
		case trace.End:
			if s, ok := start[k]; ok {
				dur[r.Occ][r.Step] += r.TS.Sub(s)
				delete(start, k)
			}
		}
	}
	var out []string
	for _, o := range occs {
		var steps []string
		for s := range dur[o] {
			steps = append(steps, s)
		}
		sort.Strings(steps)
		parts := []string{o}
		for _, s := range steps {
			if d := dur[o][s]; d >= time.Second {
				parts = append(parts, fmt.Sprintf("%s %v", s, d.Round(time.Second)))
			}
		}
		parts = append(parts, fmt.Sprintf("total %v", last[o].Sub(first[o]).Round(time.Second)))
		out = append(out, strings.Join(parts, " "))
	}
	return out
}

// DayTable renders the compact day table of a long lane: one line per lab day, easy to scan.
func DayTable(r *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: day table\n\n", r.Lane)
	b.WriteString("One line per lab day (the night of that day, judged the next morning). Verdict: DAY OK when the files match at both destinations, the statuses are as expected and the mails are exactly the expected set; otherwise DAY DIFF and the cells say what differs. DAY INVALID when the harness did not observe what it planned (an event failed or did not fire, a product timer skipped, a clock seam, a judge below its floor): such a day is no evidence either way. Details per day: `day-NN.json`, `night-NN.md`, `report.md`.\n\n")
	fmt.Fprintf(&b, "**Lane summary:** %s.\n\n", r.Summary())
	b.WriteString("| Day | Date | Verdict | Staff | Events | NAS | Cloud | Mails sent | Mails expected | Mail verdict | Health | Real min |\n|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, row := range r.Rows {
		dest := map[string]string{}
		for _, t := range row.Targets {
			st := strings.Join(t.Statuses, ", ")
			if st == "" {
				st = "no run"
			}
			dest[t.Name] = fmt.Sprintf("%s; judge %s; status %s", st, t.Judge, row.StatusVerdict[t.Name])
			if t.Skipped != "" {
				dest[t.Name] += "; skipped named " + t.Skipped
			}
		}
		verdict := row.Verdict
		if row.Years != "" {
			verdict += "; years " + row.Years
		}
		d, _ := time.Parse("2006-01-02", row.Date)
		ev := strings.Join(row.Events, "; ")
		if len(ev) > 400 {
			ev = ev[:400] + "..."
		}
		fmt.Fprintf(&b, "| %d | %s %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %.1f |\n", row.Day, row.Date, d.Weekday().String()[:3],
			cell(verdict), cell(fmt.Sprintf("+%d ~%d -%d", row.Staff.Added, row.Staff.Changed, row.Staff.Deleted)), cell(ev),
			cell(dest["nas"]), cell(dest["cloud"]), cell(strings.Join(row.MailLabels, ", ")), cell(strings.Join(row.MailsExpected, ", ")),
			cell(row.MailVerdict), cell(row.Health), row.RealMin)
	}
	return b.String()
}

// / CompareStatus judges one destination's night against an expectation. The statuses are the product's own
// run rows of the night, read through the store (audit F4): "<fy> <STATUS> <fault code or -> <reason or ->",
// for example "FY26-27 SUCCESS - -", "FY26-27 FAILED AAM-NAS-01 port_closed", "FY26-27 MISSED AAM-RUN-03 budget".
// The trace form of earlier versions ("FY26-27 ok", "S5 fail reason") is read the same way.
//
//	"ok" (the default)   at least one row ran, and every row is SUCCESS (nothing to do is a SUCCESS)
//	"none"               no row ran (a MISSED row, the product's record of a night it could not run, is no run)
//	"fail"               at least one row ran and did not end SUCCESS
//	"any" or "?"         the outcome is not judged, but a night on which no row ran (none, or MISSED only) is a difference (F5)
//	anything else        words that must all appear in one row: a status (SKIPPED_FILES, FAILED, MISSED), a
//	                     fault code (AAM-NAS-01), a reason (budget), or several ("MISSED budget")
func CompareStatus(expected string, statuses []string) string {
	if expected == "" {
		expected = "ok"
	}
	allOK, ran := true, 0
	for _, s := range statuses {
		f := strings.Fields(s)
		good := len(f) >= 2 && (f[1] == "ok" || f[1] == "SUCCESS" || (f[1] == "skip" && len(f) >= 3 && f[2] == "nothing_to_do"))
		if !good {
			allOK = false
		}
		if len(f) >= 2 && f[1] != "MISSED" && (strings.HasPrefix(f[0], "FY") || f[0] == "-" || !good) {
			ran++
		}
	}
	got := strings.Join(statuses, "; ")
	switch expected {
	case "any", "?":
		if ran == 0 {
			return "diff: expected a run (outcome not judged), no row ran: " + got
		}
		return "not judged"
	case "ok":
		if ran > 0 && allOK {
			return "match"
		}
		if len(statuses) == 0 {
			return "diff: expected ok passes, none ran"
		}
		return "diff: expected all SUCCESS, got " + got
	case "none":
		if ran == 0 {
			return "match"
		}
		return "diff: expected no pass, got " + got
	case "fail":
		if ran > 0 && !allOK {
			return "match"
		}
		return "diff: expected a failure, got " + got
	}
	words := strings.Fields(expected)
	for _, s := range statuses {
		all := true
		for _, w := range words {
			all = all && strings.Contains(s, w)
		}
		if all {
			return "match"
		}
	}
	return fmt.Sprintf("diff: expected %q in %v", expected, statuses)
}

// DayVerdict is the day's verdict. invalid are the lines that make the day invalid evidence whatever the
// product did, each "<kind>: <detail>" (harness timing, event, clock seam, judge floor, run rows). With any,
// the day is DAY INVALID and the product's own verdict is kept in the text: a harness that did not observe
// what it planned never reports OK (audit F1).
func DayVerdict(productOK bool, invalid []string) string {
	v := "DAY DIFF"
	if productOK {
		v = "DAY OK"
	}
	if len(invalid) == 0 {
		return v
	}
	count := map[string]int{}
	var kinds []string
	for _, l := range invalid {
		k := l
		if i := strings.Index(l, ":"); i > 0 {
			k = l[:i]
		}
		if count[k] == 0 {
			kinds = append(kinds, k)
		}
		count[k]++
	}
	var parts []string
	for _, k := range kinds {
		parts = append(parts, fmt.Sprintf("%s: %d", k, count[k]))
	}
	return fmt.Sprintf("DAY INVALID (%s; product verdict would be %s)", strings.Join(parts, ", "), v)
}

// CompareMailsLate is CompareMails with labels that may come late. A scenario entry "~X" expects X in this row
// or in the next one: the product sends some mails at its next own action (a watchdog pass, a retry after a
// mail outage), which in a time-lapse can fall either side of the morning judgment. late are this row's "~"
// labels; carried are the ones the previous row did not see. A carried label that is not here either is
// missing; a late label that is not here is returned in carry for the next row.
func CompareMailsLate(expected, late, carried, actual []string) (verdict string, carry []string) {
	left := map[string]int{}
	for _, a := range actual {
		left[a]++
	}
	take := func(l string) bool {
		if left[l] > 0 {
			left[l]--
			return true
		}
		return false
	}
	var missing []string
	for _, e := range expected {
		if !take(e) {
			missing = append(missing, e)
		}
	}
	for _, e := range carried {
		if !take(e) {
			missing = append(missing, e+" (late from the row before)")
		}
	}
	for _, e := range late {
		if !take(e) {
			carry = append(carry, e)
		}
	}
	var extra []string
	for k, n := range left {
		for ; n > 0; n-- {
			extra = append(extra, k)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		if len(carry) > 0 {
			return fmt.Sprintf("match (expected in the next row: %v)", carry), carry
		}
		return "match", nil
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return fmt.Sprintf("diff: missing %v extra %v", missing, extra), carry
}

// JudgeMails is the day's mail verdict under the owner's rule of 2026-12-04 ("duplicate mails are okay; make
// sure the core backup works"; P8, P230): only a MISSING alert mail (a fault code, AAM-...) makes the day a
// difference, and only once it is a row late: an alert expected in this row may come in the next one (the product
// mails at its next own action). Everything else is a note on a matching day: an extra or duplicate mail, a
// missing RESOLVED or report mail. expected are this row's plain labels, late its "~" labels, carried the labels
// the row before still waits for. It returns "match", "match (notes: ...)" or "diff: missing alert ...
// (notes: ...)", and the labels the next row must still see.
func JudgeMails(expected, late, carried, actual []string) (verdict string, carry []string) {
	isAlert := func(l string) bool { return strings.HasPrefix(l, "AAM-") }
	left := map[string]int{}
	for _, a := range actual {
		left[a]++
	}
	take := func(l string) bool {
		if left[l] > 0 {
			left[l]--
			return true
		}
		return false
	}
	var missingAlert, notes []string
	// The row before's labels first: they are the oldest.
	for _, e := range carried {
		if take(e) {
			continue
		}
		if isAlert(e) {
			missingAlert = append(missingAlert, e+" (expected a row ago)")
		} else {
			notes = append(notes, "missing "+e+" (expected a row ago)")
		}
	}
	for _, e := range expected {
		switch {
		case take(e):
		case isAlert(e):
			carry = append(carry, e)
		default:
			notes = append(notes, "missing "+e)
		}
	}
	for _, e := range late {
		if !take(e) {
			carry = append(carry, e)
		}
	}
	var extra []string
	for k, n := range left {
		for ; n > 0; n-- {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		notes = append(notes, fmt.Sprintf("extra %v", extra))
	}
	if len(carry) > 0 {
		notes = append(notes, fmt.Sprintf("expected in the next row: %v", carry))
	}
	tail := ""
	if len(notes) > 0 {
		tail = " (notes: " + strings.Join(notes, "; ") + ")"
	}
	if len(missingAlert) > 0 {
		sort.Strings(missingAlert)
		return fmt.Sprintf("diff: missing alert %v%s", missingAlert, tail), carry
	}
	return "match" + tail, carry
}

// UnjudgedRow is the mail verdict of a row whose mails are not judged ("?"): alerts carried from the row before
// are still due (P8: someone must know), so one that is still missing is a difference; otherwise not judged.
func UnjudgedRow(carried, actual []string) string {
	if v, _ := JudgeMails(nil, nil, carried, actual); strings.HasPrefix(v, "diff") {
		return v + " (row not judged: ?)"
	}
	return "not judged (scenario: ?)"
}

// LaneEnd closes the lane's last row: alerts it still carries for a next row that will not come are missing.
func LaneEnd(verdict string, carry []string) string {
	if v, _ := JudgeMails(nil, nil, carry, nil); strings.HasPrefix(v, "diff") {
		return v + " (at the lane's last row; the row: " + verdict + ")"
	}
	return verdict
}

// SplitLate separates "~X" entries (X may come in this row or the next) from the plain labels.
func SplitLate(labels []string) (plain, late []string) {
	for _, l := range labels {
		if strings.HasPrefix(l, "~") {
			late = append(late, l[1:])
		} else {
			plain = append(plain, l)
		}
	}
	return plain, late
}
