package runner_test

// Year-handling rules that the FY audit (docs/research/2026-12-03_fy_audit.md) lists as implemented but
// untested. Rules: P13, P30, P71, P179 (retired years untouched), R5, FY-7, P33/FY-9, held decisions (P139),
// simulation rows 50-64. These drive the real runner over the pipeline rig (real store, scripted rclone).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
)

const (
	yrPrev = "FY25-26"
	yrCur  = "FY26-27"
	yrNext = "FY27-28"
)

// yrSeed writes the stored previous-FY state of tgt (state, active since, final deadline, optional retired at).
func yrSeed(t *testing.T, g *pipeRig, tgt, state, retiredAt string) {
	t.Helper()
	kv := map[string]string{
		store.KeyFYState(tgt, yrPrev):       state,
		store.KeyFYActiveSince(tgt, yrPrev): "2026-04-01T00:00:00+05:30",
		store.KeyFinalDeadline(tgt, yrPrev): "2026-04-30",
	}
	if retiredAt != "" {
		kv[store.KeyFYRetiredAt(tgt, yrPrev)] = retiredAt
	}
	mpSeed(t, g.env, kv)
}

func yrState(t *testing.T, g *pipeRig, tgt string) string {
	t.Helper()
	v, _ := mpGetSetting(t, g.env, store.KeyFYState(tgt, yrPrev))
	return v
}

func yrHasRetiredAt(t *testing.T, g *pipeRig, tgt string) bool {
	t.Helper()
	_, ok := mpGetSetting(t, g.env, store.KeyFYRetiredAt(tgt, yrPrev))
	return ok
}

// yrOccurrence writes one scheduled backup occurrence of tgt at the rig clock's now. The passes are derived
// by the runner itself (spec 07 s6.1 step 3), so the test sees which years it chooses.
func yrOccurrence(t *testing.T, g *pipeRig, tgt string) []store.Run {
	t.Helper()
	ctx := context.Background()
	now := g.env.Clock.Now()
	dl := now.Add(3 * time.Hour)
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{
			Job: "backup", Target: tgt, ScheduledFor: now, Trigger: "scheduled", DeadlineAt: &dl, EnqueuedAt: now,
		})
		return err
	}); err != nil {
		t.Fatalf("WriteOccurrence: %v", err)
	}
	var rows []store.Run
	for _, id := range res.RowIDs {
		rows = append(rows, g.row(id))
	}
	return rows
}

func yrFYs(rows []store.Run) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.FY)
	}
	return out
}

func yrWantFYs(t *testing.T, rows []store.Run, want ...string) {
	t.Helper()
	got := yrFYs(rows)
	if len(got) != len(want) {
		t.Fatalf("passes = %v, want %v", got, want)
	}
	seen := map[string]bool{}
	for _, f := range got {
		seen[f] = true
	}
	for _, w := range want {
		if !seen[w] {
			t.Fatalf("passes = %v, want %v", got, want)
		}
	}
}

// yrNothingMentions fails when any rclone call of the rig has the folder name in any argument.
func yrNothingMentions(t *testing.T, g *pipeRig, fyName string) {
	t.Helper()
	g.tool.mu.Lock()
	defer g.tool.mu.Unlock()
	for _, c := range g.tool.calls {
		for _, a := range c.Args {
			if strings.Contains(a, fyName) {
				t.Fatalf("rclone step %q reached %s: arg %q (a retired year is never synced or deleted)", c.Step, fyName, a)
			}
		}
	}
}

func yrBothTargets() []target.Target {
	return []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}, nasTarget()}
}

