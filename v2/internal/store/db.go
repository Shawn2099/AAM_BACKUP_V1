// Package store owns the SQLite database (aam.db), dual pools, migrations, and all SQL queries.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"

	_ "modernc.org/sqlite"
)

// Mode controls how Open handles missing, damaged, or unmigrated databases.
type Mode int

const (
	ModeService Mode = iota
	ModeTool
	ModeCreate
	ModeReadOnly
)

// OpenOptions configures Open.
type OpenOptions struct {
	Mode Mode
	Root string
	Now  func() time.Time
}

// OpenReport summarizes actions taken while opening the database.
type OpenReport struct {
	RestoredFrom   string
	CorruptMovedTo string
	PreMigration   string
	Applied        []int
	UserVersion    int
}

var (
	ErrNoDatabase      = errors.New("store: aam.db missing and no backup could be restored")
	ErrCorruptNoBackup = errors.New("store: aam.db damaged and no backup passes quick_check")
	ErrReaderVersion   = errors.New("store: database needs a newer program (min_reader_version)")
	ErrReadOnly        = errors.New("store: opened read-only")
	ErrNotMigrated     = errors.New("store: database schema older than this program (tool mode)")
	ErrMigration       = errors.New("store: migration failed")
	ErrNotFound        = errors.New("store: not found")
	ErrConflict        = errors.New("store: row not in the expected state")
	ErrBadTimestamp    = errors.New("store: stored timestamp cannot be parsed")
	ErrBadStatus       = errors.New("store: status/reason pair not allowed (03 s4.1)")
	ErrMixedOccurrence = errors.New("store: rows of one occurrence differ in job/target/scheduled_for/deadline")
)

// DB wraps the SQLite writer and reader pools.
type DB struct {
	w        *sql.DB
	r        *sql.DB
	path     string
	root     string
	newest   int
	readOnly bool
	now      func() time.Time
}

// Tx represents an active immediate writer transaction.
type Tx struct {
	tx  *sql.Tx
	now func() time.Time
}

// Open opens aam.db using the embedded migrations.
func Open(ctx context.Context, opts OpenOptions) (*DB, OpenReport, error) {
	sub, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		return nil, OpenReport{}, fmt.Errorf("store: embedded migrations: %w", err)
	}
	return OpenWithMigrations(ctx, opts, sub)
}

