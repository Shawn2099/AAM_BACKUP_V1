//go:build livebox

package livebox

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// chnIST is the IST zone used by churn (00:30 IST is the simulated write time).
var chnIST = time.FixedZone("IST", 5*3600+30*60)

// chnDay returns a calendar day at midnight UTC; churn only reads y/m/d.
func chnDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// chnState is one file's content hash and mtime, for before/after comparison.
type chnState struct {
	Sum   [32]byte
	MTime int64
}

// chnSnapshot maps every regular file under root (slash path) to its state.
func chnSnapshot(t *testing.T, root string) map[string]chnState {
	t.Helper()
	out := map[string]chnState{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = chnState{Sum: sha256.Sum256(data), MTime: fi.ModTime().UnixNano()}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

// chnFiles returns the sorted slash paths of every regular file under root.
func chnFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("list %s: %v", root, err)
	}
	sort.Strings(out)
	return out
}

func chnOps(ops []Op) []string {
	out := make([]string, 0, len(ops))
	for _, o := range ops {
		out = append(out, o.Kind+"|"+o.Path)
	}
	return out
}

func chnCount(ops []Op, kind string) int {
	n := 0
	for _, o := range ops {
		if o.Kind == kind {
			n++
		}
	}
	return n
}

func chnSeed(t *testing.T, root, seed string, scale int) []string {
	t.Helper()
	rels, err := SeedTree(root, seed, scale, time.Time{})
	if err != nil {
		t.Fatalf("SeedTree(%s): %v", root, err)
	}
	return rels
}

func chnApply(t *testing.T, root string, day time.Time, role, adverse string, mb int) []Op {
	t.Helper()
	ops, err := ApplyDay(root, day, "lb-chn", role, adverse, mb)
	if err != nil {
		t.Fatalf("ApplyDay(%s, %s, %s): %v", root, day.Format("2006-01-02"), role, err)
	}
	return ops
}

// LB-CHN-01: same (seed, date, tree) gives identical files and op list.
func TestLBCHN01Determinism(t *testing.T) {
	base := t.TempDir()
	a := filepath.Join(base, "a")
	b := filepath.Join(base, "b")
	chnSeed(t, a, "lb-chn", 100)
	chnSeed(t, b, "lb-chn", 100)
	day := chnDay(2026, time.June, 10) // Wednesday, normal workday
	opsA := chnApply(t, a, day, RoleConfigured, "", 1)
	opsB := chnApply(t, b, day, RoleConfigured, "", 1)
	if len(opsA) == 0 {
		t.Fatal("expected ops on a normal workday, got none")
	}
	if !reflect.DeepEqual(chnOps(opsA), chnOps(opsB)) {
		t.Fatalf("op lists differ:\n a=%v\n b=%v", chnOps(opsA), chnOps(opsB))
	}
	if sa, sb := chnSnapshot(t, a), chnSnapshot(t, b); !reflect.DeepEqual(sa, sb) {
		t.Fatalf("file bytes or mtimes differ between identical runs")
	}
}

// LB-CHN-02: every written file has mtime 00:30 IST of the sim day; seed files 2000-01-01 00:30.
func TestLBCHN02Mtimes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "src")
	chnSeed(t, root, "lb-chn", 120)
	seedWant := time.Date(2000, 1, 1, 0, 30, 0, 0, chnIST)
	for _, rel := range chnFiles(t, root) {
		fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(seedWant) {
			t.Fatalf("seed file %s mtime %v, want %v", rel, fi.ModTime(), seedWant)
		}
	}

	written := map[string]bool{"add": true, "modify": true, "large_add": true,
		"shared_add": true, "late_edit": true, "rename": true}
	type step struct {
		day  time.Time
		role string
		mb   int
	}
	steps := []step{
		{chnDay(2026, time.June, 10), RoleConfigured, 1},
		{chnDay(2026, time.June, 15), RoleConfigured, 1},   // large file
		{chnDay(2027, time.January, 3), RoleConfigured, 1}, // Sunday shared add
		{chnDay(2027, time.January, 4), RoleNext, 1},
		{chnDay(2027, time.April, 2), RoleClosed, 1}, // late edit
	}
	checked := 0
	for _, s := range steps {
		ops := chnApply(t, root, s.day, s.role, "", s.mb)
		want := SimTime(s.day)
		for _, o := range ops {
			if !written[o.Kind] {
				continue
			}
			fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(o.Path)))
			if err != nil {
				t.Fatalf("%s %s on %s: %v", o.Kind, o.Path, s.day.Format("2006-01-02"), err)
			}
			if !fi.ModTime().Equal(want) {
				t.Fatalf("%s %s on %s: mtime %v, want %v", o.Kind, o.Path, s.day.Format("2006-01-02"), fi.ModTime(), want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no written ops were checked")
	}
}

