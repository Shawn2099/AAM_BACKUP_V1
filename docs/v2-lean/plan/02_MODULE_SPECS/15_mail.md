# 15 internal/mail - the only place mail leaves the process (Gmail SMTP via go-mail)

## s1 Purpose and scope

One function, `Send`, delivers one message over SMTP with mandatory STARTTLS, a per-attempt timeout, a fixed
Message-ID across retries, optional threading headers and attachments, and a retry loop (4xx and network errors
retried, 5xx permanent, 535 permanent and flagged for the banner). It returns a `Result` whose outcome maps 1:1
to `notifications.outcome` (03 s3.5). It knows nothing about incidents, recipients lists or templates.

Implements: architecture D10, s7.5 Gmail bullet; H14; R-edit "15-line retry loop"; 01 s7.4 seam (a second
transport later goes behind `Send`). Prefix MAIL-001..; no INT tests (real Gmail is the LIVE test of SPK-16).

## s2 Files

| File | Responsibility |
|---|---|
| `internal/mail/mail.go` | `Mail`, `Attachment`, `Settings`, `Result`, `Outcome` constants, error kinds |
| `internal/mail/send.go` | `Send` via go-mail (the only go-mail importer) |
| `internal/mail/retry.go` | `classify(err)`, attempt loop, backoff |
| `internal/mail/*_test.go` | MAIL-* (use `testsupport/smtpsink`) |

## s3 Public API

```go
type Settings struct {
    Host string; Port int; Username, Sender string    // from config.Notifications
    RootCAs *x509.CertPool                             // nil = system roots (production); tests pass the sink's CA
}
type Attachment struct { Name, ContentType string; Data []byte }
type Mail struct {
    To []string; Subject string; HTML, Text string     // at least one of HTML/Text
    InReplyTo string                                    // "<id@host>" or ""
    References []string
    Attachments []Attachment                            // reports only (enforced by notify)
}
type Outcome string
const ( SENT Outcome = "SENT"; FAILED_TEMP = "FAILED_TEMP"; FAILED_PERM = "FAILED_PERM"; NO_RECIPIENTS = "NO_RECIPIENTS" )
type Result struct {
    Outcome   Outcome
    MessageID string    // set for every attempt that built a message (also on failure)
    SMTPCode  int       // last reply code, 0 if none
    Err       string    // short text, never the password; "" on SENT
    Attempts  int
    AuthRejected bool   // code 535 or 534: notify sets banner AAM-MAIL-01
    Quota        bool   // R3 M: permanent 5xx that is a sending-quota / rate refusal (s6.2 quota rule); notify records it as MAIL-02 (not MAIL-01) and keeps the incident PENDING for the Flush resend
}
type Options struct {                                  // zero value = production constants
    Backoff []time.Duration                            // nil = MailBackoff (30 s, 2 min)
    Attempts int                                       // 0 = MailAttempts (3)
    Timeout time.Duration                              // 0 = SMTPTimeout (60 s)
}
func Send(ctx context.Context, s Settings, password string, m Mail) Result          // = SendWith(ctx, s, password, m, Options{})
func SendWith(ctx context.Context, s Settings, password string, m Mail, o Options) Result
func NewMessageID(sender string) string

// Probe (R3 G, ADDED-R3): connect + mandatory STARTTLS + AUTH + QUIT. Sends NO message. Used by doctor row "mail_login" and setup.
type ProbeResult struct {
    OK    bool
    Stage string // "" | "validate" | "connect" | "starttls" | "auth"
    Code  int    // last SMTP reply code, 0 if none
    Err   string // short text, never the password
    AuthRejected bool // 535/534
}
func Probe(ctx context.Context, s Settings, password string, o Options) ProbeResult // one attempt only (Options.Attempts ignored), Timeout as Options
```

Blocking time (R3 M): `Send` can block `MailAttempts x SMTPTimeout + backoff` (about 4.5 min worst case with the defaults).
CALLERS RUN MAIL OFF THE TICK AND OFF WEB REQUEST HANDLERS: notify sends from the runner light worker / its own
goroutine, never from the scheduler tick (spec 08) and never inline in an HTTP handler (web calls notify in a goroutine and
shows "sending"; the `mail-test` CLI and watchdog fallback use `Options` with a short Timeout, see 18).

