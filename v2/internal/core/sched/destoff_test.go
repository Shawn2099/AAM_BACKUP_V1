package sched_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// offRig is the scheduler with the real notifier; mails are recorded, never sent.
type offRig struct {
	s     *sched.Scheduler
	n     *notify.Notifier
	env   *tempenv.Env
	cfg   *config.Config
	mails []mail.Mail
	fail  bool // the next sends fail
}

func newOffRig(t *testing.T) *offRig {
	t.Helper()
	ist := buildinfo.IST()
	env := tempenv.New(t, tempenv.Options{Now: time.Date(2026, 11, 28, 22, 0, 0, 0, ist)})
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Cloud.Schedule = "daily 18:00"
	cfg.Cloud.MaxHours = 6
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	g := &offRig{env: env, cfg: &cfg}
	conf := func() *config.Config { return &cfg }
	ctx := context.Background()
	installed := time.Date(2026, 11, 20, 10, 0, 0, 0, ist)
	_ = env.DB.Write(ctx, func(tx *store.Tx) error {
		_ = tx.SetTime(ctx, store.KeyInstalledAt, installed)
		// The schedule floor is now: the first tick queues nothing and records no missed nights.
		return tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", "cloud"), env.Clock.Now())
	})
	g.n = notify.New(notify.Deps{
		DB:      env.DB,
		Config:  conf,
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
			if g.fail {
				return mail.Result{Outcome: mail.FAILED_TEMP, Err: "down"}
			}
			g.mails = append(g.mails, m)
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		Paths: env.Paths,
		Now:   env.Clock.Now,
	})
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake, Store: env.DB, Paths: env.Paths, Now: env.Clock.Now,
		Log: applog.Discard(), Config: conf, Notify: g.n,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.s = sched.New(sched.Deps{
		Store: env.DB, Runner: r, Notify: g.n, Paths: env.Paths, Config: conf, Now: env.Clock.Now,
		Uptime: func() time.Duration { return time.Hour }, PID: 4321, BootID: "boot", Log: applog.Discard(),
	})
	return g
}

// incident seeds an open fault of target that was mailed two days ago.
func (g *offRig) incident(t *testing.T, class, code, target string, critical bool) store.Incident {
	t.Helper()
	at := g.env.Clock.Now().Add(-48 * time.Hour)
	inc := store.Incident{
		Key: notify.IncidentKey(class, target, "FY26-27", code, ""), Class: class, Kind: "ACTION", Critical: critical,
		FaultCode: code, Target: target, FY: "FY26-27", Job: "backup", OpenedAt: at,
		FirstMailedAt: &at, LastSentAt: &at, Sends: 1, DetailJSON: "{}",
	}
	if err := g.env.DB.PutIncident(context.Background(), inc); err != nil {
		t.Fatal(err)
	}
	return inc
}

func (g *offRig) modeState(t *testing.T) store.DestModeSince {
	t.Helper()
	ms, ok, err := g.env.DB.GetDestModeSince(context.Background(), "cloud")
	if err != nil || !ok {
		t.Fatalf("dest_mode_since: %v %v", ok, err)
	}
	return ms
}

func stillOpen(t *testing.T, env *tempenv.Env, key string) bool {
	t.Helper()
	inc, err := env.DB.GetIncident(context.Background(), key)
	if err != nil || inc == nil {
		t.Fatalf("incident %s: %v", key, err)
	}
	return inc.ClosedAt == nil
}

// P183: switching a destination off with open faults sends one mail listing them, once; later ticks, a restart
// of the scheduler and the 7-day critical reminder send nothing more, and the faults stay open.
func TestTickSwitchOffReportsOpenFaultsOnce(t *testing.T) {
	g := newOffRig(t)
	ctx := context.Background()
	a := g.incident(t, "run_failed", "AAM-CLD-03", "cloud", false)
	b := g.incident(t, "snapshot", "AAM-SNP-01", "cloud", true)
	g.incident(t, "run_failed", "AAM-NAS-01", "nas", false) // another destination: not listed

	g.s.Tick(ctx)
	if len(g.mails) != 0 {
		t.Fatalf("scheduled destination: %d mails, want 0", len(g.mails))
	}

	g.cfg.Cloud.Schedule = "off"
	offAt := g.env.Clock.Now()
	g.s.Tick(ctx)
	if len(g.mails) != 1 {
		t.Fatalf("switch-off: %d mails, want 1", len(g.mails))
	}
	m := g.mails[0]
	if !strings.Contains(m.Subject, "Backup destination turned off with open problems") {
		t.Errorf("subject = %q", m.Subject)
	}
	for _, want := range []string{"AAM-CLD-03", "AAM-SNP-01", "approve closing", faultsDate(offAt)} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("mail text lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, "AAM-NAS-01") {
		t.Errorf("mail lists the other destination's fault:\n%s", m.Text)
	}
	if ms := g.modeState(t); !ms.FaultsReported || !ms.Since.Equal(offAt) {
		t.Fatalf("state after the mail = %+v", ms)
	}

	// More ticks, a new scheduler over the same database, and 8 days later the critical reminder: no mail.
	g.env.Clock.Advance(time.Minute)
	g.s.Tick(ctx)
	g2 := sched.New(sched.Deps{Store: g.env.DB, Runner: nil, Notify: g.n, Paths: g.env.Paths,
		Config: func() *config.Config { return g.cfg }, Now: g.env.Clock.Now,
		Uptime: func() time.Duration { return time.Hour }, Log: applog.Discard()})
	g2.Tick(ctx)
	g.env.Clock.Advance(8 * 24 * time.Hour)
	g.s.Tick(ctx)
	if err := g.n.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if len(g.mails) != 1 {
		t.Fatalf("after the switch-off mail: %d mails, want 1 in total", len(g.mails))
	}
	if !stillOpen(t, g.env, a.Key) || !stillOpen(t, g.env, b.Key) {
		t.Fatal("faults must stay open until closing is approved")
	}

	// Switched on again: the critical reminder is due and goes out (control for the Flush gate).
	g.cfg.Cloud.Schedule = "daily 18:00"
	if err := g.n.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if len(g.mails) != 2 || !strings.Contains(g.mails[1].Subject, "Backups are running without a snapshot") {
		t.Fatalf("destination on again: %d mails, want the critical reminder as the second", len(g.mails))
	}
}

