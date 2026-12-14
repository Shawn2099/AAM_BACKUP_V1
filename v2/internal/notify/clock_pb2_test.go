package notify_test

// PB2 (review 2026-12-04_stage1_fixplan_review.md s4): stamps written while the clock was ahead must not hold
// back mail once the clock is corrected (TIME-5), and while the clock is behind (an open clock episode, or a
// clock behind the saved last good time) nothing may be retried every minute (P231). Each test drives the real
// Notifier on a real database; the clock state is settings clock_state as core/clockwatch writes it.

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/schedule"
	"aam/internal/notify"
	"aam/internal/store"
)

var pb2True = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC) // the true time after the correction

func pb2SetClockState(t *testing.T, rig *ntfRig, st schedule.ClockState) {
	t.Helper()
	bs, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.Env.DB.SetSetting(context.Background(), store.KeyClockState, string(bs)); err != nil {
		t.Fatal(err)
	}
}

// pb2Attempts counts the send attempts (any outcome but SUPPRESSED and HELD) recorded for key.
func pb2Attempts(t *testing.T, rig *ntfRig, key string) int {
	t.Helper()
	n := 0
	for _, r := range ntfNotifications(t, rig.Env) {
		if r.IncidentKey != nil && *r.IncidentKey == key && r.Outcome != "SUPPRESSED" && r.Outcome != "HELD" {
			n++
		}
	}
	return n
}

// pb2FlushEveryMinute flushes once a minute for d.
func pb2FlushEveryMinute(t *testing.T, rig *ntfRig, d time.Duration) {
	t.Helper()
	for end := rig.Env.Clock.Now().Add(d); rig.Env.Clock.Now().Before(end); rig.Env.Clock.Advance(time.Minute) {
		ntfMustFlush(t, rig)
	}
}

// A first mail that failed while the clock was 30 days ahead is resent once the clock is corrected, not after
// the future date (Flush: MailResendAfter from the failed attempt).
func TestPB2FirstMailFailedUnderForwardClockIsResent(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})

	fail.Store(true)
	ntfSetClock(rig, pb2True.AddDate(0, 0, 30))
	if err := rig.N.Raise(context.Background(), notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	fail.Store(false)
	ntfSetClock(rig, pb2True)
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: pb2True.Add(-time.Minute)})

	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("after the correction: %d mails, want 1 (the first mail, not held back by the future attempt)", got)
	}
}

// A critical incident last mailed under a clock 30 days ahead gets its reminder after the correction (P164),
// not 37 days later; one reminder, then the normal 7-day cycle. A reminder that fails is retried every 30
// minutes, never every minute.
func TestPB2CriticalReminderAfterForwardJump(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})
	key := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")

	ntfSetClock(rig, pb2True.AddDate(0, 0, 30))
	if err := rig.N.Raise(context.Background(), notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("first mail: %d mails, want 1", got)
	}
	ntfSetClock(rig, pb2True)
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: pb2True.Add(-time.Minute)})

	// The reminder fails: one attempt per 30 minutes at most.
	fail.Store(true)
	before := pb2Attempts(t, rig, key)
	pb2FlushEveryMinute(t, rig, 60*time.Minute)
	if got := pb2Attempts(t, rig, key) - before; got < 1 || got > 2 {
		t.Fatalf("reminder attempts in 60 one-minute flushes = %d, want 1 or 2 (MailResendAfter)", got)
	}
	fail.Store(false)
	rig.Env.Clock.Advance(notify.MailResendAfter)
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("after the correction: %d mails, want 2 (one reminder, not held for weeks)", got)
	}
	pb2FlushEveryMinute(t, rig, 10*time.Minute)
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("flushes after the reminder: %d mails, want 2 (no second reminder)", got)
	}
	inc := ntfIncident(t, rig.Env, key)
	ntfSetClock(rig, inc.LastSentAt.Add(notify.CriticalReminder))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 3 {
		t.Fatalf("7 days after the reminder: %d mails, want 3", got)
	}
}

// A held incident whose held_until was written 30 days ahead is released once the clock is corrected.
func TestPB2HeldUntilFutureReleased(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")
	ntfSetClock(rig, pb2True)
	held := pb2True.AddDate(0, 0, 30)
	ctx := context.Background()
	if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.PutIncident(ctx, store.Incident{Key: key, Class: "run_failed", Kind: "ACTION", FaultCode: faults.CodeCLD01,
			Target: "cloud", FY: "FY26-27", Job: "backup", OpenedAt: held.Add(-2 * time.Hour), HeldUntil: &held, DetailJSON: "{}"})
	}); err != nil {
		t.Fatal(err)
	}
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: pb2True.Add(-time.Minute)})
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("held incident after the correction: %d mails, want 1 (released, not held for 30 days)", got)
	}
}

