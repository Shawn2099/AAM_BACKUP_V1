// Package audit is the weekly_audit job driver for one target occurrence (spec 13 s3.2, s6.4, s6.6).
//
// weekly_audit is no longer scheduled: the weekly full check runs inside the backup on check nights (P118,
// P120). This driver is the on-demand "Verify now". It reads the source from one fresh snapshot per occurrence
// (Deps.Snapshots, P118), never from the live drive while a snapshot can be made.
//
// The driver runs the audit rows of one occurrence in id order: head check, start, prepare, the
// first-upload guard, the one-way rule, rclone check --combined, verdict, the retired-FY watch on the
// last row, and Finish. Row writes go through RowWriter (implemented by core/runner); the audit never
// writes runs rows itself. Verdicts come from verify.DecideAudit, the one-way rule from guard.AuditOneWay.
//
// core/audit is L3 (order 3): it may import notify, but not core/runner.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/snap"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/source"
	"aam/internal/store"
)

// BudgetMinRemaining is the least budget a row may still have (spec 07 s6.4, PROPOSED-ADD). Less time
// than this left before deadline_at means MISSED/budget. The runner uses the same value.
const BudgetMinRemaining = 60 * time.Second

// stepLimitCheck caps the check of a row that has no deadline (runner StepLimitCheck, spec 07 s6.4).
const stepLimitCheck = 30 * time.Minute

// Row statuses the driver writes (spec 13 s5). Verdict statuses come from verify.DecideAudit.
const (
	statusFailed     = "FAILED"
	statusMissed     = "MISSED"
	statusVerified   = "VERIFIED"
	statusPending    = "PENDING_BACKUP"
	statusSuccess    = "SUCCESS" // with reason nothing_to_compare: a clean check that compared no file (R4)
	statusIncomplete = "AUDIT_INCOMPLETE"
)

// fyReadmeName is the note the program writes into a new year folder of the source (source.fyReadmeName).
const fyReadmeName = "README_FY.txt"

// verdictFirstUpload is detail.audit.verdict of a row skipped by the first-upload guard (P-3).
const verdictFirstUpload = "first_upload"

// localPrepareFaults end the row FAILED when the prepare fails (spec 13 s6.4 step 2b). Any other
// prepare fault is a Target.Prepare fault and ends the row AUDIT_INCOMPLETE.
// AAM-CLK-03 stays for a prepare that names it without a clock record; with a record the clock gate decides first.
var localPrepareFaults = map[string]bool{
	faults.CodeCLK03:  true,
	faults.CodeTOOL01: true,
	faults.CodeTOOL03: true,
	faults.CodeSYS05:  true,
	faults.CodeSYS13:  true,
}

// ---------------------------------------------------------------------------
// Public types (spec 13 s3.2, s3.3)
// ---------------------------------------------------------------------------

// RowWriter is implemented by core/runner (spec 07). The audit never writes runs rows itself.
type RowWriter interface {
	HeadCheck(ctx context.Context, row store.Run) (ok bool, err error)
	Start(ctx context.Context, row store.Run) (store.Run, error)
	Prepare(ctx context.Context, row store.Run, t target.Target) (PrepareOutcome, error)
	SetPhase(ctx context.Context, id int64, phase string) error
	Finish(ctx context.Context, row store.Run, o Outcome) error
	Abandon(ctx context.Context, row store.Run) error
	FinishTarget(ctx context.Context, t target.Target, rows []store.Run, shutdownAllowed bool) error
}

// PrepareOutcome is the result of the runner prepare (spec 07 s6.5) as the audit sees it.
type PrepareOutcome struct {
	OK               bool
	Status           string
	Fault            string
	FYActionsAllowed bool
	Stopped          bool
	Clock            json.RawMessage
}

// Outcome is the terminal write of one audit row.
type Outcome struct {
	Status string
	Reason string
	Fault  string
	Detail map[string]any
}

