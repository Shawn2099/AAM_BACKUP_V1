package store

// The audit log: who did or approved what (table audit_events, migration 006). Rows are only added; a database
// trigger refuses an UPDATE, and the only delete is the retention purge.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

// Actor kinds of an audit event.
const (
	ActorWeb    = "web"
	ActorCLI    = "cli"
	ActorSetup  = "setup"
	ActorSystem = "system"
)

// OutcomeOK is the outcome of an action that was done. It is the default.
const OutcomeOK = "ok"

// ErrBadAuditEvent means an event has no action, an unknown actor kind or a detail that is not JSON.
var ErrBadAuditEvent = errors.New("store: audit event is not valid")

// Actor says who does a change. ID is the users.id of a signed-in person; 0 means none.
type Actor struct {
	Kind   string // ActorWeb, ActorCLI, ActorSetup or ActorSystem
	ID     int64
	Name   string
	Role   string
	Remote string // the network address of a web request
}

// AuditEvent is one row of audit_events.
type AuditEvent struct {
	ID        int64
	At        time.Time // zero on append means now
	ActorKind string
	ActorID   int64 // 0 means none
	ActorName string
	ActorRole string
	Action    string
	Target    string
	Detail    string // a JSON value; empty on append means {}
	Remote    string
	Outcome   string // empty on append means OutcomeOK
}

// Event builds the audit event of an action by a. detail may be nil; it must never hold a password or a hash.
func (a Actor) Event(action, target string, detail map[string]any) AuditEvent {
	e := AuditEvent{ActorKind: a.Kind, ActorID: a.ID, ActorName: a.Name, ActorRole: a.Role, Remote: a.Remote,
		Action: action, Target: target}
	if len(detail) > 0 {
		if raw, err := json.Marshal(detail); err == nil {
			e.Detail = string(raw)
		}
	}
	return e
}

// AuditFilter selects audit events. A zero field does not filter.
type AuditFilter struct {
	Actor  string    // actor_name, without regard to ASCII case
	Since  time.Time // at >= Since
	Limit  int       // ListAudit only; 0 or less means 200
	Offset int       // ListAudit only
}

// AppendAudit adds one event inside the transaction.
func (tx *Tx) AppendAudit(ctx context.Context, e AuditEvent) error {
	switch e.ActorKind {
	case ActorWeb, ActorCLI, ActorSetup, ActorSystem:
	default:
		return fmt.Errorf("%w: actor kind %q", ErrBadAuditEvent, e.ActorKind)
	}
	if e.Action == "" {
		return fmt.Errorf("%w: no action", ErrBadAuditEvent)
	}
	if e.Detail == "" {
		e.Detail = "{}"
	}
	if !json.Valid([]byte(e.Detail)) {
		return fmt.Errorf("%w: detail is not JSON", ErrBadAuditEvent)
	}
	if e.Outcome == "" {
		e.Outcome = OutcomeOK
	}
	if e.At.IsZero() {
		e.At = tx.now()
	}
	var actorID any
	if e.ActorID != 0 {
		actorID = e.ActorID
	}
	_, err := tx.tx.ExecContext(ctx, `
		INSERT INTO audit_events(at, actor_kind, actor_id, actor_name, actor_role, action, target, detail_json, remote, outcome)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		buildinfo.TS(e.At), e.ActorKind, actorID, e.ActorName, e.ActorRole, e.Action, e.Target, e.Detail, e.Remote, e.Outcome)
	return err
}

// AppendAudit adds one event in its own transaction.
func (d *DB) AppendAudit(ctx context.Context, e AuditEvent) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.AppendAudit(ctx, e) })
}

const auditColumns = `id, at, actor_kind, actor_id, actor_name, actor_role, action, target, detail_json, remote, outcome`

func auditWhere(f AuditFilter) (string, []any) {
	var conds []string
	var args []any
	if f.Actor != "" {
		conds = append(conds, `actor_name = ? COLLATE NOCASE`)
		args = append(args, f.Actor)
	}
	if !f.Since.IsZero() {
		conds = append(conds, `at >= ?`)
		args = append(args, buildinfo.TS(f.Since))
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListAudit returns the events that match f, newest first.
func (d *DB) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEvent, error) {
	limit, offset := f.Limit, f.Offset
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	where, args := auditWhere(f)
	return d.queryAudit(ctx, `SELECT `+auditColumns+` FROM audit_events`+where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
}

// CountAudit returns the number of events that match f. Limit and Offset are not used.
func (d *DB) CountAudit(ctx context.Context, f AuditFilter) (int, error) {
	where, args := auditWhere(f)
	var n int
	err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events`+where, args...).Scan(&n)
	return n, err
}

// AuditForPeriod returns every event with from <= at < to, oldest first (for reports).
func (d *DB) AuditForPeriod(ctx context.Context, from, to time.Time) ([]AuditEvent, error) {
	return d.queryAudit(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE at >= ? AND at < ? ORDER BY at, id`,
		buildinfo.TS(from), buildinfo.TS(to))
}

func (d *DB) queryAudit(ctx context.Context, query string, args ...any) ([]AuditEvent, error) {
	rows, err := d.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var e AuditEvent
		var at string
		var actorID sql.NullInt64
		if err := rows.Scan(&e.ID, &at, &e.ActorKind, &actorID, &e.ActorName, &e.ActorRole, &e.Action, &e.Target,
			&e.Detail, &e.Remote, &e.Outcome); err != nil {
			return nil, err
		}
		e.ActorID = actorID.Int64
		if e.At, err = parseDBTime("audit_events.at", at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeAuditEvents deletes audit events with at strictly before cutoff.
func (tx *Tx) PurgeAuditEvents(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `DELETE FROM audit_events WHERE at < ?`, buildinfo.TS(cutoff))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
