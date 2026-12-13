package notify_test

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md s2 (templates), s6.3, s6.9, s6.10,
// s6.12, s13 (NTF-007, NTF-035, NTF-036, NTF-038, NTF-047, NTF-050, INT-NTF-001).
// Spec 03_DATA_AND_FORMATS.md s12 (Event Log IDs). Written from the spec.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

// NTF-007 (extended to the other alert kinds): WARNING and INFO bodies carry the
// 4-part template and the dashboard link (spec s6.9). The spec lists warning.tmpl and
// info.tmpl; only action.tmpl and resolved.tmpl exist in v2/internal/notify/templates.
func TestNTF007_WarningAndInfoBodies(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})

	// AAM-SVC-04: a WARNING one-off that is still mailed (P155 kill mail); AAM-SYS-10 is dashboard-only (C1).
	if err := rig.N.OneOff(ctxBG(), "WARNING", faults.CodeSVC04, nil, nil); err != nil {
		t.Fatalf("OneOff WARNING: %v", err)
	}
	// AAM-RUN-07 (INFO) is no longer mailed (P201): the one-off is a no-op.
	if err := rig.N.OneOff(ctxBG(), "INFO", faults.CodeRUN07, map[string]string{"target": "cloud"}, nil); err != nil {
		t.Fatalf("OneOff INFO: %v", err)
	}

	mails := rig.Sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("got %d mails, want 1 (RUN-07 is not mailed, P201)", len(mails))
	}
	if !strings.HasPrefix(mails[0].Subject, "[AAM Backup WARNING] Firm - ") {
		t.Errorf("WARNING subject = %q", mails[0].Subject)
	}
	for _, m := range mails {
		for _, part := range []string{"What Happened", "Is Your Data At Risk", "What To Do"} {
			if !strings.Contains(m.Body, part) {
				t.Errorf("mail %q body lacks %q", m.Subject, part)
			}
		}
		if strings.Contains(strings.ToLower(string(m.Data)), "content-disposition: attachment") {
			t.Errorf("mail %q has an attachment; alerts never attach", m.Subject)
		}
	}
}

// NTF-035: Flush stops after a 535. Three PENDING incidents, one SMTP attempt in the Flush.
func TestNTF035_FlushStopsAfter535(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, password: "wrong"})

	for _, code := range []string{faults.CodeCLD01, faults.CodeCLD02, faults.CodeCLD03} {
		if err := rig.N.Raise(ctxBG(), notify.Event{Code: code, Target: "cloud", FY: "FY26-27"}); err != nil {
			t.Fatalf("Raise(%s): %v", code, err)
		}
	}
	if len(rig.Sink.Mails()) != 0 {
		t.Fatalf("wrong password should not deliver mail")
	}
	for _, code := range []string{faults.CodeCLD01, faults.CodeCLD02, faults.CodeCLD03} {
		inc := ntfIncident(t, rig.Env, notify.IncidentKey("run_failed", "cloud", "FY26-27", code, ""))
		if inc == nil || inc.FirstMailedAt != nil || inc.HeldUntil != nil {
			t.Fatalf("%s: want PENDING (open, unmailed, not held), got %+v", code, inc)
		}
	}
	if code, _, ok := rig.N.GetBanner(ctxBG()); !ok || code != notify.BannerCodeAuth {
		t.Fatalf("banner = %q, want %s", code, notify.BannerCodeAuth)
	}

	// Past MailResendAfter so every PENDING incident is due for a resend.
	rig.Env.Clock.Advance(time.Hour)
	before := *rig.Sends
	ntfMustFlush(t, rig)
	if attempts := *rig.Sends - before; attempts != 1 {
		t.Fatalf("Flush after 535 made %d SMTP attempts for 3 PENDING incidents, want 1", attempts)
	}
}

// NTF-036: a PENDING incident is resent by Flush only once MailResendAfter has passed since
// its last notification. Boundary checked at -1 s (no attempt) and +1 s (attempt).
// Spec says "older than MailResendAfter" (strict), so the exact boundary itself is not tested.
func TestNTF036_PendingResendAfterMailResendAfter(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, password: "wrong"})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD01, "")

	if err := rig.N.Raise(ctxBG(), notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"}); err != nil {
		t.Fatal(err)
	}
	last, err := rig.Env.DB.LastNotificationFor(ctxBG(), key)
	if err != nil || last == nil {
		t.Fatalf("no notification for %s: %v", key, err)
	}
	t0 := last.CreatedAt
	const resend = 30 * time.Minute

	ntfSetClock(rig, t0.Add(resend-time.Second))
	before := *rig.Sends
	ntfMustFlush(t, rig)
	if n := *rig.Sends - before; n != 0 {
		t.Fatalf("Flush at MailResendAfter-1s made %d attempts, want 0", n)
	}

	ntfSetClock(rig, t0.Add(resend+time.Second))
	ntfMustFlush(t, rig)
	if n := *rig.Sends - before; n != 1 {
		t.Fatalf("Flush at MailResendAfter+1s made %d attempts, want 1", n)
	}
}