// A legitimate hold is up to RetryAfter + FollowupGrace (2 h 30 min) ahead when it is made: under a right clock
// the PB2 tolerance must not release it early. Flushes during the hold send nothing; the hold ends as before.
func TestPB2FreshHoldNotReleasedEarly(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	ntfSetClock(rig, pb2True)
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: pb2True.Add(-time.Minute)})
	run := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	fu := ntfRetryRow(t, rig.Env, "transport", pb2True.Add(notify.RetryAfter))
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{Followup: &fu})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.HeldUntil == nil {
		t.Fatalf("incident not held: %+v", inc)
	}
	for i := 0; i < 5; i++ {
		rig.Env.Clock.Advance(time.Minute)
		if _, err := rig.N.ReleaseDueHolds(context.Background(), rig.Env.Clock.Now()); err != nil {
			t.Fatal(err)
		}
		ntfMustFlush(t, rig)
	}
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("a fresh hold was released early: %d mails", got)
	}
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.HeldUntil == nil {
		t.Fatalf("hold cleared early: %+v", inc)
	}
}

// The hold limit: the longest legitimate hold is inside it, a hold written 30 days ahead is beyond it.
func TestPB2HeldFutureLimit(t *testing.T) {
	now := pb2True
	longest := notify.HeldUntil(store.Run{EnqueuedAt: now, NotBefore: func() *time.Time { t := now.Add(notify.RetryAfter); return &t }()})
	for name, tc := range map[string]struct {
		held   time.Time
		beyond bool
	}{
		"longest legitimate hold":      {held: longest, beyond: false},
		"legitimate hold + 1 h":        {held: longest.Add(schedule.FutureTolerance), beyond: false},
		"just beyond":                  {held: longest.Add(schedule.FutureTolerance + time.Second), beyond: true},
		"written 30 days ahead":        {held: now.AddDate(0, 0, 30), beyond: true},
		"follow-up without not_before": {held: notify.HeldUntil(store.Run{EnqueuedAt: now}), beyond: false},
	} {
		if got := tc.held.After(notify.HeldFutureLimit(now)); got != tc.beyond {
			t.Errorf("%s: beyond limit = %v, want %v", name, got, tc.beyond)
		}
	}
}

// An incident closed under a clock 30 days ahead whose RESOLVED mail failed then: after the correction the
// RESOLVED mail goes once and is not repeated (closed_at is in the future, so the "sent after the close" check
// cannot use it).
func TestPB2ResolvedAfterForwardJumpSentOnce(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})
	key := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	ctx := context.Background()

	ntfSetClock(rig, pb2True.AddDate(0, 0, 30))
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if err := rig.N.CloseKey(ctx, key, "service_ok"); err != nil {
		t.Fatal(err)
	}
	fail.Store(false)
	ntfSetClock(rig, pb2True)
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: pb2True.Add(-time.Minute)})

	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("after the correction: %d mails, want 2 (first mail and RESOLVED)", got)
	}
	pb2FlushEveryMinute(t, rig, 3*time.Hour)
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("3 hours of flushes: %d mails, want 2 (RESOLVED once)", got)
	}
	// Past closed_at: the sent RESOLVED mail must stay the end of it, also in the hour before closed_at is
	// reached (review C3: 63 mails without the fix).
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil {
		t.Fatalf("incident not closed: %+v", inc)
	}
	ntfSetClock(rig, inc.ClosedAt.Add(-2*time.Hour))
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: rig.Env.Clock.Now().Add(-time.Minute)})
	pb2FlushEveryMinute(t, rig, 4*time.Hour)
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("flushes up to and past closed_at: %d mails, want 2", got)
	}
}

// Existing loop at head (review s4 "hidden breakage"): an incident closed with its RESOLVED mail unsent, then
// the clock goes back. Every attempt is dated before closed_at, so without the episode rule the RESOLVED mail
// is retried every minute while it fails. During an episode Flush sends first mails only.
func TestPB2ResolvedNotRetriedEveryMinuteDuringBackwardEpisode(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})
	key := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	ctx := context.Background()

	ntfSetClock(rig, pb2True.Add(-time.Hour))
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	// Closed with no RESOLVED attempt recorded (a closer that had no settings: sendIncident returns before it
	// records anything), so the newest attempt is the first mail, dated before closed_at.
	if ok, err := rig.Env.DB.CloseOpenIncident(ctx, key, pb2True, "service_ok"); err != nil || !ok {
		t.Fatalf("close: %v %v", ok, err)
	}
	fail.Store(true)
	back := pb2True.AddDate(0, 0, -2)
	ntfSetClock(rig, back)
	pb2SetClockState(t, rig, schedule.ClockState{LastGood: pb2True,
		Episode: schedule.ClockEpisode{Open: true, Since: back, Reason: schedule.ReasonBehindLastGood, Mailed: true}})

	before := pb2Attempts(t, rig, key)
	pb2FlushEveryMinute(t, rig, 30*time.Minute)
	if got := pb2Attempts(t, rig, key) - before; got != 0 {
		t.Fatalf("RESOLVED attempts during the episode = %d, want 0 (first mails only)", got)
	}
}

