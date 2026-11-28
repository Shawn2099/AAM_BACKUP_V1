# 08 internal/core/sched - the 60-second tick: heartbeat, due evaluation, MISSED/superseding, enqueue, wake

## s1 Purpose and scope

One goroutine that runs every `TickInterval`, never waits on a job, and turns wall-clock time into QUEUED run rows
(03 s18.2). It writes `run\heartbeat` (03 s10.3), honours `StartupGrace` and `maintenance.flag` (03 s10.4),
expires `allow_deletes` decisions, triggers release of due incident holds (03 s18.10 case c), evaluates every
enabled (job, target) of the job table, writes ONE MISSED gap row for skipped occurrences, supersedes waiting rows,
computes the expected passes (03 s18.7) and asks the runner to write the occurrence and wake a worker.

Implements D2 (no scheduler library), F01 (keyed by (job, target)), F02 (all pass rows up front), F04 (install
floor), F18b (superseding), F35 (schedule-change floor), F36 (start grace), E-16, E-17, architecture s6.3 clock
jumps (no relative timers for schedule decisions).

Layer L3 (may import runner, store, fy, schedule, status, config, paths, notify).

## s2 Files

- `internal/core/sched/tick.go` - Ticker loop, Tick(now) one evaluation, candidate ordering (L3)
- `internal/core/sched/jobs.go` - the job table (L3)
- `internal/core/sched/heartbeat.go` - heartbeat write, maintenance.flag read (L3)
- `internal/core/sched/tick_test.go`, `property_test.go` - TCK-*

## s3 Public API

```go
type Deps struct {
    Store    *store.DB
    Runner   *runner.Runner
    Notify   *notify.Notifier
    Paths    paths.Paths
    Config   func() *config.Config   // current config (hot reload safe)
    Now      func() time.Time        // composition clock (AAM_FAKE_NOW in testseams)
    Uptime   func() time.Duration    // monotonic time since service start (not wall clock)
    PID      int
    BootID   string                  // system boot time RFC 3339, computed once by app
    Log      *slog.Logger
}
func New(d Deps) *Scheduler
func (s *Scheduler) Run(ctx context.Context)            // loop until ctx done; first Tick immediately
func (s *Scheduler) Tick(ctx context.Context) TickReport // one evaluation; used by Run and tests
type TickReport struct {
    HeartbeatErr error
    Skipped      string          // "" | "startup_grace" | "maintenance_flag"
    Enqueued     []Occ           // (job, target, scheduled_for, row ids)
    GapRows      []Occ
    Errors       []error
}
type JobRow struct {
    Job, Target string
    Worker      string                       // "heavy" | "light"
    Spec        func(*config.Config) string  // schedule text (config key or constant)
    Enabled     func(*config.Config) bool
    Budget      func(*config.Config) time.Duration   // 0 = no budget (deadline_at NULL)
    HasMissed   bool                         // job may get MISSED rows (03 s4.1)
}
func Jobs() []JobRow                                   // the fixed table, s6.1 order
func WriteHeartbeat(p paths.Paths, now time.Time, pid int, bootID string) error // heartbeat.go: step 1 of every Tick, and `app` while it waits for the lock (26 s6.2 step 6)
```

Callers: `app` (New, Run in the service), `cli run` foreground does not start the tick, tests (Tick).
`web` and `cli status` use `Jobs()` to list targets and next run times.

### s3.1 Required from other modules

