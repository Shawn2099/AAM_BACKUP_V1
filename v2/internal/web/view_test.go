package web

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// Tests for web view models: status hero (17 s6.7.1), 30-night strip (17 s6.7.2).
// WEB-401..408, 410, 411 are the M5-C06 IDs. WEB-415..419 (strip) are in the
// C06 scope but are not in the M5.md C06 ID list and are not assigned to any
// other chunk; they are included here and flagged in the report.
//
// Data comes from a real SQLite store (tempenv) loaded the way the status handler
// loads its snapshot. Clocks are fixed.

const (
	vwFY      = "FY26-27"
	vwFYLabel = "FY26-27 (This Year)"
)

func vwIST(y int, mo time.Month, d, h, mi, s int) time.Time {
	return time.Date(y, mo, d, h, mi, s, 0, buildinfo.IST())
}

// vwNow is 28 Nov 2026 18:00 IST (FY26-27).
var vwNow = vwIST(2026, time.November, 28, 18, 0, 0)

func vwEnv(t *testing.T, now time.Time) *tempenv.Env {
	t.Helper()
	return tempenv.New(t, tempenv.Options{Now: now})
}

func vwTargets() []HeroTarget {
	return []HeroTarget{{Name: "cloud", SourcePath: `D:\Data`, Schedule: "daily 18:00", MaxHours: 6}}
}

// vwBaseline sets baseline_since:cloud through the real settings writer.
func vwBaseline(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	err := env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SetTime(context.Background(), store.KeyBaselineSince("cloud"), at)
	})
	if err != nil {
		t.Fatalf("set baseline: %v", err)
	}
}

// vwRun describes one backup row to seed. Zero Started means never started.
type vwRun struct {
	Job, Target, FY string
	Status, Reason  string
	Fault           string
	Sched, Started  time.Time
	Ended           time.Time
	Detail          string // JSON patch (merged for QUEUED/RUNNING, Finish patch for terminal)
}

// vwAddRun inserts a row and drives it through the real lifecycle
// (InsertRun -> MarkRunning -> Finish) so started_at, ended_at and detail are set as in production.
func vwAddRun(t *testing.T, env *tempenv.Env, r vwRun) int64 {
	t.Helper()
	ctx := context.Background()
	if r.Job == "" {
		r.Job = "backup"
	}
	if r.Target == "" {
		r.Target = "cloud"
	}
	if r.FY == "" {
		r.FY = vwFY
	}
	if r.Status == "" {
		r.Status = "QUEUED"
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
		switch r.Status {
		case "QUEUED":
			if r.Detail != "" {
				return tx.MergeDetail(ctx, id, r.Detail)
			}
			return nil
		case "RUNNING":
			if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: r.Started, BootID: "boot-test", PID: 1}); err != nil {
				return err
			}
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
		ended := r.Ended
		if ended.IsZero() {
			ended = r.Sched.Add(time.Hour)
		}
		var fault *string
		if r.Fault != "" {
			fault = &r.Fault
		}
		patch := r.Detail
		if patch == "" {
			patch = "{}"
		}
		return tx.Finish(ctx, id, store.Terminal{
			Status: r.Status, StatusReason: r.Reason, FaultCode: fault,
			EndedAt: ended, DetailPatch: patch,
		})
	})
	if err != nil {
		t.Fatalf("seed run %+v: %v", r, err)
	}
	return id
}

// vwHero loads the snapshot from SQLite the way the status handler does and builds the hero.
func vwHero(t *testing.T, env *tempenv.Env, now time.Time, targets []HeroTarget) Hero {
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
	settings := map[string]string{}
	for _, tg := range targets {
		k := store.KeyBaselineSince(tg.Name)
		v, ok, err := env.DB.GetSetting(ctx, k)
		if err != nil {
			t.Fatalf("GetSetting: %v", err)
		}
		if ok {
			settings[k] = v
		}
	}
	return BuildHero(HeroInput{Now: now, Targets: targets, Settings: settings, Runs: runs, Incidents: incs})
}

