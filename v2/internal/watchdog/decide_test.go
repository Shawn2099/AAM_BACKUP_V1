package watchdog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/winsys"
)

func ist(y int, mo time.Month, d, h, mi int) time.Time {
	return time.Date(y, mo, d, h, mi, 0, 0, buildinfo.IST())
}

// T0 is a Thursday, 10:00 IST.
var t0 = ist(2026, time.December, 3, 10, 0)

// prevPass is a state whose latest pass ran one task period (10 minutes) before t0.
func prevPass() State {
	st := NewState()
	st.LastRun = t0.Add(-10 * time.Minute)
	return st
}

func running(pid uint32, hb time.Time) Input {
	return Input{Now: t0, QueryOK: true, Service: winsys.StateRunning, StartType: "automatic", PID: pid, HeartbeatOK: true, HeartbeatAt: hb, State: prevPass()}
}

// stopped is a service seen stopped for 20 minutes, past StoppedGrace.
func stopped(startType string) Input {
	st := prevPass()
	st.StoppedSince = t0.Add(-20 * time.Minute)
	return Input{Now: t0, QueryOK: true, Service: winsys.StateStopped, StartType: startType, State: st}
}

// staleOnce sets one earlier stale reading of pid 10 minutes before t0 with heartbeat value hb (zero: missing).
func staleOnce(pid uint32, hb time.Time) func(*State) {
	return func(s *State) {
		s.StaleCount, s.StalePID, s.LastStaleAt, s.StaleHeartbeatAt = 1, pid, t0.Add(-10*time.Minute), hb
	}
}

