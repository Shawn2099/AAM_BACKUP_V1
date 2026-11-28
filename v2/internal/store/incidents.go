package store

import (
	"context"
	"database/sql"
	"time"

	"aam/internal/buildinfo"
)

// Incident mirrors every column of the incidents table (03 s3.4).
type Incident struct {
	Key           string
	Class         string
	Kind          string
	Critical      bool
	FaultCode     string
	Target        string
	FY            string
	Job           string
	Guard         *string
	OpenedAt      time.Time
	LastRunID     *int64
	FirstMailedAt *time.Time
	LastSentAt    *time.Time
	Sends         int
	HeldUntil     *time.Time
	FollowupRunID *int64
	ClosedAt      *time.Time
	CloseNote     *string
	RootMessageID *string
	DetailJSON    string
}

// GetIncident returns the incident for key, or (nil, nil) if not found.
func (d *DB) GetIncident(ctx context.Context, key string) (*Incident, error) {
	return getIncidentQ(ctx, d.r, key)
}

// GetIncident returns the incident for key inside tx, or (nil, nil) if not found.
func (tx *Tx) GetIncident(ctx context.Context, key string) (*Incident, error) {
	return getIncidentQ(ctx, tx.tx, key)
}

func getIncidentQ(ctx context.Context, q querier, key string) (*Incident, error) {
	row := q.QueryRowContext(ctx, `
		SELECT "key", class, kind, critical, fault_code, target, fy, job, guard,
			opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
			held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
		FROM incidents WHERE "key" = ?`, key)
	inc, err := scanIncident(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &inc, nil
}

// PutIncident inserts or replaces an incident row.
func (tx *Tx) PutIncident(ctx context.Context, inc Incident) error {
	detail := inc.DetailJSON
	if detail == "" {
		detail = "{}"
	}
	crit := 0
	if inc.Critical {
		crit = 1
	}
	var firstMailed, lastSent, heldUntil, closedAt any
	if inc.FirstMailedAt != nil {
		firstMailed = buildinfo.TS(*inc.FirstMailedAt)
	}
	if inc.LastSentAt != nil {
		lastSent = buildinfo.TS(*inc.LastSentAt)
	}
	if inc.HeldUntil != nil {
		heldUntil = buildinfo.TS(*inc.HeldUntil)
	}
	if inc.ClosedAt != nil {
		closedAt = buildinfo.TS(*inc.ClosedAt)
	}
	_, err := tx.tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO incidents (
			"key", class, kind, critical, fault_code, target, fy, job, guard,
			opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
			held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inc.Key, inc.Class, inc.Kind, crit, inc.FaultCode, inc.Target, inc.FY, inc.Job, inc.Guard,
		buildinfo.TS(inc.OpenedAt), inc.LastRunID, firstMailed, lastSent, inc.Sends,
		heldUntil, inc.FollowupRunID, closedAt, inc.CloseNote, inc.RootMessageID, detail,
	)
	return err
}

// PutIncident inserts or replaces an incident in its own transaction.
func (d *DB) PutIncident(ctx context.Context, inc Incident) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.PutIncident(ctx, inc) })
}

// CloseIncident marks an open incident as closed. Already closed or missing is not an error.
func (tx *Tx) CloseIncident(ctx context.Context, key string, at time.Time, note string) error {
	_, err := tx.tx.ExecContext(ctx, `
		UPDATE incidents SET closed_at = ?, close_note = ?, held_until = NULL
		WHERE "key" = ? AND closed_at IS NULL`, buildinfo.TS(at), note, key)
	return err
}

// CloseIncident marks an open incident as closed in its own transaction.
func (d *DB) CloseIncident(ctx context.Context, key string, at time.Time, note string) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.CloseIncident(ctx, key, at, note) })
}

// OpenIncidents returns all open incidents, optionally filtered by target, ordered by opened_at.
func (d *DB) OpenIncidents(ctx context.Context, target *string) ([]Incident, error) {
	return openIncidentsQ(ctx, d.r, target)
}

