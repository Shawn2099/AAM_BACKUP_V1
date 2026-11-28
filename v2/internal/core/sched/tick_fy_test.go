package sched_test

import (
	"context"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// Fy-mode tick tests (M4-C14, spec 08 s6.4 step 9 and s6.4 step 7, spec 07 s6.1b). In fy mode the tick
// enqueues backup occurrences with Passes nil: the runner derives the pass set (current FY first,
// previous FY second when it is active, next FY only inside the overlap window).
//
// Names used below: the target is cloud; on 2027-04-01 the current FY is FY27-28 (pass_order 0) and
// the previous FY is FY26-27 (pass_order 1 while active).
const (
	fyTickTarget = "cloud"
	fyTickCur    = "FY27-28"
	fyTickPrev   = "FY26-27"
)

// fyTickSetup builds the scheduler of newTickNASEnv with only the cloud leg and fy source mode.
func fyTickSetup(t *testing.T, now, installed time.Time) (*sched.Scheduler, *tempenv.Env) {
	t.Helper()
	s, env, cfg := newTickNASEnv(t, now, installed)
	cfg.NAS = nil
	cfg.Source.Mode = "fy"
	return s, env
}

// fyTickPrevKV returns the stored previous-FY settings for state. An empty state means no fy keys at all
// (first use: the runner derives the state from installed_at).
func fyTickPrevKV(state string) map[string]string {
	kv := map[string]string{}
	if state == "" {
		return kv
	}
	kv[store.KeyFYState(fyTickTarget, fyTickPrev)] = state
	kv[store.KeyFYActiveSince(fyTickTarget, fyTickPrev)] = "2026-04-01T00:00:00+05:30"
	kv[store.KeyFinalDeadline(fyTickTarget, fyTickPrev)] = "2027-04-30"
	return kv
}

// fyTickSeed writes schedule_changed_at:backup:cloud = installed (so no first-sight floor applies),
// the previous-FY settings for state, and one SUCCESS scheduled occurrence at lastDue so that the
// tick's own occurrence has no gap before it (spec 08 s6.4 step 7). lastDue zero writes no row.
func fyTickSeed(t *testing.T, env *tempenv.Env, installed time.Time, state string, lastDue time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", fyTickTarget), installed); err != nil {
			return err
		}
		for k, v := range fyTickPrevKV(state) {
			if err := tx.SetSetting(ctx, k, v); err != nil {
				return err
			}
		}
		if lastDue.IsZero() {
			return nil
		}
		ids, err := tx.InsertOccurrence(ctx, []store.NewRun{{Job: "backup", Target: fyTickTarget, Trigger: "scheduled",
			ScheduledFor: lastDue, Status: "QUEUED", DetailJSON: "{}"}})
		if err != nil {
			return err
		}
		if err = tx.MarkRunning(ctx, ids[0], store.RunStart{StartedAt: lastDue, BootID: "b0", PID: 9, RunDir: "x"}); err != nil {
			return err
		}
		return tx.Finish(ctx, ids[0], store.Terminal{Status: "SUCCESS", EndedAt: lastDue.Add(time.Minute)})
	}); err != nil {
		t.Fatalf("seed fy tick settings: %v", err)
	}
}

