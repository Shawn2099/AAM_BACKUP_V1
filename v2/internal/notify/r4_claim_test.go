package notify_test

import (
	"context"
	"strings"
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

// TestR4_6_TwoProcessesRetryResolvedOnce: the service and the watchdog (two Notifiers, one database) both flush
// while the first RESOLVED retry is still in SMTP; only one RESOLVED goes out.
func TestR4_6_TwoProcessesRetryResolvedOnce(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"a@example.test"}
	var resolvedSends int32
	var failFirst atomic.Bool
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	newN := func() *notify.Notifier {
		return notify.New(notify.Deps{
			DB:      env.DB,
			Config:  func() *config.Config { return &cfg },
			Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "x"}, nil },
			Now:     env.Clock.Now,
			Send: func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
				if strings.HasPrefix(m.Subject, "[AAM Backup RESOLVED]") {
					if failFirst.Load() {
						return mail.Result{Outcome: mail.FAILED_TEMP, Err: "refused"}
					}
					atomic.AddInt32(&resolvedSends, 1)
					entered <- struct{}{}
					<-release
				}
				return mail.Result{Outcome: mail.SENT, MessageID: "<1@x>"}
			},
		})
	}
	service, watchdog := newN(), newN()
	ctx := context.Background()
	if err := service.Raise(ctx, notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"}); err != nil {
		t.Fatal(err)
	}
	open, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil || len(open) != 1 {
		t.Fatalf("setup: %v %v", open, err)
	}
	failFirst.Store(true)
	if err := service.CloseKey(ctx, open[0].Key, "good_run"); err != nil {
		t.Fatal(err)
	}
	failFirst.Store(false)
	env.Clock.Advance(notify.MailResendAfter + time.Minute)

	done := make(chan error, 2)
	go func() { done <- service.Flush(ctx) }()
	<-entered
	go func() { done <- watchdog.Flush(ctx) }()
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
	if got := atomic.LoadInt32(&resolvedSends); got != 1 {
		t.Fatalf("RESOLVED sent %d times, want 1", got)
	}
}

// TestR4_6_CloseAndFlushSendResolvedOnce: the incident closes (its RESOLVED mail is in SMTP) while the light worker
// flushes. The incident is closed and has no RESOLVED record yet, so flush must not send the same mail again.
func TestR4_6_CloseAndFlushSendResolvedOnce(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"a@example.test"}
	var resolvedSends int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "x"}, nil },
		Now:     env.Clock.Now,
		Send: func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
			if strings.HasPrefix(m.Subject, "[AAM Backup RESOLVED]") {
				atomic.AddInt32(&resolvedSends, 1)
				entered <- struct{}{}
				<-release
			}
			return mail.Result{Outcome: mail.SENT, MessageID: "<1@x>"}
		},
	})
	ctx := context.Background()
	if err := n.Raise(ctx, notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"}); err != nil {
		t.Fatal(err)
	}
	open, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil || len(open) != 1 {
		t.Fatalf("setup: %v %v", open, err)
	}
	env.Clock.Advance(24 * time.Hour) // the first mail is a day old, as after a night
	done := make(chan error, 2)
	go func() { done <- n.CloseKey(ctx, open[0].Key, "good_run") }()
	<-entered
	go func() { done <- n.Flush(ctx) }()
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
	if got := atomic.LoadInt32(&resolvedSends); got != 1 {
		t.Fatalf("RESOLVED sent %d times, want 1", got)
	}
}
