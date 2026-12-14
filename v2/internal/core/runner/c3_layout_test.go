package runner_test

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
)

// c3Night writes and runs one night of target at at, with one row per year in fy mode (FY26-27) or one
// whole-folder row, and returns the rows.
func (g *pipeRig) c3Night(targetName string, at time.Time) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	passes := []runner.PassSpec{{FY: "", Order: 0}}
	if g.cfg.Source.Mode == "fy" {
		passes = []runner.PassSpec{{FY: "FY26-27", Order: 0}}
	}
	g.env.Clock.Set(at)
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: at,
			Trigger: "scheduled", Passes: passes, EnqueuedAt: at})
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
	g.run(ctx, g.row(res.RowIDs[0]))
	var rows []store.Run
	for _, id := range res.RowIDs {
		rows = append(rows, g.row(id))
	}
	return rows
}

func (g *pipeRig) c3Layout(targetName string) string {
	g.t.Helper()
	v, _, err := g.env.DB.GetSetting(context.Background(), store.KeySourceMode(targetName))
	if err != nil {
		g.t.Fatal(err)
	}
	return v
}

// c3StepsSince returns the rclone steps called from call number from on.
func (g *pipeRig) c3StepsSince(from int) []string {
	g.tool.mu.Lock()
	defer g.tool.mu.Unlock()
	var out []string
	for _, c := range g.tool.calls[from:] {
		out = append(out, c.Step)
	}
	return out
}

// #19 (P260), through the real backup run: an install whose destination holds year folders (the layout is stored
// by its first good night, as after an upgrade) is switched to whole-folder mode by a hand edit. The next night is
// BLOCKED AAM-DST-15 after the marker check, with nothing written, copied or deleted. Pointing the destination at a
// new, empty place and approving it (the existing new-place flow) stores the new layout, and the backups go on.
func TestC3LayoutSwitchBlocksUntilNewPlace(t *testing.T) {
	if guard.CodeLayoutChanged != faults.CodeDST15 {
		t.Fatalf("guard code %s != faults %s", guard.CodeLayoutChanged, faults.CodeDST15)
	}
	g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, targets: []target.Target{nasTarget()}, realNotify: true})
	night := bdT0
	if g.c3Layout("nas") != "" {
		t.Fatalf("layout stored before any run")
	}
	rows := g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	if got := g.c3Layout("nas"); got != "fy" {
		t.Fatalf("layout after the first good night = %q, want fy", got)
	}

	// The mode is changed by hand: blocked, the destination untouched.
	g.cfg.Source.Mode = "whole_drive"
	night = night.Add(24 * time.Hour)
	from := len(g.c3StepsSince(0))
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "BLOCKED", "target", faults.CodeDST15)
	for _, s := range g.c3StepsSince(from) {
		if s != "probe" && s != "marker_read" {
			t.Fatalf("rclone step %q after the layout changed; want only the marker check (steps %v)", s, g.c3StepsSince(from))
		}
	}
	if got := g.c3Layout("nas"); got != "fy" {
		t.Fatalf("layout after the block = %q, want fy (unchanged)", got)
	}
	// A second night, still switched: blocked again. The DST-15 incident stays open: one ACTION mail in all and no
	// RESOLVED mail (the layout block records TARGET PASS, which must not close it).
	night = night.Add(24 * time.Hour)
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "BLOCKED", "target", faults.CodeDST15)
	dst15, _ := faults.Lookup(faults.CodeDST15)
	action, resolved := 0, 0
	for _, m := range *g.mails {
		if strings.Contains(m.Subject, "RESOLVED") {
			resolved++
		} else if strings.Contains(m.Subject, dst15.Title) {
			action++
		}
	}
	if action != 1 || resolved != 0 {
		t.Fatalf("after two blocked nights: DST-15 mails %d, RESOLVED mails %d, want 1 and 0", action, resolved)
	}

	// Approving another place that already holds files (another marker, DST-08) does not convert it: still
	// AAM-DST-15, with no adopt and nothing written.
	g.tool.guard.markerStdout = `{"marker_id":"m2"}`
	night = night.Add(24 * time.Hour)
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "BLOCKED", "target", faults.CodeDST08)
	if _, err := g.r.ApplyDecision(context.Background(), runner.DecisionRequest{Kind: "adopt_target", Target: "nas", Actor: "web:admin"}); err != nil {
		t.Fatalf("approve the populated place: %v", err)
	}
	night = night.Add(24 * time.Hour)
	from = len(g.c3StepsSince(0))
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "BLOCKED", "target", faults.CodeDST15)
	for _, s := range g.c3StepsSince(from) {
		if s != "probe" && s != "marker_read" {
			t.Fatalf("rclone step %q at an approved populated place in the other layout (steps %v)", s, g.c3StepsSince(from))
		}
	}
	if got := g.c3Layout("nas"); got != "fy" {
		t.Fatalf("layout after approving a populated place = %q, want fy (never converted in place)", got)
	}

	// The way out: a new, empty place (no marker), which blocks as a new target until it is approved.
	g.tool.guard.probeStdout = `[]`
	g.tool.guard.markerStdout = ""
	g.tool.guard.sizeStdout = `{"count":0,"bytes":0}`
	night = night.Add(24 * time.Hour)
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "BLOCKED", "target", faults.CodeDST09)
	if _, err := g.r.ApplyDecision(context.Background(), runner.DecisionRequest{Kind: "adopt_target", Target: "nas", Actor: "web:admin"}); err != nil {
		t.Fatalf("approve the new place: %v", err)
	}
	night = night.Add(24 * time.Hour)
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	if got := g.c3Layout("nas"); got != "whole_drive" {
		t.Fatalf("layout after the new place was adopted = %q, want whole_drive", got)
	}
	// The new place now holds the marker the adopt wrote: the next night runs, in the stored layout.
	g.tool.guard.probeStdout = `[{"Name":".AAM_TARGET_MOUNTED","IsDir":false}]`
	night = night.Add(24 * time.Hour)
	rows = g.c3Night("nas", night)
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
}

