package web

// POST /settings/restart (17 s6.11, admin fresh). The answer is a 303 to GET /settings/restarting (R1); Restart runs
// in a goroutine restartAfter after the answer is flushed, so a Restart that stops the process cannot cut the
// answer short and the browser's GET of the restarting page is served first.

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// restartAfter is the wait between the 303 answer and the restart request, so the browser's GET of the restarting
// page is served before the web server shuts down (R1). A var only for tests.
var restartAfter = 2 * time.Second

// restartGuard is the uptime under which POST /settings/restart does nothing (R1): the service has just (re)started,
// so a second POST (a resent form) must not count as one more Windows recovery restart.
const restartGuard = 2 * time.Minute

// restartingPath is the GET page the restart POST redirects to (R1, Post/Redirect/Get).
const restartingPath = "/settings/restarting"

// restartHandler is POST /settings/restart (17 s6.11). The form posts no fields; its body is read and ignored.
//
// R1 (owner, 2026-12-04): the answer is a 303 to GET /settings/restarting, not the page itself, so a browser refresh
// repeats the harmless GET and never posts the restart again (the admin session survives the restart, and each
// restart counts as one Windows recovery failure). As a second guard, a POST within restartGuard of the service
// start restarts nothing.
func restartHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	var pending atomic.Bool // a restart was accepted and has not failed: a second press asks for no second one
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if cfg == nil || d.Store == nil || d.Restart == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if d.Uptime != nil {
			if up := d.Uptime(); up >= 0 && up < restartGuard {
				log.Info("restart_skipped", "reason", "started_just_now", "uptime_s", int(up/time.Second))
				writeMessage(w, message{
					Code:     http.StatusConflict,
					Title:    "AAM Backup did not restart",
					Lines:    []string{"AAM Backup started less than 2 minutes ago. If you saved a setting since then, wait 2 minutes. Then press \"Restart AAM Backup\" again."},
					LinkHref: "/status",
					LinkText: "Back To Dashboard",
				})
				return
			}
		}
		running, err := d.Store.Running(r.Context())
		if err != nil {
			log.Error("restart_check", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if blocked, until := restartBlocked(running); blocked {
			writeMessage(w, message{
				Code:     http.StatusConflict,
				Title:    "AAM Backup did not restart",
				Lines:    []string{restartBusyLine(until)},
				LinkHref: "/settings",
				LinkText: "Back To Settings",
			})
			return
		}

		if !pending.CompareAndSwap(false, true) {
			redirect(w, restartingPath, http.StatusSeeOther)
			return
		}
		audit(r.Context(), d.Store, log, actorOf(r), auditRestart, "", nil)
		log.Info("restart requested", "event", "service_stop", "actor", actorString(r))
		redirect(w, restartingPath, http.StatusSeeOther)
		// The answer must be on the wire before Restart runs. A writer that cannot flush is not an error here.
		_ = http.NewResponseController(w).Flush()
		go func() {
			time.Sleep(restartAfter)
			if err := d.Restart(); err != nil {
				log.Error("restart_failed", "err", err.Error())
				pending.Store(false)
			}
		}()
	})
}

// restartingHandler is GET /settings/restarting (R1): the restarting text only. It has no side effect, so a refresh
// of this page is harmless.
func restartingHandler(d ServerDeps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cfg := configOf(d)
		if cfg == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		hostname, err := os.Hostname()
		if err != nil {
			hostname = "localhost"
		}
		writeMessage(w, message{
			Code:     http.StatusOK,
			Title:    "AAM Backup is restarting",
			Lines:    []string{restartingLine(cfg.Dashboard.Listen, hostname)},
			LinkHref: "/status",
			LinkText: "Back To Dashboard",
		})
	})
}

// restartBlocked reports whether a RUNNING backup or weekly_audit row exists (17 s6.11 step 1), and the latest
// deadline_at of those rows (nil when none is set). QUEUED rows and other jobs do not block.
func restartBlocked(running []store.Run) (blocked bool, until *time.Time) {
	for _, r := range running {
		if r.Job != "backup" && r.Job != "weekly_audit" {
			continue
		}
		blocked = true
		if r.DeadlineAt != nil && (until == nil || r.DeadlineAt.After(*until)) {
			t := *r.DeadlineAt
			until = &t
		}
	}
	return blocked, until
}

// restartBusyLine is the 409 sentence of step 1. The time is the IST HH:MM of the deadline. A row with no
// deadline gives the sentence without a time (17 s6.11 names no text for that case).
func restartBusyLine(until *time.Time) string {
	if until == nil {
		return "A backup is running. Restart AAM Backup after it ends."
	}
	return fmt.Sprintf("A backup is running until about %s. Restart AAM Backup after it ends.", until.In(buildinfo.IST()).Format("15:04"))
}

// restartingLine is the 200 sentence of step 2: https://<listen host>:<port>/status. A listen address with
// no host, or one bound to all interfaces, names the machine instead.
func restartingLine(listen, hostname string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Sprintf("AAM Backup is restarting. Open https://%s/status in about 2 minutes.", listen)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = hostname
	}
	return fmt.Sprintf("AAM Backup is restarting. Open https://%s/status in about 2 minutes.", net.JoinHostPort(host, port))
}
