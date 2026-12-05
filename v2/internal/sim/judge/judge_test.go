//go:build sim

package judge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/sim/journal"
)

var t0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

type jb struct{ recs []journal.Rec }

func (b *jb) add(r journal.Rec, min int) {
	r.T = at(min)
	r.Seq = int64(len(b.recs) + 1)
	b.recs = append(b.recs, r)
	b.recs = append(b.recs, journal.Rec{Seq: int64(len(b.recs) + 1), Op: journal.OpDone, Ref: r.Seq, T: at(min).Add(time.Second)})
}

func (b *jb) write(p, content string, min int) {
	b.add(journal.Rec{Op: journal.OpWrite, Path: p, SHA256: journal.Hash([]byte(content)), Size: int64(len(content))}, min)
}

func (b *jb) journal(t *testing.T) *journal.Journal {
	j, err := journal.Replay(b.recs)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func put(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// base: run 1 at minute 100..110 saw a, b, c. Then a changed, b deleted, d added before run 2 (200..210).
func base(t *testing.T) (*jb, string, string, *Ledger) {
	b := &jb{}
	b.write("FY26-27/C/a.pdf", "a1", 0)
	b.write("FY26-27/C/b.pdf", "b1", 0)
	b.write("FY26-27/C/c.pdf", "c1", 0)
	b.write("FY26-27/C/~$a.docx", "lock", 0)
	dir := t.TempDir()
	dest, vers := filepath.Join(dir, "main"), filepath.Join(dir, "_versions")
	put(t, dest, "FY26-27/C/a.pdf", "a1")
	put(t, dest, "FY26-27/C/b.pdf", "b1")
	put(t, dest, "FY26-27/C/c.pdf", "c1")
	r1, led, err := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(100), End: at(110), Ledger: &Ledger{}})
	if err != nil || !r1.Pass {
		t.Fatalf("run 1: %v\n%s", err, r1.Summary())
	}
	b.write("FY26-27/C/a.pdf", "a2", 150)
	b.add(journal.Rec{Op: journal.OpDelete, Path: "FY26-27/C/b.pdf"}, 151)
	b.write("FY26-27/C/d.pdf", "d1", 152)
	// The right result of run 2.
	put(t, dest, "FY26-27/C/a.pdf", "a2")
	_ = os.Remove(filepath.Join(dest, "FY26-27", "C", "b.pdf"))
	put(t, dest, "FY26-27/C/d.pdf", "d1")
	put(t, vers, "2026-12-07_1500/FY26-27/C/a.pdf", "a1")
	put(t, vers, "2026-12-07_1500/FY26-27/C/b.pdf", "b1")
	return b, dest, vers, led
}

func run2(t *testing.T, b *jb, dest, vers string, led *Ledger, skipped ...string) *Result {
	t.Helper()
	r, _, err := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: led, Skipped: skipped})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func expect(t *testing.T, r *Result, failing ...string) {
	t.Helper()
	want := map[string]bool{}
	for _, f := range failing {
		want[f] = true
	}
	for _, c := range r.Checks {
		if (c.Status == Fail) != want[c.Name] {
			t.Errorf("check %s = %s, want fail=%v\n%s", c.Name, c.Status, want[c.Name], r.Summary())
		}
	}
}

func TestRightBackupPasses(t *testing.T) {
	b, dest, vers, led := base(t)
	r := run2(t, b, dest, vers, led)
	expect(t, r)
	// a1 (changed) and b1 (deleted) must be kept; c1 is still current and is the main copy's business.
	if !r.Pass || r.Check(NothingLost).Checked != 2 {
		t.Fatalf("%s", r.Summary())
	}
}

func TestWrongBackupsFail(t *testing.T) {
	t.Run("same size, other bytes", func(t *testing.T) {
		b, dest, vers, led := base(t)
		put(t, dest, "FY26-27/C/c.pdf", "cX")
		r := run2(t, b, dest, vers, led)
		expect(t, r, MainCopy)
		if o := r.Check(MainCopy).Offenders; len(o) != 1 || o[0].Path != "FY26-27/C/c.pdf" || !strings.Contains(o[0].Problem, "wrong content") {
			t.Fatalf("%+v", o)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		b, dest, vers, led := base(t)
		_ = os.Remove(filepath.Join(dest, "FY26-27", "C", "d.pdf"))
		expect(t, run2(t, b, dest, vers, led), MainCopy)
	})
	t.Run("deleted file left in main", func(t *testing.T) {
		b, dest, vers, led := base(t)
		put(t, dest, "FY26-27/C/b.pdf", "b1")
		r := run2(t, b, dest, vers, led)
		expect(t, r, Deletions)
	})
	t.Run("old version removed from _versions", func(t *testing.T) {
		b, dest, vers, led := base(t)
		_ = os.Remove(filepath.Join(vers, "2026-12-07_1500", "FY26-27", "C", "a.pdf"))
		expect(t, run2(t, b, dest, vers, led), NothingLost)
	})
	t.Run("deleted file's version missing from _versions", func(t *testing.T) {
		b, dest, vers, led := base(t)
		_ = os.Remove(filepath.Join(vers, "2026-12-07_1500", "FY26-27", "C", "b.pdf"))
		expect(t, run2(t, b, dest, vers, led), Deletions, NothingLost)
	})
	t.Run("lock file at the destination", func(t *testing.T) {
		b, dest, vers, led := base(t)
		put(t, dest, "FY26-27/C/~$a.docx", "lock")
		expect(t, run2(t, b, dest, vers, led), NeverBackedUp)
	})
	t.Run("file that never existed", func(t *testing.T) {
		b, dest, vers, led := base(t)
		put(t, dest, "FY26-27/C/stranger.pdf", "zz")
		expect(t, run2(t, b, dest, vers, led), MainCopy)
	})
	t.Run("outside year folders in year mode", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.write("loose.pdf", "l1", 160)
		put(t, dest, "loose.pdf", "l1")
		r, _, err := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: led, Mode: "year"})
		if err != nil {
			t.Fatal(err)
		}
		expect(t, r, NeverBackedUp)
		// In whole mode the same file belongs in main.
		expect(t, run2(t, b, dest, vers, led))
	})
}

