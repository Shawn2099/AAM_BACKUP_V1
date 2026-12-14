package web

// GET /runs (17 s6.8) and GET /runs/{id} (17 s6.9 run detail). The list is the newest rows of all jobs,
// optionally one target. The detail reads detail_json with unknown fields ignored; a value that does not
// parse shows "details unreadable" and the rest of the page.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/rclone"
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
	Filters  []runsFilter
	Limit    int
	Full     bool // the list has Limit rows, so older backups are not shown
	Problems bool // the Problems Only filter is on
	Rows     []runRow
}

// runsFilter is one link of the target filter.
type runsFilter struct {
	Label   string
	Href    string
	Current bool
}

// runRow is one line of the runs list (docs/ui H1 columns).
type runRow struct {
	ID      int64
	When    string // started, or the planned time of a backup that did not start
	Target  string
	FY      string
	Kind    string
	Weekly  bool // a weekly check: the destination cell says so under the name
	Result  resultChip
	Problem string
}

// isProblem reports whether the result needs a look: a chip that is amber or red.
func (r runRow) isProblem() bool { return r.Result.Class == "warn" || r.Result.Class == "bad" }

// resultChip is the result word of a row and its chip class: "ok", "warn", "bad", "run" or "idle".
type resultChip struct {
	Word  string
	Class string
}