// fyTickScheduledAt returns the scheduled rows (any status, any FY) with scheduled_for == at, in id order.
func fyTickScheduledAt(rows []store.Run, at time.Time) []store.Run {
	var out []store.Run
	for _, r := range rows {
		if r.Trigger == "scheduled" && r.ScheduledFor.Equal(at) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// TCK-027: FY passes at enqueue (F02). 2027-04-01 18:00 with the previous FY active writes two QUEUED rows
// with the same scheduled_for: FY27-28 with pass_order 0 and FY26-27 with pass_order 1. The first-use
// sub-case (no stored previous-FY state) must also write the Init settings in the same transaction.
func TestTCK027_FYPassesAtEnqueue(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2027, 4, 1, 18, 0, 0, 0, ist)
	installed := time.Date(2026, 2, 10, 10, 0, 0, 0, ist)
	lastDue := time.Date(2027, 3, 31, 18, 0, 0, 0, ist)

	cases := []struct {
		name     string
		state    string
		wantInit bool
	}{
		{name: "prev_active", state: "active"},
		{name: "first_use_init", state: "", wantInit: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, env := fyTickSetup(t, now, installed)
			fyTickSeed(t, env, installed, tc.state, lastDue)

			rep := s.Tick(ctx)
			if len(rep.Errors) != 0 {
				t.Fatalf("tick errors: %v", rep.Errors)
			}

			rows := fyTickScheduledAt(listTickRuns(t, env, "backup", fyTickTarget), now)
			if len(rows) != 2 {
				t.Fatalf("backup/cloud has %d rows at %v, want 2 (FY27-28 order 0, FY26-27 order 1); rows=%+v report=%+v",
					len(rows), now, rows, rep)
			}
			wantFY := []string{fyTickCur, fyTickPrev}
			wantOrder := []int{0, 1}
			for i, r := range rows {
				if r.Status != string(status.Queued) {
					t.Errorf("row %d status %q, want QUEUED", i, r.Status)
				}
				if r.FY != wantFY[i] || r.PassOrder != wantOrder[i] {
					t.Errorf("row %d: fy=%q pass_order=%d, want fy=%q pass_order=%d", i, r.FY, r.PassOrder, wantFY[i], wantOrder[i])
				}
				if !r.ScheduledFor.Equal(now) {
					t.Errorf("row %d scheduled_for %v, want %v", i, r.ScheduledFor, now)
				}
			}

			found := false
			for _, occ := range rep.Enqueued {
				if occ.Job == "backup" && occ.Target == fyTickTarget && occ.ScheduledFor.Equal(now) {
					found = true
					if len(occ.RowIDs) != 2 {
						t.Errorf("report row ids for backup/cloud = %d, want 2", len(occ.RowIDs))
					}
				}
			}
			if !found {
				t.Errorf("report has no enqueued backup/cloud occurrence at %v: %+v", now, rep.Enqueued)
			}

			if !tc.wantInit {
				return
			}
			// Init settings of the derived previous-FY state are written in the same tx as the rows.
			state, ok, err := env.DB.GetSetting(ctx, store.KeyFYState(fyTickTarget, fyTickPrev))
			if err != nil {
				t.Fatal(err)
			}
			if !ok || state != "active" {
				t.Errorf("fy_state of %s = %q (written %v), want active", fyTickPrev, state, ok)
			}
			since, err := env.DB.GetTime(ctx, store.KeyFYActiveSince(fyTickTarget, fyTickPrev))
			if err != nil {
				t.Fatal(err)
			}
			if want := time.Date(2027, 4, 1, 0, 0, 0, 0, ist); since == nil || !since.Equal(want) {
				t.Errorf("fy_active_since of %s = %v, want %v", fyTickPrev, since, want)
			}
			dl, ok, err := env.DB.GetSetting(ctx, store.KeyFinalDeadline(fyTickTarget, fyTickPrev))
			if err != nil {
				t.Fatal(err)
			}
			if !ok || dl != "2027-04-30" {
				t.Errorf("final_deadline of %s = %q (written %v), want 2027-04-30", fyTickPrev, dl, ok)
			}
		})
	}
}

