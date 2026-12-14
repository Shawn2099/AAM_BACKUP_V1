//go:build livebox

package livebox

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// Tests of oracles_wave2.go (issue #102): report retry rows, the status page rows and the deletion RESOLVED mail.

func w2Str(s string) *string { return &s }

var w2Mon = time.Date(2026, 12, 28, 8, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))

// w2Report is one report row of the occurrence at w2Mon: try 0 is the scheduled row, try n the n-th retry row. Row n-1
// ended one minute after it started; retry n is due 30 minutes after the end of row n-1 and ends a minute later.
func w2Report(id int64, try int, status string, fault *string) store.Run {
	r := store.Run{ID: id, Job: "weekly_report", ScheduledFor: w2Mon, Status: status, FaultCode: fault, Trigger: "scheduled"}
	step := reportRetryGap + time.Minute
	end := w2Mon.Add(time.Minute)
	if try > 0 {
		nb := w2Mon.Add(time.Duration(try-1) * step).Add(time.Minute).Add(reportRetryGap)
		r.Trigger, r.Reason, r.NotBefore = "retry", w2Str("mail"), &nb
		end = nb.Add(time.Minute)
	}
	r.EndedAt = &end
	return r
}

func w2Chain(n int, last string) []store.Run {
	var out []store.Run
	mail := w2Str(faults.CodeMAIL02)
	for i := 0; i < n; i++ {
		st, fc := "FAILED", mail
		if i == n-1 {
			st, fc = last, nil
			if last == "FAILED" {
				fc = mail
			}
		}
		out = append(out, w2Report(int64(i+1), i, st, fc))
	}
	return out
}

func w2End(runs []store.Run) time.Time { return runs[len(runs)-1].EndedAt.Add(time.Hour) }

var w2Plan = []PlannedPass{{Job: "weekly_report", Allowed: []string{"SUCCESS"}}}

// GO-ROWS-05 with retry rows (issue #102): the first try, then up to six retry rows, 30 minutes apart.
func TestW2ReportRetryRows(t *testing.T) {
	cases := []struct {
		name   string
		runs   []store.Run
		now    time.Time
		wantOK bool
		evid   string
	}{
		{"no retry", w2Chain(1, "SUCCESS"), w2Mon.Add(time.Hour), true, ""},
		{"sent on try 2", w2Chain(2, "SUCCESS"), w2Mon.Add(2 * time.Hour), true, ""},
		{"sent on try 6", w2Chain(6, "SUCCESS"), w2Mon.Add(5 * time.Hour), true, ""},
		{"six retry rows after the first try", w2Chain(7, "SUCCESS"), w2Mon.Add(5 * time.Hour), true, ""},
		{"seven retry rows", w2Chain(8, "SUCCESS"), w2Mon.Add(6 * time.Hour), false, "7 retry rows"},
		{"the first try failed and nothing follows", w2Chain(1, "FAILED"), w2Mon.Add(time.Hour), false, "want [SUCCESS]"},
		{"all six tries failed: the report never went out", w2Chain(6, "FAILED"), w2Mon.Add(5 * time.Hour), false, "last row"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, _, _ := matchReportRows("weekly_report", "2026-12-28", w2Plan, c.runs, c.now)
			if c.wantOK && len(v) > 0 {
				t.Fatalf("violations %v", v)
			}
			if !c.wantOK {
				if len(v) == 0 {
					t.Fatalf("no violation")
				}
				if !strings.Contains(strings.Join(v, "\n"), c.evid) {
					t.Fatalf("violations %v lack %q", v, c.evid)
				}
			}
		})
	}
}

