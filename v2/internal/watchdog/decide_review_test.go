package watchdog

import (
	"errors"
	"slices"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/winsys"
)

// Tests for the findings of docs/reviews/2026-12-03_phaseA_watchdog_review.md, one group per finding.

// pass runs Decide for a running service with pid 1234 at now, feeding the previous plan's state.
func runPass(t *testing.T, st State, now time.Time, hbOK bool, hb time.Time) Plan {
	t.Helper()
	return Decide(Input{Now: now, QueryOK: true, Service: winsys.StateRunning, StartType: "automatic", PID: 1234,
		HeartbeatOK: hbOK, HeartbeatAt: hb, State: st})
}

// Finding A, the review's scenario: a laptop resumes at 10:09:30; the catch-up pass reads the heartbeat from
// before the sleep; the 10:10:00 repetition runs 30 s later and sees the same old heartbeat. No kill. The next
// pass at 10:20 kills only if the heartbeat still has not moved.
func TestFindingA_WakeFromSleepNoKill(t *testing.T) {
	sleepAt := ist(2026, 12, 3, 1, 0)
	hb := sleepAt.Add(-time.Minute)
	st := NewState()
	st.LastRun = sleepAt

	p1 := runPass(t, st, ist(2026, 12, 3, 10, 9).Add(30*time.Second), true, hb)
	if p1.Kill || p1.State.StaleCount != 1 {
		t.Fatalf("catch-up pass: kill=%v count=%d", p1.Kill, p1.State.StaleCount)
	}
	p2 := runPass(t, p1.State, ist(2026, 12, 3, 10, 10), true, hb)
	if p2.Kill {
		t.Fatalf("second pass 30 s later killed: %v", p2.Notes)
	}
	if p2.State.StaleCount != 1 || !p2.State.LastStaleAt.Equal(p1.State.LastStaleAt) {
		t.Fatalf("a too-soon reading must neither count nor reset: %+v", p2.State)
	}
	// The service resumed and wrote a heartbeat: healthy, no kill.
	if p3 := runPass(t, p2.State, ist(2026, 12, 3, 10, 20), true, ist(2026, 12, 3, 10, 19)); p3.Kill || !p3.ServiceHealthy {
		t.Fatalf("resumed service: kill=%v healthy=%v", p3.Kill, p3.ServiceHealthy)
	}
	// Truly frozen: the heartbeat is still the one from before the sleep 10.5 minutes later: kill.
	if p3 := runPass(t, p2.State, ist(2026, 12, 3, 10, 20), true, hb); !p3.Kill {
		t.Fatalf("frozen service not killed on the second reading 10.5 min later: %v", p3.Notes)
	}
}

func TestFindingA_ChainRules(t *testing.T) {
	hb := t0.Add(-55 * time.Minute)
	cases := []struct {
		name  string
		st    func(*State)
		now   time.Time
		hbOK  bool
		hb    time.Time
		kill  bool
		count int
	}{
		{name: "hand-run pass 2 min after a stale reading: not counted", st: staleOnce(1234, hb), now: t0.Add(-8 * time.Minute), hbOK: true, hb: hb, count: 1},
		{name: "exactly 5 min after: counts, kill", st: func(s *State) {
			staleOnce(1234, hb)(s)
			s.LastStaleAt, s.LastRun = t0.Add(-5*time.Minute), t0.Add(-5*time.Minute)
		}, now: t0, hbOK: true, hb: hb, kill: true},
		{name: "heartbeat moved but still stale: new count", st: staleOnce(1234, hb), now: t0, hbOK: true, hb: hb.Add(2 * time.Minute), count: 1},
		{name: "heartbeat missing, then present: new count", st: staleOnce(1234, time.Time{}), now: t0, hbOK: true, hb: hb, count: 1},
		{name: "heartbeat present, then missing: new count", st: staleOnce(1234, hb), now: t0, hbOK: false, count: 1},
		{name: "first pass after a 20 min gap (sleep): never the second reading", st: func(s *State) {
			staleOnce(1234, hb)(s)
			s.LastStaleAt, s.LastRun = t0.Add(-20*time.Minute), t0.Add(-20*time.Minute)
		}, now: t0, hbOK: true, hb: hb, count: 1},
		{name: "previous pass dated in the future (clock went back): new count", st: func(s *State) {
			staleOnce(1234, hb)(s)
			s.LastRun = t0.Add(time.Hour)
		}, now: t0, hbOK: true, hb: hb, count: 1},
		{name: "state from an older build without the heartbeat value: new count", st: func(s *State) {
			s.StaleCount, s.StalePID, s.LastStaleAt = 1, 1234, t0.Add(-10*time.Minute)
		}, now: t0, hbOK: true, hb: hb, count: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := prevPass()
			c.st(&st)
			p := runPass(t, st, c.now, c.hbOK, c.hb)
			if p.Kill != c.kill {
				t.Fatalf("kill = %v, want %v (%v)", p.Kill, c.kill, p.Notes)
			}
			if !c.kill && p.State.StaleCount != c.count {
				t.Fatalf("count = %d, want %d (%v)", p.State.StaleCount, c.count, p.Notes)
			}
		})
	}
}

