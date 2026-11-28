package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

// Run mirrors every column of the runs table (03 s3.2).
type Run struct {
	ID               int64
	Job              string
	Target           string
	FY               string
	PassOrder        int
	Trigger          string
	Reason           *string
	ScheduledFor     time.Time
	EnqueuedAt       time.Time
	NotBefore        *time.Time
	DeadlineAt       *time.Time
	Status           string
	StatusReason     *string
	Phase            string
	Mode             *string
	StartedAt        *time.Time
	SyncStartedAt    *time.Time
	EndedAt          *time.Time
	BootID           *string
	PID              *int64
	AppVersion       string
	RcloneVersion    *string
	FilesTransferred *int64
	BytesTransferred *int64
	FilesDeleted     *int64
	PlannedDeletes   *int64
	DestFiles        *int64
	Errors           *int64
	FaultCode        *string
	DecisionID       *int64
	RunDir           *string
	DetailJSON       string
}

// NewRun holds fields supplied when inserting a new run row.
type NewRun struct {
	Job          string
	Target       string
	FY           string
	PassOrder    int
	Trigger      string
	Reason       *string
	ScheduledFor time.Time
	NotBefore    *time.Time
	DeadlineAt   *time.Time
	Status       string
	StatusReason *string
	FaultCode    *string
	AppVersion   string
	DetailJSON   string
	EndedAt      *time.Time
}

// RunStart holds fields set when transitioning a run from QUEUED to RUNNING.
type RunStart struct {
	StartedAt time.Time
	BootID    string
	PID       int64
	RunDir    string
}

// Terminal holds fields set when finishing a run.
type Terminal struct {
	Status           string
	StatusReason     string
	FaultCode        *string
	EndedAt          time.Time
	FilesTransferred *int64
	BytesTransferred *int64
	FilesDeleted     *int64
	PlannedDeletes   *int64
	DestFiles        *int64
	Errors           *int64
	DetailPatch      string
}

