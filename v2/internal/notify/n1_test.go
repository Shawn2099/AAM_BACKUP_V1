package notify

// 2.1 wave 1, package N1: #57 (a finished FAILED or BLOCKED row whose run end never reached notify is swept),
// #64 (P255(3): one RESOLVED mail when a large-deletion notice closes), #37 (whole-drive rows report skipped
// files and bad names) and the incident part of #56 (a report that could not be mailed is a dashboard incident).
// Pure rules are table tests; the rest goes through the real OnRunEnd, store and SMTP sink (rfRig).

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/rclone"
	"aam/internal/store"
)

func n1Ptr(s string) *string { return &s }

// n1Row writes one finished row and returns it re-read, without calling OnRunEnd (the process "stopped" between
// the commit and OnRunEnd, terminal.go). ended is the end time; the clock is set to it.
func n1Row(t *testing.T, g *rfRig, job, target, fyName string, at, ended time.Time, term store.Terminal, detail map[string]any) store.Run {
	t.Helper()
	ctx := context.Background()
	g.Env.Clock.Set(ended)
	b, _ := json.Marshal(detail)
	if detail == nil {
		b = []byte("{}")
	}
	var id int64
	if err := g.Env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{Job: job, Target: target, FY: fyName, PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: at, Status: "QUEUED", AppVersion: "2.1.0", DetailJSON: string(b)})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at, BootID: "boot-n1", PID: 4242, RunDir: `C:\run`}); err != nil {
			return err
		}
		term.EndedAt = ended
		if term.DetailPatch == "" {
			term.DetailPatch = "{}"
		}
		return tx.Finish(ctx, id, term)
	}); err != nil {
		t.Fatal(err)
	}
	row, err := g.Env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func n1Failed(code string) store.Terminal {
	return store.Terminal{Status: "FAILED", StatusReason: "fault", FaultCode: n1Ptr(code)}
}

