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
		return skipf("the email check is not connected")
	}
	res := rs.d.Mail.Probe(ctx)
	switch {
	case res.OK:
		return passf("the email server accepts the login (STARTTLS and AUTH)")
	case res.Stage == "validate":
		return skipf("%s", res.Err)
	case res.AuthRejected || res.Code == 535 || res.Code == 534:
		return failf("The email server (SMTP) does not accept the login. Make a new app password. Then run aam set-secret smtp_password.")
	}
	stage := res.Stage
	if stage == "" {
		stage = "connect"
	}
	return failf("The email server (SMTP) did not work at the step %s (%s). Check the server name, the port and the network.", stage, res.Err)
}

// checkRecipients is row 33: the alerts and reports lists in config.
func checkRecipients(_ context.Context, rs *runState) Check {
	cfg, ok := rs.configUsable()
	if !ok {
		return skipf("needs config")
	}
	alerts, reports := cfg.Notifications.Alerts, cfg.Notifications.Reports
	if len(alerts) == 0 && len(reports) == 0 {
		return failf("There are no recipients. Add an email address to alerts and to reports in config.toml.")
	}
	for _, list := range [][]string{alerts, reports} {
		seen := map[string]bool{}
		for _, a := range list {
			if _, err := netmail.ParseAddress(a); err != nil {
				return failf("A recipient email address is not correct. Correct the alerts list or the reports list in config.toml.")
			}
			key := strings.ToLower(a)
			if seen[key] {
				return warnf("An email address is in both recipient lists. Remove the duplicate in config.toml.")
			}
			seen[key] = true
		}
	}
	if len(alerts) == 0 {
		return warnf("The alerts list is empty. Add an email address to alerts in config.toml.")
	}
	if len(reports) == 0 {
		return warnf("The reports list is empty. AAM Backup sends reports to the alerts list.")
	}
	return passf("the alerts list and the reports list have addresses")
}

// checkMailHistory is row 34: the outcome of the newest notification row.
func checkMailHistory(ctx context.Context, rs *runState) Check {
	db, err := rs.openDB(ctx)
	if err != nil {
		if errors.Is(err, errNotElevated) {
			return skipf("needs administrator rights")
		}
		return skipf("AAM Backup did not open the database")
	}
	rows, err := db.ListNotifications(ctx, 1)
	if err != nil {
		return skipf("AAM Backup cannot read the database")
	}
	if len(rows) == 0 {
		return passf("AAM Backup sent no email yet")
	}
	outcome := rows[0].Outcome
	if outcome == string(mail.FAILED_TEMP) || outcome == string(mail.FAILED_PERM) {
		return warnf("The last email failed (%s). Run aam mail-test. Then check the email server settings.", outcome)
	}
	return passf("the result of the last email: %s", outcome)
}

// checkHealthcheckURL is row 35: a TLS handshake to the ping URL host and no request, so the success ping is never hit (#49). The URL is never printed.
func checkHealthcheckURL(ctx context.Context, rs *runState) Check {
	cfg, ok := rs.configUsable()
	if !ok {
		return skipf("needs config")
	}
	url := cfg.Notifications.HealthcheckURL
	if url == "" {
		return passf("not set")
	}
	if rs.d.HTTP == nil {
		return skipf("the healthcheck is not connected")
	}
	code, err := rs.d.HTTP(ctx, url)
	if err != nil {
		return failf("AAM Backup cannot connect to the healthcheck URL (DNS, TLS or time limit). Check healthcheck_url in config.toml.")
	}
	if code == 0 { // the probe completes a TLS handshake and sends no request (#49), so there is no status
		return passf("AAM Backup can connect to the healthcheck host (TLS works)")
	}
	if code >= 200 && code < 400 {
		return passf("the healthcheck URL answers HTTP %d", code)
	}
	return warnf("The healthcheck URL answers HTTP %d. Check healthcheck_url in config.toml.", code)
}