// resultOf is the web's word for a row's result (docs/ui/SCENARIOS.md s2). The words of core/status stay as
// they are for the CLI, the emails and the reports. A report or maintenance row, and a good row with a special
// reason (nothing to do, nothing to compare), keeps its core/status label: "Safe" would claim too much.
func resultOf(r store.Run, label string) resultChip {
	switch status.Status(r.Status) {
	case status.Success, status.Verified:
		reason := derefStr(r.StatusReason)
		if (r.Job != "backup" && r.Job != "weekly_audit") || (reason != "" && reason != "no_changes") {
			return resultChip{titleWords(label), "ok"}
		}
		if r.Job == "weekly_audit" {
			return resultChip{"Passed", "ok"} // a check passes; a backup is safe
		}
		return resultChip{"Safe", "ok"}
	case status.SkippedFiles:
		return resultChip{"Some Files Skipped", "warn"}
	case status.Partial:
		return resultChip{"Not Complete", "warn"}
	case status.AuditIncomplete:
		return resultChip{"Check Did Not Finish", "warn"}
	case status.CheckFailed, status.AuditFailed:
		if r.FaultCode != nil && *r.FaultCode == faults.CodeCHK02 {
			return resultChip{"Check Did Not Run", "warn"}
		}
		return resultChip{"Check Found Differences", "warn"}
	case status.Blocked:
		return resultChip{"Stopped To Protect Your Files", "bad"}
	case status.Failed:
		return resultChip{"Failed", "bad"}
	case status.Abandoned:
		return resultChip{"Not Complete", "bad"}
	case status.Missed:
		return resultChip{"Did Not Run", "bad"}
	case status.Queued:
		return resultChip{"Waiting", "idle"}
	case status.PendingBackup:
		return resultChip{"Passed, Waiting For Backup", "idle"}
	case status.Running:
		return resultChip{"Running Now", "run"}
	case status.Retired:
		return resultChip{"Closed, Backup Kept", "idle"}
	}
	return resultChip{label, "idle"}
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
					Title:    "Unknown destination",
					Lines:    []string{"Show all destinations, or one destination from the settings."},
					LinkHref: "/runs",
					LinkText: "Show All Backups",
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

		onlyProblems := r.URL.Query().Get("only") == "problems"
		page := runsPage{layoutData: layoutFor(ctx, "Backup History"), Limit: RunsListLimit,
			Full: len(runs) >= RunsListLimit, Problems: onlyProblems}
		page.Filters = append(page.Filters, runsFilter{Label: "All", Href: "/runs", Current: filter == nil && !onlyProblems})
		ordered := slices.Clone(names)
		slices.SortStableFunc(ordered, func(a, b string) int { return strings.Compare(b, a) }) // "nas" before "cloud"
		for _, n := range ordered {
			page.Filters = append(page.Filters, runsFilter{Label: destHeading(n), Href: targetFilterHref(n),
				Current: filter != nil && *filter == n && !onlyProblems})
		}
		page.Filters = append(page.Filters, runsFilter{Label: "Problems Only", Href: "/runs?only=problems", Current: onlyProblems && filter == nil})
		// The store lists by id. A missed backup is written later than its time, so order by the time shown.
		slices.SortStableFunc(runs, func(a, b store.Run) int { return shownTime(b).Compare(shownTime(a)) })
		for _, run := range runs {
			row := runRowOf(run)
			// Problems Only is a filter of the rows already loaded: no other query.
			if onlyProblems && !row.isProblem() {
				continue
			}
			page.Rows = append(page.Rows, row)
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

// shownTime is the time a backup is listed under: its start, or its planned time if it did not start.
func shownTime(r store.Run) time.Time {
	if r.StartedAt != nil {
		return *r.StartedAt
	}
	return r.ScheduledFor
}

// runRowOf builds one runs-list line. The problem column is the catalogue title (a code the catalogue does
// not know is shown as it is stored) or, without a fault, the number of skipped files.
func runRowOf(r store.Run) runRow {
	d := parseDetail(r.DetailJSON)
	when := shownTime(r)
	row := runRow{
		ID:     r.ID,
		When:   formatIST(when),
		Target: orText(destHeading(r.Target)),
		FY:     orText(r.FY),
		Kind:   titleWords(jobWord(r.Job)),
		Weekly: r.Job == "weekly_audit",
		Result: resultOf(r, runLabel(r, d)),
	}
	switch {
	case r.FaultCode != nil && *r.FaultCode != "":
		row.Problem = *r.FaultCode
		if f, ok := faults.Lookup(*r.FaultCode); ok {
			row.Problem = f.Title
		}
	case d.LockedCount == 1:
		row.Problem = "1 file skipped"
	case d.LockedCount > 1:
		row.Problem = fmt.Sprintf("%d files skipped", d.LockedCount)
	case row.Result.Class == "ok" && r.Job == "backup" && r.FilesTransferred != nil && *r.FilesTransferred > 0:
		// The same line as the dashboard row: what the good night did (W-18).
		noun := " files copied"
		if *r.FilesTransferred == 1 {
			noun = " file copied"
		}
		row.Problem = faults.FormatCount(*r.FilesTransferred) + noun
	}
	return row
}

// runPage is the data of run.html.
type runPage struct {
	layoutData
	ID          int64
	Heading     string // "Backup on 11 Dec 2026 20:00"
	Result      resultChip
	StatusText  string // the full core/status label, when a result that is not good says more than the chip
	Subtitle    string // destination, FY folder and, for a job that is not a backup, the kind
	Cards       []kv   // the fact cards: started, ended, copied, daily check
	NoSnapshot  bool   // detail.without_snapshot
	Catchup     bool
	Superseded  int64 // the run that superseded this one; 0 for none
	Unreadable  bool  // detail_json does not parse
	Columns     []kv  // every column of the row (03 s3.2), in plain English
	Checks      []string
	Plan        []kv
	TopFolders  []string
	Locked      []kv
	LockedPaths []string
	LockedMore  int
	LockedCount int64 // the number in the heading of the list of skipped files
	Audit       []kv     // the weekly_audit verdict and counts (detail.audit)
	AuditFiles  []string // the first AuditFilesCap differences of the run's diff.txt
	AuditMore   int      // differences not listed
	AuditNote   string   // where the full list is, or why it cannot be shown
	Other       []kv
	Fault       *faultView
	Help        *faultView // text written for the page: Some Files Skipped, Check Found Differences
	Admin       bool       // the reader is the Admin: the For Support part shows
	RunNow      string     // the destination of the Run Backup Now button of a failed backup, or ""
	RunNowName  string     // its name for the line under the button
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
	Note  string // a plain line after the steps (no step number)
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
	Deletions *struct {
		Folders []struct {
			Folder string `json:"Folder"`
			Files  int64  `json:"Files"`
		} `json:"folders"`
	} `json:"deletions"`
	LockedCount int64    `json:"locked_count"`
	LockedPaths []string `json:"locked_paths"`
	Verify      *struct {
		Result string `json:"result"`
		// The daily check as the runner writes it (verify.DailyVerdict).
		Pass      *bool  `json:"Pass"`
		Reason    string `json:"Reason"`
		DiffTotal int    `json:"DiffTotal"`
		Skipped   string `json:"skipped"`
	} `json:"verify"`
	WithoutSnapshot bool `json:"without_snapshot"`
	Transport       *struct {
		Status string `json:"status"`
	} `json:"transport"`
	Killed   *killedField `json:"killed"`
	ExitCode *int64       `json:"exit_code"`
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
	Audit *auditJSON `json:"audit"`
}

// auditJSON is detail.audit of a weekly_audit row (03 s3.6, core/audit): the verdict and its counts, or not_run
// for a check the clock gate refused.
type auditJSON struct {
	Verdict     string `json:"verdict"`
	Differences int64  `json:"differences"`
	Pending     int64  `json:"pending"`
	OneWay      bool   `json:"one_way"`
	Note        string `json:"note"`
	NotRun      string `json:"not_run"`
}

// killedField is detail.killed: the kill reason ("stall", "wall", "deadline", "stop"; 03 s3.6), "" when the step
// was not killed. Every writer writes a string; rows written before UI-H2 by core/audit carry "killed":"", and
// older test rows a bool, so the reader takes both (a bool true reads as an unnamed kill).
type killedField struct {
	Reason string
	Killed bool
}

func (k *killedField) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*k = killedField{Reason: s, Killed: s != ""}
		return nil
	}
	var v bool
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*k = killedField{Killed: v}
	return nil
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
		facts := runFactsFor{role: roleOf(ctx), cfg: configOf(d)}
		facts.canRun = func(target string) bool {
			return facts.cfg != nil && triggerAllowed(d, facts.cfg, "backup", target)
		}
		if run.Target != "" {
			if facts.runs, err = d.Store.ListRuns(ctx, store.RunFilter{Target: &run.Target, Limit: RunsListLimit}); err != nil {
				log.Error("run", "id", id, "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
		}
		page := runPageOf(run, facts)
		who := layoutFor(ctx, "")
		page.Who, page.Role = who.Who, who.Role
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
		Title:    "Backup Not Found",
		Lines:    []string{"There is no backup with this number."},
		LinkHref: "/runs",
		LinkText: "Back To Backup History",
	})
}

