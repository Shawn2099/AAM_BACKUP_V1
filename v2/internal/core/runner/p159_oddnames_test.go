package runner_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// lnOddFile and lnOddDir are rclone v1.76.0's lines for a name ending in a dot or a space (P159, E4).
func lnOddFile(p string) map[string]any {
	return map[string]any{"level": "error", "msg": `Failed to copy: failed to open source object: GetFileAttributesEx \\?\D:\Data\FY26-27\` + p + ": The system cannot find the file specified.", "object": p, "objectType": "*local.Object"}
}
func lnOddDir(p string) map[string]any {
	return map[string]any{"level": "error", "msg": "error reading source directory: directory not found", "object": p, "objectType": "string"}
}

// The source probe says "not found" (readable) for every path, as the real probe does for these names: they must
// still be skipped by the rerun, not refused.
func notFound(string, string, bool) (bool, string) { return true, "not_found" }

// P159 through the real runner, store and notify: names ending in a dot or a space make the first sync exit 1
// and withhold deletions; the pass reruns without them (no probe), applies the deletions, ends SKIPPED_FILES (not
// FAILED), records nothing in skipped_paths (no AAM-LCK-01 after 3 nights) and opens one AAM-NAM-01 for the year,
// mailed once; a later clean night closes it.
func TestPipeP159_UnsupportedNamesSkippedNotFailed(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, probe: notFound})
	night := func(at time.Time) store.Run {
		g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnOddFile("Clients/report."), lnOddDir("Old "),
			lnNotDeleting(), lnStats(1, 2, 0)}})
		g.tool.on("rerun", pStep{log: []map[string]any{lnNASDeleted("gone.txt"), lnStats(0, 0, 1)}})
		rows := g.nightOccurrence("cloud", at)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")
		return rows[0]
	}
	var last store.Run
	for i := 0; i < 3; i++ {
		if i > 0 {
			g.env.Clock.Advance(24 * time.Hour)
		}
		last = night(bdT0.Add(time.Duration(i) * 24 * time.Hour))
	}
	var detail struct {
		Unsupported []string `json:"unsupported_names"`
		LockedCount *int     `json:"locked_count"`
		Rerun       struct {
			Allowed bool `json:"allowed"`
			Ran     bool `json:"ran"`
		} `json:"rerun"`
	}
	row := g.row(last.ID)
	if err := json.Unmarshal([]byte(row.DetailJSON), &detail); err != nil {
		t.Fatal(err)
	}
	if !detail.Rerun.Allowed || !detail.Rerun.Ran || len(detail.Unsupported) != 2 || detail.LockedCount == nil || *detail.LockedCount != 0 {
		t.Fatalf("detail = %s", row.DetailJSON)
	}
	if sk, _ := g.env.DB.SkippedPaths(context.Background(), "cloud", "FY26-27"); len(sk) != 0 {
		t.Fatalf("skipped_paths = %+v, want none (not locked files)", sk)
	}
	inc, err := g.env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeNAM01 || inc[0].FY != "FY26-27" || inc[0].FirstMailedAt == nil || inc[0].Sends != 1 {
		t.Fatalf("incidents after three nights = %+v, want one %s mailed once", inc, faults.CodeNAM01)
	}

	// Renamed: the next night is clean and closes it.
	g.env.Clock.Advance(24 * time.Hour)
	g.tool.on("transfer", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
	next := g.nightOccurrence("cloud", bdT0.Add(3*24*time.Hour))
	g.run(context.Background(), next[0])
	g.wantStatus(next[0].ID, "SUCCESS", "*", "")
	if inc, _ := g.env.DB.OpenIncidents(context.Background(), nil); len(inc) != 0 {
		t.Fatalf("incidents after the clean night = %+v", inc)
	}
}
