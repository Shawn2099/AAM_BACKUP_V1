package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

func fsNow() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, buildinfo.IST()) }

func fsCreate(t *testing.T, root string) *DB {
	t.Helper()
	db, _, err := Open(context.Background(), OpenOptions{Mode: ModeCreate, Root: root, Now: fsNow})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func fsFast(t *testing.T) {
	t.Helper()
	old := quickCheckBackoff
	quickCheckBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { quickCheckBackoff = old })
}

func fsGlob(t *testing.T, root, pat string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(root, pat))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// R3-1: a transient quick_check failure must never move the database aside or restore a backup.
func TestR31TransientQuickCheckDoesNotRestore(t *testing.T) {
	fsFast(t)
	root := t.TempDir()
	db := fsCreate(t, root)
	if err := db.SetSetting(context.Background(), "marker", "today"); err != nil {
		t.Fatal(err)
	}
	if err := db.VacuumInto(context.Background(), filepath.Join(root, "aam.db.bak-2026-11-27")); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	old := quickCheckRun
	t.Cleanup(func() { quickCheckRun = old })
	quickCheckRun = func(context.Context, *sql.DB) (string, error) { return "", errors.New("database is locked (5)") }

	_, _, err := Open(context.Background(), OpenOptions{Mode: ModeService, Root: root, Now: fsNow})
	if err == nil || errors.Is(err, ErrCorruptNoBackup) {
		t.Fatalf("err = %v, want the plain transient error", err)
	}
	if m := fsGlob(t, root, "aam.db.corrupt-*"); len(m) != 0 {
		t.Fatalf("database moved aside: %v", m)
	}

	// Tool mode reports the same plain error, not "damaged".
	_, _, err = Open(context.Background(), OpenOptions{Mode: ModeTool, Root: root, Now: fsNow})
	if err == nil || errors.Is(err, ErrCorruptNoBackup) {
		t.Fatalf("tool err = %v", err)
	}

	// A failure that clears within the retries opens normally.
	calls := 0
	quickCheckRun = func(ctx context.Context, p *sql.DB) (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("disk I/O error (10)")
		}
		return old(ctx, p)
	}
	db2, rep, err := Open(context.Background(), OpenOptions{Mode: ModeService, Root: root, Now: fsNow})
	if err != nil || rep.RestoredFrom != "" {
		t.Fatalf("open after retry: %v %+v", err, rep)
	}
	_ = db2.Close()
}

// A real corruption answer still restores (the old behaviour is kept for true damage).
func TestR31RealCorruptionStillRestores(t *testing.T) {
	fsFast(t)
	root := t.TempDir()
	db := fsCreate(t, root)
	if err := db.VacuumInto(context.Background(), filepath.Join(root, "aam.db.bak-2026-11-27")); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	old := quickCheckRun
	t.Cleanup(func() { quickCheckRun = old })
	first := true
	quickCheckRun = func(ctx context.Context, p *sql.DB) (string, error) {
		if first {
			first = false
			return "*** in database main ***", nil
		}
		return old(ctx, p)
	}
	db2, rep, err := Open(context.Background(), OpenOptions{Mode: ModeService, Root: root, Now: fsNow})
	if err != nil || rep.RestoredFrom == "" || rep.CorruptMovedTo == "" {
		t.Fatalf("open: %v %+v", err, rep)
	}
	_ = db2.Close()
}

