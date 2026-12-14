package notify_test

import (
	"context"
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

// The 30 s tick flushes while a worker is still sending: one incident, one mail.
func TestFlushDuringSlowRaiseSendsOnce(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.Alerts = []string{"a@example.test"}
	var sends int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	n := notify.New(notify.Deps{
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
	ctx := context.Background()
	done := make(chan error, 2)
	go func() {
		done <- n.Raise(ctx, notify.Event{Code: faults.CodeSRC03, Target: "nas", FY: "FY26-27"})
	}()
	<-entered
	go func() { done <- n.Flush(ctx) }()
	select {
	case <-entered: // a second send of the same incident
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
}
