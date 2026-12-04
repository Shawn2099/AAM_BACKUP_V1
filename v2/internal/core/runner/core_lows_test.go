package runner_test

// Regression tests of four core-backup LOW findings (docs/reviews/FINDINGS_TRACKER.md) through the real backup run
// on the pipeline rig: B9 (a failed copied.txt write), R1-12 (a failed write of the year's destination name), B4
// (a source or year folder that is a junction). R1-14 is pinned in internal/rclone/marker_partial_test.go.

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/winsys"
)

// B9: copied.txt cannot be written (a folder of that name is in the run folder when the quick check starts). The
// quick check cannot run on the list, so the pass ends CHECK_FAILED AAM-CHK-02, never SUCCESS, and no check runs.
func TestB9_CopiedListWriteFailureNeverSuccess(t *testing.T) {
	g := newPipeRig(t, pipeOpts{})
	g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("doc.txt"), lnStats(1, 0, 0)}, hook: func() {
		calls := g.tool.steps("transfer")
		if err := os.MkdirAll(filepath.Join(calls[len(calls)-1].RunDir, runner.CopiedFileName, "blocker"), 0o755); err != nil {
			t.Error(err)
		}
	}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "CHECK_FAILED", "*", "AAM-CHK-02")
	if n := len(g.tool.steps("check")); n != 0 {
		t.Fatalf("quick check ran %d times without its list", n)
	}
}

// r1_12Rig is a rig whose year FY26-27 lives in a folder with a non-standard name, "FY 26-27".
func r1_12Rig(t *testing.T) (*pipeRig, int64) {
	g := newPipeRig(t, pipeOpts{})
	rows := g.occurrence("cloud", nil)
	if err := os.Rename(filepath.Join(g.src, "FY26-27"), filepath.Join(g.src, "FY 26-27")); err != nil {
		t.Fatal(err)
	}
	return g, rows[0].ID
}

