package mail

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/textproto"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"aam/internal/testsupport/smtpsink"
)

func sinkSettings(s *smtpsink.Sink) Settings {
	host, port := s.Addr()
	return Settings{
		Host:     host,
		Port:     port,
		Username: "alerts@example.test",
		Sender:   "alerts@example.test",
		RootCAs:  s.CA(),
	}
}

var tinyOpts = Options{
	Backoff:  []time.Duration{time.Millisecond, time.Millisecond},
	Attempts: 3,
	Timeout:  2 * time.Second,
}

func TestMAIL001_HappyPathMultipart(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{
		RequireAuth: true,
		AuthUser:    "alerts@example.test",
		AuthPass:    "app-pass",
		STARTTLS:    true,
	})
	res := SendWith(context.Background(), sinkSettings(s), "app-pass", Mail{
		To:      []string{"a@example.test", "b@example.test"},
		Subject: "Nightly Backup",
		Text:    "Plain body",
		HTML:    "<p>HTML body</p>",
	}, tinyOpts)
	if res.Outcome != SENT || res.Attempts != 1 || res.MessageID == "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	mails := s.Mails()
	if len(mails) != 1 || len(mails[0].To) != 2 {
		t.Fatalf("mails = %+v", mails)
	}
	if got := mails[0].Headers.Get("Message-Id"); got != res.MessageID {
		t.Fatalf("Message-ID header = %q, want %q", got, res.MessageID)
	}
	if !strings.Contains(string(mails[0].Data), "multipart/alternative") {
		t.Fatalf("expected multipart/alternative in raw mail")
	}
}

func TestMAIL002_NoSTARTTLS(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: false})
	res := SendWith(context.Background(), sinkSettings(s), "app-pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Test",
		Text:    "hi",
	}, tinyOpts)
	if res.Outcome != FAILED_PERM {
		t.Fatalf("expected FAILED_PERM, got %+v", res)
	}
	if len(s.Mails()) != 0 {
		t.Fatalf("expected 0 mails delivered")
	}
}

func TestMAIL003_UntrustedCert(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	cfg := sinkSettings(s)
	cfg.RootCAs = x509.NewCertPool() // empty pool -> untrusted
	res := SendWith(context.Background(), cfg, "app-pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Test",
		Text:    "hi",
	}, tinyOpts)
	if res.Outcome != FAILED_PERM {
		t.Fatalf("expected FAILED_PERM for untrusted cert, got %+v", res)
	}
}

func TestMAIL004_005_AuthRejected(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "good", STARTTLS: true})
	res535 := SendWith(context.Background(), sinkSettings(s), "wrong", Mail{
		To:      []string{"a@example.test"},
		Subject: "Test",
		Text:    "hi",
	}, tinyOpts)
	if res535.Outcome != FAILED_PERM || !res535.AuthRejected || res535.Attempts != 1 || res535.SMTPCode != 535 {
		t.Fatalf("535 result = %+v", res535)
	}

	s.FailNext(1, 534, "5.7.9 Application-specific password required")
	res534 := SendWith(context.Background(), sinkSettings(s), "good", Mail{
		To:      []string{"a@example.test"},
		Subject: "Test",
		Text:    "hi",
	}, tinyOpts)
	if res534.Outcome != FAILED_PERM || !res534.AuthRejected || res534.SMTPCode != 534 {
		t.Fatalf("534 result = %+v", res534)
	}
}

func TestMAIL006_007_Retries(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	s.FailCommand("MAIL", 1, 451, "4.3.0 try again")
	res := SendWith(context.Background(), sinkSettings(s), "pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Retry OK",
		Text:    "hi",
	}, tinyOpts)
	if res.Outcome != SENT || res.Attempts != 2 {
		t.Fatalf("MAIL-006 got %+v", res)
	}

	s.FailNext(3, 451, "4.3.0 persistent temp")
	res2 := SendWith(context.Background(), sinkSettings(s), "pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Always 451",
		Text:    "hi",
	}, tinyOpts)
	if res2.Outcome != FAILED_TEMP || res2.Attempts != 3 || res2.SMTPCode != 451 {
		t.Fatalf("MAIL-007 got %+v", res2)
	}
}

