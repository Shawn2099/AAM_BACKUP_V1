package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s6.5, s6.6, s13 (NTF-023..029);
// 03_DATA_AND_FORMATS.md s7.3 (closing rules, RESOLVED column). Written from the spec.

import (
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

// NTF-023: a good FY26-27 run closes only the FY26-27 incident. RESOLVED goes out for the
// mailed one only (the FY25-26 incident stays open and does not get a RESOLVED).
func TestNTF023_ClosingFYFilterAndResolvedOnlyWhenMailed(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	keyCur := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")
	keyPrev := notify.IncidentKey("run_failed", "cloud", "FY25-26", faults.CodeCLD01, "")

	cur := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"), ntfFY("FY26-27"))
	ntfMustOnRunEnd(t, rig, cur, notify.RunEndInfo{})
	prev := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"), ntfFY("FY25-26"))
	ntfMustOnRunEnd(t, rig, prev, notify.RunEndInfo{})
	if got := len(rig.Sink.Mails()); got != 2 {
		t.Fatalf("setup: %d mails, want 2", got)
	}

	good := ntfRun(t, rig.Env, "SUCCESS", ntfFY("FY26-27"))
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})

	incCur := ntfIncident(t, rig.Env, keyCur)
	if incCur == nil || incCur.ClosedAt == nil || incCur.CloseNote == nil || *incCur.CloseNote != "good_run" {
		t.Errorf("FY26-27 incident = %+v, want closed good_run", incCur)
	}
	incPrev := ntfIncident(t, rig.Env, keyPrev)
	if incPrev == nil || incPrev.ClosedAt != nil {
		t.Errorf("FY25-26 incident = %+v, want still open (another FY)", incPrev)
	}
	subjects := mailSubjects(rig.Sink.Mails())
	if len(subjects) != 3 || !strings.HasPrefix(subjects[2], "[AAM Backup RESOLVED] Firm - ") {
		t.Fatalf("subjects = %v, want exactly one RESOLVED after the two ACTION mails", subjects)
	}
}

// NTF-024: a TARGET-guard incident (fy '-', target-wide) is closed by a later good run of
// another FY that reports TARGET PASS (guard_passed).
func TestNTF024_TargetGuardClosesAcrossFY(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("blocked", "cloud", "", faults.CodeDST10, "")

	blocked := ntfRun(t, rig.Env, "BLOCKED", ntfCode(faults.CodeDST10), ntfReason("target"), ntfFY("FY25-26"))
	ntfMustOnRunEnd(t, rig, blocked, notify.RunEndInfo{})
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil {
		t.Fatalf("TARGET-guard incident not found under key %q (spec: TARGET incidents use fy '-')", key)
	}

	pass := ntfRun(t, rig.Env, "SUCCESS", ntfFY("FY26-27"))
	ntfMustOnRunEnd(t, rig, pass, notify.RunEndInfo{Verdicts: []notify.Verdict{{Guard: "TARGET", Verdict: "PASS"}}})

	inc = ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil || inc.CloseNote == nil || *inc.CloseNote != "guard_passed" {
		t.Fatalf("TARGET incident after FY26-27 TARGET PASS = %+v, want closed guard_passed", inc)
	}
}

// NTF-026: a FAILED run whose verdicts contain G1 PASS closes an open G1 block.
func TestNTF026_FailedRunWithG1PassClosesG1Block(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("blocked", "cloud", "FY26-27", faults.CodeSRC03, "")

	blocked := ntfRun(t, rig.Env, "BLOCKED", ntfCode(faults.CodeSRC03), ntfReason("g1"))
	ntfMustOnRunEnd(t, rig, blocked, notify.RunEndInfo{})
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt != nil {
		t.Fatalf("G1 block not open after BLOCKED run: %+v", inc)
	}

	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{Verdicts: []notify.Verdict{{Guard: "G1", Verdict: "PASS"}}})

	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt == nil {
		t.Fatalf("G1 block not closed by FAILED run with G1 PASS: %+v", inc)
	}
}