| Function (proposed name; the owning spec may rename, semantics binding) | Module | Use |
|---|---|---|
| `store.ExpireDecisions(ctx, now) (int, error)` | store (02) | step 2: OPEN `allow_deletes` with `expires_at <= now` -> EXPIRED |
| `notify.ReleaseDueHolds(ctx, now) (int, error)` | notify (14) | step 2: case (c) of 03 s18.10. Must not do network I/O on the caller goroutine: it marks incidents and hands sending to the light worker. Must return within 2 s. |
| `store.GetSetting(ctx, key) (string, bool, error)` | store | `installed_at`, `schedule_changed_at:<job>:<target>`, `baseline_since:<target>`, the four fy keys |
| `store.SetSetting(ctx, key, value) error` | store | first-sight floor (s6.4 step 3) |
| `store.HasRowsFor(ctx, job, target, scheduledFor) (bool, error)` | store | any row with that key (03 s3.2 index `runs_occ`) |
| `store.NewestScheduledFor(ctx, job, target, "scheduled") (*time.Time, error)` | store | newest `scheduled_for` of rows with `trigger='scheduled'` |
| `store.HasGoodSince(ctx, target, since) (bool, error)` | store | first-upload state (03 s3.7 `baseline_since`, [E-09]) |
| `runner.EnqueueOccurrence(ctx, runner.OccurrenceWrite) (runner.OccurrenceResult, error)` | runner (07) | one writer transaction: gap row, superseding, deletion of waiting retry rows, re-pointing of held follow-ups, fy Init settings, QUEUED rows; then wakes the worker |
| `runner.Wake()` | runner | non-blocking wake (buffered channel of 1) when nothing was written but a worker should look again (not normally needed: EnqueueOccurrence wakes) |
| `fy.EffectivePrev`, `fy.ExpectedPasses` | fy (05) | step 7 |
| `schedule.Parse`, `schedule.Latest`, `schedule.Between` | schedule (06) | steps 3-5 |
| `paths.Heartbeat()`, `paths.MaintenanceFlag()` | paths (28) | files |
| `buildinfo.Version` | buildinfo | heartbeat |

`runner.OccurrenceWrite` fields (owned by spec 07, listed here so both specs agree):
`Spec OccurrenceSpec{Job, Target, ScheduledFor, Trigger ("scheduled"), EnqueuedAt, DeadlineAt *time.Time, Passes []fy.Pass, SettingsInit []fy.Setting}, Gap *GapRow{ScheduledFor, MissedCount}, Supersede bool`.
With `Supersede`, inside the same transaction: QUEUED rows of (job, target) with `trigger='scheduled'` and
`scheduled_for < ScheduledFor` become MISSED (`status_reason=superseded`, `detail.superseded_by=<first new row id>`,
`ended_at=now`) for jobs with `HasMissed`, or are deleted for light jobs; QUEUED rows of (job, target) with
`trigger='retry'` are deleted; open incidents whose `followup_run_id` is a deleted row get `followup_run_id` = the
new row of the same fy (else the first new row) (PROPOSED-ADD behaviour, s15).

## s4 Data owned

| Item | Ref | Access |
|---|---|---|
| `Root\run\heartbeat` | 03 s10.3 | writes (owner) |
| `Root\run\maintenance.flag` | 03 s10.4 | reads only (setup writes, app deletes) |
| `runs` rows QUEUED / MISSED gap / MISSED superseded | 03 s3.2 | written through runner.EnqueueOccurrence |
| `settings.schedule_changed_at:<job>:<target>` | 03 s3.7 | reads; writes only the first-sight value (s6.4 step 3, PROPOSED-ADD writer) |
| `settings.installed_at`, `baseline_since:<t>`, fy keys | 03 s3.7 | reads |
| `decisions.state` OPEN -> EXPIRED | 03 s3.3 | through store.ExpireDecisions |

## s5 States and transitions

The scheduler has two in-memory modes per process: `grace` (uptime < StartupGrace) and `normal`. No persisted state
of its own: everything else is derived from the DB on each tick (so a reboot or a clock jump never loses state).
In-memory only: `lastEmptyLogged map[occKey]bool`, `lastFlagLogged string` (log de-duplication).

## s6 Algorithms

### s6.1 Job table (jobs.go), fixed order

| # | Job | Target | Worker | Spec source | Enabled when | Budget (deadline_at = scheduled_for + budget) | HasMissed |
|---|---|---|---|---|---|---|---|
| 1 | backup | cloud | heavy | `cloud.schedule` | always (the `[cloud]` table is required) | `cloud.max_hours`; `FirstUploadSessionHours` if cloud is in first-upload state at enqueue | yes |
| 2 | backup | nas | heavy | `nas.schedule` | `[nas]` table present | `nas.max_hours`; `FirstUploadSessionHours` if first-upload | yes |
| 3 | weekly_audit | cloud | heavy | `jobs.weekly_audit` | always | `jobs.audit_max_hours` | yes |
| 4 | weekly_audit | nas | heavy | `jobs.weekly_audit` | `[nas]` present | `jobs.audit_max_hours` | yes |
| 5 | maintenance | `""` | light | `MaintenanceSchedule` | always | `LightJobWindow` (12 h) | no |
| 6 | weekly_report | `""` | light | `WeeklyReportSchedule` | `jobs.weekly_report` | `LightJobWindow` (12 h) | no |
| 7 | monthly_report | `""` | light | `MonthlyReportSchedule` | `jobs.monthly_report` | `LightJobWindow` (12 h) | no |

