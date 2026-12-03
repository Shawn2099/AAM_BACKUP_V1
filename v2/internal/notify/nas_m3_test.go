package notify_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"aam/internal/notify"
)

// NTF-046: INFO AAM-RUN-07 on FirstUploadDone goes to the reports audience only.
// The mail is a notification with no incident row (OneOff), run_id set, outcome SENT.
func TestNTF046_FirstUploadDoneInfoToReports(t *testing.T) {
	t.Run("first_upload_done_sends_info_to_reports", func(t *testing.T) {
		rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
		run := ntfRun(t, rig.Env, "SUCCESS")

		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{FirstUploadDone: true})
		ntfMustFlush(t, rig)

		mails := rig.Sink.Mails()
		if len(mails) != 1 {
			t.Fatalf("got %d mails, want 1 INFO (RUN-07); subjects=%v", len(mails), mailSubjects(mails))
		}
		m := mails[0]
		if !strings.HasPrefix(m.Subject, "[AAM INFO] Firm - ") {
			t.Errorf("Subject = %q, want prefix %q", m.Subject, "[AAM INFO] Firm - ")
		}
		if len(m.To) != 1 || m.To[0] != "rep@example.test" {
			t.Errorf("envelope To = %v, want exactly [rep@example.test] (reports audience, not alerts)", m.To)
		}
		if !strings.Contains(m.Body, fmt.Sprintf("/runs/%d", run.ID)) {
			t.Errorf("body lacks run link /runs/%d", run.ID)
		}

		rows := ntfNotifications(t, rig.Env)
		if len(rows) != 1 {
			t.Fatalf("notifications = %+v, want exactly one row", rows)
		}
		row := rows[0]
		if row.Kind != "INFO" {
			t.Errorf("notification kind = %q, want INFO", row.Kind)
		}
		if row.Audience != "reports" {
			t.Errorf("notification audience = %q, want reports", row.Audience)
		}
		if row.IncidentKey != nil {
			t.Errorf("notification incident_key = %q, want NULL (OneOff has no incident)", *row.IncidentKey)
		}
		if row.RunID == nil || *row.RunID != run.ID {
			t.Errorf("notification run_id = %v, want %d", row.RunID, run.ID)
		}
		if row.Outcome != "SENT" {
			t.Errorf("notification outcome = %q, want SENT", row.Outcome)
		}

		incs, err := rig.Env.DB.OpenIncidents(context.Background(), nil)
		if err != nil {
			t.Fatalf("OpenIncidents: %v", err)
		}
		if len(incs) != 0 {
			t.Errorf("open incidents = %d, want 0 (RUN-07 is a one-off INFO, no incident row)", len(incs))
		}
	})

	t.Run("no_first_upload_done_no_info_mail", func(t *testing.T) {
		rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
		run := ntfRun(t, rig.Env, "SUCCESS")

		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{FirstUploadDone: false})
		ntfMustFlush(t, rig)

		if mails := rig.Sink.Mails(); len(mails) != 0 {
			t.Errorf("got %d mails, want 0 for a good run without FirstUploadDone; subjects=%v", len(mails), mailSubjects(mails))
		}
		if rows := ntfNotifications(t, rig.Env); len(rows) != 0 {
			t.Errorf("notifications = %+v, want none", rows)
		}
	})
}

// NTF-051: PARTIAL first_upload raises nothing: no mail, no incident, no notification row.
// PARTIAL time_limit is silent too for a single night (P190); the control that does mail is PARTIAL errors.
func TestNTF051_PartialFirstUploadSendsNothing(t *testing.T) {
	t.Run("partial_first_upload_is_silent", func(t *testing.T) {
		rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
		run := ntfRun(t, rig.Env, "PARTIAL", ntfReason("first_upload"))

		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)

		if mails := rig.Sink.Mails(); len(mails) != 0 {
			t.Errorf("got %d mails, want 0; subjects=%v", len(mails), mailSubjects(mails))
		}
		if n := atomic.LoadInt32(rig.Sends); n != 0 {
			t.Errorf("mail send hook called %d times, want 0", n)
		}
		if rows := ntfNotifications(t, rig.Env); len(rows) != 0 {
			t.Errorf("notifications = %+v, want none", rows)
		}
		incs, err := rig.Env.DB.OpenIncidents(context.Background(), nil)
		if err != nil {
			t.Fatalf("OpenIncidents: %v", err)
		}
		if len(incs) != 0 {
			t.Errorf("open incidents = %d, want 0 (first_upload raises no incident)", len(incs))
		}
	})

	// P190: one night at the time limit is dashboard-only; the mail needs 3 nights in a row
	// (TestP190_TimeLimitMailedOnlyAfterThreeNightsInARow is the positive control).
	t.Run("single_partial_time_limit_is_silent_too", func(t *testing.T) {
		rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
		run := ntfRun(t, rig.Env, "PARTIAL", ntfReason("time_limit"))

		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)

		if mails := rig.Sink.Mails(); len(mails) != 0 {
			t.Fatalf("mails = %v, want none", mailSubjects(mails))
		}
	})
}
