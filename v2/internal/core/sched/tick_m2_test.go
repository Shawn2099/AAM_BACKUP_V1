package sched_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/store"
)

func newExpiredDecision(t *testing.T, db *store.DB, now time.Time) int64 {
	t.Helper()
	exp := now.Add(-time.Minute)
	id, err := db.CreateDecision(context.Background(), store.Decision{
		Kind: "allow_deletes", Target: "cloud", ParamsJSON: `{"cap":20}`,
		CreatedBy: "admin", CreatedAt: now.Add(-49 * time.Hour), ExpiresAt: &exp, State: "OPEN",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TCK-007: decision expiry runs on each normal tick, and not during startup grace.
func TestTCK007_TickExpiresDecisions(t *testing.T) {
	ctx := context.Background()

	sGrace, envG, _ := setupSched(t, 30*time.Second)
	idG := newExpiredDecision(t, envG.DB, envG.Clock.Now())
	sGrace.Tick(ctx)
	if d, _ := envG.DB.GetDecision(ctx, idG); d.State != "OPEN" {
		t.Fatalf("during grace decision state = %s, want OPEN", d.State)
	}

	s, env, _ := setupSched(t, 5*time.Minute)
	id := newExpiredDecision(t, env.DB, env.Clock.Now())
	s.Tick(ctx)
	if d, _ := env.DB.GetDecision(ctx, id); d.State != "EXPIRED" {
		t.Fatalf("after normal tick decision state = %s, want EXPIRED", d.State)
	}
}