func TestMAIL008_012_Permanent550(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	s.FailRCPT("bad@example.test", 1, 550, "5.1.1 user unknown")
	res := SendWith(context.Background(), sinkSettings(s), "pass", Mail{
		To:      []string{"good@example.test", "bad@example.test"},
		Subject: "Partial RCPT",
		Text:    "hi",
	}, tinyOpts)
	if res.Outcome != FAILED_PERM || res.Attempts != 1 || res.SMTPCode != 550 {
		t.Fatalf("MAIL-012 got %+v", res)
	}
	if len(s.Mails()) != 0 {
		t.Fatalf("sink got %d mails, want 0", len(s.Mails()))
	}
}

func TestMAIL009_ConnRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	res := SendWith(context.Background(), Settings{
		Host:   "127.0.0.1",
		Port:   port,
		Sender: "alerts@example.test",
	}, "pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Refused",
		Text:    "hi",
	}, tinyOpts)
	if res.Outcome != FAILED_TEMP || res.Attempts != 3 {
		t.Fatalf("MAIL-009 got %+v", res)
	}
}

func TestMAIL010_018_HeadersAndUTF8(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	res := SendWith(context.Background(), sinkSettings(s), "pass", Mail{
		To:         []string{"a@example.test"},
		Subject:    "Firm - Daten — Überweisung",
		Text:       "hi",
		InReplyTo:  "<orig@example.test>",
		References: []string{"<orig@example.test>", "<prev@example.test>"},
	}, tinyOpts)
	if res.Outcome != SENT {
		t.Fatalf("send failed: %+v", res)
	}
	m := s.Mails()[0]
	if m.Headers.Get("In-Reply-To") != "<orig@example.test>" {
		t.Fatalf("In-Reply-To = %q", m.Headers.Get("In-Reply-To"))
	}
	if !strings.Contains(m.Headers.Get("References"), "<prev@example.test>") {
		t.Fatalf("References = %q", m.Headers.Get("References"))
	}
	if m.Subject != "Firm - Daten — Überweisung" {
		t.Fatalf("decoded Subject = %q", m.Subject)
	}
	re := regexp.MustCompile(`^<[0-9a-f]{32}\.\d+@example\.test>$`)
	if !re.MatchString(res.MessageID) {
		t.Fatalf("MessageID format unexpected: %q", res.MessageID)
	}
}

func TestMAIL011_ClassifyTable(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantKind errKind
		authRej  bool
		quota    bool
	}{
		{"canceled", context.Canceled, kindTemporary, false, false},
		{"535", &textproto.Error{Code: 535, Msg: "bad auth"}, kindPermanent, true, false},
		{"534", &textproto.Error{Code: 534, Msg: "app pass"}, kindPermanent, true, false},
		{"550", &textproto.Error{Code: 550, Msg: "no user"}, kindPermanent, false, false},
		{"550 quota", &textproto.Error{Code: 550, Msg: "5.4.5 Daily user sending quota exceeded"}, kindPermanent, false, true},
		{"451", &textproto.Error{Code: 451, Msg: "temp"}, kindTemporary, false, false},
		{"x509", x509.UnknownAuthorityError{}, kindPermanent, false, false},
		{"eof", io.EOF, kindTemporary, false, false},
		{"connrefused", syscall.ECONNREFUSED, kindTemporary, false, false},
		{"deadline", context.DeadlineExceeded, kindTemporary, false, false},
	}
	for _, tc := range cases {
		cl := classifyErr(tc.err, 0, "")
		if cl.kind != tc.wantKind || cl.authRejected != tc.authRej || cl.quota != tc.quota {
			t.Errorf("%s: got %+v, want kind=%v auth=%v quota=%v", tc.name, cl, tc.wantKind, tc.authRej, tc.quota)
		}
	}
}

func TestMAIL014_CtxCancelledDuringBackoff(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	s.FailNext(2, 451, "temp")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	res := SendWith(ctx, sinkSettings(s), "pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Cancel",
		Text:    "hi",
	}, Options{
		Backoff:  []time.Duration{5 * time.Second},
		Attempts: 3,
		Timeout:  2 * time.Second,
	})
	if res.Outcome != FAILED_TEMP || res.Attempts != 1 {
		t.Fatalf("MAIL-014 got %+v", res)
	}
}

