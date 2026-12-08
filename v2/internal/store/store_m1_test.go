package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
	"aam/internal/store"
)

func istT(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, buildinfo.IST())
}

func openTestDB(t *testing.T, root string, now time.Time) *store.DB {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeCreate,
		Root: root,
		Now:  func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Open ModeCreate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSTO005_to_010_AutoRestoreAndModes(t *testing.T) {
	ctx := context.Background()
	now := istT(2027, 4, 1, 10, 0)

	// STO-005: ModeTool on missing file
	emptyDir := t.TempDir()
	_, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: emptyDir, Now: func() time.Time { return now }})
	if !errors.Is(err, store.ErrNoDatabase) {
		t.Fatalf("STO-005 got %v, want ErrNoDatabase", err)
	}
	if _, statErr := os.Stat(filepath.Join(emptyDir, "aam.db")); !os.IsNotExist(statErr) {
		t.Fatalf("STO-005 ModeTool created aam.db")
	}

	// Prepare a valid backup in another dir
	dir := t.TempDir()
	db := openTestDB(t, dir, now)
	if err := db.SetSetting(ctx, "marker", "good-11-24"); err != nil {
		t.Fatal(err)
	}
	bak24 := filepath.Join(dir, "aam.db.bak-2027-11-24")
	if err := db.VacuumInto(ctx, bak24); err != nil {
		t.Fatalf("VacuumInto: %v", err)
	}
	// STO-047: same-day dest replaced and tmp removed
	if err := db.SetSetting(ctx, "marker", "good-11-24-v2"); err != nil {
		t.Fatal(err)
	}
	if err := db.VacuumInto(ctx, bak24); err != nil {
		t.Fatalf("VacuumInto overwrite: %v", err)
	}
	if _, err := os.Stat(bak24 + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("STO-047 .tmp still exists")
	}
	_ = db.Close()

	// Create a newer backup with min_reader_version = 999 (STO-010)
	dirHigh := t.TempDir()
	dbH := openTestDB(t, dirHigh, now)
	_ = dbH.SetSetting(ctx, "min_reader_version", "999")
	bak26 := filepath.Join(dir, "aam.db.bak-2027-11-26")
	if err := dbH.VacuumInto(ctx, bak26); err != nil {
		t.Fatal(err)
	}
	_ = dbH.Close()

	// Create a corrupt backup newer than bak24
	bak25 := filepath.Join(dir, "aam.db.bak-2027-11-25")
	if err := os.WriteFile(bak25, []byte("not a sqlite db"), 0600); err != nil {
		t.Fatal(err)
	}

	// Corrupt aam.db and write a -wal file
	if err := os.WriteFile(filepath.Join(dir, "aam.db"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aam.db-wal"), []byte("stale-wal"), 0600); err != nil {
		t.Fatal(err)
	}

	// STO-009: ModeTool on damaged DB -> ErrCorruptNoBackup, nothing moved
	_, _, err = store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: dir, Now: func() time.Time { return now }})
	if !errors.Is(err, store.ErrCorruptNoBackup) {
		t.Fatalf("STO-009 got %v, want ErrCorruptNoBackup", err)
	}

	// STO-057: ModeReadOnly on damaged DB -> ErrCorruptNoBackup, nothing moved
	_, _, err = store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: dir, Now: func() time.Time { return now }})
	if !errors.Is(err, store.ErrCorruptNoBackup) {
		t.Fatalf("STO-057 damaged got %v, want ErrCorruptNoBackup", err)
	}

	// STO-006 + STO-010: ModeService auto-restores from bak-2027-11-24
	restored, rep, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: dir, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("STO-006 ModeService restore: %v", err)
	}
	defer restored.Close()
	if rep.RestoredFrom != "aam.db.bak-2027-11-24" {
		t.Fatalf("STO-006 RestoredFrom = %q, want aam.db.bak-2027-11-24", rep.RestoredFrom)
	}
	if rep.CorruptMovedTo == "" {
		t.Fatalf("STO-006 CorruptMovedTo is empty")
	}
	if _, err := os.Stat(filepath.Join(dir, rep.CorruptMovedTo)); err != nil {
		t.Fatalf("STO-006 corrupt file not moved: %v", err)
	}
	val, ok, err := restored.GetSetting(ctx, "marker")
	if err != nil || !ok || val != "good-11-24-v2" {
		t.Fatalf("STO-006 marker = (%q, %v, %v)", val, ok, err)
	}
	restoredFrom, ok, err := restored.GetSetting(ctx, store.KeyDBRestoredFrom)
	if err != nil || !ok || restoredFrom != "aam.db.bak-2027-11-24" {
		t.Fatalf("STO-006 db_restored_from = (%q, %v, %v)", restoredFrom, ok, err)
	}
	// STO-057: ModeReadOnly on good DB
	ro, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: dir, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("STO-057 ModeReadOnly good: %v", err)
	}
	if err := ro.Write(ctx, func(tx *store.Tx) error { return nil }); !errors.Is(err, store.ErrReadOnly) {
		t.Fatalf("STO-057 Write on ReadOnly got %v, want ErrReadOnly", err)
	}
	_ = ro.Close()
	_ = restored.Close()

	// STO-008: missing DB in ModeService with backup -> restored
	if err := os.Remove(filepath.Join(dir, "aam.db")); err != nil {
		t.Fatal(err)
	}
	restored2, rep2, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: dir, Now: func() time.Time { return now }})
	if err != nil || rep2.RestoredFrom != "aam.db.bak-2027-11-24" {
		t.Fatalf("STO-008 got (%v, %q)", err, rep2.RestoredFrom)
	}
	_ = restored2.Close()

	// STO-007: no valid backup -> ErrCorruptNoBackup
	dirBad := t.TempDir()
	_ = os.WriteFile(filepath.Join(dirBad, "aam.db"), []byte("bad"), 0600)
	_ = os.WriteFile(filepath.Join(dirBad, "aam.db.bak-2027-11-24"), []byte("bad"), 0600)
	_, _, err = store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: dirBad, Now: func() time.Time { return now }})
	if !errors.Is(err, store.ErrCorruptNoBackup) {
		t.Fatalf("STO-007 got %v, want ErrCorruptNoBackup", err)
	}
}

