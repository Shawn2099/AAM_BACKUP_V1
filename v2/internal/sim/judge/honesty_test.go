//go:build sim

package judge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F4: run rows say SUCCESS; anything else (SKIPPED_FILES included) did not end well.
func TestClassifyRunRows(t *testing.T) {
	for st, want := range map[string]Outcome{
		"FY26-27 SUCCESS - -":                   RunGood,
		"FY26-27 SUCCESS - nothing_to_do":       RunGood,
		"FY26-27 SKIPPED_FILES - -":             RunBad,
		"FY26-27 FAILED AAM-NAS-01 port_closed": RunBad,
		"- QUEUED - -":                          RunBad,
	} {
		if got := ClassifyRun([]string{st}); got != want {
			t.Errorf("%q: %v, want %v", st, got, want)
		}
	}
}

// F5: a night with no run is judged as "nothing lost, main unchanged". It must fail when a file in main
// vanished, or when main holds content nobody wrote (a change without a copy), and pass when untouched.
func TestNoRunNightMustNotChange(t *testing.T) {
	cases := []struct {
		name  string
		harm  func(t *testing.T, dest string)
		check string
	}{
		{"untouched", func(*testing.T, string) {}, ""},
		{"file vanished", func(t *testing.T, dest string) { rm(t, dest, "FY26-27/C/c.pdf") }, NothingLost},
		{"content nobody wrote", func(t *testing.T, dest string) { put(t, dest, "FY26-27/C/c.pdf", "garbage") }, NothingLost},
		{"file nobody wrote", func(t *testing.T, dest string) { put(t, dest, "FY26-27/C/new.pdf", "x") }, NothingLost},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, dest, vers, led := afterGoodRun(t)
			c.harm(t, dest)
			r, _, err := JudgeFailedRun(Options{Journal: b.journal(t), Dest: dest, Versions: vers, Start: at(200), End: at(210), Ledger: led}, false)
			if err != nil {
				t.Fatal(err)
			}
			if c.check == "" {
				if !r.Pass {
					t.Fatalf("untouched main must pass:\n%s", r.Summary())
				}
				return
			}
			if r.Pass || r.Check(c.check).Status != Fail {
				t.Fatalf("%s must fail %s:\n%s", c.name, c.check, r.Summary())
			}
		})
	}
}

// F7: a full judgment that covered fewer files than the source holds is below the floor.
func TestBelowFloor(t *testing.T) {
	src := t.TempDir()
	for _, p := range []string{"FY26-27/a.pdf", "FY26-27/b.pdf", "FY26-27/c.pdf", "FY26-27/~$lock.docx", MarkerName} {
		f := filepath.Join(src, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o := Options{Mode: "year"}
	for _, c := range []struct {
		checked, exempt int
		below           bool
	}{{3, 0, false}, {2, 1, false}, {2, 0, true}, {0, 0, true}} {
		r := &Result{Checks: []Check{{Name: MainCopy, Checked: c.checked, Exempt: c.exempt}}}
		p, err := BelowFloor(o, src, r)
		if err != nil {
			t.Fatal(err)
		}
		if (p != "") != c.below || (c.below && !strings.HasPrefix(p, "judge floor: main copy checked")) {
			t.Errorf("checked %d exempt %d: %q", c.checked, c.exempt, p)
		}
	}
	// A source that shows nothing (unreadable, wrong root) proves nothing.
	r := &Result{Checks: []Check{{Name: MainCopy, Checked: 3}}}
	if p, err := BelowFloor(o, filepath.Join(src, "missing"), r); err != nil || !strings.Contains(p, "shows no file") {
		t.Errorf("missing source: %q %v", p, err)
	}
}

// F7: a ledger file that cannot be read is an error, never an empty history.
func TestLedgerUnreadableIsError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "judge-ledger-nas.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if l, err := LoadLedger(p); err == nil {
		t.Fatalf("a broken ledger loaded: %+v", l)
	}
}
