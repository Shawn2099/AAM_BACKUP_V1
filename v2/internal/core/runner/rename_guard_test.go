package runner

import (
	"fmt"
	"strings"
	"testing"

	"aam/internal/core/guard"
	"aam/internal/rclone"
)

// 200 tracked GCS renames must not trip the large-deletion rule; 200 real deletes must (P174, P43).
func TestLargeDeletionRenamesVersusDeletes(t *testing.T) {
	var ren, del []string
	for i := 0; i < 200; i++ {
		old, nu := fmt.Sprintf("d/f%03d.bin", i), fmt.Sprintf("FY2026-27/d/f%03d.bin", i)
		ren = append(ren,
			fmt.Sprintf(`{"level":"info","msg":"Copied (server-side copy) to: %s","object":%q}`, nu, old),
			fmt.Sprintf(`{"level":"info","msg":"Deleted","object":%q}`, old),
			fmt.Sprintf(`{"level":"info","msg":"Renamed from \"%s\"","object":%q}`, old, nu))
		del = append(del, fmt.Sprintf(`{"level":"info","msg":"Deleted","object":"gone/f%03d.bin"}`, i))
	}
	parse := func(lines []string) rclone.Evidence {
		e, err := rclone.ParseRunEvidence(strings.NewReader(strings.Join(lines, "\n") + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	lim := guard.DeletionLimits{MaxFiles: 500, PercentHundredths: 1000, FloorFiles: 20}
	const dest = 1000 // limit = 100
	r := rclone.CountDeletions(mergeDeletions([]rclone.Evidence{parse(ren)}), rclone.KindGCS)
	if r.Files != 0 || guard.OverDeletionLimit(int64(r.Files), dest, lim) {
		t.Errorf("200 renames: %+v", r)
	}
	d := rclone.CountDeletions(mergeDeletions([]rclone.Evidence{parse(del)}), rclone.KindGCS)
	if d.Files != 200 || !guard.OverDeletionLimit(int64(d.Files), dest, lim) {
		t.Errorf("200 deletes: %+v", d)
	}
	// a rename in the first attempt and a delete in the rerun are merged
	m := rclone.CountDeletions(mergeDeletions([]rclone.Evidence{parse(ren[:3]), parse(del[:1])}), rclone.KindGCS)
	if m.Files != 1 || m.RenamesExcluded != 1 {
		t.Errorf("merged: %+v", m)
	}
}
