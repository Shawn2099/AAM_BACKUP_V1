package notify_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

// ntfRig is a test Notifier with a counted Send hook, a captured Event Log and
// a captured slog buffer. All mail goes to the loopback smtpsink.
type ntfRig struct {
	N      *notify.Notifier
	Env    *tempenv.Env
	EL     *fakeEventLog
	Sink   *smtpsink.Sink
	Cfg    *config.Config
	Sends  *int32
	LogBuf *bytes.Buffer
}

type ntfRigOpts struct {
	alerts   []string
	reports  []string
	password string // SMTP password returned by Secrets; default "app-password" (valid)
}

func newNTFRig(t *testing.T, o ntfRigOpts) *ntfRig {
	t.Helper()
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	env := tempenv.New(t, tempenv.Options{})
	host, port := sink.Addr()
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = "alerts@example.test"
	cfg.Notifications.Sender = "alerts@example.test"
	cfg.Notifications.Alerts = o.alerts
	cfg.Notifications.Reports = o.reports
	cfg.Dashboard.PublicURL = "https://aam.example.test:8443/"
	pw := o.password
	if pw == "" {
		pw = "app-password"
	}
	var sends int32
	el := &fakeEventLog{}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: pw}, nil },
		Send: func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result {
			atomic.AddInt32(&sends, 1)
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, password, m, mail.Options{
				Backoff:  []time.Duration{time.Millisecond},
				Attempts: 1,
				Timeout:  2 * time.Second,
			})
		},
		EventLog: el,
		Protect: func(b []byte) ([]byte, error) {
			return append([]byte("DPAPI:"), b...), nil
		},
		Paths: env.Paths,
		Now:   env.Clock.Now,
		Log:   logger,
	})
	return &ntfRig{N: n, Env: env, EL: el, Sink: sink, Cfg: &cfg, Sends: &sends, LogBuf: &buf}
}

// ntfSeq makes ScheduledFor unique per inserted row (the runs table may index it).
var ntfSeq int64

type runOpt func(*store.NewRun)

func ntfCode(c string) runOpt         { return func(r *store.NewRun) { r.FaultCode = &c } }
func ntfReason(s string) runOpt       { return func(r *store.NewRun) { r.StatusReason = &s } }
func ntfFY(fy string) runOpt          { return func(r *store.NewRun) { r.FY = fy } }
func ntfJob(j string) runOpt          { return func(r *store.NewRun) { r.Job = j } }
func ntfTrigger(tr string) runOpt     { return func(r *store.NewRun) { r.Trigger = tr } }
func ntfTarget(tg string) runOpt      { return func(r *store.NewRun) { r.Target = tg } }
func ntfNotBefore(t time.Time) runOpt { return func(r *store.NewRun) { r.NotBefore = &t } }

// ntfRun inserts a run row with the given status and returns it as read back from the DB.
func ntfRun(t *testing.T, env *tempenv.Env, status string, opts ...runOpt) store.Run {
	t.Helper()
	seq := atomic.AddInt64(&ntfSeq, 1)
	r := store.NewRun{
		Job:          "backup",
		Target:       "cloud",
		FY:           "FY26-27",
		PassOrder:    1,
		Trigger:      "scheduled",
		ScheduledFor: env.Clock.Now().Add(time.Duration(seq) * time.Second),
		Status:       status,
		AppVersion:   "2.0.0",
	}
	for _, o := range opts {
		o(&r)
	}
	return ntfInsert(t, env, r)
}

// ntfRetryRow inserts a QUEUED follow-up (transport retry) row for the same key as its parent.
func ntfRetryRow(t *testing.T, env *tempenv.Env, reason string, notBefore time.Time, opts ...runOpt) store.Run {
	t.Helper()
	rs := reason
	all := append([]runOpt{ntfTrigger("retry"), func(r *store.NewRun) { r.Reason = &rs }, ntfNotBefore(notBefore)}, opts...)
	return ntfRun(t, env, "QUEUED", all...)
}

