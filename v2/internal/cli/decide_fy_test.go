package cli_test

import (
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/cli"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/web"
)

// M4-C17-T tests: `decide extend_final` and `decide retire_folder` (22 s6.4, 17 s6.9, 07 s6.18, 05 s6.8/s6.9).
// CLI-024 M4 half: the confirmation word per kind. The rest pins the decide path for the two FY kinds
// against the real web.PrepareDecision and runner.ApplyDecision (the same wiring as liveDecisionOps).

// fyNow is 2026-11-29 10:00 IST: FY26-27 is current, FY25-26 is the previous FY (05 s2).
var fyNow = time.Date(2026, 11, 29, 10, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))

// fyNotifier records CloseFor calls (notify 14 s6 owner-module closes) and nothing else.
type fyNotifier struct {
	closes [][]string // each entry: target, fy, note, classes...
}

func (n *fyNotifier) OnRunEnd(context.Context, store.Run, notify.RunEndInfo) error { return nil }
func (n *fyNotifier) Raise(context.Context, notify.Event) error                    { return nil }
func (n *fyNotifier) CloseKey(context.Context, string, string) error               { return nil }
func (n *fyNotifier) CloseFor(_ context.Context, tgt, fy string, classes []string, note string) ([]string, error) {
	n.closes = append(n.closes, append([]string{tgt, fy, note}, classes...))
	return nil, nil
}
func (n *fyNotifier) Flush(context.Context) error           { return nil }
func (n *fyNotifier) Ping(context.Context, notify.PingKind) {}

// realDecideOps is the production DecisionOps (cmd_decide.go liveDecisionOps) on an open test DB with a fixed clock.
type realDecideOps struct {
	db     *store.DB
	paths  paths.Paths
	notify *fyNotifier
}

func (o realDecideOps) PrepareDecision(ctx context.Context, r cli.DecisionRequest) (cli.PreparedDecision, error) {
	return web.PrepareDecision(ctx, web.Deps{Store: o.db, Now: func() time.Time { return fyNow }}, r)
}

func (o realDecideOps) ApplyDecision(ctx context.Context, r cli.DecisionRequest) (cli.ApplyResult, error) {
	rn, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    o.db,
		Targets:  map[string]target.Target{"cloud": nil},
		Notify:   o.notify,
		Paths:    o.paths,
		Now:      func() time.Time { return fyNow },
	})
	if err != nil {
		return cli.ApplyResult{}, err
	}
	return rn.ApplyDecision(ctx, r)
}

// newRealFYHarness is newDecideHarness with the production-equivalent DecisionOps instead of the fake.
func newRealFYHarness(t *testing.T, stdin io.Reader) (*decideHarness, *fyNotifier) {
	t.Helper()
	h := newDecideHarness(t, stdin)
	n := &fyNotifier{}
	h.env.Decide = realDecideOps{db: h.db, paths: h.tenv.Paths, notify: n}
	return h, n
}

// seedPrevFYHeld puts FY25-26 (previous FY) on cloud into the held state with a deadline that has passed.
func seedPrevFYHeld(t *testing.T, db *store.DB) {
	t.Helper()
	for k, v := range map[string]string{
		"fy_state:cloud:FY25-26":       "held",
		"final_deadline:cloud:FY25-26": "2026-11-20",
	} {
		if err := db.SetSetting(context.Background(), k, v); err != nil {
			t.Fatalf("SetSetting %s: %v", k, err)
		}
	}
}

func fySetting(t *testing.T, db *store.DB, key string) string {
	t.Helper()
	v, ok, err := db.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatalf("GetSetting %s: %v", key, err)
	}
	if !ok {
		return ""
	}
	return v
}

var savedDecisionRE = regexp.MustCompile(`Saved \(decision (\d+)\)\.`)

// CLI-024 (M4 half): retire_folder asks for RETIRE and extend_final for EXTEND; only that word confirms.
func TestCLI024M4_DecideWordRetireAndExtend(t *testing.T) {
	cases := []struct {
		kind, word, otherWord string
	}{
		{"retire_folder", "RETIRE", "EXTEND"},
		{"extend_final", "EXTEND", "RETIRE"},
	}
	for _, c := range cases {
		h := newDecideHarness(t, strings.NewReader(c.word+"\n"))
		code := runCLI(t, h.env, "decide", c.kind, "--target", "cloud", "--fy", "FY25-26")
		if code != cli.ExitOK {
			t.Errorf("%s with %s: exit=%d, want %d (stderr=%q)", c.kind, c.word, code, cli.ExitOK, h.errb.String())
		}
		if !strings.Contains(h.out.String(), "Type "+c.word+" to confirm:") {
			t.Errorf("%s: prompt does not say 'Type %s to confirm:' (stdout=%q)", c.kind, c.word, h.out.String())
		}
		if len(h.fake.applied) != 1 {
			t.Errorf("%s with %s: ApplyDecision calls=%d, want 1", c.kind, c.word, len(h.fake.applied))
		}

		h2 := newDecideHarness(t, strings.NewReader(c.otherWord+"\n"))
		code = runCLI(t, h2.env, "decide", c.kind, "--target", "cloud", "--fy", "FY25-26")
		if code != cli.ExitFail {
			t.Errorf("%s with %s: exit=%d, want %d", c.kind, c.otherWord, code, cli.ExitFail)
		}
		if len(h2.fake.applied) != 0 {
			t.Errorf("%s with %s: ApplyDecision called, want no call", c.kind, c.otherWord)
		}
		if !strings.Contains(h2.out.String(), "Not confirmed. AAM Backup changed nothing.") {
			t.Errorf("%s with %s: missing 'Not confirmed. AAM Backup changed nothing.' (stdout=%q)", c.kind, c.otherWord, h2.out.String())
		}
	}
}

