package report

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/core/schedule"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// TestR8_GapBeforeThePeriodIsNotProtected (old finding R8: "a report can show PROTECTED for a week with missed
// nights, because a gap is dated at its first night"). Daily 23:00 cloud backups; the server is off from Monday
// 16 Nov to Sunday 22 Nov, so the night of 23 Nov writes one gap row dated 16 Nov 23:00 standing for 7 nights
// (16 to 22 Nov), then runs. The week of report Monday 23 Nov is [17 Nov, 24 Nov): 6 of its 7 nights were missed.
// On the old code the gap row was outside the week (dated 16 Nov), so the week showed 1 good night of 1 and the
// badge PROTECTED, while the week before counted all 7 missed nights as its own. Read through the real store
// (LoadInput) and Build.
func TestR8_GapBeforeThePeriodIsNotProtected(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	insert := func(sched time.Time, st, reason, detail string, ended time.Time) {
		t.Helper()
		var rs *string
		if reason != "" {
			rs = &reason
		}
		fyName, order := "FY26-27", 1
		if reason == "gap" {
			fyName, order = "", 0 // as runner.EnqueueOccurrence writes a gap row
		}
		err := env.DB.Write(ctx, func(tx *store.Tx) error {
			_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: fyName, PassOrder: order,
				Trigger: "scheduled", ScheduledFor: sched, Status: st, StatusReason: rs, AppVersion: runVersion,
				DetailJSON: detail, EndedAt: &ended})
			return err
		})
		if err != nil {
			t.Fatalf("insert row %v: %v", sched, err)
		}
	}
	verified := `{"full_check":{"ran":true,"result":"verified","compared":4}}`
	for d := 10; d <= 15; d++ {
		at := ist(2026, 11, d, 23, 0)
		insert(at, "SUCCESS", "", verified, at.Add(time.Hour))
	}
	// Written by the scheduler on 23 Nov 23:00 (EnqueueOccurrence): first missed night, 7 nights, ended_at now.
	insert(ist(2026, 11, 16, 23, 0), "MISSED", "gap", `{"missed_count":7}`, ist(2026, 11, 23, 23, 0))
	insert(ist(2026, 11, 23, 23, 0), "SUCCESS", "", verified, ist(2026, 11, 24, 0, 0))

	cfg := runConfig()
	cfg.Cloud.Schedule = "daily 23:00"

	thisWeek := weeklyPeriodFor(ist(2026, 11, 23, 8, 0)) // report Monday 23 Nov: [17 Nov, 24 Nov)
	if !thisWeek.Start.Equal(ist(2026, 11, 17, 0, 0)) {
		t.Fatalf("period = %v, test assumes [17 Nov, 24 Nov)", thisWeek)
	}
	in, rows, err := LoadInput(ctx, env.DB, cfg, thisWeek, "", runNow, runVersion)
	if err != nil {
		t.Fatalf("LoadInput: %v", err)
	}
	m := Build(in)
	sum := m.Targets[0]
	if sum.NightsTotal != 7 || sum.NightsGood != 1 {
		t.Fatalf("week of 23 Nov: nights %d good %d, want 7 and 1 (6 missed nights from the gap dated 16 Nov)", sum.NightsTotal, sum.NightsGood)
	}
	if m.Badge == BadgeProtected {
		t.Fatalf("week of 23 Nov is PROTECTED with 6 missed nights (R8); reasons %v", m.BadgeReasons)
	}
	if !strings.Contains(strings.Join(m.BadgeReasons, "|"), "6 of 7 nights were not good") {
		t.Fatalf("reasons = %v, want the 6 missed nights named", m.BadgeReasons)
	}
	// The week's gap is shown on its first night inside the week, with its own count; the CSV rows carry it too.
	var gapDay string
	for _, d := range m.Timeline {
		if strings.Contains(d.Cells["cloud"], "6 occurrences") {
			gapDay = d.Date
		}
	}
	if gapDay != "2026-11-17" {
		t.Fatalf("timeline = %+v, want the gap of 6 nights on 2026-11-17", m.Timeline)
	}
	foundGap := false
	for _, r := range rows {
		if r.Status == "MISSED" {
			foundGap = r.ScheduledFor.Equal(ist(2026, 11, 17, 23, 0)) && strings.Contains(r.DetailJSON, `"missed_count":6`)
		}
	}
	if !foundGap {
		t.Fatalf("CSV rows %+v, want the gap fitted to the week (17 Nov, 6 nights)", rows)
	}

	// The week before, [10 Nov, 17 Nov): 6 good nights and one missed (16 Nov), not 7 missed.
	lastWeek := weeklyPeriodFor(ist(2026, 11, 16, 8, 0))
	in, _, err = LoadInput(ctx, env.DB, cfg, lastWeek, "", ist(2026, 11, 17, 9, 0), runVersion)
	if err != nil {
		t.Fatalf("LoadInput: %v", err)
	}
	m = Build(in)
	if s := m.Targets[0]; s.NightsTotal != 7 || s.NightsGood != 6 {
		t.Fatalf("week of 16 Nov: nights %d good %d, want 7 and 6 (only 16 Nov of the gap is its own)", s.NightsTotal, s.NightsGood)
	}
}

// clipGaps without a usable schedule keeps the old behaviour: a gap row dated inside the period is kept as it is,
// one dated before is dropped.
func TestR8_ClipGapsWithoutSchedule(t *testing.T) {
	p := Weekly(ist(2026, 11, 18, 0, 0))
	gap := "gap"
	in := []store.Run{
		{ID: 1, Status: "MISSED", StatusReason: &gap, ScheduledFor: ist(2026, 11, 16, 23, 0), DetailJSON: `{"missed_count":7}`},
		{ID: 2, Status: "MISSED", StatusReason: &gap, ScheduledFor: ist(2026, 11, 18, 23, 0), DetailJSON: `{"missed_count":9}`},
		{ID: 3, Status: "SUCCESS", ScheduledFor: ist(2026, 11, 19, 23, 0)},
	}
	out := clipGaps(in, schedule.Spec{}, false, p)
	if len(out) != 2 || out[0].ID != 2 || out[0].DetailJSON != `{"missed_count":9}` || out[1].ID != 3 {
		t.Fatalf("out = %+v", out)
	}
}
