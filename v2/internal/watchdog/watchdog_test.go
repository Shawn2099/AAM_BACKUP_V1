package watchdog_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

type fakeWin struct {
	info      winsys.ServiceInfo
	startErr  error
	starts    int
	killed    []uint32
	eventMsgs []string
}

func (f *fakeWin) QueryService(string) (winsys.ServiceInfo, error) { return f.info, nil }
func (f *fakeWin) StartService(string) error                       { f.starts++; return f.startErr }
func (f *fakeWin) TerminateProcess(pid uint32) error               { f.killed = append(f.killed, pid); return nil }
func (f *fakeWin) EventLog(_ int, _, msg string) error {
	f.eventMsgs = append(f.eventMsgs, msg)
	return nil
}

type fakeNotifier struct {
	raised    []notify.Event
	closed    []string
	oneOffs   []string
	flushes   int
	raiseErr  error
	oneOffErr error
	// blockClose makes CloseKey wait until its context ends (a database that does not answer).
	blockClose bool
}

func (f *fakeNotifier) RaiseAndMail(_ context.Context, e notify.Event) error {
	f.raised = append(f.raised, e)
	return f.raiseErr
}
func (f *fakeNotifier) CloseKey(ctx context.Context, key, _ string) error {
	f.closed = append(f.closed, key)
	if f.blockClose {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}
func (f *fakeNotifier) OneOff(_ context.Context, _, code string, _ map[string]string, _ *int64) error {
	f.oneOffs = append(f.oneOffs, code)
	return f.oneOffErr
}
func (f *fakeNotifier) Flush(context.Context) error { f.flushes++; return nil }

func (f *fakeNotifier) codes() []string {
	out := make([]string, len(f.raised))
	for i, e := range f.raised {
		out[i] = e.Code
	}
	return out
}

type fakeFallback struct {
	sent []string
	err  error
}

func (f *fakeFallback) Send(ctx context.Context, code string, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	if err := ctx.Err(); err != nil {
		return err // like the real mail: an expired pass sends nothing
	}
	f.sent = append(f.sent, code)
	return nil
}

type rig struct {
	t   *testing.T
	env *tempenv.Env
	cfg config.Config
	win *fakeWin
	ntf *fakeNotifier
	fb  *fakeFallback
	now time.Time
	db  func(context.Context) (*store.DB, error)
	// maxRuntime is Deps.MaxRuntime (0: the default).
	maxRuntime time.Duration
}

// Thursday 03 Dec 2026, 10:00 IST: after the morning hour.
var base = time.Date(2026, 12, 3, 10, 0, 0, 0, buildinfo.IST())

func newRig(t *testing.T) *rig {
	env := tempenv.New(t, tempenv.Options{Now: base})
	r := &rig{t: t, env: env, cfg: config.Default(), win: &fakeWin{}, ntf: &fakeNotifier{}, fb: &fakeFallback{}, now: base}
	// Like production, each pass opens its own handle (Run closes it at the end).
	r.db = func(ctx context.Context) (*store.DB, error) {
		db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: env.Paths.Root, Now: func() time.Time { return r.now }})
		return db, err
	}
	return r
}

func (r *rig) run() {
	r.t.Helper()
	cfg := r.cfg
	err := watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      r.env.Paths,
		Now:        func() time.Time { return r.now },
		Win:        r.win,
		LoadConfig: func(string) (*config.Config, error) { return &cfg, nil },
		OpenDB:     r.db,
		Notify:     r.ntf,
		Fallback:   r.fb,
		MaxRuntime: r.maxRuntime,
	})
	if err != nil {
		r.t.Fatalf("Run: %v", err)
	}
}

func (r *rig) state() watchdog.State {
	r.t.Helper()
	st, err := watchdog.LoadState(r.env.Paths.WatchdogState())
	if err != nil {
		r.t.Fatalf("LoadState: %v", err)
	}
	return st
}

// markMorningDone keeps the morning check out of tests about the service rules.
func (r *rig) markMorningDone() {
	st := watchdog.NewState()
	st.LastMorningCheck = r.now.In(buildinfo.IST()).Format("2006-01-02")
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		r.t.Fatal(err)
	}
}

func TestRunWiringRequired(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{Now: base})
	if err := watchdog.Run(context.Background(), watchdog.Deps{Paths: env.Paths}); !errors.Is(err, watchdog.ErrWiring) {
		t.Fatalf("nil Win: err = %v", err)
	}
	if err := watchdog.Run(context.Background(), watchdog.Deps{Paths: env.Paths, Win: &fakeWin{}}); !errors.Is(err, watchdog.ErrWiring) {
		t.Fatalf("no mail wiring: err = %v", err)
	}
}

