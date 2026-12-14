package app

// Review C2: with the running-time seam set (lab, fake clocks) the startup grace follows that seam, not the
// wall clock. A clock that steps back while the service runs must not leave the scheduler in startup_grace.

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
)

func TestClockStepBackWhileRunningIsNotStartupGrace(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	ctx := context.Background()
	var hits atomic.Int64
	chk := acClock(t, &hits, func(w http.ResponseWriter) { w.Header()["Date"] = nil }) // offline
	var run time.Duration                                                              // running time, advanced by the test
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
		c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}, mono: func() time.Duration { return run }})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	step := func(d time.Duration) {
		env.Clock.Advance(d)
		run += d
	}

	if rep := a.Sched.Tick(ctx); rep.Skipped != "startup_grace" {
		t.Fatalf("tick at start = %+v, want startup_grace", rep)
	}
	step(4 * time.Minute)
	if rep := a.Sched.Tick(ctx); rep.Skipped == "startup_grace" {
		t.Fatalf("tick after the grace = %+v", rep) // also saves the last good time
	}
	step(time.Minute)
	a.Sched.Tick(ctx)

	// The clock steps back 2 days while the service runs; running time only moves on.
	env.Clock.Set(env.Clock.Now().AddDate(0, 0, -2))
	run += time.Minute
	rep := a.Sched.Tick(ctx)
	if rep.Skipped != "clock_paused" {
		t.Fatalf("tick after the step back = %+v, want clock_paused (not startup_grace)", rep)
	}
	if err := a.Notify.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	inc, _ := env.DB.GetIncident(ctx, notify.IncidentKey("clock", "", "", faults.CodeCLK03, ""))
	if inc == nil || inc.ClosedAt != nil {
		t.Fatalf("clock incident = %+v, want one open %s", inc, faults.CodeCLK03)
	}
}
