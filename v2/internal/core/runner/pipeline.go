package runner

// The backup run (PLAN s3, ARCHITECTURE s4 to s6, s12, s13; flow steps of SIMULATION s3.1).
//
// One run is one destination on one night: the QUEUED rows of one occurrence (one row per open year) that are
// runnable now. It runs as
//
//	S1 run picked     the years in this night's alternating order (FY-11); the head budget check
//	S2 clock          clock gate (both modes): only a confirmed clock runs; a wrong clock or one that cannot be
//	                  checked pauses the run, its rows stay QUEUED until the next check (P29, P55). Then every
//	                  row RUNNING, with its own run folder
//	S3 leftovers      delete the snapshots the ledger records and that are still there (P67, P151)
//	S4 snapshot       ONE snapshot of the source volume for the whole run, or the drive itself
//	S5 prepare        local disk, rclone version, wake and connect (Target.Prepare)
//	per year:
//	  S6 guards       source volume serial (report only, P147), marker, source walk on the read path, the
//	                  destination test write once per run (P149) before anything is moved
//	  S7 pass         S7a sync (--retries 1); S7b rerun decision (DecideRerun); S7c rerun with --exclude-from;
//	                  ClassifyPass; deletion count and the large-deletion notice; S7d quick hash check of the
//	                  copied files; S7e full check, repair and second check on a check night (same snapshot,
//	                  P118); S7f the row's terminal write and the skipped-path record
//	S8 year step      what the passes did to the previous year (the retirement itself is in the terminal tx)
//	S9 finish         release the snapshot (every exit path), purge old versions (confirmed clock only), NAS
//	                  shutdown (the occurrence finisher)
//	S10 notify        what notify did with each row (it is told at S7f, with the row), then the healthcheck ping
//
// A failed pass does not stop the next. A step that cannot gather a fact it needs ends its pass FAILED.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/flowtrace"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/runlog"
	"aam/internal/store"
)

// passRow is one row (one year pass) of the run.
type passRow struct {
	row     store.Run
	dir     runlog.Dir
	done    bool
	started bool
	pos     int          // 1-based place in the run's order (alternating, FY-11)
	passEnd *time.Time   // the end of this pass's time share; nil without a deadline
	live    *liveRetry   // set when the pass is retried from the live drive after its snapshot was lost (P175)
	yf      *fy.PassPlan // the year's folder (planYearFolder); nil in whole-drive mode
}

// backupRun is the state of one run.
type backupRun struct {
	budgets map[int64]time.Duration // each row's time budget as queued (startDeadline)
	r       *Runner
	cfg     *config.Config
	tgt     target.Target
	kind    rclone.Kind
	tr      *tracer
	batch   *endBatch
	rows    []*passRow
	log     *slog.Logger

	clockKind     string // "" when no clock check ran
	snap          RunSnapshot
	prepared      bool // S5 ended ok: the destination was reached
	markerOK      bool
	targetOK      bool // the marker guard gave PASS or ADOPTED on a pass: the destination is ours (purge, R1-6)
	writeFailed   bool // a row's state could not be written (store error): the worker backs off (R1-3)
	serial        map[string]any
	tw            *testWriteResult
	fyActions     bool
	rcloneVersion string
	stopped       bool
	paused        bool // S2 paused the run: its rows wait in the queue, nothing else runs (ARCHITECTURE s11)
	night         schedule.Night
}

// executeBackupRun runs the occurrence of first as one run.
func (r *Runner) executeBackupRun(ctx context.Context, first store.Run) {
	// The row must still be QUEUED: an earlier run of its occurrence may have taken it.
	if cur, err := r.d.Store.GetRun(ctx, first.ID); err == nil {
		if cur.Status != string(status.Queued) {
			return
		}
		first = cur
	}
	b := &backupRun{
		r:     r,
		batch: &endBatch{},
		tr:    &tracer{w: r.d.Trace, occ: occKey(first.Target, first.ScheduledFor), target: first.Target},
		// F2: every line of the run carries its job, destination and night.
		log: r.d.Log.With(applog.KeyJob, first.Job, applog.KeyTarget, first.Target,
			"scheduled_for", buildinfo.TS(first.ScheduledFor), "occ", occKey(first.Target, first.ScheduledFor)),
	}
	for _, rw := range r.runnableOccurrenceRows(ctx, first) {
		b.rows = append(b.rows, &passRow{row: rw})
	}
	bctx := context.WithValue(ctx, endBatchKey{}, b.batch)
	b.run(bctx)
	if b.writeFailed {
		// A row's state could not be written (disk full, database locked or damaged): its row may still be QUEUED
		// and the worker would pick it again at once, for ever. Wait a tick first, as the audit path does (R1-3).
		r.d.Log.Error("backup run state not written; waiting a tick before the queue is read again", applog.KeyEvent, applog.EvRunEnd,
			applog.KeyRunID, first.ID, "wait_s", int64(TickInterval/time.Second))
		_ = r.d.Sleep(ctx, TickInterval)
	}
}

