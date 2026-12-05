package app

// P231 and P232 through the composed app (review 2026-12-04_stage1_fixplan_review.md s5 (4) items 1 and 4): the
// server boots with the clock 7 years back (dead CMOS battery), with and without internet time. Everything
// pauses, exactly one clock incident is raised and mailed, the watchdog adds no mail, and after the clock is
// set right the pause ends with no false clock-ahead marks, at most one duplicate clock mail, and the nights
// missed meanwhile are handled as server-off nights (P224, P225).

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

// cbWin is the Windows surface of the watchdog: the service runs as pid 4242.
type cbWin struct{}

func (cbWin) QueryService(string) (winsys.ServiceInfo, error) {
	return winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 4242}, nil
}
func (cbWin) StartService(string) error          { return nil }
func (cbWin) TerminateProcess(uint32) error      { return nil }
func (cbWin) EventLog(int, string, string) error { return nil }

type cbFallback struct{ sent []string }

func (f *cbFallback) Send(_ context.Context, code string, _ time.Time) error {
	f.sent = append(f.sent, code)
	return nil
}

// cbRig is the composed app over a database that has been backing up for a month: installed 30 days before
// trueNow, a good cloud backup last night, and the last good time saved a minute before trueNow.
type cbRig struct {
	t       *testing.T
	env     *tempenv.Env
	sink    *smtpsink.Sink
	cfg     *config.Config
	a       *App
	trueNow time.Time
	offline *atomic.Bool
	fb      *cbFallback
}

const cbYears = 7

// lastGood false: no clock_state is stored (lost or reset, R2-6); the newest run start is then the floor.
func newCBRig(t *testing.T, internet, lastGood bool) *cbRig {
	t.Helper()
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	ctx := context.Background()
	trueNow := env.Clock.Now() // Sat 28 Nov 2026 18:00 IST
	installed := trueNow.AddDate(0, 0, -30)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyInstalledAt, installed); err != nil {
			return err
		}
		return tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", "cloud"), installed)
	}); err != nil {
		t.Fatal(err)
	}
	lastNight := time.Date(2026, 11, 27, 23, 0, 0, 0, buildinfo.IST())
	cbSeedGoodNight(t, env, lastNight)
	if lastGood {
		bs, _ := json.Marshal(schedule.ClockState{LastGood: trueNow.Add(-time.Minute)})
		if err := env.DB.SetSetting(ctx, store.KeyClockState, string(bs)); err != nil {
			t.Fatal(err)
		}
	}

	// The dead battery: the machine boots 7 years back. Internet time (when reachable) is the true time.
	env.Clock.Set(trueNow.AddDate(-cbYears, 0, 0))
	var off atomic.Bool
	off.Store(!internet)
	var hits atomic.Int64
	chk := acClock(t, &hits, func(w http.ResponseWriter) {
		if off.Load() {
			w.Header()["Date"] = nil
			return
		}
		w.Header().Set("Date", cbTrue(env.Clock.Now()).UTC().Format(http.TimeFormat))
	})
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
		c20cSeams{mailSend: c20cMailSend(sink), cloud: &c20cTarget{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return &cbRig{t: t, env: env, sink: sink, cfg: cfg, a: a, trueNow: trueNow, offline: &off, fb: &cbFallback{}}
}

// cbSeedGoodNight stores a good scheduled cloud backup of the night due at due.
func cbSeedGoodNight(t *testing.T, env *tempenv.Env, due time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: c20cAuditFY, PassOrder: 1,
			Trigger: "scheduled", ScheduledFor: due, DeadlineAt: c20cPtrTime(due.Add(7 * time.Hour)),
			Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}"})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: due.Add(time.Minute), BootID: "boot-test", PID: 1}); err != nil {
			return err
		}
		if err := tx.SetMode(ctx, id, "SYNC", nil); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: string(status.Success), EndedAt: due.Add(time.Hour), DetailPatch: "{}"})
	}); err != nil {
		t.Fatal(err)
	}
}

// cbTrue is the true time at the machine's clock now: 7 years later while the clock is in the past.
func cbTrue(now time.Time) time.Time {
	if now.Year() < 2026 {
		return now.AddDate(cbYears, 0, 0)
	}
	return now
}

func (r *cbRig) runs() []store.Run {
	r.t.Helper()
	rows, err := r.env.DB.ListRuns(context.Background(), store.RunFilter{Limit: 1000})
	if err != nil {
		r.t.Fatal(err)
	}
	return rows
}

