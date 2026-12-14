package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"log/slog"
	"net"
	"os"
	"time"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/notify"
	"aam/internal/setup"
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
		CheckNow:     func(ctx context.Context) []setup.CheckResult { return a.dashboardChecks(ctx, dashCheckNowGroups) },
		SendTestMail: a.dashboardTestMail,
		Now:          a.Now,
		Log:          a.Log,
		Rand:         rand.Reader,
	}
}

// The groups the dashboard may run (2.1 U2). The wake-up, wake-polling and shutdown groups are never in these lists.
var (
	dashCheckNowGroups = []string{setup.GroupNAS, setup.GroupGCS}
	dashTestMailGroups = []string{setup.GroupMail}
)

// dashCheckLimit is the time one group of the dashboard's checks may take.
var dashCheckLimit = 20 * time.Second

// dashboardChecks runs groups for the dashboard buttons (2.1 U2): the input is the live config and the stored
// secrets, each group has its own limit, and nothing is saved (setup.RunChecks writes no config, secret or row).
// dashboardTestMail is the Send Test Email button: the mail check. A test mail that went out clears the mail banner,
// as an alert or a report that went out does (notify.updateBannerFromResult). Without this the banner stayed after the
// person had fixed the cause and the test passed, until the next alert or report.
func (a *App) dashboardTestMail(ctx context.Context) []setup.CheckResult {
	res := a.dashboardChecks(ctx, dashTestMailGroups)
	for _, r := range res {
		if r.ID == "mail" && r.State == setup.CheckPass && a.Notify != nil {
			a.Notify.MailWorks(ctx)
		}
	}
	return res
}

func (a *App) dashboardChecks(ctx context.Context, groups []string) []setup.CheckResult {
	cfg := a.Config()
	if cfg == nil {
		return []setup.CheckResult{{ID: "config", State: setup.CheckFail, Message: "The settings could not be read."}}
	}
	var stored func(string) (string, error)
	if a.Secrets != nil {
		stored = a.Secrets.Get
	}
	in := setup.CheckInputFromConfig(*cfg, stored)
	proxy := cfg.Network.Proxy
	deps := setup.CheckDeps{
		Probe: setup.ProbeDeps{RcloneExe: a.Paths.RcloneExe(), Proxy: proxy, Now: a.Now},
		Clock: func(ctx context.Context) clockcheck.Result {
			return ClockChecker(a.Now, proxy).Check(ctx, a.Now(), time.Time{}, clockcheck.ForBackup)
		},
		SendMail: a.mailSend,
	}
	if a.Log != nil {
		deps.Probe.Log = a.Log
	}
	var out []setup.CheckResult
	for _, g := range groups {
		gctx, cancel := context.WithTimeout(ctx, dashCheckLimit)
		out = append(out, setup.RunChecks(gctx, deps, []string{g}, in)...)
		cancel()
	}
	return out
}

// dashboardSetup is the dashboard part of 26 s6.2 step 8: the certificate (web.EnsureCert) and the
// server. ok is false when the dashboard is disabled for this run; the failure is logged here and
// the service goes on (backups continue). Nothing is retried for a certificate failure.
func (a *App) dashboardSetup(log *slog.Logger) (srv *web.Server, cert tls.Certificate, ok bool) {
	cert, notice, err := web.ChooseCert(a.Paths, a.Now(), dashboardNames(), log)
	web.SetCertNotice(notice) // a bad supplied certificate: the built-in one serves and the banner says why (B13)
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

// listenFailuresBeforeIncident is how many failed listens in a row raise AAM-WEB-01 (B5).
const listenFailuresBeforeIncident = 3

// listenSettle is how long Serve must run without returning for the listen to count as working. A failed listen
// returns at once.
var listenSettle = time.Second

// dashAlerts is the part of notify the dashboard loop needs: the AAM-WEB-01 incident.
type dashAlerts interface {
	RaiseAndMail(ctx context.Context, ev notify.Event) error
	CloseKey(ctx context.Context, key, note string) error
}

// dashEventLog writes the Event Log line of the incident (nil in tests that do not care).
type dashEventLog interface {
	Error(id int, msg string) error
}

// eventIDDashboardDown is the Event Log id of "the dashboard cannot start".
const eventIDDashboardDown = 103

// webPortKey is the incident key of AAM-WEB-01.
var webPortKey = notify.IncidentKey("service", "", "", faults.CodeWEB01, "")

// serveDashboard runs Serve until ctx is done. A Serve error before that (port in use, listen
// failure) is logged and retried every retry interval until the stop (26 s6.2 step 8). After
// listenFailuresBeforeIncident failures in a row it raises AAM-WEB-01 once and writes the Event Log; the incident
// closes when the listen works. The service keeps running; the sched and runner goroutines do not depend on this one.
func serveDashboard(ctx context.Context, srv *web.Server, cert tls.Certificate, log *slog.Logger, retry time.Duration, ntf dashAlerts, el dashEventLog, port func() string) {
	failures := 0
	raised := false
	for {
		done := make(chan error, 1)
		go func() { done <- srv.Serve(ctx, cert) }()
		settle := time.NewTimer(listenSettle)
		var err error
		select {
		case err = <-done:
			settle.Stop()
		case <-settle.C:
			// Listening. Close the incident (also one raised by an earlier process: CloseKey does nothing when none is
			// open), then wait for the stop.
			if ntf != nil {
				if cerr := ntf.CloseKey(context.Background(), webPortKey, "listen_ok"); cerr != nil {
					log.Warn("closing the dashboard port incident failed", "err", cerr.Error())
				}
			}
			failures, raised = 0, false
			err = <-done
		}
		if ctx.Err() != nil {
			if err != nil {
				log.Warn("dashboard shutdown", "err", err.Error())
			}
			return
		}
		log.Error("dashboard listen failed", "err", errString(err), "retry_in", retry.String())
		failures++
		if failures >= listenFailuresBeforeIncident && !raised {
			p := port()
			if el != nil {
				_ = el.Error(eventIDDashboardDown, "The dashboard cannot start: port "+p+" is used by another program.")
			}
			if ntf != nil {
				if rerr := ntf.RaiseAndMail(ctx, notify.Event{Code: faults.CodeWEB01, Vars: map[string]string{"port": p}}); rerr != nil {
					log.Warn("raising the dashboard port incident failed", "err", rerr.Error())
				} else {
					raised = true
				}
			} else {
				raised = true
			}
		}
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// dashAlerts returns the notifier for the dashboard incident, or a nil interface when there is none.
func (a *App) dashAlerts() dashAlerts {
	if a.Notify == nil {
		return nil
	}
	return a.Notify
}

// dashboardPort is the port of dashboard.listen, for the AAM-WEB-01 text.
func (a *App) dashboardPort() string {
	listen := a.Config().Dashboard.Listen
	if _, port, err := net.SplitHostPort(listen); err == nil && port != "" {
		return port
	}
	return listen
}

// errString returns err's text, or "" for nil.
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