// runnableOccurrenceRows returns first and every other QUEUED row of its occurrence that may run now, in id
// order (the order the passes were written). A row waiting for a later time (a transport retry) is its own run.
func (r *Runner) runnableOccurrenceRows(ctx context.Context, first store.Run) []store.Run {
	out := []store.Run{first}
	all, err := r.d.Store.RowsForOccurrence(ctx, first.Job, first.Target, first.ScheduledFor)
	if err != nil {
		r.d.Log.Warn("occurrence rows unreadable; running one pass", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, first.ID, "err", err.Error())
		return out
	}
	now := r.now()
	for _, rw := range all {
		if rw.ID == first.ID || rw.Status != string(status.Queued) || (rw.NotBefore != nil && rw.NotBefore.After(now)) {
			continue
		}
		out = append(out, rw)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (b *backupRun) live() []*passRow {
	var out []*passRow
	for _, p := range b.rows {
		if !p.done {
			out = append(out, p)
		}
	}
	return out
}

func (b *backupRun) firstLive() *passRow {
	for _, p := range b.rows {
		if !p.done {
			return p
		}
	}
	return nil
}

// run is the whole run. Whatever happens (a stop, a time limit, a panic), every row ends, the snapshot is
// released and notify hears of every row.
func (b *backupRun) run(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			b.onPanic(ctx, p)
		}
		b.closeOut(ctx)
	}()
	r := b.r
	b.cfg = r.d.Config()

	// S1: run picked, its years put in this night's order. No row is started before the clock gate, so a run
	// paused by the clock leaves its rows QUEUED. Nothing is stored and no row is ended before the gate either
	// (#41): a deadline or a "budget gone" counted on a clock not yet checked would be wrong (P231).
	s1 := b.tr.start("S1", b.rows[0].row.ID, "", nil)
	defer s1.endIfOpen(flowtrace.Fail, "aborted")
	now := r.now()
	b.orderRows()
	tgt, ok := r.d.Targets[b.rows[0].row.Target]
	if !ok || b.cfg == nil {
		s1.end(flowtrace.Fail, "target_not_configured", nil)
		b.failAll(ctx, failTerm(faults.CodeSYS13), false)
		return
	}
	b.tgt, b.kind = tgt, rcloneKind(tgt.Kind())
	s1.end(flowtrace.OK, "", b.s1Data(now))

	// S2: clock. The run pauses only when the clock verdict pauses (P166, P171). After the gate the deadlines
	// are counted and rows past their budget end MISSED (budgetStep).
	if !b.clockStep(ctx) {
		return
	}

	// The first row starts now (its folder holds the run-level logs); every other row starts with its own pass,
	// so a row that never ran keeps started_at NULL and, after a power cut, stays QUEUED for the next start.
	now = r.now()
	for p := b.firstLive(); p != nil && !p.started; p = b.firstLive() {
		b.startRow(ctx, p, now)
	}
	if b.firstLive() == nil {
		return
	}
	if r.d.Notify != nil {
		r.d.Notify.Ping(ctx, notify.PingStart)
	}
	lg, done := r.rowLogger(b.firstLive().dir.Path)
	defer done()
	b.log = lg.With(applog.KeyJob, b.firstLive().row.Job, applog.KeyTarget, b.firstLive().row.Target,
		"scheduled_for", buildinfo.TS(b.firstLive().row.ScheduledFor), "occ", b.tr.occ)

	if ctx = b.withClock(ctx); ctx.Err() != nil {
		b.abandonAll(ctx)
		return
	}
	// S3 and S4: leftovers, then the run's one snapshot.
	b.leftoversStep(ctx)
	if !b.snapshotStep(ctx) {
		return
	}
	// S5: prepare.
	if !b.prepareStep(ctx) {
		return
	}
	// S6, S7: the passes. A failed pass does not stop the next; a stop does.
	for _, p := range b.rows {
		if p.done {
			continue
		}
		if ctx.Err() != nil {
			b.abandonAll(ctx)
			return
		}
		b.runPass(ctx, p)
	}
}

// budgetStep runs after the clock gate let the run go (#41): it counts the deadlines from the real start
// (startDeadline) and returns the rows already past their budget, with the time it judged them at. Nothing here
// runs on a clock the gate has not passed.
func (b *backupRun) budgetStep(ctx context.Context) ([]*passRow, time.Time) {
	now := b.r.now()
	b.startDeadline(ctx, now)
	var gone []*passRow
	for _, p := range b.live() {
		if p.row.DeadlineAt != nil && headBudgetGone(p.row, now) {
			gone = append(gone, p)
		}
	}
	return gone, now
}

// endGone ends the given rows MISSED/budget.
func (b *backupRun) endGone(ctx context.Context, gone []*passRow) {
	for _, p := range gone {
		b.finishPass(ctx, p, budgetMissedTerminal(b.r.now()), false, nil, "budget")
	}
}

