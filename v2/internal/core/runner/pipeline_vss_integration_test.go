//go:build integration && windows

package runner_test

// The run pipeline with REAL VSS snapshots on Windows Server 2016 (run elevated or as SYSTEM) and the real rclone
// 1.76.0. Both destinations are local folders. No path mapping: the guard walk, Mtimes, ProbeReadable, the
// measure walk and rclone all read the snapshot through its DOS device name, \\?\AAMSNAP_<GUID>\... (its target
// is \Device\HarddiskVolumeShadowCopyN; rclone cannot list the root of the GLOBALROOT device path itself).
//
// Environment (all required, the tests skip without them):
//
//	AAM_TEST_VSS=1            enable
//	AAM_TEST_RCLONE           path to rclone.exe 1.76.0
//	AAM_TEST_VSS_BASE         lab folder on the volume to snapshot, e.g. E:\aam_lab\pipe_vss (everything is made below it)
//	AAM_TEST_VSS_ROOT         case 6c only: the root of a small lab volume made for the test (a VHD), e.g. Q:\
//	                          (it is synced as a whole drive; never a real drive)
//
// Only snapshots these tests made are deleted, by the ID the ledger recorded.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/snap"
	"aam/internal/core/target"
	"aam/internal/flowtrace"
	"aam/internal/nas"
	"aam/internal/rclone"
	"aam/internal/source"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

func vssBase(t *testing.T) string {
	t.Helper()
	if os.Getenv("AAM_TEST_VSS") != "1" || os.Getenv("AAM_TEST_RCLONE") == "" || os.Getenv("AAM_TEST_VSS_BASE") == "" {
		t.Skip("set AAM_TEST_VSS=1, AAM_TEST_RCLONE and AAM_TEST_VSS_BASE to run the real VSS pipeline tests")
	}
	return os.Getenv("AAM_TEST_VSS_BASE")
}

// vSnapHook wraps the real snapshotter: after runs once the lease exists (live-drive change, lock, kill signal ...).
type vSnapHook struct {
	runner.Snapshotter
	after func(l runner.RunSnapshot)
	mu    sync.Mutex
	ids   []string
	reads []string
}

func (h *vSnapHook) Acquire(ctx context.Context, src string, runID int64) (runner.RunSnapshot, error) {
	l, err := h.Snapshotter.Acquire(ctx, src, runID)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.ids = append(h.ids, l.ID())
	h.reads = append(h.reads, l.ReadPath())
	h.mu.Unlock()
	if h.after != nil {
		h.after(l)
	}
	return l, nil
}

type vOpts struct {
	name       string
	srcRel     string // source folder below the case folder (default "src")
	srcPath    string // overrides the configured source path (a junction)
	years      []string
	checkNight bool
	bwlimit    string
	after      func(l runner.RunSnapshot)
	db         *store.DB
	stale      time.Duration
	nas        bool
	wholeDrive bool // source mode whole_drive; srcPath is the volume root and no year folders are made
}

type vRig struct {
	t       *testing.T
	r       *runner.Runner
	env     *tempenv.Env
	mgr     *snap.Manager
	hook    *vSnapHook
	caseDir string
	src     string
	nasRoot string
	cldRoot string
	trace   string
	db      *store.DB
	whole   bool
}

