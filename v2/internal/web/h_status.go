package web

// GET /status (17 s6.7) and the helpers the run pages share (targets, logger, config). The status page
// reads one snapshot per request. Under D-096 the handler first persists the previous-FY state in one
// writer transaction (maint.LoadPrevFY Init), then reads the snapshot, then runs the pure builders.

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/maint"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/report"
	"aam/internal/store"
)

// fyNameRe is the shape of an FY folder name in a done redirect: "FY25-26".
var fyNameRe = regexp.MustCompile(`^FY[0-9]{2}-[0-9]{2}$`)

// statusRefresh is the meta refresh of /status in seconds (17 s6.7, F39).
const statusRefresh = "30"

// statusRecentRows is how many of the newest rows of all jobs the status snapshot reads. Rows older than
// that are read per (target, FY) where the rules need them (statusRuns).
const statusRecentRows = 1000

// statusPage is the data of status.html.
type statusPage struct {
	layoutData
	Admin      bool // admin session: the buttons need no password hint
	Done       string
	Banners    []Banner
	ClosedSaid bool // the headline already says when closed items come back
	Hero       Hero
	Head       headline
	Other      []HeroRow // open problems that belong to no destination row
	HeroClass  string    // colour class of the hero: "green", "amber" or "red"
	Prompts    []promptView
	Actions    []actionItem   // the prompts and problems as one list, see actions.go
	Closed     int            // how many of them a person closed, see h_close.go
	Problems   []problemView  // open problems without a prompt, worst first
	Progress   []progressView // running and waiting jobs that no destination card shows
	Today      string         // "Sat 5 Dec 2026", IST
	CheckLine  string         // last weekly check per destination
	Weekly     *report.Period // newest completed report periods, or nil
	Monthly    *report.Period
	HasCloud   bool         // a cloud bucket is set: the dashboard links to the Google Cloud console (P298)
	BackupRuns []runNowView // "Run Backup Now" per target (17 s6.10); empty when every target is busy or has no backup row
	AuditRuns  []runNowView // "Verify Now" per target (17 s6.10); empty when every target is busy or has no audit row
	Map        mapView
	Week       weekView
	Recent     []recentView
	Version    string
	Updated    string // "13:30:00 IST"
}

// promptView is a Prompt with its buttons as form values (17 s6.7.3).
type promptView struct {
	Heading   string
	Scope     string
	What      string
	Risk      string
	Lines     []string
	Steps     []string
	Buttons   []buttonView
	Support   []string // "For Support" lines: shown to the Admin only
	Code      string   // the fault code of the prompt, or ""
	Done      bool     // the person approved it already (P2b): nothing is left to do
	Key       string   // names the item in /status?open=
	Target    string
	Note      bool // a warning or information prompt (Prompt.Note): "Note", not "Needs Your Action"
	Attention bool // an ACTION prompt with no button (LCK-01): a red "Needs Action" row, listed after the decisions
}

// buttonView is one form button; every value is a string so the template only prints it.
type buttonView struct {
	Text      string
	Kind      string
	Target    string
	FY        string
	FromRunID string
	RunNow    string
}

// runNowView is one "Run Backup Now" or "Verify Now" form of the status page (17 s6.10).
// Label is the target's display name, shown above the button; Target is the form value.
type runNowView struct {
	Label  string
	Target string
}

// backupRunNow lists the targets that get a "Run Backup Now" button (17 s6.10), the same rule as
// auditRunNow for the backup job.
func backupRunNow(d ServerDeps, cfg *config.Config, runs []store.Run) []runNowView {
	return runNowFor(d, cfg, runs, "backup")
}

// auditRunNow lists the targets that get a "Verify Now" button (17 s6.10): a target with an
// enabled weekly_audit job-table row and no QUEUED or RUNNING weekly_audit row.
func auditRunNow(d ServerDeps, cfg *config.Config, runs []store.Run) []runNowView {
	return runNowFor(d, cfg, runs, "weekly_audit")
}

