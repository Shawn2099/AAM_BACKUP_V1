package maint

import (
	"context"
	"errors"
	"fmt"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/verify"
	"aam/internal/notify"
	"aam/internal/store"
)

// errNoSource is returned by the folder step when no source is wired (a wiring error, step 4).
var errNoSource = errors.New("maint: no source wired for FY folders")

// FYConfig parses the pass-relevant FY settings of cfg (fy.overlap_activate_on, fy.old_year_deadline,
// source.mode) for core/fy (07 s3.2). It is shared with the runner and the scheduler (08).
func FYConfig(cfg *config.Config) (fy.Config, error) {
	if cfg == nil {
		return fy.Config{}, errors.New("maint: no configuration")
	}
	ov, err := fy.ParseMonthDay(cfg.FY.OverlapActivateOn.String())
	if err != nil {
		return fy.Config{}, err
	}
	od, err := fy.ParseMonthDay(cfg.FY.OldYearDeadline.String())
	if err != nil {
		return fy.Config{}, err
	}
	return fy.Config{Mode: cfg.Source.Mode, OverlapActivateOn: ov, OldYearDeadline: od}, nil
}

// LoadPrevFY reads the previous-FY state of target and returns fy.EffectivePrev, pure (07 s6.15.6).
// It reads fy_state, fy_active_since, final_deadline and fy_retired_at of (target, previous FY) and
// installed_at, and writes nothing: the caller writes Effective.Init in its own transaction.
func LoadPrevFY(ctx context.Context, g SettingsGetter, target string, now time.Time, cfg *config.Config) (fy.Effective, error) {
	fcfg, err := FYConfig(cfg)
	if err != nil {
		return fy.Effective{}, err
	}
	p := fy.Of(now).Prev().Name()
	var st fy.Stored
	reads := []struct {
		key string
		dst *string
	}{
		{store.KeyFYState(target, p), &st.State},
		{store.KeyFYActiveSince(target, p), &st.ActiveSince},
		{store.KeyFinalDeadline(target, p), &st.FinalDeadline},
		{store.KeyFYRetiredAt(target, p), &st.RetiredAt},
	}
	for _, rd := range reads {
		v, _, err := g.GetSetting(ctx, rd.key)
		if err != nil {
			return fy.Effective{}, err
		}
		*rd.dst = v
	}

	var installedAt time.Time
	raw, _, err := g.GetSetting(ctx, store.KeyInstalledAt)
	if err != nil {
		return fy.Effective{}, err
	}
	if raw != "" {
		t, err := buildinfo.ParseTS(raw)
		if err != nil {
			return fy.Effective{}, fmt.Errorf("%s: %w", store.KeyInstalledAt, err)
		}
		installedAt = t
	}
	return fy.EffectivePrev(target, now, st, installedAt, fcfg), nil
}

// createFYFolders is step 4 (07 s6.15): it creates every FY folder that fy.FoldersToCreate lists under
// the source path. The parent is never created; a missing parent or any error fails the step. A year already
// backed up to any destination is never created again: its missing folder stops that year's backup with a mail
// instead (P78, P191); only a never backed-up year, such as the empty next-year folder deleted by staff, is made
// again (P116).
func (j *Job) createFYFolders(ctx context.Context, now time.Time, cfg *config.Config) error {
	fcfg, err := FYConfig(cfg)
	if err != nil {
		return err
	}
	if j.d.Source == nil {
		return errNoSource
	}
	for _, f := range fy.FoldersToCreate(fcfg, now) {
		if j.d.Store != nil {
			backedUp, err := j.d.Store.YearBackedUpAnywhere(ctx, f.Name())
			if err != nil {
				return fmt.Errorf("year %s backed up: %w", f.Name(), err)
			}
			if backedUp {
				continue
			}
		}
		// A folder that already matches the year in any small variation is used as it is; a new one
		// copies the current year's naming style (P182, source.CreateFYFolder).
		res, err := j.d.Source.CreateFYFolder(cfg.Source.Path, f, now)
		if err != nil {
			return fmt.Errorf("create FY folder %s: %w", f.Name(), err)
		}
		if res.Created {
			j.log().Info("fy_action", "action", "folder_created", "fy", f.Name(), "folder", res.Name)
		}
		if len(res.Others) > 0 {
			j.log().Warn("fy_folders_several", "fy", f.Name(), "folder", res.Name, "others", res.Others)
		}
	}
	return nil
}