// NTF-027: an incident that was never mailed (here: no recipients, outcome NO_RECIPIENTS) and
// then closed by a good run gets no RESOLVED mail.
func TestNTF027_NeverMailedClosedNoResolved(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{})
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.FirstMailedAt != nil {
		t.Fatalf("incident should be unmailed (no recipients): %+v", inc)
	}

	good := ntfRun(t, rig.Env, "SUCCESS")
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})

	if n := *rig.Sends; n != 0 {
		t.Fatalf("Send called %d times, want 0 (no recipients, no RESOLVED)", n)
	}
	for _, r := range ntfNotifications(t, rig.Env) {
		if r.Kind == "RESOLVED" {
			t.Fatalf("RESOLVED notification recorded for a never-mailed incident: %+v", r)
		}
	}
}

// NTF-028: the RESOLVED mail is threaded: In-Reply-To and References carry the root message id.
func TestNTF028_ResolvedThreading(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{})
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.RootMessageID == nil || *inc.RootMessageID == "" {
		t.Fatalf("root message id not stored after the first mail: %+v", inc)
	}

	good := ntfRun(t, rig.Env, "SUCCESS")
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})

	mails := rig.Sink.Mails()
	if len(mails) != 2 {
		t.Fatalf("got %d mails, want 2", len(mails))
	}
	res := mails[1]
	if !strings.HasPrefix(res.Subject, "[AAM Backup RESOLVED] Firm - ") {
		t.Fatalf("second mail subject = %q, want RESOLVED", res.Subject)
	}
	root := *inc.RootMessageID
	if got := res.Headers.Get("In-Reply-To"); got != root {
		t.Errorf("RESOLVED In-Reply-To = %q, want %q", got, root)
	}
	if got := res.Headers.Get("References"); !strings.Contains(got, root) {
		t.Errorf("RESOLVED References = %q, want it to contain %q", got, root)
	}
}

// NTF-029: after a close, the same key raised again starts a fresh lifecycle:
// sends restart at 0 (1 after the new mail), first_mailed_at is new, and the new first mail has no In-Reply-To.
func TestNTF029_ReopenAfterCloseResetsLifecycle(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	failed := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{})
	oldFirst := ntfIncident(t, rig.Env, key).FirstMailedAt

	good := ntfRun(t, rig.Env, "SUCCESS")
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})

	rig.Env.Clock.Advance(48 * time.Hour)
	again := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLD01), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, again, notify.RunEndInfo{})

	mails := rig.Sink.Mails()
	if len(mails) != 3 {
		t.Fatalf("got %d mails, want 3 (ACTION, RESOLVED, new ACTION)", len(mails))
	}
	if got := mails[2].Headers.Get("In-Reply-To"); got != "" {
		t.Errorf("new lifecycle first mail has In-Reply-To %q, want none", got)
	}
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil {
		t.Fatal("incident missing after reopen")
	}
	if inc.ClosedAt != nil || inc.CloseNote != nil {
		t.Errorf("reopened incident still shows closed: closed_at=%v note=%v", inc.ClosedAt, inc.CloseNote)
	}
	if inc.Sends != 1 {
		t.Errorf("sends after reopen = %d, want 1 (fresh lifecycle, not 2)", inc.Sends)
	}
	if inc.FirstMailedAt == nil || (oldFirst != nil && !inc.FirstMailedAt.After(*oldFirst)) {
		t.Errorf("first_mailed_at not reset to the new lifecycle: old=%v new=%v", oldFirst, inc.FirstMailedAt)
	}
}

// The runner hands the notifier no verdicts; they are in the finished row's detail. A guard block
// must still close, or the dashboard stays red after the cause is repaired.
func TestGuardBlockClosesFromRowDetail(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("blocked", "cloud", "", faults.CodeDST10, "")

	blocked := ntfRun(t, rig.Env, "BLOCKED", ntfCode(faults.CodeDST10), ntfReason("target"), ntfFY("FY26-27"))
	ntfMustOnRunEnd(t, rig, blocked, notify.RunEndInfo{})

	good := ntfRun(t, rig.Env, "SUCCESS", ntfFY("FY26-27"))
	good.DetailJSON = `{"verdicts":[{"guard":"TARGET","verdict":"PASS","metrics":{}}]}`
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})

	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil {
		t.Fatalf("incident = %+v, want closed by the verdicts in the row", inc)
	}
}

