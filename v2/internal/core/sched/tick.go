package sched

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/clockwatch"
	"aam/internal/core/runner"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/store"
)

const (
	// TickInterval is the wall-clock evaluation interval (03 s9).
	TickInterval = 60 * time.Second
	// StartupGrace is the initial grace window after service start (03 s9).
	StartupGrace = 3 * time.Minute
)

// Deps holds dependencies for Scheduler.
type Deps struct {
	Store  *store.DB
	Runner *runner.Runner
	Notify *notify.Notifier
	Paths  paths.Paths
	Config func() *config.Config
	Now    func() time.Time
	Uptime func() time.Duration
	PID    int
	BootID string
	Log    *slog.Logger
	// Clock is the shared clock watcher (P188). Each tick lets it compare the clock with the running time
	// (P166 (3)); while it pauses backups the tick queues nothing, MISSED rows included (P160). Nil: no clock
	// check here.
	Clock *clockwatch.Watcher
}

// Occ summarizes one enqueued occurrence or gap row.
type Occ struct {
	Job          string
	Target       string
	ScheduledFor time.Time
	RowIDs       []int64
}

// TickReport summarizes one Tick evaluation.
type TickReport struct {
	HeartbeatErr error
	Skipped      string // "" | "startup_grace" | "maintenance_flag" | "clock_paused"
	Enqueued     []Occ
	GapRows      []Occ
	Errors       []error
}

// Scheduler runs the 60-second evaluation tick.
type Scheduler struct {
	d               Deps
	mu              sync.Mutex
	procStartWall   time.Time
	loggedInstErr   bool
	lastFlagIgnored time.Time
	// auditKeyLogged is the jobs.weekly_audit value last logged as ignored ("" when none was).
	auditKeyLogged string
	// clockPaused: the last tick found backups paused by the clock (logged once per pause).
	clockPaused bool
}

// New constructs a Scheduler.
func New(d Deps) *Scheduler {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Uptime == nil {
		d.Uptime = func() time.Duration { return StartupGrace }
	}
	if d.Log == nil {
		d.Log = applog.Discard()
	}
	return &Scheduler{d: d}
}

// Run ticks immediately, then every TickInterval until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	s.safeTick(ctx)
	ticker := time.NewTicker(TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.safeTick(ctx)
		}
	}
}

func (s *Scheduler) safeTick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.d.Log.Error("tick panic", applog.KeyEvent, applog.EvPanic, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	s.Tick(ctx)
}

type candidate struct {
	idx int
	due time.Time
	row JobRow
	w   runner.OccurrenceWrite
}