// startDeadline counts the run's time budget from its actual start (P215): the deadline of every pass that has
// not started is min(start + budget, the window stop (06:00 by default, window.end) that follows its scheduled time), in the rows and the store.
// A manual run is not cut at the window stop (P255 (2), #66): its deadline is start + budget. Rows without a budget
// keep none. It is called only after the clock gate let the run go (#41).
func (b *backupRun) startDeadline(ctx context.Context, now time.Time) {
	for _, p := range b.rows {
		// A row with not_before (a retry, or a run held by the clock) keeps the deadline of its occurrence.
		if p.started || p.done || p.row.Job != "backup" || p.row.DeadlineAt == nil || p.row.NotBefore != nil {
			continue
		}
		// The budget is what the row was given when it was queued: its deadline minus its scheduled time.
		budget, seen := b.budgets[p.row.ID]
		if !seen {
			budget = p.row.DeadlineAt.Sub(p.row.ScheduledFor)
			if b.budgets == nil {
				b.budgets = map[int64]time.Duration{}
			}
			b.budgets[p.row.ID] = budget // the second call (after the clock gate) must not shrink it
		}
		if budget <= 0 {
			continue
		}
		var dl time.Time
		if p.row.Trigger == "manual" {
			dl = now.Add(budget)
		} else {
			dl = schedule.RunDeadline(b.cfg.Window(), p.row.ScheduledFor, now, budget) // B7: the configured window (nil-safe)
		}
		if p.row.DeadlineAt.Equal(dl) {
			continue
		}
		if err := b.r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetDeadline(ctx, p.row.ID, dl) }); err != nil {
			b.r.d.Log.Warn("set deadline failed", applog.KeyRunID, p.row.ID, "err", err.Error())
			continue
		}
		p.row.DeadlineAt = &dl
	}
}

// startRow creates the row's run folder and marks it RUNNING. A folder that cannot be made ends the row FAILED
// (AAM-SYS-05 when the runtime disk is short, else AAM-SYS-13).
func (b *backupRun) startRow(ctx context.Context, p *passRow, now time.Time) {
	r := b.r
	if why := r.fyRowShapeMismatch(p.row); why != "" {
		// spec 07 s5.1 T10: a fy-mode row without its FY cannot run; nor can a year row in whole-folder mode (#44).
		var detail map[string]any
		if why == shapeLeftoverFY {
			detail = map[string]any{"layout_mismatch": "left over from the other source layout"}
		}
		b.finishPass(ctx, p, failTerm(faults.CodeSYS13), false, detail, why)
		return
	}
	rdir, err := runlog.Create(r.d.Paths.RunLogsDir(), now, p.row.Job, p.row.Target, p.row.FY, p.row.ID)
	if err != nil {
		r.logRunFolderErr(p.row, err)
		code := r.runtimeFreeFault()
		if code == "" {
			code = faults.CodeSYS13
		}
		b.finishPass(ctx, p, failTerm(code), false, nil, "run_folder")
		return
	}
	if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		if err := tx.MarkRunning(ctx, p.row.ID, store.RunStart{StartedAt: now, BootID: r.d.BootID, PID: int64(r.d.PID), RunDir: rdir.Path}); err != nil {
			return err
		}
		return tx.SetPhase(ctx, p.row.ID, "prepare")
	}); err != nil {
		r.d.Log.Error("mark running failed", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, p.row.ID, "err", err.Error())
		// The row stays QUEUED and is tried again a tick later: its new, empty run folder goes, so a store that
		// cannot be written does not leave a folder per attempt (R1-3).
		_ = os.Remove(rdir.Path)
		b.finishPass(ctx, p, failTerm(faults.CodeSYS13), false, nil, "mark_running")
		return
	}
	p.dir = rdir
	p.started = true
	if b.rcloneVersion != "" {
		r.warnWrite("rclone_version", p.row.ID, r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetRcloneVersion(ctx, p.row.ID, b.rcloneVersion) }))
	}
	p.row.Status = string(status.Running)
	p.row.StartedAt = &now
	dir := rdir.Path
	p.row.RunDir = &dir
}

// orderRows puts the run's years in this night's order (FY-11, ARCHITECTURE s3): sorted by year name, then rotated
// by the night's day number (schedule.PassOrder), so with two open years the order flips night by night and
// neither is always last. The night comes from the rows' scheduled time, a stored fact, never from process memory.
// row.PassOrder (current, previous, next) is left as it is: the guards read it.
func (b *backupRun) orderRows() {
	sort.SliceStable(b.rows, func(i, j int) bool {
		if b.rows[i].row.FY != b.rows[j].row.FY {
			return b.rows[i].row.FY < b.rows[j].row.FY
		}
		return b.rows[i].row.ID < b.rows[j].row.ID
	})
	b.night = schedule.NightOf(b.cfg.Window(), b.rows[0].row.ScheduledFor)
	idx := make([]string, len(b.rows))
	for i := range b.rows {
		idx[i] = strconv.Itoa(i)
	}
	sorted := b.rows
	b.rows = make([]*passRow, 0, len(sorted))
	for i, s := range schedule.PassOrder(idx, b.night) {
		n, _ := strconv.Atoi(s)
		p := sorted[n]
		p.pos = i + 1
		b.rows = append(b.rows, p)
	}
}

