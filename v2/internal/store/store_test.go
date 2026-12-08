package store_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
	"aam/internal/store"
)

func fixedNow() time.Time {
	return time.Date(2026, time.November, 28, 12, 0, 0, 0, buildinfo.IST())
}

func openCreatedDB(t *testing.T, root string) *store.DB {
	t.Helper()
	db, rep, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeCreate,
		Root: root,
		Now:  fixedNow,
	})
	if err != nil {
		t.Fatalf("Open(ModeCreate) failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if rep.UserVersion != newestMigration {
		t.Fatalf("UserVersion = %d, want %d", rep.UserVersion, newestMigration)
	}
	return db
}

// newestMigration is the number of the newest embedded migration (006_users_audit.sql).
const newestMigration = 6

// only001 is a migration set holding only 001_init.sql: a version-1 program.
func only001(t *testing.T) fstest.MapFS {
	t.Helper()
	return fstest.MapFS{"001_init.sql": {Data: mustRead001(t)}}
}

// openV1DB creates a version-1 database (001 only) in root and closes it.
func openV1DB(t *testing.T, root string) {
	t.Helper()
	db, rep, err := store.OpenWithMigrations(context.Background(), store.OpenOptions{
		Mode: store.ModeCreate, Root: root, Now: fixedNow,
	}, only001(t))
	if err != nil {
		t.Fatalf("Open(ModeCreate, 001 only) failed: %v", err)
	}
	if rep.UserVersion != 1 {
		t.Fatalf("UserVersion = %d, want 1", rep.UserVersion)
	}
	_ = db.Close()
}

// TestSTO001_ModeCreateFreshDB verifies user_version, min_reader_version (2 since migration 002), 8 tables,
// and 7 indexes (003 adds snapshots and snapshots_shadow_id; 005 skipped_paths and skipped_paths_key). 006 adds
// users and audit_events with three indexes: 10 tables and 10 indexes.
func TestSTO001_ModeCreateFreshDB(t *testing.T) {
	root := t.TempDir()
	db := openCreatedDB(t, root)
	ctx := context.Background()

	uv, err := db.UserVersion(ctx)
	if err != nil || uv != newestMigration {
		t.Fatalf("UserVersion = (%d, %v), want (%d, nil)", uv, err, newestMigration)
	}

	minVer, ok, err := db.GetSetting(ctx, "min_reader_version")
	if err != nil || !ok || minVer != "2" {
		t.Fatalf("min_reader_version = (%q, %v, %v), want ('2', true, nil)", minVer, ok, err)
	}

	tables, err := db.ListObjects(ctx, "table")
	if err != nil {
		t.Fatalf("ListObjects(table): %v", err)
	}
	if len(tables) != 10 {
		t.Fatalf("table count = %d (%v), want 10", len(tables), tables)
	}

	indexes, err := db.ListObjects(ctx, "index")
	if err != nil {
		t.Fatalf("ListObjects(index): %v", err)
	}
	if len(indexes) != 10 {
		t.Fatalf("index count = %d (%v), want 10", len(indexes), indexes)
	}
}

