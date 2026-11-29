package web

// GET /runs (17 s6.8) and GET /runs/{id} (17 s6.9 run detail). The list is the newest rows of all jobs,
// optionally one target. The detail reads detail_json with unknown fields ignored; a value that does not
// parse shows "details unreadable" and the rest of the page.

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
)

// RunsListLimit is the number of rows GET /runs lists (17 s6.8).
const RunsListLimit = 200

// LockedPathsCap is the number of locked paths the run detail lists (17 s6.9). PROPOSED: the spec leaves
// the value open; 20 is an owner decision (D-103).
const LockedPathsCap = 20

// runIDRe is the id shape of GET /runs/{id} (17 s6.9): no leading zero, at most 19 digits.
var runIDRe = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

// dash is shown for an empty or absent value.
const dash = "-"

// runsPage is the data of runs.html.
type runsPage struct {
	layoutData
	Filters []runsFilter
	Rows    []runRow
}

// runsFilter is one link of the target filter.
type runsFilter struct {
	Label string
	Href  string
}

// runRow is one line of the runs list (17 s6.8 columns).
type runRow struct {
	ID        int64
	Job       string
	Target    string
	FY        string
	Trigger   string
	Scheduled string
	Started   string
	Ended     string
	Status    string
	Cat       string // status category class: "cat-ok", "cat-action", ...
	Fault     string
}

