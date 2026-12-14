//go:build sim

// Package timeline writes the per-night timeline of docs/SIMULATION.md section 5 (inputs, the flow trace
// and observed outputs merged by lab time into one Markdown table per lab night) and the
// expected-against-actual report of docs/HARNESS.md section 7.0. The "expected" side comes from the rule
// table in H4; this package builds the structure and fills the "actual" side.
package timeline

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/journal"
	"aam/internal/sim/trace"
)

// Columns.
const (
	Input  = 0 // what the world did (journal: staff, harness actors, operator)
	Inside = 1 // flow trace
	Output = 2 // what was observed (wake packets, shutdown calls, mails, NAS state, snapshots...)
)

// Entry is one cell of the timeline.
type Entry struct {
	T    time.Time // lab time
	Col  int
	Text string
	Seq  int // tie-break inside one column
}

// Observed is one observed output, as the actors log it.
type Observed struct {
	T     time.Time `json:"t"` // lab time
	Real  time.Time `json:"real"`
	Actor string    `json:"actor"`
	Text  string    `json:"text"`
}

// Merge sorts entries by time, then column, then sequence.
func Merge(parts ...[]Entry) []Entry {
	var all []Entry
	for _, p := range parts {
		all = append(all, p...)
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if !a.T.Equal(b.T) {
			return a.T.Before(b.T)
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return a.Seq < b.Seq
	})
	return all
}

// NightBounds returns the lab night of lab day d (day d 12:00 to day d+1 12:00, Indian time).
func NightBounds(day time.Time) (time.Time, time.Time) {
	l := day.In(buildinfo.IST())
	s := time.Date(l.Year(), l.Month(), l.Day(), 12, 0, 0, 0, buildinfo.IST())
	return s, s.Add(24 * time.Hour)
}

// MailBounds returns the window of mails that belong to the row of lab night n: from the morning
// judgment before it (day n at judgeAt; for night 1, from the lane's start) to the morning judgment after
// it (day n+1 at judgeAt). The windows of consecutive rows meet, so every mail is in exactly one row.
// NightBounds is not used for mails: a mail held overnight and sent after the morning judgment (L00d,
// RUN-04 at 07:30:04) fell between night 2's and night 3's windows.
func MailBounds(day time.Time, n int, judgeAt time.Duration) (time.Time, time.Time) {
	l := day.In(buildinfo.IST())
	mid := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, buildinfo.IST())
	from := mid.Add(judgeAt)
	if n <= 1 {
		from = time.Time{}
	}
	return from, mid.AddDate(0, 0, 1).Add(judgeAt)
}

// Between returns the entries with from <= T < to.
func Between(es []Entry, from, to time.Time) []Entry {
	var out []Entry
	for _, e := range es {
		if !e.T.Before(from) && e.T.Before(to) {
			out = append(out, e)
		}
	}
	return out
}

// ordinary staff file work is summarised per hour; everything else is listed one by one.
func ordinary(r journal.Rec) bool {
	if !strings.HasPrefix(r.Actor, "staff") && r.Actor != "office" {
		return false
	}
	switch r.Op {
	case journal.OpWrite, journal.OpDelete, journal.OpRename, journal.OpMkdir, journal.OpDone:
		return true
	}
	return false
}

