package web

// POST /settings/restart (17 s6.11, admin fresh). The answer is the restarting page; Restart runs in a
// goroutine after the answer is flushed, so a Restart that stops the process cannot cut the page short.

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// restartHandler is POST /settings/restart (17 s6.11). The form posts no fields; its body is read and ignored.
func restartHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if cfg == nil || d.Store == nil || d.Restart == nil {
			writeMessage(w, programErrorMessage())
			return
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
				Title:    "The restart was not started",
				Lines:    []string{restartBusyLine(until)},
				LinkHref: "/settings",
				LinkText: "Back to the settings",
			})
			return
		}

		hostname, err := os.Hostname()
		if err != nil {
			hostname = "localhost"
		}
		writeMessage(w, message{
			Code:  http.StatusOK,
			Title: "Restarting",
			Lines: []string{restartingLine(cfg.Dashboard.Listen, hostname)},
		})
		// The answer must be on the wire before Restart runs. A writer that cannot flush is not an error here.
		_ = http.NewResponseController(w).Flush()
		go func() {
			if err := d.Restart(); err != nil {
				log.Error("restart_failed", "err", err.Error())
			}
		}()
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
		return "A backup is running. Restart after it ends."
	}
	return fmt.Sprintf("A backup is running until about %s. Restart after it ends.", until.In(buildinfo.IST()).Format("15:04"))
}

// restartingLine is the 200 sentence of step 2: https://<listen host>:<port>/status. A listen address with
// no host, or one bound to all interfaces, names the machine instead.
func restartingLine(listen, hostname string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Sprintf("Restarting. Open https://%s/status in about 2 minutes.", listen)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = hostname
	}
	return fmt.Sprintf("Restarting. Open https://%s/status in about 2 minutes.", net.JoinHostPort(host, port))
}
