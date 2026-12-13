package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"log/slog"
	"time"

	"aam/internal/applog"
	"aam/internal/mail"
	"aam/internal/secrets"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

// watchdogMailTimeout bounds one watchdog mail (one attempt), so mail cannot use up the pass.
const watchdogMailTimeout = 15 * time.Second

// The real Windows interface also serves the watchdog (fixes R1): it can read, start and kill the service.
// The watchdog takes it from env.Win, so tests that pass a fake never reach the real service manager.

// QueryService reads the live service state, start type and PID.
func (defaultWinOps) QueryService(name string) (winsys.ServiceInfo, error) {
	return watchdog.SystemWin{}.QueryService(name)
}

// StartService asks the SCM to start the service.
func (defaultWinOps) StartService(name string) error { return watchdog.SystemWin{}.StartService(name) }

// TerminateProcess kills the service process.
func (defaultWinOps) TerminateProcess(pid uint32) error {
	return watchdog.SystemWin{}.TerminateProcess(pid)
}

// watchdogRun runs one pass; a variable so tests can capture the Deps instead.
var watchdogRun = watchdog.Run

func cmdWatchdog(env Env, args []string) int {
	fs := newVerbFlags(env, "watchdog")
	if err := parseFlags(fs, args); err != nil {
		return ExitUsage
	}
	log, closer, err := applog.Open(env.Paths.LogsDir(), applog.Options{Prefix: "watchdog", Now: env.Now})
	if err != nil {
		log = applog.Discard()
		closer = io.NopCloser(nil)
	}
	defer func() { _ = closer.Close() }()
	log = log.With("pid", os.Getpid(), "proc", "watchdog")
	labBanner(log)

	if err := watchdogRun(context.Background(), watchdogDeps(env, log)); err != nil {
		fmt.Fprintf(env.Stderr, "watchdog: %v\n", err)
		return ExitFail
	}
	return ExitOK
}

// watchdogDeps wires the Windows interface (R1) and the secrets and mail sender (R2). The task runs as SYSTEM;
// the secrets are DPAPI machine scope, so SYSTEM can decrypt them. When env.Win cannot start or kill the
// service, Win is left nil and watchdog.Run refuses to run (ErrWiring), so the gap cannot pass unnoticed.
func watchdogDeps(env Env, log *slog.Logger) watchdog.Deps {
	var win watchdog.WinOps
	if w, ok := env.Win.(watchdog.WinOps); ok {
		win = w
	}
	secStore := secrets.Open(env.Paths.Secrets(), winsys.DPAPI{})
	return watchdog.Deps{
		Paths:   env.Paths,
		Now:     env.Now,
		Win:     win,
		Secrets: secStore.Snapshot,
		MailSend: func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
			s.RootCAs = mailRootCAs
			return mail.SendWith(ctx, s, pw, m, mail.Options{Attempts: 1, Timeout: watchdogMailTimeout})
		},
		EventLog: winsys.EventLogAdapter{},
		Fallback: watchdog.DefaultFallback{
			Path:    env.Paths.LastGoodAlerts(),
			Timeout: watchdogMailTimeout,
			RootCAs: mailRootCAs,
		},
		Log: log,
		// L6 (CLI flow findings 2026-12-04): a hand-run `aam watchdog` says what it saw and did in one line.
		Report: func(line string) { fmt.Fprintln(env.Stdout, line) },
	}
}
