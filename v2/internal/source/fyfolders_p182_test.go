package source_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"aam/internal/source"
)

// p182Names lists the direct entries of dir, sorted.
func p182Names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func p182Mkdirs(t *testing.T, parent string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.Mkdir(filepath.Join(parent, n), 0o755); err != nil {
			t.Fatalf("Mkdir %s: %v", n, err)
		}
	}
}

// P182: a folder that matches the year in any accepted variation is used; none is created next to it.
// When none exists, the new folder copies the current year's naming style.
func TestP182_CreateFYFolderReusesMatchAndCopiesStyle(t *testing.T) {
	next := mustFY(t, "FY27-28")
	now := fyfTime(2027, time.January, 1, 5, 0)

	for _, tc := range []struct {
		name     string
		existing []string
		wantName string
		created  bool
		others   []string
		after    []string
	}{
		{"client style FY 26-27 creates FY 27-28", []string{"Archive", "FY 26-27"}, "FY 27-28", true, nil,
			[]string{"Archive", "FY 26-27", "FY 27-28"}},
		{"lower case style", []string{"fy26-27"}, "fy27-28", true, nil, []string{"fy26-27", "fy27-28"}},
		{"four-digit style", []string{"FY2026-27"}, "FY2027-28", true, nil, []string{"FY2026-27", "FY2027-28"}},
		{"no current folder: canonical", []string{"Archive"}, "FY27-28", true, nil, []string{"Archive", "FY27-28"}},
		{"staff FY 27-28 is reused", []string{"FY 26-27", "FY 27-28"}, "FY 27-28", false, nil,
			[]string{"FY 26-27", "FY 27-28"}},
		{"staff fy_27_28 is reused", []string{"FY26-27", "fy_27_28"}, "fy_27_28", false, nil,
			[]string{"FY26-27", "fy_27_28"}},
		{"two for one year: nothing created", []string{"FY 27-28", "FY27-28"}, "FY 27-28", false, []string{"FY27-28"},
			[]string{"FY 27-28", "FY27-28"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			p182Mkdirs(t, parent, tc.existing...)
			res, err := source.CreateFYFolder(parent, next, now)
			if err != nil {
				t.Fatalf("CreateFYFolder: %v", err)
			}
			if res.Name != tc.wantName || res.Created != tc.created || !reflect.DeepEqual(res.Others, tc.others) {
				t.Errorf("result = %+v, want Name=%q Created=%v Others=%v", res, tc.wantName, tc.created, tc.others)
			}
			if got := p182Names(t, parent); !reflect.DeepEqual(got, tc.after) {
				t.Errorf("parent holds %v, want %v", got, tc.after)
			}
			readme := fyExists(filepath.Join(parent, tc.wantName, fyReadmeName))
			if readme != tc.created {
				t.Errorf("README present = %v, want %v", readme, tc.created)
			}
		})
	}
}

// P182: a file (not a folder) whose name matches the year is ErrNotDir, and nothing is created.
func TestP182_MatchingFileIsNotDir(t *testing.T) {
	parent := t.TempDir()
	p182Mkdirs(t, parent, "FY 26-27")
	if err := os.WriteFile(filepath.Join(parent, "FY 27-28"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := source.CreateFYFolder(parent, mustFY(t, "FY27-28"), fyfTime(2027, time.January, 1, 5, 0))
	if !errors.Is(err, source.ErrNotDir) {
		t.Fatalf("err = %v, want ErrNotDir", err)
	}
	if got := p182Names(t, parent); !reflect.DeepEqual(got, []string{"FY 26-27", "FY 27-28"}) {
		t.Errorf("parent holds %v", got)
	}
}
