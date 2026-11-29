package sched_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// M6-C08 tests (spec 08 s6.1 rows 3-4 and 6-7, s6.4, s13 TCK-026). TCK-026 is the only TCK row of
// this chunk. The report-row cases below are supplementary: spec 08 s13 has no TCK row for the
// weekly_report and monthly_report job rows, so they carry no TCK id. Helpers newTickNASEnv,
// listTickRuns and queuedScheduledAt come from tick_nas_test.go.

type jobTarget struct{ job, target string }

// seedScheduleFloors writes schedule_changed_at for each pair, so the first-sight floor (s6.4 step 3)
// does not move the floor to "now" and hide the occurrence under test.
func seedScheduleFloors(t *testing.T, env *tempenv.Env, installed time.Time, pairs ...jobTarget) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		for _, p := range pairs {
			if err := tx.SetTime(ctx, store.KeyScheduleChangedAt(p.job, p.target), installed); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed schedule floors: %v", err)
	}
}

// seedFinishedScheduled writes one terminal scheduled row with a status the store allows for job
// (03 s4.1), so it becomes the newest scheduled_for (the "last" of s6.4 step 6) and later occurrences
// are measured from it.
func seedFinishedScheduled(t *testing.T, env *tempenv.Env, job, target string, scheduledFor time.Time, terminal status.Status) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		ids, err := tx.InsertOccurrence(ctx, []store.NewRun{{Job: job, Target: target, Trigger: "scheduled",
			ScheduledFor: scheduledFor, Status: "QUEUED", DetailJSON: "{}"}})
		if err != nil {
			return err
		}
		if err = tx.MarkRunning(ctx, ids[0], store.RunStart{StartedAt: scheduledFor, BootID: "b0", PID: 9, RunDir: "x"}); err != nil {
			return err
		}
		return tx.Finish(ctx, ids[0], store.Terminal{Status: string(terminal), EndedAt: scheduledFor.Add(time.Minute)})
	}); err != nil {
		t.Fatalf("seed finished %s/%s: %v", job, target, err)
	}
}

func countRowsAt(rows []store.Run, scheduledFor time.Time) int {
	n := 0
	for _, r := range rows {
		if r.Trigger == "scheduled" && r.ScheduledFor.Equal(scheduledFor) {
			n++
		}
	}
	return n
}

func gapRowsOf(rows []store.Run) []store.Run {
	var out []store.Run
	for _, r := range rows {
		if r.Status == string(status.Missed) && r.StatusReason != nil && *r.StatusReason == "gap" {
			out = append(out, r)
		}
	}
	return out
}

func missedCountOf(t *testing.T, r store.Run) int {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(r.DetailJSON), &d); err != nil {
		t.Fatalf("gap row detail %q: %v", r.DetailJSON, err)
	}
	v, ok := d["missed_count"].(float64)
	if !ok {
		t.Fatalf("gap row detail has no missed_count: %q", r.DetailJSON)
	}
	return int(v)
}