// Store is the read side the audit uses (*store.DB satisfies it).
type Store interface {
	BackupRowsNewestFirst(ctx context.Context, target, fy string, limit int) ([]store.Run, error)
	LastGoodForFY(ctx context.Context, target, fy string) (*store.Run, error)
	SettingsWithPrefix(ctx context.Context, prefix string) (map[string]string, error)
	GetTime(ctx context.Context, key string) (*time.Time, error)
	HasGoodSince(ctx context.Context, target string, since time.Time) (bool, error)
	// YearDestName is the destination folder name remembered for a year (P117) and whether a copy of it started.
	YearDestName(ctx context.Context, target, fyName string) (string, bool, error)
	// YearBackedUpAnywhere reports a year backed up to any destination (P78).
	YearBackedUpAnywhere(ctx context.Context, fyName string) (bool, error)
}

// Notifier is the notify surface the audit uses (*notify.Notifier satisfies it).
type Notifier interface {
	Raise(ctx context.Context, ev notify.Event) error
	AuditEnd(ctx context.Context, target string, allOK bool, lastRunID int64) error
}

// SourceFS is the source-side stat surface (spec 09 s3.2). verify.TimeInfo is used because the audit
// is the only consumer and verify is L0.
type SourceFS interface {
	SourceTimes(root string, rel []string) map[string]verify.TimeInfo
	AncestorTimes(root string, rel []string) map[string]verify.TimeInfo
	DestTimes(root string, rel []string) map[string]verify.TimeInfo
	NewestTime(ctx context.Context, folder string, ignore []string) (verify.TimeInfo, error)
}

// Snapshotter makes the source snapshot of an occurrence (*snap.Manager satisfies it). The lease is released
// when the occurrence ends; leftovers after a crash are deleted by the ledger cleanup (P67, P151).
type Snapshotter interface {
	AcquireForRun(ctx context.Context, sourcePath string, runID int64) (*snap.Lease, error)
}

// Deps holds the audit job dependencies (spec 13 s3.2).
type Deps struct {
	Store   Store
	Tool    rclone.Tool
	Targets map[string]target.Target
	Notify  Notifier
	Source  SourceFS
	Config  func() *config.Config
	Now     func() time.Time
	Log     *slog.Logger
	// Snapshots makes one source snapshot per occurrence (P118). Nil reads the drive itself.
	Snapshots Snapshotter
	// OddNames lists the source names under root that the nightly pass skips as bad names (P159, #61, #62): names
	// ending in a dot or a space or holding a lone surrogate, and on a NAS (nas true) a file with a bare device name
	// such as NUL. The weekly check skips them with the same exclude list as the nightly rerun (P184); a device name
	// only when the newest backup pass reported it skipped (P273). Nil skips nothing.
	OddNames func(ctx context.Context, root string, nas bool) ([]rclone.SkipCandidate, error)
}

// occSnap is the snapshot of one occurrence, made at the first row that reaches the check.
type occSnap struct {
	lease *snap.Lease
	facts map[string]any
}

// release deletes the occurrence's snapshot, with a context that survives a stop.
func (j *Job) release(ctx context.Context, s *occSnap) {
	if s.lease == nil || s.lease.FromDrive {
		return
	}
	if err := s.lease.Release(context.WithoutCancel(ctx)); err != nil {
		j.d.Log.Warn("audit snapshot release failed", "shadow_id", s.lease.Snapshot.ID, "err", err.Error())
	}
}

