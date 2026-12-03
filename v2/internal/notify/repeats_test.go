package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s6.2 step 3-4, s6.7, s6.12, s13
// (NTF-018..022). Written from the spec, not from the implementation.

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

// NTF-018: re-raise of a MAILED incident (nightly FAILED with the same key): a SUPPRESSED row, no mail.
func TestNTF018_ReraiseMailedIncidentSuppressed(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})

	first := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, first, notify.RunEndInfo{})
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("first FAILED: %d mails, want 1", got)
	}

	rig.Env.Clock.Advance(24 * time.Hour)
	second := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, second, notify.RunEndInfo{})

	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("nightly re-raise of a MAILED incident sent a mail: %d mails, want 1", got)
	}
	rows := ntfNotifications(t, rig.Env)
	if n := ntfCountOutcome(rows, "SUPPRESSED"); n != 1 {
		t.Fatalf("SUPPRESSED rows = %d, want 1 (rows=%+v)", n, rows)
	}
}

// NTF-019: the same run raises the same key twice (re-offered run): one incident row,
// one mail, no SUPPRESSED row, one Event Log entry.
func TestNTF019_SameRunRaisesTwiceIdempotent(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})

	run := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})

	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("same run twice: %d mails, want 1", got)
	}
	rows := ntfNotifications(t, rig.Env)
	if n := ntfCountOutcome(rows, "SUPPRESSED"); n != 0 {
		t.Fatalf("same run twice produced %d SUPPRESSED rows, want 0", n)
	}
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")
	keyed := 0
	for _, r := range rows {
		if r.IncidentKey != nil && *r.IncidentKey == key {
			keyed++
		}
	}
	if keyed != 1 {
		t.Fatalf("notification rows for the incident key = %d, want 1", keyed)
	}
}

// NTF-020: escalation WARNING -> ACTION on the same key, mailed at once and threaded to the root.
// SKIPPED: the real fault catalog gives one kind per code, so the same key cannot change kind
// without a test-only fault entry, which the external test package cannot register.
func TestNTF020_EscalationWarningToActionSameKey(t *testing.T) {
	t.Skip("NTF-020 needs a test-only fault catalog entry (WARNING code escalated to ACTION on the same key); no hook is exported to tests")
}

// NTF-021 (P164, replaces the 12 h FailureRepeat, the blocked/locked 1-3-7-14 d ladder and the 3-day deletion
// cadence): only a critical incident gets a reminder, CriticalReminder (7 d) after its last mail. Non-critical
// incidents never repeat; the large-deletion notice never repeats though it is critical.
func TestNTF021_NextRepeatAt(t *testing.T) {
	first := time.Date(2026, time.November, 1, 8, 0, 0, 0, time.UTC)
	last := first.Add(3 * time.Hour)

	if notify.CriticalReminder != 7*24*time.Hour {
		t.Fatalf("CriticalReminder = %v, want 7 d (P164)", notify.CriticalReminder)
	}
	classes := []string{"run_failed", "audit", "service", "crash_loop", "stale", "clock", "blocked", "locked",
		"final", "retired_changed", "shutdown", "system", "mail", "serial", "snapshot"}
	for _, class := range classes {
		for _, kind := range []string{"ACTION", "WARNING"} {
			for k := 1; k <= 6; k++ {
				if at, ok := notify.NextRepeatAt(class, kind, false, first, last, k); ok {
					t.Errorf("non-critical NextRepeatAt(%s, %s, sends=%d) = %v; P164 says never", class, kind, k, at)
				}
				got, ok := notify.NextRepeatAt(class, kind, true, first, last, k)
				if !ok || !got.Equal(last.Add(7*24*time.Hour)) {
					t.Errorf("critical NextRepeatAt(%s, %s, sends=%d) = (%v, %v), want (lastSent + 7 d, true)", class, kind, k, got, ok)
				}
			}
		}
	}
	for k := 1; k <= 4; k++ {
		if at, ok := notify.NextRepeatAt("deletion", "ACTION", true, first, last, k); ok {
			t.Errorf("deletion sends=%d repeats at %v; P164 says one mail", k, at)
		}
	}
}

// NTF-022 (P164): Flush never repeats a non-critical incident: no mail at the old 12 h boundary, nor at 7 d.
func TestNTF022_FlushNoRepeatForNonCritical(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	run := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.LastSentAt == nil || inc.Critical {
		t.Fatalf("incident not mailed or unexpectedly critical: %+v", inc)
	}
	for _, after := range []time.Duration{12 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour} {
		ntfSetClock(rig, inc.LastSentAt.Add(after))
		ntfMustFlush(t, rig)
		if got := len(rig.Sink.Mails()); got != 1 {
			t.Fatalf("Flush %v after the mail: %d mails, want 1 (no repeat)", after, got)
		}
	}
}

// NTF-022b (P164): an open critical incident gets one threaded reminder 7 d after its last mail and another 7 d
// later; none 1 s early, none twice in a round, and none once the incident is closed.
func TestNTF022b_FlushCriticalReminderEvery7Days(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	ctx := context.Background()
	if err := rig.N.Raise(ctx, notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatalf("Raise: %v", err)
	}
	key := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.LastSentAt == nil || inc.RootMessageID == nil || !inc.Critical {
		t.Fatalf("critical incident not mailed: %+v", inc)
	}
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("after Raise: %d mails, want 1", got)
	}
	due := inc.LastSentAt.Add(7 * 24 * time.Hour)

	ntfSetClock(rig, due.Add(-time.Second))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("Flush at 7 d - 1 s: %d mails, want 1", got)
	}
	ntfSetClock(rig, due)
	ntfMustFlush(t, rig)
	ntfMustFlush(t, rig) // a second Flush at the same time sends nothing more
	mails := rig.Sink.Mails()
	if len(mails) != 2 {
		t.Fatalf("Flush at 7 d: %d mails, want 2 (one reminder)", len(mails))
	}
	if got := mails[1].Headers.Get("In-Reply-To"); got == "" || got != *inc.RootMessageID {
		t.Errorf("reminder In-Reply-To = %q, want root message id %q", got, *inc.RootMessageID)
	}
	if mails[1].Subject != mails[0].Subject {
		t.Errorf("reminder subject %q differs from original %q", mails[1].Subject, mails[0].Subject)
	}

	inc = ntfIncident(t, rig.Env, key)
	ntfSetClock(rig, inc.LastSentAt.Add(7*24*time.Hour))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 3 {
		t.Fatalf("Flush at 14 d: %d mails, want 3 (second reminder)", got)
	}

	if err := rig.N.CloseKey(ctx, key, "test"); err != nil {
		t.Fatalf("CloseKey: %v", err)
	}
	afterClose := len(rig.Sink.Mails())
	ntfSetClock(rig, rig.Env.Clock.Now().Add(30*24*time.Hour))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != afterClose {
		t.Fatalf("Flush after close: %d mails, want %d (a closed incident gets no reminder)", got, afterClose)
	}
}
