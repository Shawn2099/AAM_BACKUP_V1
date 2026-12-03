//go:build windows

package runner_test

// The run pipeline with the real rclone 1.76.0 (gated: AAM_TEST_RCLONE=<path to rclone.exe>). Both destinations
// are local folders: the NAS stand-in is a folder used with --backup-dir, the bucket stand-in is a folder used
// with the cloud flags (rclone ignores the gcs flags on a local path). Real VSS needs administrator rights, so the
// snapshot is a stand-in that copies the source to a folder at acquire time: the run must read that copy, and a
// change made to the live source after the "snapshot" must not reach the destination.
//
// Run: AAM_TEST_RCLONE=...\rclone.exe go test ./internal/core/runner/ -run TestRealRclone -v

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/snap"
	"aam/internal/core/target"
	"aam/internal/flowtrace"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// copySnapshotter "snapshots" the source by copying it (kilobytes) at acquire time.
type copySnapshotter struct {
	mu       sync.Mutex
	base     string
	n        int
	after    func(copyDir string) // runs once the copy exists (lock a file in it, change the live source)
	released []string
}

func (c *copySnapshotter) CleanLeftovers(context.Context) (snap.CleanReport, error) {
	return snap.CleanReport{}, nil
}

func (c *copySnapshotter) Acquire(_ context.Context, src string, _ int64) (runner.RunSnapshot, error) {
	c.mu.Lock()
	c.n++
	dir := filepath.Join(c.base, "snap"+string(rune('0'+c.n)))
	c.mu.Unlock()
	if err := copyTree(src, dir); err != nil {
		return nil, err
	}
	if c.after != nil {
		c.after(dir)
	}
	return &copyLease{c: c, dir: dir}, nil
}

type copyLease struct {
	c   *copySnapshotter
	dir string
}

func (l *copyLease) ReadPath() string { return l.dir }
func (l *copyLease) FromDrive() bool  { return false }
func (l *copyLease) ID() string       { return "{COPY-" + filepath.Base(l.dir) + "}" }
func (l *copyLease) Serial() string   { return "ABCD-0001" }
func (l *copyLease) Facts() map[string]any {
	return map[string]any{"id": l.ID(), "read_path": l.dir, "from_drive": false}
}
func (l *copyLease) Exists(context.Context) (bool, error) {
	_, err := os.Stat(l.dir)
	return err == nil, nil
}
func (l *copyLease) Release(context.Context) error {
	l.c.mu.Lock()
	l.c.released = append(l.c.released, l.dir)
	l.c.mu.Unlock()
	return nil // the folder is left for the test to inspect; t.TempDir removes it
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
		// A snapshot shows the files with their own times.
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.Chtimes(out, info.ModTime(), info.ModTime())
	})
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// lockExclusive opens path with no sharing, as an application holding a file open does. The handle is closed at
// the end of the test.
func lockExclusive(t *testing.T, path string) {
	t.Helper()
	p, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("lock %s: %v", path, err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(h) })
}

type realRig struct {
	t       *testing.T
	r       *runner.Runner
	env     *tempenv.Env
	src     string
	nasRoot string
	cldRoot string
	snaps   *copySnapshotter
	trace   string
}

// realNAS is the NAS stand-in: a local folder with `_versions` beside the year folders.
type realNAS struct{ pipeTarget }

func (t *realNAS) VersionsDir(fy string, at time.Time) string {
	stamp := at.UTC().Format("2006-01-02_150405")
	if fy != "" {
		stamp += "_" + fy
	}
	return filepath.Join(t.root, "_versions", stamp)
}

