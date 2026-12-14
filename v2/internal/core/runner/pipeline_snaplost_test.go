package runner_test

// P175: a snapshot lost during the sync. The pass is retried once reading the live drive (P69), guards included;
// files still locked are skipped by the usual rerun (P70). Through the real store, snapshot manager, ledger, the
// scripted rclone and, for mail, the real notify.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
)

func (g *pipeRig) dropSnapshots() {
	for _, id := range g.vss.Listed() {
		g.vss.Drop(id)
	}
}

func traceEndReasons(recs []tRec, step string) []string {
	var out []string
	for _, e := range ends(recs, step) {
		out = append(out, e.Outcome+":"+e.Reason)
	}
	return out
}

// Lost during the sync (rclone exit 3, no stats), the retry from the drive is clean: SUCCESS, its own `_versions`
// folder (P255 (1)), what is left of the share, its own log, the ledger closed, and the row says "without a snapshot".
func TestPipeSnapLost_RetryFromDriveSucceeds(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: unreadable})
	g.tool.on("transfer", pStep{exit: 3, noStats: true, hook: func() {
		g.dropSnapshots()
		g.env.Clock.Advance(10 * time.Minute) // a new stamp would differ from the first attempt's
	}})
	g.tool.on("live_retry", pStep{log: []map[string]any{lnCopied("b.txt"), lnNASDeleted("old.txt"), lnStats(1, 0, 1)}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])

	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	tr, lr := g.tool.steps("transfer"), g.tool.steps("live_retry")
	if len(tr) != 1 || len(lr) != 1 || len(g.tool.steps("rerun")) != 0 {
		t.Fatalf("transfers %d, live retries %d, reruns %d", len(tr), len(lr), len(g.tool.steps("rerun")))
	}
	if !strings.HasPrefix(tr[0].Args[1], `\\?\GLOBALROOT\`) {
		t.Fatalf("first attempt reads %q, want the snapshot", tr[0].Args[1])
	}
	if want := filepath.Join(g.src, "FY26-27"); lr[0].Args[1] != want {
		t.Fatalf("retry reads %q, want the drive %q", lr[0].Args[1], want)
	}
	// P255 (1), #54: the retry has its own `_versions` folder, stamped at its start (10 minutes later), so the
	// old version the first attempt saved is not replaced.
	if a, b := argAfter(tr[0].Args, "--backup-dir"), argAfter(lr[0].Args, "--backup-dir"); a == "" || a == b ||
		b != nasTarget().VersionsDir("FY26-27", bdT0.Add(10*time.Minute)) {
		t.Fatalf("backup dirs %q and %q, want the retry's own folder stamped at its start", a, b)
	}
	if got := argAfter(lr[0].Args, "--max-duration"); got != "24600s" {
		t.Fatalf("retry --max-duration = %q, want what is left of the 7 h share (24600s)", got)
	}
	if lf := argAfter(lr[0].Args, "--log-file"); !strings.HasSuffix(lf, "live_retry.rclone.jsonl") {
		t.Fatalf("retry log %q", lf)
	}
	for _, req := range g.tool.steps("check") {
		if !strings.HasPrefix(req.Args[1], g.src) {
			t.Fatalf("check reads %q, want the drive", req.Args[1])
		}
	}
	d := g.detail(rows[0].ID)
	sl, _ := d["snapshot_lost"].(map[string]any)
	if d["without_snapshot"] != true || sl["reason"] != "snapshot_lost_retry_live_drive" || sl["retry_from_drive"] != true || sl["released"] != true {
		t.Fatalf("without_snapshot %v, snapshot_lost %v", d["without_snapshot"], sl)
	}
	if s, _ := d["snapshot"].(map[string]any); s["reason"] != "snapshot_lost" || s["from_drive"] != true {
		t.Fatalf("snapshot facts %v", s)
	}
	if row := g.row(rows[0].ID); row.FilesDeleted == nil || *row.FilesDeleted != 1 {
		t.Fatalf("files_deleted = %v, want 1", row.FilesDeleted)
	}
	g.wantNoSnapshotLeft()

	recs := g.traceRecs()
	checkTrace(t, recs)
	if got := traceEndReasons(recs, "S7"); len(got) != 2 || got[0] != "fail:snapshot_lost_retry_live_drive" {
		t.Fatalf("S7 ends %v", got)
	}
	if starts(recs, "S6") != 2 {
		t.Fatalf("S6 starts = %d, want the guards again on the drive", starts(recs, "S6"))
	}
}

// The retry from the drive meets a locked file: the usual rerun skips it (P70) and the pass is SKIPPED_FILES. The
// rerun reads the drive; the files the lost attempt copied are checked too.
func TestPipeSnapLost_RetryThenLockedFileSkipped(t *testing.T) {
	g := newPipeRig(t, pipeOpts{probe: unreadable})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnLocked("Ledger.xlsx"), lnNotDeleting(), lnStats(1, 1, 0)},
		hook: g.dropSnapshots})
	g.tool.on("live_retry", pStep{exit: 1, log: []map[string]any{lnLocked("Ledger.xlsx"), lnNotDeleting(), lnStats(0, 1, 0)}})
	g.tool.on("rerun", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])

	g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")
	rr := g.tool.steps("rerun")
	if len(rr) != 1 || rr[0].Args[1] != filepath.Join(g.src, "FY26-27") {
		t.Fatalf("reruns %d, reading %v", len(rr), rr)
	}
	row := g.row(rows[0].ID)
	copied, _ := os.ReadFile(filepath.Join(*row.RunDir, runner.CopiedFileName))
	if !strings.Contains(string(copied), "a.txt") {
		t.Fatalf("copied.txt = %q, want the lost attempt's a.txt", copied)
	}
	if d := g.detail(rows[0].ID); d["without_snapshot"] != true {
		t.Fatalf("without_snapshot = %v", d["without_snapshot"])
	}
	checkTrace(t, g.traceRecs())
	g.wantNoSnapshotLeft()
}

// Windows cannot say whether the snapshot is still there: a missing measurement is never "gone". No retry, no
// rerun, FAILED as before P175.
func TestPipeSnapLost_ListingFailedNoRetry(t *testing.T) {
	g := newPipeRig(t, pipeOpts{probe: unreadable})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnLocked("Ledger.xlsx"), lnNotDeleting(), lnStats(0, 1, 0)},
		hook: func() {
			g.dropSnapshots()
			g.vss.ListErrs = []error{errors.New("wmi unavailable")}
		}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "FAILED", "*", faults.CodeSRC01)
	if n := len(g.tool.steps("live_retry")) + len(g.tool.steps("rerun")); n != 0 {
		t.Fatalf("live retries and reruns = %d, want 0", n)
	}
	if d := g.detail(rows[0].ID); d["snapshot_lost"] != nil || d["without_snapshot"] != false {
		t.Fatalf("snapshot_lost %v, without_snapshot %v", d["snapshot_lost"], d["without_snapshot"])
	}
	checkTrace(t, g.traceRecs())
	g.wantNoSnapshotLeft()
}

// Lost in the first year's pass: the second year reads the drive too, guards included, and says so; one snapshot
// was made for the run.
func TestPipeSnapLost_LaterYearReadsDrive(t *testing.T) {
	g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}})
	g.tool.on("transfer", pStep{exit: 3, hook: g.dropSnapshots})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])

	for _, r := range rows {
		g.wantStatus(r.ID, "SUCCESS", "*", "")
		if d := g.detail(r.ID); d["without_snapshot"] != true {
			t.Fatalf("row %s without_snapshot = %v", r.FY, d["without_snapshot"])
		}
	}
	tr := g.tool.steps("transfer")
	if len(tr) != 2 || len(g.tool.steps("live_retry")) != 1 {
		t.Fatalf("transfers %d, live retries %d", len(tr), len(g.tool.steps("live_retry")))
	}
	if !strings.HasPrefix(tr[1].Args[1], g.src) {
		t.Fatalf("second year reads %q, want the drive", tr[1].Args[1])
	}
	exists := 0
	for _, c := range g.vss.Calls {
		if strings.HasPrefix(c, "exists ") {
			exists++
		}
	}
	if exists != 1 {
		t.Fatalf("Windows asked %d times whether the snapshot exists, want 1 (calls %v)", exists, g.vss.Calls)
	}
	checkTrace(t, g.traceRecs())
	g.wantNoSnapshotLeft()
}

// Mail (P164): a night saved by the live-drive retry sends nothing of its own; it counts as a night without a
// snapshot, so the third such night raises AAM-SNP-01 once, and a night with a snapshot closes it.
func TestPipeSnapLost_MailOnlyFromSnapshotNights(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	night := func(at time.Time, lose bool) store.Run {
		if lose {
			g.tool.on("transfer", pStep{exit: 3, hook: g.dropSnapshots})
		}
		rows := g.nightOccurrence("cloud", at)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
		return rows[0]
	}
	snp := func() int {
		n := 0
		for _, inc := range openIncidents(t, g, "cloud") {
			if inc.FaultCode == faults.CodeSNP01 {
				n++
			} else {
				t.Fatalf("unexpected incident %+v", inc)
			}
		}
		return n
	}
	// The first night also sends the one-off "initial backup complete" notice; count from there.
	base := 0
	for i := 0; i < 3; i++ {
		if i > 0 {
			g.env.Clock.Advance(24 * time.Hour)
		}
		night(bdT0.Add(time.Duration(i)*24*time.Hour), true)
		if i == 0 {
			base = *g.sends
		}
		want, wantSends := 0, base
		if i == 2 {
			want, wantSends = 1, base+1
		}
		if got := snp(); got != want || *g.sends != wantSends {
			t.Fatalf("after night %d: AAM-SNP-01 open %d (want %d), mails %d (want %d)", i+1, got, want, *g.sends, wantSends)
		}
	}
	if base > 1 {
		t.Fatalf("first night sent %d mails, want at most the initial-backup notice", base)
	}
	g.env.Clock.Advance(24 * time.Hour)
	night(bdT0.Add(3*24*time.Hour), false)
	if got := snp(); got != 0 {
		t.Fatalf("AAM-SNP-01 still open after a night with a snapshot")
	}
}

// P255 (1), #54: the snapshot drops at once and the retry starts in the same second as the first attempt: its
// `_versions` folder is still its own, one minute on (the real stamp has minute resolution). The skip rerun that
// follows the retry keeps the retry's folder.
func TestC2LiveRetryOwnVersionsFolderSameStamp(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: unreadable})
	g.tool.on("transfer", pStep{exit: 3, noStats: true, hook: g.dropSnapshots})
	g.tool.on("live_retry", pStep{exit: 1, log: []map[string]any{lnLocked("Ledger.xlsx"), lnNotDeleting(), lnStats(0, 1, 0)}})
	g.tool.on("rerun", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])

	tr, lr, rr := g.tool.steps("transfer"), g.tool.steps("live_retry"), g.tool.steps("rerun")
	if len(tr) != 1 || len(lr) != 1 || len(rr) != 1 {
		t.Fatalf("transfers %d, live retries %d, reruns %d", len(tr), len(lr), len(rr))
	}
	a, b, c := argAfter(tr[0].Args, "--backup-dir"), argAfter(lr[0].Args, "--backup-dir"), argAfter(rr[0].Args, "--backup-dir")
	if a == "" || a == b {
		t.Fatalf("backup dirs %q and %q: the retry would replace the first attempt's saved versions", a, b)
	}
	if want := nasTarget().VersionsDir("FY26-27", g.env.Clock.Now().Add(time.Minute)); b != want {
		t.Fatalf("retry backup dir %q, want %q (one minute on)", b, want)
	}
	if c != b {
		t.Fatalf("rerun backup dir %q, want the retry's %q", c, b)
	}
}

// #54: no clock advance: the first attempt, the live retry and the repair after it each get their own `_versions`
// folder; the repair avoids the first attempt's folder as well as the retry's.
func TestC2LiveRetryThenRepairThreeFolders(t *testing.T) {
	g := newPipeRig(t, pipeOpts{targets: []target.Target{nasTarget()}, probe: unreadable, checkNight: true, clockOK: true})
	g.tool.on("transfer", pStep{exit: 3, noStats: true, hook: g.dropSnapshots})
	g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* b.txt\n"})
	rows := g.occurrence("nas", nil)
	g.run(context.Background(), rows[0])

	tr, lr, rp := g.tool.steps("transfer"), g.tool.steps("live_retry"), g.tool.steps("repair")
	if len(tr) != 1 || len(lr) != 1 || len(rp) != 1 {
		t.Fatalf("transfers %d, live retries %d, repairs %d; detail %s", len(tr), len(lr), len(rp), g.row(rows[0].ID).DetailJSON)
	}
	a, b, c := argAfter(tr[0].Args, "--backup-dir"), argAfter(lr[0].Args, "--backup-dir"), argAfter(rp[0].Args, "--backup-dir")
	if a == "" || b == "" || c == "" || a == b || a == c || b == c {
		t.Fatalf("backup dirs: first %q, retry %q, repair %q; want three different folders", a, b, c)
	}
}
