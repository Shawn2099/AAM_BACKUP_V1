package source

// Tests for the audit time adapter (M6-C20b): SourceTimes (13 s6.1 P-1), AncestorTimes (P-2),
// DestTimes (P-4), NewestTime (P-5) and NewestMtime (spec 09 s13.6 GRD-241/242, s6.10).
//
// Real files only: t.TempDir plus os.Chtimes. Package source (internal test) so the STUB block below can
// declare the new symbols until internal/source/times.go lands.
//
// Layer: source is L1; this file imports stdlib only and must not import verify (the audit wiring converts
// source.TimeInfo to verify.TimeInfo).
//
// Platform notes:
//   - Windows creation time is "now" for any file created by the test. SourceTimes (P-1) and NewestTime (P-5)
//     take max(mtime, creation), so on Windows their results are a lower bound (>= mtime) and only the
//     non-Windows run checks them exactly. NewestMtime, AncestorTimes and DestTimes use plain mtime and are
//     exact on every platform.
//   - Symlink rows need os.Symlink; they skip when the process cannot create links (Windows without
//     Developer Mode or privilege).

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// tmBase is a fixed past instant. Test trees are stamped relative to it; creation times are "now".
var tmBase = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

// tmTol is the comparison tolerance for times read back from the file system.
const tmTol = time.Second

// tmIgnore is the ignore list used by the NewestMtime and NewestTime rows (same names as 09 s6.8).
var tmIgnore = []string{"desktop.ini", "thumbs.db"}

func tmWrite(t *testing.T, p string, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", p, err)
	}
}

func tmMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", p, err)
	}
}

func tmChtimes(t *testing.T, p string, when time.Time) {
	t.Helper()
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatalf("Chtimes(%s): %v", p, err)
	}
}

func tmClose(a, b time.Time) bool {
	d := a.Sub(b)
	if d < 0 {
		d = -d
	}
	return d <= tmTol
}

// tmWantSource checks a SourceTimes result against the file's mtime. Source time is max(mtime, creation):
// it must be known and not older than the mtime; on non-Windows (no creation time used) it must equal the mtime.
func tmWantSource(t *testing.T, key string, got TimeInfo, mtime time.Time) {
	t.Helper()
	if !got.Known {
		t.Fatalf("%s: Known=false, want known source time (mtime %v)", key, mtime)
	}
	if got.T.Before(mtime.Add(-tmTol)) {
		t.Errorf("%s: T=%v is older than mtime %v", key, got.T, mtime)
	}
	if runtime.GOOS != "windows" && !tmClose(got.T, mtime) {
		t.Errorf("%s: T=%v, want mtime %v", key, got.T, mtime)
	}
}

// tmWantUnknown checks that a path has no known time. An absent key and a key with Known=false both pass,
// because audit reads only .Known.
func tmWantUnknown(t *testing.T, key string, m map[string]TimeInfo) {
	t.Helper()
	if got := m[key]; got.Known {
		t.Errorf("%s: Known=true (T=%v), want unknown", key, got.T)
	}
}

// ---- P-1: SourceTimes ----

func TestP1_SourceTimes_FileMtimeIsSourceTime(t *testing.T) {
	root := t.TempDir()
	mt := tmBase.Add(-3 * time.Hour)
	p := filepath.Join(root, "docs", "plan.txt")
	tmWrite(t, p, "plan")
	tmChtimes(t, p, mt)

	got := SourceTimes(root, []string{"docs/plan.txt"})
	tmWantSource(t, "docs/plan.txt", got["docs/plan.txt"], mt)
}

func TestP1_SourceTimes_MissingFileAndMissingRoot(t *testing.T) {
	root := t.TempDir()
	tmWrite(t, filepath.Join(root, "a.txt"), "a")

	got := SourceTimes(root, []string{"gone.txt", "docs/gone.txt"})
	tmWantUnknown(t, "gone.txt", got)
	tmWantUnknown(t, "docs/gone.txt", got)

	missingRoot := filepath.Join(t.TempDir(), "no-such-root")
	got = SourceTimes(missingRoot, []string{"a.txt"})
	tmWantUnknown(t, "a.txt", got)
}

// P-1 on Windows: a copied or moved file keeps an old mtime, so the creation time must count.
func TestP1_SourceTimes_CopiedFileOldMtimeUsesCreation(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("creation time is only read on Windows (P-1)")
	}
	root := t.TempDir()
	p := filepath.Join(root, "copied.txt")
	start := time.Now()
	tmWrite(t, p, "copied")
	tmChtimes(t, p, tmBase.Add(-48*time.Hour))

	got := SourceTimes(root, []string{"copied.txt"})
	if !got["copied.txt"].Known {
		t.Fatalf("copied.txt: Known=false, want known")
	}
	if got["copied.txt"].T.Before(start.Add(-2 * time.Second)) {
		t.Errorf("creation time ignored: T=%v, file created after %v (P-1: max(mtime, creation))",
			got["copied.txt"].T, start)
	}
}