func faultsDate(t time.Time) string { return t.In(buildinfo.IST()).Format("2 Jan 2006 15:04") }

// P183: no open faults at switch-off: no mail, and the state is marked reported so a later fault is not swept
// into a "last time" mail.
func TestTickSwitchOffWithoutFaultsSendsNothing(t *testing.T) {
	g := newOffRig(t)
	ctx := context.Background()
	g.cfg.Cloud.Schedule = "off"
	g.s.Tick(ctx)
	if len(g.mails) != 0 {
		t.Fatalf("%d mails, want 0", len(g.mails))
	}
	if ms := g.modeState(t); !ms.FaultsReported {
		t.Fatalf("state = %+v, want reported", ms)
	}
	g.incident(t, "run_failed", "AAM-CLD-03", "cloud", false)
	g.env.Clock.Advance(time.Hour)
	g.s.Tick(ctx)
	if len(g.mails) != 0 {
		t.Fatalf("later fault: %d mails, want 0", len(g.mails))
	}
}

// P183: a switch-off mail that does not go out is tried again after notify.MailResendAfter, not every tick, and
// sent once.
func TestTickSwitchOffMailRetried(t *testing.T) {
	g := newOffRig(t)
	ctx := context.Background()
	g.incident(t, "run_failed", "AAM-CLD-03", "cloud", false)
	g.cfg.Cloud.Schedule = "off"
	g.fail = true
	g.s.Tick(ctx)
	ms := g.modeState(t)
	if ms.FaultsReported || ms.ReportTriedAt == nil {
		t.Fatalf("after a failed send: %+v", ms)
	}
	g.fail = false
	g.env.Clock.Advance(10 * time.Minute)
	g.s.Tick(ctx)
	if len(g.mails) != 0 {
		t.Fatalf("retried before %v: %d mails", notify.MailResendAfter, len(g.mails))
	}
	g.env.Clock.Advance(notify.MailResendAfter)
	g.s.Tick(ctx)
	g.env.Clock.Advance(notify.MailResendAfter)
	g.s.Tick(ctx)
	if len(g.mails) != 1 {
		t.Fatalf("after the retry: %d mails, want 1", len(g.mails))
	}
	if ms := g.modeState(t); !ms.FaultsReported || ms.ReportTriedAt != nil {
		t.Fatalf("state after the retry = %+v", ms)
	}
}

// P183: off, then manual, then off again is a new switch-off: its open faults are reported again.
func TestTickSwitchOffAgainReportsAgain(t *testing.T) {
	g := newOffRig(t)
	ctx := context.Background()
	g.incident(t, "run_failed", "AAM-CLD-03", "cloud", false)
	g.cfg.Cloud.Schedule = "off"
	g.s.Tick(ctx)
	g.env.Clock.Advance(time.Hour)
	g.cfg.Cloud.Schedule = "manual"
	g.s.Tick(ctx)
	if len(g.mails) != 1 {
		t.Fatalf("manual-only: %d mails, want 1", len(g.mails))
	}
	g.env.Clock.Advance(time.Hour)
	g.cfg.Cloud.Schedule = "off"
	g.s.Tick(ctx)
	if len(g.mails) != 2 {
		t.Fatalf("switched off again: %d mails, want 2", len(g.mails))
	}
}

// PB2: a switch-off mail that failed while the clock was 30 days ahead has ReportTriedAt in the future. Once the
// clock is corrected the mail is retried, not held back until the future date.
func TestTickSwitchOffMailRetriedAfterForwardJump(t *testing.T) {
	g := newOffRig(t)
	ctx := context.Background()
	g.incident(t, "run_failed", "AAM-CLD-03", "cloud", false)
	trueNow := g.env.Clock.Now()
	g.env.Clock.Set(trueNow.AddDate(0, 0, 30))
	g.cfg.Cloud.Schedule = "off"
	g.fail = true
	g.s.Tick(ctx)
	if ms := g.modeState(t); ms.FaultsReported || ms.ReportTriedAt == nil {
		t.Fatalf("after a failed send: %+v", ms)
	}
	g.fail = false
	g.env.Clock.Set(trueNow.Add(time.Minute))
	g.s.Tick(ctx)
	if len(g.mails) != 1 {
		t.Fatalf("after the correction: %d mails, want 1 (not held until the future attempt + 30 min)", len(g.mails))
	}
	if ms := g.modeState(t); !ms.FaultsReported {
		t.Fatalf("state after the retry = %+v", ms)
	}
}
