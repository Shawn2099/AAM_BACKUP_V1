package runner_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/verify"
	"aam/internal/store"
)

// p224Rig is a rig with the real weekly rule (cloud: Sunday night) and a clock that follows the test clock.
func p224Rig(t *testing.T, at time.Time) *pipeRig {
	t.Helper()
	chk := fcChecker(t, at)
	g := newPipeRig(t, pipeOpts{clock: chk, nightRule: verify.IsCheckNight})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", g.env.Clock.Now().UTC().Format(http.TimeFormat))
	}))
	t.Cleanup(srv.Close)
	chk.URL = srv.URL
	return g
}

func p224Night(g *pipeRig, at time.Time) (map[string]any, string) {
	g.t.Helper()
	g.env.Clock.Set(at)
	rows := g.nightOccurrence("cloud", at)
	g.run(context.Background(), rows[0])
	d := g.detail(rows[0].ID)
	fc, _ := d["full_check"].(map[string]any)
	due, _ := d["full_check_due"].(string)
	return fc, due
}

// P224 through the real runner path: the server was off on Saturday and Sunday (the cloud check night is
// Sunday). Monday night's run does the missed check, Tuesday's does not (one finished check per cycle).
func TestP224MissedCheckNightRunsNextNight(t *testing.T) {
	ist := buildinfo.IST()
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, ist) } // 6 Dec 2026 is a Sunday
	g := p224Rig(t, at(3, 23))
	// Thursday's good backup, before the missed check night.
	ended := at(4, 1)
	g.seedRow(store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: at(3, 23),
		Status: "SUCCESS", AppVersion: "test", EndedAt: &ended, DetailJSON: "{}"})

	if fc, due := p224Night(g, at(7, 23)); fc == nil || fc["result"] != verify.FullVerified || due != verify.DueMissedNight {
		t.Fatalf("Monday night after the off weekend: full_check %v due %q, want verified/%s", fc, due, verify.DueMissedNight)
	}
	if fc, _ := p224Night(g, at(8, 23)); fc != nil {
		t.Fatalf("Tuesday night: a second check in the same cycle ran: %v", fc)
	}
	if n := len(g.tool.steps("full_check")); n != 1 {
		t.Fatalf("full checks = %d, want 1", n)
	}
	// P226 b: the next regular check night still checks.
	if fc, due := p224Night(g, at(13, 23)); fc == nil || due != verify.DueCheckNight {
		t.Fatalf("next Sunday night: full_check %v due %q, want %s", fc, due, verify.DueCheckNight)
	}
}

// P224: a destination and year with no earlier backup row had no check to miss: its first backups, on any night,
// carry no check until the next regular check night.
func TestP224FirstBackupsAreNotACatchUp(t *testing.T) {
	ist := buildinfo.IST()
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, ist) }
	g := p224Rig(t, at(9, 23))
	for _, d := range []int{9, 10} { // Wednesday, Thursday
		if fc, due := p224Night(g, at(d, 23)); fc != nil || due != "" {
			t.Fatalf("night %d Dec: full_check %v due %q, want none", d, fc, due)
		}
	}
}