// FromJournal turns journal records into input entries. Ordinary staff file actions are summarised per
// lab hour ("staff: 12 writes, 2 renames"); locks, denies, notes and every non-staff actor's record are
// listed one by one, with operator actions marked as human actions.
func FromJournal(recs []journal.Rec) []Entry {
	var out []Entry
	counts := map[time.Time]map[string]int{}
	for i, r := range recs {
		if r.Op == journal.OpDone {
			continue
		}
		if ordinary(r) {
			l := r.T.In(buildinfo.IST())
			h := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), 0, 0, 0, buildinfo.IST())
			if counts[h] == nil {
				counts[h] = map[string]int{}
			}
			k := r.Op
			if r.Op == journal.OpWrite {
				k = "write:" + r.Kind
			}
			counts[h][k]++
			continue
		}
		var text string
		switch r.Op {
		case journal.OpLock:
			text = fmt.Sprintf("%s holds `%s` open (%s)", r.Actor, short(r.Path), r.Kind)
		case journal.OpUnlock:
			text = fmt.Sprintf("%s releases `%s`", r.Actor, short(r.Path))
		case journal.OpDeny:
			text = fmt.Sprintf("%s denies read on `%s`", r.Actor, short(r.Path))
		case journal.OpAllow:
			text = fmt.Sprintf("%s restores read on `%s`", r.Actor, short(r.Path))
		case journal.OpNote:
			if strings.HasPrefix(r.Note, "day ") && r.Actor == "office" {
				continue
			}
			text = r.Actor + ": " + r.Note
			if strings.HasPrefix(r.Actor, "operator") {
				text = "HUMAN ACTION " + text
			}
		default:
			text = fmt.Sprintf("%s %s `%s`", r.Actor, r.Op, short(r.Path))
		}
		if r.Err != "" {
			text += " (failed: " + r.Err + ")"
		}
		out = append(out, Entry{T: r.T, Col: Input, Text: text, Seq: i})
	}
	for h, c := range counts {
		var parts []string
		for _, k := range sortedKeys(c) {
			parts = append(parts, fmt.Sprintf("%d %s", c[k], k))
		}
		out = append(out, Entry{T: h, Col: Input, Text: "staff (hour): " + strings.Join(parts, ", ")})
	}
	return out
}

func short(p string) string {
	if len(p) <= 60 {
		return p
	}
	return "…/" + path.Base(p)
}

func sortedKeys(m map[string]int) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

// FromTrace turns trace records into "inside" entries. toLab converts the program's time to lab time
// (the clock may be skewed); nil keeps the program's time.
func FromTrace(recs []trace.Rec, toLab func(time.Time) time.Time) []Entry {
	var out []Entry
	for i, r := range recs {
		t := r.TS
		if toLab != nil {
			t = toLab(t)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s %s", r.Step, r.Edge)
		if r.Target != "" {
			fmt.Fprintf(&b, " %s", r.Target)
		}
		if r.FY != "" {
			fmt.Fprintf(&b, " %s", r.FY)
		}
		if r.Outcome != "" {
			fmt.Fprintf(&b, ": %s", r.Outcome)
		}
		if r.Reason != "" {
			fmt.Fprintf(&b, " (%s)", r.Reason)
		}
		if len(r.Data) > 0 && len(r.Data) <= 160 {
			fmt.Fprintf(&b, " %s", r.Data)
		}
		out = append(out, Entry{T: t, Col: Inside, Text: b.String(), Seq: i})
	}
	return out
}

// FromObserved turns observed outputs into entries.
func FromObserved(obs []Observed) []Entry {
	out := make([]Entry, 0, len(obs))
	for i, o := range obs {
		out = append(out, Entry{T: o.T, Col: Output, Text: o.Actor + ": " + o.Text, Seq: i})
	}
	return out
}

func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(s)
}

// Markdown renders one night's entries as the section 5 table. Entries at the same minute in different
// columns share a row where they can.
func Markdown(title string, es []Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", title)
	if len(es) == 0 {
		b.WriteString("Nothing recorded.\n")
		return b.String()
	}
	b.WriteString("| Time | Input (what the world did) | Inside (flow trace) | Output (what was observed) |\n|---|---|---|---|\n")
	type row struct {
		t    string
		cols [3][]string
	}
	var rows []row
	for _, e := range es {
		ts := e.T.In(buildinfo.IST()).Format("01-02 15:04:05")
		if n := len(rows); n > 0 && rows[n-1].t == ts {
			rows[n-1].cols[e.Col] = append(rows[n-1].cols[e.Col], cell(e.Text))
			continue
		}
		var r row
		r.t = ts
		r.cols[e.Col] = []string{cell(e.Text)}
		rows = append(rows, r)
	}
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.t, strings.Join(r.cols[0], "<br>"), strings.Join(r.cols[1], "<br>"), strings.Join(r.cols[2], "<br>"))
	}
	return b.String()
}
