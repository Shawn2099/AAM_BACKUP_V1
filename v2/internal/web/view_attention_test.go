package web

// Tests for the M5-C07 scope of the status page (17 s6.7): the previous and next FY hero rows and the
// grey retired line (s6.7.1, WEB-409, 412..414), the Needs-attention decision prompts (s6.7.3,
// WEB-420..424, 426), the banners (s6.7.5, WEB-427), the progress text (s6.7.4, WEB-428), the status
// page as a component (WEB-429) and the done messages (WEB-430).
//
// Not here: WEB-415..419 (strip) are in view_test.go under M5-C06 and are green there; they are not
// repeated. WEB-425 (P6 / P6b) is M6 (17 s13.5) and is skipped. WEB-426 still lists the P6 button
// text, so it stays red until P6 lands.
//
// Data comes from the real SQLite store (tempenv) and the fixed clocks of view_test.go. Helpers are
// reused by name: vwIST, vwNow, vwEnv, vwSetup, vwBaseline, vwRun, vwAddRun, vwHero, vwFYRow,
// vwWantRow, vwStripRuns, vwFaultTitle, vwTargets, vwFY, faultSRC02; srvEnv, srvReq, srvSessViewer and
// tlsLogger from the other test files.
//
// The STUB block at the end of this file is compile-only. Its answers are empty on purpose, so the
// tests fail on assertions until the production code exists. When it lands: move the declarations
// to view.go (or a new prompts.go and banners.go), keep the signatures the tests use, and delete the
// STUB block. Where the production API will differ (for example new fields on HeroInput instead of the
// buildHeroFY wrapper) the test helpers below are the only place to change.

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

const (
	attFY25 = "FY25-26"
	attFY27 = "FY27-28"
)

// attOldInstall is an install date before the current FY, so an absent fy_state reads as active.
var attOldInstall = vwIST(2025, time.June, 1, 9, 0, 0)

func attMD(t *testing.T, s string) fy.MonthDay {
	t.Helper()
	md, err := fy.ParseMonthDay(s)
	if err != nil {
		t.Fatalf("ParseMonthDay(%q): %v", s, err)
	}
	return md
}

// attCfg is the fy-mode config: the next FY activates on 31 Dec, the old-year deadline is 31 Mar.
func attCfg(t *testing.T) fy.Config {
	t.Helper()
	return fy.Config{Mode: fy.ModeFY, OverlapActivateOn: attMD(t, "12-31"), OldYearDeadline: attMD(t, "03-31")}
}

func attPtr[T any](v T) *T { return &v }

func attStr(s string) *string { return &s }

func attSet(t *testing.T, env *tempenv.Env, key, value string) {
	t.Helper()
	if err := env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SetSetting(context.Background(), key, value)
	}); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

// attBaseline sets baseline_since for one target 60 days before now (as vwSetup does for cloud).
func attBaseline(t *testing.T, env *tempenv.Env, target string, now time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince(target), now.Add(-60*24*time.Hour))
	}); err != nil {
		t.Fatalf("set baseline %s: %v", target, err)
	}
}

// attRun is one seeded backup row: a vwRun plus the columns the prompts read. Zero numbers are NULL.
type attRun struct {
	vwRun
	Phase    string // RUNNING rows: run phase
	Planned  int64  // planned_deletes
	Dest     int64  // dest_files
	Deleted  int64  // files_deleted
	Decision int64  // decision_id of an allow_deletes run
}

