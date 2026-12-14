package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// SkippedPathIn is one path a backup pass left out (the skip rerun's exclude list).
type SkippedPathIn struct {
	Path string // rclone object path, '/' separated, relative to the year folder
	Kind string // "file" or "folder"
	Msg  string // the rclone message that named it
}

// SkippedRecord is the skipped list of one pass (migration 005).
type SkippedRecord struct {
	Target    string
	FY        string
	Night     string // YYYY-MM-DD: the night of the run (Indian time)
	PrevNight string // the night before Night; a path last seen then continues its streak
	RunID     int64
	Paths     []SkippedPathIn
}

// SkippedPath is one row of skipped_paths.
type SkippedPath struct {
	Target     string
	FY         string
	Path       string
	Kind       string
	Msg        string
	FirstNight string
	LastNight  string
	Nights     int
	Streak     int
	FirstRunID *int64
	LastRunID  *int64
}

// RecordSkippedPaths records the paths a pass skipped, in one transaction. A path seen again on the same night
// only updates its run; on the next night its streak grows; after a gap the streak starts again at 1.
func (d *DB) RecordSkippedPaths(ctx context.Context, rec SkippedRecord) error {
	if rec.Target == "" || rec.Night == "" {
		return errors.New("store: skipped paths without target or night")
	}
	if len(rec.Paths) == 0 {
		return nil
	}
	return d.Write(ctx, func(tx *Tx) error {
		for _, p := range rec.Paths {
			if p.Path == "" || (p.Kind != "file" && p.Kind != "folder") {
				return fmt.Errorf("store: bad skipped path %q kind %q", p.Path, p.Kind)
			}
			key := strings.ToLower(p.Path)
			var lastNight string
			var nights, streak int
			err := tx.tx.QueryRowContext(ctx, `SELECT last_night, nights, streak FROM skipped_paths WHERE target = ? AND fy = ? AND path_key = ?`,
				rec.Target, rec.FY, key).Scan(&lastNight, &nights, &streak)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				if _, err := tx.tx.ExecContext(ctx, `INSERT INTO skipped_paths (target, fy, path, path_key, kind, msg, first_night, last_night,
					nights, streak, first_run_id, last_run_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 1, ?, ?)`,
					rec.Target, rec.FY, p.Path, key, p.Kind, p.Msg, rec.Night, rec.Night, rec.RunID, rec.RunID); err != nil {
					return err
				}
				continue
			case err != nil:
				return err
			}
			switch {
			case lastNight == rec.Night:
				// same night (a transport retry of the pass): nothing more to count
			case rec.PrevNight != "" && lastNight == rec.PrevNight:
				nights++
				streak++
			default:
				nights++
				streak = 1
			}
			if _, err := tx.tx.ExecContext(ctx, `UPDATE skipped_paths SET path = ?, kind = ?, msg = ?, last_night = ?, nights = ?, streak = ?,
				last_run_id = ? WHERE target = ? AND fy = ? AND path_key = ?`,
				p.Path, p.Kind, p.Msg, rec.Night, nights, streak, rec.RunID, rec.Target, rec.FY, key); err != nil {
				return err
			}
		}
		return nil
	})
}

// SkippedPaths lists the skipped-path rows of (target, fy), newest night first, then by path. An empty target
// lists every target; fy is always matched exactly.
func (d *DB) SkippedPaths(ctx context.Context, target, fy string) ([]SkippedPath, error) {
	q := `SELECT target, fy, path, kind, msg, first_night, last_night, nights, streak, first_run_id, last_run_id
		FROM skipped_paths WHERE fy = ?`
	args := []any{fy}
	if target != "" {
		q += ` AND target = ?`
		args = append(args, target)
	}
	q += ` ORDER BY last_night DESC, path_key`
	rows, err := d.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SkippedPath
	for rows.Next() {
		var s SkippedPath
		var first, last sql.NullInt64
		if err := rows.Scan(&s.Target, &s.FY, &s.Path, &s.Kind, &s.Msg, &s.FirstNight, &s.LastNight, &s.Nights, &s.Streak, &first, &last); err != nil {
			return nil, err
		}
		if first.Valid {
			v := first.Int64
			s.FirstRunID = &v
		}
		if last.Valid {
			v := last.Int64
			s.LastRunID = &v
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// AllSkippedPaths lists every skipped-path row of every target and year, newest night first. It is a read for the
// support bundle (F1); limit caps the rows (0 = 2000).
func (d *DB) AllSkippedPaths(ctx context.Context, limit int) ([]SkippedPath, error) {
	if limit <= 0 {
		limit = 2000
	}
	rows, err := d.r.QueryContext(ctx, `SELECT target, fy, path, kind, msg, first_night, last_night, nights, streak, first_run_id, last_run_id
		FROM skipped_paths ORDER BY last_night DESC, path_key LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SkippedPath
	for rows.Next() {
		var s SkippedPath
		var first, last sql.NullInt64
		if err := rows.Scan(&s.Target, &s.FY, &s.Path, &s.Kind, &s.Msg, &s.FirstNight, &s.LastNight, &s.Nights, &s.Streak, &first, &last); err != nil {
			return nil, err
		}
		if first.Valid {
			v := first.Int64
			s.FirstRunID = &v
		}
		if last.Valid {
			v := last.Int64
			s.LastRunID = &v
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
