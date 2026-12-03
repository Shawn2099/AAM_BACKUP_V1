// Package web holds the decision preview shared by the dashboard and `aam decide` (17 s3, 17 s6.9.1).
// Only the preview lives here; every row and effect is written by runner.ApplyDecision (07 s6.18).
package web

import (
	"context"
	"fmt"
	"time"

	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/runner"
	"aam/internal/notify"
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
	Store  *store.DB
	Now    func() time.Time      // nil = time.Now
	Config func() *config.Config // nil or nil result = built-in defaults (the FY preview only)
}

// PrepareDecision builds the preview for a decision. It writes nothing. Preconditions are enforced by
// runner.ApplyDecision; here a missing source row is ErrStale because there is nothing to preview.
func PrepareDecision(ctx context.Context, d Deps, r DecisionRequest) (PreparedDecision, error) {
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	switch r.Kind {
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

	case runner.KindRetireFolder:
		if err := runner.CheckPrevFY(r.FY, now); err != nil {
			return PreparedDecision{}, err
		}
		return PreparedDecision{Summary: fmt.Sprintf(
			"Retire %s for %s: it is no longer backed up; its backup is kept.", r.FY, r.Target)}, nil

	case runner.KindExtendFinal:
		if err := runner.CheckPrevFY(r.FY, now); err != nil {
			return PreparedDecision{}, err
		}
		e, err := runner.DecisionPrevFY(ctx, d.Store, r.Target, now, d.Config)
		if err != nil {
			return PreparedDecision{}, err
		}
		ext, _, err := fy.OnExtend(e, r.Target, now)
		if err != nil {
			return PreparedDecision{}, fmt.Errorf("%w: %w", ErrNotAllowed, err)
		}
		return PreparedDecision{Summary: fmt.Sprintf(
			"Back up %s for %s until %s.", r.FY, r.Target, ext.FinalDeadline.String())}, nil

	case runner.KindCloseOffFaults:
		if r.FY != "" || r.FromRunID != 0 {
			return PreparedDecision{}, fmt.Errorf("%w: close_off_faults takes no fy and no from_run_id", ErrBadRequest)
		}
		var cfg *config.Config
		if d.Config != nil {
			cfg = d.Config()
		}
		if _, off := offTargets(cfg, nil)[r.Target]; !off {
			return PreparedDecision{}, fmt.Errorf("%w: %s is not turned off", ErrNotAllowed, r.Target)
		}
		t := r.Target
		open, err := d.Store.OpenIncidents(ctx, &t)
		if err != nil {
			return PreparedDecision{}, err
		}
		if len(open) == 0 {
			return PreparedDecision{}, fmt.Errorf("%w: %s has no open faults", ErrStale, r.Target)
		}
		return PreparedDecision{Summary: fmt.Sprintf(
			"Close the %d open problem(s) of %s, which is turned off: %s.", len(open), r.Target, notify.DestOffFaultList(open))}, nil

	default:
		return PreparedDecision{}, fmt.Errorf("%w: unknown kind %q", ErrBadRequest, r.Kind)
	}
}