// A wrong PC clock fails every pass of every target. It is one problem: one incident, one mail
// (04 F-CLOCK: key clock:-:-:AAM-CLK-03).
func TestClockIncidentIsOneForAllTargets(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	for _, fy := range []string{"FY26-27", "FY27-28"} {
		r := ntfRun(t, rig.Env, "FAILED", ntfCode(faults.CodeCLK03), ntfReason("fault"), ntfFY(fy))
		ntfMustOnRunEnd(t, rig, r, notify.RunEndInfo{})
	}
	if got := len(rig.Sink.Mails()); got != 1 {
		t.Fatalf("%d mails for one wrong clock, want 1: %v", got, mailSubjects(rig.Sink.Mails()))
	}
	if ntfIncident(t, rig.Env, "clock:-:-:AAM-CLK-03") == nil {
		t.Fatal("no incident under clock:-:-:AAM-CLK-03")
	}
}

// An audit skipped because the first upload is still running is not a problem (13 s6.4 step 2c).
func TestFirstUploadAuditSendsNoMail(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	r := ntfRun(t, rig.Env, "AUDIT_INCOMPLETE", ntfJob("weekly_audit"), ntfCode(faults.CodeAUD02))
	r.DetailJSON = `{"audit":{"verdict":"first_upload"}}`
	ntfMustOnRunEnd(t, rig, r, notify.RunEndInfo{})
	if got := rig.Sink.Mails(); len(got) != 0 {
		t.Fatalf("mails for a skipped audit: %v", mailSubjects(got))
	}
}

// The weekly full check runs inside the backup on check nights (P118, P120). An audit incident of a destination
// and year stays open on a backup row whose check did not finish, and closes on one whose check is clean. The
// runner passes no check facts: the notifier reads detail.full_check from the finished row.
func TestAuditIncidentClosesOnCleanFullCheckOfBackupRow(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("audit", "cloud", "FY26-27", faults.CodeAUD01, "")

	failed := ntfRun(t, rig.Env, "AUDIT_FAILED", ntfJob("weekly_audit"), ntfCode(faults.CodeAUD01))
	ntfMustOnRunEnd(t, rig, failed, notify.RunEndInfo{})
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt != nil {
		t.Fatalf("audit incident not open after AUDIT_FAILED: %+v", inc)
	}

	plain := ntfRun(t, rig.Env, "SUCCESS")
	ntfMustOnRunEnd(t, rig, plain, notify.RunEndInfo{})
	incomplete := ntfRun(t, rig.Env, "SUCCESS")
	incomplete.DetailJSON = `{"full_check":{"ran":true,"result":"incomplete"}}`
	ntfMustOnRunEnd(t, rig, incomplete, notify.RunEndInfo{})
	otherYear := ntfRun(t, rig.Env, "SUCCESS", ntfFY("FY25-26"))
	otherYear.DetailJSON = `{"full_check":{"ran":true,"result":"verified","compared":5}}`
	ntfMustOnRunEnd(t, rig, otherYear, notify.RunEndInfo{})
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt != nil {
		t.Fatalf("audit incident = %+v, want open after a backup without a check, an incomplete check and another year's check", inc)
	}

	clean := ntfRun(t, rig.Env, "SUCCESS")
	clean.DetailJSON = `{"full_check":{"ran":true,"result":"repaired","repaired_paths":2,"remaining":0}}`
	ntfMustOnRunEnd(t, rig, clean, notify.RunEndInfo{})
	inc := ntfIncident(t, rig.Env, key)
	if inc == nil || inc.ClosedAt == nil || inc.CloseNote == nil || *inc.CloseNote != "check_ok" {
		t.Fatalf("audit incident = %+v, want closed check_ok by the clean check", inc)
	}
}
