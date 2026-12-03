package notify_test

import (
	"context"
	"sync/atomic"
	"testing"

	"aam/internal/notify"
)

// NTF-046 (changed by P201): AAM-RUN-07 "Initial backup complete" is not mailed. The runner still tells notify
// (RunEndInfo.FirstUploadDone); no mail, no incident and no notification row follow.
func TestNTF046_FirstUploadDoneInfoToReports(t *testing.T) {
	t.Run("first_upload_done_sends_no_mail", func(t *testing.T) {
		rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
		run := ntfRun(t, rig.Env, "SUCCESS")

		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{FirstUploadDone: true})
		ntfMustFlush(t, rig)

		if mails := rig.Sink.Mails(); len(mails) != 0 {
			t.Fatalf("got %d mails, want 0 (RUN-07 is not mailed, P201); subjects=%v", len(mails), mailSubjects(mails))
		}
		if rows := ntfNotifications(t, rig.Env); len(rows) != 0 {
			t.Errorf("notifications = %+v, want none", rows)
		}
		incs, err := rig.Env.DB.OpenIncidents(context.Background(), nil)
		if err != nil {
			t.Fatalf("OpenIncidents: %v", err)
		}
		if len(incs) != 0 {
			t.Errorf("open incidents = %d, want 0", len(incs))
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
