package notify_test

// C1 (DECISIONS; PRD MAIL-2; ARCHITECTURE s14): warnings show on the dashboard only, with no mail. A2: a failed
// reminder of a mailed critical incident waits MailResendAfter before the next try.

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
	"aam/internal/store"
)

func ntfKeyRows(rows []store.Notification, key string) int {
	n := 0
	for _, r := range rows {
		if r.IncidentKey != nil && *r.IncidentKey == key {
			n++
		}
	}
	return n
}

// The warning outcomes of run rows are recorded as open incidents (dashboard colour, reports) with no mail, no
// hold and no notification row; Flush never mails them later, and the good row that closes them sends no
// resolve mail.
func TestC1_WarningRunRowsDashboardOnly(t *testing.T) {
	cases := []struct {
		name   string
		status string
		reason string
		code   string
		job    string
		key    string
		closes bool // a SUCCESS backup row of the same target and year closes it
	}{
		{"partial errors", "PARTIAL", "errors", "", "backup", notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN02, ""), true},
		{"missed budget", "MISSED", "budget", faults.CodeRUN03, "backup", notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN03, ""), true},
		{"missed gap", "MISSED", "gap", faults.CodeRUN06, "backup", notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN06, ""), true},
		{"audit incomplete", "AUDIT_INCOMPLETE", "", faults.CodeAUD02, "weekly_audit", notify.IncidentKey("audit", "cloud", "FY26-27", faults.CodeAUD02, ""), false},
		{"clock not checked", "FAILED", "fault", faults.CodeCLK02, "weekly_audit", notify.IncidentKey("clock", "", "", faults.CodeCLK02, ""), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
			opts := []runOpt{ntfJob(c.job), ntfReason(c.reason)}
			if c.code != "" {
				opts = append(opts, ntfCode(c.code))
			}
			if c.reason == "" {
				opts = []runOpt{ntfJob(c.job), ntfCode(c.code)}
			}
			newer := ntfRun(t, rig.Env, "QUEUED", ntfTrigger("scheduled"))
			row := ntfRun(t, rig.Env, c.status, opts...)
			ntfMustOnRunEnd(t, rig, row, notify.RunEndInfo{Followup: &newer})

			inc := ntfIncident(t, rig.Env, c.key)
			if inc == nil || inc.ClosedAt != nil {
				t.Fatalf("incident %s not recorded: %+v", c.key, inc)
			}
			if inc.HeldUntil != nil || inc.FirstMailedAt != nil {
				t.Fatalf("dashboard-only incident held or mailed: %+v", inc)
			}

			rig.Env.Clock.Advance(3 * time.Hour)
			ntfMustFlush(t, rig)
			rig.Env.Clock.Advance(8 * 24 * time.Hour)
			ntfMustFlush(t, rig)
			if c.closes {
				good := ntfFinish(t, rig.Env, newer, "SUCCESS", "", nil)
				ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
				if inc := ntfIncident(t, rig.Env, c.key); inc == nil || inc.ClosedAt == nil {
					t.Fatalf("good row did not close %s: %+v", c.key, inc)
				}
			}
			if got := len(rig.Sink.Mails()); got != 0 {
				t.Fatalf("%d mails for a dashboard-only warning: %v", got, mailSubjects(rig.Sink.Mails()))
			}
			if n := ntfKeyRows(ntfNotifications(t, rig.Env), c.key); n != 0 {
				t.Fatalf("%d notification rows for a dashboard-only incident", n)
			}
		})
	}
}

// AAM-NAS-06 (NAS not confirmed off) is raised outside a run row: recorded, never mailed, closed silently.
func TestC1_NAS06RaiseDashboardOnly(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	ctx := context.Background()
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeNAS06, Target: "nas"}); err != nil {
		t.Fatal(err)
	}
	if err := rig.N.RaiseAndMail(ctx, notify.Event{Code: faults.CodeNAS06, Target: "nas"}); err != nil {
		t.Fatalf("RaiseAndMail of a dashboard-only code must not report ErrNotSent: %v", err)
	}
	key := notify.IncidentKey("shutdown", "nas", "", faults.CodeNAS06, "")
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt != nil {
		t.Fatalf("NAS-06 incident not open: %+v", inc)
	}
	rig.Env.Clock.Advance(time.Hour)
	ntfMustFlush(t, rig)
	if err := rig.N.CloseKey(ctx, key, "shutdown_ok"); err != nil {
		t.Fatal(err)
	}
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("NAS-06 mailed %d times", got)
	}
}