// acquire makes the occurrence's snapshot once. ok is false only for a ledger failure (no snapshot is made
// without a ledger row: the row fails, SYS-13); a stop is returned as ctx.Err. Any other failure reads the drive
// and says so in the detail (without_snapshot), as the backup run does.
func (j *Job) acquire(ctx context.Context, s *occSnap, src string, runID int64) (ok bool, err error) {
	if s.lease != nil {
		return true, nil
	}
	if j.d.Snapshots == nil {
		s.lease = &snap.Lease{Source: src, ReadPath: src, FromDrive: true}
		s.facts = map[string]any{"read_path": src, "from_drive": true, "reason": "snapshots_not_configured"}
		return true, nil
	}
	l, aerr := j.d.Snapshots.AcquireForRun(ctx, src, runID)
	switch {
	case aerr == nil:
		s.lease = l
		s.facts = map[string]any{"read_path": l.ReadPath, "from_drive": l.FromDrive}
		if !l.FromDrive {
			s.facts["id"] = l.Snapshot.ID
		}
		if l.CannotSnapshot != "" {
			s.facts["cannot_snapshot"] = string(l.CannotSnapshot)
		}
		if l.CreateErr != nil {
			s.facts["create_error"] = l.CreateErr.Error()
		}
		return true, nil
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.Is(aerr, snap.ErrLedger):
		j.d.Log.Error("audit snapshot ledger failed", "run_id", runID, "err", aerr.Error())
		return false, nil
	}
	j.d.Log.Warn("source volume not found; audit reads the drive", "run_id", runID, "err", aerr.Error())
	s.lease = &snap.Lease{Source: src, ReadPath: src, FromDrive: true}
	s.facts = map[string]any{"read_path": src, "from_drive": true, "reason": "source_volume_not_found"}
	return true, nil
}

// Job is the weekly_audit driver for one target occurrence.
type Job struct {
	d Deps
}

// New builds the audit job (spec 13 s3.2).
func New(d Deps) *Job {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Job{d: d}
}

// Run processes the audit rows of one target occurrence in id order (spec 13 s6.4). A stop (ctx
// cancelled) abandons the row being checked, leaves later rows QUEUED and writes no Finish,
// FinishTarget or AuditEnd. Errors from the row writer abort the run. Errors from notify and the
// retired-FY watch do not stop the occurrence; they are returned joined after it completes.
func (j *Job) Run(ctx context.Context, rows []store.Run, rw RowWriter) error {
	if len(rows) == 0 {
		return nil
	}
	ordered := append([]store.Run(nil), rows...)
	sort.SliceStable(ordered, func(a, b int) bool { return ordered[a].ID < ordered[b].ID })

	tname := ordered[0].Target
	t, ok := j.d.Targets[tname]
	if !ok {
		return fmt.Errorf("audit: no target %q", tname)
	}
	for _, r := range ordered {
		if r.Target != tname {
			return fmt.Errorf("audit: rows of one occurrence name targets %q and %q", tname, r.Target)
		}
	}
	cfg := j.d.Config()

	var errs []error
	allOK := true
	stopped := false
	occ := &occSnap{}
	defer j.release(ctx, occ)
	for i, r := range ordered {
		if ctx.Err() != nil {
			stopped = true
			break
		}
		last := i == len(ordered)-1
		st, stop, err := j.runRow(ctx, rw, t, cfg, r, last, occ, &errs)
		if err != nil {
			return err
		}
		if stop {
			stopped = true
			break
		}
		if st != statusVerified && st != statusPending && st != statusSuccess {
			allOK = false
		}
	}
	if stopped {
		return errors.Join(errs...)
	}

	lastID := ordered[len(ordered)-1].ID
	if err := j.d.Notify.AuditEnd(ctx, tname, allOK, lastID); err != nil {
		errs = append(errs, fmt.Errorf("audit end: %w", err))
	}
	if err := rw.FinishTarget(ctx, t, ordered, true); err != nil {
		return fmt.Errorf("finish target: %w", err)
	}
	return errors.Join(errs...)
}

