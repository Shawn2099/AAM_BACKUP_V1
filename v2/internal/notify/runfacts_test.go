package notify

// Run facts of the new run pipeline (core/runner pipeline*.go) turned into incidents: large deletion (P43, P45,
// SAFE-4), changed source volume (P147), backed up without a snapshot (P54, ARCHITECTURE s5) and skipped files at
// 3 nights with one mail per run (ARCHITECTURE s6, s13, A6). The end-to-end tests build detail_json the way the
// runner writes it and go through the real OnRunEnd, store and SMTP sink.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/mail"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

func bp(b bool) *bool { return &b }

func TestRunFactsDecide(t *testing.T) {
	cases := []struct {
		name string
		in   RunFactsIn
		want RunFactsOut
	}{
		{"nothing recorded", RunFactsIn{}, RunFactsOut{}},
		{"nothing recorded, good row", RunFactsIn{Good: true}, RunFactsOut{SkippedClose: true, NamesClose: true}},
		{"over limit", RunFactsIn{OverLimit: true}, RunFactsOut{Deletion: true}},
		{"serial changed", RunFactsIn{SerialVerdict: guard.SerialChanged}, RunFactsOut{Serial: true}},
		{"serial same", RunFactsIn{SerialVerdict: guard.SerialSame}, RunFactsOut{SerialClose: true}},
		{"serial first", RunFactsIn{SerialVerdict: guard.SerialFirst}, RunFactsOut{}},
		{"serial unknown", RunFactsIn{SerialVerdict: guard.SerialUnknown}, RunFactsOut{}},
		{"no snapshot night 1", RunFactsIn{WithoutSnapshot: bp(true), SnapshotNights: 1}, RunFactsOut{}},
		{"no snapshot night 2", RunFactsIn{WithoutSnapshot: bp(true), SnapshotNights: 2}, RunFactsOut{}},
		{"no snapshot night 3", RunFactsIn{WithoutSnapshot: bp(true), SnapshotNights: 3}, RunFactsOut{Snapshot: true}},
		{"no snapshot night 9", RunFactsIn{WithoutSnapshot: bp(true), SnapshotNights: 9}, RunFactsOut{Snapshot: true}},
		{"snapshot made", RunFactsIn{WithoutSnapshot: bp(false)}, RunFactsOut{SnapshotClose: true}},
		{"skipped at threshold", RunFactsIn{SkippedCritical: 2, Good: true}, RunFactsOut{Skipped: true, NamesClose: true}},
		{"unsupported names, good row", RunFactsIn{UnsupportedNames: 2, Good: true}, RunFactsOut{SkippedClose: true, Names: true}},
		{"unsupported names, bad row", RunFactsIn{UnsupportedNames: 1}, RunFactsOut{Names: true}},
		{"good row, other destination still has names", RunFactsIn{Good: true, OtherDestNames: true}, RunFactsOut{SkippedClose: true}},
		{"skipped at threshold, bad row", RunFactsIn{SkippedCritical: 1}, RunFactsOut{Skipped: true}},
	}
	for _, c := range cases {
		if got := RunFactsDecide(c.in); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestSkippedCriticalPaths(t *testing.T) {
	id := func(v int64) *int64 { return &v }
	rows := []store.SkippedPath{
		{Path: "b.xlsx", Streak: 3, LastRunID: id(9)},
		{Path: "a.xlsx", Streak: 3, LastRunID: id(9)},
		{Path: "long.mdb", Streak: 8, LastRunID: id(9)},
		{Path: "two.doc", Streak: 2, LastRunID: id(9)},
		{Path: "old.doc", Streak: 5, LastRunID: id(7)}, // not skipped by this run
		{Path: "nil.doc", Streak: 5},
	}
	got := SkippedCriticalPaths(rows, 9)
	var names []string
	for _, g := range got {
		names = append(names, g.Path)
	}
	if strings.Join(names, ",") != "long.mdb,a.xlsx,b.xlsx" {
		t.Fatalf("got %v", names)
	}
}

func TestSnapshotNightsInRow(t *testing.T) {
	cases := []struct {
		flags []*bool
		want  int
	}{
		{nil, 0},
		{[]*bool{bp(false), bp(true)}, 0},
		{[]*bool{bp(true), bp(true), bp(false), bp(true)}, 2},
		{[]*bool{bp(true), nil, bp(true)}, 1},
		{[]*bool{bp(true), bp(true), bp(true)}, 3},
	}
	for i, c := range cases {
		if got := SnapshotNightsInRow(c.flags); got != c.want {
			t.Errorf("case %d: got %d, want %d", i, got, c.want)
		}
	}
}

func TestListLine(t *testing.T) {
	if got := ListLine(nil, 100); got != "" {
		t.Fatalf("empty: %q", got)
	}
	if got := ListLine([]string{"a", "b"}, 100); got != "a; b" {
		t.Fatalf("short: %q", got)
	}
	items := make([]string, 50)
	for i := range items {
		items[i] = fmt.Sprintf(`Accounts\Client %02d\Ledger.xlsx`, i)
	}
	got := ListLine(items, listRuneBudget)
	if utf8.RuneCountInString(got) > listRuneBudget || !strings.HasPrefix(got, items[0]+"; ") || !strings.Contains(got, " more") {
		t.Fatalf("long: %d runes %q", utf8.RuneCountInString(got), got)
	}
	shown := strings.Count(got, "Ledger.xlsx")
	if !strings.HasSuffix(got, fmt.Sprintf("and %d more", 50-shown)) {
		t.Fatalf("count of the rest wrong: shown %d, %q", shown, got)
	}
	// The rendered text keeps the "and N more" (faults cuts a variable at 500 runes).
	r := faults.Render(faults.CodeLCK01, map[string]string{"paths": got, "count": "50", "days": "3", "target": "nas", "fy": "FY26-27"})
	if !strings.Contains(r.What, fmt.Sprintf("and %d more", 50-shown)) || len(r.Missing) != 0 {
		t.Fatalf("render: %q missing %v", r.What, r.Missing)
	}
	if got := ListLine([]string{strings.Repeat("x", 600)}, 100); got != "and 1 more" {
		t.Fatalf("too long item: %q", got)
	}
}

// P164 replaces P45's once a day for 3 days: the large-deletion notice is mailed once and never repeated.
func TestNextRepeatAtDeletion(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for sends := 0; sends <= 4; sends++ {
		if at, ok := NextRepeatAt("deletion", "ACTION", true, t0, t0, sends); ok {
			t.Errorf("sends %d: repeat at %v, want none", sends, at)
		}
	}
}

// ---------------------------------------------------------------------------------------------
// End to end through OnRunEnd.
// ---------------------------------------------------------------------------------------------

type rfEventLog struct{}

func (rfEventLog) Info(int, string) error    { return nil }
func (rfEventLog) Warning(int, string) error { return nil }
func (rfEventLog) Error(int, string) error   { return nil }

type rfRig struct {
	N    *Notifier
	Env  *tempenv.Env
	Sink *smtpsink.Sink
	Cfg  *config.Config // the notifier's config; a test may change it before its first run end
}

// rfNight0 is 23:00 IST on the first night.
var rfNight0 = time.Date(2026, time.November, 20, 23, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))

const rfFY = "FY26-27"

func newRfRig(t *testing.T) *rfRig {
	t.Helper()
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	env := tempenv.New(t, tempenv.Options{})
	host, port := sink.Addr()
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Source.Path = `D:\Data`
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = "alerts@example.test"
	cfg.Notifications.Sender = "alerts@example.test"
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	cfg.Dashboard.PublicURL = "https://aam.example.test:8443/"
	n := New(Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "app-password"}, nil },
		Send: func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result {
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, password, m, mail.Options{Backoff: []time.Duration{time.Millisecond}, Attempts: 1, Timeout: 2 * time.Second})
		},
		EventLog: rfEventLog{},
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	return &rfRig{N: n, Env: env, Sink: sink, Cfg: &cfg}
}

