//go:build sim

package labdb

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/timelapse"
	"aam/internal/store"
)

// F2 on a quiet night (L20b, 2026-12-05: "row 1 backup nas: times not on the lab timeline (clock event)" on
// nights with no clock event). The time-lapse skips from after the night's run to the morning, so the row's
// deadline_at (06:00) was never lived by the program; it must still be on the lab timeline, the on-time row
// judged on time, and a late row reported late (DAY INVALID), never "not checked".
func TestLatenessJudgedAcrossASkip(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	labDue := time.Date(2026, 12, 4, 23, 0, 0, 0, ist)
	// Real time starts at r0; the lab (and the program: no skew) runs at lab = real + off until the skip at
	// real r0+30m, which moves the lab on by 8 hours (from 23:25 to 07:25, past 06:00).
	r0 := time.Date(2026, 12, 4, 10, 0, 0, 0, ist)
	off := labDue.Add(-5 * time.Minute).Sub(r0)
	h := []timelapse.HistoryEntry{
		{Real: r0, TrueOffset: off, ProgOffset: off},
		{Real: r0.Add(30 * time.Minute), TrueOffset: off + 8*time.Hour, ProgOffset: off + 8*time.Hour, Why: "skip"},
	}
	toLab := func(p time.Time) (time.Time, bool) { return timelapse.ProgramToLab(h, p) }

	home := t.TempDir()
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: home, Now: func() time.Time { return labDue }})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Date(2026, 12, 5, 6, 0, 0, 0, ist)
	add := func(target string, startAfter time.Duration) {
		err := db.Write(ctx, func(tx *store.Tx) error {
			id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: target, FY: "FY26-27", Trigger: "schedule",
				ScheduledFor: labDue, DeadlineAt: &deadline, Status: "QUEUED", AppVersion: "t"})
			if err != nil {
				return err
			}
			st := labDue.Add(startAfter)
			if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: st}); err != nil {
				return err
			}
			return tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: st.Add(time.Minute)})
		})
		if err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	add("nas", 30*time.Second)  // on time
	add("cloud", 20*time.Minute) // late: the nas row ended at 23:01:30, so this could start then
	db.Close()

	rows, err := ReadTimings(ctx, home, deadline.Add(time.Hour), toLab)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if !r.OK {
			t.Fatalf("row %d %s: not on the lab timeline (deadline %v)", r.ID, r.Target, r.Deadline)
		}
	}
	late, nc := Late(rows, nil, nil, labDue.Add(-time.Hour), labDue.Add(time.Hour), deadline.Add(time.Hour))
	if len(nc) != 0 {
		t.Fatalf("not checked: %q", nc)
	}
	if len(late) != 1 || !strings.Contains(late[0], "backup cloud") {
		t.Fatalf("late: %q (want exactly the cloud row)", late)
	}
}