func TestDecideService(t *testing.T) {
	withState := func(in Input, f func(*State)) Input { f(&in.State); return in }
	withNow := func(in Input, now time.Time) Input { in.Now = now; return in }

	cases := []struct {
		name    string
		in      Input
		start   bool
		kill    bool
		alerts  []AlertKind
		healthy bool
		check   func(t *testing.T, p Plan)
	}{
		{
			// Finding H: Windows recovery waits 1, 5 or 15 minutes, the delayed auto-start a few minutes after boot.
			name: "first stopped sighting: wait, record since when",
			in:   Input{Now: t0, QueryOK: true, Service: winsys.StateStopped, StartType: "automatic", State: prevPass()},
			check: func(t *testing.T, p Plan) {
				if !p.State.StoppedSince.Equal(t0) || !p.State.LastStart.IsZero() {
					t.Fatalf("state = %+v", p.State)
				}
			},
		},
		{
			// Finding H, the review's scenario: third crash of the day, Windows waits 15 minutes; within 24 h of the
			// watchdog's own start. Seen stopped 10 minutes: no "stopped again" alert yet.
			name: "stopped 10 min within 24 h of a watchdog start: no alert while Windows recovery may still run",
			in: withState(stopped("automatic"), func(s *State) {
				s.StoppedSince, s.LastStart = t0.Add(-10*time.Minute), t0.Add(-5*time.Hour)
			}),
		},
		{
			name: "stopped 15 min 59 s: still waiting",
			in:   withState(stopped("automatic"), func(s *State) { s.StoppedSince = t0.Add(-StoppedGrace + time.Second) }),
		},
		{
			name: "stopped since a future time (clock went back): timer restarts",
			in:   withState(stopped("automatic"), func(s *State) { s.StoppedSince = t0.Add(time.Hour) }),
			check: func(t *testing.T, p Plan) {
				if !p.State.StoppedSince.Equal(t0) {
					t.Fatalf("StoppedSince = %v", p.State.StoppedSince)
				}
			},
		},
		{
			name:    "running again: stopped timer cleared",
			in:      withState(running(7, t0.Add(-time.Minute)), func(s *State) { s.StoppedSince = t0.Add(-time.Hour) }),
			healthy: true,
			check: func(t *testing.T, p Plan) {
				if !p.State.StoppedSince.IsZero() {
					t.Fatalf("StoppedSince = %v", p.State.StoppedSince)
				}
			},
		},
		{
			name:  "stopped past the grace: starts and records the start",
			in:    stopped("automatic"),
			start: true,
			check: func(t *testing.T, p Plan) {
				if !p.State.LastStart.Equal(t0) {
					t.Fatalf("LastStart = %v, want %v", p.State.LastStart, t0)
				}
			},
		},
		{
			name:   "stopped again within 24 h: no start, one alert",
			in:     withState(stopped("automatic"), func(s *State) { s.LastStart = t0.Add(-23 * time.Hour) }),
			alerts: []AlertKind{AlertStoppedAgain},
			check: func(t *testing.T, p Plan) {
				if !p.State.LastStart.Equal(t0.Add(-23 * time.Hour)) {
					t.Fatalf("LastStart moved to %v", p.State.LastStart)
				}
			},
		},
		{
			name:  "stopped after 24 h: start again",
			in:    withState(stopped("automatic"), func(s *State) { s.LastStart = t0.Add(-24 * time.Hour) }),
			start: true,
		},
		{
			name: "disabled service is never started",
			in:   stopped("disabled"),
		},
		{
			name: "manual service is never started",
			in:   stopped("manual"),
		},
		{
			name: "fresh maintenance flag: no start",
			in:   func() Input { in := stopped("automatic"); in.Maintenance = true; return in }(),
		},
		{
			name: "state file reset this pass: start deferred",
			in:   func() Input { in := stopped("automatic"); in.StateReset = true; return in }(),
		},
		{
			name:   "last start in the future within 24 h (clock went back): treated as recent",
			in:     withState(stopped("automatic"), func(s *State) { s.LastStart = t0.Add(3 * time.Hour) }),
			alerts: []AlertKind{AlertStoppedAgain},
		},
		{
			name:  "last start more than 24 h in the future: ignored, start",
			in:    withState(stopped("automatic"), func(s *State) { s.LastStart = t0.Add(400 * 24 * time.Hour) }),
			start: true,
		},
		{
			name: "service query failed: nothing",
			in:   Input{Now: t0, QueryOK: false, State: NewState()},
		},
		{
			name: "not installed: nothing",
			in:   Input{Now: t0, QueryOK: true, Service: winsys.StateNotInstalled, State: NewState()},
		},
		{
			name:    "running, fresh heartbeat: healthy, count reset",
			in:      withState(running(7, t0.Add(-time.Minute)), staleOnce(7, t0.Add(-45*time.Minute))),
			healthy: true,
			check: func(t *testing.T, p Plan) {
				if p.State.StaleCount != 0 {
					t.Fatalf("StaleCount = %d", p.State.StaleCount)
				}
			},
		},
		{
			name: "one stale heartbeat never kills",
			in:   running(7, t0.Add(-45*time.Minute)),
			check: func(t *testing.T, p Plan) {
				if p.State.StaleCount != 1 || p.State.StalePID != 7 || !p.State.LastStaleAt.Equal(t0) || !p.State.StaleHeartbeatAt.Equal(t0.Add(-45*time.Minute)) {
					t.Fatalf("state = %+v", p.State)
				}
			},
		},
		{
			name: "two stale readings 10 min apart, heartbeat unchanged: kill",
			in:   withState(running(7, t0.Add(-55*time.Minute)), staleOnce(7, t0.Add(-55*time.Minute))),
			kill: true,
			check: func(t *testing.T, p Plan) {
				if p.KillPID != 7 || p.KillAlert != AlertKilledFrozen || p.State.StaleCount != 0 || !p.State.LastFrozenKill.Equal(t0) {
					t.Fatalf("plan = %+v", p)
				}
			},
		},
		{
			name: "missing heartbeat twice in a row kills",
			in: withState(Input{Now: t0, QueryOK: true, Service: winsys.StateRunning, StartType: "automatic", PID: 7, State: prevPass()},
				staleOnce(7, time.Time{})),
			kill: true,
		},
		{
			name: "two stale readings but a new PID: count restarts",
			in:   withState(running(8, t0.Add(-55*time.Minute)), staleOnce(7, t0.Add(-55*time.Minute))),
			check: func(t *testing.T, p Plan) {
				if p.State.StaleCount != 1 || p.State.StalePID != 8 {
					t.Fatalf("state = %+v", p.State)
				}
			},
		},
		{
			name:    "heartbeat dated in the future is not stale",
			in:      withState(running(7, t0.Add(3*time.Hour)), staleOnce(7, t0.Add(-55*time.Minute))),
			healthy: true,
			check: func(t *testing.T, p Plan) {
				if p.State.StaleCount != 0 {
					t.Fatalf("StaleCount = %d", p.State.StaleCount)
				}
			},
		},
		{
			// The clock jumped 2 h forward between two checks: the earlier stale reading is 2 h 10 min old by the
			// new clock, so it does not chain, and the heartbeat (old clock) looks stale once.
			name: "clock jump forward 2 h between checks: one stale reading, no kill",
			in: withState(running(7, t0.Add(-2*time.Hour-time.Minute)), func(s *State) {
				s.StaleCount, s.StalePID, s.LastStaleAt, s.StaleHeartbeatAt = 1, 7, t0.Add(-2*time.Hour-10*time.Minute), t0.Add(-2*time.Hour-time.Minute)
				s.LastRun = t0.Add(-2*time.Hour - 10*time.Minute)
			}),
			check: func(t *testing.T, p Plan) {
				if p.State.StaleCount != 1 {
					t.Fatalf("StaleCount = %d, want 1", p.State.StaleCount)
				}
			},
		},
		{
			name: "stale reading recorded in the future (clock went back): does not chain",
			in:   withState(running(7, t0.Add(-45*time.Minute)), func(s *State) { s.StaleCount, s.StalePID, s.LastStaleAt = 1, 7, t0.Add(time.Hour) }),
			check: func(t *testing.T, p Plan) {
				if p.State.StaleCount != 1 {
					t.Fatalf("StaleCount = %d, want 1", p.State.StaleCount)
				}
			},
		},
		{
			name: "frozen under maintenance flag: not killed",
			in: func() Input {
				in := withState(running(7, t0.Add(-55*time.Minute)), staleOnce(7, t0.Add(-55*time.Minute)))
				in.Maintenance = true
				return in
			}(),
		},
		{
			name: "stop pending first sighting: record, no kill",
			in:   Input{Now: t0, QueryOK: true, Service: winsys.StateStopPending, PID: 9, State: NewState()},
			check: func(t *testing.T, p Plan) {
				if !p.State.StopPendingSince.Equal(t0) {
					t.Fatalf("StopPendingSince = %v", p.State.StopPendingSince)
				}
			},
		},
		{
			name: "stop pending for 5 minutes: no kill",
			in: withState(Input{Now: t0, QueryOK: true, Service: winsys.StateStopPending, PID: 9, State: NewState()},
				func(s *State) { s.StopPendingSince = t0.Add(-5 * time.Minute) }),
		},
		{
			name: "stop pending for 15 minutes: kill",
			in: withState(Input{Now: t0, QueryOK: true, Service: winsys.StateStopPending, PID: 9, State: NewState()},
				func(s *State) { s.StopPendingSince = t0.Add(-15 * time.Minute) }),
			kill: true,
			check: func(t *testing.T, p Plan) {
				if p.KillPID != 9 || p.KillAlert != AlertKilledStopPending || !p.State.StopPendingSince.IsZero() {
					t.Fatalf("plan = %+v", p)
				}
			},
		},
		{
			name: "stop pending since a future time (clock went back): restart the timer",
			in: withState(Input{Now: t0, QueryOK: true, Service: winsys.StateStopPending, PID: 9, State: NewState()},
				func(s *State) { s.StopPendingSince = t0.Add(2 * time.Hour) }),
			check: func(t *testing.T, p Plan) {
				if !p.State.StopPendingSince.Equal(t0) {
					t.Fatalf("StopPendingSince = %v", p.State.StopPendingSince)
				}
			},
		},
		{
			name: "stopped after stop pending: stop-pending timer cleared",
			in:   withState(stopped("disabled"), func(s *State) { s.StopPendingSince = t0.Add(-20 * time.Minute) }),
			check: func(t *testing.T, p Plan) {
				if !p.State.StopPendingSince.IsZero() {
					t.Fatalf("StopPendingSince = %v", p.State.StopPendingSince)
				}
			},
		},
		{
			name:   "clock jump: later pass with a different now keeps the start limit",
			in:     withNow(withState(stopped("automatic"), func(s *State) { s.LastStart = t0 }), t0.Add(2*time.Hour)),
			alerts: []AlertKind{AlertStoppedAgain},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := c.in.State.clone()
			p := Decide(c.in)
			if p.Start != c.start || p.Kill != c.kill {
				t.Fatalf("start=%v kill=%v, want start=%v kill=%v (notes %v)", p.Start, p.Kill, c.start, c.kill, p.Notes)
			}
			if !slices.Equal(p.Alerts, c.alerts) {
				t.Fatalf("alerts = %v, want %v", p.Alerts, c.alerts)
			}
			if p.ServiceHealthy != c.healthy {
				t.Fatalf("healthy = %v, want %v", p.ServiceHealthy, c.healthy)
			}
			if !p.State.LastRun.Equal(c.in.Now) {
				t.Fatalf("LastRun = %v", p.State.LastRun)
			}
			if c.in.State.LastStart != before.LastStart || c.in.State.StaleCount != before.StaleCount {
				t.Fatal("Decide changed its input")
			}
			if c.check != nil {
				c.check(t, p)
			}
		})
	}
}

