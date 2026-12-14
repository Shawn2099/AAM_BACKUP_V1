package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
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

// SetDeadline sets deadline_at of a QUEUED or RUNNING row: the run's budget counted from its actual start (P215).
func (tx *Tx) SetDeadline(ctx context.Context, id int64, at time.Time) error {
	res, err := tx.tx.ExecContext(ctx, `UPDATE runs SET deadline_at = ? WHERE id = ? AND status IN ('QUEUED', 'RUNNING')`,
		buildinfo.TS(at), id)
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

// SetMode records the transfer mode and optional decision_id. Since P43 the runner always writes
// "SYNC" with no decision; older rows may hold "COPY_ONLY".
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

// RunFilter configures ListRuns.
type RunFilter struct {
	Job      *string
	Target   *string
	Limit    int
	BeforeID int64
}

const runSelectCols = `
	id, job, target, fy, pass_order, "trigger", reason,
	scheduled_for, enqueued_at, not_before, deadline_at,
	status, status_reason, phase, mode,
	started_at, sync_started_at, ended_at, boot_id, pid,
	app_version, rclone_version,
	files_transferred, bytes_transferred, files_deleted,
	planned_deletes, dest_files, errors,
	fault_code, decision_id, run_dir, detail_json`

func scanRuns(rows *sql.Rows) ([]Run, error) {
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func timePtrEqual(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Equal(*b)
}

// InsertOccurrence inserts all passes of one occurrence in the caller's tx.
func (tx *Tx) InsertOccurrence(ctx context.Context, rows []NewRun) ([]int64, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	first := rows[0]
	for _, r := range rows {
		if r.Status != string(status.Queued) ||
			r.Job != first.Job ||
			r.Target != first.Target ||
			!r.ScheduledFor.Equal(first.ScheduledFor) ||
			!timePtrEqual(r.DeadlineAt, first.DeadlineAt) {
			return nil, ErrMixedOccurrence
		}
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		id, err := tx.InsertRun(ctx, r)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// HasRowsFor reports whether any run row exists for (job, target, scheduledFor). Rows marked clock_ahead do not
// count (TIME-5): their date was written by a clock that was ahead.
func (d *DB) HasRowsFor(ctx context.Context, job, target string, scheduledFor time.Time) (bool, error) {
	return hasRowsForQ(ctx, d.r, job, target, scheduledFor)
}

// HasRowsFor reports whether any run row exists inside tx. Rows marked clock_ahead do not count (TIME-5).
func (tx *Tx) HasRowsFor(ctx context.Context, job, target string, scheduledFor time.Time) (bool, error) {
	return hasRowsForQ(ctx, tx.tx, job, target, scheduledFor)
}

func hasRowsForQ(ctx context.Context, q querier, job, target string, scheduledFor time.Time) (bool, error) {
	var exists int
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE job = ? AND target = ? AND scheduled_for = ? AND `+notClockAhead+`)`,
		job, target, buildinfo.TS(scheduledFor)).Scan(&exists)
	return exists == 1, err
}

// NewestScheduledFor returns the maximum scheduled_for for (job, target, trigger), or nil. Rows marked
// clock_ahead (dated in the future by a clock that was ahead, see MarkClockAhead) do not count (TIME-5).
func (d *DB) NewestScheduledFor(ctx context.Context, job, target, trigger string) (*time.Time, error) {
	return newestScheduledForQ(ctx, d.r, job, target, trigger)
}

// NewestScheduledFor returns the maximum scheduled_for inside tx.
func (tx *Tx) NewestScheduledFor(ctx context.Context, job, target, trigger string) (*time.Time, error) {
	return newestScheduledForQ(ctx, tx.tx, job, target, trigger)
}

func newestScheduledForQ(ctx context.Context, q querier, job, target, trigger string) (*time.Time, error) {
	var ns sql.NullString
	err := q.QueryRowContext(ctx, `SELECT MAX(scheduled_for) FROM runs WHERE job = ? AND target = ? AND "trigger" = ? AND `+notClockAhead,
		job, target, trigger).Scan(&ns)
	if err != nil {
		return nil, err
	}
	return parseOptDBTime("runs.scheduled_for", ns)
}

// QueuedFor returns all QUEUED or RUNNING rows for (job, target) ordered by id.
func (d *DB) QueuedFor(ctx context.Context, job, target string) ([]Run, error) {
	return queuedForQ(ctx, d.r, job, target)
}

// QueuedFor returns all QUEUED or RUNNING rows inside tx.
func (tx *Tx) QueuedFor(ctx context.Context, job, target string) ([]Run, error) {
	return queuedForQ(ctx, tx.tx, job, target)
}

func queuedForQ(ctx context.Context, q rowsQuerier, job, target string) ([]Run, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+runSelectCols+` FROM runs WHERE status IN ('QUEUED', 'RUNNING') AND +job = ? AND +target = ? ORDER BY id`, job, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

func inPlaceholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// Supersede marks QUEUED rows in ids as MISSED (superseded) and records superseded_by in detail_json.
func (tx *Tx) Supersede(ctx context.Context, ids []int64, byID int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	patch := fmt.Sprintf(`{"superseded_by":%d}`, byID)
	args := make([]any, 0, len(ids)+2)
	args = append(args, buildinfo.TS(tx.now()), patch)
	for _, id := range ids {
		args = append(args, id)
	}
	res, err := tx.tx.ExecContext(ctx, `
		UPDATE runs
		SET status = 'MISSED', status_reason = 'superseded', ended_at = ?, detail_json = json_patch(detail_json, ?)
		WHERE status = 'QUEUED' AND id IN (`+inPlaceholders(len(ids))+`)`, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeferQueued sets not_before of the QUEUED rows in ids (a run paused by the clock waits in the queue until its
// next clock check, ARCHITECTURE s3, s11). Rows no longer QUEUED are left alone. It returns the count changed.
func (tx *Tx) DeferQueued(ctx context.Context, ids []int64, notBefore time.Time) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, buildinfo.TS(notBefore))
	for _, id := range ids {
		args = append(args, id)
	}
	res, err := tx.tx.ExecContext(ctx, `UPDATE runs SET not_before = ? WHERE status = 'QUEUED' AND id IN (`+inPlaceholders(len(ids))+`)`, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteQueued deletes QUEUED rows in ids and returns the count deleted.
func (tx *Tx) DeleteQueued(ctx context.Context, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	res, err := tx.tx.ExecContext(ctx, `DELETE FROM runs WHERE status = 'QUEUED' AND id IN (`+inPlaceholders(len(ids))+`)`, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteQueuedRetries deletes all QUEUED retry rows for (job, target).
func (tx *Tx) DeleteQueuedRetries(ctx context.Context, job, target string) (int, error) {
	res, err := tx.tx.ExecContext(ctx, `
		DELETE FROM runs
		WHERE status IN ('QUEUED', 'RUNNING') AND status = 'QUEUED' AND job = ? AND target = ? AND "trigger" = 'retry'`,
		job, target)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// NextRunnable returns the oldest QUEUED row for jobs whose not_before is NULL or <= now.
func (d *DB) NextRunnable(ctx context.Context, jobs []string, now time.Time) (*Run, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(jobs)+1)
	args = append(args, buildinfo.TS(now))
	for _, j := range jobs {
		args = append(args, j)
	}
	row := d.r.QueryRowContext(ctx, `
		SELECT `+runSelectCols+`
		FROM runs
		WHERE status IN ('QUEUED', 'RUNNING')
		  AND status = 'QUEUED'
		  AND (not_before IS NULL OR not_before <= ?)
		  AND job IN (`+inPlaceholders(len(jobs))+`)
		ORDER BY id LIMIT 1`, args...)
	r, err := scanRun(row)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// EarliestNotBefore returns the earliest non-null not_before among QUEUED rows of jobs.
func (d *DB) EarliestNotBefore(ctx context.Context, jobs []string) (*time.Time, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	args := make([]any, len(jobs))
	for i, j := range jobs {
		args[i] = j
	}
	var ns sql.NullString
	err := d.r.QueryRowContext(ctx, `
		SELECT MIN(not_before) FROM runs
		WHERE status IN ('QUEUED', 'RUNNING') AND status = 'QUEUED' AND not_before IS NOT NULL
		  AND job IN (`+inPlaceholders(len(jobs))+`)`, args...).Scan(&ns)
	if err != nil {
		return nil, err
	}
	return parseOptDBTime("runs.not_before", ns)
}

// SetShutdownDetail records shutdown metadata in detail_json on any run status.
func (tx *Tx) SetShutdownDetail(ctx context.Context, id int64, shutdownJSON string) error {
	patch := `{"shutdown":` + shutdownJSON + `}`
	res, err := tx.tx.ExecContext(ctx, `UPDATE runs SET detail_json = json_patch(detail_json, ?) WHERE id = ?`, patch, id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// SetDecisionID sets decision_id on any run status.
func (tx *Tx) SetDecisionID(ctx context.Context, id, decisionID int64) error {
	res, err := tx.tx.ExecContext(ctx, `UPDATE runs SET decision_id = ? WHERE id = ?`, decisionID, id)
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// AbandonRunning marks all RUNNING rows as ABANDONED with reason and endedAt, returning the affected rows.
func (tx *Tx) AbandonRunning(ctx context.Context, reason string, endedAt time.Time) ([]Run, error) {
	return tx.AbandonRunningBy(ctx, func(Run) string { return reason }, endedAt)
}

// AbandonRunningBy is AbandonRunning with the reason chosen per row, from the row as it was RUNNING (P219: a run
// cut by an earlier boot is closed "reboot", which CountAbandoned does not count).
func (tx *Tx) AbandonRunningBy(ctx context.Context, reasonFor func(Run) string, endedAt time.Time) ([]Run, error) {
	rows, err := tx.tx.QueryContext(ctx, `SELECT `+runSelectCols+` FROM runs WHERE status IN ('QUEUED', 'RUNNING') AND status = 'RUNNING' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	running, err := scanRuns(rows)
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	if len(running) == 0 {
		return nil, nil
	}
	endedStr := buildinfo.TS(endedAt)
	for i := range running {
		reason := reasonFor(running[i])
		if _, err := tx.tx.ExecContext(ctx, `
			UPDATE runs SET status = 'ABANDONED', status_reason = ?, ended_at = ?
			WHERE id = ? AND status = 'RUNNING'`, reason, endedStr, running[i].ID); err != nil {
			return nil, err
		}
		running[i].Status = string(status.Abandoned)
		rCopy := reason
		running[i].StatusReason = &rCopy
		tCopy := endedAt
		running[i].EndedAt = &tCopy
	}
	return running, nil
}

// UnresolvedAbandoned returns ABANDONED rows with no later row for the same (job, target, scheduled_for, fy).
func (d *DB) UnresolvedAbandoned(ctx context.Context) ([]Run, error) {
	return unresolvedAbandonedQ(ctx, d.r)
}

// UnresolvedAbandoned returns ABANDONED rows inside tx.
func (tx *Tx) UnresolvedAbandoned(ctx context.Context) ([]Run, error) {
	return unresolvedAbandonedQ(ctx, tx.tx)
}

func unresolvedAbandonedQ(ctx context.Context, q rowsQuerier) ([]Run, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT `+runSelectCols+`
		FROM runs r
		WHERE r.status = 'ABANDONED'
		  AND NOT EXISTS (
		    SELECT 1 FROM runs r2
		    WHERE r2.job = r.job AND r2.target = r.target AND r2.scheduled_for = r.scheduled_for AND r2.fy = r.fy AND r2.id > r.id
		  )
		ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// CountAbandoned counts ABANDONED rows with reason "crash" (not "stop", "upgrade" or "reboot") for (job, target, scheduledFor, fy).
func (d *DB) CountAbandoned(ctx context.Context, job, target string, scheduledFor time.Time, fy string) (int, error) {
	return countAbandonedQ(ctx, d.r, job, target, scheduledFor, fy)
}

// CountAbandoned counts ABANDONED crash rows inside tx.
func (tx *Tx) CountAbandoned(ctx context.Context, job, target string, scheduledFor time.Time, fy string) (int, error) {
	return countAbandonedQ(ctx, tx.tx, job, target, scheduledFor, fy)
}

func countAbandonedQ(ctx context.Context, q querier, job, target string, scheduledFor time.Time, fy string) (int, error) {
	var cnt int
	err := q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM runs
		WHERE job = ? AND target = ? AND scheduled_for = ? AND fy = ? AND status = 'ABANDONED' AND status_reason = 'crash'`,
		job, target, buildinfo.TS(scheduledFor), fy).Scan(&cnt)
	return cnt, err
}

// CountAbandonedCuts counts ABANDONED rows with reason "crash" or "reboot" for (job, target, scheduledFor, fy):
// every cut of the pass by the service dying or Windows restarting (P226 d).
func (tx *Tx) CountAbandonedCuts(ctx context.Context, job, target string, scheduledFor time.Time, fy string) (int, error) {
	var cnt int
	err := tx.tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM runs
		WHERE job = ? AND target = ? AND scheduled_for = ? AND fy = ? AND status = 'ABANDONED' AND status_reason IN ('crash', 'reboot')`,
		job, target, buildinfo.TS(scheduledFor), fy).Scan(&cnt)
	return cnt, err
}

// RowsForOccurrence returns all rows of an occurrence ordered by id.
func (d *DB) RowsForOccurrence(ctx context.Context, job, target string, scheduledFor time.Time) ([]Run, error) {
	return rowsForOccurrenceQ(ctx, d.r, job, target, scheduledFor)
}

// RowsForOccurrence returns all rows of an occurrence inside tx.
func (tx *Tx) RowsForOccurrence(ctx context.Context, job, target string, scheduledFor time.Time) ([]Run, error) {
	return rowsForOccurrenceQ(ctx, tx.tx, job, target, scheduledFor)
}

func rowsForOccurrenceQ(ctx context.Context, q rowsQuerier, job, target string, scheduledFor time.Time) ([]Run, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs WHERE job = ? AND target = ? AND scheduled_for = ? ORDER BY id`,
		job, target, buildinfo.TS(scheduledFor))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

func goodStatusInSQL() (string, []any) {
	good := status.GoodStatuses()
	args := make([]any, len(good))
	for i, s := range good {
		args[i] = string(s)
	}
	return inPlaceholders(len(good)), args
}

// LastSuccessForFY returns the newest SUCCESS backup row for (target, fy), or nil. Only a SUCCESS pass may
// retire a financial year (status.RetiresYear, R5); a newer SKIPPED_FILES row does not hide it.
func (d *DB) LastSuccessForFY(ctx context.Context, target, fy string) (*Run, error) {
	return lastSuccessForFYQ(ctx, d.r, target, fy)
}

// LastSuccessForFY returns the newest SUCCESS backup row inside tx.
func (tx *Tx) LastSuccessForFY(ctx context.Context, target, fy string) (*Run, error) {
	return lastSuccessForFYQ(ctx, tx.tx, target, fy)
}

func lastSuccessForFYQ(ctx context.Context, q querier, target, fy string) (*Run, error) {
	row := q.QueryRowContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ? AND fy = ? AND status = ?
		ORDER BY started_at DESC, id DESC LIMIT 1`, target, fy, string(status.Success))
	r, err := scanRun(row)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LastGoodForFY returns the newest good backup row for (target, fy), or nil.
func (d *DB) LastGoodForFY(ctx context.Context, target, fy string) (*Run, error) {
	return lastGoodForFYQ(ctx, d.r, target, fy)
}

// LastGoodForFY returns the newest good backup row inside tx.
func (tx *Tx) LastGoodForFY(ctx context.Context, target, fy string) (*Run, error) {
	return lastGoodForFYQ(ctx, tx.tx, target, fy)
}

func lastGoodForFYQ(ctx context.Context, q querier, target, fy string) (*Run, error) {
	ph, args := goodStatusInSQL()
	qArgs := append([]any{target, fy}, args...)
	row := q.QueryRowContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ? AND fy = ? AND status IN (`+ph+`)
		ORDER BY started_at DESC, id DESC LIMIT 1`, qArgs...)
	r, err := scanRun(row)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LastGoodForTarget returns the newest good backup row for target across all FYs, or nil.
func (d *DB) LastGoodForTarget(ctx context.Context, target string) (*Run, error) {
	ph, args := goodStatusInSQL()
	qArgs := append([]any{target}, args...)
	row := d.r.QueryRowContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ? AND status IN (`+ph+`)
		ORDER BY started_at DESC, id DESC LIMIT 1`, qArgs...)
	r, err := scanRun(row)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LastGoodForTargetBefore is LastGoodForTarget limited to the rows scheduled before before: the "last good backup"
// of a report period is bounded by the period's end (UI-M1), with the same scheduled_for rule as RowsInPeriod.
func (d *DB) LastGoodForTargetBefore(ctx context.Context, target string, before time.Time) (*Run, error) {
	ph, args := goodStatusInSQL()
	qArgs := append([]any{target, buildinfo.TS(before)}, args...)
	row := d.r.QueryRowContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ? AND scheduled_for < ? AND status IN (`+ph+`)
		ORDER BY started_at DESC, id DESC LIMIT 1`, qArgs...)
	r, err := scanRun(row)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LastGoodForFYBefore is LastGoodForFY limited to the rows scheduled before before (a report period's end, UI-M1).
func (d *DB) LastGoodForFYBefore(ctx context.Context, target, fy string, before time.Time) (*Run, error) {
	ph, args := goodStatusInSQL()
	qArgs := append([]any{target, fy, buildinfo.TS(before)}, args...)
	row := d.r.QueryRowContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = 'backup' AND target = ? AND fy = ? AND scheduled_for < ? AND status IN (`+ph+`)
		ORDER BY started_at DESC, id DESC LIMIT 1`, qArgs...)
	r, err := scanRun(row)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// HasGoodSince reports whether a good backup row for target exists with started_at >= since.
func (d *DB) HasGoodSince(ctx context.Context, target string, since time.Time) (bool, error) {
	return hasGoodSinceQ(ctx, d.r, target, since)
}

// HasGoodSince is the in-transaction form of DB.HasGoodSince; it sees the rows the tx has written.
func (tx *Tx) HasGoodSince(ctx context.Context, target string, since time.Time) (bool, error) {
	return hasGoodSinceQ(ctx, tx.tx, target, since)
}

func hasGoodSinceQ(ctx context.Context, q querier, target string, since time.Time) (bool, error) {
	ph, args := goodStatusInSQL()
	qArgs := append([]any{target, buildinfo.TS(since)}, args...)
	var exists int
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM runs WHERE job = 'backup' AND target = ? AND started_at >= ? AND status IN (`+ph+`))`,
		qArgs...).Scan(&exists)
	return exists == 1, err
}

// Running returns all rows currently in RUNNING status.
func (d *DB) Running(ctx context.Context) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `SELECT `+runSelectCols+` FROM runs WHERE status IN ('QUEUED', 'RUNNING') AND status = 'RUNNING' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// HeavyBusy reports whether a heavy job occupies the store (02 s6.8): a RUNNING row of a job in heavyJobs,
// or a QUEUED row of such a job whose occurrence (job, target, scheduled_for) has a row that is not QUEUED.
// The second result is the latest deadline_at of the busy occurrences, nil when none is set.
func (d *DB) HeavyBusy(ctx context.Context, heavyJobs []string) (bool, *time.Time, error) {
	if len(heavyJobs) == 0 {
		return false, nil, nil
	}
	args := make([]any, len(heavyJobs))
	for i, j := range heavyJobs {
		args[i] = j
	}
	busyOcc := `SELECT DISTINCT r.job, r.target, r.scheduled_for FROM runs r
		WHERE r.job IN (` + inPlaceholders(len(heavyJobs)) + `) AND (r.status = 'RUNNING' OR (r.status = 'QUEUED' AND EXISTS (
			SELECT 1 FROM runs s WHERE s.job = r.job AND s.target = r.target AND s.scheduled_for = r.scheduled_for AND s.status <> 'QUEUED')))`
	var busy int
	if err := d.r.QueryRowContext(ctx, `SELECT EXISTS(`+busyOcc+`)`, args...).Scan(&busy); err != nil {
		return false, nil, err
	}
	if busy == 0 {
		return false, nil, nil
	}
	rows, err := d.r.QueryContext(ctx, `SELECT r.deadline_at FROM runs r
		JOIN (`+busyOcc+`) b ON r.job = b.job AND r.target = b.target AND r.scheduled_for = b.scheduled_for`, args...)
	if err != nil {
		return false, nil, err
	}
	defer rows.Close()
	var until *time.Time
	for rows.Next() {
		var ns sql.NullString
		if err := rows.Scan(&ns); err != nil {
			return false, nil, err
		}
		t, err := parseOptDBTime("runs.deadline_at", ns)
		if err != nil {
			return false, nil, err
		}
		if t != nil && (until == nil || t.After(*until)) {
			until = t
		}
	}
	if err := rows.Err(); err != nil {
		return false, nil, err
	}
	return true, until, nil
}

// OccurrenceGood reports whether the occurrence (job, target, scheduledFor) is good (02 s3.4, R3 D): per fy
// the newest row (highest id) decides; RETIRED newest rows are skipped; at least one fy must be considered
// and every other newest row must be a good status. A QUEUED or RUNNING newest row is not good.
func (d *DB) OccurrenceGood(ctx context.Context, job, target string, scheduledFor time.Time) (bool, error) {
	return occurrenceGoodQ(ctx, d.r, job, target, scheduledFor)
}

// OccurrenceGood is the in-transaction form of DB.OccurrenceGood; it sees the rows the tx has written.
func (tx *Tx) OccurrenceGood(ctx context.Context, job, target string, scheduledFor time.Time) (bool, error) {
	return occurrenceGoodQ(ctx, tx.tx, job, target, scheduledFor)
}

func occurrenceGoodQ(ctx context.Context, q rowsQuerier, job, target string, scheduledFor time.Time) (bool, error) {
	rows, err := rowsForOccurrenceQ(ctx, q, job, target, scheduledFor)
	if err != nil {
		return false, err
	}
	newest := make(map[string]Run)
	for _, r := range rows { // ordered by id, so the last row of each fy is the newest
		newest[r.FY] = r
	}
	if len(newest) == 0 {
		return false, nil
	}
	for _, r := range newest {
		if r.Status == string(status.Retired) {
			continue
		}
		if !status.IsGood(job, status.Status(r.Status)) {
			return false, nil
		}
	}
	return true, nil
}

// OpenOccurrenceExists reports whether any QUEUED or RUNNING row exists for (job, target).
func (d *DB) OpenOccurrenceExists(ctx context.Context, job, target string) (bool, error) {
	var exists int
	err := d.r.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE status IN ('QUEUED', 'RUNNING') AND job = ? AND target = ?)`,
		job, target).Scan(&exists)
	return exists == 1, err
}

// ListRuns returns runs newest-first matching f.
func (d *DB) ListRuns(ctx context.Context, f RunFilter) ([]Run, error) {
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	var conds []string
	var args []any
	if f.Job != nil {
		conds = append(conds, "job = ?")
		args = append(args, *f.Job)
	}
	if f.Target != nil {
		conds = append(conds, "target = ?")
		args = append(args, *f.Target)
	}
	if f.BeforeID > 0 {
		conds = append(conds, "id < ?")
		args = append(args, f.BeforeID)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	rows, err := d.r.QueryContext(ctx, `SELECT `+runSelectCols+` FROM runs `+where+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// BackupRowsNewestFirst returns the backup rows of (target, fy) whose status is not QUEUED, RUNNING, MISSED or
// RETIRED (02 s3.3, R,T), newest id first. ABANDONED rows are included. limit <= 0 returns every matching row:
// SQLite LIMIT 0 would return nothing, so the LIMIT clause is left out in that case.
func (d *DB) BackupRowsNewestFirst(ctx context.Context, target, fy string, limit int) ([]Run, error) {
	return backupRowsNewestFirstQ(ctx, d.r, target, fy, limit)
}

// BackupRowsNewestFirst is the in-transaction form of DB.BackupRowsNewestFirst.
func (tx *Tx) BackupRowsNewestFirst(ctx context.Context, target, fy string, limit int) ([]Run, error) {
	return backupRowsNewestFirstQ(ctx, tx.tx, target, fy, limit)
}

func backupRowsNewestFirstQ(ctx context.Context, q rowsQuerier, target, fy string, limit int) ([]Run, error) {
	query := `SELECT ` + runSelectCols + ` FROM runs
		WHERE job = 'backup' AND target = ? AND fy = ?
		  AND status NOT IN ('QUEUED', 'RUNNING', 'MISSED', 'RETIRED')
		ORDER BY id DESC`
	args := []any{target, fy}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// RowsInPeriod returns the rows of (job, target) with from <= scheduled_for < to (half-open, 02 s3.3, R),
// ordered by scheduled_for, id. Rows of every status are returned. Timestamps are written with buildinfo.TS,
// so the text comparison is the time order.
func (d *DB) RowsInPeriod(ctx context.Context, job, target string, from, to time.Time) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = ? AND target = ? AND scheduled_for >= ? AND scheduled_for < ?
		ORDER BY scheduled_for, id`,
		job, target, buildinfo.TS(from), buildinfo.TS(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// GapRowsReaching returns the MISSED gap rows (status_reason 'gap') of (job, target) dated before from whose
// nights may reach from or later: a gap row is dated at its first missed night and written (ended_at) when the
// occurrence after its last missed night is queued, so a gap written before from has no night at or after from.
// Ordered by scheduled_for, id.
func (d *DB) GapRowsReaching(ctx context.Context, job, target string, from time.Time) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = ? AND target = ? AND status = 'MISSED' AND status_reason = 'gap'
			AND scheduled_for < ? AND ended_at > ?
		ORDER BY scheduled_for, id`,
		job, target, buildinfo.TS(from), buildinfo.TS(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// MaxStartedAt returns the newest started_at over all runs whose id is not excludeRunID (0 excludes
// nothing), or nil when no run has started (spec 02 s3.3; clockcheck s3.1). The caller passes its own
// runs.id so that its own start does not count as history. started_at is IST RFC3339 text, so the
// string MAX is the time order (all values carry the same +05:30 offset).
func (d *DB) MaxStartedAt(ctx context.Context, excludeRunID int64) (*time.Time, error) {
	var s sql.NullString
	err := d.r.QueryRowContext(ctx, `
		SELECT MAX(started_at) FROM runs
		WHERE id <> ? AND started_at IS NOT NULL AND started_at <> ''`, excludeRunID).Scan(&s)
	if err != nil {
		return nil, err
	}
	return parseOptDBTime("started_at", s)
}

// ExplainPlansForTest returns EXPLAIN QUERY PLAN details for index-verification tests (STO-031).
func (d *DB) ExplainPlansForTest(ctx context.Context) (map[string]string, error) {
	queries := map[string]string{
		"NextRunnable": `EXPLAIN QUERY PLAN SELECT id FROM runs WHERE status IN ('QUEUED','RUNNING') AND status='QUEUED' AND (not_before IS NULL OR not_before <= '2027-04-01T00:00:00+05:30') AND job IN ('backup') ORDER BY id LIMIT 1`,
		"QueuedFor":    `EXPLAIN QUERY PLAN SELECT id FROM runs WHERE status IN ('QUEUED','RUNNING') AND +job='backup' AND +target='cloud' ORDER BY id`,
		"Running":      `EXPLAIN QUERY PLAN SELECT id FROM runs WHERE status IN ('QUEUED','RUNNING') AND status='RUNNING'`,
		"HasRowsFor":   `EXPLAIN QUERY PLAN SELECT EXISTS(SELECT 1 FROM runs WHERE job='backup' AND target='cloud' AND scheduled_for='2027-04-01T18:00:00+05:30' AND ` + notClockAhead + `)`,
	}
	out := make(map[string]string, len(queries))
	for name, q := range queries {
		rows, err := d.r.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		var sb strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				_ = rows.Close()
				return nil, err
			}
			sb.WriteString(detail)
			sb.WriteByte('\n')
		}
		_ = rows.Close()
		out[name] = sb.String()
	}
	return out, nil
}

// NewestWithStatus returns the newest run of (job, target) with status st, or nil. fy "" matches any FY.
func (d *DB) NewestWithStatus(ctx context.Context, job, target, fy, st string) (*Run, error) {
	return newestWithStatusQ(ctx, d.r, job, target, fy, st)
}

// NewestWithStatus is the in-transaction form of DB.NewestWithStatus.
func (tx *Tx) NewestWithStatus(ctx context.Context, job, target, fy, st string) (*Run, error) {
	return newestWithStatusQ(ctx, tx.tx, job, target, fy, st)
}

func newestWithStatusQ(ctx context.Context, q rowsQuerier, job, target, fy, st string) (*Run, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = ? AND target = ? AND (? = '' OR fy = ?) AND status = ?
		ORDER BY id DESC LIMIT 1`, job, target, fy, fy, st)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list, err := scanRuns(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// NewestTerminal returns the newest terminal run of (job, target), or nil. fy "" matches any FY.
func (d *DB) NewestTerminal(ctx context.Context, job, target, fy string) (*Run, error) {
	return newestTerminalQ(ctx, d.r, job, target, fy)
}

// NewestTerminal is the in-transaction form of DB.NewestTerminal.
func (tx *Tx) NewestTerminal(ctx context.Context, job, target, fy string) (*Run, error) {
	return newestTerminalQ(ctx, tx.tx, job, target, fy)
}

func newestTerminalQ(ctx context.Context, q rowsQuerier, job, target, fy string) (*Run, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs
		WHERE job = ? AND target = ? AND (? = '' OR fy = ?)
		ORDER BY id DESC`, job, target, fy, fy)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list, err := scanRuns(rows)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if status.IsTerminal(status.Status(list[i].Status)) {
			return &list[i], nil
		}
	}
	return nil, nil
}

// UnalertedFailures returns the FAILED and BLOCKED rows that ended at or after since, have no later row of the
// same (job, target, fy) and have no incident of their own, oldest first (#57). A row's own incident is one
// (open or closed) that names the row (incidents.last_run_id) with the row's fault code, or fallbackCode when the
// row has none (notify raises AAM-SYS-13 then); another incident naming the row (for example AAM-FY-04, raised
// before the run end) does not count. These are the rows whose end may never have reached notify: the process
// stopped between the commit and OnRunEnd, or OnRunEnd failed. A row with a later row is left to that row.
// notify filters the rest (the notified flag, the settle time).
func (d *DB) UnalertedFailures(ctx context.Context, since time.Time, fallbackCode string) ([]Run, error) {
	rows, err := d.r.QueryContext(ctx, `
		SELECT `+runSelectCols+` FROM runs r
		WHERE r.status IN ('FAILED', 'BLOCKED') AND r.ended_at IS NOT NULL AND r.ended_at >= ?
		  AND NOT EXISTS (SELECT 1 FROM runs r2 WHERE r2.job = r.job AND r2.target = r.target AND r2.fy = r.fy AND r2.id > r.id)
		  AND NOT EXISTS (SELECT 1 FROM incidents i WHERE i.last_run_id = r.id
		                  AND i.fault_code = COALESCE(NULLIF(r.fault_code, ''), ?))
		ORDER BY r.id`, buildinfo.TS(since), fallbackCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(rows)
}

// MarkRunNotified merges {"notified":true} into the detail_json of a finished FAILED or BLOCKED row: notify
// handled its end (#57). MergeDetail is for running rows only; this is the one write to a finished row's
// detail. A row in another status, or with a detail that is not JSON, is left as it is (no error).
func (d *DB) MarkRunNotified(ctx context.Context, id int64) error {
	return d.Write(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, `
			UPDATE runs SET detail_json = json_patch(detail_json, '{"notified":true}')
			WHERE id = ? AND status IN ('FAILED', 'BLOCKED') AND json_valid(detail_json)`, id)
		return err
	})
}
