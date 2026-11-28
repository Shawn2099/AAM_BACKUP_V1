package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s6.2 step 3-4, s6.7, s6.12, s13
// (NTF-018..022). Written from the spec, not from the implementation.

import (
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

// NTF-021: NextRepeatAt per class/kind and decision cadence k = 1..6.
// Spec: ACTION run_failed/audit/service/crash_loop/stale/clock/blocked... rules, 03 s7.3 and 14 s6.7.
func TestNTF021_NextRepeatAt(t *testing.T) {
	first := time.Date(2026, time.November, 1, 8, 0, 0, 0, time.UTC)
	last := first.Add(3 * time.Hour)
	const day = 24 * time.Hour

	// FailureRepeat cadence (spec 12 h).
	for _, class := range []string{"run_failed", "audit", "service", "crash_loop", "stale", "clock"} {
		got, ok := notify.NextRepeatAt(class, "ACTION", false, first, last, 1)
		if !ok || !got.Equal(last.Add(12*time.Hour)) {
			t.Errorf("NextRepeatAt(%s, ACTION) = (%v, %v), want (lastSent + 12h, true)", class, got, ok)
		}
	}

	// WARNING never repeats.
	if _, ok := notify.NextRepeatAt("run_failed", "WARNING", false, first, last, 1); ok {
		t.Errorf("NextRepeatAt(run_failed, WARNING) repeats; spec says never")
	}
	if _, ok := notify.NextRepeatAt("audit", "WARNING", false, first, last, 1); ok {
		t.Errorf("NextRepeatAt(audit, WARNING) repeats; spec says never")
	}

	// Never-repeating classes.
	for _, class := range []string{"final", "retired_changed", "shutdown", "system", "mail"} {
		if _, ok := notify.NextRepeatAt(class, "ACTION", false, first, last, 1); ok {
			t.Errorf("NextRepeatAt(%s) repeats; spec says never", class)
		}
	}

	// Decision cadence: reminder k (k = sends) due at firstMailed + d_k:
	// d_1 = 1 d, d_2 = 3 d, d_3 = 7 d, d_k = 7 d + (k-3)*7 d for k >= 4.
	want := map[int]time.Duration{1: 1 * day, 2: 3 * day, 3: 7 * day, 4: 14 * day, 5: 21 * day, 6: 28 * day}
	for k := 1; k <= 6; k++ {
		got, ok := notify.NextRepeatAt("blocked", "ACTION", false, first, last, k)
		if !ok {
			t.Errorf("blocked k=%d: no repeat, want first-mailed + %v", k, want[k])
			continue
		}
		if !got.Equal(first.Add(want[k])) {
			t.Errorf("blocked k=%d: repeat at %v, want firstMailed + %v = %v", k, got, want[k], first.Add(want[k]))
		}
	}
}

// NTF-022: Flush sends the repeat at the boundary. Repeat due at lastSent + FailureRepeat (12 h):
// none at due - 1 s, one threaded mail at due.
func TestNTF022_FlushRepeatBoundaryThreaded(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	run := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.LastSentAt == nil || inc.RootMessageID == nil {
		t.Fatalf("incident not mailed: %+v", inc)
	}
	due := inc.LastSentAt.Add(12 * time.Hour)

	ntfSetClock(rig, due.Add(-time.Second))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("Flush at due-1s: %d mails, want 1 (no repeat yet)", got)
	}

	ntfSetClock(rig, due)
	ntfMustFlush(t, rig)
	mails := rig.Sink.Mails()
	if len(mails) != 2 {
		t.Fatalf("Flush at due: %d mails, want 2 (one repeat)", len(mails))
	}
	if got := mails[1].Headers.Get("In-Reply-To"); got == "" || got != *inc.RootMessageID {
		t.Errorf("repeat In-Reply-To = %q, want root message id %q", got, *inc.RootMessageID)
	}
	if mails[1].Subject != mails[0].Subject {
		t.Errorf("repeat subject %q differs from original %q (spec: repeat subject = original)", mails[1].Subject, mails[0].Subject)
	}
}
