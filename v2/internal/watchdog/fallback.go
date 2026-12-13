package watchdog

import (
	"context"
	"crypto/x509"
	"fmt"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/winsys"
)

// FallbackSender sends a critical fallback alert using last_good_alerts.json.
type FallbackSender interface {
	Send(ctx context.Context, code string, now time.Time) error
}

// DefaultFallback reads last_good_alerts.json and sends via mail.SendWith (1 attempt, short timeout).
type DefaultFallback struct {
	Path      string
	Timeout   time.Duration
	Unprotect func([]byte) ([]byte, error)
	RootCAs   *x509.CertPool
}

// Send delivers one fallback alert email for code.
func (f DefaultFallback) Send(ctx context.Context, code string, _ time.Time) error {
	unprot := f.Unprotect
	if unprot == nil {
		unprot = winsys.Unprotect
	}
	lg, pw, err := notify.ReadLastGood(f.Path, unprot)
	if err != nil {
		return err
	}
	to := lg.Alerts
	if len(to) == 0 {
		to = lg.Reports
	}
	// P94: watchdog mail also goes "to us" (notifications.support, empty by default).
	to = notify.AppendUnique(append([]string(nil), to...), lg.Support)
	if len(to) == 0 {
		return fmt.Errorf("watchdog fallback: no recipients in last_good_alerts.json")
	}
	rendered := faults.Render(code, nil)
	subj := fmt.Sprintf("[AAM Backup CRITICAL] %s - %s", lg.FirmName, rendered.Title)
	body := fmt.Sprintf("%s\n\nWhat Happened: %s\n\nIs Your Data At Risk? %s\n\nWhat To Do:\n%s\n",
		subj, rendered.What, rendered.Risk, strings.Join(rendered.Steps, "\n"))

	timeout := f.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	res := mail.SendWith(ctx, mail.Settings{
		Host:     lg.SMTPHost,
		Port:     lg.SMTPPort,
		Username: lg.SMTPUsername,
		Sender:   lg.Sender,
		RootCAs:  f.RootCAs,
	}, pw, mail.Mail{
		To:      to,
		Subject: subj,
		Text:    body,
	}, mail.Options{
		Attempts: 1,
		Timeout:  timeout,
	})
	if res.Outcome != mail.SENT {
		return fmt.Errorf("watchdog fallback mail %s (code %d): %s", res.Outcome, res.SMTPCode, res.Err)
	}
	return nil
}