func newVRig(t *testing.T, o vOpts) *vRig {
	t.Helper()
	base := vssBase(t)
	exe := os.Getenv("AAM_TEST_RCLONE")
	env := tempenv.New(t, tempenv.Options{})
	caseDir := filepath.Join(base, o.name)
	if o.srcRel == "" {
		o.srcRel = "src"
	}
	src := filepath.Join(caseDir, o.srcRel)
	nasRoot, cldRoot := filepath.Join(caseDir, "nas"), filepath.Join(caseDir, "bucket")
	if o.years == nil {
		o.years = []string{"FY26-27"}
	}
	if o.wholeDrive {
		src = o.srcPath
		o.years = nil
	}
	for _, y := range o.years {
		if err := os.MkdirAll(filepath.Join(src, y), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{nasRoot, cldRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker, _ := json.Marshal(target.MarkerInfo{MarkerID: "m1"})
	for _, root := range []string{nasRoot, cldRoot} {
		writeFile(t, filepath.Join(root, target.MarkerName), string(marker))
	}
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	if o.wholeDrive {
		cfg.Source.Mode = "whole_drive"
	}
	cfg.Source.Path = src
	if o.srcPath != "" {
		cfg.Source.Path = o.srcPath
	}
	cfg.Guards.MaxDeleteFiles = 500
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 2
	cfg.Cloud.BWLimit = o.bwlimit
	db := env.DB
	if o.db != nil {
		db = o.db
	}
	for _, n := range []string{"nas", "cloud"} {
		if err := db.SetSetting(context.Background(), store.KeyAdoptedMarkerID(n), "m1"); err != nil {
			t.Fatal(err)
		}
	}
	mgr := &snap.Manager{VSS: winsys.VSS{}, Ledger: db, Now: time.Now, RetryWait: 3 * time.Second, StaleIntent: o.stale}
	hook := &vSnapHook{Snapshotter: runner.SnapManager(mgr), after: o.after}
	traceDir := filepath.Join(caseDir, "trace")
	var nasTgt target.Target = &realNAS{pipeTarget{name: "nas", kind: "nas", root: nasRoot}}
	if o.wholeDrive {
		nasTgt = &wholeNAS{realNAS{pipeTarget{name: "nas", kind: "nas", root: nasRoot}}}
	}
	boot := "vss-" + o.name
	if o.checkNight {
		boot += "-check" // a second runner over the same trace folder needs its own boot id
	}
	d := runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        db,
		Tool:         rclone.NewTool(exe, time.Now, 2*time.Second, applog.Discard()),
		Targets:      map[string]target.Target{"nas": nasTgt, "cloud": &pipeTarget{name: "cloud", kind: "cloud", root: cldRoot}},
		Notify:       &fakeNotifier{},
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          time.Now,
		BootID:       boot,
		PID:          1,
		EnableGuards: true,
		Snapshots:    hook,
		Trace:        flowtrace.New(traceDir, boot, time.Now, nil),
	}
	if o.checkNight {
		d.CheckNight = func(string, time.Time) bool { return true }
		d.Clock = fcChecker(t, time.Now())
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	return &vRig{t: t, r: r, env: env, mgr: mgr, hook: hook, caseDir: caseDir, src: src, nasRoot: nasRoot, cldRoot: cldRoot, trace: traceDir, db: db, whole: o.wholeDrive}
}

// wholeNAS keeps `_versions` beside the mirror root in whole_drive mode, as the product's nas.VersionsDir does
// (a --backup-dir inside the synced root is a fatal rclone error).
type wholeNAS struct{ realNAS }

func (t *wholeNAS) VersionsDir(fy string, at time.Time) string {
	return nas.VersionsDir(t.root, nas.ModeWholeDrive, fy, at)
}

// night runs one occurrence of target over the given years and returns the final rows.
func (g *vRig) night(targetName string, years ...string) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	if len(years) == 0 {
		years = []string{"FY26-27"}
	}
	var passes []runner.PassSpec
	for i, y := range years {
		passes = append(passes, runner.PassSpec{FY: y, Order: i + 1})
	}
	if g.whole {
		passes = []runner.PassSpec{{FY: "", Order: 0}}
	}
	var res runner.OccurrenceResult
	now := time.Now()
	if err := g.db.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: now, Trigger: "scheduled",
			Passes: passes, EnqueuedAt: now})
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
	first, err := g.db.GetRun(ctx, res.RowIDs[0])
	if err != nil {
		g.t.Fatal(err)
	}
	g.r.ExecuteRowForTest(ctx, first)
	var out []store.Run
	for _, id := range res.RowIDs {
		row, err := g.db.GetRun(ctx, id)
		if err != nil {
			g.t.Fatal(err)
		}
		out = append(out, row)
	}
	return out
}

func (g *vRig) recs() []tRec { return (&pipeRig{t: g.t, trace: g.trace}).traceRecs() }

// evidence logs the run's snapshot, read path, exit code, counts and row status; it returns the snapshot IDs of the ledger.
func (g *vRig) evidence(rows []store.Run) []string {
	g.t.Helper()
	ctx := context.Background()
	for _, row := range rows {
		d := detailOf(g.t, row)
		files, bytes := int64(-1), int64(-1)
		if row.FilesTransferred != nil {
			files = *row.FilesTransferred
		}
		if row.BytesTransferred != nil {
			bytes = *row.BytesTransferred
		}
		g.t.Logf("EVIDENCE row %d %s/%s: status %s reason %q fault %q exit_code %v files_transferred %d bytes %d", row.ID, row.Target, row.FY, row.Status, deref(row.StatusReason), deref(row.FaultCode), d["exit_code"], files, bytes)
		for _, k := range []string{"pass", "verify", "rerun", "full_check", "deletions", "skipped", "without_snapshot", "locked_count"} {
			if v, ok := d[k]; ok {
				b, _ := json.Marshal(v)
				g.t.Logf("EVIDENCE   detail.%s = %s", k, b)
			}
		}
	}
	for _, r := range g.recs() {
		if r.Edge != "end" || (r.Step != "S4" && r.Step != "S7b" && r.Step != "S7a" && r.Step != "S7d" && r.Step != "S7e" && r.Step != "S6" && r.Step != "S3") {
			continue
		}
		g.t.Logf("EVIDENCE trace %s %s %s %s %s", r.Step, r.FY, r.Outcome, r.Reason, string(r.Data))
	}
	var ids []string
	srows, err := g.db.SnapshotRows(ctx)
	if err != nil {
		g.t.Fatal(err)
	}
	for _, s := range srows {
		g.t.Logf("EVIDENCE ledger snapshot %s state %s note %q", s.ShadowID, s.State, s.Note)
		ids = append(ids, s.ShadowID)
	}
	g.t.Logf("EVIDENCE read paths: %v", g.hook.reads)
	return ids
}

