package notify_test

import (
	"testing"
	"time"

	"aam/internal/notify"
	"aam/internal/store"
)

// P225: a MISSED budget row queued after its night's stop (a service that started late, the server was off) is
// not a night that ran out of time, so three of them in a row do not send AAM-RUN-03 (the morning check's
// AAM-SYS-03 covers the off nights).
func TestP225_LateQueuedBudgetRowsAreNotLimitedNights(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
	for night := 0; night < 4; night++ {
		due := time.Date(2027, 1, 10+night, 23, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
		rig.Env.Clock.Set(due.Add(10 * time.Hour)) // the service starts at 09:00 the next morning
		run := ntfRun(t, rig.Env, "MISSED", ntfReason("budget"), ntfCode("AAM-RUN-03"),
			func(r *store.NewRun) { r.ScheduledFor = due })
		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)
	}
	if m := tlSubjects(rig); len(m) != 0 {
		t.Fatalf("mails for off nights = %v, want none", m)
	}
}
