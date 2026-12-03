//go:build integration && windows

package runner_test

// The run pipeline with REAL VSS snapshots on Windows Server 2016 (run elevated or as SYSTEM) and the real rclone
// 1.76.0. Both destinations are local folders. No path mapping: the guard walk, Mtimes, ProbeReadable, the
// measure walk and rclone all read \\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\... paths.
//
// Environment (all required, the tests skip without them):
//
//	AAM_TEST_VSS=1            enable
//	AAM_TEST_RCLONE           path to rclone.exe 1.76.0
//	AAM_TEST_VSS_BASE         lab folder on the volume to snapshot, e.g. E:\aam_lab\pipe_vss (everything is made below it)
//
// Only snapshots these tests made are deleted, by the ID the ledger recorded.

import (
	"context"
	"encoding/json"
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
	boot := "vss-" + o.name
	if o.checkNight {
		boot += "-check" // a second runner over the same trace folder needs its own boot id
	}
	d := runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        db,
		Tool:         rclone.NewTool(exe, time.Now, 2*time.Second, applog.Discard()),
		Targets:      map[string]target.Target{"nas": &realNAS{pipeTarget{name: "nas", kind: "nas", root: nasRoot}}, "cloud": &pipeTarget{name: "cloud", kind: "cloud", root: cldRoot}},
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
	return &vRig{t: t, r: r, env: env, mgr: mgr, hook: hook, caseDir: caseDir, src: src, nasRoot: nasRoot, cldRoot: cldRoot, trace: traceDir, db: db}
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
	}
	g.t.Logf("EVIDENCE no snapshot of ours remains (%d recorded, all deleted in Windows and in the ledger)", len(srows))
}

// cleanupIDs deletes our own recorded snapshots if a test failed halfway.
func (g *vRig) cleanupIDs() {
	g.t.Cleanup(func() {
		ctx := context.Background()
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
	if len(ids) != 1 || !strings.HasPrefix(g.hook.reads[0], `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy`) {
		t.Fatalf("ids %v reads %v: not a real snapshot path", ids, g.hook.reads)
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

// TestVSS_6c_VolumeRootReadPath: a source at the volume root would sync the whole drive (other people's lab
// folders), so the pipeline is not run there. The pieces that read a root read path with its trailing
// backslash are: Acquire, the guard walk, Mtimes, ProbeReadable and rclone itself (listing, depth 1).
func TestVSS_6c_VolumeRootReadPath(t *testing.T) {
	base := vssBase(t)
	ctx := context.Background()
	exe := os.Getenv("AAM_TEST_RCLONE")
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: filepath.Join(base, "c6c_db")})
	if err != nil {
		if mk := os.MkdirAll(filepath.Join(base, "c6c_db"), 0o755); mk != nil {
			t.Fatal(mk)
		}
		db, _, err = store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: filepath.Join(base, "c6c_db")})
		if err != nil {
			t.Fatal(err)
		}
	}
	defer db.Close()
	writeFile(t, filepath.Join(base, "c6c_db", "before_snapshot.txt"), "x")
	mgr := &snap.Manager{VSS: winsys.VSS{}, Ledger: db, Now: time.Now, RetryWait: 3 * time.Second}
	root := filepath.VolumeName(base) + `\`
	l, err := mgr.Acquire(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release(ctx)
	if l.FromDrive {
		t.Fatalf("from drive: %v %v", l.CannotSnapshot, l.CreateErr)
	}
	t.Logf("EVIDENCE root lease: snapshot %s read path %q", l.Snapshot.ID, l.ReadPath)
	if !strings.HasSuffix(l.ReadPath, `\`) {
		t.Fatalf("no trailing backslash: %q", l.ReadPath)
	}
	wr, err := source.FirstRegularFile(ctx, l.ReadPath, nil)
	t.Logf("EVIDENCE FirstRegularFile(root): %+v err %v", wr, err)
	if err != nil {
		t.Fatalf("FirstRegularFile: %v", err)
	}
	rel := strings.TrimPrefix(filepath.Join(base, "c6c_db"), root)
	t.Logf("EVIDENCE ProbeReadable dir %s: %v", rel, func() string { ok, w := source.ProbeReadable(l.ReadPath, rel, true); return fmt.Sprint(ok, " ", w) }())
	if ok, w := source.ProbeReadable(l.ReadPath, rel, true); !ok {
		t.Fatalf("ProbeReadable(root, %s) = false %s", rel, w)
	}
	relFile := strings.TrimPrefix(filepath.Join(base, "c6c_db", "before_snapshot.txt"), root)
	if ok, w := source.ProbeReadable(l.ReadPath, relFile, false); !ok || w != "" {
		t.Fatalf("ProbeReadable of a file that existed before the snapshot = %v %q", ok, w)
	}
	mt := source.Mtimes(l.ReadPath, []string{relFile})
	t.Logf("EVIDENCE Mtimes(root read path, %s) = %+v", relFile, mt)
	if len(mt) != 1 {
		t.Fatalf("Mtimes returned %d entries, want 1", len(mt))
	}
	// A file created after the snapshot must not be visible in it (ProbeReadable reports a missing file as readable + not_found).
	writeFile(t, filepath.Join(base, "c6c_db", "after_snapshot.txt"), "x")
	relAfter := strings.TrimPrefix(filepath.Join(base, "c6c_db", "after_snapshot.txt"), root)
	if ok, w := source.ProbeReadable(l.ReadPath, relAfter, false); !ok || w != "not_found" {
		t.Fatalf("file created after the snapshot: ProbeReadable = %v %q, want true not_found", ok, w)
	}
	t.Logf("EVIDENCE file created after the snapshot is not_found in the snapshot root (as expected)")
	// How rclone 1.76.0 reads the snapshot root in its different spellings (the product passes ReadPath as is).
	sub := strings.Split(rel, `\`)[0] // aam_lab, a folder at the volume root
	variants := []struct{ name, path string }{
		{"exact ReadPath (trailing backslash)", l.ReadPath},
		{"trailing backslash removed", strings.TrimRight(l.ReadPath, `\`)},
		{"ReadPath + dot", l.ReadPath + "."},
		{"child folder " + sub, l.ReadPath + sub},
	}
	rootOK := false
	for i, v := range variants {
		out, err := exec.Command(exe, "lsf", "--max-depth", "1", v.path).CombinedOutput()
		t.Logf("EVIDENCE rclone lsf %-38s %q: err %v; output %.300q", v.name, v.path, err, out)
		if i == 0 && err == nil {
			rootOK = true
		}
	}
	if !rootOK {
		t.Errorf("rclone cannot list the snapshot root read path %q (see the variants above)", l.ReadPath)
	}
	if err := l.Release(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.SnapshotRows(ctx)
	for _, r := range rows {
		if r.State != store.SnapDeleted {
			t.Fatalf("ledger row not deleted: %+v", r)
		}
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
	hand, err := vss.CreateSnapshot(ctx, vi.GUIDPath)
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
	t.Logf("EVIDENCE recorded leftover %s removed", id)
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
