package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/store"
)

var (
	ErrBusy          = errors.New("runner: an occurrence of this (job, target) is QUEUED or RUNNING")
	ErrUnknownJob    = errors.New("runner: unknown job")
	ErrUnknownTarget = errors.New("runner: target not configured")
)

const (
	// TickInterval is the default poll/tick interval.
	TickInterval = 60 * time.Second
)

// PassSpec describes one pass of an occurrence.
type PassSpec struct {
	FY    string
	Order int
}

// OccurrenceSpec describes a set of QUEUED rows to write for one occurrence.
type OccurrenceSpec struct {
	Job                string
	Target             string
	ScheduledFor       time.Time
	Trigger            string
	Reason             string
	Actor              string
	FirstUploadSession int
	Passes             []PassSpec
	DeadlineAt         *time.Time
	EnqueuedAt         time.Time
}

// OccurrenceResult summarizes what WriteOccurrence / EnqueueOccurrence wrote.
type OccurrenceResult struct {
	RowIDs     []int64
	Passes     []PassSpec
	DeadlineAt *time.Time
	Empty      bool
}

// GapRow describes a MISSED gap row written alongside a scheduled occurrence.
type GapRow struct {
	ScheduledFor time.Time
	MissedCount  int
}

// OccurrenceWrite is the scheduled-path input from core/sched.
type OccurrenceWrite struct {
	Spec      OccurrenceSpec
	Gap       *GapRow
	Supersede bool
	Worker    string
}

// ManualRequest triggers a manual run.
type ManualRequest struct {
	Job    string
	Target string
	Actor  string
}

// ForegroundResult summarizes RunForeground.
type ForegroundResult struct {
	RowIDs  []int64
	AllGood bool
}

// nasBudget applies the NAS part of spec 07 s6.1 steps 5-6 to a backup occurrence. The first-upload
// session k is 1 while the NAS is in first-upload state; the deadline is scheduled_for +
// FirstUploadSessionHours when k > 0, else + nas.max_hours. A deadline the caller already set (the
// scheduled tick) is kept. Cloud rows are not changed here.
func (r *Runner) nasBudget(ctx context.Context, o *OccurrenceSpec) error {
	if o.Job != "backup" || o.Target != "nas" || r.d.Config == nil {
		return nil
	}
	fu, err := FirstUploadState(ctx, r.d.Store, o.Target)
	if err != nil {
		return err
	}
	if o.FirstUploadSession == 0 && fu {
		o.FirstUploadSession = 1
	}
	if o.DeadlineAt == nil {
		hours := 0
		if cfg := r.d.Config(); cfg != nil && cfg.NAS != nil {
			hours = cfg.NAS.MaxHours
		}
		if o.FirstUploadSession > 0 {
			hours = FirstUploadSessionHours
		}
		if hours > 0 {
			dl := o.ScheduledFor.Add(time.Duration(hours) * time.Hour)
			o.DeadlineAt = &dl
		}
	}
	return nil
}

// freezeBWLimit returns the cloud --bwlimit to freeze into detail.first_upload.bwlimit (spec 07
// s6.10.6): the effective seed limit of a cloud backup written while the cloud target is in
// first-upload state. It returns nil for every other occurrence, whose rows read the live config.
func (r *Runner) freezeBWLimit(ctx context.Context, o OccurrenceSpec) (*string, error) {
	if o.Job != "backup" || o.Target != "cloud" || r.d.Config == nil {
		return nil, nil
	}
	cfg := r.d.Config()
	if cfg == nil {
		return nil, nil
	}
	fu, err := FirstUploadState(ctx, r.d.Store, o.Target)
	if err != nil {
		return nil, err
	}
	if !fu {
		return nil, nil
	}
	bw := effectiveSeedBWLimit(cfg)
	return &bw, nil
}