// Two passes ten minutes apart through Decide alone: the second stale reading kills, the first never.
func TestDecideStaleSequence(t *testing.T) {
	in := running(7, t0.Add(-40*time.Minute))
	p1 := Decide(in)
	if p1.Kill {
		t.Fatal("first stale reading killed")
	}
	in2 := running(7, t0.Add(-40*time.Minute))
	in2.Now = t0.Add(10 * time.Minute)
	in2.State = p1.State
	if p2 := Decide(in2); !p2.Kill {
		t.Fatalf("second stale reading did not kill: %v", p2.Notes)
	}
}

func TestGateUnwritable(t *testing.T) {
	p := Decide(stopped("automatic"))
	if !p.Start {
		t.Fatal("precondition: plan starts")
	}
	g := GateUnwritable(p)
	if g.Start || g.Kill || !slices.Contains(g.Alerts, AlertStateUnwritable) {
		t.Fatalf("gated plan = %+v", g)
	}
	k := Decide(func() Input {
		in := running(7, t0.Add(-55*time.Minute))
		staleOnce(7, t0.Add(-55*time.Minute))(&in.State)
		return in
	}())
	if g := GateUnwritable(k); g.Kill || g.KillPID != 0 {
		t.Fatalf("gated kill plan = %+v", g)
	}
}