// TCK-027 (gap part, spec 08 s6.4 step 7): the gap row of a fy-mode occurrence is a MISSED row with
// fy ” (it is not a pass of any FY), status_reason gap, missed_count 1. The QUEUED rows of the new
// occurrence still carry the FY names of TCK-027. A previous scheduled row on 2027-03-30 18:00 leaves
// exactly one missed occurrence (2027-03-31 18:00) before the due 2027-04-01 18:00.
func TestTCK027_GapRowCarriesNoFY(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2027, 4, 1, 18, 0, 0, 0, ist)
	installed := time.Date(2026, 2, 10, 10, 0, 0, 0, ist)
	lastDue := time.Date(2027, 3, 30, 18, 0, 0, 0, ist)
	gapAt := time.Date(2027, 3, 31, 18, 0, 0, 0, ist)

	s, env := fyTickSetup(t, now, installed)
	fyTickSeed(t, env, installed, "active", lastDue)

	rep := s.Tick(ctx)
	if len(rep.Errors) != 0 {
		t.Fatalf("tick errors: %v", rep.Errors)
	}

	all := listTickRuns(t, env, "backup", fyTickTarget)
	var gaps []store.Run
	for _, r := range all {
		if r.Status == string(status.Missed) {
			gaps = append(gaps, r)
		}
	}
	if len(gaps) != 1 {
		t.Fatalf("backup/cloud has %d MISSED rows, want 1 gap row; rows=%+v", len(gaps), all)
	}
	g := gaps[0]
	if !g.ScheduledFor.Equal(gapAt) {
		t.Errorf("gap row scheduled_for %v, want %v", g.ScheduledFor, gapAt)
	}
	if g.FY != "" {
		t.Errorf("gap row fy = %q, want empty (gap rows are not passes)", g.FY)
	}
	if g.StatusReason == nil || *g.StatusReason != "gap" {
		t.Errorf("gap row status_reason = %v, want gap", g.StatusReason)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(g.DetailJSON), &detail); err != nil {
		t.Fatalf("gap row detail %q: %v", g.DetailJSON, err)
	}
	if v, _ := detail["missed_count"].(float64); v != 1 {
		t.Errorf("gap row missed_count = %v, want 1", detail["missed_count"])
	}

	rows := fyTickScheduledAt(all, now)
	if len(rows) != 2 {
		t.Fatalf("backup/cloud has %d rows at %v, want 2 (FY27-28 order 0, FY26-27 order 1); rows=%+v", len(rows), now, rows)
	}
	wantFY := []string{fyTickCur, fyTickPrev}
	wantOrder := []int{0, 1}
	for i, r := range rows {
		if r.FY != wantFY[i] || r.PassOrder != wantOrder[i] {
			t.Errorf("row %d: fy=%q pass_order=%d, want fy=%q pass_order=%d", i, r.FY, r.PassOrder, wantFY[i], wantOrder[i])
		}
	}
}

// TCK-028: held previous FY (fy_state held). The occurrence has one row: FY27-28 with pass_order 0. No
// FY26-27 row is written and no gap row is written for this first occurrence.
func TestTCK028_HeldPreviousFYGivesOneRow(t *testing.T) {
	ctx := context.Background()
	ist := buildinfo.IST()
	now := time.Date(2027, 4, 1, 18, 0, 0, 0, ist)
	installed := time.Date(2026, 2, 10, 10, 0, 0, 0, ist)

	s, env := fyTickSetup(t, now, installed)
	fyTickSeed(t, env, installed, "held", time.Date(2027, 3, 31, 18, 0, 0, 0, ist))

	rep := s.Tick(ctx)
	if len(rep.Errors) != 0 {
		t.Fatalf("tick errors: %v", rep.Errors)
	}

	all := listTickRuns(t, env, "backup", fyTickTarget)
	rows := fyTickScheduledAt(all, now)
	if len(rows) != 1 {
		t.Fatalf("backup/cloud has %d rows at %v, want 1 (FY27-28 order 0); rows=%+v", len(rows), now, rows)
	}
	if rows[0].FY != fyTickCur || rows[0].PassOrder != 0 {
		t.Errorf("row fy=%q pass_order=%d, want fy=%q pass_order=0", rows[0].FY, rows[0].PassOrder, fyTickCur)
	}
	if rows[0].Status != string(status.Queued) {
		t.Errorf("row status %q, want QUEUED", rows[0].Status)
	}
	for _, r := range all {
		if r.FY == fyTickPrev {
			t.Errorf("held previous FY %s got a pass row: %+v", fyTickPrev, r)
		}
		if r.Status == string(status.Missed) {
			t.Errorf("unexpected MISSED row for first occurrence: %+v", r)
		}
	}
}
