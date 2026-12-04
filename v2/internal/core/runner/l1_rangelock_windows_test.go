//go:build windows

package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"aam/internal/core/target"
)

// #53 through the real runner with the real source probe (the rig's default, source.ProbeReadable) on the live
// drive: a Tally-style file is open for sharing with bytes 1000 to 2000 locked, so byte 0 reads fine. rclone (the
// scripted tool) fails to read it; the probe must find the lock, so the rerun runs without it and the pass ends
// SKIPPED_FILES with the file named as locked. Before 2.1 the probe read byte 0 only, called the file readable,
// refused the rerun and the pass ended PARTIAL with every deletion withheld.
func TestL1_ByteRangeLockedFileSkipped(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, noSnap: true})
	p := filepath.Join(g.src, "FY26-27", "Tally", "data.900")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, 4000), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(h) })
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1000, 0,
		&windows.Overlapped{Offset: 1000}); err != nil {
		t.Fatal(err)
	}

	locked := map[string]any{"level": "error", "objectType": "*local.Object", "object": "Tally/data.900",
		"msg": `Failed to copy: read \\?\` + p + `: The process cannot access the file because another process has locked a portion of the file.`}
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), locked, lnNotDeleting(), lnStats(1, 1, 0)}})
	g.tool.on("rerun", pStep{log: []map[string]any{lnNASDeleted("gone.txt"), lnStats(0, 0, 1)}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")

	if rr := g.tool.steps("rerun"); len(rr) != 1 {
		t.Fatalf("reruns = %d, want 1", len(rr))
	}
	d := g.detail(rows[0].ID)
	if n, _ := d["locked_count"].(float64); n != 1 {
		t.Fatalf("locked_count = %v, want 1", d["locked_count"])
	}
	if sk, _ := g.env.DB.SkippedPaths(context.Background(), "nas", "FY26-27"); len(sk) != 1 || sk[0].Path != "Tally/data.900" {
		t.Fatalf("skipped_paths = %+v", sk)
	}
}
