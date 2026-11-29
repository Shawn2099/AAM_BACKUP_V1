package web

// POST /trigger/{job} (17 s6.10): the run-now button of /status. The handler checks the job and the form
// target, then calls the runner once. The busy rule (ErrBusy) is decided inside the runner's enqueue
// transaction, so there is no separate read here.

import (
	"errors"
	"fmt"
	"net/http"

	"aam/internal/config"
	"aam/internal/core/runner"
)

// triggerActor is the actor of every run the dashboard starts by hand (17 s6.10 step 3).
const triggerActor = "web:admin"

// triggerHandler is POST /trigger/{job} (17 s6.10, admin-fresh; the gate is applied by routeTable).
// On success it answers 303 to the status page with done=run_now.
func triggerHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		job := r.PathValue("job")
		if job != "backup" && job != "weekly_audit" {
			writeMessage(w, message{
				Code:     http.StatusNotFound,
				Title:    "Page not found",
				Lines:    []string{"There is no page at this address."},
				LinkHref: "/status",
				LinkText: "Go to the status page",
			})
			return
		}
		cfg := configOf(d)
		if d.Runner == nil || cfg == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if err := r.ParseForm(); err != nil {
			writeTriggerRefused(w, "The form could not be read. Reload the status page and try again.")
			return
		}
		target := r.PostForm.Get("target")
		if !triggerAllowed(d, cfg, job, target) {
			writeTriggerRefused(w, "The form does not match a backup target of this server. Reload the status page and try again.")
			return
		}
		_, err := d.Runner.Enqueue(r.Context(), runner.ManualRequest{Job: job, Target: target, Actor: triggerActor})
		switch {
		case errors.Is(err, runner.ErrBusy):
			writeMessage(w, message{
				Code:     http.StatusConflict,
				Title:    "The run was not started",
				Lines:    []string{triggerBusyLine(job, target), "It was not started again."},
				LinkHref: "/status",
				LinkText: "Back to the status page",
			})
		case err != nil:
			log.Error("enqueue_failed", "job", job, "target", target, "actor", triggerActor, "err", err.Error())
			writeMessage(w, programErrorMessage())
		default:
			log.Info("enqueue", "job", job, "target", target, "actor", triggerActor)
			redirect(w, "/status?done=run_now", http.StatusSeeOther)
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
	for _, jr := range d.Jobs() {
		if jr.Job == job && jr.Target == target {
			return jr.Enabled != nil && jr.Enabled(cfg)
		}
	}
	return false
}

// writeTriggerRefused is the 400 of a run-now form that does not match the server (17 s6.10 step 2).
func writeTriggerRefused(w http.ResponseWriter, line string) {
	writeMessage(w, message{
		Code:     http.StatusBadRequest,
		Title:    "The run was not accepted",
		Lines:    []string{line},
		LinkHref: "/status",
		LinkText: "Back to the status page",
	})
}

// triggerBusyLine is the first sentence of the 409 page: "A <job label> of <target label> is already
// waiting or running." (17 s6.10 step 4).
func triggerBusyLine(job, target string) string {
	return fmt.Sprintf("A %s of %s is already waiting or running.", jobDisplayName(job), targetDisplayName(target))
}

// jobDisplayName is the display name of a job key (03 s7.0 naming contract). Only the jobs a run-now
// button can start have a name; any other key is shown as it is.
func jobDisplayName(job string) string {
	switch job {
	case "backup":
		return "Backup"
	case "weekly_audit":
		return "Weekly Safety Audit"
	}
	return job
}

// targetDisplayName is the display name of a target key (03 s7.0 naming contract).
func targetDisplayName(target string) string {
	switch target {
	case "cloud":
		return "Cloud Backup"
	case "nas":
		return "Office NAS Backup"
	}
	return target
}