// Rule P13, P30, P71, P179 (sim row 62): a retired year gets no pass, and no rclone call (sync, delete,
// version move, check) names its folder, on either destination, whether or not staff still have the
// folder or edited it after retirement.
func TestYearRules_RetiredYearNeverTouched(t *testing.T) {
	retiredAt := "2026-05-02T10:00:00+05:30"
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, g *pipeRig)
	}{
		{"folder_still_there", func(*testing.T, *pipeRig) {}},
		{"folder_edited_after_retire", func(t *testing.T, g *pipeRig) {
			if err := os.WriteFile(filepath.Join(g.src, yrPrev, "late.txt"), []byte("edit"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"folder_deleted_after_retire", func(t *testing.T, g *pipeRig) {
			if err := os.RemoveAll(filepath.Join(g.src, yrPrev)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{years: []string{yrPrev, yrCur}, targets: yrBothTargets()})
			for _, tgt := range []string{"cloud", "nas"} {
				yrSeed(t, g, tgt, "retired", retiredAt)
			}
			tc.setup(t, g)
			for _, tgt := range []string{"cloud", "nas"} {
				rows := yrOccurrence(t, g, tgt)
				yrWantFYs(t, rows, yrCur)
				g.run(context.Background(), rows[0])
				g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
				if got := yrState(t, g, tgt); got != "retired" {
					t.Fatalf("%s fy_state = %q, want retired", tgt, got)
				}
			}
			yrNothingMentions(t, g, yrPrev)
			if n := len(g.tool.steps("transfer")); n != 2 {
				t.Fatalf("transfers = %d, want 2 (current year only, one per destination)", n)
			}
		})
	}
}

// R5, through the real runner and fystate path: a previous-year pass that ends in any status other than
// SUCCESS (skipped files, partial, failed) never retires the year; the next clean night still can.
func TestYearRules_R5_NonSuccessNeverRetires(t *testing.T) {
	cases := []struct {
		name   string
		step   pStep
		wantSt string
	}{
		{"skipped_files", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnLocked("Ledger.xlsx"), lnNotDeleting(), lnStats(1, 1, 0)}}, "SKIPPED_FILES"},
		{"partial", pStep{exit: 1, log: []map[string]any{lnLocked("a.txt"), {"level": "error", "msg": "something new", "object": "b.txt"}, lnStats(0, 2, 0)}}, "PARTIAL"},
		{"failed", pStep{exit: 3, log: []map[string]any{{"level": "error", "msg": "error reading source root directory: not found"}, lnStats(0, 1, 0)}}, "FAILED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{years: []string{yrPrev, yrCur}, probe: unreadable})
			yrSeed(t, g, "cloud", "active", "")
			g.tool.on("transfer", tc.step, tc.step) // current and previous pass both see the problem

			rows := yrOccurrence(t, g, "cloud")
			yrWantFYs(t, rows, yrCur, yrPrev)
			g.run(context.Background(), rows[0])
			for _, r := range rows {
				if got := g.row(r.ID).Status; got != tc.wantSt {
					t.Fatalf("precondition: %s pass status = %s, want %s", r.FY, got, tc.wantSt)
				}
			}
			if got := yrState(t, g, "cloud"); got != "active" {
				t.Fatalf("fy_state = %q after a %s pass, want active (R5)", got, tc.wantSt)
			}
			if yrHasRetiredAt(t, g, "cloud") {
				t.Fatalf("fy_retired_at written after a %s pass", tc.wantSt)
			}

			// The next night the folder is still a pass and a clean run retires it.
			g.env.Clock.Advance(24 * time.Hour)
			rows = yrOccurrence(t, g, "cloud")
			yrWantFYs(t, rows, yrCur, yrPrev)
			g.run(context.Background(), rows[0])
			for _, r := range rows {
				g.wantStatus(r.ID, "SUCCESS", "*", "")
			}
			if got := yrState(t, g, "cloud"); got != "retired" {
				t.Fatalf("fy_state = %q after a clean SUCCESS night, want retired", got)
			}
		})
	}
}

// FY-7: a good previous-year pass on the NAS retires the year on the NAS only. The cloud keeps it active
// and still gets a pass for it.
func TestYearRules_FY7_RetireOnNASNotOnCloud(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{yrPrev, yrCur}, targets: yrBothTargets()})
	yrSeed(t, g, "cloud", "active", "")
	yrSeed(t, g, "nas", "active", "")

	rows := yrOccurrence(t, g, "nas")
	yrWantFYs(t, rows, yrCur, yrPrev)
	g.run(context.Background(), rows[0])
	for _, r := range rows {
		g.wantStatus(r.ID, "SUCCESS", "*", "")
	}
	if got := yrState(t, g, "nas"); got != "retired" {
		t.Fatalf("nas fy_state = %q, want retired", got)
	}
	if got := yrState(t, g, "cloud"); got != "active" {
		t.Fatalf("cloud fy_state = %q after the NAS retired, want active (FY-7)", got)
	}
	if yrHasRetiredAt(t, g, "cloud") {
		t.Fatalf("cloud fy_retired_at written by a NAS run")
	}

	// Cloud still builds a pass for the year; NAS does not.
	yrWantFYs(t, yrOccurrence(t, g, "cloud"), yrCur, yrPrev)
	yrWantFYs(t, yrOccurrence(t, g, "nas"), yrCur)
}

// P33 / FY-9 (sim row 60): installed in April, the previous year is retired by the install floor on every
// destination and is never backed up, although its folder is there.
func TestYearRules_P33_InstalledInAprilNeverBacksUpPreviousYear(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{yrPrev, yrCur}, targets: yrBothTargets()})
	installed := mpAt(2026, time.April, 10, 9, 0)
	mpSeedInstalled(t, g.env, installed)
	g.env.Clock.Set(mpAt(2026, time.April, 20, 23, 0))

	for _, tgt := range []string{"cloud", "nas"} {
		rows := yrOccurrence(t, g, tgt)
		yrWantFYs(t, rows, yrCur)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
		if got := yrState(t, g, tgt); got != "retired" {
			t.Fatalf("%s fy_state = %q, want retired by the install floor", tgt, got)
		}
		if at := mpGetStamp(t, g.env, store.KeyFYRetiredAt(tgt, yrPrev)); !at.Equal(installed) {
			t.Fatalf("%s fy_retired_at = %v, want installed_at %v", tgt, at, installed)
		}
	}
	yrNothingMentions(t, g, yrPrev)

	// Control: installed before 1 April, the same folder is a previous-year pass.
	g2 := newPipeRig(t, pipeOpts{years: []string{yrPrev, yrCur}})
	mpSeedInstalled(t, g2.env, mpAt(2026, time.March, 20, 9, 0))
	g2.env.Clock.Set(mpAt(2026, time.April, 20, 23, 0))
	yrWantFYs(t, yrOccurrence(t, g2, "cloud"), yrCur, yrPrev)
}

