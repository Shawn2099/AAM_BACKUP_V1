package watchdog_test

// PB1 and the watchdog part of PB2 (review 2026-12-04_stage1_fixplan_review.md s3, s4): the morning check is
// deferred while a clock episode is open and the service is healthy; a missed_due written under a clock that
// was ahead does not keep the missed alert open once the clock is right.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

func setClockState(t *testing.T, db *store.DB, st schedule.ClockState) {
	t.Helper()
	bs, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(context.Background(), store.KeyClockState, string(bs)); err != nil {
		t.Fatal(err)
	}
}

var keyMissed = notify.IncidentKey("stale", "", "", faults.CodeSYS03, "morning")

// pb1Rig: cloud daily 23:00, installed long ago, last night (2 Dec) not backed up, morning of 3 Dec 07:10.
// healthy: the service runs with a fresh heartbeat.
func pb1Rig(t *testing.T, healthy bool) *rig {
	t.Helper()
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = nil
	r.now = time.Date(2026, 12, 3, 7, 10, 0, 0, buildinfo.IST())
	if err := r.env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SetTime(context.Background(), store.KeyInstalledAt, time.Date(2026, 11, 20, 10, 0, 0, 0, buildinfo.IST()))
	}); err != nil {
		t.Fatal(err)
	}
	good := string(status.GoodStatuses()[0])
	insertRun(t, r.env.DB, "cloud", time.Date(2026, 12, 1, 23, 0, 0, 0, buildinfo.IST()), time.Date(2026, 12, 1, 23, 1, 0, 0, buildinfo.IST()), good)
	st := watchdog.NewState()
	st.LastRun = r.now.Add(-10 * time.Minute) // the server was on all night: one missed night is mailed (P226 c)
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		t.Fatal(err)
	}
	if healthy {
		if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
			t.Fatal(err)
		}
		r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	} else {
		r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	}
	return r
}

func openEpisode(now time.Time) schedule.ClockState {
	return schedule.ClockState{LastGood: now.Add(-time.Hour),
		Episode: schedule.ClockEpisode{Open: true, Since: now.Add(-time.Hour), Reason: schedule.ReasonInternetFarOff, Mailed: true}}
}

// PB1: an open episode and a healthy service defer the morning check: no mail, no MissedDue change, no
// LastMorningCheck. The next pass after the episode closed runs it.
func TestPB1MorningCheckDeferredWhileEpisodeOpen(t *testing.T) {
	r := pb1Rig(t, true)
	setClockState(t, r.env.DB, openEpisode(r.now))
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("raised during an open clock episode: %+v", r.ntf.raised)
	}
	if st := r.state(); st.LastMorningCheck != "" || len(st.MissedDue) != 0 {
		t.Fatalf("state written under the gate: %+v", st)
	}

	// Episode closed: the next pass runs the check (the miss is real and the server was on: one mail).
	setClockState(t, r.env.DB, schedule.ClockState{LastGood: r.now})
	r.now = r.now.Add(10 * time.Minute)
	if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.run()
	if len(r.ntf.raised) != 1 || r.ntf.raised[0].Code != faults.CodeSYS03 {
		t.Fatalf("raised after the episode closed = %+v, want one SYS03", r.ntf.raised)
	}
	if r.state().LastMorningCheck != "2026-12-03" {
		t.Fatalf("morning check not recorded after the episode closed: %+v", r.state())
	}
}

// PB1: while gated, a recorded miss is not resolved either (its rows are judged after the episode).
func TestPB1MissedDueNotResolvedWhileGated(t *testing.T) {
	r := pb1Rig(t, true)
	due := time.Date(2026, 12, 1, 23, 0, 0, 0, buildinfo.IST())
	st := r.state()
	st.MissedDue = map[string]time.Time{"cloud": due.Add(-24 * time.Hour)}
	st.LastMorningCheck = "2026-12-03"
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		t.Fatal(err)
	}
	setClockState(t, r.env.DB, openEpisode(r.now))
	r.run()
	for _, k := range r.ntf.closed {
		if k == keyMissed {
			t.Fatalf("missed alert closed under the gate: %v", r.ntf.closed)
		}
	}
	if got := r.state().MissedDue; len(got) != 1 {
		t.Fatalf("MissedDue changed under the gate: %+v", got)
	}
}

