package notify_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

type fakeEventLog struct {
	entries []struct {
		id    int
		level string
		msg   string
	}
}

func (f *fakeEventLog) Info(id int, msg string) error {
	f.entries = append(f.entries, struct {
		id    int
		level string
		msg   string
	}{id, "INFO", msg})
	return nil
}
func (f *fakeEventLog) Warning(id int, msg string) error {
	f.entries = append(f.entries, struct {
		id    int
		level string
		msg   string
	}{id, "WARN", msg})
	return nil
}
func (f *fakeEventLog) Error(id int, msg string) error {
	f.entries = append(f.entries, struct {
		id    int
		level string
		msg   string
	}{id, "ERROR", msg})
	return nil
}

func newTestNotifier(t *testing.T, sink *smtpsink.Sink, alerts, reports []string, secFn func() (secrets.Secrets, error)) (*notify.Notifier, *tempenv.Env, *fakeEventLog) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	host, port := sink.Addr()
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = "alerts@example.test"
	cfg.Notifications.Sender = "alerts@example.test"
	cfg.Notifications.Alerts = alerts
	cfg.Notifications.Reports = reports
	cfg.Dashboard.PublicURL = "https://aam.example.test:8443/"

	if secFn == nil {
		secFn = func() (secrets.Secrets, error) {
			return secrets.Secrets{SMTPPassword: "app-password"}, nil
		}
	}
	el := &fakeEventLog{}
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: secFn,
		Send: func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, pw, m, mail.Options{
				Backoff:  []time.Duration{time.Millisecond},
				Attempts: 2,
				Timeout:  2 * time.Second,
			})
		},
		EventLog: el,
		Protect: func(b []byte) ([]byte, error) {
			return append([]byte("DPAPI:"), b...), nil
		},
		Paths: env.Paths,
		Now:   env.Clock.Now,
		Log:   applog.Discard(),
	})
	return n, env, el
}

func TestNTF001_007_FailedRunEmailsAndBody(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	n, env, el := newTestNotifier(t, sink, []string{"ops@example.test"}, []string{"rep@example.test"}, nil)
	ctx := context.Background()

	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var werr error
		id, werr = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       "cloud",
			FY:           "FY26-27",
			PassOrder:    1,
			Trigger:      "scheduled",
			ScheduledFor: env.Clock.Now(),
			Status:       "FAILED",
			StatusReason: ptrStr("fault"),
			FaultCode:    ptrStr(faults.CodeCLD03),
			AppVersion:   "2.0.0",
		})
		return werr
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.OnRunEnd(ctx, run, notify.RunEndInfo{}); err != nil {
		t.Fatal(err)
	}

	mails := sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("got %d mails, want 1", len(mails))
	}
	if !strings.HasPrefix(mails[0].Subject, "[AAM Backup ACTION] Firm - ") {
		t.Fatalf("Subject = %q", mails[0].Subject)
	}
	if !strings.Contains(mails[0].Body, fmt.Sprintf("/runs/%d", id)) {
		t.Fatalf("body missing /runs/%d link", id)
	}
	if len(el.entries) == 0 || el.entries[0].id != 202 {
		t.Fatalf("eventlog = %+v", el.entries)
	}
	inc, err := env.DB.GetIncident(ctx, notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeCLD03, ""))
	if err != nil || inc == nil || inc.FirstMailedAt == nil {
		t.Fatalf("incident = %+v, err=%v", inc, err)
	}
}