// OpenIncidents returns all open incidents inside tx.
func (tx *Tx) OpenIncidents(ctx context.Context, target *string) ([]Incident, error) {
	return openIncidentsQ(ctx, tx.tx, target)
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func openIncidentsQ(ctx context.Context, q rowsQuerier, target *string) ([]Incident, error) {
	var rows *sql.Rows
	var err error
	if target != nil {
		rows, err = q.QueryContext(ctx, `
			SELECT "key", class, kind, critical, fault_code, target, fy, job, guard,
				opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
				held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
			FROM incidents WHERE closed_at IS NULL AND target = ? ORDER BY opened_at`, *target)
	} else {
		rows, err = q.QueryContext(ctx, `
			SELECT "key", class, kind, critical, fault_code, target, fy, job, guard,
				opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
				held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
			FROM incidents WHERE closed_at IS NULL ORDER BY opened_at`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIncidents(rows)
}

// HeldExpired returns open incidents whose held_until is strictly before now.
func (d *DB) HeldExpired(ctx context.Context, now time.Time) ([]Incident, error) {
	return heldExpiredQ(ctx, d.r, now)
}

// HeldExpired returns open incidents whose held_until is strictly before now inside tx.
func (tx *Tx) HeldExpired(ctx context.Context, now time.Time) ([]Incident, error) {
	return heldExpiredQ(ctx, tx.tx, now)
}

func heldExpiredQ(ctx context.Context, q rowsQuerier, now time.Time) ([]Incident, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT "key", class, kind, critical, fault_code, target, fy, job, guard,
			opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
			held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
		FROM incidents WHERE closed_at IS NULL AND held_until IS NOT NULL AND held_until < ?`, buildinfo.TS(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIncidents(rows)
}

// IncidentsByFollowup returns open incidents linked to followup_run_id.
func (d *DB) IncidentsByFollowup(ctx context.Context, runID int64) ([]Incident, error) {
	return incidentsByFollowupQ(ctx, d.r, runID)
}

// IncidentsByFollowup returns open incidents linked to followup_run_id inside tx.
func (tx *Tx) IncidentsByFollowup(ctx context.Context, runID int64) ([]Incident, error) {
	return incidentsByFollowupQ(ctx, tx.tx, runID)
}

func incidentsByFollowupQ(ctx context.Context, q rowsQuerier, runID int64) ([]Incident, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT "key", class, kind, critical, fault_code, target, fy, job, guard,
			opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
			held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
		FROM incidents WHERE closed_at IS NULL AND followup_run_id = ?`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIncidents(rows)
}

// HasOpenIncidentForTarget reports whether any open incident exists for target.
func (d *DB) HasOpenIncidentForTarget(ctx context.Context, target string) (bool, error) {
	var exists int
	err := d.r.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM incidents WHERE closed_at IS NULL AND target = ?)`, target).Scan(&exists)
	return exists == 1, err
}

func scanIncidents(rows *sql.Rows) ([]Incident, error) {
	var out []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

func scanIncident(s interface{ Scan(dest ...any) error }) (Incident, error) {
	var inc Incident
	var crit int
	var guard, firstMailed, lastSent, heldUntil, closedAt, closeNote, rootMsgID sql.NullString
	var lastRunID, followupID sql.NullInt64
	var openedStr string

	err := s.Scan(
		&inc.Key, &inc.Class, &inc.Kind, &crit, &inc.FaultCode,
		&inc.Target, &inc.FY, &inc.Job, &guard,
		&openedStr, &lastRunID, &firstMailed, &lastSent, &inc.Sends,
		&heldUntil, &followupID, &closedAt, &closeNote, &rootMsgID, &inc.DetailJSON,
	)
	if err != nil {
		return Incident{}, err
	}
	inc.Critical = crit != 0
	if inc.OpenedAt, err = parseDBTime("incidents.opened_at", openedStr); err != nil {
		return Incident{}, err
	}
	if inc.FirstMailedAt, err = parseOptDBTime("incidents.first_mailed_at", firstMailed); err != nil {
		return Incident{}, err
	}
	if inc.LastSentAt, err = parseOptDBTime("incidents.last_sent_at", lastSent); err != nil {
		return Incident{}, err
	}
	if inc.HeldUntil, err = parseOptDBTime("incidents.held_until", heldUntil); err != nil {
		return Incident{}, err
	}
	if inc.ClosedAt, err = parseOptDBTime("incidents.closed_at", closedAt); err != nil {
		return Incident{}, err
	}
	inc.Guard = nullStrPtr(guard)
	inc.LastRunID = nullIntPtr(lastRunID)
	inc.FollowupRunID = nullIntPtr(followupID)
	inc.CloseNote = nullStrPtr(closeNote)
	inc.RootMessageID = nullStrPtr(rootMsgID)
	return inc, nil
}