// TestSTO002_Pragmas verifies writer and reader pragmas.
func TestSTO002_Pragmas(t *testing.T) {
	db := openCreatedDB(t, t.TempDir())
	ctx := context.Background()

	jm, syncMode, fk, bt, qo, err := db.InspectPragmas(ctx)
	if err != nil {
		t.Fatalf("InspectPragmas: %v", err)
	}
	if jm != "wal" {
		t.Errorf("journal_mode = %q, want wal", jm)
	}
	if syncMode != 2 {
		t.Errorf("synchronous = %d, want 2 (FULL)", syncMode)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
	if bt != 10000 {
		t.Errorf("busy_timeout = %d, want 10000", bt)
	}
	if qo != 1 {
		t.Errorf("reader query_only = %d, want 1", qo)
	}
}

// TestSTO003_PathWithSpaceAndNonASCII verifies DB opens in paths with spaces and non-ASCII runes.
func TestSTO003_PathWithSpaceAndNonASCII(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a b", "ä")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db := openCreatedDB(t, dir)
	if err := db.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

// TestSTO004_ReaderCannotWrite verifies the reader pool rejects writes.
func TestSTO004_ReaderCannotWrite(t *testing.T) {
	db := openCreatedDB(t, t.TempDir())
	err := db.ExecReaderForTest(context.Background(), `INSERT INTO settings("key", value) VALUES('k', 'v')`)
	if err == nil {
		t.Fatal("expected reader INSERT to fail, succeeded")
	}
}

// TestSTO011_015_Migrations verifies N->N+1 pre-copy, stale pre-copy replacement, old binary, ErrReaderVersion, and rollback on failure.
func TestSTO011_015_Migrations(t *testing.T) {
	ctx := context.Background()

	t.Run("STO-011_and_STO-015_pre_copy_and_stale_replace", func(t *testing.T) {
		root := t.TempDir()
		openV1DB(t, root)

		stalePre := filepath.Join(root, "aam.pre-002.db")
		if err := os.WriteFile(stalePre, []byte("stale"), 0o600); err != nil {
			t.Fatal(err)
		}

		migFS := fstest.MapFS{
			"001_init.sql": {Data: mustRead001(t)},
			"002_test.sql": {Data: []byte(`CREATE TABLE extra_test (id INTEGER PRIMARY KEY); INSERT OR REPLACE INTO settings("key", value) VALUES('min_reader_version', '1');`)},
		}
		db2, rep, err := store.OpenWithMigrations(ctx, store.OpenOptions{
			Mode: store.ModeService,
			Root: root,
			Now:  fixedNow,
		}, migFS)
		if err != nil {
			t.Fatalf("OpenWithMigrations(002): %v", err)
		}
		defer db2.Close()
		if rep.UserVersion != 2 || len(rep.Applied) != 1 || rep.Applied[0] != 2 {
			t.Fatalf("unexpected OpenReport: %+v", rep)
		}
		info, err := os.Stat(stalePre)
		if err != nil || info.Size() < 100 {
			t.Fatalf("aam.pre-002.db not replaced with valid SQLite DB: err=%v info=%v", err, info)
		}

		// STO-012: old binary (only 001) opens DB at v2 when min_reader_version=1
		_ = db2.Close()
		dbOld, repOld, err := store.OpenWithMigrations(ctx, store.OpenOptions{
			Mode: store.ModeService,
			Root: root,
			Now:  fixedNow,
		}, only001(t))
		if err != nil {
			t.Fatalf("STO-012 old binary open failed: %v", err)
		}
		_ = dbOld.Close()
		if repOld.UserVersion != 2 || len(repOld.Applied) != 0 {
			t.Fatalf("STO-012 unexpected report: %+v", repOld)
		}
	})

	t.Run("STO-013_ErrReaderVersion", func(t *testing.T) {
		root := t.TempDir()
		db := openCreatedDB(t, root)
		if err := db.Write(ctx, func(tx *store.Tx) error {
			return tx.SetSetting(ctx, "min_reader_version", strconv.Itoa(newestMigration+1))
		}); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()

		_, _, err := store.Open(ctx, store.OpenOptions{
			Mode: store.ModeService,
			Root: root,
			Now:  fixedNow,
		})
		if !errors.Is(err, store.ErrReaderVersion) {
			t.Fatalf("got err=%v, want ErrReaderVersion", err)
		}
	})

	t.Run("STO-014_failing_migration_rolls_back", func(t *testing.T) {
		root := t.TempDir()
		openV1DB(t, root)

		badFS := fstest.MapFS{
			"001_init.sql": {Data: mustRead001(t)},
			"002_bad.sql":  {Data: []byte(`CREATE TABLE ok_before_err (id INT); INVALID SQL SYNTAX;`)},
		}
		_, _, err := store.OpenWithMigrations(ctx, store.OpenOptions{
			Mode: store.ModeService,
			Root: root,
			Now:  fixedNow,
		}, badFS)
		if !errors.Is(err, store.ErrMigration) {
			t.Fatalf("got err=%v, want ErrMigration", err)
		}
		dbCheck, _, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: store.ModeService, Root: root, Now: fixedNow}, only001(t))
		if err != nil {
			t.Fatalf("reopen after failed migration: %v", err)
		}
		defer dbCheck.Close()
		uv, _ := dbCheck.UserVersion(ctx)
		if uv != 1 {
			t.Fatalf("user_version after failed migration = %d, want 1", uv)
		}
	})
}

func mustRead001(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("migrations", "001_init.sql"))
	if err != nil {
		t.Fatalf("read 001_init.sql: %v", err)
	}
	return b
}

// TestSTO020_EmbeddedMigrationsContiguous verifies embedded migrations start at 001 and are contiguous.
func TestSTO020_EmbeddedMigrationsContiguous(t *testing.T) {
	if err := store.ValidateEmbeddedMigrations(); err != nil {
		t.Fatalf("ValidateEmbeddedMigrations: %v", err)
	}
}