func (b *backupRun) s1Data(now time.Time) map[string]any {
	var years []string
	for _, p := range b.rows {
		years = append(years, p.row.FY)
	}
	d := map[string]any{"target": b.rows[0].row.Target, "years": years, "order": years, "scheduled_for": b.rows[0].row.ScheduledFor,
		"trigger": b.rows[0].row.Trigger, "night": fmt.Sprintf("%04d-%02d-%02d", b.night.Year, int(b.night.Month), b.night.Day),
		"order_rule": "years sorted by name, rotated by the night's day number (schedule.PassOrder, FY-11)"}
	if dl := b.rows[0].row.DeadlineAt; dl != nil {
		d["deadline"] = *dl
		d["time_left_s"] = int64(dl.Sub(now) / time.Second)
		if n := len(b.live()); n > 0 && b.cfg != nil && b.tgt != nil {
			if share, err := schedule.PassLimit(transferHours(b.kind, b.cfg), dl.Sub(now), n); err == nil {
				d["first_share_s"] = int64(share / time.Second)
			}
			d["share_rule"] = "each pass: time left to the deadline divided by the passes left, capped by the transfer hours (schedule.PassLimit)"
		}
	} else {
		d["share_rule"] = "no deadline: each pass is limited by the transfer hours only"
	}
	return d
}

// clockStep is S2, the clock gate (P166, P171; they replace ARCHITECTURE s11's table). A confirmed result less
// than 10 minutes old is reused; otherwise the shared clock watcher checks. Only a clock the verdict judges wrong
// pauses the run (SKEWED): its rows stay QUEUED until the next check (guard.PauseRecheckAt) and end MISSED at
// their deadline, and settings clock_pause records since when backups are paused. Without internet time the run
// goes on (P166 (7)). The watcher raises and closes the clock incidents (one mail per episode, P164). It returns
// false when the run stops here (paused).
func (b *backupRun) clockStep(ctx context.Context) bool {
	r := b.r
	first := b.firstLive()
	s2 := b.tr.start("S2", first.row.ID, "", nil)
	defer s2.endIfOpen(flowtrace.Fail, "aborted")
	if r.d.ClockWatch == nil {
		s2.end(flowtrace.Skip, "clock_not_wired", nil)
		gone, _ := b.budgetStep(ctx)
		b.endGone(ctx, gone)
		return b.firstLive() != nil
	}
	now := r.now()
	var clk clockcheck.Result
	lastKind, lastAt := r.lastClock(ctx)
	reused := guard.ReuseConfirmed(lastKind, lastAt, now)
	if reused {
		clk = clockcheck.Result{Kind: clockcheck.KindOK, Source: "reused", Reason: "confirmed less than 10 minutes ago"}
		cd := clk.DetailJSON()
		cd["confirmed_at"] = lastAt.Format(time.RFC3339)
		b.mergeAll(ctx, map[string]any{"clock": cd}, 0)
	} else {
		purpose := clockcheck.ForBackup
		if b.cfg.Source.Mode == fy.ModeFY {
			purpose = clockcheck.ForFY
		}
		clk = r.checkClock(ctx, b.log, first.row, now, purpose)
		b.mergeAll(ctx, map[string]any{"clock": clk.DetailJSON()}, first.row.ID)
	}
	b.clockKind = string(clk.Kind)
	b.fyActions = clk.AllowsFYActions()
	gate := guard.DecideClockGate(b.clockKind)
	data := map[string]any{"kind": string(clk.Kind), "skew_s": clk.SkewS, "source": clk.Source, "confirmed": gate.Run,
		"reused": reused, "fy_actions_allowed": clk.AllowsFYActions(), "paused": gate.Paused}

	// The pause state: since when, until the first confirmed check.
	prev, perr := r.readClockPause(ctx)
	if perr != nil {
		data["pause_state_error"] = perr.Error()
	}
	recheck := guard.PauseRecheckAt(now, first.row.DeadlineAt)
	next, started, ended := guard.NextClockPause(prev, b.clockKind, now, recheck)
	if next != nil {
		if err := r.writeClockPause(ctx, next); err != nil {
			data["pause_write_error"] = err.Error()
		}
		data["paused_since"] = next.Since
		data["pause_started"] = started
		if ended {
			data["pause_ended_at"] = *next.EndedAt
			data["paused_for_s"] = int64(now.Sub(next.Since) / time.Second)
		}
	}
	if gate.Run {
		gone, at := b.budgetStep(ctx)
		if len(gone) > 0 && len(gone) == len(b.live()) {
			// Every row is past its budget (a run paused by the clock until after its deadline ends here, MISSED,
			// now that the clock passed the gate). S2 ends first, so the trace shows the run stopped before the
			// per-row records.
			data["deadline_passed_at"] = at
			s2.end(flowtrace.Skip, "no_pass_to_run", data)
			b.endGone(ctx, gone)
			return false
		}
		b.endGone(ctx, gone)
		s2.end(flowtrace.OK, "", data)
		return true
	}

	// Paused: no snapshot, no wake, no backup, no purge, no year step. The watcher has raised the incident.
	var ids []int64
	deferFailed := false
	for _, p := range b.live() {
		ids = append(ids, p.row.ID)
	}
	if _, err := r.writeDefer(ctx, ids, recheck); err != nil {
		data["defer_error"] = err.Error()
		b.log.Error("paused rows not deferred", applog.KeyEvent, applog.EvClock, "err", err.Error())
		deferFailed = true
	}
	data["recheck_at"] = recheck
	data["rows_waiting"] = ids
	data["deadline"] = first.row.DeadlineAt
	b.log.Warn("backup paused by the clock", applog.KeyEvent, applog.EvClock, "reason", gate.Reason, "kind", b.clockKind, "recheck_at", recheck.Format(time.RFC3339))
	s2.end(flowtrace.Block, gate.Reason, data)
	b.paused = true
	if deferFailed {
		// The rows keep their old not_before and would be picked again at once, with a clock check each time:
		// wait a tick first (#40).
		_ = r.d.Sleep(ctx, TickInterval)
	}
	return false
}