// Symlink and junction rows: rclone runs with --skip-links, so a link is never read through. The adapter
// must not report the target's time for a link (Known=false), and must not follow a link used as a folder
// on the way to a file.
func TestSkipLinks_SourceTimesDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	outFile := filepath.Join(outside, "out.txt")
	tmWrite(t, outFile, "outside")

	root := t.TempDir()
	tmWrite(t, filepath.Join(root, "real.txt"), "real")
	fileLink := filepath.Join(root, "flink.txt")
	if err := os.Symlink(outFile, fileLink); err != nil {
		t.Skipf("cannot create file symlink (needs privilege or Developer Mode): %v", err)
	}
	dirLink := filepath.Join(root, "linkdir")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Skipf("cannot create directory symlink: %v", err)
	}
	tmChtimes(t, filepath.Join(root, "real.txt"), tmBase.Add(-time.Hour))

	got := SourceTimes(root, []string{"real.txt", "flink.txt", "linkdir", "linkdir/out.txt"})
	tmWantSource(t, "real.txt", got["real.txt"], tmBase.Add(-time.Hour))
	tmWantUnknown(t, "flink.txt", got)
	tmWantUnknown(t, "linkdir", got)
	tmWantUnknown(t, "linkdir/out.txt", got)
}

// ---- P-2: AncestorTimes ----

func TestP2_AncestorTimes_NearestExistingFolder(t *testing.T) {
	root := t.TempDir()
	tmMkdir(t, filepath.Join(root, "a", "b"))
	// Folders are stamped after creation, so no child write moves these times.
	tmChtimes(t, filepath.Join(root, "a", "b"), tmBase.Add(-2*time.Hour))
	tmChtimes(t, filepath.Join(root, "a"), tmBase.Add(-5*time.Hour))
	tmChtimes(t, root, tmBase.Add(-9*time.Hour))

	cases := []struct {
		rel  string
		want time.Time
	}{
		{"a/b/c/gone.txt", tmBase.Add(-2 * time.Hour)}, // a/b/c missing: nearest existing is a/b
		{"a/x/gone.txt", tmBase.Add(-5 * time.Hour)},   // a/x missing: nearest existing is a
		{"zz/gone.txt", tmBase.Add(-9 * time.Hour)},    // only the root exists on this branch
	}
	rels := make([]string, 0, len(cases))
	for _, c := range cases {
		rels = append(rels, c.rel)
	}
	got := AncestorTimes(root, rels)
	for _, c := range cases {
		g := got[c.rel]
		if !g.Known {
			t.Errorf("%s: Known=false, want ancestor time %v", c.rel, c.want)
			continue
		}
		if !tmClose(g.T, c.want) {
			t.Errorf("%s: T=%v, want nearest ancestor mtime %v", c.rel, g.T, c.want)
		}
	}
}

func TestP2_AncestorTimes_MissingRootUnknown(t *testing.T) {
	missingRoot := filepath.Join(t.TempDir(), "no-such-root")
	got := AncestorTimes(missingRoot, []string{"a/gone.txt"})
	tmWantUnknown(t, "a/gone.txt", got)
}

// ---- P-4: DestTimes (NAS destination; a local path stands in for the UNC path Target.Remote returns) ----

// DestTimes is the plain mtime (P-4), not max(mtime, creation). On Windows the creation time is now, so an
// exact match with the old mtime proves that creation time is not used.
func TestP4_DestTimes_PlainMtimeNotCreation(t *testing.T) {
	dest := t.TempDir()
	mt := tmBase.Add(-time.Hour)
	p := filepath.Join(dest, "photos", "dest.jpg")
	tmWrite(t, p, "dest")
	tmChtimes(t, p, mt)

	got := DestTimes(dest, []string{"photos/dest.jpg"})
	g := got["photos/dest.jpg"]
	if !g.Known {
		t.Fatalf("photos/dest.jpg: Known=false, want known dest mtime")
	}
	if !tmClose(g.T, mt) {
		t.Errorf("photos/dest.jpg: T=%v, want plain mtime %v (no creation time)", g.T, mt)
	}
}