First-upload state of target T (03 s3.7 `baseline_since`): `baseline_since:<T>` present and
`!store.HasGoodBackupSince(T, baseline_since)`. Missing `baseline_since` = not in first-upload state.

`weekly_audit` is per target (rows 3, 4): its incidents are per target (03 s7.2 `audit:nas:-:...`), its pass set is
"the backup pass set for that target" (03 s18.11) and its rows carry the target. Errata candidate EC-TCK-1:
03 s1 says "non-target jobs use target ''", which does not cover the audit explicitly; config save must write
`schedule_changed_at:weekly_audit:cloud` and `...:nas` when `jobs.weekly_audit` changes.

Pass set per job: backup and weekly_audit: `fy.ExpectedPasses` (s6.4 step 7); light jobs: one pass `{FY:"", Order:0}`.

### s6.2 Run(ctx)

1. Call `Tick` once immediately, then every `TickInterval` from a `time.Ticker`. The ticker only paces evaluation;
   no schedule decision depends on elapsed time between ticks.
2. Each Tick runs inside `recover()`: a panic is logged (event `panic`, ERROR, stack) and the loop continues.
3. Stop when ctx is done (service stop): no new enqueue after cancel (check `ctx.Err()` before each enqueue).

### s6.3 Tick(ctx) - steps (03 s18.2)

`now := Now()` once per tick; all comparisons in this tick use that value.

1. **Heartbeat.** Write `{"at":"<now RFC3339 IST>","pid":<PID>,"version":"<Version>","boot_id":"<BootID>"}` + `\n` to
   `heartbeat.tmp` in `Root\run`, then rename over `heartbeat` (atomic replace; on Windows `os.Rename` replaces).
   Failure: log ERROR event `tick` (field `error`), keep going (the watchdog kills after `HeartbeatStaleKill` if this
   never recovers).
2. **Grace.** If `Uptime() < StartupGrace`: return `Skipped=startup_grace`. Uptime is monotonic, so a wall-clock
   jump neither shortens nor extends the grace.
3. **Maintenance flag.** Read `maintenance.flag` (s6.5). If fresh: return `Skipped=maintenance_flag`.
4. **Expiry and holds.** `store.ExpireDecisions(now)`; `notify.ReleaseDueHolds(now)`. An error is logged
   (`tick`, ERROR) and the tick continues.
5. **Candidates.** For each row of `Jobs()` with `Enabled(cfg)`: run s6.4. Collect the candidates that reach the
   enqueue step.
6. **Order.** Enqueue candidates in ascending `due`; ties keep the job-table order (so after a long outage the
   older occurrence enters the FIFO first).
7. Return the report. One tick enqueues at most one occurrence per (job, target).

### s6.4 Evaluating one (job, target)

1. `spec := schedule.Parse(row.Spec(cfg))` (config already validated; an error here is logged ERROR and the row is
   skipped). `due := schedule.Latest(spec, now)`.
2. **Floor.** `inst := installed_at` (parsed). `chg := schedule_changed_at:<job>:<target>` (parsed, may be absent).
   `floor := max(inst, chg)`.
   - `installed_at` absent or unparsable: log ERROR once per process (`tick`, field `problem=installed_at`) and use
     `inst = process start wall time` (`now - Uptime()` at the first tick, kept in memory). Nothing due before the
     service started fires; nothing is marked MISSED for the unknown past.
3. **First sight (PROPOSED-ADD).** If `chg` is absent and `store.HasAnyRow(job, target)` is false, write `schedule_changed_at:<job>:<target> = now`, log INFO `enqueue` `first_sight`, and use it
   as `chg` for this evaluation. This stops a NAS table added months after install (or a report switched on) from
   producing one MISSED row covering every night since install. At a fresh install it only loses occurrences that
   fall inside the first `StartupGrace` after `installed_at` (setup enqueues the first upload manually anyway).
