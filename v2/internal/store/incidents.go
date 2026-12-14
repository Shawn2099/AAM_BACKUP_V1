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
	// SendingUntil is the claim of a process that is mailing the incident right now (migration 004, A3). It is
	// read here but written only by ClaimIncidentSend and ReleaseIncidentSend: PutIncident never changes it.
	SendingUntil *time.Time
}

// incidentCols is the column list every incident SELECT reads, in scanIncident order.
const incidentCols = `"key", class, kind, critical, fault_code, target, fy, job, guard,
	opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
	held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json, sending_until`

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
		SELECT `+incidentCols+`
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

// PutIncident inserts an incident row or updates every column of an existing one, except the send claim
// (sending_until): a claim belongs to the process that is mailing, and a Put from a struct read earlier must
// neither drop nor restore it.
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
		INSERT INTO incidents (
			"key", class, kind, critical, fault_code, target, fy, job, guard,
			opened_at, last_run_id, first_mailed_at, last_sent_at, sends,
			held_until, followup_run_id, closed_at, close_note, root_message_id, detail_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT("key") DO UPDATE SET
			class = excluded.class, kind = excluded.kind, critical = excluded.critical,
			fault_code = excluded.fault_code, target = excluded.target, fy = excluded.fy, job = excluded.job,
			guard = excluded.guard, opened_at = excluded.opened_at, last_run_id = excluded.last_run_id,
			first_mailed_at = excluded.first_mailed_at, last_sent_at = excluded.last_sent_at, sends = excluded.sends,
			held_until = excluded.held_until, followup_run_id = excluded.followup_run_id,
			closed_at = excluded.closed_at, close_note = excluded.close_note,
			root_message_id = excluded.root_message_id, detail_json = excluded.detail_json`,
		inc.Key, inc.Class, inc.Kind, crit, inc.FaultCode, inc.Target, inc.FY, inc.Job, inc.Guard,
		buildinfo.TS(inc.OpenedAt), inc.LastRunID, firstMailed, lastSent, inc.Sends,
		heldUntil, inc.FollowupRunID, closedAt, inc.CloseNote, inc.RootMessageID, detail,
	)
	return err
}

// PutIncident inserts or updates an incident in its own transaction.
func (d *DB) PutIncident(ctx context.Context, inc Incident) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.PutIncident(ctx, inc) })
}

// CloseIncident marks an open incident as closed. Already closed or missing is not an error.
func (tx *Tx) CloseIncident(ctx context.Context, key string, at time.Time, note string) error {
	_, err := tx.closeOpen(ctx, key, at, note)
	return err
}

func (tx *Tx) closeOpen(ctx context.Context, key string, at time.Time, note string) (bool, error) {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE incidents SET closed_at = ?, close_note = ?, held_until = NULL, sending_until = NULL
		WHERE "key" = ? AND closed_at IS NULL`, buildinfo.TS(at), note, key)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// CloseOpenIncident closes the incident if it is open and reports whether this call closed it. Only the caller
// that closed it may send its RESOLVED mail, so two processes closing the same incident mail it once.
func (d *DB) CloseOpenIncident(ctx context.Context, key string, at time.Time, note string) (bool, error) {
	var closed bool
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		closed, err = tx.closeOpen(ctx, key, at, note)
		return err
	})
	return closed, err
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
			SELECT `+incidentCols+`
			FROM incidents WHERE closed_at IS NULL AND target = ? ORDER BY opened_at`, *target)
	} else {
		rows, err = q.QueryContext(ctx, `
			SELECT `+incidentCols+`
			FROM incidents WHERE closed_at IS NULL ORDER BY opened_at`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIncidents(rows)
}

// ClosedWithoutResolved returns incidents closed at or after since that were mailed (first_mailed_at set) and
// have no RESOLVED notification with outcome SENT dated after the close, oldest first (R4-6).
func (d *DB) ClosedWithoutResolved(ctx context.Context, since time.Time) ([]Incident, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+incidentCols+`
		FROM incidents i WHERE closed_at IS NOT NULL AND closed_at >= ? AND first_mailed_at IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM notifications n WHERE n.incident_key = i."key" AND n.kind = 'RESOLVED'
		                  AND n.outcome = 'SENT' AND n.created_at >= i.closed_at)
		ORDER BY closed_at`, buildinfo.TS(since))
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
		SELECT `+incidentCols+`
		FROM incidents WHERE closed_at IS NULL AND held_until IS NOT NULL AND held_until < ?`, buildinfo.TS(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIncidents(rows)
}

// HeldAfter returns open incidents whose held_until is strictly after limit. notify uses it to release a hold
// dated in the future, written while the clock was ahead (PB2).
func (d *DB) HeldAfter(ctx context.Context, limit time.Time) ([]Incident, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+incidentCols+`
		FROM incidents WHERE closed_at IS NULL AND held_until IS NOT NULL AND held_until > ?`, buildinfo.TS(limit))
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
		SELECT `+incidentCols+`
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
	var guard, firstMailed, lastSent, heldUntil, closedAt, closeNote, rootMsgID, sendingUntil sql.NullString
	var lastRunID, followupID sql.NullInt64
	var openedStr string

	err := s.Scan(
		&inc.Key, &inc.Class, &inc.Kind, &crit, &inc.FaultCode,
		&inc.Target, &inc.FY, &inc.Job, &guard,
		&openedStr, &lastRunID, &firstMailed, &lastSent, &inc.Sends,
		&heldUntil, &followupID, &closedAt, &closeNote, &rootMsgID, &inc.DetailJSON,
		&sendingUntil,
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
	if inc.SendingUntil, err = parseOptDBTime("incidents.sending_until", sendingUntil); err != nil {
		return Incident{}, err
	}
	inc.Guard = nullStrPtr(guard)
	inc.LastRunID = nullIntPtr(lastRunID)
	inc.FollowupRunID = nullIntPtr(followupID)
	inc.CloseNote = nullStrPtr(closeNote)
	inc.RootMessageID = nullStrPtr(rootMsgID)
	return inc, nil
}

// IncidentsSince returns the incidents that were opened or closed at or after since, and every open one, oldest
// first. It is a read for the support bundle (F1).
func (d *DB) IncidentsSince(ctx context.Context, since time.Time) ([]Incident, error) {
	ts := buildinfo.TS(since)
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+incidentCols+`
		FROM incidents WHERE closed_at IS NULL OR closed_at >= ? OR opened_at >= ? ORDER BY opened_at`, ts, ts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIncidents(rows)
}