// runNowFor lists the targets whose run-now button for job is shown (17 s6.10): a target with an enabled
// job-table row for job and no QUEUED or RUNNING row of job. The busy check reads the runs of the
// snapshot; the 409 of the trigger handler stays the real guard.
func runNowFor(d ServerDeps, cfg *config.Config, runs []store.Run, job string) []runNowView {
	if d.Jobs == nil {
		return nil
	}
	busy := make(map[string]bool)
	for _, r := range runs {
		s := status.Status(r.Status)
		if r.Job == job && (s == status.Queued || s == status.Running) {
			busy[r.Target] = true
		}
	}
	var out []runNowView
	for _, t := range targetNames(cfg) {
		if busy[t] || !hasEnabledJob(d, cfg, job, t) {
			continue
		}
		out = append(out, runNowView{Label: destHeading(t), Target: t})
	}
	return out
}

// hasEnabledJob reports whether the job table has an enabled row for (job, target) under cfg.
func hasEnabledJob(d ServerDeps, cfg *config.Config, job, target string) bool {
	for _, jr := range d.Jobs() {
		if jr.Job == job && jr.Target == target {
			return jr.Enabled != nil && jr.Enabled(cfg)
		}
	}
	return false
}

// uniqueLines drops repeated lines, keeping the first of each. The retired-FY lines of 17 s6.7.1 carry no
// target, so the same line for two targets shows once.
func uniqueLines(lines []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, l := range lines {
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// fyNote is one Problems entry of fy.EffectivePrev, with the target and FY it belongs to.
type fyNote struct {
	target, fy, text string
}

// statusHandler is GET /status (17 s6.7). It is a viewer page; the refresh tag is 30 s.
func statusHandler(d ServerDeps) http.Handler {
	now := clockOf(d)
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if d.Store == nil || cfg == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		page, err := statusPageFor(ctx, d, cfg, now(), log, roleOf(ctx), r.URL.Query().Get("done"))
		if err == nil {
			// The redirect after a button names the destination and the FY folder (W3 item 4). Only a known
			// destination and a well-formed FY name are used; anything else is ignored.
			t, y := r.URL.Query().Get("target"), r.URL.Query().Get("fy")
			if !contains(targetNames(cfg), t) {
				t = ""
			}
			if !fyNameRe.MatchString(y) {
				y = ""
			}
			if m := DoneMessageFor(r.URL.Query().Get("done"), t, y); m != "" {
				page.Done = m
			}
		}
		if who := layoutFor(ctx, ""); err == nil {
			page.Who, page.Role = who.Who, who.Role
		}
		if err != nil {
			log.Error("status", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if open := r.URL.Query().Get("open"); open != "" {
			openItem(page.Actions, open)
		}
		body, err := renderPage("status", page)
		if err != nil {
			log.Error("render", "page", "status", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// statusPageFor loads the snapshot and builds the page. The FY write and its WARN logs come first; the
// rest only reads.
func statusPageFor(ctx context.Context, d ServerDeps, cfg *config.Config, now time.Time, log *slog.Logger, role, done string) (statusPage, error) {
	notes, err := persistPrevFY(ctx, d.Store, cfg, now)
	if err != nil {
		return statusPage{}, err
	}
	for _, n := range notes {
		log.Warn("fy_state_problem", "target", n.target, "fy", n.fy, "problem", n.text)
	}

	snap, err := promptSnapshot(ctx, d, cfg, now)
	if err != nil {
		return statusPage{}, err
	}
	settings, runs := snap.Settings, snap.Runs

	hero, err := heroFor(cfg, now, snap)
	if err != nil {
		return statusPage{}, err
	}
	prompts := BuildPrompts(snap)
	var facts []destFacts
	for _, t := range dashTargets(targetNames(cfg)) {
		facts = append(facts, destFactsOf(t, cfg, now, hero.Hero, runs))
	}
	problems := buildProblems(snap, prompts)
	var other []HeroRow
	for _, row := range hero.Rows {
		if row.Target == "" {
			other = append(other, row)
		}
	}

	worst := ColourGreen
	for _, row := range hero.Rows {
		worst = worseColour(worst, row.Colour)
	}
	if hero.Overall == overallAllOff {
		worst = ColourAmber
	}

	page := statusPage{
		layoutData: layoutData{Title: "Dashboard", Nav: navFor(role), Refresh: statusRefresh},
		Admin:      role == roleAdmin,
		Done:       DoneMessage(done),
		Banners:    BuildBanners(BannerInput{Settings: settings, CertNotice: CertNotice()}, log),
		Hero:       hero.Hero,
		Head: headlineFor(hero.Overall, facts, clockPaused(settings[store.KeyClockPause]),
			len(prompts)+len(problems) > 0),
		Other:      other,
		HeroClass:  string(worst),
		Prompts:    promptViews(prompts),
		Problems:   problems,
		Today:      now.In(buildinfo.IST()).Format("Mon 2 Jan 2006"),
		BackupRuns: backupRunNow(d, cfg, runs),
		AuditRuns:  auditRunNow(d, cfg, runs),
		Week:       buildWeek(cfg, now, facts, runs),
		Recent:     buildRecent(runs),
		HasCloud:   cfg != nil && strings.TrimSpace(cfg.Cloud.Bucket) != "",
		Version:    buildinfo.Version,
		Updated:    now.In(buildinfo.IST()).Format("15:04:05") + " IST",
	}
	for i := range page.Prompts {
		p := &page.Prompts[i]
		p.Steps, p.What = stepsForCard(role, p.Steps, p.Buttons), textForRole(role, p.What)
		if role != roleAdmin {
			p.Support = nil
		}
	}
	for i := range page.Problems {
		p := &page.Problems[i]
		p.Steps, p.What = stepsForCard(role, p.Steps, nil), textForRole(role, p.What)
	}
	if role != roleAdmin {
		for i := range page.Banners {
			page.Banners[i].Text = strings.Replace(page.Banners[i].Text, mailFixAdmin, "Ask the Admin to fix this.", 1)
		}
	}
	if page.Head.Tone == "ok" && page.Head.Sub == subNothingDo &&
		slices.ContainsFunc(page.Banners, func(b Banner) bool { return b.Colour == ColourRed }) {
		// A red banner above "You do not need to do anything." would contradict it (W-02).
		page.Head.Sub = subReadAbove
	}
	shownPrompts := slices.DeleteFunc(slices.Clone(page.Prompts), func(p promptView) bool {
		return closedHidden(settings, runs, p.Key, p.Target, now)
	})
	shownProblems := slices.DeleteFunc(slices.Clone(page.Problems), func(p problemView) bool {
		return closedHidden(settings, runs, p.Key, p.Target, now)
	})
	page.Closed = len(page.Prompts) + len(page.Problems) - len(shownPrompts) - len(shownProblems)
	if page.Closed > 0 && len(shownPrompts)+len(shownProblems) == 0 && page.Head.Sub == subDoSteps {
		// Every open item is closed, so no step shows: do not point at steps that are not there.
		page.Head.Sub = subStepsClosed
		page.ClosedSaid = true // the headline says it: the line below does not repeat it (W-07)
	}
	page.Actions = actionList(shownPrompts, shownProblems, "")
	page.Map = buildMap(cfg, now, facts, hero.Hero, runs, page.BackupRuns, page.AuditRuns)
	page.CheckLine = checkLine(page.Map.Dests)
	page.Progress = progressOf(now, runs, func(r store.Run) bool {
		return !slices.ContainsFunc(page.Map.Dests, func(c destCard) bool { return c.Target == r.Target && !c.Missing })
	})
	weekly, monthly := completedReportPeriods(now, parseInstalledAt(settings[store.KeyInstalledAt]))
	if len(weekly) > 0 {
		page.Weekly = &weekly[0]
	}
	if len(monthly) > 0 {
		page.Monthly = &monthly[0]
	}
	return page, nil
}

// heroFor builds the hero from the loaded snapshot. The status page and `aam status` both call it, so the two
// always give the same answer.
func heroFor(cfg *config.Config, now time.Time, snap PromptInput) (heroFYResult, error) {
	fcfg, err := maint.FYConfig(cfg)
	if err != nil {
		return heroFYResult{}, err
	}
	targets := targetNames(cfg)
	heroTargets := make([]HeroTarget, 0, len(targets))
	for _, t := range targets {
		ht := HeroTarget{Name: t, SourcePath: cfg.Source.Path}
		ht.OffSince, ht.Off = snap.OffTargets[t]
		if t == "nas" && cfg.NAS != nil {
			ht.Schedule, ht.MaxHours = cfg.NAS.Schedule, cfg.NAS.MaxHours
		} else if t == "cloud" {
			ht.Schedule, ht.MaxHours = cfg.Cloud.Schedule, cfg.Cloud.MaxHours
		}
		heroTargets = append(heroTargets, ht)
	}
	return buildHeroFY(heroFYInput{
		HeroInput:   HeroInput{Now: now, Targets: heroTargets, Settings: snap.Settings, Runs: snap.Runs, Incidents: snap.Incidents},
		FY:          fcfg,
		InstalledAt: parseInstalledAt(snap.Settings[store.KeyInstalledAt]),
	}), nil
}

// StatusLines is the read-only text of the status page hero for `aam status`: the answer, then one line per
// row. It reads the same snapshot and uses the same view as the dashboard, but writes nothing.
func StatusLines(ctx context.Context, db *store.DB, cfg *config.Config, now time.Time) ([]string, error) {
	d := ServerDeps{Store: db, Jobs: sched.Jobs}
	snap, err := promptSnapshot(ctx, d, cfg, now)
	if err != nil {
		return nil, err
	}
	hero, err := heroFor(cfg, now, snap)
	if err != nil {
		return nil, err
	}
	lines := []string{"Am I protected? " + hero.Overall}
	for _, row := range hero.Rows {
		who := row.Target
		if who == "" {
			who = "-"
		}
		lines = append(lines, fmt.Sprintf("  %s | %s: %s (%s)", who, row.Label, row.Text, row.Colour))
	}
	return lines, nil
}

// promptViews converts the prompts to the template form. The scope line is "The NAS · FY26-27".
func promptViews(prompts []Prompt) []promptView {
	out := make([]promptView, 0, len(prompts))
	for _, p := range prompts {
		pv := promptView{
			Heading: p.Heading,
			Scope:   problemScope(p.Target, p.FY, time.Time{}),
			What:    p.What,
			Risk:    p.Risk,
			Lines:   p.Lines,
			Steps:   p.Steps,
			Support: p.SupportLines,
			Code:    p.Fault,
			Done:    p.Code == "P2b",
			Target:  p.Target,
			Key:     strings.ToLower(p.Code + "-" + p.Target + "-" + p.FY),
			Note:    p.Note,
			// The skipped-files prompt keeps its place in the list (after failures and decisions); only its
			// words follow the kind.
			Attention: p.Code == "P7" && !p.Note,
		}
		for _, b := range p.Buttons {
			pv.Buttons = append(pv.Buttons, buttonView{
				Text:      b.Text,
				Kind:      b.Kind,
				Target:    b.Target,
				FY:        b.FY,
				FromRunID: fromRunIDText(b.FromRunID),
				RunNow:    boolText(b.RunNow),
			})
		}
		out = append(out, pv)
	}
	return out
}

// fromRunIDText is the from_run_id form value: empty for 0 (17 s6.9 step 1).
func fromRunIDText(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

// boolText is the run_now form value, "true" or "false" (17 s6.9 step 1).
func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// persistPrevFY reads and writes the previous-FY state of every target in one writer transaction
// (D-096): the Init settings are written, the Problems are returned for the WARN log.
func persistPrevFY(ctx context.Context, db *store.DB, cfg *config.Config, now time.Time) ([]fyNote, error) {
	var notes []fyNote
	err := db.Write(ctx, func(tx *store.Tx) error {
		var collected []fyNote
		for _, t := range targetNames(cfg) {
			e, err := maint.LoadPrevFY(ctx, tx, t, now, cfg)
			if err != nil {
				return err
			}
			for _, s := range e.Init {
				if err := tx.SetSetting(ctx, s.Key, s.Value); err != nil {
					return err
				}
			}
			for _, p := range e.Problems {
				collected = append(collected, fyNote{target: t, fy: e.FY.Name(), text: p})
			}
		}
		notes = collected
		return nil
	})
	return notes, err
}

// statusRuns is the run list the status pure builders read. It is the newest rows of every job, plus the
// rows the rules look up by key: the last good row of each target, the last good and the newest terminal
// row of the previous, current and next FY, and every RUNNING and QUEUED row of the job table.
func statusRuns(ctx context.Context, d ServerDeps, cfg *config.Config, now time.Time) ([]store.Run, error) {
	var out []store.Run
	seen := make(map[int64]bool)
	add := func(rs ...store.Run) {
		for _, r := range rs {
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r)
			}
		}
	}

	recent, err := d.Store.ListRuns(ctx, store.RunFilter{Limit: statusRecentRows})
	if err != nil {
		return nil, err
	}
	add(recent...)

	running, err := d.Store.Running(ctx)
	if err != nil {
		return nil, err
	}
	add(running...)

	if d.Jobs != nil {
		for _, jr := range d.Jobs() {
			if jr.Enabled == nil || !jr.Enabled(cfg) {
				continue
			}
			queued, err := d.Store.QueuedFor(ctx, jr.Job, jr.Target)
			if err != nil {
				return nil, err
			}
			add(queued...)
		}
	}

	cur := fy.Of(now)
	names := []string{cur.Prev().Name(), cur.Name(), cur.Next().Name()}
	for _, t := range targetNames(cfg) {
		good, err := d.Store.LastGoodForTarget(ctx, t)
		if err != nil {
			return nil, err
		}
		if good != nil {
			add(*good)
		}
		for _, name := range names {
			g, err := d.Store.LastGoodForFY(ctx, t, name)
			if err != nil {
				return nil, err
			}
			if g != nil {
				add(*g)
			}
			nt, err := d.Store.NewestTerminal(ctx, "backup", t, name)
			if err != nil {
				return nil, err
			}
			if nt != nil {
				add(*nt)
			}
		}
	}
	return out, nil
}

// parseInstalledAt reads the installed_at setting. A missing or unparsable value is the zero time; the
// previous-FY load has already failed on an unparsable one, so this never hides a stored value.
func parseInstalledAt(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	t, err := buildinfo.ParseTS(raw)
	if err != nil {
		return time.Time{}
	}
	return t
}

// targetNames lists the configured backup targets in job-table order: cloud, then nas when configured.
func targetNames(cfg *config.Config) []string {
	return report.TargetNames(cfg)
}

// configOf returns the current config, or nil when none is loaded.
func configOf(d ServerDeps) *config.Config {
	if d.Config == nil {
		return nil
	}
	return d.Config()
}

// logOf returns the server logger, or the process default when none is given.
func logOf(d ServerDeps) *slog.Logger {
	if d.Log != nil {
		return d.Log
	}
	return slog.Default()
}

// capFirst upper-cases the first letter of s.
func capFirst(s string) string {
	if s == "" || strings.HasPrefix(s, "gs://") {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// targetFilterHref is the runs link of one target, with the target escaped.
func targetFilterHref(target string) string {
	return "/runs?target=" + url.QueryEscape(target)
}
