//go:build sim

// Package labdb reads the lab program's own timers and work from its database, for the time-lapse (H1,
// docs/reviews/2026-12-04_stage1_fixplan_review.md). It opens the database read-only through the product's
// store package and uses only its existing queries and the product's own rules and constants (notify,
// sched), so the harness carries no SQL and no copy of a product rule. Each Read opens and closes the
// database: the harness never holds a handle that could stand in the program's way.
package labdb

import (
	"context"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/sim/timelapse"
	"aam/internal/store"
)

// Snapshot is what the program's database says now. Times are program times.
type Snapshot struct {
	// Running are the ids of RUNNING rows.
	Running []int64
	// Runnable is the id of the row the runner takes next (QUEUED, not_before passed or none), 0 when none.
	Runnable int64
	// Timers are the program's own future actions: retry not_before, the night window's end of a waiting row,
	// held-mail release, mail resend after a failed attempt, critical reminder.
	Timers []timelapse.Timer
	// Due are mail actions whose time has come and that the program has not taken yet (a held mail not yet
	// released, a resend or reminder not yet tried). The program takes them at its next light-worker loop or
	// tick, which a skip would move to a later point: they count as working.
	Due []timelapse.Timer
}

// Jobs returns the names of every job in the program's job table (sched.Jobs), once each.
func Jobs() []string {
	seen := map[string]bool{}
	var out []string
	for _, j := range sched.Jobs() {
		if !seen[j.Job] {
			seen[j.Job] = true
			out = append(out, j.Job)
		}
	}
	return out
}

// Read opens the database under home read-only and reads the snapshot at the program's time now.
func Read(ctx context.Context, home string, now time.Time) (Snapshot, error) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: home, Now: func() time.Time { return now }})
	if err != nil {
		return Snapshot{}, err
	}
	defer db.Close()
	return read(ctx, db, now)
}

func read(ctx context.Context, db *store.DB, now time.Time) (Snapshot, error) {
	var s Snapshot
	running, err := db.Running(ctx)
	if err != nil {
		return s, err
	}
	for _, r := range running {
		s.Running = append(s.Running, r.ID)
	}
	next, err := db.NextRunnable(ctx, Jobs(), now)
	if err != nil {
		return s, err
	}
	if next != nil {
		s.Runnable = next.ID
	}
	// Waiting rows: a retry's not_before (runner/terminal.go, sweep.go, a clock pause's recheck) and the
	// deadline that closes a row still QUEUED (the 06:00 stop).
	rows, err := db.ListRuns(ctx, store.RunFilter{Limit: 200})
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		if r.Status != "QUEUED" {
			continue
		}
		what := r.Job + " " + r.Target
		if r.NotBefore != nil && r.NotBefore.After(now) {
			s.Timers = append(s.Timers, timelapse.Timer{At: *r.NotBefore, What: what + " not_before"})
		}
		// A passed deadline stays a timer while the row is still QUEUED: the program closes the row at its first
		// tick after the deadline, and the observed window holds until that tick (a retry due after 06:00).
		if r.DeadlineAt != nil {
			s.Timers = append(s.Timers, timelapse.Timer{At: *r.DeadlineAt, What: what + " deadline"})
		}
	}
	// Mail (notify.Flush, flushResolved, ReleaseDueHolds; sched.reportOffFaults).
	open, err := db.OpenIncidents(ctx, nil)
	if err != nil {
		return s, err
	}
	for _, inc := range open {
		if inc.HeldUntil != nil {
			// HeldExpired releases strictly after held_until.
			s.add(now, inc.HeldUntil.Add(time.Second), "held mail "+inc.Key+" released")
			continue
		}
		if !faults.Mailed(inc.FaultCode) {
			continue
		}
		if inc.FirstMailedAt == nil {
			last, err := db.LastNotificationFor(ctx, inc.Key)
			if err != nil {
				return s, err
			}
			if last != nil {
				s.add(now, last.CreatedAt.Add(notify.MailResendAfter), "mail "+inc.Key+" resent")
			} else {
				s.add(now, inc.OpenedAt, "mail "+inc.Key+" first")
			}
			continue
		}
		if inc.LastSentAt == nil {
			continue
		}
		at, ok := notify.NextRepeatAt(inc.Class, inc.Kind, inc.Critical, *inc.FirstMailedAt, *inc.LastSentAt, inc.Sends)
		if !ok {
			continue
		}
		last, err := db.LastSendAttemptFor(ctx, inc.Key)
		if err != nil {
			return s, err
		}
		if last != nil && last.Outcome != string(mail.SENT) && last.CreatedAt.After(*inc.LastSentAt) {
			s.add(now, last.CreatedAt.Add(notify.MailResendAfter), "reminder "+inc.Key+" resent")
		} else {
			s.add(now, at, "reminder "+inc.Key)
		}
	}
	closed, err := db.ClosedWithoutResolved(ctx, now.Add(-8*24*time.Hour))
	if err != nil {
		return s, err
	}
	for _, inc := range closed {
		// The closes that never mean a RESOLVED mail (notify.flushResolved).
		if inc.ClosedAt == nil || !faults.Mailed(inc.FaultCode) || (inc.CloseNote != nil && (*inc.CloseNote == "dest_off_approved" || *inc.CloseNote == "install_check_ok")) {
			continue
		}
		last, err := db.LastSendAttemptFor(ctx, inc.Key)
		if err != nil {
			return s, err
		}
		switch {
		case last == nil || last.CreatedAt.Before(*inc.ClosedAt):
			s.add(now, *inc.ClosedAt, "RESOLVED mail "+inc.Key)
		case last.Outcome != string(mail.SENT):
			s.add(now, last.CreatedAt.Add(notify.MailResendAfter), "RESOLVED mail "+inc.Key+" resent")
		}
	}
	for _, target := range []string{"cloud", "nas"} {
		cur, had, err := db.GetDestModeSince(ctx, target)
		if err != nil {
			return s, err
		}
		if had && !cur.FaultsReported && cur.ReportTriedAt != nil {
			s.add(now, cur.ReportTriedAt.Add(notify.MailResendAfter), "switched-off report "+target+" resent")
		}
	}
	return s, nil
}

// add keeps a mail timer: still to come (Timers) or come and not yet acted on (Due).
func (s *Snapshot) add(now, at time.Time, what string) {
	if at.After(now) {
		s.Timers = append(s.Timers, timelapse.Timer{At: at, What: what})
	} else {
		s.Due = append(s.Due, timelapse.Timer{At: at, What: what})
	}
}
