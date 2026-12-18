package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	GmailHost = "smtp.gmail.com"
	GmailPort = 587
)

// SMTPClient is the part of net/smtp.Client that the test uses. Tests give a fake.
type SMTPClient interface {
	Extension(ext string) (bool, string)
	StartTLS(config *tls.Config) error
	Auth(a smtp.Auth) error
	Mail(from string) error
	Rcpt(to string) error
	Data() (io.WriteCloser, error)
	Quit() error
	Close() error
}

// SMTPDialer opens the connection to the mail server.
type SMTPDialer func(host string, port int) (SMTPClient, error)

// DialSMTP is the real dialer.
func DialSMTP(host string, port int) (SMTPClient, error) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 20*time.Second)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(90 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

// MailFail is a failed test with the plain fix.
type MailFail struct {
	Step, Fix string
	Err       error
}

func (m *MailFail) Error() string {
	return fmt.Sprintf("%s: %s\n    Fix: %s", m.Step, errText(m.Err), m.Fix)
}
func (m *MailFail) Unwrap() error { return m.Err }

var appPasswordRe = regexp.MustCompile(`^[a-z]{16}$`)

// NormalizeAppPassword removes spaces and makes letters small. Google shows
// the 16 letters in four groups; spaces do not matter.
func NormalizeAppPassword(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// ValidAppPassword says if the text is 16 letters (after NormalizeAppPassword).
func ValidAppPassword(s string) error {
	n := NormalizeAppPassword(s)
	if appPasswordRe.MatchString(n) {
		return nil
	}
	if len(n) == 0 {
		return errors.New("Nothing was typed.")
	}
	return fmt.Errorf("An app password has 16 letters (a to z), and you typed %d characters. Make sure you copy the app password and not the normal Google password. Spaces do not matter.", len(n))
}

// MaskSecret shows only the last 4 characters.
func MaskSecret(s string) string {
	if len(s) <= 4 {
		return strings.Repeat("*", len(s))
	}
	return strings.Repeat("*", len(s)-4) + s[len(s)-4:]
}

// ValidMailAddress checks the shape of an e-mail address and refuses anything that could break a header.
func ValidMailAddress(s string) error {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n<>, ;") {
		return errors.New("Type one e-mail address, for example name@gmail.com.")
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || !strings.Contains(s[strings.Index(s, "@"):], ".") {
		return errors.New("Type one e-mail address, for example name@gmail.com.")
	}
	return nil
}

// SendTestMail logs in to the server with STARTTLS and PLAIN (the way AAM Backup
// does) and sends one test mail. On failure the error is a *MailFail.
func SendTestMail(dial SMTPDialer, host string, port int, user, pass, to string, now time.Time) error {
	fail := func(step, fix string, err error) error { return &MailFail{Step: step, Fix: fix, Err: err} }
	c, err := dial(host, port)
	if err != nil {
		return fail("Connect", fmt.Sprintf("This PC cannot reach %s on port %d. Check the internet. A firewall may block port %d: ask the IT person to allow it.", host, port, port), err)
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); !ok {
		return fail("Secure login", fmt.Sprintf("The server did not offer a secure login. Use the server %s and port %d.", GmailHost, GmailPort), errors.New("no STARTTLS"))
	}
	if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
		if IsClockError(err.Error()) {
			return fail("Secure login", ProblemByKey("clock").Fix, err)
		}
		return fail("Secure login", "The secure connection failed. A proxy or an antivirus program may be changing the connection. Try on another network.", err)
	}
	if err := c.Auth(smtp.PlainAuth("", user, pass, host)); err != nil {
		low := strings.ToLower(err.Error())
		fix := "Google refused the login. Check: (1) 2-Step Verification is ON for this Gmail; (2) you pasted the 16-letter APP PASSWORD and not the normal password; (3) the Google password was not changed after the app password was made (a password change cancels app passwords): make a new app password."
		if strings.Contains(low, "weblogin") || strings.Contains(low, "log in via your web browser") {
			fix = "Google wants a sign-in check first. Sign in to this Gmail in the private window, accept any security question, then try again."
		}
		return fail("Login", fix, err)
	}
	if err := c.Mail(user); err != nil {
		return fail("Sender", "Google refused the sender address. Use the Gmail address that owns the app password.", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fail("Recipient", "Google refused the address "+to+". Check the address and type it again.", err)
	}
	w, err := c.Data()
	if err != nil {
		return fail("Send", "Google did not accept the message. Try again in a minute.", err)
	}
	msg := "From: AAM Cloud Setup <" + user + ">\r\nTo: " + to + "\r\nSubject: AAM Cloud Setup test email\r\n" +
		"Date: " + now.Format(time.RFC1123Z) + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
		"This is the AAM Cloud Setup test email.\r\nIf you can read it, AAM Backup can send alerts and reports with this account.\r\n"
	if _, err := io.WriteString(w, msg); err != nil {
		_ = w.Close()
		return fail("Send", "Google did not accept the message. Try again in a minute.", err)
	}
	if err := w.Close(); err != nil {
		return fail("Send", "Google did not accept the message. If the text says the daily limit, wait one day or use another Gmail.", err)
	}
	_ = c.Quit()
	return nil
}

// MailResult is what the e-mail step did. It saves and prints no secret (copyAgain keeps the app password in memory).
type MailResult struct {
	Asked    bool // the step ran (not skipped)
	Skipped  bool
	Account  string
	Separate bool // a separate sender Gmail
	TestTo   string
	Passed   bool
	Tries    int
	Copied   bool // the app password is on the clipboard (see WaitAndClearClipboard)

	// copyAgain puts the app password on the clipboard again (C at the clipboard wait). The password stays in
	// this program's memory only: it is never written to a file. nil when nothing was copied.
	copyAgain func() error
}

// MailDeps are the things the e-mail step needs. Tests give fakes.
type MailDeps struct {
	Pr   *Prompter
	G    *Guide
	Out  io.Writer
	Dial SMTPDialer
	Clip func(string) error
	Now  func() time.Time
}

// userURL asks Google to show the page for this account (a separate sender Gmail),
// not for the first account that is signed in.
func userURL(u, account string) string { return u + "?authuser=" + url.QueryEscape(account) }

func ask2svURL(u string) string { return URLAddSession + url.QueryEscape(u) }

// RunMailStep guides the person through the Gmail app password and tests it.
// The password is never written to a file and never printed in full.
func RunMailStep(d MailDeps) MailResult {
	res := MailResult{Asked: true}
	out := func(f string, a ...any) { fmt.Fprintf(d.Out, f+"\n", a...) }
	out("\nEmail alerts (optional)")
	out("AAM Backup sends its alerts and reports by e-mail through a Gmail account, with an app password")
	out("(16 letters that Google makes for one program). This step makes it and tests it.")
	a, err := d.Pr.Ask("Set up the e-mail account now? (yes or no)", "yes")
	if err != nil || !strings.HasPrefix(strings.ToLower(a), "y") {
		res.Skipped = true
		out("Skipped. You can type an e-mail account in the installer later, or in Settings.")
		return res
	}

	out("\nWhich Gmail sends the alerts?")
	out("  A separate sender Gmail is recommended. Reason: when the owner of a Gmail changes the Google password,")
	out("  Google cancels its app passwords and the alerts stop. A sender Gmail that only AAM Backup uses is not")
	out("  touched when the client changes their own password.")
	i, err := d.Pr.Choose("Choose the sender", []string{"A separate sender Gmail (recommended)", "This client's own Gmail"}, 1)
	if err != nil {
		res.Skipped = true
		return res
	}
	res.Separate = i == 0
	q := "Sender Gmail address"
	if !res.Separate {
		q = "The client's Gmail address"
	}
	res.Account, err = d.Pr.AskValid(q, "", ValidMailAddress)
	if err != nil {
		res.Skipped = true
		return res
	}
	res.Account = strings.TrimSpace(res.Account)

	signedAsSender := !res.Separate // the private window is already signed in as the client
	target := func(u string) string {
		if res.Separate {
			u = userURL(u, res.Account)
		}
		if !signedAsSender {
			signedAsSender = true
			return ask2svURL(u)
		}
		return u
	}
	who := "the phone of the owner of " + res.Account
	if !res.Separate {
		who = "the client's phone"
	}
	on, _ := d.Pr.Ask("Is 2-Step Verification already on for "+res.Account+"? (yes or no)", "no")
	if !strings.HasPrefix(strings.ToLower(on), "y") {
		line := "Turn on 2-Step Verification: press Get started and follow the steps. Google sends a code to " + who + "."
		if res.Separate {
			line = "Sign in with " + res.Account + " (press Use another account if Google shows a different Gmail). " + line
		}
		d.G.Wait(target(URL2SV), line)
	}
	line := `Name the app password "AAM Backup", press Create, then copy the 16 letters. Keep the Google window open until the test passes.`
	if res.Separate {
		line = "Check that the round picture at the top right of the Google page shows " + res.Account + " (the sender), not the client. " + line
	}
	d.G.Wait(target(URLAppPasswords), line)

	out("  Google shows the app password only once. The tool does not save it. Keep the Google window open until")
	out("  the installer has it (the tool can copy it to the clipboard), or write it down. If it is lost, make a new one.")
	var pass string
	paste := func() bool {
		for n := 0; n < 3; n++ {
			s, err := d.Pr.AskSecret("Paste the 16 letters here (nothing shows while you paste)")
			if err != nil {
				return false
			}
			if verr := ValidAppPassword(s); verr != nil {
				out("  %s", verr.Error())
				continue
			}
			pass = NormalizeAppPassword(s)
			return true
		}
		return false
	}
	if !paste() {
		res.Skipped = true
		out("Skipped: no valid app password. Run the tool again, or type the account in the installer.")
		return res
	}
	res.TestTo, err = d.Pr.AskValid("Send the test e-mail to which address?", res.Account, ValidMailAddress)
	if err != nil {
		res.Skipped = true
		return res
	}
	res.TestTo = strings.TrimSpace(res.TestTo)

	for res.Tries < 5 {
		res.Tries++
		out("  Sending the test e-mail ...")
		err := SendTestMail(d.Dial, GmailHost, GmailPort, res.Account, pass, res.TestTo, d.Now())
		if err == nil {
			res.Passed = true
			out("    Passed. Look in the inbox of %s (and in Spam) for \"AAM Cloud Setup test email\".", res.TestTo)
			break
		}
		out("    Failed: %s", err.Error())
		c, aerr := d.Pr.Ask("    Press Enter to try again, type new to paste the password again, or type skip", "")
		if aerr != nil || strings.EqualFold(strings.TrimSpace(c), "skip") {
			break
		}
		if strings.EqualFold(strings.TrimSpace(c), "new") && !paste() {
			break
		}
	}
	if !res.Passed {
		out("The e-mail test did not pass. You can go on: the installer has its own \"Send Test Email\" button.")
	}

	out("\nApp password: %s  (not saved anywhere)", MaskSecret(pass))
	if d.Clip != nil && !d.Pr.Yes {
		c, _ := d.Pr.Ask("Copy the app password to the clipboard, to paste it in the installer? (yes or no)", "yes")
		if strings.HasPrefix(strings.ToLower(c), "y") {
			if err := d.Clip(pass); err != nil {
				out("  The clipboard did not work. Make a new app password in the installer step if you lost it.")
			} else {
				res.Copied = true
				out("  Copied, with the marks that keep it out of the clipboard history and the cloud clipboard.")
			}
		}
	}
	out("\nIn the AAM Backup installer:")
	out("  Email Server page:    Gmail (the installer fills it from AAM Cloud values.txt)")
	out("  Email Account page:   Email Account = %s", res.Account)
	out("                        App Password = paste the 16 letters with Ctrl+V. Do not use the Google password.")
	out("                        Sender Address = leave empty")
	out("  Email Recipients page: Alerts Go To (add the support address), then press Send Test Email")
	return res
}

// MailSummaryLines goes into the summary file. No secret.
func MailSummaryLines(m MailResult) string {
	if !m.Asked {
		return ""
	}
	if m.Skipped {
		return "\r\nEmail Account: skipped (type the account in the installer).\r\n"
	}
	st := "test FAILED"
	if m.Passed {
		st = "test passed"
	}
	kind := "the client's Gmail"
	if m.Separate {
		kind = "a separate sender Gmail"
	}
	// The labels are the installer box labels (FIELD_NAMES.md).
	return fmt.Sprintf("\r\nEmail Account: %s (%s), %s.\r\nAlerts Go To: %s (the test mail went there).\r\nApp Password: NOT saved. Paste or type it in the installer (Email Account page).\r\n", m.Account, kind, st, m.TestTo)
}
