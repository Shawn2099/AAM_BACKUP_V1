package watchdog_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/winsys"
)

// K2 (2.1 B7) through the real watchdog pass: the morning check follows window.end (one hour after it).
func TestK2_PassMorningCheckFollowsWindowEnd(t *testing.T) {
	cases := []struct {
		name       string
		start, end string
		now        time.Time
		wantRan    bool
	}{
		{"window ends 05:00: check at 06:02", "22:00", "05:00", time.Date(2026, 12, 3, 6, 2, 0, 0, buildinfo.IST()), true},
		{"default window: not yet at 06:02", "23:00", "06:00", time.Date(2026, 12, 3, 6, 2, 0, 0, buildinfo.IST()), false},
		{"window ends 07:00: not yet at 07:02", "23:00", "07:00", time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST()), false},
		{"window ends 07:00: check at 08:02", "23:00", "07:00", time.Date(2026, 12, 3, 8, 2, 0, 0, buildinfo.IST()), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.cfg.Cloud.Schedule = "daily 22:00"
			r.cfg.NAS = nil
			r.cfg.NightWindow.Start, r.cfg.NightWindow.End = c.start, c.end
			r.now = c.now
			r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
			r.run()
			ran := r.state().LastMorningCheck == "2026-12-03"
			if ran != c.wantRan {
				t.Fatalf("morning check ran = %v, want %v (raised %+v)", ran, c.wantRan, r.ntf.raised)
			}
			if c.wantRan && (len(r.ntf.raised) != 1 || r.ntf.raised[0].Code != faults.CodeSYS03) {
				t.Fatalf("raised = %+v, want one SYS03 (no backup last night)", r.ntf.raised)
			}
		})
	}
}

// K2 (2.1 B7) through the real watchdog pass: the morning check reads MISSED budget rows with the configured
// window. Two nights due at 22:00 whose rows were queued at 05:30 the next morning: for the window 22:00-05:00
// they were queued after the stop, so two nights were not run and one mail names them (P225); for the default
// window they were queued in time, nights that ran out of time, which AAM-RUN-03 handles, not the watchdog.
func TestK2_PassOffNightsUseConfiguredWindow(t *testing.T) {
	for _, c := range []struct {
		name       string
		start, end string
		wantMail   bool
	}{
		{"window 22:00-05:00", "22:00", "05:00", true},
		{"default window", "23:00", "06:00", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := offRig(t, at(4, 9, 5), 1, at(3, 23, 30))
			r.cfg.Cloud.Schedule = "daily 22:00"
			r.cfg.NightWindow.Start, r.cfg.NightWindow.End = c.start, c.end
			ctx := context.Background()
			reason := "budget"
			for _, d := range []int{2, 3} {
				r.env.Clock.Set(at(d+1, 5, 30)) // enqueued_at
				if err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
					_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled",
						ScheduledFor: at(d, 22, 0), Status: string(status.Missed), StatusReason: &reason})
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			r.run()
			if got := len(r.ntf.raised) == 1 && r.ntf.raised[0].Code == faults.CodeSYS03; got != c.wantMail {
				t.Fatalf("missed mail = %v, want %v (raised %+v)", got, c.wantMail, r.ntf.raised)
			}
		})
	}
}
