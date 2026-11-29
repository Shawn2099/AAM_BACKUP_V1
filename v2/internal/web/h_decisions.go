package web

// GET /decisions and POST /decisions (17 s6.9, s6.9.1). The page shows the open prompts of s6.7.3 and the
// decisions of the last 30 days. The POST parses the form, applies the web-only rules of s6.9 step 2 and
// the incident and state checks of D-115..D-117, previews with PrepareDecision, then applies through
// runner.ApplyDecision. Every precondition of a decision is still checked by the runner.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/runner"
	"aam/internal/store"
)

// DecisionHistoryDays is the window of the decision history on GET /decisions (17 s6.9).
const DecisionHistoryDays = 30

// decisionWebActor is created_by of every decision the dashboard writes (17 s6.9 step 1).
const decisionWebActor = "web:admin"

// decisionApplier is the part of the runner the POST handler uses (17 s6.9 step 4). runner.Runner has it,
// and so does the test wrapper of ServerDeps.Runner.
type decisionApplier interface {
	ApplyDecision(ctx context.Context, q runner.DecisionRequest) (runner.ApplyResult, error)
}

// decisionsPage is the data of decisions.html.
type decisionsPage struct {
	layoutData
	Admin   bool // admin session: the buttons need no password hint
	Prompts []promptView
	History []decisionRow
}

// decisionRow is one line of the decision history (kind, target, fy, created_by, created_at, state).
type decisionRow struct {
	Kind      string
	Target    string
	FY        string
	CreatedBy string
	CreatedAt string
	State     string
}