// TCK-026: weekly_audit is one occurrence per target. With [nas] present the Sunday 06:00 occurrence
// enqueues a cloud row and a nas row, each with deadline due+audit_max_hours (8 h). Without [nas] only
// the cloud row is written. The clock is 01:00 UTC on Sunday 29 Nov, which is 06:30 IST, so a due time
// computed in UTC would not fire at all.
func TestTCK026_WeeklyAuditOneRowPerTarget(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	installed := time.Date(2026, 11, 28, 10, 0, 0, 0, ist)
	auditDue := time.Date(2026, 11, 29, 6, 0, 0, 0, ist)
	nowUTC := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)

	t.Run("nas_present_two_rows", func(t *testing.T) {
		s, env, cfg := newTickNASEnv(t, nowUTC, installed)
		seedScheduleFloors(t, env, installed, jobTarget{"weekly_audit", "cloud"}, jobTarget{"weekly_audit", "nas"})

		rep := s.Tick(ctx)
		if len(rep.Errors) != 0 {
			t.Fatalf("tick errors: %v", rep.Errors)
		}
		for _, tg := range []string{"cloud", "nas"} {
			rows := listTickRuns(t, env, "weekly_audit", tg)
			row := queuedScheduledAt(rows, auditDue)
			if row == nil {
				t.Fatalf("no QUEUED weekly_audit/%s row for %v; rows=%+v", tg, auditDue, rows)
			}
			if n := countRowsAt(rows, auditDue); n != 1 {
				t.Fatalf("weekly_audit/%s has %d rows at %v, want 1", tg, n, auditDue)
			}
			if want := auditDue.Add(8 * time.Hour); row.DeadlineAt == nil || !row.DeadlineAt.Equal(want) {
				t.Fatalf("weekly_audit/%s deadline = %v, want %v (due+8h)", tg, row.DeadlineAt, want)
			}
		}

		// Job table rows for weekly_audit (s6.1 rows 3-4).
		seen := map[string]bool{}
		for _, row := range sched.Jobs() {
			if row.Job != "weekly_audit" {
				continue
			}
			seen[row.Target] = true
			if row.Worker != "heavy" || !row.HasMissed {
				t.Fatalf("weekly_audit/%s worker=%s hasMissed=%v, want heavy/true", row.Target, row.Worker, row.HasMissed)
			}
			if got := row.Budget(cfg); got != 8*time.Hour {
				t.Fatalf("weekly_audit/%s budget = %v, want 8h", row.Target, got)
			}
		}
		if !seen["cloud"] || !seen["nas"] {
			t.Fatalf("job table weekly_audit targets = %v, want cloud and nas", seen)
		}

		// Second tick at the same instant enqueues no audit occurrence (dedupe, TCK-015/203 spirit).
		rep2 := s.Tick(ctx)
		for _, occ := range rep2.Enqueued {
			if occ.Job == "weekly_audit" {
				t.Fatalf("second tick re-enqueued weekly_audit: %+v", occ)
			}
		}
		for _, tg := range []string{"cloud", "nas"} {
			if n := countRowsAt(listTickRuns(t, env, "weekly_audit", tg), auditDue); n != 1 {
				t.Fatalf("after second tick weekly_audit/%s has %d rows at %v, want 1", tg, n, auditDue)
			}
		}
	})

	t.Run("no_nas_only_cloud_row", func(t *testing.T) {
		s, env, cfg := newTickNASEnv(t, nowUTC, installed)
		cfg.NAS = nil
		seedScheduleFloors(t, env, installed, jobTarget{"weekly_audit", "cloud"})

		rep := s.Tick(ctx)
		if len(rep.Errors) != 0 {
			t.Fatalf("tick errors: %v", rep.Errors)
		}
		if queuedScheduledAt(listTickRuns(t, env, "weekly_audit", "cloud"), auditDue) == nil {
			t.Fatalf("no QUEUED weekly_audit/cloud row for %v", auditDue)
		}
		if rows := listTickRuns(t, env, "weekly_audit", "nas"); len(rows) != 0 {
			t.Fatalf("weekly_audit/nas has %d rows without [nas], want none", len(rows))
		}
		for _, row := range sched.Jobs() {
			if row.Job == "weekly_audit" && row.Target == "nas" && row.Enabled(cfg) {
				t.Fatalf("weekly_audit/nas enabled without [nas]")
			}
		}
	})
}