// A last row that is a QUEUED retry not yet due is a lane that ended within 2.5 h of a failed report (GO-ROWS-03).
func TestW2ReportQueuedRetryAtLaneEnd(t *testing.T) {
	runs := w2Chain(2, "FAILED")
	runs[1].Status = "QUEUED"
	runs[1].FaultCode = nil
	runs[1].EndedAt = nil // its not_before stays 30 minutes after the first try ended
	due := *runs[1].NotBefore
	if v, _, _ := matchReportRows("weekly_report", "2026-12-28", w2Plan, runs, due.Add(-time.Minute)); len(v) > 0 {
		t.Fatalf("a QUEUED retry that is not due should pass: %v", v)
	}
	// the same row once due is stuck: GO-ROWS-03 flags it, and this matcher no longer excuses it
	if v, _, _ := matchReportRows("weekly_report", "2026-12-28", w2Plan, runs, due.Add(time.Minute)); len(v) == 0 {
		t.Fatalf("a due QUEUED retry should not pass")
	}
}

func TestW2ReportRetryShape(t *testing.T) {
	runs := w2Chain(3, "SUCCESS")
	runs[1].Trigger = "scheduled" // a retry row that is not marked as one
	v, _, _ := matchReportRows("weekly_report", "2026-12-28", w2Plan, runs, w2End(runs))
	if !strings.Contains(strings.Join(v, "\n"), "want retry/mail") {
		t.Fatalf("violations %v", v)
	}
	runs = w2Chain(3, "SUCCESS")
	nb := runs[1].NotBefore.Add(10 * time.Minute)
	runs[1].NotBefore = &nb
	v, _, _ = matchReportRows("weekly_report", "2026-12-28", w2Plan, runs, w2End(runs))
	if !strings.Contains(strings.Join(v, "\n"), "after the failed try") {
		t.Fatalf("violations %v", v)
	}
	runs = w2Chain(3, "SUCCESS")
	runs[0].FaultCode = w2Str(faults.CodeSYS13) // a try that could not build the report is never retried
	v, _, _ = matchReportRows("weekly_report", "2026-12-28", w2Plan, runs, w2End(runs))
	if !strings.Contains(strings.Join(v, "\n"), "mail fault") {
		t.Fatalf("violations %v", v)
	}
}

func TestW2ReportRetryChainCheck(t *testing.T) {
	runs := w2Chain(3, "SUCCESS")
	c := CheckReportRetryChain("2026-12-28", runs, w2End(runs))
	if c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(fmt.Sprint(c.Observed), "3 tries") {
		t.Fatalf("observed %v", c.Observed)
	}
	runs = w2Chain(6, "FAILED")
	if c := CheckReportRetryChain("2026-12-28", runs, w2End(runs)); c.Verdict != Fail {
		t.Fatalf("a report that never went out must fail: %+v", c)
	}
}

const w2Row = `<li class="row %s"><span class="row-label">%s</span>: <span class="row-text">%s</span></li>`