// lastClock is the stored last clock result (settings clock_last). A missing or unreadable value gives "".
func (r *Runner) lastClock(ctx context.Context) (string, time.Time) {
	raw, ok, err := r.d.Store.GetSetting(ctx, store.KeyClockLast)
	if err != nil || !ok {
		return "", time.Time{}
	}
	var v struct {
		Result string `json:"result"`
		At     string `json:"at"`
	}
	if json.Unmarshal([]byte(raw), &v) != nil {
		return "", time.Time{}
	}
	at, err := time.Parse(time.RFC3339, v.At)
	if err != nil {
		return "", time.Time{}
	}
	return v.Result, at
}

// readClockPause reads settings clock_pause; nil when none.
func (r *Runner) readClockPause(ctx context.Context) (*guard.ClockPause, error) {
	raw, ok, err := r.d.Store.GetSetting(ctx, store.KeyClockPause)
	if err != nil || !ok || raw == "" {
		return nil, err
	}
	var p guard.ClockPause
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *Runner) writeClockPause(ctx context.Context, p *guard.ClockPause) error {
	bs, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetSetting(ctx, store.KeyClockPause, string(bs)) })
}

func (r *Runner) writeDefer(ctx context.Context, ids []int64, at time.Time) (int, error) {
	n := 0
	err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.DeferQueued(ctx, ids, at)
		return err
	})
	return n, err
}

// withClock puts the clock verdict for FY actions in ctx (fyActionsGated), as the per-row runner did.
func (b *backupRun) withClock(ctx context.Context) context.Context {
	if b.r.d.ClockWatch == nil || b.clockKind == "" {
		return ctx
	}
	return withFYActions(ctx, b.fyActions)
}

// leftoversStep is S3: delete our recorded leftover snapshots. A failure is traced; the run goes on (S4 meets
// an unreadable ledger again and fails the run there).
func (b *backupRun) leftoversStep(ctx context.Context) {
	first := b.firstLive()
	s3 := b.tr.start("S3", first.row.ID, "", nil)
	defer s3.endIfOpen(flowtrace.Fail, "aborted")
	if b.r.d.Snapshots == nil {
		s3.end(flowtrace.Skip, "snapshots_not_configured", nil)
		return
	}
	rep, err := b.r.d.Snapshots.CleanLeftovers(ctx)
	data := cleanFacts(rep)
	switch {
	case err != nil:
		data["err"] = err.Error()
		s3.end(flowtrace.Fail, "ledger", data)
	case len(rep.Failed) > 0:
		s3.end(flowtrace.Fail, "delete_failed", data)
	default:
		s3.end(flowtrace.OK, "", data)
	}
}

// snapshotStep is S4: one snapshot for the whole run. No snapshot means the run reads the drive and every row
// says so ("backed up without a snapshot"). It returns false when the run ended.
func (b *backupRun) snapshotStep(ctx context.Context) bool {
	r := b.r
	first := b.firstLive()
	s4 := b.tr.start("S4", first.row.ID, "", map[string]any{"source": b.cfg.Source.Path})
	defer s4.endIfOpen(flowtrace.Fail, "aborted")
	src := b.cfg.Source.Path
	if r.d.Snapshots == nil {
		b.snap = fromDriveSnapshot{path: src, reason: "snapshots_not_configured"}
	} else {
		lease, err := r.d.Snapshots.Acquire(ctx, src, first.row.ID)
		switch {
		case err == nil:
			b.snap = lease
		case ctx.Err() != nil:
			s4.end(flowtrace.Stop, "stop", map[string]any{"err": err.Error()})
			b.abandonAll(ctx)
			return false
		case isLedgerErr(err):
			// No snapshot is made without a ledger row, and the program's database is failing: FAILED.
			s4.end(flowtrace.Fail, "ledger", map[string]any{"err": err.Error()})
			b.failAll(ctx, failTerm(faults.CodeSYS13), false)
			return false
		default:
			// The source volume was not found (missing or unreadable source): read the drive; the guard walk
			// of each pass applies the missing-source rules (SAFE-1).
			b.snap = fromDriveSnapshot{path: src, reason: "source_volume_not_found"}
			b.log.Warn("source volume not found; no snapshot", "err", err.Error())
		}
	}
	facts := b.snap.Facts()
	b.mergeAll(ctx, map[string]any{"snapshot": facts, "without_snapshot": b.snap.FromDrive()}, 0)
	if b.snap.FromDrive() {
		// "backed up without a snapshot" (ARCHITECTURE s5): the run goes on from the drive.
		s4.end(flowtrace.Skip, snapshotReason(b.snap), facts)
	} else {
		s4.end(flowtrace.OK, "", facts)
	}
	return true
}