func vwFYRow(t *testing.T, h Hero, target, fyName string) HeroRow {
	t.Helper()
	for _, r := range h.Rows {
		if r.Target == target && r.Kind == "fy" && r.FY == fyName {
			return r
		}
	}
	t.Fatalf("no fy row target=%s fy=%s; rows=%+v", target, fyName, h.Rows)
	return HeroRow{}
}

func vwWholeRow(t *testing.T, h Hero, target string) HeroRow {
	t.Helper()
	for _, r := range h.Rows {
		if r.Target == target && r.Kind == "whole_drive" {
			return r
		}
	}
	t.Fatalf("no whole_drive row target=%s; rows=%+v", target, h.Rows)
	return HeroRow{}
}

func vwWantRow(t *testing.T, r HeroRow, label string, colour Colour, text, dataAge string) {
	t.Helper()
	if r.Label != label {
		t.Errorf("label = %q, want %q", r.Label, label)
	}
	if r.Colour != colour {
		t.Errorf("colour = %q, want %q (text %q)", r.Colour, colour, r.Text)
	}
	if r.Text != text {
		t.Errorf("text = %q, want %q", r.Text, text)
	}
	if dataAge != "" && r.DataAge != dataAge {
		t.Errorf("data age = %q, want %q", r.DataAge, dataAge)
	}
}

// vwSetup seeds the common baseline (cloud baseline 60 days before now).
func vwSetup(t *testing.T, now time.Time) *tempenv.Env {
	t.Helper()
	env := vwEnv(t, now)
	vwBaseline(t, env, now.Add(-60*24*time.Hour))
	return env
}

// WEB-401: good row 20 h ago, daily 18:00, max 6 h -> green "Safe".
func TestWEB401_HeroGreen(t *testing.T) {
	now := vwNow
	env := vwSetup(t, now)
	vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-20 * time.Hour)})

	h := vwHero(t, env, now, vwTargets())
	r := vwFYRow(t, h, "cloud", vwFY)
	vwWantRow(t, r, vwFYLabel, ColourGreen, "Safe", "Last backup 20 hours ago (AAM Backup backs up every 24 hours)")

	w := vwWholeRow(t, h, "cloud")
	if w.Colour != ColourGreen || w.Text != "Safe" {
		t.Errorf("whole drive row = %s %q, want green Safe", w.Colour, w.Text)
	}
}

// WEB-402: overdue boundary. Overdue when age > period(24h) + max_hours(6h) + grace(2h) = 32h.
func TestWEB402_OverdueBoundary(t *testing.T) {
	now := vwNow
	limit := 32 * time.Hour

	t.Run("exactly_32h_is_green", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-limit)})
		h := vwHero(t, env, now, vwTargets())
		vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourGreen, "Safe", "Last backup 32 hours ago (AAM Backup backs up every 24 hours)")
	})

	t.Run("one_second_under_is_green", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-limit + time.Second)})
		h := vwHero(t, env, now, vwTargets())
		r := vwFYRow(t, h, "cloud", vwFY)
		if r.Colour != ColourGreen || r.Text != "Safe" {
			t.Errorf("row = %s %q, want green Safe", r.Colour, r.Text)
		}
	})

	t.Run("one_second_over_is_red", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-limit - time.Second)})
		h := vwHero(t, env, now, vwTargets())
		r := vwFYRow(t, h, "cloud", vwFY)
		// Age text per 17 s6.7.1 rule: "<n> h" below 48 h, floored.
		if r.Colour != ColourRed || !strings.HasPrefix(r.Text, "Not backed up for 32 hours. ") ||
			!strings.HasSuffix(r.Text, "Make sure that the main server stays on at night. Then press Run Backup Now.") {
			t.Errorf("row = %s %q, want red %q", r.Colour, r.Text, "Not backed up for 32 hours")
		}
	})

	// Trial box 2026-12-17: the server was on and the NAS backup failed with AAM-DST-11. The row must name
	// that fault, not tell the person to keep the server on.
	t.Run("failed_after_good_names_the_fault", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-limit - time.Hour)})
		vwAddRun(t, env, vwRun{Status: "FAILED", Reason: "fault", Fault: "AAM-DST-11", Started: now.Add(-8 * time.Hour)})
		h := vwHero(t, env, now, vwTargets())
		r := vwFYRow(t, h, "cloud", vwFY)
		want := "Not backed up for 33 hours. The last backup did not complete: NAS is full."
		if r.Colour != ColourRed || r.Text != want {
			t.Errorf("row = %s %q, want red %q", r.Colour, r.Text, want)
		}
	})

	t.Run("missed_after_good_keeps_server_advice", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-limit - time.Hour)})
		vwAddRun(t, env, vwRun{Status: "MISSED", Reason: "gap", Started: now.Add(-8 * time.Hour)})
		h := vwHero(t, env, now, vwTargets())
		r := vwFYRow(t, h, "cloud", vwFY)
		if r.Colour != ColourRed || !strings.HasSuffix(r.Text, "Make sure that the main server stays on at night. Then press Run Backup Now.") {
			t.Errorf("row = %s %q, want red with the server advice", r.Colour, r.Text)
		}
	})
}