func TestNTF002_003_004_006_PureHelpers(t *testing.T) {
	if got := notify.IncidentKey("run_failed", "", "", "AAM-SYS-01", ""); got != "run_failed:-:-:AAM-SYS-01" {
		t.Fatalf("IncidentKey = %q", got)
	}
	if got := notify.Subject("Firm", "ACTION", true, "Disk full"); got != "[AAM Backup CRITICAL] Firm - Disk full" {
		t.Fatalf("Subject critical = %q", got)
	}
	cfg := config.Default()
	cfg.Notifications.Alerts = nil
	cfg.Notifications.Reports = []string{"a@example.test", "A@example.test", "b@example.test"}
	if got := notify.Recipients(&cfg, "alerts"); len(got) != 2 {
		t.Fatalf("Recipients fallback/dedup = %v", got)
	}

	cfg.Dashboard.PublicURL = "https://dash.local/"
	if got := notify.DashboardURL(&cfg, notify.URLEnv{}); got != "https://dash.local" {
		t.Fatalf("DashboardURL public = %q", got)
	}
	cfg.Dashboard.PublicURL = ""
	cfg.Dashboard.Listen = "0.0.0.0:9443"
	got := notify.DashboardURL(&cfg, notify.URLEnv{
		Hostname:   func() (string, error) { return "srv01", nil },
		LookupHost: func(string) ([]string, error) { return nil, errors.New("no dns") },
		LocalIPv4:  func() ([]string, error) { return []string{"192.168.1.50"}, nil },
	})
	if got != "https://192.168.1.50:9443" {
		t.Fatalf("DashboardURL IP fallback = %q", got)
	}
}

func TestNTF005_032_033_034_037_BannerAndFailures(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "good"})
	ctx := context.Background()

	// NTF-005: NO_RECIPIENTS
	nNoRecip, _, _ := newTestNotifier(t, sink, nil, nil, nil)
	// A one-off with no recipients is recorded and reported as not sent (review finding D).
	// AAM-SVC-04 is a mailed WARNING one-off (P155); AAM-SYS-10 would be dashboard-only (C1).
	if err := nNoRecip.OneOff(ctx, "WARNING", faults.CodeSVC04, nil, nil); !errors.Is(err, notify.ErrNotSent) {
		t.Fatalf("OneOff without recipients = %v, want ErrNotSent", err)
	}

	// NTF-032: 535 sets MAIL-01 banner
	n535, _, el := newTestNotifier(t, sink, []string{"ops@example.test"}, nil, func() (secrets.Secrets, error) {
		return secrets.Secrets{SMTPPassword: "wrong"}, nil
	})
	_ = n535.Raise(ctx, notify.Event{Code: faults.CodeCLD03, Target: "cloud", FY: "FY26-27"})
	code, _, ok := n535.GetBanner(ctx)
	if !ok || code != notify.BannerCodeAuth {
		t.Fatalf("banner = (%q, %v), want AAM-MAIL-01", code, ok)
	}
	found210 := false
	for _, e := range el.entries {
		if e.id == 210 {
			found210 = true
		}
	}
	if !found210 {
		t.Fatalf("expected Event Log 210 on 535, got %+v", el.entries)
	}

	// NTF-034 & NTF-037: secrets unreadable (MAIL-02) does not overwrite MAIL-01
	nBadSec, envBad, _ := newTestNotifier(t, sink, []string{"ops@example.test"}, nil, func() (secrets.Secrets, error) {
		return secrets.Secrets{}, errors.New("dpapi failed")
	})
	nBadSec = notify.New(notify.Deps{
		DB: n535DB(n535, envBad),
		Config: func() *config.Config {
			c := config.Default()
			c.Notifications.Alerts = []string{"ops@example.test"}
			return &c
		},
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{}, errors.New("dpapi failed") },
		Now:     envBad.Clock.Now,
		Log:     applog.Discard(),
	})
	_ = nBadSec.OneOff(ctx, "WARNING", faults.CodeSYS10, nil, nil)
	code2, _, _ := n535.GetBanner(ctx)
	if code2 != notify.BannerCodeAuth {
		t.Fatalf("MAIL-02 overwrote MAIL-01: %q", code2)
	}
}

func n535DB(_ *notify.Notifier, env *tempenv.Env) *store.DB {
	return env.DB
}

func TestNTF033_BannerClearedOnSent(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "good"})
	pw := "wrong"
	n, _, _ := newTestNotifier(t, sink, []string{"ops@example.test"}, nil, func() (secrets.Secrets, error) {
		return secrets.Secrets{SMTPPassword: pw}, nil
	})
	ctx := context.Background()
	_ = n.Raise(ctx, notify.Event{Code: faults.CodeCLD03, Target: "cloud", FY: "FY26-27"})
	if code, _, ok := n.GetBanner(ctx); !ok || code != notify.BannerCodeAuth {
		t.Fatalf("expected MAIL-01, got %q %v", code, ok)
	}
	pw = "good"
	_ = n.OneOff(ctx, "WARNING", faults.CodeSVC04, nil, nil)
	if code, _, ok := n.GetBanner(ctx); ok {
		t.Fatalf("expected banner cleared, got %q", code)
	}
}

