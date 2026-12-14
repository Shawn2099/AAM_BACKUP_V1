package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	netmail "net/mail"
	"os"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
)

// NewMessageID generates a RFC-compliant Message-ID using the domain of the parsed Sender address.
func NewMessageID(sender string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	domain := ""
	if addr, err := netmail.ParseAddress(sender); err == nil {
		if at := strings.LastIndexByte(addr.Address, '@'); at >= 0 {
			domain = addr.Address[at+1:]
		}
	} else if at := strings.LastIndexByte(sender, '@'); at >= 0 {
		domain = strings.TrimRight(sender[at+1:], "> ")
	}
	if domain == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			domain = h
		} else {
			domain = "localhost"
		}
	}
	return fmt.Sprintf("<%s.%d@%s>", hex.EncodeToString(b), time.Now().Unix(), domain)
}

// Send delivers one message using production retry/timeout defaults.
func Send(ctx context.Context, s Settings, password string, m Mail) Result {
	return SendWith(ctx, s, password, m, Options{})
}

// SendWith delivers one message with explicit retry/timeout Options.
func SendWith(ctx context.Context, s Settings, password string, m Mail, o Options) Result {
	if len(m.To) == 0 {
		return Result{Outcome: NO_RECIPIENTS}
	}
	if errText := validateSettings(s, password); errText != "" {
		return Result{Outcome: FAILED_PERM, Err: errText}
	}
	if m.HTML == "" && m.Text == "" {
		return Result{Outcome: FAILED_PERM, Err: "mail body is empty"}
	}

	msgID := NewMessageID(s.Sender)
	msg, err := buildMsg(s, m, msgID)
	if err != nil {
		return Result{Outcome: FAILED_PERM, MessageID: msgID, Err: sanitizeErr(err, password)}
	}

	attempts := o.Attempts
	if attempts <= 0 {
		attempts = MailAttempts
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = SMTPTimeout
	}
	backoff := o.Backoff
	if backoff == nil {
		backoff = MailBackoff
	}

	client, err := newClient(s, password, timeout)
	if err != nil {
		return Result{Outcome: FAILED_PERM, MessageID: msgID, Err: sanitizeErr(err, password)}
	}

	var lastErr error
	var lastClass classified
	for k := 1; k <= attempts; k++ {
		if ctx.Err() != nil {
			return Result{
				Outcome:   FAILED_TEMP,
				MessageID: msgID,
				SMTPCode:  lastClass.code,
				Err:       sanitizeErr(ctx.Err(), password),
				Attempts:  k - 1,
			}
		}

		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		err := client.DialAndSendWithContext(attemptCtx, msg)
		cancel()
		if err == nil {
			return Result{
				Outcome:   SENT,
				MessageID: msgID,
				Attempts:  k,
			}
		}

		lastErr = err
		lastClass = classifySendErr(err)

		if lastClass.kind == kindPermanent {
			return Result{
				Outcome:      FAILED_PERM,
				MessageID:    msgID,
				SMTPCode:     lastClass.code,
				Err:          sanitizeErr(lastErr, password),
				Attempts:     k,
				AuthRejected: lastClass.authRejected,
				Quota:        lastClass.quota,
			}
		}
		if ctx.Err() != nil {
			return Result{
				Outcome:   FAILED_TEMP,
				MessageID: msgID,
				SMTPCode:  lastClass.code,
				Err:       sanitizeErr(lastErr, password),
				Attempts:  k,
			}
		}
		if k == attempts {
			return Result{
				Outcome:   FAILED_TEMP,
				MessageID: msgID,
				SMTPCode:  lastClass.code,
				Err:       sanitizeErr(lastErr, password),
				Attempts:  k,
			}
		}

		wait := backoffDuration(backoff, k-1)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Result{
				Outcome:   FAILED_TEMP,
				MessageID: msgID,
				SMTPCode:  lastClass.code,
				Err:       sanitizeErr(ctx.Err(), password),
				Attempts:  k,
			}
		case <-timer.C:
		}
	}

	return Result{
		Outcome:   FAILED_TEMP,
		MessageID: msgID,
		SMTPCode:  lastClass.code,
		Err:       sanitizeErr(lastErr, password),
		Attempts:  attempts,
	}
}

