package runner_test

// P84 (ARCHITECTURE s10): the old year's final backup includes a full comparison. These tests drive the real
// pipeline (guards, sync, quick check, full check, repair, terminal tx with fy.OnGoodRun) on a night that is not
// the weekly check night, and assert on the stored fy_state and the rclone steps the fake saw.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/verify"
	"aam/internal/store"
)

const (
	finPrev = "FY25-26" // the previous year at bdT0 (29 Nov 2026, FY26-27)
	finCur  = "FY26-27"
)

// neverCheckNight is a weekly rule with no check night.
func neverCheckNight(string, time.Time) bool { return false }

// finRig is a fy-mode cloud rig with both years at the source, no weekly check night, and (when clockOK) an
// Internet time source that follows the test clock so every night's clock is confirmed (repair needs it).
func finRig(t *testing.T, clockOK bool) *pipeRig {
	t.Helper()
	o := pipeOpts{years: []string{finPrev, finCur}, nightRule: neverCheckNight}
	if clockOK {
		o.clock = fcChecker(t, bdT0)
	}
	g := newPipeRig(t, o)
	if clockOK {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Date", g.env.Clock.Now().UTC().Format(http.TimeFormat))
		}))
		t.Cleanup(srv.Close)
		o.clock.URL = srv.URL
	}
	return g
}

// finOccurrence writes one QUEUED cloud occurrence at `at` with the real pass orders: the current year 0 and,
// when withPrev, the previous year 1.
func finOccurrence(g *pipeRig, at time.Time, trigger string, withPrev bool) (cur, prev store.Run) {
	g.t.Helper()
	ctx := context.Background()
	passes := []runner.PassSpec{{FY: finCur, Order: 0}}
	if withPrev {
		passes = append(passes, runner.PassSpec{FY: finPrev, Order: 1})
	}
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: "cloud", ScheduledFor: at, Trigger: trigger,
			Passes: passes, EnqueuedAt: at})
		return err
	}); err != nil {
		g.t.Fatalf("WriteOccurrence: %v", err)
	}
	for _, id := range res.RowIDs {
		r := g.row(id)
		switch r.FY {
		case finCur:
			cur = r
		case finPrev:
			prev = r
		}
	}
	return cur, prev
}

// finState is the stored fy_state of the previous year for cloud ("" when absent).
func finState(g *pipeRig) string {
	g.t.Helper()
	v, _, err := g.env.DB.GetSetting(context.Background(), store.KeyFYState("cloud", finPrev))
	if err != nil {
		g.t.Fatal(err)
	}
	return v
}

// finFullCheck returns detail.full_check and detail.full_check_due of row id (nil, "" when absent).
func finFullCheck(g *pipeRig, id int64) (map[string]any, string) {
	d := g.detail(id)
	fc, _ := d["full_check"].(map[string]any)
	due, _ := d["full_check_due"].(string)
	return fc, due
}

// (a) A "Run now" on a night that is not the check night: the previous year's SUCCESS pass runs the full
// comparison; it is clean, so the year retires. The current year's pass does not compare.
func TestFinalBackup_CleanFullCompareRetires(t *testing.T) {
	for _, trigger := range []string{"manual", "scheduled"} {
		t.Run(trigger, func(t *testing.T) {
			g := finRig(t, true)
			cur, prev := finOccurrence(g, bdT0, trigger, true)
			g.run(context.Background(), cur)
			g.wantStatus(prev.ID, "SUCCESS", "", "")
			g.wantStatus(cur.ID, "SUCCESS", "", "")
			fc, due := finFullCheck(g, prev.ID)
			if fc == nil || fc["result"] != verify.FullVerified || due != verify.DueFinalBackup {
				t.Fatalf("previous year full_check = %v due %q, want verified/%s", fc, due, verify.DueFinalBackup)
			}
			if fc, _ := finFullCheck(g, cur.ID); fc != nil {
				t.Fatalf("current year compared on an ordinary night: %v", fc)
			}
			if n := len(g.tool.steps("full_check")); n != 1 {
				t.Fatalf("full checks = %d, want 1 (the previous year only)", n)
			}
			if st := finState(g); st != "retired" {
				t.Fatalf("fy_state = %q, want retired", st)
			}
		})
	}
}