// OpenWithMigrations opens aam.db using the supplied migration filesystem.
func OpenWithMigrations(ctx context.Context, opts OpenOptions, migFS fs.FS) (*DB, OpenReport, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	migs, err := loadMigrations(migFS)
	if err != nil {
		return nil, OpenReport{}, err
	}
	newest := 0
	if len(migs) > 0 {
		newest = migs[len(migs)-1].num
	}

	dbPath := filepath.Join(opts.Root, "aam.db")
	_, statErr := os.Stat(dbPath)
	exists := statErr == nil
	if statErr != nil && !os.IsNotExist(statErr) {
		return nil, OpenReport{}, fmt.Errorf("store: stat %s: %w", dbPath, statErr)
	}

	if !exists && (opts.Mode == ModeTool || opts.Mode == ModeReadOnly) {
		return nil, OpenReport{}, ErrNoDatabase
	}

	var rep OpenReport
	if !exists && (opts.Mode == ModeService || opts.Mode == ModeCreate) {
		moveAsideStaleWAL(opts.Root, dbPath, opts.Now())
	}
	if !exists && opts.Mode == ModeService {
		rf, cm, rErr := autoRestore(ctx, opts.Root, dbPath, false, newest, opts.Now())
		if rErr != nil {
			return nil, OpenReport{}, rErr
		}
		rep.RestoredFrom = rf
		rep.CorruptMovedTo = cm
		exists = true
	}

	if opts.Mode == ModeReadOnly {
		rPool, err := openPool(dbPath, false, true)
		if err != nil {
			return nil, OpenReport{}, fmt.Errorf("store: open read-only: %w", err)
		}
		if err := quickCheck(ctx, rPool); err != nil {
			_ = rPool.Close()
			if !errors.Is(err, errCorrupt) {
				return nil, OpenReport{}, err
			}
			return nil, OpenReport{}, ErrCorruptNoBackup
		}
		db := &DB{r: rPool, path: dbPath, root: opts.Root, newest: newest, readOnly: true, now: opts.Now}
		uv, err := db.UserVersion(ctx)
		if err != nil {
			_ = rPool.Close()
			return nil, OpenReport{}, err
		}
		return db, OpenReport{UserVersion: uv}, nil
	}

	wPool, err := openPool(dbPath, true, false)
	if err != nil {
		return nil, OpenReport{}, fmt.Errorf("store: open writer: %w", err)
	}

	db := &DB{w: wPool, path: dbPath, root: opts.Root, newest: newest, now: opts.Now}
	cleanup := func() { _ = db.Close() }

	if exists {
		if err := quickCheck(ctx, wPool); err != nil {
			cleanup()
			if !errors.Is(err, errCorrupt) {
				return nil, OpenReport{}, err
			}
			if opts.Mode != ModeService || rep.RestoredFrom != "" {
				return nil, OpenReport{}, ErrCorruptNoBackup
			}
			rf, cm, rErr := autoRestore(ctx, opts.Root, dbPath, true, newest, opts.Now())
			if rErr != nil {
				return nil, OpenReport{}, rErr
			}
			rep.RestoredFrom = rf
			rep.CorruptMovedTo = cm
			wPool, err = openPool(dbPath, true, false)
			if err != nil {
				return nil, OpenReport{}, ErrCorruptNoBackup
			}
			db.w = wPool
			if err := quickCheck(ctx, wPool); err != nil {
				cleanup()
				return nil, OpenReport{}, ErrCorruptNoBackup
			}
		}
	}

	var uv int
	if err := wPool.QueryRowContext(ctx, "PRAGMA user_version").Scan(&uv); err != nil {
		cleanup()
		return nil, OpenReport{}, err
	}

	if uv > 0 {
		minVerStr, ok, err := getSettingQ(ctx, wPool, KeyMinReaderVersion)
		if err == nil && ok {
			if minVer, convErr := strconv.Atoi(minVerStr); convErr == nil && minVer > newest {
				cleanup()
				return nil, OpenReport{}, ErrReaderVersion
			}
		}
	}

	if opts.Mode == ModeTool {
		if uv < newest {
			cleanup()
			return nil, OpenReport{}, ErrNotMigrated
		}
	} else if uv < newest {
		applied, preMig, err := db.applyMigrations(ctx, migs, uv, exists)
		if err != nil {
			cleanup()
			return nil, OpenReport{}, err
		}
		rep.Applied = applied
		rep.PreMigration = preMig
		if err := wPool.QueryRowContext(ctx, "PRAGMA user_version").Scan(&uv); err != nil {
			cleanup()
			return nil, OpenReport{}, err
		}
	}

	if rep.RestoredFrom != "" {
		if err := db.SetSetting(ctx, KeyDBRestoredFrom, rep.RestoredFrom); err != nil {
			cleanup()
			return nil, OpenReport{}, err
		}
	}

	rPool, err := openPool(dbPath, false, false)
	if err != nil {
		cleanup()
		return nil, OpenReport{}, fmt.Errorf("store: open reader: %w", err)
	}
	db.r = rPool
	rep.UserVersion = uv
	return db, rep, nil
}

func openPool(dbPath string, writer bool, readOnly bool) (*sql.DB, error) {
	slashed := filepath.ToSlash(dbPath)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	if writer {
		u.RawQuery = "_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(1)&_txlock=immediate"
	} else if readOnly {
		u.RawQuery = "_pragma=busy_timeout(10000)&_pragma=query_only(1)&_pragma=foreign_keys(1)&mode=ro"
	} else {
		u.RawQuery = "_pragma=busy_timeout(10000)&_pragma=query_only(1)&_pragma=foreign_keys(1)&mode=ro"
	}
	pool, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	if writer {
		pool.SetMaxOpenConns(1)
	} else {
		pool.SetMaxOpenConns(4)
	}
	return pool, nil
}

// errCorrupt marks a database that answered quick_check with something other than "ok", or failed with
// SQLITE_CORRUPT / SQLITE_NOTADB. Any other quick_check failure (busy, locked, I/O, cancel) is not corruption.
var errCorrupt = errors.New("store: database is corrupt")

// quickCheckRun and quickCheckBackoff are seams for tests.
var (
	quickCheckRun = func(ctx context.Context, pool *sql.DB) (string, error) {
		var res string
		err := pool.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&res)
		return res, err
	}
	quickCheckBackoff = []time.Duration{500 * time.Millisecond, 2 * time.Second, 5 * time.Second}
)

