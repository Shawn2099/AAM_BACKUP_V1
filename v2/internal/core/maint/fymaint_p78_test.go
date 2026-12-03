package maint

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// P78, P116, P191 through the real maintenance step: the empty next-year folder deleted by staff is made again
// while it was never backed up; once a destination remembers the year (P117) a deleted folder is never made again
// by maintenance (the backup stops that year with a mail instead).
func TestP78_MaintenanceNeverRecreatesBackedUpYear(t *testing.T) {
	r := mtNewRig(t, mtAt(2027, 1, 1, 5, 0), mtClockOK)
	r.seedInstalled()
	if err := os.Mkdir(filepath.Join(r.src, "FY 26-27"), 0o755); err != nil {
		t.Fatal(err)
	}
	mtWantStatus(t, "Jan 1", r.run(mtAt(2027, 1, 1, 5, 0)), "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY 26-27", "FY 27-28"}) {
		t.Fatalf("Jan 1 folders = %v", got)
	}

	// Never backed up: deleted, then made again (P116).
	if err := os.RemoveAll(filepath.Join(r.src, "FY 27-28")); err != nil {
		t.Fatal(err)
	}
	mtWantStatus(t, "Jan 2", r.run(mtAt(2027, 1, 2, 5, 0)), "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY 26-27", "FY 27-28"}) {
		t.Fatalf("Jan 2 folders = %v, want the empty next-year folder made again", got)
	}

	// Backed up to the NAS: deleted, and not made again; neither is the backed-up current year.
	for _, f := range []string{"FY26-27", "FY27-28"} {
		if err := r.env.DB.RememberYearDestName(context.Background(), "nas", f, "x"); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"FY 26-27", "FY 27-28"} {
		if err := os.RemoveAll(filepath.Join(r.src, d)); err != nil {
			t.Fatal(err)
		}
	}
	mtWantStatus(t, "Jan 3", r.run(mtAt(2027, 1, 3, 5, 0)), "SUCCESS")
	if got := mtFolders(t, r.src); len(got) != 0 {
		t.Fatalf("Jan 3 folders = %v, want none (P78)", got)
	}
}