// TCK-026 catch-up (supplementary): weekly_audit has HasMissed=yes, so skipped Sundays become one
// MISSED gap row per target. The two targets are measured separately. The cloud leg has a last row
// on 15 Nov (one skipped Sunday, 22 Nov). The nas leg has no row since install on 10 Nov (two skipped
// Sundays, 15 and 22 Nov, one gap row with missed_count 2). Neither target masks the other.
func TestTCK026_WeeklyAuditCatchUpIsPerTarget(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	installed := time.Date(2026, 11, 10, 10, 0, 0, 0, ist)
	auditDue := time.Date(2026, 11, 29, 6, 0, 0, 0, ist)
	nowUTC := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)

	s, env, _ := newTickNASEnv(t, nowUTC, installed)
	seedScheduleFloors(t, env, installed, jobTarget{"weekly_audit", "cloud"}, jobTarget{"weekly_audit", "nas"})
	seedFinishedScheduled(t, env, "weekly_audit", "cloud", time.Date(2026, 11, 15, 6, 0, 0, 0, ist), status.Verified)

	rep := s.Tick(ctx)
	if len(rep.Errors) != 0 {
		t.Fatalf("tick errors: %v", rep.Errors)
	}

	cloudRows := listTickRuns(t, env, "weekly_audit", "cloud")
	cloudGap := gapRowsOf(cloudRows)
	if len(cloudGap) != 1 {
		t.Fatalf("weekly_audit/cloud gap rows = %d, want 1; rows=%+v", len(cloudGap), cloudRows)
	}
	if want := time.Date(2026, 11, 22, 6, 0, 0, 0, ist); !cloudGap[0].ScheduledFor.Equal(want) {
		t.Fatalf("weekly_audit/cloud gap scheduled_for = %v, want %v", cloudGap[0].ScheduledFor, want)
	}
	if n := missedCountOf(t, cloudGap[0]); n != 1 {
		t.Fatalf("weekly_audit/cloud missed_count = %d, want 1", n)
	}
	if queuedScheduledAt(cloudRows, auditDue) == nil {
		t.Fatalf("no QUEUED weekly_audit/cloud row for %v", auditDue)
	}

	nasRows := listTickRuns(t, env, "weekly_audit", "nas")
	nasGap := gapRowsOf(nasRows)
	if len(nasGap) != 1 {
		t.Fatalf("weekly_audit/nas gap rows = %d, want 1; rows=%+v", len(nasGap), nasRows)
	}
	if want := time.Date(2026, 11, 15, 6, 0, 0, 0, ist); !nasGap[0].ScheduledFor.Equal(want) {
		t.Fatalf("weekly_audit/nas gap scheduled_for = %v, want %v", nasGap[0].ScheduledFor, want)
	}
	if n := missedCountOf(t, nasGap[0]); n != 2 {
		t.Fatalf("weekly_audit/nas missed_count = %d, want 2", n)
	}
	if queuedScheduledAt(nasRows, auditDue) == nil {
		t.Fatalf("no QUEUED weekly_audit/nas row for %v", auditDue)
	}

	// Idempotent: the next tick at the same instant writes no audit rows.
	rep2 := s.Tick(ctx)
	for _, occ := range append(append([]sched.Occ{}, rep2.Enqueued...), rep2.GapRows...) {
		if occ.Job == "weekly_audit" {
			t.Fatalf("second tick wrote weekly_audit occurrence again: %+v", occ)
		}
	}
}