func TestMorningDue(t *testing.T) {
	cases := []struct {
		name string
		now  time.Time
		last string
		want bool
	}{
		{"before 07:00", ist(2026, 12, 3, 6, 59), "2026-12-02", false},
		{"first pass at 07:00", ist(2026, 12, 3, 7, 0), "2026-12-02", true},
		{"after 07:00, not yet done", ist(2026, 12, 3, 7, 10), "2026-12-02", true},
		{"twice in one day", ist(2026, 12, 3, 7, 20), "2026-12-03", false},
		{"machine first on at 11:00", ist(2026, 12, 3, 11, 0), "2026-11-28", true},
		{"never run before", ist(2026, 12, 3, 7, 5), "", true},
		{"next day", ist(2026, 12, 4, 7, 1), "2026-12-03", true},
		{"clock went back a day", ist(2026, 12, 2, 8, 0), "2026-12-03", true},
		{"UTC now converts to IST", time.Date(2026, 12, 3, 1, 25, 0, 0, time.UTC), "2026-12-02", false},
		{"UTC now after 07:00 IST", time.Date(2026, 12, 3, 1, 35, 0, 0, time.UTC), "2026-12-02", true},
	}
	for _, c := range cases {
		if got := MorningDue(c.now, c.last, schedule.DefaultWindow()); got != c.want {
			t.Errorf("%s: MorningDue = %v, want %v", c.name, got, c.want)
		}
	}
	if MorningDate(ist(2026, 12, 3, 23, 59)) != "2026-12-03" {
		t.Error("MorningDate")
	}
}