// (b) The full comparison finds a difference it may not repair (clock not confirmed): CHECK_FAILED, the year
// stays open. A comparison that could not check leaves the pass SUCCESS (existing rule) but does not retire
// the year either: the quick check alone never closes it.
func TestFinalBackup_DirtyOrFailedCompareDoesNotRetire(t *testing.T) {
	t.Run("differences not repaired", func(t *testing.T) {
		g := finRig(t, false)
		g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* bad.txt\n"})
		cur, prev := finOccurrence(g, bdT0, "manual", true)
		g.run(context.Background(), cur)
		g.wantStatus(prev.ID, "CHECK_FAILED", "differences", faults.CodeCHK01)
		if len(g.tool.steps("repair")) != 0 {
			t.Fatal("repaired on an unconfirmed clock")
		}
		if st := finState(g); st == "retired" {
			t.Fatal("year retired after a dirty full comparison")
		}
	})
	t.Run("could not check", func(t *testing.T) {
		g := finRig(t, true)
		g.tool.on("full_check", pStep{exit: 2, diff: "= doc.txt\n"})
		cur, prev := finOccurrence(g, bdT0, "manual", true)
		g.run(context.Background(), cur)
		g.wantStatus(prev.ID, "SUCCESS", "", "")
		if fc, _ := finFullCheck(g, prev.ID); fc == nil || fc["result"] != verify.FullCouldNotCheck {
			t.Fatalf("full_check = %v, want could_not_check", fc)
		}
		if st := finState(g); st == "retired" {
			t.Fatal("year retired on the quick check alone")
		}
	})
	t.Run("repair leaves a difference", func(t *testing.T) {
		g := finRig(t, true)
		g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* bad.txt\n"})
		g.tool.on("recheck", pStep{exit: 1, diff: "* bad.txt\n"})
		cur, prev := finOccurrence(g, bdT0, "manual", true)
		g.run(context.Background(), cur)
		g.wantStatus(prev.ID, "CHECK_FAILED", "differences", faults.CodeCHK01)
		if st := finState(g); st == "retired" {
			t.Fatal("year retired with a difference left after the repair")
		}
	})
}

// (c) Differences repaired from the same snapshot and a clean second check: the final backup counts.
func TestFinalBackup_RepairThenCleanRetires(t *testing.T) {
	g := finRig(t, true)
	g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* bad.txt\n+ gone.txt\n"})
	g.tool.on("recheck", pStep{diff: "= bad.txt\n= gone.txt\n"})
	cur, prev := finOccurrence(g, bdT0, "manual", true)
	g.run(context.Background(), cur)
	g.wantStatus(prev.ID, "SUCCESS", "", "")
	if fc, _ := finFullCheck(g, prev.ID); fc == nil || fc["result"] != verify.FullRepaired {
		t.Fatalf("full_check = %v, want repaired", fc)
	}
	if len(g.tool.steps("repair")) != 1 {
		t.Fatalf("repairs = %d, want 1", len(g.tool.steps("repair")))
	}
	if st := finState(g); st != "retired" {
		t.Fatalf("fy_state = %q, want retired", st)
	}
}

// (d) A current-year pass on a night that is not the check night: no full comparison (unchanged weekly rule),
// and the previous year is untouched.
func TestFinalBackup_CurrentYearOrdinaryNightNoCompare(t *testing.T) {
	g := finRig(t, true)
	cur, _ := finOccurrence(g, bdT0, "scheduled", false)
	g.run(context.Background(), cur)
	g.wantStatus(cur.ID, "SUCCESS", "", "")
	if n := len(g.tool.steps("full_check")); n != 0 {
		t.Fatalf("full checks = %d, want 0", n)
	}
	if fc, _ := finFullCheck(g, cur.ID); fc != nil {
		t.Fatalf("full_check = %v, want none", fc)
	}
	if st := finState(g); st == "retired" {
		t.Fatal("previous year retired by a current-year pass")
	}
}

// A full comparison cut off by the time limit is incomplete: the pass stays SUCCESS, the year is not retired, and
// the next night's final backup compares again; once that ends clean the year retires.
func TestFinalBackup_CutOffCompareRetriesNextNight(t *testing.T) {
	g := finRig(t, true)
	g.tool.on("full_check", pStep{killed: "wall"}, pStep{diff: "= doc.txt\n"})

	cur, prev := finOccurrence(g, bdT0, "scheduled", true)
	g.run(context.Background(), cur)
	g.wantStatus(prev.ID, "SUCCESS", "", "")
	if fc, _ := finFullCheck(g, prev.ID); fc == nil || fc["result"] != verify.FullIncomplete {
		t.Fatalf("night 1 full_check = %v, want incomplete", fc)
	}
	if st := finState(g); st == "retired" {
		t.Fatal("year retired after a cut-off comparison")
	}

	next := bdT0.Add(24 * time.Hour)
	g.env.Clock.Set(next)
	cur, prev = finOccurrence(g, next, "scheduled", true)
	g.run(context.Background(), cur)
	g.wantStatus(prev.ID, "SUCCESS", "", "")
	if fc, due := finFullCheck(g, prev.ID); fc == nil || fc["result"] != verify.FullVerified || due != verify.DueFinalBackup {
		t.Fatalf("night 2 full_check = %v due %q, want verified/%s", fc, due, verify.DueFinalBackup)
	}
	if n := len(g.tool.steps("full_check")); n != 2 {
		t.Fatalf("full checks = %d, want 2", n)
	}
	if st := finState(g); st != "retired" {
		t.Fatalf("fy_state = %q, want retired after the clean comparison", st)
	}
}
