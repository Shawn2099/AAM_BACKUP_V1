package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/runlog"
	"aam/internal/source"
	"aam/internal/store"
)

const (
	// MinFreeNASBytes is the minimum free space required on NAS after planned bytes (5 GiB).
	MinFreeNASBytes int64 = 5 << 30
	// StepLimitCheck is the wall limit for the daily post-transfer check.
	StepLimitCheck = 30 * time.Minute
)

// G1IgnoreNames are ignored by the G1 source walk (03 s9).
var G1IgnoreNames = []string{
	"thumbs.db",
	"desktop.ini",
	"system volume information",
	"readme_fy.txt",
	".aam_target_mounted",
}

// SourceFS abstracts source-side filesystem operations for runner.
type SourceFS interface {
	FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error)
	Mtimes(root string, rel []string) map[string]source.Mtime
}

type defaultSourceFS struct{}

func (defaultSourceFS) FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error) {
	return source.FirstRegularFile(ctx, root, ignore)
}

func (defaultSourceFS) Mtimes(root string, rel []string) map[string]source.Mtime {
	return source.Mtimes(root, rel)
}

func (r *Runner) sourceFS() SourceFS {
	if r.d.Source != nil {
		return r.d.Source
	}
	return defaultSourceFS{}
}

// measureFailure maps a failed measurement rclone.Result to a fault code, retryability, or stop-abandon (07 s6.6).
func measureFailure(kind rclone.Kind, res rclone.Result, ownCode string) (fault string, retryable bool, abandoned bool) {
	if res.SpawnErr != nil {
		return faults.CodeTOOL03, false, false
	}
	if res.Killed == "stop" {
		return "", false, true
	}
	if res.Killed != "" {
		return faults.CodeTOOL02, true, false
	}
	tp := rclone.TransportFault(kind, res.Summary.FinalAttemptErrors, res.StderrLines)
	if tp.Code != "" {
		return tp.Code, tp.Retryable, false
	}
	return ownCode, false, false
}

// dryRunFailure maps a failed dry run to its fault, retryability, or stop-abandon (07 s6.7 step 1,
// D-060 (2)). A spawn error, a stop and a stall keep their measureFailure codes. A fatal transport
// class (tp.Code set, not retryable) keeps its own code and is never retried (s6.6). Every other
// failure is AAM-DEL-02, retried only when the transport classifier calls the cause retryable; it
// is never reported as the transport code itself.
func dryRunFailure(kind rclone.Kind, res rclone.Result) (fault string, retryable bool, abandoned bool) {
	if res.SpawnErr != nil || res.Killed != "" {
		return measureFailure(kind, res, faults.CodeDEL02)
	}
	tp := rclone.TransportFault(kind, res.Summary.FinalAttemptErrors, res.StderrLines)
	if tp.Code != "" && !tp.Retryable {
		return tp.Code, false, false
	}
	return faults.CodeDEL02, tp.Retryable, false
}

func sumDeletedFailSafe(rows []store.Run) int64 {
	var total int64
	for _, rw := range rows {
		if rw.FilesDeleted != nil {
			total += *rw.FilesDeleted
			continue
		}
		if rw.Mode != nil && *rw.Mode == string(guard.ModeSync) && rw.SyncStartedAt != nil {
			var d struct {
				Plan struct {
					MaxDelete int64 `json:"max_delete"`
				} `json:"plan"`
			}
			if json.Unmarshal([]byte(rw.DetailJSON), &d) == nil {
				total += d.Plan.MaxDelete
			}
		}
	}
	return total
}

func (r *Runner) alreadyDeleted(ctx context.Context, row store.Run) int64 {
	rows, err := r.d.Store.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
	if err != nil {
		return 0
	}
	var prior []store.Run
	for _, rw := range rows {
		if rw.FY == row.FY && rw.ID < row.ID {
			prior = append(prior, rw)
		}
	}
	return sumDeletedFailSafe(prior)
}

