# 02 internal/store - the SQLite database: open, auto-restore, migrations, every query

## s1 Purpose and scope

`internal/store` is the only package that imports `modernc.org/sqlite` and the only place with SQL text.
It opens `Root\aam.db` with a writer pool and a reader pool (03 s3.1), runs `quick_check`, auto-restores a
damaged DB from the newest daily backup that passes `quick_check` (03 s10.1, fault `AAM-SYS-10`), applies
embedded forward-only migrations with the `min_reader_version` rule (03 s3.8), and offers every query the
runner, tick, notify, web, watchdog, report, maint, audit, cli, doctor and support need, with explicit
transaction boundaries. It also implements the one documented retention exception (never delete the newest
good row per (target, fy)) and the daily `VACUUM INTO` copy + keep `DBBackupsKept`.

Implements: architecture D5, s6.4 steps 3-5, s9 rows "aam.db corrupt", "power loss", s10.1; F01/F02 (occurrence
rows in one tx), F05 (old binary on new schema), F18d (QUEUED never abandoned), F35 storage; E-03, E-04, E-05,
E-06, E-08, E-09, E-10.

Prefix: STO-001..; integration INT-STO-001...

## s2 Files

| File | Responsibility |
|---|---|
| `internal/store/db.go` | `Open`, DSNs, pools, `quick_check`, `Close`, `Ping`, `Write` (tx helper), timestamp conversion |
| `internal/store/migrate.go` | embedded `migrations/*.sql`, `user_version`, `min_reader_version`, pre-migration copy |
| `internal/store/migrations/001_init.sql` | schema of 03 s3 |
| `internal/store/runs.go` | runs queries |
| `internal/store/decisions.go` | decisions queries |
| `internal/store/incidents.go` | incidents queries |
| `internal/store/notifications.go` | notifications queries |
| `internal/store/settings.go` | typed settings get/set and key builders (03 s3.7) |
| `internal/store/configchanges.go` | `RecordConfigChange` (implements `config.Recorder`), list |
| `internal/store/backup.go` | `VacuumInto`, `ListBackups`, `PruneBackups`, `AutoRestore`, pre-migration copy |
| `internal/store/retention.go` | `PurgeRuns`, `PurgeNotifications` |
| `internal/store/*_test.go` | STO-* |

## s3 Public API

### s3.1 Types

```go
type DB struct { /* w, r *sql.DB; path string; newest int */ }
type Tx struct { /* *sql.Tx, now func() time.Time */ }     // every write method lives on *Tx; read methods exist on both *DB (reader pool) and *Tx (inside the writer tx)

type Mode int                // ModeService, ModeTool, ModeCreate, ModeReadOnly (R3: ModeReadOnly added)
type OpenOptions struct {
    Mode Mode                // ModeService: quick_check + auto-restore + migrate. ModeTool: quick_check only, no restore, no migrate, never creates; WRITE-CAPABLE (R3 H: the watchdog writes incidents/notifications through it; writes wait on busy_timeout like any other process). ModeReadOnly (R3 S, ADDED-R3): opens `mode=ro` with a single reader pool, never writes the file, never restores, never migrates, never moves files, does not even create `-wal`/`-shm` side effects it can avoid; `Write` returns `ErrReadOnly`; used by support-bundle and any inspection that must not change the DB. ModeCreate: setup first install: create file if missing, migrate.
    Root string              // folder of aam.db and aam.db.bak-* (paths.Root)
    Now  func() time.Time
}
type OpenReport struct {
    RestoredFrom   string    // backup file name used, "" if none
    CorruptMovedTo string    // aam.db.corrupt-YYYYMMDD-HHmmss, "" if none
    PreMigration   string    // aam.pre-NNN.db written, "" if none
    Applied        []int     // migration numbers applied
    UserVersion    int       // after open
}
var (
    ErrNoDatabase      = errors.New("store: aam.db missing and no backup could be restored")   // -> Event Log 192, service exit 7 (R3 ER-03: unrecoverable; reader-version refusal is 191 / exit 6)
    ErrCorruptNoBackup = errors.New("store: aam.db damaged and no backup passes quick_check")    // -> Event Log 192, exit 7, watchdog AAM-SYS-11
    ErrReaderVersion   = errors.New("store: database needs a newer program (min_reader_version)") // -> Event Log 191, exit 6 (R3 ER-03; exit 5 stays "config invalid")
    ErrReadOnly        = errors.New("store: opened read-only")                                    // R3 S, ADDED-R3: Write on ModeReadOnly
    ErrNotMigrated     = errors.New("store: database schema older than this program (tool mode)")
    ErrMigration       = errors.New("store: migration failed")                                    // -> Event Log 192, exit 7
    ErrNotFound        = errors.New("store: not found")
    ErrConflict        = errors.New("store: row not in the expected state")                       // e.g. MarkRunning on a non-QUEUED row
    ErrBadTimestamp    = errors.New("store: stored timestamp cannot be parsed")
    ErrBadStatus       = errors.New("store: status/reason pair not allowed (03 s4.1)")             // R3 F: Finish / InsertRun assert status.Allowed + ReasonAllowed; a violation is a programming error
    ErrMixedOccurrence = errors.New("store: rows of one occurrence differ in job/target/scheduled_for/deadline")
)

type Run struct {            // every column of 03 s3.2; NULL -> nil pointer. Status is the plain DB text; status.IsGood/Category/etc. take status.Status, so callers convert with status.Status(run.Status) (03 s4.1)
    ID int64; Job, Target, FY string; PassOrder int; Trigger string; Reason *string
    ScheduledFor, EnqueuedAt time.Time; NotBefore, DeadlineAt *time.Time
    Status string; StatusReason *string; Phase string; Mode *string
    StartedAt, SyncStartedAt, EndedAt *time.Time; BootID *string; PID *int64
    AppVersion string; RcloneVersion *string
    FilesTransferred, BytesTransferred, FilesDeleted, PlannedDeletes, DestFiles, Errors *int64
    FaultCode *string; DecisionID *int64; RunDir *string; DetailJSON string
}
type NewRun struct {         // fields a writer sets on INSERT; Status is QUEUED except MISSED gap rows and RETIRED rows
    Job, Target, FY string; PassOrder int; Trigger string; Reason *string
    ScheduledFor time.Time; NotBefore, DeadlineAt *time.Time
    Status string; StatusReason *string; FaultCode *string
    AppVersion string; DetailJSON string    // "" -> "{}"
    EndedAt *time.Time                       // set for rows inserted terminal (MISSED gap, RETIRED)
}
type RunStart struct { StartedAt time.Time; BootID string; PID int64; RunDir string }
type Terminal struct {
    Status string; StatusReason string; FaultCode *string; EndedAt time.Time
    FilesTransferred, BytesTransferred, FilesDeleted, PlannedDeletes, DestFiles, Errors *int64
    DetailPatch string        // JSON object merged into detail_json (json_patch), "" = none
}
type Decision struct { ID int64; Kind, Target, FY, ParamsJSON, CreatedBy string; CreatedAt time.Time; ExpiresAt *time.Time; State string; UsedRunID *int64 }
type Incident struct {       // every column of 03 s3.4
    Key, Class, Kind string; Critical bool; FaultCode, Target, FY string; Guard *string
    OpenedAt time.Time; LastRunID *int64; FirstMailedAt, LastSentAt *time.Time; Sends int
    HeldUntil *time.Time; FollowupRunID *int64; ClosedAt *time.Time; CloseNote *string
    RootMessageID *string; DetailJSON string
    Job string               // R3 ER-10: job of the raising run ('' when not job-bound); needed when Target is '' (report, maintenance); column `job` TEXT NOT NULL DEFAULT '' (03 s3.4); in 001_init.sql
}
type Notification struct { ID int64; IncidentKey *string; Kind, Audience, Subject, Outcome string; Error *string; SMTPCode *int; MessageID *string; RunID *int64; CreatedAt time.Time }
type RunFilter struct { Job, Target *string; Limit int; BeforeID int64 }   // Limit 1..1000, 0 -> 200
```

