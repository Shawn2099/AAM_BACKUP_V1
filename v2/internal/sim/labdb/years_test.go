//go:build sim

package labdb

import (
	"context"
	"reflect"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// F9 and F6: the year states and the skipped names come through the store as the product wrote them; an
// unwritten state is absent (not an error); a missing database is an error (the day is then DAY INVALID).
func TestReadYearStatesAndSkipped(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	at := time.Date(2027, 4, 2, 7, 30, 0, 0, buildinfo.IST())
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: home, Now: func() time.Time { return at }})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, store.KeyFYState("cloud", "FY26-27"), "retired"); err != nil {
		t.Fatal(err)
	}
	var run int64
	if err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		run, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "schedule", ScheduledFor: at, Status: "QUEUED", AppVersion: "t"})
		return err
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.RecordSkippedPaths(ctx, store.SkippedRecord{Target: "nas", FY: "FY26-27", Night: "2027-02-01", RunID: run,
		Paths: []store.SkippedPathIn{{Path: "Pillai + Co/GST/a.pdf", Kind: "file", Msg: "locked"}}}); err != nil {
		t.Fatal(err)
	}
	db.Close()

	got, err := ReadYearStates(ctx, home, at, [][2]string{{"FY26-27", "cloud"}, {"FY26-27", "nas"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]string{"FY26-27/cloud": "retired"}) {
		t.Fatalf("states %q", got)
	}
	sk, err := ReadSkipped(ctx, home, at, []string{"FY26-27", "FY27-28"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sk) != 1 || sk[0].Target != "nas" || sk[0].Path != "Pillai + Co/GST/a.pdf" || sk[0].LastNight != "2027-02-01" {
		t.Fatalf("skipped %+v", sk)
	}
	if _, err := ReadYearStates(ctx, t.TempDir(), at, [][2]string{{"FY26-27", "nas"}}); err == nil {
		t.Fatal("no database: expected an error")
	}
}
