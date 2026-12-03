//go:build integration && windows

// Real snapshot manager tests on Windows Server 2016, run elevated or as SYSTEM.
//
// Environment:
//
//	AAM_INT_VSS_VOLUME      volume to snapshot, e.g. E:\ (required; the tests skip without it)
//	AAM_INT_VSS_SRC         lab folder on that volume, e.g. E:\aam_b1\src (required by these tests)
//	AAM_INT_VSS_FOREIGN_ID  ID of a snapshot made by hand on that volume ({GUID}); it must survive the
//	                        leftover cleanup (optional)
//	AAM_INT_SNAP_CHILD      internal: set by the kill test for its child process (a ledger folder)
//
// Each test uses its own temporary database, so the ledger holds only IDs these tests made.
package snap_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/snap"
	"aam/internal/source"
	"aam/internal/store"
	"aam/internal/winsys"
)

func intEnv(t *testing.T) (vol, src string) {
	t.Helper()
	vol, src = os.Getenv("AAM_INT_VSS_VOLUME"), os.Getenv("AAM_INT_VSS_SRC")
	if vol == "" || src == "" {
		t.Skip("set AAM_INT_VSS_VOLUME and AAM_INT_VSS_SRC to run real snapshot manager tests")
	}
	return vol, src
}

func openDB(t *testing.T, dir string, mode store.Mode) *store.DB {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: mode, Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func manager(db *store.DB) *snap.Manager {
	return &snap.Manager{VSS: winsys.VSS{}, Ledger: db, Now: time.Now, RetryWait: 3 * time.Second}
}

func TestINT_SNAP_001_AcquireReadRelease(t *testing.T) {
	vol, src := intEnv(t)
	ctx := context.Background()
	db := openDB(t, t.TempDir(), store.ModeCreate)
	defer db.Close()
	m := manager(db)

	for _, path := range []string{src, vol} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			l, err := m.Acquire(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Release(ctx)
			if l.FromDrive {
				t.Fatalf("from drive: reason %q err %v attempts %v", l.CannotSnapshot, l.CreateErr, l.Attempts)
			}
			t.Logf("lease: source %s read %s serial %s snapshot %s", l.Source, l.ReadPath, l.Serial, l.Snapshot.ID)
			if path == vol && !strings.HasSuffix(l.ReadPath, `\`) {
				t.Fatalf("root read path without trailing backslash: %s", l.ReadPath)
			}
			// The source guard's own walk (source.FirstRegularFile) reads the snapshot path.
			wr, err := source.FirstRegularFile(ctx, l.ReadPath, nil)
			if err != nil || wr.FirstFile == "" {
				t.Fatalf("FirstRegularFile(%s) = (%+v, %v)", l.ReadPath, wr, err)
			}
			t.Logf("FirstRegularFile: %s (skipped dirs %d %s)", wr.FirstFile, wr.SkippedDirs, wr.FirstSkipErr)
			if path == src {
				n := 0
				if err := filepath.WalkDir(l.ReadPath, func(p string, d fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !d.IsDir() {
						n++
					}
					return nil
				}); err != nil {
					t.Fatalf("WalkDir: %v", err)
				}
				t.Logf("WalkDir through the lease: %d files", n)
			}
			if ex, err := l.Exists(ctx); !ex || err != nil {
				t.Fatalf("Exists = (%v, %v)", ex, err)
			}
			if err := l.Release(ctx); err != nil {
				t.Fatal(err)
			}
			if err := l.Release(ctx); err != nil {
				t.Fatalf("second Release: %v", err)
			}
			if ex, err := l.Exists(ctx); ex || err != nil {
				t.Fatalf("after release Exists = (%v, %v)", ex, err)
			}
		})
	}
	rows, _ := db.SnapshotRows(ctx)
	for _, r := range rows {
		t.Logf("ledger: %s %s %s", r.ShadowID, r.State, r.Note)
		if r.State != store.SnapDeleted {
			t.Errorf("row not deleted: %+v", r)
		}
	}
}

// TestINT_SNAP_Child is the child of the kill test: it takes a snapshot, says so, and waits to be killed.
func TestINT_SNAP_Child(t *testing.T) {
	dir := os.Getenv("AAM_INT_SNAP_CHILD")
	if dir == "" {
		t.Skip("child of TestINT_SNAP_002 only")
	}
	db := openDB(t, dir, store.ModeService)
	l, err := manager(db).Acquire(context.Background(), os.Getenv("AAM_INT_VSS_SRC"))
	if err != nil || l.FromDrive {
		t.Fatalf("child Acquire = (%+v, %v)", l, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ready.txt"), []byte(l.Snapshot.ID), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Minute)
}

func TestINT_SNAP_002_KilledProcessLeftover(t *testing.T) {
	_, src := intEnv(t)
	ctx := context.Background()
	foreign := os.Getenv("AAM_INT_VSS_FOREIGN_ID")
	vss := winsys.VSS{}
	if foreign != "" {
		if ex, err := vss.SnapshotExists(ctx, foreign); !ex || err != nil {
			t.Fatalf("foreign snapshot %s must exist before the test: (%v, %v)", foreign, ex, err)
		}
	}
	dir := t.TempDir()
	db := openDB(t, dir, store.ModeCreate)
	_ = db.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestINT_SNAP_Child$", "-test.v", "-test.timeout=15m")
	cmd.Env = append(os.Environ(), "AAM_INT_SNAP_CHILD="+dir, "AAM_INT_VSS_SRC="+src)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var id string
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if b, err := os.ReadFile(filepath.Join(dir, "ready.txt")); err == nil && len(b) > 0 {
			id = string(b)
			break
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill child: %v", err)
	}
	_ = cmd.Wait()
	if id == "" {
		t.Fatal("child never reported a snapshot")
	}
	t.Logf("child (pid %d) killed holding snapshot %s", cmd.Process.Pid, id)
	if ex, err := vss.SnapshotExists(ctx, id); !ex || err != nil {
		t.Fatalf("snapshot of the killed process should persist: (%v, %v)", ex, err)
	}

	db = openDB(t, dir, store.ModeService)
	defer db.Close()
	// A crash right after an intent was written (before Windows was asked): an old intent without ID.
	if _, err := db.BeginSnapshot(ctx, `\\?\Volume{00000000-0000-0000-0000-000000000000}\`, nil, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	rep, err := manager(db).CleanLeftovers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("CleanLeftovers: deleted %v failed %v abandoned %d suspects %d pending %d", rep.Deleted, rep.Failed, len(rep.Abandoned), len(rep.Suspects), rep.Pending)
	if len(rep.Deleted) != 1 || !strings.EqualFold(rep.Deleted[0], id) || len(rep.Abandoned) != 1 || len(rep.Failed) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if ex, err := vss.SnapshotExists(ctx, id); ex || err != nil {
		t.Fatalf("leftover still exists: (%v, %v)", ex, err)
	}
	if foreign != "" {
		if ex, err := vss.SnapshotExists(ctx, foreign); !ex || err != nil {
			t.Fatalf("foreign snapshot %s was removed: (%v, %v)", foreign, ex, err)
		}
		t.Logf("foreign snapshot %s still exists", foreign)
	}
}
