package web

// GET /decisions and POST /decisions (17 s6.9, s6.9.1). The page ("Problems") shows one card per open problem,
// with the prompts of s6.7.3 on their cards, and the decisions of the last 30 days. The POST parses the form, applies the web-only rules of s6.9 step 2 and
// the incident and state checks of D-115..D-117, previews with PrepareDecision, then applies through
// runner.ApplyDecision. Every precondition of a decision is still checked by the runner.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/runner"
	"aam/internal/notify"
	"aam/internal/store"
)

// DecisionHistoryDays is the window of the decision history on GET /decisions (17 s6.9).
const DecisionHistoryDays = 30

// decisionWebActor is created_by of a decision request before the handler puts in the person ("web:<name>").
const decisionWebActor = webActorPrefix + roleAdmin

// decisionApplier is the part of the runner the POST handler uses (17 s6.9 step 4). runner.Runner has it,
// and so does the test wrapper of ServerDeps.Runner.
type decisionApplier interface {
	ApplyDecision(ctx context.Context, q runner.DecisionRequest) (runner.ApplyResult, error)
}

// decisionsPage is the data of decisions.html.
type decisionsPage struct {
	layoutData
	Problems []problemCard
	History  []decisionRow
}

// problemCard is one card of the Problems page: an open incident, or a prompt that has no incident of its
// own (P5 held year, P8 switched-off destination). An empty field is not shown.
type problemCard struct {
	Title     string
	Scope     string // destination, FY folder and first day, as far as known
	Chip      string // the status-chip class: "warn", "bad" or "run"
	ChipText  string
	What      string
	Lines     []string // the numbers and notes of the prompt
	Risk      string
	Steps     []string
	Buttons   []buttonView
	FaultCode string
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
		page, err := decisionsPageFor(ctx, d, cfg, now(), log)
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
func decisionsPageFor(ctx context.Context, d ServerDeps, cfg *config.Config, now time.Time, log *slog.Logger) (decisionsPage, error) {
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
		layoutData: layoutFor(ctx, "Problems"),
		Problems:   problemCards(snap),
	}
	for i := range page.Problems {
		c := &page.Problems[i]
		c.Steps = stepsForCard(roleOf(ctx), c.Steps, c.Buttons)
		c.What = textForRole(roleOf(ctx), c.What)
	}
	for _, h := range hist {
		page.History = append(page.History, decisionRow{
			Kind:      stateName(h.Kind),
			Target:    destHeading(h.Target),
			FY:        orDash(h.FY),
			CreatedBy: actorName(h.CreatedBy),
			CreatedAt: formatIST(h.CreatedAt),
			State:     stateName(h.State),
		})
	}
	return page, nil
}

// problemCards builds the cards in the order of BuildPrompts: the open incidents as the store returns them,
// then the held years (P5), then the switched-off destinations (P8). An incident without a prompt gets a card
// when the status hero counts it as a problem (the same kinds and classes); one of a switched-off destination
// is only listed in the P8 card.
func problemCards(in PromptInput) []problemCard {
	prev := fy.Of(in.Now).Prev()
	var out []problemCard
	for _, inc := range in.Incidents {
		prompts := incidentPrompts(in, inc, prev)
		if len(prompts) == 0 {
			_, off := in.OffTargets[inc.Target]
			if off || (inc.Kind != "ACTION" && inc.Kind != "WARNING" && inc.Class != "mail") {
				continue
			}
			out = append(out, incidentCard(in, inc, nil))
			continue
		}
		for i := range prompts {
			out = append(out, incidentCard(in, inc, &prompts[i]))
		}
	}
	for _, p := range append(heldPrompts(in, prev), offPrompts(in)...) {
		v := promptViews([]Prompt{p})[0]
		out = append(out, problemCard{
			Title: v.Heading, Scope: problemScope(p.Target, p.FY, time.Time{}),
			Chip: "bad", ChipText: "Needs Your Action", FaultCode: p.Fault, What: v.What, Risk: v.Risk,
			Lines: v.Lines, Steps: v.Steps, Buttons: v.Buttons,
		})
	}
	return out
}