// R1-12: the write that fixes "FY 26-27" as the year's destination name fails. The copy must not start: a copy
// under "FY 26-27" with no name remembered makes the next night read the year as copied before P117 and upload it
// again under the standard name FY26-27. The pass ends FAILED AAM-SYS-13 with no copy recorded, so the next night
// plans the year afresh under its own name.
func TestR1_12_YearNameWriteFailureStopsCopy(t *testing.T) {
	t.Run("write_fails", func(t *testing.T) {
		g, id := r1_12Rig(t)
		raw, err := sql.Open("sqlite", "file:"+g.env.Paths.DB())
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		if _, err := raw.Exec(`CREATE TRIGGER r1_12_block BEFORE INSERT ON settings WHEN NEW.key LIKE 'fy_dest_name:%'
			BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
			t.Fatal(err)
		}
		g.run(context.Background(), g.row(id))
		if n := len(g.tool.steps("transfer")); n != 0 {
			t.Fatalf("copy started %d times with the year's destination name not remembered; detail %s", n, g.row(id).DetailJSON)
		}
		g.wantStatus(id, "FAILED", "*", "AAM-SYS-13")
		checkTrace(t, g.traceRecs())
		name, copied, err := g.env.DB.YearDestName(context.Background(), "cloud", "FY26-27")
		if err != nil || name != "" || copied {
			t.Fatalf("YearDestName = (%q, %v, %v), want (\"\", false): the next night must not fall back to FY26-27", name, copied, err)
		}
	})
	t.Run("control_write_ok", func(t *testing.T) {
		g, id := r1_12Rig(t)
		g.run(context.Background(), g.row(id))
		calls := g.tool.steps("transfer")
		if len(calls) != 1 {
			t.Fatalf("transfers %d, want 1", len(calls))
		}
		if dst := calls[0].Args[2]; !strings.HasSuffix(dst, "/FY 26-27") {
			t.Fatalf("copy went to %q, want the folder's own name FY 26-27", dst)
		}
		if name, _, err := g.env.DB.YearDestName(context.Background(), "cloud", "FY26-27"); err != nil || name != "FY 26-27" {
			t.Fatalf("remembered %q (%v), want FY 26-27", name, err)
		}
	})
}

// R1-12, service stop: the service stops while the year's name is written (the S7 start, right after S6 ended
// ok; the write then fails on the cancelled context). That is a stop, not a store fault: the pass ends ABANDONED
// with the stop reason, not FAILED AAM-SYS-13, and no copy starts.
func TestR1_12_StopDuringYearNameWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var traceDir string
	g := newPipeRig(t, pipeOpts{traceWrap: func(now func() time.Time) func() time.Time {
		return func() time.Time {
			if traceDir != "" {
				if last, ok := lastTraceRec(traceDir); ok && last.Step == "S6" && last.Edge == "end" && last.Outcome == "ok" {
					cancel()
				}
			}
			return now()
		}
	}})
	traceDir = g.trace
	rows := g.occurrence("cloud", nil)
	if err := os.Rename(filepath.Join(g.src, "FY26-27"), filepath.Join(g.src, "FY 26-27")); err != nil {
		t.Fatal(err)
	}
	g.run(ctx, rows[0])
	if ctx.Err() == nil {
		t.Fatal("the stop was never injected (no S6 ok end)")
	}
	if n := len(g.tool.steps("transfer")); n != 0 {
		t.Fatalf("copy started %d times after the stop", n)
	}
	r := g.row(rows[0].ID)
	if r.Status != "ABANDONED" || deref(r.FaultCode) == "AAM-SYS-13" || deref(r.StatusReason) == "" {
		t.Fatalf("row = %s/%s/%s, want ABANDONED with the stop reason and no SYS-13; detail %s", r.Status, deref(r.StatusReason), deref(r.FaultCode), r.DetailJSON)
	}
	if name, copied, err := g.env.DB.YearDestName(context.Background(), "cloud", "FY26-27"); err != nil || name != "" || copied {
		t.Fatalf("YearDestName = (%q, %v, %v), want (\"\", false)", name, copied, err)
	}
}

// lastTraceRec is the last record in the flow trace folder (one file per day; the rig runs within one day).
func lastTraceRec(dir string) (tRec, bool) {
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		return tRec{}, false
	}
	b, err := os.ReadFile(filepath.Join(dir, ents[len(ents)-1].Name()))
	if err != nil {
		return tRec{}, false
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	var r tRec
	if json.Unmarshal([]byte(lines[len(lines)-1]), &r) != nil {
		return tRec{}, false
	}
	return r, true
}

func mklinkJ(t *testing.T, link, to string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, to).CombinedOutput(); err != nil {
		t.Skipf("mklink /J: %v %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) }) // the junction only, not its target
}

// B4, source root: the configured source is a junction. The volume lookup resolves it (winsys.VolumeOf sets
// RealPath; the fake is given what it returns) and the run reads the real folder, so the year is copied. The
// real-VSS proof is TestVSS_6b_SourceThroughJunction (integration tag).
func TestB4_SourceRootJunctionCopied(t *testing.T) {
	g := newPipeRig(t, pipeOpts{})
	junc := filepath.Join(t.TempDir(), "junction_src")
	mklinkJ(t, junc, g.src)
	vi := g.vss.Volumes[g.src]
	vi.SourcePath = junc
	g.vss.Volumes = map[string]winsys.VolumeInfo{junc: vi}
	g.cfg.Source.Path = junc
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "*")
	if n := len(g.tool.steps("transfer")); n != 1 {
		t.Fatalf("transfers %d, want 1", n)
	}
}

// B4, year folder: the year's folder is a junction. It is not followed (rclone skips links, and a junction read
// from a snapshot leads to the live drive or another volume): the pass fails closed, FAILED AAM-SRC-02, with no
// copy, whether or not the year was backed up before, and no folder is created beside it. Following it would be
// new behaviour (P217); an owner decision is open.
func TestB4_YearFolderJunctionFailsClosed(t *testing.T) {
	for _, c := range []struct {
		name, folder string
		backedUp     bool
		fault        string // the walk reads the junction as unreadable; a spaced name is not listed as a folder
	}{
		{"new_year", "FY26-27", false, "AAM-SRC-02"},
		{"backed_up_year", "FY26-27", true, "AAM-SRC-02"},
		{"new_year_spaced_name", "FY 26-27", false, "AAM-SRC-01"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{})
			if c.backedUp {
				if err := g.env.DB.RememberYearDestName(context.Background(), "cloud", "FY26-27", "FY26-27"); err != nil {
					t.Fatal(err)
				}
			}
			rows := g.occurrence("cloud", nil)
			real := filepath.Join(t.TempDir(), "real_year")
			if err := os.Rename(filepath.Join(g.src, "FY26-27"), real); err != nil {
				t.Fatal(err)
			}
			mklinkJ(t, filepath.Join(g.src, c.folder), real)
			g.run(context.Background(), rows[0])
			g.wantStatus(rows[0].ID, "FAILED", "*", c.fault)
			if n := len(g.tool.steps("transfer")); n != 0 {
				t.Fatalf("transfers %d through a junction year folder", n)
			}
			ents, err := os.ReadDir(g.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range ents {
				if e.Name() != c.folder && e.Name() != "doc.txt" {
					t.Fatalf("source root gained %q", e.Name())
				}
			}
		})
	}
}
