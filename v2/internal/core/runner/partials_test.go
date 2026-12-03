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
