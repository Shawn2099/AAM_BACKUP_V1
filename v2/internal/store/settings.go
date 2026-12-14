package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

// Fixed settings keys (03 s3.7).
const (
	KeyAdminHash             = "admin_hash"
	KeyViewerHash            = "viewer_hash"
	KeyInstalledAt           = "installed_at"
	KeyNASWokenByUs          = "nas_woken_by_us"
	KeyNASShutdownFailNights = "nas_shutdown_fail_nights"
	KeyMinReaderVersion      = "min_reader_version"
	KeyMailBanner            = "mail_banner"
	KeyClockLast             = "clock_last"
	KeyClockPause            = "clock_pause" // guard.ClockPause JSON: backups paused by the clock, since when (P29, P55)
	KeyClockState            = "clock_state" // core/clockwatch: last known good time and the clock episode (P164, P166, P171)
	KeyDBRestoredFrom        = "db_restored_from"
	// KeyWebRevokedSessions holds the dashboard cookies ended by POST /logout (UI-L1): JSON {"<token id>":
	// <expiry unix seconds>}, written and read by web only.
	KeyWebRevokedSessions = "web_revoked_sessions"
)

// Key builders matching 03 s3.7.
func KeyScheduleChangedAt(job, target string) string {
	return "schedule_changed_at:" + job + ":" + target
}

func KeyAdoptedMarkerID(target string) string {
	return "adopted_marker_id:" + target
}

// KeySourceMode is the source layout ("fy" or "whole_drive") the destination target was written in (#19): set
// when the destination is adopted, and by the first good run that finds none.
func KeySourceMode(target string) string {
	return "source_mode:" + target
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

// KeyDestModeSince holds a DestModeSince JSON while a destination's schedule is "manual" or "off" (P165). The
// scheduler writes it when it first sees the mode and deletes it when the destination is scheduled again.
func KeyDestModeSince(target string) string {
	return "dest_mode_since:" + target
}

// DestModeSince is the value of KeyDestModeSince: the destination's mode ("manual" or "off") and when the
// scheduler first saw it. While the mode is "off", FaultsReported records that the destination's open faults
// were mailed one last time (or that there were none), and ReportTriedAt when the last mail attempt that did
// not go out was made (P183). A new mode value starts with both empty.
type DestModeSince struct {
	Mode           string     `json:"mode"`
	Since          time.Time  `json:"since"`
	FaultsReported bool       `json:"faults_reported,omitempty"`
	ReportTriedAt  *time.Time `json:"report_tried_at,omitempty"`
}

// GetDestModeSince reads KeyDestModeSince(target); ok is false when it is not set.
func (d *DB) GetDestModeSince(ctx context.Context, target string) (DestModeSince, bool, error) {
	var v DestModeSince
	ok, err := d.GetJSON(ctx, KeyDestModeSince(target), &v)
	if err != nil || !ok {
		return DestModeSince{}, false, err
	}
	return v, true, nil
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
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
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
	return getTimeQ(ctx, d.r, key)
}

// GetTime reads a timestamp setting inside the transaction; empty or missing returns (nil, nil).
func (tx *Tx) GetTime(ctx context.Context, key string) (*time.Time, error) {
	return getTimeQ(ctx, tx.tx, key)
}

func getTimeQ(ctx context.Context, q querier, key string) (*time.Time, error) {
	v, ok, err := getSettingQ(ctx, q, key)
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

// SetInt writes an integer setting inside the transaction.
func (tx *Tx) SetInt(ctx context.Context, key string, val int64) error {
	return tx.SetSetting(ctx, key, strconv.FormatInt(val, 10))
}

// DeleteSetting removes a setting inside the transaction.
func (tx *Tx) DeleteSetting(ctx context.Context, key string) error {
	_, err := tx.tx.ExecContext(ctx, `DELETE FROM settings WHERE "key" = ?`, key)
	return err
}

// GetJSON unmarshals a JSON setting into v.
func (d *DB) GetJSON(ctx context.Context, key string, v any) (bool, error) {
	raw, ok, err := d.GetSetting(ctx, key)
	if err != nil || !ok || raw == "" {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return false, err
	}
	return true, nil
}

// SetJSON marshals v as JSON and stores it under key.
func (tx *Tx) SetJSON(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return tx.SetSetting(ctx, key, string(raw))
}

// SettingsWithPrefix returns all settings whose key starts with prefix.
func (d *DB) SettingsWithPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	return settingsWithPrefixQ(ctx, d.r, prefix)
}

// SettingsWithPrefix returns all settings whose key starts with prefix inside tx.
func (tx *Tx) SettingsWithPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	return settingsWithPrefixQ(ctx, tx.tx, prefix)
}

func settingsWithPrefixQ(ctx context.Context, q rowsQuerier, prefix string) (map[string]string, error) {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
	rows, err := q.QueryContext(ctx, `SELECT "key", value FROM settings WHERE "key" LIKE ? ESCAPE '\'`, escaped)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}