func TestP4_DestTimes_MissingFileAndRootUnknown(t *testing.T) {
	dest := t.TempDir()
	tmWrite(t, filepath.Join(dest, "here.txt"), "here")
	tmWantUnknown(t, "gone.txt", DestTimes(dest, []string{"gone.txt"}))

	missing := filepath.Join(t.TempDir(), "no-such-share")
	tmWantUnknown(t, "a.txt", DestTimes(missing, []string{"a.txt"}))
}

// ---- P-5 and GRD-240..242: newest time of a tree ----

// tmBuildTree writes the shared test tree with root, a, b, b/c stamped. bTime sets the mtime of folder b, so a
// caller can make the folder newer than every file, or older than the newest file.
func tmBuildTree(t *testing.T, bTime time.Time) string {
	t.Helper()
	root := t.TempDir()
	one := filepath.Join(root, "a", "one.txt")
	two := filepath.Join(root, "b", "c", "two.txt")
	three := filepath.Join(root, "b", "three.txt")
	tmWrite(t, one, "1")
	tmWrite(t, two, "2")
	tmWrite(t, three, "3")
	tmChtimes(t, one, tmBase.Add(-3*time.Hour))
	tmChtimes(t, two, tmBase.Add(-2*time.Hour))
	tmChtimes(t, three, tmBase.Add(-1*time.Hour))
	tmChtimes(t, filepath.Join(root, "a"), tmBase.Add(-5*time.Hour))
	tmChtimes(t, filepath.Join(root, "b", "c"), tmBase.Add(-4*time.Hour))
	tmChtimes(t, filepath.Join(root, "b"), bTime)
	tmChtimes(t, root, tmBase.Add(-6*time.Hour))
	return root
}

// P-5 with a folder as the newest entry: NewestMtime (exact everywhere) and NewestTime (lower bound on Windows).
func TestP5_NewestTime_FolderIsNewest(t *testing.T) {
	want := tmBase.Add(-30 * time.Minute) // folder b, newer than three.txt (-1h)
	root := tmBuildTree(t, want)
	ctx := context.Background()

	n, found, err := NewestMtime(ctx, root, nil)
	if err != nil || !found {
		t.Fatalf("NewestMtime: found=%v err=%v, want found", found, err)
	}
	if !tmClose(n, want) {
		t.Errorf("NewestMtime = %v, want folder mtime %v (folders included, 09 s6.10)", n, want)
	}

	got, err := NewestTime(ctx, root, nil)
	if err != nil {
		t.Fatalf("NewestTime: err=%v", err)
	}
	if !got.Known {
		t.Fatalf("NewestTime: Known=false, want known")
	}
	if got.T.Before(want.Add(-tmTol)) {
		t.Errorf("NewestTime = %v, older than folder mtime %v (P-5 includes folders)", got.T, want)
	}
	if runtime.GOOS != "windows" && !tmClose(got.T, want) {
		t.Errorf("NewestTime = %v, want %v", got.T, want)
	}
}

// P-5 with a file as the newest entry: folder b is older than three.txt.
func TestP5_NewestTime_FileIsNewest(t *testing.T) {
	want := tmBase.Add(-1 * time.Hour) // three.txt, newer than folder b (-4h)
	root := tmBuildTree(t, tmBase.Add(-4*time.Hour))
	ctx := context.Background()

	n, found, err := NewestMtime(ctx, root, nil)
	if err != nil || !found {
		t.Fatalf("NewestMtime: found=%v err=%v, want found", found, err)
	}
	if !tmClose(n, want) {
		t.Errorf("NewestMtime = %v, want newest file mtime %v", n, want)
	}

	got, err := NewestTime(ctx, root, nil)
	if err != nil || !got.Known {
		t.Fatalf("NewestTime: known=%v err=%v, want known", got.Known, err)
	}
	if got.T.Before(want.Add(-tmTol)) {
		t.Errorf("NewestTime = %v, older than newest file mtime %v", got.T, want)
	}
}

// Missing folder: NewestMtime found=false, NewestTime Known=false, both with err nil (09 s6.10; 13 s6.6 step 2).
func TestP5_NewestTime_MissingFolder(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "FY25-26")
	ctx := context.Background()

	_, found, err := NewestMtime(ctx, missing, nil)
	if err != nil {
		t.Errorf("NewestMtime(missing): err=%v, want nil", err)
	}
	if found {
		t.Errorf("NewestMtime(missing): found=true, want false")
	}

	got, err := NewestTime(ctx, missing, nil)
	if err != nil {
		t.Errorf("NewestTime(missing): err=%v, want nil", err)
	}
	if got.Known {
		t.Errorf("NewestTime(missing): Known=true (T=%v), want false", got.T)
	}
}