// A staff rename: the product moves the file on the destination (--track-renames), so main holds the
// content under the new name and `_versions` gets nothing.
func TestRenamesAreKept(t *testing.T) {
	rm := func(root, rel string) { _ = os.Remove(filepath.Join(root, filepath.FromSlash(rel))) }
	t.Run("file rename", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C/c.pdf", To: "FY26-27/C/c2.pdf"}, 153)
		rm(dest, "FY26-27/C/c.pdf")
		put(t, dest, "FY26-27/C/c2.pdf", "c1")
		expect(t, run2(t, b, dest, vers, led))
	})
	t.Run("folder rename", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C", To: "FY26-27/D", Dir: true}, 153)
		rm(dest, "FY26-27/C/c.pdf")
		rm(dest, "FY26-27/C/a.pdf")
		rm(dest, "FY26-27/C/d.pdf")
		put(t, dest, "FY26-27/D/c.pdf", "c1")
		put(t, dest, "FY26-27/D/a.pdf", "a2")
		put(t, dest, "FY26-27/D/d.pdf", "d1")
		expect(t, run2(t, b, dest, vers, led))
	})
	t.Run("rename chain", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C/c.pdf", To: "FY26-27/C/c2.pdf"}, 153)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C/c2.pdf", To: "FY26-27/C/c3.pdf"}, 154)
		rm(dest, "FY26-27/C/c.pdf")
		put(t, dest, "FY26-27/C/c3.pdf", "c1")
		expect(t, run2(t, b, dest, vers, led))
	})
	t.Run("renamed then deleted, content in neither main nor _versions", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C/c.pdf", To: "FY26-27/C/c2.pdf"}, 153)
		b.add(journal.Rec{Op: journal.OpDelete, Path: "FY26-27/C/c2.pdf"}, 154)
		rm(dest, "FY26-27/C/c.pdf")
		expect(t, run2(t, b, dest, vers, led), Deletions, NothingLost)
	})
	t.Run("renamed then changed, old content nowhere", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C/c.pdf", To: "FY26-27/C/c2.pdf"}, 153)
		b.write("FY26-27/C/c2.pdf", "c9", 154)
		rm(dest, "FY26-27/C/c.pdf")
		put(t, dest, "FY26-27/C/c2.pdf", "c9")
		expect(t, run2(t, b, dest, vers, led), Deletions, NothingLost)
	})
	t.Run("renamed at the source during the run that last saw it", func(t *testing.T) {
		// The ledger holds c.pdf as seen by run 1 (100..110), taken from the snapshot at its start. The
		// source rename at minute 105 came after the snapshot but before the run's end (LastSeen): it must
		// still be followed, or the content at the new name looks lost.
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpRename, Path: "FY26-27/C/c.pdf", To: "FY26-27/C/c2.pdf"}, 105)
		rm(dest, "FY26-27/C/c.pdf")
		put(t, dest, "FY26-27/C/c2.pdf", "c1")
		expect(t, run2(t, b, dest, vers, led))
	})
	t.Run("plain delete, nothing in _versions", func(t *testing.T) {
		b, dest, vers, led := base(t)
		b.add(journal.Rec{Op: journal.OpDelete, Path: "FY26-27/C/c.pdf"}, 153)
		rm(dest, "FY26-27/C/c.pdf")
		expect(t, run2(t, b, dest, vers, led), Deletions, NothingLost)
	})
}