// LB-CHN-03: the safe-path guard refuses escapes, absolute paths, drive letters and links.
func TestLBCHN03PathGuard(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "src")
	if err := os.MkdirAll(filepath.Join(root, "Client_001", "Invoices"), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := []string{
		"../outside.txt",
		"Client_001/../../outside.txt",
		"..",
		"/abs.txt",
		`\abs.txt`,
		`C:\outside.txt`,
		"C:outside.txt",
		filepath.Join(base, "outside.txt"),
	}
	for _, rel := range bad {
		p, err := SafePath(root, rel)
		if err == nil {
			t.Errorf("SafePath(%q) accepted, returned %q", rel, p)
			continue
		}
		if !errors.Is(err, ErrChurnPath) {
			t.Errorf("SafePath(%q) error %v is not ErrChurnPath", rel, err)
		}
	}
	good := []string{"Client_001/Invoices/a.pdf", "Client_001/../Client_001/b.pdf"}
	absRoot, _ := filepath.Abs(root)
	for _, rel := range good {
		p, err := SafePath(root, rel)
		if err != nil {
			t.Errorf("SafePath(%q) refused a path inside root: %v", rel, err)
			continue
		}
		if !strings.HasPrefix(p, absRoot+string(filepath.Separator)) {
			t.Errorf("SafePath(%q) = %q, not under %q", rel, p, absRoot)
		}
	}

	// A link inside the root that points outside must be refused, and churn must not write through it.
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	chnMakeLink(t, outside, filepath.Join(root, "lnk"))
	for _, rel := range []string{"lnk", "lnk/keep.txt", "lnk/new.pdf"} {
		if _, err := SafePath(root, rel); !errors.Is(err, ErrChurnPath) {
			t.Errorf("SafePath(%q) through link: error %v, want ErrChurnPath", rel, err)
		}
	}
	baseBefore := chnFiles(t, base)
	outBefore := chnFiles(t, outside)
	for i := 0; i < 14; i++ {
		chnApply(t, root, chnDay(2026, time.June, 1+i), RoleConfigured, "", 1)
	}
	if got := chnFiles(t, outside); !reflect.DeepEqual(got, outBefore) {
		t.Fatalf("files outside root changed: before %v after %v", outBefore, got)
	}
	// Files under src change legitimately; nothing may appear beside it.
	for _, p := range chnFiles(t, base) {
		if !strings.HasPrefix(p, "src/") && !chnContains(baseBefore, p) {
			t.Fatalf("new file outside root: %s", p)
		}
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "keep" {
		t.Fatalf("sentinel outside root altered: %q, %v", data, err)
	}
}

// chnMakeLink creates a directory link at link pointing to target: a symlink if
// the host allows it, otherwise an NTFS directory junction (no privilege needed).
func chnMakeLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	} else if runtime.GOOS != "windows" {
		t.Fatalf("symlink: %v", err)
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("neither symlink nor junction could be created: %v: %s", err, out)
	}
}

func chnContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// LB-CHN-04: idle days (Sunday, 1-7 Aug) give only the dated events.
func TestLBCHN04IdleDays(t *testing.T) {
	root := filepath.Join(t.TempDir(), "src")
	chnSeed(t, root, "lb-chn", 80)

	sunday := chnDay(2026, time.June, 14)
	if sunday.Weekday() != time.Sunday {
		t.Fatalf("test date %s is not a Sunday", sunday)
	}
	before := chnSnapshot(t, root)
	ops := chnApply(t, root, sunday, RoleConfigured, "", 1)
	for _, o := range ops {
		if o.Kind != "idle" {
			t.Fatalf("Sunday produced op %v", o)
		}
	}
	if !reflect.DeepEqual(before, chnSnapshot(t, root)) {
		t.Fatal("Sunday changed the tree")
	}

	for i := 0; i < 7; i++ {
		day := chnDay(2026, time.August, 1+i)
		before := chnSnapshot(t, root)
		ops := chnApply(t, root, day, RoleConfigured, "", 1)
		for _, o := range ops {
			if o.Kind != "idle" {
				t.Fatalf("%s (Aug idle week) produced op %v", day.Format("2006-01-02"), o)
			}
		}
		if !reflect.DeepEqual(before, chnSnapshot(t, root)) {
			t.Fatalf("%s (Aug idle week) changed the tree", day.Format("2006-01-02"))
		}
	}

	// A dated event on a Sunday still happens, and nothing else does.
	jan3 := chnDay(2027, time.January, 3)
	if jan3.Weekday() != time.Sunday {
		t.Fatalf("test date %s is not a Sunday", jan3)
	}
	ops = chnApply(t, root, jan3, RoleConfigured, "", 1)
	if len(ops) != 1 || ops[0].Kind != "shared_add" {
		t.Fatalf("Sunday 2027-01-03 ops = %v, want only shared_add", chnOps(ops))
	}
}

