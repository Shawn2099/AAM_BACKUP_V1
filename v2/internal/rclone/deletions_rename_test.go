package rclone

import (
	"fmt"
	"strings"
	"testing"
)

// Line shapes of rclone v1.76.0 on GCS with --track-renames, as recorded in
// docs/experiments/2026-12-03_track_renames_gcs.md: server-side copy of the new name, `Deleted` of the old
// name, then `Renamed from "<old>"` on the new name. (No rclone.exe was available to capture raw JSON; the
// field layout is the one of the real fixtures in testdata/real.)
func gcsRename(old, nu string) []string {
	return []string{
		fmt.Sprintf(`{"level":"info","msg":"Copied (server-side copy) to: %s","object":%q,"objectType":"*googlecloudstorage.Object","source":"operations/copy.go:1"}`, nu, old),
		fmt.Sprintf(`{"level":"info","msg":"Deleted","object":%q,"objectType":"*googlecloudstorage.Object","source":"operations/operations.go:590"}`, old),
		fmt.Sprintf(`{"level":"info","msg":"Renamed from \"%s\"","object":%q,"objectType":"*googlecloudstorage.Object","source":"sync/sync.go:782"}`, old, nu),
	}
}

func gcsDelete(obj string) string {
	return fmt.Sprintf(`{"level":"info","msg":"Deleted","object":%q,"objectType":"*googlecloudstorage.Object","source":"operations/operations.go:590"}`, obj)
}

func TestCountDeletionsCloudRenamesNotCounted(t *testing.T) {
	var lines []string
	lines = append(lines, gcsRename("d01/f01.bin", "FY2026-27/d01/f01.bin")...)
	lines = append(lines, gcsRename("d10/f02.bin", "d10_renamed/f02.bin")...)
	d := CountDeletions(ev(lines...), KindGCS)
	if d.Files != 0 || d.RenamesExcluded != 2 || d.IncludesRenames || len(d.Folders) != 0 {
		t.Errorf("renames only: %+v", d)
	}
}

func TestCountDeletionsCloudRealDeletesStillCounted(t *testing.T) {
	d := CountDeletions(ev(gcsDelete("a/x.txt"), gcsDelete("b.txt")), KindGCS)
	if d.Files != 2 || d.RenamesExcluded != 0 {
		t.Errorf("%+v", d)
	}
}

func TestCountDeletionsCloudMixed(t *testing.T) {
	var lines []string
	lines = append(lines, gcsDelete("gone/1.txt"))
	lines = append(lines, gcsRename("a/old.txt", "b/new.txt")...)
	lines = append(lines, gcsDelete("gone/2.txt"))
	lines = append(lines, gcsRename("c/old.txt", "c/new.txt")...)
	// moved and edited: not a rename; the old path is a real delete, the new path a plain copy
	lines = append(lines, `{"level":"info","msg":"Copied (new)","size":10,"object":"e/edited.txt"}`, gcsDelete("e/orig.txt"))
	lines = append(lines, `{"level":"notice","msg":"s","stats":{"deletes":5}}`)
	d := CountDeletions(ev(lines...), KindGCS)
	// 5 = 3 real deletes + 2 rename deletes: consistent
	if d.Files != 3 || d.RenamesExcluded != 2 || !d.Consistent || !d.StatsKnown {
		t.Errorf("%+v", d)
	}
	if d.Folders[0].Folder != "gone" || d.Folders[0].Files != 2 {
		t.Errorf("folders %+v", d.Folders)
	}
	// stats counting only the real deletes is consistent too
	lines[len(lines)-1] = `{"level":"notice","msg":"s","stats":{"deletes":3}}`
	if d := CountDeletions(ev(lines...), KindGCS); !d.Consistent {
		t.Errorf("stats=files should be consistent: %+v", d)
	}
	lines[len(lines)-1] = `{"level":"notice","msg":"s","stats":{"deletes":4}}`
	if d := CountDeletions(ev(lines...), KindGCS); d.Consistent {
		t.Errorf("stats=4 should not be consistent: %+v", d)
	}
}

// Order of lines must not matter: `Deleted` is logged before `Renamed from`.
func TestCountDeletionsCloudRenameLinesAnyOrder(t *testing.T) {
	r := gcsRename("o.txt", "n.txt")
	d := CountDeletions(ev(r[2], r[1]), KindGCS)
	if d.Files != 0 || d.RenamesExcluded != 1 {
		t.Errorf("%+v", d)
	}
}

// NAS: a tracked rename logs only `Renamed from` (no `Moved into backup dir`), so nothing is counted or subtracted.
func TestCountDeletionsNASRenamesNotCounted(t *testing.T) {
	var sb []string
	for i := 0; i < 3; i++ {
		sb = append(sb, fmt.Sprintf(`{"level":"info","msg":"Renamed from \"d/f%d.bin\"","object":"FY/d/f%d.bin","objectType":"*local.Object"}`, i, i))
	}
	sb = append(sb, `{"level":"info","msg":"Moved into backup dir","object":"real.txt"}`)
	d := CountDeletions(ev(strings.Join(sb, "\n")), KindSMB)
	if d.Files != 1 || d.RenamesExcluded != 0 {
		t.Errorf("%+v", d)
	}
}