// rfDetail is the detail_json of a finished pass as the pipeline writes it: snapshot facts and without_snapshot
// (S4), source_volume (S6 serialStep), deletions with rclone.FolderCount items (S7), skipped and locked lists.
func rfDetail(withoutSnapshot bool, serialVerdict string, deletions map[string]any, skipped []string) map[string]any {
	d := map[string]any{
		"snapshot":         map[string]any{"from_drive": withoutSnapshot},
		"without_snapshot": withoutSnapshot,
		"source_volume":    map[string]any{"current": "NEW-0001", "recorded": "OLD-0001", "verdict": serialVerdict},
		"pass":             map[string]any{"row": "SUCCESS", "reason": "", "rerun_refused": ""},
		"exit_code":        0,
	}
	if serialVerdict == guard.SerialSame {
		d["source_volume"] = map[string]any{"current": "OLD-0001", "recorded": "OLD-0001", "verdict": serialVerdict}
	}
	if deletions == nil {
		deletions = map[string]any{"files": 0, "folders": []rclone.FolderCount{}, "includes_renames": false, "stats_known": true,
			"consistent": true, "limit": int64(500), "dest_files_before": int64(10000), "over_limit": false}
	}
	d["deletions"] = deletions
	if len(skipped) > 0 {
		var sp []map[string]string
		for _, p := range skipped {
			sp = append(sp, map[string]string{"path": p, "kind": "file"})
		}
		d["skipped"] = sp
		d["locked_count"] = len(skipped)
		d["locked_paths"] = skipped
	} else {
		d["locked_count"] = 0
		d["locked_paths"] = []string{}
	}
	return d
}