// incidentCard is the card of one open incident. The texts are the fault catalogue's, with the variables the
// incident stored (the ones its email used). With a prompt, the title, lines, steps and buttons are the
// prompt's, so such a card never asks to press a button that it does not have.
func incidentCard(in PromptInput, inc store.Incident, p *Prompt) problemCard {
	c := problemCard{
		Title: incidentTitle(inc), Scope: problemScope(inc.Target, inc.FY, inc.OpenedAt),
		Chip: "warn", ChipText: "Needs Attention", FaultCode: inc.FaultCode,
	}
	if inc.Kind == "ACTION" {
		c.Chip, c.ChipText = "bad", "Needs Your Action"
	}
	if f, ok := faults.Lookup(inc.FaultCode); ok {
		r := faults.Render(inc.FaultCode, incidentVars(in, inc))
		c.Title, c.What, c.Risk, c.Steps = f.Title, capFirst(r.What), capFirst(r.Risk), r.Steps
	}
	if p != nil {
		v := promptViews([]Prompt{*p})[0]
		c.Title, c.Lines, c.Steps, c.Buttons = v.Heading, v.Lines, v.Steps, v.Buttons
		if p.Code == "P2b" {
			c.Chip, c.ChipText = "run", "Approved"
		}
	}
	return c
}

// incidentVars is the stored variables of an incident (its detail_json; values that are not text are left
// out), with the destination, source folder and FY filled in when the incident did not store them.
func incidentVars(in PromptInput, inc store.Incident) map[string]string {
	vars := map[string]string{"source": in.SourcePaths[inc.Target], "fy": inc.FY}
	if inc.Target != "" {
		vars["target"] = faults.TargetPhrase(inc.Target)
	}
	var stored map[string]any
	if json.Unmarshal([]byte(inc.DetailJSON), &stored) == nil {
		for k, v := range stored {
			if s, ok := v.(string); ok && s != "" {
				vars[k] = s
			}
		}
	}
	// What the incident did not store comes from the run that raised it, the settings and the run history.
	if inc.LastRunID != nil {
		for _, run := range in.Runs {
			if run.ID != *inc.LastRunID {
				continue
			}
			for k, v := range notify.RunVars(run, inc.FaultCode, in.Config) {
				if vars[k] == "" {
					vars[k] = v
				}
			}
		}
	}
	notify.FillVars(vars, inc.FaultCode, in.Config, inc.Target, inc.FY, in.Runs)
	return vars
}

// problemScope is "The NAS · FY26-27 · Since 1 Dec 2026"; a part that is not known is left out.
func problemScope(target, fyName string, since time.Time) string {
	var parts []string
	if target != "" {
		parts = append(parts, destHeading(target))
	}
	if fyName != "" {
		parts = append(parts, fyName)
	}
	if !since.IsZero() {
		parts = append(parts, "Since "+since.In(buildinfo.IST()).Format("2 Jan 2006"))
	}
	return strings.Join(parts, " · ")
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
		SourcePaths: sources, OffTargets: offTargets(cfg, settings), Config: cfg,
	}, nil
}

// decisionForm is the parsed POST form of one decision button (17 s6.9 step 1).
type decisionForm struct {
	Kind      string
	Target    string
	FY        string
	FromRunID int64
}

// decisionKinds are the kinds a form may name (03 s3.3). allow_deletes is gone (P43).
var decisionKinds = []string{
	runner.KindAdoptTarget, runner.KindRetireFolder, runner.KindExtendFinal, runner.KindCloseOffFaults,
}