// Finding I: a heartbeat that cannot be written looks like a freeze. The first freeze is killed; a second one
// within 24 h is alerted (SVC03) and not killed, so the service is not killed every 20 minutes.
func TestFindingI_OneFrozenKillPer24h(t *testing.T) {
	st := prevPass()
	staleOnce(1234, time.Time{})(&st)
	st.LastFrozenKill = t0.Add(-40 * time.Minute)
	p := runPass(t, st, t0, false, time.Time{})
	if p.Kill || !slices.Equal(p.Alerts, []AlertKind{AlertFrozenAgain}) {
		t.Fatalf("second freeze within 24 h: kill=%v alerts=%v", p.Kill, p.Alerts)
	}
	if AlertFrozenAgain.Code() != "AAM-SVC-03" {
		t.Fatalf("frozen-again code = %s", AlertFrozenAgain.Code())
	}
	st.LastFrozenKill = t0.Add(-24 * time.Hour)
	if p := runPass(t, st, t0, false, time.Time{}); !p.Kill {
		t.Fatalf("freeze 24 h after the last kill not killed: %v", p.Notes)
	}
	// A kill time far in the future (clock went back over a day) is ignored.
	st.LastFrozenKill = t0.Add(48 * time.Hour)
	if p := runPass(t, st, t0, false, time.Time{}); !p.Kill {
		t.Fatalf("future kill time blocked the kill: %v", p.Notes)
	}
}

// Finding L: after a clock step back, a heartbeat dated more than 30 min ahead that does not change from one
// pass to the next is stale; one that changes, or is less than 30 min ahead, is fresh.
func TestFindingL_FutureHeartbeat(t *testing.T) {
	ahead := t0.Add(3 * time.Hour)
	cases := []struct {
		name     string
		at, prev time.Time
		fresh    bool
	}{
		{"3 h ahead, first seen", ahead, time.Time{}, true},
		{"3 h ahead, same as last pass", ahead, ahead, false},
		{"3 h ahead, changed since last pass", ahead, ahead.Add(-time.Minute), true},
		{"20 min ahead, same as last pass", t0.Add(20 * time.Minute), t0.Add(20 * time.Minute), true},
		{"30 min old", t0.Add(-30 * time.Minute), time.Time{}, true},
		{"31 min old", t0.Add(-31 * time.Minute), time.Time{}, false},
	}
	for _, c := range cases {
		if got := HeartbeatFresh(true, c.at, t0, c.prev); got != c.fresh {
			t.Errorf("%s: fresh = %v, want %v", c.name, got, c.fresh)
		}
	}
	// Three passes ten minutes apart with the same future heartbeat: seen, stale 1, stale 2 -> kill.
	st := prevPass()
	p1 := runPass(t, st, t0, true, ahead)
	if !p1.ServiceHealthy {
		t.Fatalf("first sighting not healthy: %v", p1.Notes)
	}
	p2 := runPass(t, p1.State, t0.Add(10*time.Minute), true, ahead)
	if p2.ServiceHealthy || p2.Kill || p2.State.StaleCount != 1 {
		t.Fatalf("second pass: healthy=%v kill=%v count=%d", p2.ServiceHealthy, p2.Kill, p2.State.StaleCount)
	}
	if p3 := runPass(t, p2.State, t0.Add(20*time.Minute), true, ahead); !p3.Kill {
		t.Fatalf("frozen service with a future heartbeat not killed: %v", p3.Notes)
	}
}

// Finding E: a state file that could not be read leaves the content unknown: nothing is started or killed.
func TestFindingE_StateUnreadableNoAction(t *testing.T) {
	in := stopped("automatic")
	in.StateUnreadable = true
	if p := Decide(in); p.Start {
		t.Fatalf("started with an unreadable state: %v", p.Notes)
	}
	k := running(1234, t0.Add(-55*time.Minute))
	staleOnce(1234, t0.Add(-55*time.Minute))(&k.State)
	k.StateUnreadable = true
	if p := Decide(k); p.Kill || p.KillPID != 0 {
		t.Fatalf("killed with an unreadable state: %v", p.Notes)
	}
}