// R3-4: a backup whose file cannot be synced is not renamed into place.
func TestR34BackupSyncFailureNotRenamed(t *testing.T) {
	root := t.TempDir()
	db := fsCreate(t, root)
	defer db.Close()
	old := syncFile
	t.Cleanup(func() { syncFile = old })
	var synced string
	syncFile = func(p string) error { synced = p; return errors.New("sync failed") }
	dest := filepath.Join(root, "aam.db.bak-2026-11-28")
	if err := db.VacuumInto(context.Background(), dest); err == nil {
		t.Fatal("want error")
	}
	if !strings.HasSuffix(synced, ".tmp") {
		t.Fatalf("synced %q, want the temp file", synced)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("backup renamed into place: %v", err)
	}
	if _, err := os.Stat(dest + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
}

// R3-5: stale -wal/-shm beside a missing aam.db are moved aside before a restore or a create.
func TestR35StaleWALMovedAside(t *testing.T) {
	for _, mode := range []Mode{ModeService, ModeCreate} {
		root := t.TempDir()
		db := fsCreate(t, root)
		if err := db.VacuumInto(context.Background(), filepath.Join(root, "aam.db.bak-2026-11-27")); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		for _, s := range []string{"-wal", "-shm"} {
			if err := os.WriteFile(filepath.Join(root, "aam.db"+s), []byte("stale"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Remove(filepath.Join(root, "aam.db")); err != nil {
			t.Fatal(err)
		}
		db2, _, err := Open(context.Background(), OpenOptions{Mode: mode, Root: root, Now: fsNow})
		if err != nil {
			t.Fatalf("mode %v: %v", mode, err)
		}
		for _, p := range fsGlob(t, root, "aam.db-wal") {
			if b, _ := os.ReadFile(p); string(b) == "stale" {
				t.Fatalf("mode %v: stale wal still in place", mode)
			}
		}
		if m := fsGlob(t, root, "aam.db.corrupt-*-wal"); len(m) != 1 {
			t.Fatalf("mode %v: moved wal = %v", mode, m)
		}
		_ = db2.Close()
	}
}

// R3-7: finished snapshot rows and old skipped paths are purged; live ones are kept.
func TestR37PurgeSnapshotsAndSkipped(t *testing.T) {
	ctx := context.Background()
	db := fsCreate(t, t.TempDir())
	defer db.Close()
	old := fsNow().AddDate(0, 0, -120)
	fresh := fsNow().AddDate(0, 0, -1)

	mk := func(id string, at time.Time, finish bool) {
		tok, err := db.BeginSnapshot(ctx, `C:\`, nil, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.MarkSnapshotActive(ctx, tok, id, "", at); err != nil {
			t.Fatal(err)
		}
		if finish {
			if err := db.MarkSnapshotDeleted(ctx, id, at, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("{OLD-DELETED}", old, true)
	mk("{OLD-ACTIVE}", old, false)
	mk("{NEW-DELETED}", fresh, true)

	var runID int64
	if err := db.Write(ctx, func(tx *Tx) error {
		var err error
		runID, err = tx.InsertRun(ctx, NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "manual",
			ScheduledFor: fresh, Status: "QUEUED", AppVersion: "t"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		night string
	}{{old.Format("2006-01-02")}, {fresh.Format("2006-01-02")}} {
		err := db.RecordSkippedPaths(ctx, SkippedRecord{Target: "cloud", FY: "FY26-27", Night: c.night, PrevNight: "x", RunID: runID,
			Paths: []SkippedPathIn{{Path: "a/" + c.night, Kind: "file"}}})
		if err != nil {
			t.Fatal(err)
		}
	}

	var ns, nk int
	err := db.Write(ctx, func(tx *Tx) error {
		var err error
		if ns, err = tx.PurgeSnapshots(ctx, fsNow().AddDate(0, 0, -90)); err != nil {
			return err
		}
		nk, err = tx.PurgeSkippedPaths(ctx, fsNow().AddDate(0, 0, -90))
		return err
	})
	if err != nil || ns != 1 || nk != 1 {
		t.Fatalf("purged %d snapshots %d skipped, err %v; want 1 and 1", ns, nk, err)
	}
	rows, _ := db.SnapshotRows(ctx)
	if len(rows) != 2 {
		t.Fatalf("snapshot rows left = %d, want 2", len(rows))
	}
	sp, _ := db.SkippedPaths(ctx, "cloud", "FY26-27")
	if len(sp) != 1 || sp[0].LastNight != fresh.Format("2006-01-02") {
		t.Fatalf("skipped left = %+v", sp)
	}
}
