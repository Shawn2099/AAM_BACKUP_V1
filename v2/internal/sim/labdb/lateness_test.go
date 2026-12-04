//go:build sim

package labdb

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// TestLate: the harness-timing check (audit F2). Stage 1's own faults must be named (maintenance 18 h late, a
// retry closed MISSED a day after its deadline); a second destination waiting behind the first, a row due
// while the server was off, and a clock event must not be.
func TestLate(t *testing.T) {
	ist := buildinfo.IST()
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, ist) }
	from, to, now := at(9, 7, 30), at(10, 7, 20), at(10, 7, 30)
	cases := []struct {
		name string
		rows []RowTiming
		down []Down
		want string // "" no fault; else a substring of the one fault
		nc   bool   // reported as not checked
	}{
		{"on time", []RowTiming{{ID: 1, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "SUCCESS", Due: at(9, 23, 0), Started: at(9, 23, 0).Add(40 * time.Second), Ended: at(9, 23, 5), Deadline: at(10, 6, 0)}}, nil, "", false},
		{"cloud waits behind the NAS run", []RowTiming{
			{ID: 1, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "SUCCESS", Due: at(9, 23, 0), Started: at(9, 23, 1), Ended: at(9, 23, 40), Deadline: at(10, 6, 0)},
			{ID: 2, Job: "backup", Target: "cloud", Heavy: true, OK: true, Status: "SUCCESS", Due: at(9, 23, 0), Started: at(9, 23, 41), Ended: at(9, 23, 50), Deadline: at(10, 6, 0)}}, nil, "", false},
		{"maintenance 18 h late (stage 1)", []RowTiming{{ID: 3, Job: "maintenance", OK: true, Status: "SUCCESS", Due: at(9, 5, 0).Add(24 * time.Hour), Started: at(9, 23, 0).Add(24 * time.Hour), Ended: at(9, 23, 1).Add(24 * time.Hour)}},
			nil, "", false}, // due 10th 05:00 is inside [from, to): see the next row for a late one in range
		{"weekly report started 15 h late", []RowTiming{{ID: 4, Job: "weekly_report", OK: true, Status: "SUCCESS", Due: at(9, 8, 0), Started: at(9, 23, 0), Ended: at(9, 23, 1)}}, nil, "row 4 weekly_report  started", false},
		{"retry never started, closed MISSED a day after its deadline (stage 1 rows 19, 23)", []RowTiming{{ID: 19, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "MISSED", Reason: "budget", Due: at(9, 23, 31), Ended: at(10, 19, 58), Deadline: at(10, 6, 0)}},
			nil, "skipped the deadline", false},
		{"retry still QUEUED long after its deadline", []RowTiming{{ID: 20, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "QUEUED", Due: at(9, 23, 31), Deadline: at(10, 6, 0)}}, nil, "still QUEUED", false},
		{"started after its deadline", []RowTiming{{ID: 5, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "SUCCESS", Due: at(10, 5, 58), Started: at(10, 6, 1), Ended: at(10, 6, 2), Deadline: at(10, 6, 0)}}, nil, "after its deadline", false},
		{"due while the server was off: may start after it comes on and its grace", []RowTiming{{ID: 6, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "SUCCESS", Due: at(9, 23, 0), Started: at(10, 5, 59), Ended: at(10, 6, 30), Deadline: at(10, 6, 0).Add(time.Hour)}},
			[]Down{{From: at(9, 16, 0), To: at(10, 5, 55), Why: "server off"}, {From: at(10, 5, 55), To: at(10, 5, 58), Why: "startup grace"}}, "", false},
		{"clock event: not checked, never late", []RowTiming{{ID: 7, Job: "backup", Target: "nas", Heavy: true, OK: false, Status: "SUCCESS", Due: at(9, 23, 0), Started: at(10, 4, 0)}}, nil, "", true},
	}
	// The maintenance row of case 3 is due 10th 05:00: make it late on purpose in range.
	cases[2].rows[0].Due, cases[2].rows[0].Started = at(9, 5, 0).Add(24*time.Hour), at(9, 5, 0).Add(24*time.Hour+18*time.Hour)
	cases[2].want = "row 3 maintenance  started"
	for _, c := range cases {
		late, nc := Late(c.rows, c.down, nil, from, to, now)
		switch {
		case c.want == "" && len(late) != 0:
			t.Errorf("%s: false fault %v", c.name, late)
		case c.want != "" && (len(late) != 1 || !strings.Contains(late[0], c.want)):
			t.Errorf("%s: got %v, want one with %q", c.name, late, c.want)
		}
		if c.nc != (len(nc) > 0) {
			t.Errorf("%s: not checked %v", c.name, nc)
		}
	}
}

// TestLateClockEpisode: L20 puts "nettime wrong" across the schedule (22:50 for 45 minutes). The program pauses
// its backups by its own rule (P188) and queues the night when the pause ends, about 35 minutes after the due
// time. Without the excuse that would read as harness lateness; with it the rows are "not checked".
func TestLateClockEpisode(t *testing.T) {
	ist := buildinfo.IST()
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, ist) }
	rows := []RowTiming{{ID: 1, Job: "backup", Target: "nas", Heavy: true, OK: true, Status: "SUCCESS", Due: at(15, 23, 0), Started: at(15, 23, 36), Ended: at(15, 23, 40), Deadline: at(16, 6, 0)}}
	from, to, now := at(15, 7, 30), at(16, 7, 20), at(16, 7, 30)
	if late, _ := Late(rows, nil, nil, from, to, now); len(late) != 1 {
		t.Fatalf("without the excuse the row is late: %v", late)
	}
	ex := []Down{{From: at(15, 22, 50), To: at(15, 23, 35).Add(5*time.Minute + LateTolerance), Why: "nettime wrong"}}
	late, nc := Late(rows, nil, ex, from, to, now)
	if len(late) != 0 || len(nc) != 1 || !strings.Contains(nc[0], "nettime wrong") {
		t.Fatalf("late %v, not checked %v", late, nc)
	}
}

// TestReadTimings reads rows from a real product database and converts their times.
func TestReadTimings(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	ist := buildinfo.IST()
	now := time.Date(2026, 12, 9, 23, 2, 0, 0, ist)
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: home, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	nb := now.Add(29 * time.Minute)
	if err := db.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "retry", ScheduledFor: now, NotBefore: &nb, Status: "QUEUED", AppVersion: "t"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	rows, err := ReadTimings(ctx, home, now, func(p time.Time) (time.Time, bool) { return p.Add(-time.Hour), true })
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %v", rows, err)
	}
	if r := rows[0]; !r.Heavy || !r.OK || !r.Due.Equal(nb.Add(-time.Hour)) || !r.Started.IsZero() {
		t.Fatalf("row %+v", r)
	}
}