// runsHandler is GET /runs (17 s6.8). An unknown target (anything but empty or an enabled target) is 400.
func runsHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if d.Store == nil || cfg == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		names := targetNames(cfg)
		var filter *string
		if t := r.URL.Query().Get("target"); t != "" {
			if !slices.Contains(names, t) {
				writeMessage(w, message{
					Code:     http.StatusBadRequest,
					Title:    "Unknown target",
					Lines:    []string{"Show all targets, or one of the targets in the configuration."},
					LinkHref: "/runs",
					LinkText: "Show all runs",
				})
				return
			}
			filter = &t
		}
		runs, err := d.Store.ListRuns(ctx, store.RunFilter{Target: filter, Limit: RunsListLimit})
		if err != nil {
			log.Error("runs", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}

		page := runsPage{layoutData: layoutData{Title: "Runs", Nav: navFor(roleOf(ctx))}}
		page.Filters = append(page.Filters, runsFilter{Label: "All targets", Href: "/runs"})
		for _, n := range names {
			page.Filters = append(page.Filters, runsFilter{Label: n, Href: targetFilterHref(n)})
		}
		for _, run := range runs {
			page.Rows = append(page.Rows, runRowOf(run))
		}
		body, err := renderPage("runs", page)
		if err != nil {
			log.Error("render", "page", "runs", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// runRowOf builds one runs-list line. The fault column is the catalogue title; a code the catalogue does
// not know is shown as it is stored.
func runRowOf(r store.Run) runRow {
	d := parseDetail(r.DetailJSON)
	catchup := r.StartedAt != nil && status.IsCatchup(r.Trigger, r.ScheduledFor, *r.StartedAt)
	row := runRow{
		ID:        r.ID,
		Job:       r.Job,
		Target:    r.Target,
		FY:        r.FY,
		Trigger:   status.TriggerLabel(r.Trigger, derefStr(r.Reason), catchup),
		Scheduled: formatIST(r.ScheduledFor),
		Started:   timePtrText(r.StartedAt),
		Ended:     timePtrText(r.EndedAt),
		Status:    runLabel(r, d),
		Cat:       "cat-" + string(status.Category(status.Status(r.Status))),
	}
	if r.FaultCode != nil && *r.FaultCode != "" {
		row.Fault = *r.FaultCode
		if f, ok := faults.Lookup(*r.FaultCode); ok {
			row.Fault = f.Title
		}
	}
	return row
}

// runPage is the data of run.html.
type runPage struct {
	layoutData
	ID          int64
	StatusLabel string
	Cat         string
	Summary     string
	Catchup     bool
	Superseded  int64 // the run that superseded this one; 0 for none
	Unreadable  bool  // detail_json does not parse
	Columns     []kv  // every column of the row (03 s3.2), in plain English
	Checks      []string
	Plan        []kv
	TopFolders  []string
	Cleanup     []kv
	Locked      []kv
	LockedPaths []string
	LockedMore  int
	Other       []kv
	Fault       *faultView
}

// kv is one label and value line of a detail list.
type kv struct {
	Label string
	Value string
}

// faultView is the fault block of the run detail: faults.Render with its four parts.
type faultView struct {
	Title string
	What  string
	Risk  string
	Steps []string
}

// runJSON is the part of detail_json the run detail shows (17 s6.9). Unknown fields are ignored.
type runJSON struct {
	Verdicts []struct {
		Guard   string `json:"guard"`
		Verdict string `json:"verdict"`
		Code    string `json:"code"`
	} `json:"verdicts"`
	Plan *struct {
		Raw            int64 `json:"raw"`
		Moves          int64 `json:"moves"`
		Real           int64 `json:"real"`
		Allowance      int64 `json:"allowance"`
		AlreadyDeleted int64 `json:"already_deleted"`
		MaxDelete      int64 `json:"max_delete"`
		DecisionCap    int64 `json:"decision_cap"`
		TopFolders     []struct {
			Path    string `json:"path"`
			Deletes int64  `json:"deletes"`
		} `json:"top_folders"`
	} `json:"plan"`
	DeletesHeld *int64   `json:"deletes_held"`
	LockedCount int64    `json:"locked_count"`
	LockedPaths []string `json:"locked_paths"`
	Verify      *struct {
		Result string `json:"result"`
	} `json:"verify"`
	Transport *struct {
		Status string `json:"status"`
	} `json:"transport"`
	Killed   *bool  `json:"killed"`
	ExitCode *int64 `json:"exit_code"`
	Shutdown *struct {
		Requested bool `json:"requested"`
	} `json:"shutdown"`
	FirstUpload *struct {
		BytesDone  int64 `json:"bytes_done"`
		BytesTotal int64 `json:"bytes_total"`
	} `json:"first_upload"`
	MissedCount  *int64 `json:"missed_count"`
	SupersededBy *int64 `json:"superseded_by"`
	Actor        string `json:"actor"`
	Clock        *struct {
		Result string `json:"result"`
	} `json:"clock"`
}

// runDetailHandler is GET /runs/{id} (17 s6.9). A malformed id, an absent row and a sub path are 404.
func runDetailHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		id, ok := parseRunID(r.PathValue("id"))
		if !ok {
			writeRunNotFound(w)
			return
		}
		run, err := d.Store.GetRun(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			writeRunNotFound(w)
			return
		}
		if err != nil {
			log.Error("run", "id", id, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		page := runPageOf(run, navFor(roleOf(ctx)))
		body, err := renderPage("run", page)
		if err != nil {
			log.Error("render", "page", "run", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// parseRunID checks the id shape of 17 s6.9 and parses it.
func parseRunID(raw string) (int64, bool) {
	if !runIDRe.MatchString(raw) {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

// writeRunNotFound is the 404 of an id that is malformed or has no row.
func writeRunNotFound(w http.ResponseWriter) {
	writeMessage(w, message{
		Code:     http.StatusNotFound,
		Title:    "Run not found",
		Lines:    []string{"There is no run with this number."},
		LinkHref: "/runs",
		LinkText: "Back to the runs list",
	})
}

// runPageOf builds the run detail. The refresh tag is 15 s only while the row is QUEUED or RUNNING (F39).
func runPageOf(run store.Run, nav []navItem) runPage {
	refresh := ""
	if st := status.Status(run.Status); st == status.Queued || st == status.Running {
		refresh = "15"
	}
	d := parseDetail(run.DetailJSON)
	dj, readable := parseRunJSON(run.DetailJSON)

	page := runPage{
		layoutData:  layoutData{Title: "Run " + strconv.FormatInt(run.ID, 10), Nav: nav, Refresh: refresh},
		ID:          run.ID,
		StatusLabel: runLabel(run, d),
		Cat:         "cat-" + string(status.Category(status.Status(run.Status))),
		Summary:     joinParts(run.Job, run.Target, run.FY),
		Catchup:     run.StartedAt != nil && status.IsCatchup(run.Trigger, run.ScheduledFor, *run.StartedAt),
		Unreadable:  !readable,
		Columns:     runColumns(run),
	}
	if readable {
		if dj.SupersededBy != nil {
			page.Superseded = *dj.SupersededBy
		}
		for _, v := range dj.Verdicts {
			line := v.Guard + ": " + v.Verdict
			if v.Code != "" {
				if f, ok := faults.Lookup(v.Code); ok {
					line += " (" + f.Title + ")"
				} else {
					line += " (" + v.Code + ")"
				}
			}
			page.Checks = append(page.Checks, line)
		}
		page.Plan, page.TopFolders = planRows(dj)
		if dj.DeletesHeld != nil {
			page.Cleanup = []kv{{"Deletes held back", strconv.FormatInt(*dj.DeletesHeld, 10)}}
		}
		if dj.LockedCount > 0 || len(dj.LockedPaths) > 0 {
			page.Locked = []kv{{"Open files", strconv.FormatInt(dj.LockedCount, 10)}}
			shown := dj.LockedPaths
			if len(shown) > LockedPathsCap {
				page.LockedMore = len(shown) - LockedPathsCap
				shown = shown[:LockedPathsCap]
			}
			page.LockedPaths = shown
		}
		page.Other = otherRows(dj)
	}
	if run.FaultCode != nil && *run.FaultCode != "" {
		if _, ok := faults.Lookup(*run.FaultCode); ok {
			// Empty vars: the fault text keeps the catalogue's generic wording (D-104).
			fr := faults.Render(*run.FaultCode, nil)
			page.Fault = &faultView{Title: fr.Title, What: fr.What, Risk: fr.Risk, Steps: fr.Steps}
		}
	}
	return page
}

// parseRunJSON reads detail_json strictly. An empty value is an empty object; anything that does not
// parse reports false.
func parseRunJSON(raw string) (runJSON, bool) {
	var dj runJSON
	if strings.TrimSpace(raw) == "" {
		return dj, true
	}
	if err := json.Unmarshal([]byte(raw), &dj); err != nil {
		return runJSON{}, false
	}
	return dj, true
}

// planRows lists the plan figures and the top folders of a COPY_ONLY or cleanup row.
func planRows(dj runJSON) ([]kv, []string) {
	if dj.Plan == nil {
		return nil, nil
	}
	p := dj.Plan
	rows := []kv{
		{"Raw count", strconv.FormatInt(p.Raw, 10)},
		{"Moves", strconv.FormatInt(p.Moves, 10)},
		{"Real deletes", strconv.FormatInt(p.Real, 10)},
		{"Allowance", strconv.FormatInt(p.Allowance, 10)},
		{"Already deleted", strconv.FormatInt(p.AlreadyDeleted, 10)},
		{"Maximum deletes", strconv.FormatInt(p.MaxDelete, 10)},
		{"Cap from a decision", strconv.FormatInt(p.DecisionCap, 10)},
	}
	var folders []string
	for _, f := range p.TopFolders {
		folders = append(folders, f.Path+": "+strconv.FormatInt(f.Deletes, 10)+" files")
	}
	return rows, folders
}

// otherRows lists the remaining detail values that are present.
func otherRows(dj runJSON) []kv {
	var rows []kv
	if dj.Verify != nil {
		rows = append(rows, kv{"Verify", orText(dj.Verify.Result)})
	}
	if dj.Transport != nil {
		rows = append(rows, kv{"Transport", orText(dj.Transport.Status)})
	}
	if dj.Killed != nil {
		rows = append(rows, kv{"Stopped by kill", yesNo(*dj.Killed)})
	}
	if dj.ExitCode != nil {
		rows = append(rows, kv{"Exit code", strconv.FormatInt(*dj.ExitCode, 10)})
	}
	if dj.Shutdown != nil {
		rows = append(rows, kv{"Shutdown requested", yesNo(dj.Shutdown.Requested)})
	}
	if dj.FirstUpload != nil {
		rows = append(rows, kv{"First upload", faults.FormatBytes(dj.FirstUpload.BytesDone) + " of " +
			faults.FormatBytes(dj.FirstUpload.BytesTotal)})
	}
	if dj.MissedCount != nil {
		rows = append(rows, kv{"Missed runs", strconv.FormatInt(*dj.MissedCount, 10)})
	}
	if dj.Actor != "" {
		rows = append(rows, kv{"Started by", dj.Actor})
	}
	if dj.Clock != nil {
		rows = append(rows, kv{"Clock check", orText(dj.Clock.Result)})
	}
	return rows
}

// runColumns lists every column of the row (03 s3.2) in plain English. The run folder is text only.
func runColumns(r store.Run) []kv {
	return []kv{
		{"Run number", strconv.FormatInt(r.ID, 10)},
		{"Job", r.Job},
		{"Target", r.Target},
		{"Financial year", orText(r.FY)},
		{"Order in the pass", strconv.Itoa(r.PassOrder)},
		{"Trigger", status.TriggerLabel(r.Trigger, derefStr(r.Reason), r.StartedAt != nil && status.IsCatchup(r.Trigger, r.ScheduledFor, *r.StartedAt))},
		{"Reason", orText(derefStr(r.Reason))},
		{"Scheduled for", formatIST(r.ScheduledFor)},
		{"Queued at", formatIST(r.EnqueuedAt)},
		{"Not before", timePtrText(r.NotBefore)},
		{"Deadline", timePtrText(r.DeadlineAt)},
		{"Status", runLabel(r, parseDetail(r.DetailJSON))},
		{"Status reason", orText(derefStr(r.StatusReason))},
		{"Phase", orText(r.Phase)},
		{"Mode", orText(derefStr(r.Mode))},
		{"Started", timePtrText(r.StartedAt)},
		{"Sync started", timePtrText(r.SyncStartedAt)},
		{"Ended", timePtrText(r.EndedAt)},
		{"Boot ID", orText(derefStr(r.BootID))},
		{"Process ID", int64PtrText(r.PID)},
		{"App version", orText(r.AppVersion)},
		{"rclone version", orText(derefStr(r.RcloneVersion))},
		{"Files copied", int64PtrText(r.FilesTransferred)},
		{"Bytes copied", bytesPtrText(r.BytesTransferred)},
		{"Files deleted", int64PtrText(r.FilesDeleted)},
		{"Planned deletes", int64PtrText(r.PlannedDeletes)},
		{"Files in the backup", int64PtrText(r.DestFiles)},
		{"Errors", int64PtrText(r.Errors)},
		{"Fault code", orText(derefStr(r.FaultCode))},
		{"Decision", int64PtrText(r.DecisionID)},
		{"Run folder", orText(derefStr(r.RunDir))},
	}
}

// formatIST renders a time as "2 Jan 2006 15:04" in IST.
func formatIST(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2 Jan 2006 15:04")
}

// timePtrText is formatIST for an optional time, "-" when absent.
func timePtrText(t *time.Time) string {
	if t == nil {
		return dash
	}
	return formatIST(*t)
}

// derefStr is the value of an optional string, "" when absent.
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// int64PtrText is an optional number, "-" when absent.
func int64PtrText(n *int64) string {
	if n == nil {
		return dash
	}
	return strconv.FormatInt(*n, 10)
}

// bytesPtrText is an optional byte count in IEC units, "-" when absent.
func bytesPtrText(n *int64) string {
	if n == nil {
		return dash
	}
	return faults.FormatBytes(*n)
}

// orText is s, or "-" when s is empty.
func orText(s string) string {
	if s == "" {
		return dash
	}
	return s
}

// yesNo is the plain word for a flag.
func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}