// runFactsFor is what the run page knows besides its own row: the reader's role and, for the names in a fault
// text, the settings and the newest runs of the destination.
type runFactsFor struct {
	role string
	cfg  *config.Config
	runs []store.Run
	// canRun says whether the destination has a backup that the trigger route accepts. nil means no.
	canRun func(target string) bool
}

// runPageOf builds the run detail. The refresh tag is 15 s only while the row is QUEUED or RUNNING (F39).
func runPageOf(run store.Run, facts runFactsFor) runPage {
	refresh := ""
	if st := status.Status(run.Status); st == status.Queued || st == status.Running {
		refresh = "15"
	}
	d := parseDetail(run.DetailJSON)
	dj, readable := parseRunJSON(run.DetailJSON)

	page := runPage{
		layoutData: layoutData{Title: "Backup " + strconv.FormatInt(run.ID, 10), Nav: navFor(facts.role), Refresh: refresh},
		ID:         run.ID,
		Heading:    runHeading(run),
		Result:     resultOf(run, runLabel(run, d)),
		Subtitle:   runSubtitle(run),
		Cards:      runCards(run, dj),
		Catchup:    run.StartedAt != nil && status.IsCatchup(run.Trigger, run.ScheduledFor, *run.StartedAt),
		Unreadable: !readable,
		Columns:    runColumns(run),
		Admin:      facts.role == roleAdmin,
	}
	if label := runLabel(run, d); page.Result.Class != "ok" && label != page.Result.Word {
		page.StatusText = fullStop(label)
	}
	if readable {
		page.NoSnapshot = dj.WithoutSnapshot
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
		if dj.Deletions != nil {
			for _, fc := range dj.Deletions.Folders {
				name := fc.Folder
				if name == "" {
					name = "(top folder)"
				}
				page.TopFolders = append(page.TopFolders, name+": "+strconv.FormatInt(fc.Files, 10)+" files")
			}
		}
		if dj.LockedCount > 0 || len(dj.LockedPaths) > 0 {
			page.Locked = []kv{{"Number Of Files", strconv.FormatInt(dj.LockedCount, 10)}}
			page.LockedCount = dj.LockedCount
			shown := dj.LockedPaths
			if len(shown) > LockedPathsCap {
				page.LockedMore = len(shown) - LockedPathsCap
				shown = shown[:LockedPathsCap]
			}
			page.LockedPaths = shown
		}
		page.Other = otherRows(dj)
		if dj.Audit != nil {
			page.Audit, page.AuditFiles, page.AuditMore, page.AuditNote = auditRows(*dj.Audit, derefStr(run.RunDir))
		}
	}
	if run.FaultCode != nil && *run.FaultCode != "" {
		if _, ok := faults.Lookup(*run.FaultCode); ok {
			vars := notify.RunVars(run, *run.FaultCode, facts.cfg)
			notify.FillVars(vars, *run.FaultCode, facts.cfg, run.Target, run.FY, facts.runs)
			fr := faults.RenderFor(*run.FaultCode, vars, faults.SurfaceWeb)
			page.Fault = &faultView{Title: fr.Title, What: textForRole(facts.role, capFirst(fr.What)), Risk: capFirst(fr.Risk),
				Steps: stepsForRole(facts.role, fr.Steps)}
		}
	}
	if page.Fault == nil {
		page.Help = helpFor(run, dj, readable)
	}
	// A failed backup gets Run Backup Now (the existing POST /trigger/backup).
	if run.Job == "backup" && run.Target != "" && facts.canRun != nil && facts.canRun(run.Target) {
		switch status.Status(run.Status) {
		case status.Failed, status.Abandoned, status.Missed:
			page.RunNow, page.RunNowName = run.Target, destName(run.Target)
		}
	}
	// A run that the clock gate holds stays queued: say why, not only that it waits.
	if run.Status == string(status.Queued) && readable && dj.Clock != nil && dj.Clock.Result == "SKEWED" {
		fr := faults.RenderFor(faults.CodeCLK03, nil, faults.SurfaceWeb)
		page.Result = resultChip{"Paused", "warn"}
		page.StatusText = "Backups are paused because the clock of the main server is wrong. This backup waits."
		page.Fault = &faultView{Title: fr.Title, What: capFirst(fr.What), Risk: capFirst(fr.Risk), Steps: fr.Steps}
	}
	return page
}