// decisionsPageHandler is GET /decisions (17 s6.9). A viewer page with no refresh tag.
func decisionsPageHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if d.Store == nil || cfg == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		page, err := decisionsPageFor(ctx, d, cfg, now(), log, roleOf(ctx))
		if err != nil {
			log.Error("decisions", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		body, err := renderPage("decisions", page)
		if err != nil {
			log.Error("render", "page", "decisions", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// decisionsPageFor loads the snapshot the status page uses (same prompts, same FY write) and the history.
func decisionsPageFor(ctx context.Context, d ServerDeps, cfg *config.Config, now time.Time, log *slog.Logger, role string) (decisionsPage, error) {
	notes, err := persistPrevFY(ctx, d.Store, cfg, now)
	if err != nil {
		return decisionsPage{}, err
	}
	for _, n := range notes {
		log.Warn("fy_state_problem", "target", n.target, "fy", n.fy, "problem", n.text)
	}
	snap, err := promptSnapshot(ctx, d, cfg, now)
	if err != nil {
		return decisionsPage{}, err
	}
	hist, err := d.Store.ListDecisionsSince(ctx, now.Add(-DecisionHistoryDays*24*time.Hour))
	if err != nil {
		return decisionsPage{}, err
	}
	page := decisionsPage{
		layoutData: layoutData{Title: "Decisions", Nav: navFor(role)},
		Admin:      role == roleAdmin,
		Prompts:    promptViews(BuildPrompts(snap)),
	}
	for _, h := range hist {
		page.History = append(page.History, decisionRow{
			Kind:      h.Kind,
			Target:    h.Target,
			FY:        orDash(h.FY),
			CreatedBy: h.CreatedBy,
			CreatedAt: formatIST(h.CreatedAt),
			State:     h.State,
		})
	}
	return page, nil
}

// promptSnapshot reads what the open prompts are built from (17 s6.7.3): the settings, the open incidents,
// the newest rows of every job, the OPEN decisions and the files deleted under each allowance. It writes
// nothing. The caller runs persistPrevFY first when the FY state must be current.
func promptSnapshot(ctx context.Context, d ServerDeps, cfg *config.Config, now time.Time) (PromptInput, error) {
	settings, err := d.Store.SettingsWithPrefix(ctx, "")
	if err != nil {
		return PromptInput{}, err
	}
	incs, err := d.Store.OpenIncidents(ctx, nil)
	if err != nil {
		return PromptInput{}, err
	}
	decs, err := d.Store.ListOpenDecisions(ctx)
	if err != nil {
		return PromptInput{}, err
	}
	deleted := make(map[int64]int64)
	for _, dec := range decs {
		if dec.Kind != runner.KindAllowDeletes {
			continue
		}
		n, err := d.Store.DeletedUnderDecision(ctx, dec.ID)
		if err != nil {
			return PromptInput{}, err
		}
		deleted[dec.ID] = n
	}
	runs, err := statusRuns(ctx, d, cfg, now)
	if err != nil {
		return PromptInput{}, err
	}
	sources := make(map[string]string)
	for _, t := range targetNames(cfg) {
		sources[t] = cfg.Source.Path
	}
	return PromptInput{
		Now: now, Settings: settings, Incidents: incs, Runs: runs, Decisions: decs,
		DeletedUnder: deleted, SourcePaths: sources,
	}, nil
}

// decisionForm is the parsed POST form of one decision button (17 s6.9 step 1).
type decisionForm struct {
	Kind      string
	Target    string
	FY        string
	FromRunID int64
	RunNow    bool
}

// decisionKinds are the four kinds a form may name (03 s3.3).
var decisionKinds = []string{
	runner.KindAllowDeletes, runner.KindAdoptTarget, runner.KindRetireFolder, runner.KindExtendFinal,
}

// parseDecisionForm reads the five fields of the form. Anything outside the form grammar is ErrBadRequest:
// a kind or target that is not known, an fy that does not parse or is given for whole_drive, a from_run_id
// that is not "" or a positive integer, and a run_now that is not "", "false" or "true".
func parseDecisionForm(v url.Values, cfg *config.Config) (decisionForm, error) {
	var f decisionForm
	f.Kind = v.Get("kind")
	if !contains(decisionKinds, f.Kind) {
		return f, fmt.Errorf("%w: unknown kind %q", runner.ErrBadRequest, f.Kind)
	}
	f.Target = v.Get("target")
	if !contains(targetNames(cfg), f.Target) {
		return f, fmt.Errorf("%w: unknown target %q", runner.ErrBadRequest, f.Target)
	}
	f.FY = v.Get("fy")
	if f.FY != "" {
		// D-119 (WEB-526): whole_drive has no FY, so any fy value is refused before PrepareDecision.
		if cfg.Source.Mode == fy.ModeWholeDrive {
			return f, fmt.Errorf("%w: whole_drive has no fy", runner.ErrBadRequest)
		}
		if _, err := fy.Parse(f.FY); err != nil {
			return f, fmt.Errorf("%w: %v", runner.ErrBadRequest, err)
		}
	}
	if s := v.Get("from_run_id"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			return f, fmt.Errorf("%w: from_run_id %q", runner.ErrBadRequest, s)
		}
		f.FromRunID = n
	}
	switch v.Get("run_now") {
	case "", "false":
	case "true":
		f.RunNow = true
	default:
		return f, fmt.Errorf("%w: run_now %q", runner.ErrBadRequest, v.Get("run_now"))
	}
	return f, nil
}

// decisionRequest applies the web-only rules of 17 s6.9 step 2 and the incident and state checks of
// D-115..D-117, and returns the request for PrepareDecision and runner.ApplyDecision. A refused rule is
// ErrBadRequest (400), ErrNotAllowed (422) or ErrStale (409). Store read errors are returned as they are.
func decisionRequest(ctx context.Context, db *store.DB, cfg *config.Config, f decisionForm, now time.Time) (runner.DecisionRequest, error) {
	req := runner.DecisionRequest{
		Kind: f.Kind, Target: f.Target, FY: f.FY, FromRunID: f.FromRunID, RunNow: f.RunNow, Actor: decisionWebActor,
	}
	switch f.Kind {
	case runner.KindAllowDeletes:
		if f.FromRunID == 0 {
			return req, fmt.Errorf("%w: allow_deletes needs the row the prompt showed", runner.ErrBadRequest)
		}
		if req.FY == "" && cfg.Source.Mode != fy.ModeWholeDrive {
			req.FY = fy.Of(now).Name()
		}
		// D-116 (WEB-504): the copy_only incident must still be open.
		open, err := openIncidentOf(ctx, db, f.Target, req.FY, "copy_only", "")
		if err != nil {
			return req, err
		}
		if !open {
			return req, fmt.Errorf("%w: no open copy_only incident for %s %s", runner.ErrStale, f.Target, req.FY)
		}

	case runner.KindAdoptTarget:
		if f.FY != "" {
			return req, fmt.Errorf("%w: adopt_target takes no fy", runner.ErrBadRequest)
		}
		if f.FromRunID == 0 {
			return req, fmt.Errorf("%w: adopt_target needs the row the prompt showed", runner.ErrBadRequest)
		}

	case runner.KindRetireFolder:
		if err := runner.CheckPrevFY(f.FY, now); err != nil {
			return req, err
		}
		held, err := fyHeld(ctx, db, f.Target, f.FY)
		if err != nil {
			return req, err
		}
		// D-115: a held FY is retired on its deadline (P5, from_run_id 0). Otherwise an open G1 block is
		// the P4 path and needs the row the prompt showed. Any other case goes on to runner.ApplyDecision.
		if held {
			if f.FromRunID != 0 {
				return req, fmt.Errorf("%w: from_run_id must be empty for a held FY", runner.ErrBadRequest)
			}
		} else {
			g1, err := openIncidentOf(ctx, db, f.Target, f.FY, "blocked", "G1")
			if err != nil {
				return req, err
			}
			if g1 && f.FromRunID == 0 {
				return req, fmt.Errorf("%w: retire of this folder needs the G1 row the prompt showed", runner.ErrBadRequest)
			}
		}

	case runner.KindExtendFinal:
		if err := runner.CheckPrevFY(f.FY, now); err != nil {
			return req, err
		}
		if f.FromRunID != 0 {
			return req, fmt.Errorf("%w: extend_final takes no from_run_id", runner.ErrBadRequest)
		}
		// D-117 (WEB-523): only a held FY, or one with an open retired_changed incident (H18), can be extended.
		held, err := fyHeld(ctx, db, f.Target, f.FY)
		if err != nil {
			return req, err
		}
		if !held {
			changed, err := openIncidentOf(ctx, db, f.Target, f.FY, "retired_changed", "")
			if err != nil {
				return req, err
			}
			if !changed {
				return req, fmt.Errorf("%w: %s %s is not held and has no open incident", runner.ErrStale, f.Target, f.FY)
			}
		}
	}
	return req, nil
}

// openIncidentOf reports whether an open incident of class (and guard, "" = any) exists for (target, fyName).
func openIncidentOf(ctx context.Context, db *store.DB, target, fyName, class, guard string) (bool, error) {
	incs, err := db.OpenIncidents(ctx, &target)
	if err != nil {
		return false, err
	}
	for _, inc := range incs {
		if inc.Class != class || inc.FY != fyName {
			continue
		}
		if guard != "" && (inc.Guard == nil || *inc.Guard != guard) {
			continue
		}
		return true, nil
	}
	return false, nil
}

// fyHeld reports whether fy_state of (target, fyName) is held (17 s6.7.3 P5).
func fyHeld(ctx context.Context, db *store.DB, target, fyName string) (bool, error) {
	v, _, err := db.GetSetting(ctx, store.KeyFYState(target, fyName))
	if err != nil {
		return false, err
	}
	return v == string(fy.StateHeld), nil
}

// decisionsPostHandler is POST /decisions (17 s6.9, admin-fresh). On success it answers 303 to the status
// page with the done value of the decision.
func decisionsPostHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		applier, ok := d.Runner.(decisionApplier)
		if d.Store == nil || cfg == nil || !ok {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		if err := r.ParseForm(); err != nil {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "The decision was not accepted",
				Lines:    []string{"The form could not be read. Reload the status page and try again."},
				LinkHref: "/status",
				LinkText: "Back to the status page",
			})
			return
		}
		form, err := parseDecisionForm(r.PostForm, cfg)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		clock := now()
		req, err := decisionRequest(ctx, d.Store, cfg, form, clock)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		if _, err := PrepareDecision(ctx, Deps{Store: d.Store, Now: now, Config: d.Config}, req); err != nil {
			writeDecisionError(w, log, err)
			return
		}
		res, err := applier.ApplyDecision(ctx, req)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		if req.RunNow && res.RunNowErr != nil && !errors.Is(res.RunNowErr, runner.ErrBusy) {
			// The decision is committed; only the manual backup failed. Not a silent success (D-121).
			log.Error("decision_run_now", "kind", req.Kind, "target", req.Target, "err", res.RunNowErr.Error())
			writeMessage(w, message{
				Code:     http.StatusInternalServerError,
				Title:    "The cleanup is allowed, but the backup did not start",
				Lines:    []string{"The permission is saved. The next backup uses it."},
				LinkHref: "/status",
				LinkText: "Back to the status page",
			})
			return
		}
		redirect(w, "/status?done="+decisionDone(req, res), http.StatusSeeOther)
	})
}