func ntfInsert(t *testing.T, env *tempenv.Env, r store.NewRun) store.Run {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, r)
		return err
	}); err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	run, err := env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return run
}

// ntfSetMode sets runs.mode on a row and returns it re-read.
func ntfSetMode(t *testing.T, env *tempenv.Env, run store.Run, mode string) store.Run {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetMode(ctx, run.ID, mode, nil)
	}); err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	r, err := env.DB.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// ntfMarkRunning moves a QUEUED row to RUNNING and returns it re-read.
func ntfMarkRunning(t *testing.T, env *tempenv.Env, run store.Run) store.Run {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, run.ID, store.RunStart{StartedAt: env.Clock.Now(), BootID: "boot-test", PID: 4242, RunDir: `C:\run`})
	}); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	r, err := env.DB.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func ntfIncident(t *testing.T, env *tempenv.Env, key string) *store.Incident {
	t.Helper()
	inc, err := env.DB.GetIncident(context.Background(), key)
	if err != nil {
		t.Fatalf("GetIncident(%s): %v", key, err)
	}
	return inc
}

func ntfNotifications(t *testing.T, env *tempenv.Env) []store.Notification {
	t.Helper()
	rows, err := env.DB.ListNotifications(context.Background(), 500)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	return rows
}

func ntfCountOutcome(rows []store.Notification, outcome string) int {
	n := 0
	for _, r := range rows {
		if r.Outcome == outcome {
			n++
		}
	}
	return n
}

func ntfMustOnRunEnd(t *testing.T, rig *ntfRig, run store.Run, info notify.RunEndInfo) {
	t.Helper()
	if err := rig.N.OnRunEnd(context.Background(), run, info); err != nil {
		t.Fatalf("OnRunEnd(run %d, %s): %v", run.ID, run.Status, err)
	}
}

func ntfMustFlush(t *testing.T, rig *ntfRig) {
	t.Helper()
	if err := rig.N.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}
}

func ntfSetClock(rig *ntfRig, at time.Time) {
	rig.Env.Clock.Set(at)
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func mailSubjects(ms []smtpsink.Mail) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Subject)
	}
	return out
}

func anyContains(ss []string, sub string) bool {
	for _, s := range ss {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func ctxBG() context.Context { return context.Background() }

// ntfRetryOf marks a row as a retry (trigger=retry) with the trigger reason (03 s3 runs.reason).
func ntfRetryOf(reason string) runOpt {
	return func(r *store.NewRun) {
		rs := reason
		r.Trigger = "retry"
		r.Reason = &rs
	}
}

// ntfFinish moves a row (the same row, so held incidents see their follow-up end) to a
// terminal status. QUEUED rows are started first.
func ntfFinish(t *testing.T, env *tempenv.Env, run store.Run, status, reason string, code *string) store.Run {
	t.Helper()
	ctx := context.Background()
	if run.Status == "QUEUED" {
		run = ntfMarkRunning(t, env, run)
	}
	term := store.Terminal{Status: status, StatusReason: reason, FaultCode: code, EndedAt: env.Clock.Now(), DetailPatch: "{}"}
	if err := env.DB.Write(ctx, func(tx *store.Tx) error { return tx.Finish(ctx, run.ID, term) }); err != nil {
		t.Fatalf("Finish(%d -> %s): %v", run.ID, status, err)
	}
	r, err := env.DB.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// ntfRunMode inserts a row, starts it, sets runs.mode while RUNNING, then finishes it.
func ntfRunMode(t *testing.T, env *tempenv.Env, status, reason string, code *string, mode string, opts ...runOpt) store.Run {
	t.Helper()
	run := ntfRun(t, env, "QUEUED", opts...)
	run = ntfMarkRunning(t, env, run)
	run = ntfSetMode(t, env, run, mode)
	return ntfFinish(t, env, run, status, reason, code)
}
