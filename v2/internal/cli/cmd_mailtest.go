package cli

import (
	"context"
	"crypto/x509"
	"fmt"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// mailRootCAs is the trust pool for the SMTP STARTTLS certificate: nil means the system roots (production). Tests set it
// to the loopback smtpsink CA.
var mailRootCAs *x509.CertPool

func cmdMailTest(env Env, args []string) int {
	fs := newVerbFlags(env, "mail-test")
	samples := fs.Bool("samples", false, "also send one sample email of each kind")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "AAM Backup did not expect these arguments")
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		// Error-level problems come back inside *config.Invalid (D-214); LoadAndValidate's warnings are not errors.
		msg := printConfigProblems(env.Stderr, err)
		_ = env.Win.EventLog(190, "ERROR", msg)
		fmt.Fprintf(env.Stderr, "AAM Backup cannot use the settings: %s\n", msg)
		return ExitConfig
	}

	log := env.Log
	if log == nil {
		log = applog.Discard()
	}
	secStore := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
	ntf := notify.New(notify.Deps{
		Config:  func() *config.Config { return cfg },
		Secrets: func() (secrets.Secrets, error) { return secStore.Snapshot() },
		Send: func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
			s.RootCAs = mailRootCAs
			return mail.SendWith(ctx, s, pw, m, mail.Options{Attempts: 1, Timeout: 15 * time.Second})
		},
		Paths: env.Paths,
		Now:   env.Now,
		Log:   log,
	})

	outcomes, err := ntf.SendTest(context.Background(), *samples)
	if err != nil {
		fmt.Fprintf(env.Stderr, "mail-test did not work: %v\n", err)
		return ExitFail
	}
	for _, o := range outcomes {
		fmt.Fprintln(env.Stdout, mailTestLine(o))
		if o.Outcome != string(mail.SENT) {
			return ExitFail
		}
	}
	return ExitOK
}

// mailTestLine is the line of one test mail (L5, CLI flow findings 2026-12-04): the list and the recipients it went
// to, then the outcome. Example: "Mail to the alert list (a@x, b@x): SENT".
func mailTestLine(o notify.TestMail) string {
	list := "the alert list"
	switch o.List {
	case "reports":
		list = "the report list"
	case "alerts+reports":
		list = "the alert list and the report list"
	}
	to := strings.Join(o.To, ", ")
	if to == "" {
		to = "no recipients"
	}
	line := fmt.Sprintf("Email to %s (%s)", list, to)
	if o.Sample != "" {
		line += ", sample " + o.Sample
	}
	return line + ": " + o.Outcome
}