func TestNTF039_Healthcheck(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	n, env, _ := newTestNotifier(t, sink, []string{"ops@example.test"}, nil, nil)
	cfg := config.Default()
	cfg.Notifications.HealthcheckURL = srv.URL + "/"
	n = notify.New(notify.Deps{
		DB:     env.DB,
		Config: func() *config.Config { return &cfg },
		HTTP:   srv.Client(),
		Now:    env.Clock.Now,
		Log:    applog.Discard(),
	})

	ctx := context.Background()
	n.Ping(ctx, notify.PingStart)
	n.Ping(ctx, notify.PingSuccess)
	n.Ping(ctx, notify.PingFail)
	if len(paths) != 3 || paths[0] != "/start" || paths[1] != "/" || paths[2] != "/fail" {
		t.Fatalf("healthcheck paths = %v", paths)
	}
}

func TestNTF040_LastGoodAlerts(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	n, env, _ := newTestNotifier(t, sink, []string{"ops@example.test"}, []string{"rep@example.test"}, nil)
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost = "smtp.gmail.com"
	cfg.Notifications.SMTPPort = 587
	cfg.Notifications.SMTPUsername = "a@example.test"
	cfg.Notifications.Sender = "a@example.test"
	cfg.Notifications.Alerts = []string{"ops@example.test"}

	if err := n.WriteLastGood(&cfg); err != nil {
		t.Fatalf("WriteLastGood: %v", err)
	}
	unprotect := func(b []byte) ([]byte, error) {
		return []byte(strings.TrimPrefix(string(b), "DPAPI:")), nil
	}
	lg, pw, err := notify.ReadLastGood(env.Paths.LastGoodAlerts(), unprotect)
	if err != nil || pw != "app-password" || lg.FirmName != "Firm" {
		t.Fatalf("ReadLastGood: lg=%+v pw=%q err=%v", lg, pw, err)
	}

	// Secrets unreadable preserves existing encrypted password.
	n2 := notify.New(notify.Deps{
		Paths:   env.Paths,
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{}, errors.New("unreadable") },
		Now:     env.Clock.Now,
		Log:     applog.Discard(),
	})
	if err := n2.WriteLastGood(&cfg); err != nil {
		t.Fatalf("WriteLastGood fallback: %v", err)
	}
	_, pw2, err := notify.ReadLastGood(env.Paths.LastGoodAlerts(), unprotect)
	if err != nil || pw2 != "app-password" {
		t.Fatalf("expected preserved password, got pw=%q err=%v", pw2, err)
	}
	_ = os.Remove(env.Paths.LastGoodAlerts())
}

func TestNTF047_049_OneOffAndSendTest(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	n, env, _ := newTestNotifier(t, sink, []string{"ops@example.test"}, []string{"OPS@example.test"}, nil)
	ctx := context.Background()

	// C1: a dashboard-only one-off (AAM-SYS-10) sends and records nothing.
	if err := n.OneOff(ctx, "WARNING", faults.CodeSYS10, nil, nil); err != nil {
		t.Fatal(err)
	}
	if notifs, _ := env.DB.ListNotifications(ctx, 10); len(notifs) != 0 {
		t.Fatalf("dashboard-only OneOff recorded %+v", notifs)
	}
	// AAM-SVC-04, a kill mail, stays mailed (P155).
	if err := n.OneOff(ctx, "WARNING", faults.CodeSVC04, nil, nil); err != nil {
		t.Fatal(err)
	}
	notifs, err := env.DB.ListNotifications(ctx, 10)
	if err != nil || len(notifs) != 1 || notifs[0].IncidentKey != nil || notifs[0].Kind != "WARNING" {
		t.Fatalf("OneOff notifications = %+v, err=%v", notifs, err)
	}

	outcomes, err := n.SendTest(ctx, false)
	if err != nil || len(outcomes) != 1 || outcomes[0].Outcome != "SENT" || outcomes[0].List != "alerts+reports" {
		t.Fatalf("SendTest equal lists = %+v, err=%v", outcomes, err)
	}
}

func ptrStr(s string) *string { return &s }
