//go:build sim

package timeline

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/journal"
)

// StaffCounts are the "What staff did" column of HARNESS.md section 7.0.
type StaffCounts struct {
	Added, Changed, Renamed, Deleted, LeftOpen, Locked, Denied int
}

func (c StaffCounts) String() string {
	return fmt.Sprintf("added %d, changed %d, renamed %d, deleted %d, left open %d, locked %d, denied %d",
		c.Added, c.Changed, c.Renamed, c.Deleted, c.LeftOpen, c.Locked, c.Denied)
}

// CountStaff counts the staff actions with from <= T < to. Only completed actions count (an intent whose
// done record carries an error is not counted).
func CountStaff(recs []journal.Rec, from, to time.Time) StaffCounts {
	failed := map[int64]bool{}
	for _, r := range recs {
		if r.Op == journal.OpDone && r.Err != "" {
			failed[r.Ref] = true
		}
	}
	var c StaffCounts
	for _, r := range recs {
		if r.T.Before(from) || !r.T.Before(to) || failed[r.Seq] {
			continue
		}
		if !strings.HasPrefix(r.Actor, "staff") && r.Actor != "office" {
			continue
		}
		switch r.Op {
		case journal.OpWrite:
			switch r.Kind {
			case "create", "copy", "zip":
				c.Added++
			case "save", "inplace", "mmap", "rewrite":
				c.Changed++
			}
		case journal.OpRename:
			c.Renamed++
		case journal.OpDelete:
			c.Deleted++
		case journal.OpLock:
			if r.Kind == journal.LockShareRead {
				c.LeftOpen++
			} else {
				c.Locked++
			}
		case journal.OpDeny:
			c.Denied++
		}
	}
	return c
}

// Target is the actual result of one destination on one lab night.
type Target struct {
	Name     string   `json:"name"`     // nas, cloud
	Statuses []string `json:"statuses"` // per pass: "FY26-27 ok", from the trace (S7f ends) or the stand-in
	Judge    string   `json:"judge"`    // "pass", "fail: ...", "not judged: ..."
	Files    int      `json:"files"`    // files at the destination
	// Skipped: on a night expected SKIPPED_FILES, whether the product named every file the journal shows
	// locked across the run (CompareSkipped, P70): "match" or "diff: ..."; "" when not checked.
	Skipped string `json:"skipped,omitempty"`
}

// DayRow is one row of the expected-against-actual table.
type DayRow struct {
	Day      int         `json:"day"`
	Date     string      `json:"date"`
	Staff    StaffCounts `json:"staff"`
	Events   []string    `json:"events"`   // faults and operator actions that day (operator marked HUMAN)
	Expected []string    `json:"expected"` // H4: from the rule table and the scenario's expectations
	Targets  []Target    `json:"targets"`
	Mails    []string    `json:"mails"` // subjects of mails kept that day
	Trace    []string    `json:"trace"` // trace check findings
	Notes    []string    `json:"notes"` // anything else the controller saw (actor errors, not implemented)
	Judge    string      `json:"judge"` // overall: match, or the differences
	Timeline string      `json:"timeline"`

	// The per-day verdict of a long lane (verdict.go).
	MailLabels    []string          `json:"mail_labels,omitempty"`    // the mails sent, by code
	MailsExpected []string          `json:"mails_expected,omitempty"` // the mails the day calls for
	MailVerdict   string            `json:"mail_verdict,omitempty"`   // match, diff: ..., not judged
	StatusVerdict map[string]string `json:"status_verdict,omitempty"` // per destination
	Years         string            `json:"years,omitempty"`          // the year-state oracle (CompareYears, F9)
	Steps         []string          `json:"steps,omitempty"`          // per occurrence: S-step durations (program work)
	Verdict       string            `json:"verdict,omitempty"`        // DAY OK or DAY DIFF (files, statuses, mails)
	Health        string            `json:"health,omitempty"`         // the overseer's line
	RealMin       float64           `json:"real_min,omitempty"`       // real minutes this lab day took
	Boundary      string            `json:"boundary,omitempty"`       // chunk start, retry, holds in the day
	// Invalid are the lines that make the day invalid evidence, each "<kind>: <detail>" (DayVerdict): harness
	// timing (audit F2: a job row late because the time-lapse skipped a product timer), event (F1: an event
	// that failed, did not fire, or whose effect did not happen), clock seam (F3), judge floor (F7), run rows
	// (the product's rows could not be read). Any line makes the day DAY INVALID: it says nothing about the
	// product. (Before F1 this list held the timing lines only, as "timing".)
	Invalid []string `json:"invalid,omitempty"`
}

