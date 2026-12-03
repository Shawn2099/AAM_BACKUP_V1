package app

import (
	"context"
	"errors"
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

// clockAuditRow queues one "Verify now" row of the cloud and installs the fake rclone that answers it cleanly.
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

// timeOpsRecorder counts the two time actions the composed clock watcher takes.
type timeOpsRecorder struct {
	roleReads, starts, resyncs atomic.Int64
}

func (r *timeOpsRecorder) ops(dc bool, roleErr error) *timeOps {
	return &timeOps{
		isDC: func(context.Context) (bool, error) {
			r.roleReads.Add(1)
			return dc, roleErr
		},
		start:  func(context.Context) error { r.starts.Add(1); return nil },
		resync: func(context.Context) error { r.resyncs.Add(1); return nil },
		settle: time.Millisecond,
	}
}

// P166 (7) through the composed app: without internet time "Verify now" runs its check like a backup, and no
// clock incident is opened.
func TestComposedClockNoInternetRunsCheck(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	c20cSeedGoodCloudBackup(t, env, c20cBaselineFY)
	id, calls := clockAuditRow(t, env)

	var hits atomic.Int64
	chk := acClock(t, &hits, func(w http.ResponseWriter) { w.Header()["Date"] = nil })
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
		c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	row := c20cRunUntilTerminal(t, env, a, id)
	if hits.Load() == 0 {
		t.Fatal("the clock checker was never asked")
	}
	if row.Status != string(status.Verified) {
		t.Fatalf("row = %s fault %v, want VERIFIED: offline, the check runs (P166 (7))", row.Status, row.FaultCode)
	}
	ran := false
	for _, c := range testsupport.Calls(t, calls) {
		if len(c.Argv) > 0 && c.Argv[0] == "check" {
			ran = true
		}
	}
	if !ran {
		t.Fatal("rclone check did not run")
	}
	open, err := env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, inc := range open {
		if inc.Class == "clock" {
			t.Fatalf("clock incident opened without internet time: %+v", inc)
		}
	}
}

// P171 through the composed app: on a domain controller, on a machine whose domain role cannot be read, and with
// no role reader wired, a clock 2 hours off never starts the Windows Time service and never resyncs. The run is
// paused (here "Verify now" ends FAILED AAM-CLK-03) and the one clock incident is open with its {skew}. On a
// machine that is not a domain controller the same clock gets exactly one start and one resync (P166 (5)) and,
// still wrong after it, the same pause.
func TestComposedClockDomainControllerNeverChangesTime(t *testing.T) {
	cases := []struct {
		name        string
		ops         func(r *timeOpsRecorder) *timeOps
		wantActions int64
		wantRead    bool
	}{
		{"domain controller", func(r *timeOpsRecorder) *timeOps { return r.ops(true, nil) }, 0, true},
		{"role unreadable", func(r *timeOpsRecorder) *timeOps { return r.ops(false, errors.New("WMI down")) }, 0, true},
		{"no role reader", func(*timeOpsRecorder) *timeOps { return nil }, 0, false},
		{"not a domain controller", func(r *timeOpsRecorder) *timeOps { return r.ops(false, nil) }, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := c20cEnv(t)
			sink := c20cSink(t)
			cfg := c20cConfig(env, sink)
			c20cSeedGoodCloudBackup(t, env, c20cBaselineFY)
			id, _ := clockAuditRow(t, env)

			var hits atomic.Int64
			chk := acClock(t, &hits, func(w http.ResponseWriter) {
				w.Header().Set("Date", env.Clock.Now().Add(2*time.Hour).UTC().Format(http.TimeFormat))
			})
			rec := &timeOpsRecorder{}
			a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
				c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}, timeOps: tc.ops(rec)})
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
			// The row's own end (FAILED AAM-CLK-03) must not wipe the watcher's {skew}.
			if cur, err := env.DB.GetIncident(context.Background(), key); err != nil || cur == nil || !strings.Contains(cur.DetailJSON, "2 h 0 min behind internet time") {
				t.Errorf("incident detail = %+v (%v), want the skew", cur, err)
			}
			if got := rec.starts.Load(); got != tc.wantActions {
				t.Errorf("time service starts = %d, want %d", got, tc.wantActions)
			}
			if got := rec.resyncs.Load(); got != tc.wantActions {
				t.Errorf("resyncs = %d, want %d", got, tc.wantActions)
			}
			if tc.wantRead && rec.roleReads.Load() == 0 {
				t.Error("the domain role was never read")
			}
			// The pause is the composed scheduler's too: it queues nothing while the clock is wrong (P160).
			if !a.ClockWatch.Paused(context.Background()) {
				t.Error("the composed clock watcher does not report the pause")
			}
			env.Clock.Advance(4 * time.Minute) // past the scheduler's startup grace
			if rep := a.Sched.Tick(context.Background()); rep.Skipped != "clock_paused" {
				t.Errorf("composed scheduler tick = %+v, want skipped clock_paused", rep)
			}
		})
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

// Production compose (no seams) reads the real domain role and uses the real time actions; inside a test binary,
// and in a test that sets the clock checker without timeOps, there is no role reader, so a test can never start
// the time service or resync the test machine's clock (P171).
func TestTimeOpsFor(t *testing.T) {
	if ops := realTimeOps(); ops.isDC == nil || ops.start == nil || ops.resync == nil {
		t.Fatal("production time ops lack a domain role reader or time actions")
	}
	if ops := timeOpsFor(composeSeams{}); ops.isDC != nil || ops.start != nil || ops.resync != nil {
		t.Fatal("a test binary composing with no seams got the real time actions")
	}
	if ops := timeOpsFor(composeSeams{clock: &clockcheck.Checker{}}); ops.isDC != nil || ops.start != nil || ops.resync != nil {
		t.Fatal("a test compose with a clock seam got the real time actions")
	}
	want := &timeOps{settle: time.Second}
	if ops := timeOpsFor(composeSeams{clock: &clockcheck.Checker{}, timeOps: want}); ops.settle != time.Second {
		t.Fatal("timeOps seam not used")
	}
}
