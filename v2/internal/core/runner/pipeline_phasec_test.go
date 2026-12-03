package runner_test

// Phase C in the run pipeline: the alternating year order and the time share (FY-11, ARCHITECTURE s3), the
// clock pause (ARCHITECTURE s11, P29, P55, P72) and the retry of an unfinished full check (P120).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/core/schedule"
	"aam/internal/core/target"
	"aam/internal/store"
)

// rowsInRunOrder returns the rows of one occurrence in the order the run takes them: sorted by year name, rotated
// by the night of their scheduled time (schedule.PassOrder).
func rowsInRunOrder(rows []store.Run) []store.Run {
	s := append([]store.Run(nil), rows...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].FY < s[j].FY })
	names := make([]string, len(s))
	byName := map[string]store.Run{}
	for i, r := range s {
		names[i] = r.FY
		byName[r.FY] = r
	}
	var out []store.Run
	for _, n := range schedule.PassOrder(names, schedule.NightOf(schedule.DefaultWindow(), s[0].ScheduledFor)) {
		out = append(out, byName[n])
	}
	return out
}

// occurrenceAt writes one QUEUED occurrence of target scheduled at at, one row per year folder.
func (g *pipeRig) occurrenceAt(targetName string, at time.Time, deadline *time.Time) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	var passes []runner.PassSpec
	for i, y := range yearsOf(g.src) {
		passes = append(passes, runner.PassSpec{FY: y, Order: i + 1})
	}
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: at, Trigger: "scheduled",
			Passes: passes, DeadlineAt: deadline, EnqueuedAt: at})
		return err
	}); err != nil {
		g.t.Fatalf("WriteOccurrence: %v", err)
	}
	var rows []store.Run
	for _, id := range res.RowIDs {
		rows = append(rows, g.row(id))
	}
	return rows
}

// transferYears is the year of each transfer call, in call order.
func (g *pipeRig) transferYears(years ...string) []string {
	var out []string
	for _, req := range g.tool.steps("transfer") {
		for _, y := range years {
			if strings.Contains(strings.Join(req.Args, " "), y) {
				out = append(out, y)
				break
			}
		}
	}
	return out
}

func ptrT(t time.Time) *time.Time { return &t }

// Two open years: the order flips night by night, decided from the scheduled date, and S1 carries it.
func TestPipe_YearOrderAlternates(t *testing.T) {
	years := []string{"FY25-26", "FY26-27"}
	g := newPipeRig(t, pipeOpts{years: years})
	var orders [][]string
	for i := 0; i < 3; i++ {
		at := bdT0.Add(time.Duration(i) * 24 * time.Hour)
		g.env.Clock.Set(at)
		before := len(g.tool.steps("transfer"))
		rows := g.occurrenceAt("cloud", at, ptrT(at.Add(4*time.Hour)))
		g.run(context.Background(), rows[0])
		for _, r := range rows {
			g.wantStatus(r.ID, "SUCCESS", "*", "")
		}
		got := g.transferYears(years...)[before:]
		want := []string{rowsInRunOrder(rows)[0].FY, rowsInRunOrder(rows)[1].FY}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("night %d: transfer order %v, want %v", i, got, want)
		}
		orders = append(orders, got)
	}
	if orders[0][0] == orders[1][0] || orders[1][0] == orders[2][0] {
		t.Fatalf("order did not alternate: %v", orders)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	s1 := ends(recs, "S1")
	if len(s1) != 3 {
		t.Fatalf("S1 ends = %d", len(s1))
	}
	for i, e := range s1 {
		d := dataOf(e)
		o, _ := d["order"].([]any)
		if len(o) != 2 || o[0] != orders[i][0] || d["first_share_s"] != float64(7200) || d["night"] == nil {
			t.Fatalf("S1 night %d data = %v", i, d)
		}
	}
}

