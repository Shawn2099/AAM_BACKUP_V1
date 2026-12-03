package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/store"
)

// Decision kinds (03 s3.3).
const (
	KindAllowDeletes = "allow_deletes"
	KindAdoptTarget  = "adopt_target"
	KindRetireFolder = "retire_folder"
	KindExtendFinal  = "extend_final"
	decisionJob      = "backup"
)

// ApplyDecision errors (07 s6.18). web 17 and cli decide 22 re-export these so errors.Is works.
var (
	ErrBadRequest = errors.New("decision: bad request")
	ErrStale      = errors.New("decision: stale")
	ErrClockWrong = errors.New("decision: clock wrong")
	ErrNotAllowed = errors.New("decision: not allowed")
)

// DecisionRequest is the ER-09 request type shared by web (17) and cli decide (22).
type DecisionRequest struct {
	Kind      string // allow_deletes | adopt_target | retire_folder | extend_final
	Target    string // cloud | nas
	FY        string // "" or FYyy-yy
	FromRunID int64  // 0 = pick the newest qualifying row (CLI only)
	RunNow    bool   // allow_deletes only
	Actor     string // "web:admin" | "cli:<DOMAIN\user>" (03 s3.3 created_by)
}

// ApplyResult is what ApplyDecision reports back to its caller.
type ApplyResult struct {
	DecisionID   int64
	RetiredRunID int64   // retire_folder: the RETIRED row id, else 0
	RunNowRows   []int64 // allow_deletes with RunNow: rows written by Enqueue
	RunNowErr    error   // ErrBusy etc.: the decision stays valid, the caller shows the message
}

// ApplyDecision writes one decision row and its effects in one transaction (07 s6.18, ER-09).
// A FY decision (retire_folder, extend_final) is refused with ErrNotAllowed unless its FY is the previous FY.
func (r *Runner) ApplyDecision(ctx context.Context, q DecisionRequest) (ApplyResult, error) {
	now := r.now()
	if q.Actor == "" || q.FromRunID < 0 {
		return ApplyResult{}, fmt.Errorf("%w: actor required and from_run_id must not be negative", ErrBadRequest)
	}
	if _, ok := r.d.Targets[q.Target]; !ok {
		return ApplyResult{}, fmt.Errorf("%w: target %q is not configured", ErrBadRequest, q.Target)
	}
	var res ApplyResult
	var err error
	switch q.Kind {
	case KindAllowDeletes:
		res, err = r.applyAllowDeletes(ctx, q, now)
	case KindAdoptTarget:
		if q.RunNow {
			return ApplyResult{}, fmt.Errorf("%w: run_now is only for allow_deletes", ErrBadRequest)
		}
		res, err = r.applyAdoptTarget(ctx, q, now)
	case KindRetireFolder:
		if q.RunNow {
			return ApplyResult{}, fmt.Errorf("%w: run_now is only for allow_deletes", ErrBadRequest)
		}
		res, err = r.applyRetireFolder(ctx, q, now)
	case KindExtendFinal:
		if q.RunNow {
			return ApplyResult{}, fmt.Errorf("%w: run_now is only for allow_deletes", ErrBadRequest)
		}
		res, err = r.applyExtendFinal(ctx, q, now)
	default:
		return ApplyResult{}, fmt.Errorf("%w: unknown kind %q", ErrBadRequest, q.Kind)
	}
	if err != nil {
		return ApplyResult{}, err
	}
	if q.RunNow {
		// Enqueue runs after the decision commit; its failure does not undo the decision (07 s6.18).
		results, err := r.Enqueue(ctx, ManualRequest{Job: decisionJob, Target: q.Target, Actor: q.Actor})
		if err != nil {
			res.RunNowErr = err
		}
		for _, o := range results {
			res.RunNowRows = append(res.RunNowRows, o.RowIDs...)
		}
	}
	r.d.Log.Info("decision", applog.KeyEvent, applog.EvDecision, applog.KeyTarget, q.Target,
		applog.KeyFY, q.FY, "kind", q.Kind, "decision_id", res.DecisionID, "actor", q.Actor)
	return res, nil
}

