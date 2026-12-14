package store

import (
	"context"
	"encoding/json"
	"time"

	"aam/internal/buildinfo"
)

// Change records one modified config key (value redacted when secret).
type Change struct {
	Key      string `json:"key"`
	OldValue string `json:"old_value"`
	NewValue string `json:"new_value"`
}

// JobTarget identifies a (job, target) pair whose schedule changed.
type JobTarget struct {
	Job    string
	Target string
}

// ConfigChangeRecord is the input to RecordConfigChange.
type ConfigChangeRecord struct {
	At              time.Time
	Actor           string
	Changes         []Change
	ScheduleJobs    []JobTarget
	ClearDBRestored bool
}

// ConfigChange mirrors one row of config_changes.
type ConfigChange struct {
	ID       int64
	At       time.Time
	Actor    string
	DiffJSON string
}

// RecordConfigChange writes a config_changes row and updates schedule_changed_at / db_restored_from in one tx.
func (d *DB) RecordConfigChange(ctx context.Context, rec ConfigChangeRecord) error {
	raw, err := json.Marshal(rec.Changes)
	if err != nil {
		return err
	}
	return d.Write(ctx, func(tx *Tx) error {
		if _, err := tx.tx.ExecContext(ctx, `INSERT INTO config_changes(at, actor, diff_json) VALUES(?, ?, ?)`,
			buildinfo.TS(rec.At), rec.Actor, string(raw)); err != nil {
			return err
		}
		for _, jt := range rec.ScheduleJobs {
			if err := tx.SetTime(ctx, KeyScheduleChangedAt(jt.Job, jt.Target), rec.At); err != nil {
				return err
			}
		}
		if rec.ClearDBRestored {
			if err := tx.SetSetting(ctx, KeyDBRestoredFrom, ""); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListConfigChanges returns the newest config_changes rows.
func (d *DB) ListConfigChanges(ctx context.Context, limit int) ([]ConfigChange, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := d.r.QueryContext(ctx, `SELECT id, at, actor, diff_json FROM config_changes ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConfigChange
	for rows.Next() {
		var c ConfigChange
		var atStr string
		if err := rows.Scan(&c.ID, &atStr, &c.Actor, &c.DiffJSON); err != nil {
			return nil, err
		}
		var err error
		if c.At, err = parseDBTime("config_changes.at", atStr); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
