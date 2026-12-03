package runner_test

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
)

// p182Dirs lists the direct subfolders of dir, sorted.
func p182Dirs(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// P182 seen from the runner (current behaviour, a known gap: STATUS "year folder names must match
// exactly", P17/P115/P117 name resolution is not wired). A pass reads parent\<canonical FY> only. With
// the client's style "FY 26-27" the canonical folder is missing; the pass's create_folder step now
// finds "FY 26-27" (source.CreateFYFolder, P182) and creates nothing, so the walk stays missing and
// the pass is FAILED AAM-SRC-01. Before P182 it created an empty "FY26-27" next to the staff folder
// and reported SUCCESS nothing_to_do: a false "backed up".
func TestP182_RunnerVariantNameIsFailedNotDuplicated(t *testing.T) {
	cur, _, next := bdFYs()
	for _, tc := range []struct {
		name   string
		folder string // the year's folder at the source, client style
		fy     string
		order  int
	}{
		{"current year FY 26-27", "FY 26-27", cur, 0},
		{"next year FY 27-28", "FY 27-28", next, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &bdTool{inner: bdGuardTool()}
			tool.inner.sizeStdout = `{"count":0,"bytes":0}`
			src := bdSource(t, "Archive", "FY 26-27", tc.folder)
			before := p182Dirs(t, src)
			r, env := bdRunner(t, tool, src, "fy")
			rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: tc.fy, Order: tc.order})
			bdExec(r, rows[0])

			if got := p182Dirs(t, src); !reflect.DeepEqual(got, before) {
				t.Errorf("source folders %v -> %v: the pass must not create a second folder for the year", before, got)
			}
			row := nasPassRow(t, env, rows[0].ID)
			if row.Status != string(status.Failed) || row.FaultCode == nil || *row.FaultCode != faults.CodeSRC01 {
				t.Errorf("status=%s fault=%s, want FAILED %s (variant names not resolved by the runner yet)",
					row.Status, bdPtr(row.FaultCode), faults.CodeSRC01)
			}
			if tool.count("transfer") != 0 {
				t.Errorf("transfer ran: %v", tool.steps)
			}
		})
	}
}

// Two folders for one year ("FY 26-27" and "FY26-27"): today the pass reads only the exact canonical
// "FY26-27" and backs it up to <dest>/FY26-27; "FY 26-27" is ignored without a warning. Recorded here so
// a change is noticed; the "back up both and warn" rule (ARCHITECTURE s10) is not implemented.
func TestP182_RunnerTwoFoldersOneYearReadsCanonicalOnly(t *testing.T) {
	cur, _, _ := bdFYs()
	tool := &bdTool{inner: bdGuardTool()}
	src := bdSource(t, "FY 26-27", cur)
	r, env := bdRunner(t, tool, src, "fy")
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (one pass per year, not per folder)", len(rows))
	}
	bdExec(r, rows[0])

	var argv []string
	for _, s := range tool.steps {
		if s.Name == "transfer" {
			argv = s.Args
		}
	}
	if argv == nil {
		t.Fatalf("no transfer step; steps=%v", tool.steps)
	}
	joined := strings.Join(argv, "\n")
	if !strings.Contains(joined, filepath.Join(src, cur)) || strings.Contains(joined, "FY 26-27") {
		t.Errorf("transfer argv %q: want the canonical %s only", argv, cur)
	}
	if got := p182Dirs(t, src); !reflect.DeepEqual(got, []string{"FY 26-27", cur}) {
		t.Errorf("source folders = %v", got)
	}
	row := nasPassRow(t, env, rows[0].ID)
	t.Logf("two folders: status=%s fault=%s argv=%q", row.Status, bdPtr(row.FaultCode), argv)
}