// attAddRun inserts a row through the real lifecycle (InsertRun, MarkRunning, SetPhase, MergeDetail,
// Finish). Unlike vwAddRun it keeps an empty FY (adopt_target rows have none) and sets the numbers.
func attAddRun(t *testing.T, env *tempenv.Env, r attRun) int64 {
	t.Helper()
	ctx := context.Background()
	if r.Job == "" {
		r.Job = "backup"
	}
	if r.Target == "" {
		r.Target = "cloud"
	}
	if r.Sched.IsZero() {
		r.Sched = r.Started
	}
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		nid, err := tx.InsertRun(ctx, store.NewRun{
			Job: r.Job, Target: r.Target, FY: r.FY, Trigger: "schedule",
			ScheduledFor: r.Sched, Status: "QUEUED", AppVersion: "test",
		})
		if err != nil {
			return err
		}
		id = nid
		if r.Status == "QUEUED" {
			if r.Detail != "" {
				return tx.MergeDetail(ctx, id, r.Detail)
			}
			return nil
		}
		if !r.Started.IsZero() {
			if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: r.Started, BootID: "boot-test", PID: 1}); err != nil {
				return err
			}
		}
		if r.Status == "RUNNING" {
			if r.Phase != "" {
				if err := tx.SetPhase(ctx, id, r.Phase); err != nil {
					return err
				}
			}
			if r.Detail != "" {
				return tx.MergeDetail(ctx, id, r.Detail)
			}
			return nil
		}
		ended := r.Ended
		if ended.IsZero() {
			ended = r.Sched.Add(time.Hour)
		}
		term := store.Terminal{Status: r.Status, StatusReason: r.Reason, EndedAt: ended, DetailPatch: "{}"}
		if r.Fault != "" {
			term.FaultCode = attPtr(r.Fault)
		}
		if r.Detail != "" {
			term.DetailPatch = r.Detail
		}
		if r.Planned != 0 {
			term.PlannedDeletes = attPtr(r.Planned)
		}
		if r.Dest != 0 {
			term.DestFiles = attPtr(r.Dest)
		}
		if r.Deleted != 0 {
			term.FilesDeleted = attPtr(r.Deleted)
		}
		if err := tx.Finish(ctx, id, term); err != nil {
			return err
		}
		if r.Decision != 0 {
			return tx.SetDecisionID(ctx, id, r.Decision)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed run %+v: %v", r, err)
	}
	return id
}

// attInc is an open incident for (class, target, fy). guard "" means no guard.
func attInc(class, kind, code, target, fy, guard string) store.Incident {
	inc := store.Incident{
		Key: class + "|" + target + "|" + fy + "|" + code + "|" + guard, Class: class, Kind: kind,
		FaultCode: code, Target: target, FY: fy, Job: "backup", OpenedAt: vwNow.Add(-2 * time.Hour),
	}
	if guard != "" {
		inc.Guard = attStr(guard)
	}
	return inc
}

func attIncident(t *testing.T, env *tempenv.Env, inc store.Incident) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.PutIncident(ctx, inc)
	}); err != nil {
		t.Fatalf("put incident %s: %v", inc.Key, err)
	}
}

// attDecision seeds one decision row and returns its ID.
func attDecision(t *testing.T, env *tempenv.Env, d store.Decision) int64 {
	t.Helper()
	id, err := env.DB.CreateDecision(context.Background(), d)
	if err != nil {
		t.Fatalf("create decision %s: %v", d.Kind, err)
	}
	return id
}

// attHeroInput loads the hero snapshot the way the status handler does (17 s6.7): backup rows, open
// incidents and every stored setting.
func attHeroInput(t *testing.T, env *tempenv.Env, now time.Time) HeroInput {
	t.Helper()
	ctx := context.Background()
	job := "backup"
	runs, err := env.DB.ListRuns(ctx, store.RunFilter{Job: &job, Limit: 1000})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	incs, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil {
		t.Fatalf("OpenIncidents: %v", err)
	}
	settings, err := env.DB.SettingsWithPrefix(ctx, "")
	if err != nil {
		t.Fatalf("SettingsWithPrefix: %v", err)
	}
	return HeroInput{Now: now, Targets: vwTargets(), Settings: settings, Runs: runs, Incidents: incs}
}

// attHeroFY builds the hero with the previous and next FY rows (17 s6.7.1) for the cloud target.
func attHeroFY(t *testing.T, env *tempenv.Env, now time.Time, cfg fy.Config, installed time.Time) heroFYResult {
	t.Helper()
	return buildHeroFY(heroFYInput{HeroInput: attHeroInput(t, env, now), FY: cfg, InstalledAt: installed})
}

// attPrompt returns the prompt with the given code for (target, fy), or fails the test.
func attPrompt(t *testing.T, ps []Prompt, code, target, fy string) Prompt {
	t.Helper()
	for _, p := range ps {
		if p.Code == code && p.Target == target && p.FY == fy {
			return p
		}
	}
	t.Fatalf("no prompt %s target=%s fy=%q; prompts=%+v", code, target, fy, ps)
	return Prompt{}
}