// rfEnd writes one finished backup row of target for night (0 = first), records its skipped paths as the
// runner's recordSkipped does, and calls OnRunEnd with the re-read row, as terminal.go does.
func (g *rfRig) rfEnd(t *testing.T, target string, night int, st string, detail map[string]any) store.Run {
	t.Helper()
	ctx := context.Background()
	at := rfNight0.AddDate(0, 0, night)
	g.Env.Clock.Set(at.Add(time.Hour))
	b, _ := json.Marshal(detail)
	var id int64
	if err := g.Env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: target, FY: rfFY, PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: at, Status: "QUEUED", AppVersion: "2.0.0", DetailJSON: string(b)})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at, BootID: "boot-rf", PID: 4242, RunDir: `C:\run`})
	}); err != nil {
		t.Fatal(err)
	}
	if sk, ok := detail["skipped"].([]map[string]string); ok && len(sk) > 0 {
		rec := store.SkippedRecord{Target: target, FY: rfFY, Night: at.Format("2006-01-02"), PrevNight: at.AddDate(0, 0, -1).Format("2006-01-02"), RunID: id}
		for _, p := range sk {
			rec.Paths = append(rec.Paths, store.SkippedPathIn{Path: p["path"], Kind: p["kind"], Msg: "locked"})
		}
		if err := g.Env.DB.RecordSkippedPaths(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.Finish(ctx, id, store.Terminal{Status: st, EndedAt: at.Add(30 * time.Minute), DetailPatch: "{}"})
	}); err != nil {
		t.Fatal(err)
	}
	row, err := g.Env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.N.OnRunEnd(ctx, row, RunEndInfo{}); err != nil {
		t.Fatalf("OnRunEnd: %v", err)
	}
	return row
}

// mails counts the captured mails whose subject starts with prefix and contains title.
func (g *rfRig) mails(prefix, title string) int {
	n := 0
	for _, m := range g.Sink.Mails() {
		if strings.HasPrefix(m.Subject, prefix) && strings.Contains(m.Subject, title) {
			n++
		}
	}
	return n
}

func (g *rfRig) open(t *testing.T, class string) []store.Incident {
	t.Helper()
	all, err := g.Env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Incident
	for _, inc := range all {
		if inc.Class == class {
			out = append(out, inc)
		}
	}
	return out
}

func title(code string) string { f, _ := faults.Lookup(code); return f.Title }