### s3.2 Lifecycle

| Function | Pool / tx | Called by |
|---|---|---|
| `Open(ctx, opts) (*DB, OpenReport, error)` | both | app (ModeService), cli foreground `run` (ModeService), setup (ModeCreate), watchdog/doctor/status/support/web-less CLI (ModeTool) |
| `(*DB) Close() error` | | all openers |
| `(*DB) Ping(ctx) error` | reader `SELECT 1` | web `/health`, doctor |
| `(*DB) Write(ctx, fn func(*Tx) error) error` | writer, `BEGIN IMMEDIATE` (via `_txlock=immediate`); commit if fn returns nil, else rollback | every writer |
| `(*DB) UserVersion(ctx) (int, error)`, `(*DB) NewestMigration() int` | reader / const | doctor, support, cli version |

Convenience: each write method also has a `(*DB)` wrapper that runs it in its own `Write` (named the same). Use the
`*Tx` form whenever two writes must commit together.

### s3.3 runs.go

| Function | R/T | SQL intent | Index | Called by |
|---|---|---|---|---|
| `InsertRun(ctx, NewRun) (int64, error)` | T | INSERT one row; `enqueued_at` = now; `phase` = ''; `detail_json` default '{}' | - | tick (MISSED gap), runner (retry, continuation, after_crash rows), web/cli via decision effects (RETIRED), runner light worker (report/maint rows) |
| `InsertOccurrence(ctx, []NewRun) ([]int64, error)` | T | INSERT n rows in the caller's tx; all must share job, target, scheduled_for, deadline_at and have status QUEUED, else `ErrMixedOccurrence` before any insert | - | tick step 7, runner enqueue (manual, first-upload), web/cli trigger (through runner.Enqueue) |
| `HasRowsFor(ctx, job, target string, scheduledFor time.Time) (bool, error)` | R,T | `EXISTS(SELECT 1 FROM runs WHERE job=? AND target=? AND scheduled_for=?)` | runs_occ | tick step 4 |
| `NewestScheduledFor(ctx, job, target, trigger string) (*time.Time, error)` | R,T | `SELECT MAX(scheduled_for) ... WHERE job=? AND target=? AND "trigger"=?` (string MAX valid: all values +05:30) | runs_occ (prefix) | tick step 5 |
| `QueuedFor(ctx, job, target string) ([]Run, error)` | R,T | rows with `status IN ('QUEUED','RUNNING')` of (job,target) ORDER BY id | runs_open + filter | tick step 6, web trigger 409 |
| `Supersede(ctx, ids []int64, byID int64) (int, error)` | T | UPDATE status='MISSED', status_reason='superseded', ended_at=now, detail_json=json_patch(detail_json, '{"superseded_by":byID}') WHERE id IN (...) AND status='QUEUED'; returns rows changed | pk | tick step 6 |
| `DeleteQueued(ctx, ids []int64) (int, error)` | T | (R3 F) DELETE FROM runs WHERE id IN (...) AND status='QUEUED'; returns rows deleted | pk | runner light-job superseding (08 s6.4) |
| `DeleteQueuedRetries(ctx, job, target string) (int, error)` | T | DELETE WHERE job=? AND target=? AND status='QUEUED' AND status IN ('QUEUED','RUNNING') AND "trigger"='retry' | runs_open | tick step 6 |
| `NextRunnable(ctx, jobs []string, now time.Time) (*Run, error)` | R | oldest id with `status IN ('QUEUED','RUNNING') AND status='QUEUED' AND job IN (?) AND (not_before IS NULL OR not_before <= ?)` ORDER BY id LIMIT 1; nil if none | runs_open | runner heavy/light worker |
| `EarliestNotBefore(ctx, jobs []string) (*time.Time, error)` | R | MIN(not_before) over QUEUED rows of jobs with not_before NOT NULL | runs_open | runner (sleep until) |
| `MarkRunning(ctx, id int64, s RunStart) error` | T | UPDATE status='RUNNING', started_at, boot_id, pid, run_dir WHERE id=? AND status='QUEUED'; 0 rows -> `ErrConflict` | pk | runner |
| `SetPhase(ctx, id int64, phase string) error` | T | UPDATE phase WHERE id=? AND status='RUNNING'; 0 rows -> ErrConflict | pk | runner (before each phase acts) |
| `StartTransfer(ctx, id int64, at time.Time) error` | T | UPDATE phase='transfer', sync_started_at=at WHERE id=? AND status='RUNNING' | pk | runner |
| `SetMode(ctx, id int64, mode string, decisionID *int64) error` | T | UPDATE mode, decision_id WHERE RUNNING | pk | runner (end of plan) |
| `SetRcloneVersion(ctx, id int64, v string) error` | T | UPDATE rclone_version WHERE RUNNING | pk | runner (prepare) |
| `MergeDetail(ctx, id int64, patch string) error` | T | `detail_json = json_patch(detail_json, ?)` WHERE id=? AND status IN ('QUEUED','RUNNING'); terminal row -> ErrConflict (03 s4.2) | pk | runner (verdicts, plan, progress, locked, clock, transport ...) |
| `Finish(ctx, id int64, t Terminal) error` | T | UPDATE status, status_reason, fault_code, ended_at, counters, detail_json=json_patch(...) WHERE id=? AND status IN ('QUEUED','RUNNING'); 0 rows -> ErrConflict; `t.Status` QUEUED/RUNNING -> error | pk | runner (terminal.go; QUEUED allowed for MISSED/budget), maint, report |
| `SetShutdownDetail(ctx, id int64, shutdownJSON string) error` | T | `detail_json = json_patch(detail_json, '{"shutdown":<v>}')` on any status (03 s4.2 exception) | pk | runner finish.go |
| `SetDecisionID(ctx, id, decisionID int64) error` | T | UPDATE decision_id on any status (03 s4.2 exception) | pk | runner |
| `AbandonRunning(ctx, reason string, endedAt time.Time) ([]Run, error)` | T | rows with status RUNNING -> ABANDONED, status_reason=reason (`crash` or `upgrade`), ended_at; phase kept; returns the changed rows | runs_open | runner sweep step 2 |
| `UnresolvedAbandoned(ctx) ([]Run, error)` | R,T | (R3 D: applies to every job incl. light jobs `report`/`maintenance` with fy '' and target '', so ABANDONED light-job rows are retried by the sweep too) ABANDONED rows r with NOT EXISTS a row r2 where r2.job=r.job AND r2.target=r.target AND r2.scheduled_for=r.scheduled_for AND r2.fy=r.fy AND r2.id>r.id | runs_occ for the subquery | runner sweep step 3 |
| `CountAbandoned(ctx, job, target string, scheduledFor time.Time, fy string) (int, error)` | R,T | COUNT ABANDONED of that (occurrence, fy) with `status_reason = 'crash'` (excludes `'upgrade'` and `'stop'`) | runs_occ | runner sweep (crash-loop guard) |
| `GetRun(ctx, id int64) (Run, error)` | R,T | by pk; missing -> ErrNotFound | pk | web, notify, runner, cli |
| `RowsForOccurrence(ctx, job, target string, scheduledFor time.Time) ([]Run, error)` | R,T | all rows ORDER BY id | runs_occ | runner (finish, healthcheck end, budget), notify (deferral follow-up lookup), web run detail |
| `SumDeleted(ctx, job, target string, scheduledFor time.Time, fy string, beforeID int64) (int64, error)` | R,T | SUM(COALESCE(files_deleted,0)) of rows of (occurrence, fy) with id < beforeID | runs_occ | runner plan (`already`, 03 s18.6 step 4) |
| `LastGoodForFY(ctx, target, fy string) (*Run, error)` | R,T | newest (started_at DESC, id DESC) row with job='backup', target, fy, status IN good set | runs_good | runner (previous-FY rule), report, web hero, audit (PENDING_BACKUP boundary) |
| `LastGoodForTarget(ctx, target string) (*Run, error)` | R,T | as above, any fy | runs_good (target prefix) | watchdog overdue, web hero, report |
| `HasGoodSince(ctx, target string, since time.Time) (bool, error)` | R,T | EXISTS good backup row of target with started_at >= since | runs_good | runner/watchdog/web (first-upload state, E-09) |
| `NewestTerminal(ctx, job, target, fy string) (*Run, error)` | R | newest terminal row (status NOT IN ('QUEUED','RUNNING')) of (job,target,fy) by id | runs_good / scan | audit (`deletes_held` -> one-way), report (last audit; fy '' allowed) |
| `NewestWithStatus(ctx, job, target, fy, status string) (*Run, error)` | R | newest by id | runs_good | web decision cap (newest COPY_ONLY, 03 s18.6 step 9) |
| `BackupRowsNewestFirst(ctx, target, fy string, limit int) ([]Run, error)` | R,T | job='backup' rows of (target,fy), status NOT IN ('QUEUED','RUNNING','MISSED','RETIRED'), ORDER BY id DESC LIMIT ? (limit 0 = no limit) | runs_good | notify locked escalation (03 s18.12) |
| `RowsInPeriod(ctx, job, target string, from, to time.Time) ([]Run, error)` | R | `scheduled_for >= ? AND scheduled_for < ?` (half-open) ORDER BY scheduled_for, id | runs_occ | report, web 30-night strip |
| `ListRuns(ctx, RunFilter) ([]Run, error)` | R | newest first by id, optional job/target filter, id < BeforeID when set | pk | web `/runs`, cli `status` |
| `Running(ctx) ([]Run, error)` | R | rows status='RUNNING' | runs_open | web status, cli `status --busy`, web risky check |
| `HeavyBusy(ctx, heavyJobs []string) (bool, *time.Time, error)` | R | true if a RUNNING row of heavyJobs exists, or a QUEUED row of heavyJobs whose occurrence (job,target,scheduled_for) has a row with status not QUEUED; second result = MAX(deadline_at) of those occurrences (for "busy until about") | runs_open + runs_occ | web (risky keys, 409), cli `status --busy`, setup upgrade |
| `RunsBetween(ctx, from, to time.Time) ([]Run, error)` | R | (R3 F, ADDED-R3) all jobs and targets: `scheduled_for >= from AND scheduled_for < to` (half-open) ORDER BY scheduled_for, id | runs_occ | report (period rows), web `/reports/<period>` |
| `NewestTransferredBackup(ctx, target, fy string) (*Run, error)` | R | (R3 F, ADDED-R3) newest by id of job='backup' rows of (target, fy) with `sync_started_at IS NOT NULL` and a terminal status; nil if none | runs_good scan | audit (13: `--one-way` choice, with D: one-way only when this row is good, mode SYNC and `deletes_held` false) |
| `OccurrenceGood(ctx, job, target string, scheduledFor time.Time) (bool, error)` | R,T | (R3 D, ADDED-R3) group the occurrence's rows by fy; per fy take the NEWEST row (highest id). Good = at least one group and every group whose newest row is not RETIRED has `status.IsGood(job, status.Status(newest.status))`. A FAILED/ABANDONED row healed by a later good retry therefore counts as good; a QUEUED/RUNNING newest row = not good (pending) | runs_occ | tick (gap/overdue), report, notify, 03 s18.13/18.14 |
| `OpenOccurrenceExists(ctx, job, target string) (bool, error)` | R | EXISTS QUEUED/RUNNING row of (job,target) | runs_open | web `/trigger` 409, cli `run` |
| `MaxStartedAt(ctx, excludeRunID int64) (*time.Time, error)` | R | MAX(started_at) over all rows with `id <> excludeRunID` (0 = no exclusion; the caller passes its own `runs.id`, doctor passes 0; resolved, 27 s15); nil if none (full scan; accepted: table small) | - | clockcheck callers: runner prepare (07 s6.5), maint (07 s6.15 step 1), doctor (0); offline fallback, 03 s9 `ClockBehindSlack` |