func TestSTO016_ModeToolNotMigrated(t *testing.T) {
	ctx := context.Background()
	now := istT(2027, 4, 1, 10, 0)
	dir := t.TempDir()
	db := openTestDB(t, dir, now)
	_ = db.Close()

	fs2 := fstest.MapFS{
		"001_init.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
		"002_any.sql":  &fstest.MapFile{Data: []byte("SELECT 1;")},
		"003_any.sql":  &fstest.MapFile{Data: []byte("SELECT 1;")},
		"004_any.sql":  &fstest.MapFile{Data: []byte("SELECT 1;")},
		"005_any.sql":  &fstest.MapFile{Data: []byte("SELECT 1;")},
		"006_any.sql":  &fstest.MapFile{Data: []byte("SELECT 1;")},
		"007_next.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t2(x INT);")},
	}
	_, _, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: store.ModeTool, Root: dir, Now: func() time.Time { return now }}, fs2)
	if !errors.Is(err, store.ErrNotMigrated) {
		t.Fatalf("STO-016 got %v, want ErrNotMigrated", err)
	}
}

func TestSTO021_to_036_RunsAndSweep(t *testing.T) {
	ctx := context.Background()
	now := istT(2027, 4, 1, 18, 0)
	db := openTestDB(t, t.TempDir(), now)

	// STO-022: InsertOccurrence mixed deadline -> ErrMixedOccurrence
	dl1 := now.Add(6 * time.Hour)
	dl2 := now.Add(7 * time.Hour)
	err := db.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertOccurrence(ctx, []store.NewRun{
			{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl1, Status: "QUEUED", AppVersion: "v2"},
			{Job: "backup", Target: "cloud", FY: "FY27-28", PassOrder: 2, Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl2, Status: "QUEUED", AppVersion: "v2"},
		})
		return err
	})
	if !errors.Is(err, store.ErrMixedOccurrence) {
		t.Fatalf("STO-022 got %v, want ErrMixedOccurrence", err)
	}

	// STO-023: rollback leaves nothing
	sentinel := errors.New("boom")
	err = db.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertOccurrence(ctx, []store.NewRun{
			{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl1, Status: "QUEUED", AppVersion: "v2"},
		})
		if err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("STO-023 got %v", err)
	}
	has, err := db.HasRowsFor(ctx, "backup", "cloud", now)
	if err != nil || has {
		t.Fatalf("STO-023 HasRowsFor = (%v, %v), want false", has, err)
	}

	// STO-021: InsertOccurrence one tx
	var ids []int64
	err = db.Write(ctx, func(tx *store.Tx) error {
		var err error
		ids, err = tx.InsertOccurrence(ctx, []store.NewRun{
			{Job: "backup", Target: "cloud", FY: "FY25-26", PassOrder: 1, Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl1, Status: "QUEUED", AppVersion: "v2"},
			{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 2, Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl1, Status: "QUEUED", AppVersion: "v2"},
			{Job: "backup", Target: "cloud", FY: "FY27-28", PassOrder: 3, Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl1, Status: "QUEUED", AppVersion: "v2"},
		})
		return err
	})
	if err != nil || len(ids) != 3 || !(ids[0] < ids[1] && ids[1] < ids[2]) {
		t.Fatalf("STO-021 ids=%v err=%v", ids, err)
	}

	// STO-032: HasRowsFor / NewestScheduledFor
	if ok, err := db.HasRowsFor(ctx, "backup", "cloud", now); err != nil || !ok {
		t.Fatalf("STO-032 HasRowsFor = (%v, %v)", ok, err)
	}
	if ok, err := db.HasRowsFor(ctx, "backup", "nas", now); err != nil || ok {
		t.Fatalf("STO-032 HasRowsFor nas = (%v, %v)", ok, err)
	}
	newestSched, err := db.NewestScheduledFor(ctx, "backup", "cloud", "scheduled")
	if err != nil || newestSched == nil || !newestSched.Equal(now) {
		t.Fatalf("STO-032 NewestScheduledFor = (%v, %v)", newestSched, err)
	}

	// STO-024 + STO-025: NextRunnable order + not_before
	db2 := openTestDB(t, t.TempDir(), now)
	future := now.Add(time.Hour)
	past := now.Add(-time.Minute)
	var id1, id2, id3 int64
	err = db2.Write(ctx, func(tx *store.Tx) error {
		var err error
		id1, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry", ScheduledFor: now, NotBefore: &future, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		id2, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		id3, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry", ScheduledFor: now, NotBefore: &past, Status: "QUEUED", AppVersion: "v2"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	nr, err := db2.NextRunnable(ctx, []string{"backup"}, now)
	if err != nil || nr == nil || nr.ID != id2 {
		t.Fatalf("STO-024 first NextRunnable = %+v, err=%v (want id %d)", nr, err, id2)
	}
	// Mark id2 running, then id3 is next
	if err := db2.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, id2, store.RunStart{StartedAt: now, BootID: "b1", PID: 1, RunDir: "r1"})
	}); err != nil {
		t.Fatal(err)
	}
	nr, err = db2.NextRunnable(ctx, []string{"backup"}, now)
	if err != nil || nr == nil || nr.ID != id3 {
		t.Fatalf("STO-024 second NextRunnable = %+v, err=%v (want id %d)", nr, err, id3)
	}
	// Light jobs filter excludes backup
	nrLight, err := db2.NextRunnable(ctx, []string{"weekly_report"}, now)
	if err != nil || nrLight != nil {
		t.Fatalf("STO-024 light filter got %+v, err=%v", nrLight, err)
	}
	// Finish id3 and check STO-025 boundary not_before == future
	if err := db2.Write(ctx, func(tx *store.Tx) error {
		return tx.Finish(ctx, id3, store.Terminal{Status: "MISSED", StatusReason: "budget", EndedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	nr, err = db2.NextRunnable(ctx, []string{"backup"}, future)
	if err != nil || nr == nil || nr.ID != id1 {
		t.Fatalf("STO-025 not_before == now got %+v, err=%v (want %d)", nr, err, id1)
	}

	// STO-027 + STO-026: Supersede only QUEUED, then MarkRunning fails with ErrConflict
	var supCount int
	err = db2.Write(ctx, func(tx *store.Tx) error {
		var err error
		supCount, err = tx.Supersede(ctx, []int64{id1, id2}, 999)
		return err
	})
	if err != nil || supCount != 1 {
		t.Fatalf("STO-027 Supersede = (%d, %v), want 1", supCount, err)
	}
	err = db2.Write(ctx, func(tx *store.Tx) error {
		return tx.MarkRunning(ctx, id1, store.RunStart{StartedAt: now, BootID: "b1", PID: 1, RunDir: "r1"})
	})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("STO-026 MarkRunning superseded got %v, want ErrConflict", err)
	}

	// STO-029: terminal immutability + SetShutdownDetail / SetDecisionID succeed
	err = db2.Write(ctx, func(tx *store.Tx) error { return tx.MergeDetail(ctx, id1, `{"x":1}`) })
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("STO-029 MergeDetail terminal got %v", err)
	}
	err = db2.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetShutdownDetail(ctx, id1, `{"ok":true}`); err != nil {
			return err
		}
		return tx.SetDecisionID(ctx, id1, 42)
	})
	if err != nil {
		t.Fatalf("STO-029 SetShutdownDetail/SetDecisionID: %v", err)
	}

	// STO-028: DeleteQueuedRetries
	err = db2.Write(ctx, func(tx *store.Tx) error {
		if _, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "retry", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"}); err != nil {
			return err
		}
		if _, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"}); err != nil {
			return err
		}
		n, err := tx.DeleteQueuedRetries(ctx, "backup", "nas")
		if err != nil {
			return err
		}
		if n != 1 {
			t.Fatalf("STO-028 deleted %d, want 1", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// STO-033, STO-034, STO-035, STO-060: AbandonRunning, UnresolvedAbandoned, CountAbandoned
	db3 := openTestDB(t, t.TempDir(), now)
	var r1, r2, rLight int64
	err = db3.Write(ctx, func(tx *store.Tx) error {
		var err error
		r1, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		r2, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY27-28", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		rLight, err = tx.InsertRun(ctx, store.NewRun{Job: "weekly_report", Target: "", FY: "", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		_, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, r1, store.RunStart{StartedAt: now, BootID: "b", PID: 1, RunDir: "d"}); err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, r2, store.RunStart{StartedAt: now, BootID: "b", PID: 2, RunDir: "d2"}); err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, rLight, store.RunStart{StartedAt: now, BootID: "b", PID: 3, RunDir: "d3"}); err != nil {
			return err
		}
		return tx.SetPhase(ctx, r1, "transfer")
	})
	if err != nil {
		t.Fatal(err)
	}
	var ab []store.Run
	err = db3.Write(ctx, func(tx *store.Tx) error {
		var err error
		ab, err = tx.AbandonRunning(ctx, "crash", now.Add(time.Minute))
		return err
	})
	if err != nil || len(ab) != 3 {
		t.Fatalf("STO-033 AbandonRunning len=%d err=%v", len(ab), err)
	}
	unres, err := db3.UnresolvedAbandoned(ctx)
	if err != nil || len(unres) != 3 {
		t.Fatalf("STO-034/060 UnresolvedAbandoned len=%d err=%v", len(unres), err)
	}
	// Resolve r1 with a later retry row
	err = db3.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	unres, err = db3.UnresolvedAbandoned(ctx)
	if err != nil || len(unres) != 2 {
		t.Fatalf("STO-034 after retry UnresolvedAbandoned len=%d err=%v", len(unres), err)
	}
	cnt, err := db3.CountAbandoned(ctx, "backup", "cloud", now, "FY26-27")
	if err != nil || cnt != 1 {
		t.Fatalf("STO-035 CountAbandoned = (%d, %v), want 1", cnt, err)
	}

	// STO-031: EXPLAIN QUERY PLAN uses runs_open
	plans, err := db3.ExplainPlansForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, plan := range plans {
		if name == "HasRowsFor" {
			if !strings.Contains(plan, "runs_occ") {
				t.Errorf("STO-031 %s plan = %q, want runs_occ", name, plan)
			}
		} else if !strings.Contains(plan, "runs_open") {
			t.Errorf("STO-031 %s plan = %q, want runs_open", name, plan)
		}
	}

	// STO-036: LastGoodForFY / ForTarget / HasGoodSince
	good, err := db3.LastGoodForFY(ctx, "cloud", "FY26-27")
	if err != nil || good != nil {
		t.Fatalf("STO-036 expected nil good before any good run, got %+v, %v", good, err)
	}
	var g1 int64
	err = db3.Write(ctx, func(tx *store.Tx) error {
		var err error
		g1, err = tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled", ScheduledFor: now, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, g1, store.RunStart{StartedAt: now, BootID: "b", PID: 1, RunDir: "d"}); err != nil {
			return err
		}
		return tx.Finish(ctx, g1, store.Terminal{Status: string(status.Success), EndedAt: now.Add(time.Minute)})
	})
	if err != nil {
		t.Fatal(err)
	}
	good, err = db3.LastGoodForFY(ctx, "cloud", "FY26-27")
	if err != nil || good == nil || good.ID != g1 {
		t.Fatalf("STO-036 LastGoodForFY = (%+v, %v)", good, err)
	}
	if hasSince, err := db3.HasGoodSince(ctx, "cloud", now); err != nil || !hasSince {
		t.Fatalf("STO-036 HasGoodSince inclusive = (%v, %v)", hasSince, err)
	}
}

