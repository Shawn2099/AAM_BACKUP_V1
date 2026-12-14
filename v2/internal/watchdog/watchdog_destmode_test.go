package watchdog_test

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/notify"
	"aam/internal/winsys"
)

// P165: a manual-only or off destination is never missed by the morning check.
func TestRunMorningCheckSkipsManualAndOff(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "manual"
	r.cfg.NAS = &config.NAS{Schedule: "off"}
	r.now = time.Date(2026, 12, 3, 11, 0, 0, 0, buildinfo.IST())
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("raised = %+v, want nothing for manual and off destinations", r.ntf.raised)
	}
	if st := r.state(); len(st.MissedDue) != 0 || st.LastMorningCheck != "2026-12-03" {
		t.Fatalf("state = %+v", st)
	}
}

// P165: a destination recorded as missed and then switched off leaves the record; the alert resolves.
func TestRunMissedDestinationSwitchedOffResolves(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.now = time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST())
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.run()
	if len(r.ntf.raised) != 1 || r.ntf.raised[0].Code != faults.CodeSYS03 {
		t.Fatalf("raised = %+v, want one SYS03", r.ntf.raised)
	}

	r.cfg.Cloud.Schedule = "off"
	r.now = r.now.Add(time.Hour)
	r.run()
	want := notify.IncidentKey("stale", "", "", faults.CodeSYS03, "morning")
	found := false
	for _, k := range r.ntf.closed {
		found = found || k == want
	}
	if !found || len(r.state().MissedDue) != 0 {
		t.Fatalf("missed alert not resolved after switch-off: closed=%v state=%+v", r.ntf.closed, r.state())
	}
}