// Tick performs one deterministic evaluation at Now().
func (s *Scheduler) Tick(ctx context.Context) TickReport {
	now := s.d.Now().In(buildinfo.IST())
	var rep TickReport

	// 1. Heartbeat.
	if err := WriteHeartbeat(s.d.Paths, now, s.d.PID, s.d.BootID); err != nil {
		rep.HeartbeatErr = err
		s.d.Log.Error("heartbeat write failed", applog.KeyEvent, applog.EvTick, "error", err.Error())
	}

	// 2. Startup grace.
	if s.d.Uptime() < StartupGrace {
		rep.Skipped = "startup_grace"
		return rep
	}

	// 3. Maintenance flag.
	flagInfo, ferr := ReadMaintenanceFlag(s.d.Paths, now)
	if ferr != nil {
		s.d.Log.Error("maintenance.flag read failed", applog.KeyEvent, applog.EvTick, "error", ferr.Error())
	} else if flagInfo.Fresh {
		rep.Skipped = "maintenance_flag"
		return rep
	} else if !flagInfo.CreatedAt.IsZero() {
		s.mu.Lock()
		already := s.lastFlagIgnored.Equal(flagInfo.CreatedAt)
		s.lastFlagIgnored = flagInfo.CreatedAt
		s.mu.Unlock()
		if !already {
			s.d.Log.Warn("maintenance_flag_ignored", applog.KeyEvent, applog.EvTick, "created_at", buildinfo.TS(flagInfo.CreatedAt))
		}
	}

	// 4. Release due mail holds (08 s6.3 step 4). allow_deletes decisions are gone (P43), so there is
	// nothing to expire.
	if s.d.Notify != nil {
		if _, err := s.d.Notify.ReleaseDueHolds(ctx, now); err != nil {
			rep.Errors = append(rep.Errors, err)
			s.d.Log.Error("release due holds failed", applog.KeyEvent, applog.EvTick, "error", err.Error())
		}
	}

	// 4b. Clock (P166 (3), P188). While the verdict pauses backups nothing is queued: no backup, report or
	// maintenance row and no MISSED row is written under a wrong clock (P160). The due occurrences are queued, or
	// recorded MISSED, by the first tick after the pause ends.
	if s.d.Clock != nil && s.d.Clock.Tick(ctx) {
		rep.Skipped = "clock_paused"
		s.mu.Lock()
		first := !s.clockPaused
		s.clockPaused = true
		s.mu.Unlock()
		if first {
			s.d.Log.Warn("clock paused: nothing is queued", applog.KeyEvent, applog.EvTick)
		}
		return rep
	}
	s.mu.Lock()
	s.clockPaused = false
	s.mu.Unlock()

	// 4c. Rows dated in the future by a clock that was ahead and has been corrected (TIME-5, P160 safety net):
	// they stop counting before any row is looked up below.
	s.endClockAhead(ctx, now)

	cfg := s.cfg()
	if cfg == nil || s.d.Store == nil || s.d.Runner == nil {
		return rep
	}

	s.logIgnoredAuditKey(cfg)
	s.trackDestModes(ctx, cfg, now)
	s.reportOffFaults(ctx, cfg, now)

	// 5. Evaluate job table candidates. Manual-only rows (weekly_audit) are never queued and never MISSED, and
	// neither is the backup of a destination whose schedule is "manual" or "off" (P165).
	var cands []candidate
	for idx, row := range Jobs() {
		if ctx.Err() != nil {
			return rep
		}
		if row.ManualOnly || !row.Enabled(cfg) || (row.Scheduled != nil && !row.Scheduled(cfg)) {
			continue
		}
		cand, ok, err := s.evalRow(ctx, cfg, row, idx, now)
		if err != nil {
			rep.Errors = append(rep.Errors, err)
			continue
		}
		if ok {
			cands = append(cands, cand)
		}
	}

	// 6. Sort ascending by due, preserving job-table order on ties.
	sort.Slice(cands, func(i, j int) bool {
		if !cands[i].due.Equal(cands[j].due) {
			return cands[i].due.Before(cands[j].due)
		}
		// P193: on a tie the NAS goes first, so the cloud is queued straight behind it.
		if ri, rj := tieRank(cands[i].row), tieRank(cands[j].row); ri != rj {
			return ri < rj
		}
		return cands[i].idx < cands[j].idx
	})

	for _, c := range cands {
		if ctx.Err() != nil {
			return rep
		}
		res, err := s.d.Runner.EnqueueOccurrence(ctx, c.w)
		if err != nil {
			rep.Errors = append(rep.Errors, err)
			s.d.Log.Error("enqueue failed", applog.KeyEvent, applog.EvEnqueue, applog.KeyJob, c.row.Job, applog.KeyTarget, c.row.Target, "error", err.Error())
			continue
		}
		rep.Enqueued = append(rep.Enqueued, Occ{
			Job:          c.row.Job,
			Target:       c.row.Target,
			ScheduledFor: c.due,
			RowIDs:       res.RowIDs,
		})
		if c.w.Gap != nil {
			rep.GapRows = append(rep.GapRows, Occ{
				Job:          c.row.Job,
				Target:       c.row.Target,
				ScheduledFor: c.w.Gap.ScheduledFor,
			})
		}
		s.d.Log.Info("enqueued occurrence", applog.KeyEvent, applog.EvEnqueue, applog.KeyJob, c.row.Job, applog.KeyTarget, c.row.Target, "scheduled_for", buildinfo.TS(c.due), "passes", len(res.RowIDs))
	}

	return rep
}

// tieRank orders heavy backups that fall due at the same minute: NAS before cloud (P193).
func tieRank(r JobRow) int {
	if r.Job == "backup" && r.Target == "nas" {
		return 0
	}
	return 1
}