Good set: `status.GoodStatuses()` from `core/status` (SUCCESS, COPY_ONLY, LOCKED_FILES) for job `backup`. store imports
`core/status` (L0) so the set has one definition; store never classifies by string prefix.

### s3.4 decisions.go

| Function | R/T | SQL intent | Index | Called by |
|---|---|---|---|---|
| `CreateDecision(ctx, Decision) (int64, error)` | T | INSERT (state as given: `OPEN` for allow_deletes/adopt_target; `USED` for retire_folder/extend_final which the caller applies in the same tx) | - | `runner.ApplyDecision` (ER-09) |
| `OpenDecision(ctx, target, fy, kind string, now time.Time) (*Decision, error)` | R,T | newest OPEN of (target,fy,kind) with (expires_at IS NULL OR expires_at > now) | decisions_open | runner (guards, plan) |
| `ListOpenDecisions(ctx) ([]Decision, error)` | R | all OPEN | decisions_open | web `/decisions`, report |
| `MarkDecision(ctx, id int64, state string, usedRunID *int64) error` | T | UPDATE state, used_run_id WHERE id=? AND state='OPEN'; 0 rows -> ErrConflict | pk | runner post (USED, CANCELLED) |
| `ExpireDecisions(ctx, now time.Time) (int, error)` | T | allow_deletes OPEN with expires_at <= now -> EXPIRED | decisions_open (scan by kind) | tick step 2 |
| `RowsUsingDecision(ctx, decisionID int64) ([]Run, error)` | R,T | (R3 F) rows with `decision_id=?` ORDER BY id; the caller counts a NULL `files_deleted` as that row's `--max-delete` (fail safe, 07 s6.7 step 4) | scan | runner (remaining cap) |
| `DeletedUnderDecision(ctx, decisionID int64) (int64, error)` | R,T | SUM(COALESCE(files_deleted,0)) of runs with decision_id=? (scan) | - | runner (remaining cap) |
| `GetDecision(ctx, id) (Decision, error)` | R | pk | pk | web, cli |