// M6-C08 supplementary: weekly_report (Monday 08:00) and monthly_report (1st of the month) are light
// rows. They are enabled only by jobs.weekly_report / jobs.monthly_report, get the LightJobWindow
// (12 h) deadline, and never produce a MISSED row (spec 08 s6.1 rows 6-7, s6.4 step 7). The monthly
// check asserts day 1 and hour 8 in IST only. The minute differs between spec 03 s9 (08:30) and the
// code constant (08:00), which is reported as an open question, not encoded here.
func TestM6C08_WeeklyAndMonthlyReportRows(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	installed := time.Date(2026, 11, 28, 10, 0, 0, 0, ist)

	t.Run("job_table_light_rows", func(t *testing.T) {
		_, _, cfg := newTickNASEnv(t, time.Date(2026, 11, 30, 8, 30, 0, 0, ist), installed)
		found := map[string]bool{}
		for _, row := range sched.Jobs() {
			if row.Job != "weekly_report" && row.Job != "monthly_report" {
				continue
			}
			found[row.Job] = true
			if row.Worker != "light" || row.HasMissed || row.Target != "" {
				t.Fatalf("%s row worker=%s hasMissed=%v target=%q, want light/false/empty", row.Job, row.Worker, row.HasMissed, row.Target)
			}
			if got := row.Budget(cfg); got != 12*time.Hour {
				t.Fatalf("%s budget = %v, want 12h", row.Job, got)
			}
		}
		if !found["weekly_report"] || !found["monthly_report"] {
			t.Fatalf("job table missing report rows: %v", found)
		}
	})

	t.Run("weekly_fires_monday_0800_ist", func(t *testing.T) {
		// Monday 30 Nov 08:30 IST. Nothing monthly is due yet (next is 1 Dec).
		now := time.Date(2026, 11, 30, 8, 30, 0, 0, ist)
		s, env, _ := newTickNASEnv(t, now, installed)
		seedScheduleFloors(t, env, installed, jobTarget{"weekly_report", ""}, jobTarget{"monthly_report", ""})

		rep := s.Tick(ctx)
		if len(rep.Errors) != 0 {
			t.Fatalf("tick errors: %v", rep.Errors)
		}
		want := time.Date(2026, 11, 30, 8, 0, 0, 0, ist)
		rows := listTickRuns(t, env, "weekly_report", "")
		row := queuedScheduledAt(rows, want)
		if row == nil {
			t.Fatalf("no QUEUED weekly_report row for Monday %v; rows=%+v", want, rows)
		}
		if d := want.Add(12 * time.Hour); row.DeadlineAt == nil || !row.DeadlineAt.Equal(d) {
			t.Fatalf("weekly_report deadline = %v, want %v", row.DeadlineAt, d)
		}
		if rows := listTickRuns(t, env, "monthly_report", ""); len(rows) != 0 {
			t.Fatalf("monthly_report written before the 1st: %+v", rows[0])
		}
	})

	t.Run("weekly_disabled_writes_nothing", func(t *testing.T) {
		now := time.Date(2026, 11, 30, 8, 30, 0, 0, ist)
		s, env, cfg := newTickNASEnv(t, now, installed)
		cfg.Jobs.WeeklyReport = false
		seedScheduleFloors(t, env, installed, jobTarget{"weekly_report", ""})

		s.Tick(ctx)
		if rows := listTickRuns(t, env, "weekly_report", ""); len(rows) != 0 {
			t.Fatalf("weekly_report disabled but has %d rows", len(rows))
		}
	})

	t.Run("light_catch_up_no_missed_row", func(t *testing.T) {
		// Last weekly_report was Monday 9 Nov. Mondays 16 and 23 Nov were skipped. Light rows write
		// no MISSED row (s6.4 step 7): one QUEUED row for 30 Nov only.
		now := time.Date(2026, 11, 30, 8, 30, 0, 0, ist)
		s, env, _ := newTickNASEnv(t, now, installed)
		seedScheduleFloors(t, env, installed, jobTarget{"weekly_report", ""})
		seedFinishedScheduled(t, env, "weekly_report", "", time.Date(2026, 11, 9, 8, 0, 0, 0, ist), status.Success)

		rep := s.Tick(ctx)
		if len(rep.Errors) != 0 {
			t.Fatalf("tick errors: %v", rep.Errors)
		}
		for _, occ := range rep.GapRows {
			if occ.Job == "weekly_report" {
				t.Fatalf("light weekly_report wrote a gap row: %+v", occ)
			}
		}
		rows := listTickRuns(t, env, "weekly_report", "")
		for _, r := range rows {
			if r.Status == string(status.Missed) {
				t.Fatalf("light weekly_report has MISSED row: %+v", r)
			}
		}
		if queuedScheduledAt(rows, time.Date(2026, 11, 30, 8, 0, 0, 0, ist)) == nil {
			t.Fatalf("no QUEUED weekly_report row for 30 Nov 08:00; rows=%+v", rows)
		}
	})

	t.Run("monthly_fires_first_of_month_ist", func(t *testing.T) {
		// Tuesday 1 Dec 09:00 IST. The monthly row is for the 1st at 08:xx IST.
		now := time.Date(2026, 12, 1, 9, 0, 0, 0, ist)
		s, env, _ := newTickNASEnv(t, now, installed)
		seedScheduleFloors(t, env, installed, jobTarget{"monthly_report", ""}, jobTarget{"weekly_report", ""})

		rep := s.Tick(ctx)
		if len(rep.Errors) != 0 {
			t.Fatalf("tick errors: %v", rep.Errors)
		}
		var got []store.Run
		for _, r := range listTickRuns(t, env, "monthly_report", "") {
			if r.Trigger == "scheduled" {
				got = append(got, r)
			}
		}
		if len(got) != 1 {
			t.Fatalf("monthly_report scheduled rows = %d, want 1", len(got))
		}
		local := got[0].ScheduledFor.In(ist)
		if local.Day() != 1 || local.Hour() != 8 || local.Month() != time.December {
			t.Fatalf("monthly_report scheduled_for = %v (IST %v), want 1 Dec at 08:xx IST", got[0].ScheduledFor, local)
		}
	})

	t.Run("monthly_disabled_writes_nothing", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 9, 0, 0, 0, ist)
		s, env, cfg := newTickNASEnv(t, now, installed)
		cfg.Jobs.MonthlyReport = false
		seedScheduleFloors(t, env, installed, jobTarget{"monthly_report", ""})

		s.Tick(ctx)
		if rows := listTickRuns(t, env, "monthly_report", ""); len(rows) != 0 {
			t.Fatalf("monthly_report disabled but has %d rows", len(rows))
		}
	})
}
