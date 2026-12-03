//go:build sim && windows

package judge_test

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/clock"
	"aam/internal/sim/journal"
	"aam/internal/sim/judge"
	"aam/internal/sim/office"
	"aam/internal/sim/scenario"
)

// A tiny office: real files, real handles, real rclone. Day 1 is ordinary; on day 2 Tally is left open
// (exclusive handles) overnight.
const e2eLane = `
[lane]
name = "e2e"
seed = 2026
start = "2026-12-07"
days = 3
time = "lapse"
[program]
mode = "whole"
[data]
size = "custom"
files_total = 120
min_file_size = "4KB"
max_file_size = "64KB"
clients_per_year = 6
years = ["FY25-26", "FY26-27"]
name_styles = ["malayalam", "special", "long", "case"]
tally = true
[[data.large_daily]]
name = "Admin/Mail/partner.pst"
size = "2MB"
change_per_day = "64KB"
append_per_day = "16KB"
[staff]
count = 4
actions_per_hour = 5
open_overnight_share = 0.3
tally_overnight_share = 0.0
tally_lock = "exclusive"
[[events]]
day = 1
at = "15:00"
actor = "office"
event = "zip_and_delete"
params = { year = "FY25-26" }
[[events]]
day = 2
at = "09:00"
actor = "office"
event = "tally_overnight"
params = { lock = "exclusive" }
[[events]]
day = 2
at = "20:00"
actor = "office"
event = "lock_file"
params = { lock = "exclusive", change = true, hours = 6 }
`

type lab struct {
	t        *testing.T
	rclone   string
	conf     string
	base     string
	src      string
	main     string
	versions string
	jpath    string
	clk      *clock.Lapse
}

// sync runs a plain rclone sync of the source to main with old copies moved to _versions\<stamp>
// (the product's layout for a whole-drive destination: <main>\..\_versions\<stamp>). It returns the run's
// lab start and end, the stamp and rclone's exit code.
func (l *lab) sync() (time.Time, time.Time, string, int) {
	l.t.Helper()
	start := l.clk.Now()
	stamp := start.In(buildinfo.IST()).Format("2006-01-02_1504")
	args := []string{"sync", l.src, l.main,
		"--backup-dir", filepath.Join(l.main, "..", "_versions", stamp),
		"--exclude", "~$*", "--exclude", "~WRL*.tmp", "--exclude", "Thumbs.db", "--exclude", "desktop.ini", "--ignore-case",
		"--config", l.conf, "--retries", "1", "--low-level-retries", "1", "-v"}
	cmd := exec.Command(l.rclone, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		l.t.Fatalf("rclone: %v", err)
	}
	end := l.clk.Now()
	_ = os.WriteFile(filepath.Join(l.base, "rclone_"+stamp+".log"), out.Bytes(), 0o644)
	l.t.Logf("rclone sync at %s: exit %d, %d log bytes", buildinfo.TS(start), code, out.Len())
	return start, end, stamp, code
}