// NTF-038: Event Log ID and type per status (03 s12 / s4.1), one entry per run end.
// Statuses without an ID (RETIRED) write nothing.
func TestNTF038_EventLogPerStatus(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})

	cases := []struct {
		status string
		job    string
		reason string
		code   string
		id     int
		level  string
	}{
		{"SUCCESS", "backup", "", "", 200, "INFO"},
		{"VERIFIED", "weekly_audit", "", "", 200, "INFO"},
		{"PENDING_BACKUP", "weekly_audit", "", "", 200, "INFO"},
		{"SKIPPED_FILES", "backup", "", "", 201, "WARN"},
		{"PARTIAL", "backup", "errors", faults.CodeRUN02, 201, "WARN"},
		{"AUDIT_INCOMPLETE", "weekly_audit", "", faults.CodeAUD02, 201, "WARN"},
		{"FAILED", "backup", "fault", faults.CodeCLD01, 202, "ERROR"},
		{"CHECK_FAILED", "backup", "differences", faults.CodeCHK01, 202, "ERROR"},
		{"MISSED", "backup", "gap", faults.CodeRUN06, 202, "ERROR"},
		{"ABANDONED", "backup", "crash", faults.CodeRUN04, 202, "ERROR"},
		{"AUDIT_FAILED", "weekly_audit", "", faults.CodeAUD01, 202, "ERROR"},
		{"BLOCKED", "backup", "g1", faults.CodeSRC03, 203, "ERROR"},
		{"RETIRED", "backup", "accepted", "", 0, ""},
	}
	for _, c := range cases {
		before := len(rig.EL.entries)
		opts := []runOpt{ntfJob(c.job)}
		if c.code != "" {
			opts = append(opts, ntfCode(c.code))
		}
		if c.reason != "" {
			opts = append(opts, ntfReason(c.reason))
		}
		run := ntfRun(t, rig.Env, c.status, opts...)
		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})

		added := rig.EL.entries[before:]
		if c.id == 0 {
			if len(added) != 0 {
				t.Errorf("%s: wrote %d Event Log entries, want none", c.status, len(added))
			}
			continue
		}
		if len(added) != 1 {
			t.Errorf("%s: wrote %d Event Log entries, want 1", c.status, len(added))
			continue
		}
		if added[0].id != c.id || added[0].level != c.level {
			t.Errorf("%s: Event Log id=%d level=%s, want id=%d level=%s", c.status, added[0].id, added[0].level, c.id, c.level)
		}
		if !strings.Contains(added[0].msg, fmt.Sprintf("run %d", run.ID)) {
			t.Errorf("%s: Event Log message %q lacks \"run %d\"", c.status, added[0].msg, run.ID)
		}
	}
}

// NTF-038 (mail failure entry): a 535 writes Event Log 210 with the "AAM-MAIL-01: <subject> - <error>" form.
func TestNTF038b_MailFailureEventLog210(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, password: "wrong"})
	if err := rig.N.Raise(ctxBG(), notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range rig.EL.entries {
		if e.id == 210 {
			if e.level != "ERROR" || !strings.HasPrefix(e.msg, "AAM-MAIL-01: ") {
				t.Fatalf("210 entry = level %s msg %q, want ERROR and prefix AAM-MAIL-01:", e.level, e.msg)
			}
			return
		}
	}
	t.Fatalf("no Event Log 210 after a 535, entries=%+v", rig.EL.entries)
}

// NTF-050: a FAILED row without a fault code mails AAM-SYS-13 and logs an ERROR "fault code missing".
func TestNTF050_MissingFaultCodeOnFailedRow(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeSYS13, "")

	run := ntfRun(t, rig.Env, "FAILED", ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})

	mails := rig.Sink.Mails()
	if len(mails) != 1 || !strings.HasPrefix(mails[0].Subject, "[AAM Backup ACTION] Firm - ") {
		t.Fatalf("mails = %v, want one ACTION mail for AAM-SYS-13", mailSubjects(mails))
	}
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.FirstMailedAt == nil {
		t.Fatalf("AAM-SYS-13 incident not mailed under key %q: %+v", key, inc)
	}
	logged := rig.LogBuf.String()
	if !strings.Contains(logged, "fault code missing on run") || !strings.Contains(logged, "level=ERROR") {
		t.Errorf("expected an ERROR log \"fault code missing on run %d\", log=%q", run.ID, logged)
	}
}

// INT-NTF-001: real Windows Event Log source write, entries visible with IDs.
// Needs the test VM with the AamBackup source registered; not runnable in the unit suite.
func TestINTNTF001_RealEventLogSourceWrite(t *testing.T) {
	t.Skip("INT-NTF-001 needs the test VM (real Windows Event Log source AamBackup); not run in the unit suite")
}
