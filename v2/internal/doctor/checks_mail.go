package doctor

import (
	"context"
	"errors"
	netmail "net/mail"
	"strings"

	"aam/internal/mail"
)

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/19_doctor.md s6.2 rows 32-35 (mail and healthcheck).
// C24b-C: the bodies of rows 32-35. The SMTP probe reads the stored password itself (production: cli/doctor_live.go).

// MailProbe is the SMTP seam of Deps.Mail. Production wraps mail.Probe (connect, STARTTLS, AUTH, QUIT; no DATA).
type MailProbe interface {
	Probe(ctx context.Context) mail.ProbeResult
}

// mailRows are rows 32-35 of s6.2, target global (""), full mode only.
func mailRows() []checkRow {
	return []checkRow{
		{id: "smtp", fullOnly: true, needsCfg: true, fn: checkSMTP},
		{id: "recipients", fullOnly: true, needsCfg: true, fn: checkRecipients},
		{id: "mail_history", fullOnly: true, needsCfg: true, fn: checkMailHistory},
		{id: "healthcheck_url", fullOnly: true, needsCfg: true, fn: checkHealthcheckURL},
	}
}

// checkSMTP is row 32: connect, STARTTLS and AUTH with the stored password, no message sent.
func checkSMTP(ctx context.Context, rs *runState) Check {
	if rs.d.Mail == nil {
		return skipf("SMTP probe not wired")
	}
	res := rs.d.Mail.Probe(ctx)
	switch {
	case res.OK:
		return passf("SMTP login ok (STARTTLS and AUTH)")
	case res.Stage == "validate":
		return skipf("%s", res.Err)
	case res.AuthRejected || res.Code == 535 || res.Code == 534:
		return failf("SMTP rejected the login: create a new app password and run aam set-secret smtp_password")
	}
	stage := res.Stage
	if stage == "" {
		stage = "connect"
	}
	return failf("SMTP %s failed (%s): check the host, port and network", stage, res.Err)
}

// checkRecipients is row 33: the alerts and reports lists in config.
func checkRecipients(_ context.Context, rs *runState) Check {
	cfg, ok := rs.configUsable()
	if !ok {
		return skipf("needs config")
	}
	alerts, reports := cfg.Notifications.Alerts, cfg.Notifications.Reports
	if len(alerts) == 0 && len(reports) == 0 {
		return failf("no recipients: add an address to alerts and to reports in config")
	}
	for _, list := range [][]string{alerts, reports} {
		seen := map[string]bool{}
		for _, a := range list {
			if _, err := netmail.ParseAddress(a); err != nil {
				return failf("a recipient address does not parse: fix the alerts or reports list in config")
			}
			key := strings.ToLower(a)
			if seen[key] {
				return warnf("an address appears twice in the recipient lists: remove the duplicate in config")
			}
			seen[key] = true
		}
	}
	if len(alerts) == 0 {
		return warnf("alerts list is empty: add an address to alerts in config")
	}
	if len(reports) == 0 {
		return warnf("reports list is empty: reports fall back to the alerts list")
	}
	return passf("alerts and reports lists set")
}

// checkMailHistory is row 34: the outcome of the newest notification row.
func checkMailHistory(ctx context.Context, rs *runState) Check {
	db, err := rs.openDB(ctx)
	if err != nil {
		if errors.Is(err, errNotElevated) {
			return skipf("needs elevation")
		}
		return skipf("database not opened")
	}
	rows, err := db.ListNotifications(ctx, 1)
	if err != nil {
		return skipf("database not readable")
	}
	if len(rows) == 0 {
		return passf("no mail sent yet")
	}
	outcome := rows[0].Outcome
	if outcome == string(mail.FAILED_TEMP) || outcome == string(mail.FAILED_PERM) {
		return warnf("last mail failed (%s): run aam mail-test and check the SMTP settings", outcome)
	}
	return passf("last mail outcome %s", outcome)
}

// checkHealthcheckURL is row 35: a TLS handshake to the ping URL host and no request, so the success ping is never hit (#49). The URL is never printed.
func checkHealthcheckURL(ctx context.Context, rs *runState) Check {
	cfg, ok := rs.configUsable()
	if !ok {
		return skipf("needs config")
	}
	url := cfg.Notifications.HealthcheckURL
	if url == "" {
		return passf("not configured")
	}
	if rs.d.HTTP == nil {
		return skipf("healthcheck probe not wired")
	}
	code, err := rs.d.HTTP(ctx, url)
	if err != nil {
		return failf("healthcheck URL not reachable (DNS, TLS or timeout): check healthcheck_url in config")
	}
	if code == 0 { // the probe completes a TLS handshake and sends no request (#49), so there is no status
		return passf("healthcheck host reachable (TLS handshake ok)")
	}
	if code >= 200 && code < 400 {
		return passf("healthcheck URL answers HTTP %d", code)
	}
	return warnf("healthcheck URL answers HTTP %d: check healthcheck_url in config", code)
}