// WriteOccurrence inserts QUEUED rows for o inside the caller's tx. In fy mode the pass set of a
// backup or weekly_audit occurrence with o.Passes nil is derived from the previous-FY state, and the
// settings that state needs on first use are written in the same tx (spec 07 s6.1 step 3).
func (r *Runner) WriteOccurrence(ctx context.Context, tx *store.Tx, o OccurrenceSpec) (OccurrenceResult, error) {
	passes, initSettings, derived, err := r.resolvePasses(ctx, tx, o)
	if err != nil {
		return OccurrenceResult{}, err
	}
	if err := r.nasBudget(ctx, &o); err != nil {
		return OccurrenceResult{}, err
	}
	if derived {
		r.fyBudget(&o)
	}
	frozenBW, err := r.freezeBWLimit(ctx, o)
	if err != nil {
		return OccurrenceResult{}, err
	}
	detail := "{}"
	if o.Actor != "" || o.FirstUploadSession > 0 || frozenBW != nil {
		m := map[string]any{}
		if o.Actor != "" {
			m["actor"] = o.Actor
		}
		if o.FirstUploadSession > 0 || frozenBW != nil {
			fu := map[string]any{}
			if o.FirstUploadSession > 0 {
				// spec 07 s6.1 step 7: the first-upload counters start at zero.
				fu["session"] = o.FirstUploadSession
				fu["bytes_done"] = 0
				fu["bytes_total"] = 0
			}
			if frozenBW != nil {
				// spec 07 s6.10.6: the seed limit is frozen at enqueue.
				fu["bwlimit"] = *frozenBW
			}
			m["first_upload"] = fu
		}
		if b, err := json.Marshal(m); err == nil {
			detail = string(b)
		}
	}
	var reasonPtr *string
	if o.Reason != "" {
		rs := o.Reason
		reasonPtr = &rs
	}
	rows := make([]store.NewRun, len(passes))
	for i, p := range passes {
		rows[i] = store.NewRun{
			Job:          o.Job,
			Target:       o.Target,
			FY:           p.FY,
			PassOrder:    p.Order,
			Trigger:      o.Trigger,
			Reason:       reasonPtr,
			ScheduledFor: o.ScheduledFor,
			DeadlineAt:   o.DeadlineAt,
			Status:       string(status.Queued),
			AppVersion:   buildinfo.Version,
			DetailJSON:   detail,
		}
	}
	ids, err := tx.InsertOccurrence(ctx, rows)
	if err != nil {
		return OccurrenceResult{}, err
	}
	for _, s := range initSettings {
		if err := tx.SetSetting(ctx, s.Key, s.Value); err != nil {
			return OccurrenceResult{}, err
		}
	}
	return OccurrenceResult{
		RowIDs:     ids,
		Passes:     passes,
		DeadlineAt: o.DeadlineAt,
		Empty:      len(ids) == 0,
	}, nil
}

// resolvePasses returns the pass set of o, the settings to write with it, and whether the set was
// derived here (spec 07 s6.1 step 3). A non-nil o.Passes is used as given. A nil set is derived only for
// backup and weekly_audit with a target in fy mode: ExpectedPasses over the previous-FY state from
// loadPrevFY. Every other occurrence gets the single pass {FY:"", Order:0}.
func (r *Runner) resolvePasses(ctx context.Context, tx *store.Tx, o OccurrenceSpec) ([]PassSpec, []fy.Setting, bool, error) {
	single := []PassSpec{{FY: "", Order: 0}}
	if o.Passes != nil {
		if len(o.Passes) == 0 {
			return single, nil, false, nil
		}
		return o.Passes, nil, false, nil
	}
	if (o.Job != "backup" && o.Job != "weekly_audit") || o.Target == "" || r.d.Config == nil {
		return single, nil, false, nil
	}
	cfg := r.d.Config()
	if cfg == nil || cfg.Source.Mode != fy.ModeFY {
		return single, nil, false, nil
	}
	fcfg, err := fyConfig(cfg)
	if err != nil {
		return nil, nil, false, err
	}
	now := r.now()
	prev, err := loadPrevFY(ctx, tx, o.Target, now, fcfg)
	if err != nil {
		return nil, nil, false, err
	}
	fp, err := fy.ExpectedPasses(fcfg, now, prev)
	if err != nil {
		return nil, nil, false, err
	}
	out := make([]PassSpec, len(fp))
	for i, p := range fp {
		out[i] = PassSpec{FY: p.FY, Order: p.Order}
	}
	return out, prev.Init, true, nil
}

