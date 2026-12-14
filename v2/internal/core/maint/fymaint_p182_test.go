package maint

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// P181 + P182 through the real maintenance step (Job.Run -> createFYFolders -> source.CreateFYFolder)
// with the default config (fy.overlap_activate_on = 01-01). The source holds the client's naming style
// "FY 26-27" and a non-year folder "Archive".
func TestP182_MaintenanceUsesClientStyle(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 12, 31, 5, 0), mtClockOK)
	r.seedInstalled()
	for _, d := range []string{"Archive", "FY 26-27"} {
		if err := os.Mkdir(filepath.Join(r.src, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	keep := filepath.Join(r.src, "Archive", "old.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 31 Dec: the next year is not active yet (P181), and "FY 26-27" is the current year (no FY26-27 made).
	res := r.run(mtAt(2026, 12, 31, 5, 0))
	mtWantStatus(t, "Dec 31", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"Archive", "FY 26-27"}) {
		t.Fatalf("Dec 31 folders = %v, want [Archive FY 26-27]", got)
	}

	// 1 Jan: the next year is created once, in the current year's style.
	res = r.run(mtAt(2027, 1, 1, 5, 0))
	mtWantStatus(t, "Jan 1", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"Archive", "FY 26-27", "FY 27-28"}) {
		t.Fatalf("Jan 1 folders = %v, want [Archive FY 26-27 FY 27-28]", got)
	}
	if _, err := os.Stat(filepath.Join(r.src, "FY 27-28", "README_FY.txt")); err != nil {
		t.Errorf("README_FY.txt not in FY 27-28: %v", err)
	}

	// 2 Jan: nothing new; Archive untouched.
	res = r.run(mtAt(2027, 1, 2, 5, 0))
	mtWantStatus(t, "Jan 2", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"Archive", "FY 26-27", "FY 27-28"}) {
		t.Fatalf("Jan 2 folders = %v", got)
	}
	if b, err := os.ReadFile(keep); err != nil || string(b) != "keep" {
		t.Errorf("Archive changed: %q %v", b, err)
	}
	if got := mtFolders(t, filepath.Join(r.src, "Archive")); len(got) != 0 {
		t.Errorf("Archive gained folders %v", got)
	}
}

// P182: a next-year folder staff made before 1 Jan, in any accepted variation, is used; no second folder.
func TestP182_MaintenanceReusesStaffFolder(t *testing.T) {
	r := mtNewRig(t, mtAt(2027, 1, 1, 5, 0), mtClockOK)
	r.seedInstalled()
	for _, d := range []string{"FY 26-27", "fy27-28"} {
		if err := os.Mkdir(filepath.Join(r.src, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	res := r.run(mtAt(2027, 1, 1, 5, 0))
	mtWantStatus(t, "Jan 1", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY 26-27", "fy27-28"}) {
		t.Fatalf("folders = %v, want [FY 26-27 fy27-28]", got)
	}
}