// Boot with the clock 7 years back (dead CMOS), before the first clock check has opened the episode: the
// saved last good time is ahead, so no tolerance applies and an open critical incident with true stamps gets
// no reminder attempts. With the episode open, the same. A first mail still goes out (the clock mail must).
func TestPB2BackwardClockNoReminderLoop(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})
	key := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	ctx := context.Background()

	ntfSetClock(rig, pb2True)
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	back := pb2True.AddDate(-7, 0, 0)
	for name, st := range map[string]schedule.ClockState{
		"episode not open yet": {LastGood: pb2True},
		"episode open": {LastGood: pb2True,
			Episode: schedule.ClockEpisode{Open: true, Since: back, Reason: schedule.ReasonBehindLastGood, Mailed: true}},
	} {
		ntfSetClock(rig, back)
		pb2SetClockState(t, rig, st)
		before := pb2Attempts(t, rig, key)
		pb2FlushEveryMinute(t, rig, 30*time.Minute)
		if got := pb2Attempts(t, rig, key) - before; got != 0 {
			t.Fatalf("%s: reminder attempts = %d, want 0", name, got)
		}
	}

	// A first mail during the episode is still sent (and retried at the normal pace).
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeCLK03, Vars: map[string]string{"skew": "far off"}}); err != nil {
		t.Fatal(err)
	}
	clk := notify.IncidentKey("clock", "", "", faults.CodeCLK03, "")
	pb2FlushEveryMinute(t, rig, 59*time.Minute)
	if got := pb2Attempts(t, rig, clk); got < 2 || got > 3 {
		t.Fatalf("clock mail attempts in an hour = %d, want 2 or 3 (raise, then every 30 min)", got)
	}
	fail.Store(false)
	rig.Env.Clock.Advance(notify.MailResendAfter)
	ntfMustFlush(t, rig)
	if inc := ntfIncident(t, rig.Env, clk); inc == nil || inc.FirstMailedAt == nil {
		t.Fatalf("clock mail during the episode not sent: %+v", inc)
	}
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.Sends != 1 {
		t.Fatalf("the critical incident with true stamps = %+v, want 1 send (no reminder under the wrong clock)", inc)
	}
}

// C1: the clock alert's own 7-day reminder goes out during its open episode; failed sends are tried at most
// once per MailResendAfter; another critical alert gets no reminder.
func TestPB2ClockReminderDuringEpisode(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})
	ctx := context.Background()
	other := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	clk := notify.IncidentKey("clock", "", "", faults.CodeCLK03, "")

	ntfSetClock(rig, pb2True)
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	back := pb2True.AddDate(0, 0, -2)
	ntfSetClock(rig, back)
	st := schedule.ClockState{LastGood: pb2True,
		Episode: schedule.ClockEpisode{Open: true, Since: back, Reason: schedule.ReasonBehindLastGood, Mailed: true}}
	pb2SetClockState(t, rig, st)
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeCLK03, Vars: map[string]string{"skew": "far off"}}); err != nil {
		t.Fatal(err)
	}
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("first mails: %d, want 2", got)
	}
	// The clock keeps running behind; 7 days later the clock alert reminds once, the other alert not.
	ntfSetClock(rig, back.AddDate(0, 0, 7).Add(time.Minute))
	ntfMustFlush(t, rig)
	pb2FlushEveryMinute(t, rig, 10*time.Minute)
	if got := ntfIncident(t, rig.Env, clk).Sends; got != 2 {
		t.Fatalf("clock alert sends after 7 days = %d, want 2 (one reminder)", got)
	}
	if got := ntfIncident(t, rig.Env, other).Sends; got != 1 {
		t.Fatalf("other alert sends = %d, want 1 (no reminder during the episode)", got)
	}

	// Another 7 days with failing sends: at most one attempt per 30 minutes.
	ntfSetClock(rig, rig.Env.Clock.Now().AddDate(0, 0, 7))
	fail.Store(true)
	before := pb2Attempts(t, rig, clk)
	pb2FlushEveryMinute(t, rig, 60*time.Minute)
	if got := pb2Attempts(t, rig, clk) - before; got < 1 || got > 2 {
		t.Fatalf("failing reminder attempts in an hour = %d, want 1 or 2", got)
	}
	if got := pb2Attempts(t, rig, other); got != 1 {
		t.Fatalf("other alert attempts = %d, want 1", got)
	}
}
