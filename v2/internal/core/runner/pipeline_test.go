package runner_test

// Phase B run pipeline (pipeline.go): every branch of the run through the real store, the real snapshot manager
// and ledger over a scripted Windows, a scripted rclone that writes real-format logs, and the flow trace.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/winsys"
)

func unreadable(string, string, bool) (bool, string) { return false, "sharing violation" }

func nasTarget() *pipeNAS {
	return &pipeNAS{pipeTarget{name: "nas", kind: "nas", root: `\\nas.invalid\aam`}}
}

// One snapshot for the run: both years read it, it is released at the end, and the trace shows S1..S10.
func TestPipe_OneSnapshotSharedByYears(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}})
	rows := g.occurrence("cloud", nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	g.run(context.Background(), rows[0])

	creates := 0
	for _, c := range g.vss.Calls {
		if strings.HasPrefix(c, "create ") {
			creates++
		}
	}
	if creates != 1 {
		t.Fatalf("snapshot creates = %d, want 1 (calls %v)", creates, g.vss.Calls)
	}
	ids := map[string]bool{}
	for _, r := range rows {
		g.wantStatus(r.ID, "SUCCESS", "*", "")
		d := g.detail(r.ID)
		s, _ := d["snapshot"].(map[string]any)
		ids[fmt.Sprint(s["id"])] = true
		if d["without_snapshot"] != false {
			t.Fatalf("row %d without_snapshot = %v", r.ID, d["without_snapshot"])
		}
	}
	if len(ids) != 1 {
		t.Fatalf("snapshot ids = %v, want one", ids)
	}
	tr := g.tool.steps("transfer")
	if len(tr) != 2 {
		t.Fatalf("transfers = %d", len(tr))
	}
	for i, req := range tr {
		if !strings.HasPrefix(req.Args[1], `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy`) || !strings.HasSuffix(req.Args[1], rows[i].FY) {
			t.Fatalf("transfer %d reads %q, want the snapshot path of %s", i, req.Args[1], rows[i].FY)
		}
		if argAfter(req.Args, "--retries") != "1" {
			t.Fatalf("transfer retries = %q, want 1", argAfter(req.Args, "--retries"))
		}
	}
	// The quick check reads the same snapshot.
	for _, req := range g.tool.steps("check") {
		if !strings.HasPrefix(req.Args[1], `\\?\GLOBALROOT\`) {
			t.Fatalf("check reads %q, want the snapshot", req.Args[1])
		}
	}
	g.wantNoSnapshotLeft()
	recs := g.traceRecs()
	checkTrace(t, recs)
	for _, s := range []string{"S1", "S2", "S3", "S4", "S5", "S6", "S7", "S7a", "S7d", "S7f", "S8", "S9", "S10"} {
		if starts(recs, s) == 0 {
			t.Fatalf("step %s missing:\n%s", s, fmtRecs(recs))
		}
	}
	if e := ends(recs, "S4"); e[0].Outcome != "ok" {
		t.Fatalf("S4 = %+v", e[0])
	}
	if d := dataOf(ends(recs, "S9")[0]); d["snapshot_deleted"] == nil {
		t.Fatalf("S9 data = %v", d)
	}
	// The serial is recorded the first time (P147: report only).
	if s, ok, _ := g.env.DB.SourceVolumeSerial(context.Background()); !ok || s != "1234-ABCD" {
		t.Fatalf("serial = %q %v", s, ok)
	}
}

// No snapshot (VSS unavailable twice): the run reads the drive and every row says so.
func TestPipe_SnapshotFailedRunsFromDrive(t *testing.T) {
	unavail := &winsys.SnapError{Kind: winsys.ErrSnapUnavailable, RV: -1, Text: "Initialization failure"}
	g := newPipeRig(t, pipeOpts{createErrs: []error{unavail, unavail}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	d := g.detail(rows[0].ID)
	if d["without_snapshot"] != true {
		t.Fatalf("without_snapshot = %v", d["without_snapshot"])
	}
	if src := g.tool.steps("transfer")[0].Args[1]; src != filepath.Join(g.src, "FY26-27") {
		t.Fatalf("transfer reads %q, want the drive", src)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	if e := ends(recs, "S4")[0]; e.Outcome != "skip" || e.Reason != "create_failed" {
		t.Fatalf("S4 end = %+v", e)
	}
	g.wantNoSnapshotLeft()
}

// The snapshot disappears during the sync (storage ran out) and the pass's share is used up: FAILED, no rerun,
// no live-drive retry (P175 needs time left), nothing more read. The row still says "without a snapshot".
func TestPipe_SnapshotLostMidRun(t *testing.T) {
	g := newPipeRig(t, pipeOpts{probe: unreadable})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnLocked("Ledger.xlsx"), lnNotDeleting(), lnStats(1, 1, 0)},
		hook: func() {
			for _, id := range g.vss.Listed() {
				g.vss.Drop(id)
			}
			g.env.Clock.Advance(8 * time.Hour) // past the 7 h transfer share
		}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "FAILED", "fault", faults.CodeSRC01)
	d := g.detail(rows[0].ID)
	if p := d["pass"].(map[string]any); p["reason"] != "snapshot_lost" {
		t.Fatalf("pass detail = %v", p)
	}
	if sl, _ := d["snapshot_lost"].(map[string]any); sl["reason"] != "no_time_left" || sl["retry_from_drive"] != false || d["without_snapshot"] != true {
		t.Fatalf("snapshot_lost = %v, without_snapshot = %v", d["snapshot_lost"], d["without_snapshot"])
	}
	if n := len(g.tool.steps("rerun")) + len(g.tool.steps("live_retry")); n != 0 {
		t.Fatalf("reruns and live retries = %d, want 0", n)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	if e := ends(recs, "S7b")[0]; e.Reason != rclone.ReasonSnapshotGone {
		t.Fatalf("S7b = %+v", e)
	}
	if o := g.ledgerOpen(); len(o) != 0 {
		t.Fatalf("ledger rows open: %+v", o)
	}
}

// The rerun is allowed: SKIPPED_FILES, deletions applied by the rerun, same _versions folder, skipped paths
// recorded per destination and year, the locked list for notify, the copied list of both attempts checked.
func TestPipe_RerunAllowedSkippedFiles(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: unreadable})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("new.txt"), lnLocked("Acc/Ledger [1].xlsx"), lnDirDenied("Private"),
		lnNotDeleting(), lnStats(1, 2, 0)}})
	g.tool.on("rerun", pStep{log: []map[string]any{lnCopied("late.txt"), lnNASDeleted("old.txt"), lnStats(1, 0, 1)}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])

	g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")
	tr, rr := g.tool.steps("transfer")[0], g.tool.steps("rerun")
	if len(rr) != 1 {
		t.Fatalf("reruns = %d", len(rr))
	}
	if a, b := argAfter(tr.Args, "--backup-dir"), argAfter(rr[0].Args, "--backup-dir"); a == "" || a != b {
		t.Fatalf("backup dirs %q and %q, want one folder for the night", a, b)
	}
	ex := argAfter(rr[0].Args, "--exclude-from")
	body, err := os.ReadFile(ex)
	if err != nil || string(body) != "/Acc/Ledger \\[1\\].xlsx\n/Private/**\n" {
		t.Fatalf("exclude list %q (%v)", body, err)
	}
	row := g.row(rows[0].ID)
	if row.FilesDeleted == nil || *row.FilesDeleted != 1 {
		t.Fatalf("files_deleted = %v, want 1", row.FilesDeleted)
	}
	d := g.detail(rows[0].ID)
	if d["locked_count"].(float64) != 2 {
		t.Fatalf("locked_count = %v", d["locked_count"])
	}
	sk, err := g.env.DB.SkippedPaths(context.Background(), "nas", "FY26-27")
	if err != nil || len(sk) != 2 {
		t.Fatalf("skipped rows %+v %v", sk, err)
	}
	copied, _ := os.ReadFile(filepath.Join(*row.RunDir, runner.CopiedFileName))
	if string(copied) != "new.txt\nlate.txt\n" {
		t.Fatalf("copied.txt = %q", copied)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	b := ends(recs, "S7b")[0]
	if b.Outcome != "ok" {
		t.Fatalf("S7b = %+v", b)
	}
	conds, _ := dataOf(b)["conditions"].([]any)
	if len(conds) != 10 {
		t.Fatalf("conditions in trace = %d, want every condition", len(conds))
	}
	if starts(recs, "S7c") != 1 {
		t.Fatal("no S7c")
	}
	// The --exclude-from path never appears in the first attempt.
	if argAfter(tr.Args, "--exclude-from") != "" {
		t.Fatal("first attempt has an exclude list")
	}
}

// Each refusal reason of DecideRerun: no rerun, the reason in the trace and the right status.
func TestPipe_RerunRefusals(t *testing.T) {
	many := []map[string]any{}
	for i := 0; i < 201; i++ {
		many = append(many, lnLocked(fmt.Sprintf("f%03d.txt", i)))
	}
	cases := []struct {
		name   string
		step   pStep
		probe  func(string, string, bool) (bool, string)
		reason string
		st     string
		stR    string
	}{
		{"exit 3", pStep{exit: 3, log: []map[string]any{{"level": "error", "msg": "error reading source root directory: not found"}, lnStats(0, 1, 0)}}, unreadable, rclone.ReasonExitCode, "FAILED", "fault"},
		{"fatal error", pStep{exit: 1, log: []map[string]any{lnLocked("a.txt"), {"level": "critical", "msg": "fatal error: boom"}, lnStats(0, 2, 0)}}, unreadable, rclone.ReasonFatal, "FAILED", "fault"},
		{"unknown error text", pStep{exit: 1, log: []map[string]any{lnLocked("a.txt"), {"level": "error", "msg": "something new", "object": "b.txt"}, lnStats(0, 2, 0)}}, unreadable, rclone.ReasonUnknownError, "PARTIAL", "errors"},
		{"destination companion", pStep{exit: 1, log: []map[string]any{lnLocked("a.txt"), {"level": "error", "msg": "Not deleting source as copy failed: x", "object": "a.txt"}, lnStats(0, 2, 0)}}, unreadable, rclone.ReasonDestCompanion, "PARTIAL", "errors"},
		{"over the cap", pStep{exit: 1, log: append(many, lnStats(0, 201, 0))}, unreadable, rclone.ReasonOverCap, "PARTIAL", "errors"},
		{"probe can open it", pStep{exit: 1, log: []map[string]any{lnLocked("a.txt"), lnStats(0, 1, 0)}}, func(string, string, bool) (bool, string) { return true, "" }, rclone.ReasonProbeReadable, "PARTIAL", "errors"},
		{"no candidates", pStep{exit: 1, log: []map[string]any{lnStats(0, 0, 0)}}, unreadable, rclone.ReasonNoCandidates, "FAILED", "fault"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{probe: tc.probe})
			g.tool.on("transfer", tc.step)
			rows := g.occurrence("cloud", nil)
			g.run(context.Background(), rows[0])
			g.wantStatus(rows[0].ID, tc.st, tc.stR, "*")
			if n := len(g.tool.steps("rerun")); n != 0 {
				t.Fatalf("reruns = %d", n)
			}
			recs := g.traceRecs()
			checkTrace(t, recs)
			if e := ends(recs, "S7b"); len(e) != 1 || e[0].Outcome != "skip" || e[0].Reason != tc.reason {
				t.Fatalf("S7b = %+v, want skip %s", e, tc.reason)
			}
			g.wantNoSnapshotLeft()
		})
	}
}

// The rerun itself fails: PARTIAL (stored reason errors; the fine reason rerun_failed in detail).
func TestPipe_RerunFails(t *testing.T) {
	g := newPipeRig(t, pipeOpts{probe: unreadable})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnLocked("a.txt"), lnStats(0, 1, 0)}})
	g.tool.on("rerun", pStep{exit: 1, log: []map[string]any{lnLocked("b.txt"), lnStats(0, 1, 0)}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "PARTIAL", "errors", faults.CodeRUN02)
	if p := g.detail(rows[0].ID)["pass"].(map[string]any); p["reason"] != "rerun_failed" {
		t.Fatalf("pass = %v", p)
	}
	if len(g.tool.steps("rerun")) != 1 {
		t.Fatal("rerun did not run once")
	}
	checkTrace(t, g.traceRecs())
	g.wantNoSnapshotLeft()
}

// A stop at each step: every row ABANDONED, the snapshot released, no purge, no shutdown, the trace closed.
func TestPipe_StopAtEachStep(t *testing.T) {
	type setup func(g *pipeRig, cancel func())
	locked := []map[string]any{lnLocked("a.txt"), lnStats(0, 1, 0)}
	cases := map[string]setup{
		"prepare": func(g *pipeRig, cancel func()) {
			g.cfg.Source.Mode = "fy"
		},
		"transfer": func(g *pipeRig, cancel func()) {
			g.tool.on("transfer", pStep{killed: "stop", hook: cancel})
		},
		"partial cleanup": func(g *pipeRig, cancel func()) {
			g.tool.on("partials", pStep{killed: "stop", hook: cancel})
		},
		"rerun": func(g *pipeRig, cancel func()) {
			g.tool.on("transfer", pStep{exit: 1, log: locked})
			g.tool.on("rerun", pStep{killed: "stop", hook: cancel})
		},
		"quick check": func(g *pipeRig, cancel func()) {
			g.tool.on("check", pStep{killed: "stop", hook: cancel})
		},
		"full check": func(g *pipeRig, cancel func()) {
			g.tool.on("full_check", pStep{killed: "stop", hook: cancel})
		},
		"test write": func(g *pipeRig, cancel func()) {},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			nas := nasTarget()
			if name == "prepare" {
				nas.prepare = func(c context.Context) error { cancel(); <-c.Done(); return c.Err() }
			}
			opts := pipeOpts{years: []string{"FY25-26", "FY26-27"}, targets: []target.Target{nas}, probe: unreadable, checkNight: name == "full check", clockOK: true}
			var tool *pipeTool
			if name == "test write" {
				tool = newPipeTool()
				tool.on("probe_object", pStep{killed: "stop", hook: cancel})
				opts.tool = tool
			}
			g := newPipeRig(t, opts)
			if tool != nil {
				g.tool = tool
			}
			set(g, cancel)
			rows := g.occurrence("nas", nil)
			g.run(ctx, rows[0])
			for _, r := range rows {
				if got := g.row(r.ID); got.Status != string(status.Abandoned) {
					t.Fatalf("row %d = %s/%s, want ABANDONED", r.ID, got.Status, deref(got.StatusReason))
				}
			}
			g.wantNoSnapshotLeft()
			if nas.purges != 0 {
				t.Fatalf("purges = %d on a stop", nas.purges)
			}
			recs := g.traceRecs()
			checkTrace(t, recs)
			if e := ends(recs, "S9"); len(e) != 1 || e[0].Outcome != "stop" {
				t.Fatalf("S9 = %+v", e)
			}
		})
	}
}

// The time limit: the first year ends PARTIAL time_limit, the later year has no budget left (MISSED), and the
// snapshot is released.
func TestPipe_TimeLimit(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}})
	deadline := bdT0.Add(2 * time.Hour)
	g.tool.on("transfer", pStep{exit: 10, log: []map[string]any{lnCopied("a.txt"), lnStats(1, 0, 0)}, hook: func() { g.env.Clock.Advance(3 * time.Hour) }})
	rows := g.occurrence("cloud", &deadline)
	g.run(context.Background(), rows[0])
	// No good run yet: the first upload keeps the time limit quiet (first_upload); either way PARTIAL.
	g.wantStatus(rows[0].ID, "PARTIAL", "*", "*")
	if p := g.detail(rows[0].ID)["pass"].(map[string]any); !strings.HasPrefix(p["row"].(string), "P-time") {
		t.Fatalf("pass = %v", p)
	}
	g.wantStatus(rows[1].ID, "MISSED", "budget", faults.CodeRUN03)
	if g.row(rows[1].ID).StartedAt != nil {
		t.Fatal("a pass that never ran has started_at")
	}
	g.wantNoSnapshotLeft()
	checkTrace(t, g.traceRecs())
}

// A panic inside the run: rows FAILED AAM-SYS-13, the snapshot released, the service keeps going.
func TestPipe_PanicReleasesSnapshot(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}})
	g.tool.on("transfer", pStep{panic: true})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	for _, r := range rows {
		g.wantStatus(r.ID, "FAILED", "fault", faults.CodeSYS13)
	}
	g.wantNoSnapshotLeft()
	checkTrace(t, g.traceRecs())
}

// A power cut between steps leaves our snapshot behind (recorded in the ledger). The next start and the next
// run delete it; a snapshot nobody recorded, and other programs' snapshots, are never deleted (P67, P151).
func TestPipe_PowerCutLeftoverRemovedNextStart(t *testing.T) {
	g := newPipeRig(t, pipeOpts{})
	// The "killed" run: a lease taken and never released.
	lease, err := g.mgr.Acquire(context.Background(), g.src)
	if err != nil || lease.FromDrive {
		t.Fatalf("acquire: %v %+v", err, lease)
	}
	foreign := g.vss.AddForeign(pipeVol)
	g.r.StartupSnapshotCleanup(context.Background())
	listed := g.vss.Listed()
	if len(listed) != 1 || listed[0] != foreign.ID {
		t.Fatalf("listed after start = %v, want only the foreign one %s", listed, foreign.ID)
	}
	if len(g.ledgerOpen()) != 0 {
		t.Fatal("leftover still open in the ledger")
	}
	recs := g.traceRecs()
	if e := ends(recs, "S3"); len(e) != 1 || e[0].Outcome != "ok" || e[0].Occ != "startup" {
		t.Fatalf("startup S3 = %+v", e)
	}
	// A second leftover is caught by the run's own cleanup (S3) before its snapshot.
	if _, err := g.mgr.Acquire(context.Background(), g.src); err != nil {
		t.Fatal(err)
	}
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	if l := g.vss.Listed(); len(l) != 1 || l[0] != foreign.ID {
		t.Fatalf("listed after the run = %v", l)
	}
	recs = g.traceRecs()
	checkTrace(t, recs)
	var runS3 tRec
	for _, e := range ends(recs, "S3") {
		if e.Occ != "startup" {
			runS3 = e
		}
	}
	if d := dataOf(runS3); d["deleted"] == nil {
		t.Fatalf("run S3 data = %v", d)
	}
}

// Two destinations, two years: each destination's run has one snapshot shared by its years; the two runs have
// different snapshots.
func TestPipe_TwoDestinationsTwoYears(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"},
		targets: []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}, nasTarget()}})
	nasRows := g.occurrence("nas", nil)
	cloudRows := g.occurrence("cloud", nil)
	g.run(context.Background(), nasRows[0])
	g.run(context.Background(), cloudRows[0])
	idOf := func(rows []store.Run) string {
		ids := map[string]bool{}
		for _, r := range rows {
			g.wantStatus(r.ID, "SUCCESS", "*", "")
			ids[fmt.Sprint(g.detail(r.ID)["snapshot"].(map[string]any)["id"])] = true
		}
		if len(ids) != 1 {
			t.Fatalf("ids = %v", ids)
		}
		for id := range ids {
			return id
		}
		return ""
	}
	if a, b := idOf(nasRows), idOf(cloudRows); a == b {
		t.Fatalf("both destinations used snapshot %s", a)
	}
	all, _ := g.env.DB.SnapshotRows(context.Background())
	if len(all) != 2 {
		t.Fatalf("ledger rows = %d, want 2", len(all))
	}
	g.wantNoSnapshotLeft()
	checkTrace(t, g.traceRecs())
}

// Check night: full check of the year on the same snapshot, repair of '+' and '*' with --ignore-times into the
// night's _versions folder, second check; over the limit the differences are reported, not repaired.
func TestPipe_CheckNight(t *testing.T) {
	t.Run("repaired", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, checkNight: true, clockOK: true})
		g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* bad.txt\n+ gone.txt\n"})
		g.tool.on("recheck", pStep{diff: "= bad.txt\n= gone.txt\n"})
		rows := g.occurrence("nas", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
		fc := g.detail(rows[0].ID)["full_check"].(map[string]any)
		if fc["result"] != "repaired" {
			t.Fatalf("full_check = %v", fc)
		}
		rep := g.tool.steps("repair")
		// R1-4: the repair has its own `_versions` folder, never the sync's (was: the same folder).
		repDir := argAfter(rep[0].Args, "--backup-dir")
		if len(rep) != 1 || !contains(rep[0].Args, "--ignore-times") || repDir == "" || repDir == argAfter(g.tool.steps("transfer")[0].Args, "--backup-dir") {
			t.Fatalf("repair = %v", rep)
		}
		list, _ := os.ReadFile(argAfter(rep[0].Args, "--files-from-raw"))
		if string(list) != "bad.txt\ngone.txt\n" {
			t.Fatalf("repair list %q", list)
		}
		for _, s := range []string{"full_check", "repair", "recheck"} {
			req := g.tool.steps(s)[0]
			if !strings.HasPrefix(req.Args[1], `\\?\GLOBALROOT\`) {
				t.Fatalf("%s reads %q, not the run's snapshot", s, req.Args[1])
			}
		}
		recs := g.traceRecs()
		checkTrace(t, recs)
		if starts(recs, "S7e") != 3 {
			t.Fatalf("S7e spans = %d, want 3", starts(recs, "S7e"))
		}
		g.wantNoSnapshotLeft()
	})
	t.Run("over the limit", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{checkNight: true, clockOK: true})
		var diff strings.Builder
		for i := 0; i < 60; i++ {
			fmt.Fprintf(&diff, "* f%02d.txt\n", i)
		}
		g.tool.on("full_check", pStep{exit: 1, diff: diff.String()})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "CHECK_FAILED", "differences", faults.CodeCHK01)
		if len(g.tool.steps("repair")) != 0 {
			t.Fatal("repaired over the limit")
		}
	})
	t.Run("clock not confirmed: no repair", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{checkNight: true})
		g.tool.on("full_check", pStep{exit: 1, diff: "* bad.txt\n= doc.txt\n"})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "CHECK_FAILED", "differences", faults.CodeCHK01)
		if len(g.tool.steps("repair")) != 0 {
			t.Fatal("repaired on an unconfirmed clock")
		}
	})
	t.Run("not a check night", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		if len(g.tool.steps("full_check")) != 0 {
			t.Fatal("full check on an ordinary night")
		}
	})
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// A failed test write ends the pass FAILED before anything is moved (P149), with the place named.
func TestPipe_TestWriteFails(t *testing.T) {
	tool := newPipeTool()
	tool.on("probe_object", pStep{}, pStep{exit: 1}) // main works, _versions does not
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, tool: tool})
	g.tool = tool
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "FAILED", "fault", faults.CodeDST12)
	if len(tool.steps("transfer")) != 0 {
		t.Fatal("transfer ran after a failed test write")
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	if e := ends(recs, "S6")[0]; e.Reason != "test_write_versions" {
		t.Fatalf("S6 = %+v", e)
	}
	g.wantNoSnapshotLeft()
}

// A wrong clock pauses the run before anything else (no snapshot, no wake): every row stays QUEUED (P29;
// TestPipe_WrongClockPausesUntilDeadline covers the rest).
func TestPipe_WrongClock(t *testing.T) {
	nas := nasTarget()
	woke := false
	nas.prepare = func(context.Context) error { woke = true; return nil }
	// The reference clock is two days ahead of the server.
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}, targets: []target.Target{nas}, clock: fcChecker(t, bdT0.Add(48*time.Hour))})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])
	for _, r := range rows {
		g.wantStatus(r.ID, "QUEUED", "", "")
	}
	if woke {
		t.Fatal("NAS woken on a wrong clock")
	}
	if len(g.vss.Calls) != 0 {
		t.Fatalf("snapshot calls on a wrong clock: %v", g.vss.Calls)
	}
	recs := g.traceRecs()
	checkTrace(t, recs)
	if e := ends(recs, "S2")[0]; e.Outcome != "block" || e.Reason != "clock_wrong" {
		t.Fatalf("S2 = %+v", e)
	}
}

// The source volume serial changed: reported, never blocks (P147).
func TestPipe_SerialChangedReportsOnly(t *testing.T) {
	g := newPipeRig(t, pipeOpts{})
	if err := g.env.DB.SetSourceVolumeSerial(context.Background(), "0000-0001"); err != nil {
		t.Fatal(err)
	}
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	sv := g.detail(rows[0].ID)["source_volume"].(map[string]any)
	if sv["verdict"] != "changed" || sv["current"] != "1234-ABCD" {
		t.Fatalf("source_volume = %v", sv)
	}
	if s, _, _ := g.env.DB.SourceVolumeSerial(context.Background()); s != "0000-0001" {
		t.Fatalf("recorded serial changed to %s without a user", s)
	}
}

// "Run now" is never a check night, even on the check night's date (the weekly check follows the scheduled
// backup, P88, P118).
func TestPipe_ManualRunIsNotACheckNight(t *testing.T) {
	g := newPipeRig(t, pipeOpts{checkNight: true, clockOK: true})
	if _, err := g.r.Enqueue(context.Background(), runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "web:admin"}); err != nil {
		t.Fatal(err)
	}
	next, err := g.env.DB.NextRunnable(context.Background(), []string{"backup"}, g.env.Clock.Now())
	if err != nil || next == nil {
		t.Fatalf("queued row: %v %v", next, err)
	}
	g.run(context.Background(), *next)
	g.wantStatus(next.ID, "SUCCESS", "*", "")
	if len(g.tool.steps("full_check")) != 0 {
		t.Fatal("full check on a manual run")
	}
}
