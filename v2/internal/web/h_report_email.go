package web

// POST /report-email/{kind} and GET /report-email/{kind} (P281), for every role. The email is the report job of
// the runner (weekly_report, monthly_report), asked for by hand; the schedule setting of the job does not
// matter. The status page shows what happened to the newest run of the job.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/store"
)

// reportEmailCooldown is the least time between two emails of one kind asked for by hand.
const reportEmailCooldown = 10 * time.Minute

type reportMailPage struct {
	layoutData
	Heading string
	State   string // Waiting, Sending, Sent, Not Sent, or "" when there is no request yet
	Line    string
	When    string
	By      string
}

func reportKindOf(r *http.Request) (kind, job string, ok bool) {
	kind = r.PathValue("kind")
	if kind != string(report.KindWeekly) && kind != string(report.KindMonthly) {
		return "", "", false
	}
	return kind, kind + "_report", true
}

func writeReportMailRefused(w http.ResponseWriter, code int, kind, line string) {
	writeMessage(w, message{Code: code, Title: "AAM Backup did not send the " + kind + " report",
		Lines: []string{line}, LinkHref: "/status", LinkText: "Back To Dashboard"})
}

func latestRun(r *http.Request, db *store.DB, job string) (*store.Run, error) {
	runs, err := db.ListRuns(r.Context(), store.RunFilter{Job: &job, Limit: 1})
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	return &runs[0], nil
}

func reportEmailPostHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, job, ok := reportKindOf(r)
		if !ok {
			writeReportNotFound(w)
			return
		}
		cfg := configOf(d)
		if cfg == nil || d.Store == nil || d.Runner == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if len(notify.Recipients(cfg, "reports")) == 0 {
			writeReportMailRefused(w, http.StatusUnprocessableEntity, kind,
				"There is no email address for reports. Ask the Admin to add one in Settings.")
			return
		}
		const busy = "This report is already waiting or being sent."
		last, err := latestRun(r, d.Store, job)
		if err != nil {
			log.Error("report_email", "kind", kind, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if last != nil {
			switch status.Status(last.Status) {
			case status.Queued, status.Running:
				writeReportMailRefused(w, http.StatusConflict, kind, busy)
				return
			}
			if age := now().Sub(last.EnqueuedAt); age >= 0 && age < reportEmailCooldown {
				writeReportMailRefused(w, http.StatusConflict, kind,
					"AAM Backup handled this report less than 10 minutes ago. Wait 10 minutes. Then try again.")
				return
			}
		}
		_, err = d.Runner.Enqueue(r.Context(), runner.ManualRequest{Job: job, Actor: actorString(r)})
		switch {
		case errors.Is(err, runner.ErrBusy):
			writeReportMailRefused(w, http.StatusConflict, kind, busy)
		case err != nil:
			log.Error("enqueue_failed", "job", job, "actor", actorString(r), "err", err.Error())
			writeMessage(w, programErrorMessage())
		default:
			log.Info("enqueue", "job", job, "actor", actorString(r))
			audit(r.Context(), d.Store, log, actorOf(r), auditReportEm, kind, nil)
			redirect(w, "/report-email/"+kind, http.StatusSeeOther)
		}
	})
}

// reportMailState is the words for the newest run of a report job.
func reportMailState(run store.Run, cfg *config.Config) (state, line string) {
	reason := ""
	if run.StatusReason != nil {
		reason = *run.StatusReason
	}
	switch status.Status(run.Status) {
	case status.Queued:
		if run.Trigger == "retry" {
			return "Waiting", "The last try failed. AAM Backup tries again."
		}
		return "Waiting", "AAM Backup sends the report soon."
	case status.Running:
		return "Sending", "AAM Backup makes the report and sends it now."
	case status.Success:
		if reason == report.NoteNotInstalled {
			return "Not Sent", "AAM Backup was not installed in the period of the report."
		}
		n := len(notify.Recipients(cfg, "reports"))
		if n == 1 {
			return "Sent", "Sent to 1 address."
		}
		return "Sent", "Sent to " + strconv.Itoa(n) + " addresses."
	case status.Abandoned:
		return "Not Sent", "AAM Backup stopped before it sent the report."
	}
	if run.FaultCode != nil {
		if _, ok := faults.Lookup(*run.FaultCode); ok {
			title := strings.TrimSuffix(faults.Render(*run.FaultCode, nil).Title, ".")
			return "Not Sent", title + " (" + *run.FaultCode + ")."
		}
	}
	return "Not Sent", "AAM Backup could not send the report."
}

func reportEmailPageHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, job, ok := reportKindOf(r)
		if !ok {
			writeReportNotFound(w)
			return
		}
		cfg := configOf(d)
		if cfg == nil || d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		run, err := latestRun(r, d.Store, job)
		if err != nil {
			log.Error("report_email", "kind", kind, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		heading := "Email Weekly Report"
		if kind == string(report.KindMonthly) {
			heading = "Email Monthly Report"
		}
		page := reportMailPage{layoutData: layoutFor(r.Context(), "Reports"), Heading: heading}
		if run != nil {
			page.State, page.Line = reportMailState(*run, cfg)
			page.When = formatIST(run.EnqueuedAt)
			page.By = actorName(runActor(run.DetailJSON))
			if page.State == "Waiting" || page.State == "Sending" {
				page.Refresh = "5"
			}
		}
		body, err := renderPage("reportmail", page)
		if err != nil {
			log.Error("render", "page", "reportmail", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// runActor is the actor a manual run row records, or "".
func runActor(detail string) string {
	var d struct {
		Actor string `json:"actor"`
	}
	_ = json.Unmarshal([]byte(detail), &d) // a row without detail has no actor
	return d.Actor
}
