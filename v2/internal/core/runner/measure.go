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
	"sort"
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
	// MinFreeNASBytes is the minimum free space the NAS must have before a transfer (5 GiB). Without
	// the dry run the bytes to copy are not known in advance (P43).
	MinFreeNASBytes = guard.MinFreeNASBytes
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

// G1Ignore is the G1 walk's ignore list: G1IgnoreNames and every rule of the sync's tree filter (AAM's own test
// files, the Office temp names and, in whole-drive mode, the system files), so a source holding only files the sync does not copy is
// empty to the guard (SAFE-1, review R1-1). The rules are the same variables rclone.appendTree uses.
func G1Ignore(wholeDrive bool) []string {
	out := append([]string{}, G1IgnoreNames...)
	out = append(out, rclone.ProbeExcludes...)
	out = append(out, rclone.OfficeTempExcludes...)
	if wholeDrive {
		out = append(out, rclone.WholeDriveExcludes...)
	}
	return out
}

// SourceFS abstracts source-side filesystem operations for runner.
type SourceFS interface {
	FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error)
	Mtimes(root string, rel []string) map[string]source.Mtime
	// ListDirs lists root's direct subfolders (source.ListDirs), the facts of fy.PlanPass.
	ListDirs(root string) ([]string, error)
}

type defaultSourceFS struct{}

func (defaultSourceFS) FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error) {
	return source.FirstRegularFile(ctx, root, ignore)
}

func (defaultSourceFS) Mtimes(root string, rel []string) map[string]source.Mtime {
	return source.Mtimes(root, rel)
}

func (defaultSourceFS) ListDirs(root string) ([]string, error) { return source.ListDirs(root) }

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
	Proceed   bool
	DestFiles int64 // files at the destination before the transfer (size step)
	Verdicts  []guard.Verdict
	// Terminal outcome when Proceed == false:
	Terminal *store.Terminal
	Retry    bool
}