// Each pass gets the time left divided by the passes left; a rerun gets only what is left of its pass's share.
func TestPipe_TimeShare(t *testing.T) {
	years := []string{"FY25-26", "FY26-27"}
	g := newPipeRig(t, pipeOpts{years: years, probe: unreadable})
	deadline := bdT0.Add(4 * time.Hour)
	// The first transfer meets a locked file and takes 30 min; its rerun takes 1 h more.
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnLocked("Ledger.xlsx"), lnStats(1, 1, 0)},
		hook: func() { g.env.Clock.Advance(30 * time.Minute) }})
	g.tool.on("rerun", pStep{log: []map[string]any{lnStats(0, 0, 0)}, hook: func() { g.env.Clock.Advance(time.Hour) }})
	rows := g.occurrence("cloud", &deadline)
	g.run(context.Background(), rows[0])

	tr := g.tool.steps("transfer")
	rr := g.tool.steps("rerun")
	if len(tr) != 2 || len(rr) != 1 {
		t.Fatalf("transfers %d reruns %d", len(tr), len(rr))
	}
	if got := argAfter(tr[0].Args, "--max-duration"); got != "7200s" {
		t.Fatalf("first pass --max-duration = %s, want 7200s (4 h / 2)", got)
	}
	if got := argAfter(rr[0].Args, "--max-duration"); got != "5400s" {
		t.Fatalf("rerun --max-duration = %s, want 5400s (the share less the 30 min used)", got)
	}
	if got := argAfter(tr[1].Args, "--max-duration"); got != "9000s" {
		t.Fatalf("last pass --max-duration = %s, want 9000s (all that is left)", got)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	var shares []float64
	for _, r := range recs {
		if r.Step == "S7" && r.Edge == "start" {
			d := dataOf(r)
			if d["share_s"] == nil || d["passes_left"] == nil || d["position"] == nil {
				t.Fatalf("S7 start data = %v", d)
			}
			shares = append(shares, d["share_s"].(float64))
		}
	}
	if len(shares) != 2 || shares[0] != 7200 || shares[1] != 9000 {
		t.Fatalf("S7 shares = %v", shares)
	}
}

// A check night with two years: the first year's check is held to its share, so it cannot starve the second
// year's backup; cut short it is "incomplete", never verified. The last year's check gets the time that is left.
func TestPipe_CheckNightShare(t *testing.T) {
	years := []string{"FY25-26", "FY26-27"}
	g := newPipeRig(t, pipeOpts{years: years, checkNight: true, clockOK: true})
	deadline := bdT0.Add(4 * time.Hour)
	n := 0
	clean := []map[string]any{lnCopied("a.txt"), lnStats(1, 0, 0)}
	g.tool.on("transfer", pStep{log: clean, hook: func() {
		n++
		if n == 1 {
			g.env.Clock.Advance(2 * time.Hour) // the first sync uses its whole share
		}
	}}, pStep{log: clean})
	rows := g.occurrence("cloud", &deadline)
	g.run(context.Background(), rows[0])
	ord := rowsInRunOrder(rows)
	fc1 := g.detail(ord[0].ID)["full_check"].(map[string]any)
	if fc1["result"] != "incomplete" {
		t.Fatalf("first year's check = %v, want incomplete", fc1)
	}
	fc2 := g.detail(ord[1].ID)["full_check"].(map[string]any)
	if fc2["result"] == "incomplete" || fc2["ran"] != true {
		t.Fatalf("last year's check = %v", fc2)
	}
	if got := len(g.tool.steps("full_check")); got != 1 {
		t.Fatalf("full checks run = %d, want 1 (the first year's had no time left)", got)
	}
	checkTrace(t, g.traceRecs())
}