Called by: notify (every alert, RESOLVED, INFO, report, test mail), watchdog fallback.go (fallback ACTION through
`last_good_alerts.json`). Nothing else. Required from other modules: none (stdlib + go-mail).

## s4 Data owned
None. No files, tables or settings. (notify records outcomes.)

## s5 States and transitions
Per call: `attempt k` (k = 1..Attempts) -> SENT | permanent -> FAILED_PERM | temporary and k < Attempts -> wait Backoff[k-1] -> attempt k+1 | temporary and k == Attempts -> FAILED_TEMP | ctx cancelled -> FAILED_TEMP.

## s6 Algorithms

### s6.1 SendWith (I/O)
1. Pre-checks (no network): `len(To) == 0` -> `NO_RECIPIENTS`, Attempts 0. `password == ""` -> `FAILED_PERM`, Err "no SMTP password stored (aam set-secret smtp_password)". `Host == ""` or Port outside 1..65535 -> FAILED_PERM. **Port 465 (implicit TLS / SMTPS) is not supported** (R3 M: go-mail's `TLSMandatory` policy is STARTTLS, which a 465 listener does not speak): `Port == 465` -> FAILED_PERM, Err "port 465 (implicit TLS) is not supported; use 587 with STARTTLS" (config validation 01 should reject 465 at load with the same text; this pre-check is the backstop). `Sender` may be a bare address or display-name form `Name <a@b>`: parse with `net/mail.ParseAddress`; unparsable -> FAILED_PERM. `HTML == "" && Text == ""` -> FAILED_PERM (programming error).
2. `id := NewMessageID(s.Sender)` once: `<` + 16 random bytes hex (crypto/rand) + `.` + unix seconds + `@` + domain part of the PARSED Sender address (R3 M: `mail.ParseAddress(Sender).Address`, so `Firm Backup <alerts@firm.in>` gives `firm.in`, never `firm.in>`; no `@` -> local hostname) + `>`. Same ID for every attempt (a retried mail that did arrive is recognisable as a duplicate).
3. Build the go-mail message: `From(s.Sender)`, `To(...)` (each address validated by go-mail; an invalid address -> FAILED_PERM), `Subject` (UTF-8 encoded by go-mail), Date (go-mail SetDate), Message-ID header = id (go-mail `SetMessageIDWithValue`, or `SetGenHeader(HeaderMessageID, id)` if that method does not exist in v0.8.2 - MAIL-010 proves which), `In-Reply-To` and `References` when given, body: HTML only, Text only, or multipart/alternative (Text first, then HTML). Attachments: `AttachReader(Name, bytes.NewReader(Data))` with the content type.
4. Client options: `WithPort(Port)`, `WithTLSPolicy(TLSMandatory)` (STARTTLS required; a server without STARTTLS fails, never plain text), TLS config `{ServerName: Host, MinVersion: TLS 1.2, RootCAs: s.RootCAs}`, `WithSMTPAuth(SMTPAuthPlain)`, `WithUsername(s.Username)`, `WithPassword(password)`, `WithTimeout(Timeout)`, no debug logging.
5. Loop k = 1..Attempts: `err := client.DialAndSendWithContext(attemptCtx, msg)` where `attemptCtx` = ctx with deadline now + Timeout. `err == nil` -> SENT. Else `kind, code := classify(err)`; record SMTPCode, Err (first 300 chars, the password replaced by `<redacted>` if it ever appears). `kind == permanent` -> FAILED_PERM (AuthRejected when code 535/534). `ctx.Err() != nil` -> FAILED_TEMP, stop. `k == Attempts` -> FAILED_TEMP. Else sleep `Backoff[k-1]` (ctx-aware; cancel -> FAILED_TEMP).
6. Return Result with Attempts = k.

### s6.2 classify(err) (pure; `retry.go`)
Reply code: first `errors.As(err, *mail.SendError)` and its reply code accessor (`ErrorCode()` in go-mail v0.8.x; MAIL-011 proves); else `errors.As(err, *textproto.Error)` -> `.Code`; else 0.

| Condition (first match) | Kind |
|---|---|
| `errors.Is(err, context.Canceled)` | temporary (loop stops on ctx) |
| code 535 or 534 | permanent, AuthRejected |
| 500 <= code <= 599 | permanent |
| 400 <= code <= 499 | temporary |
| `x509.UnknownAuthorityError`, `x509.HostnameError`, `x509.CertificateInvalidError` (via errors.As), or STARTTLS not offered | permanent (a TLS-inspecting firewall or wrong host; retrying cannot help) |
| `net.Error`, `io.EOF`, `io.ErrUnexpectedEOF`, `syscall.ECONNREFUSED/ECONNRESET`, DNS errors, `context.DeadlineExceeded` | temporary |
| anything else | temporary |

Quota rule (R3 M): a 5xx reply is permanent (not retried in this call) and sets `Result.Quota = true` when the code is 550, 552 or 554 and (the enhanced status is `5.4.5`, or the reply text contains "quota" or "limit exceeded" or "too many", case-insensitive). Gmail's daily-limit refusal is `550 5.4.5 Daily user sending quota exceeded`. It stays FAILED_PERM for this call; because the condition clears by itself, notify keeps the incident PENDING and Flush re-sends after `MailResendAfter` (14 s6.12), and the banner is MAIL-02, never MAIL-01.

A RCPT failure for any recipient: go-mail reports it as a SendError; the whole message counts as not sent and the
code decides the kind. Expected (UNVERIFIED, MAIL-012 proves with the sink refusing one of two recipients): go-mail
does not send DATA when a RCPT fails. If MAIL-012 shows go-mail delivers to the accepted recipients, Opus decides
(no `SENT_PARTIAL` outcome exists in 03 s3.5).

## s7 External commands and system calls
TCP dial to `Host:Port` (go-mail), TLS handshake, DNS. No `os/exec`.

| SMTP reply / error | Outcome | Retried |
|---|---|---|
| 250 after DATA | SENT | - |
| 421, 450, 451, 452, other 4xx | FAILED_TEMP after Attempts | yes |
| 530, 550, 553, 554, other 5xx | FAILED_PERM | no |
| 535 / 534 | FAILED_PERM + AuthRejected | no |
| network error / timeout | FAILED_TEMP after Attempts | yes |
| TLS certificate error / no STARTTLS | FAILED_PERM | no |

## s8 Config keys and constants used
Config (via Settings, built by notify/watchdog): `notifications.smtp_host`, `smtp_port`, `smtp_username`, `sender`.
Constants (03 s9, owner mail): `SMTPTimeout` 60 s per attempt; `MailAttempts` 3; `MailBackoff` 30 s, 2 min.

## s9 Logging and events
`mail` does not log (it has no logger); notify logs event `mail` from the Result. No Event Log, no notifications.

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| Crash during send | at-least-once: notify may resend; same Message-ID only within one call |
| Clock jump | Date header shows the wrong time; no logic depends on it |
| Disk full | not used |
| Network flap | retried per s6.1 |
| SMTP server hangs | per-attempt timeout `SMTPTimeout`, then retried |
| ctx cancelled (service stop) | FAILED_TEMP immediately |
| Secrets unreadable | caller passes "" -> FAILED_PERM pre-check |
| Config invalid / DB busy / rclone | n/a |

## s11 Security notes
- STARTTLS mandatory, TLS >= 1.2, certificate verified against system roots; no `InsecureSkipVerify` (tests use `RootCAs`).
- Password only in the auth option; never in Err, never logged; go-mail debug log disabled.
- No attachments on alerts is enforced by notify; mail does not inspect content.

## s12 Must NOT be in this module
Recipient selection, subjects, templates (notify compose), banner state (notify), recording outcomes (notify), secrets loading (caller), config reading.

## s13 Tests
`testsupport/smtpsink` runs an in-process SMTP server with STARTTLS (self-signed CA handed to `Settings.RootCAs`), scripted replies per command and captured messages. Options use tiny backoff (e.g. 1 ms) and Timeout 2 s.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| MAIL-001 | component | happy path HTML + Text | 2 recipients | SENT, Attempts 1; sink got multipart/alternative, From = Sender, Message-ID = Result.MessageID | M1 |
| MAIL-002 | component | STARTTLS not offered | sink without STARTTLS | FAILED_PERM, no AUTH sent in plain text | M1 |
| MAIL-003 | component | untrusted certificate | RootCAs nil vs sink CA | FAILED_PERM | M1 |
| MAIL-004 | component | 535 | AUTH -> 535 | FAILED_PERM, AuthRejected, Attempts 1 | M1 |
| MAIL-005 | component | 534 | AUTH -> 534 | AuthRejected | M1 |
| MAIL-006 | component | 451 then OK | first MAIL FROM 451 | SENT, Attempts 2, same Message-ID both attempts | M1 |
| MAIL-007 | component | 4xx every attempt | | FAILED_TEMP, Attempts 3, SMTPCode 451 | M1 |
| MAIL-008 | component | 550 | RCPT 550 | FAILED_PERM, Attempts 1 | M1 |
| MAIL-009 | component | connection refused | closed port | FAILED_TEMP after 3 | M1 |
| MAIL-010 | component | headers | InReplyTo + References | sink sees both; Message-ID format `<hex.unix@domain>` | M1 |
| MAIL-011 | unit | classify table | each row of s6.2 with synthetic errors | kinds | M1 |
| MAIL-012 | component | one of two recipients refused 550 | | FAILED_PERM; sink got no DATA (documents go-mail behaviour) | M1 |
| MAIL-013 | component | attachment | CSV 10 KiB | sink part with name and type, bytes equal | M6 |
| MAIL-014 | component | ctx cancelled during backoff | | FAILED_TEMP promptly | M1 |
| MAIL-015 | component | server stalls after EHLO | | attempt ends at Timeout; FAILED_TEMP | M1 |
| MAIL-016 | unit | pre-checks | no To; empty password; port 0; no body | NO_RECIPIENTS; FAILED_PERM x3; Attempts 0 | M1 |
| MAIL-017 | component | password never in Err | sink returns 535 text echoing a string | Err has no password | M1 |
| MAIL-019 | unit | port 465 (R3 M) | Port 465 | FAILED_PERM, Attempts 0, Err names 587 | M1 |
| MAIL-020 | unit | display-name Sender (R3 M) | `Firm Backup <alerts@firm.in>` | Message-ID domain `firm.in`, From header carries the display name; bare address unchanged | M1 |
| MAIL-021 | component | quota 5xx (R3 M) | RCPT/DATA -> `550 5.4.5 Daily user sending quota exceeded` | FAILED_PERM, Attempts 1, Quota true, AuthRejected false | M1 |
| MAIL-022 | component | Probe (R3 G) | sink: good login / 535 / no STARTTLS / refused port | OK / Stage auth AuthRejected / Stage starttls / Stage connect; sink received no DATA in any case | M1 |
| MAIL-018 | component | UTF-8 subject | `Firm - Daten` with non-ASCII | decoded subject equal | M1 |

## s14 Mutation-check targets
- `500 <= code <= 599` permanent vs 4xx temporary (MAIL-007/008).
- 535/534 AuthRejected (MAIL-004/005).
- `k == Attempts` stop (MAIL-007 Attempts exactly 3).
- Message-ID generated once outside the loop (MAIL-006).
- TLSMandatory (MAIL-002).

## s14a Test hook (R3 T)
`Settings.RootCAs` is the only TLS injection (the sink's CA); there is no global test hook and no `InsecureSkipVerify`. The sink's STARTTLS certificate is generated by `testsupport/smtpsink` and exposed as `sink.CA() *x509.CertPool`.

## s15 UNVERIFIED items and open questions
- go-mail v0.8.2 method names: `SetMessageIDWithValue`, `SendError.ErrorCode()`, `DialAndSendWithContext`, `WithTLSPolicy(TLSMandatory)` (MAIL-010/011 prove; fallbacks stated).
- go-mail behaviour on partial RCPT refusal (MAIL-012).
- Gmail reply codes and texts for a revoked app password (SPK-16, M1).