// LB-CHN-05: dated events 03 Jan shared add, 15 Feb shared delete (C only), 02 Apr late edit (closed).
func TestLBCHN05DatedEvents(t *testing.T) {
	base := t.TempDir()
	rootC := filepath.Join(base, "c")
	rootN := filepath.Join(base, "n")
	rootX := filepath.Join(base, "closed")
	chnSeed(t, rootC, "lb-chn", 40)
	chnSeed(t, rootN, "lb-chn", 40)
	chnSeed(t, rootX, "lb-chn", 40)
	shared := filepath.Join("Clients", "shared.txt")

	jan3 := chnDay(2027, time.January, 3)
	chnApply(t, rootC, jan3, RoleConfigured, "", 1)
	chnApply(t, rootN, jan3, RoleNext, "", 1)
	for name, root := range map[string]string{"C": rootC, "N": rootN} {
		data, err := os.ReadFile(filepath.Join(root, shared))
		if err != nil {
			t.Fatalf("%s: shared.txt missing after 03 Jan: %v", name, err)
		}
		if !strings.Contains(string(data), "2027-01-03") {
			t.Fatalf("%s: shared.txt content %q lacks the day", name, data)
		}
	}

	feb15 := chnDay(2027, time.February, 15)
	opsN := chnApply(t, rootN, feb15, RoleNext, "", 1)
	if chnCount(opsN, "shared_delete") != 0 {
		t.Fatalf("role N deleted shared.txt on 15 Feb: %v", chnOps(opsN))
	}
	if _, err := os.Stat(filepath.Join(rootN, shared)); err != nil {
		t.Fatalf("role N: shared.txt gone after 15 Feb: %v", err)
	}
	opsC := chnApply(t, rootC, feb15, RoleConfigured, "", 1)
	if chnCount(opsC, "shared_delete") != 1 {
		t.Fatalf("role C: want one shared_delete on 15 Feb, got %v", chnOps(opsC))
	}
	if _, err := os.Stat(filepath.Join(rootC, shared)); !os.IsNotExist(err) {
		t.Fatalf("role C: shared.txt still present after 15 Feb (err=%v)", err)
	}

	apr2 := chnDay(2027, time.April, 2)
	ops := chnApply(t, rootX, apr2, RoleClosed, "", 1)
	if len(ops) != 1 || ops[0].Kind != "late_edit" {
		t.Fatalf("closed 02 Apr ops = %v, want exactly one late_edit", chnOps(ops))
	}
	if !strings.HasPrefix(ops[0].Path, "Late/") {
		t.Fatalf("late_edit path %q not under Late/", ops[0].Path)
	}
	if _, err := os.Stat(filepath.Join(rootX, filepath.FromSlash(ops[0].Path))); err != nil {
		t.Fatalf("late_edit file missing: %v", err)
	}
	apr3 := chnDay(2027, time.April, 3)
	if ops := chnApply(t, rootX, apr3, RoleClosed, "", 1); len(ops) != 0 {
		t.Fatalf("closed 03 Apr ops = %v, want none", chnOps(ops))
	}
}