// P120: a full check that did not finish is tried again the next night, though that night is not a check night;
// once it finishes, the retries stop.
func TestPipe_UnfinishedCheckRetriedNextNight(t *testing.T) {
	checkDay := bdT0.Format("2006-01-02")
	chk := fcChecker(t, bdT0)
	g := newPipeRig(t, pipeOpts{clock: chk, nightRule: func(_ string, at time.Time) bool {
		return at.Format("2006-01-02") == checkDay
	}})
	// Internet time follows the test clock, so every night's clock is confirmed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", g.env.Clock.Now().UTC().Format(http.TimeFormat))
	}))
	t.Cleanup(srv.Close)
	chk.URL = srv.URL
	g.tool.on("full_check", pStep{killed: "limit"}, pStep{diff: "= doc.txt\n"})
	for i, want := range []struct{ result, due string }{{"incomplete", "check_night"}, {"verified", "retry_incomplete"}, {"", ""}} {
		at := bdT0.Add(time.Duration(i) * 24 * time.Hour)
		g.env.Clock.Set(at)
		rows := g.nightOccurrence("cloud", at)
		g.run(context.Background(), rows[0])
		d := g.detail(rows[0].ID)
		if want.result == "" {
			if d["full_check"] != nil {
				t.Fatalf("night %d: a check ran after a finished one: %v", i, d["full_check"])
			}
			continue
		}
		fc, _ := d["full_check"].(map[string]any)
		if fc == nil || fc["result"] != want.result || d["full_check_due"] != want.due {
			t.Fatalf("night %d: full_check %v due %v, want %s/%s", i, fc, d["full_check_due"], want.result, want.due)
		}
	}
	if got := len(g.tool.steps("full_check")); got != 2 {
		t.Fatalf("full checks = %d, want 2", got)
	}
}

func clockPause(t *testing.T, g *pipeRig) *guard.ClockPause {
	t.Helper()
	raw, ok, err := g.env.DB.GetSetting(context.Background(), store.KeyClockPause)
	if err != nil || !ok {
		return nil
	}
	var p guard.ClockPause
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return &p
}

// A clock that cannot be checked pauses the run: the rows stay QUEUED for the next check, nothing is taken, woken
// or copied, and "paused since" is stored. The first confirmed check ends the pause and the backup runs.
func TestPipe_ClockCannotCheckPauses(t *testing.T) {
	nas := nasTarget()
	woke := 0
	nas.prepare = func(context.Context) error { woke++; return nil }
	chk := fcOfflineChecker(t)
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}, targets: []target.Target{nas}, clock: chk})
	rows := g.occurrence("nas", ptrT(bdT0.Add(7*time.Hour)))
	g.run(context.Background(), rows[0])
	for _, r := range rows {
		got := g.row(r.ID)
		if got.Status != "QUEUED" || got.StartedAt != nil || got.NotBefore == nil || !got.NotBefore.Equal(bdT0.Add(guard.ClockRecheck)) {
			t.Fatalf("row %d = %s started %v not_before %v, want QUEUED until the recheck", r.ID, got.Status, got.StartedAt, got.NotBefore)
		}
	}
	if woke != 0 || len(g.vss.Calls) != 0 || len(g.tool.steps("transfer")) != 0 {
		t.Fatalf("paused run did work: woke %d snapshot calls %v transfers %d", woke, g.vss.Calls, len(g.tool.steps("transfer")))
	}
	p := clockPause(t, g)
	if p == nil || !p.Paused || !p.Since.Equal(bdT0) || p.Kind != "UNVERIFIED" || p.Reason != "clock_cannot_check" {
		t.Fatalf("clock_pause = %+v", p)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	if e := ends(recs, "S2"); len(e) != 1 || e[0].Outcome != "block" || e[0].Reason != "clock_cannot_check" || dataOf(e[0])["paused_since"] == nil {
		t.Fatalf("S2 = %+v", e)
	}
	if n := len(ends(recs, "S9")); n != 0 {
		t.Fatalf("close-out ran on a paused run")
	}
	// Still no internet 5 minutes later: since is kept.
	g.env.Clock.Advance(guard.ClockRecheck)
	g.run(context.Background(), g.row(rows[0].ID))
	if p := clockPause(t, g); p == nil || !p.Paused || !p.Since.Equal(bdT0) {
		t.Fatalf("clock_pause after a second check = %+v", p)
	}
	// The internet is back: the pause ends and the backup runs.
	g.env.Clock.Advance(guard.ClockRecheck)
	chk.URL = fcChecker(t, g.env.Clock.Now()).URL
	g.run(context.Background(), g.row(rows[0].ID))
	for _, r := range rows {
		g.wantStatus(r.ID, "SUCCESS", "*", "")
	}
	if p := clockPause(t, g); p == nil || p.Paused || p.EndedAt == nil || !p.Since.Equal(bdT0) {
		t.Fatalf("clock_pause after the pause = %+v", p)
	}
	checkTrace(t, g.traceRecs())
	g.wantNoSnapshotLeft()
}