// Unlistable root (a file, not a folder): error, not a silent unknown (09 s6.10).
func TestP5_NewestTime_RootIsFileIsError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-folder.txt")
	tmWrite(t, file, "x")
	ctx := context.Background()

	if _, _, err := NewestMtime(ctx, file, nil); err == nil {
		t.Errorf("NewestMtime(file root): err=nil, want error")
	}
	if _, err := NewestTime(ctx, file, nil); err == nil {
		t.Errorf("NewestTime(file root): err=nil, want error")
	}
}

// GRD-241: NewestMtime sees a deletion, because deleting a file changes its folder's mtime.
func TestGRD241_NewestMtime_SeesDeletion(t *testing.T) {
	root := t.TempDir()
	f := filepath.Join(root, "d", "f.txt")
	g := filepath.Join(root, "d", "g.txt")
	tmWrite(t, f, "f")
	tmWrite(t, g, "g")
	old := tmBase.Add(-3 * time.Hour)
	tmChtimes(t, f, old)
	tmChtimes(t, g, old)
	tmChtimes(t, filepath.Join(root, "d"), old)
	tmChtimes(t, root, old)
	ctx := context.Background()

	before, found, err := NewestMtime(ctx, root, tmIgnore)
	if err != nil || !found {
		t.Fatalf("NewestMtime before: found=%v err=%v", found, err)
	}
	if !tmClose(before, old) {
		t.Fatalf("NewestMtime before = %v, want %v", before, old)
	}

	if err := os.Remove(f); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	after, found, err := NewestMtime(ctx, root, tmIgnore)
	if err != nil || !found {
		t.Fatalf("NewestMtime after: found=%v err=%v", found, err)
	}
	if !after.After(before.Add(time.Minute)) {
		t.Errorf("NewestMtime after deletion = %v, want newer than %v (dir mtime sees a deletion)", after, before)
	}

	// NewestTime includes creation times, so it is at least the mtime-only newest.
	got, err := NewestTime(ctx, root, tmIgnore)
	if err != nil || !got.Known {
		t.Fatalf("NewestTime after deletion: known=%v err=%v", got.Known, err)
	}
	if got.T.Before(after.Add(-tmTol)) {
		t.Errorf("NewestTime after deletion = %v, older than NewestMtime %v", got.T, after)
	}
}

// GRD-242: NewestMtime ignores a desktop.ini touch (Explorer rewrites it). Without the ignore list the same
// touch must count, so the control proves the row discriminates.
func TestGRD242_NewestMtime_IgnoresDesktopIniTouch(t *testing.T) {
	root := t.TempDir()
	tmWrite(t, filepath.Join(root, "d", "f.txt"), "f")
	ini := filepath.Join(root, "desktop.ini")
	tmWrite(t, ini, "[.ShellClassInfo]")
	old := tmBase.Add(-3 * time.Hour)
	tmChtimes(t, filepath.Join(root, "d", "f.txt"), old)
	tmChtimes(t, ini, old)
	tmChtimes(t, filepath.Join(root, "d"), old)
	tmChtimes(t, root, old)
	ctx := context.Background()

	before, found, err := NewestMtime(ctx, root, tmIgnore)
	if err != nil || !found {
		t.Fatalf("NewestMtime before touch: found=%v err=%v", found, err)
	}

	touched := tmBase.Add(2 * time.Hour)
	tmChtimes(t, ini, touched)

	after, found, err := NewestMtime(ctx, root, tmIgnore)
	if err != nil || !found {
		t.Fatalf("NewestMtime after touch: found=%v err=%v", found, err)
	}
	if !tmClose(after, before) {
		t.Errorf("NewestMtime after desktop.ini touch = %v, want unchanged %v (ignored name)", after, before)
	}

	control, _, err := NewestMtime(ctx, root, nil)
	if err != nil {
		t.Fatalf("NewestMtime control: err=%v", err)
	}
	if !tmClose(control, touched) {
		t.Errorf("control: NewestMtime without ignore = %v, want the touch %v", control, touched)
	}
}

// Symlinks are skipped by NewestMtime (same rule as the walk, 09 s6.8 and s6.10). The link target
// (outside, written now) must not raise the result.
func TestSkipLinks_NewestMtimeDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	tmWrite(t, filepath.Join(outside, "out.txt"), "outside, newest")

	root := t.TempDir()
	realFile := filepath.Join(root, "real.txt")
	tmWrite(t, realFile, "real")
	if err := os.Symlink(filepath.Join(outside, "out.txt"), filepath.Join(root, "flink.txt")); err != nil {
		t.Skipf("cannot create file symlink: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkdir")); err != nil {
		t.Skipf("cannot create directory symlink: %v", err)
	}
	// Stamp after the links exist, since creating a link changes the root folder's mtime.
	tmChtimes(t, realFile, tmBase.Add(-time.Hour))
	tmChtimes(t, root, tmBase.Add(-2*time.Hour))

	n, found, err := NewestMtime(context.Background(), root, nil)
	if err != nil || !found {
		t.Fatalf("NewestMtime: found=%v err=%v", found, err)
	}
	if !tmClose(n, tmBase.Add(-time.Hour)) {
		t.Errorf("NewestMtime = %v, want %v (links skipped, targets not followed)", n, tmBase.Add(-time.Hour))
	}
}