// parseDecisionForm reads the five fields of the form. Anything outside the form grammar is ErrBadRequest:
// a kind or target that is not known, an fy that does not parse or is given for whole_drive, a from_run_id
// that is not "" or a positive integer, and a run_now that is not "" or "false" (run_now belonged to
// allow_deletes, which is gone; the status page forms still post run_now=false).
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
		Kind: f.Kind, Target: f.Target, FY: f.FY, FromRunID: f.FromRunID, Actor: decisionWebActor,
	}
	switch f.Kind {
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
				return req, fmt.Errorf("%w: stopping the backup of this folder needs the G1 row the prompt showed", runner.ErrBadRequest)
			}
		}

	case runner.KindCloseOffFaults:
		// P183: the open faults of a switched-off destination; the runner checks again that it is off.
		if f.FY != "" || f.FromRunID != 0 {
			return req, fmt.Errorf("%w: close_off_faults takes no fy and no from_run_id", runner.ErrBadRequest)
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

// decisionsPostHandler is POST /decisions (17 s6.9, P281): any person whose own password login is inside
// AdminFreshness, with the token of the confirm page. On success it answers 303 to the status page with the done
// value of the decision.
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
				Title:    "AAM Backup did not accept the decision",
				Lines:    []string{"AAM Backup could not read the form. Reload the status page. Then try again."},
				LinkHref: "/status",
				LinkText: "Back To Dashboard",
			})
			return
		}
		form, err := parseDecisionForm(r.PostForm, cfg)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		clock := now()
		claims, _ := claimsOf(ctx)
		if !claims.fresh(clock) {
			// Log in again, then come back to the confirm page. Nothing is done now.
			q := url.Values{"kind": {form.Kind}, "target": {form.Target}, "fy": {form.FY}}
			if form.FromRunID != 0 {
				q.Set("from_run_id", strconv.FormatInt(form.FromRunID, 10))
			}
			redirect(w, "/login?reauth=1&next="+url.QueryEscape("/decisions/confirm?"+q.Encode()), http.StatusSeeOther)
			return
		}
		g, ok := gateFrom(ctx)
		if !ok || !validConfirmToken(g.key, claims.UserID, form, r.PostForm.Get("confirm_token")) {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "Confirm the decision first",
				Lines:    []string{"Open the Problems page. Press the button of the decision. Then press Approve."},
				LinkHref: "/decisions",
				LinkText: "Back To Problems",
			})
			return
		}
		req, err := decisionRequest(ctx, d.Store, cfg, form, clock)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		req.Actor = actorString(r)
		if _, err := PrepareDecision(ctx, Deps{Store: d.Store, Now: now, Config: d.Config}, req); err != nil {
			writeDecisionError(w, log, err)
			return
		}
		if _, err := applier.ApplyDecision(ctx, req); err != nil {
			writeDecisionError(w, log, err)
			return
		}
		audit(ctx, d.Store, log, actorOf(r), auditDecision, form.Target, map[string]any{"kind": form.Kind, "target": form.Target, "fy": form.FY})
		redirect(w, "/status?done="+decisionDone(req), http.StatusSeeOther)
	})
}

// decisionDone is the done value of a committed decision (17 s6.9 step 7).
func decisionDone(req runner.DecisionRequest) string {
	switch req.Kind {
	case runner.KindAdoptTarget:
		return "adopt_target"
	case runner.KindRetireFolder:
		return "retire_folder"
	case runner.KindCloseOffFaults:
		return runner.KindCloseOffFaults
	default:
		return "extend_final"
	}
}

// writeDecisionError maps a refused decision to its page (17 s6.9 step 3): ErrBadRequest 400, store conflict
// and ErrStale 409, ErrClockWrong 409 with its own text, ErrNotAllowed 422, anything else 500. The reason is
// logged at INFO; the page shows a plain sentence and a link back to the status page.
func writeDecisionError(w http.ResponseWriter, log *slog.Logger, err error) {
	back := "/status"
	backText := "Back To Dashboard"
	switch {
	case errors.Is(err, runner.ErrBadRequest):
		log.Info("decision_refused", "status", http.StatusBadRequest, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusBadRequest, Title: "AAM Backup did not accept the decision",
			Lines:    []string{"The form does not match what AAM Backup allows. Reload the status page. Then try again."},
			LinkHref: back, LinkText: backText,
		})
	case errors.Is(err, runner.ErrClockWrong):
		log.Info("decision_refused", "status", http.StatusConflict, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusConflict, Title: "The clock of the main server is wrong",
			Lines:    []string{"AAM Backup does not run backups or year changes until you correct the clock."},
			LinkHref: back, LinkText: backText,
		})
	case errors.Is(err, store.ErrConflict), errors.Is(err, runner.ErrStale):
		log.Info("decision_refused", "status", http.StatusConflict, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusConflict, Title: "Something changed before your decision",
			Lines:    []string{"A backup or another decision changed this folder first. Reload the status page. Then check it again."},
			LinkHref: back, LinkText: backText,
		})
	case errors.Is(err, runner.ErrNotAllowed):
		log.Info("decision_refused", "status", http.StatusUnprocessableEntity, "err", err.Error())
		writeMessage(w, message{
			Code: http.StatusUnprocessableEntity, Title: "This decision is not allowed",
			Lines:    []string{"AAM Backup does not allow this decision for this folder or year."},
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
