package runner_test

// Regression tests of production review 1 (docs/reviews/2026-12-04_prod_review_1_pipeline.md), through the real
// backup run (executeBackupRun) on the pipeline rig.

import (
	"context"
	"testing"
	"time"
)

// R1-2: the check steps run without the stall watch (each has a wall limit); the sync keeps it.
func TestR1_2_CheckStepsWithoutStallWatch(t *testing.T) {
	g := newPipeRig(t, pipeOpts{checkNight: true, clockOK: true})
	g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* b.txt\n"})
	deadline := bdT0.Add(4 * time.Hour)
	rows := g.occurrence("cloud", &deadline)
	g.run(context.Background(), rows[0])
	for _, step := range []string{"check", "full_check", "repair", "recheck"} {
		calls := g.tool.steps(step)
		if len(calls) == 0 {
			t.Fatalf("step %s did not run; detail %s", step, g.row(rows[0].ID).DetailJSON)
		}
		for _, c := range calls {
			if c.StallWatch {
				t.Errorf("step %s runs with the stall watch", step)
			}
			if c.Limit <= 0 {
				t.Errorf("step %s has no wall limit", step)
			}
		}
	}
	for _, c := range g.tool.steps("transfer") {
		if !c.StallWatch {
			t.Error("the sync lost its stall watch")
		}
	}
}
