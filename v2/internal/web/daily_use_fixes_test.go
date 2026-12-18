package web

// Tests of the fixes from the daily-use review of 2026-12-14 (docs/ui/DAILY_USE_REVIEW_2026-12-14.md): the
// Must findings W-01, W-02 and W-03, the chip of a check that found differences, the one name of the stop-folder
// button, and the demo server (decision, report email and config).

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// W-01: the headline of a red state does not say that files are not backed up. It is true in every state that
// uses it: a destination has a problem, the other one may be safe.
func TestDailyUse_W01_HeadlineIsTrueWhenOneDestinationIsSafe(t *testing.T) {
	if headSomeNot != "A backup has a problem" {
		t.Errorf("headSomeNot = %q", headSomeNot)
	}
	good := destFacts{Target: "cloud", HasGood: true, GetsNew: true, Worst: ColourGreen}
	bad := destFacts{Target: "nas", HasGood: true, GetsNew: true, Worst: ColourRed}
	h := headlineFor(overallRed, []destFacts{bad, good}, false, true)
	if h.Title != headSomeNot || h.Sub != subDoSteps {
		t.Errorf("headline = %+v, want %q with %q", h, headSomeNot, subDoSteps)
	}
	// Red with no destination that still gets new files keeps its own, stronger headline.
	bad.GetsNew, bad.CurrentRed = false, true
	good.GetsNew = false
	if h := headlineFor(overallRed, []destFacts{bad, good}, false, true); h.Title != headNoCopy {
		t.Errorf("headline = %q, want %q", h.Title, headNoCopy)
	}
}

// W-02: the email banner says that backups run and that nobody gets email. A red banner does not sit above "You do
// not need to do anything.".
func TestDailyUse_W02_MailBannerAndSub(t *testing.T) {
	got := BuildBanners(BannerInput{Settings: map[string]string{
		"mail_banner": `{"code":"AAM-MAIL-02","since":"2026-11-17T08:00:00Z"}`,
	}}, nil)
	if len(got) != 1 {
		t.Fatalf("banners = %+v", got)
	}
	for _, want := range []string{"The backups still run, but nobody gets the alert and report emails.", "Tell the Admin: make sure that the main server has internet."} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("banner %q lacks %q", got[0].Text, want)
		}
	}
}

// W-03: the web text of AAM-LCK-01 has no count and no "(the longest: ...)", and the paths are not in it (the
// card lists them once). The email text still lists the paths.
func TestDailyUse_W03_LockedFilesText(t *testing.T) {
	vars := map[string]string{"target": "nas", "fy": "FY26-27", "count": "1", "days": "3", "paths": `D:\Accounts\FY26-27\books.dat`}
	web := faults.RenderFor(faults.CodeLCK01, vars, faults.SurfaceWeb)
	if strings.Contains(web.What, "files or folders") || strings.Contains(web.What, "longest") ||
		strings.Contains(web.What, "books.dat") || !strings.Contains(web.What, "the files in the list below") {
		t.Errorf("web text = %q", web.What)
	}
	mail := faults.Render(faults.CodeLCK01, vars)
	if !strings.Contains(mail.What, `D:\Accounts\FY26-27\books.dat`) || strings.Contains(mail.What, "files or folders") {
		t.Errorf("email text = %q: it must name the path and say no \"1 files or folders\"", mail.What)
	}
	step := lockedPrompts(PromptInput{}, store.Incident{FaultCode: faults.CodeLCK01, Target: "nas"})[0].Steps
	if len(step) != 1 || !strings.Contains(step[0], "(for example Tally or Excel) before you leave the office") {
		t.Errorf("steps = %q", step)
	}
}