// helpFor is the text of a result that the fault catalogue has no entry for. It is written for the reader and
// needs no fault code: a backup with skipped files and a check that found differences.
func helpFor(run store.Run, dj runJSON, readable bool) *faultView {
	switch status.Status(run.Status) {
	case status.SkippedFiles:
		return &faultView{
			Title: "Some Files Were Skipped",
			What:  "AAM Backup could not read these files, often because a program had them open.",
			Risk:  "All other files are safe in the backup. The skipped files are not up to date in the backup yet.",
			Steps: []string{"Close the program that has these files open before you leave the office."},
			Note:  "AAM Backup copies them in the next backup. After 3 nights it sends an email.",
		}
	case status.CheckFailed, status.AuditFailed:
		n := int64(0)
		if readable {
			if dj.Verify != nil {
				n = int64(dj.Verify.DiffTotal)
			}
			if dj.Audit != nil && dj.Audit.Differences > n {
				n = dj.Audit.Differences
			}
		}
		what := "After the copy, AAM Backup compared the backup with the files on the main server. Some files are different."
		switch {
		case n == 1:
			what = "After the copy, AAM Backup compared the backup with the files on the main server. 1 file is different."
		case n > 1:
			what = fmt.Sprintf("After the copy, AAM Backup compared the backup with the files on the main server. %d files are different.", n)
		}
		title := "What The Daily Check Found"
		if status.Status(run.Status) == status.AuditFailed {
			title = "What The Weekly Check Found"
		}
		return &faultView{
			Title: title,
			What:  what,
			Risk:  "These files can be wrong in the backup. The other files that this backup copied are correct.",
			Steps: []string{
				"Do nothing. The next weekly check compares every file and copies the different files again.",
				"If the next daily check also shows differences, contact support.",
			},
		}
	}
	return nil
}

// runHeading says what ran and when: "Backup on 11 Dec 2026 20:00".
func runHeading(r store.Run) string {
	what := "Backup"
	if r.Job != "backup" {
		what = titleWords(jobWord(r.Job))
	}
	at := r.ScheduledFor
	if r.StartedAt != nil {
		at = *r.StartedAt
	}
	return what + " on " + formatIST(at)
}

// runSubtitle is "The NAS · FY26-27". The heading already names the kind of a row that is not a backup.
func runSubtitle(r store.Run) string {
	var parts []string
	if r.Target != "" {
		parts = append(parts, destHeading(r.Target))
	}
	if r.FY != "" {
		parts = append(parts, r.FY)
	}
	return strings.Join(parts, " · ")
}