// CLI-024 (M4 half): the CLI hands --fy, --from-run and the actor to ApplyDecision unchanged, and extend_final
// without --from-run keeps FromRunID 0 (the web-only from_run rule of 17 s6.9 step 2 does not apply to the CLI).
func TestCLI024M4_DecideRequestPassthrough(t *testing.T) {
	h := newDecideHarness(t, nil)
	if code := runCLI(t, h.env, "decide", "extend_final", "--target", "cloud", "--fy", "FY25-26", "--yes"); code != cli.ExitOK {
		t.Fatalf("extend_final exit=%d, want %d (stderr=%q)", code, cli.ExitOK, h.errb.String())
	}
	if len(h.fake.applied) != 1 {
		t.Fatalf("extend_final ApplyDecision calls=%d, want 1", len(h.fake.applied))
	}
	if got := h.fake.applied[0]; got.Kind != "extend_final" || got.Target != "cloud" || got.FY != "FY25-26" ||
		got.FromRunID != 0 || got.Actor != decideActor {
		t.Errorf("extend_final request=%+v, want kind extend_final, target cloud, fy FY25-26, from_run 0, actor %q", got, decideActor)
	}

	h2 := newDecideHarness(t, nil)
	if code := runCLI(t, h2.env, "decide", "retire_folder", "--target", "cloud", "--fy", "FY25-26", "--from-run", "7", "--yes"); code != cli.ExitOK {
		t.Fatalf("retire_folder exit=%d, want %d (stderr=%q)", code, cli.ExitOK, h2.errb.String())
	}
	if len(h2.fake.prepared) != 1 || h2.fake.prepared[0].FromRunID != 7 || h2.fake.prepared[0].FY != "FY25-26" {
		t.Errorf("retire_folder PrepareDecision requests=%+v, want one with from_run 7 and fy FY25-26", h2.fake.prepared)
	}
	if len(h2.fake.applied) != 1 || h2.fake.applied[0].Kind != "retire_folder" || h2.fake.applied[0].FromRunID != 7 {
		t.Errorf("retire_folder ApplyDecision requests=%+v, want one retire_folder with from_run 7", h2.fake.applied)
	}
}

