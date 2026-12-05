package notify_test

import (
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

// #114: an incident keyed by a year, open when the owner switches to whole-folder mode, is closed by the first
// good whole-folder row (no year). One RESOLVED mail.
func TestWholeFolderSwitchClosesYearIncident(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	rig.Cfg.Source.Mode = "fy"
	bad := ntfRun(t, rig.Env, "FAILED", ntfTarget("nas"), ntfCode(faults.CodeSYS13), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, bad, notify.RunEndInfo{})
	key := notify.IncidentKey("run_failed", "nas", "FY26-27", faults.CodeSYS13, "")
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt != nil || inc.FY != "FY26-27" {
		t.Fatalf("year incident not open: %+v", inc)
	}
	mailsBefore := len(rig.Sink.Mails())

	rig.Cfg.Source.Mode = "whole_drive"
	rig.Env.Clock.Advance(24 * time.Hour)
	good := ntfRun(t, rig.Env, "SUCCESS", ntfTarget("nas"), ntfFY(""))
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
	ntfMustFlush(t, rig)
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt == nil {
		t.Fatalf("year incident still open after a good whole-folder row: %+v", inc)
	}
	subjects := mailSubjects(rig.Sink.Mails()[mailsBefore:])
	if len(subjects) != 1 || !anyContains(subjects, "RESOLVED") {
		t.Fatalf("mails after the switch = %v, want one RESOLVED", subjects)
	}
}

// A year incident stays open on a good row of another year in year mode (nothing changed there).
func TestYearModeKeepsOtherYearIncident(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	rig.Cfg.Source.Mode = "fy"
	bad := ntfRun(t, rig.Env, "FAILED", ntfTarget("nas"), ntfCode(faults.CodeSYS13), ntfReason("fault"))
	ntfMustOnRunEnd(t, rig, bad, notify.RunEndInfo{})
	key := notify.IncidentKey("run_failed", "nas", "FY26-27", faults.CodeSYS13, "")
	good := ntfRun(t, rig.Env, "SUCCESS", ntfTarget("nas"), ntfFY("FY25-26"))
	ntfMustOnRunEnd(t, rig, good, notify.RunEndInfo{})
	if inc := ntfIncident(t, rig.Env, key); inc == nil || inc.ClosedAt != nil {
		t.Fatalf("year incident closed by a row of another year: %+v", inc)
	}
}

// #114, crash-loop hold: a held year incident is released by a whole-folder crash loop of the same target.
func TestWholeFolderSwitchCrashLoopReleasesYearHold(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}})
	rig.Cfg.Source.Mode = "fy"
	nb := rig.Env.Clock.Now()
	first := ntfRun(t, rig.Env, "ABANDONED", ntfCode(faults.CodeRUN04), ntfReason("crash"))
	retry := ntfRetryRow(t, rig.Env, "after_crash", nb)
	ntfMustOnRunEnd(t, rig, first, notify.RunEndInfo{Followup: &retry})
	if got := len(rig.Sink.Mails()); got != 0 {
		t.Fatalf("first ABANDONED should be held: %d mails, want 0", got)
	}
	// the owner switches; the retry row is gone with the year, the next whole-folder row crash-loops
	rig.Cfg.Source.Mode = "whole_drive"
	second := ntfRun(t, rig.Env, "ABANDONED", ntfFY(""), ntfCode(faults.CodeRUN05), ntfReason("crash"))
	ntfMustOnRunEnd(t, rig, second, notify.RunEndInfo{CrashLoop: true})
	subjects := mailSubjects(rig.Sink.Mails())
	if len(subjects) != 2 {
		t.Fatalf("crash loop after the switch: %d mails %v, want 2 (RUN-05 critical + released RUN-04)", len(subjects), subjects)
	}
}