// wantNoneOfOurs fails when any ledger snapshot still exists in Windows or any ledger row is open.
func (g *vRig) wantNoneOfOurs() {
	g.t.Helper()
	ctx := context.Background()
	open, err := g.db.OpenSnapshots(ctx)
	if err != nil || len(open) != 0 {
		g.t.Fatalf("ledger rows open: %+v (%v)", open, err)
	}
	srows, _ := g.db.SnapshotRows(ctx)
	for _, s := range srows {
		if s.ShadowID == "" {
			continue
		}
		ex, err := winsys.VSS{}.SnapshotExists(ctx, s.ShadowID)
		if err != nil || ex {
			g.t.Fatalf("snapshot %s still exists (%v, %v)", s.ShadowID, ex, err)
		}
		wantNoName(g.t, s.ShadowID)
	}
	g.t.Logf("EVIDENCE no snapshot of ours remains (%d recorded, all deleted in Windows and in the ledger)", len(srows))
}

// wantNoName fails when the snapshot's DOS device name (AAMSNAP_<GUID>) is still defined.
func wantNoName(t *testing.T, id string) {
	t.Helper()
	name, err := winsys.SnapshotAliasName(id)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := winsys.QueryDosDevice(name); err != nil || len(got) != 0 {
		t.Fatalf("name %s still defined: %v (%v)", name, got, err)
	}
}

// cleanupIDs deletes our own recorded snapshots if a test failed halfway.
func (g *vRig) cleanupIDs() {
	g.t.Cleanup(func() {
		ctx := context.Background()
		rows, _ := g.db.SnapshotRows(ctx)
		for _, r := range rows {
			if r.ShadowID != "" {
				_ = winsys.VSS{}.UnaliasSnapshot(r.ShadowID, r.DevicePath)
			}
		}
		for _, id := range g.hook.ids {
			if ex, _ := (winsys.VSS{}).SnapshotExists(ctx, id); ex {
				_ = winsys.VSS{}.DeleteSnapshot(ctx, id)
			}
		}
	})
}

func seedFiles(t *testing.T, dir string, names ...string) {
	for _, n := range names {
		writeFile(t, filepath.Join(dir, n), "content of "+n)
	}
}

// ---- case 1 ----

func TestVSS_1_CleanRunYearMode(t *testing.T) {
	g := newVRig(t, vOpts{name: "c1"})
	g.cleanupIDs()
	fy := filepath.Join(g.src, "FY26-27")
	seedFiles(t, fy, "a.txt", filepath.Join("Acc", "ledger.txt"), filepath.Join("Acc", "Sub", "b.txt"), "c.txt")
	rows := g.night("cloud")
	ids := g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	if len(ids) != 1 || !strings.HasPrefix(g.hook.reads[0], `\\?\AAMSNAP_`) {
		t.Fatalf("ids %v reads %v: not a read through the snapshot's name", ids, g.hook.reads)
	}
	if v := detailOf(t, rows[0])["verify"].(map[string]any); v["Pass"] != true {
		t.Fatalf("quick check %v", v)
	}
	for _, f := range []string{"a.txt", `Acc\ledger.txt`, `Acc\Sub\b.txt`, "c.txt"} {
		if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", f)); got != "content of "+f {
			t.Fatalf("%s = %q", f, got)
		}
	}
	g.wantNoneOfOurs()
	checkRealTrace(t, g.trace)
}

// ---- case 2 ----

// vHoldOpen starts another process that holds path open with no sharing; it returns once the lock is in place.
func vHoldOpen(t *testing.T, path string) {
	t.Helper()
	ready := path + ".held"
	script := fmt.Sprintf(`$f=[IO.File]::Open('%s','Open','ReadWrite','None'); Set-Content -Path '%s' -Value ok; Start-Sleep -Seconds 300`, path, ready)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait(); _ = os.Remove(ready) })
	for i := 0; i < 100 && !exists(ready); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if !exists(ready) {
		t.Fatal("holder process never locked the file")
	}
}

func TestVSS_2_FileHeldOpenByAnotherProcess(t *testing.T) {
	g := newVRig(t, vOpts{name: "c2"})
	g.cleanupIDs()
	fy := filepath.Join(g.src, "FY26-27")
	seedFiles(t, fy, "a.txt", "other.txt")
	held := filepath.Join(fy, "Ledger.xlsx")
	writeFile(t, held, "held ledger content")
	vHoldOpen(t, held)
	if _, err := os.ReadFile(held); err == nil {
		t.Fatal("live read of the held file succeeded: the lock is not exclusive")
	} else {
		t.Logf("EVIDENCE live read of the held file fails as expected: %v", err)
	}
	rows := g.night("cloud")
	g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", "Ledger.xlsx")); got != "held ledger content" {
		t.Fatalf("held file at the destination = %q", got)
	}
	sk, _ := g.db.SkippedPaths(context.Background(), "cloud", "FY26-27")
	if len(sk) != 0 {
		t.Fatalf("skipped files recorded: %+v", sk)
	}
	if rr, ok := detailOf(t, rows[0])["rerun"].(map[string]any); ok && rr["ran"] == true {
		t.Fatalf("rerun ran: %v", rr)
	}
	g.wantNoneOfOurs()
	checkRealTrace(t, g.trace)
}