// attWantButtons compares the button list of a prompt field by field.
func attWantButtons(t *testing.T, got []Button, want ...Button) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("buttons = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("button %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// attNoButtons asserts a prompt renders no buttons (info only).
func attNoButtons(t *testing.T, p Prompt) {
	t.Helper()
	if len(p.Buttons) != 0 {
		t.Errorf("prompt %s has buttons %+v, want none", p.Code, p.Buttons)
	}
}

// attText joins the number lines of a prompt for substring checks.
func attText(p Prompt) string {
	return strings.Join(p.Lines, "\n")
}

// ---------------------------------------------------------------------------
// Hero: previous and next FY rows, retired line (17 s6.7.1). WEB-409, 412, 413.
// ---------------------------------------------------------------------------

// WEB-409: previous FY held (no good final run) -> red rule 2, before the no-backup rule.
func TestWEB409_HeldPreviousFY(t *testing.T) {
	env := vwSetup(t, vwNow)
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
	attSet(t, env, store.KeyFYState("cloud", attFY25), "held")
	attSet(t, env, store.KeyFinalDeadline("cloud", attFY25), "2026-11-27")

	res := attHeroFY(t, env, vwNow, attCfg(t), attOldInstall)
	row := vwFYRow(t, res.Hero, "cloud", attFY25)
	vwWantRow(t, row, "FY25-26 (last year)", ColourRed,
		"Final backup of FY25-26 never succeeded: decision needed", "")
}

// WEB-412: fy mode, 31 Dec 2026 with the overlap on 31 Dec. Rows are current, previous, next, in that
// order after the whole-drive row. All three have a good row, so all are green and "Protected".
func TestWEB412_FYRowsOrder(t *testing.T) {
	now := vwIST(2026, time.December, 31, 10, 0, 0)
	env := vwEnv(t, now)
	attBaseline(t, env, "cloud", now)
	for _, name := range []string{vwFY, attFY25, attFY27} {
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: name, Started: now.Add(-20 * time.Hour)}})
	}
	attSet(t, env, store.KeyFYState("cloud", attFY25), "active")
	attSet(t, env, store.KeyFYActiveSince("cloud", attFY25), "2026-04-01T00:00:00+05:30")
	attSet(t, env, store.KeyFinalDeadline("cloud", attFY25), "2027-03-31")

	res := attHeroFY(t, env, now, attCfg(t), attOldInstall)
	var labels []string
	for _, r := range res.Rows {
		if r.Target != "cloud" || r.Kind != "fy" {
			continue
		}
		labels = append(labels, r.Label)
		if r.Colour != ColourGreen || r.Text != "Protected" {
			t.Errorf("row %q = %s %q, want green Protected", r.Label, r.Colour, r.Text)
		}
	}
	want := []string{"FY26-27 (this year)", "FY25-26 (last year)", "FY27-28 (next year)"}
	if !reflect.DeepEqual(labels, want) {
		t.Errorf("fy row labels = %q, want %q", labels, want)
	}
}

// WEB-413: previous FY retired -> no hero row for it; one grey line from fy_retired_at under the hero.
func TestWEB413_RetiredPreviousFY(t *testing.T) {
	env := vwSetup(t, vwNow)
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
	attSet(t, env, store.KeyFYState("cloud", attFY25), "retired")
	attSet(t, env, store.KeyFYRetiredAt("cloud", attFY25), "2026-08-03T10:00:00+05:30")

	res := attHeroFY(t, env, vwNow, attCfg(t), attOldInstall)
	var fyRows int
	for _, r := range res.Rows {
		if r.Kind == "fy" {
			fyRows++
			if r.FY == attFY25 {
				t.Errorf("retired FY25-26 has a hero row: %+v", r)
			}
		}
	}
	if fyRows != 1 {
		t.Errorf("fy rows = %d, want 1 (current FY only; next FY is not active)", fyRows)
	}
	want := []string{"FY25-26: retired on 3 Aug 2026, backup kept."}
	if !reflect.DeepEqual(res.RetiredLines, want) {
		t.Errorf("retired lines = %q, want %q", res.RetiredLines, want)
	}
}