func isCorruptErr(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "malformed") || strings.Contains(m, "not a database") ||
		strings.Contains(m, "(11)") || strings.Contains(m, "(26)")
}

// IsTimeout reports an error that says the database did not answer in time, not that it is damaged: a
// deadline or a cancel (also when the driver only kept the text), an interrupted query, or SQLite busy or
// locked after the busy timeout (P306: a saturated disk). A missing, damaged or too-new database is never a
// timeout.
func IsTimeout(err error) bool {
	if err == nil || errors.Is(err, ErrCorruptNoBackup) || errors.Is(err, ErrNoDatabase) ||
		errors.Is(err, ErrReaderVersion) || errors.Is(err, errCorrupt) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	m := strings.ToLower(err.Error())
	for _, s := range []string{"deadline exceeded", "context canceled", "interrupted (9)", "database is locked",
		"database table is locked", "(5)", "(6)"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// quickCheck returns errCorrupt (wrapped) only for real corruption. Transient errors are retried with a
// bounded backoff and then returned as plain errors, so the caller never restores a backup over a good file.
func quickCheck(ctx context.Context, pool *sql.DB) error {
	var err error
	for attempt := 0; ; attempt++ {
		var res string
		res, err = quickCheckRun(ctx, pool)
		if err == nil {
			if !strings.EqualFold(res, "ok") {
				return fmt.Errorf("%w: quick_check: %s", errCorrupt, res)
			}
			return nil
		}
		if isCorruptErr(err) {
			return fmt.Errorf("%w: %v", errCorrupt, err)
		}
		if attempt >= len(quickCheckBackoff) || ctx.Err() != nil {
			return fmt.Errorf("store: quick_check: %w", err)
		}
		select {
		case <-time.After(quickCheckBackoff[attempt]):
		case <-ctx.Done():
			return fmt.Errorf("store: quick_check: %w", err)
		}
	}
}

// Close closes both database pools.
func (d *DB) Close() error {
	var errs []error
	if d.r != nil {
		if err := d.r.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if d.w != nil {
		if err := d.w.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Ping verifies the reader pool is responsive.
func (d *DB) Ping(ctx context.Context) error {
	var one int
	return d.r.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// Write runs fn inside an immediate writer transaction, committing on nil error.
func (d *DB) Write(ctx context.Context, fn func(*Tx) error) error {
	if d.readOnly || d.w == nil {
		return ErrReadOnly
	}
	sqlTx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	tx := &Tx{tx: sqlTx, now: d.now}
	if err := fn(tx); err != nil {
		_ = sqlTx.Rollback()
		return err
	}
	return sqlTx.Commit()
}

// UserVersion returns PRAGMA user_version.
func (d *DB) UserVersion(ctx context.Context) (int, error) {
	var uv int
	err := d.r.QueryRowContext(ctx, "PRAGMA user_version").Scan(&uv)
	return uv, err
}

// NewestMigration returns the highest embedded migration number.
func (d *DB) NewestMigration() int {
	return d.newest
}

// ListObjects returns table or index names in sqlite_master (used by tests/doctor).
func (d *DB) ListObjects(ctx context.Context, objType string) ([]string, error) {
	rows, err := d.r.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = ? AND name NOT LIKE 'sqlite_%' ORDER BY name`, objType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// InspectPragmas returns writer (journal_mode, synchronous, foreign_keys, busy_timeout) and reader (query_only).
func (d *DB) InspectPragmas(ctx context.Context) (journalMode string, syncMode, fk, busyTimeout, queryOnly int, err error) {
	if err = d.w.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		return
	}
	if err = d.w.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&syncMode); err != nil {
		return
	}
	if err = d.w.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		return
	}
	if err = d.w.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		return
	}
	err = d.r.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly)
	return
}

// ExecReaderForTest executes raw SQL on the reader pool (test helper).
func (d *DB) ExecReaderForTest(ctx context.Context, query string, args ...any) error {
	_, err := d.r.ExecContext(ctx, query, args...)
	return err
}

// ExecWriterForTest executes raw SQL on the writer pool (test helper).
func (d *DB) ExecWriterForTest(ctx context.Context, query string, args ...any) error {
	_, err := d.w.ExecContext(ctx, query, args...)
	return err
}

func parseDBTime(col, s string) (time.Time, error) {
	t, err := buildinfo.ParseTS(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: column %s (%q): %v", ErrBadTimestamp, col, s, err)
	}
	return t, nil
}

func parseOptDBTime(col string, ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := parseDBTime(col, ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
