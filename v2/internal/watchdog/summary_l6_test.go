package watchdog_test

// L6 (CLI flow findings 2026-12-04, fix-batch-203): a hand-run `aam watchdog` printed nothing, so nobody could tell
// what it checked. Each pass now hands a one-line summary to Deps.Report.

import (
	"context"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/sched"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

func TestSummaryL6(t *testing.T) {
	cases := []struct {
		name string
		in   watchdog.PassSummary
		want string
	}{
		{"healthy", watchdog.PassSummary{QueryOK: true, Service: winsys.StateRunning, HeartbeatOK: true, HeartbeatAge: 90 * time.Second},
			"Watchdog: service running, heartbeat 1 min old; nothing to do."},
		{"stopped, started", watchdog.PassSummary{QueryOK: true, Service: winsys.StateStopped, Started: true},
			"Watchdog: service stopped, no heartbeat; started AAM Backup."},
		{"start failed", watchdog.PassSummary{QueryOK: true, Service: winsys.StateStopped, StartFailed: true,
			Alerts: []watchdog.AlertKind{watchdog.AlertStartFailed}},
			"Watchdog: service stopped, no heartbeat; could not start AAM Backup; alerts: start_failed."},
		{"frozen, killed", watchdog.PassSummary{QueryOK: true, Service: winsys.StateRunning, HeartbeatOK: true, HeartbeatAge: 40 * time.Minute, Killed: true},
			"Watchdog: service running, heartbeat 40 min old; stopped the frozen AAM Backup process."},
		{"query failed, maintenance", watchdog.PassSummary{Maintenance: true},
			"Watchdog: AAM Backup state not readable, no heartbeat, maintenance flag present; nothing to do."},
		{"heartbeat ahead, missed", watchdog.PassSummary{QueryOK: true, Service: winsys.StateRunning, HeartbeatOK: true, HeartbeatAge: -time.Hour,
			Alerts: []watchdog.AlertKind{watchdog.AlertMissed}},
			"Watchdog: service running, heartbeat dated ahead of the clock; alerts: missed."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := watchdog.Summary(c.in); got != c.want {
				t.Errorf("Summary = %q\n want %q", got, c.want)
			}
		})
	}
}

// TestRunReportsSummaryL6: a real pass over a healthy service calls Report once with the summary line.
func TestRunReportsSummaryL6(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	if err := sched.WriteHeartbeat(r.env.Paths, base.Add(-2*time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	var lines []string
	cfg := r.cfg
	err := watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      r.env.Paths,
		Now:        func() time.Time { return r.now },
		Win:        r.win,
		LoadConfig: func(string) (*config.Config, error) { return &cfg, nil },
		OpenDB:     r.db,
		Notify:     r.ntf,
		Fallback:   r.fb,
		Report:     func(l string) { lines = append(lines, l) },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := "Watchdog: service running, heartbeat 2 min old; nothing to do."
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("Report lines = %q, want [%q]", lines, want)
	}
}