// prepareStep is S5: runtime disk, rclone version, then the destination (wake and connect). The local checks
// come first so a full disk or a broken rclone never wakes the NAS.
func (b *backupRun) prepareStep(ctx context.Context) bool {
	r := b.r
	first := b.firstLive()
	s5 := b.tr.start("S5", first.row.ID, "", nil)
	defer s5.endIfOpen(flowtrace.Fail, "aborted")
	data := map[string]any{}
	if code := r.runtimeFreeFault(); code != "" {
		data["fault"] = code
		s5.end(flowtrace.Fail, "local_disk", data)
		b.failAll(ctx, failTerm(code), false)
		return false
	}
	if _, ok := r.budgetOf(first.row).limit(rclone.StepLimitVersion); !ok {
		s5.end(flowtrace.Fail, "budget", data)
		b.failAll(ctx, budgetMissedTerminal(r.now()), false)
		return false
	}
	ver, verFault := r.d.Tool.CheckVersion(ctx, first.dir.Path)
	if verFault != "" {
		data["fault"] = verFault
		s5.end(flowtrace.Fail, "rclone_version", data)
		b.failAll(ctx, failTerm(verFault), false)
		return false
	}
	data["rclone_version"] = ver
	b.rcloneVersion = ver
	if ver != "" {
		for _, p := range b.live() {
			if !p.started {
				continue
			}
			r.warnWrite("rclone_version", p.row.ID, r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetRcloneVersion(ctx, p.row.ID, ver) }))
		}
	}
	stopped, err := r.prepareWithRetry(ctx, b.log, b.tgt)
	if err != nil {
		if stopped || ctx.Err() != nil {
			s5.end(flowtrace.Stop, "stop", data)
			b.abandonAll(ctx)
			return false
		}
		code := faults.CodeSYS13
		var fe *target.FaultError
		if asFault(err, &fe) && fe.Code != "" {
			code = fe.Code
		}
		data["fault"] = code
		data["err"] = err.Error()
		s5.end(flowtrace.Fail, "destination", data)
		b.failAll(ctx, failTerm(code), true)
		return false
	}
	b.prepared = true
	s5.end(flowtrace.OK, "", data)
	return true
}

// failTerm is a FAILED terminal with a fault code.
func failTerm(code string) store.Terminal {
	return store.Terminal{Status: string(status.Failed), StatusReason: "fault", FaultCode: ptrStr(code)}
}

// failAll ends every row not yet ended with term (one S7/S7f pair per row, so the trace shows each year).
func (b *backupRun) failAll(ctx context.Context, term store.Terminal, allowRetry bool) {
	for _, p := range b.live() {
		b.finishPass(ctx, p, term, allowRetry && faultRetryable(term), nil, "run_failed")
	}
}

// abandonAll ends every row not yet ended ABANDONED (stop or upgrade).
func (b *backupRun) abandonAll(ctx context.Context) {
	b.stopped = true
	for _, p := range b.live() {
		b.finishPass(ctx, p, store.Terminal{Status: string(status.Abandoned), StatusReason: b.r.stopReason()}, false, nil, "stop")
	}
}

// finishPass records a row that ends without (more of) its pass: S7 and S7f around the terminal write.
func (b *backupRun) finishPass(ctx context.Context, p *passRow, term store.Terminal, retry bool, detail map[string]any, why string) {
	s7 := b.tr.start("S7", p.row.ID, p.row.FY, map[string]any{"order": p.row.PassOrder, "position": p.pos, "of": len(b.rows), "ran": false})
	b.recordPass(ctx, p, term, retry, detail, map[string]any{"why": why})
	outcome, reason := passTraceOutcome(term, why)
	s7.end(outcome, reason, nil)
}

// recordPass is S7f: the terminal write of one row.
func (b *backupRun) recordPass(ctx context.Context, p *passRow, term store.Terminal, retry bool, detail map[string]any, traceData map[string]any) {
	s7f := b.tr.start("S7f", p.row.ID, p.row.FY, nil)
	if term.EndedAt.IsZero() {
		term.EndedAt = b.r.now()
	}
	if len(detail) > 0 && term.DetailPatch == "" {
		if bs, err := json.Marshal(detail); err == nil {
			term.DetailPatch = string(bs)
		}
	}
	wctx := ctx
	if ctx.Err() != nil {
		// spec 07 s6.13: the stop write uses a context that survives the stop.
		wctx = context.WithoutCancel(ctx)
	}
	err := b.r.finishTerminalRetry(wctx, p.row, term, retry)
	p.done = true
	if traceData == nil {
		traceData = map[string]any{}
	}
	traceData["status"] = term.Status
	traceData["status_reason"] = term.StatusReason
	if term.FaultCode != nil {
		traceData["fault"] = *term.FaultCode
	}
	if err != nil {
		// The worker backs off only when the row did not end: a refused status may have been written as the
		// FAILED fallback (finishTerminalRetry). A row that cannot be read back counts as not ended.
		if cur, gerr := b.r.d.Store.GetRun(wctx, p.row.ID); gerr != nil || !status.IsTerminal(status.Status(cur.Status)) {
			b.writeFailed = true
		}
		traceData["write_error"] = err.Error()
		s7f.end(flowtrace.Fail, "terminal_write", traceData)
		b.logPassEnd(p, term, retry, err)
		return
	}
	outcome, reason := passTraceOutcome(term, "")
	s7f.end(outcome, reason, traceData)
	b.logPassEnd(p, term, retry, nil)
}