// Probe performs a single-attempt connect + TLS (implicit on 465, mandatory STARTTLS otherwise) + AUTH + QUIT without sending mail.
func Probe(ctx context.Context, s Settings, password string, o Options) ProbeResult {
	if errText := validateSettings(s, password); errText != "" {
		return ProbeResult{OK: false, Stage: "validate", Err: errText}
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = SMTPTimeout
	}
	client, err := newClient(s, password, timeout)
	if err != nil {
		return ProbeResult{OK: false, Stage: "validate", Err: sanitizeErr(err, password)}
	}
	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := client.DialWithContext(attemptCtx); err != nil {
		cl := classifySendErr(err)
		stage := inferProbeStage(err, cl)
		return ProbeResult{
			OK:           false,
			Stage:        stage,
			Code:         cl.code,
			Err:          sanitizeErr(err, password),
			AuthRejected: cl.authRejected,
		}
	}
	_ = client.Close()
	return ProbeResult{OK: true}
}

func classifySendErr(err error) classified {
	var code int
	var enhanced string
	var sendErr *gomail.SendError
	if errors.As(err, &sendErr) {
		code = sendErr.ErrorCode()
		enhanced = sendErr.EnhancedStatusCode()
	}
	return classifyErr(err, code, enhanced)
}

func inferProbeStage(err error, cl classified) string {
	if cl.authRejected || cl.code == 535 || cl.code == 534 {
		return "auth"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "auth") {
		return "auth"
	}
	if strings.Contains(msg, "starttls") || strings.Contains(msg, "tls") || strings.Contains(msg, "x509") || strings.Contains(msg, "certificate") {
		return "starttls"
	}
	return "connect"
}

func validateSettings(s Settings, password string) string {
	if password == "" {
		return "no SMTP password stored (aam set-secret smtp_password)"
	}
	if s.Host == "" {
		return "smtp_host is empty"
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Sprintf("invalid smtp_port %d", s.Port)
	}
	if _, err := netmail.ParseAddress(s.Sender); err != nil {
		return fmt.Sprintf("invalid sender address: %v", err)
	}
	return ""
}

func buildMsg(s Settings, m Mail, msgID string) (*gomail.Msg, error) {
	msg := gomail.NewMsg()
	if err := msg.From(s.Sender); err != nil {
		return nil, err
	}
	if err := msg.To(m.To...); err != nil {
		return nil, err
	}
	msg.Subject(m.Subject)
	msg.SetDate()
	msg.SetMessageIDWithValue(strings.TrimSuffix(strings.TrimPrefix(msgID, "<"), ">"))
	if m.InReplyTo != "" {
		msg.SetGenHeader("In-Reply-To", m.InReplyTo)
	}
	if len(m.References) > 0 {
		msg.SetGenHeader("References", strings.Join(m.References, " "))
	}

	switch {
	case m.Text != "" && m.HTML != "":
		msg.SetBodyString(gomail.TypeTextPlain, m.Text)
		msg.AddAlternativeString(gomail.TypeTextHTML, m.HTML)
	case m.HTML != "":
		msg.SetBodyString(gomail.TypeTextHTML, m.HTML)
	default:
		msg.SetBodyString(gomail.TypeTextPlain, m.Text)
	}

	for _, att := range m.Attachments {
		opts := []gomail.FileOption{}
		if att.ContentType != "" {
			opts = append(opts, gomail.WithFileContentType(gomail.ContentType(att.ContentType)))
		}
		if err := msg.AttachReader(att.Name, bytes.NewReader(att.Data), opts...); err != nil {
			return nil, err
		}
	}
	return msg, nil
}

func newClient(s Settings, password string, timeout time.Duration) (*gomail.Client, error) {
	tlsCfg := &tls.Config{
		ServerName: s.Host,
		MinVersion: tls.VersionTLS12,
		RootCAs:    s.RootCAs,
	}
	opts := []gomail.Option{
		gomail.WithPort(s.Port),
		gomail.WithTLSPolicy(gomail.TLSMandatory),
		gomail.WithTLSConfig(tlsCfg),
		gomail.WithSMTPAuth(gomail.SMTPAuthPlain),
		gomail.WithUsername(s.Username),
		gomail.WithPassword(password),
		gomail.WithTimeout(timeout),
	}
	if implicitTLS(s.Port) {
		opts = append(opts, gomail.WithSSL())
	}
	return gomail.NewClient(s.Host, opts...)
}

// implicitTLS reports whether the port speaks TLS from the first byte (465, 2.1 B11). Every other port is mandatory
// STARTTLS. There is no plain connection on either.
func implicitTLS(port int) bool { return port == implicitTLSPort }

// implicitTLSPort is 465; a test points it at its loopback sink, which cannot bind 465.
var implicitTLSPort = 465

func backoffDuration(backoff []time.Duration, idx int) time.Duration {
	if len(backoff) == 0 {
		return 0
	}
	if idx < len(backoff) {
		return backoff[idx]
	}
	return backoff[len(backoff)-1]
}
