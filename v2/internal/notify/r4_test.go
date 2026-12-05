package notify_test

import (
	"context"
	"strings"
	"sync"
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

func r4Notifier(env *tempenv.Env, send func(context.Context, mail.Settings, string, mail.Mail) mail.Result) *notify.Notifier {
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"a@example.test"}
	return notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "x"}, nil },
		Now:     env.Clock.Now,
		Send:    send,
	})
}

// TestR4_6_FailedResolvedMailIsRetriedByFlush: the RESOLVED mail fails when the incident closes; the closed row
// is no longer an open incident, yet Flush still sends it once the 30-minute resend rule allows, and only once.
func TestR4_6_FailedResolvedMailIsRetriedByFlush(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	var mu sync.Mutex
	failResolved := false
	var kinds []string
	n := r4Notifier(env, func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
		mu.Lock()
		defer mu.Unlock()
		resolved := strings.HasPrefix(m.Subject, "[AAM Backup RESOLVED]")
		if resolved && failResolved {
			return mail.Result{Outcome: mail.FAILED_TEMP, Err: "refused"}
		}
		if resolved {
			kinds = append(kinds, "RESOLVED")
		} else {
			kinds = append(kinds, "OPEN")
		}
		return mail.Result{Outcome: mail.SENT, MessageID: "<m@x>"}
	})
	ctx := context.Background()
	if err := n.Raise(ctx, notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"}); err != nil {
		t.Fatal(err)
	}
	open, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil || len(open) != 1 || open[0].FirstMailedAt == nil {
		t.Fatalf("setup: open=%v err=%v, want one mailed incident", open, err)
	}
	mu.Lock()
	failResolved = true
	mu.Unlock()
	if err := n.CloseKey(ctx, open[0].Key, "good_run"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	failResolved = false
	mu.Unlock()

	env.Clock.Advance(time.Minute)
	if err := n.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(kinds) != 1 {
		t.Fatalf("mails %v: RESOLVED must wait out the 30-minute resend rule", kinds)
	}
	mu.Unlock()

	env.Clock.Advance(notify.MailResendAfter)
	for range 3 {
		if err := n.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(kinds) != 2 || kinds[1] != "RESOLVED" {
		t.Fatalf("mails %v, want exactly one RESOLVED after the open mail", kinds)
	}
}

// TestR4_7_SlowSendDoesNotBlockOtherRaise: a send that hangs for one incident does not hold the notifier lock;
// a raise for another incident gets through (and mails) while the first send is still in flight.
func TestR4_7_SlowSendDoesNotBlockOtherRaise(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	var sends int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	n := r4Notifier(env, func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
		if atomic.AddInt32(&sends, 1) == 1 {
			entered <- struct{}{}
			<-release
		}
		return mail.Result{Outcome: mail.SENT, MessageID: "<1@x>"}
	})
	ctx := context.Background()
	first := make(chan error, 1)
	go func() {
		first <- n.Raise(ctx, notify.Event{Code: faults.CodeSRC03, Target: "nas", FY: "FY26-27"})
	}()
	<-entered
	second := make(chan error, 1)
	go func() {
		second <- n.Raise(ctx, notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"})
	}()
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(1500 * time.Millisecond):
		close(release)
		t.Fatal("second raise blocked behind a slow send")
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&sends); got != 2 {
		t.Fatalf("sends = %d, want 2", got)
	}
}

// TestR4_7_FlushStopsRoundAfterOneFailedSend: with the mail server down, one flush makes one attempt, not one
// per pending incident (each costs minutes against a black-holed host).
func TestR4_7_FlushStopsRoundAfterOneFailedSend(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	var sends int32
	n := r4Notifier(env, func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
		atomic.AddInt32(&sends, 1)
		return mail.Result{Outcome: mail.FAILED_TEMP, Err: "down"}
	})
	ctx := context.Background()
	_ = n.Raise(ctx, notify.Event{Code: faults.CodeSRC03, Target: "nas", FY: "FY26-27"})
	_ = n.Raise(ctx, notify.Event{Code: faults.CodeCLD01, Target: "cloud", FY: "FY26-27"})
	atomic.StoreInt32(&sends, 0)
	env.Clock.Advance(notify.MailResendAfter + time.Minute)
	if err := n.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&sends); got != 1 {
		t.Fatalf("sends in one flush = %d, want 1", got)
	}
}
