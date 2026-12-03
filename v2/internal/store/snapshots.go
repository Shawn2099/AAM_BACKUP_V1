package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

// KeySourceVolumeSerial holds the serial number (XXXX-XXXX) of the source volume accepted at setup or by
// a user (P119, P147). A different serial at run time is reported, not blocked.
const KeySourceVolumeSerial = "source_volume_serial"

// SnapshotState is the state of one ledger row (migration 003).
type SnapshotState string

const (
	// SnapCreating: intent written, Windows asked (or about to be asked); no ID known yet.
	SnapCreating SnapshotState = "creating"
	// SnapActive: the snapshot exists with a recorded ID and must be deleted by this program.
	SnapActive SnapshotState = "active"
	// SnapDeleted: deleted by this program (or found already gone).
	SnapDeleted SnapshotState = "deleted"
	// SnapAbandoned: a 'creating' row whose ID never became known (the program stopped in between).
	// Nothing was deleted for it.
	SnapAbandoned SnapshotState = "abandoned"
)

// SnapshotRow is one row of the snapshot ledger.
type SnapshotRow struct {
	RowID      int64
	Token      string
	ShadowID   string // "" while creating or when abandoned
	Volume     string
	DevicePath string
	RunID      *int64
	State      SnapshotState
	IntentAt   time.Time
	CreatedAt  *time.Time
	DeletedAt  *time.Time
	Note       string
}

func newSnapshotToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// BeginSnapshot records the intent to create a snapshot of volume, before Windows is asked, and returns
// the row's token. runID may be nil (setup test snapshot, "verify now").
func (d *DB) BeginSnapshot(ctx context.Context, volume string, runID *int64, at time.Time) (string, error) {
	if strings.TrimSpace(volume) == "" {
		return "", errors.New("store: snapshot intent without a volume")
	}
	token, err := newSnapshotToken()
	if err != nil {
		return "", fmt.Errorf("store: snapshot token: %w", err)
	}
	err = d.Write(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, `INSERT INTO snapshots (token, volume, run_id, state, intent_at) VALUES (?, ?, ?, 'creating', ?)`,
			token, volume, runID, buildinfo.TS(at))
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// MarkSnapshotActive records the snapshot ID (and device path, "" when it could not be read) on the
// 'creating' row of token. Any other state is ErrConflict.
func (d *DB) MarkSnapshotActive(ctx context.Context, token, shadowID, devicePath string, createdAt time.Time) error {
	if shadowID == "" {
		return errors.New("store: snapshot without an ID")
	}
	return d.Write(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `UPDATE snapshots SET shadow_id = ?, device_path = NULLIF(?, ''), created_at = ?, state = 'active'
			WHERE token = ? AND state = 'creating' AND shadow_id IS NULL`,
			strings.ToUpper(shadowID), devicePath, buildinfo.TS(createdAt), token)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("%w: snapshot token %s is not creating", ErrConflict, token)
		}
		return nil
	})
}

// MarkSnapshotDeleted records that the snapshot is gone. Marking a row that is already deleted is
// success; an ID that was never recorded is ErrNotFound.
func (d *DB) MarkSnapshotDeleted(ctx context.Context, shadowID string, at time.Time, note string) error {
	id := strings.ToUpper(shadowID)
	return d.Write(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `UPDATE snapshots SET state = 'deleted', deleted_at = ?, note = ?
			WHERE shadow_id = ? AND state IN ('creating', 'active')`, buildinfo.TS(at), note, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return nil
		}
		var state string
		err = tx.tx.QueryRowContext(ctx, `SELECT state FROM snapshots WHERE shadow_id = ?`, id).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: snapshot %s is not in the ledger", ErrNotFound, id)
		}
		if err != nil {
			return err
		}
		if state != string(SnapDeleted) {
			return fmt.Errorf("%w: snapshot %s is %s", ErrConflict, id, state)
		}
		return nil
	})
}

// AbandonSnapshotIntent closes a 'creating' row that never got an ID. Nothing is deleted for it.
func (d *DB) AbandonSnapshotIntent(ctx context.Context, token string, at time.Time, note string) error {
	return d.Write(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `UPDATE snapshots SET state = 'abandoned', deleted_at = ?, note = ?
			WHERE token = ? AND state = 'creating' AND shadow_id IS NULL`, buildinfo.TS(at), note, token)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("%w: snapshot token %s is not an open intent", ErrConflict, token)
		}
		return nil
	})
}

// OpenSnapshots lists the rows not yet closed ('creating' and 'active'), oldest first.
func (d *DB) OpenSnapshots(ctx context.Context) ([]SnapshotRow, error) {
	return d.snapshotRows(ctx, `WHERE state IN ('creating', 'active') ORDER BY id`)
}

// SnapshotRows lists every ledger row, oldest first (doctor, support, tests).
func (d *DB) SnapshotRows(ctx context.Context) ([]SnapshotRow, error) {
	return d.snapshotRows(ctx, `ORDER BY id`)
}

func (d *DB) snapshotRows(ctx context.Context, tail string) ([]SnapshotRow, error) {
	rows, err := d.r.QueryContext(ctx, `SELECT id, token, COALESCE(shadow_id, ''), volume, COALESCE(device_path, ''), run_id, state,
		intent_at, created_at, deleted_at, note FROM snapshots `+tail)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SnapshotRow
	for rows.Next() {
		var r SnapshotRow
		var runID sql.NullInt64
		var state, intent string
		var created, deleted sql.NullString
		if err := rows.Scan(&r.RowID, &r.Token, &r.ShadowID, &r.Volume, &r.DevicePath, &runID, &state, &intent, &created, &deleted, &r.Note); err != nil {
			return nil, err
		}
		r.State = SnapshotState(state)
		if runID.Valid {
			v := runID.Int64
			r.RunID = &v
		}
		if r.IntentAt, err = parseDBTime("snapshots.intent_at", intent); err != nil {
			return nil, err
		}
		if r.CreatedAt, err = parseOptDBTime("snapshots.created_at", created); err != nil {
			return nil, err
		}
		if r.DeletedAt, err = parseOptDBTime("snapshots.deleted_at", deleted); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SourceVolumeSerial returns the recorded source volume serial (XXXX-XXXX); ok is false when none is
// recorded yet.
func (d *DB) SourceVolumeSerial(ctx context.Context) (serial string, ok bool, err error) {
	v, ok, err := d.GetSetting(ctx, KeySourceVolumeSerial)
	if err != nil || !ok || v == "" {
		return "", false, err
	}
	return v, true, nil
}

// SetSourceVolumeSerial records the accepted source volume serial (setup, or a user acknowledging a
// changed volume, P147).
func (d *DB) SetSourceVolumeSerial(ctx context.Context, serial string) error {
	if strings.TrimSpace(serial) == "" {
		return errors.New("store: empty source volume serial")
	}
	return d.SetSetting(ctx, KeySourceVolumeSerial, serial)
}
