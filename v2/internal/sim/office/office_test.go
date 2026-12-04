//go:build sim && windows

package office

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/clock"
	"aam/internal/sim/journal"
	"aam/internal/sim/scenario"
)

const testLane = `
[lane]
name = "unit"
seed = 4242
start = "2026-12-07"
days = 2
time = "lapse"
[program]
mode = "whole"
[data]
size = "custom"
files_total = 60
min_file_size = "2KB"
max_file_size = "24KB"
clients_per_year = 5
years = ["FY25-26", "FY26-27"]
name_styles = ["malayalam", "special", "long", "case"]
tally = true
[[data.large_daily]]
name = "Admin/Mail/partner.pst"
size = "256KB"
change_per_day = "16KB"
append_per_day = "4KB"
[staff]
count = 3
actions_per_hour = 6
open_overnight_share = 0.3
tally_overnight_share = 0.0
[[events]]
day = 1
at = "15:00"
actor = "office"
event = "zip_and_delete"
params = { year = "FY25-26" }
[[events]]
day = 1
at = "16:00"
actor = "office"
event = "same_size_rewrite"
`

func lane(t *testing.T) *scenario.Scenario {
	t.Helper()
	s, err := scenario.Parse([]byte(testLane))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func dayStart(s *scenario.Scenario) time.Time { return s.DayDate(1) }

type fixture struct {
	root  *Root
	jpath string
	jw    *journal.Writer
	clk   *clock.Lapse
	a     *Actor
}

func newFixture(t *testing.T, s *scenario.Scenario) *fixture {
	t.Helper()
	base := t.TempDir()
	clk := clock.NewLapse(dayStart(s).Add(8 * time.Hour))
	root, err := CreateRoot(filepath.Join(base, "src"), clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	jp := filepath.Join(base, "journal.jsonl")
	jw, err := journal.Create(jp)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(root, jw, clk, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{root: root, jpath: jp, jw: jw, clk: clk, a: a}
	t.Cleanup(func() {
		_ = a.Close()
		_ = jw.Close()
	})
	return f
}

// actionLines is the journal without times: what was done, to which path, with which content.
func actionLines(t *testing.T, p string) []string {
	j, err := journal.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range j.Recs {
		if r.Op == journal.OpNote {
			continue
		}
		out = append(out, fmt.Sprintf("%s|%s|%s|%v|%s|%s|%d|%d|%s|%s", r.Op, r.Path, r.To, r.Dir, r.Kind, r.SHA256, r.Size, r.Ref, r.Handle, r.Err))
	}
	return out
}

func TestDeterministic(t *testing.T) {
	s := lane(t)
	var runs [][]string
	for i := 0; i < 2; i++ {
		f := newFixture(t, s)
		if err := f.a.Seed(); err != nil {
			t.Fatal(err)
		}
		from := dayStart(s).Add(9 * time.Hour)
		if err := f.a.Run(from, dayStart(s).Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := f.a.Close(); err != nil {
			t.Fatal(err)
		}
		_ = f.jw.Sync()
		runs = append(runs, actionLines(t, f.jpath))
		t.Logf("run %d: %d journal lines, stats %+v", i, len(runs[i]), f.a.Stats)
		if f.a.Stats.Errors > 0 {
			t.Errorf("run %d: %d errors", i, f.a.Stats.Errors)
		}
	}
	if len(runs[0]) != len(runs[1]) {
		t.Fatalf("different lengths: %d and %d", len(runs[0]), len(runs[1]))
	}
	for i := range runs[0] {
		if runs[0][i] != runs[1][i] {
			t.Fatalf("line %d differs:\n%s\n%s", i, runs[0][i], runs[1][i])
		}
	}
	var adds, saves, temps, locks, zips int
	for _, l := range runs[0] {
		switch {
		case strings.Contains(l, "|create|"):
			adds++
		case strings.Contains(l, "|temp|"):
			temps++
		case strings.Contains(l, "|zip|"):
			zips++
		}
		if strings.HasPrefix(l, "lock|") {
			locks++
		}
		if strings.HasPrefix(l, "rename|") {
			saves++
		}
	}
	if adds == 0 || temps == 0 || locks == 0 || zips != 1 {
		t.Errorf("a day of work should add files, save via temp files, hold handles and zip once: adds %d temps %d locks %d zips %d", adds, temps, locks, zips)
	}
}

// TestJournalMatchesDisk: after a day of work the files on disk are exactly the journal's tree, hash for hash.
func TestJournalMatchesDisk(t *testing.T) {
	s := lane(t)
	f := newFixture(t, s)
	if err := f.a.Seed(); err != nil {
		t.Fatal(err)
	}
	if err := f.a.Run(dayStart(s).Add(9*time.Hour), dayStart(s).Add(30*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := f.a.Close(); err != nil {
		t.Fatal(err)
	}
	j, err := journal.Load(f.jpath)
	if err != nil {
		t.Fatal(err)
	}
	now := f.clk.Now()
	tree := j.TreeAt(now)
	disk := map[string]string{}
	long := false
	_ = filepath.WalkDir(f.root.Dir(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := f.root.Rel(p)
		if rel == MarkerName {
			return nil
		}
		if len(rel) > 260 {
			long = true
		}
		fh, err := os.Open(p)
		if err != nil {
			t.Errorf("open %s: %v", rel, err)
			return nil
		}
		sha, _, _ := journal.HashReader(fh)
		_ = fh.Close()
		disk[rel] = sha
		return nil
	})
	for p, st := range tree {
		if !st.Stable() {
			t.Errorf("%s not stable at the end: %+v", p, st)
			continue
		}
		if disk[p] != st.Versions[0].SHA256 {
			t.Errorf("%s: disk %q, journal %q", p, disk[p], st.Versions[0].SHA256)
		}
	}
	for p := range disk {
		if _, ok := tree[p]; !ok {
			t.Errorf("%s on disk but not in the journal tree", p)
		}
	}
	mal, special, caseDiff := false, false, 0
	// The name styles are a property of the seed (staff may rename or delete those files during the day).
	seeded := j.TreeAt(dayStart(s).Add(8*time.Hour + time.Minute))
	for p := range seeded {
		if len(p) > 260 {
			long = true
		}
		if strings.Contains(p, "അ") || strings.Contains(p, "മ") || strings.Contains(p, "ര") {
			mal = true
		}
		if strings.ContainsAny(p, "[]{}#;+^$") {
			special = true
		}
		if strings.HasSuffix(p, "/GST/Notice.pdf") || strings.HasSuffix(p, "/GST/NOTICE.pdf") {
			caseDiff++
		}
	}
	if !long {
		t.Error("no path over 260 characters was seeded")
	}
	if !mal || !special || caseDiff != 2 {
		t.Errorf("name styles: malayalam %v special %v case pair %d", mal, special, caseDiff)
	}
	t.Logf("%d files on disk, stats %+v", len(disk), f.a.Stats)
}

func TestRootSafety(t *testing.T) {
	base := t.TempDir()
	now := time.Now()
	// A folder the harness did not create.
	plain := filepath.Join(base, "plain")
	_ = os.MkdirAll(plain, 0o755)
	_ = os.WriteFile(filepath.Join(plain, "precious.docx"), []byte("x"), 0o644)
	if _, err := OpenRoot(plain); err == nil || !strings.Contains(err.Error(), "no harness marker") {
		t.Fatalf("OpenRoot without marker: %v", err)
	}
	if _, err := CreateRoot(plain, now); err == nil {
		t.Fatal("CreateRoot accepted a non-empty folder")
	}
	if _, err := CreateRoot(`C:\`, now); err == nil {
		t.Fatal("CreateRoot accepted a drive root")
	}
	// A fake marker does not count.
	_ = os.WriteFile(filepath.Join(plain, MarkerName), []byte(`{"aamsim":"nope"}`), 0o644)
	if _, err := OpenRoot(plain); err == nil {
		t.Fatal("OpenRoot accepted a bad marker")
	}
	// The actor refuses to work in a root without the marker.
	r, err := CreateRoot(filepath.Join(base, "src"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRoot(r.Dir()); err != nil {
		t.Fatalf("OpenRoot of a real root: %v", err)
	}
	for _, bad := range []string{"../plain/precious.docx", `..\x`, "C:/Windows/x", "/x", "a//b", "a/./b", MarkerName, "a/b. ", ""} {
		if _, err := r.Abs(bad); err == nil {
			t.Errorf("Abs(%q) accepted", bad)
		}
	}
	// A junction inside the root that points outside must not be followed.
	out := filepath.Join(base, "outside")
	_ = os.MkdirAll(out, 0o755)
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", "mklink", "/J", filepath.Join(r.Dir(), "jn"), out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, b)
	}
	if _, err := r.Abs("jn/evil.txt"); err == nil || !strings.Contains(err.Error(), "link or junction") {
		t.Fatalf("Abs through a junction: %v", err)
	}
	// An actor on a root opened without the marker is impossible; a root whose marker vanished is refused.
	_ = os.Remove(filepath.Join(r.Dir(), "jn"))
	_ = os.Remove(filepath.Join(r.Dir(), MarkerName))
	if _, err := OpenRoot(r.Dir()); err == nil {
		t.Fatal("OpenRoot accepted a root whose marker was removed")
	}
}

func TestHoldersAndACL(t *testing.T) {
	s := lane(t)
	f := newFixture(t, s)
	a := f.a
	a.started = true
	for _, n := range []string{"ex.900", "rg.900", "sr.xlsx", "mm.bin", "dn.pdf", "Dir/in.pdf"} {
		if err := a.writeFile("T/"+n, "create", genBytes(1, n, 64*1024)); err != nil {
			t.Fatal(err)
		}
	}
	abs := func(rel string) string { p, _ := f.root.Abs(rel); return p }
	readable := func(rel string) bool { _, err := os.ReadFile(abs(rel)); return err == nil }

	ex, _ := a.hold("T/ex.900", journal.LockExclusive)
	rg, _ := a.hold("T/rg.900", journal.LockRange)
	sr, _ := a.hold("T/sr.xlsx", journal.LockShareRead)
	if ex == nil || rg == nil || sr == nil {
		t.Fatal("holders not opened")
	}
	if readable("T/ex.900") || readable("T/rg.900") {
		t.Fatal("exclusive or range-locked file was readable")
	}
	if !readable("T/sr.xlsx") {
		t.Fatal("share-read held file was not readable")
	}
	if err := os.Rename(abs("T/sr.xlsx"), abs("T/sr2.xlsx")); err == nil {
		t.Fatal("share-read held file could be renamed (Excel does not allow it)")
	}
	a.release(ex)
	a.release(rg)
	a.release(sr)
	if !readable("T/ex.900") || !readable("T/rg.900") {
		t.Fatal("not readable after release")
	}

	d1, _ := a.deny("T/dn.pdf", false)
	d2, _ := a.deny("T/Dir", true)
	if d1 == nil || d2 == nil {
		t.Fatal("deny failed")
	}
	if readable("T/dn.pdf") || readable("T/Dir/in.pdf") {
		t.Fatal("denied file or folder content was readable")
	}
	if err := a.allow(d1); err != nil {
		t.Fatal(err)
	}
	if err := a.allow(d2); err != nil {
		t.Fatal(err)
	}
	if !readable("T/dn.pdf") || !readable("T/Dir/in.pdf") {
		t.Fatal("not readable after the deny was removed")
	}

	// Memory-mapped write: content changes, size and modification time do not.
	before, _ := os.Stat(abs("T/mm.bin"))
	if err := a.mmapWrite("T/mm.bin"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(abs("T/mm.bin"))
	b, _ := os.ReadFile(abs("T/mm.bin"))
	_ = f.jw.Sync()
	j, _ := journal.Load(f.jpath)
	st := j.At("T/mm.bin", f.clk.Now())
	if !st.Stable() || st.Versions[0].SHA256 != journal.Hash(b) {
		t.Fatalf("mmap: journal %+v, disk %s", st, journal.Hash(b))
	}
	if st.Versions[0].SHA256 == journal.Hash(genBytes(1, "mm.bin", 64*1024)) {
		t.Fatal("mmap write changed nothing")
	}
	t.Logf("mmap: size %d -> %d, mtime %s -> %s", before.Size(), after.Size(), before.ModTime().Format(time.RFC3339Nano), after.ModTime().Format(time.RFC3339Nano))
	if before.Size() != after.Size() {
		t.Error("mmap changed the size")
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Logf("note: Windows changed the modification time on this machine (recorded in the journal)")
	}
	if u := j.Unreadable("T/ex.900", f.clk.Now().Add(-time.Hour), f.clk.Now()); len(u) != 1 {
		t.Fatalf("journal unreadable for the exclusive holder: %+v", u)
	}
	_ = buildinfo.IST
}