// A check that found differences (AAM-CHK-01) is amber "Needs Attention": the weekly check corrects it, and its
// help says "Do nothing". A check that did not run (AAM-CHK-02) is as it was: red.
func TestDailyUse_CheckDifferencesChip(t *testing.T) {
	now := vwNow
	run := func(t *testing.T, fault, reason string) HeroRow {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-30 * time.Hour)})
		vwAddRun(t, env, vwRun{Status: string(status.CheckFailed), Reason: reason, Fault: fault, Started: now.Add(-7 * time.Hour)})
		return vwFYRow(t, vwHero(t, env, now, vwTargets()), "cloud", vwFY)
	}
	t.Run("differences are amber", func(t *testing.T) {
		r := run(t, faults.CodeCHK01, "differences")
		if r.Colour != ColourAmber || !strings.HasPrefix(r.Text, "Copied. The daily check found differences.") {
			t.Errorf("row = %s %q", r.Colour, r.Text)
		}
		if !strings.HasPrefix(r.DataAge, "Last good backup 30 hours ago") {
			t.Errorf("age = %q, want it counted from the last good backup", r.DataAge)
		}
		if c := colourChip(r.Colour); c.Word != "Needs Attention" {
			t.Errorf("chip = %q", c.Word)
		}
	})
	t.Run("a check that did not run stays red", func(t *testing.T) {
		if r := run(t, faults.CodeCHK02, "could_not_check"); r.Colour != ColourRed {
			t.Errorf("row = %s %q, want red", r.Colour, r.Text)
		}
	})
	t.Run("the copy of the check is not an overdue backup", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-40 * time.Hour)}) // over the overdue limit
		vwAddRun(t, env, vwRun{Status: string(status.CheckFailed), Reason: "differences", Started: now.Add(-7 * time.Hour)})
		if r := vwFYRow(t, vwHero(t, env, now, vwTargets()), "cloud", vwFY); r.Colour != ColourAmber {
			t.Errorf("row = %s %q, want amber (the copy was 7 hours ago)", r.Colour, r.Text)
		}
	})
}

// A partial run that ran out of time says what happens next.
func TestDailyUse_PartialText(t *testing.T) {
	reason := "time_limit"
	r := store.Run{Status: string(status.Partial), StatusReason: &reason}
	if got := runLabel(r, runDetail{}); got != "Not complete: the backup ran out of time. It continues in the next backup." {
		t.Errorf("label = %q", got)
	}
}