// runCards lists the fact cards that have a value. An absent value gets no card.
func runCards(r store.Run, dj runJSON) []kv {
	var cards []kv
	if r.StartedAt != nil {
		cards = append(cards, kv{"Started", formatIST(*r.StartedAt)})
	} else {
		cards = append(cards, kv{"Planned For", formatIST(r.ScheduledFor)})
	}
	if r.EndedAt != nil {
		v := formatIST(*r.EndedAt)
		if r.StartedAt != nil && r.EndedAt.Sub(*r.StartedAt) >= time.Minute {
			v += " · Took " + tookText(r.EndedAt.Sub(*r.StartedAt))
		}
		cards = append(cards, kv{"Ended", v})
	}
	if r.FilesTransferred != nil {
		v := strconv.FormatInt(*r.FilesTransferred, 10)
		if r.BytesTransferred != nil {
			v += " · " + faults.FormatBytes(*r.BytesTransferred)
		}
		cards = append(cards, kv{"Files Copied", v})
		if r.Job == "backup" && r.FilesDeleted != nil {
			cards = append(cards, kv{"Files Deleted", strconv.FormatInt(*r.FilesDeleted, 10)})
		}
	}
	if c := dailyCheckText(dj); c != "" {
		cards = append(cards, kv{"Daily Check", c})
	}
	return cards
}

// tookText is a duration of one minute or more: "7 min" or "1 h 59 min".
func tookText(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// dailyCheckText is the daily check of detail.verify in words, "" when the row records none.
func dailyCheckText(dj runJSON) string {
	v := dj.Verify
	switch {
	case v == nil || v.Pass == nil:
		return ""
	case !*v.Pass && v.Reason == "differences":
		return "Some files are different."
	case !*v.Pass:
		return "AAM Backup could not check the files."
	case v.Skipped != "":
		return "No files to check."
	case v.DiffTotal > 0:
		return "The check passed."
	}
	return "All files are the same."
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
		{"Changes found (all)", strconv.FormatInt(p.Raw, 10)},
		{"Moved files", strconv.FormatInt(p.Moves, 10)},
		{"Files to delete", strconv.FormatInt(p.Real, 10)},
		{"Deletions that AAM Backup allows", strconv.FormatInt(p.Allowance, 10)},
		{"Already deleted", strconv.FormatInt(p.AlreadyDeleted, 10)},
		{"Most deletions allowed", strconv.FormatInt(p.MaxDelete, 10)},
		{"Limit from your decision", strconv.FormatInt(p.DecisionCap, 10)},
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
	if dj.Verify != nil && dj.Verify.Pass == nil {
		rows = append(rows, kv{"Check Of The Copy", orText(dj.Verify.Result)})
	}
	if dj.Transport != nil {
		rows = append(rows, kv{"Network", orText(dj.Transport.Status)})
	}
	if dj.Killed != nil {
		v := yesNo(dj.Killed.Killed)
		if dj.Killed.Reason != "" {
			v += " (" + dj.Killed.Reason + ")"
		}
		rows = append(rows, kv{"Stopped By Force", v})
	}
	if dj.ExitCode != nil {
		rows = append(rows, kv{"Exit Code", strconv.FormatInt(*dj.ExitCode, 10)})
	}
	if dj.Shutdown != nil {
		rows = append(rows, kv{"Turn-Off Requested", yesNo(dj.Shutdown.Requested)})
	}
	if dj.FirstUpload != nil {
		rows = append(rows, kv{"First Copy", faults.FormatBytes(dj.FirstUpload.BytesDone) + " of " +
			faults.FormatBytes(dj.FirstUpload.BytesTotal)})
	}
	if dj.MissedCount != nil {
		rows = append(rows, kv{"Missed Backups", strconv.FormatInt(*dj.MissedCount, 10)})
	}
	if dj.Actor != "" {
		rows = append(rows, kv{"Started By", actorName(dj.Actor)})
	}
	if dj.Clock != nil {
		rows = append(rows, kv{"Clock Check", orText(dj.Clock.Result)})
	}
	return rows
}

// AuditFilesCap is the number of differing files the run detail lists from the audit's diff.txt, like
// LockedPathsCap for open files.
const AuditFilesCap = LockedPathsCap

// auditRows is the safety audit block of a weekly_audit row: the verdict and counts of detail.audit and, when
// files differ, the first AuditFilesCap of them read from diff.txt in the run folder (AAM-AUD-01 tells the owner
// the list is on the dashboard). A run folder removed by the 90-day purge, or a diff.txt that cannot be read, is
// a plain line, not an error.
func auditRows(a auditJSON, runDir string) (rows []kv, files []string, more int, note string) {
	if a.NotRun != "" {
		rows = append(rows, kv{"Not Run", orText(a.Note)})
		return rows, nil, 0, ""
	}
	rows = append(rows,
		kv{"Result", orText(a.Verdict)},
		kv{"Files That Are Different", strconv.FormatInt(a.Differences, 10)},
		kv{"Of These, Changed After The Last Backup", strconv.FormatInt(a.Pending, 10)},
		kv{"Compared Both Ways", yesNo(!a.OneWay)},
	)
	if a.Note != "" {
		rows = append(rows, kv{"Note", a.Note})
	}
	if a.Differences <= 0 {
		return rows, nil, 0, ""
	}
	if runDir == "" {
		return rows, nil, 0, "The list of files is not available. This backup has no log folder."
	}
	path := filepath.Join(runDir, "diff.txt")
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rows, nil, 0, "The list of files is not on the main server now. AAM Backup keeps log folders for 90 days."
		}
		return rows, nil, 0, "AAM Backup could not read the list of files: " + path
	}
	defer func() { _ = f.Close() }()
	first, total, err := rclone.FirstDifferences(f, AuditFilesCap)
	if err != nil {
		return rows, nil, 0, "AAM Backup could not read the list of files: " + path
	}
	for _, e := range first {
		files = append(files, e.Path+" ("+diffSymText(e.Sym)+")")
	}
	return rows, files, total - len(first), "Full list: " + path
}

