package runner_test

// P248/P249 (docs/PILOT_PLAN.md T3): whole-folder mode (config source.mode "whole_drive") stays a supported
// choice, so its run-to-mail path is tested like year mode's: a whole-mode night is ONE pass with FY "", and
// deletions over the limit reach notify through the real runner and raise AAM-DEL-01 with FY "" (the year-mode
// equivalents are in runfacts_test.go and pipeline_notify_test.go).

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/core/target"
)

// TestPipeNotify_WholeModeLargeDeletionRaisesDEL01: a whole-mode NAS pass whose deletions (moved into the
// versions folder) are over the limit ends SUCCESS (deletions are applied, never held, P43) and notify opens one
// critical AAM-DEL-01 incident with FY "" and the run's id, and mails it once (SAFE-4).
func TestPipeNotify_WholeModeLargeDeletionRaisesDEL01(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, mode: "whole_drive", targets: []target.Target{nasTarget()}})
	// 6 files moved into the backup dir against 5 files at the destination (the guard tool's count) and the
	// rig's limit (floor 2, 10% of 5): over the limit.
	log := []map[string]any{lnCopied("Clients/new.txt")}
	for i := 0; i < 6; i++ {
		log = append(log, lnNASDeleted(fmt.Sprintf("Clients/gone%d.txt", i)))
	}
	log = append(log, lnStats(1, 0, 6))
	g.tool.on("transfer", pStep{log: log})

	rows := g.occurrence("nas", nil)
	if len(rows) != 1 || rows[0].FY != "" {
		t.Fatalf("whole mode wrote %d rows, first FY %q; want ONE row with FY empty", len(rows), rows[0].FY)
	}
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	row := g.row(rows[0].ID)
	if row.FilesDeleted == nil || *row.FilesDeleted != 6 {
		t.Fatalf("files_deleted = %v, want 6 (detail %s)", row.FilesDeleted, row.DetailJSON)
	}
	if d, _ := g.detail(row.ID)["deletions"].(map[string]any); d == nil || d["over_limit"] != true {
		t.Fatalf("detail.deletions = %v, want over_limit true", g.detail(row.ID)["deletions"])
	}

	inc := openIncidents(t, g, "nas")
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeDEL01 || inc[0].FY != "" || !inc[0].Critical ||
		inc[0].LastRunID == nil || *inc[0].LastRunID != row.ID {
		t.Fatalf("incidents = %+v, want one critical AAM-DEL-01 with FY empty for the run", inc)
	}
	if *g.sends != 1 {
		t.Fatalf("mails sent = %d, want 1", *g.sends)
	}
	if strings.Contains(inc[0].Key, "FY") {
		t.Fatalf("incident key %q names a year in whole mode", inc[0].Key)
	}
}