// One name for the stop-folder button everywhere: no source file, template or document of the product has the
// old second name.
func TestDailyUse_OneStopFolderName(t *testing.T) {
	const old = "Accept And Stop Backing Up"
	root := filepath.Join("..", "..") // v2
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "third_party" || d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, "daily_use_fixes_test.go") || strings.HasPrefix(d.Name(), "golden") {
			return nil
		}
		switch filepath.Ext(p) {
		case ".go", ".html", ".iss", ".tmpl", ".txt", ".md":
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(string(b), old) {
				t.Errorf("%s still has %q", p, old)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range decisionButtonTexts {
		if strings.HasPrefix(name, "Accept") {
			t.Errorf("decisionButtonTexts has %q", name)
		}
	}
	// A step in the catalogue that presses the button names it as the card does.
	r := faults.Render(faults.CodeSRC03, map[string]string{"retire_button": "yes"})
	if !strings.Contains(strings.Join(r.Steps, " "), `"Stop Backing Up This Folder (Keep The Backup)"`) {
		t.Errorf("SRC-03 steps = %q", r.Steps)
	}
}

// W-08: a step on the dashboard does not say "on the dashboard" after the name of a button on the card. The email
// keeps it: the reader of an email is not on the dashboard.
func TestDailyUse_W08_NoDashboardAfterButton(t *testing.T) {
	web := faults.RenderFor(faults.CodeDST09, map[string]string{"target": "nas"}, faults.SurfaceWeb)
	mail := faults.Render(faults.CodeDST09, map[string]string{"target": "nas"})
	if strings.Contains(strings.Join(web.Steps, " "), "on the dashboard") {
		t.Errorf("web steps = %q", web.Steps)
	}
	if !strings.Contains(strings.Join(mail.Steps, " "), `"Use This Destination" on the dashboard`) {
		t.Errorf("email steps = %q", mail.Steps)
	}
}

// B-13: the Confirm page names the bucket, never a gs:// address.
func TestDailyUse_B13_NoGsAddress(t *testing.T) {
	cfg := &config.Config{Cloud: config.Cloud{Bucket: "test-bucket", Prefix: "firm"}}
	if got := destAddress(cfg, "cloud"); got != " (the cloud storage test-bucket)" {
		t.Errorf("destAddress = %q", got)
	}
}

// The demo server (docs/ui/DAILY_USE_REVIEW section 3): its config gives no Settings warning that a real install
// does not give; a decision is applied, so its card changes; a report email request makes a waiting run.
func TestDailyUse_DemoConfigHasNoSettingsWarning(t *testing.T) {
	toml, _ := hstConfig(t, "fy", true)
	env := tempenv.New(t, tempenv.Options{Now: srvNow, ConfigTOML: toml})
	cfg := *env.Config
	demoShapeConfig(t, &cfg, "")
	if cfg.NAS == nil || cfg.NAS.Schedule != "daily 23:00" || cfg.Cloud.Schedule != "daily 23:00" {
		t.Fatalf("schedules = %+v / %+v, want the real defaults", cfg.NAS, cfg.Cloud)
	}
	ps := collectProblems(config.Validate(&cfg, config.DefaultEnv()))
	if len(ps.warnings) != 0 || ps.errorCount != 0 {
		t.Errorf("demo config: warnings %+v, %d errors", ps.warnings, ps.errorCount)
	}
}

func demoEnvFor(t *testing.T, state string) (*tempenv.Env, time.Time) {
	t.Helper()
	now := time.Now()
	toml, _ := hstConfig(t, "fy", true)
	env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: toml})
	if err := env.Secrets.Create(); err != nil {
		t.Fatal(err)
	}
	for _, tg := range targetNames(env.Config) {
		attBaseline(t, env, tg, now)
	}
	hstSetTime(t, env, store.KeyInstalledAt, now.Add(-30*24*time.Hour))
	for _, s := range dsStates() {
		if s.name == state {
			s.seed(dsEnv{t: t, env: env, now: now})
			return env, now
		}
	}
	t.Fatalf("no state %s", state)
	return nil, now
}

func TestDailyUse_DemoApplyDecisionChangesTheCard(t *testing.T) {
	env, now := demoEnvFor(t, "d18_new_destination")
	dr := demoRunnerOf(t, env, env.Config, now, slog.Default())
	prompts := BuildPrompts(attPromptIn(t, env, now))
	p := attPrompt(t, prompts, "P2", "nas", "")
	if len(p.Buttons) != 1 || p.Buttons[0].Text != "Use This Destination" {
		t.Fatalf("buttons = %+v", p.Buttons)
	}
	if _, err := dr.ApplyDecision(context.Background(), runner.DecisionRequest{
		Kind: p.Buttons[0].Kind, Target: "nas", FromRunID: p.Buttons[0].FromRunID, Actor: "web:admin",
	}); err != nil {
		t.Fatal(err)
	}
	prompts = BuildPrompts(attPromptIn(t, env, now))
	done := attPrompt(t, prompts, "P2b", "nas", "")
	if len(done.Buttons) != 0 || !strings.Contains(strings.Join(done.Lines, " "), "uses this destination in the next backup") {
		t.Errorf("after the decision the card = %+v, want the approved card without a button", done)
	}
}

func TestDailyUse_DemoReportEmailMakesAWaitingRun(t *testing.T) {
	env, now := demoEnvFor(t, "d01_all_good")
	dr := demoRunnerOf(t, env, env.Config, now, slog.Default())
	if _, err := dr.Enqueue(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "web:admin"}); err != nil {
		t.Fatal(err)
	}
	job := "weekly_report"
	runs, err := env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Limit: 5})
	if err != nil || len(runs) != 1 || runs[0].Status != string(status.Queued) {
		t.Fatalf("runs = %+v, %v; want one QUEUED weekly_report", runs, err)
	}
	// A second press is refused as busy, as on a real install.
	if _, err := dr.Enqueue(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "web:admin"}); err == nil {
		t.Error("a second request while one waits was accepted")
	}
}