func (s *Scheduler) evalRow(ctx context.Context, cfg *config.Config, row JobRow, idx int, now time.Time) (candidate, bool, error) {
	spec, err := schedule.Parse(row.Spec(cfg))
	if err != nil {
		s.d.Log.Error("invalid schedule", applog.KeyEvent, applog.EvTick, applog.KeyJob, row.Job, applog.KeyTarget, row.Target, "error", err.Error())
		return candidate{}, false, err
	}
	due := schedule.Latest(spec, now)

	// Floor: max(installed_at, schedule_changed_at:<job>:<target>)
	inst := s.installedAt(ctx, now)
	chgKey := store.KeyScheduleChangedAt(row.Job, row.Target)
	chg, err := s.d.Store.GetTime(ctx, chgKey)
	if err == nil && chg == nil {
		// First sight check: if no prior scheduled row exists, write chg = now.
		last, lerr := s.d.Store.NewestScheduledFor(ctx, row.Job, row.Target, "scheduled")
		if lerr == nil && last == nil {
			_ = s.d.Store.Write(ctx, func(tx *store.Tx) error {
				return tx.SetTime(ctx, chgKey, now)
			})
			chg = &now
			s.d.Log.Info("first_sight floor", applog.KeyEvent, applog.EvEnqueue, applog.KeyJob, row.Job, applog.KeyTarget, row.Target)
		}
	}

	floor := inst
	if chg != nil && chg.After(floor) {
		floor = *chg
	}

	// A floor dated in the future was written while the clock was ahead (TIME-5): it cannot be true.
	floor = schedule.EffectiveFloor(floor, due, now)

	if !due.After(floor) {
		return candidate{}, false, nil
	}

	exists, err := s.d.Store.HasRowsFor(ctx, row.Job, row.Target, due)
	if err != nil || exists {
		return candidate{}, false, err
	}

	last, err := s.d.Store.NewestScheduledFor(ctx, row.Job, row.Target, "scheduled")
	if err != nil {
		return candidate{}, false, err
	}
	if last != nil && !due.After(*last) {
		return candidate{}, false, nil
	}

	from := floor
	if last != nil && last.After(from) {
		from = *last
	}
	firstMissed, nMissed := schedule.Between(spec, from, due)
	var gap *runner.GapRow
	if nMissed > 0 {
		if row.HasMissed {
			gap = &runner.GapRow{ScheduledFor: firstMissed, MissedCount: nMissed}
			s.d.Log.Warn("missed occurrences", applog.KeyEvent, applog.EvMissed, applog.KeyJob, row.Job, applog.KeyTarget, row.Target, "count", nMissed)
		} else {
			s.d.Log.Info("skipped light occurrences", applog.KeyEvent, applog.EvMissed, applog.KeyJob, row.Job, applog.KeyTarget, row.Target, "count", nMissed)
		}
	}

	budget := row.Budget(cfg)
	var deadline *time.Time
	if budget > 0 {
		dl := due.Add(budget)
		deadline = &dl
	}

	return candidate{
		idx: idx,
		due: due,
		row: row,
		w: runner.OccurrenceWrite{
			Spec: runner.OccurrenceSpec{
				Job:          row.Job,
				Target:       row.Target,
				ScheduledFor: due,
				Trigger:      "scheduled",
				DeadlineAt:   deadline,
				EnqueuedAt:   now,
			},
			Gap:       gap,
			Supersede: true,
			Worker:    row.Worker,
		},
	}, true, nil
}

// endClockAhead applies schedule.ClockAheadFor to every row dated later than now plus FutureTolerance (TIME-5,
// ARCHITECTURE s11): a waiting row is ended without running (MISSED, or ABANDONED for jobs without MISSED), a
// finished row is only marked, a running row is left to its runner and marked by a later tick. A marked row
// never counts in HasRowsFor or NewestScheduledFor. Failures are logged and retried on the next tick.
func (s *Scheduler) endClockAhead(ctx context.Context, now time.Time) {
	if s.d.Store == nil {
		return
	}
	limit := schedule.FutureLimit(now)
	rows, err := s.d.Store.FutureDatedRows(ctx, limit)
	if err != nil {
		s.d.Log.Error("clock-ahead rows unreadable", applog.KeyEvent, applog.EvTick, "error", err.Error())
		return
	}
	patch := store.ClockAheadPatch(now, limit)
	for _, r := range rows {
		act := schedule.ClockAheadFor(r.Status)
		if act == schedule.ClockAheadLeave {
			continue
		}
		var ok bool
		err := s.d.Store.Write(ctx, func(tx *store.Tx) error {
			var werr error
			if act == schedule.ClockAheadEnd {
				st := status.Abandoned
				if status.Allowed(r.Job, status.Missed) {
					st = status.Missed
				}
				ok, werr = tx.EndClockAhead(ctx, r.ID, st, patch, now)
			} else {
				ok, werr = tx.MarkClockAhead(ctx, r.ID, patch)
			}
			return werr
		})
		if err != nil {
			s.d.Log.Error("clock-ahead row not marked", applog.KeyEvent, applog.EvTick, applog.KeyJob, r.Job, "run_id", r.ID, "error", err.Error())
			continue
		}
		if ok {
			s.d.Log.Warn("clock-ahead row ignored", applog.KeyEvent, applog.EvTick, applog.KeyJob, r.Job, applog.KeyTarget, r.Target,
				"run_id", r.ID, "scheduled_for", buildinfo.TS(r.ScheduledFor), "action", string(act))
		}
	}
}