// InsertRun inserts one row into runs and returns its ID.
func (tx *Tx) InsertRun(ctx context.Context, r NewRun) (int64, error) {
	st := status.Status(r.Status)
	sr := ""
	if r.StatusReason != nil {
		sr = *r.StatusReason
	}
	if !status.Allowed(r.Job, st) || !status.ReasonAllowed(st, sr) {
		return 0, fmt.Errorf("%w: job=%s status=%s reason=%q", ErrBadStatus, r.Job, r.Status, sr)
	}
	detail := r.DetailJSON
	if detail == "" {
		detail = "{}"
	}
	var nb, dl, ended any
	if r.NotBefore != nil {
		nb = buildinfo.TS(*r.NotBefore)
	}
	if r.DeadlineAt != nil {
		dl = buildinfo.TS(*r.DeadlineAt)
	}
	if r.EndedAt != nil {
		ended = buildinfo.TS(*r.EndedAt)
	}

	res, err := tx.tx.ExecContext(ctx, `
		INSERT INTO runs (
			job, target, fy, pass_order, "trigger", reason,
			scheduled_for, enqueued_at, not_before, deadline_at,
			status, status_reason, phase, app_version, fault_code, detail_json, ended_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
		r.Job, r.Target, r.FY, r.PassOrder, r.Trigger, r.Reason,
		buildinfo.TS(r.ScheduledFor), buildinfo.TS(tx.now()), nb, dl,
		r.Status, r.StatusReason, r.AppVersion, r.FaultCode, detail, ended,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// MarkRunning transitions a QUEUED run to RUNNING.
func (tx *Tx) MarkRunning(ctx context.Context, id int64, s RunStart) error {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET status = 'RUNNING', started_at = ?, boot_id = ?, pid = ?, run_dir = ?
		WHERE id = ? AND status = 'QUEUED'`,
		buildinfo.TS(s.StartedAt), s.BootID, s.PID, s.RunDir, id,
	)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// SetPhase updates the phase of a RUNNING row.
func (tx *Tx) SetPhase(ctx context.Context, id int64, phase string) error {
	res, err := tx.tx.ExecContext(ctx, `UPDATE runs SET phase = ? WHERE id = ? AND status = 'RUNNING'`, phase, id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// StartTransfer sets phase='transfer' and sync_started_at on a RUNNING row.
func (tx *Tx) StartTransfer(ctx context.Context, id int64, at time.Time) error {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET phase = 'transfer', sync_started_at = ?
		WHERE id = ? AND status = 'RUNNING'`, buildinfo.TS(at), id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// SetMode records the transfer mode ("SYNC" or "COPY_ONLY") and optional decision_id.
func (tx *Tx) SetMode(ctx context.Context, id int64, mode string, decisionID *int64) error {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET mode = ?, decision_id = ?
		WHERE id = ? AND status = 'RUNNING'`, mode, decisionID, id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// SetRcloneVersion records the rclone version string on a RUNNING row.
func (tx *Tx) SetRcloneVersion(ctx context.Context, id int64, v string) error {
	res, err := tx.tx.ExecContext(ctx, `UPDATE runs SET rclone_version = ? WHERE id = ? AND status = 'RUNNING'`, v, id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// MergeDetail merges a JSON patch into detail_json while the row is QUEUED or RUNNING.
func (tx *Tx) MergeDetail(ctx context.Context, id int64, patch string) error {
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET detail_json = json_patch(detail_json, ?)
		WHERE id = ? AND status IN ('QUEUED', 'RUNNING')`, patch, id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// Finish transitions a QUEUED or RUNNING row to a terminal status.
func (tx *Tx) Finish(ctx context.Context, id int64, t Terminal) error {
	st := status.Status(t.Status)
	if !status.IsTerminal(st) {
		return fmt.Errorf("%w: Finish status %q is not terminal", ErrBadStatus, t.Status)
	}
	var job string
	if err := tx.tx.QueryRowContext(ctx, `SELECT job FROM runs WHERE id = ?`, id).Scan(&job); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if !status.Allowed(job, st) || !status.ReasonAllowed(st, t.StatusReason) {
		return fmt.Errorf("%w: job=%s status=%s reason=%q", ErrBadStatus, job, t.Status, t.StatusReason)
	}

	var sr *string
	if t.StatusReason != "" {
		sr = &t.StatusReason
	}
	patch := t.DetailPatch
	if patch == "" {
		patch = "{}"
	}

	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs SET
			status = ?, status_reason = ?, fault_code = ?, ended_at = ?,
			files_transferred = ?, bytes_transferred = ?, files_deleted = ?,
			planned_deletes = ?, dest_files = ?, errors = ?,
			detail_json = json_patch(detail_json, ?)
		WHERE id = ? AND status IN ('QUEUED', 'RUNNING')`,
		t.Status, sr, t.FaultCode, buildinfo.TS(t.EndedAt),
		t.FilesTransferred, t.BytesTransferred, t.FilesDeleted,
		t.PlannedDeletes, t.DestFiles, t.Errors,
		patch, id,
	)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// GetRun returns one run by primary key.
func (d *DB) GetRun(ctx context.Context, id int64) (Run, error) {
	row := d.r.QueryRowContext(ctx, `
		SELECT id, job, target, fy, pass_order, "trigger", reason,
			scheduled_for, enqueued_at, not_before, deadline_at,
			status, status_reason, phase, mode,
			started_at, sync_started_at, ended_at, boot_id, pid,
			app_version, rclone_version,
			files_transferred, bytes_transferred, files_deleted,
			planned_deletes, dest_files, errors,
			fault_code, decision_id, run_dir, detail_json
		FROM runs WHERE id = ?`, id)
	return scanRun(row)
}

func scanRun(s interface{ Scan(dest ...any) error }) (Run, error) {
	var r Run
	var schedStr, enqStr string
	var nb, dl, started, syncStarted, ended sql.NullString
	var reason, statusReason, mode, bootID, rcloneVer, faultCode, runDir sql.NullString
	var pid, ft, bt, fd, pd, df, errs, decID sql.NullInt64

	err := s.Scan(
		&r.ID, &r.Job, &r.Target, &r.FY, &r.PassOrder, &r.Trigger, &reason,
		&schedStr, &enqStr, &nb, &dl,
		&r.Status, &statusReason, &r.Phase, &mode,
		&started, &syncStarted, &ended, &bootID, &pid,
		&r.AppVersion, &rcloneVer,
		&ft, &bt, &fd, &pd, &df, &errs,
		&faultCode, &decID, &runDir, &r.DetailJSON,
	)
	if err == sql.ErrNoRows {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}

	if r.ScheduledFor, err = parseDBTime("scheduled_for", schedStr); err != nil {
		return Run{}, err
	}
	if r.EnqueuedAt, err = parseDBTime("enqueued_at", enqStr); err != nil {
		return Run{}, err
	}
	if r.NotBefore, err = parseOptDBTime("not_before", nb); err != nil {
		return Run{}, err
	}
	if r.DeadlineAt, err = parseOptDBTime("deadline_at", dl); err != nil {
		return Run{}, err
	}
	if r.StartedAt, err = parseOptDBTime("started_at", started); err != nil {
		return Run{}, err
	}
	if r.SyncStartedAt, err = parseOptDBTime("sync_started_at", syncStarted); err != nil {
		return Run{}, err
	}
	if r.EndedAt, err = parseOptDBTime("ended_at", ended); err != nil {
		return Run{}, err
	}

	r.Reason = nullStrPtr(reason)
	r.StatusReason = nullStrPtr(statusReason)
	r.Mode = nullStrPtr(mode)
	r.BootID = nullStrPtr(bootID)
	r.RcloneVersion = nullStrPtr(rcloneVer)
	r.FaultCode = nullStrPtr(faultCode)
	r.RunDir = nullStrPtr(runDir)
	r.PID = nullIntPtr(pid)
	r.FilesTransferred = nullIntPtr(ft)
	r.BytesTransferred = nullIntPtr(bt)
	r.FilesDeleted = nullIntPtr(fd)
	r.PlannedDeletes = nullIntPtr(pd)
	r.DestFiles = nullIntPtr(df)
	r.Errors = nullIntPtr(errs)
	r.DecisionID = nullIntPtr(decID)
	return r, nil
}

func requireOneRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

func nullStrPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func nullIntPtr(ni sql.NullInt64) *int64 {
	if !ni.Valid {
		return nil
	}
	v := ni.Int64
	return &v
}
