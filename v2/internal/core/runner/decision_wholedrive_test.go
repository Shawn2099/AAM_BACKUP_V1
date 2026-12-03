package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/testsupport/diskfree"
)

// whole_drive rows have no FY: "Allow cleanup" must find them and write a decision with FY "".
func TestDecisionAllowDeletesWholeDrive(t *testing.T) {
	e := newDecEnv(t)
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    e.db,
		Targets:  map[string]target.Target{"cloud": nil},
		Config:   func() *config.Config { return &cfg },
		Now:      func() time.Time { return e.now },
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	runID := e.seedRun(t, "COPY_ONLY", "g3", "", "cloud", i64p(100), copyOnlyDetail)
	res, err := r.ApplyDecision(context.Background(), runner.DecisionRequest{
		Kind: "allow_deletes", Target: "cloud", FromRunID: runID, Actor: decActor,
	})
	if err != nil {
		t.Fatalf("ApplyDecision: %v", err)
	}
	dec, err := e.db.GetDecision(context.Background(), res.DecisionID)
	if err != nil {
		t.Fatal(err)
	}
	if dec.FY != "" || dec.State != "OPEN" {
		t.Fatalf("decision = %+v, want OPEN with empty FY", dec)
	}
}
