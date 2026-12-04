package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"log/slog"
	"os"
	"time"

	"aam/internal/applog"
	"aam/internal/core/sched"
	"aam/internal/web"
	"aam/internal/winsys"
)

// restartGuardOff turns the dashboard's just-started restart guard off (R1). Only tests that restart a service seconds
// after its start set it (export_test.go).
var restartGuardOff bool

// restartGuardUptime is the uptime the dashboard's restart guard reads (R1), or nil when the guard is off.
func (a *App) restartGuardUptime() func() time.Duration {
	if restartGuardOff {
		return nil
	}
	return a.uptime
}

// webDeps builds the web server's dependencies from the app's own components (26 s6.3, 17 s3.2).
// Restart asks the service to stop with RestartExitCode (26 s6.8); SetConfig and Config are the live
// config pointer (26 s6.6).
func (a *App) webDeps() web.ServerDeps {
	return web.ServerDeps{
		Paths:     a.Paths,
		Store:     a.DB,
		Config:    a.Config,
		SetConfig: a.SetConfig,
		Secrets:   a.Secrets,
		Runner:    a.Runner,
		Jobs:      sched.Jobs,
		Restart:   a.RequestRestart,
		Uptime:    a.restartGuardUptime(),
		SecretSaved: func() {
			if a.Notify == nil {
				return
			}
			if err := a.Notify.WriteLastGood(a.Config()); err != nil && a.Log != nil {
				a.Log.Warn("WriteLastGood failed after secret save", applog.KeyEvent, applog.EvConfigSaved, "err", err.Error())
			}
		},
		Now:  a.Now,
		Log:  a.Log,
		Rand: rand.Reader,
	}
}

// dashboardSetup is the dashboard part of 26 s6.2 step 8: the certificate (web.EnsureCert) and the
// server. ok is false when the dashboard is disabled for this run; the failure is logged here and
// the service goes on (backups continue). Nothing is retried for a certificate failure.
func (a *App) dashboardSetup(log *slog.Logger) (srv *web.Server, cert tls.Certificate, ok bool) {
	cert, err := web.EnsureCert(a.Paths, a.Now(), dashboardNames(), log)
	if err != nil {
		log.Error("tls_cert", "reason", "generate_failed", "err", err.Error())
		log.Error("dashboard disabled", "reason", "tls_cert")
		return nil, tls.Certificate{}, false
	}
	srv, err = web.New(a.webDeps())
	if err != nil {
		log.Error("dashboard disabled", "reason", "templates", "err", err.Error())
		return nil, tls.Certificate{}, false
	}
	return srv, cert, true
}

// dashboardNames returns the certificate names of 17 s6.2 step 3a: the computer name (the fallback
// to os.Hostname is inside winsys.ComputerNames), the FQDN when the machine is domain-joined, and the
// IPv4 addresses of the up, non-loopback interfaces. A failure to list the addresses gives no IPs.
func dashboardNames() web.CertNames {
	computer, fqdn, err := winsys.ComputerNames()
	if err != nil && computer == "" {
		computer, _ = os.Hostname()
	}
	ips, err := winsys.LocalIPv4s()
	if err != nil {
		ips = nil
	}
	return web.CertNames{Computer: computer, FQDN: fqdn, IPv4: ips}
}

// serveDashboard runs Serve until ctx is done. A Serve error before that (port in use, listen
// failure) is logged and retried every retry interval until the stop (26 s6.2 step 8). The service
// keeps running; the sched and runner goroutines do not depend on this one.
func serveDashboard(ctx context.Context, srv *web.Server, cert tls.Certificate, log *slog.Logger, retry time.Duration) {
	for {
		err := srv.Serve(ctx, cert)
		if ctx.Err() != nil {
			if err != nil {
				log.Warn("dashboard shutdown", "err", err.Error())
			}
			return
		}
		log.Error("dashboard listen failed", "err", errString(err), "retry_in", retry.String())
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// errString returns err's text, or "" for nil.
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
