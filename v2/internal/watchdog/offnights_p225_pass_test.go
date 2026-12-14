package watchdog_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

// offRig is a rig for the morning check after nights the server was off (P223, P225, P226 c): one cloud
// destination on daily 23:00, installed long ago, the service stopped and disabled (the pass starts nothing).
func offRig(t *testing.T, now time.Time, lastGoodNight int, prevPass time.Time) *rig {
	t.Helper()
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = nil
	r.now = now
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	if err := r.env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SetTime(context.Background(), store.KeyInstalledAt, time.Date(2026, 11, 20, 10, 0, 0, 0, buildinfo.IST()))
	}); err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 12, lastGoodNight, 23, 0, 0, 0, buildinfo.IST())
	insertRun(t, r.env.DB, "cloud", due, due.Add(5*time.Minute), string(status.GoodStatuses()[0]))
	st := watchdog.NewState()
	st.LastRun = prevPass
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		t.Fatal(err)
	}
	return r
}

func at(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, buildinfo.IST()) }

// One night off, the server really off at the due time: no mail; the next night catches up (P225).
func TestP225_OneNightOffSendsNoMail(t *testing.T) {
	r := offRig(t, at(3, 9, 5), 1, at(2, 16, 55))
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("mail for one night off: %+v", r.ntf.raised)
	}
}

// One night with no backup but the server on (the previous pass is after the due time): P8 mail as before.
func TestP225_OneNightServerOnStillMails(t *testing.T) {
	r := offRig(t, at(3, 9, 5), 1, at(2, 23, 30))
	r.run()
	if len(r.ntf.raised) != 1 {
		t.Fatalf("raised = %+v, want the missed mail", r.ntf.raised)
	}
}

// Two nights off: one mail, listing both.
func TestP225_TwoNightsOffSendOneMail(t *testing.T) {
	r := offRig(t, at(4, 9, 5), 1, at(2, 16, 55))
	r.run()
	if len(r.ntf.raised) != 1 {
		t.Fatalf("raised = %+v, want one mail", r.ntf.raised)
	}
	lg := r.ntf.raised[0].Vars["last_good"]
	if !strings.Contains(lg, "Wed 2 Dec") || !strings.Contains(lg, "Thu 3 Dec") {
		t.Fatalf("last_good = %q, want both nights", lg)
	}
	// A second pass the same morning mails nothing more.
	r.now = r.now.Add(10 * time.Minute)
	r.run()
	if len(r.ntf.raised) != 1 {
		t.Fatalf("second pass raised again: %+v", r.ntf.raised)
	}
}

// Friday 17:00 to Monday 09:00: one mail on Monday morning naming Friday, Saturday and Sunday.
func TestP225_WeekendSendsOneMailOnMonday(t *testing.T) {
	r := offRig(t, at(7, 9, 5), 3, at(4, 16, 55))
	r.run()
	if len(r.ntf.raised) != 1 {
		t.Fatalf("raised = %+v, want one mail", r.ntf.raised)
	}
	lg := r.ntf.raised[0].Vars["last_good"]
	for _, d := range []string{"Fri 4 Dec", "Sat 5 Dec", "Sun 6 Dec"} {
		if !strings.Contains(lg, d) {
			t.Fatalf("last_good = %q, missing %s", lg, d)
		}
	}
}

// A missed night followed by a good night: nothing to mail on the next morning.
func TestP225_MissedNightThenGoodNightSendsNoMail(t *testing.T) {
	r := offRig(t, at(4, 7, 5), 1, at(3, 23, 30))
	due := at(3, 23, 0)
	insertRun(t, r.env.DB, "cloud", due, due.Add(5*time.Minute), string(status.GoodStatuses()[0]))
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("mail after a good night: %+v", r.ntf.raised)
	}
}