func good() string { return string(status.GoodStatuses()[0]) }

func TestEvaluateDest(t *testing.T) {
	now := ist(2026, 12, 3, 7, 5) // Thursday
	daily := "daily 23:00"
	due := ist(2026, 12, 2, 23, 0)
	weekly := "weekly sun 23:00"
	weeklyDue := ist(2026, 11, 29, 23, 0)
	failed := string(status.Failed)
	runningSt := string(status.Running)

	dl := func(t time.Time) *time.Time { return &t }
	queuedSt := string(status.Queued)
	cases := []struct {
		name      string
		d         DestInput
		installed time.Time
		alive     bool
		missed    bool
		wantDue   time.Time
	}{
		// #46: a RUNNING or QUEUED row is progress only while its deadline (plus grace) is not over.
		{name: "RUNNING from two nights ago, deadline long past (#46)", d: DestInput{Name: "cloud", Schedule: daily, DeadlineGrace: 30 * time.Minute, Rows: []RunRow{{Status: runningSt, StartedAt: due.Add(-48 * time.Hour), DeadlineAt: dl(due.Add(-40 * time.Hour))}}}, alive: true, missed: true, wantDue: due},
		{name: "QUEUED last night, 06:00 deadline over at 07:05 (#46)", d: DestInput{Name: "cloud", Schedule: daily, DeadlineGrace: 30 * time.Minute, Rows: []RunRow{{Status: queuedSt, ScheduledFor: due, DeadlineAt: dl(ist(2026, 12, 3, 6, 0))}}}, alive: true, missed: true, wantDue: due},
		{name: "RUNNING inside its budget (#46)", d: DestInput{Name: "cloud", Schedule: daily, DeadlineGrace: 30 * time.Minute, Rows: []RunRow{{Status: runningSt, StartedAt: due, DeadlineAt: dl(ist(2026, 12, 3, 8, 0))}}}, alive: true, wantDue: due},
		{name: "RUNNING past the deadline but inside the grace (#46)", d: DestInput{Name: "cloud", Schedule: daily, DeadlineGrace: 30 * time.Minute, Rows: []RunRow{{Status: runningSt, StartedAt: due, DeadlineAt: dl(ist(2026, 12, 3, 6, 50))}}}, alive: true, wantDue: due},
		{name: "QUEUED inside its budget (#46)", d: DestInput{Name: "cloud", Schedule: daily, DeadlineGrace: 30 * time.Minute, Rows: []RunRow{{Status: queuedSt, ScheduledFor: due, DeadlineAt: dl(ist(2026, 12, 3, 9, 0))}}}, alive: true, wantDue: due},
		{name: "good run since due", d: DestInput{Name: "cloud", Schedule: daily, Rows: []RunRow{{Status: good(), StartedAt: due}}}, wantDue: due},
		{name: "no rows: missed", d: DestInput{Name: "cloud", Schedule: daily}, missed: true, wantDue: due},
		{name: "only a failed run: missed", d: DestInput{Name: "cloud", Schedule: daily, Rows: []RunRow{{Status: failed, StartedAt: due.Add(time.Minute)}}}, missed: true, wantDue: due},
		{name: "good run started before due does not count", d: DestInput{Name: "cloud", Schedule: daily, Rows: []RunRow{{Status: good(), StartedAt: due.Add(-time.Minute)}}}, missed: true, wantDue: due},
		{name: "run still in progress, service alive (P95)", d: DestInput{Name: "nas", Schedule: daily, Rows: []RunRow{{Status: runningSt, StartedAt: due}}}, alive: true, wantDue: due},
		{name: "long run started before due, still in progress", d: DestInput{Name: "cloud", Schedule: daily, Rows: []RunRow{{Status: runningSt, StartedAt: due.Add(-50 * time.Hour)}}}, alive: true, wantDue: due},
		{name: "RUNNING row but service frozen or stopped: missed", d: DestInput{Name: "nas", Schedule: daily, Rows: []RunRow{{Status: runningSt, StartedAt: due}}}, missed: true, wantDue: due},
		{name: "weekly-only schedule, good run after Sunday", d: DestInput{Name: "cloud", Schedule: weekly, Rows: []RunRow{{Status: good(), StartedAt: weeklyDue.Add(time.Hour)}}}, wantDue: weeklyDue},
		{name: "weekly-only schedule, no run since Sunday: missed", d: DestInput{Name: "cloud", Schedule: weekly}, missed: true, wantDue: weeklyDue},
		{name: "installed after the last due time", d: DestInput{Name: "cloud", Schedule: daily}, installed: ist(2026, 12, 3, 6, 0), wantDue: due},
		{name: "installed before the last due time", d: DestInput{Name: "cloud", Schedule: daily}, installed: ist(2026, 11, 1, 6, 0), missed: true, wantDue: due},
		{name: "first upload continues", d: DestInput{Name: "cloud", Schedule: daily, Rows: []RunRow{{Status: string(status.Partial), Reason: "first_upload", StartedAt: due}}}, wantDue: due},
		{name: "schedule unreadable: missed", d: DestInput{Name: "nas", Schedule: "Daily 23:00"}, missed: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := EvaluateDest(c.d, now, c.installed, c.alive)
			if r.Missed != c.missed || !r.Due.Equal(c.wantDue) || r.Name != c.d.Name {
				t.Fatalf("result = %+v, want missed=%v due=%v", r, c.missed, c.wantDue)
			}
		})
	}
}