4. If `!due.After(floor)` (due <= floor): next row. (F04 install day, F35 schedule change.)
5. If `store.OccurrenceExists(job, target, due)`: next row (E-16: recovery of an existing occurrence belongs to the
   sweep and retry rules).
6. `last, ok := store.LastScheduled(job, target)`. If ok and `!due.After(last)` (due <= last): next row. This is the
   backward-clock-jump rule ("a backward jump fires nothing") and also protects occurrences covered by an earlier
   gap row (they have no row of their own). Errata candidate EC-TCK-2: 03 s18.2 has no explicit `due <= last` test;
   without it a backward jump re-fires an occurrence that a gap row already counted.
7. **Gap.** `from := max(last (if ok), floor)`. `(first, n) := schedule.Between(spec, from, due)`.
   - `n > 0` and `row.HasMissed`: Gap = `{ScheduledFor: first, MissedCount: n}` (one MISSED row, `status_reason=gap`,
     `trigger=scheduled`, fy `''`, `detail.missed_count=n`, `ended_at=now`). Log `missed` WARN with count.
   - `n > 0` and not HasMissed (light jobs): no row; log `missed` INFO with count (MISSED is not a status of light
     jobs, 03 s4.1; errata candidate EC-TCK-3).
   Occurrences in `(from, due)` have no rows by construction (every enqueued occurrence moves `last`), so no
   per-occurrence existence check is needed.
8. **Budget.** `budget := row.Budget(cfg)`; for backup rows evaluate the first-upload state now (enqueue time,
   03 s18.4). `deadline := due + budget` (nil when budget 0).
9. **Passes.** Backup/audit: read the four fy settings of `(target, fy.Of(now).Prev())`, `e := fy.EffectivePrev(target,
   now, stored, installedAt, fycfg)`; log `e.Problems` (WARN `enqueue`); `passes, err := fy.ExpectedPasses(fycfg, now, e)`.
   err: log ERROR `enqueue` and skip this row (nothing written, including no gap row). Light jobs: `[{"",0}]`.
   Note: the pass set uses `now` (enqueue time), not `due` (03 s18.7 "at enqueue time `now`").
10. **Empty pass set.** Cannot happen with the current rules (current FY always present). If it does: write nothing
    (not even the gap row: the gap row and QUEUED rows are one unit, otherwise the next tick would count the same gap
    again), log WARN `enqueue` once per (job, target, due).
11. **Enqueue.** `runner.EnqueueOccurrence({Job, Target, ScheduledFor: due, Trigger: scheduled, EnqueuedAt: now,
    DeadlineAt: deadline, Passes, SettingsInit: e.Init, Gap, Supersede: true, Worker: row.Worker})`. Steps 7-11 are
    one writer transaction inside the runner. Error (DB busy after `busy_timeout`, disk full): log ERROR `enqueue`,
    nothing is written, the next tick retries the same evaluation (idempotent: step 5 and step 6 see no new row).
12. Log INFO `enqueue` with job, target, scheduled_for, pass count, deadline.

A due occurrence whose deadline has already passed (server was off longer than `max_hours`) is still enqueued; the
runner ends each pass `MISSED/budget` at the head of the queue (03 s18.4). The tick does not shortcut this.

### s6.5 maintenance.flag

1. `Lstat`: not found -> no flag. Other Lstat error -> treat as no flag, log ERROR `tick` (a stuck "no backups" state
   is worse than one enqueue during maintenance; the upgrade stops the service anyway).