// #44 (E2E-04), through the real backup run: a year row left over from before a switch to whole-folder mode ends
// FAILED AAM-SYS-13 without any rclone call, with the plain reason in its detail, instead of syncing the whole
// source into the year folder.
func TestC3LeftoverYearRowRunsNoRclone(t *testing.T) {
	g := newPipeRig(t, pipeOpts{mode: "whole_drive", targets: []target.Target{nasTarget()}})
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: "nas", ScheduledFor: bdT0,
			Trigger: "scheduled", Passes: []runner.PassSpec{{FY: "FY26-27", Order: 0}}, EnqueuedAt: bdT0})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	g.run(ctx, g.row(res.RowIDs[0]))
	g.wantStatus(res.RowIDs[0], "FAILED", "fault", faults.CodeSYS13)
	if steps := g.c3StepsSince(0); len(steps) != 0 {
		t.Fatalf("rclone steps %v for a leftover year row, want none", steps)
	}
	if d := g.detail(res.RowIDs[0]); d["layout_mismatch"] != "left over from the other source layout" {
		t.Fatalf("detail %v, want the layout_mismatch reason", d)
	}
}

// Test-write leftovers (A3): in whole-folder mode the destination root is the synced tree. AAM's own test files
// there are excluded from the sync, the destination count and the checks, so a leftover is never deleted, moved
// to `_versions` or counted.
func TestC3ProbeLeftoversExcludedInWholeFolderMode(t *testing.T) {
	g := newPipeRig(t, pipeOpts{mode: "whole_drive", targets: []target.Target{nasTarget()}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	seen := map[string]bool{}
	g.tool.mu.Lock()
	calls := append([]rcloneCall(nil), toCalls(g.tool)...)
	g.tool.mu.Unlock()
	for _, c := range calls {
		// The quick check reads an explicit file list (--files-from-raw takes no filter); the full check and the
		// audit use the same tree filter as the sync (rclone argv tests).
		if c.step != "transfer" && c.step != "size" {
			continue
		}
		seen[c.step] = true
		for _, want := range []string{"/.aam_write_test_*", "/.aam-install-canary-*", "/.aam-install-probe"} {
			if !hasExclude(c.args, want) {
				t.Errorf("%s argv has no --exclude %s: %v", c.step, want, c.args)
			}
		}
	}
	if !seen["transfer"] || !seen["size"] {
		t.Fatalf("steps seen %v, want transfer and size", seen)
	}
	for _, rule := range []string{"/.aam_write_test_*", "/.aam-install-canary-*", "/.aam-install-probe"} {
		if !slices.Contains(runner.G1Ignore(true), rule) {
			t.Errorf("G1Ignore lacks %s", rule)
		}
	}
}

type rcloneCall struct {
	step string
	args []string
}

func toCalls(p *pipeTool) []rcloneCall {
	var out []rcloneCall
	for _, c := range p.calls {
		out = append(out, rcloneCall{c.Step, c.Args})
	}
	return out
}

func hasExclude(args []string, rule string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--exclude" && args[i+1] == rule {
			return true
		}
	}
	return false
}