// A wrong clock pauses with the critical clock incident (P29); a run still paused at its deadline ends MISSED.
func TestPipe_WrongClockPausesUntilDeadline(t *testing.T) {
	nas := nasTarget()
	woke := false
	nas.prepare = func(context.Context) error { woke = true; return nil }
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}, targets: []target.Target{nas}, realNotify: true,
		clock: fcChecker(t, bdT0.Add(48*time.Hour))})
	deadline := bdT0.Add(3 * time.Minute)
	rows := g.occurrence("nas", &deadline)
	g.run(context.Background(), rows[0])
	for _, r := range rows {
		if got := g.row(r.ID); got.Status != "QUEUED" || got.NotBefore == nil || !got.NotBefore.Equal(deadline) {
			t.Fatalf("row %d = %s not_before %v, want QUEUED until the deadline", r.ID, got.Status, got.NotBefore)
		}
	}
	if woke || len(g.vss.Calls) != 0 {
		t.Fatal("work done on a wrong clock")
	}
	inc, err := g.env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeCLK03 {
		t.Fatalf("incidents = %+v, want one %s", inc, faults.CodeCLK03)
	}
	if p := clockPause(t, g); p == nil || !p.Paused || p.Kind != "SKEWED" || p.Reason != "clock_wrong" {
		t.Fatalf("clock_pause = %+v", p)
	}
	g.env.Clock.Set(deadline)
	g.run(context.Background(), g.row(rows[0].ID))
	for _, r := range rows {
		g.wantStatus(r.ID, "MISSED", "budget", faults.CodeRUN03)
	}
	checkTrace(t, g.traceRecs())
}

// A confirmed check less than 10 minutes old is reused: the next destination's run does not check again.
func TestPipe_ConfirmedClockReused(t *testing.T) {
	chk := fcChecker(t, bdT0)
	g := newPipeRig(t, pipeOpts{clock: chk, targets: []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}, nasTarget()}})
	first := g.occurrence("nas", nil)
	g.run(context.Background(), first[0])
	g.wantStatus(first[0].ID, "SUCCESS", "*", "")
	// The internet goes away; 9 minutes later the cloud run still counts the clock as confirmed.
	chk.URL = fcOfflineChecker(t).URL
	g.env.Clock.Advance(9 * time.Minute)
	second := g.occurrence("cloud", nil)
	g.run(context.Background(), second[0])
	g.wantStatus(second[0].ID, "SUCCESS", "*", "")
	if c := g.detail(second[0].ID)["clock"].(map[string]any); c["source"] != "reused" {
		t.Fatalf("clock = %v", c)
	}
	// Past 10 minutes it checks again, and pauses.
	g.env.Clock.Advance(2 * time.Minute)
	third := g.occurrenceAt("cloud", bdT0.Add(time.Minute), nil)
	g.run(context.Background(), third[0])
	if got := g.row(third[0].ID); got.Status != "QUEUED" {
		t.Fatalf("third run = %s, want QUEUED (paused)", got.Status)
	}
}