// runRow drives one audit row. It returns the row's terminal status, stop=true when the row was
// stopped (the caller ends the occurrence), and an error only when the row writer fails. Notify and
// watch errors are appended to errs.
func (j *Job) runRow(ctx context.Context, rw RowWriter, t target.Target, cfg *config.Config, row store.Run, last bool, occ *occSnap, errs *[]error) (st string, stop bool, err error) {
	// Step a: head check. The runner writes MISSED/budget itself when it refuses.
	ok, err := rw.HeadCheck(ctx, row)
	if err != nil {
		return "", false, fmt.Errorf("head check row %d: %w", row.ID, err)
	}
	if !ok {
		return statusMissed, false, nil
	}

	// Step b: start and prepare (Target.Prepare once per row).
	row, err = rw.Start(ctx, row)
	if err != nil {
		return "", false, fmt.Errorf("start row %d: %w", row.ID, err)
	}
	// A stop after the row started ends it ABANDONED on every path, also when a store write or a prepare
	// step failed only because the stop cancelled the context (F-1: the row stayed RUNNING until the next
	// service start). Paths that already abandoned return stop=true and are not repeated.
	defer func() {
		if err != nil && !stop && ctx.Err() != nil {
			st, stop, err = "", true, j.abandon(ctx, rw, row)
		}
	}()
	po, err := rw.Prepare(ctx, row, t)
	if err != nil {
		if ctx.Err() != nil {
			return "", true, j.abandon(ctx, rw, row)
		}
		return "", false, fmt.Errorf("prepare row %d: %w", row.ID, err)
	}
	if po.Stopped || ctx.Err() != nil {
		return "", true, j.abandon(ctx, rw, row)
	}
	base := map[string]any{}
	if len(po.Clock) > 0 {
		base["clock"] = po.Clock
	}
	// The clock gate, the backup run's own rule (guard.DecideClockGate): a check runs only on a confirmed clock.
	// It comes before every other prepare result, so a target fault after an unconfirmed check cannot hide the
	// clock as the reason.
	if gate, checked := auditClockGate(po.Clock); checked && !gate.Run {
		st, err := j.finish(ctx, rw, row, clockRefusal(gate, base))
		return st, false, err
	}
	if !po.OK {
		if localPrepareFaults[po.Fault] {
			st, err := j.finish(ctx, rw, row, Outcome{Status: statusFailed, Fault: po.Fault, Detail: base})
			return st, false, err
		}
		base["transport"] = map[string]any{"fault": po.Fault}
		st, err := j.finish(ctx, rw, row, Outcome{Status: statusIncomplete, Fault: faults.CodeAUD02, Detail: base})
		return st, false, err
	}

	// Step c: first-upload guard (P-3). During the first upload every file looks missing with an old time.
	first, err := j.firstUpload(ctx, row.Target)
	if err != nil {
		return "", false, fmt.Errorf("first-upload state row %d: %w", row.ID, err)
	}
	if first {
		base["audit"] = map[string]any{"verdict": verdictFirstUpload}
		st, err := j.finish(ctx, rw, row, Outcome{Status: statusIncomplete, Fault: faults.CodeAUD02, Detail: base})
		return st, false, err
	}

	// A new year folder holds only README_FY.txt and the backup rightly copies nothing (G1). The check still
	// runs (R4: no shortcut to VERIFIED), but without that note, which only the source has; it then compares
	// nothing and the verdict is "nothing to compare", not VERIFIED.
	prior, err := j.d.Store.LastGoodForFY(ctx, row.Target, row.FY)
	if err != nil {
		return "", false, fmt.Errorf("last backup row %d: %w", row.ID, err)
	}
	var extraExclude []rclone.SkipCandidate
	if prior != nil && prior.StatusReason != nil && *prior.StatusReason == "nothing_to_do" {
		extraExclude = []rclone.SkipCandidate{{Path: fyReadmeName, Kind: rclone.SkipFile}}
	}

	// Step d: one-way unless the newest transferred backup row is a healthy two-way SYNC (F13, R3 D).
	oneWay, err := j.oneWay(ctx, row)
	if err != nil {
		return "", false, fmt.Errorf("one-way basis row %d: %w", row.ID, err)
	}

	// The source is read from the occurrence's snapshot (P118), made once at the first row that gets here,
	// before the budget is measured so the time the snapshot takes counts against it.
	if ok, serr := j.acquire(ctx, occ, cfg.Source.Path, row.ID); serr != nil {
		return "", true, j.abandon(ctx, rw, row)
	} else if !ok {
		st, err := j.finish(ctx, rw, row, Outcome{Status: statusFailed, Fault: faults.CodeSYS13, Detail: base})
		return st, false, err
	}
	base["snapshot"] = occ.facts
	base["without_snapshot"] = occ.lease.FromDrive

	// Step e: budget, then the check. The budget check runs before the phase changes to check, so a
	// row that runs out of budget is never shown in the check phase.
	now := j.d.Now()
	limit := stepLimitCheck
	if row.DeadlineAt != nil {
		remaining := row.DeadlineAt.Sub(now)
		if remaining <= BudgetMinRemaining {
			st, err := j.finish(ctx, rw, row, Outcome{Status: statusMissed, Reason: "budget", Fault: faults.CodeRUN03, Detail: base})
			return st, false, err
		}
		limit = remaining
	}

	if err := rw.SetPhase(ctx, row.ID, "check"); err != nil {
		return "", false, fmt.Errorf("set phase row %d: %w", row.ID, err)
	}

	if row.RunDir == nil {
		return "", false, fmt.Errorf("audit row %d has no run dir after start", row.ID)
	}
	runDir := *row.RunDir
	kind := rclone.Kind(t.Kind())
	plan, perr := j.yearFolder(ctx, cfg, row, occ.lease.ReadPath)
	if perr != nil {
		if ctx.Err() != nil {
			return "", true, j.abandon(ctx, rw, row)
		}
		return "", false, fmt.Errorf("year folder row %d: %w", row.ID, perr)
	}
	if plan != nil && (len(plan.Several) > 1 || (plan.Missing && plan.BackedUp)) {
		// The backup of this year is stopped (P78, P192): there is no one folder to compare.
		code := faults.CodeFY05
		if len(plan.Several) > 1 {
			code = faults.CodeFY06
			base["year_folder"] = map[string]any{"several": plan.Several}
		} else {
			base["year_folder"] = map[string]any{"source": plan.Folder.Source, "missing": true}
		}
		st, err := j.finish(ctx, rw, row, Outcome{Status: statusFailed, Fault: code, Detail: base})
		return st, false, err
	}
	src := sourceRoot(cfg, occ.lease.ReadPath, row.FY, plan)
	pass := target.Pass{FY: row.FY}
	if plan != nil {
		pass.Folder = plan.Folder.Dest
	}
	remote := t.Remote(pass)
	excludeFile, excludeErr := j.writeOddExclude(ctx, row, src, runDir, kind == rclone.KindSMB, extraExclude)
	if excludeErr != nil {
		if ctx.Err() != nil {
			return "", true, j.abandon(ctx, rw, row)
		}
		base["odd_names_error"] = excludeErr.Error()
	}
	args, buildErr := rclone.BuildAudit(kind, src, remote, runDir, rclone.TreeOpts{WholeDrive: cfg.Source.Mode == "whole_drive"}, oneWay, excludeFile)
	if excludeErr != nil && buildErr == nil {
		// The skip list cannot be made: a check without it would fail on those names, so it does not run.
		buildErr = excludeErr
	}

	spawnErr := buildErr != nil
	var res rclone.Result
	if !spawnErr {
		tool := j.d.Tool
		var runErr error
		res, runErr = tool.Run(ctx, rclone.Request{
			Step:   "audit",
			Args:   args,
			Env:    t.Env(),
			RunDir: runDir,
			Limit:  limit, // no stall watch: rclone moves no counter while it hashes one large file (R1-2)
			Redact: t.RedactValues(),
		})
		if ctx.Err() != nil || res.Killed == "stop" {
			return "", true, j.abandon(ctx, rw, row)
		}
		spawnErr = runErr != nil || res.SpawnErr != nil
	} else if ctx.Err() != nil {
		return "", true, j.abandon(ctx, rw, row)
	}

	// Step f: parse diff.txt, transport fault, times and the reference row.
	entries, diffParsed := readDiff(filepath.Join(runDir, "diff.txt"))
	transportFault := rclone.TransportFault(kind, res.Summary.FinalAttemptErrors, res.StderrLines).Code

	var srcTimes, destTimes map[string]verify.TimeInfo
	if diffParsed {
		srcTimes, destTimes = j.entryTimes(src, remote, kind, entries)
	}

	ref, err := j.d.Store.LastGoodForFY(ctx, row.Target, row.FY)
	if err != nil {
		return "", false, fmt.Errorf("reference row row %d: %w", row.ID, err)
	}
	var refStart *time.Time
	if ref != nil && ref.StartedAt != nil {
		s := *ref.StartedAt
		refStart = &s
	}

	// Step g: verdict, then the post phase.
	v := verify.DecideAudit(verify.AuditInput{
		Exit:           res.Exit,
		Killed:         res.Killed,
		SpawnErr:       spawnErr,
		TransportFault: transportFault,
		DiffParsed:     diffParsed,
		Entries:        toVerifyEntries(entries),
		SourceTimes:    srcTimes,
		DestTimes:      destTimes,
		RefStart:       refStart,
		Now:            now,
		OneWay:         oneWay,
	})
	if err := rw.SetPhase(ctx, row.ID, "post"); err != nil {
		return "", false, fmt.Errorf("set phase row %d: %w", row.ID, err)
	}

	// Step h: retired-FY watch on the last row, when FY actions are allowed (not in whole_drive, s6.6).
	auditSec := map[string]any{
		"verdict":     v.Status,
		"differences": v.Differences,
		"pending":     v.Pending,
		"one_way":     oneWay,
	}
	if v.Note != "" {
		auditSec["note"] = v.Note
	}
	detail := base
	detail["exit_code"] = res.Exit
	// killed is the kill reason string of 03 s3.6, written only when the check was killed (as the runner does).
	if res.Killed != "" {
		detail["killed"] = res.Killed
	}
	if transportFault != "" {
		detail["transport"] = map[string]any{"fault": transportFault}
	}
	detail["audit"] = auditSec

	j.d.Log.Info("phase", "run_id", row.ID, "target", row.Target, "verdict", v.Status,
		"differences", v.Differences, "pending", v.Pending, "one_way", oneWay, "note", v.Note)

	// Step i: terminal write of the row.
	st, err = j.finish(ctx, rw, row, Outcome{Status: v.Status, Reason: v.Reason, Fault: v.Fault, Detail: detail})
	return st, false, err
}