// WEB-414: the overall answer above the rows, for the four combinations and the held previous FY that
// must count in the overall answer too.
func TestWEB414_OverallAnswer(t *testing.T) {
	const (
		allGreen  = "Yes. All backups are current."
		firstUp   = "Not yet: the first upload is still running."
		amberOnly = "Yes, but something needs attention."
		anyRed    = "No. Action needed."
	)
	t.Run("all green", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
		if got := vwHero(t, env, vwNow, vwTargets()).Overall; got != allGreen {
			t.Errorf("overall = %q, want %q", got, allGreen)
		}
	})
	t.Run("only first-upload amber", func(t *testing.T) {
		env := vwEnv(t, vwNow) // no baseline: first-upload state
		if got := vwHero(t, env, vwNow, vwTargets()).Overall; got != firstUp {
			t.Errorf("overall = %q, want %q", got, firstUp)
		}
	})
	t.Run("mixed amber", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "COPY_ONLY", Reason: "g3", FY: vwFY, Started: vwNow.Add(-time.Hour)}})
		if got := vwHero(t, env, vwNow, vwTargets()).Overall; got != amberOnly {
			t.Errorf("overall = %q, want %q", got, amberOnly)
		}
	})
	t.Run("any red", func(t *testing.T) {
		// A good row of last year (after the baseline, so not first upload) and none for this year:
		// the current-FY row takes rule 3.
		env := vwSetup(t, vwNow)
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: attFY25, Started: vwNow.Add(-20 * time.Hour)}})
		if got := vwHero(t, env, vwNow, vwTargets()).Overall; got != anyRed {
			t.Errorf("overall = %q, want %q", got, anyRed)
		}
	})
	t.Run("held previous FY is red", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
		attSet(t, env, store.KeyFYState("cloud", attFY25), "held")
		res := attHeroFY(t, env, vwNow, attCfg(t), attOldInstall)
		if res.Overall != anyRed {
			t.Errorf("overall = %q, want %q (held previous FY row is red)", res.Overall, anyRed)
		}
	})
}

// ---------------------------------------------------------------------------
// Decision prompts (17 s6.7.3). WEB-420..424, 426.
// ---------------------------------------------------------------------------

// WEB-420: P1 copy_only with a COPY_ONLY row planned 100 -> two buttons with the row id, cap 120 shown.
func TestWEB420_P1Prompt(t *testing.T) {
	env := vwSetup(t, vwNow)
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
	id := attAddRun(t, env, attRun{
		vwRun: vwRun{Status: "COPY_ONLY", Reason: "g3", FY: vwFY, Started: vwNow.Add(-2 * time.Hour), Fault: faults.CodeDEL01,
			Detail: `{"plan":{"top_folders":[{"path":"Photos\\2025","deletes":40}]}}`},
		Planned: 100, Dest: 5000,
	})
	attIncident(t, env, attInc("copy_only", "ACTION", faults.CodeDEL01, "cloud", vwFY, ""))

	p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P1", "cloud", vwFY)
	if want := vwFaultTitle(t, faults.CodeDEL01); p.Heading != want {
		t.Errorf("heading = %q, want %q", p.Heading, want)
	}
	attWantButtons(t, p.Buttons,
		Button{Text: "Allow cleanup", Kind: "allow_deletes", Target: "cloud", FY: vwFY, FromRunID: id, RunNow: false},
		Button{Text: "Allow cleanup and run now", Kind: "allow_deletes", Target: "cloud", FY: vwFY, FromRunID: id, RunNow: true},
	)
	text := attText(p)
	for _, want := range []string{"100 files would be deleted", "limit: 120", "Valid for 48 hours", `Photos\2025`} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt lines lack %q; lines=%q", want, p.Lines)
		}
	}
}

// WEB-421: P1b, an OPEN unexpired allow_deletes exists -> no buttons; cap 120 with 30 used -> 90 left.
func TestWEB421_P1bAllowanceOpen(t *testing.T) {
	env := vwSetup(t, vwNow)
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "COPY_ONLY", Reason: "g3", FY: vwFY, Started: vwNow.Add(-2 * time.Hour), Fault: faults.CodeDEL01}, Planned: 100})
	attIncident(t, env, attInc("copy_only", "ACTION", faults.CodeDEL01, "cloud", vwFY, ""))
	decExp := vwNow.Add(47 * time.Hour)
	decID := attDecision(t, env, store.Decision{
		Kind: "allow_deletes", Target: "cloud", FY: vwFY, State: "OPEN", CreatedBy: "web:admin",
		CreatedAt: vwNow.Add(-time.Hour), ExpiresAt: &decExp,
		ParamsJSON: `{"cap":120,"planned_real":100,"from_run_id":1,"run_now":false}`,
	})
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-time.Hour)}, Deleted: 30, Decision: decID})

	ps := BuildPrompts(attPromptIn(t, env, vwNow))
	for _, p := range ps {
		if p.Code == "P1" && len(p.Buttons) != 0 {
			t.Errorf("P1 shows buttons while an allowance is open: %+v", p.Buttons)
		}
	}
	p := attPrompt(t, ps, "P1b", "cloud", vwFY)
	attNoButtons(t, p)
	text := attText(p)
	for _, want := range []string{"Cleanup allowed by web:admin until", "up to 120 files (90 left)"} {
		if !strings.Contains(text, want) {
			t.Errorf("P1b lines lack %q; lines=%q", want, p.Lines)
		}
	}
}