// ---- case 3 ----

func TestVSS_3_ChangedAfterSnapshot(t *testing.T) {
	var g *vRig
	changed := false
	g = newVRig(t, vOpts{name: "c3", after: func(runner.RunSnapshot) {
		if !changed {
			changed = true
			writeFile(t, filepath.Join(g.src, "FY26-27", "Acc", "ledger.txt"), "v2 written to the live drive after the snapshot (longer)")
			writeFile(t, filepath.Join(g.src, "FY26-27", "late_new.txt"), "created after the snapshot")
		}
	}})
	g.cleanupIDs()
	fy := filepath.Join(g.src, "FY26-27")
	writeFile(t, filepath.Join(fy, "Acc", "ledger.txt"), "v1")
	seedFiles(t, fy, "a.txt")
	rows := g.night("cloud")
	g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", "Acc", "ledger.txt")); got != "v1" {
		t.Fatalf("destination ledger.txt = %q, want the snapshot's v1", got)
	}
	if exists(filepath.Join(g.cldRoot, "FY26-27", "late_new.txt")) {
		t.Fatal("a file created after the snapshot reached the destination")
	}
	if v := detailOf(t, rows[0])["verify"].(map[string]any); v["Pass"] != true {
		t.Fatalf("quick check %v", v)
	}
	if got := readFile(t, filepath.Join(fy, "Acc", "ledger.txt")); !strings.HasPrefix(got, "v2") {
		t.Fatalf("live file = %q", got)
	}
	g.wantNoneOfOurs()
	checkRealTrace(t, g.trace)
	// The next night picks the live changes up.
	rows = g.night("cloud")
	wantRow(t, rows[0], "SUCCESS")
	if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", "Acc", "ledger.txt")); !strings.HasPrefix(got, "v2") {
		t.Fatalf("second night ledger.txt = %q", got)
	}
	g.t.Logf("EVIDENCE second night status %s reason %q", rows[0].Status, deref(rows[0].StatusReason))
	g.wantNoneOfOurs()
}

// ---- case 4 ----

func TestVSS_4_CheckNightRepairs(t *testing.T) {
	g := newVRig(t, vOpts{name: "c4"})
	g.cleanupIDs()
	fy := filepath.Join(g.src, "FY26-27")
	writeFile(t, filepath.Join(fy, "a.txt"), "AAAA")
	writeFile(t, filepath.Join(fy, "b.txt"), "BBBB")
	rows := g.night("nas")
	wantRow(t, rows[0], "SUCCESS")
	dst := filepath.Join(g.nasRoot, "FY26-27", "a.txt")
	st, _ := os.Stat(dst)
	writeFile(t, dst, "XXXX")
	_ = os.Chtimes(dst, st.ModTime(), st.ModTime())

	g2 := newVRig(t, vOpts{name: "c4", checkNight: true, db: g.db})
	g2.cleanupIDs()
	rows = g2.night("nas")
	g2.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	fc := detailOf(t, rows[0])["full_check"].(map[string]any)
	if fc["result"] != "repaired" || fc["repaired_paths"].(float64) != 1 {
		t.Fatalf("full_check = %v", fc)
	}
	if got := readFile(t, dst); got != "AAAA" {
		t.Fatalf("a.txt at the destination = %q after the repair", got)
	}
	g2.wantNoneOfOurs()
	checkRealTrace(t, g2.trace)
}

// ---- case 5 ----