func (r *cbRig) clockMails() (first, resolved int) {
	for _, m := range r.sink.Mails() {
		if strings.Contains(m.Subject, "the clock of the main server is wrong") {
			if strings.Contains(m.Subject, "RESOLVED") || strings.Contains(m.Subject, "Resolved") {
				resolved++
			} else {
				first++
			}
		}
	}
	return first, resolved
}

func (r *cbRig) mailsWith(sub string) int {
	n := 0
	for _, m := range r.sink.Mails() {
		if strings.Contains(m.Subject, sub) {
			n++
		}
	}
	return n
}

func (r *cbRig) watchdogPass() {
	r.t.Helper()
	cfg := r.cfg
	if err := watchdog.Run(context.Background(), watchdog.Deps{
		Paths: r.env.Paths, Now: r.env.Clock.Now, Win: cbWin{},
		LoadConfig: func(string) (*config.Config, error) { return cfg, nil },
		OpenDB: func(ctx context.Context) (*store.DB, error) {
			db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: r.env.Paths.Root, Now: r.env.Clock.Now})
			return db, err
		},
		Secrets:  r.env.Secrets.Snapshot,
		MailSend: c20cMailSend(r.sink),
		Fallback: r.fb,
	}); err != nil {
		r.t.Fatalf("watchdog: %v", err)
	}
}

// tick runs one scheduler tick and one light-loop flush, as the service does every minute.
func (r *cbRig) tick() sched.TickReport {
	r.t.Helper()
	rep := r.a.Sched.Tick(context.Background())
	if err := r.a.Notify.Flush(context.Background()); err != nil {
		r.t.Fatalf("flush: %v", err)
	}
	return rep
}

func noClockAheadMarks(t *testing.T, rows []store.Run) {
	t.Helper()
	for _, r := range rows {
		if strings.Contains(r.DetailJSON, "clock_ahead") || (r.StatusReason != nil && *r.StatusReason == "clock_ahead") {
			t.Fatalf("row %d marked clock-ahead after the correction: %s %v", r.ID, r.DetailJSON, r.StatusReason)
		}
	}
}