func (r *Runner) applyAllowDeletes(ctx context.Context, q DecisionRequest, now time.Time) (ApplyResult, error) {
	fyName := q.FY
	// whole_drive rows have no FY.
	var cfg *config.Config
	if r.d.Config != nil {
		cfg = r.d.Config()
	}
	if cfg == nil || cfg.Source.Mode != fy.ModeWholeDrive {
		if fyName == "" {
			fyName = fy.Of(now).Name()
		}
		if _, err := fy.Parse(fyName); err != nil {
			return ApplyResult{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
		}
	}
	var res ApplyResult
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := checkClockForFY(ctx, tx); err != nil {
			return err
		}
		src, err := pickSource(ctx, tx, decisionJob, q.Target, fyName, string(status.CopyOnly), q.FromRunID)
		if err != nil {
			return err
		}
		if src.PlannedDeletes == nil {
			return fmt.Errorf("%w: COPY_ONLY row %d has no planned deletes", ErrStale, src.ID)
		}
		planned := *src.PlannedDeletes
		params, err := json.Marshal(map[string]any{
			"planned_real": planned,
			"planned_raw":  plannedDeletesRaw(src.DetailJSON),
			"cap":          guard.Cap(planned),
			"from_run_id":  src.ID,
			"run_now":      q.RunNow,
		})
		if err != nil {
			return err
		}
		if _, err := tx.CancelOpenDecisions(ctx, q.Target, fyName, KindAllowDeletes); err != nil {
			return err
		}
		exp := guard.ExpiresAt(now)
		id, err := tx.CreateDecision(ctx, store.Decision{
			Kind: KindAllowDeletes, Target: q.Target, FY: fyName, ParamsJSON: string(params),
			CreatedBy: q.Actor, CreatedAt: now, ExpiresAt: &exp, State: "OPEN",
		})
		res.DecisionID = id
		return err
	})
	return res, mapWriteErr(err)
}

func (r *Runner) applyAdoptTarget(ctx context.Context, q DecisionRequest, now time.Time) (ApplyResult, error) {
	if q.FY != "" {
		return ApplyResult{}, fmt.Errorf("%w: adopt_target takes no fy", ErrBadRequest)
	}
	var res ApplyResult
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		src, err := pickSource(ctx, tx, decisionJob, q.Target, "", string(status.Blocked), q.FromRunID)
		if err != nil {
			return err
		}
		if src.StatusReason == nil || *src.StatusReason != "target" {
			return fmt.Errorf("%w: row %d is not a target block", ErrStale, src.ID)
		}
		action, seen, err := AdoptParams(src.DetailJSON)
		if err != nil {
			return err
		}
		params, err := json.Marshal(map[string]any{
			"action": action, "seen_marker_id": seen, "from_run_id": src.ID,
		})
		if err != nil {
			return err
		}
		if _, err := tx.CancelOpenDecisions(ctx, q.Target, "", KindAdoptTarget); err != nil {
			return err
		}
		id, err := tx.CreateDecision(ctx, store.Decision{
			Kind: KindAdoptTarget, Target: q.Target, FY: "", ParamsJSON: string(params),
			CreatedBy: q.Actor, CreatedAt: now, State: "OPEN",
		})
		res.DecisionID = id
		return err
	})
	return res, mapWriteErr(err)
}

// Reasons of the RETIRED row and params.why of retire_folder (17 s6.9.1, 03 s18.8).
const (
	retireWhyFinalDeadline = "final_deadline"
	retireWhyG1            = "g1"
)

// CheckPrevFY refuses an FY decision whose fy is not the previous FY of now (ER-13, 07 s6.18): an empty or
// malformed fy is ErrBadRequest, any other FY is ErrNotAllowed wrapping fy.ErrNotPreviousFY.
func CheckPrevFY(name string, now time.Time) error {
	if _, err := fy.Parse(name); err != nil {
		return fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	if want := fy.Of(now).Prev(); name != want.Name() {
		return fmt.Errorf("%w: %s is not the previous FY %s: %w", ErrNotAllowed, name, want.Name(), fy.ErrNotPreviousFY)
	}
	return nil
}

// DecisionPrevFY reads the previous-FY state of target for a decision (maint.LoadPrevFY, read only). cfg may be
// nil or return nil; the built-in defaults are then used, and they only set the default deadline of a value
// that is missing or unreadable.
func DecisionPrevFY(ctx context.Context, g maint.SettingsGetter, target string, now time.Time, cfg func() *config.Config) (fy.Effective, error) {
	var c *config.Config
	if cfg != nil {
		c = cfg()
	}
	if c == nil {
		d := config.Default()
		c = &d
	}
	return maint.LoadPrevFY(ctx, g, target, now, c)
}

// applyExtendFinal applies an extend_final decision to the previous FY (07 s6.18, 05 s6.8). The state writes and
// the decision row (USED) commit together; the final incident is closed after the commit.
func (r *Runner) applyExtendFinal(ctx context.Context, q DecisionRequest, now time.Time) (ApplyResult, error) {
	if err := CheckPrevFY(q.FY, now); err != nil {
		return ApplyResult{}, err
	}
	var res ApplyResult
	var classes []string
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := checkClockForFY(ctx, tx); err != nil {
			return err
		}
		prev, err := DecisionPrevFY(ctx, tx, q.Target, now, r.d.Config)
		if err != nil {
			return err
		}
		e, ch, err := fy.OnExtend(prev, q.Target, now)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrNotAllowed, err)
		}
		if err := writeFYSettings(ctx, tx, prev.Init, ch.Writes); err != nil {
			return err
		}
		params, err := json.Marshal(map[string]any{"days": fy.ExtendFinalDays, "new_deadline": e.FinalDeadline.String()})
		if err != nil {
			return err
		}
		res.DecisionID, err = tx.CreateDecision(ctx, store.Decision{
			Kind: KindExtendFinal, Target: q.Target, FY: q.FY, ParamsJSON: string(params),
			CreatedBy: q.Actor, CreatedAt: now, State: "USED",
		})
		classes = fyCloseClasses(ch)
		return err
	})
	if err != nil {
		return ApplyResult{}, mapWriteErr(err)
	}
	r.closeAfterDecision(ctx, q, classes)
	return res, nil
}

