// Package web holds the decision preview shared by the dashboard and `aam decide` (17 s3, 17 s6.9.1).
// Only the preview lives here; every row and effect is written by runner.ApplyDecision (07 s6.18).
package web

import (
	"context"
	"fmt"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/store"
)

// DecisionRequest is the shared decision request (07 s3.1, re-exported as 17 s3 specifies).
type DecisionRequest = runner.DecisionRequest

// Sentinels re-exported from the runner so errors.Is works across packages (17 s3).
var (
	ErrBadRequest = runner.ErrBadRequest
	ErrStale      = runner.ErrStale
	ErrClockWrong = runner.ErrClockWrong
	ErrNotAllowed = runner.ErrNotAllowed
)

// PreparedDecision is the preview shown before confirming.
type PreparedDecision struct {
	Summary string // one plain-English sentence
}

// Deps are the reads PrepareDecision needs.
type Deps struct {
	Store *store.DB
	Now   func() time.Time // nil = time.Now
}

// PrepareDecision builds the preview for a decision. It writes nothing. Preconditions are enforced by
// runner.ApplyDecision; here a missing source row is ErrStale because there is nothing to preview.
func PrepareDecision(ctx context.Context, d Deps, r DecisionRequest) (PreparedDecision, error) {
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	switch r.Kind {
	case runner.KindAllowDeletes:
		fyName := r.FY
		if fyName == "" {
			fyName = fy.Of(now).Name()
		}
		if _, err := fy.Parse(fyName); err != nil {
			return PreparedDecision{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
		}
		src, err := d.Store.NewestWithStatus(ctx, "backup", r.Target, fyName, "COPY_ONLY")
		if err != nil {
			return PreparedDecision{}, err
		}
		if src == nil || src.PlannedDeletes == nil {
			return PreparedDecision{}, fmt.Errorf("%w: no COPY_ONLY backup for %s %s to allow", ErrStale, r.Target, fyName)
		}
		capN := guard.Cap(*src.PlannedDeletes)
		until := guard.ExpiresAt(now).In(buildinfo.IST()).Format("15:04 2 Jan")
		return PreparedDecision{Summary: fmt.Sprintf(
			"Allow cleanup for %s %s: up to %d files may be deleted from the backup until %s.",
			r.Target, fyName, capN, until)}, nil

	case runner.KindAdoptTarget:
		if r.FY != "" {
			return PreparedDecision{}, fmt.Errorf("%w: adopt_target takes no fy", ErrBadRequest)
		}
		src, err := d.Store.NewestWithStatus(ctx, "backup", r.Target, "", "BLOCKED")
		if err != nil {
			return PreparedDecision{}, err
		}
		if src == nil {
			return PreparedDecision{}, fmt.Errorf("%w: no target block for %s to adopt", ErrStale, r.Target)
		}
		action, seen, err := runner.AdoptParams(src.DetailJSON)
		if err != nil {
			return PreparedDecision{}, err
		}
		if action == "write" {
			return PreparedDecision{Summary: fmt.Sprintf(
				"Use %s as the backup target: a new backup marker will be written there at the next backup.", r.Target)}, nil
		}
		return PreparedDecision{Summary: fmt.Sprintf(
			"Use %s as the backup target: its existing backup marker %s will be trusted from now on.", r.Target, seen)}, nil

	case runner.KindRetireFolder, runner.KindExtendFinal:
		return PreparedDecision{}, fmt.Errorf("%w: %s is not available in this version", ErrNotAllowed, r.Kind)
	default:
		return PreparedDecision{}, fmt.Errorf("%w: unknown kind %q", ErrBadRequest, r.Kind)
	}
}
