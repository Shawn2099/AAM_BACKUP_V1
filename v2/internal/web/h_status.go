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
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/maint"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/report"
	"aam/internal/store"
)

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
	Hero       Hero
	Groups     []heroGroup // the hero rows, one group per target
	HeroClass  string      // colour class of the hero: "green", "amber" or "red"
	Retired    []string
	Prompts    []promptView
	Progress   []ProgressRow
	BackupRuns []runNowView // "Run backup now" per target (17 s6.10); empty when every target is busy or has no backup row
	AuditRuns  []runNowView // "Run safety audit now" per target (17 s6.10); empty when every target is busy or has no audit row
	Strip      []stripView
	Version    string
	Updated    string // "13:30:00 IST"
}

// promptView is a Prompt with its buttons as form values (17 s6.7.3).
type promptView struct {
	Heading string
	Scope   string
	Lines   []string
	Steps   []string
	Buttons []buttonView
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

// runNowView is one "Run backup now" or "Run safety audit now" form of the status page (17 s6.10).
// Label is the target's display name, shown above the button; Target is the form value.
type runNowView struct {
	Label  string
	Target string
}

// backupRunNow lists the targets that get a "Run backup now" button (17 s6.10), the same rule as
// auditRunNow for the backup job.
func backupRunNow(d ServerDeps, cfg *config.Config, runs []store.Run) []runNowView {
	return runNowFor(d, cfg, runs, "backup")
}

// auditRunNow lists the targets that get a "Run safety audit now" button (17 s6.10): a target with an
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
		out = append(out, runNowView{Label: targetDisplayName(t), Target: t})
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

// heroGroup is the hero rows of one target under the target's name. The row labels of 17 s6.7.1 carry no
// target, so the group heading is what tells the cloud and NAS rows apart.
type heroGroup struct {
	Label string
	Off   bool // the target is switched off: the group is shown grey (P183)
	Rows  []HeroRow
}

// heroGroups groups the hero rows by target, in the order the rows come (job-table order).
func heroGroups(rows []HeroRow) []heroGroup {
	var out []heroGroup
	index := make(map[string]int)
	for _, row := range rows {
		i, ok := index[row.Target]
		if !ok {
			i = len(out)
			index[row.Target] = i
			label := capFirst(faults.TargetPhrase(row.Target))
			if row.Kind == "problem" {
				label = "Open problems"
			}
			out = append(out, heroGroup{Label: label, Off: row.Kind == "off"})
		}
		out[i].Rows = append(out[i].Rows, row)
	}
	return out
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

// stripView is one target line of the 30-night strip.
type stripView struct {
	Label string
	Boxes []StripBox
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
		if err != nil {
			log.Error("status", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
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
	targets := targetNames(cfg)
	prompts := BuildPrompts(snap)
	strip := BuildStrip(StripInput{Now: now, Targets: targets, Runs: runs})

	worst := ColourGreen
	for _, row := range hero.Rows {
		worst = worseColour(worst, row.Colour)
	}
	if hero.Overall == overallAllOff {
		worst = ColourAmber
	}

	page := statusPage{
		layoutData: layoutData{Title: "Status", Nav: navFor(role), Refresh: statusRefresh},
		Admin:      role == roleAdmin,
		Done:       DoneMessage(done),
		Banners:    BuildBanners(BannerInput{Settings: settings, CertNotice: CertNotice()}, log),
		Hero:       hero.Hero,
		Groups:     heroGroups(hero.Rows),
		HeroClass:  string(worst),
		Retired:    uniqueLines(hero.RetiredLines),
		Prompts:    promptViews(prompts),
		Progress:   BuildProgress(runs, now),
		BackupRuns: backupRunNow(d, cfg, runs),
		AuditRuns:  auditRunNow(d, cfg, runs),
		Version:    buildinfo.Version,
		Updated:    now.In(buildinfo.IST()).Format("15:04:05") + " IST",
	}
	for _, row := range strip {
		page.Strip = append(page.Strip, stripView{Label: capFirst(faults.TargetPhrase(row.Target)), Boxes: row.Boxes})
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

// promptViews converts the prompts to the template form. The scope line is "<target> <fy>".
func promptViews(prompts []Prompt) []promptView {
	out := make([]promptView, 0, len(prompts))
	for _, p := range prompts {
		pv := promptView{
			Heading: p.Heading,
			Scope:   joinParts(p.Target, p.FY),
			Lines:   p.Lines,
			Steps:   p.Steps,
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
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// targetFilterHref is the runs link of one target, with the target escaped.
func targetFilterHref(target string) string {
	return "/runs?target=" + url.QueryEscape(target)
}
