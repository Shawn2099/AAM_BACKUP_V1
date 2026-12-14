package runner_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/target"
)

// #61 and #62 through the real runner, store and notify, with the real source probe (the rig's default). The
// first NAS sync logs the real v1.76.0 lines (rclone/testdata/real/l1_bad_names_nas.jsonl) of a file and a folder
// whose names hold a lone surrogate, and the share's refusal of a file named NUL. All three are bad names: the
// pass reruns without them, ends SKIPPED_FILES (deletions applied), lists them under unsupported_names, records
// no locked file and opens one AAM-NAM-01. Before 2.1 the probe read the surrogate names as missing (readable),
// refused the rerun and the NUL line was an unknown error: PARTIAL, AAM-RUN-02, deletions withheld.
func TestL1_BadNamesSkippedAsNames(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, realNotify: true, noSnap: true})
	surFile := map[string]any{"level": "error", "objectType": "*local.Object", "object": "Clients/a\uFFFD\uFFFD\uFFFDb.txt",
		"msg": `Failed to copy: failed to open source object: GetFileAttributesEx \\?\D:\Data\FY26-27\Clients\a‛ED‛A0‛80b.txt: The system cannot find the file specified.`}
	surDir := map[string]any{"level": "error", "objectType": "string", "object": "d\uFFFD\uFFFD\uFFFDr",
		"msg": "error reading source directory: directory not found"}
	nul := map[string]any{"level": "error", "objectType": "*local.Object", "object": "WeirdNames/NUL.b5cf14f1.aampartial",
		"msg": `partial file rename failed: CreateFile \\?\UNC\nas\aam_nas\FY26-27\WeirdNames\NUL: Access is denied.`}
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("WeirdNames/CON.txt"), surFile, surDir, nul,
		lnNotDeleting(), lnStats(1, 3, 0)}})
	g.tool.on("rerun", pStep{log: []map[string]any{lnNASDeleted("gone.txt"), lnStats(0, 0, 1)}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")

	rr := g.tool.steps("rerun")
	if len(rr) != 1 {
		t.Fatalf("reruns = %d, want 1", len(rr))
	}
	body, err := os.ReadFile(argAfter(rr[0].Args, "--exclude-from"))
	if want := "/Clients/a\uFFFD\uFFFD\uFFFDb.txt\n/WeirdNames/NUL\n/d\uFFFD\uFFFD\uFFFDr/**\n"; err != nil || string(body) != want {
		t.Fatalf("exclude list %q (%v), want %q", body, err, want)
	}
	var detail struct {
		Unsupported []string `json:"unsupported_names"`
		LockedCount *int     `json:"locked_count"`
	}
	if err := json.Unmarshal([]byte(g.row(rows[0].ID).DetailJSON), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Unsupported) != 3 || detail.LockedCount == nil || *detail.LockedCount != 0 {
		t.Fatalf("unsupported_names = %q, locked_count = %v; want 3 names and 0 locked", detail.Unsupported, detail.LockedCount)
	}
	// P273: the weekly check reads this list to keep NUL out of its NAS comparison; the stored form must match the
	// path the source walk lists.
	if !guard.KeepWeeklyExclude("WeirdNames/NUL", false, detail.Unsupported) {
		t.Fatalf("unsupported_names %q do not keep WeirdNames/NUL out of the weekly check", detail.Unsupported)
	}
	if sk, _ := g.env.DB.SkippedPaths(context.Background(), "nas", "FY26-27"); len(sk) != 0 {
		t.Fatalf("skipped_paths = %+v, want none (not locked files)", sk)
	}
	inc, err := g.env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeNAM01 {
		t.Fatalf("incidents = %+v, want one %s", inc, faults.CodeNAM01)
	}
}
