package app

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/tempenv"
)

// clockAuditRow queues one "Verify Now" row of the cloud and installs the fake rclone that answers it cleanly.
func clockAuditRow(t *testing.T, env *tempenv.Env) (int64, string) {
	t.Helper()
	now := env.Clock.Now()
	id := c20cInsertQueued(t, env, store.NewRun{
		Job: "weekly_audit", Target: "cloud", FY: c20cAuditFY, PassOrder: 1,
		Trigger: "manual", ScheduledFor: now, DeadlineAt: c20cPtrTime(now.Add(6 * time.Hour)),
		Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
	})
	day, leaf := runlog.Name(now, "weekly_audit", "cloud", c20cAuditFY, id)
	diffPath := filepath.Join(env.Paths.RunLogsDir(), day, leaf, "diff.txt")
	calls := c20cInstallFakeRclone(t, env, []testsupport.Rule{{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"}, {
		Cmd: "check", Exit: 0, WriteFiles: []testsupport.FileSpec{{Path: diffPath, Body: "= a.txt\n"}},
	}})
	return id, calls
}

func checkRan(t *testing.T, calls string) bool {
	t.Helper()
	for _, c := range testsupport.Calls(t, calls) {
		if len(c.Argv) > 0 && c.Argv[0] == "check" {
			return true
		}
	}
	return false
}

func noClockIncident(t *testing.T, env *tempenv.Env) {
	t.Helper()
	open, err := env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, inc := range open {
		if inc.Class == "clock" {
			t.Fatalf("clock incident opened: %+v", inc)
		}
	}
}

// Through the composed app, a clock that is not judged wrong does not stop "Verify Now": without internet time
// (P166 (7)) and 30 minutes off internet time (P188: no mail, runs) the check runs and no clock incident opens.
func TestComposedClockRunsWhenNotWrong(t *testing.T) {
	for name, answer := range map[string]func(env *tempenv.Env) func(w http.ResponseWriter){
		"no internet time": func(*tempenv.Env) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) { w.Header()["Date"] = nil }
		},
		"30 min off": func(env *tempenv.Env) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) {
				w.Header().Set("Date", env.Clock.Now().Add(30*time.Minute).UTC().Format(http.TimeFormat))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := c20cEnv(t)
			sink := c20cSink(t)
			cfg := c20cConfig(env, sink)
			c20cSeedGoodCloudBackup(t, env, c20cBaselineFY)
			id, calls := clockAuditRow(t, env)
			var hits atomic.Int64
			chk := acClock(t, &hits, answer(env))
			a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
				c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}})
			if err != nil {
				t.Fatalf("compose: %v", err)
			}
			row := c20cRunUntilTerminal(t, env, a, id)
			if hits.Load() == 0 {
				t.Fatal("the clock checker was never asked")
			}
			if row.Status != string(status.Verified) || !checkRan(t, calls) {
				t.Fatalf("row = %s fault %v, want VERIFIED with the check run", row.Status, row.FaultCode)
			}
			noClockIncident(t, env)
		})
	}
}

// P188 through the composed app: a clock 2 hours off pauses ("Verify Now" ends FAILED AAM-CLK-03), the one clock
// incident is open with its {skew} (the row's own raise does not wipe it), and the composed scheduler queues
// nothing. When internet time agrees again, the next scheduler check ends the episode and closes the incident.
func TestComposedClockFarOffPausesAndResumes(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	c20cSeedGoodCloudBackup(t, env, c20cBaselineFY)
	id, _ := clockAuditRow(t, env)

	var off atomic.Int64
	off.Store(int64(2 * time.Hour))
	var hits atomic.Int64
	chk := acClock(t, &hits, func(w http.ResponseWriter) {
		w.Header().Set("Date", env.Clock.Now().Add(time.Duration(off.Load())).UTC().Format(http.TimeFormat))
	})
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
		c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	key := notify.IncidentKey("clock", "", "", faults.CodeCLK03, "")
	row, inc := acRunUntilIncident(t, env, a, id, key)
	if row.Status != string(status.Failed) || row.FaultCode == nil || *row.FaultCode != faults.CodeCLK03 {
		t.Fatalf("row = (%s, %v), want (FAILED, %s)", row.Status, row.FaultCode, faults.CodeCLK03)
	}
	if inc == nil || inc.ClosedAt != nil {
		t.Fatalf("incident %s = %+v, want open", key, inc)
	}
	if cur, err := env.DB.GetIncident(context.Background(), key); err != nil || cur == nil || !strings.Contains(cur.DetailJSON, "2 h 0 min behind internet time") {
		t.Errorf("incident detail = %+v (%v), want the skew", cur, err)
	}
	if !a.ClockWatch.Paused(context.Background()) {
		t.Fatal("the composed clock watcher does not report the pause")
	}
	env.Clock.Advance(4 * time.Minute) // past the scheduler's startup grace
	if rep := a.Sched.Tick(context.Background()); rep.Skipped != "clock_paused" {
		t.Fatalf("composed scheduler tick = %+v, want skipped clock_paused", rep)
	}

	// The clock is put right: the next full check (here a run start; the scheduler's recheck waits 5 minutes of
	// real running time) ends the episode and closes the incident, and the scheduler queues again.
	off.Store(0)
	env.Clock.Advance(6 * time.Minute)
	if r := a.ClockWatch.Check(context.Background(), env.Clock.Now(), time.Time{}, clockcheck.ForBackup); r.Kind != clockcheck.KindOK {
		t.Fatalf("check after the clock is right = %+v, want OK", r)
	}
	if rep := a.Sched.Tick(context.Background()); rep.Skipped == "clock_paused" {
		t.Fatalf("tick after the clock is right still paused: %+v", rep)
	}
	if cur, err := env.DB.GetIncident(context.Background(), key); err != nil || cur == nil || cur.ClosedAt == nil {
		t.Fatalf("incident after recovery = %+v (%v), want closed", cur, err)
	}
}

// The composed app shares one clock watcher between the scheduler, the runner and maintenance.
func TestComposedClockWatcherWired(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	var hits atomic.Int64
	chk := acClock(t, &hits, func(w http.ResponseWriter) { w.Header()["Date"] = nil })
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
		c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	if a.ClockWatch == nil {
		t.Fatal("no clock watcher composed")
	}
	if r := a.ClockWatch.Check(context.Background(), env.Clock.Now(), time.Time{}, clockcheck.ForBackup); r.Kind != clockcheck.KindUnverified {
		t.Fatalf("offline check = %+v, want UNVERIFIED", r)
	}
	if hits.Load() == 0 {
		t.Fatal("the composed watcher does not use the composed internet time checker")
	}
}