// fyConfig is the pass-relevant subset of the config for core/fy (fy.overlap_activate_on,
// fy.old_year_deadline and source.mode).
func fyConfig(cfg *config.Config) (fy.Config, error) {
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

// loadPrevFY reads the previous-FY settings of target (fy_state, fy_active_since, final_deadline,
// fy_retired_at) and installed_at inside tx, and returns fy.EffectivePrev (spec 07 s6.15.6). Absent
// keys are passed as zero values. The caller writes the returned Init settings in its tx.
func loadPrevFY(ctx context.Context, tx *store.Tx, target string, now time.Time, cfg fy.Config) (fy.Effective, error) {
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
		v, _, err := tx.GetSetting(ctx, rd.key)
		if err != nil {
			return fy.Effective{}, err
		}
		*rd.dst = v
	}
	inst, err := tx.GetTime(ctx, store.KeyInstalledAt)
	if err != nil {
		return fy.Effective{}, err
	}
	var installedAt time.Time
	if inst != nil {
		installedAt = *inst
	}
	return fy.EffectivePrev(target, now, st, installedAt, cfg), nil
}

// fyBudget sets the deadline of a fy-derived cloud backup or weekly_audit occurrence whose caller set
// none (spec 07 s6.1 step 6): scheduled_for + cloud.max_hours, or + jobs.audit_max_hours. NAS rows are
// budgeted by nasBudget. A deadline the caller set is kept.
func (r *Runner) fyBudget(o *OccurrenceSpec) {
	if o.DeadlineAt != nil || r.d.Config == nil {
		return
	}
	cfg := r.d.Config()
	if cfg == nil {
		return
	}
	hours := 0
	switch {
	case o.Job == "backup" && o.Target == "cloud":
		hours = cfg.Cloud.MaxHours
	case o.Job == "weekly_audit":
		hours = cfg.Jobs.AuditMaxHours
	}
	if hours > 0 {
		dl := o.ScheduledFor.Add(time.Duration(hours) * time.Hour)
		o.DeadlineAt = &dl
	}
}

