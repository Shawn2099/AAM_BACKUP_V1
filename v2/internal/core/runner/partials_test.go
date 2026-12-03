package runner_test

import (
	"context"
	"strings"
	"testing"

	"aam/internal/core/target"
	"aam/internal/rclone"
)

// The partial cleanup through the real caller (docs/experiments/2026-12-04_partial_leftovers.md): on the NAS the
// runner deletes rclone's partial leftovers of the year folder after the guards and before the sync, with the
// sync's own destination; the cloud never gets it.

func lnDeleted(p string) map[string]any {
	return map[string]any{"level": "info", "msg": "Deleted", "object": p, "objectType": "*local.Object"}
}

// callIndex returns the position of the first call of step, or -1.
func callIndex(tool *pipeTool, step string) int {
	tool.mu.Lock()
	defer tool.mu.Unlock()
	for i, c := range tool.calls {
		if c.Step == step {
			return i
		}
	}
	return -1
}

func s7aStartData(t *testing.T, recs []tRec) map[string]any {
	t.Helper()
	for _, r := range recs {
		if r.Step == "S7a" && r.Edge == "start" {
			return dataOf(r)
		}
	}
	t.Fatalf("no S7a start:\n%s", fmtRecs(recs))
	return nil
}

func TestPartials_NASCleansBeforeSync(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}})
	g.tool.on("partials", pStep{log: []map[string]any{
		lnDeleted("Ledger Nov.pdf.e460d254.aampartial"),
		lnDeleted("Tally/Data/10000/LinkMgr.900.1cb17fce.aampartial"),
	}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")

	pi, ti, mi := callIndex(g.tool, "partials"), callIndex(g.tool, "transfer"), callIndex(g.tool, "marker_read")
	if pi < 0 || ti < 0 || mi < 0 || !(mi < pi && pi < ti) {
		t.Fatalf("order marker_read=%d partials=%d transfer=%d, want marker < partials < transfer", mi, pi, ti)
	}
	pc := g.tool.steps("partials")
	if len(pc) != 1 {
		t.Fatalf("partials calls = %d, want 1", len(pc))
	}
	tr := g.tool.steps("transfer")[0]
	if pc[0].Args[0] != "delete" || pc[0].Args[1] != tr.Args[2] {
		t.Fatalf("cleanup %q, transfer destination %q: must be the same folder", pc[0].Args[:2], tr.Args[2])
	}
	if !strings.HasSuffix(pc[0].Args[1], `\FY26-27`) || strings.Contains(pc[0].Args[1], "_versions") {
		t.Fatalf("cleanup folder %q, want the year folder in main, never _versions", pc[0].Args[1])
	}
	if argAfter(pc[0].Args, "--include") != rclone.PartialFilter {
		t.Fatalf("cleanup filter %q", argAfter(pc[0].Args, "--include"))
	}
	if argAfter(tr.Args, "--partial-suffix") != rclone.PartialSuffix {
		t.Fatalf("transfer partial suffix %q", argAfter(tr.Args, "--partial-suffix"))
	}
	d, _ := g.detail(rows[0].ID)["partial_cleanup"].(map[string]any)
	if d == nil || d["deleted"] != float64(2) || d["error"] != nil {
		t.Fatalf("detail.partial_cleanup = %v", d)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	sd, _ := s7aStartData(t, recs)["partial_cleanup"].(map[string]any)
	if sd == nil || sd["deleted"] != float64(2) {
		t.Fatalf("S7a start data = %v", s7aStartData(t, recs))
	}
}

func TestPartials_CloudHasNoCleanup(t *testing.T) {
	g := newPipeRig(t, pipeOpts{})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	if n := len(g.tool.steps("partials")); n != 0 {
		t.Fatalf("cloud partials calls = %d, want 0", n)
	}
	if tr := g.tool.steps("transfer")[0]; argAfter(tr.Args, "--partial-suffix") != "" {
		t.Fatalf("cloud transfer has --partial-suffix")
	}
	if g.detail(rows[0].ID)["partial_cleanup"] != nil {
		t.Fatal("cloud detail has partial_cleanup")
	}
}

// A year folder that does not exist yet (first night of a year): rclone delete exits 3; nothing to clean.
func TestPartials_NoFolderIsFine(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}})
	g.tool.on("partials", pStep{exit: 3})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	d, _ := g.detail(rows[0].ID)["partial_cleanup"].(map[string]any)
	if d == nil || d["no_folder"] != true || d["error"] != nil {
		t.Fatalf("detail.partial_cleanup = %v", d)
	}
}

// A failed cleanup is recorded and the sync still runs; the pass status follows the sync.
func TestPartials_FailureDoesNotBlockSync(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}})
	g.tool.on("partials", pStep{exit: 1})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	if len(g.tool.steps("transfer")) != 1 {
		t.Fatal("sync did not run after a failed cleanup")
	}
	d, _ := g.detail(rows[0].ID)["partial_cleanup"].(map[string]any)
	if d == nil || d["error"] != "exit_1" {
		t.Fatalf("detail.partial_cleanup = %v", d)
	}
}

// A stop during the cleanup: the row is ABANDONED, no sync starts, the trace is closed.
func TestPartials_StopDuringCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}})
	g.tool.on("partials", pStep{killed: "stop", hook: cancel})
	rows := g.occurrence("nas", nil)
	g.run(ctx, rows[0])
	g.wantStatus(rows[0].ID, "ABANDONED", "*", "")
	if n := len(g.tool.steps("transfer")); n != 0 {
		t.Fatalf("transfers after a stop in the cleanup = %d", n)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	if starts(recs, "S7a") != 0 {
		t.Fatalf("S7a started after the stop:\n%s", fmtRecs(recs))
	}
}

// The live-drive retry (P175) cleans again before its own sync, with its own log.
func TestPartials_LiveRetryCleansAgain(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: unreadable})
	g.tool.on("transfer", pStep{exit: 3, noStats: true, hook: g.dropSnapshots})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	first, retry := g.tool.steps("partials"), g.tool.steps("live_retry_partials")
	if len(first) != 1 || len(retry) != 1 {
		t.Fatalf("cleanups: first %d, retry %d; want 1 and 1", len(first), len(retry))
	}
	if a, b := argAfter(first[0].Args, "--log-file"), argAfter(retry[0].Args, "--log-file"); a == b || !strings.HasSuffix(b, "live_retry_partials.rclone.jsonl") {
		t.Fatalf("cleanup logs %q and %q, want one each", a, b)
	}
	pi, ti := callIndex(g.tool, "partials"), callIndex(g.tool, "transfer")
	ci, li := callIndex(g.tool, "live_retry_partials"), callIndex(g.tool, "live_retry")
	if !(pi < ti && ti < ci && ci < li) {
		t.Fatalf("order partials=%d transfer=%d live_retry_partials=%d live_retry=%d", pi, ti, ci, li)
	}
	if lr := g.tool.steps("live_retry")[0]; retry[0].Args[1] != lr.Args[2] {
		t.Fatalf("retry cleanup folder %q, retry destination %q", retry[0].Args[1], lr.Args[2])
	}
	checkTrace(t, g.traceRecs())
}