func (r *Runner) allowDecisionFor(ctx context.Context, targetName, fyName string, now time.Time) *guard.AllowDecision {
	dec, err := r.d.Store.OpenDecision(ctx, targetName, fyName, "allow_deletes", now)
	if err != nil || dec == nil {
		return nil
	}
	var p struct {
		Cap int64 `json:"cap"`
	}
	_ = json.Unmarshal([]byte(dec.ParamsJSON), &p)
	rows, err := r.d.Store.RowsUsingDecision(ctx, dec.ID)
	var used int64
	if err == nil {
		used = sumDeletedFailSafe(rows)
	}
	var exp time.Time
	if dec.ExpiresAt != nil {
		exp = *dec.ExpiresAt
	}
	return &guard.AllowDecision{
		ID:          dec.ID,
		Target:      dec.Target,
		FY:          dec.FY,
		State:       dec.State,
		ExpiresAt:   exp,
		Cap:         p.Cap,
		UsedDeleted: used,
	}
}

func (r *Runner) adoptDecisionFor(ctx context.Context, targetName string, now time.Time) *guard.AdoptDecision {
	dec, err := r.d.Store.OpenDecision(ctx, targetName, "", "adopt_target", now)
	if err != nil || dec == nil {
		return nil
	}
	var p struct {
		Action       string `json:"action"`
		SeenMarkerID string `json:"seen_marker_id"`
	}
	_ = json.Unmarshal([]byte(dec.ParamsJSON), &p)
	return &guard.AdoptDecision{
		ID:           dec.ID,
		Action:       p.Action,
		SeenMarkerID: p.SeenMarkerID,
	}
}

type guardRunResult struct {
	Proceed     bool
	Mode        guard.Mode
	MaxDelete   int64
	DecisionID  int64
	PlanBytes   int64
	PlannedReal int64
	DestFiles   int64
	Verdicts    []guard.Verdict
	// Terminal outcome when Proceed == false:
	Terminal *store.Terminal
	Retry    bool
}