2. Read and parse JSON (03 s10.4). `created_at` parsed -> `ts`; else `ts = mtime`.
3. `age := now - ts`. Fresh iff `age < MaintenanceFlagMaxAge` and `age > -MaintenanceFlagMaxAge` (a flag "from the
   future" after a backward clock jump counts as fresh only within the same bound).
4. Not fresh: ignored; log WARN `tick` `maintenance_flag_ignored` once per distinct `ts` per process.
5. The tick never deletes the flag (app does at startup step 7).

### s6.6 Clock jumps (no relative timers)

| Event | Effect |
|---|---|
| forward jump by D | `due` = latest occurrence of the jumped time; the skipped occurrences become one gap row (step 7); one occurrence fires. The runner's clock check (spec 27) FAILs it if Google says the clock is wrong. |
| backward jump | `due` <= `last` -> nothing fires (step 6) until real time passes `last`. |
| backward jump after a forward jump was corrected | occurrences enqueued at the wrong future time block new occurrences until that future time is reached (see s15 OQ-TCK-1). |
| jump across `installed_at` / `schedule_changed_at` | floor still applies; occurrences at or before the floor never fire |
| system sleep/hibernate | same as a forward jump |

## s7 External commands and system calls

File I/O only: create/rename `run\heartbeat.tmp` -> `run\heartbeat`; Lstat/read `run\maintenance.flag`.

| Error | Handling |
|---|---|
| heartbeat write/rename fails (disk full, ACL) | ERROR log, tick continues |
| flag unreadable | s6.5 step 1 |

## s8 Config keys and constants used

| Name | Use |
|---|---|
| `cloud.schedule`, `nas.schedule`, `jobs.weekly_audit` | specs |
| `cloud.max_hours`, `nas.max_hours`, `jobs.audit_max_hours` | budgets |
| `jobs.weekly_report`, `jobs.monthly_report`, `[nas]` presence | enabled |
| `source.mode`, `fy.overlap_activate_on`, `fy.old_year_deadline` | fy.Config |
| `TickInterval` (60 s), `StartupGrace` (3 min), `MaintenanceFlagMaxAge` (2 h) | s6.2, s6.3, s6.5 |
| `FirstUploadSessionHours` (10 h) | budget in first-upload state |
| `WeeklyReportSchedule`, `MonthlyReportSchedule`, `MaintenanceSchedule` | light job specs |

## s9 Logging and events

| Event | Level | When | Fields |
|---|---|---|---|
| `tick` | DEBUG | every tick | `skipped`, `enqueued` count |
| `tick` | ERROR/WARN | heartbeat failure, flag problems, installed_at missing | `error`, `problem` |
| `enqueue` | INFO | occurrence written; `first_sight` | job, target, `scheduled_for`, `passes`, `deadline_at` |
| `enqueue` | WARN/ERROR | fy problems, empty pass set, enqueue failure | job, target, `error` |
| `missed` | WARN (heavy) / INFO (light) | gap found | job, target, `scheduled_for`, `missed_count` |
| `superseded` | INFO | logged by runner inside EnqueueOccurrence | ids |
| `panic` | ERROR | recovered panic | `stack` |

No Event Log writes, no notifications raised directly: MISSED rows are terminal rows; runner/notify handle their
WARNING `AAM-RUN-06` and deferral (03 s7.4) when the runner reports the gap row's end. Requirement on spec 07:
`EnqueueOccurrence` calls the terminal path (notify.OnRunEnd) for the gap row and each superseded row after commit.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| crash / power loss mid-tick | the enqueue transaction is atomic; on restart the next tick re-evaluates and either sees the rows (step 5/6) or writes them |
| clock jump forward/back | s6.6 |
| runtime disk full | heartbeat fails (logged); enqueue tx fails (logged, retried next tick); watchdog kills after 30 min stale heartbeat |
| SMB flap, rclone hang | not seen by the tick (it never waits on jobs) |
| DB locked/busy | store busy_timeout 10 s; failure -> that row skipped this tick, retried next |
| config invalid | the service does not start (app); a hot reload that fails validation keeps the previous config (config spec) |
| secrets unreadable | not used by the tick |
| maintenance.flag stale | ignored (s6.5) |

## s11 Security notes

The heartbeat contains no secrets. The tick runs as the service identity; `run\` ACL per 03 s10.1.

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| SQL text | store |
| running jobs, sweep, retry rows, budget-MISSED | runner |
| mail, incidents | notify |
| schedule math | schedule |
| FY rules | fy |
| deleting maintenance.flag | app |

## s13 Tests

Unit/component tests use `testsupport/tempenv` (real SQLite in a temp dir), `testsupport/fakeclock`, a real
`runner.EnqueueOccurrence` and a fake notify (`ReleaseDueHolds` counter).

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| TCK-001 | component | heartbeat format and atomic write | one tick | file = one JSON line with at/pid/version/boot_id; no `.tmp` left | M1 |
| TCK-002 | component | heartbeat failure does not stop the tick | `run\` read-only | HeartbeatErr set, evaluation still happens | M1 |
| TCK-003 | component | startup grace boundary | Uptime 2m59s / 3m00s | skipped / evaluated | M1 |
| TCK-004 | component | grace uses monotonic uptime | wall clock jumps back 1 h during grace | grace ends at uptime 3 min | M1 |
| TCK-005 | component | maintenance flag fresh / stale / future / unparsable created_at (mtime fresh) | created_at now-1h59m, now-2h, now+1h, `x` | skipped, evaluated+WARN once, skipped, skipped | M1 |
| TCK-006 | component | stale flag logged once | 5 ticks | one WARN | M1 |
| TCK-007 | component | expiry and hold release called each normal tick, not in grace | - | counters | M2 |
| TCK-010 | component | job table rows | config with and without `[nas]`, reports off | enabled rows exactly per s6.1 | M1 |
| TCK-011 | component | install day fires nothing early (F04) | installed 17:00, cloud daily 18:00, ticks 17:00..17:59 | no rows; at 18:00 one occurrence | M1 |
| TCK-012 | component | occurrence exactly at installed_at | installed 18:00:00, due 18:00:00 | not enqueued (due <= floor) | M1 |
| TCK-013 | component | schedule change fires nothing at once (F35) | 18:00 -> 17:00 saved at 17:30 | no row at 17:30; next at tomorrow 17:00; no MISSED row | M1 |
| TCK-014 | component | schedule change to later today | 18:00 -> 19:00 at 17:30 | fires at 19:00 | M1 |
| TCK-015 | component | existing occurrence is not re-enqueued (E-16) | rows for due exist with ABANDONED + retry | nothing written | M1 |
| TCK-016 | component | gap row | last d0 18:00, now d3 18:30 | one MISSED gap row scheduled_for d1 18:00 missed_count 2; QUEUED rows for d3 | M1 |
| TCK-017 | component | gap floored at schedule change | change at d2 12:00, last d0 | one gap row (d2 18:00, missed_count 1); see note below the table | M1 |
| TCK-018 | component | backward jump fires nothing | after TCK-016, clock to d2 20:00 | nothing; then to d4 18:00 -> one occurrence, no gap | M1 |
| TCK-019 | component | gap-covered occurrence not re-fired | gap covering d1,d2; clock back to d2 18:30 | nothing (due d2 <= last d3) | M1 |
| TCK-020 | component | superseding scheduled rows (F18b) | QUEUED scheduled d1 rows still waiting at d2 18:00 | d1 rows MISSED/superseded with superseded_by = first d2 row id | M1 |
| TCK-021 | component | waiting retry rows deleted (E-17) | QUEUED retry row (transport) of d1 | deleted; held incident's followup_run_id re-pointed to the d2 row | M2 |
| TCK-022 | component | manual QUEUED rows untouched | QUEUED manual row | unchanged | M1 |
| TCK-023 | component | light job gap: no MISSED row | maintenance missed 3 days | one QUEUED maintenance row; no MISSED row; INFO log | M1 |
| TCK-024 | component | light job superseding deletes | older QUEUED weekly_report | deleted | M1 |
| TCK-025 | component | budget normal / first-upload | cloud max_hours 6; baseline_since set and no good run | deadline due+6h / due+10h | M3 |
| TCK-026 | component | weekly_audit per target | nas present | two occurrences, target cloud and nas, deadline +8 h | M6 |
| TCK-027 | component | FY passes at enqueue (F02) | fy mode, 2027-04-01 18:00, prev active | 2 QUEUED rows same scheduled_for, pass_order 0 and 1, fy names; Init settings written in the same tx | M4 |
| TCK-028 | component | held previous FY | fy_state held | 1 row | M4 |
| TCK-029 | component | candidate order after outage | nas due d1 01:00, cloud due d0 18:00 at the same tick | cloud occurrence first (lower ids) | M1 |
| TCK-030 | component | enqueue failure retried | runner returns error once | nothing written; next tick writes it; no double gap | M1 |
| TCK-031 | component | first-sight floor (PROPOSED) | `[nas]` added 100 days after install, no rows | no MISSED row; schedule_changed_at:backup:nas written; fires at the next 01:00 | M3 |
| TCK-032 | component | installed_at missing | - | ERROR once; nothing older than process start fires | M1 |
| TCK-033 | component | forward jump 3 days then correct | as s6.6 rows 1 and 3 | documented behaviour holds | M1 |
| TCK-034 | component | ctx cancelled | cancel before enqueue | nothing written | M1 |
| TCK-035 | component | panic recovery | fake store panics once | logged, next tick runs | M1 |
| TCK-201 | property | both targets together, random reboots and clock jumps (F01, F02) | seeded random run of 120 simulated days: cloud daily 18:00/6 h, nas daily 01:00/4 h, audit weekly sun 06:00 (both targets), reports and maintenance; fy mode across an April 1 (prev active then retired); events each simulated minute with probability: reboot (new Scheduler, Uptime reset, real `runner.Sweep`), clock jump forward 1 min..10 days, backward 1 min..2 days, config schedule change (writes schedule_changed_at), crash of the running pass; a fake executor takes the head QUEUED row (store queue order) and ends it with a scripted status (good, FAILED transport with retry row, PARTIAL) after random simulated minutes | after quiescence: (1) every occurrence time o of each (job, target) with floor(o) < o <= final wall time is covered exactly once: either it has rows with scheduled_for = o, or it lies inside exactly one gap row's [scheduled_for, + missed_count occurrences); (2) no occurrence <= its floor has a scheduled row; (3) for each enqueued occurrence and each expected pass fy, the chain of rows (same job, target, scheduled_for, fy) ordered by id has a terminal last row and every earlier row is ABANDONED or FAILED-with-retry; (4) no (job, target, scheduled_for, fy) has two non-retry rows; (5) cloud and nas never mask each other (each target's coverage checked separately); seed printed on failure | M1 (FY part M4) |
| TCK-202 | property | install day and schedule changes | 1,000 random install times and change times | no scheduled row with scheduled_for <= floor; first row is the first occurrence > floor | M1 |
| TCK-203 | property | idempotence | run Tick twice with the same now | second tick writes nothing | M1 |

TCK-017 expected value, stated plainly: floor = d2 12:00, last = d0 18:00, due = d3 18:00, `from = max = d2 12:00`,
occurrences strictly between: d2 18:00 -> gap row (d2 18:00, missed_count 1).

## s14 Mutation-check targets

- step 4 `!due.After(floor)` vs `due.Before(floor)` (TCK-012).
- step 6 removed, or `!due.After(last)` vs `due.Before(last)` (TCK-018/019, TCK-201).
- gap `from` = `last` only (ignoring floor) (TCK-017, TCK-013).
- superseding scheduled vs retry swapped (TCK-020/021).
- grace `<` vs `<=` (TCK-003); flag `<` vs `<=` at 2 h (TCK-005).
- candidate ordering removed (TCK-029).
- pass set computed from `due` instead of `now` (TCK-027 with due on Mar 31 and enqueue on Apr 1).

## s15 UNVERIFIED items and open questions

- OQ-TCK-1: after a forward clock jump that was later corrected, rows with a future `scheduled_for` block new
  occurrences until that time passes, and the watchdog's overdue check (last good `started_at` in the future) does
  not alert. Proposed mitigation for Opus: if `last > now + StartupGrace`, log ERROR `tick` `future_rows` every hour
  and show a dashboard banner; never auto-delete rows. Not implemented by this spec until decided.
- PROPOSED-ADD (behaviour, no new name): first-sight write of `schedule_changed_at:<job>:<target>` by the tick
  (s6.4 step 3) and by config save when a job becomes enabled.
- PROPOSED-ADD (behaviour): re-pointing `incidents.followup_run_id` when a waiting retry row is deleted (s3.1).
- EC-TCK-1 (weekly_audit per target), EC-TCK-2 (`due <= last`), EC-TCK-3 (no MISSED rows for light jobs).
- Open: should `weekly_audit` of a target in first-upload state be enqueued at all (it will report large
  differences)? 03 is silent; this spec enqueues it. Opus to decide (an audit verdict rule in spec 13 may be enough).
- No UNVERIFIED tool facts.
