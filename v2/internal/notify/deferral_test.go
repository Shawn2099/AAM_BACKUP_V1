package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s6.4, s6.5; 03_DATA_AND_FORMATS.md
// s9 constants table and s18.10 (NTF-015, NTF-016, NTF-017). Written from the spec.

import (
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
	"aam/internal/store"
)

// NTF-015: Deferrable = followup != nil AND not critical AND status in {FAILED, MISSED, ABANDONED}.
func TestNTF015_DeferrableTable(t *testing.T) {
	fu := &store.Run{ID: 7, Status: "QUEUED", Trigger: "retry"}
	cases := []struct {
		name     string
		status   string
		reason   string
		code     string
		followup *store.Run
		want     bool
	}{
		{"FAILED non-critical with follow-up", "FAILED", "transport", faults.CodeCLD01, fu, true},
		{"FAILED without follow-up", "FAILED", "transport", faults.CodeCLD01, nil, false},
		{"FAILED critical code never defers", "FAILED", "fault", faults.CodeRUN05, fu, false},
		{"ABANDONED RUN-04 with follow-up", "ABANDONED", "crash", faults.CodeRUN04, fu, true},
		{"ABANDONED critical RUN-05 never defers", "ABANDONED", "crash", faults.CodeRUN05, fu, false},
		{"MISSED gap with follow-up", "MISSED", "gap", faults.CodeRUN06, fu, true},
		{"MISSED budget (no follow-up expected) never defers", "MISSED", "budget", faults.CodeRUN03, nil, false},
		{"BLOCKED never defers", "BLOCKED", "g1", faults.CodeSRC03, fu, false},
		{"CHECK_FAILED never defers", "CHECK_FAILED", "", faults.CodeCHK01, fu, false},
		{"PARTIAL never defers", "PARTIAL", "errors", faults.CodeRUN02, fu, false},
		{"AUDIT_FAILED never defers", "AUDIT_FAILED", "", faults.CodeAUD01, fu, false},
		{"SUCCESS never defers", "SUCCESS", "", "", fu, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var f faults.Fault
			if c.code != "" {
				var ok bool
				f, ok = faults.Lookup(c.code)
				if !ok {
					t.Fatalf("faults.Lookup(%s) not found", c.code)
				}
			}
			if got := notify.Deferrable(c.status, c.reason, f, c.followup); got != c.want {
				t.Fatalf("Deferrable(%s, %q, %s, followup=%v) = %v, want %v", c.status, c.reason, c.code, c.followup != nil, got, c.want)
			}
		})
	}
}

// NTF-016: HeldUntil = (not_before if set, else enqueued_at + RetryAfter) + FollowupGrace.
// Spec values: RetryAfter 30 min, FollowupGrace 2 h.
func TestNTF016_HeldUntilValues(t *testing.T) {
	base := time.Date(2026, time.November, 28, 18, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))

	nb := base.Add(45 * time.Minute)
	withNB := store.Run{ID: 1, Status: "QUEUED", NotBefore: &nb, EnqueuedAt: base}
	if got, want := notify.HeldUntil(withNB), nb.Add(2*time.Hour); !got.Equal(want) {
		t.Errorf("HeldUntil(not_before set) = %v, want not_before + 2h = %v", got, want)
	}

	noNB := store.Run{ID: 2, Status: "QUEUED", EnqueuedAt: base}
	if got, want := notify.HeldUntil(noNB), base.Add(30*time.Minute+2*time.Hour); !got.Equal(want) {
		t.Errorf("HeldUntil(not_before nil) = %v, want enqueued_at + 30m + 2h = %v", got, want)
	}
}

// NTF-016 (constants): the values the spec fixes for notify. Each mismatch is reported.
func TestNTF016_SpecConstantValues(t *testing.T) {
	checks := []struct {
		name string
		got  time.Duration
		want time.Duration
		ref  string
	}{
		{"RetryAfter", notify.RetryAfter, 30 * time.Minute, "03 s9 RetryAfter = 30 min"},
		{"FollowupGrace", notify.FollowupGrace, 2 * time.Hour, "03 s9 FollowupGrace = 2 h"},
		{"CriticalReminder", notify.CriticalReminder, 7 * 24 * time.Hour, "P164 (replaces FailureRepeat = 12 h): critical faults only, every 7 d"},
		{"MailResendAfter", notify.MailResendAfter, 30 * time.Minute, "14 s6.12 PROPOSED-ADD 30 min"},
		{"HealthcheckTimeout", notify.HealthcheckTimeout, 10 * time.Second, "03 s9 HealthcheckTimeout = 10 s"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, spec (%s) says %v", c.name, c.got, c.ref, c.want)
		}
	}
}

// NTF-017: a MISSED gap row (AAM-RUN-06) is a warning: since C1 it is dashboard-only, so it is recorded
// without a hold and without a mail. The newer occurrence ends good and closes it, still with 0 mails (no
// resolve mail either). Before C1 the incident was held behind the newer occurrence.
func TestNTF017_MissedGapNewerOccurrenceGood(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN06, "")

	newer := ntfRun(t, rig.Env, "QUEUED", ntfTrigger("scheduled"))
	missed := ntfRun(t, rig.Env, "MISSED", ntfCode(faults.CodeRUN06), ntfReason("gap"))
	ntfMustOnRunEnd(t, rig, missed, notify.RunEndInfo{Followup: &newer})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("MISSED gap is dashboard-only (C1): %d mails", got)
	}
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.HeldUntil != nil || inc.FirstMailedAt != nil {
		t.Fatalf("RUN-06 incident should be open, not held and unmailed (C1): %+v", inc)
	}
	if err := rig.N.Flush(ctxBG()); err != nil {
		t.Fatal(err)
	}
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("Flush mailed a dashboard-only incident: %d mails", got)
	}

	good := ntfFinish(t, rig.Env, newer, "SUCCESS", "", nil)
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("newer occurrence ended good: %d mails, want 0", got)
	}
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt == nil {
		t.Fatalf("RUN-06 incident should be closed by the good run, got %+v", inc)
	}
}
