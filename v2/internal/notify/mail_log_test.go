package notify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

// logLines decodes the JSON lines a test logger wrote.
func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad log line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

// A mail the server refuses is a WARN line with the kind, the outcome, the SMTP code and the recipients, and
// the password is never in it (logging audit F11).
func TestLOG_MailFailureLineLevelAndFields(t *testing.T) {
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "good"})
	env := tempenv.New(t, tempenv.Options{})
	host, port := sink.Addr()
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = "alerts@example.test"
	cfg.Notifications.Sender = "alerts@example.test"
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	var buf bytes.Buffer
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "wrong-pw-xyz"}, nil },
		Send: func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, pw, m, mail.Options{Backoff: []time.Duration{time.Millisecond}, Attempts: 2, Timeout: 2 * time.Second})
		},
		EventLog: &fakeEventLog{},
		Protect:  func(b []byte) ([]byte, error) { return append([]byte("DPAPI:"), b...), nil },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	_ = n.Raise(context.Background(), notify.Event{Code: faults.CodeCLD03, Target: "cloud", FY: "FY26-27"})

	if strings.Contains(buf.String(), "wrong-pw-xyz") {
		t.Fatal("the password is in the log")
	}
	var found bool
	for _, m := range logLines(t, &buf) {
		if m["msg"] != "mail send" {
			continue
		}
		found = true
		if m["level"] != "WARN" {
			t.Errorf("level = %v, want WARN", m["level"])
		}
		for _, k := range []string{"kind", "outcome", "smtp_code", "recipients", "attempts", "code"} {
			if _, ok := m[k]; !ok {
				t.Errorf("mail send line has no %q: %v", k, m)
			}
		}
		if m["auth_rejected"] != true {
			t.Errorf("auth_rejected = %v, want true", m["auth_rejected"])
		}
	}
	if !found {
		t.Fatalf("no 'mail send' line in %s", buf.String())
	}
}