// #101(d), through the real backup run: the destination's stored layout (#19) cannot be read. A missing measurement
// is never "assume fine": the pass fails closed (FAILED AAM-SYS-13) before any rclone call and does not write a
// layout over the one it could not read.
func TestC3LayoutUnreadableFailsClosed(t *testing.T) {
	for _, mode := range []string{"fy", "whole_drive"} {
		t.Run(mode, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{mode: mode, years: []string{"FY26-27"}, targets: []target.Target{nasTarget()}})
			key := store.KeySourceMode("nas")
			unreadableSetting(t, g.env.Paths.DB(), key)
			rows := g.c3Night("nas", bdT0)
			g.wantStatus(rows[0].ID, "FAILED", "fault", faults.CodeSYS13)
			if steps := g.c3StepsSince(0); len(steps) != 0 {
				t.Fatalf("rclone steps %v with the layout unreadable, want none", steps)
			}
			raw, err := sql.Open("sqlite", "file:"+g.env.Paths.DB())
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			var v string
			if err := raw.QueryRow(`SELECT value FROM settings_real WHERE "key" = ?`, key).Scan(&v); err != nil || v != "0" {
				t.Fatalf("stored layout = %q (%v), want the unreadable value left as it was", v, err)
			}
		})
	}
}

// #96, through the real backup run and the real notifier: the leftover year row's AAM-SYS-13 incident is raised
// without its year in whole-folder mode, so the next good whole-folder night closes it. With the year it matched no
// row of the status page and never closed (a lasting red "Open problem" row and an AT RISK report).
func TestC3LeftoverYearIncidentClosesOnGoodWholeNight(t *testing.T) {
	g := newPipeRig(t, pipeOpts{mode: "whole_drive", targets: []target.Target{nasTarget()}, realNotify: true})
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: "nas", ScheduledFor: bdT0,
			Trigger: "scheduled", Passes: []runner.PassSpec{{FY: "FY26-27", Order: 0}}, EnqueuedAt: bdT0})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	g.env.Clock.Set(bdT0)
	g.run(ctx, g.row(res.RowIDs[0]))
	g.wantStatus(res.RowIDs[0], "FAILED", "fault", faults.CodeSYS13)
	open := func() []store.Incident {
		t.Helper()
		incs, err := g.env.DB.OpenIncidents(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []store.Incident
		for _, inc := range incs {
			if inc.FaultCode == faults.CodeSYS13 {
				out = append(out, inc)
			}
		}
		return out
	}
	if got := open(); len(got) != 1 || got[0].Target != "nas" || got[0].FY != "" {
		t.Fatalf("open AAM-SYS-13 incidents after the leftover row = %+v, want one for nas with no year", got)
	}
	rows := g.c3Night("nas", bdT0.Add(24*time.Hour))
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	if got := open(); len(got) != 0 {
		t.Fatalf("open AAM-SYS-13 incidents after a good whole-folder night = %+v, want none", got)
	}
}