// decisionDone is the done value of a committed decision (17 s6.9 step 7). A queued backup that is busy is
// allowed_queued (step 6, WEB-508).
func decisionDone(req runner.DecisionRequest, res runner.ApplyResult) string {
	switch req.Kind {
	case runner.KindAllowDeletes:
		switch {
		case !req.RunNow:
			return "allow_deletes"
		case errors.Is(res.RunNowErr, runner.ErrBusy):
			return "allowed_queued"
		default:
			return "allowed_run_now"
		}
	case runner.KindAdoptTarget:
		return "adopt_target"
	case runner.KindRetireFolder:
		return "retire_folder"
	default:
		return "extend_final"
	}
}

// writeDecisionError maps a refused decision to its page (17 s6.9 step 3): ErrBadRequest 400, store conflict
// and ErrStale 409, ErrClockWrong 409 with its own text, ErrNotAllowed 422, anything else 500. The reason is
// logged at INFO; the page shows a plain sentence and a link back to the status page.
func writeDecisionError(w http.ResponseWriter, log *slog.Logger, err error) {
	back := "/status"
	backText := "Back to the status page"
	switch {
	case errors.Is(err, runner.ErrBadRequest):
		log.Info("decision_refused", "status", http.StatusBadRequest, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusBadRequest, Title: "The decision was not accepted",
			Lines:    []string{"The form does not match what the backup allows. Reload the status page and try again."},
			LinkHref: back, LinkText: backText,
		})
	case errors.Is(err, runner.ErrClockWrong):
		log.Info("decision_refused", "status", http.StatusConflict, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusConflict, Title: "The server clock is wrong",
			Lines:    []string{"Backups and year changes are stopped until the clock is fixed."},
			LinkHref: back, LinkText: backText,
		})
	case errors.Is(err, store.ErrConflict), errors.Is(err, runner.ErrStale):
		log.Info("decision_refused", "status", http.StatusConflict, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusConflict, Title: "The backup changed before the decision",
			Lines:    []string{"A backup or another decision changed this folder first. Reload the status page and check it again."},
			LinkHref: back, LinkText: backText,
		})
	case errors.Is(err, runner.ErrNotAllowed):
		log.Info("decision_refused", "status", http.StatusUnprocessableEntity, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusUnprocessableEntity, Title: "This decision is not allowed",
			Lines:    []string{"The backup does not allow this decision for this folder or year."},
			LinkHref: back, LinkText: backText,
		})
	default:
		log.Error("decision", "err", err.Error())
		writeMessage(w, programErrorMessage())
	}
}

// contains reports whether s holds v.
func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// orDash is the value, or the dash of an empty one (history cells).
func orDash(s string) string {
	if s == "" {
		return dash
	}
	return s
}