// Item 1: over the limit gives one critical mail with count and folders and no repeats (P164, replacing P45's
// once a day for 3 days). The notice stays open for the rest of its night, so a repeated OnRunEnd or a retry row
// the same night mails nothing, and a later night's run closes it. Nothing is held: the row stays SUCCESS.
func TestRunFacts_LargeDeletionNotice(t *testing.T) {
	g := newRfRig(t)
	dels := map[string]any{"files": 1234, "folders": rclone.DeletionCount{Folders: []rclone.FolderCount{{Folder: "Clients", Files: 1200}, {Folder: "Tally", Files: 34}}}.Top(10),
		"includes_renames": true, "stats_known": true, "consistent": true, "limit": int64(500), "dest_files_before": int64(9000), "over_limit": true}
	row := g.rfEnd(t, "cloud", 0, "SUCCESS", rfDetail(false, guard.SerialSame, dels, nil))
	tl := title(faults.CodeDEL01)
	if got := g.mails("[AAM Backup CRITICAL]", tl); got != 1 {
		t.Fatalf("mails after the run = %d, want 1", got)
	}
	m := g.Sink.Mails()[len(g.Sink.Mails())-1]
	if !strings.Contains(m.Subject, "(cloud)") || strings.Contains(strings.ToLower(m.Body), "tonight") {
		t.Errorf("subject %q must name the destination and the body must not say tonight", m.Subject)
	}
	for _, want := range []string{"1,234", "Clients", "Tally"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("mail body lacks %q", want)
		}
	}
	inc := g.open(t, "deletion")
	if len(inc) != 1 || inc[0].Target != "cloud" || inc[0].FY != rfFY || !inc[0].Critical {
		t.Fatalf("incident = %+v", inc)
	}
	// The same row again (a repeated OnRunEnd) mails nothing more.
	if err := g.N.OnRunEnd(context.Background(), row, RunEndInfo{}); err != nil {
		t.Fatal(err)
	}
	// A second row of the same night (a retry) under the limit leaves tonight's notice open and mails nothing.
	g.rfEnd(t, "cloud", 0, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "deletion"); len(inc) != 1 {
		t.Fatalf("same-night retry closed tonight's notice: %+v", inc)
	}
	// A second row of the same night still over the limit: same incident, no new mail.
	g.rfEnd(t, "cloud", 0, "SUCCESS", rfDetail(false, guard.SerialSame, dels, nil))
	// No repeats: not after a day (the old P45 cadence), not after 7 days (critical reminder does not apply).
	for _, d := range []time.Duration{24*time.Hour + time.Minute, 7 * 24 * time.Hour} {
		g.Env.Clock.Advance(d)
		if err := g.N.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := g.mails("[AAM Backup CRITICAL]", tl); got != 1 {
		t.Fatalf("mails after the same night and Flush rounds = %d, want 1", got)
	}
	g.rfEnd(t, "cloud", 9, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "deletion"); len(inc) != 0 {
		t.Fatalf("notice still open on a later night: %+v", inc)
	}
	// P255(3), #64: the close sends one RESOLVED mail (it was none before 2.1), and only one.
	if got := g.mails("[AAM Backup RESOLVED]", tl); got != 1 {
		t.Fatalf("RESOLVED mails after close = %d, want 1 (P255)", got)
	}
	if got := g.mails("", tl); got != 2 {
		t.Fatalf("mails after close = %d, want 2 (the notice and its RESOLVED mail)", got)
	}
	g.rfEnd(t, "cloud", 10, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if err := g.N.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := g.mails("[AAM Backup RESOLVED]", tl); got != 1 {
		t.Fatalf("RESOLVED mails after another night and a Flush = %d, want 1", got)
	}
}

// P164: a large deletion on each of two nights is two events, one mail each; the first night's notice closes on
// the second night.
func TestRunFacts_LargeDeletionEachNight(t *testing.T) {
	g := newRfRig(t)
	dels := map[string]any{"files": 900, "folders": []rclone.FolderCount{{Folder: "Clients", Files: 900}}, "includes_renames": false,
		"stats_known": true, "consistent": true, "limit": int64(500), "dest_files_before": int64(9000), "over_limit": true}
	g.rfEnd(t, "nas", 0, "SUCCESS", rfDetail(false, guard.SerialSame, dels, nil))
	g.rfEnd(t, "nas", 1, "SUCCESS", rfDetail(false, guard.SerialSame, dels, nil))
	if got := g.mails("[AAM Backup CRITICAL]", title(faults.CodeDEL01)); got != 2 {
		t.Fatalf("mails = %d, want 2 (one per night)", got)
	}
	if inc := g.open(t, "deletion"); len(inc) != 1 {
		t.Fatalf("open notices = %+v, want only the second night's", inc)
	}
}

// Item 2: a changed serial gives one critical mail per change, not one per night or per destination; the
// serial back to the recorded one (or acknowledged) closes it.
func TestRunFacts_SerialChangedOncePerChange(t *testing.T) {
	g := newRfRig(t)
	tl := title(faults.CodeSRC05)
	g.rfEnd(t, "nas", 0, "SUCCESS", rfDetail(false, guard.SerialChanged, nil, nil))
	g.rfEnd(t, "cloud", 0, "SUCCESS", rfDetail(false, guard.SerialChanged, nil, nil))
	g.rfEnd(t, "nas", 1, "SUCCESS", rfDetail(false, guard.SerialChanged, nil, nil))
	if got := g.mails("[AAM Backup CRITICAL]", tl); got != 1 {
		t.Fatalf("mails = %d, want 1", got)
	}
	inc := g.open(t, "serial")
	if len(inc) != 1 || !strings.HasSuffix(inc[0].Key, ":NEW-0001") || inc[0].Target != "" {
		t.Fatalf("incident = %+v", inc)
	}
	if !strings.Contains(g.Sink.Mails()[0].Body, `D:\Data`) {
		t.Errorf("mail does not name the source")
	}
	g.rfEnd(t, "nas", 2, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "serial"); len(inc) != 0 {
		t.Fatalf("still open: %+v", inc)
	}
}

// Item 3: without a snapshot, nights 1 and 2 are dashboard only; night 3 in a row gives one critical mail;
// the next night with a snapshot closes it with a RESOLVED mail.
func TestRunFacts_WithoutSnapshotCriticalAfterThreeNights(t *testing.T) {
	g := newRfRig(t)
	tl := title(faults.CodeSNP01)
	g.rfEnd(t, "nas", 0, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	g.rfEnd(t, "nas", 1, "SUCCESS", rfDetail(true, guard.SerialSame, nil, nil))
	g.rfEnd(t, "nas", 2, "SUCCESS", rfDetail(true, guard.SerialSame, nil, nil))
	// A transport retry on the same night does not count as another night.
	g.rfEnd(t, "nas", 2, "SUCCESS", rfDetail(true, guard.SerialSame, nil, nil))
	if n := len(g.Sink.Mails()); n != 0 || len(g.open(t, "snapshot")) != 0 {
		t.Fatalf("after 2 nights: %d mails, incidents %+v", n, g.open(t, "snapshot"))
	}
	g.rfEnd(t, "nas", 3, "SUCCESS", rfDetail(true, guard.SerialSame, nil, nil))
	if got := g.mails("[AAM Backup CRITICAL]", tl); got != 1 {
		t.Fatalf("mails after night 3 = %d, want 1", got)
	}
	if !strings.Contains(g.Sink.Mails()[0].Body, "3 nights") {
		t.Errorf("mail lacks the night count")
	}
	g.rfEnd(t, "nas", 4, "SUCCESS", rfDetail(true, guard.SerialSame, nil, nil))
	if got := g.mails("[AAM Backup CRITICAL]", tl); got != 1 {
		t.Fatalf("mails after night 4 = %d, want 1", got)
	}
	// The other destination has its own count.
	g.rfEnd(t, "cloud", 4, "SUCCESS", rfDetail(true, guard.SerialSame, nil, nil))
	if inc := g.open(t, "snapshot"); len(inc) != 1 || inc[0].Target != "nas" {
		t.Fatalf("incidents = %+v", inc)
	}
	g.rfEnd(t, "nas", 5, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "snapshot"); len(inc) != 0 {
		t.Fatalf("still open: %+v", inc)
	}
	if got := g.mails("[AAM Backup RESOLVED]", tl); got != 1 {
		t.Fatalf("resolved mails = %d, want 1", got)
	}
}

// Items 4 and 5: skipped files become critical at 3 nights in a row (skipped_paths.streak), with one mail for
// the run listing the paths (capped, "and N more"), not one per file; a good night that copies them closes it.
func TestRunFacts_SkippedThreeNightsOneMailPerRun(t *testing.T) {
	g := newRfRig(t)
	tl := title(faults.CodeLCK01)
	var paths []string
	for i := 0; i < 40; i++ {
		paths = append(paths, fmt.Sprintf(`Accounts/Client %02d/Ledger.xlsx`, i))
	}
	g.rfEnd(t, "cloud", 0, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, paths))
	g.rfEnd(t, "cloud", 1, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, paths))
	if n := len(g.Sink.Mails()); n != 0 {
		t.Fatalf("mails after 2 nights = %d, want 0", n)
	}
	// Night 3: one more path joins (streak 1) and must not be listed.
	night3 := append(append([]string{}, paths...), "New/fresh.docx")
	row := g.rfEnd(t, "cloud", 2, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, night3))
	if got := len(g.Sink.Mails()); got != 1 || g.mails("[AAM Backup CRITICAL]", tl) != 1 {
		t.Fatalf("mails after night 3 = %d (critical %d), want exactly 1", got, g.mails("[AAM Backup CRITICAL]", tl))
	}
	inc := g.open(t, "locked")
	if len(inc) != 1 || inc[0].LastRunID == nil || *inc[0].LastRunID != row.ID || inc[0].FY != rfFY {
		t.Fatalf("incidents = %+v", inc)
	}
	var vars map[string]string
	_ = json.Unmarshal([]byte(inc[0].DetailJSON), &vars)
	if vars["count"] != "40" || vars["days"] != "3" || !strings.Contains(vars["paths"], "Client 00") ||
		!strings.Contains(vars["paths"], " more") || strings.Contains(vars["paths"], "fresh.docx") {
		t.Fatalf("vars = %+v", vars)
	}
	// Night 4: still skipped, the open incident is not mailed again.
	g.rfEnd(t, "cloud", 3, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, paths))
	if got := len(g.Sink.Mails()); got != 1 {
		t.Fatalf("mails after night 4 = %d, want 1", got)
	}
	// Night 5: everything copied: closed, RESOLVED once.
	g.rfEnd(t, "cloud", 4, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "locked"); len(inc) != 0 {
		t.Fatalf("still open: %+v", inc)
	}
	if got := g.mails("[AAM Backup RESOLVED]", tl); got != 1 {
		t.Fatalf("resolved mails = %d, want 1", got)
	}
}

