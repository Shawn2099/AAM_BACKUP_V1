package notify_test

import (
	"strings"
	"testing"
	"time"

	"aam/internal/notify"
	"aam/internal/store"
)

// K2 (2.1 B5): the pure rule takes the configured number of nights; below 1 it is the default, 3.
func TestK2_TimeLimitMailNightsRuleTable(t *testing.T) {
	cases := []struct {
		limit, nights int
		want          bool
	}{
		{0, 2, false}, {0, 3, true}, // not set: the default 3
		{1, 1, true},
		{2, 1, false}, {2, 2, true},
		{5, 3, false}, {5, 4, false}, {5, 5, true},
		{14, 13, false}, {14, 14, true},
	}
	for _, c := range cases {
		got := notify.RunFactsDecide(notify.RunFactsIn{TimeLimitNights: c.nights, TimeLimitMailNights: c.limit}).TimeLimit
		if got != c.want {
			t.Errorf("limit %d, nights %d: TimeLimit = %v, want %v", c.limit, c.nights, got, c.want)
		}
	}
}

// K2 (2.1 B5) through the real OnRunEnd: with notifications.time_limit_nights = 2 the second time-limit night
// in a row mails (the default 3 would not), and the mail points at the setting, not a fixed 3.
func TestK2_TimeLimitNightsFromSettings(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
	rig.Cfg.Notifications.TimeLimitNights = 2
	for night := 0; night < 2; night++ {
		run := ntfRun(t, rig.Env, "PARTIAL", ntfReason("time_limit"), tlNight(night))
		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)
	}
	mails := rig.Sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("after 2 nights with time_limit_nights 2: mails = %v, want one", tlSubjects(rig))
	}
	body := strings.Join(strings.Fields(strings.NewReplacer("=\r\n", "", "=\n", "").Replace(mails[0].Body)), " ")
	if !strings.Contains(body, "Nights At The Time Limit Before An Email") || strings.Contains(body, "3 nights in a row") {
		t.Errorf("mail body states a fixed number instead of pointing at the setting:\n%s", mails[0].Body)
	}
}

// K2 (2.1 B5): AAM-RUN-03 (MISSED budget) follows the same setting.
func TestK2_BudgetMissedFollowsTimeLimitNights(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
	rig.Cfg.Notifications.TimeLimitNights = 4
	for night := 0; night < 3; night++ {
		run := ntfRun(t, rig.Env, "MISSED", ntfReason("budget"), ntfCode("AAM-RUN-03"), tlNight(night))
		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)
	}
	if m := tlSubjects(rig); len(m) != 0 {
		t.Fatalf("after 3 nights with time_limit_nights 4: mails = %v, want none", m)
	}
	run := ntfRun(t, rig.Env, "MISSED", ntfReason("budget"), ntfCode("AAM-RUN-03"), tlNight(3))
	ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
	ntfMustFlush(t, rig)
	if m := tlSubjects(rig); len(m) != 1 {
		t.Fatalf("after 4 nights: mails = %v, want one", m)
	}
}

// K2 (2.1 B7) through the real OnRunEnd: with the night window 22:00-05:00, a MISSED budget row queued at 05:30
// is queued after the night's stop (the server was off, P225), so three of them send no AAM-RUN-03. With the
// default window (stop 06:00) the same rows are queued in time and the third one mails.
func TestK2_NightWindowDecidesQueuedInTime(t *testing.T) {
	for _, c := range []struct {
		name         string
		start, end   string
		wantMailings int
	}{
		{"window 22:00-05:00: queued after the stop", "22:00", "05:00", 0},
		{"default window: queued in time", "23:00", "06:00", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
			rig.Cfg.NightWindow.Start, rig.Cfg.NightWindow.End = c.start, c.end
			for night := 0; night < 3; night++ {
				due := time.Date(2027, 1, 10+night, 22, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
				rig.Env.Clock.Set(due.Add(7*time.Hour + 30*time.Minute)) // queued at 05:30 the next morning
				run := ntfRun(t, rig.Env, "MISSED", ntfReason("budget"), ntfCode("AAM-RUN-03"),
					func(r *store.NewRun) { r.ScheduledFor = due })
				ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
				ntfMustFlush(t, rig)
			}
			if m := tlSubjects(rig); len(m) != c.wantMailings {
				t.Fatalf("mails = %v, want %d", m, c.wantMailings)
			}
		})
	}
}
