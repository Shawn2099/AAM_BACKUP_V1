package runner_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/source"
)

// unlistableFS is the rig's source view with folders that cannot be listed (Access is denied). A sub-folder is
// counted as skipped by the walk, as source.FirstRegularFile does for a sub-folder whose ReadDir fails; a walk root
// in rootsDenied fails as source.ErrSourceUnreadable. Windows gives no way for a test to deny the owner a folder
// (chmod does not), so the denial is played here; real ACL deny is still untested (F6).
type unlistableFS struct {
	deviceFS
	subDenied   map[string]bool // year folder name -> one of its sub-folders cannot be listed
	rootsDenied map[string]bool // year folder name -> the year folder itself cannot be listed
	hits        *int            // walks that met a denied folder
}

func (u unlistableFS) FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error) {
	base := filepath.Base(u.real(root))
	if u.rootsDenied[base] {
		return source.WalkResult{}, fmt.Errorf("%w: open %s: Access is denied.", source.ErrSourceUnreadable, root)
	}
	res, err := u.deviceFS.FirstRegularFile(ctx, root, ignore)
	if err == nil && u.subDenied[base] {
		res.SkippedDirs++
		if u.hits != nil {
			*u.hits++
		}
		res.FirstSkipErr = "open Private: Access is denied."
	}
	return res, err
}

var _ runner.SourceFS = unlistableFS{}

// TestR6_UnlistableFolderDoesNotStopCopying (old finding R6: "one source folder that cannot be listed stops all
// copying"). It no longer applies: the dry run that failed on the folder was removed in 8f7cf73 (phase A), and P70
// now rules: what cannot be read is skipped and named, everything else, deletions included, goes on.
//
//   - A sub-folder that cannot be listed: the G1 walk passes (a file was found), the copy runs, rclone's
//     "error reading source directory" names the folder, the skip rerun excludes it and applies the deletions, the
//     pass ends SKIPPED_FILES and the folder is recorded as skipped.
//   - A whole year folder that cannot be listed: that year's pass fails (AAM-SRC-02: its source was not measured,
//     never "empty"), and the other year's pass still copies.
func TestR6_UnlistableFolderDoesNotStopCopying(t *testing.T) {
	t.Run("sub-folder", func(t *testing.T) {
		probe := func(_, rel string, folder bool) (bool, string) {
			if folder && rel == "Private" {
				return false, "Access is denied."
			}
			return true, ""
		}
		hits := 0
		g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: probe,
			source: unlistableFS{deviceFS: tempDeviceFS(), subDenied: map[string]bool{"FY26-27": true}, hits: &hits}})
		g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("new.txt"), lnDirDenied("Private"),
			lnNotDeleting(), lnStats(1, 1, 0)}})
		g.tool.on("rerun", pStep{log: []map[string]any{lnNASDeleted("old.txt"), lnStats(0, 0, 1)}})
		rows := g.occurrence("nas", nil)
		g.run(context.Background(), rows[0])

		g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")
		if hits == 0 {
			t.Fatal("the G1 walk never met the unlistable sub-folder")
		}
		rr := g.tool.steps("rerun")
		if len(rr) != 1 {
			t.Fatalf("reruns = %d, want 1", len(rr))
		}
		if body, err := os.ReadFile(argAfter(rr[0].Args, "--exclude-from")); err != nil || string(body) != "/Private/**\n" {
			t.Fatalf("exclude list %q (%v), want only the unlistable folder", body, err)
		}
		row := g.row(rows[0].ID)
		if row.FilesDeleted == nil || *row.FilesDeleted != 1 {
			t.Fatalf("files_deleted = %v, want 1 (deletions go on)", row.FilesDeleted)
		}
		sk, err := g.env.DB.SkippedPaths(context.Background(), "nas", "FY26-27")
		if err != nil || len(sk) != 1 {
			t.Fatalf("skipped rows %+v %v, want the folder", sk, err)
		}
		copied, _ := os.ReadFile(filepath.Join(*row.RunDir, runner.CopiedFileName))
		if string(copied) != "new.txt\n" {
			t.Fatalf("copied.txt = %q, want the other files copied", copied)
		}
	})

	t.Run("one year folder", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}, targets: []target.Target{nasTarget()}, probe: unreadable,
			source: unlistableFS{deviceFS: tempDeviceFS(), rootsDenied: map[string]bool{"FY25-26": true}}})
		rows := g.occurrence("nas", nil)
		if len(rows) != 2 {
			t.Fatalf("passes = %d, want 2", len(rows))
		}
		g.run(context.Background(), rows[0])

		byFY := map[string]int64{}
		for _, r := range rows {
			byFY[r.FY] = r.ID
		}
		g.wantStatus(byFY["FY25-26"], "FAILED", "*", "AAM-SRC-02")
		g.wantStatus(byFY["FY26-27"], "SUCCESS", "", "")
		if n := len(g.tool.steps("transfer")); n != 1 {
			t.Fatalf("transfers = %d, want 1 (the readable year)", n)
		}
	})
}

// tempDeviceFS is the rig's own source view (snapshot device paths mapped back to the source folder); the rig's
// source is under the temp folder.
func tempDeviceFS() deviceFS { return deviceFS{mount: filepath.VolumeName(os.TempDir()) + `\`} }