// Held (P15, P139, C2): `aam decide extend_final` makes the year active again and a good run then
// retires it; `aam decide retire_folder` retires a held year at once, with no run and no rclone call.
func TestYearRules_HeldDecisions(t *testing.T) {
	ctx := context.Background()
	held := func(t *testing.T) *pipeRig {
		g := newPipeRig(t, pipeOpts{years: []string{yrPrev, yrCur}})
		yrSeed(t, g, "cloud", "held", "")
		g.env.Clock.Set(mpAt(2026, time.May, 3, 23, 0))
		return g
	}

	t.Run("extend_final_then_good_run_retires", func(t *testing.T) {
		g := held(t)
		yrWantFYs(t, yrOccurrence(t, g, "cloud"), yrCur) // held: no previous-year pass
		if _, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{
			Kind: runner.KindExtendFinal, Target: "cloud", FY: yrPrev, Actor: "cli:HOST\\admin"}); err != nil {
			t.Fatalf("extend_final: %v", err)
		}
		if got := yrState(t, g, "cloud"); got != "active" {
			t.Fatalf("fy_state after extend_final = %q, want active", got)
		}
		g.env.Clock.Advance(time.Hour)
		rows := yrOccurrence(t, g, "cloud")
		yrWantFYs(t, rows, yrCur, yrPrev)
		g.run(ctx, rows[0])
		for _, r := range rows {
			g.wantStatus(r.ID, "SUCCESS", "*", "")
		}
		if got := yrState(t, g, "cloud"); got != "retired" {
			t.Fatalf("fy_state after a good run = %q, want retired", got)
		}
	})

	t.Run("retire_folder_retires_without_a_run", func(t *testing.T) {
		g := held(t)
		res, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{
			Kind: runner.KindRetireFolder, Target: "cloud", FY: yrPrev, Actor: "cli:HOST\\admin"})
		if err != nil {
			t.Fatalf("retire_folder: %v", err)
		}
		if got := yrState(t, g, "cloud"); got != "retired" {
			t.Fatalf("fy_state after retire_folder = %q, want retired", got)
		}
		if !yrHasRetiredAt(t, g, "cloud") {
			t.Fatalf("fy_retired_at not written")
		}
		if got := g.row(res.RetiredRunID).Status; got != "RETIRED" {
			t.Fatalf("decision row status = %s, want RETIRED", got)
		}
		if n := len(g.tool.calls); n != 0 {
			t.Fatalf("rclone calls = %d, want 0 (retire needs no run)", n)
		}
		g.env.Clock.Advance(time.Hour)
		yrWantFYs(t, yrOccurrence(t, g, "cloud"), yrCur)
	})
}

// Sim row 64: a FILE named like next year's folder. Nothing may be created over it. The year passes still
// derive and run for the other years; the next-year pass for the fake name must fail with a named fault,
// never touch the file and never stop the current year.
func TestYearRules_FileNamedLikeNextYearFolder(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{yrCur}})
	fileName := filepath.Join(g.src, yrNext)
	if err := os.WriteFile(fileName, []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	yrSeed(t, g, "cloud", "retired", "2026-05-02T10:00:00+05:30")
	g.env.Clock.Set(mpAt(2027, time.January, 2, 23, 0))

	rows := yrOccurrence(t, g, "cloud")
	yrWantFYs(t, rows, yrCur, yrNext)
	g.run(context.Background(), rows[0])

	for _, r := range rows {
		got := g.row(r.ID)
		if r.FY == yrCur {
			g.wantStatus(r.ID, "SUCCESS", "*", "")
			continue
		}
		t.Logf("%s pass: %s fault %v", r.FY, got.Status, bdPtr(got.FaultCode))
		if got.Status == "SUCCESS" {
			t.Fatalf("%s pass over a plain file = SUCCESS, want a failure with a named fault", r.FY)
		}
		if got.FaultCode == nil || *got.FaultCode == "" {
			t.Fatalf("%s pass over a plain file ended %s with no fault code; want a named fault", r.FY, got.Status)
		}
	}
	fi, err := os.Stat(fileName)
	if err != nil || fi.IsDir() {
		t.Fatalf("%s was replaced (err %v); the file must stay a file", fileName, err)
	}
	for _, c := range g.tool.steps("transfer") {
		if strings.HasSuffix(strings.TrimRight(c.Args[1], `\/`), yrNext) {
			t.Fatalf("a transfer read the plain file %s as a year folder", c.Args[1])
		}
	}
}