func (r *Runner) runGuardsAndPlan(ctx context.Context, row store.Run, tgt target.Target, rdir runlog.Dir, cfg *config.Config) guardRunResult {
	kind := rcloneKind(tgt.Kind())
	srcPath := cfg.Source.Path
	if cfg.Source.Mode == "fy" && row.FY != "" {
		srcPath = filepath.Join(cfg.Source.Path, row.FY)
	}
	remote := tgt.Remote(target.Pass{FY: row.FY})
	tree := rclone.TreeOpts{WholeDrive: cfg.Source.Mode == "whole_drive"}

	in := guard.Inputs{
		Target:    row.Target,
		Mode:      cfg.Source.Mode,
		PassOrder: row.PassOrder,
		FY:        row.FY,
		// FY folder creation (spec 07 s6.6 step 7) is allowed unless the pass clock verdict forbids
		// FY actions (s6.5 step 1, fyActionsGated). Without a clock gate it is allowed.
		MayCreate:  !fyActionsGated(ctx),
		MinFreeNAS: MinFreeNASBytes,
	}
	var m guard.Measurement
	curPhase := "prepare"
	bud := r.budgetOf(row)

	failRes := func(st, reason, fault string, retry bool, verdicts []guard.Verdict, cancelDec int64) guardRunResult {
		if cancelDec > 0 {
			_ = r.d.Store.MarkDecision(ctx, cancelDec, "CANCELLED", nil)
		}
		if fault == faults.CodeRUN03 {
			// A step cap <= 0 is MISSED/budget, whichever step reports it (spec 07 s6.4).
			st, reason = string(status.Missed), "budget"
		}
		patch := ""
		if len(verdicts) > 0 {
			if vb, err := json.Marshal(map[string]any{"verdicts": verdicts}); err == nil {
				patch = string(vb)
			}
		}
		return guardRunResult{
			Proceed:  false,
			Verdicts: verdicts,
			Retry:    retry,
			Terminal: &store.Terminal{
				Status:       st,
				StatusReason: reason,
				FaultCode:    ptrStr(fault),
				EndedAt:      r.now(),
				DetailPatch:  patch,
			},
		}
	}

	for {
		dec := guard.Decide(m, in)
		if dec.Phase != "" && dec.Phase != curPhase {
			curPhase = dec.Phase
			_ = r.d.Store.Write(ctx, func(tx *store.Tx) error {
				return tx.SetPhase(ctx, row.ID, curPhase)
			})
		}

		if dec.Need == "" {
			switch dec.Outcome {
			case "fail":
				return failRes(string(status.Failed), dec.Reason, dec.Code, false, dec.Verdicts, dec.Adopt.CancelDecision)
			case "block":
				return failRes(string(status.Blocked), dec.Reason, dec.Code, false, dec.Verdicts, dec.Adopt.CancelDecision)
			case "nothing_to_do":
				patch := `{"nothing_to_do":true}`
				if vb, err := json.Marshal(map[string]any{"nothing_to_do": true, "verdicts": dec.Verdicts}); err == nil {
					patch = string(vb)
				}
				return guardRunResult{
					Proceed:  false,
					Verdicts: dec.Verdicts,
					Terminal: &store.Terminal{
						Status:       string(status.Success),
						StatusReason: "nothing_to_do",
						EndedAt:      r.now(),
						DetailPatch:  patch,
					},
				}
			case "proceed":
				var planBytes, plannedReal, destFiles int64
				if m.Plan != nil {
					planBytes = m.Plan.Bytes
					plannedReal = guard.CountRealDeletes(m.Plan.Raw, m.Plan.Moves)
					destFiles = m.Plan.DestFiles
				}
				return guardRunResult{
					Proceed:     true,
					Mode:        dec.Mode,
					MaxDelete:   dec.MaxDelete,
					DecisionID:  dec.DecisionID,
					PlanBytes:   planBytes,
					PlannedReal: plannedReal,
					DestFiles:   destFiles,
					Verdicts:    dec.Verdicts,
				}
			}
		}

		switch dec.Need {
		case "probe":
			tf, code, retry, aband := r.measureProbe(ctx, row.Target, tgt, kind, rdir.Path, bud)
			if aband {
				return failRes(string(status.Abandoned), r.stopReason(), "", false, dec.Verdicts, 0)
			}
			if code != "" {
				return failRes(string(status.Failed), "fault", code, retry, dec.Verdicts, 0)
			}
			m.Target = tf

		case "adopt":
			code, retry, aband, blocked := r.performAdopt(ctx, row.ID, row.Target, tgt, kind, rdir.Path, dec.Adopt, bud)
			if aband {
				return failRes(string(status.Abandoned), r.stopReason(), "", false, dec.Verdicts, 0)
			}
			if blocked != "" {
				return failRes(string(status.Blocked), "target", blocked, false, dec.Verdicts, dec.Adopt.CancelDecision)
			}
			if code != "" {
				return failRes(string(status.Failed), "fault", code, retry, dec.Verdicts, 0)
			}
			m.AdoptDone = true

		case "size":
			cnt, code, retry, aband := r.measureSize(ctx, tgt, kind, remote, rdir.Path, tree, dec.Verdicts, bud)
			if aband {
				return failRes(string(status.Abandoned), r.stopReason(), "", false, dec.Verdicts, 0)
			}
			if code != "" {
				return failRes(string(status.Failed), "fault", code, retry, dec.Verdicts, 0)
			}
			m.DestFiles = &cnt

		case "walk":
			w, code := r.measureWalk(ctx, srcPath, bud)
			if code != "" {
				return failRes(string(status.Failed), "fault", code, false, dec.Verdicts, 0)
			}
			m.Walk = w

		case "create_folder":
			// spec 07 s6.6 step 7: the FY folder and its README are created once; the walk then runs
			// again on the new folder. Order 1 never reaches here (guard.Decide).
			fyName, perr := fy.Parse(row.FY)
			if perr != nil {
				return failRes(string(status.Failed), "fault", faults.CodeSRC04, false, dec.Verdicts, 0)
			}
			cr, cerr := source.CreateFYFolder(cfg.Source.Path, fyName, r.now())
			if cerr != nil {
				return failRes(string(status.Failed), "fault", faults.CodeSRC04, false, dec.Verdicts, 0)
			}
			if cr.ReadmeErr != nil {
				r.d.Log.Warn("fy_readme_not_written", applog.KeyEvent, "guard", "err", cr.ReadmeErr.Error())
			}
			m.FolderCreated = true
			m.Walk = nil

		case "dryrun":
			plan, code, retry, aband := r.measureDryRun(ctx, row, tgt, kind, srcPath, remote, rdir.Path, tree, *m.DestFiles, cfg, bud)
			if aband {
				return failRes(string(status.Abandoned), r.stopReason(), "", false, dec.Verdicts, 0)
			}
			if code != "" {
				return failRes(string(status.Failed), "fault", code, retry, dec.Verdicts, 0)
			}
			m.Plan = plan

		case "free_space":
			lim, ok := bud.limit(rclone.StepLimitProbe)
			if !ok {
				return failRes(string(status.Failed), "fault", faults.CodeRUN03, false, dec.Verdicts, 0)
			}
			fctx, cancel := context.WithTimeout(ctx, lim)
			free, err := tgt.FreeBytes(fctx)
			cancel()
			if err != nil {
				return failRes(string(status.Failed), "fault", faults.CodeNAS05, true, dec.Verdicts, 0)
			}
			m.FreeBytes = &free
		}
	}
}

