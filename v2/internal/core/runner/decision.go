package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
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
	RetiredRunID int64   // retire_folder: the RETIRED row id, else 0 (retire is not available before M4)
	RunNowRows   []int64 // allow_deletes with RunNow: rows written by Enqueue
	RunNowErr    error   // ErrBusy etc.: the decision stays valid, the caller shows the message
}

// ApplyDecision writes one decision row and its effects in one transaction (07 s6.18, ER-09).
// retire_folder and extend_final are not available before M4 and return ErrNotAllowed.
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
	case KindRetireFolder, KindExtendFinal:
		return ApplyResult{}, fmt.Errorf("%w: %s is not available in this version", ErrNotAllowed, q.Kind)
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
	if fyName == "" {
		fyName = fy.Of(now).Name()
	}
	if _, err := fy.Parse(fyName); err != nil {
		return ApplyResult{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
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
			id, _ := v.Metrics["marker_id"].(string)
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
