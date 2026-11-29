package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"aam/internal/buildinfo"
)

// Decision mirrors every column of the decisions table (03 s3.3).
type Decision struct {
	ID         int64
	Kind       string
	Target     string
	FY         string
	ParamsJSON string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	State      string
	UsedRunID  *int64
}

func scanDecision(s interface{ Scan(dest ...any) error }) (Decision, error) {
	var d Decision
	var createdStr string
	var expiresStr sql.NullString
	var usedRunID sql.NullInt64
	if err := s.Scan(
		&d.ID, &d.Kind, &d.Target, &d.FY, &d.ParamsJSON,
		&d.CreatedBy, &createdStr, &expiresStr, &d.State, &usedRunID,
	); err != nil {
		return Decision{}, err
	}
	t, err := buildinfo.ParseTS(createdStr)
	if err != nil {
		return Decision{}, fmt.Errorf("%w: decisions.created_at id=%d: %v", ErrBadTimestamp, d.ID, err)
	}
	d.CreatedAt = t
	if expiresStr.Valid {
		et, err := buildinfo.ParseTS(expiresStr.String)
		if err != nil {
			return Decision{}, fmt.Errorf("%w: decisions.expires_at id=%d: %v", ErrBadTimestamp, d.ID, err)
		}
		d.ExpiresAt = &et
	}
	if usedRunID.Valid {
		v := usedRunID.Int64
		d.UsedRunID = &v
	}
	return d, nil
}

const decisionSelectCols = `id, kind, target, fy, params_json, created_by, created_at, expires_at, state, used_run_id`

// CreateDecision inserts a decision row and returns its ID.
func (tx *Tx) CreateDecision(ctx context.Context, d Decision) (int64, error) {
	createdAt := d.CreatedAt
	if createdAt.IsZero() {
		createdAt = tx.now()
	}
	var expiresAt any
	if d.ExpiresAt != nil {
		expiresAt = buildinfo.TS(*d.ExpiresAt)
	}
	params := d.ParamsJSON
	if params == "" {
		params = "{}"
	}
	res, err := tx.tx.ExecContext(ctx, `
		INSERT INTO decisions (kind, target, fy, params_json, created_by, created_at, expires_at, state, used_run_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Kind, d.Target, d.FY, params, d.CreatedBy, buildinfo.TS(createdAt), expiresAt, d.State, d.UsedRunID,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateDecision inserts a decision row in its own transaction.
func (d *DB) CreateDecision(ctx context.Context, dec Decision) (int64, error) {
	var id int64
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		id, err = tx.CreateDecision(ctx, dec)
		return err
	})
	return id, err
}

// OpenDecision returns the newest OPEN decision for (target, fy, kind) that is not expired at now.
func (d *DB) OpenDecision(ctx context.Context, target, fy, kind string, now time.Time) (*Decision, error) {
	return openDecisionQ(ctx, d.r, target, fy, kind, now)
}

// OpenDecision returns the newest OPEN decision inside tx.
func (tx *Tx) OpenDecision(ctx context.Context, target, fy, kind string, now time.Time) (*Decision, error) {
	return openDecisionQ(ctx, tx.tx, target, fy, kind, now)
}

func openDecisionQ(ctx context.Context, q querier, target, fy, kind string, now time.Time) (*Decision, error) {
	row := q.QueryRowContext(ctx, `
		SELECT `+decisionSelectCols+`
		FROM decisions
		WHERE target = ? AND fy = ? AND kind = ? AND state = 'OPEN'
		  AND (expires_at IS NULL OR expires_at > ?)
		ORDER BY id DESC LIMIT 1`,
		target, fy, kind, buildinfo.TS(now),
	)
	dec, err := scanDecision(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &dec, nil
}

// ListOpenDecisions returns all OPEN decisions ordered by id DESC.
func (d *DB) ListOpenDecisions(ctx context.Context) ([]Decision, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+decisionSelectCols+`
		FROM decisions WHERE state = 'OPEN' ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Decision
	for rows.Next() {
		dec, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, dec)
	}
	return out, rows.Err()
}