// applyRetireFolder applies a retire_folder decision to the previous FY (07 s6.18, 05 s6.9, 17 s6.9.1).
// A held FY is retired on its final deadline (why final_deadline, RETIRED reason accepted, no source row). Any
// other state is the G1 path: from_run must be the newest terminal row of (backup, target, fy) and a G1 block
// (why g1, RETIRED reason folder_retired). The state writes, the RETIRED row and the decision row commit together.
func (r *Runner) applyRetireFolder(ctx context.Context, q DecisionRequest, now time.Time) (ApplyResult, error) {
	if err := CheckPrevFY(q.FY, now); err != nil {
		return ApplyResult{}, err
	}
	var res ApplyResult
	var classes []string
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := checkClockForFY(ctx, tx); err != nil {
			return err
		}
		prev, err := DecisionPrevFY(ctx, tx, q.Target, now, r.d.Config)
		if err != nil {
			return err
		}
		var why, reason string
		var from *int64
		if prev.State == fy.StateHeld {
			if q.FromRunID != 0 {
				return fmt.Errorf("%w: from_run_id must be 0 when %s is held", ErrBadRequest, q.FY)
			}
			why, reason = retireWhyFinalDeadline, "accepted"
		} else {
			src, err := pickSource(ctx, tx, decisionJob, q.Target, q.FY, string(status.Blocked), q.FromRunID)
			if err != nil {
				return err
			}
			if src.StatusReason == nil || *src.StatusReason != retireWhyG1 {
				return fmt.Errorf("%w: row %d is not a G1 block", ErrStale, src.ID)
			}
			id := src.ID
			why, reason, from = retireWhyG1, "folder_retired", &id
		}
		_, ch, err := fy.OnRetire(prev, q.Target, now)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrNotAllowed, err)
		}
		if err := writeFYSettings(ctx, tx, prev.Init, ch.Writes); err != nil {
			return err
		}
		endedAt := now
		runID, err := tx.InsertRun(ctx, store.NewRun{
			Job: decisionJob, Target: q.Target, FY: q.FY, PassOrder: 1, Trigger: "manual",
			ScheduledFor: now, Status: string(status.Retired), StatusReason: &reason,
			AppVersion: buildinfo.Version, EndedAt: &endedAt,
		})
		if err != nil {
			return err
		}
		params, err := json.Marshal(map[string]any{"why": why, "from_run_id": from})
		if err != nil {
			return err
		}
		res.DecisionID, err = tx.CreateDecision(ctx, store.Decision{
			Kind: KindRetireFolder, Target: q.Target, FY: q.FY, ParamsJSON: string(params),
			CreatedBy: q.Actor, CreatedAt: now, State: "USED", UsedRunID: &runID,
		})
		res.RetiredRunID = runID
		// D-120: retired_changed closes too (03 s table: closed by extend_final or retire_folder; 17 WEB-518).
		classes = append(fyCloseClasses(ch), "blocked", "retired_changed")
		return err
	})
	if err != nil {
		return ApplyResult{}, mapWriteErr(err)
	}
	r.closeAfterDecision(ctx, q, classes)
	return res, nil
}

