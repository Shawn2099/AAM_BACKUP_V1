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
	Kind    string // "Weekly" or "Monthly"
	Chip    resultChip
	Admin   bool
	Waiting bool   // the page refreshes itself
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

// reportReady is the one rule of the report buttons (W9): a report exists for a complete week or month. The
// dashboard uses it for the Email and the Download button, and POST /report-email/{kind} uses it too.
func reportReady(kind string, now, installedAt time.Time) bool {
	weekly, monthly := completedReportPeriods(now, installedAt)
	if kind == string(report.KindMonthly) {
		return len(monthly) > 0
	}
	return len(weekly) > 0
}

// reportNotReadyText is the line shown for both report buttons of a kind before the first complete period.
func reportNotReadyText(kind string) string {
	if kind == string(report.KindMonthly) {
		return "You can get this report after the first complete month."
	}
	return "You can get this report after the first complete week."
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
		// W9: the email follows the same rule as the download. A report for a complete week or month must exist.
		raw, _, err := d.Store.GetSetting(r.Context(), store.KeyInstalledAt)
		if err != nil {
			log.Error("report_email", "kind", kind, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if !reportReady(kind, now(), parseInstalledAt(raw)) {
			writeReportMailRefused(w, http.StatusUnprocessableEntity, kind, reportNotReadyText(kind))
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
		made, err := d.Runner.Enqueue(r.Context(), runner.ManualRequest{Job: job, Actor: actorString(r)})
		switch {
		case errors.Is(err, runner.ErrBusy):
			writeReportMailRefused(w, http.StatusConflict, kind, busy)
		case err != nil:
			log.Error("enqueue_failed", "job", job, "actor", actorString(r), "err", err.Error())
			writeMessage(w, programErrorMessage())
		default:
			log.Info("enqueue", "job", job, "actor", actorString(r))
			audit(r.Context(), d.Store, log, actorOf(r), auditReportEm, kind, nil)
			to := "/report-email/" + kind
			if len(made) > 0 && len(made[0].RowIDs) > 0 {
				to += "?run=" + strconv.FormatInt(made[0].RowIDs[0], 10)
			}
			redirect(w, to, http.StatusSeeOther)
		}
	})
}

// requestedRun is the run that ?run= names (the one the person asked for), or the run that replaced it after a
// failed try. Without a usable number it is the newest run of the job.
func requestedRun(r *http.Request, db *store.DB, job string) (*store.Run, error) {
	id, ok := parseRunID(r.URL.Query().Get("run"))
	if !ok {
		return latestRun(r, db, job)
	}
	var found *store.Run
	for range 10 {
		run, err := db.GetRun(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && run.Job != job) {
			break
		}
		if err != nil {
			return nil, err
		}
		found = &run
		var d struct {
			Next int64 `json:"superseded_by"`
		}
		_ = json.Unmarshal([]byte(run.DetailJSON), &d)
		if d.Next == 0 {
			break
		}
		id = d.Next
	}
	if found == nil {
		return latestRun(r, db, job)
	}
	return found, nil
}

// reportMailState is the words for the newest run of a report job.
func reportMailState(run store.Run) (state, line string) {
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
		var d struct {
			N int `json:"report_recipients"`
		}
		_ = json.Unmarshal([]byte(run.DetailJSON), &d)
		n := d.N
		if n <= 0 {
			return "Sent", "AAM Backup sent the report."
		}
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

// reportMailChip is the chip of a report state: colour, icon and word (the chip template picks the icon).
func reportMailChip(state string) resultChip {
	switch state {
	case "Sending":
		return resultChip{state, "run"}
	case "Sent":
		return resultChip{state, "ok"}
	case "Not Sent":
		return resultChip{state, "bad"}
	}
	return resultChip{state, "idle"}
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
		run, err := requestedRun(r, d.Store, job)
		if err != nil {
			log.Error("report_email", "kind", kind, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		word := "Weekly"
		if kind == string(report.KindMonthly) {
			word = "Monthly"
		}
		page := reportMailPage{layoutData: layoutFor(r.Context(), "Reports"), Heading: word + " Report Email", Kind: word,
			Admin: roleOf(r.Context()) == roleAdmin}
		if run != nil {
			page.State, page.Line = reportMailState(*run)
			page.When = formatIST(run.EnqueuedAt)
			page.By = actorName(runActor(run.DetailJSON))
			page.Chip = reportMailChip(page.State)
			if page.State == "Waiting" || page.State == "Sending" {
				page.Refresh = "10"
				page.Waiting = true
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