func (s *Scheduler) installedAt(ctx context.Context, now time.Time) time.Time {
	if s.d.Store != nil {
		if t, err := s.d.Store.GetTime(ctx, store.KeyInstalledAt); err == nil && t != nil {
			return *t
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.procStartWall.IsZero() {
		s.procStartWall = now.Add(-s.d.Uptime())
	}
	if !s.loggedInstErr {
		s.loggedInstErr = true
		s.d.Log.Error("installed_at missing", applog.KeyEvent, applog.EvTick, "problem", "installed_at")
	}
	return s.procStartWall
}

// trackDestModes keeps store.KeyDestModeSince of each destination (P165). While a destination's schedule is
// "manual" or "off" the setting holds the mode and when this tick first saw it (the weekly report's "off
// since"). When the destination is scheduled again the setting is removed and the backup's schedule floor
// (schedule_changed_at) moves to now, so the nights it was not scheduled are not recorded as MISSED, also when
// config.toml was edited by hand rather than saved from the dashboard. A NAS that is no longer configured
// loses the setting without a floor change. Failures are logged and retried on the next tick.
func (s *Scheduler) trackDestModes(ctx context.Context, cfg *config.Config, now time.Time) {
	for _, target := range []string{"cloud", "nas"} {
		mode, configured := cfg.DestMode(target)
		cur, had, err := s.d.Store.GetDestModeSince(ctx, target)
		if err != nil {
			s.d.Log.Error("destination mode unreadable", applog.KeyEvent, applog.EvTick, applog.KeyTarget, target, "error", err.Error())
			continue
		}
		var werr error
		switch {
		case !configured || mode.Scheduled():
			if !had {
				continue
			}
			werr = s.d.Store.Write(ctx, func(tx *store.Tx) error {
				if configured {
					if err := tx.SetTime(ctx, store.KeyScheduleChangedAt("backup", target), now); err != nil {
						return err
					}
				}
				return tx.DeleteSetting(ctx, store.KeyDestModeSince(target))
			})
			if werr == nil {
				s.d.Log.Info("destination scheduled again", applog.KeyEvent, applog.EvTick, applog.KeyTarget, target, "was", cur.Mode)
			}
		case !had || cur.Mode != string(mode):
			werr = s.d.Store.Write(ctx, func(tx *store.Tx) error {
				return tx.SetJSON(ctx, store.KeyDestModeSince(target), store.DestModeSince{Mode: string(mode), Since: now})
			})
			if werr == nil {
				s.d.Log.Info("destination not scheduled", applog.KeyEvent, applog.EvTick, applog.KeyTarget, target, "mode", string(mode))
			}
		}
		if werr != nil {
			s.d.Log.Error("destination mode not recorded", applog.KeyEvent, applog.EvTick, applog.KeyTarget, target, "error", werr.Error())
		}
	}
}

func (s *Scheduler) cfg() *config.Config {
	if s.d.Config == nil {
		return nil
	}
	return s.d.Config()
}

// logIgnoredAuditKey writes one warning per service start (and again when the value changes) while config.toml
// still sets jobs.weekly_audit: the key is ignored, because the weekly full check runs inside the backup on check
// nights on the backup's own snapshot (P118, P120).
func (s *Scheduler) logIgnoredAuditKey(cfg *config.Config) {
	v := cfg.Jobs.WeeklyAudit
	s.mu.Lock()
	already := s.auditKeyLogged == v
	s.auditKeyLogged = v
	s.mu.Unlock()
	if v == "" || already {
		return
	}
	s.d.Log.Warn("weekly_audit_schedule_ignored", applog.KeyEvent, applog.EvTick, "value", v,
		"why", "jobs.weekly_audit is ignored: the weekly full check runs inside the backup on check nights; Verify Now runs the check on demand")
}