func (r *Runner) stopReason() string {
	if r.d.FlagPurpose != nil {
		if fp := r.d.FlagPurpose(); fp == "upgrade" || fp == "rollback" {
			return "upgrade"
		}
	}
	return "stop"
}

func (r *Runner) measureProbe(ctx context.Context, targetName string, tgt target.Target, kind rclone.Kind, runDir string, bud stepBudget) (*guard.TargetFacts, string, bool, bool) {
	args, err := rclone.BuildProbe(kind, tgt.Root(), runDir)
	if err != nil {
		return nil, faults.CodeSYS13, false, false
	}
	lim, ok := bud.limit(rclone.StepLimitProbe)
	if !ok {
		return nil, faults.CodeRUN03, false, false
	}
	res, err := r.d.Tool.Run(ctx, rclone.Request{
		Step:   "probe",
		Args:   args,
		Env:    tgt.Env(),
		RunDir: runDir,
		Limit:  lim,
		Redact: tgt.RedactValues(),
	})
	if err != nil {
		return nil, faults.CodeSYS13, false, false
	}

	var markerPresent, rootEmpty, rootMissing bool
	switch {
	case res.SpawnErr != nil || res.Killed != "":
		code, retry, aband := measureFailure(kind, res, faults.CodeDST12)
		return nil, code, retry, aband
	case res.Exit == 0:
		stdout, rerr := rclone.ReadStdout(res, rclone.OutputCap)
		if rerr != nil {
			return nil, faults.CodeDST12, false, false
		}
		rl, perr := rclone.ParseLsjsonRoot(stdout)
		if perr != nil {
			return nil, faults.CodeDST12, false, false
		}
		markerPresent = rl.MarkerPresent
		rootEmpty = rl.Others == 0
	case res.Exit == 3:
		markerPresent = false
		rootEmpty = true
		rootMissing = true
	default:
		code, retry, aband := measureFailure(kind, res, faults.CodeDST12)
		return nil, code, retry, aband
	}

	var markerID string
	if markerPresent {
		id, present, code, retry, aband := r.readMarker(ctx, tgt, kind, runDir, bud)
		if aband || code != "" {
			return nil, code, retry, aband
		}
		markerPresent = present
		markerID = id
	}

	destLocal, err := tgt.DestIsLocal(ctx, tgt.Root())
	if err != nil {
		return nil, faults.CodeDST12, false, false
	}

	adoptedID, _, _ := r.d.Store.GetSetting(ctx, store.KeyAdoptedMarkerID(targetName))
	firstRunStr, _, _ := r.d.Store.GetSetting(ctx, store.KeyFirstRun(targetName))
	adoptDec := r.adoptDecisionFor(ctx, targetName, r.now())

	return &guard.TargetFacts{
		DestIsLocal:   destLocal,
		MarkerPresent: markerPresent,
		RootEmpty:     rootEmpty,
		RootMissing:   rootMissing,
		FirstRun:      firstRunStr == "1",
		MarkerID:      markerID,
		AdoptedID:     adoptedID,
		Adopt:         adoptDec,
	}, "", false, false
}

