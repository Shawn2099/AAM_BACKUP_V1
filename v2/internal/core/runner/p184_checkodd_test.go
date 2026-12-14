package runner_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"aam/internal/core/faults"
)

// oddCheckNight runs one check night whose sync meets names ending in a dot or a space and returns the row id
// and the full check's argv. diff is what the scripted full check reports.
func oddCheckNight(t *testing.T, diff string) (*pipeRig, int64, []string) {
	t.Helper()
	g := newPipeRig(t, pipeOpts{checkNight: true, clockOK: true, probe: notFound})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnOddFile("Clients/report."), lnOddDir("Old "),
		lnNotDeleting(), lnStats(1, 2, 0)}})
	g.tool.on("rerun", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
	exit := 0
	if strings.Contains(diff, "*") || strings.Contains(diff, "+") || strings.Contains(diff, "-") {
		exit = 1
	}
	g.tool.on("full_check", pStep{exit: exit, diff: diff})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	fcs := g.tool.steps("full_check")
	if len(fcs) != 1 {
		t.Fatalf("full checks run = %d, want 1", len(fcs))
	}
	return g, rows[0].ID, fcs[0].Args
}

// P184: the weekly full check skips the names the rerun skipped: it gets the same exclude file, and a night
// with such names and no other difference does not end CHECK_FAILED, so the year can still retire (P83).
func TestPipeP184_FullCheckSkipsOddNames(t *testing.T) {
	g, id, args := oddCheckNight(t, "= a.txt\n")
	file := argAfter(args, "--exclude-from")
	if file == "" {
		t.Fatalf("full check has no --exclude-from: %v", args)
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "/Clients/report.\n/Old /**\n" && string(body) != "/Old /**\n/Clients/report.\n" {
		t.Fatalf("exclude list %q", body)
	}
	rerun := g.tool.steps("rerun")
	if len(rerun) != 1 || argAfter(rerun[0].Args, "--exclude-from") != file {
		t.Fatalf("rerun and full check do not share the list: %v", rerun)
	}
	g.wantStatus(id, "SKIPPED_FILES", "*", "")
	if fc := g.detail(id)["full_check"].(map[string]any); fc["result"] == "failed" {
		t.Fatalf("full_check = %v", fc)
	}
}

// P184: skipping the odd names hides nothing else: a real difference on the same night still fails the check.
func TestPipeP184_RealDifferenceStillFails(t *testing.T) {
	g, id, _ := oddCheckNight(t, "= a.txt\n* b.txt\n- c.txt\n")
	g.wantStatus(id, "CHECK_FAILED", "differences", faults.CodeCHK01)
}