func (g *rfRig) openAll(t *testing.T) []store.Incident {
	t.Helper()
	all, err := g.Env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func (g *rfRig) sweep(t *testing.T) int {
	t.Helper()
	n, err := g.N.SweepUnnotified(context.Background(), g.Env.Clock.Now())
	if err != nil {
		t.Fatalf("SweepUnnotified: %v", err)
	}
	return n
}

func notifiedFlag(t *testing.T, g *rfRig, id int64) bool {
	t.Helper()
	row, err := g.Env.DB.GetRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(row.DetailJSON, `"notified":true`)
}

// ---- #57 -----------------------------------------------------------------------------------------------------

func TestN1_NeedsAlertRecordAndSweepDue(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	for _, st := range []string{"FAILED", "BLOCKED"} {
		if !NeedsAlertRecord(st) {
			t.Errorf("NeedsAlertRecord(%s) = false", st)
		}
	}
	for _, st := range []string{"SUCCESS", "SKIPPED_FILES", "PARTIAL", "MISSED", "ABANDONED", "CHECK_FAILED", "QUEUED", "RUNNING"} {
		if NeedsAlertRecord(st) {
			t.Errorf("NeedsAlertRecord(%s) = true", st)
		}
	}
	cases := []struct {
		name string
		run  store.Run
		want bool
	}{
		{"failed 1 h ago, no flag", store.Run{Status: "FAILED", EndedAt: ago(time.Hour), DetailJSON: "{}"}, true},
		{"blocked 47 h ago", store.Run{Status: "BLOCKED", EndedAt: ago(47 * time.Hour), DetailJSON: `{"verdicts":[]}`}, true},
		{"exactly the settle time", store.Run{Status: "FAILED", EndedAt: ago(SweepSettle), DetailJSON: "{}"}, true},
		{"ended 1 min ago: OnRunEnd may still run", store.Run{Status: "FAILED", EndedAt: ago(time.Minute), DetailJSON: "{}"}, false},
		{"ended 49 h ago", store.Run{Status: "FAILED", EndedAt: ago(49 * time.Hour), DetailJSON: "{}"}, false},
		{"flagged", store.Run{Status: "FAILED", EndedAt: ago(time.Hour), DetailJSON: `{"notified":true}`}, false},
		{"flag false", store.Run{Status: "FAILED", EndedAt: ago(time.Hour), DetailJSON: `{"notified":false}`}, true},
		{"detail not JSON", store.Run{Status: "FAILED", EndedAt: ago(time.Hour), DetailJSON: "x"}, true},
		{"no end time", store.Run{Status: "FAILED", DetailJSON: "{}"}, false},
		{"success", store.Run{Status: "SUCCESS", EndedAt: ago(time.Hour), DetailJSON: "{}"}, false},
		{"abandoned (own sweep)", store.Run{Status: "ABANDONED", EndedAt: ago(time.Hour), DetailJSON: "{}"}, false},
	}
	for _, c := range cases {
		if got := SweepDue(c.run, now); got != c.want {
			t.Errorf("%s: SweepDue = %v, want %v", c.name, got, c.want)
		}
	}
}

// OnRunEnd fails at the raise (the incident write refused by an injected trigger, as SQLITE_BUSY would): no
// incident, no flag. The sweep raises it once, with one mail; a second sweep does nothing.
func TestN1_SweepRaisesWhenRaiseFailed(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	row := n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeCLD01), nil)
	if err := g.Env.DB.ExecWriterForTest(ctx, `CREATE TRIGGER n1_fail BEFORE INSERT ON incidents BEGIN SELECT RAISE(FAIL, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := g.N.OnRunEnd(ctx, row, RunEndInfo{}); err == nil {
		t.Fatal("OnRunEnd returned nil with the incident write failing")
	}
	if err := g.Env.DB.ExecWriterForTest(ctx, `DROP TRIGGER n1_fail`); err != nil {
		t.Fatal(err)
	}
	if len(g.openAll(t)) != 0 || notifiedFlag(t, g, row.ID) {
		t.Fatalf("after the failed OnRunEnd: incidents %+v, flag %v", g.openAll(t), notifiedFlag(t, g, row.ID))
	}
	// Within the settle time the sweep leaves the row alone.
	if n := g.sweep(t); n != 0 {
		t.Fatalf("sweep 0 min after the end replayed %d rows", n)
	}
	g.Env.Clock.Advance(SweepSettle)
	if n := g.sweep(t); n != 1 {
		t.Fatalf("sweep replayed %d rows, want 1", n)
	}
	tl := title(faults.CodeCLD01)
	inc := g.openAll(t)
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeCLD01 || inc[0].LastRunID == nil || *inc[0].LastRunID != row.ID {
		t.Fatalf("incidents = %+v", inc)
	}
	if got := g.mails("", tl); got != 1 {
		t.Fatalf("mails = %d, want 1", got)
	}
	if !notifiedFlag(t, g, row.ID) {
		t.Fatal("row not marked notified after the sweep")
	}
	g.Env.Clock.Advance(time.Hour)
	if n := g.sweep(t); n != 0 {
		t.Fatalf("second sweep replayed %d rows", n)
	}
	if got := g.mails("", tl); got != 1 {
		t.Fatalf("mails after the second sweep = %d, want 1", got)
	}
}

// A good OnRunEnd marks the FAILED row; the sweep never replays it. A SUCCESS row is not marked.
func TestN1_OnRunEndMarksFailedRows(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	bad := n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeCLD01), nil)
	if err := g.N.OnRunEnd(ctx, bad, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	if !notifiedFlag(t, g, bad.ID) {
		t.Fatal("FAILED row not marked")
	}
	good := n1Row(t, g, "backup", "nas", rfFY, rfNight0, rfNight0.Add(time.Hour), store.Terminal{Status: "SUCCESS"}, nil)
	if err := g.N.OnRunEnd(ctx, good, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	if notifiedFlag(t, g, good.ID) {
		t.Fatal("SUCCESS row marked")
	}
	g.Env.Clock.Advance(time.Hour)
	if n := g.sweep(t); n != 0 {
		t.Fatalf("sweep replayed %d rows", n)
	}
}

// The process stopped between the commit and OnRunEnd; a later good row of the same destination and year came
// before the sweep: the old failure is not raised (the good row says the backup works). Rows that ended more than
// 48 hours ago are not swept either.
func TestN1_SweepLeavesRowsWithLaterRowsAndOldRows(t *testing.T) {
	g := newRfRig(t)
	n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeCLD01), nil)
	n1Row(t, g, "backup", "cloud", rfFY, rfNight0.Add(24*time.Hour), rfNight0.Add(25*time.Hour), store.Terminal{Status: "SUCCESS"}, nil)
	old := n1Row(t, g, "backup", "nas", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeNAS01), nil)
	g.Env.Clock.Set(old.EndedAt.Add(SweepWindow + time.Minute))
	if n := g.sweep(t); n != 0 {
		t.Fatalf("sweep replayed %d rows, want 0", n)
	}
	if inc := g.openAll(t); len(inc) != 0 || len(g.Sink.Mails()) != 0 {
		t.Fatalf("incidents %+v, mails %d", inc, len(g.Sink.Mails()))
	}
}

// Risk 6 of the plan: rows that ended under 2.0.3 have no flag. One whose incident is still open, or was closed
// since (a decision on the dashboard), is not raised again and mails nothing.
func TestN1_SweepAfterUpgradeMailsNothingTwice(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	a := n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeCLD01), nil)
	b := n1Row(t, g, "backup", "nas", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeNAS01), nil)
	for _, r := range []store.Run{a, b} {
		if err := g.N.OnRunEnd(ctx, r, RunEndInfo{}); err != nil {
			t.Fatal(err)
		}
	}
	// As 2.0.3 left them: no flag.
	if err := g.Env.DB.ExecWriterForTest(ctx, `UPDATE runs SET detail_json = '{}'`); err != nil {
		t.Fatal(err)
	}
	mailsBefore := len(g.Sink.Mails())
	// The NAS incident was closed (for example by a decision); the cloud one is open.
	key := g.openAll(t)
	for _, inc := range key {
		if inc.Target == "nas" {
			if _, err := g.Env.DB.CloseOpenIncident(ctx, inc.Key, g.Env.Clock.Now(), "decision"); err != nil {
				t.Fatal(err)
			}
		}
	}
	g.Env.Clock.Advance(time.Hour)
	if n := g.sweep(t); n != 0 {
		t.Fatalf("sweep replayed %d rows, want 0", n)
	}
	if got := len(g.Sink.Mails()); got != mailsBefore {
		t.Fatalf("mails %d -> %d", mailsBefore, got)
	}
	if inc := g.openAll(t); len(inc) != 1 || inc[0].Target != "cloud" {
		t.Fatalf("incidents = %+v", inc)
	}
}

// A replayed row does not close incidents: the destination guard's incident has no year and was opened since by
// another year's row; an old row of FY A whose verdicts passed that guard must not close it.
func TestN1_ReplayDoesNotCloseNewerIncidents(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	// The old row passed the destination guard and saw the recorded source volume: both would close an
	// incident if it were a live run end.
	pass := map[string]any{"verdicts": []map[string]string{{"guard": "TARGET", "verdict": "PASS"}},
		"source_volume": map[string]any{"current": "OLD-0001", "recorded": "OLD-0001", "verdict": guard.SerialSame}}
	old := n1Row(t, g, "backup", "cloud", "FY25-26", rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeCLD01), pass)
	blocked := n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(2*time.Hour),
		store.Terminal{Status: "BLOCKED", StatusReason: "target", FaultCode: n1Ptr(faults.CodeDST07)}, nil)
	if err := g.N.OnRunEnd(ctx, blocked, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	// A changed source volume seen since by another row: one incident without destination or year.
	if err := g.N.Raise(ctx, Event{Code: faults.CodeSRC05, Extra: "NEW-0001", RunID: &blocked.ID, Vars: map[string]string{"source": `D:\Data`}}); err != nil {
		t.Fatal(err)
	}
	if inc := g.openAll(t); len(inc) != 2 {
		t.Fatalf("incidents = %+v", inc)
	}
	g.Env.Clock.Advance(time.Hour)
	if n := g.sweep(t); n != 1 {
		t.Fatalf("sweep replayed %d rows, want 1 (the old row)", n)
	}
	got := map[string]bool{}
	for _, inc := range g.openAll(t) {
		got[inc.Class+":"+inc.FaultCode] = true
	}
	for _, want := range []string{"blocked:" + faults.CodeDST07, "serial:" + faults.CodeSRC05, "run_failed:" + faults.CodeCLD01} {
		if !got[want] {
			t.Errorf("open incidents %v lack %s: the replay must raise its own and close nothing", got, want)
		}
	}
	if inc := g.openAll(t); len(inc) != 3 {
		t.Fatalf("open incidents = %d, want 3", len(inc))
	}
	if r, _ := g.Env.DB.GetRun(ctx, old.ID); !strings.Contains(r.DetailJSON, `"notified":true`) {
		t.Fatalf("replayed row not marked: %s", r.DetailJSON)
	}
}

// An incident of another fault that names the row (AAM-FY-04, raised by the runner before the run end) is not
// the row's own incident: the row is still swept.
func TestN1_SweepIgnoresOtherIncidentsNamingTheRow(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	row := n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(time.Hour), n1Failed(faults.CodeCLD01), nil)
	if err := g.N.Raise(ctx, Event{Code: faults.CodeFY04, Target: "cloud", FY: "FY25-26", RunID: &row.ID,
		Vars: map[string]string{"fy": "FY25-26", "target": "cloud", "deadline": "04-30", "last_good": "-"}}); err != nil {
		t.Fatal(err)
	}
	g.Env.Clock.Advance(time.Hour)
	if n := g.sweep(t); n != 1 {
		t.Fatalf("sweep replayed %d rows, want 1", n)
	}
	var own int
	for _, inc := range g.openAll(t) {
		if inc.FaultCode == faults.CodeCLD01 && inc.LastRunID != nil && *inc.LastRunID == row.ID {
			own++
		}
	}
	if own != 1 {
		t.Fatalf("own incidents = %d, want 1", own)
	}
}

// A FAILED row without a fault code is raised as AAM-SYS-13; that incident counts as the row's own.
func TestN1_SweepCountsSYS13AsOwnIncident(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	row := n1Row(t, g, "backup", "cloud", rfFY, rfNight0, rfNight0.Add(time.Hour), store.Terminal{Status: "FAILED", StatusReason: "fault"}, nil)
	if err := g.N.OnRunEnd(ctx, row, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	if err := g.Env.DB.ExecWriterForTest(ctx, `UPDATE runs SET detail_json = '{}'`); err != nil {
		t.Fatal(err)
	}
	g.Env.Clock.Advance(time.Hour)
	if n := g.sweep(t); n != 0 {
		t.Fatalf("sweep replayed %d rows, want 0", n)
	}
}

// ---- #64 -----------------------------------------------------------------------------------------------------

func TestN1_ShouldSendResolvedDeletion(t *testing.T) {
	cases := []struct {
		note string
		want bool
	}{
		{DeletionClosedNote, true},
		{"notice_done", false}, // closed by 2.0.3: never mailed late
		{"", false},
	}
	for _, c := range cases {
		if got := shouldSendResolved("deletion", c.note); got != c.want {
			t.Errorf("deletion %q: %v, want %v", c.note, got, c.want)
		}
	}
}

// A notice closed by 2.0.3 ("notice_done", no RESOLVED mail then) is not mailed by flushResolved after the
// upgrade; one closed by 2.1 gets exactly one RESOLVED mail.
func TestN1_DeletionClosedBeforeUpgradeNotMailedLate(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	dels := map[string]any{"files": 900, "folders": []rclone.FolderCount{{Folder: "Clients", Files: 900}}, "includes_renames": false,
		"stats_known": true, "consistent": true, "limit": int64(500), "dest_files_before": int64(9000), "over_limit": true}
	g.rfEnd(t, "nas", 0, "SUCCESS", rfDetail(false, guard.SerialSame, dels, nil))
	inc := g.open(t, "deletion")
	if len(inc) != 1 {
		t.Fatalf("notices = %+v", inc)
	}
	if _, err := g.Env.DB.CloseOpenIncident(ctx, inc[0].Key, g.Env.Clock.Now(), "notice_done"); err != nil {
		t.Fatal(err)
	}
	g.Env.Clock.Advance(time.Hour)
	if err := g.N.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := g.mails("[AAM Backup RESOLVED]", title(faults.CodeDEL01)); got != 0 {
		t.Fatalf("RESOLVED mails for a 2.0.3 close = %d, want 0", got)
	}
}

// ---- #37 -----------------------------------------------------------------------------------------------------

func TestN1_WholeDriveRowAndYearText(t *testing.T) {
	fyCfg := config.Default()
	wd := config.Default()
	wd.Source.Mode = "whole_drive"
	cases := []struct {
		name string
		run  store.Run
		cfg  *config.Config
		want bool
	}{
		{"whole drive backup row", store.Run{Job: "backup", FY: ""}, &wd, true},
		{"fy mode, year-less row (gap)", store.Run{Job: "backup", FY: ""}, &fyCfg, false},
		{"fy mode, year row", store.Run{Job: "backup", FY: rfFY}, &fyCfg, false},
		{"whole drive config, row with a year (left over)", store.Run{Job: "backup", FY: rfFY}, &wd, false},
		{"whole drive, audit row", store.Run{Job: "weekly_audit", FY: ""}, &wd, false},
		{"no config", store.Run{Job: "backup", FY: ""}, nil, false},
	}
	for _, c := range cases {
		if got := WholeDriveRow(c.run, c.cfg); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if got := FactsYearText("", true); got != "the source folder" {
		t.Errorf("whole drive text %q", got)
	}
	if got := FactsYearText(rfFY, false); got != rfFY {
		t.Errorf("year text %q", got)
	}
	if got := FactsYearText("", false); got != "" {
		t.Errorf("fy-mode year-less text %q", got)
	}
}

// n1WholeNight ends one whole-drive backup row (FY "") on night, recording its skipped paths as the runner does,
// and calls OnRunEnd.
func n1WholeNight(t *testing.T, g *rfRig, night int, st string, detail map[string]any) store.Run {
	t.Helper()
	ctx := context.Background()
	at := rfNight0.AddDate(0, 0, night)
	row := n1Row(t, g, "backup", "nas", "", at, at.Add(30*time.Minute), store.Terminal{Status: st}, detail)
	if sk, ok := detail["skipped"].([]map[string]string); ok && len(sk) > 0 {
		rec := store.SkippedRecord{Target: "nas", FY: "", Night: at.Format("2006-01-02"), PrevNight: at.AddDate(0, 0, -1).Format("2006-01-02"), RunID: row.ID}
		for _, p := range sk {
			rec.Paths = append(rec.Paths, store.SkippedPathIn{Path: p["path"], Kind: p["kind"], Msg: "locked"})
		}
		if err := g.Env.DB.RecordSkippedPaths(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.N.OnRunEnd(ctx, row, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	return row
}

// A whole-drive row skips the same locked file three nights running: one AAM-LCK-01 whose mail names the source
// folder; a good night closes it. An unsupported name gives one AAM-NAM-01.
func TestN1_WholeDriveLockedAndNames(t *testing.T) {
	g := newRfRig(t)
	cfg := g.N.cfg()
	cfg.Source.Mode = "whole_drive"
	for i := 0; i < 3; i++ {
		g.Env.Clock.Set(rfNight0.AddDate(0, 0, i))
		n1WholeNight(t, g, i, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, []string{`Acc\Ledger.xlsx`}))
	}
	inc := g.open(t, "locked")
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeLCK01 || inc[0].Target != "nas" || inc[0].FY != "" {
		t.Fatalf("locked incidents = %+v", inc)
	}
	var body string
	for _, m := range g.Sink.Mails() {
		if strings.Contains(m.Subject, title(faults.CodeLCK01)) {
			body = m.Body
		}
	}
	if !strings.Contains(body, "the source folder") || !strings.Contains(body, "Ledger.xlsx") {
		t.Fatalf("LCK-01 mail body lacks the source folder or the path: %q", body)
	}
	d := rfDetail(false, guard.SerialSame, nil, nil)
	d["unsupported_names"] = []string{`Acc\Bad. `}
	n1WholeNight(t, g, 3, "SKIPPED_FILES", d)
	if inc := g.open(t, "locked"); len(inc) != 0 {
		t.Fatalf("locked incident still open after a night without it: %+v", inc)
	}
	names := g.open(t, "names")
	if len(names) != 1 || names[0].FaultCode != faults.CodeNAM01 {
		t.Fatalf("names incidents = %+v", names)
	}
	var nbody string
	for _, m := range g.Sink.Mails() {
		if strings.Contains(m.Subject, title(faults.CodeNAM01)) {
			nbody = m.Body
		}
	}
	if !strings.Contains(nbody, "in the source folder have a name") {
		t.Fatalf("NAM-01 mail body: %q", nbody)
	}
	n1WholeNight(t, g, 4, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if names := g.open(t, "names"); len(names) != 0 {
		t.Fatalf("names incident still open after a good night: %+v", names)
	}
}

// ---- #56 (incident part) -------------------------------------------------------------------------------------

func TestN1_ReportMailIncident(t *testing.T) {
	cases := []struct {
		job, code string
		want      bool
	}{
		{"weekly_report", faults.CodeMAIL01, true},
		{"weekly_report", faults.CodeMAIL02, true},
		{"monthly_report", faults.CodeMAIL02, true},
		{"monthly_report", faults.CodeSYS13, false},
		{"backup", faults.CodeMAIL02, false},
		{"", faults.CodeMAIL01, false},
		{"maintenance", faults.CodeMAIL02, false},
	}
	for _, c := range cases {
		if got := ReportMailIncident(c.job, c.code); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.job, c.code, got, c.want)
		}
	}
}

// A weekly report that could not be mailed: with a retry to follow, nothing; with none, one dashboard incident and
// no alert mail. A sent monthly report does not close it; the next sent weekly report does.
func TestN1_ReportMailFailureIncident(t *testing.T) {
	g := newRfRig(t)
	ctx := context.Background()
	at := rfNight0.Add(9 * time.Hour) // Monday 08:00-ish; the day does not matter here
	first := n1Row(t, g, "weekly_report", "", "", at, at.Add(time.Minute), n1Failed(faults.CodeMAIL02), nil)
	retry := store.Run{ID: first.ID + 1000, EnqueuedAt: at}
	if err := g.N.OnRunEnd(ctx, first, RunEndInfo{Followup: &retry}); err != nil {
		t.Fatal(err)
	}
	if inc := g.openAll(t); len(inc) != 0 {
		t.Fatalf("incident raised while a retry follows: %+v", inc)
	}
	last := n1Row(t, g, "weekly_report", "", "", at, at.Add(3*time.Hour), n1Failed(faults.CodeMAIL01), nil)
	if err := g.N.OnRunEnd(ctx, last, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	inc := g.openAll(t)
	if len(inc) != 1 || inc[0].Class != "mail" || inc[0].FaultCode != faults.CodeMAIL01 || inc[0].Job != "weekly_report" {
		t.Fatalf("incidents = %+v", inc)
	}
	if n := len(g.Sink.Mails()); n != 0 {
		t.Fatalf("alert mails = %d, want 0 (dashboard incident)", n)
	}
	// A non-report mail fault stays out (Raise of AAM-MAIL-02 without a job).
	if err := g.N.Raise(ctx, Event{Code: faults.CodeMAIL02}); err != nil {
		t.Fatal(err)
	}
	if got := len(g.openAll(t)); got != 1 {
		t.Fatalf("open incidents after a non-report mail raise = %d, want 1", got)
	}
	month := n1Row(t, g, "monthly_report", "", "", at.Add(24*time.Hour), at.Add(25*time.Hour), store.Terminal{Status: "SUCCESS"}, nil)
	if err := g.N.OnRunEnd(ctx, month, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	if got := len(g.openAll(t)); got != 1 {
		t.Fatalf("a monthly report closed the weekly report's incident")
	}
	week := n1Row(t, g, "weekly_report", "", "", at.Add(7*24*time.Hour), at.Add(7*24*time.Hour+time.Minute), store.Terminal{Status: "SUCCESS"}, nil)
	if err := g.N.OnRunEnd(ctx, week, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	if inc := g.openAll(t); len(inc) != 0 {
		t.Fatalf("incident still open after a sent weekly report: %+v", inc)
	}
	if n := len(g.Sink.Mails()); n != 0 {
		t.Fatalf("mails = %d, want 0 (no RESOLVED mail for a dashboard incident)", n)
	}
}

// #88: in whole-drive mode the rows have no year, so the {fy} of AAM-DEL-01, AAM-RUN-01, the run-failure and audit mails
// says "the source folder" (the rule N1 used for AAM-LCK-01 and AAM-NAM-01), never the fallback "the financial
// year". A year row in year-folder mode keeps its year.
func TestWholeDriveMailsNameTheSourceFolder(t *testing.T) {
	over := rfDetail(false, guard.SerialSame, map[string]any{"files": 900, "folders": []rclone.FolderCount{{Folder: "Acc", Files: 900}},
		"includes_renames": false, "stats_known": true, "consistent": true, "limit": int64(500), "dest_files_before": int64(10000), "over_limit": true}, nil)
	timeLimit := store.Terminal{Status: "PARTIAL", StatusReason: "time_limit"}
	cases := []struct {
		name   string
		mode   string
		fy     string
		code   string
		term   store.Terminal
		detail map[string]any
		nights int
		want   string
	}{
		{"DEL-01 whole drive", "whole_drive", "", faults.CodeDEL01, store.Terminal{Status: "SUCCESS"}, over, 1, "the source folder"},
		{"RUN-01 whole drive", "whole_drive", "", faults.CodeRUN01, timeLimit, nil, config.DefaultTimeLimitNights, "the source folder"},
		{"run failure whole drive", "whole_drive", "", faults.CodeTOOL02, n1Failed(faults.CodeTOOL02), nil, 1, "the source folder"},
		{"run failure year folder", "fy", rfFY, faults.CodeTOOL02, n1Failed(faults.CodeTOOL02), nil, 1, rfFY},
		{"AUD-01 whole drive", "whole_drive", "", faults.CodeAUD01, store.Terminal{Status: "AUDIT_FAILED", FaultCode: n1Ptr(faults.CodeAUD01)}, nil, 1, "the source folder"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newRfRig(t)
			g.Cfg.Source.Mode = c.mode
			for i := 0; i < c.nights; i++ {
				at := rfNight0.AddDate(0, 0, i)
				job := "backup"
				if c.code == faults.CodeAUD01 {
					job = "weekly_audit"
				}
				row := n1Row(t, g, job, "cloud", c.fy, at, at.Add(30*time.Minute), c.term, c.detail)
				if err := g.N.OnRunEnd(context.Background(), row, RunEndInfo{}); err != nil {
					t.Fatal(err)
				}
			}
			var body string
			for _, m := range g.Sink.Mails() {
				if strings.Contains(m.Subject, title(c.code)) {
					body = m.Body
				}
			}
			if body == "" {
				t.Fatalf("no %s mail among %d", c.code, len(g.Sink.Mails()))
			}
			if !strings.Contains(body, "of "+c.want) || strings.Contains(body, "the financial year") {
				t.Fatalf("%s mail body does not name %q: %q", c.code, c.want, body)
			}
		})
	}
}
