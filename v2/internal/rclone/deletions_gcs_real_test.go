package rclone

import (
	"strings"
	"testing"
)

// gcs_track_renames.jsonl is a real rclone v1.76.0 GCS sync with the product flags (--track-renames), run on
// the trial box on 2026-12-04 (docs/experiments/2026-12-04_gcs_rename_log_real.md): 20 plain renames,
// 5 true deletes, 3 moved-and-edited files and 3 identical-content duplicate pairs with one copy renamed.
func TestCountDeletionsGCSRealTrackRenames(t *testing.T) {
	ev := realLog(t, "gcs_track_renames.jsonl")
	d := CountDeletions(ev, KindGCS)

	// 5 true deletes + 3 old paths of the moved-and-edited files.
	if d.Files != 8 {
		t.Fatalf("Files = %d, want 8: %+v", d.Files, d)
	}
	// 20 plain renames + 3 renamed duplicates are excluded.
	if d.RenamesExcluded != 23 {
		t.Errorf("RenamesExcluded = %d, want 23", d.RenamesExcluded)
	}
	counted := map[string]bool{}
	for _, f := range d.Folders {
		counted[f.Folder] = true
	}
	if len(d.Folders) != 2 || d.Folders[0].Folder != "del" || d.Folders[0].Files != 5 || d.Folders[1].Folder != "mv" || d.Folders[1].Files != 3 {
		t.Errorf("folders = %+v, want del=5, mv=3", d.Folders)
	}
	if counted["ren"] || counted["dup"] {
		t.Errorf("renamed files were counted: %+v", d.Folders)
	}
	// Duplicate-content case: every renamed copy (p?b) is a tracked rename, the untouched twin (p?a) is not deleted.
	if len(ev.Renames) != 23 {
		t.Errorf("Renames = %d, want 23", len(ev.Renames))
	}
	for _, o := range ev.CloudDeleted {
		if strings.HasPrefix(o, "dup/") && !strings.HasSuffix(o, "b.bin") {
			t.Errorf("wrong duplicate deleted: %s", o)
		}
	}
	if ev.Stats == nil {
		t.Fatal("no stats object")
	}
	// rclone's own figures: deletes include the delete half of each rename (8 + 23 = 31).
	if d.StatsDeletes != 31 || !d.Consistent {
		t.Errorf("StatsDeletes = %d, Consistent = %v; want 31, true", d.StatsDeletes, d.Consistent)
	}
	if ev.Stats.Renames != 23 {
		t.Errorf("stats renames = %d, want 23", ev.Stats.Renames)
	}
}
