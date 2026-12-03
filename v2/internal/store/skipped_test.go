package store_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/store"
)

func TestSTO120_SkippedPathsStreak(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	var runID int64
	if err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		runID, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", PassOrder: 0, Trigger: "manual",
			ScheduledFor: time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC), Status: "QUEUED", AppVersion: "t"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rec := func(night, prev string, paths ...store.SkippedPathIn) {
		t.Helper()
		if err := db.RecordSkippedPaths(ctx, store.SkippedRecord{Target: "nas", FY: "FY26-27", Night: night, PrevNight: prev, RunID: runID, Paths: paths}); err != nil {
			t.Fatal(err)
		}
	}
	a := store.SkippedPathIn{Path: "Acc/Ledger.xlsx", Kind: "file", Msg: "Failed to copy: failed to open source object"}
	b := store.SkippedPathIn{Path: "Locked", Kind: "folder", Msg: "failed to open directory"}
	rec("2026-12-01", "2026-11-30", a)
	rec("2026-12-01", "2026-11-30", a) // same night again: no count
	rec("2026-12-02", "2026-12-01", store.SkippedPathIn{Path: "acc/ledger.XLSX", Kind: "file"}, b)
	rec("2026-12-03", "2026-12-02", a)
	rec("2026-12-05", "2026-12-04", b) // gap: streak restarts

	got, err := db.SkippedPaths(ctx, "nas", "FY26-27")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("rows = %+v", got)
	}
	byKind := map[string]store.SkippedPath{}
	for _, g := range got {
		byKind[g.Kind] = g
	}
	f := byKind["file"]
	if f.FirstNight != "2026-12-01" || f.LastNight != "2026-12-03" || f.Nights != 3 || f.Streak != 3 || f.Path != "Acc/Ledger.xlsx" {
		t.Fatalf("file row = %+v", f)
	}
	d := byKind["folder"]
	if d.Nights != 2 || d.Streak != 1 || d.LastNight != "2026-12-05" {
		t.Fatalf("folder row = %+v", d)
	}
	if other, _ := db.SkippedPaths(ctx, "cloud", "FY26-27"); len(other) != 0 {
		t.Fatalf("cloud rows = %+v", other)
	}
	if err := db.RecordSkippedPaths(ctx, store.SkippedRecord{Target: "nas", Night: "2026-12-06", Paths: []store.SkippedPathIn{{Path: "x", Kind: "dir"}}}); err == nil {
		t.Fatal("bad kind accepted")
	}
}