### s3.5 incidents.go

| Function | R/T | SQL intent | Index | Called by |
|---|---|---|---|---|
| `GetIncident(ctx, key string) (*Incident, error)` | R,T | by pk; nil if none | pk | notify |
| `PutIncident(ctx, Incident) error` | T | INSERT OR REPLACE the full row (notify computes every field, incl. the re-open reset of 03 s3.4) | pk | notify |
| `CloseIncident(ctx, key string, at time.Time, note string) error` | T | UPDATE closed_at, close_note, held_until=NULL WHERE key=? AND closed_at IS NULL; 0 rows = no error (already closed) | pk | notify |
| `OpenIncidents(ctx, target *string) ([]Incident, error)` | R,T | closed_at IS NULL [AND target=?] ORDER BY opened_at | incidents_open | notify (closing, flush), web, report, watchdog |
| `HeldExpired(ctx, now time.Time) ([]Incident, error)` | R,T | open AND held_until IS NOT NULL AND held_until < now | incidents_open (scan) | notify Flush |
| `IncidentsByFollowup(ctx, runID int64) ([]Incident, error)` | R,T | open AND followup_run_id=? | scan | notify (release on follow-up end) |
| `HasOpenIncidentForTarget(ctx, target string) (bool, error)` | R | EXISTS open incident with target=? | incidents_open | watchdog (F28 overdue skip) |

### s3.6 notifications.go

| Function | R/T | SQL intent | Called by |
|---|---|---|---|
| `InsertNotification(ctx, Notification) (int64, error)` | T | INSERT; created_at = now if zero | notify |
| `LastNotificationFor(ctx, incidentKey string) (*Notification, error)` | R,T | newest by id for key | notify (unsent retry timing) |
| `NotificationsBetween(ctx, from, to time.Time) ([]Notification, error)` | R | created_at >= from AND < to AND kind <> 'EVENTLOG' (the Event Log marker is not a mail, 03 s3.5) | report (mail line) |
| `ListNotifications(ctx, limit int) ([]Notification, error)` | R | newest first, kind <> 'EVENTLOG' (mails only; doctor "last mail outcome" and web lists rely on this) | web, support, doctor |
| `HasEventLogMarker(ctx, runID int64) (bool, error)` | R,T | EXISTS notifications WHERE run_id = ? AND kind = 'EVENTLOG' (14 s6.1 step 0; written with `InsertNotification`) | notify |

### s3.7 settings.go (keys 03 s3.7 only)

Key constants/builders: `KeyAdminHash`, `KeyViewerHash`, `KeyInstalledAt`, `KeyScheduleChangedAt(job, target)`,
`KeyAdoptedMarkerID(target)`, `KeyFirstRun(target)`, `KeyBaselineSince(target)`, `KeyNASWokenByUs`, `KeyNASShutdownFailNights`,
`KeyMinReaderVersion`, `KeyFYState(target, fy)`, `KeyFinalDeadline(target, fy)`, `KeyFYActiveSince(target, fy)`,
`KeyFYRetiredAt(target, fy)`, `KeyMailBanner`, `KeyClockLast`, `KeyDBRestoredFrom`. Builders join with `:`
exactly as 03 (e.g. `schedule_changed_at:weekly_report:` for target "").

| Function | R/T | Called by |
|---|---|---|
| `GetSetting(ctx, key) (string, bool, error)` | R,T | all |
| `SettingsWithPrefix(ctx, prefix string) (map[string]string, error)` | R,T | (R3 F, ADDED-R3) every row whose key starts with `prefix` (LIKE with ESCAPE; `prefix` literal, `%`/`_` escaped), e.g. `fy_state:nas:`; empty map when none | audit/verify (13), fy state scans, support |
| `SetSetting(ctx, key, value string) error` (UPSERT) | T | all writers |
| `DeleteSetting(ctx, key) error` | T | runner, web (viewer clear) |
| `GetTime(ctx, key) (*time.Time, error)` / `SetTime(ctx, key, t) error` | R,T / T | sched (installed_at, schedule_changed_at), runner, watchdog |
| `GetInt(ctx, key) (int64, bool, error)` / `SetInt` | R,T / T | runner (`nas_shutdown_fail_nights`) |
| `GetJSON(ctx, key, v any) (bool, error)` / `SetJSON(ctx, key, v any) error` | R,T / T | notify (`mail_banner`), clock callers (`clock_last`) |

Empty value `''` for `nas_woken_by_us`, `mail_banner`, `db_restored_from` means "not set"; GetTime of `''` returns nil.

### s3.8 configchanges.go, backup.go, retention.go