// WEB-403: weekly sun 06:00 uses a 168 h period. A 5-day-old row is green
// (a daily period would make it red).
func TestWEB403_WeeklyPeriod(t *testing.T) {
	now := vwNow
	env := vwSetup(t, now)
	vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-120 * time.Hour)})
	targets := []HeroTarget{{Name: "cloud", SourcePath: `D:\Data`, Schedule: "weekly sun 06:00", MaxHours: 6}}

	h := vwHero(t, env, now, targets)
	vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourGreen, "Safe", "Last backup 5 days ago (AAM Backup backs up every 7 days)")
}

// WEB-404: monthly period is Next - Latest, so 28 days in Feb 2027 and 29 days in Feb 2028.
func TestWEB404_MonthlyPeriod(t *testing.T) {
	targets := []HeroTarget{{Name: "cloud", SourcePath: `D:\Data`, Schedule: "monthly 1 08:30", MaxHours: 6}}

	t.Run("feb_2027_is_28_days", func(t *testing.T) {
		now := vwIST(2027, time.February, 10, 18, 0, 0)
		env := vwEnv(t, now)
		vwBaseline(t, env, now.Add(-60*24*time.Hour))
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-24 * time.Hour)})
		h := vwHero(t, env, now, targets)
		vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourGreen, "Safe", "Last backup 24 hours ago (AAM Backup backs up every 28 days)")
	})

	t.Run("feb_2028_is_29_days", func(t *testing.T) {
		now := vwIST(2028, time.February, 10, 18, 0, 0)
		env := vwEnv(t, now)
		vwBaseline(t, env, now.Add(-60*24*time.Hour))
		vwAddRun(t, env, vwRun{FY: "FY27-28", Status: "SUCCESS", Started: now.Add(-24 * time.Hour)})
		h := vwHero(t, env, now, targets)
		vwWantRow(t, vwFYRow(t, h, "cloud", "FY27-28"), "FY27-28 (This Year)", ColourGreen, "Safe", "Last backup 24 hours ago (AAM Backup backs up every 29 days)")
	})
}

// WEB-405: no good row since baseline; numbers from the newest row that carries detail.first_upload.
// 100 GiB total, 37.6 GiB done -> "62.4 GiB left". A newer FAILED row without the detail must not hide the numbers.
func TestWEB405_FirstUploadNumbers(t *testing.T) {
	const gib = int64(1) << 30
	now := vwNow
	env := vwSetup(t, now)
	total := 100 * gib
	doneGiB := 37.6
	done := int64(doneGiB * float64(gib))
	patch := fmt.Sprintf(`{"first_upload":{"session":1,"bytes_done":%d,"bytes_total":%d}}`, done, total)
	vwAddRun(t, env, vwRun{Status: "PARTIAL", Reason: "first_upload", Started: now.Add(-30 * time.Hour), Detail: patch})
	vwAddRun(t, env, vwRun{Status: "FAILED", Reason: "fault", Fault: "AAM-SRC-02", Started: now.Add(-2 * time.Hour)})

	h := vwHero(t, env, now, vwTargets())
	vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourAmber, "AAM Backup is making the first backup. 62.4 GB is left to copy.", "")
}