func newRealRig(t *testing.T) *realRig {
	t.Helper()
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("AAM_TEST_RCLONE not set")
	}
	env := tempenv.New(t, tempenv.Options{})
	base := t.TempDir()
	src := filepath.Join(base, "src")
	nasRoot := filepath.Join(base, "nas")
	cldRoot := filepath.Join(base, "bucket")
	for _, d := range []string{filepath.Join(src, "FY26-27"), nasRoot, cldRoot} {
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
	cfg.Guards.MaxDeleteFiles = 500
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 2
	nas := &realNAS{pipeTarget{name: "nas", kind: "nas", root: nasRoot}}
	cld := &pipeTarget{name: "cloud", kind: "cloud", root: cldRoot}
	for _, n := range []string{"nas", "cloud"} {
		if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(n), "m1"); err != nil {
			t.Fatal(err)
		}
	}
	snaps := &copySnapshotter{base: filepath.Join(base, "snaps")}
	traceDir := filepath.Join(env.Paths.Root, "trace")
	r, err := runner.New(runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         rclone.NewTool(exe, time.Now, 2*time.Second, applog.Discard()),
		Targets:      map[string]target.Target{"nas": nas, "cloud": cld},
		Notify:       &fakeNotifier{},
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          time.Now,
		BootID:       "real",
		PID:          1,
		EnableGuards: true,
		Snapshots:    snaps,
		Trace:        flowtrace.New(traceDir, "real", time.Now, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &realRig{t: t, r: r, env: env, src: src, nasRoot: nasRoot, cldRoot: cldRoot, snaps: snaps, trace: traceDir}
}

func (g *realRig) night(targetName string) store.Run {
	g.t.Helper()
	ctx := context.Background()
	var res runner.OccurrenceResult
	now := time.Now()
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: now, Trigger: "scheduled",
			Passes: []runner.PassSpec{{FY: "FY26-27", Order: 1}}, EnqueuedAt: now})
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
	row, err := g.env.DB.GetRun(ctx, res.RowIDs[0])
	if err != nil {
		g.t.Fatal(err)
	}
	g.r.ExecuteRowForTest(ctx, row)
	got, err := g.env.DB.GetRun(ctx, row.ID)
	if err != nil {
		g.t.Fatal(err)
	}
	return got
}

func detailOf(t *testing.T, r store.Run) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal([]byte(r.DetailJSON), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wantRow(t *testing.T, r store.Run, st string) {
	t.Helper()
	if r.Status != st {
		t.Fatalf("row %d (%s) = %s/%s/%s, want %s; detail %s", r.ID, r.Target, r.Status, deref(r.StatusReason), deref(r.FaultCode), st, r.DetailJSON)
	}
}

func checkRealTrace(t *testing.T, dir string) {
	t.Helper()
	g := &pipeRig{t: t, trace: dir}
	checkTrace(t, g.traceRecs())
}

// A clean run to both destinations reads the snapshot, not the live source.
func TestRealRclone_CleanRunReadsSnapshot(t *testing.T) {
	g := newRealRig(t)
	writeFile(t, filepath.Join(g.src, "FY26-27", "Acc", "ledger.txt"), "v1")
	writeFile(t, filepath.Join(g.src, "FY26-27", "മലയാളം [2].txt"), "m")
	saved := false
	g.snaps.after = func(string) {
		// Staff save once, just after the NAS run's snapshot: the NAS copy holds the snapshot's v1; the cloud
		// run later makes its own snapshot, which holds v2.
		if !saved {
			saved = true
			writeFile(t, filepath.Join(g.src, "FY26-27", "Acc", "ledger.txt"), "v2-after-snapshot")
		}
	}
	want := map[string]string{"nas": "v1", "cloud": "v2-after-snapshot"}
	for _, tg := range []string{"nas", "cloud"} {
		row := g.night(tg)
		wantRow(t, row, "SUCCESS")
		root := map[string]string{"nas": g.nasRoot, "cloud": g.cldRoot}[tg]
		if got := readFile(t, filepath.Join(root, "FY26-27", "Acc", "ledger.txt")); got != want[tg] {
			t.Fatalf("%s ledger.txt = %q, want %q (the run's own snapshot)", tg, got, want[tg])
		}
		if !exists(filepath.Join(root, "FY26-27", "മലയാളം [2].txt")) {
			t.Fatalf("%s: Malayalam name not copied", tg)
		}
		d := detailOf(t, row)
		if v := d["verify"].(map[string]any); v["Pass"] != true {
			t.Fatalf("%s quick check = %v", tg, v)
		}
		// The test write left nothing behind.
		ents, _ := os.ReadDir(root)
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".aam_write_test_") {
				t.Fatalf("%s: test write file left: %s", tg, e.Name())
			}
		}
	}
	if len(g.snaps.released) != 2 {
		t.Fatalf("snapshots released = %d, want 2", len(g.snaps.released))
	}
	checkRealTrace(t, g.trace)
}