// logPassEnd writes the one app-log line of a pass result (F2): status, reason, fault, the totals and the facts of
// the detail that the audit asks for (locked paths, deletions, stats). WARN unless the pass ended well.
func (b *backupRun) logPassEnd(p *passRow, term store.Terminal, retry bool, werr error) {
	lg := b.log
	if lg == nil {
		lg = b.r.d.Log
	}
	attrs := []any{applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, p.row.ID, applog.KeyFY, p.row.FY,
		"status", term.Status, "reason", term.StatusReason, "retry", retry}
	if term.FaultCode != nil {
		attrs = append(attrs, "fault", *term.FaultCode)
	}
	if p.started && p.row.StartedAt != nil && !term.EndedAt.IsZero() {
		attrs = append(attrs, "duration_s", int64(term.EndedAt.Sub(*p.row.StartedAt)/time.Second))
	}
	for _, kv := range []struct {
		k string
		v *int64
	}{{"files_transferred", term.FilesTransferred}, {"bytes_transferred", term.BytesTransferred}, {"files_deleted", term.FilesDeleted},
		{"planned_deletes", term.PlannedDeletes}, {"dest_files", term.DestFiles}, {"errors", term.Errors}} {
		if kv.v != nil {
			attrs = append(attrs, kv.k, *kv.v)
		}
	}
	if term.DetailPatch != "" {
		var d struct {
			LockedCount int   `json:"locked_count"`
			StatsKnown  *bool `json:"stats_known"`
			Deletions   *struct {
				Files     int64 `json:"files"`
				OverLimit bool  `json:"over_limit"`
			} `json:"deletions"`
		}
		if json.Unmarshal([]byte(term.DetailPatch), &d) == nil {
			if d.LockedCount > 0 {
				attrs = append(attrs, "locked_count", d.LockedCount)
			}
			if d.StatsKnown != nil {
				attrs = append(attrs, "stats_known", *d.StatsKnown)
			}
			if d.Deletions != nil {
				attrs = append(attrs, "deletions_files", d.Deletions.Files, "deletions_over_limit", d.Deletions.OverLimit)
			}
		}
	}
	if werr != nil {
		attrs = append(attrs, "write_error", werr.Error())
	}
	switch {
	case werr != nil:
		lg.Error("pass end", attrs...)
	case status.Status(term.Status) == status.Success || status.Status(term.Status) == status.SkippedFiles:
		lg.Info("pass end", attrs...)
	default:
		lg.Warn("pass end", attrs...)
	}
}

// passTraceOutcome maps a row's terminal to a trace outcome and reason.
func passTraceOutcome(term store.Terminal, why string) (string, string) {
	reason := term.StatusReason
	if term.FaultCode != nil && *term.FaultCode != "" {
		reason = *term.FaultCode
	}
	if why != "" && reason == "" {
		reason = why
	}
	switch status.Status(term.Status) {
	case status.Success:
		if term.StatusReason == "nothing_to_do" {
			return flowtrace.Skip, "nothing_to_do"
		}
		return flowtrace.OK, ""
	case status.SkippedFiles:
		return flowtrace.OK, ""
	case status.Abandoned:
		return flowtrace.Stop, nonEmpty(term.StatusReason, "stop")
	case status.Blocked:
		return flowtrace.Block, nonEmpty(reason, "blocked")
	case status.Missed:
		return flowtrace.Skip, nonEmpty(term.StatusReason, "missed")
	}
	return flowtrace.Fail, nonEmpty(reason, strings.ToLower(term.Status))
}

func nonEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// mergeAll merges patch into detail_json of every live row except skip.
func (b *backupRun) mergeAll(ctx context.Context, patch map[string]any, skip int64) {
	bs, err := json.Marshal(patch)
	if err != nil {
		return
	}
	for _, p := range b.live() {
		if p.row.ID == skip {
			continue
		}
		id := p.row.ID
		if err := b.r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.MergeDetail(ctx, id, string(bs)) }); err != nil {
			b.log.Warn("detail write failed", applog.KeyRunID, id, "err", err.Error())
		}
	}
}

