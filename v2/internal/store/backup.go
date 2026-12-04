package store

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

const (
	backupPrefix  = "aam.db.bak-"
	corruptPrefix = "aam.db.corrupt-"
)

// BackupFile describes one daily backup file in Root.
type BackupFile struct {
	Name string
	Path string
	Date time.Time
}

// ListBackups returns all valid aam.db.bak-YYYY-MM-DD files in root, newest first.
func ListBackups(root string) ([]BackupFile, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []BackupFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, backupPrefix) {
			continue
		}
		datePart := strings.TrimPrefix(name, backupPrefix)
		if len(datePart) != len("2006-01-02") {
			continue
		}
		dt, err := time.ParseInLocation("2006-01-02", datePart, buildinfo.IST())
		if err != nil {
			continue
		}
		out = append(out, BackupFile{
			Name: name,
			Path: filepath.Join(root, name),
			Date: dt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Date.After(out[j].Date)
	})
	return out, nil
}

// PruneBackups deletes all but the newest keep backups in root and returns the removed file names.
func PruneBackups(root string, keep int) ([]string, error) {
	baks, err := ListBackups(root)
	if err != nil {
		return nil, err
	}
	if keep < 0 {
		keep = 0
	}
	if len(baks) <= keep {
		return nil, nil
	}
	var removed []string
	for _, b := range baks[keep:] {
		if err := os.Remove(b.Path); err != nil {
			return removed, err
		}
		removed = append(removed, b.Name)
	}
	return removed, nil
}

// VacuumInto writes a verified SQLite backup copy to dest atomically via dest.tmp.
func (d *DB) VacuumInto(ctx context.Context, dest string) error {
	if d.readOnly || d.w == nil {
		return ErrReadOnly
	}
	tmp := dest + ".tmp"
	_ = os.Remove(tmp)

	if _, err := d.w.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: vacuum into %s: %w", tmp, err)
	}

	chkPool, err := openPool(tmp, false, true)
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: verify backup %s: %w", tmp, err)
	}
	chkErr := quickCheck(ctx, chkPool)
	_ = chkPool.Close()
	if chkErr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: backup quick_check failed: %w", chkErr)
	}

	if err := syncFile(tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: sync backup %s: %w", tmp, err)
	}

	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: rename backup %s: %w", dest, err)
	}
	syncDir(filepath.Dir(dest))
	return nil
}

// syncFile flushes a finished file to disk (a seam for tests). VACUUM INTO does not promise this.
var syncFile = func(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// syncDir flushes a directory entry where the platform allows it; failures are ignored (Windows cannot
// open a directory for sync through os.Open).
func syncDir(dir string) {
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = f.Sync()
	_ = f.Close()
}

// moveAsideStaleWAL renames aam.db-wal and aam.db-shm when aam.db itself is missing, so SQLite cannot replay
// frames of an older database onto a restored or newly created file.
func moveAsideStaleWAL(root, dbPath string, now time.Time) {
	ts := now.In(buildinfo.IST()).Format("20060102-150405")
	for _, suffix := range []string{"-wal", "-shm"} {
		src := dbPath + suffix
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(root, corruptPrefix+ts+suffix)
		if err := os.Rename(src, dst); err != nil {
			_ = os.Remove(src)
		}
	}
}

func autoRestore(ctx context.Context, root, dbPath string, exists bool, newest int, now time.Time) (restoredFrom, corruptMovedTo string, err error) {
	if exists {
		ts := now.In(buildinfo.IST()).Format("20060102-150405")
		corruptName := corruptPrefix + ts
		corruptPath := filepath.Join(root, corruptName)
		if err := os.Rename(dbPath, corruptPath); err != nil {
			return "", "", ErrCorruptNoBackup
		}
		corruptMovedTo = corruptName
		for _, suffix := range []string{"-wal", "-shm"} {
			src := dbPath + suffix
			if _, stErr := os.Stat(src); stErr == nil {
				if err := os.Rename(src, corruptPath+suffix); err != nil {
					_ = os.Remove(src) // never leave a stale WAL beside the restored file
				}
			}
		}
	}

	baks, listErr := ListBackups(root)
	if listErr != nil {
		if !exists {
			return "", corruptMovedTo, ErrNoDatabase
		}
		return "", corruptMovedTo, ErrCorruptNoBackup
	}

	for _, b := range baks {
		if !backupUsable(ctx, b.Path, newest) {
			continue
		}
		tmp := dbPath + ".tmp"
		if err := copyFileSync(b.Path, tmp); err != nil {
			_ = os.Remove(tmp)
			continue
		}
		if err := os.Rename(tmp, dbPath); err != nil {
			_ = os.Remove(tmp)
			continue
		}
		return b.Name, corruptMovedTo, nil
	}

	if !exists {
		return "", corruptMovedTo, ErrNoDatabase
	}
	return "", corruptMovedTo, ErrCorruptNoBackup
}

func backupUsable(ctx context.Context, path string, newest int) bool {
	pool, err := openPool(path, false, true)
	if err != nil {
		return false
	}
	defer pool.Close()
	if err := quickCheck(ctx, pool); err != nil {
		return false
	}
	var uv int
	if err := pool.QueryRowContext(ctx, "PRAGMA user_version").Scan(&uv); err != nil || uv < 1 {
		return false
	}
	minStr, ok, err := getSettingQ(ctx, pool, KeyMinReaderVersion)
	if err != nil || !ok {
		return false
	}
	minVer, err := strconv.Atoi(minStr)
	if err != nil || minVer > newest {
		return false
	}
	return true
}

func copyFileSync(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