func TestBackwardClockBootYearsBack(t *testing.T) {
	for name, tc := range map[string]struct{ internet, lastGood bool }{
		"with internet":                       {internet: true, lastGood: true},
		"without internet":                    {internet: false, lastGood: true},
		"without internet, no last good time": {internet: false, lastGood: false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCBRig(t, tc.internet, tc.lastGood)
			ctx := context.Background()
			clockKey := notify.IncidentKey("clock", "", "", faults.CodeCLK03, "")
			before := len(r.runs())

			// Boot: the startup grace, then the first tick checks the clock and pauses with one mail.
			r.env.Clock.Advance(4 * time.Minute)
			if rep := r.tick(); rep.Skipped != "clock_paused" {
				t.Fatalf("first tick after the grace = %+v, want clock_paused", rep)
			}
			if !r.a.ClockWatch.Paused(ctx) {
				t.Fatal("the episode is not open")
			}

			// A day and a half under the wrong clock: through the 23:00 backup, the 05:00 maintenance and the 08:00
			// report slots, the scheduler queues nothing and the light loop sends no reminder.
			for i := 0; i < 36*4; i++ {
				r.env.Clock.Advance(15 * time.Minute)
				if rep := r.tick(); rep.Skipped != "clock_paused" {
					t.Fatalf("tick %d at %s = %+v, want clock_paused", i, r.env.Clock.Now(), rep)
				}
				if i%4 == 0 {
					r.watchdogPass() // the watchdog task, about every hour here
				}
			}
			if got := len(r.runs()); got != before {
				t.Fatalf("rows written under the wrong clock: %d, want %d", got, before)
			}

			// "Verify now" ends FAILED with the clock fault; "Backup now" waits, QUEUED, without running.
			auditID, calls := clockAuditRow(t, r.env)
			row, _ := acRunUntilIncident(t, r.env, r.a, auditID, clockKey)
			if row.Status != string(status.Failed) || row.FaultCode == nil || *row.FaultCode != faults.CodeCLK03 || checkRan(t, calls) {
				t.Fatalf("Verify now under the wrong clock = %s %v (check ran %v), want FAILED %s", row.Status, row.FaultCode, checkRan(t, calls), faults.CodeCLK03)
			}
			now := r.env.Clock.Now()
			backupID := c20cInsertQueued(t, r.env, store.NewRun{Job: "backup", Target: "cloud", FY: c20cAuditFY, PassOrder: 1,
				Trigger: "manual", ScheduledFor: now, DeadlineAt: c20cPtrTime(now.Add(6 * time.Hour)),
				Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}"})
			c20cRunFor(t, r.a, 2*time.Second)
			if b := p219Row(t, r.env, backupID); b.Status != string(status.Queued) || b.StartedAt != nil && b.SyncStartedAt != nil {
				t.Fatalf("Backup now under the wrong clock = %s (sync started %v), want QUEUED and not transferred", b.Status, b.SyncStartedAt)
			}

			// Exactly one clock incident, mailed once; no missed-backup mail from the watchdog.
			open, err := r.env.DB.OpenIncidents(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			clocks := 0
			for _, inc := range open {
				if inc.Class == "clock" {
					clocks++
				}
				if inc.FaultCode == faults.CodeSYS03 {
					t.Fatalf("missed-backup incident under the wrong clock: %+v", inc)
				}
			}
			if first, _ := r.clockMails(); clocks != 1 || first != 1 {
				t.Fatalf("clock incidents %d, clock mails %d; want 1 and 1", clocks, first)
			}
			if len(r.fb.sent) != 0 {
				t.Fatalf("watchdog direct mails under the wrong clock: %v", r.fb.sent)
			}

			// The clock is set right: Tue 1 Dec 06:30, three nights (28, 29, 30 Nov) were not backed up.
			r.env.Clock.Set(time.Date(2026, 12, 1, 6, 30, 0, 0, buildinfo.IST()))
			// The scheduler rechecks an open episode 5 minutes of running time after its last full check; the run
			// start of the waiting "Backup now" row is the same full check, made here directly.
			if res := r.a.ClockWatch.Check(ctx, r.env.Clock.Now(), time.Time{}, clockcheck.ForBackup); res.Kind == clockcheck.KindSkewed {
				t.Fatalf("check after the correction = %+v, want not paused", res)
			}
			if r.a.ClockWatch.Paused(ctx) {
				t.Fatal("episode still open after the correction")
			}
			if rep := r.tick(); rep.Skipped == "clock_paused" {
				t.Fatalf("tick after the correction = %+v", rep)
			}
			// The runner ends what waited: the night queued after its stop, and the paused "Backup now" whose
			// deadline has passed, both MISSED budget. The service's runner never stops, so it runs here until no
			// backup row waits, not for a fixed time. (The morning list does not depend on it: a night still QUEUED
			// after its stop is "not run" for the watchdog, as its MISSED budget form is; watchdog.OffNights, #112.)
			if !c20cRunUntil(t, r.a, 30*time.Second, func() bool { return cbNoBackupWaits(r.runs()) }) {
				for _, row := range r.runs() {
					t.Logf("row %d %s %s sched=%s status=%s", row.ID, row.Job, row.Target, row.ScheduledFor, row.Status)
				}
				t.Fatal("the runner did not end the waiting backup rows after the correction")
			}
			for i := 0; i < 5; i++ {
				r.env.Clock.Advance(time.Minute)
				r.tick()
			}
			if inc, _ := r.env.DB.GetIncident(ctx, clockKey); inc == nil || inc.ClosedAt == nil {
				t.Fatalf("clock incident after the correction = %+v, want closed", inc)
			}
			first, resolved := r.clockMails()
			if first < 1 || first > 2 || resolved > 1 {
				t.Fatalf("clock mails = %d (+%d resolved): want one, at most one duplicate", first, resolved)
			}
			rows := r.runs()
			noClockAheadMarks(t, rows)

			// The missed nights are server-off nights (P225): the watchdog's morning pass sends one list.
			r.env.Clock.Set(time.Date(2026, 12, 1, 7, 10, 0, 0, buildinfo.IST()))
			r.tick()
			r.watchdogPass()
			r.env.Clock.Advance(10 * time.Minute)
			r.tick()
			r.watchdogPass()
			if got := r.mailsWith("Backup overdue"); got != 1 {
				for _, row := range r.runs() {
					t.Logf("row %d %s %s fy=%s sched=%s enq=%s start=%v status=%s reason=%v", row.ID, row.Job, row.Target, row.FY, row.ScheduledFor, row.EnqueuedAt, row.StartedAt, row.Status, row.StatusReason)
				}
				st, _ := watchdog.LoadState(r.env.Paths.WatchdogState())
				t.Logf("wd state %+v", st)
				for _, m := range r.sink.Mails() {
					t.Logf("mail %s", m.Subject)
				}
				t.Fatalf("missed-nights mails after the correction = %d, want 1 (P225 list)", got)
			}
			for _, m := range r.sink.Mails() {
				if strings.Contains(m.Subject, "Backup overdue") && !strings.Contains(string(m.Data), "nights not run") {
					t.Fatalf("missed-nights mail does not list the nights:\n%s", m.Data)
				}
			}
		})
	}
}

// PB2 through the composed app: offline, the clock jumps 30 days ahead while the service runs (trusted, P166
// (7): no episode), a critical alert is raised and its mail fails. The clock is then set right, still offline.
// The mail goes out within one resend period, not 30 days later; no clock mail, and no attempt every minute.
func TestForwardJumpThenFixMailNotHeldBack(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	ctx := context.Background()
	var fail atomic.Bool
	var attempts atomic.Int64
	send := c20cMailSend(sink)
	failing := func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
		attempts.Add(1)
		if fail.Load() {
			return mail.Result{Outcome: mail.FAILED_TEMP, SMTPCode: 451, Err: "test: temporary failure", Attempts: 1}
		}
		return send(ctx, s, pw, m)
	}
	var hits atomic.Int64
	chk := acClock(t, &hits, func(w http.ResponseWriter) { w.Header()["Date"] = nil }) // offline
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, chk,
		c20cSeams{mailSend: failing, cloud: &c20cTarget{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	trueNow := env.Clock.Now()
	env.Clock.Advance(4 * time.Minute)
	a.Sched.Tick(ctx) // the baseline and the last good time
	env.Clock.Advance(time.Minute)
	a.Sched.Tick(ctx)

	env.Clock.Set(env.Clock.Now().AddDate(0, 0, 30))
	if rep := a.Sched.Tick(ctx); rep.Skipped == "clock_paused" {
		t.Fatalf("an offline forward jump paused: %+v", rep)
	}
	fail.Store(true)
	if err := a.Notify.Raise(ctx, notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}

	env.Clock.Set(trueNow.Add(10 * time.Minute)) // set right, offline
	fail.Store(false)
	before := attempts.Load()
	for i := 0; i < 31; i++ {
		if rep := a.Sched.Tick(ctx); rep.Skipped == "clock_paused" {
			t.Fatalf("tick after the correction paused: %+v (the jumped time must not have become last good)", rep)
		}
		if err := a.Notify.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		env.Clock.Advance(time.Minute)
	}
	inc, _ := env.DB.GetIncident(ctx, notify.IncidentKey("service", "", "", faults.CodeSVC01, ""))
	if inc == nil || inc.FirstMailedAt == nil {
		t.Fatalf("alert after the correction = %+v, want mailed within one resend period", inc)
	}
	if got := attempts.Load() - before; got != 1 {
		t.Fatalf("send attempts after the correction = %d, want 1", got)
	}
	for _, m := range sink.Mails() {
		if strings.Contains(m.Subject, "the clock of the main server is wrong") {
			t.Fatalf("clock mail for a trusted offline jump: %q", m.Subject)
		}
	}
}

// Review s5 (1), accepted by P231 with a test: the startup sweep runs before any clock check. After a power cut
// during a backup that also reset the clock, it ends the cut row and queues its retry with dates from the wrong
// clock. Those stamps are cosmetic; this pins that the year folder and the run selection come from the cut row,
// never from the wrong date: same year and occurrence, no run under the wrong clock, no second row for the
// night, no clock-ahead mark, and the retry is the next runnable row once the clock is right.
func TestStartupSweepUnderPastClockIsCosmetic(t *testing.T) {
	r := newCBRig(t, false, true)
	ctx := context.Background()
	// Year-folder mode: the year of a run and the year folders could come from the clock.
	r.cfg.Source.Mode = "fy"
	if r.a.Config().Source.Mode != "fy" {
		t.Fatal("the composed app does not see fy mode")
	}
	if err := os.MkdirAll(filepath.Join(r.env.SourceDir, c20cAuditFY), 0o755); err != nil {
		t.Fatal(err)
	}
	defer func() {
		entries, err := os.ReadDir(r.env.SourceDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != c20cAuditFY {
				t.Errorf("source holds %q: a year folder made from the wrong date", e.Name())
			}
		}
		for _, prefix := range []string{"fy_state:", "fy_active_since:", "final_deadline:", "fy_retired_at:"} {
			kv, err := r.env.DB.SettingsWithPrefix(ctx, prefix)
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range kv {
				if strings.Contains(k, "FY19") || strings.Contains(k, "FY20-") || strings.HasPrefix(v, "2019") || strings.HasPrefix(v, "2020") {
					t.Errorf("year setting written from the wrong date: %s = %s", k, v)
				}
			}
		}
	}()
	night := time.Date(2026, 11, 28, 23, 0, 0, 0, buildinfo.IST())
	cutID := p219RunningRow(t, r.env, night, "scheduled", p219EarlierBoot(t))
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetSetting(ctx, store.KeyClockState, `{"last_good":"`+buildinfo.TS(night.Add(30*time.Minute))+`","episode":{"open":false}}`)
	}); err != nil {
		t.Fatal(err)
	}

	rep, err := r.a.Runner.Sweep(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Abandoned) != 1 || len(rep.RetryRows) != 1 {
		t.Fatalf("sweep = %+v, want the cut row abandoned and one retry", rep)
	}
	cut := p219Row(t, r.env, cutID)
	retry := p219Row(t, r.env, rep.RetryRows[0])
	if cut.Status != string(status.Abandoned) || p219Reason(cut) != "reboot" || cut.FY != c20cAuditFY || !cut.ScheduledFor.Equal(night) {
		t.Fatalf("cut row = %s %s fy %s for %s", cut.Status, p219Reason(cut), cut.FY, cut.ScheduledFor)
	}
	if cut.EndedAt == nil || !cut.EndedAt.Before(*cut.StartedAt) {
		t.Fatalf("cut row ended_at = %v: the accepted cosmetic stamp (before started_at) changed", cut.EndedAt)
	}
	if retry.FY != c20cAuditFY || !retry.ScheduledFor.Equal(night) || retry.Trigger != "retry" || retry.Status != string(status.Queued) {
		t.Fatalf("retry = %+v, want the cut row's year and occurrence", retry)
	}

	// Under the wrong clock: paused, the retry does not run, nothing else is queued.
	r.env.Clock.Advance(4 * time.Minute)
	if rep := r.tick(); rep.Skipped != "clock_paused" {
		t.Fatalf("tick = %+v, want clock_paused", rep)
	}
	n := len(r.runs())
	c20cRunFor(t, r.a, 2*time.Second)
	if got := p219Row(t, r.env, retry.ID); got.Status != string(status.Queued) || got.SyncStartedAt != nil {
		t.Fatalf("retry under the wrong clock = %s (sync %v), want QUEUED, not run", got.Status, got.SyncStartedAt)
	}
	if got := len(r.runs()); got != n {
		t.Fatalf("rows under the wrong clock: %d, want %d", got, n)
	}

	// Set right in the same night, offline: the episode ends, the tick adds no row for the night and marks
	// nothing clock-ahead, and the retry is the next runnable row.
	r.env.Clock.Set(night.Add(90 * time.Minute))
	if res := r.a.ClockWatch.Check(ctx, r.env.Clock.Now(), time.Time{}, clockcheck.ForBackup); res.Kind == clockcheck.KindSkewed {
		t.Fatalf("check after the correction = %+v", res)
	}
	if rep := r.tick(); rep.Skipped != "" {
		t.Fatalf("tick after the correction = %+v", rep)
	}
	rows, err := r.env.DB.RowsForOccurrence(ctx, "backup", "cloud", night)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows of the night after the correction = %d, want the cut row and its retry", len(rows))
	}
	noClockAheadMarks(t, r.runs())
	next, err := r.env.DB.NextRunnable(ctx, []string{"backup"}, r.env.Clock.Now())
	if err != nil || next == nil || next.ID != retry.ID {
		t.Fatalf("next runnable = %+v (%v), want the retry %d", next, err, retry.ID)
	}
	for _, row := range r.runs() {
		if strings.HasPrefix(row.FY, "FY19") {
			t.Fatalf("row %d carries a year of the wrong date: %s", row.ID, row.FY)
		}
	}
}

// cbNoBackupWaits reports whether no backup row is QUEUED or RUNNING.
func cbNoBackupWaits(rows []store.Run) bool {
	for _, row := range rows {
		if row.Job == "backup" && (row.Status == string(status.Queued) || row.Status == string(status.Running)) {
			return false
		}
	}
	return true
}

// c20cRunUntil runs the composed runner's workers until done reports true, polled in real time, or until limit
// passes. It stops the workers before it returns and reports whether done held. Use it instead of c20cRunFor when
// the test needs the runner to have finished something: a fixed run time is too short on a loaded machine.
func c20cRunUntil(t *testing.T, a *App, limit time.Duration, done func() bool) bool {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = a.Runner.Run(ctx)
	}()
	end := time.Now().Add(limit)
	ok := done()
	for !ok && time.Now().Before(end) {
		time.Sleep(20 * time.Millisecond)
		ok = done()
	}
	cancel()
	<-stopped
	return ok
}

// c20cRunFor runs the composed runner's workers for d.
func c20cRunFor(t *testing.T, a *App, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_ = a.Runner.Run(ctx)
}