func (l *lab) journal() *journal.Journal {
	l.t.Helper()
	j, err := journal.Load(l.jpath)
	if err != nil {
		l.t.Fatal(err)
	}
	return j
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func failing(r *judge.Result) []string {
	var out []string
	for _, c := range r.Checks {
		if c.Status == judge.Fail {
			out = append(out, c.Name)
		}
	}
	return out
}

func TestEndToEndRealRclone(t *testing.T) {
	rc := os.Getenv("AAM_TEST_RCLONE")
	if rc == "" {
		t.Skip("set AAM_TEST_RCLONE to rclone.exe (v2\\third_party\\rclone\\v1.76.0\\rclone.exe)")
	}
	sc, err := scenario.Parse([]byte(e2eLane))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	l := &lab{t: t, rclone: rc, base: base, src: filepath.Join(base, "src"), main: filepath.Join(base, "nas", "main"),
		versions: filepath.Join(base, "nas", "_versions"), jpath: filepath.Join(base, "journal.jsonl"), conf: filepath.Join(base, "rclone.conf")}
	_ = os.WriteFile(l.conf, nil, 0o644)
	day1 := sc.DayDate(1)
	l.clk = clock.NewLapse(day1.Add(7 * time.Hour))
	root, err := office.CreateRoot(l.src, l.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	jw, err := journal.Create(l.jpath)
	if err != nil {
		t.Fatal(err)
	}
	a, err := office.New(root, jw, l.clk, sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Registered after TempDir, so it runs first: handles released and ACLs restored before removal.
	t.Cleanup(func() { _ = a.Close(); _ = jw.Close() })
	if err := a.Seed(); err != nil {
		t.Fatal(err)
	}

	// Night 0: the first full backup.
	l.clk.SleepUntil(day1.Add(7*time.Hour + 30*time.Minute))
	s1, e1, _, code := l.sync()
	if code != 0 {
		t.Fatalf("first sync exit %d", code)
	}
	r1, ledger, err := judge.Judge(judge.Options{Journal: l.journal(), Dest: l.main, Versions: l.versions, Start: s1, End: e1, Ledger: &judge.Ledger{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("run 1:\n%s", r1.Summary())
	if !r1.Pass {
		t.Fatal("first backup judged FAIL")
	}

	// Day 1 of office work, then the night's backup with documents still open (read-shared) and ~$ files.
	if err := a.Run(day1.Add(9*time.Hour), day1.Add(23*time.Hour)); err != nil {
		t.Fatal(err)
	}
	t.Logf("day 1 staff: %+v", a.Stats)
	s2, e2, stamp2, code := l.sync()
	if code != 0 {
		t.Fatalf("second sync exit %d (nothing should be unreadable tonight)", code)
	}
	j2 := l.journal()
	if open := j2.Open(); len(open) == 0 {
		t.Log("note: no handle was open during run 2")
	} else {
		t.Logf("%d handles open during run 2 (documents left open overnight)", len(open))
	}
	r2, ledger2, err := judge.Judge(judge.Options{Journal: j2, Dest: l.main, Versions: l.versions, Start: s2, End: e2, Ledger: ledger})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("run 2:\n%s", r2.Summary())
	if !r2.Pass || r2.Check(judge.NothingLost).Checked == 0 || r2.Check(judge.Deletions).Checked == 0 {
		t.Fatal("second backup must PASS with something to check for deletions and nothing-lost")
	}
	v2 := filepath.Join(l.versions, stamp2)
	var vfiles []string
	_ = filepath.WalkDir(v2, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(v2, p)
			vfiles = append(vfiles, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(vfiles)
	if len(vfiles) == 0 {
		t.Fatal("_versions of run 2 is empty: nothing to sabotage")
	}

	// Candidates for sabotage, chosen from the journal.
	var stable, edited, deleted string
	for _, p := range j2.Paths() {
		if judge.IsNeverBackedUp(filepath.Base(p)) {
			continue
		}
		st := j2.Between(p, s2, e2)
		if st.Stable() && stable == "" && j2.Between(p, s1, s2).Stable() {
			stable = p
		}
		if st.Stable() && edited == "" && len(j2.Between(p, s1, s2).Versions) > 1 && contains(vfiles, p) {
			edited = p
		}
	}
	for _, d := range j2.DeletedBefore(s2) {
		if contains(vfiles, d.Path) && j2.Between(d.Path, s1, e1).Stable() {
			deleted = d.Path
			break
		}
	}
	if stable == "" || edited == "" || deleted == "" {
		t.Fatalf("no candidates: stable %q edited %q deleted %q", stable, edited, deleted)
	}
	t.Logf("sabotage targets: stable %s; edited %s; deleted %s", stable, edited, deleted)

	sabotage := func(t *testing.T, change func(main, vers string), want string, wantPath string) {
		dir := t.TempDir()
		main, vers := filepath.Join(dir, "main"), filepath.Join(dir, "_versions")
		copyTree(t, l.main, main)
		copyTree(t, l.versions, vers)
		change(main, vers)
		r, _, err := judge.Judge(judge.Options{Journal: j2, Dest: main, Versions: vers, Start: s2, End: e2, Ledger: ledger})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("\n%s", r.Summary())
		got := failing(r)
		if len(got) != 1 || got[0] != want {
			t.Fatalf("failing checks %v, want exactly [%s]", got, want)
		}
		found := false
		for _, o := range r.Check(want).Offenders {
			found = found || strings.EqualFold(o.Path, wantPath)
		}
		if !found {
			t.Fatalf("%s does not name %s", want, wantPath)
		}
	}
	at := func(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }

	t.Run("a_same_size_other_bytes", func(t *testing.T) {
		sabotage(t, func(main, _ string) {
			p := at(main, stable)
			b, _ := os.ReadFile(p)
			b[len(b)/2] ^= 0xFF
			_ = os.WriteFile(p, b, 0o644)
		}, judge.MainCopy, stable)
	})
	t.Run("b_file_deleted_at_destination", func(t *testing.T) {
		sabotage(t, func(main, _ string) { _ = os.Remove(at(main, stable)) }, judge.MainCopy, stable)
	})
	t.Run("c_deleted_file_left_in_main", func(t *testing.T) {
		sabotage(t, func(main, vers string) {
			b, _ := os.ReadFile(at(filepath.Join(vers, stamp2), deleted))
			_ = os.MkdirAll(filepath.Dir(at(main, deleted)), 0o755)
			_ = os.WriteFile(at(main, deleted), b, 0o644)
		}, judge.Deletions, deleted)
	})
	t.Run("d_old_version_removed", func(t *testing.T) {
		sabotage(t, func(_, vers string) { _ = os.Remove(at(filepath.Join(vers, stamp2), edited)) }, judge.NothingLost, edited)
	})
	t.Run("e_lock_file_at_destination", func(t *testing.T) {
		lock := filepath.ToSlash(filepath.Join(filepath.Dir(stable), "~$"+filepath.Base(stable)))
		sabotage(t, func(main, _ string) { _ = os.WriteFile(at(main, lock), []byte("owner"), 0o644) }, judge.NeverBackedUp, lock)
	})

	// (f) Day 2: Tally holds its files exclusively, changes them, and is left open over the night run.
	day2 := sc.DayDate(2)
	if err := a.Run(day2, day2.Add(23*time.Hour)); err != nil {
		t.Fatal(err)
	}
	t.Logf("after day 2 staff: %+v", a.Stats)
	jPre := l.journal()
	var locked []string
	for _, p := range jPre.Paths() {
		if len(jPre.Unreadable(p, l.clk.Now(), l.clk.Now())) > 0 && len(jPre.Between(p, e2, l.clk.Now()).Versions) > 1 {
			locked = append(locked, p)
		}
	}
	if len(locked) == 0 {
		t.Fatal("no file is both exclusively held now and changed since the last run")
	}
	// What a directory listing (as rclone lists) shows for each held file, against the journal.
	for _, p := range locked {
		st := jPre.At(p, l.clk.Now())
		dir := filepath.Join(l.src, filepath.FromSlash(filepath.Dir(p)))
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if e.Name() == filepath.Base(p) {
				fi, _ := e.Info()
				t.Logf("held %s: journal size %d; listing size %d mtime %s", p, st.Versions[0].Size, fi.Size(), fi.ModTime().Format(time.RFC3339Nano))
			}
		}
	}
	s3, e3, stamp3, code := l.sync()
	j3 := l.journal()
	t.Logf("held and changed during run 3: %v (rclone exit %d)", locked, code)
	if logb, err := os.ReadFile(filepath.Join(l.base, "rclone_"+stamp3+".log")); err == nil {
		for _, ln := range strings.Split(string(logb), "\n") {
			for _, p := range locked {
				if strings.Contains(ln, filepath.Base(p)) {
					t.Logf("rclone: %s", strings.TrimSpace(ln))
				}
			}
		}
	}
	if code == 0 {
		t.Error("rclone reported success with exclusively held changed files")
	}
	t.Run("f_locked_changed_not_reported", func(t *testing.T) {
		r, _, err := judge.Judge(judge.Options{Journal: j3, Dest: l.main, Versions: l.versions, Start: s3, End: e3, Ledger: ledger2})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("\n%s", r.Summary())
		mc := r.Check(judge.MainCopy)
		if mc.Status != judge.Fail {
			t.Fatal("main copy passed although held files were not copied and not reported")
		}
		named := map[string]bool{}
		for _, o := range mc.Offenders {
			named[o.Path] = true
		}
		for _, p := range locked {
			if !named[p] {
				t.Errorf("main copy does not name %s", p)
			}
		}
	})
	t.Run("f_locked_changed_reported_as_skipped", func(t *testing.T) {
		r, _, err := judge.Judge(judge.Options{Journal: j3, Dest: l.main, Versions: l.versions, Start: s3, End: e3, Ledger: ledger2, Skipped: locked})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("\n%s", r.Summary())
		if c := r.Check(judge.MainCopy); c.Status != judge.Pass || c.Exempt != len(locked) {
			t.Fatalf("main copy with the held files named as skipped: %s, exempt %d", c.Status, c.Exempt)
		}
		if c := r.Check(judge.NothingLost); c.Status != judge.Pass {
			t.Fatalf("nothing lost: %s (the held files' old copies must be in _versions)", c.Status)
		}
	})
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
