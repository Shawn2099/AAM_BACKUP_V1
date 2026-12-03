package store

import (
	"context"
	"database/sql"
	"strings"
)

// KeyFYDestName is the destination folder name of year fy on target, fixed at the year's first backup there
// (P117). Its presence means the year was backed up to that destination (P78).
func KeyFYDestName(target, fyName string) string {
	return "fy_dest_name:" + target + ":" + fyName
}

// YearDestName reads the destination folder name remembered for year fyName on target ("" when none, P117).
// copiedBefore reports a backup row of the year on target whose copy started (sync_started_at set); with no
// remembered name such a copy was made by a build before P117 (fy.RememberedOrLegacy).
func (d *DB) YearDestName(ctx context.Context, target, fyName string) (name string, copiedBefore bool, err error) {
	name, _, err = d.GetSetting(ctx, KeyFYDestName(target, fyName))
	if err != nil {
		return "", false, err
	}
	copiedBefore, err = copiedBeforeQ(ctx, d.r, target, fyName)
	if err != nil {
		return "", false, err
	}
	return name, copiedBefore, nil
}

func copiedBeforeQ(ctx context.Context, q querier, target, fyName string) (bool, error) {
	var one int
	args := []any{fyName}
	where := `job = 'backup' AND fy = ? AND sync_started_at IS NOT NULL`
	if target != "" {
		where += ` AND target = ?`
		args = append(args, target)
	}
	err := q.QueryRowContext(ctx, `SELECT 1 FROM runs WHERE `+where+` LIMIT 1`, args...).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// RememberYearDestName fixes the destination folder name of year fyName on target. A name already stored is
// kept: it is fixed at the year's first backup (P117).
func (d *DB) RememberYearDestName(ctx context.Context, target, fyName, name string) error {
	return d.Write(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, `INSERT OR IGNORE INTO settings("key", value) VALUES(?, ?)`,
			KeyFYDestName(target, fyName), name)
		return err
	})
}

// YearBackedUpAnywhere reports whether year fyName was backed up to any destination: a remembered destination
// name (P117) or, for rows written before P117, a backup row of the year whose copy started. Such a year's
// folder is never created again (P78).
func (d *DB) YearBackedUpAnywhere(ctx context.Context, fyName string) (bool, error) {
	keys, err := d.SettingsWithPrefix(ctx, "fy_dest_name:")
	if err != nil {
		return false, err
	}
	for k, v := range keys {
		if v != "" && strings.HasSuffix(k, ":"+fyName) {
			return true, nil
		}
	}
	return copiedBeforeQ(ctx, d.r, "", fyName)
}