// ---- Names: long paths, unicode, '!' ----

// Path longer than 260 characters: 7 segments of 40 characters plus a file name. Go's os calls use the
// extended-length form on Windows; the adapter must still return the file's time.
func TestLongPath_SourceTimesAndNewestMtime(t *testing.T) {
	root := t.TempDir()
	segs := make([]string, 7)
	for i := range segs {
		segs[i] = fmt.Sprintf("%s%02d", strings.Repeat("L", 38), i)
	}
	rel := strings.Join(segs, "/") + "/long-file-name.txt"
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if len(abs) <= 260 {
		t.Fatalf("precondition: path is %d characters, want > 260", len(abs))
	}
	tmWrite(t, abs, "long")
	mt := tmBase.Add(-time.Hour)
	tmChtimes(t, abs, mt)

	got := SourceTimes(root, []string{rel})
	tmWantSource(t, "long path", got[rel], mt)

	n, found, err := NewestMtime(context.Background(), root, nil)
	if err != nil || !found {
		t.Fatalf("NewestMtime long tree: found=%v err=%v", found, err)
	}
	if n.Before(mt.Add(-tmTol)) {
		t.Errorf("NewestMtime long tree = %v, older than the long file %v", n, mt)
	}
}

// Unicode names, including Malayalam (the owners' language) and an emoji. Keys are the rel strings as passed.
func TestUnicodeNames_SourceAndAncestorTimes(t *testing.T) {
	root := t.TempDir()
	rels := []string{
		"നമസ്കാരം/ഫയൽ ü 日本.txt",
		"Café résumé/naïve 😀.txt",
	}
	mts := []time.Time{tmBase.Add(-time.Hour), tmBase.Add(-2 * time.Hour)}
	for i, r := range rels {
		p := filepath.Join(root, filepath.FromSlash(r))
		tmWrite(t, p, "u")
		tmChtimes(t, p, mts[i])
	}
	got := SourceTimes(root, rels)
	for i, r := range rels {
		tmWantSource(t, r, got[r], mts[i])
	}

	// Ancestor of a missing unicode path: the existing Malayalam folder.
	dir := filepath.Join(root, "നമസ്കാരം")
	tmChtimes(t, dir, tmBase.Add(-3*time.Hour))
	anc := AncestorTimes(root, []string{"നമസ്കാരം/ഗോൺ.txt"})
	g := anc["നമസ്കാരം/ഗോൺ.txt"]
	if !g.Known || !tmClose(g.T, tmBase.Add(-3*time.Hour)) {
		t.Errorf("unicode ancestor: got (T=%v, Known=%v), want folder mtime %v", g.T, g.Known, tmBase.Add(-3*time.Hour))
	}
}

// '!' in names (rclone's combined symbol '!' is a different thing; this row is about file names only).
func TestBangInNames_SourceAndAncestorTimes(t *testing.T) {
	root := t.TempDir()
	f1 := "a!b.txt"
	f2 := "!dir!/x!.txt"
	p1 := filepath.Join(root, f1)
	p2 := filepath.Join(root, filepath.FromSlash(f2))
	tmWrite(t, p1, "1")
	tmWrite(t, p2, "2")
	mt1 := tmBase.Add(-time.Hour)
	mt2 := tmBase.Add(-2 * time.Hour)
	tmChtimes(t, p1, mt1)
	tmChtimes(t, p2, mt2)
	tmChtimes(t, filepath.Join(root, "!dir!"), tmBase.Add(-4*time.Hour))

	got := SourceTimes(root, []string{f1, f2})
	tmWantSource(t, f1, got[f1], mt1)
	tmWantSource(t, f2, got[f2], mt2)

	anc := AncestorTimes(root, []string{"!dir!/gone!.txt"})
	g := anc["!dir!/gone!.txt"]
	if !g.Known || !tmClose(g.T, tmBase.Add(-4*time.Hour)) {
		t.Errorf("bang ancestor: got (T=%v, Known=%v), want folder mtime %v", g.T, g.Known, tmBase.Add(-4*time.Hour))
	}
}