// A gap night resets the streak: skipped on nights 1, 2 and 4 is not critical (ARCHITECTURE s6 [d6]).
func TestRunFacts_SkippedGapResetsStreak(t *testing.T) {
	g := newRfRig(t)
	p := []string{"Acc/Ledger.xlsx"}
	g.rfEnd(t, "nas", 0, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, p))
	g.rfEnd(t, "nas", 1, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, p))
	g.rfEnd(t, "nas", 2, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	g.rfEnd(t, "nas", 3, "SKIPPED_FILES", rfDetail(false, guard.SerialSame, nil, p))
	if n := len(g.Sink.Mails()); n != 0 || len(g.open(t, "locked")) != 0 {
		t.Fatalf("mails %d, incidents %+v", n, g.open(t, "locked"))
	}
}

// P159, P164: names ending in a dot or a space give one mail for the year folder on the first night (not one per
// destination, not repeated), no AAM-LCK-01 however many nights, and one RESOLVED mail once a good row has none.
func TestRunFacts_UnsupportedNamesOneMail(t *testing.T) {
	g := newRfRig(t)
	tl := title(faults.CodeNAM01)
	odd := func() map[string]any {
		d := rfDetail(false, guard.SerialSame, nil, nil)
		// No "skipped" entries here: rfEnd would record them in skipped_paths, which the runner does not do for
		// these names (lockedOnly); the runner side is covered in core/runner.
		d["unsupported_names"] = []string{"Clients/report.", "Old "}
		return d
	}
	for night := 0; night < 4; night++ {
		g.rfEnd(t, "nas", night, "SKIPPED_FILES", odd())
		g.rfEnd(t, "cloud", night, "SKIPPED_FILES", odd())
	}
	if got := len(g.Sink.Mails()); got != 1 || g.mails("[AAM Backup ACTION]", tl) != 1 {
		t.Fatalf("mails after 4 nights on both destinations = %d (action %d), want exactly 1", got, g.mails("[AAM Backup ACTION]", tl))
	}
	inc := g.open(t, "names")
	if len(inc) != 1 || inc[0].FY != rfFY || inc[0].Critical {
		t.Fatalf("incidents = %+v", inc)
	}
	var vars map[string]string
	_ = json.Unmarshal([]byte(inc[0].DetailJSON), &vars)
	if vars["count"] != "2" || !strings.Contains(vars["paths"], "Clients/report.") || !strings.Contains(vars["paths"], "Old ") {
		t.Fatalf("vars = %+v", vars)
	}
	if lck := g.open(t, "locked"); len(lck) != 0 {
		t.Fatalf("locked incidents = %+v", lck)
	}
	// Renamed: the next good row of the year closes it with one RESOLVED mail.
	g.rfEnd(t, "nas", 4, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	g.rfEnd(t, "cloud", 4, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "names"); len(inc) != 0 {
		t.Fatalf("still open: %+v", inc)
	}
	if got := g.mails("[AAM Backup RESOLVED]", tl); got != 1 {
		t.Fatalf("resolved mails = %d, want 1", got)
	}
}

// #62: a bare device name (NUL) fails on the NAS only; the cloud copies it. AAM-NAM-01 is one incident per year for
// both destinations, so the clean cloud row of the same night must not close it: over three nights, NAS then cloud,
// one ACTION mail and no RESOLVED mail. Once the NAS row is clean too, it closes with one RESOLVED mail.
func TestL1_62_NamesOnOneDestinationDoNotFlap(t *testing.T) {
	g := newRfRig(t)
	nas := config.DefaultNAS()
	nas.Path = `\nas\aam`
	g.Cfg.NAS = &nas
	tl := title(faults.CodeNAM01)
	nul := func() map[string]any {
		d := rfDetail(false, guard.SerialSame, nil, nil)
		d["unsupported_names"] = []string{"WeirdNames/NUL"}
		return d
	}
	for night := 0; night < 3; night++ {
		g.rfEnd(t, "nas", night, "SKIPPED_FILES", nul())
		g.rfEnd(t, "cloud", night, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
		if a, r := g.mails("[AAM Backup ACTION]", tl), g.mails("[AAM Backup RESOLVED]", tl); a != 1 || r != 0 {
			t.Fatalf("night %d: action mails %d, resolved mails %d, want 1 and 0", night+1, a, r)
		}
		if inc := g.open(t, "names"); len(inc) != 1 {
			t.Fatalf("night %d: names incidents %+v, want one open", night+1, inc)
		}
	}
	// NUL renamed: the NAS row is clean; the cloud's newest good row is clean too, so the incident closes.
	g.rfEnd(t, "nas", 3, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "names"); len(inc) != 0 {
		t.Fatalf("still open after both destinations are clean: %+v", inc)
	}
	g.rfEnd(t, "cloud", 3, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if a, r := g.mails("[AAM Backup ACTION]", tl), g.mails("[AAM Backup RESOLVED]", tl); a != 1 || r != 1 {
		t.Fatalf("after the rename: action %d, resolved %d, want 1 and 1", a, r)
	}
}