// NotRunClock is detail.audit.not_run of a check refused by the clock gate.
const NotRunClock = "clock_not_confirmed"

// auditClockGate applies the backup run's clock rule (guard.DecideClockGate) to the clock record of the prepare.
// checked is false when no clock check is wired (no record), which the backup run also lets through
// ("clock_not_wired"). A record that does not parse, or has no result, is a clock that could not be checked.
func auditClockGate(rec json.RawMessage) (gate guard.ClockGate, checked bool) {
	if len(rec) == 0 {
		return guard.ClockGate{Run: true}, false
	}
	var c struct {
		Result string `json:"result"`
	}
	if json.Unmarshal(rec, &c) != nil {
		c.Result = ""
	}
	return guard.DecideClockGate(c.Result), true
}

// clockRefusal is the terminal write of a check that did not run because the clock is not confirmed: FAILED with
// AAM-CLK-03 for a wrong clock and AAM-CLK-02 for one that could not be checked (both close at the first confirmed
// check). ARCHITECTURE s11 lets nothing run on an unconfirmed clock and names no exception for "Verify now".
func clockRefusal(gate guard.ClockGate, base map[string]any) Outcome {
	code := faults.CodeCLK02
	if gate.RaiseWrong {
		code = faults.CodeCLK03
	}
	base["audit"] = map[string]any{
		"not_run": NotRunClock,
		"reason":  gate.Reason,
		"note":    "Verify now did not run: the server clock is not confirmed.",
	}
	return Outcome{Status: statusFailed, Fault: code, Detail: base}
}