// An open warning incident that was mailed before C1 (an upgraded database) gets no reminder and no resolve
// mail.
func TestC1_PreC1MailedWarningNoResolve(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	ctx := context.Background()
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN02, "")
	mailed := rig.Env.Clock.Now().Add(-time.Hour)
	if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.PutIncident(ctx, store.Incident{
			Key: key, Class: "run_failed", Kind: "WARNING", FaultCode: faults.CodeRUN02, Target: "cloud", FY: "FY26-27",
			Job: "backup", OpenedAt: mailed, FirstMailedAt: &mailed, LastSentAt: &mailed, Sends: 1, DetailJSON: "{}",
		})
	}); err != nil {
		t.Fatal(err)
	}
	ntfMustFlush(t, rig)
	good := ntfRun(t, rig.Env, "SUCCESS")
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt == nil {
		t.Fatalf("not closed: %+v", inc)
	}
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("pre-C1 warning got %d mails: %v", got, mailSubjects(rig.Sink.Mails()))
	}
}

// The codes a decision mails explicitly stay mailed: AAM-CLK-03 (P188), AAM-RUN-01 (P190, raised only at 3
// nights), AAM-NAM-01 (P184), AAM-FY-05 (P78, P196).
func TestC1_ExplicitlyMailedCodesStillMail(t *testing.T) {
	for _, ev := range []notify.Event{
		{Code: faults.CodeCLK03},
		{Code: faults.CodeRUN01, Target: "cloud", FY: "FY26-27"},
		{Code: faults.CodeNAM01, FY: "FY26-27"},
		{Code: faults.CodeFY05, FY: "FY26-27"},
	} {
		rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
		if err := rig.N.Raise(context.Background(), ev); err != nil {
			t.Fatal(err)
		}
		if got := len(rig.Sink.Mails()); got != 1 {
			t.Errorf("%s: %d mails, want 1", ev.Code, got)
		}
	}
}

// A2: the 7-day reminder of a mailed critical incident fails. It is not tried again on every flush: the next
// try is MailResendAfter (30 min) after the failed attempt; once sent, the next reminder is 7 days later.
func TestA2_FailedCriticalReminderCooldown(t *testing.T) {
	var fail atomic.Bool
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, failSend: &fail})
	ctx := context.Background()
	ev := notify.Event{Code: faults.CodeLCK01, Target: "cloud", FY: "FY26-27", Vars: map[string]string{"count": "1"}}
	if err := rig.N.Raise(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("first mail: %d mails", got)
	}
	attempts := func() int32 { return atomic.LoadInt32(rig.Sends) }

	fail.Store(true)
	rig.Env.Clock.Advance(notify.CriticalReminder + time.Minute)
	ntfMustFlush(t, rig)
	if got := attempts(); got != 2 {
		t.Fatalf("reminder due: %d send attempts, want 2", got)
	}
	// One minute later: still cooling down, no attempt (before A2 every flush tried again).
	rig.Env.Clock.Advance(time.Minute)
	ntfMustFlush(t, rig)
	rig.Env.Clock.Advance(20 * time.Minute)
	ntfMustFlush(t, rig)
	if got := attempts(); got != 2 {
		t.Fatalf("inside the cooldown: %d send attempts, want 2", got)
	}
	// A re-raise writes a SUPPRESSED row; it does not restart the cooldown.
	if err := rig.N.Raise(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if n := ntfCountOutcome(ntfNotifications(t, rig.Env), "SUPPRESSED"); n != 1 {
		t.Fatalf("SUPPRESSED rows = %d, want 1", n)
	}
	rig.Env.Clock.Advance(10 * time.Minute) // 31 min after the failed attempt
	ntfMustFlush(t, rig)
	if got := attempts(); got != 3 {
		t.Fatalf("after the cooldown: %d send attempts, want 3", got)
	}
	fail.Store(false)
	rig.Env.Clock.Advance(5 * time.Minute)
	ntfMustFlush(t, rig)
	if got := attempts(); got != 3 {
		t.Fatalf("second cooldown: %d send attempts, want 3", got)
	}
	rig.Env.Clock.Advance(notify.MailResendAfter)
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("reminder after the cooldown: %d mails, want 2", got)
	}
	rig.Env.Clock.Advance(24 * time.Hour)
	ntfMustFlush(t, rig)
	if got := attempts(); got != 4 {
		t.Fatalf("after the sent reminder: %d send attempts, want 4", got)
	}
	rig.Env.Clock.Advance(notify.CriticalReminder)
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 3 {
		t.Fatalf("next reminder 7 days later: %d mails, want 3", got)
	}
}
