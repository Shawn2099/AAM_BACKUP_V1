//go:build sim

package judge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/sim/journal"
)

// afterGoodRun: run 1 (minutes 100..110) saw a, b, c and the destination matched. The source then changes
// (a rewritten, b deleted, d added) and the next run (200..210) did not end well.
func afterGoodRun(t *testing.T) (*jb, string, string, *Ledger) {
	t.Helper()
	b := &jb{}
	b.write("FY26-27/C/a.pdf", "a1", 0)
	b.write("FY26-27/C/b.pdf", "b1", 0)
	b.write("FY26-27/C/c.pdf", "c1", 0)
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
	return b, dest, vers, led
}

func failedRun(t *testing.T, b *jb, dest, vers string, led *Ledger, mayStart bool) *Result {
	t.Helper()
	r, nl, err := JudgeFailedRun(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: led}, mayStart)
	if err != nil {
		t.Fatal(err)
	}
	if nl != led {
		t.Fatal("a failed run must hand back the ledger unchanged")
	}
	if r.Check(MainCopy).Status != NotEvaluated || r.Check(Deletions).Status != NotEvaluated {
		t.Fatalf("a failed run is not compared with the source:\n%s", r.Summary())
	}
	return r
}

func TestFailedRunNothingLostPasses(t *testing.T) {
	// The destination is exactly what run 1 left: it differs from the source (a2, d1 not copied, b1 not
	// removed), which is right for a run that copied nothing. A full judgment would call that loss.
	b, dest, vers, led := afterGoodRun(t)
	r := failedRun(t, b, dest, vers, led, false)
	if !r.Pass || r.Check(NothingLost).Status != Pass || r.Check(NothingLost).Checked == 0 {
		t.Fatalf("%s", r.Summary())
	}
	full, _, err := Judge(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: led})
	if err != nil || full.Pass {
		t.Fatalf("a full judgment of the same state must fail (that was H4): %v\n%s", err, full.Summary())
	}
}

func TestFailedRunVanishedVersionFails(t *testing.T) {
	cases := []struct {
		name     string
		damage   func(t *testing.T, dest, vers string)
		mayStart bool
		withVers bool
		wantFail bool
	}{
		{"b1 deleted from main", func(t *testing.T, dest, _ string) { rm(t, dest, "FY26-27/C/b.pdf") }, false, true, true},
		{"b1 deleted from main, copy had started, source deleted b (the mirror's delete), no versions", func(t *testing.T, dest, _ string) { rm(t, dest, "FY26-27/C/b.pdf") }, true, false, false},
		{"b1 deleted from main, copy had started, with versions: must be kept there", func(t *testing.T, dest, _ string) { rm(t, dest, "FY26-27/C/b.pdf") }, true, true, true},
		{"b1 deleted from main, copy never started, no versions", func(t *testing.T, dest, _ string) { rm(t, dest, "FY26-27/C/b.pdf") }, false, false, true},
		{"c1 vanished (still current at the source)", func(t *testing.T, dest, _ string) { rm(t, dest, "FY26-27/C/c.pdf") }, true, true, true},
		{"c1 vanished, copy had started, no versions", func(t *testing.T, dest, _ string) { rm(t, dest, "FY26-27/C/c.pdf") }, true, false, true},
		{"a1 replaced by a2 with copy never started", func(t *testing.T, dest, _ string) { put(t, dest, "FY26-27/C/a.pdf", "a2") }, false, false, true},
		{"a1 replaced by a2, copy had started, no versions: legitimate overwrite", func(t *testing.T, dest, _ string) { put(t, dest, "FY26-27/C/a.pdf", "a2") }, true, false, false},
		{"a1 replaced by a2, copy had started, a1 not in versions", func(t *testing.T, dest, _ string) { put(t, dest, "FY26-27/C/a.pdf", "a2") }, true, true, true},
		{"a1 replaced by a2, a1 in versions", func(t *testing.T, dest, vers string) {
			put(t, dest, "FY26-27/C/a.pdf", "a2")
			put(t, vers, "2026-12-07_1500/FY26-27/C/a.pdf", "a1")
		}, true, true, false},
		{"a1 replaced by garbage", func(t *testing.T, dest, _ string) { put(t, dest, "FY26-27/C/a.pdf", "garbage") }, true, false, true},
		{"a1 corrupted in place, never started", func(t *testing.T, dest, _ string) { put(t, dest, "FY26-27/C/a.pdf", "a1 damaged") }, false, true, true},
		{"a temporary file appeared in main", func(t *testing.T, dest, _ string) { put(t, dest, "FY26-27/C/~$a.docx", "lock") }, false, true, true},
		{"nothing damaged, copy had started", func(*testing.T, string, string) {}, true, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, dest, vers, led := afterGoodRun(t)
			c.damage(t, dest, vers)
			if !c.withVers {
				vers = ""
			}
			r := failedRun(t, b, dest, vers, led, c.mayStart)
			if r.Pass == c.wantFail {
				t.Fatalf("pass=%v, want fail=%v\n%s", r.Pass, c.wantFail, r.Summary())
			}
			if c.wantFail && !strings.Contains(r.Summary(), "FAIL") {
				t.Fatalf("no failing check named:\n%s", r.Summary())
			}
		})
	}
}

func TestFailedRunWithoutHistoryIsVisiblyNotEvaluated(t *testing.T) {
	b := &jb{}
	b.write("FY26-27/C/a.pdf", "a1", 0)
	r, _, err := JudgeFailedRun(Options{Journal: b.journal(t), Dest: t.TempDir(), Start: at(200), End: at(210), Ledger: &Ledger{}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if lc := r.Check(NothingLost); lc.Status != NotEvaluated || !strings.Contains(lc.Note, "nothing to lose") {
		t.Fatalf("%s", r.Summary())
	}
}

func TestClassifyRunAndExpectation(t *testing.T) {
	for _, c := range []struct {
		st   []string
		want Outcome
	}{
		{nil, NoRun},
		{[]string{"FY26-27 ok"}, RunGood},
		{[]string{"FY26-27 skip nothing_to_do"}, RunGood},
		{[]string{"FY26-27 ok", "FY25-26 FAILED AAM-NAS-01"}, RunBad},
		{[]string{"S2 fail port_closed"}, RunBad},
		{[]string{"FY26-27 MISSED budget"}, RunBad},
	} {
		if got := ClassifyRun(c.st); got != c.want {
			t.Errorf("%v: %v, want %v", c.st, got, c.want)
		}
	}
	st := []string{"FY26-27 FAILED AAM-NAS-01"}
	for exp, wantProblem := range map[string]bool{"": true, "ok": true, "any": true, "?": true, "fail": false, "AAM-NAS-01": false, "none": false} {
		if got := ExpectationNamesOutcome(exp, st); (got != "") != wantProblem {
			t.Errorf("expected %q: %q", exp, got)
		}
	}
}

func rm(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}
