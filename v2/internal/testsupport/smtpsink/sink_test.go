package smtpsink_test

import (
	"crypto/tls"
	"fmt"
	"net/smtp"
	"strings"
	"testing"
	"time"

	"aam/internal/testsupport/smtpsink"
)

func sendRaw(t *testing.T, s *smtpsink.Sink, from string, to []string, user, pass, body string) error {
	t.Helper()
	host, port := s.Addr()
	addr := fmt.Sprintf("%s:%d", host, port)
	c, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.StartTLS(&tls.Config{ServerName: "127.0.0.1", RootCAs: s.CA()}); err != nil {
		return err
	}
	if user != "" {
		if err := c.Auth(smtp.PlainAuth("", user, pass, "127.0.0.1")); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func TestTSU030_034_SMTPSink(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{
		RequireAuth: true,
		AuthUser:    "alerts@example.test",
		AuthPass:    "secret-pass",
		STARTTLS:    true,
	})

	// TSU-031: wrong password -> 535
	err := sendRaw(t, s, "alerts@example.test", []string{"ops@example.test"}, "alerts@example.test", "wrong", "Subject: Bad\r\n\r\nhi")
	if err == nil || !strings.Contains(err.Error(), "535") {
		t.Fatalf("expected 535 auth error, got %v", err)
	}

	// TSU-030 & TSU-031: valid auth + STARTTLS
	err = sendRaw(t, s, "alerts@example.test", []string{"ops@example.test"}, "alerts@example.test", "secret-pass", "Subject: Hello\r\n\r\nworld")
	if err != nil {
		t.Fatalf("sendRaw: %v", err)
	}
	mails := s.Mails()
	if len(mails) != 1 || !mails[0].TLS || mails[0].AuthUser != "alerts@example.test" || mails[0].Subject != "Hello" {
		t.Fatalf("unexpected mails: %+v", mails)
	}

	// TSU-032: FailNext 451, 550, drop (0)
	s.FailNext(1, 451, "try again")
	if err := sendRaw(t, s, "alerts@example.test", []string{"ops@example.test"}, "alerts@example.test", "secret-pass", "Subject: 451\r\n\r\nb"); err == nil || !strings.Contains(err.Error(), "451") {
		t.Fatalf("expected 451, got %v", err)
	}
	s.FailNext(1, 550, "rejected")
	if err := sendRaw(t, s, "alerts@example.test", []string{"ops@example.test"}, "alerts@example.test", "secret-pass", "Subject: 550\r\n\r\nb"); err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("expected 550, got %v", err)
	}
	s.FailNext(1, 0, "")
	if err := sendRaw(t, s, "alerts@example.test", []string{"ops@example.test"}, "alerts@example.test", "secret-pass", "Subject: drop\r\n\r\nb"); err == nil {
		t.Fatal("expected EOF on drop")
	}

	// TSU-034: 5 mails in arrival order
	for i := 1; i <= 5; i++ {
		subj := fmt.Sprintf("Msg %d", i)
		if err := sendRaw(t, s, "alerts@example.test", []string{"ops@example.test"}, "alerts@example.test", "secret-pass", "Subject: "+subj+"\r\n\r\nbody"); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	if !s.Wait(time.Second, 6) {
		t.Fatalf("Wait timed out; got %d mails", len(s.Mails()))
	}
	all := s.Mails()
	for i := 1; i <= 5; i++ {
		want := fmt.Sprintf("Msg %d", i)
		if all[i].Subject != want {
			t.Fatalf("mail[%d].Subject = %q, want %q", i, all[i].Subject, want)
		}
	}
}