// WEB-422: P2 with DST-08/09/10 shows the adopt button; P2b with an OPEN adopt_target shows text only;
// P3 (DST-07, this server) shows steps only.
func TestWEB422_AdoptAndTargetPrompts(t *testing.T) {
	seedBlocked := func(t *testing.T, env *tempenv.Env, code string) int64 {
		return attAddRun(t, env, attRun{vwRun: vwRun{Status: "BLOCKED", Reason: "target", FY: "", Fault: code, Started: vwNow.Add(-time.Hour)}})
	}
	for _, code := range []string{faults.CodeDST10, faults.CodeDST08, faults.CodeDST09} {
		t.Run("button "+code, func(t *testing.T) {
			env := vwSetup(t, vwNow)
			id := seedBlocked(t, env, code)
			attIncident(t, env, attInc("blocked", "ACTION", code, "cloud", "", "TARGET"))
			p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P2", "cloud", "")
			attWantButtons(t, p.Buttons,
				Button{Text: "Use this as the backup target", Kind: "adopt_target", Target: "cloud", FY: "", FromRunID: id})
		})
	}
	t.Run("open adopt_target shows text only (P2b)", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		seedBlocked(t, env, faults.CodeDST08)
		attIncident(t, env, attInc("blocked", "ACTION", faults.CodeDST08, "cloud", "", "TARGET"))
		attDecision(t, env, store.Decision{
			Kind: "adopt_target", Target: "cloud", FY: "", State: "OPEN", CreatedBy: "web:admin",
			CreatedAt: vwNow.Add(-time.Minute), ParamsJSON: "{}",
		})
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P2b", "cloud", "")
		attNoButtons(t, p)
		if !strings.Contains(attText(p), "Will be used as the backup target at the next backup.") {
			t.Errorf("P2b lines = %q", p.Lines)
		}
	})
	t.Run("DST-07 is steps only (P3)", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attIncident(t, env, attInc("blocked", "ACTION", faults.CodeDST07, "cloud", "", "TARGET"))
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P3", "cloud", "")
		attNoButtons(t, p)
		if len(p.Steps) == 0 {
			t.Errorf("P3 has no steps text")
		}
	})
}

// WEB-423: P4 (G1 on the previous FY) -> retire button; P4b (current FY or whole drive) -> steps only.
func TestWEB423_RetireFolderPrompts(t *testing.T) {
	t.Run("previous FY G1 shows retire button", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		id := attAddRun(t, env, attRun{vwRun: vwRun{Status: "BLOCKED", FY: attFY25, Reason: "g1", Fault: faults.CodeSRC03,
			Started: vwNow.Add(-time.Hour)}, Dest: 1234})
		attIncident(t, env, attInc("blocked", "ACTION", faults.CodeSRC03, "cloud", attFY25, "G1"))
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P4", "cloud", attFY25)
		attWantButtons(t, p.Buttons,
			Button{Text: "Retire this folder (keep the backup)", Kind: "retire_folder", Target: "cloud", FY: attFY25, FromRunID: id})
	})
	t.Run("current FY G1 is steps only (P4b)", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attIncident(t, env, attInc("blocked", "ACTION", faults.CodeSRC03, "cloud", vwFY, "G1"))
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P4b", "cloud", vwFY)
		attNoButtons(t, p)
		if len(p.Steps) == 0 {
			t.Errorf("P4b has no steps text")
		}
	})
	t.Run("whole drive G1 is steps only (P4b)", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attIncident(t, env, attInc("blocked", "ACTION", faults.CodeSRC03, "cloud", "", "G1"))
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P4b", "cloud", "")
		attNoButtons(t, p)
		if len(p.Steps) == 0 {
			t.Errorf("P4b (whole drive) has no steps text")
		}
	})
}

// WEB-424: P5, previous FY held -> "Try 7 more days" (extend_final) and "Accept and retire" (retire_folder).
func TestWEB424_HeldPrompt(t *testing.T) {
	env := vwSetup(t, vwNow)
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "FAILED", FY: attFY25, Reason: "fault", Fault: faultSRC02,
		Started: vwNow.Add(-5 * 24 * time.Hour)}})
	attSet(t, env, store.KeyFYState("cloud", attFY25), "held")
	attSet(t, env, store.KeyFinalDeadline("cloud", attFY25), "2026-11-27")

	p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P5", "cloud", attFY25)
	attWantButtons(t, p.Buttons,
		Button{Text: "Try 7 more days", Kind: "extend_final", Target: "cloud", FY: attFY25},
		Button{Text: "Accept and retire", Kind: "retire_folder", Target: "cloud", FY: attFY25},
	)
	if !strings.Contains(attText(p), "2026-11-27") {
		t.Errorf("P5 lines lack the deadline; lines=%q", p.Lines)
	}
}

