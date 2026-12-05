package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s5, s6.1, s6.2, s6.4, s6.5, s13
// (NTF-008..014). Written from the spec, not from the implementation.

import (
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

// NTF-008: a FAILED row with a retry row that later succeeds. No mail at any point,
// the incident is HELD while the retry is pending, then closed by good_run (no RESOLVED,
// because it was never mailed).
func TestNTF008_BlipHealedByRetryNoMail(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	nb := rig.Env.Clock.Now()
	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	retry := ntfRetryRow(t, rig.Env, "transport", nb)
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{Followup: &retry})

	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("held incident mailed at once: %d mails", got)
	}
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.HeldUntil == nil || inc.FirstMailedAt != nil {
		t.Fatalf("incident should be HELD and unmailed, got %+v", inc)
	}
	if inc.FollowupRunID == nil || *inc.FollowupRunID != retry.ID {
		t.Fatalf("FollowupRunID = %v, want %d", inc.FollowupRunID, retry.ID)
	}

	good := ntfFinish(t, rig.Env, retry, "SUCCESS", "", nil)
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})

	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("after healed retry: %d mails, want 0 (never mailed, so no RESOLVED)", got)
	}
	inc = ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil || inc.CloseNote == nil || *inc.CloseNote != "good_run" {
		t.Fatalf("incident after good retry = %+v, want closed with note good_run", inc)
	}
}

// NTF-009: the retry fails again with the same key. Exactly one mail after the retry ends.
func TestNTF009_RetryFailsSameKeyOneMail(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	nb := rig.Env.Clock.Now()
	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	retry := ntfRetryRow(t, rig.Env, "transport", nb)
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{Followup: &retry})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("held: %d mails before the retry ended, want 0", got)
	}

	retryFailed := ntfFinish(t, rig.Env, retry, "FAILED", "fault", ptrStr(faults.CodeCLD01))
	ntfMustOnRunEnd(t, rig, retryFailed, notify.RunEndInfo{})

	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("after retry failed again: %d mails, want exactly 1", got)
	}
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.FirstMailedAt == nil || inc.Sends != 1 {
		t.Fatalf("incident = %+v, want mailed once (sends=1)", inc)
	}
}

// NTF-010: the retry fails with a different key. Held CLD-01 is mailed and CLD-03 is mailed: 2 mails.
func TestNTF010_RetryFailsDifferentKeyTwoMails(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})

	nb := rig.Env.Clock.Now()
	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	retry := ntfRetryRow(t, rig.Env, "transport", nb)
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{Followup: &retry})

	retryFailed := ntfFinish(t, rig.Env, retry, "FAILED", "fault", ptrStr(faults.CodeCLD03))
	ntfMustOnRunEnd(t, rig, retryFailed, notify.RunEndInfo{})

	subjects := mailSubjects(rig.Sink.Mails())
	if len(subjects) != 2 {
		t.Fatalf("got %d mails %v, want 2 (held CLD-01 + CLD-03)", len(subjects), subjects)
	}
	if !anyContains(subjects, "Cannot reach Google Cloud") {
		t.Errorf("no mail for the held CLD-01 incident; subjects=%v", subjects)
	}
	if !anyContains(subjects, "Google Cloud did not accept the login") {
		t.Errorf("no mail for CLD-03; subjects=%v", subjects)
	}
}

// NTF-011: follow-up never starts. No mail at held_until - 1 s, one mail at held_until + 1 s.
// The stored held_until is the boundary; the spec value (not_before + FollowupGrace = 2 h) is checked too.
func TestNTF011_FollowupNeverStartsBoundary(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	nb := rig.Env.Clock.Now()
	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	retry := ntfRetryRow(t, rig.Env, "transport", nb)
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{Followup: &retry})

	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.HeldUntil == nil {
		t.Fatalf("incident not held: %+v", inc)
	}
	if want := nb.Add(2 * time.Hour); !inc.HeldUntil.Equal(want) {
		t.Errorf("HeldUntil = %v, spec 03 s18.10 says not_before + FollowupGrace (2h) = %v", *inc.HeldUntil, want)
	}
	heldUntil := *inc.HeldUntil

	ntfSetClock(rig, heldUntil.Add(-time.Second))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("Flush at held_until-1s: %d mails, want 0", got)
	}

	ntfSetClock(rig, heldUntil.Add(time.Second))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("Flush at held_until+1s: %d mails, want 1", got)
	}
}

// NTF-012: the follow-up is RUNNING past held_until. The incident keeps holding and
// nothing is mailed until the follow-up ends (good here, so it closes with no mail).
func TestNTF012_FollowupRunningPastHeldUntil(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	nb := rig.Env.Clock.Now()
	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	retry := ntfRetryRow(t, rig.Env, "transport", nb)
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{Followup: &retry})
	retry = ntfMarkRunning(t, rig.Env, retry)

	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.HeldUntil == nil {
		t.Fatalf("incident not held: %+v", inc)
	}
	ntfSetClock(rig, inc.HeldUntil.Add(time.Hour))
	ntfMustFlush(t, rig)
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("RUNNING follow-up past held_until: %d mails, want 0", got)
	}

	good := ntfFinish(t, rig.Env, retry, "SUCCESS", "", nil)
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("after the RUNNING follow-up ended good: %d mails, want 0", got)
	}
	inc = ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil {
		t.Fatalf("incident should be closed by the good follow-up, got %+v", inc)
	}
}

// NTF-013: crash, then an after_crash retry that is good: 0 mails.
func TestNTF013_CrashThenAfterCrashRetryGood(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN04, "")

	nb := rig.Env.Clock.Now()
	abandoned := ntfRun(t, rig.Env, "ABANDONED", ntfCode(faults.CodeRUN04), ntfReason("crash"))
	retry := ntfRetryRow(t, rig.Env, "after_crash", nb)
	ntfMustOnRunEnd(t, rig, abandoned, notify.RunEndInfo{Followup: &retry})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("ABANDONED with an after_crash row mailed at once: %d mails", got)
	}

	good := ntfFinish(t, rig.Env, retry, "SUCCESS", "", nil)
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("after the good after_crash retry: %d mails, want 0", got)
	}
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil {
		t.Fatalf("RUN-04 incident should be closed by the good retry, got %+v", inc)
	}
}

// NTF-014: crash loop. The second ABANDONED trips the guard: critical RUN-05 is mailed and the
// held RUN-04 is released. 2 mails.
func TestNTF014_CrashLoopReleasesHeldRun04(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})

	nb := rig.Env.Clock.Now()
	first := ntfRun(t, rig.Env, "ABANDONED", ntfCode(faults.CodeRUN04), ntfReason("crash"))
	retry := ntfRetryRow(t, rig.Env, "after_crash", nb)
	ntfMustOnRunEnd(t, rig, first, notify.RunEndInfo{Followup: &retry})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("first ABANDONED should be held: %d mails, want 0", got)
	}

	second := ntfRun(t, rig.Env, "ABANDONED", ntfCode(faults.CodeRUN05), ntfReason("crash"))
	ntfMustOnRunEnd(t, rig, second, notify.RunEndInfo{CrashLoop: true})

	subjects := mailSubjects(rig.Sink.Mails())
	if len(subjects) != 2 {
		t.Fatalf("crash loop: %d mails %v, want 2 (RUN-05 critical + released RUN-04)", len(subjects), subjects)
	}
	if !anyContains(subjects, "[AAM Backup CRITICAL] Firm - ") {
		t.Errorf("no [AAM Backup CRITICAL] mail for AAM-RUN-05; subjects=%v", subjects)
	}
}