// finish writes the terminal row and returns its status.
func (j *Job) finish(ctx context.Context, rw RowWriter, row store.Run, o Outcome) (string, error) {
	if err := rw.Finish(ctx, row, o); err != nil {
		return "", fmt.Errorf("finish row %d: %w", row.ID, err)
	}
	return o.Status, nil
}

// abandon ends a stopped row ABANDONED. The stop write uses a context that survives the cancel
// (the runner does the same, spec 07 s6.13).
func (j *Job) abandon(ctx context.Context, rw RowWriter, row store.Run) error {
	if err := rw.Abandon(context.WithoutCancel(ctx), row); err != nil {
		return fmt.Errorf("abandon row %d: %w", row.ID, err)
	}
	return nil
}

// firstUpload reports whether target is in first-upload state (spec 07 s6.10.1): no good backup row
// started at or after baseline_since. This mirrors runner.FirstUploadState, which core/audit cannot import.
func (j *Job) firstUpload(ctx context.Context, tname string) (bool, error) {
	since, err := j.d.Store.GetTime(ctx, store.KeyBaselineSince(tname))
	if err != nil {
		return false, err
	}
	var bound time.Time
	if since != nil {
		bound = *since
	}
	good, err := j.d.Store.HasGoodSince(ctx, tname, bound)
	if err != nil {
		return false, err
	}
	return !good, nil
}