func TestChangedDuringRunAndSkipped(t *testing.T) {
	b, dest, vers, led := base(t)
	// e changes during run 2: either version is right, absent is not (it existed all the time).
	b.write("FY26-27/C/e.pdf", "e1", 160)
	b.write("FY26-27/C/e.pdf", "e2", 205)
	// f is created during the run: absent or present are both right.
	b.write("FY26-27/C/f.pdf", "f1", 206)
	put(t, dest, "FY26-27/C/e.pdf", "e1")
	expect(t, run2(t, b, dest, vers, led))
	put(t, dest, "FY26-27/C/e.pdf", "e2")
	put(t, dest, "FY26-27/C/f.pdf", "f1")
	expect(t, run2(t, b, dest, vers, led))
	put(t, dest, "FY26-27/C/e.pdf", "eX")
	expect(t, run2(t, b, dest, vers, led), MainCopy)
	_ = os.Remove(filepath.Join(dest, "FY26-27", "C", "e.pdf"))
	expect(t, run2(t, b, dest, vers, led), MainCopy)
	// Named as skipped by the product: exempt from the main copy check.
	r := run2(t, b, dest, vers, led, `FY26-27\C\e.pdf`)
	expect(t, r)
	if r.Check(MainCopy).Exempt != 1 {
		t.Fatalf("%s", r.Summary())
	}
}

func TestNoLedgerAndRetention(t *testing.T) {
	b, dest, vers, _ := base(t)
	r := run2(t, b, dest, vers, nil)
	if c := r.Check(NothingLost); c.Status != NotEvaluated || !r.Pass {
		t.Fatalf("%s", r.Summary())
	}
	// A version last seen long ago is no longer required.
	old := &Ledger{Entries: []LedgerEntry{{Path: "FY26-27/C/gone.pdf", SHA256: "abc", LastSeen: at(200).AddDate(0, 0, -100)}}}
	r2, _, _ := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: old, RetentionDays: 90})
	if c := r2.Check(NothingLost); c.Status != Pass || c.Checked != 0 {
		t.Fatalf("%s", r2.Summary())
	}
	r3, _, _ := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: old})
	if c := r3.Check(NothingLost); c.Status != Fail {
		t.Fatalf("%s", r3.Summary())
	}
	// A file deleted long ago whose version the product has purged after retention is not a Deletions failure.
	_ = os.Remove(filepath.Join(vers, "2026-12-07_1500", "FY26-27", "C", "b.pdf"))
	aged := &Ledger{Entries: []LedgerEntry{{Path: "FY26-27/C/b.pdf", SHA256: journal.Hash([]byte("b1")), LastSeen: at(200).AddDate(0, 0, -100)}}}
	r4, _, _ := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: aged, RetentionDays: 90})
	if !r4.Pass {
		t.Fatalf("purged after retention must pass:\n%s", r4.Summary())
	}
	r5, _, _ := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: aged})
	if c := r5.Check(Deletions); c.Status != Fail {
		t.Fatalf("without retention the missing version must fail Deletions:\n%s", r5.Summary())
	}
}

// The product's own control files at the destination root are not staff data and are not offenders.
func TestProductControlFilesIgnored(t *testing.T) {
	b, dest, vers, led := base(t)
	put(t, dest, ".AAM_TARGET_MOUNTED", `{"marker_id":"m1"}`)
	put(t, dest, ".aam-install-probe", "")
	put(t, dest, ".aam-install-canary-AbCd1234.tmp", "aam install write canary\n")
	r := run2(t, b, dest, vers, led)
	expect(t, r)
	if !r.Pass {
		t.Fatalf("%s", r.Summary())
	}
	// Inside a year folder the same name is not the product's marker and is still an offender.
	put(t, dest, "FY26-27/C/.AAM_TARGET_MOUNTED", "x")
	r = run2(t, b, dest, vers, led)
	expect(t, r, MainCopy)
}

// Closed years (P191, P194): in year mode, years older than ClosedBefore are not expected at the
// destination, and are not flagged if a hand upload put them there.
func TestClosedYearsNotExpected(t *testing.T) {
	b := &jb{}
	b.write("FY25-26/C/old.pdf", "o1", 0)
	b.write("FY26-27/C/a.pdf", "a1", 0)
	dest := t.TempDir()
	put(t, dest, "FY26-27/C/a.pdf", "a1")
	opt := Options{Journal: b.journal(t), Dest: dest, Start: at(100), End: at(110), Mode: "year"}
	r, _, err := Judge(opt)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, r, MainCopy) // without closed years the missing FY25-26 file is an offender
	opt.ClosedBefore = 2026
	r, _, err = Judge(opt)
	if err != nil || !r.Pass {
		t.Fatalf("%v\n%s", err, r.Summary())
	}
	// A hand-uploaded closed year at the destination is fine too; the open year is still checked.
	put(t, dest, "FY25-26/C/old.pdf", "o1")
	put(t, dest, "FY25-26/C/other.pdf", "x")
	r, _, err = Judge(opt)
	if err != nil || !r.Pass {
		t.Fatalf("%v\n%s", err, r.Summary())
	}
	if err := os.Remove(filepath.Join(dest, "FY26-27", "C", "a.pdf")); err != nil {
		t.Fatal(err)
	}
	r, _, _ = Judge(opt)
	expect(t, r, MainCopy)
}