| Function | R/T | Does | Called by |
|---|---|---|---|
| `(*DB) RecordConfigChange(ctx, ConfigChangeRecord) error` | own tx | INSERT config_changes(at, actor, diff_json); for each ScheduleJobs pair SetTime(schedule_changed_at:<job>:<target>, At); if ClearDBRestored: SetSetting(db_restored_from, '') - one tx. (R3 ER-06) Called twice by Save when the rename fails: the second record has actor `system:rename_failed`, one Change key `rename_failed`, no ScheduleJobs; store treats it like any other row | config.Save (adapted via L4/app Recorder) |
| `ListConfigChanges(ctx, limit int) ([]ConfigChange, error)` | R | newest first | web settings history, support |
| `(*DB) VacuumInto(ctx, dest string) error` | writer conn | s6.6 | maint dbbackup.go |
| `ListBackups(root string) ([]BackupFile, error)` | file system | `aam.db.bak-YYYY-MM-DD` files, parsed date, newest first; names that do not parse are ignored | AutoRestore, maint, doctor, support |
| `PruneBackups(root string, keep int) (removed []string, err error)` | file system | delete all but the newest `keep` parsed backups | maint (`DBBackupsKept`) |
| `PurgeRuns(ctx, cutoff time.Time) (int, error)` | T | s6.7 | maint retention.go |
| `PurgeNotifications(ctx, cutoff time.Time) (int, error)` | T | DELETE created_at < cutoff | maint |
| `PurgeIncidents(ctx, cutoff time.Time) (int, error)` | T | (R3 ER-10, ADDED-R3) DELETE incidents WHERE closed_at IS NOT NULL AND closed_at < cutoff; OPEN incidents never (notifications keep their own retention; `incident_key` has no FK) | maint |
| `PurgeDecisions(ctx, cutoff time.Time) (int, error)` | T | (R3 ER-10, ADDED-R3) DELETE decisions WHERE state <> 'OPEN' AND COALESCE(expires_at, created_at) < cutoff; an OPEN decision never; a decision referenced by a kept run (`runs.decision_id`) is kept | maint |
| `PurgeConfigChanges(ctx, cutoff time.Time) (int, error)` | T | (R3 ER-10, ADDED-R3) DELETE config_changes WHERE at < cutoff | maint |

`store.ConfigChangeRecord` (`At time.Time`, `Actor string`, `Changes []Change`, `ScheduleJobs []JobTarget`, `ClearDBRestored bool`) is defined in `store` (mirroring `config.ConfigChangeRecord`); `app` adapts `config.ConfigChangeRecord` to `store.ConfigChangeRecord` so `store` (L1) never imports `config` (L1).

### s3.9 Required from other modules
- `core/status.GoodStatuses()` and the status names (spec 03).
- `buildinfo.TS(t)`, `buildinfo.ParseTS(s)`, `buildinfo.IST()` (spec 28).

### s3.10 Provided to
runner (07), sched tick (08), notify (14), report (16), web (17), watchdog (18), doctor (19), setup (20), cli (22),
support (24), app (26), maint/audit (via 07/13). 01 s4 lists the files.

## s4 Data owned

- `Root\aam.db`, `-wal`, `-shm`; `aam.db.bak-YYYY-MM-DD`; `aam.pre-NNN.db`; `aam.db.corrupt-YYYYMMDD-HHmmss` (03 s10.1).
  PROPOSED-ADD: the damaged file's `-wal` and `-shm` are moved to `aam.db.corrupt-YYYYMMDD-HHmmss-wal` / `-shm`
  (a stale WAL beside a restored DB would be replayed into it).
- Tables `runs`, `decisions`, `incidents`, `notifications`, `settings`, `config_changes` (03 s3). Store writes
  only what callers pass; it owns no settings values itself except `min_reader_version` (written by migrations)
  and `db_restored_from` (AutoRestore and RecordConfigChange).

`001_init.sql` content: the six tables with exactly the columns of 03 s3.2-s3.5 in that order, types and
NOT NULL/DEFAULT as the "Null"/"Meaning" columns state (`target`, `fy` DEFAULT ''; `pass_order` DEFAULT 0;
`phase` DEFAULT ''; `detail_json` DEFAULT '{}'; `critical`, `sends` DEFAULT 0), no CHECK constraints, the three
`runs` indexes, `decisions_open`, `incidents_open`, and the final line
`INSERT OR REPLACE INTO settings(key,value) VALUES('min_reader_version','1');`.
Builder gotcha: `trigger` and `key` are SQL keywords; write them as `"trigger"` and `"key"` in every statement.

## s5 States and transitions

Run row status transitions enforced by WHERE clauses (business meaning in 03 s4):

| From | Function | To |
|---|---|---|
| (none) | InsertRun/InsertOccurrence | QUEUED (or MISSED / RETIRED when inserted terminal) |
| QUEUED | MarkRunning | RUNNING |
| QUEUED | Supersede | MISSED (superseded) |
| QUEUED (retry) | DeleteQueuedRetries | deleted |
| QUEUED or RUNNING | Finish | any terminal |
| RUNNING | AbandonRunning | ABANDONED |
| terminal | only SetShutdownDetail, SetDecisionID, PurgeRuns | unchanged status |

Decision: OPEN -> USED/CANCELLED (MarkDecision), OPEN -> EXPIRED (ExpireDecisions). DB open state: s6.1.

## s6 Algorithms

### s6.1 Open (I/O)
1. `dbPath = Root\aam.db`. DSN = `file:` + URL-path-escaped `filepath.ToSlash(dbPath)` + `?` + pragma string of 03 s3.1 (writer or reader). STO-003 proves a path with a space works on Windows.
2. File missing:
   - ModeCreate: continue (SQLite creates it).
   - ModeService: go to AutoRestore (s6.3) with reason "missing"; nothing restorable -> `ErrNoDatabase`.
   - ModeTool: return `ErrNoDatabase`.
3. Open writer (`SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`, `SetConnMaxLifetime(0)`). Run `PRAGMA quick_check(1)`; scan the first row. Open error, scan error, `SQLITE_NOTADB`, or a value other than `ok` = damaged.
4. Damaged: ModeTool -> return `ErrCorruptNoBackup` (tools never move files). ModeService -> AutoRestore (s6.3). ModeCreate -> error.
5. Read `PRAGMA user_version` (= V) and, if V >= 1, `min_reader_version` (= K, integer; missing or unparsable -> treat as damaged schema: ErrMigration).
6. `K > newest` -> `ErrReaderVersion` (all modes).
7. Migrate (s6.2) when ModeService/ModeCreate and `V < newest`. ModeTool and `V < newest` -> `ErrNotMigrated`. `V > newest` (rollback binary): apply nothing, continue (allowed because step 6 passed).
8. Open reader (`SetMaxOpenConns(4)`). Return.
9. On any error after a pool was opened, close both pools before returning.

### s6.2 Migrate (I/O)
1. Embedded files `migrations/NNN_*.sql`, sorted by NNN; NNN must be 1..N contiguous (a gap fails the unit test STO-020 at build time, not at runtime).
2. If V >= 1 (existing DB): pre-copy `Root\aam.pre-<NNN>.db` where NNN = V+1 zero-padded to 3. If that file exists, delete it first (an earlier failed attempt). `VACUUM INTO` it (s6.6). Failure -> `ErrMigration` (nothing applied). Record name in OpenReport.
3. For each migration n in V+1..newest: one writer tx: exec the file's SQL, then `PRAGMA user_version = n`; commit. Failure -> rollback, `ErrMigration` wrapping n and the SQLite error. Earlier committed migrations stay (each is atomic); the next start resumes at n.
4. Log event `migration` per applied n.