// checkDeadlines is step 5 (07 s6.15) for every configured target. It runs each target even when an
// earlier one fails and returns the first error.
func (j *Job) checkDeadlines(ctx context.Context, now time.Time, cfg *config.Config, clockAllows bool) error {
	var first error
	for _, target := range targets(cfg) {
		if err := j.checkDeadline(ctx, target, now, cfg, clockAllows); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// checkDeadline applies the previous-FY deadline rule to one target (05 s6.7). The read, the decision
// and the writes of Init and Change.Writes run in one transaction. After it commits, a fresh hold
// raises AAM-FY-01 once and a repair closes class final. Notification failures are logged only.
func (j *Job) checkDeadline(ctx context.Context, target string, now time.Time, cfg *config.Config, clockAllows bool) error {
	var (
		prev fy.Effective
		ch   fy.Change
		last *store.Run
	)
	if err := j.d.Store.Write(ctx, func(tx *store.Tx) error {
		e, err := LoadPrevFY(ctx, tx, target, now, cfg)
		if err != nil {
			return err
		}
		prev = e
		var lastGood, lastSuccess *store.Run
		if e.State == fy.StateActive {
			lastGood, err = tx.LastGoodForFY(ctx, target, e.FY.Name())
			if err != nil {
				return err
			}
			// Only a SUCCESS pass may retire the year (status.RetiresYear, R5): a SKIPPED_FILES pass
			// is good but left files out. lastGood stays the "last backed up" date of the mail.
			lastSuccess, err = tx.LastSuccessForFY(ctx, target, e.FY.Name())
			if err != nil {
				return err
			}
		}
		last = lastGood
		// P84, P186: the SUCCESS pass qualifies only with a clean full comparison of the year in its detail, so
		// a year whose comparison was cut off or never ran is held at the deadline, not retired.
		hasQualifying := lastSuccess != nil && lastSuccess.StartedAt != nil && !lastSuccess.StartedAt.Before(e.ActiveSince) &&
			verify.FinalCompareClean(lastSuccess.DetailJSON)
		_, ch = fy.OnDeadline(e, target, now, clockAllows, hasQualifying)

		writes := make([]fy.Setting, 0, len(e.Init)+len(ch.Writes))
		writes = append(writes, e.Init...)
		writes = append(writes, ch.Writes...)
		for _, s := range writes {
			if err := tx.SetSetting(ctx, s.Key, s.Value); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}

	if ch.Held {
		j.raiseFY01(ctx, target, prev, last)
	}
	if ch.Retired {
		j.log().Info("fy_action", "action", "retired", "target", target, "fy", prev.FY.Name())
		if ch.CloseFinal != "" && j.d.Notify != nil {
			if _, err := j.d.Notify.CloseFor(ctx, target, prev.FY.Name(), []string{"final"}, ch.CloseFinal); err != nil {
				j.log().Warn("fy_close_failed", "target", target, "fy", prev.FY.Name(), "err", err.Error())
			}
		}
	}
	return nil
}

// raiseFY01 raises the critical ACTION AAM-FY-01 for (target, previous FY). It never fails maintenance.
func (j *Job) raiseFY01(ctx context.Context, target string, prev fy.Effective, last *store.Run) {
	if j.d.Notify == nil {
		return
	}
	name := prev.FY.Name()
	lastGood := ""
	if last != nil && last.StartedAt != nil {
		lastGood = buildinfo.TS(*last.StartedAt)
	}
	ev := notify.Event{
		Code:   faults.CodeFY01,
		Target: target,
		FY:     name,
		Vars: map[string]string{
			"fy":        name,
			"target":    target,
			"deadline":  prev.FinalDeadline.String(),
			"last_good": lastGood,
		},
	}
	if err := j.d.Notify.Raise(ctx, ev); err != nil {
		j.log().Warn("fy01_raise_failed", "target", target, "fy", name, "err", err.Error())
	}
}

// targets lists the configured backup targets in run order: cloud always, nas when configured.
func targets(cfg *config.Config) []string {
	out := []string{"cloud"}
	if cfg.NAS != nil {
		out = append(out, "nas")
	}
	return out
}
