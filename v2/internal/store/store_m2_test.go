package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

func openM2TestDB(t *testing.T, now time.Time) *store.DB {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeCreate,
		Root: t.TempDir(),
		Now:  func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSTO037_043_DecisionsAndIncidentsM2(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, buildinfo.IST())
	db := openM2TestDB(t, now)

	// Create OPEN allow_deletes decision and verify OpenDecision / ListOpenDecisions / GetDecision.
	exp := now.Add(48 * time.Hour)
	id1, err := db.CreateDecision(ctx, store.Decision{
		Kind:       "allow_deletes",
		Target:     "cloud",
		FY:         "FY26-27",
		ParamsJSON: `{"cap":120}`,
		CreatedBy:  "admin",
		CreatedAt:  now,
		ExpiresAt:  &exp,
		State:      "OPEN",
	})
	if err != nil || id1 <= 0 {
		t.Fatalf("CreateDecision: id=%d err=%v", id1, err)
	}

	got, err := db.OpenDecision(ctx, "cloud", "FY26-27", "allow_deletes", now.Add(time.Hour))
	if err != nil || got == nil || got.ID != id1 {
		t.Fatalf("OpenDecision: got=%+v err=%v", got, err)
	}
	// Expired at exact expires_at.
	gotExp, err := db.OpenDecision(ctx, "cloud", "FY26-27", "allow_deletes", exp)
	if err != nil || gotExp != nil {
		t.Fatalf("OpenDecision at expiry: got=%+v err=%v", gotExp, err)
	}

	openList, err := db.ListOpenDecisions(ctx)
	if err != nil || len(openList) != 1 {
		t.Fatalf("ListOpenDecisions: len=%d err=%v", len(openList), err)
	}

	// STO-037: MarkDecision USED, second mark -> ErrConflict.
	runID := int64(5)
	if err := db.MarkDecision(ctx, id1, "USED", &runID); err != nil {
		t.Fatalf("MarkDecision: %v", err)
	}
	if err := db.MarkDecision(ctx, id1, "CANCELLED", nil); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second MarkDecision: got %v, want ErrConflict", err)
	}
	dec1, err := db.GetDecision(ctx, id1)
	if err != nil || dec1.State != "USED" || dec1.UsedRunID == nil || *dec1.UsedRunID != 5 {
		t.Fatalf("GetDecision: %+v err=%v", dec1, err)
	}

	// ExpireDecisions only expires allow_deletes with expires_at <= now.
	_, err = db.CreateDecision(ctx, store.Decision{
		Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", CreatedBy: "admin", CreatedAt: now, ExpiresAt: &exp, State: "OPEN",
	})
	if err != nil {
		t.Fatalf("CreateDecision 2: %v", err)
	}
	nExp, err := db.ExpireDecisions(ctx, exp)
	if err != nil || nExp != 1 {
		t.Fatalf("ExpireDecisions: n=%d err=%v", nExp, err)
	}

	// STO-041..043: Incident queries (HeldExpired, IncidentsByFollowup, HasOpenIncidentForTarget).
	heldPast := now.Add(-time.Minute)
	fup := int64(99)
	if err := db.PutIncident(ctx, store.Incident{
		Key:           "k1",
		Class:         "run_failed",
		Kind:          "ACTION",
		FaultCode:     "AAM-NET-01",
		Target:        "cloud",
		FY:            "FY26-27",
		Job:           "backup",
		OpenedAt:      now.Add(-2 * time.Hour),
		HeldUntil:     &heldPast,
		FollowupRunID: &fup,
	}); err != nil {
		t.Fatalf("PutIncident: %v", err)
	}
	held, err := db.HeldExpired(ctx, now)
	if err != nil || len(held) != 1 || held[0].Key != "k1" {
		t.Fatalf("HeldExpired: %+v err=%v", held, err)
	}
	byFup, err := db.IncidentsByFollowup(ctx, fup)
	if err != nil || len(byFup) != 1 || byFup[0].Key != "k1" {
		t.Fatalf("IncidentsByFollowup: %+v err=%v", byFup, err)
	}
	hasOpen, err := db.HasOpenIncidentForTarget(ctx, "cloud")
	if err != nil || !hasOpen {
		t.Fatalf("HasOpenIncidentForTarget: %v err=%v", hasOpen, err)
	}
}

func TestSTO054_PurgeDecisionsAndIncidents(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, buildinfo.IST())
	db := openM2TestDB(t, now)

	old := now.Add(-400 * 24 * time.Hour)
	cutoff := now.Add(-365 * 24 * time.Hour)

	_, err := db.CreateDecision(ctx, store.Decision{
		Kind: "allow_deletes", Target: "cloud", FY: "FY25-26", CreatedBy: "admin", CreatedAt: old, ExpiresAt: &old, State: "EXPIRED",
	})
	if err != nil {
		t.Fatalf("CreateDecision old: %v", err)
	}
	_, err = db.CreateDecision(ctx, store.Decision{
		Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", CreatedBy: "admin", CreatedAt: old, ExpiresAt: &old, State: "OPEN",
	})
	if err != nil {
		t.Fatalf("CreateDecision open: %v", err)
	}

	var purged int
	if err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		purged, err = tx.PurgeDecisions(ctx, cutoff)
		return err
	}); err != nil || purged != 1 {
		t.Fatalf("PurgeDecisions: purged=%d err=%v", purged, err)
	}
}