// Summary counts the lane's days (audit F8): OK, DIFF, INVALID, and the days on which something was not
// judged (mail "?", a status "any", a destination not judged), with the reasons.
func (r *Report) Summary() string {
	var ok, diff, inv, other, nj int
	why := map[string]int{}
	for _, row := range r.Rows {
		switch {
		case strings.HasPrefix(row.Verdict, "DAY OK"):
			ok++
		case strings.HasPrefix(row.Verdict, "DAY DIFF"):
			diff++
		case strings.HasPrefix(row.Verdict, "DAY INVALID"):
			inv++
		default:
			other++
		}
		var reasons []string
		if strings.HasPrefix(row.MailVerdict, "not judged") {
			reasons = append(reasons, "mail")
		}
		for _, t := range row.Targets {
			if strings.HasPrefix(row.StatusVerdict[t.Name], "not judged") {
				reasons = append(reasons, t.Name+" status")
			}
			if !strings.HasPrefix(t.Judge, "pass") && !strings.HasPrefix(t.Judge, "fail") && !strings.HasPrefix(t.Judge, "error") && !strings.HasPrefix(t.Judge, "invalid") {
				reasons = append(reasons, t.Name+" files")
			}
		}
		if len(reasons) > 0 {
			nj++
		}
		for _, w := range reasons {
			why[w]++
		}
	}
	var parts []string
	for _, k := range sortedKeys(why) {
		parts = append(parts, fmt.Sprintf("%s %d", k, why[k]))
	}
	s := fmt.Sprintf("days %d: OK %d, DIFF %d, INVALID %d", len(r.Rows), ok, diff, inv)
	if other > 0 {
		s += fmt.Sprintf(", no verdict %d", other)
	}
	s += fmt.Sprintf("; days with something not judged %d", nj)
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s
}

// Difference is one line below the table.
type Difference struct {
	Day  int       `json:"day"`
	T    time.Time `json:"t"`
	What string    `json:"what"`
	Ref  string    `json:"ref"` // file, mail or log line
}

// Report is the expected-against-actual report of a lane.
type Report struct {
	Lane        string       `json:"lane"`
	Scenario    string       `json:"scenario"`
	Mode        string       `json:"mode"` // "dry (no product)", "product"
	Started     time.Time    `json:"started"`
	Rows        []DayRow     `json:"rows"`
	Differences []Difference `json:"differences"`
	Notes       []string     `json:"notes"`
}

// Upsert replaces the row of the same day or adds it, keeping rows in day order.
func (r *Report) Upsert(row DayRow) {
	for i := range r.Rows {
		if r.Rows[i].Day == row.Day {
			r.Rows[i] = row
			return
		}
	}
	r.Rows = append(r.Rows, row)
	sort.Slice(r.Rows, func(i, j int) bool { return r.Rows[i].Day < r.Rows[j].Day })
}

// Markdown renders the report.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: expected against actual\n\n", r.Lane)
	fmt.Fprintf(&b, "Scenario `%s`. Mode: %s. Started %s (real time).\n\n", r.Scenario, r.Mode, buildinfo.TS(r.Started))
	fmt.Fprintf(&b, "**Lane summary:** %s.\n\n", r.Summary())
	b.WriteString("The Expected column is filled from H4 (rule table and scenario expectations); until then it shows the scenario's notes.\n\n")
	b.WriteString("| Day, date | What staff did | Events | Expected | Actual | Judge |\n|---|---|---|---|---|---|\n")
	for _, row := range r.Rows {
		var act []string
		for _, t := range row.Targets {
			st := strings.Join(t.Statuses, ", ")
			if st == "" {
				st = "no run seen"
			}
			act = append(act, fmt.Sprintf("**%s**: %s; files %d; judge %s", t.Name, st, t.Files, t.Judge))
		}
		if len(row.Mails) > 0 {
			act = append(act, fmt.Sprintf("mails: %s", strings.Join(row.Mails, "; ")))
		} else {
			act = append(act, "mails: none")
		}
		if len(row.Trace) > 0 {
			act = append(act, fmt.Sprintf("trace: %d findings", len(row.Trace)))
		}
		exp := strings.Join(row.Expected, "; ")
		if exp == "" {
			exp = "normal night (H4)"
		}
		fmt.Fprintf(&b, "| %d, %s | %s | %s | %s | %s | %s |\n", row.Day, row.Date, cell(row.Staff.String()),
			cell(strings.Join(row.Events, "; ")), cell(exp), strings.Join(mapCells(act), "<br>"), cell(row.Judge))
	}
	b.WriteString("\n## Differences\n\n")
	if len(r.Differences) == 0 {
		b.WriteString("None recorded.\n")
	}
	for _, d := range r.Differences {
		fmt.Fprintf(&b, "- Day %d, %s: %s (%s)\n", d.Day, buildinfo.TS(d.T), d.What, d.Ref)
	}
	if len(r.Notes) > 0 {
		b.WriteString("\n## Notes\n\n")
		for _, n := range r.Notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	for _, row := range r.Rows {
		if len(row.Notes) == 0 && len(row.Trace) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n### Day %d notes\n\n", row.Day)
		for _, n := range row.Trace {
			fmt.Fprintf(&b, "- trace: %s\n", n)
		}
		for _, n := range row.Notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	return b.String()
}

func mapCells(s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = cell(x)
	}
	return out
}

// Save writes the report as JSON (for resume) and Markdown.
func (r *Report) Save(jsonPath, mdPath string) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(jsonPath, b, 0o644); err != nil {
		return err
	}
	return os.WriteFile(mdPath, []byte(r.Markdown()), 0o644)
}

// LoadReport reads a report saved by Save; a missing file is an empty report.
func LoadReport(jsonPath string) (*Report, error) {
	b, err := os.ReadFile(jsonPath)
	if os.IsNotExist(err) {
		return &Report{}, nil
	}
	if err != nil {
		return nil, err
	}
	var r Report
	return &r, json.Unmarshal(b, &r)
}