// A file held open in the source (in the snapshot) is skipped by the rerun; the deletion the first attempt
// could not apply is applied; the pass is SKIPPED_FILES and the deleted file is in `_versions`.
func TestRealRclone_LockedFileRerunSkippedFiles(t *testing.T) {
	g := newRealRig(t)
	writeFile(t, filepath.Join(g.src, "FY26-27", "keep.txt"), "k")
	writeFile(t, filepath.Join(g.src, "FY26-27", "Ledger.xlsx"), "locked content")
	writeFile(t, filepath.Join(g.src, "FY26-27", "old.txt"), "old")
	wantRow(t, g.night("nas"), "SUCCESS")

	// Next night: old.txt was deleted at the source; Ledger.xlsx is held open with no sharing.
	if err := os.Remove(filepath.Join(g.src, "FY26-27", "old.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(g.src, "FY26-27", "Ledger.xlsx"), "changed while open")
	writeFile(t, filepath.Join(g.src, "FY26-27", "new.txt"), "n")
	g.snaps.after = func(dir string) { lockExclusive(t, filepath.Join(dir, "FY26-27", "Ledger.xlsx")) }
	row := g.night("nas")
	wantRow(t, row, "SKIPPED_FILES")
	d := detailOf(t, row)
	rr := d["rerun"].(map[string]any)
	if rr["allowed"] != true || rr["ran"] != true {
		t.Fatalf("rerun = %v", rr)
	}
	if exists(filepath.Join(g.nasRoot, "FY26-27", "old.txt")) {
		t.Fatal("old.txt still in main: the deletion was not applied")
	}
	found := false
	_ = filepath.WalkDir(filepath.Join(g.nasRoot, "_versions"), func(p string, de fs.DirEntry, err error) error {
		if err == nil && !de.IsDir() && de.Name() == "old.txt" {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatal("old.txt not in _versions")
	}
	if !exists(filepath.Join(g.nasRoot, "FY26-27", "new.txt")) {
		t.Fatal("new.txt not copied")
	}
	if row.FilesDeleted == nil || *row.FilesDeleted != 1 {
		t.Fatalf("files_deleted = %v, want 1", row.FilesDeleted)
	}
	sk, _ := g.env.DB.SkippedPaths(context.Background(), "nas", "FY26-27")
	if len(sk) != 1 || sk[0].Path != "Ledger.xlsx" {
		t.Fatalf("skipped = %+v", sk)
	}
	// One `_versions` folder for the night.
	vs, _ := os.ReadDir(filepath.Join(g.nasRoot, "_versions"))
	if len(vs) != 1 {
		t.Fatalf("_versions folders = %d, want 1", len(vs))
	}
	checkRealTrace(t, g.trace)
}

// Deletions are counted from the log: NAS "Moved into backup dir", cloud "Deleted".
func TestRealRclone_DeletionCounting(t *testing.T) {
	g := newRealRig(t)
	for _, n := range []string{"a", "b", "c", "d"} {
		writeFile(t, filepath.Join(g.src, "FY26-27", "Dir", n+".txt"), n)
	}
	writeFile(t, filepath.Join(g.src, "FY26-27", "stay.txt"), "s")
	wantRow(t, g.night("nas"), "SUCCESS")
	wantRow(t, g.night("cloud"), "SUCCESS")
	for _, n := range []string{"a", "b", "c"} {
		if err := os.Remove(filepath.Join(g.src, "FY26-27", "Dir", n+".txt")); err != nil {
			t.Fatal(err)
		}
	}
	for _, tg := range []string{"nas", "cloud"} {
		row := g.night(tg)
		wantRow(t, row, "SUCCESS")
		if row.FilesDeleted == nil || *row.FilesDeleted != 3 {
			t.Fatalf("%s files_deleted = %v, want 3", tg, row.FilesDeleted)
		}
		dl := detailOf(t, row)["deletions"].(map[string]any)
		if dl["consistent"] != true || dl["files"].(float64) != 3 {
			t.Fatalf("%s deletions = %v", tg, dl)
		}
		// 3 of 5 files is over the limit (floor 2): a notice, not a block.
		if dl["over_limit"] != true {
			t.Fatalf("%s over_limit = %v", tg, dl["over_limit"])
		}
	}
}

// Nothing changed: SUCCESS no_changes, no quick check needed.
func TestRealRclone_NothingToDo(t *testing.T) {
	g := newRealRig(t)
	writeFile(t, filepath.Join(g.src, "FY26-27", "x.txt"), "x")
	wantRow(t, g.night("cloud"), "SUCCESS")
	row := g.night("cloud")
	wantRow(t, row, "SUCCESS")
	if deref(row.StatusReason) != "no_changes" {
		t.Fatalf("reason = %q, want no_changes", deref(row.StatusReason))
	}
	v := detailOf(t, row)["verify"].(map[string]any)
	if v["skipped"] != "nothing_copied" {
		t.Fatalf("verify = %v", v)
	}
	checkRealTrace(t, g.trace)
}

// Check night with the real rclone: a destination file changed behind the program's back (same size and time)
// is found by the full check on the run's snapshot, copied again with --ignore-times and checked again.
func TestRealRclone_CheckNightRepairs(t *testing.T) {
	g := newRealRig(t)
	writeFile(t, filepath.Join(g.src, "FY26-27", "a.txt"), "AAAA")
	writeFile(t, filepath.Join(g.src, "FY26-27", "b.txt"), "BBBB")
	wantRow(t, g.night("nas"), "SUCCESS")
	dst := filepath.Join(g.nasRoot, "FY26-27", "a.txt")
	st, _ := os.Stat(dst)
	writeFile(t, dst, "XXXX")
	_ = os.Chtimes(dst, st.ModTime(), st.ModTime())

	g.r = rebuildWith(t, g, func(d *runner.Deps) {
		d.CheckNight = func(string, time.Time) bool { return true }
		d.Clock = fcChecker(t, time.Now())
	})
	row := g.night("nas")
	wantRow(t, row, "SUCCESS")
	fc := detailOf(t, row)["full_check"].(map[string]any)
	if fc["result"] != "repaired" || fc["repaired_paths"].(float64) != 1 {
		t.Fatalf("full_check = %v", fc)
	}
	if got := readFile(t, dst); got != "AAAA" {
		t.Fatalf("a.txt at the destination = %q after the repair", got)
	}
	checkRealTrace(t, g.trace)
}

// rebuildWith makes a new runner over the same store, destinations, snapshots and trace, with change applied.
func rebuildWith(t *testing.T, g *realRig, change func(*runner.Deps)) *runner.Runner {
	t.Helper()
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = g.src
	cfg.Guards.MaxDeleteFiles = 500
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 2
	d := runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        g.env.DB,
		Tool:         rclone.NewTool(os.Getenv("AAM_TEST_RCLONE"), time.Now, 2*time.Second, applog.Discard()),
		Targets:      map[string]target.Target{"nas": &realNAS{pipeTarget{name: "nas", kind: "nas", root: g.nasRoot}}, "cloud": &pipeTarget{name: "cloud", kind: "cloud", root: g.cldRoot}},
		Notify:       &fakeNotifier{},
		Config:       func() *config.Config { return &cfg },
		Paths:        g.env.Paths,
		Now:          time.Now,
		BootID:       "real",
		PID:          1,
		EnableGuards: true,
		Snapshots:    g.snaps,
		Trace:        flowtrace.New(g.trace, "real2", time.Now, nil),
	}
	change(&d)
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The most dangerous look-alike: the NAS copy of a file is held open (by staff on the NAS). rclone reports it
// like a locked source file, but the program can open the source, so nothing is excluded and no rerun runs:
// the pass is PARTIAL, never SKIPPED_FILES (ARCHITECTURE s6 [d6], local exp finding 2).
func TestRealRclone_DestinationFileHeldIsNotExcluded(t *testing.T) {
	g := newRealRig(t)
	writeFile(t, filepath.Join(g.src, "FY26-27", "Ledger.xlsx"), "v1")
	writeFile(t, filepath.Join(g.src, "FY26-27", "other.txt"), "o")
	wantRow(t, g.night("nas"), "SUCCESS")
	writeFile(t, filepath.Join(g.src, "FY26-27", "Ledger.xlsx"), "v2 longer")
	lockExclusive(t, filepath.Join(g.nasRoot, "FY26-27", "Ledger.xlsx"))
	row := g.night("nas")
	if row.Status == "SKIPPED_FILES" || row.Status == "SUCCESS" {
		t.Fatalf("status = %s, want a failed pass (PARTIAL or FAILED); detail %s", row.Status, row.DetailJSON)
	}
	d := detailOf(t, row)
	if rr, ok := d["rerun"].(map[string]any); ok && rr["ran"] == true {
		t.Fatalf("rerun ran: %v", rr)
	}
	sk, _ := g.env.DB.SkippedPaths(context.Background(), "nas", "FY26-27")
	if len(sk) != 0 {
		t.Fatalf("skipped paths recorded: %+v", sk)
	}
	t.Logf("status %s/%s, rerun %v", row.Status, deref(row.StatusReason), d["rerun"])
	checkRealTrace(t, g.trace)
}