func TestFallbackAllowed(t *testing.T) {
	st := NewState()
	if !FallbackAllowed(AlertDBUnreadable, t0, st, true, schedule.DefaultWindow()) {
		t.Fatal("first direct mail refused")
	}
	st.Alerts[string(AlertDBUnreadable)] = t0.Add(-time.Hour)
	if FallbackAllowed(AlertDBUnreadable, t0, st, true, schedule.DefaultWindow()) {
		t.Fatal("second direct mail within a day allowed")
	}
	if !FallbackAllowed(AlertConfigInvalid, t0, st, true, schedule.DefaultWindow()) {
		t.Fatal("another kind refused")
	}
	st.Alerts[string(AlertDBUnreadable)] = t0.Add(-24 * time.Hour)
	if !FallbackAllowed(AlertDBUnreadable, t0, st, true, schedule.DefaultWindow()) {
		t.Fatal("direct mail after a day refused")
	}
	st.Alerts[string(AlertDBUnreadable)] = t0.Add(5 * time.Hour)
	if !FallbackAllowed(AlertDBUnreadable, t0, st, true, schedule.DefaultWindow()) {
		t.Fatal("future last-sent time blocked the mail")
	}
	// No writable state: only in the 07:00-07:10 IST slot.
	for _, c := range []struct {
		now  time.Time
		want bool
	}{
		{ist(2026, 12, 3, 6, 59), false},
		{ist(2026, 12, 3, 7, 0), true},
		{ist(2026, 12, 3, 7, 9), true},
		{ist(2026, 12, 3, 7, 10), true}, // finding K: a pass late by up to 5 minutes still lands in the slot
		{ist(2026, 12, 3, 7, 14), true},
		{ist(2026, 12, 3, 7, 15), false},
		{ist(2026, 12, 3, 10, 0), false},
	} {
		if got := FallbackAllowed(AlertDBUnreadable, c.now, NewState(), false, schedule.DefaultWindow()); got != c.want {
			t.Errorf("unwritable at %s: %v, want %v", c.now.Format("15:04"), got, c.want)
		}
	}
}

