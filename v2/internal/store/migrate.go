package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var embeddedMigrations embed.FS

type migration struct {
	num  int
	name string
	sql  string
}

// ValidateEmbeddedMigrations checks that embedded migrations are numbered contiguously from 001.
func ValidateEmbeddedMigrations() error {
	sub, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		return err
	}
	_, err = loadMigrations(sub)
	return err
}

func loadMigrations(migFS fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(migFS, ".")
	if err != nil {
		return nil, fmt.Errorf("store: read migrations: %w", err)
	}
	var migs []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(e.Name(), "_", 2)
		if len(parts) < 2 || len(parts[0]) != 3 {
			return nil, fmt.Errorf("store: invalid migration filename %q", e.Name())
		}
		n, err := strconv.Atoi(parts[0])
		if err != nil || n < 1 {
			return nil, fmt.Errorf("store: invalid migration number in %q", e.Name())
		}
		b, err := fs.ReadFile(migFS, e.Name())
		if err != nil {
			return nil, fmt.Errorf("store: read migration %q: %w", e.Name(), err)
		}
		migs = append(migs, migration{num: n, name: e.Name(), sql: string(b)})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].num < migs[j].num })
	for i, m := range migs {
		if m.num != i+1 {
			return nil, fmt.Errorf("store: migration gap at index %d (got %03d, want %03d)", i, m.num, i+1)
		}
	}
	return migs, nil
}

func (d *DB) applyMigrations(ctx context.Context, migs []migration, currentUV int, existed bool) ([]int, string, error) {
	var pending []migration
	for _, m := range migs {
		if m.num > currentUV {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return nil, "", nil
	}

	preMig := ""
	if existed && currentUV > 0 {
		firstNum := pending[0].num
		preName := fmt.Sprintf("aam.pre-%03d.db", firstNum)
		prePath := filepath.Join(d.root, preName)
		_ = os.Remove(prePath)
		escaped := strings.ReplaceAll(prePath, "'", "''")
		if _, err := d.w.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
			return nil, "", fmt.Errorf("%w: pre-migration copy: %v", ErrMigration, err)
		}
		if err := syncFile(prePath); err != nil {
			return nil, "", fmt.Errorf("%w: pre-migration copy sync: %v", ErrMigration, err)
		}
		preMig = preName
	}

	var applied []int
	for _, m := range pending {
		err := d.Write(ctx, func(tx *Tx) error {
			if _, err := tx.tx.ExecContext(ctx, m.sql); err != nil {
				return err
			}
			if _, err := tx.tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.num)); err != nil {
				return err
			}
			return nil
		})
		if err != nil {
			return applied, preMig, fmt.Errorf("%w: %s: %v", ErrMigration, m.name, err)
		}
		applied = append(applied, m.num)
	}
	return applied, preMig, nil
}