func (r *Runner) readMarker(ctx context.Context, tgt target.Target, kind rclone.Kind, runDir string, bud stepBudget) (id string, present bool, code string, retry, aband bool) {
	args, err := rclone.BuildMarkerRead(kind, tgt.Root(), runDir)
	if err != nil {
		return "", false, faults.CodeSYS13, false, false
	}
	lim, ok := bud.limit(rclone.StepLimitMarker)
	if !ok {
		return "", false, faults.CodeRUN03, false, false
	}
	res, err := r.d.Tool.Run(ctx, rclone.Request{
		Step:   "marker_read",
		Args:   args,
		Env:    tgt.Env(),
		RunDir: runDir,
		Limit:  lim,
		Redact: tgt.RedactValues(),
	})
	if err != nil {
		return "", false, faults.CodeSYS13, false, false
	}
	if res.SpawnErr != nil || res.Killed != "" {
		c, rt, ab := measureFailure(kind, res, faults.CodeDST12)
		return "", false, c, rt, ab
	}
	if res.Exit == 3 {
		return "", false, "", false, false
	}
	if res.Exit != 0 {
		c, rt, ab := measureFailure(kind, res, faults.CodeDST12)
		return "", false, c, rt, ab
	}
	stdout, rerr := rclone.ReadStdout(res, rclone.OutputCap)
	if rerr != nil {
		return "", false, faults.CodeDST13, false, false
	}
	var info target.MarkerInfo
	if err := json.Unmarshal(stdout, &info); err != nil || strings.TrimSpace(info.MarkerID) == "" {
		return "", false, faults.CodeDST13, false, false
	}
	return info.MarkerID, true, "", false, false
}