// markStoppedFor records the service as seen stopped for d before r.now (past or within StoppedGrace).
func (r *rig) markStoppedFor(d time.Duration) {
	st := r.state()
	st.StoppedSince = r.now.Add(-d)
	st.LastRun = r.now.Add(-10 * time.Minute)
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		r.t.Fatal(err)
	}
}

func TestRunStartOncePer24h(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}

	// First sighting: Windows recovery or the delayed start may still be pending (finding H).
	r.run()
	if r.win.starts != 0 {
		t.Fatalf("started on the first sighting: starts = %d", r.win.starts)
	}
	r.now = base.Add(10 * time.Minute)
	r.run()
	if r.win.starts != 0 {
		t.Fatalf("started 10 min after the first sighting: starts = %d", r.win.starts)
	}
	r.now = base.Add(20 * time.Minute)
	r.run()
	if r.win.starts != 1 {
		t.Fatalf("starts = %d, want 1", r.win.starts)
	}
	startAt := r.now
	if st := r.state(); !st.LastStart.Equal(startAt) {
		t.Fatalf("LastStart = %v", st.LastStart)
	}

	// Still stopped 10 minutes later: no second start, one SVC01 alert through notify.
	r.now = startAt.Add(10 * time.Minute)
	r.run()
	if r.win.starts != 1 {
		t.Fatalf("starts after second pass = %d, want 1", r.win.starts)
	}
	if got := r.ntf.codes(); len(got) != 1 || got[0] != faults.CodeSVC01 {
		t.Fatalf("raised = %v, want [SVC01]", got)
	}
	// The stopped service sends nothing itself: the watchdog flushes queued mail.
	if r.ntf.flushes == 0 {
		t.Fatal("queued mail not flushed while the service is stopped")
	}

	// 24 h after the start: one more start.
	r.now = startAt.Add(24 * time.Hour)
	r.markMorningDoneKeeping()
	r.run()
	if r.win.starts != 2 {
		t.Fatalf("starts after 24 h = %d, want 2", r.win.starts)
	}
}

// markMorningDoneKeeping sets today's morning check as done without losing the rest of the state.
func (r *rig) markMorningDoneKeeping() {
	st := r.state()
	st.LastMorningCheck = r.now.In(buildinfo.IST()).Format("2006-01-02")
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		r.t.Fatal(err)
	}
}

func TestRunStartFailureAlerts(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.markStoppedFor(20 * time.Minute)
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	r.win.startErr = errors.New("access denied")
	r.run()
	if got := r.ntf.codes(); len(got) != 1 || got[0] != faults.CodeSVC01 {
		t.Fatalf("raised = %v, want [SVC01]", got)
	}
	if st := r.state(); !st.LastStart.Equal(base) {
		t.Fatal("a failed start must still count as the day's start")
	}
}

func TestRunStartAlreadyRunningIsNoFailure(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.markStoppedFor(20 * time.Minute)
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	r.win.startErr = winsys.ErrAlreadyRunning // what winsys.StartService returns for 1056 (#80 L2)
	r.run()
	if r.win.starts != 1 {
		t.Fatalf("starts = %d, want 1 attempt", r.win.starts)
	}
	for _, m := range r.win.eventMsgs {
		if strings.Contains(m, "started AAM Backup, which was stopped") {
			t.Fatalf("watchdog claimed a start it did not make: %q", m)
		}
	}
	if len(r.ntf.raised) != 0 {
		t.Fatalf("raised = %v on an already-running service", r.ntf.codes())
	}
}

// #46: through the real store read, a RUNNING row from two nights ago and a QUEUED row from last night whose
// deadlines are over are not progress; a RUNNING row inside its budget is.
func TestRunMorningCheckStuckRowsAreNotProgress(t *testing.T) {
	due := time.Date(2026, 12, 2, 23, 0, 0, 0, buildinfo.IST())
	cases := []struct {
		name     string
		started  time.Time
		deadline time.Time
		queued   bool
		alarm    bool
	}{
		{"RUNNING from two nights ago, deadline long past", due.Add(-48 * time.Hour), due.Add(-40 * time.Hour), false, true},
		{"RUNNING inside its budget", due, due.Add(8 * time.Hour), false, false},
		{"QUEUED since last night, deadline over", due, due.Add(7 * time.Hour), true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.cfg.Cloud.Schedule = "daily 23:00"
			r.cfg.NAS = nil
			r.now = time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST())
			ctx := context.Background()
			err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
				id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: due, Status: string(status.Queued)})
				if err != nil {
					return err
				}
				if !c.queued {
					if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: c.started}); err != nil {
						return err
					}
				}
				return tx.SetDeadline(ctx, id, c.deadline)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
				t.Fatal(err)
			}
			r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
			r.run()
			if got := len(r.ntf.raised) > 0; got != c.alarm {
				t.Fatalf("alarm = %v (%v), want %v", got, r.ntf.codes(), c.alarm)
			}
		})
	}
}