// Finding F: a maintenance flag that exists but cannot be read counts as present, unless its file time shows
// it is older than the flag's maximum age.
func TestFindingF_MaintenanceActive(t *testing.T) {
	maxAge := 2 * time.Hour
	readErr := errors.New("sharing violation")
	cases := []struct {
		name  string
		fresh bool
		err   error
		mod   time.Time
		want  bool
	}{
		{"read, fresh", true, nil, time.Time{}, true},
		{"read, old", false, nil, time.Time{}, false},
		{"unreadable, file time unknown", false, readErr, time.Time{}, true},
		{"unreadable, written a minute ago (upgrade writing it)", false, readErr, t0.Add(-time.Minute), true},
		{"unreadable, file 3 h old", false, readErr, t0.Add(-3 * time.Hour), false},
		{"unreadable, file 3 h in the future", false, readErr, t0.Add(3 * time.Hour), false},
	}
	for _, c := range cases {
		if got := MaintenanceActive(c.fresh, c.err, c.mod, t0, maxAge); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// And the decision under it: no start, no kill.
	in := stopped("automatic")
	in.Maintenance = MaintenanceActive(false, readErr, time.Time{}, t0, maxAge)
	if p := Decide(in); p.Start {
		t.Fatal("started while an unreadable maintenance flag exists")
	}
	sp := Input{Now: t0, QueryOK: true, Service: winsys.StateStopPending, PID: 9, State: prevPass(), Maintenance: in.Maintenance}
	sp.State.StopPendingSince = t0.Add(-15 * time.Minute)
	if p := Decide(sp); p.Kill {
		t.Fatal("killed a stop-pending service while an unreadable maintenance flag exists")
	}
}

// Finding J: no SYS11 for a database the new program has not migrated yet, nor under a maintenance flag.
func TestFindingJ_DBOpenAlert(t *testing.T) {
	if DBOpenAlert(true, false) || DBOpenAlert(false, true) || DBOpenAlert(true, true) {
		t.Fatal("alert for a not-migrated database or under maintenance")
	}
	if !DBOpenAlert(false, false) {
		t.Fatal("no alert for an unreadable database")
	}
}

// Finding N: a service stuck in START_PENDING is alerted after 30 minutes and never killed.
func TestFindingN_StartPending(t *testing.T) {
	sp := func(since time.Time) Input {
		st := prevPass()
		st.StartPendingSince = since
		return Input{Now: t0, QueryOK: true, Service: winsys.StateStartPending, StartType: "automatic", PID: 9, State: st}
	}
	if p := Decide(sp(time.Time{})); p.Kill || len(p.Alerts) != 0 || !p.State.StartPendingSince.Equal(t0) {
		t.Fatalf("first sighting: %+v", p)
	}
	if p := Decide(sp(t0.Add(-20 * time.Minute))); p.Kill || len(p.Alerts) != 0 {
		t.Fatalf("20 min: %+v", p)
	}
	p := Decide(sp(t0.Add(-31 * time.Minute)))
	if p.Kill || p.Start || !slices.Equal(p.Alerts, []AlertKind{AlertStartStuck}) || AlertStartStuck.Code() != "AAM-SVC-01" {
		t.Fatalf("31 min: kill=%v alerts=%v", p.Kill, p.Alerts)
	}
	if status.ReasonFirstUpload != "first_upload" {
		t.Fatal("first upload reason changed")
	}
}

// Finding B, the review's scenario: NAS due 02:00 and cloud due 03:00; at 07:00 the NAS run (or a long first
// upload) still runs and the cloud occurrence is QUEUED behind it. Not missed while the service is alive.
func TestFindingB_QueuedNotMissed(t *testing.T) {
	now := ist(2026, 12, 3, 7, 0)
	cloudDue := ist(2026, 12, 3, 3, 0)
	queued := string(status.Queued)
	cases := []struct {
		name   string
		rows   []RunRow
		alive  bool
		missed bool
	}{
		{"queued for this due time, service alive", []RunRow{{Status: queued, ScheduledFor: cloudDue}}, true, false},
		{"queued for this due time, service frozen or stopped", []RunRow{{Status: queued, ScheduledFor: cloudDue}}, false, true},
		{"queued for an older due time only", []RunRow{{Status: queued, ScheduledFor: cloudDue.Add(-24 * time.Hour)}}, true, true},
		{"queued row without a scheduled time", []RunRow{{Status: queued}}, true, true},
	}
	for _, c := range cases {
		r := EvaluateDest(DestInput{Name: "cloud", Schedule: "daily 03:00", Rows: c.rows}, now, time.Time{}, c.alive)
		if r.Missed != c.missed {
			t.Errorf("%s: missed = %v, want %v (%s)", c.name, r.Missed, c.missed, r.Why)
		}
	}
}

// Finding D: kill mails stay pending until sent; after a day they are dropped.
func TestFindingD_PendingDue(t *testing.T) {
	pending := map[string]time.Time{
		string(AlertKilledFrozen):      t0.Add(-time.Hour),
		string(AlertKilledStopPending): t0.Add(-25 * time.Hour),
	}
	try, drop := PendingDue(pending, t0)
	if !slices.Equal(try, []AlertKind{AlertKilledFrozen}) || !slices.Equal(drop, []AlertKind{AlertKilledStopPending}) {
		t.Fatalf("try=%v drop=%v", try, drop)
	}
	try, drop = PendingDue(map[string]time.Time{string(AlertKilledFrozen): t0.Add(48 * time.Hour)}, t0)
	if len(try) != 1 || len(drop) != 0 {
		t.Fatalf("future kill time: try=%v drop=%v", try, drop)
	}
	if !AlertKilledFrozen.IsKillAlert() || AlertStoppedAgain.IsKillAlert() {
		t.Fatal("IsKillAlert")
	}
}