// MarkDecision transitions an OPEN decision to state (USED or CANCELLED) with optional usedRunID.
func (tx *Tx) MarkDecision(ctx context.Context, id int64, state string, usedRunID *int64) error {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE decisions SET state = ?, used_run_id = ?
		WHERE id = ? AND state = 'OPEN'`,
		state, usedRunID, id,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

// MarkDecision transitions an OPEN decision in its own transaction.
func (d *DB) MarkDecision(ctx context.Context, id int64, state string, usedRunID *int64) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.MarkDecision(ctx, id, state, usedRunID) })
}

// ExpireDecisions marks all OPEN allow_deletes decisions with expires_at <= now as EXPIRED.
func (tx *Tx) ExpireDecisions(ctx context.Context, now time.Time) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE decisions SET state = 'EXPIRED'
		WHERE kind = 'allow_deletes' AND state = 'OPEN' AND expires_at IS NOT NULL AND expires_at <= ?`,
		buildinfo.TS(now),
	)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ExpireDecisions expires allow_deletes decisions in its own transaction.
func (d *DB) ExpireDecisions(ctx context.Context, now time.Time) (int, error) {
	var n int
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		n, err = tx.ExpireDecisions(ctx, now)
		return err
	})
	return n, err
}

// RowsUsingDecision returns all runs with decision_id = decisionID ordered by id.
func (d *DB) RowsUsingDecision(ctx context.Context, decisionID int64) ([]Run, error) {
	return rowsUsingDecisionQ(ctx, d.r, decisionID)
}

// RowsUsingDecision returns all runs with decision_id = decisionID inside tx.
func (tx *Tx) RowsUsingDecision(ctx context.Context, decisionID int64) ([]Run, error) {
	return rowsUsingDecisionQ(ctx, tx.tx, decisionID)
}

func rowsUsingDecisionQ(ctx context.Context, q querier, decisionID int64) ([]Run, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs WHERE decision_id = ? ORDER BY id`, decisionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanRuns(rows)
}

// DeletedUnderDecision returns SUM(COALESCE(files_deleted, 0)) for runs with decision_id = decisionID.
func (d *DB) DeletedUnderDecision(ctx context.Context, decisionID int64) (int64, error) {
	return deletedUnderDecisionQ(ctx, d.r, decisionID)
}

// DeletedUnderDecision returns SUM(COALESCE(files_deleted, 0)) inside tx.
func (tx *Tx) DeletedUnderDecision(ctx context.Context, decisionID int64) (int64, error) {
	return deletedUnderDecisionQ(ctx, tx.tx, decisionID)
}

func deletedUnderDecisionQ(ctx context.Context, q querier, decisionID int64) (int64, error) {
	var total int64
	err := q.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(COALESCE(files_deleted, 0)), 0)
		FROM runs WHERE decision_id = ?`, decisionID).Scan(&total)
	return total, err
}

// ListDecisionsSince returns every decision created at or after since, newest first (the history of
// GET /decisions, 17 s6.9). The created_at text is IST RFC 3339, the same form CreateDecision writes.
func (d *DB) ListDecisionsSince(ctx context.Context, since time.Time) ([]Decision, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+decisionSelectCols+`
		FROM decisions WHERE created_at >= ? ORDER BY id DESC`, buildinfo.TS(since))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Decision
	for rows.Next() {
		dec, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, dec)
	}
	return out, rows.Err()
}

// GetDecision returns the decision with id, or ErrNotFound.
func (d *DB) GetDecision(ctx context.Context, id int64) (Decision, error) {
	row := d.r.QueryRowContext(ctx, `
		SELECT `+decisionSelectCols+` FROM decisions WHERE id = ?`, id)
	dec, err := scanDecision(row)
	if err == sql.ErrNoRows {
		return Decision{}, ErrNotFound
	}
	return dec, err
}

// CancelOpenDecisions marks every OPEN decision of (target, fy, kind) CANCELLED and returns how many.
func (tx *Tx) CancelOpenDecisions(ctx context.Context, target, fy, kind string) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE decisions SET state = 'CANCELLED'
		WHERE target = ? AND fy = ? AND kind = ? AND state = 'OPEN'`,
		target, fy, kind,
	)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