### s6.3 AutoRestore (I/O; ModeService only)
1. Close pools. Stamp `ts` = now IST `YYYYMMDD-HHmmss`.
2. If `aam.db` exists: rename to `aam.db.corrupt-<ts>`; rename `-wal`, `-shm` if present to `aam.db.corrupt-<ts>-wal` / `-shm`. Rename failure -> `ErrCorruptNoBackup` (do not touch backups).
3. `ListBackups` newest first. For each: open it read-only (`mode=ro`, no WAL change) and `quick_check(1)`; also require `user_version` >= 1 and `min_reader_version` <= newest. First that passes: copy it to `aam.db.tmp` (PROPOSED-ADD temp name), fsync, rename to `aam.db`. Stop.
4. None passes -> `ErrCorruptNoBackup` (or `ErrNoDatabase` if step 2 found no file).
5. Re-run s6.1 from step 3 on the restored file (a second damage -> `ErrCorruptNoBackup`, no loop).
6. After migrations: `SetSetting(db_restored_from, <backup file name>)`. OpenReport.RestoredFrom set. The caller (app) logs `db_restore` and asks notify for the one-off WARNING `AAM-SYS-10` once notify exists (spec 14/26).

### s6.4 Timestamps
All TEXT timestamps are written with `buildinfo.TS(t)` (RFC 3339, seconds, +05:30) and read with `buildinfo.ParseTS`; a parse failure returns `ErrBadTimestamp` naming the table, column and row id (fail closed: no silent zero time).

### s6.5 Partial-index rule
Every query that should use `runs_open` contains the literal term `status IN ('QUEUED','RUNNING')` in addition to its own status test, because SQLite uses a partial index only when the query WHERE implies the index WHERE textually. STO-031 checks `EXPLAIN QUERY PLAN` of `NextRunnable`, `QueuedFor`, `Running`.

### s6.6 VacuumInto (I/O)
1. `tmp = dest + ".tmp"` (PROPOSED-ADD temp name); remove tmp if present.
2. On the writer connection: `VACUUM INTO ?` with tmp (holds the writer for its duration; acceptable at 06:00 maintenance, readers continue).
3. Open tmp read-only, `quick_check(1)` = ok, else delete tmp and error.
4. Rename tmp over dest (dest of the same day is replaced). Used by maint (`aam.db.bak-<IST date>`) and by migrate (pre-copy writes directly, s6.2).

### s6.7 PurgeRuns (the retention exception; tx)
Delete rows where ALL hold:
1. status NOT IN ('QUEUED','RUNNING');
2. `COALESCE(ended_at, scheduled_for) < cutoff` (cutoff = now - `RetentionDays`, computed by maint);
3. NOT the newest good backup row of its (target, fy): `id NOT IN (SELECT id FROM (newest row per (target, fy) among job='backup' AND status IN good set, by started_at DESC, id DESC))`;
4. PROPOSED-ADD: NOT the newest row with `"trigger"='scheduled'` per (job, target) (tick step 5 uses it as `last`; without it a long-idle (job, target) would get a huge MISSED gap row);
5. PROPOSED-ADD: NOT referenced by an open incident (`last_run_id` or `followup_run_id`), so dashboard links of long-open incidents keep working.
Return the count. Rule 3 is from 03 s9 `RetentionDays`; rules 4-5 need Opus approval (Catalogue gaps).

### s6.8 HeavyBusy (read)
`SELECT EXISTS(RUNNING row with job IN heavy) OR EXISTS(QUEUED row q with job IN heavy and EXISTS(row s with s.job=q.job AND s.target=q.target AND s.scheduled_for=q.scheduled_for AND s.status<>'QUEUED'))`; busy-until = MAX(deadline_at) of the matching occurrences.

## s7 External commands and system calls
None (no `os/exec`). File operations: rename, copy, remove, stat, fsync in backup.go.

| SQLite error | Handling |
|---|---|
| `SQLITE_BUSY` after busy_timeout 10 s | returned wrapped; caller decides (runner: the run does not start; web: 503 page) |
| `SQLITE_FULL` / disk I/O | returned; tx rolled back |
| `SQLITE_CORRUPT` at runtime | returned; app logs ERROR; the next service start runs quick_check and auto-restores |
| `SQLITE_NOTADB` at open | damaged (s6.1 step 3) |

## s8 Config keys and constants used
No config keys. Constants: `RetentionDays` and `DBBackupsKept` are passed in by maint (owner maint, 03 s9); store
takes `cutoff` and `keep` as parameters. Pool sizes and busy timeout are the literal values of 03 s3.1 (frozen DSN).

## s9 Logging and events
`migration` (INFO: from, to, pre_copy), `db_restore` (WARN: corrupt_moved_to, restored_from), `retention` (INFO:
runs_deleted, notifications_deleted - logged by maint with the counts store returns). No Event Log writes (app
writes 191 / 192 from the returned error). No notifications.

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| Power loss mid-tx | WAL + `synchronous=FULL`: committed tx survive, uncommitted roll back; occurrence rows are all-or-nothing |
| Power loss mid-migration | that migration rolled back; resumed at next start; pre-copy exists |
| Power loss mid-AutoRestore | either `aam.db` missing (next start restores again from backups; corrupt file already moved) or restored file present |
| Power loss mid-VacuumInto | `.tmp` left; next run removes it; previous `.bak-*` files untouched |
| Clock jump back | string MAX(scheduled_for) unaffected (identity); retention cutoff later than expected = keeps more |
| Clock jump forward | retention may purge rows earlier than 90 real days; rule 3-5 keep the needed rows |
| Runtime disk full | write tx fails, error returned, nothing half-written |
| DB locked/busy | busy error after 10 s (writer pool serialises in-process writers; watchdog/CLI writers in other processes wait) |
| Damaged DB at start | s6.3; none restorable -> `ErrNoDatabase` / `ErrCorruptNoBackup` -> app Event Log 192 + exit 7; watchdog AAM-SYS-11 fallback mail |
| Newer schema (rollback) | starts if min_reader_version <= newest |
| Config invalid / secrets unreadable / SMB / rclone | not applicable |

## s11 Security notes
- No secrets are stored in the DB except password hashes (`admin_hash`, `viewer_hash`, PHC strings).
- All SQL uses parameters; `IN (...)` lists are built with placeholders only.
- The DB file inherits the Root ACL; backups and corrupt copies are in the same folder.