// runGuardsAndPlan measures and decides the guards of one pass (09 s6.7). readPath is the pass source as the
// run reads it (inside the run's snapshot, or the drive when there is none), so the guard walk sees the same
// files as rclone (ARCHITECTURE s4 [d6]). drivePath is the same folder on the drive: a year folder this pass
// creates (create_folder) is not in a snapshot taken before it, so the walk after the creation reads the drive.
//
// plan is the year's folder (planYearFolder; nil in whole-drive mode). The size step measures its destination
// folder, so the empty-source block (AAM-SRC-03) compares the right folder. A folder found or made by
// create_folder under another name updates plan.
func (r *Runner) runGuardsAndPlan(ctx context.Context, row store.Run, tgt target.Target, rdir runlog.Dir, cfg *config.Config, readPath, drivePath string, plan *fy.PassPlan) guardRunResult {
	kind := rcloneKind(tgt.Kind())
	srcPath := readPath
	remote := passRemote(tgt, row, plan)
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
	if plan != nil {
		in.BackedUp = plan.BackedUp
		in.SeveralFolders = len(plan.Several) > 1
	}
	var m guard.Measurement
	curPhase := "prepare"
	bud := r.budgetOf(row)
	// The layout the destination was written in (#19). A read error fails the pass: a missing measurement is
	// never "assume fine".
	layout, _, layoutErr := r.d.Store.GetSetting(ctx, store.KeySourceMode(row.Target))
	in.StoredLayout = layout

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

	if layoutErr != nil {
		r.d.Log.Error("source layout of the destination unreadable", applog.KeyRunID, row.ID, applog.KeyTarget, row.Target, "err", layoutErr.Error())
		return failRes(string(status.Failed), "fault", faults.CodeSYS13, false, nil, 0)
	}

	for {
		dec := guard.Decide(m, in)
		if dec.Phase != "" && dec.Phase != curPhase {
			curPhase = dec.Phase
			r.warnWrite("phase "+curPhase, row.ID, r.d.Store.Write(ctx, func(tx *store.Tx) error {
				return tx.SetPhase(ctx, row.ID, curPhase)
			}))
		}

		if dec.Need == "" {
			switch dec.Outcome {
			case "fail":
				res := failRes(string(status.Failed), dec.Reason, dec.Code, false, dec.Verdicts, dec.Adopt.CancelDecision)
				if dec.Code == faults.CodeDST11 && m.FreeBytes != nil && res.Terminal != nil {
					// The fault text names the free space.
					if b, err := json.Marshal(map[string]any{"verdicts": dec.Verdicts, "free_bytes": *m.FreeBytes}); err == nil {
						res.Terminal.DetailPatch = string(b)
					}
				}
				return res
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
				// Decide proceeds only after the size step, so DestFiles is measured here.
				return guardRunResult{
					Proceed:   true,
					DestFiles: *m.DestFiles,
					Verdicts:  dec.Verdicts,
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
			walkPath := srcPath
			if m.FolderCreated {
				walkPath = drivePath
			}
			w, code := r.measureWalk(ctx, walkPath, bud, tree.WholeDrive)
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
			if plan != nil && cr.Name != "" {
				if len(cr.Others) > 0 {
					// The drive holds several folders of the year that the read root did not (P192).
					plan.Several = append([]string{cr.Name}, cr.Others...)
					sort.Strings(plan.Several)
					in.SeveralFolders = true
				}
				if cr.Name != plan.Folder.Source {
					// The folder found or made on the drive is named otherwise than planned: never backed up here
					// (create_folder runs only then), so its own name is the destination's (FY-3, P182).
					plan.Folder = fy.PassFolder{Source: cr.Name, Dest: cr.Name}
					plan.Remember = cr.Name
					drivePath = source.JoinRel(cfg.Source.Path, cr.Name)
					remote = passRemote(tgt, row, plan)
					m.DestFiles = nil
				}
				plan.Missing = false
			}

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

	// A stored identity that cannot be read is a missing measurement: the pass fails, it never adopts the marker
	// it sees as this install's (SAFE-2, review R1-8).
	adoptedID, _, err := r.d.Store.GetSetting(ctx, store.KeyAdoptedMarkerID(targetName))
	if err != nil {
		r.d.Log.Error("adopted marker id unreadable", applog.KeyEvent, "guard", "target", targetName, "err", err.Error())
		return nil, faults.CodeSYS13, false, false
	}
	firstRunStr, _, err := r.d.Store.GetSetting(ctx, store.KeyFirstRun(targetName))
	if err != nil {
		r.d.Log.Error("first run flag unreadable", applog.KeyEvent, "guard", "target", targetName, "err", err.Error())
		return nil, faults.CodeSYS13, false, false
	}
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
		// The source layout (#19): a new, empty place takes the current layout (the way out of AAM-DST-15:
		// point the destination at a new, empty folder or prefix); a place that holds files keeps the stored one,
		// and gets the current one only when none is stored.
		if err := r.rememberLayoutTx(ctx, tx, targetName, act.SetBaseline); err != nil {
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

func (r *Runner) measureWalk(ctx context.Context, srcPath string, bud stepBudget, wholeDrive bool) (*guard.Walk, string) {
	lim, ok := bud.limit(rclone.StepLimitProbe)
	if !ok {
		return nil, faults.CodeRUN03
	}
	walkCtx, cancel := context.WithTimeout(ctx, lim)
	defer cancel()

	res, err := r.sourceFS().FirstRegularFile(walkCtx, srcPath, G1Ignore(wholeDrive))
	if err == nil {
		if res.SkippedDirs > 0 {
			r.d.Log.Warn("source walk skipped unreadable subdirs", applog.KeyEvent, "guard", "skipped_dirs", res.SkippedDirs, "first_err", res.FirstSkipErr)
		}
		return &guard.Walk{FirstFile: res.FirstFile, SkippedDirs: res.SkippedDirs}, ""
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

// rememberLayoutInTx stores the source layout of target after its first good backup row when none is stored yet
// (#19): an install upgraded from a version without the layout key gets it on its first good night. It runs in
// the terminal tx of row; a read or write failure is logged and never fails the tx.
func (r *Runner) rememberLayoutInTx(ctx context.Context, tx *store.Tx, row store.Run, term store.Terminal) {
	if row.Target == "" || !status.IsGood(row.Job, status.Status(term.Status)) || r.d.Config == nil {
		return
	}
	cfg := r.d.Config()
	if cfg == nil || cfg.Source.Mode == "" || r.fyRowShapeMismatch(row) != "" {
		return
	}
	if err := r.rememberLayoutTx(ctx, tx, row.Target, false); err != nil {
		r.d.Log.Warn("source layout not stored", applog.KeyRunID, row.ID, applog.KeyTarget, row.Target, "err", err.Error())
	}
}

// rememberLayoutTx stores source.mode as the layout of target: always when replace, else only when none is
// stored yet.
func (r *Runner) rememberLayoutTx(ctx context.Context, tx *store.Tx, targetName string, replace bool) error {
	if r.d.Config == nil {
		return nil
	}
	cfg := r.d.Config()
	if cfg == nil || cfg.Source.Mode == "" {
		return nil
	}
	key := store.KeySourceMode(targetName)
	if !replace {
		if _, ok, err := tx.GetSetting(ctx, key); err != nil || ok {
			return err
		}
	}
	return tx.SetSetting(ctx, key, cfg.Source.Mode)
}
