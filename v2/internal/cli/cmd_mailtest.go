package cli

import (
	"context"
	"crypto/x509"
	"flag"
	"fmt"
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
	fs := flag.NewFlagSet("mail-test", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	samples := fs.Bool("samples", false, "also send sample templates")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(env.Stderr, "unexpected positional arguments")
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		// Error-level problems come back inside *config.Invalid (D-214); LoadAndValidate's warnings are not errors.
		msg := printConfigProblems(env.Stderr, err)
		_ = env.Win.EventLog(190, "ERROR", msg)
		fmt.Fprintf(env.Stderr, "config invalid: %s\n", msg)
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
		fmt.Fprintf(env.Stderr, "mail-test failed: %v\n", err)
		return ExitFail
	}
	for i, o := range outcomes {
		fmt.Fprintf(env.Stdout, "Mail %d: %s\n", i+1, o)
		if o != string(mail.SENT) {
			return ExitFail
		}
	}
	return ExitOK
}