// WEB-406: no terminal first-upload numbers; a RUNNING row's progress gives 10 GiB total, 4 GiB done -> "6.0 GiB left".
func TestWEB406_FirstUploadFromProgress(t *testing.T) {
	const gib = int64(1) << 30
	now := vwNow
	env := vwSetup(t, now)
	patch := fmt.Sprintf(`{"progress":{"bytes":%d,"total_bytes":%d}}`, 4*gib, 10*gib)
	vwAddRun(t, env, vwRun{Status: "RUNNING", Started: now.Add(-10 * time.Minute), Detail: patch})

	h := vwHero(t, env, now, vwTargets())
	vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourAmber, "AAM Backup is making the first backup. 6.0 GB is left to copy.", "")
}

// WEB-407: first upload with no numbers anywhere.
func TestWEB407_FirstUploadNoNumbers(t *testing.T) {
	now := vwNow
	env := vwSetup(t, now)

	h := vwHero(t, env, now, vwTargets())
	vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourAmber, "AAM Backup starts the first backup soon", "")
}

// WEB-408: a good row started 1 s before baseline_since does not count, so the target is in first-upload state.
// Control: a good row started exactly at baseline_since counts (boundary is >=).
func TestWEB408_BaselineBoundary(t *testing.T) {
	now := vwNow
	baseline := now.Add(-2 * time.Hour)

	t.Run("one_second_before_baseline_is_first_upload", func(t *testing.T) {
		env := vwEnv(t, now)
		vwBaseline(t, env, baseline)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: baseline.Add(-time.Second)})
		h := vwHero(t, env, now, vwTargets())
		vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourAmber, "AAM Backup starts the first backup soon", "")
	})

	t.Run("exactly_at_baseline_counts", func(t *testing.T) {
		env := vwEnv(t, now)
		vwBaseline(t, env, baseline)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: baseline})
		h := vwHero(t, env, now, vwTargets())
		vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourGreen, "Safe", "Last backup 2 hours ago (AAM Backup backs up every 24 hours)")
	})
}

// WEB-410: newest terminal row is FAILED (action) -> red "<status label>: <fault title>";
// newest terminal row SKIPPED_FILES (attention) -> amber with the status label.
func TestWEB410_NewestRowCategory(t *testing.T) {
	now := vwNow

	t.Run("failed_newest_is_red_with_fault_title", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-10 * time.Hour)})
		vwAddRun(t, env, vwRun{Status: "FAILED", Reason: "fault", Fault: faultSRC02, Started: now.Add(-time.Hour)})
		h := vwHero(t, env, now, vwTargets())
		want := status.Label(status.Failed, "fault", 0) + ": " + vwFaultTitle(t, faultSRC02)
		vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourRed, want, "")
	})

	t.Run("skipped_files_newest_is_amber", func(t *testing.T) {
		env := vwSetup(t, now)
		vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-10 * time.Hour)})
		vwAddRun(t, env, vwRun{Status: "SKIPPED_FILES", Started: now.Add(-time.Hour)})
		h := vwHero(t, env, now, vwTargets())
		want := status.Label(status.SkippedFiles, "", 0)
		vwWantRow(t, vwFYRow(t, h, "cloud", vwFY), vwFYLabel, ColourAmber, want, "")
	})
}

const faultSRC02 = "AAM-SRC-02"

func vwFaultTitle(t *testing.T, code string) string {
	t.Helper()
	f, ok := faults.Lookup(code)
	if !ok {
		t.Fatalf("fault %s not in catalog", code)
	}
	return f.Title
}

