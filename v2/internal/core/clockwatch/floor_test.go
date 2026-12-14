package clockwatch_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/faults"
	"aam/internal/store"
)

// startedRun stores one run row started at at.
func startedRun(t *testing.T, w *world, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := w.env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1,
			Trigger: "scheduled", ScheduledFor: at, Status: "QUEUED"})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at}); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: at.Add(time.Hour)})
	}); err != nil {
		t.Fatal(err)
	}
}

// Review s5 "smaller gap": no last good time stored (clock_state missing or reset, R2-6), no internet, and the
// clock years back at boot. The newest run start is the floor: the tick pauses with one clock mail and does not
// save the wrong date as last good; when the clock is right again the episode closes. The run-start check
// pauses too.
func TestNoLastGoodFloorIsNewestRunStart(t *testing.T) {
	for _, entry := range []string{"tick", "run check"} {
		t.Run(entry, func(t *testing.T) {
			w := newWorld(t)
			ctx := context.Background()
			w.offline = true
			startedRun(t, w, t0.Add(-24*time.Hour))
			w.jump(-7 * 365 * 24 * time.Hour) // the dead battery: the machine boots 7 years back
			wt := w.watcher()

			var paused bool
			if entry == "tick" {
				paused = wt.Tick(ctx)
			} else {
				paused = check(wt, w).Result.Kind == clockcheck.KindSkewed
			}
			if !paused {
				t.Fatal("clock 7 years behind the newest run start, no last good, no internet: not paused")
			}
			if got := w.codes(); len(got) != 1 || got[0] != faults.CodeCLK03 {
				t.Fatalf("raised %v, want one %s", got, faults.CodeCLK03)
			}
			for i := 0; i < 5; i++ {
				w.pass(time.Minute)
				if !wt.Tick(ctx) {
					t.Fatal("tick resumed under the wrong clock")
				}
			}
			if lg := lastGoodOf(t, stateOf(t, w)); lg != "0001-01-01T00:00:00Z" {
				t.Fatalf("last good saved under the wrong clock: %s", lg)
			}
			if len(w.raised) != 1 {
				t.Fatalf("raised %v, want one mail", w.codes())
			}

			// The clock is set right (still offline): the next full check, 5 minutes after the last, ends it.
			w.jump(7 * 365 * 24 * time.Hour)
			w.pass(6 * time.Minute)
			if wt.Tick(ctx) {
				t.Fatal("still paused after the clock was set right")
			}
			if w.closes != 1 || len(w.raised) != 1 {
				t.Fatalf("closes %d raised %v, want one close and no new mail", w.closes, w.codes())
			}
		})
	}
}

// The floor does not pause a clock that is right: a run started earlier today, nothing stored, no internet.
func TestNoLastGoodFloorQuietWhenRight(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.offline = true
	startedRun(t, w, t0.Add(-2*time.Hour))
	wt := w.watcher()
	if wt.Tick(ctx) {
		t.Fatal("paused a right clock")
	}
	if lg := lastGoodOf(t, stateOf(t, w)); lg == "0001-01-01T00:00:00Z" {
		t.Fatal("last good not saved on a quiet tick")
	}
	if len(w.raised) != 0 {
		t.Fatalf("raised %v", w.codes())
	}
}