func TestMAIL015_StallTimeout(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	s.SetStallAfterEHLO(true)
	res := SendWith(context.Background(), sinkSettings(s), "pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Stall",
		Text:    "hi",
	}, Options{
		Backoff:  []time.Duration{time.Millisecond},
		Attempts: 1,
		Timeout:  150 * time.Millisecond,
	})
	if res.Outcome != FAILED_TEMP || res.Attempts != 1 {
		t.Fatalf("MAIL-015 got %+v", res)
	}
}

func TestMAIL016_019_020_PreChecksAndDisplayName(t *testing.T) {
	if r := Send(context.Background(), Settings{Host: "h", Port: 587, Sender: "a@b.c"}, "p", Mail{Subject: "s", Text: "t"}); r.Outcome != NO_RECIPIENTS || r.Attempts != 0 {
		t.Fatalf("no recipients: %+v", r)
	}
	if r := Send(context.Background(), Settings{Host: "h", Port: 587, Sender: "a@b.c"}, "", Mail{To: []string{"x@y.z"}, Subject: "s", Text: "t"}); r.Outcome != FAILED_PERM || r.Attempts != 0 {
		t.Fatalf("empty pass: %+v", r)
	}
	if r := Send(context.Background(), Settings{Host: "h", Port: 0, Sender: "a@b.c"}, "p", Mail{To: []string{"x@y.z"}, Subject: "s", Text: "t"}); r.Outcome != FAILED_PERM || r.Attempts != 0 {
		t.Fatalf("port 0: %+v", r)
	}
	if r := Send(context.Background(), Settings{Host: "h", Port: 465, Sender: "a@b.c"}, "p", Mail{To: []string{"x@y.z"}, Subject: "s", Text: "t"}); r.Outcome != FAILED_PERM || r.Attempts != 0 || !strings.Contains(r.Err, "587") {
		t.Fatalf("port 465: %+v", r)
	}
	if r := Send(context.Background(), Settings{Host: "h", Port: 587, Sender: "a@b.c"}, "p", Mail{To: []string{"x@y.z"}, Subject: "s"}); r.Outcome != FAILED_PERM || r.Attempts != 0 {
		t.Fatalf("empty body: %+v", r)
	}

	id := NewMessageID("Firm Backup <alerts@firm.in>")
	if !strings.HasSuffix(id, "@firm.in>") {
		t.Fatalf("display-name MessageID = %q", id)
	}
}

func TestMAIL017_PasswordRedacted(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	secret := "my-super-secret-pw"
	s.FailNext(1, 535, "echo "+secret)
	res := SendWith(context.Background(), sinkSettings(s), secret, Mail{
		To:      []string{"a@example.test"},
		Subject: "Redact",
		Text:    "hi",
	}, tinyOpts)
	if strings.Contains(res.Err, secret) {
		t.Fatalf("password leaked in Err: %q", res.Err)
	}
}

func TestMAIL021_Quota5xx(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	s.FailNext(1, 550, "5.4.5 Daily user sending quota exceeded")
	res := SendWith(context.Background(), sinkSettings(s), "pass", Mail{
		To:      []string{"a@example.test"},
		Subject: "Quota",
		Text:    "hi",
	}, tinyOpts)
	if res.Outcome != FAILED_PERM || res.Attempts != 1 || !res.Quota || res.AuthRejected {
		t.Fatalf("MAIL-021 got %+v", res)
	}
}

func TestMAIL022_Probe(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{
		RequireAuth: true,
		AuthUser:    "alerts@example.test",
		AuthPass:    "good",
		STARTTLS:    true,
	})
	if pr := Probe(context.Background(), sinkSettings(s), "good", tinyOpts); !pr.OK || pr.Stage != "" {
		t.Fatalf("good probe = %+v", pr)
	}
	if pr := Probe(context.Background(), sinkSettings(s), "bad", tinyOpts); pr.OK || pr.Stage != "auth" || !pr.AuthRejected {
		t.Fatalf("bad auth probe = %+v", pr)
	}
	sNoTLS := smtpsink.Start(t, smtpsink.Options{STARTTLS: false})
	if pr := Probe(context.Background(), sinkSettings(sNoTLS), "good", tinyOpts); pr.OK || pr.Stage != "starttls" {
		t.Fatalf("no STARTTLS probe = %+v", pr)
	}
	if len(s.Mails()) != 0 {
		t.Fatalf("Probe sent %d mails", len(s.Mails()))
	}
	_ = errors.New("unused")
}