// PB1: the gate needs a healthy service (a stale open episode must not silence the watchdog) and a readable
// clock state (a duplicate mail is better than silence).
func TestPB1NotGated(t *testing.T) {
	for name, tc := range map[string]struct {
		healthy bool
		raw     string
	}{
		"episode open, service stopped": {healthy: false},
		"clock state corrupt":           {healthy: true, raw: "{not json"},
		"no clock state":                {healthy: true, raw: "-"},
		"episode closed":                {healthy: true, raw: `{"last_good":"2026-12-03T07:00:00+05:30","episode":{"open":false}}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := pb1Rig(t, tc.healthy)
			switch tc.raw {
			case "":
				setClockState(t, r.env.DB, openEpisode(r.now))
			case "-":
			default:
				if err := r.env.DB.SetSetting(context.Background(), store.KeyClockState, tc.raw); err != nil {
					t.Fatal(err)
				}
			}
			r.run()
			if len(r.ntf.raised) != 1 || r.ntf.raised[0].Code != faults.CodeSYS03 {
				t.Fatalf("raised = %+v, want the morning check's SYS03", r.ntf.raised)
			}
		})
	}
}

// PB2, watchdog: a missed_due dated 30 days ahead (written while the clock was ahead) is dropped once no episode
// is open and the clock is not behind last good; the morning check then closes the alert when nothing is missed.
// During an episode (service not healthy, so not gated) it is kept.
func TestPB2FutureMissedDueDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		episode   bool
		wantClose bool
	}{
		"clock right":  {episode: false, wantClose: true},
		"episode open": {episode: true, wantClose: false},
	} {
		t.Run(name, func(t *testing.T) {
			r := pb1Rig(t, false)
			good := string(status.GoodStatuses()[0])
			due := time.Date(2026, 12, 2, 23, 0, 0, 0, buildinfo.IST())
			insertRun(t, r.env.DB, "cloud", due, due.Add(time.Minute), good) // last night was fine
			st := r.state()
			st.MissedDue = map[string]time.Time{"cloud": r.now.AddDate(0, 0, 30)}
			if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
				t.Fatal(err)
			}
			if tc.episode {
				setClockState(t, r.env.DB, openEpisode(r.now))
			} else {
				setClockState(t, r.env.DB, schedule.ClockState{LastGood: r.now.Add(-time.Minute)})
			}
			r.run()
			closed := false
			for _, k := range r.ntf.closed {
				closed = closed || k == keyMissed
			}
			if closed != tc.wantClose {
				t.Fatalf("missed alert closed = %v, want %v (closed %v, state %+v)", closed, tc.wantClose, r.ntf.closed, r.state())
			}
			if got := len(r.state().MissedDue); (got == 0) != tc.wantClose {
				t.Fatalf("MissedDue = %+v", r.state().MissedDue)
			}
		})
	}
}

// PB1 with the real notifier on the same database: a forward jump has opened the clock episode and its one
// mail (AAM-CLK-03) is out; the watchdog's morning pass adds no second mail (AAM-SYS-03) while the episode is
// open and the service healthy.
func TestPB1RealNotifierOneMailForwardJump(t *testing.T) {
	r := pb1Rig(t, true)
	cfg := r.cfg
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost, cfg.Notifications.SMTPPort = "127.0.0.1", 25
	cfg.Notifications.Sender = "a@firm.test"
	cfg.Notifications.Alerts = []string{"office@firm.test"}
	var subjects []string
	send := func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
		subjects = append(subjects, m.Subject)
		return mail.Result{Outcome: mail.SENT, MessageID: "<m@test>"}
	}
	ntf := notify.New(notify.Deps{DB: r.env.DB, Config: func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil }, Send: send,
		Paths: r.env.Paths, Now: func() time.Time { return r.now }})
	if err := ntf.Raise(context.Background(), notify.Event{Code: faults.CodeCLK03, Vars: map[string]string{"skew": "about 30 days ahead of internet time"}}); err != nil {
		t.Fatal(err)
	}
	setClockState(t, r.env.DB, openEpisode(r.now))
	for i := 0; i < 3; i++ {
		if err := watchdog.Run(context.Background(), watchdog.Deps{
			Paths: r.env.Paths, Now: func() time.Time { return r.now }, Win: r.win,
			LoadConfig: func(string) (*config.Config, error) { return &cfg, nil }, OpenDB: r.db,
			Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil }, MailSend: send,
			Fallback: r.fb,
		}); err != nil {
			t.Fatal(err)
		}
		r.now = r.now.Add(10 * time.Minute)
		if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
			t.Fatal(err)
		}
	}
	if len(subjects) != 1 || len(r.fb.sent) != 0 {
		t.Fatalf("mails = %q, direct = %v; want only the clock mail", subjects, r.fb.sent)
	}
	if inc, _ := r.env.DB.GetIncident(context.Background(), keyMissed); inc != nil {
		t.Fatalf("missed-backup incident stored during the episode: %+v", inc)
	}
}

// The gate rule, pure.
func TestMorningGated(t *testing.T) {
	for _, tc := range []struct {
		open, known, healthy, want bool
	}{
		{open: true, known: true, healthy: true, want: true},
		{open: true, known: true, healthy: false, want: false},
		{open: false, known: true, healthy: true, want: false},
		{open: false, known: false, healthy: true, want: false},
		{open: true, known: false, healthy: true, want: false},
	} {
		if got := watchdog.MorningGated(tc.open, tc.known, tc.healthy); got != tc.want {
			t.Errorf("MorningGated(open %v, known %v, healthy %v) = %v, want %v", tc.open, tc.known, tc.healthy, got, tc.want)
		}
	}
}

// The missed_due tolerance, pure.
func TestDropFutureMissed(t *testing.T) {
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, buildinfo.IST())
	rec := map[string]time.Time{"cloud": now.AddDate(0, 0, 30), "nas": now.Add(-10 * time.Hour)}
	kept, dropped := watchdog.DropFutureMissed(rec, now, true)
	if !dropped || len(kept) != 1 || !kept["nas"].Equal(rec["nas"]) {
		t.Fatalf("tolerated: kept %v dropped %v", kept, dropped)
	}
	kept, dropped = watchdog.DropFutureMissed(rec, now, false)
	if dropped || len(kept) != 2 {
		t.Fatalf("not tolerated: kept %v dropped %v", kept, dropped)
	}
	if len(rec) != 2 {
		t.Fatal("input map changed")
	}
}
