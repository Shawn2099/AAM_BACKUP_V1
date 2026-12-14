package app

// P219 (docs/DECISIONS.md): the client's server is restarted often, so a restart is normal.
//   - R4-14: the service accepts pre-shutdown and ends a running backup with the clean stop (rows ABANDONED "stop").
//   - A run cut by an earlier boot is closed "reboot", which the crash-loop count ignores and which is retried.
//     Real crashes of one boot are counted as before (AAM-RUN-05 at two).
// Every test drives the real startup path: Execute (the service lifecycle), its startup sweep, the real runner.

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// p219TOML is a minimal valid config for the service: whole_drive source and a cloud bucket.
func p219TOML(src string) string {
	return `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "whole_drive"
path = ` + strconv.Quote(src) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 22:00"
[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "a@example.test"
sender = "a@example.test"
alerts = ["ops@example.test"]
`
}

type p219Svc struct {
	r      chan winsys.ChangeRequest
	s      chan winsys.Status
	done   chan struct{}
	svc    bool
	code   uint32
	seen   []winsys.Status
	runnin winsys.Status
}

// p219Env is a tempenv with the service's config on disk. Execute opens its own database handle on the same
// root; the rows are seeded through env.DB before it starts.
func p219Env(t *testing.T) *tempenv.Env {
	t.Helper()
	env := c20cEnv(t)
	if err := os.WriteFile(env.Paths.Config(), []byte(p219TOML(env.SourceDir)), 0o600); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int64
	executeSeams = composeSeams{
		clock:     m4Clock(t, env, 0, &hits),
		cloud:     &c20cTarget{},
		diskFree:  diskfree.Fake,
		snapshots: &winsys.FakeSnapshots{},
	}
	t.Cleanup(func() { executeSeams = composeSeams{} })
	return env
}

// p219Start runs Execute and waits for StateRunning.
func p219Start(t *testing.T, env *tempenv.Env) *p219Svc {
	t.Helper()
	w := &p219Svc{r: make(chan winsys.ChangeRequest, 8), s: make(chan winsys.Status, 64), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		w.svc, w.code = Execute(Options{Paths: env.Paths, EventLog: c20cEventLog{}, SkipChdir: true, Now: env.Clock.Now}, nil, w.r, w.s)
	}()
	t.Cleanup(func() {
		select {
		case <-w.done:
		default:
			select {
			case w.r <- winsys.ChangeRequest{Cmd: winsys.CmdStop}:
			default:
			}
			<-w.done
		}
	})
	deadline := time.After(20 * time.Second)
	for {
		select {
		case st := <-w.s:
			w.seen = append(w.seen, st)
			if st.State == winsys.StateRunning {
				w.runnin = st
				return w
			}
			if st.State == winsys.StateStopped {
				t.Fatalf("service stopped during start: %+v", w.seen)
			}
		case <-deadline:
			t.Fatalf("service not running after 20s: %+v", w.seen)
		}
	}
}

// p219Stop sends cmd and returns the statuses up to and including Stopped.
func p219Stop(t *testing.T, w *p219Svc, cmd winsys.Cmd) []winsys.Status {
	t.Helper()
	w.r <- winsys.ChangeRequest{Cmd: cmd}
	var out []winsys.Status
	deadline := time.After(60 * time.Second)
	for {
		select {
		case st := <-w.s:
			out = append(out, st)
			if st.State == winsys.StateStopped {
				<-w.done
				return out
			}
		case <-deadline:
			t.Fatalf("service did not stop in 60s: %+v", out)
		}
	}
}

func p219Row(t *testing.T, env *tempenv.Env, id int64) store.Run {
	t.Helper()
	row, err := env.DB.GetRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func p219Reason(r store.Run) string {
	if r.StatusReason == nil {
		return ""
	}
	return *r.StatusReason
}

// p219RunningRow seeds a backup row RUNNING with boot_id bootID, as a run cut off by a restart or crash leaves it.
func p219RunningRow(t *testing.T, env *tempenv.Env, schedFor time.Time, trigger, bootID string) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", FY: c20cAuditFY, PassOrder: 1, Trigger: trigger, ScheduledFor: schedFor,
			DeadlineAt: c20cPtrTime(schedFor.Add(8 * time.Hour)), Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
		})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: schedFor, BootID: bootID, PID: 4219, RunDir: env.Paths.RunLogsDir()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// p219Abandon ends every RUNNING row ABANDONED with reason, as an earlier start's sweep did.
func p219Abandon(t *testing.T, env *tempenv.Env, reason string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.AbandonRunning(ctx, reason, at)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// p219EarlierBoot is a boot_id of a boot a day before this one.
func p219EarlierBoot(t *testing.T) string {
	t.Helper()
	bt, err := time.Parse(time.RFC3339, winsys.BootID())
	if err != nil {
		t.Fatal(err)
	}
	return bt.Add(-24 * time.Hour).Format(time.RFC3339)
}

func p219QueuedRetries(t *testing.T, env *tempenv.Env, schedFor time.Time) []store.Run {
	t.Helper()
	rows, err := env.DB.RowsForOccurrence(context.Background(), "backup", "cloud", schedFor)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Run
	for _, r := range rows {
		if r.Status == string(status.Queued) && r.Trigger == "retry" {
			out = append(out, r)
		}
	}
	return out
}

func p219HasIncident(t *testing.T, env *tempenv.Env, code string) bool {
	t.Helper()
	inc, err := env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range inc {
		if i.FaultCode == code {
			return true
		}
	}
	return false
}

// TestP219_PreshutdownStopsCleanly: a pre-shutdown control (Windows restart) on a service with a run in
// progress reports StopPending with a wait hint well inside the 180 s default, ends the run ABANDONED "stop"
// (not left RUNNING for the next start to call a crash), and stops with code 0.
func TestP219_PreshutdownStopsCleanly(t *testing.T) {
	env := p219Env(t)
	e2eAPlaceSource(t, env, e2eAOld, time.Hour)
	id, _ := e2eAInsertAudit(t, env)
	calls := c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{Cmd: "check", Hang: true}))

	w := p219Start(t, env)
	if w.runnin.Accepts&winsys.AcceptPreshutdown == 0 {
		t.Fatalf("running status accepts %b, want pre-shutdown included", w.runnin.Accepts)
	}
	deadline := time.Now().Add(30 * time.Second)
	for p219Row(t, env, id).Status != string(status.Running) {
		if time.Now().After(deadline) {
			t.Fatalf("the run never started: %+v", p219Row(t, env, id))
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Wait until rclone itself is running (the check call is recorded), so the stop cuts a run in progress.
	for !e2eAHasCheck(t, calls) {
		if time.Now().After(deadline) {
			t.Fatal("rclone check never started")
		}
		time.Sleep(20 * time.Millisecond)
	}

	seen := p219Stop(t, w, winsys.CmdPreshutdown)
	var pending *winsys.Status
	for i := range seen {
		if seen[i].State == winsys.StateStopPending {
			pending = &seen[i]
			break
		}
	}
	if pending == nil {
		t.Fatalf("no StopPending reported: %+v", seen)
	}
	if hint := time.Duration(pending.WaitHint) * time.Millisecond; hint <= 0 || hint > 60*time.Second {
		t.Fatalf("StopPending wait hint = %v, want a hint well inside the 180 s pre-shutdown timeout", hint)
	}
	if w.svc || w.code != 0 {
		t.Fatalf("stop result svc=%v code=%d, want a clean stop (false, 0), not a crash", w.svc, w.code)
	}
	row := p219Row(t, env, id)
	if row.Status != string(status.Abandoned) || p219Reason(row) != "stop" {
		t.Fatalf("run ended %s/%q, want ABANDONED/stop; detail=%s", row.Status, p219Reason(row), row.DetailJSON)
	}
}

// TestP219_RebootRowIsNotACrash: the night's first cut was a real crash (one "crash" row, as the earlier start
// recorded it). The retry was RUNNING when Windows restarted (boot_id of an earlier boot). The next start closes
// it "reboot", which does not count toward the crash loop: no AAM-RUN-05, and the normal retry is queued.
func TestP219_RebootRowIsNotACrash(t *testing.T) {
	env := p219Env(t)
	schedFor := env.Clock.Now()
	sameBoot := winsys.BootID()
	first := p219RunningRow(t, env, schedFor, "scheduled", sameBoot)
	p219Abandon(t, env, "crash", schedFor.Add(time.Minute))
	retry := p219RunningRow(t, env, schedFor, "retry", p219EarlierBoot(t))

	w := p219Start(t, env)
	p219Stop(t, w, winsys.CmdStop)

	if r := p219Row(t, env, first); p219Reason(r) != "crash" {
		t.Fatalf("first row reason = %q, want crash (unchanged)", p219Reason(r))
	}
	r := p219Row(t, env, retry)
	if r.Status != string(status.Abandoned) || p219Reason(r) != "reboot" {
		t.Fatalf("row of the earlier boot ended %s/%q, want ABANDONED/reboot", r.Status, p219Reason(r))
	}
	if p219HasIncident(t, env, faults.CodeRUN05) {
		t.Fatal("a restart raised AAM-RUN-05 (crash loop)")
	}
	if q := p219QueuedRetries(t, env, schedFor); len(q) != 1 {
		t.Fatalf("queued retries = %d, want 1 (the night is retried)", len(q))
	}
}

// TestP219_TwoCrashesOneBootStillCrashLoop: two real crashes of this boot still end in AAM-RUN-05 with no retry,
// also when the stored boot_id differs by a minute (boot_id is rounded to the minute, so one boot can show two
// values a minute apart).
func TestP219_TwoCrashesOneBootStillCrashLoop(t *testing.T) {
	for _, tc := range []struct {
		name  string
		shift time.Duration
	}{{"same value", 0}, {"a minute apart", time.Minute}} {
		t.Run(tc.name, func(t *testing.T) {
			env := p219Env(t)
			schedFor := env.Clock.Now()
			bt, err := time.Parse(time.RFC3339, winsys.BootID())
			if err != nil {
				t.Fatal(err)
			}
			boot := bt.Add(tc.shift).Format(time.RFC3339)
			first := p219RunningRow(t, env, schedFor, "scheduled", boot)
			p219Abandon(t, env, "crash", schedFor.Add(time.Minute))
			second := p219RunningRow(t, env, schedFor, "retry", boot)

			w := p219Start(t, env)
			p219Stop(t, w, winsys.CmdStop)

			for _, id := range []int64{first, second} {
				if r := p219Row(t, env, id); r.Status != string(status.Abandoned) || p219Reason(r) != "crash" {
					t.Fatalf("row %d ended %s/%q, want ABANDONED/crash", id, r.Status, p219Reason(r))
				}
			}
			if !p219HasIncident(t, env, faults.CodeRUN05) {
				t.Fatal("two crashes of one boot did not raise AAM-RUN-05")
			}
			if q := p219QueuedRetries(t, env, schedFor); len(q) != 0 {
				t.Fatalf("queued retries = %d, want 0 after a crash loop", len(q))
			}
		})
	}
}

// TestP219_RebootCapFour (P226 d): reboots do not count as crashes, but when the "crash" and "reboot" cuts of one
// night and pass reach 4 together, the night is not retried and AAM-RUN-05 is raised. Three cuts still retry.
func TestP219_RebootCapFour(t *testing.T) {
	for _, tc := range []struct {
		name     string
		earlier  int // cuts already recorded (one crash, then reboots) before the one found RUNNING at start
		wantLoop bool
	}{{"three cuts retried", 2, false}, {"four cuts stop", 3, true}} {
		t.Run(tc.name, func(t *testing.T) {
			env := p219Env(t)
			schedFor := env.Clock.Now()
			p219RunningRow(t, env, schedFor, "scheduled", winsys.BootID())
			p219Abandon(t, env, "crash", schedFor.Add(time.Minute))
			for i := 1; i < tc.earlier; i++ {
				p219RunningRow(t, env, schedFor, "retry", p219EarlierBoot(t))
				p219Abandon(t, env, "reboot", schedFor.Add(time.Duration(i+1)*time.Minute))
			}
			last := p219RunningRow(t, env, schedFor, "retry", p219EarlierBoot(t))

			w := p219Start(t, env)
			p219Stop(t, w, winsys.CmdStop)

			if r := p219Row(t, env, last); p219Reason(r) != "reboot" {
				t.Fatalf("last row reason = %q, want reboot", p219Reason(r))
			}
			if got := p219HasIncident(t, env, faults.CodeRUN05); got != tc.wantLoop {
				t.Fatalf("AAM-RUN-05 raised = %v, want %v", got, tc.wantLoop)
			}
			wantRetries := 1
			if tc.wantLoop {
				wantRetries = 0
			}
			if q := p219QueuedRetries(t, env, schedFor); len(q) != wantRetries {
				t.Fatalf("queued retries = %d, want %d", len(q), wantRetries)
			}
		})
	}
}

// e2eAHasCheck reports whether fakerclone has recorded a "check" call.
func e2eAHasCheck(t *testing.T, calls string) bool {
	t.Helper()
	return len(e2eACheckArgv(t, calls)) > 0
}
