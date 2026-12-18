package main

import (
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

type fakeSMTP struct {
	noStartTLS bool
	tlsErr     error
	authErr    error
	rcptErr    error
	log        []string
	msg        bytes.Buffer
	gotUser    string
}

func (f *fakeSMTP) Extension(e string) (bool, string) { return !f.noStartTLS && e == "STARTTLS", "" }
func (f *fakeSMTP) StartTLS(c *tls.Config) error {
	f.log = append(f.log, "STARTTLS "+c.ServerName)
	return f.tlsErr
}
func (f *fakeSMTP) Auth(a smtp.Auth) error {
	f.log = append(f.log, "AUTH")
	if f.authErr != nil {
		return f.authErr
	}
	// PLAIN: the real client calls Start with the server info; check the identity part.
	_, resp, err := a.Start(&smtp.ServerInfo{Name: "smtp.gmail.com", TLS: true, Auth: []string{"PLAIN"}})
	f.gotUser = string(resp)
	return err
}
func (f *fakeSMTP) Mail(s string) error { f.log = append(f.log, "MAIL "+s); return nil }
func (f *fakeSMTP) Rcpt(s string) error { f.log = append(f.log, "RCPT "+s); return f.rcptErr }
func (f *fakeSMTP) Data() (io.WriteCloser, error) {
	return nopCloser{&f.msg}, nil
}
func (f *fakeSMTP) Quit() error  { f.log = append(f.log, "QUIT"); return nil }
func (f *fakeSMTP) Close() error { return nil }

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func dialer(f *fakeSMTP, err error, host *string, port *int) SMTPDialer {
	return func(h string, p int) (SMTPClient, error) {
		if host != nil {
			*host, *port = h, p
		}
		if err != nil {
			return nil, err
		}
		return f, nil
	}
}

var t0 = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

func TestSendTestMailOK(t *testing.T) {
	f := &fakeSMTP{}
	var h string
	var p int
	if err := SendTestMail(dialer(f, nil, &h, &p), GmailHost, GmailPort, "aam@gmail.com", "abcdefghijklmnop", "boss@x.in", t0); err != nil {
		t.Fatal(err)
	}
	if h != "smtp.gmail.com" || p != 587 {
		t.Errorf("%s:%d", h, p)
	}
	if strings.Join(f.log, "|") != "STARTTLS smtp.gmail.com|AUTH|MAIL aam@gmail.com|RCPT boss@x.in|QUIT" {
		t.Errorf("order %v", f.log)
	}
	if !strings.Contains(f.gotUser, "aam@gmail.com") || !strings.Contains(f.gotUser, "abcdefghijklmnop") {
		t.Error("PLAIN auth not used")
	}
	m := f.msg.String()
	if !strings.Contains(m, "Subject: AAM Cloud Setup test email") || !strings.Contains(m, "To: boss@x.in") {
		t.Errorf("message:\n%s", m)
	}
}

func TestSendTestMailFailuresHavePlainFix(t *testing.T) {
	cases := []struct {
		name string
		f    *fakeSMTP
		dial error
		want string
	}{
		{"connect", &fakeSMTP{}, errors.New("i/o timeout"), "port 587"},
		{"nostarttls", &fakeSMTP{noStartTLS: true}, nil, "secure login"},
		{"tls", &fakeSMTP{tlsErr: errors.New("x509")}, nil, "antivirus"},
		{"auth", &fakeSMTP{authErr: errors.New("535 5.7.8 Username and Password not accepted")}, nil, "APP PASSWORD"},
		{"rcpt", &fakeSMTP{rcptErr: errors.New("550 no such user")}, nil, "Check the address"},
	}
	for _, c := range cases {
		err := SendTestMail(dialer(c.f, c.dial, nil, nil), GmailHost, 587, "a@gmail.com", "abcdefghijklmnop", "b@x.in", t0)
		var mf *MailFail
		if !errors.As(err, &mf) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if err != nil && strings.Contains(err.Error(), "abcdefghijklmnop") {
			t.Errorf("%s: password in the error", c.name)
		}
	}
}

func TestAppPasswordHelpers(t *testing.T) {
	if NormalizeAppPassword(" ABCD efgh ijkl mnop ") != "abcdefghijklmnop" {
		t.Error("normalize")
	}
	if ValidAppPassword("abcd efgh ijkl mnop") != nil || ValidAppPassword("short") == nil || ValidAppPassword("MyNormalPassword123!") == nil || ValidAppPassword("") == nil {
		t.Error("validate")
	}
	if MaskSecret("abcdefghijklmnop") != "************mnop" || MaskSecret("ab") != "**" {
		t.Error("mask")
	}
	for _, bad := range []string{"", "a b@c.d", "a@b", "a@b.c\r\nBcc: x@y.z", "<a@b.c>", "a@b.c,d@e.f"} {
		if ValidMailAddress(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if ValidMailAddress("name@gmail.com") != nil {
		t.Error("rejected good address")
	}
}

func mailDeps(in string, f *fakeSMTP) (MailDeps, *bytes.Buffer, *[]string, *string) {
	g, out, opened := guideFor(in)
	var clip string
	return MailDeps{Pr: g.Pr, G: g, Out: out, Dial: dialer(f, nil, nil, nil),
		Clip: func(s string) error { clip = s; return nil }, Now: func() time.Time { return t0 }}, out, opened, &clip
}

func TestMailStepSeparateSender(t *testing.T) {
	// yes, sender 1 (separate), address, 2SV no -> Enter, apppasswords -> Enter, password, test to (default), clip yes
	in := "\n\nsender@gmail.com\n\n\n\nabcd efgh ijkl mnop\n\n\n"
	f := &fakeSMTP{}
	d, out, opened, clip := mailDeps(in, f)
	res := RunMailStep(d)
	if !res.Passed || res.Account != "sender@gmail.com" || !res.Separate || res.TestTo != "sender@gmail.com" {
		t.Fatalf("%+v\n%s", res, out)
	}
	if len(*opened) != 2 || !strings.Contains((*opened)[0], "AddSession") || !strings.Contains((*opened)[0], "two-step-verification") || !strings.Contains((*opened)[0], "authuser") || (*opened)[1] != URLAppPasswords+"?authuser=sender%40gmail.com" {
		t.Errorf("pages %v", *opened)
	}
	o := out.String()
	if strings.Contains(o, "abcdefghijklmnop") || strings.Contains(o, "abcd efgh") {
		t.Errorf("password printed:\n%s", o)
	}
	if !strings.Contains(o, "************mnop") || !strings.Contains(o, "recommended") || !strings.Contains(o, "cancels its app passwords") {
		t.Errorf("explanation or mask missing:\n%s", o)
	}
	if *clip != "abcdefghijklmnop" {
		t.Errorf("clipboard %q", *clip)
	}
	if strings.Contains(MailSummaryLines(res), "abcdefghijklmnop") || !strings.Contains(MailSummaryLines(res), "test passed") {
		t.Error("summary")
	}
}

func TestMailStepOwnGmail2SVOnSkipsPage(t *testing.T) {
	in := "\n2\nclient@gmail.com\nyes\n\nabcdefghijklmnop\nboss@x.in\nno\n"
	f := &fakeSMTP{}
	d, out, opened, clip := mailDeps(in, f)
	res := RunMailStep(d)
	if !res.Passed || res.Separate || res.TestTo != "boss@x.in" {
		t.Fatalf("%+v\n%s", res, out)
	}
	if len(*opened) != 1 || (*opened)[0] != URLAppPasswords || *clip != "" {
		t.Errorf("pages %v clip %q", *opened, *clip)
	}
}

func TestMailStepBadPasswordThenRetry(t *testing.T) {
	// first paste invalid, second valid; first test fails (auth), Enter retries and passes.
	in := "\n2\nc@gmail.com\nyes\n\nMyNormalPassword1\nabcdefghijklmnop\n\n\n\nno\n"
	f := &flaky{}
	g, out, _ := guideFor(in)
	d := MailDeps{Pr: g.Pr, G: g, Out: out, Dial: func(string, int) (SMTPClient, error) { return f.next(), nil }, Now: func() time.Time { return t0 }}
	res := RunMailStep(d)
	if !res.Passed || res.Tries != 2 {
		t.Fatalf("%+v\n%s", res, out)
	}
	if !strings.Contains(out.String(), "16 letters") || !strings.Contains(out.String(), "Failed:") {
		t.Errorf("\n%s", out)
	}
}

type flaky struct{ n int }

func (f *flaky) next() SMTPClient {
	f.n++
	if f.n == 1 {
		return &fakeSMTP{authErr: errors.New("535 not accepted")}
	}
	return &fakeSMTP{}
}

func TestMailStepSkipAndYesMode(t *testing.T) {
	d, out, opened, _ := mailDeps("no\n", &fakeSMTP{})
	if r := RunMailStep(d); !r.Skipped || len(*opened) != 0 {
		t.Errorf("%+v\n%s", r, out)
	}
	if !strings.Contains(MailSummaryLines(MailResult{Asked: true, Skipped: true}), "skipped") || MailSummaryLines(MailResult{}) != "" {
		t.Error("summary lines")
	}
	p, _ := scripted("")
	p.Yes = true
	if _, err := p.AskSecret("x"); err == nil {
		t.Error("-yes must not answer a secret")
	}
}