func TestSTO048_049_050_053_055_BackupsRetentionConcurrency(t *testing.T) {
	ctx := context.Background()
	now := istT(2027, 4, 1, 10, 0)

	// STO-048: ListBackups / PruneBackups
	dir := t.TempDir()
	for d := 1; d <= 9; d++ {
		name := time.Date(2027, 4, d, 0, 0, 0, 0, time.UTC).Format("aam.db.bak-2006-01-02")
		_ = os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600)
	}
	_ = os.WriteFile(filepath.Join(dir, "aam.db.bak-junk"), []byte("x"), 0600)
	baks, err := store.ListBackups(dir)
	if err != nil || len(baks) != 9 || baks[0].Name != "aam.db.bak-2027-04-09" {
		t.Fatalf("STO-048 ListBackups = (%+v, %v)", baks, err)
	}
	removed, err := store.PruneBackups(dir, 7)
	if err != nil || len(removed) != 2 {
		t.Fatalf("STO-048 PruneBackups = (%v, %v)", removed, err)
	}

	// STO-049, STO-050, STO-055: PurgeRuns, PurgeIncidents, PurgeDecisions, PurgeConfigChanges
	db := openTestDB(t, t.TempDir(), now)
	cutoff := now
	oldT := cutoff.Add(-time.Hour)
	err = db.Write(ctx, func(tx *store.Tx) error {
		// 2 old good runs for (cloud, FY26-27): newest must be kept
		for _, dt := range []time.Time{oldT.Add(-time.Hour), oldT} {
			id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry", ScheduledFor: dt, Status: "QUEUED", AppVersion: "v2"})
			if err != nil {
				return err
			}
			if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: dt, BootID: "b", PID: 1, RunDir: "d"}); err != nil {
				return err
			}
			if err := tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: dt}); err != nil {
				return err
			}
		}
		// 1 run with ended_at == cutoff (must be kept, strict <)
		idEq, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "retry", ScheduledFor: cutoff, Status: "QUEUED", AppVersion: "v2"})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, idEq, store.RunStart{StartedAt: cutoff, BootID: "b", PID: 1, RunDir: "d"}); err != nil {
			return err
		}
		if err := tx.Finish(ctx, idEq, store.Terminal{Status: "FAILED", StatusReason: "fault", EndedAt: cutoff}); err != nil {
			return err
		}
		// Incidents: closed old vs open old
		if err := tx.PutIncident(ctx, store.Incident{Key: "k1", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-SYS-13", OpenedAt: oldT, ClosedAt: &oldT}); err != nil {
			return err
		}
		if err := tx.PutIncident(ctx, store.Incident{Key: "k2", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-SYS-13", OpenedAt: oldT}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var purgedRuns, purgedInc int
	err = db.Write(ctx, func(tx *store.Tx) error {
		var err error
		purgedRuns, err = tx.PurgeRuns(ctx, cutoff)
		if err != nil {
			return err
		}
		purgedInc, err = tx.PurgeIncidents(ctx, cutoff)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if purgedRuns != 1 || purgedInc != 1 {
		t.Fatalf("STO-049/050/055 purgedRuns=%d purgedInc=%d, want 1, 1", purgedRuns, purgedInc)
	}

	// STO-053: concurrent writers (two DB handles, two goroutines, 100 inserts each)
	concDir := t.TempDir()
	h1 := openTestDB(t, concDir, now)
	h2, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: concDir, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer h2.Close()

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for g, h := range []*store.DB{h1, h2} {
		wg.Add(1)
		go func(idx int, dbh *store.DB) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if err := dbh.Write(ctx, func(tx *store.Tx) error {
					_, err := tx.InsertNotification(ctx, store.Notification{
						Kind: "INFO", Audience: "all", Subject: "s", Outcome: "sent", CreatedAt: now,
					})
					return err
				}); err != nil {
					errs <- err
					return
				}
			}
		}(g, h)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("STO-053 concurrent write error: %v", err)
	}
	notifs, err := h1.ListNotifications(ctx, 500)
	if err != nil || len(notifs) != 200 {
		t.Fatalf("STO-053 ListNotifications len=%d err=%v", len(notifs), err)
	}
}