// WEB-426: every prompt rendered in one scene; the button texts are exactly the seven of s6.7.3.
// Needs P6 (M6) for the last text, so this is red until P6 lands.
func TestWEB426_ButtonTexts(t *testing.T) {
	env := vwSetup(t, vwNow)
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
	// cloud: P1, P2, P5
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "COPY_ONLY", Reason: "g3", FY: vwFY, Started: vwNow.Add(-2 * time.Hour), Fault: faults.CodeDEL01}, Planned: 100})
	attIncident(t, env, attInc("copy_only", "ACTION", faults.CodeDEL01, "cloud", vwFY, ""))
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "BLOCKED", Reason: "target", FY: "", Fault: faults.CodeDST10, Started: vwNow.Add(-time.Hour)}})
	attIncident(t, env, attInc("blocked", "ACTION", faults.CodeDST10, "cloud", "", "TARGET"))
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "FAILED", FY: attFY25, Reason: "fault", Fault: faultSRC02, Started: vwNow.Add(-5 * 24 * time.Hour)}})
	attSet(t, env, store.KeyFYState("cloud", attFY25), "held")
	attSet(t, env, store.KeyFinalDeadline("cloud", attFY25), "2026-11-27")
	// nas: P4 and P6
	attAddRun(t, env, attRun{vwRun: vwRun{Target: "nas", Status: "BLOCKED", FY: attFY25, Reason: "g1", Fault: faults.CodeSRC03, Started: vwNow.Add(-time.Hour)}, Dest: 1234})
	attIncident(t, env, attInc("blocked", "ACTION", faults.CodeSRC03, "nas", attFY25, "G1"))
	attIncident(t, env, attInc("retired_changed", "WARNING", faults.CodeFY02, "nas", attFY25, ""))

	want := []string{
		"Allow cleanup",
		"Allow cleanup and run now",
		"Use this as the backup target",
		"Retire this folder (keep the backup)",
		"Try 7 more days",
		"Accept and retire",
		"Back up this FY for 7 more days",
	}
	got := map[string]int{}
	for _, p := range BuildPrompts(attPromptIn(t, env, vwNow)) {
		for _, b := range p.Buttons {
			got[b.Text]++
		}
	}
	for _, w := range want {
		if got[w] != 1 {
			t.Errorf("button %q rendered %d times, want 1", w, got[w])
		}
	}
	if len(got) != len(want) {
		t.Errorf("button texts = %v, want exactly the seven of s6.7.3", got)
	}
}

// attPromptIn loads the prompt snapshot: incidents, runs, OPEN decisions with their usage, and settings.
func attPromptIn(t *testing.T, env *tempenv.Env, now time.Time) PromptInput {
	t.Helper()
	ctx := context.Background()
	runs := vwStripRuns(t, env)
	incs, err := env.DB.OpenIncidents(ctx, nil)
	if err != nil {
		t.Fatalf("OpenIncidents: %v", err)
	}
	decs, err := env.DB.ListOpenDecisions(ctx)
	if err != nil {
		t.Fatalf("ListOpenDecisions: %v", err)
	}
	used := map[int64]int64{}
	for _, d := range decs {
		if d.Kind != "allow_deletes" {
			continue
		}
		n, err := env.DB.DeletedUnderDecision(ctx, d.ID)
		if err != nil {
			t.Fatalf("DeletedUnderDecision: %v", err)
		}
		used[d.ID] = n
	}
	settings, err := env.DB.SettingsWithPrefix(ctx, "")
	if err != nil {
		t.Fatalf("SettingsWithPrefix: %v", err)
	}
	return PromptInput{Now: now, Settings: settings, Incidents: incs, Runs: runs, Decisions: decs, DeletedUnder: used}
}

// ---------------------------------------------------------------------------
// Banners (17 s6.7.5). WEB-427.
// ---------------------------------------------------------------------------