func TestVSS_5_LongPathAndMalayalam(t *testing.T) {
	g := newVRig(t, vOpts{name: "c5"})
	g.cleanupIDs()
	fy := filepath.Join(g.src, "FY26-27")
	deep := fy
	for i := 0; len(deep) < 300; i++ {
		deep = filepath.Join(deep, fmt.Sprintf("long_folder_name_%02d_abcdefghij", i))
	}
	long := filepath.Join(deep, "ലെഡ്ജർ ദീർഘ.txt")
	writeFile(t, long, "long path and malayalam")
	mal := filepath.Join(fy, "മലയാളം [2] ഫയൽ.txt")
	writeFile(t, mal, "malayalam name")
	seedFiles(t, fy, "plain.txt")
	t.Logf("EVIDENCE long source path length %d", len(long))
	rows := g.night("cloud")
	g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	rel, _ := filepath.Rel(g.src, long)
	dstLong := filepath.Join(g.cldRoot, rel)
	if len(dstLong) <= 260 {
		t.Fatalf("destination path only %d long", len(dstLong))
	}
	if got := readFile(t, `\\?\`+dstLong); got != "long path and malayalam" {
		t.Fatalf("long destination file = %q", got)
	}
	if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", "മലയാളം [2] ഫയൽ.txt")); got != "malayalam name" {
		t.Fatalf("malayalam file = %q", got)
	}
	if v := detailOf(t, rows[0])["verify"].(map[string]any); v["Pass"] != true {
		t.Fatalf("quick check %v", v)
	}
	t.Logf("EVIDENCE long destination path length %d", len(dstLong))
	g.wantNoneOfOurs()
	checkRealTrace(t, g.trace)
}

// ---- case 6 ----

func TestVSS_6a_DeepFolderSource(t *testing.T) {
	g := newVRig(t, vOpts{name: "c6a", srcRel: `d1\d2\d3\d4\Accounts Data`})
	g.cleanupIDs()
	seedFiles(t, filepath.Join(g.src, "FY26-27"), "a.txt", filepath.Join("x", "y.txt"))
	rows := g.night("cloud")
	g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", "x", "y.txt")); got != `content of x\y.txt` {
		t.Fatalf("y.txt = %q", got)
	}
	g.wantNoneOfOurs()
	checkRealTrace(t, g.trace)
}

func TestVSS_6b_SourceThroughJunction(t *testing.T) {
	base := vssBase(t)
	real := filepath.Join(base, "c6b", "realsrc")
	junc := filepath.Join(base, "c6b", "junction_src")
	if err := os.MkdirAll(filepath.Join(real, "FY26-27"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(junc)
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junc, real).CombinedOutput(); err != nil {
		t.Skipf("mklink /J: %v %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(junc) }) // removes the junction only, not its target
	g := newVRig(t, vOpts{name: "c6b", srcRel: "realsrc", srcPath: junc})
	g.cleanupIDs()
	seedFiles(t, filepath.Join(real, "FY26-27"), "a.txt", "b.txt")
	rows := g.night("cloud")
	g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	if got := readFile(t, filepath.Join(g.cldRoot, "FY26-27", "b.txt")); got != "content of b.txt" {
		t.Fatalf("b.txt = %q", got)
	}
	g.wantNoneOfOurs()
}

// TestVSS_6c_WholeDriveRoot: a whole-drive source at the root of a small lab volume (a VHD made for the test,
// AAM_TEST_VSS_ROOT). rclone 1.76.0 cannot list \\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\ (experiment
// 2026-12-03), so the lease reads through the snapshot's DOS device name \\?\AAMSNAP_<GUID>\. Part 1 checks
// the lease, every Go reader and rclone on that root, and that removing the name leaves the snapshot and the
// live drive as they were. Part 2 runs the pipeline in whole_drive mode: sync and quick check, then a check
// night with full check and repair, all reading the snapshot root.
func TestVSS_6c_WholeDriveRoot(t *testing.T) {
	base := vssBase(t)
	root := os.Getenv("AAM_TEST_VSS_ROOT")
	if root == "" {
		t.Skip(`set AAM_TEST_VSS_ROOT to the root of a lab volume made for this test (e.g. a VHD at Q:\)`)
	}
	if !strings.HasSuffix(root, `\`) {
		root += `\`
	}
	if len(root) != 3 || strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(base)) {
		t.Fatalf("AAM_TEST_VSS_ROOT %q must be the drive root of a separate lab volume", root)
	}
	ctx := context.Background()
	exe := os.Getenv("AAM_TEST_RCLONE")

	// The lab volume: plain files, a Malayalam name, a path over 260 characters, a file held open with no
	// sharing, and a symbolic link and a junction (the product's --skip-links must skip both).
	seedFiles(t, root, "a.txt", `Acc\ledger.txt`, `Acc\Sub\b.txt`)
	writeFile(t, root+"മലയാളം [2] ഫയൽ.txt", "malayalam name")
	deep := root // keep the backslash: filepath.Join("Q:", x) would give the relative "Q:x"
	for i := 0; len(deep) < 300; i++ {
		deep = filepath.Join(deep, fmt.Sprintf("long_folder_name_%02d_abcdefghij", i))
	}
	long := filepath.Join(deep, "ലെഡ്ജർ ദീർഘ.txt")
	writeFile(t, long, "long path and malayalam")
	for _, l := range []struct{ flag, name string }{{"/D", "inner_symlink"}, {"/J", "inner_junction"}} {
		if out, err := exec.Command("cmd", "/c", "mklink", l.flag, root+`Acc\`+l.name, root+`Acc\Sub`).CombinedOutput(); err != nil {
			t.Fatalf("mklink %s: %v %s", l.flag, err, out)
		}
	}
	held := root + "Ledger.xlsx"
	writeFile(t, held, "held ledger content")
	vHoldOpen(t, held)
	if _, err := os.ReadFile(held); err == nil {
		t.Fatal("live read of the held file succeeded: the lock is not exclusive")
	}

	g := newVRig(t, vOpts{name: "c6c", wholeDrive: true, srcPath: root})
	g.cleanupIDs()

	// ---- part 1: the lease on the root ----
	l, err := g.mgr.Acquire(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ex, _ := (winsys.VSS{}).SnapshotExists(ctx, l.Snapshot.ID); ex {
			_ = winsys.VSS{}.DeleteSnapshot(ctx, l.Snapshot.ID)
		}
	})
	if l.FromDrive {
		t.Fatalf("from drive: %v %v", l.CannotSnapshot, l.CreateErr)
	}
	name, _ := winsys.SnapshotAliasName(l.Snapshot.ID)
	t.Logf("EVIDENCE root lease: snapshot %s device %s read path %q", l.Snapshot.ID, l.Snapshot.DevicePath, l.ReadPath)
	if l.ReadPath != `\\?\`+name+`\` {
		t.Fatalf("read path %q, want \\\\?\\%s\\", l.ReadPath, name)
	}
	targets, err := winsys.QueryDosDevice(name)
	t.Logf("EVIDENCE name %s -> %v (%v)", name, targets, err)
	if len(targets) != 1 || `\\?\GLOBALROOT`+targets[0] != l.Snapshot.DevicePath {
		t.Fatalf("name target %v, want the snapshot device %s", targets, l.Snapshot.DevicePath)
	}
	wr, err := source.FirstRegularFile(ctx, l.ReadPath, nil)
	t.Logf("EVIDENCE FirstRegularFile(root): %+v err %v", wr, err)
	if err != nil {
		t.Fatalf("FirstRegularFile: %v", err)
	}
	if ok, w := source.ProbeReadable(l.ReadPath, "Acc", true); !ok {
		t.Fatalf("ProbeReadable(root, Acc) = false %s", w)
	}
	if ok, w := source.ProbeReadable(l.ReadPath, `Acc\ledger.txt`, false); !ok || w != "" {
		t.Fatalf("ProbeReadable(root, Acc\\ledger.txt) = %v %q", ok, w)
	}
	if mt := source.Mtimes(l.ReadPath, []string{`Acc\ledger.txt`}); len(mt) != 1 {
		t.Fatalf("Mtimes returned %d entries, want 1", len(mt))
	}
	writeFile(t, root+"after_snapshot.txt", "x")
	if ok, w := source.ProbeReadable(l.ReadPath, "after_snapshot.txt", false); !ok || w != "not_found" {
		t.Fatalf("file created after the snapshot: ProbeReadable = %v %q, want true not_found", ok, w)
	}
	lsf := func(p string) (string, error) {
		out, err := exec.Command(exe, "lsf", "-R", "--skip-links", p).Output()
		return string(out), err
	}
	out, err := lsf(l.ReadPath)
	t.Logf("EVIDENCE rclone lsf -R --skip-links %s: err %v; output %.600q", l.ReadPath, err, out)
	if err != nil {
		t.Fatalf("rclone cannot list the root read path: %v", err)
	}
	for _, want := range []string{"a.txt\n", "Acc/Sub/b.txt\n", "മലയാളം [2] ഫയൽ.txt\n", "Ledger.xlsx\n", "ലെഡ്ജർ ദീർഘ.txt\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("root listing lacks %q", want)
		}
	}
	for _, not := range []string{"inner_symlink", "inner_junction", "after_snapshot.txt"} {
		if strings.Contains(out, not) {
			t.Fatalf("root listing has %q", not)
		}
	}
	viaName, err1 := lsf(l.ReadPath + "Acc")
	viaDev, err2 := lsf(l.Snapshot.DevicePath + `\Acc`)
	t.Logf("EVIDENCE lsf Acc through the name %q (%v), through the device path %q (%v)", viaName, err1, viaDev, err2)
	if err1 != nil || err2 != nil || viaName != viaDev {
		t.Fatal("a folder lists differently through the name and through the device path")
	}
	// Removing the name removes only the name: the snapshot and the live drive are untouched.
	if err := (winsys.VSS{}).UnaliasSnapshot(l.Snapshot.ID, l.Snapshot.DevicePath); err != nil {
		t.Fatal(err)
	}
	wantNoName(t, l.Snapshot.ID)
	if got := readFile(t, l.Snapshot.DevicePath+`\Acc\ledger.txt`); got != `content of Acc\ledger.txt` {
		t.Fatalf("snapshot file after the name was removed = %q", got)
	}
	if got := readFile(t, root+`Acc\ledger.txt`); got != `content of Acc\ledger.txt` {
		t.Fatalf("live file after the name was removed = %q", got)
	}
	t.Logf("EVIDENCE name removed; snapshot and live files still read")
	if err := l.Release(ctx); err != nil {
		t.Fatalf("Release after the name was already removed: %v", err)
	}
	if ex, err := (winsys.VSS{}).SnapshotExists(ctx, l.Snapshot.ID); ex || err != nil {
		t.Fatalf("snapshot after Release: %v %v", ex, err)
	}
	_ = os.Remove(root + "after_snapshot.txt")

	// ---- part 2: the pipeline, whole_drive mode ----
	rows := g.night("nas")
	g.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	if len(g.hook.reads) != 1 || !strings.HasPrefix(g.hook.reads[0], `\\?\AAMSNAP_`) || !strings.HasSuffix(g.hook.reads[0], `\`) {
		t.Fatalf("pipeline read paths %v", g.hook.reads)
	}
	if v := detailOf(t, rows[0])["verify"].(map[string]any); v["Pass"] != true {
		t.Fatalf("quick check %v", v)
	}
	for f, want := range map[string]string{"a.txt": "content of a.txt", `Acc\Sub\b.txt`: `content of Acc\Sub\b.txt`, "മലയാളം [2] ഫയൽ.txt": "malayalam name", "Ledger.xlsx": "held ledger content"} {
		if got := readFile(t, filepath.Join(g.nasRoot, f)); got != want {
			t.Fatalf("%s at the destination = %q", f, got)
		}
	}
	dstLong := filepath.Join(g.nasRoot, strings.TrimPrefix(long, root))
	if got := readFile(t, `\\?\`+dstLong); got != "long path and malayalam" {
		t.Fatalf("long destination file = %q", got)
	}
	for _, not := range []string{`Acc\inner_symlink`, `Acc\inner_junction`, "System Volume Information"} {
		if _, err := os.Lstat(filepath.Join(g.nasRoot, not)); err == nil {
			t.Fatalf("%s reached the destination", not)
		}
	}
	t.Logf("EVIDENCE night 1: files copied from the snapshot root, links and System Volume Information skipped, long path %d", len(dstLong))

	// Check night: a damaged destination file (same size and time) is found and repaired from the root.
	dst := filepath.Join(g.nasRoot, "a.txt")
	st, _ := os.Stat(dst)
	writeFile(t, dst, strings.Repeat("X", int(st.Size())))
	_ = os.Chtimes(dst, st.ModTime(), st.ModTime())
	g2 := newVRig(t, vOpts{name: "c6c", wholeDrive: true, srcPath: root, checkNight: true, db: g.db})
	g2.cleanupIDs()
	rows = g2.night("nas")
	g2.evidence(rows)
	wantRow(t, rows[0], "SUCCESS")
	fc := detailOf(t, rows[0])["full_check"].(map[string]any)
	if fc["result"] != "repaired" || fc["repaired_paths"].(float64) != 1 {
		t.Fatalf("full_check = %v", fc)
	}
	if got := readFile(t, dst); got != "content of a.txt" {
		t.Fatalf("a.txt at the destination = %q after the repair", got)
	}
	g2.wantNoneOfOurs()
	checkRealTrace(t, g2.trace)
	if got := readFile(t, root+`Acc\ledger.txt`); got != `content of Acc\ledger.txt` {
		t.Fatalf("live file at the end = %q", got)
	}
}

// ---- case 7 ----

func TestVSS_7_SnapshotLostMidRun(t *testing.T) {
	var g *vRig
	var dropped string
	var dropErr error
	g = newVRig(t, vOpts{name: "c7", bwlimit: "100k", after: func(l runner.RunSnapshot) {
		id := l.ID()
		go func() {
			// Wait for rclone's transfer to start (S7a), let it run for a while, then delete our own snapshot.
			for i := 0; i < 600; i++ {
				time.Sleep(200 * time.Millisecond)
				for _, r := range g.recs() {
					if r.Step == "S7a" && r.Edge == "start" {
						time.Sleep(6 * time.Second)
						dropped = id
						dropErr = winsys.VSS{}.DeleteSnapshot(context.Background(), id)
						return
					}
				}
			}
		}()
	}})
	g.cleanupIDs()
	fy := filepath.Join(g.src, "FY26-27")
	seedFiles(t, fy, "small.txt")
	big := strings.Repeat("0123456789abcdef", 64*1024) // 1 MiB each
	for i := 0; i < 4; i++ {
		writeFile(t, filepath.Join(fy, fmt.Sprintf("big%d.bin", i)), big)
	}
	started := time.Now()
	rows := g.night("cloud")
	t.Logf("EVIDENCE run took %v; our snapshot %s deleted by the test (err %v)", time.Since(started).Round(time.Second), dropped, dropErr)
	g.evidence(rows)
	t.Logf("RESULT (recorded, not judged): status %s reason %q fault %q", rows[0].Status, deref(rows[0].StatusReason), deref(rows[0].FaultCode))
	if dropped == "" || dropErr != nil {
		t.Fatalf("the test did not delete the snapshot mid-run: %q %v", dropped, dropErr)
	}
	g.wantNoneOfOurs()
	checkRealTrace(t, g.trace)
}

// ---- case 8 ----

// The child runs a slow pipeline and reports its snapshot; the parent kills it.
func TestVSS_8_Child(t *testing.T) {
	ready := os.Getenv("AAM_VSS_CHILD_READY")
	if ready == "" {
		t.Skip("child of TestVSS_8_StartupCleanup only")
	}
	var g *vRig
	g = newVRig(t, vOpts{name: "c8child", bwlimit: "50k", after: func(l runner.RunSnapshot) {
		_ = os.WriteFile(ready, []byte(l.ID()+"\n"+g.env.Paths.Root), 0o600)
	}})
	seedFiles(t, filepath.Join(g.src, "FY26-27"), "small.txt")
	writeFile(t, filepath.Join(g.src, "FY26-27", "big.bin"), strings.Repeat("0123456789abcdef", 256*1024)) // 4 MiB at 50k/s
	g.night("cloud")
}

func TestVSS_8_StartupCleanup(t *testing.T) {
	base := vssBase(t)
	ctx := context.Background()
	vss := winsys.VSS{}
	caseDir := filepath.Join(base, "c8")
	_ = os.MkdirAll(caseDir, 0o755)
	ready := filepath.Join(caseDir, "ready.txt")
	_ = os.Remove(ready)

	cmd := exec.Command(os.Args[0], "-test.run=^TestVSS_8_Child$", "-test.v", "-test.timeout=15m")
	cmd.Env = append(os.Environ(), "AAM_VSS_CHILD_READY="+ready)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var id, childRoot string
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		if b, err := os.ReadFile(ready); err == nil && strings.Contains(string(b), "\n") {
			parts := strings.SplitN(string(b), "\n", 2)
			id, childRoot = parts[0], parts[1]
			break
		}
	}
	time.Sleep(4 * time.Second) // let rclone start transferring
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if id == "" {
		t.Fatal("child never reported a snapshot")
	}
	t.Logf("EVIDENCE child pid %d killed mid-run holding snapshot %s (ledger root %s)", cmd.Process.Pid, id, childRoot)
	// Our lab rclone may still run as an orphan: stop only the one started from our own copy.
	_ = exec.Command("powershell.exe", "-NoProfile", "-Command",
		fmt.Sprintf(`Get-CimInstance Win32_Process -Filter "Name='rclone.exe'" | Where-Object { $_.ExecutablePath -eq '%s' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }`, os.Getenv("AAM_TEST_RCLONE"))).Run()
	handID := ""
	t.Cleanup(func() {
		for _, x := range []string{id, handID} {
			if x != "" {
				if ex, _ := vss.SnapshotExists(ctx, x); ex {
					_ = vss.DeleteSnapshot(ctx, x)
				}
			}
		}
	})
	if ex, err := vss.SnapshotExists(ctx, id); !ex || err != nil {
		t.Fatalf("the killed run's snapshot should persist: (%v, %v)", ex, err)
	}
	idName, _ := winsys.SnapshotAliasName(id)
	nameTargets, _ := winsys.QueryDosDevice(idName)
	t.Logf("EVIDENCE the killed run's snapshot name %s -> %v", idName, nameTargets)
	if len(nameTargets) == 1 {
		t.Cleanup(func() { _ = vss.UnaliasSnapshot(id, `\\?\GLOBALROOT`+nameTargets[0]) })
	} else {
		t.Fatalf("the killed run's name %s should persist: %v", idName, nameTargets)
	}

	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: childRoot})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	open, _ := db.OpenSnapshots(ctx)
	t.Logf("EVIDENCE ledger open rows before cleanup: %d", len(open))

	// A snapshot made by hand with no record, on the same volume, plus an old intent that covers its time.
	vi, err := vss.VolumeOf(caseDir)
	if err != nil {
		t.Fatal(err)
	}
	var hand winsys.Snapshot
	for try := 1; ; try++ {
		hand, err = vss.CreateSnapshot(ctx, vi.GUIDPath)
		if err == nil || try == 4 || !errors.Is(err, winsys.ErrSnapBusy) {
			break
		}
		t.Logf("EVIDENCE hand-made snapshot attempt %d: %v; waiting", try, err)
		time.Sleep(15 * time.Second)
	}
	if err != nil {
		t.Fatalf("hand-made snapshot: %v", err)
	}
	handID = hand.ID
	t.Logf("EVIDENCE hand-made snapshot (no record) %s created %s", hand.ID, hand.CreatedAt)
	if _, err := db.BeginSnapshot(ctx, vi.GUIDPath, nil, hand.CreatedAt.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(7 * time.Second) // the intent is now older than the 2 s stale limit below

	g := newVRig(t, vOpts{name: "c8", db: db, stale: 2 * time.Second})
	g.r.StartupSnapshotCleanup(ctx)
	for _, r := range g.recs() {
		if r.Edge == "end" {
			t.Logf("EVIDENCE trace %s %s %s %s %s", r.Step, r.Occ, r.Outcome, r.Reason, string(r.Data))
		}
	}
	if ex, err := vss.SnapshotExists(ctx, id); ex || err != nil {
		t.Fatalf("recorded leftover %s still exists after the startup cleanup: (%v, %v)", id, ex, err)
	}
	wantNoName(t, id)
	t.Logf("EVIDENCE recorded leftover %s and its name %s removed", id, idName)
	if ex, err := vss.SnapshotExists(ctx, hand.ID); !ex || err != nil {
		t.Fatalf("hand-made snapshot %s was removed or unreadable: (%v, %v)", hand.ID, ex, err)
	}
	t.Logf("EVIDENCE hand-made snapshot %s still exists (not deleted)", hand.ID)
	found := false
	for _, r := range g.recs() {
		if r.Step == "S3" && r.Edge == "end" && strings.Contains(strings.ToUpper(string(r.Data)), strings.ToUpper(strings.Trim(hand.ID, "{}"))) {
			found = true
		}
	}
	if !found {
		t.Errorf("the hand-made snapshot is not reported as a suspect in the S3 trace")
	}
	if err := vss.DeleteSnapshot(ctx, hand.ID); err != nil {
		t.Fatalf("delete hand-made snapshot by ID: %v", err)
	}
	handID = ""
	t.Logf("EVIDENCE hand-made snapshot %s deleted by the test", hand.ID)
}