## s12 Must NOT be in this module
(R3 ER-09: decision effects (retire, extend, adopt, allow) are applied by ONE L3 function `runner.ApplyDecision(ctx, DecisionRequest) (ApplyResult, error)` (spec 07); web (17) and cli (22) call it; `store.CreateDecision` only inserts. EC-STO-2 is closed.)
- Business rules beyond 03 s4.2 immutability and the retention exception (no guard, FY, deferral or repeat logic).
- Decision effects (RETIRED row, fy_state, closing incidents) - executed by the caller inside one `Write` tx. 01 s5 says "web calls store.CreateDecision"; the effects belong to an L3 function (Errata candidate EC-STO-2).
- Event Log, mail, exit codes, quick_check scheduling (maint calls VacuumInto).

## s13 Tests
All component tests use a real SQLite file in `t.TempDir()`.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| STO-001 | component | ModeCreate fresh DB | empty dir | user_version 1; min_reader_version '1'; 6 tables, 5 indexes; columns match 03 s3 (PRAGMA table_info) | M0 |
| STO-002 | component | pragmas | open | writer: journal_mode wal, synchronous 2 (FULL), foreign_keys 1, busy_timeout 10000; reader query_only 1 | M0 |
| STO-003 | component | path with space and non-ASCII | `t.TempDir()/a b/ä` | opens | M0 |
| STO-004 | component | reader cannot write | INSERT via reader | error | M0 |
| STO-005 | component | ModeTool on missing file | | ErrNoDatabase; no file created | M1 |
| STO-006 | component | quick_check fail -> restore newest good backup | aam.db garbage; bak-11-25 garbage, bak-11-24 valid | restored from 11-24; corrupt file + -wal moved; db_restored_from set; OpenReport fields | M1 |
| STO-007 | component | no valid backup | all garbage | ErrCorruptNoBackup; backups untouched | M1 |
| STO-008 | component | missing DB in ModeService with backup | | restored; RestoredFrom set | M1 |
| STO-009 | component | ModeTool on damaged DB | | ErrCorruptNoBackup; nothing moved | M1 |
| STO-010 | component | backup with min_reader_version too high is skipped | | next older used | M1 |
| STO-011 | component | migrate N -> N+1 with pre-copy | test-only migration 002 (testdata FS) | aam.pre-002.db exists and passes quick_check; user_version 2 | M0 |
| STO-012 | component | old binary on new schema | DB at 2 with min_reader 1; open with migrations {001} | opens, applies nothing | M0 |
| STO-013 | component | old binary refused | DB min_reader_version 2; binary newest 1 | ErrReaderVersion | M0 |
| STO-014 | component | failing migration | 002 with bad SQL | ErrMigration; user_version stays 1; tables unchanged | M0 |
| STO-015 | component | stale pre-copy file present | | replaced | M0 |
| STO-016 | component | ModeTool with V < newest | | ErrNotMigrated | M1 |
| STO-020 | unit | migration files contiguous from 001 | embedded FS | pass | M0 |
| STO-021 | component | InsertOccurrence one tx | 3 rows | ids ascending; all QUEUED; enqueued_at set | M1 |
| STO-022 | component | InsertOccurrence mixed | rows differ in deadline | ErrMixedOccurrence; 0 rows | M1 |
| STO-023 | component | rollback leaves nothing | fn returns error after insert | 0 rows | M1 |
| STO-024 | component | NextRunnable order + not_before | rows: id1 not_before future, id2 null, id3 past | returns id2, then (after id2 is RUNNING) id3; id1 only once now >= its not_before; rows of jobs not in the list never returned | M1 |
| STO-025 | component | not_before boundary | not_before == now | runnable | M1 |
| STO-026 | component | MarkRunning conflict | row superseded first | ErrConflict | M1 |
| STO-027 | component | Supersede only QUEUED | RUNNING id in list | unchanged; count excludes it; detail superseded_by | M1 |
| STO-028 | component | DeleteQueuedRetries | QUEUED retry, QUEUED scheduled, terminal retry | only first deleted | M1 |
| STO-029 | component | terminal immutability | MergeDetail/Finish/SetPhase on terminal row | ErrConflict; SetShutdownDetail and SetDecisionID succeed | M1 |
| STO-030 | component | Finish from QUEUED (MISSED budget) | | ok | M1 |
| STO-031 | component | partial index used | EXPLAIN QUERY PLAN | mentions runs_open for 3 queries; runs_occ for HasRowsFor | M1 |
| STO-032 | component | HasRowsFor / NewestScheduledFor | rows of two targets and triggers | per (job,target,trigger) | M1 |
| STO-033 | component | AbandonRunning | 2 RUNNING, 1 QUEUED | 2 ABANDONED with reason, phase kept; QUEUED untouched | M1 |
| STO-034 | component | UnresolvedAbandoned | abandoned with later retry row / without / other fy later | only unresolved ones | M1 |
| STO-035 | component | CountAbandoned excludes upgrade | crash, upgrade, crash | 2 | M1 |
| STO-036 | component | LastGoodForFY / ForTarget / HasGoodSince | mix of statuses and fys; started_at ties | uses good set only; tie -> higher id; since boundary inclusive | M1 |
| STO-037 | component | SumDeleted beforeID | 3 rows of occurrence | sum of earlier only; NULL counts 0 | M2 |
| STO-038 | component | BackupRowsNewestFirst excludes MISSED/RETIRED/non-terminal | | | M6 |
| STO-039 | component | RowsInPeriod half-open | scheduled_for == from, == to | first included, second excluded | M6 |
| STO-040 | component | HeavyBusy | RUNNING audit; QUEUED pass 2 after terminal pass 1; QUEUED only fresh occurrence | true, true, false; busy-until = deadline | M5 |
| STO-041 | component | decisions | Create, OpenDecision with expiry boundary (expires_at == now -> not open), ExpireDecisions, MarkDecision conflict | | M2 |
| STO-042 | component | DeletedUnderDecision | | sum | M2 |
| STO-043 | component | incidents Put/Get/Close/OpenIncidents/HeldExpired boundary (held_until == now not expired)/IncidentsByFollowup | | | M2 |
| STO-044 | component | settings typed | SetTime/GetTime round trip IST; '' -> nil; GetInt missing -> false; JSON | | M0 |
| STO-045 | unit | key builders | all 03 s3.7 builders | exact strings incl. trailing ':' for target "" | M0 |
| STO-046 | component | RecordConfigChange one tx | 2 schedule jobs | row + 2 settings + db_restored_from ''; forced failure on second setting -> nothing written | M5 |
| STO-047 | component | VacuumInto | | dest passes quick_check; tmp removed; same-day dest replaced | M1 |
| STO-048 | unit | ListBackups / PruneBackups | 9 files + `aam.db.bak-junk` | newest first; keep 7 deletes 2 oldest; junk ignored | M1 |
| STO-049 | component | PurgeRuns keeps newest good per (target, fy) | old rows only; one good per pair older than cutoff | those kept; others deleted; QUEUED never deleted | M1 |
| STO-050 | component | PurgeRuns cutoff boundary | ended_at == cutoff | kept (strict <) | M1 |
| STO-051 | component | PurgeRuns PROPOSED rules 4-5 | newest scheduled per (job,target); incident-referenced | kept (test enabled once Opus approves) | M1 |
| STO-052 | component | ErrBadTimestamp | row with started_at 'x' | GetRun returns ErrBadTimestamp naming column | M0 |
| STO-053 | component | concurrent writers (two DB handles, two goroutines) | 100 inserts each | no error, 200 rows (busy_timeout) | M1 |
| STO-054 | component | MaxStartedAt | | max | M2 |
| STO-055 | component | PurgeIncidents / PurgeDecisions / PurgeConfigChanges (R3 ER-10) | closed old, closed new, OPEN old; terminal decision old, OPEN decision old, decision referenced by kept run | only closed-old, terminal-old unreferenced, config old deleted; OPEN incident/decision kept | M1 |
| STO-056 | component | Incident.Job round trip (R3 ER-10) | PutIncident with Job `report`, Target '' | GetIncident returns Job `report`; column exists after 001 | M2 |
| STO-057 | component | ModeReadOnly (R3 S) | open good DB; open damaged DB | Write -> ErrReadOnly, file bytes unchanged; damaged -> ErrCorruptNoBackup, nothing moved | M1 |
| STO-058 | component | OccurrenceGood (R3 D) | FAILED then later SUCCESS same fy; ABANDONED only; two fys one FAILED newest; newest RETIRED + other good; newest QUEUED | true; false; false; true; false | M2 |
| STO-061 | component | MaxStartedAt excludeRunID (27 s15) | own row is the newest by started_at; one older row of another target | MaxStartedAt(ctx, ownID) returns the older row's started_at, not the own row's; MaxStartedAt(ctx, 0) returns the own row's; only the own row present -> nil | M2 |
| STO-059 | component | NewestTransferredBackup / RunsBetween / SettingsWithPrefix (R3 F) | rows without sync_started_at newer than one with; period edges; prefix with `%` and `_` | older transferred row returned; half-open; exact prefix only | M2 |
| STO-060 | component | UnresolvedAbandoned covers light jobs (R3 D) | ABANDONED report row, fy '' | returned | M1 |
| INT-STO-001 | integration | power-cut style kill mid-write loop (child process killed) | VM | DB passes quick_check; committed rows present | M1 |