// oneWay is the step d basis: the first backup row of (target, fy) in newest-first order that
// reached the transfer (sync_started_at set), run through guard.AuditOneWay. No such row gives nil,
// which is one-way.
func (j *Job) oneWay(ctx context.Context, row store.Run) (bool, error) {
	rows, err := j.d.Store.BackupRowsNewestFirst(ctx, row.Target, row.FY, 0)
	if err != nil {
		return false, err
	}
	var basis *guard.AuditBasis
	for _, r := range rows {
		if r.SyncStartedAt == nil {
			continue
		}
		basis = &guard.AuditBasis{Success: r.Status == string(status.Success)}
		break
	}
	return guard.AuditOneWay(basis), nil
}

// entryTimes looks up the source times of '+', '*' and '-' entries and, on the NAS, the destination
// times of '*' entries. Map keys are normalised with verify.NormPath, as DecideAudit reads them.
func (j *Job) entryTimes(src, remote string, kind rclone.Kind, entries []rclone.CombinedEntry) (map[string]verify.TimeInfo, map[string]verify.TimeInfo) {
	var plus, ancestor, dest []string
	for _, e := range entries {
		switch e.Sym {
		case '+':
			plus = append(plus, e.Path)
		case '*':
			plus = append(plus, e.Path)
			dest = append(dest, e.Path)
		case '-':
			ancestor = append(ancestor, e.Path)
		}
	}
	srcTimes := map[string]verify.TimeInfo{}
	if len(plus) > 0 {
		for k, v := range normKeys(j.d.Source.SourceTimes(src, plus)) {
			srcTimes[k] = v
		}
	}
	if len(ancestor) > 0 {
		for k, v := range normKeys(j.d.Source.AncestorTimes(src, ancestor)) {
			srcTimes[k] = v
		}
	}
	var destTimes map[string]verify.TimeInfo
	if kind == rclone.KindSMB && len(dest) > 0 {
		destTimes = normKeys(j.d.Source.DestTimes(remote, dest))
	}
	return srcTimes, destTimes
}

// sourceRoot is the source folder of a pass under root (the snapshot read path, or the drive): the year's folder
// in fy mode (fy.PlanPass, the rule the runner uses for transfers; the canonical FY when no plan could be made),
// root otherwise. root is never cleaned: a volume or snapshot root keeps its trailing backslash.
func sourceRoot(cfg *config.Config, root, fyName string, plan *fy.PassPlan) string {
	if cfg.Source.Mode == fy.ModeFY && fyName != "" {
		if plan != nil {
			return source.JoinRel(root, plan.Folder.Source)
		}
		return source.JoinRel(root, fyName)
	}
	return root
}

