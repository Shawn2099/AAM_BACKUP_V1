package report

import (
	"strings"

	"aam/internal/core/faults"
	"testing"
	"time"

	"aam/internal/store"
)

func TestCheckStateOf(t *testing.T) {
	cases := map[string]CheckState{
		"verified": CheckPassed, "nothing_to_compare": CheckPassed, "repaired": CheckPassed,
		"differences": CheckDifferences, "incomplete": CheckNotFinished, "could_not_check": CheckNotFinished, "": CheckNotFinished,
	}
	for in, want := range cases {
		if got := checkStateOf(in); got != want {
			t.Errorf("checkStateOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every kind of night gets the state its shape tells: tick, triangle, cross or dash.
func TestNightStateMapping(t *testing.T) {
	day := func(d int) time.Time { return ist(2026, 11, d, 1, 0) }
	gap := modelRun(40, "scheduled", "FY26-27", "MISSED", day(21))
	gap.StatusReason = htmlStr("gap")
	gap.DetailJSON = `{"missed_count":3}`
	retryFirst := modelRun(50, "retry", "FY26-27", "SUCCESS", day(22))
	retryFirst.Reason = htmlStr("first_upload")
	cases := []struct {
		name  string
		rows  []store.Run
		date  string
		state NightState
		count int
	}{
		{"success is safe", []store.Run{modelRun(1, "scheduled", "FY26-27", "SUCCESS", day(16))}, "2026-11-16", NightSafe, 1},
		{"skipped files is skipped and still good", []store.Run{modelRun(2, "scheduled", "FY26-27", "SKIPPED_FILES", day(17))}, "2026-11-17", NightSkipped, 1},
		{"failed is not good", []store.Run{modelRun(3, "scheduled", "FY26-27", "FAILED", day(18))}, "2026-11-18", NightNotGood, 1},
		{"partial is not good", []store.Run{modelRun(4, "scheduled", "FY26-27", "PARTIAL", day(19))}, "2026-11-19", NightNotGood, 1},
		{"a gap stands for its nights", []store.Run{gap}, "2026-11-21", NightNotGood, 3},
		{"retry good after failed is safe", []store.Run{modelRun(5, "scheduled", "FY26-27", "FAILED", day(20)), modelRun(6, "retry", "FY26-27", "SUCCESS", day(20))}, "2026-11-20", NightSafe, 1},
		{"a skipped pass in one of two years is skipped", []store.Run{modelRun(7, "scheduled", "FY25-26", "SUCCESS", day(20)), modelRun(8, "scheduled", "FY26-27", "SKIPPED_FILES", day(20))}, "2026-11-20", NightSkipped, 1},
		{"a first backup continuation is no night", []store.Run{retryFirst}, "2026-11-22", NightNone, 0},
	}
	for _, c := range cases {
		in := modelHealthy()
		in.Targets[0].BackupRows = c.rows
		in.Targets[0].AuditRows, in.Targets[0].CheckRows, in.Targets[0].LastGood, in.Targets[0].NewestGoodPerFY = nil, nil, nil, nil
		m := Build(in)
		var got Night
		for _, d := range m.Timeline {
			if d.Date == c.date {
				got = d.Nights[modelTarget]
			}
		}
		if got.State != c.state || got.Count != c.count {
			t.Errorf("%s: night = %+v, want state %q count %d", c.name, got, c.state, c.count)
		}
	}
	// Every day of the period has an entry; a day with no night is NightNone with "-".
	m := Build(modelHealthy())
	if len(m.Timeline) != 7 {
		t.Fatalf("timeline days = %d", len(m.Timeline))
	}
	for _, d := range m.Timeline {
		n, ok := d.Nights[modelTarget]
		if !ok {
			t.Fatalf("day %s has no night entry", d.Date)
		}
		if n.State == NightNone && d.Cells[modelTarget] != noNightCell {
			t.Errorf("day %s: state none but text %q", d.Date, d.Cells[modelTarget])
		}
	}
}

func TestWeeklyCheckStateOnLine(t *testing.T) {
	in := modelHealthy()
	m := Build(in)
	if got := m.Targets[0].LastChecks; len(got) != 1 || got[0].State != CheckPassed {
		t.Fatalf("LastChecks = %+v, want one Passed", got)
	}
	in.Targets[0].AuditRows[0].Status = "AUDIT_FAILED"
	in.Targets[0].CheckRows = in.Targets[0].AuditRows
	m = Build(in)
	if got := m.Targets[0].LastChecks[0].State; got != CheckDifferences {
		t.Errorf("AUDIT_FAILED state = %q, want differences", got)
	}
	in.Targets[0].AuditRows[0].Status = "AUDIT_INCOMPLETE"
	in.Targets[0].CheckRows = in.Targets[0].AuditRows
	m = Build(in)
	if got := m.Targets[0].LastChecks[0].State; got != CheckNotFinished {
		t.Errorf("AUDIT_INCOMPLETE state = %q, want notfinished", got)
	}
	if len(m.Targets[0].PeriodChecks) != 1 {
		t.Errorf("PeriodChecks = %+v", m.Targets[0].PeriodChecks)
	}
}

// The files series is the files protected at the end of each day with a good backup, years summed, each year's last
// value carried over a day on which only the other year had a backup.
func TestFilesSeries(t *testing.T) {
	loc := ist(2026, 11, 1, 0, 0).Location()
	row := func(id int64, fy string, day int, files int64, st string) store.Run {
		r := modelRun(id, "scheduled", fy, st, ist(2026, 11, day, 1, 0))
		e := ist(2026, 11, day, 1, 30)
		r.EndedAt, r.DestFiles = &e, htmlI64(files)
		return r
	}
	rows := []store.Run{
		row(1, "FY25-26", 16, 100, "SUCCESS"), row(2, "FY26-27", 16, 10, "SUCCESS"),
		row(3, "FY26-27", 17, 12, "SUCCESS"), // only the new year ran: 100 + 12
		row(4, "FY26-27", 18, 99, "FAILED"),  // not good: no point
		row(5, "FY25-26", 19, 90, "SKIPPED_FILES"),
		row(6, "FY26-27", 19, 14, "SUCCESS"), row(7, "FY26-27", 19, 15, "SUCCESS"), // the newest of the day counts
	}
	got := filesSeries(rows, loc)
	want := []FilesPoint{{"2026-11-16", 110}, {"2026-11-17", 112}, {"2026-11-19", 105}}
	if len(got) != len(want) {
		t.Fatalf("series = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("point %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(filesSeries(nil, loc)) != 0 {
		t.Error("no rows must give no series")
	}
}

// Week By Week: a month is cut at the Mondays, the first and last week can be short, and every night of the month is
// in exactly one week (the totals add up to the destination's nights).
func TestWeekRowsGroupByMonday(t *testing.T) {
	o := fixOpt{monthly: true, skipNAS: []int{4}, missCloud: []int{6}}
	m := Build(designInput(o))
	rows := weekRows(m)
	if len(rows) != 6 {
		t.Fatalf("weeks of Nov 2026 = %d, want 6 (1 Nov is a Sunday, 30 Nov a Monday)", len(rows))
	}
	wantLabels := []string{"1 Nov", "2 Nov to 8 Nov", "9 Nov to 15 Nov", "16 Nov to 22 Nov", "23 Nov to 29 Nov", "30 Nov"}
	for i, w := range rows {
		if w.Label() != wantLabels[i] {
			t.Errorf("week %d = %q, want %q", i, w.Label(), wantLabels[i])
		}
	}
	for _, tg := range m.Targets {
		good, total := 0, 0
		for _, w := range rows {
			good += w.Good[tg.Target]
			total += w.Total[tg.Target]
		}
		if good != tg.NightsGood || total != tg.NightsTotal {
			t.Errorf("%s: weeks add up to %d of %d, model says %d of %d", tg.Target, good, total, tg.NightsGood, tg.NightsTotal)
		}
	}
	if rows[1].Good["cloud"] != 6 || rows[1].Total["cloud"] != 7 {
		t.Errorf("cloud in week 2 = %d of %d, want 6 of 7", rows[1].Good["cloud"], rows[1].Total["cloud"])
	}
	if rows[1].Notes == "-" || rows[2].Notes != "-" {
		t.Errorf("notes: week 2 %q, week 3 %q", rows[1].Notes, rows[2].Notes)
	}
	if !rows[1].HasCheck || rows[1].Check != CheckPassed {
		t.Errorf("week 2 check = %v %q", rows[1].HasCheck, rows[1].Check)
	}
}

func TestStripCellsMondayGapAndFallback(t *testing.T) {
	m := Build(designInput(fixOpt{monthly: true}))
	cells := stripCells(m, "nas")
	if len(cells) != 30 || cells[0].Letter != "S" || cells[1].Letter != "M" || !cells[1].MondayGap || cells[0].MondayGap {
		t.Fatalf("strip = %d cells, first %+v second %+v", len(cells), cells[0], cells[1])
	}
	gaps := 0
	for _, c := range cells {
		if c.MondayGap {
			gaps++
		}
	}
	if gaps != 5 {
		t.Errorf("Monday gaps = %d, want 5 (Nov 2026 has Mondays 2 9 16 23 30)", gaps)
	}
	// A hand-built model without the Nights map: "-" is no night, any text is a good night.
	h := Model{Timeline: []TimelineDay{{Date: "2026-11-16", Cells: map[string]string{"x": "-"}}, {Date: "2026-11-17", Cells: map[string]string{"x": "OK"}}}}
	hc := stripCells(h, "x")
	if hc[0].Night.State != NightNone || hc[1].Night.State != NightSafe {
		t.Errorf("fallback = %+v", hc)
	}
}

func TestDataProtectedIsTheLargerSetNotTheSum(t *testing.T) {
	b1, b2 := int64(30<<30), int64(40<<30)
	m := Model{Targets: []TargetSummary{
		{Target: "nas", Data: []FYData{{FY: "FY25-26", Files: 5, Bytes: &b1}, {FY: "FY26-27", Files: 7, Bytes: &b1}}},
		{Target: "cloud", Data: []FYData{{FY: "FY26-27", Files: 99, Bytes: &b2}}},
	}}
	p, ok := dataProtected(m)
	if !ok || *p.Bytes != 60<<30 || p.Files != 12 || p.Years != "FY25-26 and FY26-27" {
		t.Errorf("data protected = %+v %v, want the NAS set (2 years, 60 GB, 12 files), not the sum with the cloud", p, ok)
	}
	k := kpis(m)[1]
	if k.Value != "60.0" || k.Unit != "GB" {
		t.Errorf("tile = %+v", k)
	}
	if _, ok := dataProtected(Model{}); ok {
		t.Error("no data must give no figure")
	}
	if got := kpis(Model{})[1]; got.Value != "None" {
		t.Errorf("empty tile = %+v", got)
	}
}

func TestThousands(t *testing.T) {
	for in, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 18510: "18,510", 1234567: "1,234,567", -4321: "-4,321"} {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q, want %q", in, got, want)
		}
	}
}

// One level: the verdict band and the open-problem box are the same level for every badge, so there is never an
// amber band over a red box. A Safe report with an open problem the badge rules do not count keeps its Safe band, and
// the problem is warn, never ok.
func TestVerdictLevelMatchesProblemLevel(t *testing.T) {
	for name, in := range designScenarios() {
		m := Build(in)
		if len(m.OpenFaults)+len(m.OpenDecisions) == 0 {
			continue
		}
		if m.Badge != BadgeProtected && verdictLevel(m) != problemLevel(m) {
			t.Errorf("%s: band %q, problem box %q", name, verdictLevel(m), problemLevel(m))
		}
	}
	for _, b := range []Badge{BadgeAtRisk, BadgeAttentionNeeded, BadgeNotInstalled} {
		m := Model{Badge: b, OpenFaults: []OpenItem{{Title: "x"}}}
		if verdictLevel(m) != problemLevel(m) {
			t.Errorf("%s: band %q, box %q", b, verdictLevel(m), problemLevel(m))
		}
	}
	safe := Model{Badge: BadgeProtected}
	if problemLevel(safe) != LevelOK {
		t.Errorf("safe without problems = %q", problemLevel(safe))
	}
	safe.OpenFaults = []OpenItem{{Title: "x"}}
	if verdictLevel(safe) != LevelOK || problemLevel(safe) != LevelWarn {
		t.Errorf("safe with an open problem: band %q box %q", verdictLevel(safe), problemLevel(safe))
	}
	for l, word := range map[Level]string{LevelOK: "Safe", LevelWarn: "Needs Attention", LevelError: "At Risk"} {
		if levelBadgeWord(l) != word {
			t.Errorf("word of %q = %q", l, levelBadgeWord(l))
		}
	}
}

func TestTargetLevels(t *testing.T) {
	m := Model{}
	cases := []struct {
		name string
		t    TargetSummary
		want Level
	}{
		{"all good", TargetSummary{NightsTotal: 7, NightsGood: 7, LastGoodAt: new(time.Time)}, LevelOK},
		{"a night not good", TargetSummary{NightsTotal: 7, NightsGood: 6, LastGoodAt: new(time.Time)}, LevelWarn},
		{"no good night", TargetSummary{NightsTotal: 7, NightsGood: 0}, LevelError},
		{"no good night in the first backup", TargetSummary{NightsTotal: 7, NightsGood: 0, FirstUpload: true}, LevelWarn},
		{"differences", TargetSummary{NightsTotal: 1, NightsGood: 1, LastGoodAt: new(time.Time), LastChecks: []CheckLine{{State: CheckDifferences}}}, LevelError},
		{"check overdue", TargetSummary{NightsTotal: 1, NightsGood: 1, LastGoodAt: new(time.Time), CheckOverdue: true}, LevelWarn},
		{"manual only, nothing due", TargetSummary{ManualOnly: true}, LevelOK},
	}
	for _, c := range cases {
		if got := targetLevel(m, c.t); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNoNightsWhy(t *testing.T) {
	if noNightsWhy(TargetSummary{ManualOnly: true}) == "" || noNightsWhy(TargetSummary{FirstUpload: true}) == "" {
		t.Error("manual only and first backup need a line")
	}
	if noNightsWhy(TargetSummary{NightsTotal: 3}) != "" {
		t.Error("a normal destination has no why line")
	}
}

// TestOpenDecisionHeadFollowsKind: the bold line of an open problem follows its kind (decision prompt, action
// with a first step, warning).
func TestOpenDecisionHeadFollowsKind(t *testing.T) {
	cases := []struct {
		code, want string
	}{
		{faults.CodeDST09, "Decide on the dashboard"},
		{faults.CodeFY01, "Decide on the dashboard"},
		{faults.CodeLCK01, "Close the programs that keep these files open"},
		{faults.CodeDST14, "Look at the dashboard"},
		{"AAM-XXX-99", "Decide on the dashboard"},
	}
	for _, c := range cases {
		got := openDecisionHead(OpenItem{Code: c.code, Target: "nas", FY: "FY26-27"})
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: head %q, want prefix %q", c.code, got, c.want)
		}
	}
}

// TestRunsAttentionTextSpan: the week or the month, singular and plural.
func TestRunsAttentionTextSpan(t *testing.T) {
	if got := runsAttentionText(1, KindWeekly); got != "1 backup or weekly check needs attention this week" {
		t.Errorf("got %q", got)
	}
	if got := runsAttentionText(2, KindMonthly); got != "2 backups or weekly checks need attention this month" {
		t.Errorf("got %q", got)
	}
}