func w2Page(hero string, rows ...[3]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="hero %s" aria-labelledby="hero-title"><ul class="rows">`, hero)
	for _, r := range rows {
		fmt.Fprintf(&b, w2Row, r[0], r[1], r[2])
	}
	b.WriteString(`</ul></section>`)
	return b.String()
}

func TestW2StatusRows(t *testing.T) {
	page := w2Page("green", [3]string{"green", "Whole Drive (C:\\src)", "Protected"}, [3]string{"red", "Open Problem", "Many files"})
	rows := StatusRows(page)
	if len(rows) != 2 || rows[1].Label != "Open Problem" || rows[1].Colour != "red" || StatusHero(page) != "green" {
		t.Fatalf("rows %+v hero %q", rows, StatusHero(page))
	}
	if n := ExpectedHeroRows(true, 2, map[string]int{"cloud": 1, "nas": 1}); n != 2 {
		t.Fatalf("whole-drive rows = %d, want one per target", n)
	}
	if n := ExpectedHeroRows(false, 2, map[string]int{"cloud": 2, "nas": 1}); n != 3 {
		t.Fatalf("year rows = %d, want the year passes only (no whole-drive row)", n)
	}
}

func TestW2CheckStatusWholeDrive(t *testing.T) {
	good := w2Page("green", [3]string{"green", "Whole Drive (C:\\a)", "Protected"}, [3]string{"green", "Whole Drive (C:\\a)", "Protected"})
	cases := []struct {
		name string
		code int
		body string
		want string
		evid string
	}{
		{"healthy", 200, good, Pass, ""},
		{"a this-year row in whole-drive mode (#38)", 200, w2Page("green", [3]string{"green", "Whole Drive (x)", "Protected"}, [3]string{"red", "FY26-27 (This Year)", "No backup yet"}), Fail, "(This Year)"},
		{"a red whole drive row", 200, w2Page("red", [3]string{"red", "Whole Drive (x)", "Failed"}, [3]string{"green", "Whole Drive (x)", "Protected"}), Fail, "is red"},
		{"an Open Problem row on a healthy night", 200, w2Page("green", [3]string{"green", "Whole Drive (x)", "ok"}, [3]string{"green", "Whole Drive (x)", "ok"}, [3]string{"amber", "Open Problem", "x"}), Fail, "Open Problem"},
		{"one row missing", 200, w2Page("green", [3]string{"green", "Whole Drive (x)", "ok"}), Fail, "1 Whole Drive rows"},
		{"not 200", 500, good, Fail, "HTTP 500"},
	}
	for _, c := range cases {
		got := CheckStatusWholeDrive(c.code, c.body, 2)
		if got.Verdict != c.want || (c.evid != "" && !strings.Contains(strings.Join(got.Evidence, "\n"), c.evid)) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestW2CheckStatusProblemRow(t *testing.T) {
	red := w2Page("red", [3]string{"red", "Whole Drive (x)", "Blocked"}, [3]string{"green", "Whole Drive (y)", "Protected"})
	if c := CheckStatusProblemRow(red, "red", ""); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	// a problem hidden behind a green page (#45, #52)
	green := w2Page("green", [3]string{"green", "Whole Drive (x)", "Protected"})
	if c := CheckStatusProblemRow(green, "red", ""); c.Verdict != Fail {
		t.Fatalf("a green page with an open problem must fail: %+v", c)
	}
	amber := w2Page("amber", [3]string{"amber", "Open Problem", "Many files were deleted"})
	if c := CheckStatusProblemRow(amber, "amber", "many files"); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	if c := CheckStatusProblemRow(amber, "red", ""); c.Verdict != Fail {
		t.Fatalf("wrong colour must fail: %+v", c)
	}
}

func TestW2DeletionNoticeResolved(t *testing.T) {
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	next := day.AddDate(0, 0, 1)
	mails := []SentMail{
		{Kind: "ACTION", Code: faults.CodeDEL01, At: day.Add(2 * time.Hour)},
		{Kind: "ACTION", Code: faults.CodeDEL01, At: day.Add(21 * time.Hour)},
		{Kind: "RESOLVED", Code: faults.CodeDEL01, At: next.Add(2 * time.Hour)},
		{Kind: "RESOLVED", Code: faults.CodeDEL01, At: next.Add(21 * time.Hour)},
		{Kind: "RESOLVED", Code: faults.CodeNAM01, At: next.Add(21 * time.Hour)},
	}
	notices := CountMails(mails, "ACTION", faults.CodeDEL01, day, next)
	resolved := CountMails(mails, "RESOLVED", faults.CodeDEL01, next, next.AddDate(0, 0, 1))
	if notices != 2 || resolved != 2 {
		t.Fatalf("counts %d %d", notices, resolved)
	}
	if c := CheckDeletionNoticeResolved("2026-12-28", notices, resolved); c.Verdict != Pass {
		t.Fatalf("%+v", c)
	}
	if c := CheckDeletionNoticeResolved("2026-12-28", 2, 0); c.Verdict != Fail {
		t.Fatalf("no RESOLVED after a notice must fail: %+v", c)
	}
	if c := CheckDeletionNoticeResolved("2026-12-28", 0, 0); c.Verdict != NotRun {
		t.Fatalf("no notice: %+v", c)
	}
}
