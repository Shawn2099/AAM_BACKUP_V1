package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"aam/internal/store"
)

const (
	ledgerID1 = "{6A1B2C3D-0000-4E5F-8A9B-0123456789AB}"
	ledgerID2 = "{7A1B2C3D-0000-4E5F-8A9B-0123456789AB}"
	ledgerVol = `\\?\Volume{11111111-2222-3333-4444-555555555555}\`
)

func TestSTO100_SnapshotLedgerLifecycle(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	t0 := fixedNow()

	tok, err := db.BeginSnapshot(ctx, ledgerVol, nil, t0)
	if err != nil || len(tok) != 32 {
		t.Fatalf("BeginSnapshot = (%q, %v)", tok, err)
	}
	open, err := db.OpenSnapshots(ctx)
	if err != nil || len(open) != 1 || open[0].State != store.SnapCreating || open[0].ShadowID != "" || open[0].RunID != nil || !open[0].IntentAt.Equal(t0) {
		t.Fatalf("after intent: %+v, %v", open, err)
	}

	// The ID is stored upper case; the row becomes active.
	if err := db.MarkSnapshotActive(ctx, tok, "{6a1b2c3d-0000-4e5f-8a9b-0123456789ab}", `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy3`, t0.Add(3*time.Second)); err != nil {
		t.Fatalf("MarkSnapshotActive: %v", err)
	}
	if err := db.MarkSnapshotActive(ctx, tok, ledgerID2, "", t0); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second MarkSnapshotActive = %v, want ErrConflict", err)
	}
	open, _ = db.OpenSnapshots(ctx)
	if len(open) != 1 || open[0].State != store.SnapActive || open[0].ShadowID != ledgerID1 || open[0].CreatedAt == nil {
		t.Fatalf("after active: %+v", open)
	}

	if err := db.MarkSnapshotDeleted(ctx, ledgerID1, t0.Add(time.Hour), "released"); err != nil {
		t.Fatalf("MarkSnapshotDeleted: %v", err)
	}
	// Twice is fine (a crash after the delete and before the mark repeats both).
	if err := db.MarkSnapshotDeleted(ctx, ledgerID1, t0.Add(2*time.Hour), "again"); err != nil {
		t.Fatalf("second MarkSnapshotDeleted: %v", err)
	}
	if err := db.MarkSnapshotDeleted(ctx, ledgerID2, t0, ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown ID = %v, want ErrNotFound", err)
	}
	if open, _ = db.OpenSnapshots(ctx); len(open) != 0 {
		t.Fatalf("open after delete: %+v", open)
	}
	all, err := db.SnapshotRows(ctx)
	if err != nil || len(all) != 1 || all[0].State != store.SnapDeleted || all[0].DeletedAt == nil || !all[0].DeletedAt.Equal(t0.Add(time.Hour)) || all[0].Note != "released" {
		t.Fatalf("rows: %+v, %v", all, err)
	}
}

func TestSTO101_SnapshotLedgerAbandonAndRun(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	t0 := fixedNow()

	// A run row id is kept; deleting the run row clears it (retention) instead of failing.
	if err := db.ExecWriterForTest(ctx, `INSERT INTO runs (id, job, target, fy, "trigger", scheduled_for, enqueued_at, status, app_version)
		VALUES (41, 'backup', 'nas', 'FY26-27', 'scheduled', '2026-12-03T23:00:00+05:30', '2026-12-03T23:00:00+05:30', 'RUNNING', 't')`); err != nil {
		t.Fatal(err)
	}
	run := int64(41)
	tokRun, err := db.BeginSnapshot(ctx, ledgerVol, &run, t0)
	if err != nil {
		t.Fatal(err)
	}
	tokLost, err := db.BeginSnapshot(ctx, ledgerVol, nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	open, _ := db.OpenSnapshots(ctx)
	if len(open) != 2 || open[0].RunID == nil || *open[0].RunID != 41 {
		t.Fatalf("open: %+v", open)
	}
	if err := db.ExecWriterForTest(ctx, `DELETE FROM runs WHERE id = 41`); err != nil {
		t.Fatalf("delete run: %v", err)
	}
	open, _ = db.OpenSnapshots(ctx)
	if open[0].RunID != nil {
		t.Fatalf("run id not cleared: %+v", open[0])
	}

	if err := db.AbandonSnapshotIntent(ctx, tokLost, t0.Add(10*time.Minute), "no ID recorded"); err != nil {
		t.Fatalf("AbandonSnapshotIntent: %v", err)
	}
	if err := db.AbandonSnapshotIntent(ctx, tokLost, t0, ""); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second abandon = %v", err)
	}
	if err := db.MarkSnapshotActive(ctx, tokLost, ledgerID2, "", t0); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("activate abandoned = %v", err)
	}
	if err := db.MarkSnapshotActive(ctx, tokRun, ledgerID1, "", t0); err != nil {
		t.Fatal(err)
	}
	// An active row cannot be abandoned: it has an ID and must be deleted.
	if err := db.AbandonSnapshotIntent(ctx, tokRun, t0, ""); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("abandon active = %v", err)
	}
	open, _ = db.OpenSnapshots(ctx)
	if len(open) != 1 || open[0].Token != tokRun || open[0].DevicePath != "" {
		t.Fatalf("open: %+v", open)
	}

	// The schema refuses inconsistent rows directly too.
	if err := db.ExecWriterForTest(ctx, `INSERT INTO snapshots (token, volume, state, intent_at) VALUES ('x', 'v', 'active', '2026-12-03T00:00:00+05:30')`); err == nil {
		t.Fatal("active row without an ID accepted")
	}
	if err := db.ExecWriterForTest(ctx, `INSERT INTO snapshots (token, shadow_id, volume, state, intent_at) VALUES ('y', ?, 'v', 'active', '2026-12-03T00:00:00+05:30')`, ledgerID1); err == nil {
		t.Fatal("duplicate shadow ID accepted")
	}
	if _, err := db.BeginSnapshot(ctx, " ", nil, t0); err == nil {
		t.Fatal("intent without volume accepted")
	}
}

func TestSTO102_SourceVolumeSerial(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	if s, ok, err := db.SourceVolumeSerial(ctx); err != nil || ok || s != "" {
		t.Fatalf("fresh = (%q, %v, %v)", s, ok, err)
	}
	if err := db.SetSourceVolumeSerial(ctx, "1A2B-3C4D"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSourceVolumeSerial(ctx, "BEEF-0001"); err != nil {
		t.Fatal(err)
	}
	if s, ok, err := db.SourceVolumeSerial(ctx); err != nil || !ok || s != "BEEF-0001" {
		t.Fatalf("after set = (%q, %v, %v)", s, ok, err)
	}
	if err := db.SetSourceVolumeSerial(ctx, ""); err == nil {
		t.Fatal("empty serial accepted")
	}
}