// yearFolder plans the year's folder of an audit row from the listing of root and the remembered destination
// name (fy.PlanPass, P17, P117). nil in whole-drive mode, and when root cannot be listed: the check then reads the
// canonical folder and reports what it finds, as before.
func (j *Job) yearFolder(ctx context.Context, cfg *config.Config, row store.Run, root string) (*fy.PassPlan, error) {
	if cfg.Source.Mode != fy.ModeFY || row.FY == "" {
		return nil, nil
	}
	f, err := fy.Parse(row.FY)
	if err != nil {
		return nil, nil
	}
	dirs, lerr := source.ListDirs(root)
	if lerr != nil {
		return nil, nil
	}
	rem, copied, err := j.d.Store.YearDestName(ctx, row.Target, row.FY)
	if err != nil {
		return nil, err
	}
	anywhere, err := j.d.Store.YearBackedUpAnywhere(ctx, row.FY)
	if err != nil {
		return nil, err
	}
	p := fy.PlanPass(dirs, f, fy.RememberedOrLegacy(rem, f, copied), anywhere)
	return &p, nil
}

// readDiff parses a --combined file. ok is false when the file is missing or does not parse.
func readDiff(path string) ([]rclone.CombinedEntry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	comb, err := rclone.ParseCombined(f)
	if err != nil {
		return nil, false
	}
	return comb.Entries, true
}

func toVerifyEntries(in []rclone.CombinedEntry) []verify.Entry {
	out := make([]verify.Entry, 0, len(in))
	for _, e := range in {
		out = append(out, verify.Entry{Sym: verify.Sym(e.Sym), Path: e.Path})
	}
	return out
}

// reportedBadNames is the unsupported_names list (the bad names the pass skipped, as rclone logged them) of the
// newest finished backup row of row's destination and year. No row, no list or a detail that does not parse gives
// nil: nothing is known to be skipped, so nothing is kept out of the check on that ground (P273).
func (j *Job) reportedBadNames(ctx context.Context, row store.Run) ([]string, error) {
	rows, err := j.d.Store.BackupRowsNewestFirst(ctx, row.Target, row.FY, 1)
	if err != nil {
		return nil, fmt.Errorf("newest backup row: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	var d struct {
		Names []string `json:"unsupported_names"`
	}
	if json.Unmarshal([]byte(rows[0].DetailJSON), &d) != nil {
		return nil, nil
	}
	return d.Names, nil
}

func normKeys(m map[string]verify.TimeInfo) map[string]verify.TimeInfo {
	out := make(map[string]verify.TimeInfo, len(m))
	for k, v := range m {
		out[verify.NormPath(k)] = v
	}
	return out
}

// writeOddExclude writes exclude.txt in the run folder for the source bad names (Deps.OddNames), built by
// rclone.BuildExcludeList like the rerun's list (P184), and returns its path ("" when there are none). A file with
// a bare device name stays in the list only when the newest finished backup pass of row's destination and year
// reported it skipped (guard.KeepWeeklyExclude, P273): a NAS that takes the name gets the file, so it is compared.
func (j *Job) writeOddExclude(ctx context.Context, row store.Run, src, runDir string, nas bool, extra []rclone.SkipCandidate) (string, error) {
	var odd []rclone.SkipCandidate
	if j.d.OddNames != nil {
		var err error
		if odd, err = j.d.OddNames(ctx, src, nas); err != nil {
			return "", err
		}
	}
	if len(odd) > 0 {
		reported, err := j.reportedBadNames(ctx, row)
		if err != nil {
			return "", err
		}
		kept := odd[:0:0]
		for _, c := range odd {
			if guard.KeepWeeklyExclude(c.Path, c.Kind == rclone.SkipFolder, reported) {
				kept = append(kept, c)
			}
		}
		odd = kept
	}
	odd = append(odd[:len(odd):len(odd)], extra...)
	if len(odd) == 0 {
		return "", nil
	}
	list, err := rclone.BuildExcludeList(odd)
	if err != nil {
		return "", err
	}
	file := filepath.Join(runDir, "exclude.txt")
	if err := os.WriteFile(file, list, 0o600); err != nil {
		return "", err
	}
	return file, nil
}