// LB-CHN-06: op counts in range per role (C add 3-8 / mod 2-5 / del 0-2; N 2-6 / 1-3 / 0-1).
func TestLBCHN06OpCounts(t *testing.T) {
	root := filepath.Join(t.TempDir(), "src")
	chnSeed(t, root, "lb-chn", 200)
	checked := 0
	for i := 0; i < 20; i++ {
		day := chnDay(2026, time.June, 1).AddDate(0, 0, i)
		if day.Weekday() == time.Sunday {
			continue
		}
		ops := chnApply(t, root, day, RoleConfigured, "", 1)
		adds, mods, dels := chnCount(ops, "add"), chnCount(ops, "modify"), chnCount(ops, "delete")
		if adds < 3 || adds > 8 || mods < 2 || mods > 5 || dels < 0 || dels > 2 {
			t.Fatalf("C %s: add=%d mod=%d del=%d out of range", day.Format("2006-01-02"), adds, mods, dels)
		}
		checked++
	}
	for i := 0; i < 14; i++ {
		day := chnDay(2027, time.January, 4).AddDate(0, 0, i)
		if day.Weekday() == time.Sunday {
			continue
		}
		ops := chnApply(t, root, day, RoleNext, "", 1)
		adds, mods, dels := chnCount(ops, "add"), chnCount(ops, "modify"), chnCount(ops, "delete")
		if adds < 2 || adds > 6 || mods < 1 || mods > 3 || dels < 0 || dels > 1 {
			t.Fatalf("N %s: add=%d mod=%d del=%d out of range", day.Format("2006-01-02"), adds, mods, dels)
		}
		checked++
	}
	// June 1-20 2026 has two Sundays (18 days); Jan 4-17 2027 has two (12 days).
	if checked != 30 {
		t.Fatalf("checked %d days, want 30", checked)
	}
}