// WEB-427: mail, clock and restore banners, each on its own, the garbage cases, and the order.
func TestWEB427_Banners(t *testing.T) {
	const (
		mailText = "Mail is not working: Gmail rejected the app password. Create a new app password and paste it in Settings."
		mailSkew = "The server clock is wrong by about 3700 s. Backups and year changes are stopped until it is fixed."
		restored = "The backup history was restored from aam.pre-003.db at startup. A few recent entries may be missing. Saving Settings once hides this message."
	)
	const since = "2026-11-27T10:00:00+05:30"
	mail01 := `{"code":"AAM-MAIL-01","since":"` + since + `"}`
	mail02 := `{"code":"AAM-MAIL-02","since":"` + since + `"}`
	skewed := `{"result":"SKEWED","at":"` + since + `","skew_s":3700}`
	clockOK := `{"result":"OK","at":"` + since + `","skew_s":0}`

	run := func(t *testing.T, s map[string]string) ([]Banner, string) {
		t.Helper()
		logger, logs := tlsLogger()
		return BuildBanners(BannerInput{Settings: s}, logger), logs.String()
	}

	t.Run("MAIL-01", func(t *testing.T) {
		got, _ := run(t, map[string]string{"mail_banner": mail01})
		if len(got) != 1 || got[0].Colour != ColourRed || got[0].Text != mailText || got[0].Link != "/settings#mail" {
			t.Errorf("banners = %+v, want one red MAIL-01 banner linking /settings#mail", got)
		}
	})
	t.Run("MAIL-02", func(t *testing.T) {
		got, _ := run(t, map[string]string{"mail_banner": mail02})
		if len(got) != 1 || got[0].Colour != ColourRed {
			t.Fatalf("banners = %+v, want one red MAIL-02 banner", got)
		}
		txt := got[0].Text
		if !strings.HasPrefix(txt, "Mail could not be sent since ") ||
			!strings.HasSuffix(txt, ". Check the internet connection; the next good mail clears this.") {
			t.Errorf("MAIL-02 text = %q", txt)
		}
	})
	t.Run("garbage mail_banner: no banner and one WARN", func(t *testing.T) {
		got, logs := run(t, map[string]string{"mail_banner": "{not json"})
		if len(got) != 0 {
			t.Errorf("banners = %+v, want none", got)
		}
		if n := strings.Count(logs, "level=WARN"); n != 1 {
			t.Errorf("WARN lines = %d, want 1; log=%q", n, logs)
		}
	})
	t.Run("clock SKEWED", func(t *testing.T) {
		got, _ := run(t, map[string]string{"clock_last": skewed})
		if len(got) != 1 || got[0].Colour != ColourRed || got[0].Text != mailSkew {
			t.Errorf("banners = %+v, want one red clock banner", got)
		}
	})
	t.Run("clock OK", func(t *testing.T) {
		got, _ := run(t, map[string]string{"clock_last": clockOK})
		if len(got) != 0 {
			t.Errorf("banners = %+v, want none", got)
		}
	})
	t.Run("db restored", func(t *testing.T) {
		got, _ := run(t, map[string]string{"db_restored_from": "aam.pre-003.db"})
		if len(got) != 1 || got[0].Colour != ColourAmber || got[0].Text != restored {
			t.Errorf("banners = %+v, want one amber restore banner", got)
		}
	})
	t.Run("order mail, clock, restore", func(t *testing.T) {
		got, _ := run(t, map[string]string{
			"db_restored_from": "aam.pre-003.db", "clock_last": skewed, "mail_banner": mail01,
		})
		if len(got) != 3 || got[0].Text != mailText || got[1].Text != mailSkew || got[2].Text != restored {
			t.Errorf("banners = %+v, want mail, clock, restore in that order", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Progress text (17 s6.7.4). WEB-428.
// ---------------------------------------------------------------------------

// WEB-428: 1 GiB of 4 GiB shows 25%; a total of 0 shows no percent.
func TestWEB428_ProgressPercent(t *testing.T) {
	seed := func(t *testing.T, total int64) []ProgressRow {
		t.Helper()
		env := vwEnv(t, vwNow)
		upd := vwNow.Add(-20 * time.Second).Format(time.RFC3339)
		detail := fmt.Sprintf(`{"progress":{"bytes":%d,"total_bytes":%d,"transfers":12,"total_transfers":40,"updated_at":"%s"}}`,
			int64(1)<<30, total, upd)
		attAddRun(t, env, attRun{vwRun: vwRun{Status: "RUNNING", FY: vwFY, Started: vwNow.Add(-10 * time.Minute), Detail: detail}, Phase: "transfer"})
		return BuildProgress(vwStripRuns(t, env), vwNow)
	}
	t.Run("25 percent", func(t *testing.T) {
		rows := seed(t, int64(4)<<30)
		if len(rows) != 1 {
			t.Fatalf("progress rows = %d, want 1", len(rows))
		}
		if rows[0].Heading != "cloud FY26-27: Copying" {
			t.Errorf("heading = %q, want %q", rows[0].Heading, "cloud FY26-27: Copying")
		}
		if !strings.Contains(rows[0].Detail, "(25%)") {
			t.Errorf("detail = %q, want a 25%% figure", rows[0].Detail)
		}
	})
	t.Run("total 0 shows no percent", func(t *testing.T) {
		rows := seed(t, 0)
		if len(rows) != 1 {
			t.Fatalf("progress rows = %d, want 1", len(rows))
		}
		if strings.Contains(rows[0].Detail, "%") {
			t.Errorf("detail = %q, want no percent when total_bytes is 0", rows[0].Detail)
		}
	})
}

// ---------------------------------------------------------------------------
// Status page as a component (17 s6.7). WEB-429.
// ---------------------------------------------------------------------------

// attStatusEnv is newSrvEnv with the real route table, so GET /status reaches the status handler.
// It is written out here because newSrvEnv takes the routes already built.
func attStatusEnv(t *testing.T) *srvEnv {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: srvNow})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	key, err := env.Secrets.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey: %v", err)
	}
	logger, logs := tlsLogger()
	e := &srvEnv{env: env, key: key, logs: logs, runner: &srvRunner{}}
	d := ServerDeps{
		Paths:   env.Paths,
		Store:   env.DB,
		Secrets: env.Secrets,
		Runner:  e.runner,
		Restart: func() error {
			e.restarts++
			return nil
		},
		Now:  func() time.Time { return srvNow },
		Log:  logger,
		Rand: rand.Reader,
	}
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e.srv = srv
	return e.ready(t)
}

// WEB-429: GET /status as a viewer answers 200 with the hero, the prompts, the version and 30 strip
// boxes per target (each box links to /runs?target=<t>).
func TestWEB429_StatusPageComponent(t *testing.T) {
	t.Skip("DEFERRED to M5-C09 (status handler)")
	e := attStatusEnv(t)
	env := e.env
	now := srvNow
	for _, tg := range []string{"cloud", "nas"} {
		attBaseline(t, env, tg, now)
		attAddRun(t, env, attRun{vwRun: vwRun{Target: tg, Status: "SUCCESS", FY: vwFY, Started: now.Add(-20 * time.Hour)}})
	}
	attAddRun(t, env, attRun{vwRun: vwRun{Status: "COPY_ONLY", Reason: "g3", FY: vwFY, Started: now.Add(-2 * time.Hour), Fault: faults.CodeDEL01}, Planned: 100})
	attIncident(t, env, attInc("copy_only", "ACTION", faults.CodeDEL01, "cloud", vwFY, ""))

	rec := e.do(t, srvReq{method: http.MethodGet, path: "/status", sess: srvSessViewer})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Am I protected?",
		"Yes, but something needs attention.",
		"Allow cleanup",
		"Last updated",
		buildinfo.Version,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("status page lacks %q", want)
		}
	}
	for _, tg := range []string{"cloud", "nas"} {
		if n := strings.Count(body, `href="/runs?target=`+tg+`"`); n != 30 {
			t.Errorf("strip boxes for %s = %d, want 30", tg, n)
		}
	}
}

