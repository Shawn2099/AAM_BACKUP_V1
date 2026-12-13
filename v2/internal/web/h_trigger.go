package web

// POST /trigger/{job} (17 s6.10): the run-now button of /status. The handler checks the job and the form
// target, then calls the runner once. The busy rule (ErrBusy) is decided inside the runner's enqueue
// transaction, so there is no separate read here.

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"aam/internal/config"
	"aam/internal/core/runner"
)

// triggerHandler is POST /trigger/{job} (17 s6.10). Any logged-in role, Admin or User, can use
// it (owner 2026-12-05); the gate is applied by routeTable.
// On success it answers 303 to the status page with done=run_now (weekly_audit: done=verify_now).
func triggerHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		job := r.PathValue("job")
		if job != "backup" && job != "weekly_audit" {
			writeMessage(w, message{
				Code:     http.StatusNotFound,
				Title:    "Page Not Found",
				Lines:    []string{"There is no page at this address."},
				LinkHref: "/status",
				LinkText: "Back To Dashboard",
			})
			return
		}
		cfg := configOf(d)
		if d.Runner == nil || cfg == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if err := r.ParseForm(); err != nil {
			writeTriggerRefused(w, "AAM Backup could not read the form. Reload the dashboard. Then try again.")
			return
		}
		target := r.PostForm.Get("target")
		if !triggerAllowed(d, cfg, job, target) {
			writeTriggerRefused(w, "The form does not match a destination of this server. Reload the dashboard. Then try again.")
			return
		}
		// The actor says which role started the run, so the history never names an Admin for a User's run.
		triggerActor := actorString(r)
		_, err := d.Runner.Enqueue(r.Context(), runner.ManualRequest{Job: job, Target: target, Actor: triggerActor})
		switch {
		case errors.Is(err, runner.ErrBusy):
			writeMessage(w, message{
				Code:     http.StatusConflict,
				Title:    "AAM Backup did not start the backup",
				Lines:    []string{triggerBusyLine(job, target), "AAM Backup did not start it again."},
				LinkHref: "/status",
				LinkText: "Back To Dashboard",
			})
		case err != nil:
			log.Error("enqueue_failed", "job", job, "target", target, "actor", triggerActor, "err", err.Error())
			writeMessage(w, programErrorMessage())
		default:
			log.Info("enqueue", "job", job, "target", target, "actor", triggerActor)
			done, action := "run_now", auditRunBackup
			if job == "weekly_audit" {
				done, action = "verify_now", auditRunVerify
			}
			audit(r.Context(), d.Store, log, actorOf(r), action, target, nil)
			redirect(w, "/status?done="+done+"&target="+url.QueryEscape(target), http.StatusSeeOther)
		}
	})
}

// triggerAllowed reports whether target is an enabled target (targetNames, the same list as /decisions)
// with a job-table row for job that is enabled for this config (17 s6.10 step 2). A missing row, an empty
// target and a target that is not configured are all refused.
func triggerAllowed(d ServerDeps, cfg *config.Config, job, target string) bool {
	if !contains(targetNames(cfg), target) || d.Jobs == nil {
		return false
	}
	return hasEnabledJob(d, cfg, job, target)
}

// writeTriggerRefused is the 400 of a run-now form that does not match the server (17 s6.10 step 2).
func writeTriggerRefused(w http.ResponseWriter, line string) {
	writeMessage(w, message{
		Code:     http.StatusBadRequest,
		Title:    "AAM Backup did not accept the run",
		Lines:    []string{line},
		LinkHref: "/status",
		LinkText: "Back To Dashboard",
	})
}

// triggerBusyLine is the first sentence of the 409 page: "A <job> for <destination> is already
// waiting or running." (17 s6.10 step 4).
func triggerBusyLine(job, target string) string {
	return fmt.Sprintf("A %s for %s is already waiting or running.", jobWord(job), destName(target))
}