// LB-CHN-07: first-Wednesday rename moves only a client folder with <= 10 % of the files;
// skipped in tiny trees.
func TestLBCHN07FirstWednesdayRename(t *testing.T) {
	root := filepath.Join(t.TempDir(), "src")
	chnSeed(t, root, "lb-chn", 150)
	july1 := chnDay(2026, time.July, 1)
	if july1.Weekday() != time.Wednesday {
		t.Fatalf("test date %s is not a Wednesday", july1)
	}
	var renamedDays []string
	var renameOp Op
	for d := chnDay(2026, time.June, 28); !d.After(chnDay(2026, time.July, 31)); d = d.AddDate(0, 0, 1) {
		ops := chnApply(t, root, d, RoleConfigured, "", 1)
		for _, o := range ops {
			if o.Kind == "rename" {
				renamedDays = append(renamedDays, d.Format("2006-01-02"))
				renameOp = o
			}
		}
	}
	if !reflect.DeepEqual(renamedDays, []string{"2026-07-01"}) {
		t.Fatalf("rename days = %v, want [2026-07-01]", renamedDays)
	}
	if !strings.HasSuffix(renameOp.Path, "_r2607") {
		t.Fatalf("renamed path %q lacks the _r2607 suffix", renameOp.Path)
	}
	dst := filepath.Join(root, filepath.FromSlash(renameOp.Path))
	if fi, err := os.Stat(dst); err != nil || !fi.IsDir() {
		t.Fatalf("renamed folder %s missing: %v", dst, err)
	}
	moved := len(chnFiles(t, dst))
	total := len(chnFiles(t, root))
	if float64(moved) > 0.10*float64(total) {
		t.Fatalf("renamed folder holds %d of %d files (> 10%%)", moved, total)
	}

	// Tiny tree: a single client folder holds every file, so no folder qualifies and the rename is skipped.
	tiny := filepath.Join(t.TempDir(), "tiny")
	typeDir := filepath.Join(tiny, "Client_001", "Invoices")
	if err := os.MkdirAll(typeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.pdf", "b.txt", "c.xlsx"} {
		if err := os.WriteFile(filepath.Join(typeDir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ops := chnApply(t, tiny, july1, RoleConfigured, "", 1)
	if chnCount(ops, "rename") != 0 {
		t.Fatalf("tiny tree renamed a folder: %v", chnOps(ops))
	}
	if _, err := os.Stat(filepath.Join(tiny, "Client_001")); err != nil {
		t.Fatalf("tiny tree: Client_001 moved: %v", err)
	}
}

// LB-CHN-08: large file from the 15th, once per month: delete last month's file, add a new one.
func TestLBCHN08LargeFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "src")
	chnSeed(t, root, "lb-chn", 50)
	const mb = 2
	const wantSize = mb * 1024 * 1024

	ops := chnApply(t, root, chnDay(2026, time.June, 15), RoleConfigured, "", mb) // Monday
	var big []Op
	for _, o := range ops {
		if o.Kind == "large_add" {
			big = append(big, o)
		}
	}
	if len(big) != 1 || big[0].Path != "Large/large_202606.bin" {
		t.Fatalf("15 Jun large ops = %v, want one large_add Large/large_202606.bin", chnOps(ops))
	}
	fi, err := os.Stat(filepath.Join(root, "Large", "large_202606.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != wantSize {
		t.Fatalf("large file size %d, want %d", fi.Size(), wantSize)
	}

	for _, d := range []time.Time{chnDay(2026, time.June, 16), chnDay(2026, time.July, 14)} {
		ops := chnApply(t, root, d, RoleConfigured, "", mb)
		if chnCount(ops, "large_add") != 0 || chnCount(ops, "large_delete") != 0 {
			t.Fatalf("%s: unexpected large ops %v", d.Format("2006-01-02"), chnOps(ops))
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Large", "large_202606.bin")); err != nil {
		t.Fatalf("June file removed before 15 Jul: %v", err)
	}

	ops = chnApply(t, root, chnDay(2026, time.July, 15), RoleConfigured, "", mb)
	if !chnContainsOp(ops, "large_delete", "Large/large_202606.bin") {
		t.Fatalf("15 Jul did not delete last month's file: %v", chnOps(ops))
	}
	if !chnContainsOp(ops, "large_add", "Large/large_202607.bin") {
		t.Fatalf("15 Jul did not add the new large file: %v", chnOps(ops))
	}
	if _, err := os.Stat(filepath.Join(root, "Large", "large_202606.bin")); !os.IsNotExist(err) {
		t.Fatalf("June large file still present after 15 Jul (err=%v)", err)
	}
	fi, err = os.Stat(filepath.Join(root, "Large", "large_202607.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != wantSize {
		t.Fatalf("July large file size %d, want %d", fi.Size(), wantSize)
	}
}

func chnContainsOp(ops []Op, kind, path string) bool {
	for _, o := range ops {
		if o.Kind == kind && o.Path == path {
			return true
		}
	}
	return false
}

// LB-CHN-09: seed tree has scale files, unicode and long names, and is deterministic.
func TestLBCHN09SeedTree(t *testing.T) {
	base := t.TempDir()
	a := filepath.Join(base, "a")
	const scale = 300
	rels := chnSeed(t, a, "lb-chn", scale)
	if len(rels) != scale {
		t.Fatalf("SeedTree returned %d paths, want %d", len(rels), scale)
	}
	if got := chnFiles(t, a); len(got) != scale {
		t.Fatalf("%d files on disk, want %d", len(got), scale)
	}
	if !sort.StringsAreSorted(rels) {
		t.Fatal("SeedTree paths not sorted")
	}

	exts := map[string]bool{}
	var unicode, long bool
	clients := map[string]bool{}
	for _, rel := range rels {
		parts := strings.Split(rel, "/")
		if len(parts) != 3 {
			t.Fatalf("path %q is not Client/Type/file", rel)
		}
		if len(parts[0]) != len("Client_000") || !strings.HasPrefix(parts[0], "Client_") {
			t.Fatalf("client folder %q malformed", parts[0])
		}
		clients[parts[0]] = true
		if !strings.HasPrefix(parts[2], "file_") || !strings.Contains(parts[2], ".") {
			t.Fatalf("file name %q malformed", parts[2])
		}
		exts[filepath.Ext(parts[2])] = true
		for _, r := range parts[2] {
			if r > 127 {
				unicode = true
				break
			}
		}
		if strings.Contains(parts[2], "long_name_long_name_") {
			long = true
		}
	}
	if len(exts) < 3 {
		t.Fatalf("extension mix %v, want at least 3", exts)
	}
	if len(clients) < 2 {
		t.Fatalf("only %d client folders", len(clients))
	}
	if !unicode {
		t.Fatal("no unicode file name in a 300-file seed tree")
	}
	if !long {
		t.Fatal("no long file name in a 300-file seed tree")
	}

	seedWant := time.Date(2000, 1, 1, 0, 30, 0, 0, chnIST)
	for _, rel := range rels {
		fi, err := os.Stat(filepath.Join(a, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(seedWant) {
			t.Fatalf("seed %s mtime %v, want %v", rel, fi.ModTime(), seedWant)
		}
	}

	b := filepath.Join(base, "b")
	chnSeed(t, b, "lb-chn", scale)
	if !reflect.DeepEqual(chnSnapshot(t, a), chnSnapshot(t, b)) {
		t.Fatal("same seed gave different seed trees")
	}
	c := filepath.Join(base, "c")
	chnSeed(t, c, "lb-chn-other", scale)
	if reflect.DeepEqual(chnSnapshot(t, a), chnSnapshot(t, c)) {
		t.Fatal("different seed gave an identical seed tree")
	}
}