## s14 Mutation-check targets
- `not_before <= now` (STO-025), `expires_at > now` (STO-041), `held_until < now` (STO-043), `ended_at < cutoff` (STO-050).
- `status='QUEUED'` guards in MarkRunning/Supersede/DeleteQueuedRetries (STO-026..028).
- `status_reason <> 'upgrade'` in CountAbandoned (STO-035).
- `r2.id > r.id` and the fy match in UnresolvedAbandoned (STO-034).
- K > newest (STO-012/013).
- PurgeRuns newest-good subquery ordering `started_at DESC, id DESC` (STO-049).
- `half-open` scheduled_for < to (STO-039).

## s15 UNVERIFIED items and open questions
- modernc DSN with `file:` URI and Windows path escaping (STO-003 proves on Windows CI).
- `PRAGMA user_version` set inside the migration tx is atomic with it (SQLite documents the header write as part of the tx; STO-014 proves).
- PROPOSED-ADD names: `aam.db.corrupt-<ts>-wal/-shm`, `aam.db.tmp`, `<dest>.tmp`; retention rules 4-5.
- (R3 ER-03, resolved) `ErrReaderVersion` = exit 6; unrecoverable DB = exit 7 (03 s15). EC-STO-1 closed.
- (R3 ER-10, resolved) closed incidents, terminal decisions and `config_changes` older than `RetentionDays` are purged by `PurgeIncidents`/`PurgeDecisions`/`PurgeConfigChanges`; open incidents and OPEN decisions never.

## s16 ADDED-R3 functions (exact signatures; owner spec = this one)

Other specs call these by exactly these names. Everything else other specs referred to (`NewestGoodBackup`, `HasGoodBackupSince`,
`RunningRows`, `HasAnyRow`, `OccurrenceExists`, `LastScheduled`, `NewDecision`, `SetSettings`, `FinishRun`, `SetPlan`,
`UpdateDetail`, `KV`, `QueuedRow`, `AbandonedWithoutLaterRow`) is NOT a store name: callers adapt (mapping below).

```go
// runs.go
func (tx *Tx) RunsBetween(ctx context.Context, from, to time.Time) ([]Run, error)            // also on *DB; half-open on scheduled_for
func (d *DB) NewestTransferredBackup(ctx context.Context, target, fy string) (*Run, error)    // also on *Tx
func (d *DB) OccurrenceGood(ctx context.Context, job, target string, scheduledFor time.Time) (bool, error) // also on *Tx
// settings.go
func (d *DB) SettingsWithPrefix(ctx context.Context, prefix string) (map[string]string, error) // also on *Tx
// retention.go
func (tx *Tx) PurgeIncidents(ctx context.Context, cutoff time.Time) (int, error)             // also on *DB wrapper
func (tx *Tx) PurgeDecisions(ctx context.Context, cutoff time.Time) (int, error)
func (tx *Tx) PurgeConfigChanges(ctx context.Context, cutoff time.Time) (int, error)
// db.go
const ModeReadOnly Mode                       // with ErrReadOnly
// types
Incident.Job string                          // ER-10
```

Name mapping for callers (R3 F): `NewestGoodBackup(t, fy)` = `LastGoodForFY(ctx, t, fy)`; `HasGoodBackupSince` = `HasGoodSince`;
`RunningRows` = `Running`; `HasAnyRow` / `OccurrenceExists` = `HasRowsFor`; `LastScheduled` = `NewestScheduledFor(job, target, "scheduled")`;
`NewDecision` = `Decision` + `CreateDecision`; `SetSettings(map)` / `FinishRun` / `SetPlan` / `UpdateDetail` = several methods inside ONE
`(*DB).Write(ctx, func(tx *Tx) error)` (`Finish`, `InsertOccurrence`, `SetSetting`, `MarkDecision`, `SetMode`, `MergeDetail`);
`AbandonedWithoutLaterRow` = `UnresolvedAbandoned`; `KV` is `[]struct{Key, Value string}` owned by the caller, applied with `tx.SetSetting`.
Continuation / retry / first-use rows join the caller's transaction: `InsertRun` / `InsertOccurrence` / `SetSetting` are `*Tx` methods, so
`runner` and `sched` pass one `*Tx` through (`Querier` is not needed).
