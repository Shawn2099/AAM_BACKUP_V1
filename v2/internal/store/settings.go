package store

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"aam/internal/buildinfo"
)

// Key builders matching 03 s3.7.
func KeyScheduleChangedAt(job, target string) string {
	return "schedule_changed_at:" + job + ":" + target
}

func KeyAdoptedMarkerID(target string) string {
	return "adopted_marker_id:" + target
}

func KeyFirstRun(target string) string {
	return "first_run:" + target
}

func KeyBaselineSince(target string) string {
	return "baseline_since:" + target
}

func KeyFYState(target, fy string) string {
	return "fy_state:" + target + ":" + fy
}

func KeyFinalDeadline(target, fy string) string {
	return "final_deadline:" + target + ":" + fy
}

func KeyFYActiveSince(target, fy string) string {
	return "fy_active_since:" + target + ":" + fy
}

func KeyFYRetiredAt(target, fy string) string {
	return "fy_retired_at:" + target + ":" + fy
}

// GetSetting reads a setting value from the reader pool.
func (d *DB) GetSetting(ctx context.Context, key string) (string, bool, error) {
	return getSettingQ(ctx, d.r, key)
}

// GetSetting reads a setting value inside the transaction.
func (tx *Tx) GetSetting(ctx context.Context, key string) (string, bool, error) {
	return getSettingQ(ctx, tx.tx, key)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getSettingQ(ctx context.Context, q querier, key string) (string, bool, error) {
	var val string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE "key" = ?`, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// SetSetting upserts a setting inside the transaction.
func (tx *Tx) SetSetting(ctx context.Context, key, value string) error {
	_, err := tx.tx.ExecContext(ctx, `INSERT OR REPLACE INTO settings("key", value) VALUES(?, ?)`, key, value)
	return err
}

// SetSetting upserts a setting in its own transaction.
func (d *DB) SetSetting(ctx context.Context, key, value string) error {
	return d.Write(ctx, func(tx *Tx) error {
		return tx.SetSetting(ctx, key, value)
	})
}

// SetTime writes a timestamp setting formatted in IST.
func (tx *Tx) SetTime(ctx context.Context, key string, t time.Time) error {
	return tx.SetSetting(ctx, key, buildinfo.TS(t))
}

// GetTime reads a timestamp setting; empty or missing returns (nil, nil).
func (d *DB) GetTime(ctx context.Context, key string) (*time.Time, error) {
	v, ok, err := d.GetSetting(ctx, key)
	if err != nil || !ok || v == "" {
		return nil, err
	}
	t, err := parseDBTime("settings."+key, v)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// GetInt reads an integer setting.
func (d *DB) GetInt(ctx context.Context, key string) (int, bool, error) {
	v, ok, err := d.GetSetting(ctx, key)
	if err != nil || !ok || v == "" {
		return 0, false, err
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false, err
	}
	return n, true, nil
}