func (r *Runner) performAdopt(ctx context.Context, runID int64, targetName string, tgt target.Target, kind rclone.Kind, runDir string, act guard.AdoptAction, bud stepBudget) (code string, retry, aband bool, blocked string) {
	now := r.now()
	adoptID := act.AdoptID

	switch act.Kind {
	case "write":
		id, idErr := newMarkerID(rand.Reader)
		if idErr != nil {
			return faults.CodeSYS13, false, false, ""
		}
		markerBytes, err := json.Marshal(target.MarkerInfo{
			MarkerID:   id,
			Created:    buildinfo.TS(now),
			Target:     targetName,
			AppVersion: buildinfo.Version,
		})
		if err != nil {
			return faults.CodeSYS13, false, false, ""
		}
		if err := os.WriteFile(filepath.Join(runDir, "marker.json"), markerBytes, 0o600); err != nil {
			return faults.CodeSYS13, false, false, ""
		}
		args, err := rclone.BuildMarkerWrite(kind, tgt.Root(), runDir)
		if err != nil {
			return faults.CodeSYS13, false, false, ""
		}
		lim, ok := bud.limit(rclone.StepLimitMarker)
		if !ok {
			return faults.CodeRUN03, false, false, ""
		}
		res, err := r.d.Tool.Run(ctx, rclone.Request{
			Step:   "marker_write",
			Args:   args,
			Env:    tgt.Env(),
			RunDir: runDir,
			Limit:  lim,
			Redact: tgt.RedactValues(),
		})
		if err != nil {
			return faults.CodeSYS13, false, false, ""
		}
		if res.SpawnErr != nil || res.Killed != "" || res.Exit != 0 {
			c, rt, ab := measureFailure(kind, res, faults.CodeDST12)
			return c, rt, ab, ""
		}
		readID, present, c, rt, ab := r.readMarker(ctx, tgt, kind, runDir, bud)
		if ab || c != "" {
			return c, rt, ab, ""
		}
		if !present || !strings.EqualFold(readID, id) {
			return faults.CodeDST12, false, false, ""
		}
		adoptID = strings.ToLower(readID)

	case "read":
		readID, present, c, rt, ab := r.readMarker(ctx, tgt, kind, runDir, bud)
		if ab || c != "" {
			return c, rt, ab, ""
		}
		if !present || !strings.EqualFold(readID, adoptID) {
			return "", false, false, faults.CodeDST08
		}
		adoptID = strings.ToLower(readID)
	}

	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetSetting(ctx, store.KeyAdoptedMarkerID(targetName), adoptID); err != nil {
			return err
		}
		if act.SetBaseline {
			// The baseline is the start of the adopting run, not this moment: the adopt comes after
			// the NAS wake or the probe, and a later stamp would not count this run as the first
			// good one (03 s3.7), so a second pass or the next night would be a first upload again.
			since := now
			if run, err := r.d.Store.GetRun(ctx, runID); err == nil && run.StartedAt != nil && run.StartedAt.Before(since) {
				since = *run.StartedAt
			}
			if err := tx.SetTime(ctx, store.KeyBaselineSince(targetName), since); err != nil {
				return err
			}
		}
		if act.ClearFirstRun {
			_ = tx.DeleteSetting(ctx, store.KeyFirstRun(targetName))
		}
		if act.DecisionID > 0 {
			if err := tx.MarkDecision(ctx, act.DecisionID, "USED", &runID); err != nil {
				return err
			}
		}
		if act.CancelDecision > 0 {
			_ = tx.MarkDecision(ctx, act.CancelDecision, "CANCELLED", nil)
		}
		return nil
	}); err != nil {
		return faults.CodeSYS13, false, false, ""
	}
	return "", false, false, ""
}

func (r *Runner) measureSize(ctx context.Context, tgt target.Target, kind rclone.Kind, remote, runDir string, tree rclone.TreeOpts, verdicts []guard.Verdict, bud stepBudget) (int64, string, bool, bool) {
	args, err := rclone.BuildSize(kind, remote, runDir, tree)
	if err != nil {
		return 0, faults.CodeSYS13, false, false
	}
	lim, ok := bud.limit(rclone.StepLimitSize)
	if !ok {
		return 0, faults.CodeRUN03, false, false
	}
	res, err := r.d.Tool.Run(ctx, rclone.Request{
		Step:   "size",
		Args:   args,
		Env:    tgt.Env(),
		RunDir: runDir,
		Limit:  lim,
		Redact: tgt.RedactValues(),
	})
	if err != nil {
		return 0, faults.CodeSYS13, false, false
	}
	if res.SpawnErr != nil || res.Killed != "" {
		c, rt, ab := measureFailure(kind, res, faults.CodeDST12)
		return 0, c, rt, ab
	}
	if res.Exit == 3 {
		for _, v := range verdicts {
			if v.Guard == "TARGET" && (v.Verdict == "PASS" || v.Verdict == "ADOPTED") {
				return 0, "", false, false
			}
		}
	}
	if res.Exit != 0 {
		c, rt, ab := measureFailure(kind, res, faults.CodeDST12)
		return 0, c, rt, ab
	}
	stdout, rerr := rclone.ReadStdout(res, rclone.OutputCap)
	if rerr != nil {
		return 0, faults.CodeDST12, false, false
	}
	so, perr := rclone.ParseSizeJSON(stdout)
	if perr != nil {
		return 0, faults.CodeDST12, false, false
	}
	return so.Count, "", false, false
}