// WEB-411: an open incident raises the row colour. ACTION on same (target, fy) -> red;
// ACTION on other fy -> green; TARGET-guard (and stale) ACTION match every row of the target -> red.
// Spec 17 s6.7.1 also says a WARNING incident raises green to amber (sub-case added).
func TestWEB411_IncidentRaisesColour(t *testing.T) {
	now := vwNow
	ctx := context.Background()
	guardTarget := "TARGET"

	cases := []struct {
		name     string
		inc      []store.Incident
		fyColour Colour
		wholeCol Colour
	}{
		{name: "no_incident_green", fyColour: ColourGreen, wholeCol: ColourGreen},
		{
			name:     "action_same_fy_red",
			inc:      []store.Incident{{Key: "run_failed|cloud|FY26-27", Class: "run_failed", Kind: "ACTION", FaultCode: faultSRC02, Target: "cloud", FY: vwFY, Job: "backup"}},
			fyColour: ColourRed, wholeCol: ColourGreen,
		},
		{
			name:     "action_other_fy_green",
			inc:      []store.Incident{{Key: "run_failed|cloud|FY25-26", Class: "run_failed", Kind: "ACTION", FaultCode: faultSRC02, Target: "cloud", FY: "FY25-26", Job: "backup"}},
			fyColour: ColourGreen, wholeCol: ColourGreen,
		},
		{
			name:     "action_target_guard_red_all_rows",
			inc:      []store.Incident{{Key: "blocked|cloud", Class: "blocked", Kind: "ACTION", FaultCode: "AAM-DST-08", Target: "cloud", FY: "", Job: "backup", Guard: &guardTarget}},
			fyColour: ColourRed, wholeCol: ColourRed,
		},
		{
			name:     "action_stale_red_all_rows",
			inc:      []store.Incident{{Key: "stale|cloud", Class: "stale", Kind: "ACTION", FaultCode: faultSRC02, Target: "cloud", FY: "", Job: "backup"}},
			fyColour: ColourRed, wholeCol: ColourRed,
		},
		{
			name:     "warning_same_fy_amber",
			inc:      []store.Incident{{Key: "run_failed|cloud|warn", Class: "run_failed", Kind: "WARNING", FaultCode: faultSRC02, Target: "cloud", FY: vwFY, Job: "backup"}},
			fyColour: ColourAmber, wholeCol: ColourGreen,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := vwSetup(t, now)
			vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: now.Add(-2 * time.Hour)})
			for _, inc := range c.inc {
				inc.OpenedAt = now.Add(-time.Hour)
				inc.DetailJSON = "{}"
				if err := env.DB.PutIncident(ctx, inc); err != nil {
					t.Fatalf("PutIncident: %v", err)
				}
			}
			h := vwHero(t, env, now, vwTargets())
			if r := vwFYRow(t, h, "cloud", vwFY); r.Colour != c.fyColour {
				t.Errorf("fy row colour = %q, want %q (text %q)", r.Colour, c.fyColour, r.Text)
			}
			if w := vwWholeRow(t, h, "cloud"); w.Colour != c.wholeCol {
				t.Errorf("whole drive colour = %q, want %q", w.Colour, c.wholeCol)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Strip (17 s6.7.2). Not in the M5.md C06 ID list; see file header.
// ---------------------------------------------------------------------------

func vwStripRuns(t *testing.T, env *tempenv.Env) []store.Run {
	t.Helper()
	runs, err := env.DB.ListRuns(context.Background(), store.RunFilter{Limit: 1000})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	return runs
}

func vwStrip(t *testing.T, env *tempenv.Env, now time.Time, targets []string) []StripRow {
	t.Helper()
	return BuildStrip(StripInput{Now: now, Targets: targets, Runs: vwStripRuns(t, env)})
}

func vwBox(t *testing.T, row StripRow, date string) StripBox {
	t.Helper()
	for _, b := range row.Boxes {
		if b.Date == date {
			return b
		}
	}
	t.Fatalf("no box for %s in target %s", date, row.Target)
	return StripBox{}
}

func vwNonNone(row StripRow) int {
	n := 0
	for _, b := range row.Boxes {
		if b.State != BoxNone {
			n++
		}
	}
	return n
}

// WEB-415: same IST day has FAILED then SUCCESS -> the box is action, titled with the worst row's label.
func TestWEB415_StripWorstOfDay(t *testing.T) {
	now := vwNow
	env := vwEnv(t, now)
	vwAddRun(t, env, vwRun{Status: "FAILED", Reason: "fault", Fault: faultSRC02, Started: vwIST(2026, time.November, 27, 2, 0, 0)})
	vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: vwIST(2026, time.November, 27, 18, 0, 0)})

	rows := vwStrip(t, env, now, []string{"cloud"})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	b := vwBox(t, rows[0], "2026-11-27")
	if b.State != BoxAction {
		t.Errorf("state = %q, want %q", b.State, BoxAction)
	}
	if want := "27 Nov: " + status.Label(status.Failed, "fault", 0); b.Title != want {
		t.Errorf("title = %q, want %q", b.Title, want)
	}
}

