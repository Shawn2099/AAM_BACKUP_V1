package runner_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/store"
)

// P251: the client changes source.path in the dashboard settings. The save ends in app.SetConfig, which swaps the
// live config pointer; the runner takes its config from that pointer at the start of every run (pipeline.run).
// So the next backup pass must read the FY folders of the NEW source, with no service restart. The rig's
// config is the same shape: a closure over one pointer that the test changes, as SetConfig does.

// p251TransferFrom is the FY26-27 source argument of each transfer call of the rig's tool, in call order.
func p251TransferFrom(g *pipeRig) []string {
	var out []string
	for _, c := range g.tool.steps("transfer") {
		for _, a := range c.Args {
			if strings.HasSuffix(filepath.ToSlash(a), "/FY26-27") {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

func TestP251_SourcePathChangeReadByNextPassWithoutRestart(t *testing.T) {
	g := newPipeRig(t, pipeOpts{noSnap: true})
	oldSrc := g.src

	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	first := p251TransferFrom(g)
	if len(first) != 1 || !strings.HasPrefix(first[0], oldSrc) {
		t.Fatalf("first pass transfer sources = %v, want one under the old source %s", first, oldSrc)
	}

	// The dashboard save: a new source folder with the FY folder under it, swapped into the live config.
	newSrc := bdSource(t, "FY26-27")
	g.cfg.Source.Path = newSrc
	g.env.Clock.Set(g.env.Clock.Now().Add(24 * time.Hour))
	at := g.env.Clock.Now()

	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: "cloud", ScheduledFor: at,
			Trigger: "scheduled", Passes: []runner.PassSpec{{FY: "FY26-27", Order: 1}}, EnqueuedAt: at})
		return err
	}); err != nil {
		t.Fatalf("WriteOccurrence: %v", err)
	}
	g.run(ctx, g.row(res.RowIDs[0]))

	got := p251TransferFrom(g)
	if len(got) != 2 {
		t.Fatalf("transfer calls with an FY26-27 source = %v, want 2 (one per night)", got)
	}
	if !strings.HasPrefix(got[1], newSrc) || strings.HasPrefix(got[1], oldSrc) {
		t.Errorf("second pass read %s, want the new source %s (not %s)", got[1], newSrc, oldSrc)
	}
}