func TestRunDisabledNeverStarted(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.run()
	if r.win.starts != 0 || len(r.ntf.raised) != 0 {
		t.Fatalf("starts=%d raised=%v", r.win.starts, r.ntf.codes())
	}
}

func TestRunMaintenanceFlag(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.markStoppedFor(20 * time.Minute)
	flag, _ := json.Marshal(map[string]string{"created_at": buildinfo.TS(base.Add(-5 * time.Minute))})
	if err := os.WriteFile(r.env.Paths.MaintenanceFlag(), flag, 0o600); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	r.run()
	if r.win.starts != 0 {
		t.Fatalf("started under a fresh maintenance flag")
	}
	if st := r.state(); !st.LastRun.Equal(base) {
		t.Fatalf("last_run not written under maintenance: %v", st.LastRun)
	}
}

func TestRunFrozenKilledOnSecondCheck(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	if err := sched.WriteHeartbeat(r.env.Paths, base.Add(-45*time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}

	r.run()
	if len(r.win.killed) != 0 {
		t.Fatal("killed on one stale reading")
	}
	r.now = base.Add(10 * time.Minute)
	r.run()
	if len(r.win.killed) != 1 || r.win.killed[0] != 999 {
		t.Fatalf("killed = %v, want [999]", r.win.killed)
	}
	if len(r.ntf.oneOffs) != 1 || r.ntf.oneOffs[0] != faults.CodeSVC04 {
		t.Fatalf("one-off mails = %v, want [SVC04]", r.ntf.oneOffs)
	}
	if r.ntf.flushes != 0 {
		t.Fatal("flushed while the service process existed")
	}
}

func TestRunHealthyClosesServiceAlert(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	if err := sched.WriteHeartbeat(r.env.Paths, base.Add(-time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.run()
	want := notify.IncidentKey("service", "", "", faults.CodeSVC01, "")
	found := false
	for _, k := range r.ntf.closed {
		found = found || k == want
	}
	if !found {
		t.Fatalf("closed = %v, want %s", r.ntf.closed, want)
	}
}

// Finding E: a state file that cannot be parsed is replaced by a fresh one with LastStart = now, so the reset
// can never give an extra start within 24 h.
func TestRunCorruptStateNeverGivesAnExtraStart(t *testing.T) {
	r := newRig(t)
	if err := os.WriteFile(r.env.Paths.WatchdogState(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	r.run()
	if r.win.starts != 0 {
		t.Fatal("started on the pass that found the state corrupt")
	}
	st, err := watchdog.LoadState(r.env.Paths.WatchdogState())
	if err != nil {
		t.Fatalf("state not rewritten: %v", err)
	}
	if !st.LastStart.Equal(base) {
		t.Fatalf("LastStart after reset = %v, want %v", st.LastStart, base)
	}
	for i := 1; i <= 4; i++ {
		r.now = base.Add(time.Duration(i) * 10 * time.Minute)
		r.run()
	}
	if r.win.starts != 0 {
		t.Fatalf("starts within 24 h of a state reset = %d, want 0", r.win.starts)
	}
	if got := r.ntf.codes(); !slices.Contains(got, faults.CodeSVC01) {
		t.Fatalf("raised = %v, want the stopped alert", got)
	}
}

func TestRunUnwritableStateStartsNothing(t *testing.T) {
	r := newRig(t)
	// A directory where the file should be: it can be neither read nor replaced.
	if err := os.MkdirAll(r.env.Paths.WatchdogState(), 0o750); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	for i := 0; i < 3; i++ {
		r.now = base.Add(time.Duration(i) * 10 * time.Minute)
		r.run()
	}
	if r.win.starts != 0 {
		t.Fatalf("starts = %d with an unwritable state", r.win.starts)
	}
	n := 0
	for _, e := range r.ntf.raised {
		if e.Code == faults.CodeSYS15 && e.Extra == "watchdog_state" {
			n++
		}
	}
	if n == 0 {
		t.Fatalf("state alert not raised: %v", r.ntf.codes())
	}
}

func TestRunDatabaseUnreadableFallbackOncePerDay(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.db = func(context.Context) (*store.DB, error) { return nil, errors.New("disk I/O error") }
	if err := sched.WriteHeartbeat(r.env.Paths, base.Add(-45*time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.run()
	r.now = base.Add(10 * time.Minute)
	r.run() // kills; the kill alert must go out directly too
	r.now = base.Add(20 * time.Minute)
	r.run()
	count := map[string]int{}
	for _, c := range r.fb.sent {
		count[c]++
	}
	if count[faults.CodeSYS11] != 1 {
		t.Fatalf("direct SYS11 mails = %d, want 1 (sent %v)", count[faults.CodeSYS11], r.fb.sent)
	}
	if count[faults.CodeSVC04] != 1 {
		t.Fatalf("direct SVC04 mails = %d, want 1 (sent %v)", count[faults.CodeSVC04], r.fb.sent)
	}
	if len(r.ntf.raised)+len(r.ntf.oneOffs) != 0 {
		t.Fatal("notify used without a database")
	}
}

func TestRunConfigInvalidFallback(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	err := watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      r.env.Paths,
		Now:        func() time.Time { return r.now },
		Win:        r.win,
		LoadConfig: func(string) (*config.Config, error) { return nil, errors.New("bad toml") },
		Notify:     r.ntf,
		Fallback:   r.fb,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.fb.sent) != 1 || r.fb.sent[0] != faults.CodeSYS12 {
		t.Fatalf("fallback = %v, want [SYS12]", r.fb.sent)
	}
}

func insertRun(t *testing.T, db *store.DB, target string, sched, started time.Time, st string) {
	t.Helper()
	ctx := context.Background()
	err := db.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: target, FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: sched, Status: string(status.Queued)})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: started}); err != nil {
			return err
		}
		if st == string(status.Running) {
			return nil
		}
		return tx.Finish(ctx, id, store.Terminal{Status: st, EndedAt: started.Add(time.Hour)})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunMorningCheckMissedThenResolved(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = &config.NAS{Schedule: "daily 23:00"}
	r.now = time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST())
	due := time.Date(2026, 12, 2, 23, 0, 0, 0, buildinfo.IST())
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	good := string(status.GoodStatuses()[0])

	// NAS backed up; cloud did not.
	insertRun(t, r.env.DB, "nas", due, due, good)
	r.run()
	if len(r.ntf.raised) != 1 || r.ntf.raised[0].Code != faults.CodeSYS03 || r.ntf.raised[0].Vars["target"] != "cloud" {
		t.Fatalf("raised = %+v, want one SYS03 naming cloud", r.ntf.raised)
	}
	st := r.state()
	if st.LastMorningCheck != "2026-12-03" || !st.MissedDue["cloud"].Equal(due) {
		t.Fatalf("state = %+v", st)
	}

	// Second pass the same morning: no second mail.
	r.now = r.now.Add(10 * time.Minute)
	r.run()
	if len(r.ntf.raised) != 1 {
		t.Fatalf("raised twice in one day: %+v", r.ntf.raised)
	}

	// A good cloud run (a manual one at 09:00) resolves the alert on the next pass.
	insertRun(t, r.env.DB, "cloud", r.now, r.now.Add(time.Hour), good)
	r.now = r.now.Add(2 * time.Hour)
	r.run()
	want := notify.IncidentKey("stale", "", "", faults.CodeSYS03, "morning")
	found := false
	for _, k := range r.ntf.closed {
		found = found || k == want
	}
	if !found || len(r.state().MissedDue) != 0 {
		t.Fatalf("missed alert not resolved: closed=%v state=%+v", r.ntf.closed, r.state())
	}
}

func TestRunMorningCheckBothMissedOneMail(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = &config.NAS{Schedule: "daily 23:30"}
	r.now = time.Date(2026, 12, 3, 11, 0, 0, 0, buildinfo.IST()) // machine first on at 11:00
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.run()
	if len(r.ntf.raised) != 1 || r.ntf.raised[0].Code != faults.CodeSYS03 {
		t.Fatalf("raised = %+v, want one combined SYS03", r.ntf.raised)
	}
	st := r.state()
	if len(st.MissedDue) != 2 {
		t.Fatalf("missed record = %v", st.MissedDue)
	}
}

func TestRunMorningCheckRunInProgress(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = nil
	r.now = time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST())
	due := time.Date(2026, 12, 2, 23, 0, 0, 0, buildinfo.IST())
	insertRun(t, r.env.DB, "cloud", due, due, string(status.Running))
	if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("alarm while the backup is still running: %+v", r.ntf.raised)
	}
	if r.state().LastMorningCheck != "2026-12-03" {
		t.Fatal("morning check not recorded")
	}
}