func TestMissedVarsAndRecord(t *testing.T) {
	due := ist(2026, 12, 2, 23, 0)
	one := []DestResult{{Name: "cloud", Due: due, Missed: true}, {Name: "nas", Due: due}}
	v := MissedVars(one)
	if v["target"] != "cloud" || !strings.Contains(v["last_good"], "02 Dec 2026 23:00 IST") {
		t.Fatalf("one destination vars = %v", v)
	}
	two := []DestResult{{Name: "nas", Due: due.Add(30 * time.Minute), Missed: true}, {Name: "cloud", Due: due, Missed: true}}
	v = MissedVars(two)
	if v["target"] != "cloud,nas" || !strings.Contains(v["last_good"], "cloud backup") || !strings.Contains(v["last_good"], "NAS backup") {
		t.Fatalf("two destination vars = %v", v)
	}
	if MissedVars([]DestResult{{Name: "cloud"}}) != nil {
		t.Fatal("vars without a miss")
	}

	rec := MergeMissed(nil, two, t0)
	if !rec["cloud"].Equal(due) || !rec["nas"].Equal(due.Add(30*time.Minute)) {
		t.Fatalf("merged = %v", rec)
	}
	// A later miss keeps the earliest due time.
	rec = MergeMissed(rec, []DestResult{{Name: "cloud", Due: due.Add(24 * time.Hour), Missed: true}}, t0)
	if !rec["cloud"].Equal(due) {
		t.Fatalf("merged later = %v", rec)
	}

	configured := map[string]bool{"cloud": true, "nas": true}
	rows := map[string][]RunRow{
		"cloud": {{Status: good(), StartedAt: due.Add(24 * time.Hour)}},
		"nas":   {{Status: string(status.Failed), StartedAt: due.Add(24 * time.Hour)}},
	}
	left := StillMissed(rec, rows, configured)
	if len(left) != 1 || left["nas"].IsZero() {
		t.Fatalf("still missed = %v", left)
	}
	// NAS removed from the settings: it no longer holds the alert open.
	if left := StillMissed(rec, rows, map[string]bool{"cloud": true}); len(left) != 0 {
		t.Fatalf("still missed after NAS removed = %v", left)
	}
}

// The raw Win32 code is still recognised, wrapped or not.
func TestIsAlreadyRunning(t *testing.T) {
	for _, e := range []error{winsys.ErrAlreadyRunning, fmt.Errorf("x: %w", winsys.ErrAlreadyRunning), fmt.Errorf("start: %w", syscall.Errno(1056))} {
		if !isAlreadyRunning(e) {
			t.Errorf("%v not recognised", e)
		}
	}
	if isAlreadyRunning(errors.New("boom")) || isAlreadyRunning(syscall.Errno(5)) {
		t.Error("other errors must not match")
	}
}

// P306: a database timeout alerts only after DBTimeoutAlertPasses passes in a row or DBTimeoutAlertAfter; a
// long gap between passes starts a new count.
func TestDBTimeoutAlert(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 14, 30, 0, 0, time.UTC)
	st := NewState()
	prev := t0.Add(-10 * time.Minute)
	for i := 1; i <= DBTimeoutAlertPasses; i++ {
		now := t0.Add(time.Duration(i-1) * 10 * time.Minute)
		var alert bool
		st, alert = DBTimeoutAlert(st, prev, now)
		prev = now
		if st.DBTimeouts != i || !st.DBTimeoutSince.Equal(t0) {
			t.Fatalf("pass %d: count %d since %v", i, st.DBTimeouts, st.DBTimeoutSince)
		}
		if alert != (i == DBTimeoutAlertPasses) {
			t.Fatalf("pass %d: alert = %v", i, alert)
		}
	}
	// Long gap: a new count.
	st2, alert := DBTimeoutAlert(st, prev, prev.Add(PassGapMax+time.Minute))
	if alert || st2.DBTimeouts != 1 {
		t.Fatalf("after a long gap: alert %v count %d, want no alert and 1", alert, st2.DBTimeouts)
	}
	// The time arm: the second timeout in a row, DBTimeoutAlertAfter after the first (passes PassGapMax apart),
	// alerts before the pass count is reached.
	s := NewState()
	s.DBTimeouts, s.DBTimeoutSince = 1, t0
	out, alert := DBTimeoutAlert(s, t0.Add(DBTimeoutAlertAfter-PassGapMax), t0.Add(DBTimeoutAlertAfter))
	if !alert || out.DBTimeouts != 2 {
		t.Fatalf("timeouts for DBTimeoutAlertAfter: alert %v count %d, want an alert at count 2", alert, out.DBTimeouts)
	}
	// The input state is not changed.
	if s.DBTimeouts != 1 {
		t.Fatal("DBTimeoutAlert changed its input")
	}
}