func (r *Runner) measureWalk(ctx context.Context, srcPath string, bud stepBudget) (*guard.Walk, string) {
	lim, ok := bud.limit(rclone.StepLimitProbe)
	if !ok {
		return nil, faults.CodeRUN03
	}
	walkCtx, cancel := context.WithTimeout(ctx, lim)
	defer cancel()

	res, err := r.sourceFS().FirstRegularFile(walkCtx, srcPath, G1IgnoreNames)
	if err == nil {
		if res.SkippedDirs > 0 {
			r.d.Log.Warn("source walk skipped unreadable subdirs", applog.KeyEvent, "guard", "skipped_dirs", res.SkippedDirs, "first_err", res.FirstSkipErr)
		}
		return &guard.Walk{FirstFile: res.FirstFile}, ""
	}
	if errors.Is(err, source.ErrSourceMissing) {
		parentMissing := false
		if _, serr := os.Lstat(filepath.Dir(srcPath)); errors.Is(serr, os.ErrNotExist) {
			parentMissing = true
		}
		return &guard.Walk{Missing: true, ParentMissing: parentMissing}, ""
	}
	if errors.Is(err, source.ErrSourceUnreadable) {
		return &guard.Walk{Unlistable: true}, ""
	}
	return nil, faults.CodeSRC02
}

func (r *Runner) measureDryRun(
	ctx context.Context,
	row store.Run,
	tgt target.Target,
	kind rclone.Kind,
	srcPath, remote, runDir string,
	tree rclone.TreeOpts,
	destFiles int64,
	cfg *config.Config,
	bud stepBudget,
) (*guard.G3Input, string, bool, bool) {
	args, err := rclone.BuildDryRun(kind, srcPath, remote, runDir, tree)
	if err != nil {
		return nil, faults.CodeSYS13, false, false
	}
	lim, ok := bud.limit(rclone.StepLimitDryRun)
	if !ok {
		return nil, faults.CodeRUN03, false, false
	}
	res, err := r.d.Tool.Run(ctx, rclone.Request{
		Step:          "dryrun",
		Args:          args,
		Env:           tgt.Env(),
		Redact:        tgt.RedactValues(),
		RunDir:        runDir,
		Limit:         lim,
		StallWatch:    true,
		NoOutputLimit: time.Duration(cfg.Rclone.NoOutputMinutes) * time.Minute,
	})
	if err != nil {
		return nil, faults.CodeSYS13, false, false
	}
	if res.SpawnErr != nil || res.Killed != "" || res.Exit != 0 || res.Summary.FinalErrorCount > 0 ||
		(res.Stats != nil && (res.Stats.Errors > 0 || res.Stats.Deletes != res.Summary.Plan.Deletes)) {
		c, rt, ab := dryRunFailure(kind, res)
		return nil, c, rt, ab
	}

	now := r.now()
	return &guard.G3Input{
		Target:    row.Target,
		Raw:       res.Summary.Plan.Deletes,
		Moves:     res.Summary.Plan.Moves,
		Uploads:   res.Summary.Plan.Copies,
		Bytes:     res.Summary.Plan.CopyBytes,
		DestFiles: destFiles,
		Already:   r.alreadyDeleted(ctx, row),
		Limits: guard.Limits{
			MaxFiles:          int64(cfg.Guards.MaxDeleteFiles),
			PercentHundredths: int64(cfg.Guards.MaxDeletePercent),
			FloorFiles:        int64(cfg.Guards.MinDeleteFloorFiles),
		},
		Decision: r.allowDecisionFor(ctx, row.Target, row.FY, now),
		Now:      now,
	}, "", false, false
}

// newMarkerID returns a random RFC 4122 version-4 UUID (lower case) for a new target marker.
func newMarkerID(rd io.Reader) (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(rd, b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