// B-13: the backup marker of a destination is a fact for support: the Admin sees it in "For Support", a User does
// not see it at all.
func TestDailyUse_B13_MarkerOnlyForAdmin(t *testing.T) {
	env, now := demoEnvFor(t, "d01_all_good")
	const marker = "0b0a7a52-0f5b-4a3e-9d38-0d0f6c9f4a11"
	attAddRun(t, env, attRun{vwRun: vwRun{Target: "nas", Status: "BLOCKED", Reason: "target", Fault: faults.CodeDST08,
		Started: now.Add(-time.Hour),
		Detail:  `{"verdicts":[{"guard":"TARGET","code":"AAM-DST-08","metrics":{"seen_marker_id":"` + marker + `"}}]}`}})
	attIncident(t, env, attInc("blocked", "ACTION", faults.CodeDST08, "nas", "", "TARGET"))
	for role, wantMarker := range map[string]bool{roleAdmin: true, roleViewer: false} {
		page, err := statusPageFor(context.Background(), ServerDeps{Store: env.DB, Jobs: sched.Jobs}, env.Config, now,
			slog.New(slog.NewTextHandler(io.Discard, nil)), role, "")
		if err != nil {
			t.Fatal(err)
		}
		body, err := renderPage("status", page)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(body), marker); got != wantMarker {
			t.Errorf("role %s: marker shown = %v, want %v", role, got, wantMarker)
		}
		if wantMarker && !strings.Contains(string(body), "For Support") {
			t.Errorf("role %s: no For Support fold-out", role)
		}
	}
}

// AAM-LCK-01 is an ACTION fault (the person must close the program): its card says "Needs Your Action" and its
// one-line row is a red "Needs Action" chip (the word of the card in P287 (8)) (P287 (8)). Only a warning or information item
// says the amber "Note" (release review 2026-12-14).
func TestLockedPromptNoteFollowsIncidentKind(t *testing.T) {
	act := lockedPrompts(PromptInput{}, store.Incident{FaultCode: faults.CodeLCK01, Kind: "ACTION", Target: "nas"})[0]
	warn := lockedPrompts(PromptInput{}, store.Incident{FaultCode: faults.CodeLCK01, Kind: "WARNING", Target: "nas"})[0]
	if act.Note || !warn.Note {
		t.Fatalf("Note: ACTION %v (want false), WARNING %v (want true)", act.Note, warn.Note)
	}
	views := promptViews([]Prompt{act, warn})
	items := actionList(views, []problemView{{Key: "w", Tone: "warn"}}, "")
	tags := map[string]string{}
	for _, it := range items {
		tags[it.Key] = it.Chip + " " + it.Tag
	}
	if got := tags[views[0].Key]; got != "bad Needs Action" {
		t.Errorf("ACTION LCK-01 row = %q, want bad Needs Action", got)
	}
	if got := tags["w"]; got != "warn Note" {
		t.Errorf("warning problem row = %q, want warn Note", got)
	}
	b, err := os.ReadFile(filepath.Join("testdata", "dashboard", "d13_files_skipped.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `aria-hidden="true">Note</p>`) {
		t.Error("d13: the LCK-01 card must not carry the Note eyebrow")
	}
}

// The card of an open problem follows the same rule: a warning or information incident says "Note", an ACTION
// incident that is the only item says "Needs Your Action".
func TestProblemCardEyebrowFollowsKind(t *testing.T) {
	for _, c := range []struct{ tone, want, not string }{
		{"warn", `aria-hidden="true">Note</p>`, "Needs Your Action</p>"},
		{"bad", `aria-hidden="true">Needs Your Action</p>`, ">Note</p>"},
	} {
		page := statusPage{Actions: actionList(nil, []problemView{{Key: "k", Title: "T", Tone: c.tone}}, "")}
		b, err := renderPage("status", page)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); !strings.Contains(s, c.want) || strings.Contains(s, c.not) {
			t.Errorf("tone %s: want %q and not %q", c.tone, c.want, c.not)
		}
	}
}
