package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s6.1 step 3 (RetiredFY close), s6.5
// (owner-module closes: final/retired_changed = decision, no RESOLVED, E-07), s6.6 (RESOLVED
// only for a mailed incident), s13 (NTF-030, NTF-031). Chunk M4-C15 (per-FY incident keys).
// Written from the spec, not from the implementation.

import (
	"context"
	"strings"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

// fyM4Raise raises the critical ACTION AAM-FY-01 for (target, fy) the way core/maint does
// (notify.Event with Code, Target, FY), then flushes so a first mail is sent.
func fyM4Raise(t *testing.T, rig *ntfRig, fy string) {
	t.Helper()
	ev := notify.Event{
		Code:   faults.CodeFY01,
		Target: "cloud",
		FY:     fy,
		Vars:   map[string]string{"fy": fy, "target": "cloud", "deadline": "2026-04-30", "last_good": ""},
	}
	if err := rig.N.Raise(context.Background(), ev); err != nil {
		t.Fatalf("Raise(AAM-FY-01, cloud, %s): %v", fy, err)
	}
	ntfMustFlush(t, rig)
}

// fyM4CountSubjectPrefix counts mails whose subject starts with prefix.
func fyM4CountSubjectPrefix(subjects []string, prefix string) int {
	n := 0
	for _, s := range subjects {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

// NTF-030: an open final incident of FY25-26 closed by the decision close (extend_final) is
// closed with that note and gets NO RESOLVED mail, even though it was mailed (E-07). The
// close is per FY: the FY26-27 final incident stays open.
func TestNTF030_FinalClosedByDecisionNoResolved(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	keyPrev := notify.IncidentKey("final", "cloud", "FY25-26", faults.CodeFY01, "")
	keyCur := notify.IncidentKey("final", "cloud", "FY26-27", faults.CodeFY01, "")

	fyM4Raise(t, rig, "FY25-26")
	fyM4Raise(t, rig, "FY26-27")
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("setup: %d mails, want 2 ACTION (one per FY)", got)
	}
	if inc := ntfIncident(t, rig.Env, keyPrev); inc == nil || inc.FirstMailedAt == nil {
		t.Fatalf("setup: FY25-26 final incident = %+v, want open and mailed", inc)
	}

	closed, err := rig.N.CloseFor(context.Background(), "cloud", "FY25-26", []string{"final"}, "extend_final")
	if err != nil {
		t.Fatalf("CloseFor(cloud, FY25-26, final, extend_final): %v", err)
	}
	if len(closed) != 1 || closed[0] != keyPrev {
		t.Errorf("CloseFor closed %v, want exactly [%s]", closed, keyPrev)
	}

	incPrev := ntfIncident(t, rig.Env, keyPrev)
	if incPrev == nil || incPrev.ClosedAt == nil || incPrev.CloseNote == nil || *incPrev.CloseNote != "extend_final" {
		t.Errorf("FY25-26 final incident = %+v, want closed with note extend_final", incPrev)
	}
	incCur := ntfIncident(t, rig.Env, keyCur)
	if incCur == nil || incCur.ClosedAt != nil {
		t.Errorf("FY26-27 final incident = %+v, want still open (decision close is per FY)", incCur)
	}

	ntfMustFlush(t, rig)
	subjects := mailSubjects(rig.Sink.Mails())
	if n := fyM4CountSubjectPrefix(subjects, "[AAM Backup RESOLVED] "); n != 0 {
		t.Errorf("RESOLVED mails = %d, want 0 for a decision close (E-07); subjects=%v", n, subjects)
	}
	if len(subjects) != 2 {
		t.Errorf("total mails = %d, want still 2 ACTION; subjects=%v", len(subjects), subjects)
	}
	for _, r := range ntfNotifications(t, rig.Env) {
		if r.Kind == "RESOLVED" {
			t.Errorf("RESOLVED notification recorded for decision close: %+v", r)
		}
	}
}

// NTF-031: a good run that retires FY25-26 (RunEndInfo.RetiredFY) closes the mailed final
// incident of FY25-26 with note good_run and sends exactly one RESOLVED mail for it, threaded
// on the ACTION mail's root (spec s6.1 step 3, s6.6).
func TestNTF031_FinalClosedByGoodRunRetiredFYResolved(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("final", "cloud", "FY25-26", faults.CodeFY01, "")

	fyM4Raise(t, rig, "FY25-26")
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("setup: %d mails, want 1 ACTION for AAM-FY-01", got)
	}
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.FirstMailedAt == nil || inc.ClosedAt != nil {
		t.Fatalf("setup: FY25-26 final incident = %+v, want open and mailed", inc)
	}

	good := ntfRun(t, rig.Env, "SUCCESS", ntfTarget("cloud"), ntfFY("FY26-27"))
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{RetiredFY: "FY25-26"})
	ntfMustFlush(t, rig)

	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil || inc.CloseNote == nil || *inc.CloseNote != "good_run" {
		t.Fatalf("FY25-26 final incident = %+v, want closed with note good_run", inc)
	}

	subjects := mailSubjects(rig.Sink.Mails())
	if n := fyM4CountSubjectPrefix(subjects, "[AAM Backup RESOLVED] Firm - "); n != 1 {
		t.Errorf("RESOLVED mails = %d, want exactly 1; subjects=%v", n, subjects)
	}

	var resolved []string
	for _, r := range ntfNotifications(t, rig.Env) {
		if r.Kind == "RESOLVED" {
			resolved = append(resolved, r.Outcome)
			if r.IncidentKey == nil || *r.IncidentKey != key {
				t.Errorf("RESOLVED notification incident_key = %v, want %q", r.IncidentKey, key)
			}
		}
	}
	if len(resolved) != 1 {
		t.Fatalf("RESOLVED notification rows = %d, want exactly 1", len(resolved))
	}
	if resolved[0] != "SENT" {
		t.Errorf("RESOLVED notification outcome = %q, want SENT", resolved[0])
	}
}