// A run that started two days before the due time and is still running (first upload, weekly check) with a
// fresh heartbeat raises no alarm (P95). Exercises the RUNNING branch of store.BackupRowsSince.
func TestRunMorningCheckLongRunStartedBeforeDue(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = nil
	r.now = time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST())
	due := time.Date(2026, 12, 2, 23, 0, 0, 0, buildinfo.IST())
	insertRun(t, r.env.DB, "cloud", due.Add(-48*time.Hour), due.Add(-48*time.Hour), string(status.Running))
	if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("alarm while a long backup is still running: %+v", r.ntf.raised)
	}
}

// If the missed alert can be neither stored by notify nor sent directly, the morning check is not marked done,
// so the next pass tries again.
func TestRunMorningCheckRetriedWhenUndelivered(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 23:00"
	r.cfg.NAS = nil
	r.now = time.Date(2026, 12, 3, 7, 2, 0, 0, buildinfo.IST())
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.ntf.raiseErr = errors.New("database is locked")
	r.fb.err = errors.New("smtp unreachable")
	r.run()
	if r.state().LastMorningCheck != "" {
		t.Fatal("morning check marked done although its alert was lost")
	}
	r.ntf.raiseErr, r.fb.err = nil, nil
	r.now = r.now.Add(10 * time.Minute)
	r.run()
	if len(r.ntf.raised) != 2 || r.state().LastMorningCheck != "2026-12-03" {
		t.Fatalf("raised=%d last=%q, want a retry that succeeds", len(r.ntf.raised), r.state().LastMorningCheck)
	}
}