// writeFYSettings writes the first-use or repair settings (init) and then the change writes, in the caller's tx.
func writeFYSettings(ctx context.Context, tx *store.Tx, init, writes []fy.Setting) error {
	for _, group := range [][]fy.Setting{init, writes} {
		for _, s := range group {
			if err := tx.SetSetting(ctx, s.Key, s.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// fyCloseClasses are the incident classes a FY change closes (05 s3): final for a CloseFinal change,
// retired_changed for CloseRetiredChanged.
func fyCloseClasses(ch fy.Change) []string {
	var out []string
	if ch.CloseFinal != "" {
		out = append(out, "final")
	}
	if ch.CloseRetiredChanged {
		out = append(out, "retired_changed")
	}
	return out
}

// closeAfterDecision closes the incident classes of a committed FY decision with note decision (07 s6.18).
// A failure is logged; the decision stays valid.
func (r *Runner) closeAfterDecision(ctx context.Context, q DecisionRequest, classes []string) {
	if r.d.Notify == nil || len(classes) == 0 {
		return
	}
	if _, err := r.d.Notify.CloseFor(ctx, q.Target, q.FY, classes, "decision"); err != nil {
		r.logFYWrite("fy_close_failed", "decision close failed", err)
	}
}

// AdoptParams derives the adopt_target action from the TARGET verdict in a BLOCKED run's detail_json:
// DST-09 and DST-10 give "write"; DST-08 gives "read" with the marker id found on the target. Any other
// block (for example DST-07, local target, which has no button) is ErrNotAllowed. Shared with web 17.
func AdoptParams(detailJSON string) (action, seenMarkerID string, err error) {
	var detail struct {
		Verdicts []struct {
			Guard   string         `json:"guard"`
			Code    string         `json:"code"`
			Metrics map[string]any `json:"metrics"`
		} `json:"verdicts"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		return "", "", fmt.Errorf("%w: unreadable detail: %v", ErrStale, err)
	}
	for _, v := range detail.Verdicts {
		if v.Guard != "TARGET" {
			continue
		}
		switch v.Code {
		case "AAM-DST-09", "AAM-DST-10":
			return "write", "", nil
		case "AAM-DST-08":
			id := SeenMarkerID(v.Metrics)
			if id == "" {
				return "", "", fmt.Errorf("%w: DST-08 without a marker id", ErrStale)
			}
			return "read", id, nil
		default:
			return "", "", fmt.Errorf("%w: target block %s has no adopt button", ErrNotAllowed, v.Code)
		}
	}
	return "", "", fmt.Errorf("%w: no TARGET verdict on the row", ErrStale)
}

// SeenMarkerID is the marker id a DST-08 TARGET verdict reports. The key is metrics.seen_marker_id (17 s13.6);
// metrics.marker_id (the key the producer, guard/targetguard.go, writes today) is the fallback (D-114).
func SeenMarkerID(metrics map[string]any) string {
	if id, _ := metrics["seen_marker_id"].(string); id != "" {
		return id
	}
	id, _ := metrics["marker_id"].(string)
	return id
}

// pickSource returns the row a decision is based on. It must be the newest terminal row of the scope
// (job, target, fy; fy "" = any FY) and have the status the kind needs, else ErrStale. from == 0 takes
// the newest row with status want, which must still be the newest terminal row.
func pickSource(ctx context.Context, tx *store.Tx, job, target, fyScope, want string, from int64) (store.Run, error) {
	if from == 0 {
		cand, err := tx.NewestWithStatus(ctx, job, target, fyScope, want)
		if err != nil {
			return store.Run{}, err
		}
		if cand == nil {
			return store.Run{}, fmt.Errorf("%w: no %s row for %s %s", ErrStale, want, target, fyScope)
		}
		from = cand.ID
	}
	newest, err := tx.NewestTerminal(ctx, job, target, fyScope)
	if err != nil {
		return store.Run{}, err
	}
	if newest == nil || newest.ID != from || newest.Status != want {
		return store.Run{}, fmt.Errorf("%w: row %d is no longer the newest %s row", ErrStale, from, want)
	}
	return *newest, nil
}

// checkClockForFY refuses FY decisions while clock_last says SKEWED (07 s6.18).
func checkClockForFY(ctx context.Context, tx *store.Tx) error {
	raw, ok, err := tx.GetSetting(ctx, store.KeyClockLast)
	if err != nil || !ok {
		return err
	}
	var c struct {
		Result string `json:"result"`
	}
	if json.Unmarshal([]byte(raw), &c) != nil {
		return nil
	}
	if c.Result == string(clockcheck.KindSkewed) {
		return fmt.Errorf("%w: the clock is SKEWED", ErrClockWrong)
	}
	return nil
}

func plannedDeletesRaw(detailJSON string) int64 {
	var d struct {
		Plan struct {
			Raw int64 `json:"planned_deletes_raw"`
		} `json:"plan"`
	}
	_ = json.Unmarshal([]byte(detailJSON), &d)
	return d.Plan.Raw
}

func mapWriteErr(err error) error {
	if errors.Is(err, store.ErrConflict) {
		return fmt.Errorf("%w: %v", ErrStale, err)
	}
	return err
}