// CLI-024 (M4 half, real runner): `decide extend_final` on the held previous FY sets it active for 7 days
// from max(old deadline, today) (05 s6.8: 2026-11-20 vs today 2026-11-29 -> 2026-12-06), writes fy_active_since,
// and stores one USED decision row created by cli:<user>. Closing the final incident is checked in notify tests.
func TestCLI024M4_ExtendFinalRealRunner(t *testing.T) {
	h, n := newRealFYHarness(t, strings.NewReader("EXTEND\n"))
	seedPrevFYHeld(t, h.db)

	code := runCLI(t, h.env, "decide", "extend_final", "--target", "cloud", "--fy", "FY25-26")
	if code != cli.ExitOK {
		t.Fatalf("exit=%d, want %d (stdout=%q stderr=%q)", code, cli.ExitOK, h.out.String(), h.errb.String())
	}
	if got := fySetting(t, h.db, "fy_state:cloud:FY25-26"); got != "active" {
		t.Errorf("fy_state=%q, want active", got)
	}
	if got := fySetting(t, h.db, "final_deadline:cloud:FY25-26"); got != "2026-12-06" {
		t.Errorf("final_deadline=%q, want 2026-12-06 (max(2026-11-20, 2026-11-29) + 7 days)", got)
	}
	if fySetting(t, h.db, "fy_active_since:cloud:FY25-26") == "" {
		t.Errorf("fy_active_since not written")
	}

	m := savedDecisionRE.FindStringSubmatch(h.out.String())
	if m == nil {
		t.Fatalf("stdout missing 'Saved (decision <id>).': %q", h.out.String())
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	d, err := h.db.GetDecision(context.Background(), id)
	if err != nil {
		t.Fatalf("GetDecision(%d): %v", id, err)
	}
	if d.Kind != "extend_final" || d.State != "USED" || d.FY != "FY25-26" || d.CreatedBy != decideActor {
		t.Errorf("decision row kind=%q state=%q fy=%q created_by=%q, want extend_final / USED / FY25-26 / %q",
			d.Kind, d.State, d.FY, d.CreatedBy, decideActor)
	}

	// 07 s6.18: extend_final closes the final and retired_changed incidents of (cloud, FY25-26) with note decision.
	if len(n.closes) != 1 || n.closes[0][0] != "cloud" || n.closes[0][1] != "FY25-26" || n.closes[0][2] != "decision" {
		t.Errorf("CloseFor calls=%q, want one call for cloud / FY25-26 / decision", n.closes)
	}
}

// CLI-024 (M4 half, real runner): `decide retire_folder` on the held previous FY (CLI resolution of 17 s6.9.1:
// held -> final_deadline, no from_run) writes state retired and fy_retired_at, one RETIRED run row with
// status_reason accepted, and one USED decision row.
func TestCLI024M4_RetireFolderHeldRealRunner(t *testing.T) {
	h, n := newRealFYHarness(t, strings.NewReader("RETIRE\n"))
	seedPrevFYHeld(t, h.db)

	code := runCLI(t, h.env, "decide", "retire_folder", "--target", "cloud", "--fy", "FY25-26")
	if code != cli.ExitOK {
		t.Fatalf("exit=%d, want %d (stdout=%q stderr=%q)", code, cli.ExitOK, h.out.String(), h.errb.String())
	}
	if got := fySetting(t, h.db, "fy_state:cloud:FY25-26"); got != "retired" {
		t.Errorf("fy_state=%q, want retired", got)
	}
	if fySetting(t, h.db, "fy_retired_at:cloud:FY25-26") == "" {
		t.Errorf("fy_retired_at not written")
	}

	tgt := "cloud"
	runs, err := h.db.ListRuns(context.Background(), store.RunFilter{Target: &tgt, Limit: 50})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	var retired []store.Run
	for _, r := range runs {
		if r.Status == "RETIRED" && r.FY == "FY25-26" {
			retired = append(retired, r)
		}
	}
	if len(retired) != 1 {
		t.Fatalf("RETIRED rows for cloud FY25-26=%d, want 1", len(retired))
	}
	if retired[0].StatusReason == nil || *retired[0].StatusReason != "accepted" {
		t.Errorf("RETIRED status_reason=%v, want accepted (held -> final_deadline)", retired[0].StatusReason)
	}

	m := savedDecisionRE.FindStringSubmatch(h.out.String())
	if m == nil {
		t.Fatalf("stdout missing 'Saved (decision <id>).': %q", h.out.String())
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	d, err := h.db.GetDecision(context.Background(), id)
	if err != nil {
		t.Fatalf("GetDecision(%d): %v", id, err)
	}
	if d.Kind != "retire_folder" || d.State != "USED" || d.CreatedBy != decideActor {
		t.Errorf("decision row kind=%q state=%q created_by=%q, want retire_folder / USED / %q", d.Kind, d.State, d.CreatedBy, decideActor)
	}
	if len(n.closes) != 1 || n.closes[0][1] != "FY25-26" || n.closes[0][2] != "decision" {
		t.Errorf("CloseFor calls=%q, want one call for FY25-26 / decision", n.closes)
	}
}

// CLI-024 (M4 half, real runner): the previous-FY rule (ER-13, 07 s6.18) refuses both kinds for the current
// FY and for an older FY: exit 1, "Not saved:", no state change and no decision row.
func TestCLI024M4_DecideRefusedOutsidePrevFY(t *testing.T) {
	for _, c := range []struct{ kind, fy, word string }{
		{"extend_final", "FY24-25", "EXTEND"},
		{"retire_folder", "FY24-25", "RETIRE"},
		{"extend_final", "FY26-27", "EXTEND"},
		{"retire_folder", "FY26-27", "RETIRE"},
	} {
		h, n := newRealFYHarness(t, strings.NewReader(c.word+"\n"))
		code := runCLI(t, h.env, "decide", c.kind, "--target", "cloud", "--fy", c.fy)
		if code != cli.ExitFail {
			t.Errorf("%s %s: exit=%d, want %d (stdout=%q)", c.kind, c.fy, code, cli.ExitFail, h.out.String())
		}
		if !strings.Contains(h.errb.String(), "Not saved:") {
			t.Errorf("%s %s: stderr missing 'Not saved:' (stderr=%q)", c.kind, c.fy, h.errb.String())
		}
		if strings.Contains(h.out.String(), "Saved (decision") {
			t.Errorf("%s %s: printed a success line", c.kind, c.fy)
		}
		if got := fySetting(t, h.db, "fy_state:cloud:"+c.fy); got != "" {
			t.Errorf("%s %s: fy_state=%q, want unchanged (absent)", c.kind, c.fy, got)
		}
		if _, err := h.db.GetDecision(context.Background(), 1); err == nil {
			t.Errorf("%s %s: a decision row exists, want none", c.kind, c.fy)
		}
		if len(n.closes) != 0 {
			t.Errorf("%s %s: CloseFor called %d times, want 0", c.kind, c.fy, len(n.closes))
		}
	}
}