// TestSTO044_045_SettingsAndKeyBuilders verifies typed settings and 03 s3.7 key builders.
func TestSTO044_045_SettingsAndKeyBuilders(t *testing.T) {
	db := openCreatedDB(t, t.TempDir())
	ctx := context.Background()

	ts := time.Date(2026, time.November, 28, 1, 30, 0, 0, time.UTC)
	if err := db.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, "installed_at", ts); err != nil {
			return err
		}
		return tx.SetSetting(ctx, "empty_time", "")
	}); err != nil {
		t.Fatal(err)
	}

	gotTS, err := db.GetTime(ctx, "installed_at")
	if err != nil || gotTS == nil || !gotTS.Equal(ts) {
		t.Fatalf("GetTime = (%v, %v), want %v", gotTS, err, ts)
	}
	emptyTS, err := db.GetTime(ctx, "empty_time")
	if err != nil || emptyTS != nil {
		t.Fatalf("GetTime(empty) = (%v, %v), want (nil, nil)", emptyTS, err)
	}
	_, ok, err := db.GetInt(ctx, "missing_int")
	if err != nil || ok {
		t.Fatalf("GetInt(missing) = (_, %v, %v), want (_, false, nil)", ok, err)
	}

	if got := store.KeyScheduleChangedAt("weekly_report", ""); got != "schedule_changed_at:weekly_report:" {
		t.Errorf("KeyScheduleChangedAt = %q", got)
	}
	if got := store.KeyAdoptedMarkerID("cloud"); got != "adopted_marker_id:cloud" {
		t.Errorf("KeyAdoptedMarkerID = %q", got)
	}
	if got := store.KeyFYState("cloud", "FY26-27"); got != "fy_state:cloud:FY26-27" {
		t.Errorf("KeyFYState = %q", got)
	}
}

// TestSTO052_And_M0RunLifecycle verifies InsertRun, MarkRunning, SetPhase, StartTransfer, SetMode, MergeDetail, Finish, GetRun, and ErrBadTimestamp.
func TestSTO052_And_M0RunLifecycle(t *testing.T) {
	db := openCreatedDB(t, t.TempDir())
	ctx := context.Background()
	now := fixedNow()

	var id int64
	if err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       "cloud",
			FY:           "",
			PassOrder:    0,
			Trigger:      "manual",
			ScheduledFor: now,
			Status:       string(status.Queued),
			AppVersion:   "2.0.0",
		})
		return err
	}); err != nil {
		t.Fatalf("InsertRun: %v", err)
	}

	if err := db.Write(ctx, func(tx *store.Tx) error {
		if err := tx.MarkRunning(ctx, id, store.RunStart{
			StartedAt: now.Add(time.Second),
			BootID:    buildinfo.TS(now),
			PID:       1234,
			RunDir:    `C:\ProgramData\AAM\run_logs\2026-11-28\run1`,
		}); err != nil {
			return err
		}
		if err := tx.SetPhase(ctx, id, "transfer"); err != nil {
			return err
		}
		if err := tx.StartTransfer(ctx, id, now.Add(2*time.Second)); err != nil {
			return err
		}
		if err := tx.SetMode(ctx, id, "SYNC", nil); err != nil {
			return err
		}
		if err := tx.SetRcloneVersion(ctx, id, "v1.76.0"); err != nil {
			return err
		}
		if err := tx.MergeDetail(ctx, id, `{"exit_code":0}`); err != nil {
			return err
		}
		ft := int64(5)
		return tx.Finish(ctx, id, store.Terminal{
			Status:           string(status.Success),
			EndedAt:          now.Add(10 * time.Second),
			FilesTransferred: &ft,
		})
	}); err != nil {
		t.Fatalf("run lifecycle: %v", err)
	}

	run, err := db.GetRun(ctx, id)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != "SUCCESS" || run.FilesTransferred == nil || *run.FilesTransferred != 5 {
		t.Fatalf("GetRun = %+v", run)
	}

	// STO-052: corrupt timestamp -> ErrBadTimestamp
	if err := db.ExecWriterForTest(ctx, `UPDATE runs SET started_at = 'x' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	_, err = db.GetRun(ctx, id)
	if !errors.Is(err, store.ErrBadTimestamp) {
		t.Fatalf("GetRun on bad started_at got %v, want ErrBadTimestamp", err)
	}
}

// Keep sql import used if needed in future test helpers.
var _ = sql.ErrNoRows