// ---------------------------------------------------------------------------
// Done messages (17 s6.7). WEB-430.
// ---------------------------------------------------------------------------

// WEB-430: each known done value shows its line; an unknown value shows nothing.
func TestWEB430_DoneMessages(t *testing.T) {
	known := []struct{ done, want string }{
		{"allow_deletes", "Saved: cleanup allowed for 48 hours."},
		{"allowed_run_now", "Saved: cleanup allowed; a backup was started."},
		{"allowed_queued", "Saved: cleanup allowed. A backup is already waiting or running; the next backup uses the permission."},
		{"adopt_target", "Saved: this is now the backup target. The next backup uses it."},
		{"retire_folder", "Saved: the folder is retired; its backup is kept."},
		{"extend_final", "Saved: this year is backed up for 7 more days."},
		{"run_now", "Run started."},
	}
	for _, c := range known {
		if got := DoneMessage(c.done); got != c.want {
			t.Errorf("DoneMessage(%q) = %q, want %q", c.done, got, c.want)
		}
	}
	// "saved" and "nochange" are settings-page values, not status-page ones (17 s6.11).
	for _, unknown := range []string{"", "nonsense", "saved", "nochange"} {
		if got := DoneMessage(unknown); got != "" {
			t.Errorf("DoneMessage(%q) = %q, want empty", unknown, got)
		}
	}
}