// diffSymText is the plain meaning of an rclone --combined symbol for the owner.
func diffSymText(sym byte) string {
	switch sym {
	case '+':
		return "missing in the backup"
	case '-':
		return "only in the backup"
	case '*':
		return "different in the backup"
	case '!':
		return "could not be read"
	}
	return string(sym)
}

// runColumns lists every column of the row (03 s3.2) in plain English. The run folder is text only.
func runColumns(r store.Run) []kv {
	return []kv{
		{"Backup number", strconv.FormatInt(r.ID, 10)},
		{"Job", capFirst(jobWord(r.Job))},
		{"Destination", destShort(r.Target)},
		{"Financial Year", orText(r.FY)},
		{"Order in the group", strconv.Itoa(r.PassOrder)},
		{"Trigger", status.TriggerLabel(r.Trigger, derefStr(r.Reason), r.StartedAt != nil && status.IsCatchup(r.Trigger, r.ScheduledFor, *r.StartedAt))},
		{"Reason", orText(derefStr(r.Reason))},
		{"Scheduled For", formatIST(r.ScheduledFor)},
		{"Waiting Since", formatIST(r.EnqueuedAt)},
		{"Earliest Start", timePtrText(r.NotBefore)},
		{"Time Limit Ends", timePtrText(r.DeadlineAt)},
		{"Status", runLabel(r, parseDetail(r.DetailJSON))},
		{"Status Reason", orText(derefStr(r.StatusReason))},
		{"Phase", orText(r.Phase)},
		{"Mode", orText(derefStr(r.Mode))},
		{"Started", timePtrText(r.StartedAt)},
		{"Copy Started", timePtrText(r.SyncStartedAt)},
		{"Ended", timePtrText(r.EndedAt)},
		{"Boot ID", orText(derefStr(r.BootID))},
		{"Process ID", int64PtrText(r.PID)},
		{"AAM Backup Version", orText(r.AppVersion)},
		{"rclone version", orText(derefStr(r.RcloneVersion))},
		{"Files Copied", int64PtrText(r.FilesTransferred)},
		{"Bytes Copied", bytesPtrText(r.BytesTransferred)},
		{"Files Deleted", int64PtrText(r.FilesDeleted)},
		{"Planned Deletions", int64PtrText(r.PlannedDeletes)},
		{"Files In The Backup", int64PtrText(r.DestFiles)},
		{"Errors", int64PtrText(r.Errors)},
		{"Fault Code", orText(derefStr(r.FaultCode))},
		{"Decision", int64PtrText(r.DecisionID)},
		{"Log Folder", orText(derefStr(r.RunDir))},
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