// WEB-416: a MISSED row has no started_at; it is placed on its scheduled_for date (IST).
func TestWEB416_StripMissedUsesScheduledFor(t *testing.T) {
	now := vwNow
	env := vwEnv(t, now)
	vwAddRun(t, env, vwRun{Status: "MISSED", Reason: "budget", Sched: vwIST(2026, time.November, 20, 6, 0, 0)})

	rows := vwStrip(t, env, now, []string{"cloud"})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if b := vwBox(t, rows[0], "2026-11-20"); b.State != BoxAction {
		t.Errorf("20 Nov state = %q, want %q", b.State, BoxAction)
	}
	if n := vwNonNone(rows[0]); n != 1 {
		t.Errorf("non-empty boxes = %d, want 1", n)
	}
}

// WEB-417: RETIRED, QUEUED, RUNNING and other-job rows never fill a box.
func TestWEB417_StripExclusions(t *testing.T) {
	now := vwNow
	env := vwEnv(t, now)
	vwAddRun(t, env, vwRun{Status: "RETIRED", Reason: "folder_retired", Started: vwIST(2026, time.November, 25, 3, 0, 0)})
	vwAddRun(t, env, vwRun{Status: "QUEUED", Sched: vwIST(2026, time.November, 24, 3, 0, 0)})
	vwAddRun(t, env, vwRun{Status: "RUNNING", Started: vwIST(2026, time.November, 23, 3, 0, 0)})
	vwAddRun(t, env, vwRun{Job: "weekly_audit", Status: "VERIFIED", Started: vwIST(2026, time.November, 22, 3, 0, 0)})

	rows := vwStrip(t, env, now, []string{"cloud"})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if n := vwNonNone(rows[0]); n != 0 {
		t.Errorf("non-empty boxes = %d, want 0", n)
	}
}

// WEB-418: the day is the IST date. 23:59:59 +05:30 on 26 Nov and 00:00:00 +05:30 on 27 Nov are two boxes.
func TestWEB418_StripISTDayBoundary(t *testing.T) {
	now := vwNow
	env := vwEnv(t, now)
	vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: vwIST(2026, time.November, 26, 23, 59, 59)})
	vwAddRun(t, env, vwRun{Status: "SUCCESS", Started: vwIST(2026, time.November, 27, 0, 0, 0)})

	rows := vwStrip(t, env, now, []string{"cloud"})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	for _, d := range []string{"2026-11-26", "2026-11-27"} {
		if b := vwBox(t, rows[0], d); b.State != BoxOK {
			t.Errorf("%s state = %q, want %q", d, b.State, BoxOK)
		}
	}
	if n := vwNonNone(rows[0]); n != 2 {
		t.Errorf("non-empty boxes = %d, want 2 (one per IST day)", n)
	}
}

// WEB-419: 30 boxes per target, oldest left, rightmost is today (IST). Targets keep the given order.
func TestWEB419_StripLengthAndOrder(t *testing.T) {
	now := vwNow
	env := vwEnv(t, now)

	rows := vwStrip(t, env, now, []string{"cloud", "nas"})
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Target != "cloud" || rows[1].Target != "nas" {
		t.Errorf("target order = %q,%q; want cloud,nas", rows[0].Target, rows[1].Target)
	}
	for _, r := range rows {
		if len(r.Boxes) != 30 {
			t.Fatalf("%s boxes = %d, want 30", r.Target, len(r.Boxes))
		}
		if first, last := r.Boxes[0].Date, r.Boxes[29].Date; first != "2026-10-30" || last != "2026-11-28" {
			t.Errorf("%s first/last = %s/%s, want 2026-10-30/2026-11-28", r.Target, first, last)
		}
	}
}
