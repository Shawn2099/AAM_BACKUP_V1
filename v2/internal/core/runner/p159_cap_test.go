package runner_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// P159 through the real runner: 250 names ending in a dot do not hit the 200-path rerun cap, so the pass reruns
// without them and ends SKIPPED_FILES with the deletions applied.
func TestPipeP159_ManyUnsupportedNamesDoNotHitTheRerunCap(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, probe: notFound})
	log := []map[string]any{lnCopied("a.txt")}
	for i := 0; i < 250; i++ {
		log = append(log, lnOddFile(fmt.Sprintf("Clients/n%d.", i)))
	}
	log = append(log, lnNotDeleting(), lnStats(1, 250, 0))
	g.tool.on("transfer", pStep{exit: 1, log: log})
	g.tool.on("rerun", pStep{log: []map[string]any{lnNASDeleted("gone.txt"), lnStats(0, 0, 1)}})
	rows := g.nightOccurrence("cloud", bdT0)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")

	var detail struct {
		Unsupported []string `json:"unsupported_names"`
		Rerun       struct {
			Allowed bool `json:"allowed"`
			Ran     bool `json:"ran"`
		} `json:"rerun"`
	}
	if err := json.Unmarshal([]byte(g.row(rows[0].ID).DetailJSON), &detail); err != nil {
		t.Fatal(err)
	}
	if !detail.Rerun.Allowed || !detail.Rerun.Ran || len(detail.Unsupported) != 250 {
		t.Fatalf("detail = %s", g.row(rows[0].ID).DetailJSON)
	}
}
