package web

import (
	"context"
	"testing"

	"aam/internal/config"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

func TestPrepareDecisionAllowDeletesWholeDrive(t *testing.T) {
	ctx := context.Background()
	env := tempenv.New(t, tempenv.Options{})
	now := env.Clock.Now()
	planned := int64(30)
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "test",
		})
		if err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "COPY_ONLY", StatusReason: "g3", EndedAt: now, PlannedDeletes: &planned})
	}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Source.Mode = "whole_drive"
	p, err := PrepareDecision(ctx, Deps{Store: env.DB, Now: env.Clock.Now, Config: func() *config.Config { return &cfg }},
		DecisionRequest{Kind: "allow_deletes", Target: "cloud"})
	if err != nil || p.Summary == "" {
		t.Fatalf("PrepareDecision = %+v, %v; want a summary", p, err)
	}
}