// EnqueueOccurrence writes gap row + new occurrence + superseding + retry cleanup in one tx, then notifies and wakes.
func (r *Runner) EnqueueOccurrence(ctx context.Context, w OccurrenceWrite) (OccurrenceResult, error) {
	now := r.now()
	var (
		res            OccurrenceResult
		gapID          int64
		gapRow         *store.Run
		supersededRows []store.Run
	)

	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if w.Gap != nil && w.Gap.MissedCount > 0 {
			detail, _ := json.Marshal(map[string]any{"missed_count": w.Gap.MissedCount})
			reason := "gap"
			id, err := tx.InsertRun(ctx, store.NewRun{
				Job:          w.Spec.Job,
				Target:       w.Spec.Target,
				FY:           "",
				PassOrder:    0,
				Trigger:      "scheduled",
				ScheduledFor: w.Gap.ScheduledFor,
				Status:       string(status.Missed),
				StatusReason: &reason,
				AppVersion:   buildinfo.Version,
				DetailJSON:   string(detail),
				EndedAt:      &now,
			})
			if err != nil {
				return err
			}
			// The read pool cannot see this uncommitted row; it is loaded after commit below.
			gapID = id
		}

		// Collect prior queued rows before inserting new ones.
		var oldScheduled []store.Run
		var oldRetries []store.Run
		if w.Supersede {
			queued, err := tx.QueuedFor(ctx, w.Spec.Job, w.Spec.Target)
			if err != nil {
				return err
			}
			for _, q := range queued {
				if q.Trigger == "retry" {
					oldRetries = append(oldRetries, q)
				} else if q.Trigger == "scheduled" && q.ScheduledFor.Before(w.Spec.ScheduledFor) {
					oldScheduled = append(oldScheduled, q)
				}
			}
		}

		var err error
		res, err = r.WriteOccurrence(ctx, tx, w.Spec)
		if err != nil {
			return err
		}

		if w.Supersede && len(res.RowIDs) > 0 {
			firstNewID := res.RowIDs[0]
			if len(oldScheduled) > 0 {
				ids := make([]int64, len(oldScheduled))
				for i, q := range oldScheduled {
					ids[i] = q.ID
				}
				if w.Spec.Job == "backup" || w.Spec.Job == "weekly_audit" {
					if _, err := tx.Supersede(ctx, ids, firstNewID); err != nil {
						return err
					}
					supersededRows = oldScheduled
				} else {
					if _, err := tx.DeleteQueued(ctx, ids); err != nil {
						return err
					}
				}
			}
			if len(oldRetries) > 0 {
				if _, err := tx.DeleteQueuedRetries(ctx, w.Spec.Job, w.Spec.Target); err != nil {
					return err
				}
			}
			// Re-point held incidents whose followup was superseded/deleted.
			for _, old := range append(oldScheduled, oldRetries...) {
				held, err := tx.IncidentsByFollowup(ctx, old.ID)
				if err != nil {
					continue
				}
				for _, inc := range held {
					nid := firstNewID
					inc.FollowupRunID = &nid
					_ = tx.PutIncident(ctx, inc)
				}
			}
		}
		return nil
	})
	if err != nil {
		return OccurrenceResult{}, err
	}

	if gapID != 0 {
		if gr, gerr := r.d.Store.GetRun(ctx, gapID); gerr == nil {
			gapRow = &gr
		}
	}

	if r.d.Notify != nil && len(res.RowIDs) > 0 {
		firstNew, err := r.d.Store.GetRun(ctx, res.RowIDs[0])
		if err == nil {
			if gapRow != nil {
				_ = r.d.Notify.OnRunEnd(ctx, *gapRow, notify.RunEndInfo{Followup: &firstNew})
			}
			for _, sup := range supersededRows {
				sup.Status = string(status.Missed)
				sr := "superseded"
				sup.StatusReason = &sr
				_ = r.d.Notify.OnRunEnd(ctx, sup, notify.RunEndInfo{Followup: &firstNew})
			}
		}
	}
	r.Wake()
	return res, nil
}

// Enqueue writes a manual occurrence after checking busy state, then wakes workers.
func (r *Runner) Enqueue(ctx context.Context, m ManualRequest) ([]OccurrenceResult, error) {
	targets, err := r.resolveTargets(m.Job, m.Target)
	if err != nil {
		return nil, err
	}
	now := r.now()
	var results []OccurrenceResult

	err = r.d.Store.Write(ctx, func(tx *store.Tx) error {
		for _, tgt := range targets {
			busy, err := r.d.Store.OpenOccurrenceExists(ctx, m.Job, tgt)
			if err != nil {
				return err
			}
			if busy {
				return ErrBusy
			}
			res, err := r.WriteOccurrence(ctx, tx, OccurrenceSpec{
				Job:          m.Job,
				Target:       tgt,
				ScheduledFor: now,
				Trigger:      "manual",
				Actor:        m.Actor,
				EnqueuedAt:   now,
			})
			if err != nil {
				return err
			}
			results = append(results, res)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r.Wake()
	return results, nil
}

func (r *Runner) resolveTargets(job, tgt string) ([]string, error) {
	switch job {
	case "backup":
		if tgt == "" {
			return nil, fmt.Errorf("%w: target required for backup", ErrUnknownTarget)
		}
		if _, ok := r.d.Targets[tgt]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownTarget, tgt)
		}
		return []string{tgt}, nil
	case "weekly_audit":
		if tgt != "" {
			if _, ok := r.d.Targets[tgt]; !ok {
				return nil, fmt.Errorf("%w: %s", ErrUnknownTarget, tgt)
			}
			return []string{tgt}, nil
		}
		var out []string
		for _, name := range []string{"cloud", "nas"} {
			if _, ok := r.d.Targets[name]; ok {
				out = append(out, name)
			}
		}
		return out, nil
	case "weekly_report", "monthly_report", "maintenance":
		return []string{""}, nil
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnknownJob, job)
	}
}
