//go:build sim

package labdb

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/notify"
	"aam/internal/sim/timelapse"
	"aam/internal/store"
)

// TestReadTimers builds a real product database (the store package, ModeCreate) with one row or incident per
// kind of program timer and checks that Read finds each one, read-only, at the product's own times.
func TestReadTimers(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	ist := buildinfo.IST()
	now := time.Date(2026, 12, 9, 23, 2, 0, 0, ist)
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: home, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	retryAt := now.Add(29 * time.Minute)
	deadline := time.Date(2026, 12, 10, 6, 0, 0, 0, ist)
	held := now.Add(2 * time.Hour)
	failedAt := now.Add(-5 * time.Minute)
	lastSent := now.Add(-6 * 24 * time.Hour)
	err = db.Write(ctx, func(tx *store.Tx) error {
		// A retry waiting for its not_before, inside the night window.
		if _, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "retry",
			ScheduledFor: now.Add(-2 * time.Minute), NotBefore: &retryAt, DeadlineAt: &deadline, Status: "QUEUED", AppVersion: "t"}); err != nil {
			return err
		}
		// A held mail.
		if err := tx.PutIncident(ctx, store.Incident{Key: "held", Class: "run", Kind: "FAILED", FaultCode: "AAM-NAS-01",
			Target: "nas", OpenedAt: now, HeldUntil: &held}); err != nil {
			return err
		}
		// A first mail that failed five minutes ago.
		if err := tx.PutIncident(ctx, store.Incident{Key: "unsent", Class: "run", Kind: "FAILED", FaultCode: "AAM-NAS-01",
			Target: "nas", OpenedAt: failedAt}); err != nil {
			return err
		}
		k := "unsent"
		if _, err := tx.InsertNotification(ctx, store.Notification{IncidentKey: &k, Kind: "FAILED", Audience: "office",
			Subject: "s", Outcome: "FAILED", CreatedAt: failedAt}); err != nil {
			return err
		}
		// A critical incident mailed six days ago: its reminder is due in a day.
		return tx.PutIncident(ctx, store.Incident{Key: "critical", Class: "run", Kind: "FAILED", Critical: true, FaultCode: "AAM-NAS-01",
			Target: "nas", OpenedAt: lastSent, FirstMailedAt: &lastSent, LastSentAt: &lastSent, Sends: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	// The program keeps its database open (WAL) while the harness reads: the writer stays open to the end.
	defer db.Close()

	s, err := Read(ctx, home, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Running) != 0 || s.Runnable != 0 {
		t.Fatalf("running %v runnable %d: the retry is not due yet", s.Running, s.Runnable)
	}
	want := map[string]time.Time{
		"not_before":    retryAt,
		"deadline":      deadline,
		"held mail":     held.Add(time.Second),
		"mail unsent":   failedAt.Add(notify.MailResendAfter),
		"reminder crit": lastSent.Add(notify.CriticalReminder),
	}
	got := map[string]time.Time{}
	for _, tm := range s.Timers {
		for k := range want {
			parts := strings.SplitN(k, " ", 2)
			if strings.Contains(tm.What, parts[0]) && (len(parts) == 1 || strings.Contains(tm.What, parts[1])) {
				got[k] = tm.At
			}
		}
	}
	for k, w := range want {
		if !got[k].Equal(w) {
			t.Errorf("%s: got %v, want %v (timers %+v)", k, got[k], w, s.Timers)
		}
	}

	// At the retry's not_before the row is runnable: the clock must not skip (working).
	s, err = Read(ctx, home, retryAt)
	if err != nil {
		t.Fatal(err)
	}
	if s.Runnable == 0 {
		t.Fatal("the retry is runnable at its not_before")
	}

	// Past the 06:00 deadline with the row still QUEUED, the deadline stays a timer: the program closes the row
	// at its first tick after it, and the observed window must hold until then.
	s2, err := Read(ctx, home, deadline.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tm := range s2.Timers {
		found = found || (strings.Contains(tm.What, "deadline") && tm.At.Equal(deadline))
	}
	if !found {
		t.Fatalf("passed deadline of a QUEUED row dropped: %+v", s2.Timers)
	}

	// The timers become lab points (program clock true here): the retry's point is at 23:31.
	pts := timelapse.TimerPoints(s.Timers, now, now.Add(8*time.Hour), 0)
	sort.Slice(pts, func(i, j int) bool { return pts[i].At.Before(pts[j].At) })
	if len(pts) == 0 || pts[0].At.Before(retryAt) {
		t.Fatalf("points %+v", pts)
	}
}

func TestJobsFromTable(t *testing.T) {
	j := strings.Join(Jobs(), ",")
	for _, w := range []string{"backup", "weekly_audit", "maintenance", "weekly_report", "monthly_report"} {
		if !strings.Contains(j, w) {
			t.Errorf("jobs %s: %s missing", j, w)
		}
	}
}
