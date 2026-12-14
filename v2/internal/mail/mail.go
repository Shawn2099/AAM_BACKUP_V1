// Package mail is the only package in AAM that sends email via SMTP.
package mail

import (
	"crypto/x509"
	"time"
)

const (
	// SMTPTimeout is the per-attempt SMTP timeout (spec 03 s9).
	SMTPTimeout = 60 * time.Second
	// MailAttempts is the default number of send attempts per call (spec 03 s9).
	MailAttempts = 3
)

// MailBackoff is the default backoff schedule between attempts (spec 03 s9).
var MailBackoff = []time.Duration{30 * time.Second, 2 * time.Minute}

// Settings holds SMTP connection and sender settings.
type Settings struct {
	Host     string
	Port     int
	Username string
	Sender   string
	RootCAs  *x509.CertPool // nil = system roots (production); tests pass sink's CA
}

// Attachment is an email attachment (reports only; enforced by notify).
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// Mail describes one outbound email message.
type Mail struct {
	To          []string
	Subject     string
	HTML        string
	Text        string
	InReplyTo   string
	References  []string
	Attachments []Attachment
}

// Outcome maps 1:1 to notifications.outcome.
type Outcome string

const (
	SENT          Outcome = "SENT"
	FAILED_TEMP   Outcome = "FAILED_TEMP"
	FAILED_PERM   Outcome = "FAILED_PERM"
	NO_RECIPIENTS Outcome = "NO_RECIPIENTS"
)

// Result is returned by Send and SendWith.
type Result struct {
	Outcome      Outcome
	MessageID    string
	SMTPCode     int
	Err          string
	Attempts     int
	AuthRejected bool
	Quota        bool
}

// Options overrides retry/timeout defaults (zero value uses production constants).
type Options struct {
	Backoff  []time.Duration
	Attempts int
	Timeout  time.Duration
}

// ProbeResult is returned by Probe (connect + STARTTLS + AUTH + QUIT, no message sent).
type ProbeResult struct {
	OK           bool
	Stage        string // "" | "validate" | "connect" | "starttls" | "auth"
	Code         int
	Err          string
	AuthRejected bool
}
