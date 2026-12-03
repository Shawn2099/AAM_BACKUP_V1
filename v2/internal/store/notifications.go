package store

import (
	"context"
	"database/sql"
	"time"

	"aam/internal/buildinfo"
)

// Notification mirrors every column of the notifications table (03 s3.5).
type Notification struct {
	ID          int64
	IncidentKey *string
	Kind        string
	Audience    string
	Subject     string
	Outcome     string
	Error       *string
	SMTPCode    *int
	MessageID   *string
	RunID       *int64
	CreatedAt   time.Time
}

// InsertNotification inserts a notification row and returns its ID.
func (tx *Tx) InsertNotification(ctx context.Context, n Notification) (int64, error) {
	created := n.CreatedAt
	if created.IsZero() {
		created = tx.now()
	}
	res, err := tx.tx.ExecContext(ctx, `
		INSERT INTO notifications (
			incident_key, kind, audience, subject, outcome, error, smtp_code, message_id, run_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.IncidentKey, n.Kind, n.Audience, n.Subject, n.Outcome, n.Error, n.SMTPCode, n.MessageID, n.RunID, buildinfo.TS(created),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// InsertNotification inserts a notification row in its own transaction.
func (d *DB) InsertNotification(ctx context.Context, n Notification) (int64, error) {
	var id int64
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		id, err = tx.InsertNotification(ctx, n)
		return err
	})
	return id, err
}

// LastNotificationFor returns the newest notification for incidentKey, or nil if none.
func (d *DB) LastNotificationFor(ctx context.Context, incidentKey string) (*Notification, error) {
	return lastNotificationForQ(ctx, d.r, incidentKey)
}

// LastNotificationFor returns the newest notification for incidentKey inside tx.
func (tx *Tx) LastNotificationFor(ctx context.Context, incidentKey string) (*Notification, error) {
	return lastNotificationForQ(ctx, tx.tx, incidentKey)
}

func lastNotificationForQ(ctx context.Context, q querier, incidentKey string) (*Notification, error) {
	row := q.QueryRowContext(ctx, `
		SELECT id, incident_key, kind, audience, subject, outcome, error, smtp_code, message_id, run_id, created_at
		FROM notifications WHERE incident_key = ? ORDER BY id DESC LIMIT 1`, incidentKey)
	n, err := scanNotification(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// LastSendAttemptFor returns the newest notification for incidentKey that records a send attempt (any outcome
// except SUPPRESSED and HELD, which record that nothing was tried), or nil if none.
func (d *DB) LastSendAttemptFor(ctx context.Context, incidentKey string) (*Notification, error) {
	row := d.r.QueryRowContext(ctx, `
		SELECT id, incident_key, kind, audience, subject, outcome, error, smtp_code, message_id, run_id, created_at
		FROM notifications WHERE incident_key = ? AND outcome NOT IN ('SUPPRESSED', 'HELD')
		ORDER BY id DESC LIMIT 1`, incidentKey)
	n, err := scanNotification(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// NotificationsBetween returns non-EVENTLOG notifications in [from, to).
func (d *DB) NotificationsBetween(ctx context.Context, from, to time.Time) ([]Notification, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT id, incident_key, kind, audience, subject, outcome, error, smtp_code, message_id, run_id, created_at
		FROM notifications WHERE created_at >= ? AND created_at < ? AND kind <> 'EVENTLOG'
		ORDER BY created_at, id`, buildinfo.TS(from), buildinfo.TS(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanNotifications(rows)
}

// ListNotifications returns the newest non-EVENTLOG notifications.
func (d *DB) ListNotifications(ctx context.Context, limit int) ([]Notification, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := d.r.QueryContext(ctx, `
		SELECT id, incident_key, kind, audience, subject, outcome, error, smtp_code, message_id, run_id, created_at
		FROM notifications WHERE kind <> 'EVENTLOG' ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanNotifications(rows)
}

// RunAlerted reports whether an incident notification (sent, failed, held or suppressed) was recorded for runID,
// that is whether notify has already raised the alert of that run row.
func (d *DB) RunAlerted(ctx context.Context, runID int64) (bool, error) {
	var n int
	err := d.r.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM notifications WHERE run_id = ? AND incident_key IS NOT NULL`, runID).Scan(&n)
	return n > 0, err
}

// HasEventLogMarker reports whether an EVENTLOG marker exists for runID.
func (d *DB) HasEventLogMarker(ctx context.Context, runID int64) (bool, error) {
	return hasEventLogMarkerQ(ctx, d.r, runID)
}

// HasEventLogMarker reports whether an EVENTLOG marker exists for runID inside tx.
func (tx *Tx) HasEventLogMarker(ctx context.Context, runID int64) (bool, error) {
	return hasEventLogMarkerQ(ctx, tx.tx, runID)
}

func hasEventLogMarkerQ(ctx context.Context, q querier, runID int64) (bool, error) {
	var exists int
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notifications WHERE run_id = ? AND kind = 'EVENTLOG')`, runID).Scan(&exists)
	return exists == 1, err
}

func scanNotifications(rows *sql.Rows) ([]Notification, error) {
	var out []Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func scanNotification(s interface{ Scan(dest ...any) error }) (Notification, error) {
	var n Notification
	var incKey, errStr, msgID sql.NullString
	var smtpCode, runID sql.NullInt64
	var createdStr string

	err := s.Scan(
		&n.ID, &incKey, &n.Kind, &n.Audience, &n.Subject, &n.Outcome,
		&errStr, &smtpCode, &msgID, &runID, &createdStr,
	)
	if err != nil {
		return Notification{}, err
	}
	if n.CreatedAt, err = parseDBTime("notifications.created_at", createdStr); err != nil {
		return Notification{}, err
	}
	n.IncidentKey = nullStrPtr(incKey)
	n.Error = nullStrPtr(errStr)
	n.MessageID = nullStrPtr(msgID)
	n.RunID = nullIntPtr(runID)
	if smtpCode.Valid {
		v := int(smtpCode.Int64)
		n.SMTPCode = &v
	}
	return n, nil
}
