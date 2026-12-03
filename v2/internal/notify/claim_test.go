package notify_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/testsupport/tempenv"
)

// Review finding C: the watchdog's Raise and the service's Flush run in two processes (two Notifiers, so
// sendMu does not help) on one database. The Flush lands during the watchdog's slow SMTP send: one mail.
func TestTwoProcessesMailAnIncidentOnce(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"a@example.test"}
	var sends int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	newN := func() *notify.Notifier {
		return notify.New(notify.Deps{
			DB:      env.DB,
			Config:  func() *config.Config { return &cfg },
			Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "x"}, nil },
			Now:     env.Clock.Now,
			Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
				atomic.AddInt32(&sends, 1)
				entered <- struct{}{}
				<-release
				return mail.Result{Outcome: mail.SENT, MessageID: "<1@x>"}
			},
		})
	}
	watchdog, service := newN(), newN()
	ctx := context.Background()
	done := make(chan error, 2)
	go func() { done <- watchdog.RaiseAndMail(ctx, notify.Event{Code: faults.CodeSYS03, Extra: "morning"}) }()
	<-entered
	go func() { done <- service.Flush(ctx) }()
	select {
	case <-entered:
	case <-time.After(500 * time.Millisecond):
	}
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if got := atomic.LoadInt32(&sends); got != 1 {
		t.Fatalf("sends = %d, want 1", got)
	}
	// After the send the claim is gone: a later Flush sends nothing (already mailed) and does not hang.
	if err := service.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	inc, _ := env.DB.GetIncident(ctx, notify.IncidentKey("stale", "", "", faults.CodeSYS03, "morning"))
	if inc == nil || inc.SendingUntil != nil || inc.Sends != 1 {
		t.Fatalf("incident after send = %+v", inc)
	}
}

// Review finding D: a secrets failure inside notify is reported as "not sent" to the watchdog (RaiseAndMail,
// OneOff), so it falls back to direct mail; plain Raise keeps returning nil for the service's callers.
func TestNotSentReported(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"a@example.test"}
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{}, errors.New("dpapi: key not valid") },
		Now:     env.Clock.Now,
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			return mail.Result{Outcome: mail.SENT}
		},
	})
	ctx := context.Background()
	if err := n.RaiseAndMail(ctx, notify.Event{Code: faults.CodeSVC01}); !errors.Is(err, notify.ErrNotSent) {
		t.Fatalf("RaiseAndMail with unreadable secrets = %v, want ErrNotSent", err)
	}
	if err := n.Raise(ctx, notify.Event{Code: faults.CodeSYS15, Extra: "watchdog_state"}); err != nil {
		t.Fatalf("Raise with unreadable secrets = %v, want nil (stored, retried later)", err)
	}
	if err := n.OneOff(ctx, "WARNING", faults.CodeSVC04, nil, nil); !errors.Is(err, notify.ErrNotSent) {
		t.Fatalf("OneOff with unreadable secrets = %v, want ErrNotSent", err)
	}
	// The unmailed incident stays stored and unclaimed, so a later pass can retry it.
	inc, _ := env.DB.GetIncident(ctx, notify.IncidentKey("service", "", "", faults.CodeSVC01, ""))
	if inc == nil || inc.FirstMailedAt != nil || inc.SendingUntil != nil {
		t.Fatalf("incident = %+v", inc)
	}

	// SMTP failure with good secrets: also not sent.
	n2 := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "x"}, nil },
		Now:     env.Clock.Now,
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			return mail.Result{Outcome: mail.FAILED_TEMP, Err: "connection refused"}
		},
	})
	if err := n2.OneOff(ctx, "WARNING", faults.CodeSVC04, nil, nil); !errors.Is(err, notify.ErrNotSent) {
		t.Fatalf("OneOff with SMTP down = %v, want ErrNotSent", err)
	}
	if err := n2.RaiseAndMail(ctx, notify.Event{Code: faults.CodeSVC01}); !errors.Is(err, notify.ErrNotSent) {
		t.Fatalf("RaiseAndMail with SMTP down = %v, want ErrNotSent", err)
	}
}

// Review finding G (P94): watchdog alerts also go to notifications.support; other alerts do not.
func TestSupportRecipientsForWatchdogMail(t *testing.T) {
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"office@firm.test"}
	cfg.Notifications.Support = []string{"help@vendor.test", "OFFICE@firm.test"}
	got := notify.RecipientsFor(&cfg, "alerts", faults.CodeSVC01)
	if !slices.Equal(got, []string{"office@firm.test", "help@vendor.test"}) {
		t.Fatalf("watchdog recipients = %v", got)
	}
	if got := notify.RecipientsFor(&cfg, "alerts", faults.CodeCLD03); !slices.Equal(got, []string{"office@firm.test"}) {
		t.Fatalf("non-watchdog recipients = %v", got)
	}
	if got := notify.RecipientsFor(&cfg, "reports", faults.CodeSVC01); slices.Contains(got, "help@vendor.test") {
		t.Fatalf("reports audience got the support list: %v", got)
	}
	cfg.Notifications.Support = nil
	if got := notify.RecipientsFor(&cfg, "alerts", faults.CodeSVC01); !slices.Equal(got, []string{"office@firm.test"}) {
		t.Fatalf("empty support list changed recipients: %v", got)
	}

	// Through a real send: the To list of an SVC01 mail holds the support address.
	env := tempenv.New(t, tempenv.Options{})
	cfg.Notifications.Support = []string{"help@vendor.test"}
	var to []string
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "x"}, nil },
		Now:     env.Clock.Now,
		Send: func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
			to = m.To
			return mail.Result{Outcome: mail.SENT}
		},
	})
	if err := n.RaiseAndMail(context.Background(), notify.Event{Code: faults.CodeSVC01}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(to, "help@vendor.test") {
		t.Fatalf("SVC01 mail to = %v", to)
	}
}