func TestRunMorningCheckBefore7(t *testing.T) {
	r := newRig(t)
	r.now = time.Date(2026, 12, 3, 6, 50, 0, 0, buildinfo.IST())
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.run()
	if len(r.ntf.raised) != 0 || r.state().LastMorningCheck != "" {
		t.Fatalf("morning check ran before 07:00: %+v", r.ntf.raised)
	}
}

// P306 (2.1.2): a database that does not answer in time is not "unreadable". After the domain-controller
// promotion the disk was saturated and one pass alerted AAM-SYS-11 "store: quick_check: context deadline
// exceeded". A timeout alerts only when it keeps failing (DBTimeoutAlertPasses passes in a row, or
// DBTimeoutAlertAfter); a corrupt database alerts at once.
func (r *rig) healthyPassAt(at time.Time) {
	r.t.Helper()
	r.now = at
	if err := sched.WriteHeartbeat(r.env.Paths, at.Add(-time.Minute), 999, "b1"); err != nil {
		r.t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.run()
}

// sys11 counts the SYS11 alerts so far: the "watchdog alert: db_unreadable" events (one per alerting pass).
// Each alert also went out as a direct mail when the daily limit allowed it.
func (r *rig) sys11() int {
	n := 0
	for _, m := range r.win.eventMsgs {
		if strings.Contains(m, "watchdog alert: "+string(watchdog.AlertDBUnreadable)) {
			n++
		}
	}
	return n
}

var errDBTimeout = fmt.Errorf("store: quick_check: %w", context.DeadlineExceeded)

func TestRunDatabaseTimeoutOnceIsNoAlarm(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	good := r.db
	r.db = func(context.Context) (*store.DB, error) { return nil, errDBTimeout }
	r.healthyPassAt(base)
	if n := r.sys11(); n != 0 {
		t.Fatalf("one timeout alerted SYS11 (fallback %v, events %v)", r.fb.sent, r.win.eventMsgs)
	}
	if st := r.state(); st.DBTimeouts != 1 || !st.DBTimeoutSince.Equal(base) {
		t.Fatalf("state after one timeout = %d since %v, want 1 since %v", st.DBTimeouts, st.DBTimeoutSince, base)
	}
	r.db = good
	r.healthyPassAt(base.Add(10 * time.Minute))
	if n := r.sys11(); n != 0 {
		t.Fatalf("SYS11 after the database answered again (fallback %v)", r.fb.sent)
	}
	if st := r.state(); st.DBTimeouts != 0 || !st.DBTimeoutSince.IsZero() {
		t.Fatalf("a good open must reset the count: %d since %v", st.DBTimeouts, st.DBTimeoutSince)
	}
}

func TestRunDatabaseTimeoutKeepsFailingAlarms(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.db = func(context.Context) (*store.DB, error) { return nil, errDBTimeout }
	for i := 0; i < watchdog.DBTimeoutAlertPasses; i++ {
		r.healthyPassAt(base.Add(time.Duration(i) * 10 * time.Minute))
		n := r.sys11()
		if i < watchdog.DBTimeoutAlertPasses-1 && n != 0 {
			t.Fatalf("pass %d: SYS11 before %d timeouts in a row (fallback %v)", i+1, watchdog.DBTimeoutAlertPasses, r.fb.sent)
		}
		if i == watchdog.DBTimeoutAlertPasses-1 && (n != 1 || !slices.Contains(r.fb.sent, faults.CodeSYS11)) {
			t.Fatalf("pass %d: SYS11 alerts = %d, want 1, mailed (fallback %v, events %v)", i+1, n, r.fb.sent, r.win.eventMsgs)
		}
	}
}

func TestRunDatabaseCorruptAlarmsAtOnce(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.db = func(context.Context) (*store.DB, error) { return nil, store.ErrCorruptNoBackup }
	r.healthyPassAt(base)
	if n := r.sys11(); n != 1 || !slices.Contains(r.fb.sent, faults.CodeSYS11) {
		t.Fatalf("corrupt database: SYS11 alerts = %d, want 1 at once, mailed (fallback %v)", n, r.fb.sent)
	}
}

// A timeout that follows an earlier one after a long gap (the server was off) starts a new count.
func TestRunDatabaseTimeoutAfterLongGapStartsAgain(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.db = func(context.Context) (*store.DB, error) { return nil, errDBTimeout }
	r.healthyPassAt(base)
	r.healthyPassAt(base.Add(10 * time.Minute))
	r.healthyPassAt(base.Add(10 * time.Hour)) // a boot pass the next morning
	if n := r.sys11(); n != 0 {
		t.Fatalf("SYS11 although the timeouts were not in a row (fallback %v)", r.fb.sent)
	}
	if st := r.state(); st.DBTimeouts != 1 {
		t.Fatalf("count after the gap = %d, want 1", st.DBTimeouts)
	}
}

// P306 review: the open answers, but the database work after it hangs until the end of what it may use. The
// pass keeps DeliverReserve for the mail: the third timeout pass mails SYS11. Before, the work used the whole
// pass and the mail failed on the same expired deadline (the 14:33 mechanism, one step later).
func TestRunDatabaseWorkHangsMailStillGoes(t *testing.T) {
	r := newRig(t)
	r.maxRuntime = 800 * time.Millisecond // DeliverReserve becomes a quarter: 200 ms
	r.ntf.blockClose = true
	for i := 0; i < watchdog.DBTimeoutAlertPasses; i++ {
		r.healthyPassAt(base.Add(time.Duration(i) * 10 * time.Minute))
		n := r.sys11()
		if i < watchdog.DBTimeoutAlertPasses-1 && n != 0 {
			t.Fatalf("pass %d: SYS11 before %d timeouts in a row (fallback %v)", i+1, watchdog.DBTimeoutAlertPasses, r.fb.sent)
		}
	}
	if n := r.sys11(); n != 1 || !slices.Contains(r.fb.sent, faults.CodeSYS11) {
		t.Fatalf("SYS11 alerts = %d, mailed %v: the mail must still go out after the database work used its time (events %v)",
			n, r.fb.sent, r.win.eventMsgs)
	}
}

// The open itself hangs until its limit: the mail of the third pass still goes out.
func TestRunDatabaseOpenHangsMailStillGoes(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.maxRuntime = 800 * time.Millisecond
	r.db = func(ctx context.Context) (*store.DB, error) {
		<-ctx.Done()
		return nil, fmt.Errorf("store: quick_check: %w", ctx.Err())
	}
	for i := 0; i < watchdog.DBTimeoutAlertPasses; i++ {
		r.healthyPassAt(base.Add(time.Duration(i) * 10 * time.Minute))
	}
	if n := r.sys11(); n != 1 || !slices.Contains(r.fb.sent, faults.CodeSYS11) {
		t.Fatalf("SYS11 alerts = %d, mailed %v (events %v)", n, r.fb.sent, r.win.eventMsgs)
	}
}
