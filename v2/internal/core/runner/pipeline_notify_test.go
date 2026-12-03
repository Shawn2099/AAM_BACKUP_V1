package runner_test

// The wiring from a finished run to notify, through the real notify.Notifier and the real store: what notify
// receives is what the run recorded, not hand-fed inputs (CLAUDE.md: unit tests that hand-feed inputs can hide
// broken wiring between runner and notify).

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/notify"
	"aam/internal/store"
)

func openIncidents(t *testing.T, g *pipeRig, target string) []store.Incident {
	t.Helper()
	inc, err := g.env.DB.OpenIncidents(context.Background(), &target)
	if err != nil {
		t.Fatal(err)
	}
	return inc
}

// A snapshot lost mid-run and the live-drive retry (P175) failing on the source root: the FAILED row reaches
// notify, which opens one incident for the destination and year with the row's fault code and run id.
func TestPipeNotify_FailedPassRaisesIncident(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, probe: unreadable})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnLocked("Ledger.xlsx"), lnStats(0, 1, 0)},
		hook: func() {
			for _, id := range g.vss.Listed() {
				g.vss.Drop(id)
			}
		}})
	g.tool.on("live_retry", pStep{exit: 3, log: []map[string]any{lnStats(0, 1, 0)}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "FAILED", "fault", faults.CodeSRC01)
	inc := openIncidents(t, g, "cloud")
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeSRC01 || inc[0].FY != "FY26-27" || inc[0].LastRunID == nil || *inc[0].LastRunID != rows[0].ID {
		t.Fatalf("incidents = %+v", inc)
	}
	// The next night is good: the incident closes through the same wiring.
	g.env.Clock.Advance(24 * time.Hour)
	next := g.nightOccurrence("cloud", bdT0.Add(24*time.Hour))
	g.run(context.Background(), next[0])
	g.wantStatus(next[0].ID, "SUCCESS", "*", "")
	if inc := openIncidents(t, g, "cloud"); len(inc) != 0 {
		t.Fatalf("incidents after a good night = %+v", inc)
	}
}

// The same file skipped three nights in a row: notify reads the skipped-path streaks the run recorded and raises
// AAM-LCK-01 once for the destination and year (one incident per destination and year, no path in the key).
func TestPipeNotify_SkippedFileReachesLockedEscalation(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, probe: unreadable})
	night := func(at time.Time) store.Run {
		g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnLocked("Acc/Ledger.xlsx"), lnStats(1, 1, 0)}})
		g.tool.on("rerun", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
		rows := g.nightOccurrence("cloud", at)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")
		return rows[0]
	}
	var last store.Run
	for i := 0; i < 3; i++ {
		if i > 0 {
			if inc := openIncidents(t, g, "cloud"); len(inc) != 0 {
				t.Fatalf("after %d nights: %+v", i, inc)
			}
			g.env.Clock.Advance(24 * time.Hour)
		}
		last = night(bdT0.Add(time.Duration(i) * 24 * time.Hour))
	}
	f, _ := faults.Lookup(faults.CodeLCK01)
	wantKey := notify.IncidentKey(f.Class, "cloud", "FY26-27", faults.CodeLCK01, "")
	inc := openIncidents(t, g, "cloud")
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeLCK01 || inc[0].Key != wantKey || inc[0].LastRunID == nil || *inc[0].LastRunID != last.ID {
		t.Fatalf("incidents after three nights = %+v, want one %s with key %s", inc, faults.CodeLCK01, wantKey)
	}
	sk, _ := g.env.DB.SkippedPaths(context.Background(), "cloud", "FY26-27")
	if len(sk) != 1 || sk[0].Streak != 3 || sk[0].Nights != 3 {
		t.Fatalf("skipped record = %+v", sk)
	}
}

// nightOccurrence writes the occurrence of target scheduled at at.
func (g *pipeRig) nightOccurrence(targetName string, at time.Time) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: at, Trigger: "scheduled",
			Passes: []runner.PassSpec{{FY: "FY26-27", Order: 1}}, EnqueuedAt: at})
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
	var out []store.Run
	for _, id := range res.RowIDs {
		out = append(out, g.row(id))
	}
	return out
}
