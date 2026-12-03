package store_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/store"
)

func putOpenIncident(t *testing.T, db *store.DB, key string, opened time.Time) {
	t.Helper()
	if err := db.PutIncident(context.Background(), store.Incident{
		Key: key, Class: "service", Kind: "ACTION", FaultCode: "AAM-SVC-01", OpenedAt: opened,
	}); err != nil {
		t.Fatal(err)
	}
}

// Review finding C (A3): two processes cannot both claim the same incident for mailing; a claim left behind by
// a process that died becomes sendable again after its TTL; a claim dated far in the future (clock went back)
// does not block for ever; a claim on a state that changed (another process mailed it) fails.
func TestClaimIncidentSend(t *testing.T) {
	ctx := context.Background()
	now := istT(2026, 12, 3, 7, 0)
	db := openTestDB(t, t.TempDir(), now)
	const key = "service:-:-:AAM-SVC-01"
	putOpenIncident(t, db, key, now)

	ok, tok, err := db.ClaimIncidentSend(ctx, key, 0, now, store.IncidentClaimTTL)
	if err != nil || !ok || tok == "" {
		t.Fatalf("first claim = (%v, %q, %v)", ok, tok, err)
	}
	// The other process (the service's Flush) tries a few seconds later: refused.
	if ok2, _, err := db.ClaimIncidentSend(ctx, key, 0, now.Add(5*time.Second), store.IncidentClaimTTL); err != nil || ok2 {
		t.Fatalf("second claim while the first is live = (%v, %v), want refused", ok2, err)
	}
	// A Put from a struct read earlier neither drops nor restores the claim.
	inc, err := db.GetIncident(ctx, key)
	if err != nil || inc == nil || inc.SendingUntil == nil {
		t.Fatalf("claim not visible: %+v %v", inc, err)
	}
	inc.DetailJSON = `{"x":"1"}`
	if err := db.PutIncident(ctx, *inc); err != nil {
		t.Fatal(err)
	}
	if ok2, _, _ := db.ClaimIncidentSend(ctx, key, 0, now.Add(10*time.Second), store.IncidentClaimTTL); ok2 {
		t.Fatal("PutIncident dropped the live claim")
	}

	// The first process sent the mail (sends 0 -> 1) and released its claim: a claim on the old state fails.
	inc, _ = db.GetIncident(ctx, key)
	inc.Sends, inc.FirstMailedAt, inc.LastSentAt = 1, &now, &now
	if err := db.PutIncident(ctx, *inc); err != nil {
		t.Fatal(err)
	}
	if err := db.ReleaseIncidentSend(ctx, key, tok); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetIncident(ctx, key); got.SendingUntil != nil {
		t.Fatalf("claim not released: %v", got.SendingUntil)
	}
	if ok2, _, _ := db.ClaimIncidentSend(ctx, key, 0, now.Add(20*time.Second), store.IncidentClaimTTL); ok2 {
		t.Fatal("claim on a stale sends count succeeded: the incident would be mailed twice")
	}

	// A claim whose process died: refused before the TTL, taken after it.
	ok, _, _ = db.ClaimIncidentSend(ctx, key, 1, now.Add(time.Minute), store.IncidentClaimTTL)
	if !ok {
		t.Fatal("claim for a reminder refused")
	}
	if ok2, _, _ := db.ClaimIncidentSend(ctx, key, 1, now.Add(10*time.Minute), store.IncidentClaimTTL); ok2 {
		t.Fatal("claim taken before the dead claim expired")
	}
	ok, tok2, _ := db.ClaimIncidentSend(ctx, key, 1, now.Add(time.Minute+store.IncidentClaimTTL), store.IncidentClaimTTL)
	if !ok {
		t.Fatal("expired claim of a dead process still blocks the mail")
	}
	// Releasing an older token does not drop the newer claim.
	if err := db.ReleaseIncidentSend(ctx, key, tok); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetIncident(ctx, key); got.SendingUntil == nil {
		t.Fatal("old token released the newer claim")
	}
	_ = db.ReleaseIncidentSend(ctx, key, tok2)

	// Clock went back 3 h after a claim: the claim lies more than the TTL ahead and does not block.
	if ok, _, _ := db.ClaimIncidentSend(ctx, key, 1, now.Add(2*time.Hour), store.IncidentClaimTTL); !ok {
		t.Fatal("claim refused")
	}
	if ok, _, _ := db.ClaimIncidentSend(ctx, key, 1, now.Add(-time.Hour), store.IncidentClaimTTL); !ok {
		t.Fatal("a claim dated far in the future (clock went back) blocks the mail")
	}

	// A closed incident is never claimed.
	if closed, err := db.CloseOpenIncident(ctx, key, now.Add(3*time.Hour), "ok"); err != nil || !closed {
		t.Fatalf("CloseOpenIncident = (%v, %v)", closed, err)
	}
	if got, _ := db.GetIncident(ctx, key); got.SendingUntil != nil {
		t.Fatal("closing kept the send claim: a reopened incident would wait for it to expire")
	}
	if closed, _ := db.CloseOpenIncident(ctx, key, now.Add(3*time.Hour), "ok"); closed {
		t.Fatal("second close reported closing again: RESOLVED would be mailed twice")
	}
	if ok, _, _ := db.ClaimIncidentSend(ctx, key, 1, now.Add(5*time.Hour), store.IncidentClaimTTL); ok {
		t.Fatal("closed incident claimed")
	}
}

// Review finding B: a QUEUED backup row scheduled at or after the due time is returned (it waits behind another
// job); a QUEUED row of an older occurrence is not.
func TestBackupRowsSinceQueued(t *testing.T) {
	ctx := context.Background()
	now := istT(2026, 12, 3, 7, 0)
	db := openTestDB(t, t.TempDir(), now)
	due := istT(2026, 12, 3, 3, 0)
	var current, older int64
	err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		if current, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: due, Status: string(status.Queued)}); err != nil {
			return err
		}
		older, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: due.Add(-24 * time.Hour), Status: string(status.Queued)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.BackupRowsSince(ctx, "cloud", due)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != current {
		t.Fatalf("rows = %+v, want only the queued row %d (not %d)", rows, current, older)
	}
}