// onPanic ends every open row FAILED (AAM-SYS-13); the deferred close-out then releases the snapshot.
func (b *backupRun) onPanic(ctx context.Context, p any) {
	b.r.d.Log.Error("backup run panicked", applog.KeyEvent, applog.EvRunEnd, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
	b.tr.closeAll(flowtrace.Fail, "panic")
	wctx := context.WithoutCancel(ctx)
	for _, pr := range b.live() {
		b.finishPass(wctx, pr, failTerm(faults.CodeSYS13), false, map[string]any{"panic": fmt.Sprint(p)}, "panic")
	}
}

// closeOut is S8, S9 and S10. It runs once, on every exit path.
func (b *backupRun) closeOut(ctx context.Context) {
	r := b.r
	wctx := context.WithoutCancel(ctx)
	defer func() {
		if p := recover(); p != nil {
			r.d.Log.Error("backup run close-out panicked", "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			if b.snap != nil {
				_ = b.snap.Release(wctx)
			}
		}
	}()
	if b.paused {
		// Paused by the clock at S2: the rows wait in the queue; nothing was taken, woken or started, so there is
		// no year step, no purge, no shutdown and no ping.
		return
	}
	// Rows still open (an early return that forgot one) end FAILED, so none stays RUNNING.
	for _, p := range b.live() {
		b.finishPass(wctx, p, failTerm(faults.CodeSYS13), false, nil, "not_ended")
	}
	items := b.batch.all()
	last := b.rows[len(b.rows)-1].row
	if len(items) > 0 {
		last = items[len(items)-1].row
	}

	// S8: year step.
	s8 := b.tr.start("S8", last.ID, "", nil)
	var retired []string
	for _, it := range items {
		if it.info.RetiredFY != "" {
			retired = append(retired, it.info.RetiredFY)
		}
	}
	if b.cfg == nil || b.cfg.Source.Mode != fy.ModeFY {
		s8.end(flowtrace.Skip, "not_fy_mode", nil)
	} else {
		s8.end(flowtrace.OK, "", map[string]any{"retired": retired, "fy_actions_allowed": b.clockKind == "" || b.fyActions,
			"rule": "previous year retires on a SUCCESS pass started on or after 1 April with a clean full comparison (fy.OnGoodRun, P84)"})
	}

	// S9: finish.
	s9 := b.tr.start("S9", last.ID, "", nil)
	d9 := map[string]any{}
	if b.snap != nil && !b.snap.FromDrive() {
		if err := b.snap.Release(wctx); err != nil {
			d9["snapshot_release_error"] = err.Error()
		} else {
			d9["snapshot_deleted"] = b.snap.ID()
		}
	}
	stopped := b.stopped || ctx.Err() != nil
	d9["purge"] = b.purge(ctx, stopped)
	if !stopped && b.tgt != nil {
		r.endOccurrenceIfComplete(wctx, last)
		if got, err := r.d.Store.GetRun(wctx, newestRowID(b.rowsAsRuns())); err == nil {
			var d struct {
				Shutdown any `json:"shutdown"`
			}
			if json.Unmarshal([]byte(got.DetailJSON), &d) == nil && d.Shutdown != nil {
				d9["shutdown"] = d.Shutdown
			}
		}
	} else {
		d9["shutdown"] = "skipped: stop"
	}
	switch {
	case d9["snapshot_release_error"] != nil:
		s9.end(flowtrace.Fail, "snapshot_release", d9)
	case stopped:
		s9.end(flowtrace.Stop, "stop", d9)
	default:
		s9.end(flowtrace.OK, "", d9)
	}

	// S10: notify. Each row reached notify when it was recorded (S7f), so a power cut later in the run cannot lose
	// its incident; S10 reports what notify said for each row and sends the healthcheck ping.
	s10 := b.tr.start("S10", last.ID, "", nil)
	var notified []map[string]any
	nerr := 0
	if r.d.Notify != nil {
		for _, it := range items {
			e := map[string]any{"run": it.row.ID, "status": it.row.Status, "notified_at": "S7f"}
			if it.notifyErr != nil {
				e["err"] = it.notifyErr.Error()
				nerr++
			}
			if it.info.Followup != nil {
				e["retry_row"] = it.info.Followup.ID
			}
			notified = append(notified, e)
		}
		if rows, err := r.d.Store.RowsForOccurrence(wctx, last.Job, last.Target, last.ScheduledFor); err == nil && allTerminal(rows) {
			if occurrenceGood(rows) {
				r.d.Notify.Ping(wctx, notify.PingSuccess)
			} else {
				r.d.Notify.Ping(wctx, notify.PingFail)
			}
		}
	}
	if nerr > 0 {
		s10.end(flowtrace.Fail, "notify_error", map[string]any{"rows": notified})
	} else {
		s10.end(flowtrace.OK, "", map[string]any{"rows": notified})
	}
}

func (b *backupRun) rowsAsRuns() []store.Run {
	out := make([]store.Run, 0, len(b.rows))
	for _, p := range b.rows {
		out = append(out, p.row)
	}
	return out
}

// purge removes old NAS versions once per run, after the passes, only on a confirmed clock (ARCHITECTURE s7,
// s11) and only when the destination was reached and the run was not stopped.
func (b *backupRun) purge(ctx context.Context, stopped bool) map[string]any {
	purger, ok := b.tgt.(target.VersionsPurger)
	switch {
	case b.tgt == nil || !ok:
		return map[string]any{"ran": false, "why": "not_applicable"}
	case stopped:
		return map[string]any{"ran": false, "why": "stop"}
	case !b.prepared:
		return map[string]any{"ran": false, "why": "destination_not_reached"}
	case !b.targetOK:
		// SAFE-2: a destination whose marker is not this install's is not written to, purge included (R1-6).
		return map[string]any{"ran": false, "why": "marker_not_confirmed"}
	}
	if allowed, why := guard.PurgeAllowed(b.clockKind); !allowed {
		return map[string]any{"ran": false, "why": why}
	}
	if err := purger.PurgeVersions(ctx); err != nil {
		b.log.Warn("versions_purge_failed", "err", err.Error())
		return map[string]any{"ran": true, "err": err.Error()}
	}
	return map[string]any{"ran": true}
}
