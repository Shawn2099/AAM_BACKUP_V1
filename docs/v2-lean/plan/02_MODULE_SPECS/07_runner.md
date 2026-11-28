# 07 internal/core/runner and internal/core/maint - run the queue, every backup pass, and the daily maintenance job

Status: rev 1, 2026-11-27, Opus spec writer; **R3 (2026-11-28)**: s3.3 rewritten against the real owner signatures, Tx-joining `WriteOccurrence`/`EnqueueOccurrence`,
`ApplyDecision` (ER-09), ER-01/04/12 wording, crash-loop and rollback rules, probe exit 3 first-use rule, light-job retry, maintenance gating (every R3 change carries an `R3` tag).
Binding references: `00`, `01`, `03` (frozen, R3). Every name used here is defined in `03` or in the owning spec of s3.3 unless it is marked **PROPOSED-ADD** or **NEEDED** (listed again in s15).
Test prefix `RUN` (runner `RUN-001..RUN-299`, maint `RUN-300..RUN-399`, Windows integration `INT-RUN-nnn`).

---

## s1 Purpose and scope

`internal/core/runner` (L3) owns the run queue and every row transition of the `runs` table that is not done by
the tick (`core/sched`, spec 08) or by a decision (`store`/`web`, spec 02/17):

- the **heavy worker** (one goroutine, FIFO by `runs.id`: jobs `backup`, `weekly_audit`) and the **light worker**
  (one goroutine, FIFO by `runs.id`: jobs `weekly_report`, `monthly_report`, `maintenance`, plus the deferred
  notification flush);
- the **DB-as-queue** (03 s18.1-s18.4): writing the QUEUED rows of an occurrence in one transaction, picking the
  next runnable row, budgets, MISSED/budget;
- the **phase state machine of one backup pass** `prepare -> guards -> plan -> transfer -> verify -> post`
  with every branch of 03 s18.5, s18.6, s18.9 and the classifier 03 s5;
- **transport retry rows**, the **startup sweep** with the **crash-loop guard** (03 s18.3), **first-upload state**
  (03 s3.7 `baseline_since`, 03 s18.4 session cap, continuation, `AAM-RUN-07`);
- the **run lock** `run\backup.lock` (gofrs/flock, 01 s3), foreground `aam run`;
- **Finish** per occurrence (NAS shutdown rule 03 s18.14), **terminal row writing**, then notify, Event Log and
  healthcheck calls;
- **stop behaviour** (ABANDONED `stop` / `upgrade`);
- **decision effects** `ApplyDecision` (R3 ER-09): the one function that writes a decision row and its effects.

`internal/core/maint` (L3) is the `maintenance` job driver (03 s9 `MaintenanceSchedule`): clock check, daily
`VACUUM INTO` keep `DBBackupsKept` (never gated on clock trust), retention (`RetentionDays`, incl. closed incidents, terminal decisions, `config_changes`, ER-10), FY folder creation, previous-FY deadline check
(03 s18.7; FY actions only on a trusted clock). Decision expiry is NOT here (the tick does it, 03 s18.2 step 2).

Implements: H7 (auto-adopt on an empty target), H8 (automatic first-upload continuation), H11 (FY retirement
and folder creation), H15 (upgrade mid-run re-runs), H19 detection (maintenance raises `AAM-FY-01`).
F-findings: F02, F09, F11, F14, F15 (follow-up rows for deferral), F17, F18, F19, F21, F27, F34, F36, F37, F42.
OD1 (previous-FY rule), OD5 (healthcheck calls).

---

## s2 Files (exactly as in 01 s4)

```text
internal/core/runner/runner.go       Runner: Deps, New, Run (heavy + light workers), Wake, Enqueue, RunForeground
internal/core/runner/queue.go        next runnable row selection, worker wait logic
internal/core/runner/occurrence.go   WriteOccurrence (joins the caller's Tx), EnqueueOccurrence (scheduled path of the tick), pass set, deadline
internal/core/runner/decision.go     ApplyDecision (R3 ER-09; ADDED-R3: 01 s4 must list this file)
internal/core/runner/pass.go         phase state machine of one backup pass
internal/core/runner/measure.go      probe, marker, size, walk, dry-run -> guard.Measurement (drives guard.Decide)
internal/core/runner/budget.go       deadline, remaining, MISSED-on-budget, step-limit capping (pure helpers)
internal/core/runner/retry.go        transport retry row, after_crash row, crash-loop guard (pure helpers + rows)
internal/core/runner/firstupload.go  first-upload state (exported FirstUploadState), session numbering, continuation occurrence
internal/core/runner/sweep.go        startup sweep
internal/core/runner/lock.go         backup.lock via gofrs/flock (the only importer of flock)
internal/core/runner/finish.go       occurrence end: healthcheck end + Target.Finish + shutdown counters; audit.RowWriter implementation
internal/core/runner/terminal.go     terminal row write (one tx) + notify
internal/core/runner/*_test.go       RUN-001..RUN-299
internal/core/maint/maint.go         maintenance job driver
internal/core/maint/retention.go     DB + logs + run_logs retention calls
internal/core/maint/fyactions.go     FY folder creation, previous-FY deadline check, LoadPrevFY
internal/core/maint/dbbackup.go      daily VACUUM INTO + keep DBBackupsKept
internal/core/maint/maint_test.go    RUN-300..RUN-399
```

No other file may be created in these packages.

---

## s3 Public API

(R3 F: this section was rewritten against the REAL signatures of the owner specs 02, 05, 09, 10, 12, 14, 16, 25, 27. Where an
owner lacks something, the item is marked **NEEDED** and listed in s15.)

### s3.1 runner

```go
// Errors (sentinels, compared with errors.Is)
var ErrLockHeld      = errors.New("runner: backup.lock is held by another process")
var ErrBusy          = errors.New("runner: an occurrence of this (job, target) is QUEUED or RUNNING")
var ErrUnknownJob    = errors.New("runner: unknown job")
var ErrUnknownTarget = errors.New("runner: target not configured")
// ApplyDecision errors (R3 ER-09; web 17 and cli 22 map them: BadRequest 400/exit 2, Stale 409/exit 1, ClockWrong 409/exit 1, NotAllowed 422/exit 1)
var ErrBadRequest, ErrStale, ErrClockWrong, ErrNotAllowed error

type RcloneRunner interface {                       // *rclone.Tool satisfies it (10 s3.3, s3.6); tests use the real Tool + fakerclone
    Run(ctx context.Context, req rclone.Request) (rclone.Result, error)
    CheckVersion(ctx context.Context, runDir string) (version string, fault string)
}

type Deps struct {
    Store       *store.DB                // spec 02; always the real DB (tempenv in tests)
    Tool        RcloneRunner
    Targets     map[string]target.Target // "cloud" always, "nas" only when [nas] exists
    Notify      Notifier                 // *notify.Notifier satisfies it (spec 14)
    Audit       *audit.Job               // spec 13
    Maint       *maint.Job               // this spec
    Report      ReportRunner             // adapter over report.Run (spec 16)
    Clock       *clockcheck.Checker      // spec 27
    Source      SourceFS                 // adapter over package source (spec 09)
    Config      func() *config.Config    // current validated config snapshot
    Paths       paths.Paths              // spec 28
    Now         func() time.Time         // the one clock of the graph (AAM_FAKE_NOW in testseams)
    Log         *slog.Logger
    BootID      string                   // system boot time RFC 3339 (winsys; one stable value per boot, 21 s6)
    PID         int
    FlagPurpose func() string            // "" | "upgrade" | "rollback" | "uninstall" of a FRESH maintenance.flag (spec 08/26 reader)
    DiskFree    func(path string) (int64, error) // winsys.DiskFreeBytes
}

func New(d Deps) (*Runner, error)                        // validates Deps; no I/O
func (r *Runner) AcquireLock() (*Lock, error)            // TryLock once; ErrLockHeld if busy. Callers: app, cli run
func (r *Runner) AcquireLockWait(ctx context.Context) (*Lock, error) // TryLock every TickInterval until ok or ctx done. Caller: app startup step 6; the app's control loop must keep reading the service control channel while this waits (26 s6)
func (l *Lock) Release() error                           // tests and cli only; the service never releases (process exit does)
func (r *Runner) Sweep(ctx context.Context, flagPurpose string) (SweepReport, error) // caller: app (startup), RunForeground
func (r *Runner) Run(ctx context.Context) error          // starts both workers; returns after ctx is done and both workers wrote their stop rows. Caller: app
func (r *Runner) Wake()                                  // non-blocking; wakes both workers. Callers: sched tick (every tick), Enqueue, EnqueueOccurrence

// Occurrence writing (R3 F). ONE implementation, two entry points.
func (r *Runner) WriteOccurrence(ctx context.Context, tx *store.Tx, o OccurrenceSpec) (OccurrenceResult, error) // joins the CALLER's tx; writes rows + first-use FY settings; never wakes (caller wakes after commit)
func (r *Runner) EnqueueOccurrence(ctx context.Context, w OccurrenceWrite) (OccurrenceResult, error)            // scheduled path (sched tick): ONE db.Write tx = gap row + WriteOccurrence + superseding + retry deletion + incident re-pointing; after commit: Notify.OnRunEnd for the gap and superseded rows, Wake. Caller: sched tick step 11
func (r *Runner) Enqueue(ctx context.Context, m ManualRequest) ([]OccurrenceResult, error)                      // manual: busy check + WriteOccurrence in ONE db.Write tx, then Wake. Callers: web /trigger, ApplyDecision (run_now), setup (first upload), cli run (service running)
func (r *Runner) RunForeground(ctx context.Context, m ManualRequest) (ForegroundResult, error)                  // caller: cli run while the service is stopped (lock already held)
func (r *Runner) ApplyDecision(ctx context.Context, q DecisionRequest) (ApplyResult, error)                     // R3 ER-09; s6.18. Callers: web (17), cli decide (22)
type FirstUploadReader interface { GetTime(ctx context.Context, key string) (*time.Time, error); HasGoodSince(ctx context.Context, target string, since time.Time) (bool, error) } // *store.DB and *store.Tx satisfy it
func FirstUploadState(ctx context.Context, st FirstUploadReader, target string) (bool, error)                         // s6.10.1 (R3 F: the ONE definition; sched tick budget (08) and report call it)

type OccurrenceSpec struct {
    Job          string       // 03 s1 job names
    Target       string       // "cloud" | "nas" | "" (reports, maintenance)
    ScheduledFor time.Time    // occurrence identity (03 s18.1)
    Trigger      string       // "scheduled" | "manual" | "retry"
    Reason       string       // "" or, for retry: "first_upload" (continuations are written through this path)
    Actor        string       // detail_json.actor for manual ("web:admin", "cli:<DOMAIN\user>", "setup")
    FirstUploadSession int    // 0 = compute; >0 = continuation session number (firstupload.go)
    Passes       []fy.Pass    // nil = runner computes the full expected pass set (s6.1 step 3); the tick and continuations pass their own (R3 F: replaces OnlyFYs)
    SettingsInit []fy.Setting // first-use FY settings that go with Passes (tick passes fy.Effective.Init; nil when Passes is nil: the runner computes both)
}
type OccurrenceResult struct { RowIDs []int64; Passes []fy.Pass; DeadlineAt *time.Time; Empty bool }
type OccurrenceWrite struct {            // (R3 F) the ONE struct the tick fills; replaces 08's earlier "runner.OccurrenceWrite" sketch
    Spec      OccurrenceSpec             // Trigger "scheduled"
    Gap       *GapRow                    // nil = none
    Supersede bool                       // always true for the tick
}
type GapRow struct { ScheduledFor time.Time; MissedCount int }
type ManualRequest struct { Job, Target, Actor string }   // Target "" with Job weekly_audit = every configured target
type ForegroundResult struct { RowIDs []int64; AllGood bool } // cli exit 0 if AllGood else 1
type SweepReport struct { Abandoned []int64; RetryRows []int64; CrashLoops []int64; BudgetGone []int64 }

// ER-09. web 17 re-exports these types; 17's PrepareDecision keeps only UI wording (the summary sentence); every row/setting effect is here.
type DecisionRequest struct {
    Kind      string    // allow_deletes | adopt_target | retire_folder | extend_final
    Target    string    // cloud | nas
    FY        string    // "" or FYyy-yy
    FromRunID int64     // 0 = pick the newest qualifying row (CLI only)
    RunNow    bool      // allow_deletes only
    Actor     string    // "web:admin" | "cli:<DOMAIN\user>" (03 s3.3 created_by)
}
type ApplyResult struct {
    DecisionID int64
    RetiredRunID int64         // retire_folder: the RETIRED row id, else 0
    RunNowRows []int64         // allow_deletes with RunNow: rows written by Enqueue
    RunNowErr  error           // ErrBusy etc.: the decision stays valid, the caller shows the message
    Closed     []string        // incident keys closed by notify.CloseFor
}
```

Interfaces declared in `runner.go` (implemented by the real packages):

```go
type Notifier interface {                           // *notify.Notifier satisfies it (14 s3); the Event Log write is INSIDE OnRunEnd
    OnRunEnd(ctx context.Context, run store.Run, info notify.RunEndInfo) error
    Raise(ctx context.Context, ev notify.Event) error
    CloseKey(ctx context.Context, key, note string) error
    CloseFor(ctx context.Context, target, fy string, classes []string, note string) ([]string, error)
    Flush(ctx context.Context) error                // sends due mails; also releases expired holds (14 s6.12)
    Ping(ctx context.Context, kind notify.PingKind) // PingStart | PingSuccess | PingFail; no-op when healthcheck_url is empty
}
type ReportRunner func(ctx context.Context, kind report.Kind, scheduledFor time.Time) (status, faultCode string) // = report.Run bound to its Deps (16 s3); builds, renders, sends through notify.SendReport; "SUCCESS" or "FAILED" + AAM-MAIL-01/02/SYS-13
type SourceFS interface {                           // thin struct in app over package source (09 s3.2)
    FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error) // errors: source.ErrSourceMissing | ErrSourceUnreadable
    CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error)              // errors: ErrParentMissing | ErrCreateFailed | ErrNotDir
    Mtimes(root string, rel []string) map[string]source.Mtime
    SourceTimes(root string, rel []string) map[string]source.TimeInfo   // 09 s3.2, used by verify/audit (13)
    AncestorTimes(root string, rel []string) map[string]source.TimeInfo
    DestTimes(root string, rel []string) map[string]source.TimeInfo
    NewestTime(ctx context.Context, folder string, ignore []string) (source.TimeInfo, error)
}
```

### s3.2 maint

```go
type Deps struct {
    Store *store.DB; Notify MaintNotifier; Clock *clockcheck.Checker; Source MaintSourceFS // local interfaces (maint is below runner in L3)
    Config func() *config.Config; Paths paths.Paths; Now func() time.Time; Log *slog.Logger
    DiskFree func(path string) (int64, error)
    Purge func(dir string, age time.Duration, now time.Time) ([]string, error) // = runlog.PurgeOlderThan (25 s3)
}
func New(d Deps) *Job
func (j *Job) Run(ctx context.Context, row store.Run) Result      // caller: runner light worker
type Result struct {
    Status    string          // "SUCCESS" or "FAILED" only (03 s4.1)
    Fault     string          // "" or 03 s6 code of the first failing step (AAM-CLK-03 when the clock is SKEWED and nothing else failed)
    Clock     clockcheck.Result // -> detail_json.clock via Result.DetailJSON()
    Steps     []StepResult    // name, ok, error text (logged; not stored as a column)
}
// Shared with runner (runner imports maint, 01 s2 L3 order). Pure reads; the caller writes Effective.Init in its OWN tx (05 s3.1 "Persistence is the caller's").
type SettingsGetter interface { GetSetting(ctx context.Context, key string) (string, bool, error) } // *store.DB and *store.Tx satisfy it
func LoadPrevFY(ctx context.Context, g SettingsGetter, target string, now time.Time, cfg *config.Config) (fy.Effective, error)
func FYConfig(cfg *config.Config) (fy.Config, error)             // parses fy.overlap_activate_on / fy.old_year_deadline with fy.ParseMonthDay; also used by sched (08)
```

### s3.3 Required from other modules (R3 F: REAL owner signatures; the owner wins on any difference)

| Module (spec) | Real name used here | Used for |
|---|---|---|
| store (02) | `db.Write(ctx, func(tx *store.Tx) error)`; every write below is a `*Tx` method (reads exist on `*DB` and `*Tx`). One terminal write = ONE `Write` (see s6.16) | all transactions |
| store (02) | `tx.InsertOccurrence(ctx, []store.NewRun) ([]int64, error)`; `tx.InsertRun(ctx, store.NewRun) (int64, error)` | occurrence rows; gap, retry, continuation, after_crash, RETIRED rows |
| store (02) | `NextRunnable(ctx, jobs []string, now) (*store.Run, error)`; `EarliestNotBefore(ctx, jobs) (*time.Time, error)` | queue |
| store (02) | `tx.MarkRunning(ctx, id, store.RunStart{StartedAt, BootID, PID, RunDir}) error`; `tx.SetPhase(ctx, id, phase)`; `tx.StartTransfer(ctx, id, at)`; `tx.SetMode(ctx, id, mode, decisionID *int64)`; `tx.SetRcloneVersion(ctx, id, v)`; `tx.MergeDetail(ctx, id, patchJSON string)` | phase writes, detail (verdicts, plan, progress, locked, clock, transport) |
| store (02) | `tx.Finish(ctx, id, store.Terminal{Status, StatusReason, FaultCode, EndedAt, counters incl. PlannedDeletes and DestFiles, DetailPatch}) error` (QUEUED -> terminal allowed for MISSED/budget) | terminal; there is NO `FinishRun`/`SetPlan`/`UpdateDetail`: the runner composes `Finish` + `InsertRun` + `SetSetting` + `MarkDecision` inside one `Write` (02 s16 mapping) |
| store (02) | `GetRun(ctx, id)`; `RowsForOccurrence(ctx, job, target, scheduledFor) ([]store.Run, error)`; `OccurrenceGood(ctx, job, target, scheduledFor) (bool, error)` (02 s16; the s18.1 rule, ONE definition); `OpenOccurrenceExists(ctx, job, target) (bool, error)`; `QueuedFor(ctx, job, target)`; `Supersede(ctx, ids, byID)`; `DeleteQueuedRetries(ctx, job, target)`; `tx.DeleteQueued(ctx, ids []int64) (int, error)` (02 s3.3; status QUEUED only; light-job superseding deletes, 08 s6.4) | budget, finish, healthcheck, enqueue |
| store (02) | `AbandonRunning(ctx, reason string, endedAt) ([]store.Run, error)`; `UnresolvedAbandoned(ctx) ([]store.Run, error)`; `CountAbandoned(ctx, job, target, scheduledFor, fy) (int, error)` (counts `status_reason='crash'` ONLY, 03 s18.3 R3; 02 s3.3 says the same) | sweep |
| store (02) | `OpenDecision(ctx, target, fy, kind string, now) (*store.Decision, error)` (NOTE argument order); `tx.MarkDecision(ctx, id, state, usedRunID *int64) error`; `tx.CreateDecision(ctx, store.Decision) (int64, error)`; `DeletedUnderDecision(ctx, id)`; `RowsUsingDecision(ctx, id int64) ([]store.Run, error)` (02 s3.4) (NULL `files_deleted` must count as that row's `--max-delete`, s6.7 step 4; `DeletedUnderDecision` counts NULL as 0 = not fail-safe) | G3, adopt, ApplyDecision |
| store (02) | `HasGoodSince(ctx, target, since time.Time) (bool, error)` (zero `since` = no lower bound); `LastGoodForFY(ctx, target, fy) (*store.Run, error)`; `LastGoodForTarget(ctx, target)`; `NewestTerminal(ctx, job, target, fy)`; `NewestWithStatus(ctx, job, target, fy, status)`; `ListRuns(ctx, store.RunFilter{...})` | first-upload state, previous-FY rule, audit one-way, decisions |
| store (02) | `tx.SetShutdownDetail(ctx, id, json string)`; `tx.SetDecisionID(ctx, id, decisionID)` | Finish (03 s4.2 exceptions) |
| store (02) | `GetSetting/SetSetting/DeleteSetting`, `GetTime/SetTime`, `GetInt/SetInt`, `GetJSON/SetJSON`; key builders `KeyInstalledAt`, `KeyAdoptedMarkerID(t)`, `KeyBaselineSince(t)`, `KeyNASWokenByUs`, `KeyNASShutdownFailNights`, `KeyFYState(t, fy)`, `KeyFYRetiredAt(t, fy)`, `KeyClockLast`; `KeyFirstRun(target)` (02 s3.7) (03 s3.7 `first_run:<target>`) | settings |
| store (02) | `MaxStartedAt(ctx, excludeRunID int64) (*time.Time, error)`; `VacuumInto(ctx, dest)`; `PruneBackups(root, keep)`; `PurgeRuns/PurgeNotifications/PurgeIncidents/PurgeDecisions/PurgeConfigChanges(ctx, cutoff) (int, error)` (ER-10) | maint |
| store (02) | `IncidentsByFollowup(ctx, runID)`, `PutIncident(ctx, store.Incident)` | re-pointing of held follow-ups (s6.1b) |
| fy (05) | `fy.Of`, `fy.FY.Name/Prev/Next/Start`, `fy.ExpectedPasses(cfg fy.Config, now, prev fy.Effective) ([]fy.Pass, error)`, `fy.EffectivePrev(target, now, fy.Stored, installedAt, cfg) fy.Effective` (inside `maint.LoadPrevFY`), `fy.OnGoodRun(e, target, runStartedAt, now) (Effective, Change)`, `fy.OnDeadline(e, target, now, clockAllows, hasQualifyingGood bool) (Effective, Change)`, `fy.OnExtend`, `fy.OnRetire` (errors `fy.ErrNotPreviousFY`), `fy.FoldersToCreate(cfg, now) []fy.FY`; `Change{Writes []fy.Setting; Retired, Held bool; CloseFinal string; CloseRetiredChanged bool}` | passes, retirement, decisions, maint |
| guard (09) | `guard.Decide(m guard.Measurement, in guard.Inputs) guard.Result` (the single order; `Result.Need` names the next measurement: `probe`, `adopt`, `size`, `walk`, `create_folder`, `dryrun`, `free_space`); `guard.TargetFacts{DestIsLocal, MarkerPresent, RootEmpty, MarkerID, AdoptedID, Adopt *AdoptDecision, RootMissing, FirstRun}` (09 s3.1: `RootMissing` = probe exit 3, `FirstRun` = setting `first_run:<t>`); `guard.G3Input`, `guard.AllowDecision`, `guard.Limits`, `guard.Cap`, `guard.ExpiresAt`, `guard.Backstop(mode, maxDeleteHit, decisionID) (*Verdict, cancelDecision int64)` | guards, plan, decisions |
| source (09) | `source.FirstRegularFile(ctx, root, ignore) (WalkResult, error)`; `source.CreateFYFolder(parent, f, now) (CreateResult, error)`; `source.Mtimes(root, rel) map[string]Mtime` (via `SourceFS`) | walk, folders, verify |
| rclone (10) | `Tool.Run(ctx, rclone.Request{Step, Args, Env, RunDir, Limit, HardDeadline, StallWatch, NoOutputLimit, Redact, Handler}) (Result, error)` (error only for an invalid request -> `AAM-SYS-13`); `Tool.CheckVersion(ctx, runDir) (version, fault string)`; builders `BuildProbe/BuildMarkerRead/BuildMarkerWrite/BuildSize/BuildDryRun/BuildTransfer(TransferArgs)/BuildCheck(kind, src, remote, runDir, TreeOpts)` and `MarkerPath`; `ReadStdout(res, max)`, `ParseLsjsonRoot`, `ParseSizeJSON`, `ParseCombined(io.Reader)`; `Result.Summary` (`Plan`, `LockedPaths`, `FinalAttemptErrors`, `FinalErrorCount`, `MaxDeleteHit`), `Result.Stats`, `Result.Killed`, `Result.SpawnErr`; `TransportFault(kind, lines, stderr) rclone.Fault{Code, Retryable, Class, Phrase}`; `Classify(rclone.ClassifyInput{R, Transport, FirstUpload}) rclone.Outcome{Status, Reason, Fault, Retry, Row}`; `Handler{Copied(path), Progress(p)}`. `NoOutputLimit` is 10 s3.3 (R3 D) | all rclone steps |
| target (core/target; types 12 s3, 11 s3) | `Target`: `Name, Kind, Root, Remote(target.Pass), Env, Prepare(ctx, log, target.PrepareOptions) error` (`*target.FaultError{Code, Retryable}`), `FreeBytes(ctx)` (-1 = n/a), `DestIsLocal(ctx, root string) (bool, error)`, `Finish(ctx, target.FinishInput{AllPassesGood, RetryPending, RunDir}) (target.FinishResult{Attempted, Verified, Skipped, Error, Exit}, error)`. NAS only (type-asserted against an interface the runner declares itself, `versioned`, because core/target cannot name `nas.PurgeInput`): `VersionsDir(fy string, syncStartedAt) string`, `PurgeVersions(ctx, nas.PurgeInput{Now, ClockResult}) nas.PurgeResult`. (defined in 12 s3, file `core/target/target.go`): `target.MarkerInfo`, `target.ParseMarker(b []byte) (MarkerInfo, error)` (`MarkerInfo.ID` lowercase UUID), `target.NewMarkerJSON(id string, now time.Time, targetName, version string) []byte`, `target.NewMarkerID(r io.Reader) (string, error)` | guards, post, finish |
| nas (12) | `nas.NextFailNights(prev int, r target.FinishResult) (next int, raise bool)` (pure) | finish |
| notify (14) | `Notifier` interface in s3.1; `notify.RunEndInfo{Followup *store.Run, CrashLoop, FirstUploadDone bool, RetiredFY string, Verdicts []notify.Verdict}`; `notify.Event{Code, Target, FY, Guard, Extra, RunID, Vars}`; `notify.IncidentKey(class, target, fy, code, extra)`. `OnRunEnd` is idempotent per effect (14 s6.1 step 0): the Event Log write is skipped when its `EVENTLOG` marker for the run id exists, the outcome raise is skipped only when the key's `LastRunID == run.ID`, closing and follow-up release always run - the sweep re-offers old ABANDONED rows (s6.12) | terminal, sweep |
| verify (13) | `verify.DailyPrecheck`, `verify.DecideDaily`, `verify.NormPath`, `audit.RowWriter` (this spec implements it, s6.3a), `audit.Job.Run(ctx, rows, rw)` | verify, audit |
| report (16) | `report.Run(ctx, d, kind, scheduledFor) (status, faultCode string)` (bound into `ReportRunner`) | light worker |
| runlog/applog (25) | `runlog.Create(runLogsDir, startedAt, job, target, fy, id) (runlog.Dir, error)`, `runlog.Open`, `Dir.File(name)`, `runlog.PurgeOlderThan(dir, age, now) ([]string, error)`; `applog.WithRunFile(base, path) (*slog.Logger, io.Closer, error)` | run folder, run.jsonl, maint |
| clockcheck (27) | `Checker.Check(ctx, now, lastStarted time.Time, p clockcheck.Purpose) clockcheck.Result{Kind, SkewS, Source, ForwardSuspect, Reason}`, `Result.AllowsFYActions()`, `Result.AllowsDeadlineAction()`, `Result.DetailJSON()`, `Result.SettingJSON(at)`; `Result` fields `{Kind, SkewS, Source, Plausible, ForwardSuspect, Reason}`. The runner and maintenance call `store.MaxStartedAt(ctx, <own row id>)` (resolved: excludeRunID, 27 s15), so the row itself is never its own reference | prepare, maint |
| faults (04) | `faults.Retryable(code) bool`, `faults.Lookup(code)` | retry rows |
| paths/buildinfo (28) | `paths.Lock()`, `Heartbeat()`, `MaintenanceFlag()`, `DBBackup(day)`, `RunLogsDir()`, `LogsDir()`, `Paths.Root`; `buildinfo.IST()`, `buildinfo.Version` (R3: the earlier `Location()` is gone) | files |
| sched (08) | calls `EnqueueOccurrence` and `Wake` every tick; job table has rows `(weekly_audit, cloud)` and `(weekly_audit, nas)` (ER-07) | - |
| app (26) | passes `FlagPurpose`, calls `AcquireLockWait`, `Sweep`, `Run`, cancels ctx on stop and waits for `Run` to return | lifecycle |

---

## s4 Data owned

| Item (03 ref) | runner | maint |
|---|---|---|
| `runs` rows (s3.2) | inserts QUEUED rows of occurrences, retry rows, continuation rows; every transition QUEUED -> RUNNING -> terminal for backup and light jobs; MISSED/budget; sweep ABANDONED; `detail_json.shutdown` | none (its own row is written by runner) |
| `runs.detail_json` (s3.6) | `verdicts`, `plan`, `deletes_held`, `locked_paths`, `locked_count`, `progress`, `first_upload`, `verify`, `clock`, `exit_code`, `killed`, `transport`, `shutdown`, `actor`, `nothing_to_do` | `clock` (returned in Result; runner writes it) |
| `decisions` (s3.3) | `allow_deletes` -> USED / CANCELLED; `adopt_target` -> USED / CANCELLED; `ApplyDecision` (R3 ER-09) creates every kind (OPEN for allow/adopt, USED for retire/extend) and cancels superseded OPEN ones | none (expiry is the tick's) |
| settings (s3.7) | `adopted_marker_id:<t>`, `baseline_since:<t>` (adopt), `first_run:<t>` (read for the guard; deleted on adoption, R3 D; written only by setup), `nas_woken_by_us` (clear after verified shutdown), `nas_shutdown_fail_nights`, `fy_state:<t>:<fy>` (`retired`), `fy_retired_at`, `fy_active_since` and `final_deadline` (first use, `fy.Effective.Init` via `maint.LoadPrevFY`; R3 D: also `fy_state=retired` + `fy_retired_at` for an install-floor retirement), `clock_last` | `fy_state` (`held`, repair `retired`), `fy_retired_at` (repair), `final_deadline`/`fy_active_since` (first use), `clock_last` |
| files (s10, s11) | `run\backup.lock` (never deleted), run folder (through runlog), `copied.txt`, `locked.txt`, `marker.json` | `aam.db.bak-YYYY-MM-DD` (create or replace the same-day file, delete beyond `DBBackupsKept` through `store.PruneBackups`) |
| reads only | `config.toml` snapshot, `installed_at`, `schedule_changed_at:*`, `incidents` (never), secrets (never: targets do) | runs/notifications for purge (through store), `run_logs\`, `logs\` |

The runner never writes SQL text, argv text or mail text (01 s5).

---

## s5 States and transitions

### s5.1 Full state/transition table of `runs` rows

"Writer" is the code that performs the transition. Every arrow is one writer transaction.

| # | From | To | Condition | Writer | Fields written |
|---|---|---|---|---|---|
| T1 | (none) | QUEUED | occurrence enqueued (tick or manual), non-empty pass set | runner `WriteOccurrence` | all identity fields, `trigger`, `reason`, `scheduled_for`, `enqueued_at=now`, `not_before=NULL`, `deadline_at`, `phase=''`, `app_version`, `detail.first_upload`/`actor` |
| T2 | (none) | QUEUED `retry/transport` | terminal FAILED with retryable fault, s6.9 rule | runner terminal tx (s6.16) | same `scheduled_for`, `deadline_at`, `fy`, `pass_order`; `not_before = ended_at + RetryAfter` |
| T3 | (none) | QUEUED `retry/after_crash` or `retry/upgrade` | sweep s6.12 (backup, audit AND light rows: R3, every row has a deadline) | runner sweep | same identity, `not_before=NULL` |
| T4 | (none) | QUEUED `retry/first_upload` | continuation s6.10 | runner terminal tx (`WriteOccurrence` inside the same Tx) | new `scheduled_for=now`, own deadline |
| T5 | (none) | MISSED `gap` | tick 03 s18.2 step 5 | sched (spec 08) | - |
| T6 | QUEUED (scheduled) | MISSED `superseded` | tick step 6 | sched | - |
| T7 | QUEUED (retry) | deleted | tick step 6 | sched | - |
| T8 | (none) | RETIRED | `retire_folder` decision (03 s18.8) | runner `ApplyDecision` (R3 ER-09) | `status_reason`, `fy`, `ended_at` |
| T9 | QUEUED | MISSED `budget` | head of queue (backup/audit rows only), `deadline_at - now <= BudgetMinRemaining` (s6.4), or a step cap <= 0 before transfer | runner | `ended_at`, `fault_code=AAM-RUN-03`; `started_at` stays NULL when no phase ran |
| T10 | QUEUED | FAILED `fault` `AAM-SYS-13` | row cannot run: target not configured, or row FY shape does not match `source.mode`, or run folder cannot be created (then `AAM-SYS-05` if runtime free < `MinFreeRuntimeBytes`) | runner | `ended_at`, detail note |
| T11 | QUEUED | RUNNING (`phase=prepare` backup/audit, `run` light) | worker picks it, run folder created | runner (audit rows: through runner RowWriter, spec 13) | `started_at`, `run_dir`, `boot_id`, `pid`, `app_version`, `phase` |
| T12 | RUNNING | RUNNING (next phase) | phase start; written BEFORE the phase acts | runner | `phase` (+ `sync_started_at`, `mode`, `decision_id` at `transfer`) |
| T13 | RUNNING | any terminal of 03 s4.1 for its job | s6 phase outcomes | runner `tx.Finish` (s6.16) | status, reason, fault, `ended_at`, counters, detail |
| T14 | RUNNING | ABANDONED `stop` / `upgrade` | ctx cancelled (service stop); `upgrade` when `FlagPurpose()` is `upgrade` or `rollback` at that moment (R3: neither counts toward the crash-loop guard) | runner (stop path, no notify) | `ended_at`, `detail.killed=stop` if rclone was running |
| T15 | RUNNING | ABANDONED `crash` / `upgrade` | found RUNNING by the sweep (`upgrade` for flag purpose `upgrade` or `rollback`) | runner sweep | `ended_at=now` |
| T16 | terminal | terminal (same) | `detail_json.shutdown` on the newest row of the occurrence; `decision_id` | runner Finish / plan | only those fields (03 s4.2) |

No other transition exists. A terminal row is never re-opened. QUEUED rows are never ABANDONED (03 s18.3 step 4).

### s5.2 Phase machine of one backup pass (row in RUNNING)

| Phase | Steps (s6.5-s6.8) | Ends the pass with | Next |
|---|---|---|---|
| `prepare` | clock, rclone version, runtime free, Target.Prepare with retries | FAILED `AAM-CLK-03` / `AAM-TOOL-01` / `AAM-TOOL-03` / `AAM-SYS-05` / Prepare code; ABANDONED on stop | `guards` |
| `guards` | probe, marker_read, target guard (+ adopt), size, FY folder creation, G1 (all through `guard.Decide`, s6.6) | BLOCKED `target` (DST-07/08/09/10) / `g1` (SRC-03); FAILED DST-12/13, SRC-01/02/04, transport faults, TOOL-02/03; SUCCESS `nothing_to_do`; ABANDONED | `plan` |
| `plan` | dry-run, numbers, G3, NAS free space | FAILED DEL-02 / DST-11 / NAS-05 / TOOL-02/03; MISSED budget (cap <= 0); ABANDONED | `transfer` |
| `transfer` | sync/copy, copied.txt, locked.txt, classify | classifier 03 s5 rows 1-13; ABANDONED | `verify` only if transfer status (after mode mapping s6.8.4) is SUCCESS, LOCKED_FILES or COPY_ONLY; else `post` |
| `verify` | daily check (spec 13 `verify.DecideDaily`) | CHECK_FAILED `differences` / `could_not_check`; ABANDONED | `post` |
| `post` | NAS `_versions` purge, decision state, `deletes_held`, previous-FY retirement, follow-up rows | never changes the status (warnings only) | terminal |

`post` is entered by every pass that reached `transfer`. A pass that ends in `prepare`, `guards` or `plan`
goes straight to its terminal write with its phase kept.

### s5.3 Light job rows: `''` -> `run` -> SUCCESS | FAILED (or ABANDONED on stop/crash; R3: an ABANDONED light row is retried once inside `LightJobWindow`, s6.12).

### s5.4 Lock: Unlocked -> Held (TryLock ok) ; Held -> Unlocked only by process exit (or `Release` in cli/tests).

---

## s6 Algorithms

Marking: **[pure]** = no I/O, unit-tested; **[io]** = component-tested with tempenv + fakerclone + fakeclock.
(R3: this section was rewritten for the real owner signatures of s3.3; every behavioural change carries an R3 tag.)

### s6.1 WriteOccurrence [io] (occurrence.go) - joins the caller's transaction

`WriteOccurrence(ctx, tx, o)`:

1. Validate: `Job` in 03 s1; for `backup`/`weekly_audit` the target must be in `Deps.Targets` (else `ErrUnknownTarget`);
   reports and maintenance require `Target == ""`.
2. `cfg := Config()`; `now := Now()`.
3. Pass set (R3 F):
   - `o.Passes != nil` (tick, continuation): use them as given, with `o.SettingsInit`.
   - non-backup, non-audit jobs: one pass `{FY:"", Order:0}`.
   - `source.mode = whole_drive`: one pass `{FY:"", Order:0}`.
   - `source.mode = fy`: `e := maint.LoadPrevFY(ctx, tx, target, now, cfg)` (s6.15.6); `passes := fy.ExpectedPasses(fyCfg, now, e)`
     (order current 0, previous 1 only when state `active`, next 2 in the activation window; 03 s18.7); `SettingsInit = e.Init`.
     (R3 D: for an install-floor retirement `e.Init` contains `fy_state=retired` AND `fy_retired_at`; see s15 NEEDED 05.)
4. Empty pass set: write nothing, log `enqueue` INFO "empty pass set", return `Empty=true` (the gap row of `EnqueueOccurrence` is not written either).
5. First-upload: for `backup` only, `fu := FirstUploadState(ctx, tx, target)` (s6.10.1). Session number `k` = `FirstUploadSession`
   if > 0, else 1 when `fu`, else 0.
6. Deadline (03 s18.4) [pure helper `deadlineFor(job, target, scheduledFor, fu, cfg)`]:
   `backup`: `scheduled_for + FirstUploadSessionHours` if `k > 0`, else `+ cloud.max_hours` / `nas.max_hours`;
   `weekly_audit`: `+ jobs.audit_max_hours`; reports and maintenance: `scheduled_for + LightJobWindow` (R3: they now have a
   deadline so an ABANDONED light row can be retried inside it, s6.12; the head-check of s6.4 does NOT apply to them).
7. Build one `store.NewRun` per pass: `Job, Target, FY, PassOrder, Trigger, Reason, ScheduledFor, NotBefore=nil, DeadlineAt, Status=QUEUED,
   AppVersion=buildinfo.Version`, `DetailJSON`: `{"first_upload":{"session":k,"bytes_done":0,"bytes_total":0}}` when `k>0`, plus `"actor"` for manual.
8. `tx.InsertOccurrence(ctx, rows)` then `tx.SetSetting` for every `SettingsInit` entry, all in the CALLER's tx. Error -> return it (the
   caller's tx rolls back; nothing written).
9. Log `enqueue` (job, target, scheduled_for, row ids). Return ids. WriteOccurrence never calls `Wake()` (the caller does after commit).

### s6.1b EnqueueOccurrence (scheduled path of the tick) [io]

`EnqueueOccurrence(ctx, w)` (R3 F: the exact contract spec 08 s6.4 step 11 relies on):

1. Resolve the pass set and deadline exactly as s6.1 steps 1-6 WITHOUT writing (empty -> return `Empty=true`, nothing written, the gap row included).
2. ONE `Store.Write` tx:
   a. `w.Gap != nil` and the job has MISSED rows (backup, weekly_audit): `tx.InsertRun(NewRun{Status MISSED, StatusReason gap, Trigger scheduled,
      FY "", ScheduledFor Gap.ScheduledFor, EndedAt now, DetailJSON {"missed_count":n}})` = `gapID`.
   b. `res := WriteOccurrence(ctx, tx, w.Spec)`.
   c. `w.Supersede`: `q := tx.QueuedFor(job, target)` (QUEUED and RUNNING rows of the job/target, id order). `stale` = QUEUED rows with trigger `scheduled` and
      `scheduled_for < Spec.ScheduledFor`; `retries` = QUEUED rows with trigger `retry`. Manual rows and RUNNING rows are untouched.
      - jobs with MISSED rows: `tx.Supersede(ids(stale), res.RowIDs[0])`; light jobs: `tx.DeleteQueued(ids(stale))` (**NEEDED** 02).
      - incidents held on a retry row about to be deleted: for each `retry r` and each `inc` of `tx.IncidentsByFollowup(r.ID)`: set `inc.FollowupRunID` =
        the id of the new row with the same `fy` as `r`, else the first new row; `tx.PutIncident(inc)` (E-17 / TCK-021).
      - `tx.DeleteQueuedRetries(job, target)`.
3. After commit (errors logged only): `Notify.OnRunEnd(gapRow, RunEndInfo{Followup: first new row})` and, for every superseded row,
   `Notify.OnRunEnd(row, RunEndInfo{Followup: the new row with the same fy, else nil})` (03 s18.10, ER-15 G-15(c): no same-fy row = no deferral).
4. `Wake()`. Return `res`.

On a tx error nothing is written and the tick retries the same evaluation next tick (08 s6.4 step 11).

### s6.2 Enqueue (manual) [io]

1. Unknown job -> `ErrUnknownJob`. `backup` needs a configured target (`ErrUnknownTarget`).
2. Targets: `weekly_audit` with `Target==""` = every configured target in the order cloud, nas; otherwise the one target.
3. ONE `Store.Write` tx (R3 F: check and insert in the same writer tx, so two callers cannot both pass): for each target
   `tx.OpenOccurrenceExists(job, target)` true -> `ErrBusy` (whole call, tx rolled back, nothing written); then
   `WriteOccurrence{Job, Target, ScheduledFor=Now(), Trigger="manual", Actor}` per target.
4. After commit: `Wake()`. Return the results.

### s6.3 Workers and queue (runner.go, queue.go) [io]

- `Run(ctx)` starts the heavy and light goroutines and returns when both have returned.
- **Heavy loop**: repeat until ctx done:
  1. `row := store.NextRunnable(["backup","weekly_audit"], now)`.
  2. None: wait for `Wake()`, or a timer at `EarliestNotBefore` (if any), or ctx done. Then loop.
  3. `backup`: `runPass(ctx, row)` (s6.4-s6.8), then `endOccurrenceIfComplete(row)` (s6.11).
  4. `weekly_audit`: collect every QUEUED row of the same occurrence that is runnable now (id order) and call
     `audit.Run(ctx, rows, rw)` where `rw` is the runner's `audit.RowWriter` (s6.3a). `endOccurrenceIfComplete` is NOT called for
     audits (audit calls `rw.FinishTarget`).
  5. A store error in steps 1-4: log `run_end` ERROR, wait `TickInterval` (or ctx done), loop. The row stays as it is.
- **Light loop**: repeat until ctx done:
  1. `row := store.NextRunnable(["weekly_report","monthly_report","maintenance"], now)`.
  2. Row: `runLight(ctx, row)` (s6.14). Then `Notify.Flush(ctx)`.
  3. None: `Notify.Flush(ctx)`; then wait for `Wake()` or ctx done. (R3 F: the tick wakes this worker every tick, so `Flush` runs at least once per
     `TickInterval`; that is how due incident holds are released and queued mails are sent, 14 s6.12. The tick itself never does network I/O.)
  4. Flush errors are logged only.
- **Ordering rule**: FIFO by `runs.id` inside each worker. A row with `not_before > now` is skipped (not blocking
  younger rows). The passes of one occurrence have consecutive ids (one tx), so they run back to back.
- Wake channel: buffered size 1; `Wake()` never blocks. The tick calls `Wake()` every tick, so rows inserted by
  another process (cli while the service runs) are picked up within one `TickInterval`.

### s6.3a audit.RowWriter implementation [io] (finish.go; R3 F: the 13 s3.2 interface)

| Method | Implementation |
|---|---|
| `HeadCheck(ctx, row)` | s6.4 head check; false = the runner wrote MISSED/budget (T9) |
| `Start(ctx, row)` | T11: run folder, `MarkRunning` phase `prepare`, `run.jsonl` logger, `Notify.Ping(PingStart)` only for backup rows (never audits) |
| `Prepare(ctx, row, t)` | s6.5 steps 1-4 (clock, rclone version, runtime free, `Target.Prepare` retries); returns `PrepareOutcome{OK, Status, Fault, FYActionsAllowed, Stopped, Clock}` |
| `SetPhase(ctx, id, phase)` | `tx.SetPhase` |
| `Finish(ctx, row, o)` | s6.16 terminal write (one tx) + `Notify.OnRunEnd` |
| `Abandon(ctx, row)` | T14 stop path (s6.13) |
| `FinishTarget(ctx, t, rows, shutdownAllowed)` | s6.11 steps 3-7 with `AllPassesGood = shutdownAllowed` computed by audit over the newest row per (occurrence, fy) |

### s6.4 Budget [pure] (budget.go)

- `remaining(deadline, now) = deadline - now`.
- **Head check** (before T11, backup and weekly_audit rows only; light rows skip it, R3): if `deadline_at != NULL` and `remaining <= BudgetMinRemaining` ->
  T9 MISSED/budget, no phase runs, `started_at` NULL. **PROPOSED-ADD** constant `BudgetMinRemaining = 60 s` (03 s18.4 uses the literal "60 s").
- **Max duration** at transfer start: `maxDurationS = floor((deadline_at - now) / 1 s)`. If `maxDurationS <= BudgetMinRemaining/1s`
  -> the pass ends MISSED/budget in phase `plan`, no transfer (rclone `--max-duration 0` means "no limit" and must never be passed).
- **Hard kill**: `rclone.Request.HardDeadline = deadline_at + HardKillGrace` (`Killed=deadline` when reached).
- **Step caps**: every rclone step before transfer and the walk get `limit = min(<own limit>, deadline_at + HardKillGrace - now)`.
  A cap <= 0 before the step starts -> MISSED/budget (no transfer happened).
- **Verify check limit** (R3 ER-12): `StepLimitCheck = min( max(deadline_at - now, StepLimitCheckMin), deadline_at + HardKillGrace - now )`.
  A good transfer that ends close to its deadline therefore still gets at least 10 minutes to be checked. Only when the grace-capped value is
  `<= 0` (the pass is already past `deadline_at + HardKillGrace`) does the check not start: CHECK_FAILED `could_not_check`,
  `detail.verify.skipped="no_time"` (fail closed). The old "remaining <= BudgetMinRemaining -> no_time" rule is gone.
- Limits are durations computed when the step starts and measured on the monotonic clock (a wall-clock jump
  during a step neither shortens nor lengthens it). Head checks use the wall clock.

### s6.5 Phase `prepare` [io] (pass.go)

T11 first: `lastStarted := store.MaxStartedAt(ctx, row.ID)` (own row excluded by id; resolved: excludeRunID, see s3.3 clockcheck row);
`startedAt := now`; `dir := runlog.Create(...)`. Failure -> T10 (`AAM-SYS-05` when `DiskFree(Root) < MinFreeRuntimeBytes` or unmeasurable,
else `AAM-SYS-13`). Then `tx.MarkRunning(id, RunStart{...})`; failure -> log ERROR, row stays QUEUED, worker waits `TickInterval` (nothing ran).
Open `run.jsonl` via `applog.WithRunFile`. If this row is the first row of its backup occurrence to start (no other row of the occurrence has `started_at`):
`Notify.Ping(PingStart)`.

1. **Clock**: `res := Clock.Check(ctx, now, lastStarted, purpose)` with `purpose = ForFY` when `source.mode = fy`, else `ForBackup`
   (weekly_audit uses `ForBackup` unless fy mode); write `detail.clock = res.DetailJSON()` and setting `clock_last = res.SettingJSON(now)`.
   - `res.Kind == SKEWED` -> FAILED `AAM-CLK-03` (Behind-the-last-run is already a SKEWED result in 27 s6.1 step 6).
   - `OK` -> `Notify.CloseFor(ctx, "", "", []string{"clock"}, "clock_ok")`.
   - `UNVERIFIED` -> continue (`AAM-CLK-02` is a log WARN only).
   - Remember `fyActionsAllowed = res.AllowsFYActions()` (`Kind != SKEWED && !ForwardSuspect`): it feeds `guard.Inputs.MayCreate` and s6.8.6 step 4.
2. **rclone version**: `Tool.CheckVersion(ctx, runDir)` (limit `StepLimitVersion`, 10 s3.1). `fault == AAM-TOOL-03` -> FAILED `AAM-TOOL-03`;
   `AAM-TOOL-01` -> FAILED `AAM-TOOL-01`. `tx.SetRcloneVersion`.
3. **Runtime free**: `DiskFree(Paths.Root)`. Error or `< MinFreeRuntimeBytes` -> FAILED `AAM-SYS-05`.
4. **Target.Prepare** with connectivity retries: attempt 1; on `*target.FaultError` whose `Code` is `AAM-NAS-01` or `AAM-NAS-07` (and `Retryable`;
   12 s3.1: NAS-02 is NOT retried because the wake already waited `WakeTimeout`) wait `ConnectRetryWait` and retry, at most `ConnectRetries` retries
   (4 attempts in total). ctx done during a wait -> ABANDONED stop. Final error -> FAILED with its `Code` (retry-row eligibility per s6.9).
   A non-`FaultError` error -> FAILED `AAM-SYS-13`. (NAS wake and `nas_woken_by_us` are inside `nas.Prepare`, spec 12.)

### s6.6 Phase `guards` [io] (measure.go) - driven by `guard.Decide`

(R3 F: the runner no longer re-implements the order of 03 s18.5; it loops over `guard.Decide`, which names the next measurement.)

```text
m  := guard.Measurement{}
in := guard.Inputs{Target, Mode: source.mode, PassOrder, FY, MayCreate: fyActionsAllowed && <source.path exists>, MinFreeNAS: MinFreeNASBytes}
loop: r := guard.Decide(m, in)
      if r.Phase != current phase -> tx.SetPhase(r.Phase)           // written BEFORE acting (T12)
      switch r.Need { "probe" | "adopt" | "size" | "walk" | "create_folder" | "dryrun" | "free_space" -> do it, fill m, continue }
      Outcome fail | block | nothing_to_do -> terminal write (s6.16) with r.Code / r.Reason / r.Verdicts appended to detail.verdicts
      Outcome proceed -> next phase
```

Uniform mapping of a measurement step result (`rclone.Result`) [pure helper `measureFailure`]:

| Result | Outcome |
|---|---|
| `SpawnErr != nil` | FAILED `AAM-TOOL-03` |
| `Killed == "stop"` | ABANDONED `stop` (or `upgrade`, s6.13) |
| `Killed` in `stall`, `wall`, `deadline` | FAILED `AAM-TOOL-02` (retryable) |
| non-zero exit not handled by the step row, `f := rclone.TransportFault(kind, Summary.FinalAttemptErrors, StderrLines)` with `f.Code != ""` | FAILED with `f.Code`; retry row only when `f.Retryable`. (R3 D: a fatal class - `AAM-CLD-03/05/06/07`, `AAM-NAS-03` - reports ITS OWN code and is never retried; the generic `AAM-DST-12` is only for an unclassified failure) |
| non-zero exit otherwise | FAILED with the step's own code (below) |

Steps (each is `Tool.Run` with the builder named; `StallWatch=false`; stdout read with `rclone.ReadStdout`):

1. **`probe`** (`BuildProbe`, row 2, `StepLimitProbe`): exit 0 -> `ParseLsjsonRoot` (parse error -> FAILED `AAM-DST-12`): `MarkerPresent`, `RootEmpty = (Others == 0)`;
   **exit 3 -> `MarkerPresent=false, RootEmpty=true, RootMissing=true`** (R3 D); other exit -> mapping, own code `AAM-DST-12`.
2. If `MarkerPresent`: **`marker_read`** (`BuildMarkerRead`, row 3, `StepLimitMarker`): exit 0 -> `target.ParseMarker`; parse error -> FAILED `AAM-DST-13`;
   exit 3 or "object not found" -> `MarkerPresent=false` (raced delete); other -> mapping, own code `AAM-DST-12`.
3. `DestIsLocal(ctx, root)` (`root` = `Target.Root()`; 12 s3, R3 ER-14): error -> FAILED `AAM-DST-12`.
4. Fill `m.Target = &TargetFacts{DestIsLocal, MarkerPresent, RootEmpty, RootMissing, MarkerID, AdoptedID: setting adopted_marker_id:<t>,
   FirstRun: setting first_run:<t> == "1", Adopt: open adopt_target decision}` where the decision is `store.OpenDecision(target, "", "adopt_target", now)`
   mapped to `guard.AdoptDecision{ID, Action, SeenMarkerID}` from its `params_json`.
   **R3 D (first-use rule, enforced by `guard.TargetGuard`, 03 s18.5 step 3):** a missing root (probe exit 3) or an empty root with no adopted id is adopted
   silently ONLY when `FirstRun` is set (setup flagged the target as new and empty). Without `first_run:<t>` it is BLOCKED `AAM-DST-09` and the owner approves
   an `adopt_target write` decision on the dashboard. A typo in a bucket prefix or share name can therefore never create a second, empty backup.
5. **Need `adopt`** (`r.Adopt`): `Kind=="write"`: `id := target.NewMarkerID(crypto/rand)`; write `run_dir\marker.json` = `target.NewMarkerJSON(id, now, targetName, buildinfo.Version)`;
   step `marker_write` (`BuildMarkerWrite`, row 14; path from `rclone.MarkerPath`) -> exit 0 then re-read with row 3 and compare the id; any failure -> FAILED
   `AAM-DST-12` (or the transport fault per the mapping). `Kind=="read"`: re-read row 3 and require `MarkerID == AdoptID`, else CANCELLED + BLOCKED `AAM-DST-08`.
   Success -> ONE tx: `adopted_marker_id:<t>=id`; if `r.Adopt.SetBaseline`: `baseline_since:<t>=now`; `DeleteSetting(first_run:<t>)`; `MarkDecision(DecisionID, USED, &runID)` when
   `DecisionID > 0`; `MarkDecision(CancelDecision, CANCELLED)` when set. Set `m.AdoptDone = true`. `Decide`'s verdict is already `ADOPTED`.
   BLOCK verdicts that carry `Adopt.CancelDecision` (T4) cancel that decision in the terminal tx.
6. **`size`** (`BuildSize`, row 4, `StepLimitSize`, `Remote(pass)`): exit 0 -> `ParseSizeJSON` -> `m.DestFiles`; exit 3 with verdict PASS/ADOPTED -> 0 (F17);
   other -> mapping, own code `AAM-DST-12` (R3 D: a fatal transport class keeps its own code). Write `dest_files`.
7. **Need `create_folder`** (03 s18.6 step 1, [E-13]): `Source.CreateFYFolder(source.path, fy, now)`; error -> FAILED `AAM-SRC-04`; success -> `m.FolderCreated=true`, `m.Walk=nil`.
   `Decide` only asks for it when `MayCreate` and pass order is 0 or 2; order 1 is never created.
8. **Need `walk`**: `Source.FirstRegularFile(ctx, <src(p)>, G1IgnoreNames)` under limit `min(StepLimitProbe, cap)` (Go code; on timeout the goroutine is abandoned and the pass ends
   FAILED `AAM-SRC-02`). `source.ErrSourceMissing` -> `Walk{Missing: true}` (and `ParentMissing` when the parent of `<src(p)>` is missing); `ErrSourceUnreadable` -> `Walk{Unlistable: true}`;
   else `Walk{FirstFile}`. `Decide` then yields `fail AAM-SRC-01/02`, `block AAM-SRC-03` (BLOCKED `g1`), `nothing_to_do` (SUCCESS `nothing_to_do`, `detail.nothing_to_do=true`,
   no plan/transfer/verify/post) or goes on to the plan phase.

### s6.7 Phase `plan` [io] (03 s18.6)

1. **Need `dryrun`** (`BuildDryRun`, row 5, `StepLimitDryRun` capped, `StallWatch=true`). Measurement failure -> FAILED `AAM-DEL-02` (retryable only if `TransportFault(...).Retryable`) when:
   exit != 0; `Summary.FinalErrorCount > 0`; `Stats.Errors > 0`; or `Stats != nil` and `Stats.Deletes != Summary.Plan.Deletes` (SPK-09).
2. Numbers: `Plan.Deletes` = raw, `Plan.Moves`, `Plan.Copies`, `Plan.CopyBytes`; `real = guard.CountRealDeletes(raw, moves)`.
3. `already` [pure over `store.RowsForOccurrence`, rows of the same fy with id < this id]: sum of `files_deleted`; for a row that reached `transfer` in SYNC mode with
   `files_deleted` NULL (killed, no final stats) add its `detail.plan.max_delete` instead (fail-safe upper bound; s15 Q3). (`store.SumDeleted` is NOT used: it counts NULL as 0.)
4. Decision: `d := store.OpenDecision(target, fy, "allow_deletes", now)`; `used := ` the same NULL-aware sum over `store.RowsUsingDecision(ctx, d.ID)` (02 s3.4); cap from `d.ParamsJSON`.
5. Fill `m.Plan = &guard.G3Input{Target, Raw, Moves, Uploads, Bytes, DestFiles, Already, Limits(cfg.guards), Decision: &guard.AllowDecision{ID, Target, FY, State, ExpiresAt, Cap, UsedDeleted}, Now}`;
   `Decide` returns Mode SYNC (MaxDelete, optional DecisionID) or COPY_ONLY with the G3 verdict, then (NAS) asks for `free_space`.
6. **Need `free_space`** (NAS only): `FreeBytes(ctx)` (limit `StepLimitProbe`); error/timeout -> FAILED `AAM-NAS-05`; `Decide` yields `fail AAM-DST-11` when `free < bytes + MinFreeNASBytes`.
7. `top_folders` [pure]: from `Summary.Plan.Folders` (`rclone.FolderCount{Deletes, Bytes}`), sort deletes desc then path asc, keep `DiffTopFolders`.
8. One tx: `tx.SetMode(id, mode, decisionID)`; `tx.MergeDetail(id, {"plan": {planned_*, allowance, max_delete, decision_cap, top_folders}, "verdicts": [...]})`. `planned_deletes` and `dest_files` are written
   with the terminal row (`Terminal.PlannedDeletes/DestFiles`, there is no `SetPlan`).

### s6.8 Phase `transfer`, `verify`, `post`

**s6.8.1 transfer start.** Budget check s6.4 (MISSED/budget if no time). `tx.StartTransfer(id, now)` (phase `transfer`, `sync_started_at`).

**s6.8.2 run.** `rclone.BuildTransfer(TransferArgs{Kind, Mode, Src, Remote, RunDir, Tree{WholeDrive}, MaxDelete, MaxDuration, BwLimit (s6.10.6), BackupDir})` (03 s13 rows 6-9);
`BackupDir` = `Versioned.VersionsDir(fy, sync_started_at)` for the NAS, "" for cloud. `Tool.Run(Request{Step:"transfer", Args, Env: Target.Env(), RunDir, HardDeadline: deadline_at + HardKillGrace,
StallWatch: true, NoOutputLimit: cfg.rclone.no_output_minutes minutes (R3 D, 03 s9 `NoOutputStall`: default 45, bounds 10..240), Redact: RedactValues() (cloud), Handler})`.
`Handler.Copied` appends to `copied.txt`; `Handler.Progress` writes `detail.progress` through `MergeDetail` at most once per `ProgressEvery` (**PROPOSED-ADD** constant `ProgressEvery = 60 s`, 03 s3.6 throttle).
`FirstUpload` for the classifier = row `detail.first_upload.session > 0`. A `Killed=stall` result (either the stats-line stall or the no-output trip) is FAILED `AAM-TOOL-02`, retryable (03 s5 row 3).

**s6.8.3 evidence.** `copied.txt` (UTF-8, one per line, may be empty), `locked.txt` (all `Summary.LockedPaths`), `detail.locked_paths` (first `LockedPathsCap`), `locked_count`.
Counters from `Result.Stats`: `files_transferred=Transfers, bytes_transferred=Bytes, files_deleted=Deletes, errors=Errors`; `detail.exit_code`, `detail.killed`, `detail.transport`.
Missing stats -> counters NULL.

**s6.8.4 classify + mode mapping** [pure]: `o := rclone.Classify(ClassifyInput{R: res, Transport: TransportFault(...), FirstUpload})` (03 s5). Then:

| Classifier status | Mode | Status before verify |
|---|---|---|
| SUCCESS (any reason) | SYNC | SUCCESS (reason kept) |
| SUCCESS | COPY_ONLY | COPY_ONLY reason `g3`, fault `AAM-DEL-01` |
| LOCKED_FILES | SYNC | LOCKED_FILES |
| LOCKED_FILES | COPY_ONLY | COPY_ONLY reason `g3`, fault `AAM-DEL-01` (locked paths still stored) |
| any other | any | unchanged (ABANDONED stop: s6.13) |

`v, cancel := guard.Backstop(mode, res.Summary.MaxDeleteHit, decisionID)`: append `v`; `cancel > 0` -> that decision CANCELLED in the terminal tx.

**s6.8.5 verify** (03 s18.9): only when the mapped status is SUCCESS, LOCKED_FILES or COPY_ONLY; otherwise `detail.verify.skipped = "<status lower-case>"`. `phase=verify`.
1. NAS precheck `verify.DailyPrecheck(kind, copiedCount, transfers)`: skip `nothing_copied` / fail CHECK_FAILED `could_not_check` / run.
2. Step `check` (`BuildCheck`, row 10 cloud, row 11 nas), `StallWatch=true`, limit s6.4 (R3 ER-12 `StepLimitCheck`). `ParseCombined(diff.txt)`; source times for every `+`/`*` entry via
   `Source.Mtimes(<src(p)>, paths)` (same remaining budget; on timeout unknown times), converted to `verify.TimeInfo`.
3. `v := verify.DecideDaily(...)`. Fail -> status CHECK_FAILED with `v.Reason`, fault `AAM-CHK-01/02`, `detail.verify.transfer_status = <mapped status>`. Pass -> status unchanged. Write `detail.verify`.
4. `Killed=stop` during check -> ABANDONED stop.

**s6.8.6 post** (`phase=post`; status never changes here):
1. NAS: `Versioned.PurgeVersions(ctx, nas.PurgeInput{Now: now, ClockResult: string(clock.Kind)})`; result is logged; failures only WARN.
2. `deletes_held` [pure `deletesHeld(mode, mappedStatus, errors)`] = NOT (mode == SYNC AND mapped status == SUCCESS AND errors == 0) (R3 ER-12). This also covers killed/failed/blocked
   transfers (rclone deletes after copying; an interrupted transfer has not finished its deletes). Written to `detail.deletes_held`.
3. Decision: allow_deletes in use + final status IsGood + mode SYNC -> USED (`used_run_id`).
4. FY retirement (03 s18.7): `job=backup`, `pass_order==1`, `IsGood(final)`, `fyActionsAllowed` -> `fy.OnGoodRun(e, target, started_at, now)` (`e` from `maint.LoadPrevFY`); the
   `Change.Writes` go into the terminal tx; `RunEndInfo.RetiredFY = e.FY.Name()` when `Change.Retired`. When `fyActionsAllowed` is false the state is left alone (maintenance repairs it later, s6.15.5).
5. Follow-up rows: transport retry (s6.9) and first-upload continuation (s6.10) are built here and written in the terminal tx.

### s6.9 Transport retry row [pure decision + io] (retry.go)

Write ONE QUEUED row `trigger=retry, reason=transport` in the terminal tx when ALL hold:
1. final status FAILED and the fault is retryable: classifier `Outcome.Retry` (03 s5 rows 3, 11), or a measurement / Prepare fault with `faults.Retryable(code)` (or the `rclone.Fault.Retryable`
   / `target.FaultError.Retryable` that produced it; fatal classes never, R3 D; `AAM-DEL-02` only when the transport classifier said retryable);
2. no row of the same (occurrence, fy) has `trigger=retry, reason=transport` (one per (occurrence, fy));
3. `not_before = ended_at + RetryAfter` and `deadline_at - not_before > BudgetMinRemaining`.

Fields: same `job, target, fy, pass_order, scheduled_for, deadline_at`, `detail.first_upload` copied when present. `RunEndInfo.Followup` = the new row (notify defers, 03 s18.10).
Never for BLOCKED, COPY_ONLY, CHECK_FAILED, PARTIAL, MISSED, critical faults. Backup and audit rows only (a FAILED report or maintenance row is not retried by this rule).

### s6.10 First-upload state (firstupload.go)

1. `FirstUploadState(ctx, st, t)` [io, exported; R3 F: sched (08) calls this instead of its own copy]: `bs := GetTime(baseline_since:<t>)`; state = NOT `HasGoodSince(t, bs)`
   (missing `bs` = zero time = no lower bound, i.e. the state is "target never had a good run": setup always writes `baseline_since`, so a missing key only happens on a damaged install).
   Evaluated at enqueue (deadline, session, bwlimit) and at terminal time (INFO).
2. `FirstUploadDone` for `RunEndInfo`: state was true before this row's terminal tx (computed excluding this row) AND `IsGood(final)`. notify raises INFO `AAM-RUN-07` (03 s7.4). Exactly once per target
   because the next row sees state false.
3. `detail.first_upload` at terminal: `session` (from enqueue), `bytes_done = bytes_transferred`, `bytes_total = plan.planned_bytes`.
4. **Continuation** (in the terminal tx of the row that completes the occurrence, i.e. no other row of the occurrence is QUEUED or RUNNING after this one): let `F` = the passes of the occurrence
   whose newest row is PARTIAL `first_upload` or MISSED `budget` while the row carries `detail.first_upload`. If `F` non-empty AND no QUEUED row of `(backup, target)` exists ->
   `WriteOccurrence(ctx, tx, OccurrenceSpec{Job backup, Target, ScheduledFor=now, Trigger retry, Reason first_upload, FirstUploadSession = max session + 1, Passes = F with their
   original FY/Order})` in the SAME tx as the terminal row (R3 F: the continuation joins the caller's tx; rows go to the back of the FIFO; deadline = now + `FirstUploadSessionHours`).
   If a QUEUED row exists, skip (it continues the upload; the tick's next occurrence also continues it).
5. PARTIAL `first_upload` mails nothing (notify, 03 s7.4). MISSED `budget` of a first-upload session should also be quiet: **PROPOSED-ADD** row in 03 s7.4 ("MISSED budget with `detail.first_upload`: nothing").
6. **Seed-time bandwidth limit and automatic start.** The very first upload (initial seed, F-SETUP step 8) starts **automatically**: setup step 8 (20 s6.8) enqueues the cloud occurrence right after a passing doctor;
   no click is needed and no mail asks. While the cloud target is in first-upload state (step 1) at enqueue time, `TransferArgs.BwLimit` = `cloud.seed_bwlimit` when it is non-empty and not `off`, else `cloud.bwlimit`;
   this gives a daytime cap (default `08:00,2M 20:00,off`) so the seed does not saturate the office line (**GAP-4 DECIDED 2026-11-28, OWNER_DECISIONS #3 and #4**: the value is passed to rclone from config as specified, no timetable UI, nothing further added). The value is frozen into the row at
   enqueue (`detail.first_upload.bwlimit`). When the target leaves first-upload state the nightly `cloud.bwlimit` applies again. NAS jobs use `nas.bwlimit`. Tests: RUN-207..209.

### s6.11 Occurrence end: healthcheck and Finish [io] (finish.go)

`endOccurrenceIfComplete(row)`, backup occurrences only:
1. `rows := store.RowsForOccurrence(job, target, scheduled_for)`. If any row is QUEUED (including a transport retry with `not_before` in the future) or RUNNING: return (Finish postponed, 03 s18.14 last sentence).
2. `allGood, _ := store.OccurrenceGood(job, target, scheduled_for)` (R3 D, 02 s16: per fy the NEWEST row decides, RETIRED rows ignored, so a FAILED or ABANDONED row healed by a later good retry counts as good;
   03 s18.1). There is no second copy of this rule in the runner.
3. `Notify.Ping(ctx, PingSuccess)` when `allGood`, else `PingFail` (errors logged).
4. `res, err := Targets[target].Finish(ctx, FinishInput{AllPassesGood: allGood, RetryPending: false, RunDir: <last row run_dir>})`. The target decides itself (12 s3: `shutdown_off`, `not_woken_by_us` incl. the
   `NasWokenMaxAge` expiry, `not_all_good`, `host_is_local`, ...); cloud returns `Skipped=not_applicable`. An `err` is treated as "not verified" (ER-14), never fatal. Log `nas_shutdown` with `Skipped`.
5. NAS only, `res.Attempted`: `next, raise := nas.NextFailNights(prev, res)` with `prev = GetInt(nas_shutdown_fail_nights)`.
   - `res.Verified`: one tx: `nas_woken_by_us=''`, `nas_shutdown_fail_nights=0`; `Notify.CloseKey(shutdown key, "shutdown_ok")`.
   - not verified: store `next`; `raise` -> `Notify.Raise(Event{Code: AAM-NAS-06, Target: nas})` (notify dedups an open incident; the class never repeats).
6. `tx.SetShutdownDetail(newest row id, {"attempted","verified","skipped","error"})` (only when a Finish result exists). Log `nas_shutdown`.

The audit occurrence reaches steps 4-6 through `RowWriter.FinishTarget` with its own `AllPassesGood` (13 s6.4; ER-12: audit Finish also shuts the NAS when `shutdown_after_backup` and `nas_woken_by_us`).

### s6.12 Startup sweep [io] (sweep.go, 03 s18.3)

Precondition: the caller holds the lock. Steps:
1. `flagPurpose` is passed in by the caller (read before startup step 7 deletes the flag).
2. `rows := store.AbandonRunning(reason, now)` (one tx) with `reason = "upgrade"` when `flagPurpose` is `upgrade` OR `rollback` (R3 D: a rollback stop is expected and never counts toward
   the crash-loop guard; E-19/G-19), else `"crash"`. (Rows ended by the stop path are already `stop`.)
3. `cands := store.UnresolvedAbandoned()` = every ABANDONED row with no row of a higher id for the same (job, target, scheduled_for, fy). For each, in id order:
   a. `n := store.CountAbandoned(job, target, scheduled_for, fy)` - counts `status_reason = crash` only (R3 D, 03 s18.3: only UNEXPECTED exits count; `upgrade`, `rollback` and `stop` never do).
   b. `n >= CrashLoopAbandons` -> no new row; `OnRunEnd(row, RunEndInfo{CrashLoop:true})` (notify raises critical `AAM-RUN-05` and releases held incidents of that (occurrence, fy), 03 s7.4).
   c. else if `deadline_at != NULL` and `deadline_at - now > BudgetMinRemaining` -> QUEUED retry row via `tx.InsertRun` (`reason = upgrade` if the ABANDONED reason is `upgrade`, else `after_crash`; same
      scheduled_for, deadline, fy, pass_order, `detail.first_upload` copied; `not_before` NULL); `OnRunEnd(row, RunEndInfo{Followup: new row})`.
      (R3 D: report and maintenance rows have `deadline_at = scheduled_for + LightJobWindow`, so ABANDONED `weekly_report`, `monthly_report` and `maintenance` rows are retried by the same rule. The old
      "light jobs are never re-run" rule, Q4, is gone.)
   d. else -> no row; `OnRunEnd(row, RunEndInfo{})` (not deferred).
   e. The Event Log write is inside `OnRunEnd` (14 s6.1 step 1). Idempotency per effect (not per call) is a NEEDED property of notify (s3.3, 14 s6.1 step 0); the runner does not keep its own "already notified" memo.
   f. If no row of the occurrence is QUEUED/RUNNING afterwards and job is backup: `endOccurrenceIfComplete`.
4. QUEUED rows are not touched. Log `startup_step` (step=`sweep`, counts). Return the report.

### s6.13 Stop behaviour [io]

- The app cancels the ctx given to `Run`. A running rclone step: rclone (spec 10) waits `StopGrace` then closes the Job Object and returns `Killed=stop`. A non-rclone step (walk, Prepare wait, NAS poll,
  SMTP) returns on ctx done.
- The pass ends T14: ABANDONED, reason `upgrade` when `FlagPurpose()` is `upgrade` or `rollback`, else `stop`; phase kept; `detail.killed="stop"` when rclone was running; counters from partial stats if any.
- The stop write uses a fresh `context.Background()` (bounded by the store busy timeout); no notify, no Event Log, no healthcheck, no Finish, no follow-up rows (the next sweep does all of them, s6.12).
- `Run` returns only after both workers wrote their stop rows (or the write failed and was logged).

### s6.14 Light worker dispatch [io]

T11 with `phase=run`, then by job:
- `maintenance`: `res := Maint.Run(ctx, row)` (maint reads `MaxStartedAt(ctx, row.ID)`, s6.15 step 1); status/fault from `res`; `detail.clock = res.Clock.DetailJSON()`.
- `weekly_report` / `monthly_report`: `status, fault := Report(ctx, kind, scheduled_for)` (16 s3 `report.Run`; it renders, sends through `notify.SendReport` and maps the SMTP outcome to
  `AAM-MAIL-01/02` itself, R3 I). `status == SUCCESS` -> SUCCESS; else FAILED with `fault` (`AAM-SYS-13` if empty).
- Terminal write (s6.16) without follow-up rows; stop -> T14 (the sweep retries it inside `LightJobWindow`).
- The `jobs.weekly_report`/`monthly_report` switches only affect the tick; a queued row always runs.

### s6.15 maint.Run [io] (maint package)

Order and gating (R3: the DB backup is NOT gated on clock trust; only the actions that depend on the calendar are):
1. **Clock**: `lastStarted := store.MaxStartedAt(ctx, row.ID)` (own row excluded); `res := Clock.Check(ctx, now, lastStarted, ForFY)`; write `clock_last`. `fyOK := res.AllowsFYActions()`, `deadlineOK := res.AllowsDeadlineAction()`. `OK` -> `Notify.CloseFor(ctx, "", "", []string{"clock"}, "clock_ok")`.
   Nothing is skipped here; the gates are per step below. A `SKEWED` result makes the final Result FAILED `AAM-CLK-03` (unless an earlier step already failed).
2. **DB backup** (dbbackup.go; always runs, R3): `name = Paths.DBBackup(now)` (`aam.db.bak-<IST date>`). `store.VacuumInto(ctx, name)` ALWAYS (02 s6.6 replaces a same-day file atomically via a `.tmp`; the earlier
   "file exists -> skip" rule is gone, a second run the same day simply refreshes it). Error -> step failed (`AAM-SYS-05` when runtime free < `MinFreeRuntimeBytes`, else `AAM-SYS-13`).
   Then `store.PruneBackups(Paths.Root, DBBackupsKept)` (02 s3.8: only names that parse as `aam.db.bak-YYYY-MM-DD` are listed; `aam.pre-NNN.db` and `aam.db.corrupt-*` are never touched); a prune error is a WARN only.
3. **Retention** (retention.go; skipped when `res.Kind == SKEWED`, R3: an irreversible purge must not use a wrong date, and one skipped day costs nothing): `before = now - RetentionDays`; `PurgeRuns(before)` (store keeps the newest
   good row per (target, fy) and never touches QUEUED/RUNNING), `PurgeNotifications`, `PurgeIncidents`, `PurgeDecisions`, `PurgeConfigChanges` (ER-10), `Purge(Paths.RunLogsDir(), RetentionDays, now)`,
   `Purge(Paths.LogsDir(), RetentionDays, now)`. Any error -> step failed `AAM-SYS-13`. Log `retention` with counts.
4. **FY folders** (fyactions.go; mode `fy` and `fyOK` only): for each `f` in `fy.FoldersToCreate(fyCfg, now)`: `Source.CreateFYFolder(source.path, f, now)`; missing `source.path` or any error ->
   step failed `AAM-FY-03`. No error in this step -> `Notify.CloseKey("system:-:-:AAM-FY-03", "condition_gone")`.
5. **Previous-FY deadline** (mode `fy` and `deadlineOK` only), for each configured target: `e := LoadPrevFY(...)` (the Init settings are written in the step's tx); if `e.State == active`:
   `last := LastGoodForFY(target, e.FY.Name())`; `hasQualifying := last != nil && !last.StartedAt.Before(e.ActiveSince)`; `ne, ch := fy.OnDeadline(e, target, now, deadlineOK, hasQualifying)`; write `ch.Writes`;
   `ch.Held` -> `Notify.Raise(Event{Code AAM-FY-01, Target, FY})` (critical, class final); a repair (`ch.Retired`) logs `fy_action` and closes class `final` per `ch.CloseFinal`. `held`/`retired`: nothing.
   Store errors -> step failed `AAM-SYS-13`.
6. Result: SUCCESS if every executed step succeeded and the clock is not SKEWED; FAILED with the first failing step's fault (else `AAM-CLK-03`). A raised `AAM-FY-01` alone does not fail maintenance.
   (Step 4 runs only when `fyOK` (`AllowsFYActions()`), so it is skipped on `SKEWED` or `UNVERIFIED` + `ForwardSuspect`. Step 5 runs only when `deadlineOK` (`AllowsDeadlineAction()`): clock `OK`, or `UNVERIFIED` with `Plausible` and not `ForwardSuspect` (EC-CLK-1 DECIDED 2026-11-28, OWNER_DECISIONS decision 2; 03 s18.7; 27 s6.2). An `UNVERIFIED` clock that fails the plausibility check gets no deadline decision.)

**s6.15.6 `LoadPrevFY`** [io]: reads the four settings (`fy_state`, `fy_active_since`, `final_deadline`, `fy_retired_at` for `(target, fy.Of(now).Prev())`) and `installed_at`, builds `fy.Stored`, and returns
`fy.EffectivePrev(target, now, stored, installedAt, fyCfg)` unchanged (05 s6 owns the rules). `Effective.Init` is what the CALLER writes in its own tx on first use. (R3 D: for an install-floor retirement
`Init` carries `fy_state=retired` and `fy_retired_at=installed_at`, so the retired-FY watch of spec 13 sees it; **NEEDED** in 05, which still says "writes none".)

### s6.16 Terminal write [io] (terminal.go)

1. Build ONE `Store.Write` closure: `tx.Finish(id, store.Terminal{Status, StatusReason, FaultCode, EndedAt=now, counters (incl. PlannedDeletes, DestFiles), DetailPatch})`; then the follow-up rows
   (`tx.InsertRun` / `WriteOccurrence`), settings (`tx.SetSetting`: `fy_state` writes, adopted ids, shutdown counters), decision updates (`tx.MarkDecision`).
2. Failure of the Write: log `run_end` ERROR, keep the outcome in memory, retry the same closure every `TickInterval` until it succeeds or ctx is done; the row stays RUNNING (a later crash makes it
   ABANDONED: fail closed).
3. After commit: log `run_end` (status, reason, code); `Notify.OnRunEnd(ctx, run, RunEndInfo{Followup, FirstUploadDone, RetiredFY, CrashLoop:false, Verdicts})` where `run = GetRun(id)` and `Followup = GetRun(followupID)`
   (the Event Log write happens inside OnRunEnd); `Wake()` (light worker flushes mail). Errors logged only.
4. Backup rows: `endOccurrenceIfComplete` (s6.11).

### s6.17 Lock and foreground [io] (lock.go)

- `AcquireLock`: `flock.New(Paths.Lock()).TryLock()`; creates the file if missing; never deletes it. false -> `ErrLockHeld`; error -> wrapped error.
- `AcquireLockWait`: TryLock, then every `TickInterval` until held or ctx done (log `startup_step` step=`lock` WARN each minute).
- `RunForeground(ctx, m)` (lock held by the caller): `Sweep(ctx, FlagPurpose())`; `res := Enqueue(m)` (ErrBusy passes through; the cli maps it to "already queued", exit 1, R3 E); run exactly those rows now:
  backup rows via `runPass` + `endOccurrenceIfComplete`, audit via `audit.Run`, light via `runLight`; then `Notify.Flush`. A transport retry row written meanwhile stays QUEUED for the service.
  `AllGood`: backup rows `IsGood`; audit rows VERIFIED/PENDING_BACKUP; light rows SUCCESS.

### s6.18 ApplyDecision [io] (decision.go; R3 ER-09)

The ONE place where a decision row and its effects are written; web (17) and cli `decide` (22) call it, the store only inserts. All effects of one decision are ONE `Store.Write` tx.

Common preconditions (violations return the sentinel, nothing is written): `Kind` known and `Target` configured, else `ErrBadRequest`; `retire_folder` / `extend_final` only for
`FY == fy.Of(now).Prev().Name()` (ER-13, else `ErrNotAllowed`, wrapping `fy.ErrNotPreviousFY`); for FY decisions the setting `clock_last` must not say SKEWED (`ErrClockWrong`); `FromRunID` (when given, or the newest qualifying row when 0) must still be the newest terminal row of `(backup, target)` (for `adopt_target`, any `fy`) or `(backup, target, fy)` (for all other kinds) with the status the kind needs, else `ErrStale`; blocks that have no button (`AAM-DST-07`, current-FY G1 for retire)
-> `ErrNotAllowed`. The per-kind wording of "when is the button offered" stays in 17 s6.9.

| Kind | Effects in the tx | After commit |
|---|---|---|
| `allow_deletes` | any older OPEN `allow_deletes` of (target, fy) -> CANCELLED; `CreateDecision{OPEN, ExpiresAt = guard.ExpiresAt(now), params {planned_real, planned_raw, cap = guard.Cap(planned_real), from_run_id, run_now}}` (N = `planned_deletes` of the newest COPY_ONLY row of (target, fy), 03 s18.6 step 9) | `RunNow` -> `Enqueue(manual backup)`; its error goes to `ApplyResult.RunNowErr` (the decision stays valid) |
| `adopt_target` | older OPEN `adopt_target` of the target -> CANCELLED; `CreateDecision{OPEN, params {action, seen_marker_id, from_run_id}}` | - |
| `retire_folder` | `fy.OnRetire(e, target, now)` -> `Change.Writes` via `SetSetting` (`fy_state=retired`, `fy_retired_at=now`); `tx.InsertRun(NewRun{Status RETIRED, Trigger manual, ScheduledFor now, FY, StatusReason: accepted when why=final_deadline else folder_retired (PROPOSED mapping of 03 s18.8, OWNER-CONFIRM), EndedAt now})`; `CreateDecision{USED, UsedRunID}` | `Notify.CloseFor(target, fy, append(classes from Change.CloseFinal / CloseRetiredChanged, "blocked"), "decision")` |
| `extend_final` | `fy.OnExtend(e, target, now)` -> `Change.Writes` (`final_deadline`, `fy_state=active`, `fy_active_since=now`); `CreateDecision{USED}` | `Notify.CloseFor(target, fy, ["final","retired_changed"], "decision")` (no RESOLVED mail, E-07) |

`e` = `maint.LoadPrevFY(ctx, tx, target, now, cfg)` read inside the same tx. A decision is never "applied" twice: `MarkDecision` returns `store.ErrConflict` when the row is no longer OPEN (consumed by the runner at the same time) -> `ErrStale`.

---

## s7 External commands and system calls

| Call | 03 ref | Limit | Handling |
|---|---|---|---|
| `rclone version` | s13 row 1 | `StepLimitVersion` 30 s | s6.5 step 2 (`Tool.CheckVersion`) |
| `rclone lsjson` probe | row 2 | `StepLimitProbe` (capped s6.4) | s6.6 step 1 + mapping table |
| `rclone cat` marker | row 3 | `StepLimitMarker` | s6.6 step 2 |
| `rclone size --json` | row 4 | `StepLimitSize` | s6.6 step 6 |
| `rclone sync --dry-run` | row 5 | `StepLimitDryRun` (capped) | s6.7 step 1 |
| `rclone sync/copy` | rows 6-9 | `deadline_at + HardKillGrace - now` | classifier s5 + s6.8.4 |
| `rclone check` daily | rows 10-11 | `StepLimitCheck` = `min(max(remaining, StepLimitCheckMin), deadline_at + HardKillGrace - now)` (R3 ER-12) | s6.8.5, spec 13 |
| `rclone copyto` marker | row 14 (`--gcs-no-check-bucket` for gcs, path from `rclone.MarkerPath`; ER-05) | `StepLimitMarker` | s6.6 step 5 |
| flock on `run\backup.lock` | s10.1 | - | s6.17 (SPK-21) |
| `GetDiskFreeSpaceExW` (Root) | winsys | - | s6.5 step 3, maint step 2 |
| NAS shutdown, WoL, WNet | via `target` (spec 12) | - | s6.5 step 4, s6.11 |

The runner never starts a process itself; all rclone runs go through `rclone.Tool`. Every transfer / check / dry-run step carries `NoOutputLimit` (R3 D, 03 s9 `NoOutputStall`).

---

## s8 Config keys and constants used

Config (03 s8.1): `source.mode`, `source.path` (pass set, `<src(p)>`, folder creation); `fy.overlap_activate_on`,
`fy.old_year_deadline` (via fy/maint); `cloud.max_hours`, `nas.max_hours` (deadline); `cloud.bwlimit`,
`nas.bwlimit`, `cloud.seed_bwlimit` (transfer argv, s6.10.6); `nas.versions_retention_days` (post purge); `nas.shutdown_after_backup` (Finish);
`guards.max_delete_files`, `guards.max_delete_percent`, `guards.min_delete_floor_files` (G3 input);
`jobs.audit_max_hours` (audit deadline); `rclone.no_output_minutes` (R3 D: default 45, bounds 10..240, `Request.NoOutputLimit`); `[nas]` presence (targets). The config snapshot is taken once per row at
T11 and used for the whole pass.

Constants (03 s9): `TickInterval`, `HardKillGrace`, `StopGrace` (via rclone/app), `FirstUploadSessionHours`,
`MinFreeNASBytes`, `MinFreeRuntimeBytes`, `ConnectRetries`, `ConnectRetryWait`, `ShutdownFailNightsBeforeMail`,
`RetryAfter`, `CrashLoopAbandons`, `LockedPathsCap`, `DiffTopFolders`, `StepLimitProbe`, `StepLimitMarker`,
`StepLimitSize`, `StepLimitDryRun`, `StepLimitCheck`, `StepLimitCheckMin` (10 min, R3 ER-12), `LightJobWindow` (12 h, R3), `NasWokenMaxAge` (via nas), `RetentionDays`, `DBBackupsKept`, `MarkerName`.
PROPOSED-ADD: `BudgetMinRemaining` (60 s), `ProgressEvery` (60 s).

---

## s9 Logging and events

slog events (03 s11.3) with fields `run_id, job, target, fy, phase, code` when known:
`enqueue` (occurrence written, retry/continuation rows), `missed` (MISSED/budget), `run_start` (T11), `phase` (T12),
`guard` (each verdict), `decision` (decision USED/CANCELLED), `run_end` (terminal, also errors of the terminal write),
`clock` (prepare/maint check), `nas_shutdown` (Finish), `retention` (maint step 2 with `kind=db_backup` and step 3),
`startup_step` (`step=sweep`, `step=lock`), `decision` also for `ApplyDecision`, `panic` (a recovered panic in a worker: the row ends FAILED `AAM-SYS-13`,
the worker continues with the next row). **PROPOSED-ADD** event `fy_action` (retirement, held, repair, folder creation).
Run-local events also go to `run.jsonl` through `applog.WithRunFile`.

Event Log: written INSIDE `Notify.OnRunEnd` (14 s6.1 step 1; R3 F: there is no separate `RunEventLog` call) at every terminal row (IDs per 03 s4.1/s12) and for ABANDONED rows of the sweep.
Notifications raised (through notify): everything of 03 s7.4 via `OnRunEnd`; direct: `AAM-NAS-06`, `AAM-FY-01`;
closes: `clock`, `shutdown`, `system` (FY-03).

---

## s10 Failure behaviour

| Failure | What happens | Status / fault |
|---|---|---|
| Crash / power loss mid-pass | row stays RUNNING; next start: sweep -> ABANDONED `crash`, retry row if budget left, crash-loop guard | ABANDONED; `AAM-RUN-04` deferred, or `AAM-RUN-05` |
| Crash between passes | remaining QUEUED rows run after restart in id order (F02) | - |
| Crash inside the terminal tx | tx rolled back; row still RUNNING -> sweep | ABANDONED |
| Clock jump forward | head check uses wall clock: later passes may end MISSED/budget; running steps keep monotonic limits; prepare `SKEWED` -> FAILED | `AAM-CLK-03`, `AAM-RUN-03` |
| Clock jump backward | offline: now behind the last run by more than `ClockBehindSlack` = SKEWED -> FAILED `AAM-CLK-03`; budgets can only grow within one pass's `--max-duration` | `AAM-CLK-03` |
| Runtime disk full | prepare FAILED `AAM-SYS-05`; run folder creation failure T10; DB write failure -> terminal retry loop (s6.16) | FAILED |
| SMB flap | rclone exit 1 + transport -> FAILED + one retry row after `RetryAfter`, all phases re-run | `AAM-NAS-07` etc. |
| rclone hang | stall/wall/deadline kill (spec 10) -> FAILED `AAM-TOOL-02`, retry row | `AAM-TOOL-02` |
| DB locked/busy | busy timeout 10 s; worker logs and waits `TickInterval`; nothing runs without a written RUNNING row | - |
| Config invalid | service does not start (app); the runner is never built | - |
| Secrets unreadable | `cloud.Prepare` returns `AAM-SYS-14` (or `AAM-CLD-04`) -> FAILED | `AAM-SYS-14` |
| Lock held at startup | `AcquireLockWait` loops; nothing runs | - |
| Panic in a pass | recovered, row FAILED `AAM-SYS-13`, event `panic` | `AAM-SYS-13` |
| maintenance: clock SKEWED | DB backup still runs; retention and FY steps are skipped (R3) | FAILED `AAM-CLK-03` |
| maintenance: clock UNVERIFIED + forward suspect | DB backup and retention run; FY steps skipped | SUCCESS (WARN log) |
| maintenance: VACUUM INTO fails | other steps still run | FAILED `AAM-SYS-05`/`-13` |
| Probe exit 3 on a target that never had a baseline and has no `first_run` flag | BLOCKED `target` `AAM-DST-09`, owner approves `adopt_target write` (R3 D) | BLOCKED |
| Rollback / upgrade stop | RUNNING rows -> ABANDONED `upgrade`, retried, not counted by the crash-loop guard (R3) | ABANDONED |

---

## s11 Security notes

- Marker ids from `crypto/rand` only. The marker is written only through `rclone copyto` from the run folder.
- The runner never reads secrets; targets build env (spec 11). argv redaction is in runlog (spec 25).
- `backup.lock` lives under `Root\run` (ACL from setup); never deleted, so no lock-file race.
- Decisions are created ONLY by `ApplyDecision` (R3 ER-09) and consumed by the passes; every state change is in the same tx as its effect.
- The self-signed/DPAPI/ACL topics are not here; `ApplyDecision` trusts its caller for authentication (web/cli authorise before calling).
- No data on a target is ever deleted by the runner except through rclone `sync` with `--max-delete` and NAS
  `_versions` purge (spec 12 owns the purge rule).

---

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| SQL text | store (02) |
| argv strings, log parsing, classifier table | rclone (10) |
| guard rules, allowance, decision cap math | guard (09) |
| pass-set and previous-FY state rules | fy (05) |
| due/gap computation, decision expiry (the tick); the superseding WRITE is here (`EnqueueOccurrence`), hold release is notify `Flush` | sched (08) / notify (14) |
| incident keys, deferral, repeats, mail text, Event Log calls, retry of unsent mail | notify (14) |
| WoL, WNet, shutdown.exe, `_versions` purge rule | nas (12) |
| verify and audit verdicts, audit orchestration | verify/audit (13) |
| report model, rendering, SMTP-outcome to `AAM-MAIL-01/02` mapping | report (16) |
| reading the maintenance flag file, service lifecycle | app (26) / sched (08) |

---

## s13 Tests

Layers: unit = pure helpers; component = tempenv + real SQLite + fakerclone + fakeclock + fake notify (records calls)
+ fakewin; integration = Windows VM (`//go:build integration`). Milestones per 00 brief.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| RUN-001 | component | occurrence rows in one tx | fy mode, Dec 31 (current+next), prev active | 3 rows (current, previous, next), consecutive ids, same scheduled_for and deadline_at, pass_order 0, 1, 2 | M4 |
| RUN-002 | component | tx atomicity | store fails on 2nd row insert (fault injection) | 0 rows and 0 FY keys written | M1 |
| RUN-003 | component | whole_drive | mode whole_drive | 1 row, fy '', order 0 | M1 |
| RUN-004 | unit | deadline backup cloud | scheduled 18:00, max_hours 6 | 00:00 next day | M1 |
| RUN-005 | unit | deadline first upload | target in first-upload state | scheduled + 10 h, detail.first_upload.session 1 | M3 |
| RUN-006 | unit | deadline audit / light | audit_max_hours 8; maintenance | +8 h; NULL | M1 |
| RUN-007 | component | prev FY held/retired gives no row | fy_state held | rows only order 0 (and 2) | M4 |
| RUN-008 | component | first-use FY keys written with rows | no fy_state key, installed before Apr 1 | fy_state=active, fy_active_since=Apr 1 00:00 IST, final_deadline=<yyyy>-04-30 | M4 |
| RUN-009 | component | install floor | installed_at after Apr 1 | prev FY effective retired, no pass, no keys | M4 |
| RUN-010 | component | empty pass set | (forced by fake fy) | nothing written, Empty=true | M1 |
| RUN-011 | component | Enqueue busy | QUEUED row of (backup,cloud) | ErrBusy, nothing written | M1 |
| RUN-012 | component | Enqueue audit all targets | weekly_audit, target "" | two occurrences cloud then nas | M6 |
| RUN-013 | component | Enqueue unknown target | nas absent | ErrUnknownTarget | M1 |
| RUN-014 | component | manual detail | actor web:admin | trigger manual, scheduled_for=now, detail.actor | M1 |
| RUN-020 | component | FIFO by id | rows id 5 (nas), 3 (cloud) | 3 runs first | M1 |
| RUN-021 | component | not_before skip | row 3 not_before now+30m, row 4 runnable | 4 runs; 3 waits; runs after fake time passes | M3 |
| RUN-022 | component | wake from other process | row inserted directly in DB, Wake() | picked up | M1 |
| RUN-023 | component | heavy/light separation | maintenance row + backup row | both run, each on its worker | M1 |
| RUN-024 | component | store error in loop | NextRunnable fails once | logged, retry after TickInterval, no state change | M1 |
| RUN-025 | component | panic recovered | fake target panics in Prepare | row FAILED AAM-SYS-13, next row runs | M1 |
| RUN-040 | unit | head check boundary | remaining 60 s / 61 s | MISSED budget / runs | M1 |
| RUN-041 | component | MISSED budget row | deadline passed | status MISSED, reason budget, fault AAM-RUN-03, started_at NULL, phase '' | M1 |
| RUN-042 | unit | maxDuration floor | remaining 3600.9 s | 3600 | M1 |
| RUN-043 | component | no time at transfer start | plan ends with 60 s left | MISSED budget, phase plan, no transfer call | M4 |
| RUN-044 | unit | step cap | deadline+grace-now 10 min, StepLimitDryRun 60 min | limit 10 min; cap 0 -> MISSED | M4 |
| RUN-045 | component | hard kill | fakerclone hang on transfer | Killed=deadline at deadline+HardKillGrace, FAILED AAM-TOOL-02 | M1 |
| RUN-046 | component | failed pass does not stop next | pass 0 FAILED | pass 1 runs | M4 |
| RUN-050 | component | clock skewed | clockcheck SKEWED | FAILED AAM-CLK-03 phase prepare, no rclone call | M2 |
| RUN-051 | component | clock offline behind | SKEWED (offline behind, 27 s6.1 step 6) | FAILED AAM-CLK-03 | M2 |
| RUN-052 | component | clock unverified ok | UNVERIFIED, not behind | continues, detail.clock.result UNVERIFIED | M2 |
| RUN-053 | component | clock ok closes | OK | Notify.Close clock key clock_ok | M2 |
| RUN-054 | component | version mismatch | fakerclone version "rclone v1.75.0" | FAILED AAM-TOOL-01 | M0 |
| RUN-055 | component | rclone missing | tool path invalid | FAILED AAM-TOOL-03 | M0 |
| RUN-056 | component | runtime disk | DiskFree 1 GiB - 1 / exactly 1 GiB | FAILED AAM-SYS-05 / continues | M1 |
| RUN-057 | component | Prepare retries | fake Prepare retryable fail x3 then ok | 4 attempts, 3 waits of 30 s (fakeclock), continues | M3 |
| RUN-058 | component | Prepare exhausted | retryable fail x4 | FAILED with its code, retry row written | M3 |
| RUN-059 | component | Prepare non-retryable | NAS-03 | 1 attempt, FAILED AAM-NAS-03, no retry row | M3 |
| RUN-060 | component | run folder fails | Root read-only | T10 FAILED, no rclone | M1 |
| RUN-061 | component | healthcheck start once | 3-pass occurrence | HealthStart called once (first row) | M1 |
| RUN-070 | component | probe exit 3 empty | no adopted id | ADOPT_WRITE: marker written + re-read; adopted_marker_id and baseline_since set | M2 |
| RUN-071 | component | marker write re-read mismatch | cat returns other id | FAILED AAM-DST-12, no settings change | M2 |
| RUN-072 | component | empty + adopted id | adopted exists, root empty | BLOCKED target AAM-DST-09 | M2 |
| RUN-073 | component | populated no marker | lsjson entries, no marker | BLOCKED AAM-DST-10 | M2 |
| RUN-074 | component | different marker | id != adopted | BLOCKED AAM-DST-08 | M2 |
| RUN-075 | component | marker present no adopted id | | ADOPTED read, setting written, baseline_since unchanged | M2 |
| RUN-076 | component | this machine | DestIsLocal true, open adopt decision | BLOCKED AAM-DST-07, decision stays OPEN | M2 |
| RUN-077 | component | adopt decision write on populated | DST-10 situation + decision | marker written, adopted set, baseline_since unchanged, decision USED | M2 |
| RUN-078 | component | adopt read decision, id changed | seen id X, marker now Y | decision CANCELLED, BLOCKED AAM-DST-08 | M2 |
| RUN-079 | component | marker unreadable | cat returns invalid JSON | FAILED AAM-DST-13 | M2 |
| RUN-080 | component | probe other exit + transport retryable | exit 1, net phrase | FAILED transport fault, retry row | M2 |
| RUN-081 | component | probe other exit non-transport | exit 2 | FAILED AAM-DST-12, no retry row | M2 |
| RUN-082 | component | size exit 3 verified marker | | DestFiles 0 (F17) | M2 |
| RUN-083 | component | size fails | exit 2 | FAILED AAM-DST-12 | M2 |
| RUN-084 | component | FY folder created | next pass, folder missing, parent exists | folder + README created, then G1 nothing_to_do (dest empty) | M4 |
| RUN-085 | component | prev FY folder missing | order 1 | not created, FAILED AAM-SRC-01 | M4 |
| RUN-086 | component | folder create fails | parent ACL denies | FAILED AAM-SRC-04 | M4 |
| RUN-087 | component | G1 block | empty source, DestFiles 5 | BLOCKED g1 AAM-SRC-03, no plan | M2 |
| RUN-088 | component | nothing_to_do | empty source, DestFiles 0 | SUCCESS nothing_to_do, detail.nothing_to_do, no dryrun | M2 |
| RUN-089 | component | source unreadable / walk timeout | fake walk ErrUnreadable / hang | FAILED AAM-SRC-02 | M2 |
| RUN-090 | component | order of guards | marker missing + populated AND empty source | BLOCKED DST-10 (target guard before G1), no size call | M2 |
| RUN-100 | component | dryrun measurement failure | exit 0 but error line | FAILED AAM-DEL-02 | M2 |
| RUN-101 | component | dryrun count mismatch | stats deletes 5, lines 4 | FAILED AAM-DEL-02 | M2 |
| RUN-102 | component | G3 within allowance | real 3, allowance 20 | SYNC, max_delete per guard, detail.plan written | M2 |
| RUN-103 | component | G3 over -> COPY_ONLY | real 600, no decision | mode COPY_ONLY, copy argv | M2 |
| RUN-104 | component | decision used | valid allow_deletes cap 650 | SYNC, decision_id set, USED after good end | M2 |
| RUN-105 | component | decision expired | expires_at < now | COPY_ONLY | M2 |
| RUN-106 | unit | already with retries | earlier row deleted 7; earlier killed SYNC row max_delete 30 NULL deleted | already 37 | M3 |
| RUN-107 | component | NAS free space boundary | free = bytes+5 GiB / -1 | continues / FAILED AAM-DST-11 | M3 |
| RUN-108 | component | NAS free unmeasurable | FreeBytes error | FAILED AAM-NAS-05 + retry row | M3 |
| RUN-109 | unit | top_folders | 12 folders | 10 kept, sorted deletes desc, path asc | M2 |
| RUN-120 | component | transfer success | exit 0 clean stats | SUCCESS, sync_started_at set before rclone start, counters | M0 |
| RUN-121 | component | no_changes | exit 0, all counters 0 | SUCCESS reason no_changes | M0 |
| RUN-122 | component | COPY_ONLY mapping | mode COPY_ONLY, exit 0 | COPY_ONLY g3 AAM-DEL-01 | M2 |
| RUN-123 | component | locked files SYNC | exit 1 locked lines only | LOCKED_FILES, locked.txt all, locked_paths capped 200, locked_count | M2 |
| RUN-124 | component | locked + COPY_ONLY | | COPY_ONLY, locked_paths kept | M2 |
| RUN-125 | component | backstop | exit 7 + max-delete text, decision in use | BLOCKED backstop AAM-DEL-03, decision CANCELLED, no retry | M2 |
| RUN-126 | component | exit 10 normal / first upload | | PARTIAL time_limit AAM-RUN-01 / PARTIAL first_upload, no fault | M1/M3 |
| RUN-127 | component | progress throttle | stats every 10 s for 3 min | <= 4 detail.progress writes | M1 |
| RUN-128 | component | copied.txt written | Copied (new) lines | file lists paths, UTF-8 | M3 |
| RUN-129 | component | max-duration argv | remaining 5400 s | `--max-duration 5400s` | M1 |
| RUN-140 | component | verify runs on SUCCESS | | check called, pass keeps SUCCESS | M2 |
| RUN-141 | component | verify skipped on PARTIAL | | no check call, detail.verify.skipped partial | M2 |
| RUN-142 | component | verify fail replaces status | DecideDaily fail differences | CHECK_FAILED differences AAM-CHK-01, transfer_status kept | M2 |
| RUN-143 | component | verify on COPY_ONLY | | check runs; CHECK_FAILED replaces COPY_ONLY on fail | M2 |
| RUN-144 | component | NAS nothing copied | copied empty, transfers 0 | skipped nothing_copied, SUCCESS | M3 |
| RUN-145 | component | NAS empty copied with transfers | transfers 3 | CHECK_FAILED could_not_check AAM-CHK-02 | M3 |
| RUN-146 | component | no time for check | 30 s left | CHECK_FAILED could_not_check, skipped no_time | M2 |
| RUN-160 | unit | deletesHeld | SYNC+SUCCESS / SYNC+LOCKED / COPY_ONLY / SYNC+FAILED | false/true/true/true | M2 |
| RUN-161 | component | versions purge in post | nas pass | PurgeVersions called; error only logged, status unchanged | M3 |
| RUN-162 | component | prev FY retired | order 1, SUCCESS, started >= active_since, clock OK | fy_state retired, fy_retired_at, RunEnd.Retired | M4 |
| RUN-163 | component | prev FY not retired | started_at < fy_active_since / ForwardSuspect / PARTIAL | state unchanged | M4 |
| RUN-164 | component | held then good queued row | state held, good run | retired | M4 |
| RUN-165 | component | terminal tx retry | FinishRun fails twice | retried each TickInterval, then committed once, notify once | M1 |
| RUN-166 | component | notify + event log after commit | | OnRunEnd and RunEventLog called after the row is terminal in DB | M1 |
| RUN-167 | component | nothing after terminal | run several flows | no terminal row ever changes except detail.shutdown/decision_id (DB snapshot diff) | M1 |
| RUN-190 | component | transport retry row | exit 1 retryable NAS-07 | one row trigger retry reason transport, not_before = ended+30m, same identity | M3 |
| RUN-191 | component | only one retry | retry row also fails transport | no second retry row | M3 |
| RUN-192 | component | retry no budget | deadline - not_before = 60 s | no retry row, FollowupID nil | M3 |
| RUN-193 | component | never retried | BLOCKED, COPY_ONLY, CHECK_FAILED, CLD-03 | no retry row | M2 |
| RUN-194 | component | DEL-02 retry only if transport | dryrun exit 1 net / exit 2 | retry / no retry | M3 |
| RUN-200 | component | first upload state | baseline_since set, no good row since | state true | M3 |
| RUN-201 | component | INFO once | first good row | RunEnd.FirstUploadDone true; next good row false | M3 |
| RUN-202 | component | continuation | PARTIAL first_upload, last row of occ | QUEUED retry/first_upload row, new scheduled_for, session 2, deadline now+10h, id last | M3 |
| RUN-203 | component | continuation skipped | QUEUED nightly row exists | no continuation | M3 |
| RUN-204 | component | continuation includes MISSED budget fy | 2 passes: PARTIAL fu, MISSED budget | one continuation occurrence with both FYs in order | M4 |
| RUN-205 | component | interleave | continuation + nas scheduled row | nas row (lower id) runs before continuation | M3 |
| RUN-207 | component | seed bwlimit used | first-upload state, `cloud.seed_bwlimit=08:00,2M 20:00,off`, `cloud.bwlimit=""` | transfer argv has `--bwlimit 08:00,2M 20:00,off` | M3 |
| RUN-208 | component | seed bwlimit not used after seed | state false | argv uses `cloud.bwlimit` (omitted when "") | M3 |
| RUN-209 | component | seed bwlimit empty/off falls back; first upload starts automatically | `seed_bwlimit=""`; setup enqueue with all checks PASS | argv uses `cloud.bwlimit`; one cloud occurrence QUEUED without user action (SET-060) | M3 |
| RUN-206 | component | missing baseline_since | | state = no good row ever | M3 |
| RUN-220 | component | sweep RUNNING | 2 RUNNING rows | ABANDONED crash, ended_at, phase kept | M1 |
| RUN-221 | component | sweep upgrade | flag purpose upgrade | reason upgrade, retry reason upgrade | M1 |
| RUN-222 | component | after_crash row | budget left | QUEUED retry after_crash, same identity, not_before NULL, RunEnd with FollowupID | M1 |
| RUN-223 | component | crash loop | 2nd ABANDONED crash of (occ, fy) | no row, RunEnd.CrashLoop | M1 |
| RUN-224 | component | upgrade excluded | ABANDONED upgrade + ABANDONED crash | count 1, retry row written | M1 |
| RUN-225 | component | budget gone | deadline passed | no row, RunEnd without followup | M1 |
| RUN-226 | component | QUEUED untouched | QUEUED rows | still QUEUED, never ABANDONED | M1 |
| RUN-227 | component | sweep idempotent | run sweep twice | no extra rows; second RunEnds are no-ops at notify | M1 |
| RUN-228 | component | stop rows handled at next start | ABANDONED stop row, budget left | retry after_crash row | M1 |
| RUN-229 | component | light job abandoned | maintenance RUNNING | ABANDONED, no retry row | M1 |
| RUN-230 | component | occurrence end after sweep | last row budget gone | HealthEnd(false) | M1 |
| RUN-240 | component | lock held | second process holds lock | AcquireLock ErrLockHeld | M1 |
| RUN-241 | component | lock wait | holder releases after 2 ticks | AcquireLockWait returns | M1 |
| RUN-242 | component | foreground run | service stopped | sweep, rows run, AllGood true -> exit 0 path | M1 |
| RUN-243 | component | foreground leaves retry row | transport failure | retry row QUEUED, AllGood false | M3 |
| RUN-244 | component | lock file never deleted | after run | file exists | M1 |
| RUN-250 | unit | occurrenceOutcome | orig FAILED + retry SUCCESS | allGood true | M3 |
| RUN-251 | component | NAS shutdown verified | woken, all good | Shutdown called; woken cleared; fail_nights 0; Close shutdown_ok; detail.shutdown on newest row | M3 |
| RUN-252 | component | not woken | nas_woken_by_us '' | no Shutdown | M3 |
| RUN-253 | component | not all good | one pass FAILED | no Shutdown, flag kept | M3 |
| RUN-254 | component | pending retry postpones | transport retry queued | no Finish until retry ends | M3 |
| RUN-255 | component | fail nights | not verified 3 nights | counter 1,2,3; Raise NAS-06 at 3 only | M3 |
| RUN-256 | component | shutdown_after_backup false | | no Shutdown | M3 |
| RUN-257 | component | healthcheck end | all good / one bad | HealthEnd(true) / (false), before Shutdown | M1 |
| RUN-265 | component | stop during transfer | cancel ctx | ABANDONED stop, killed stop, no notify, no retry row | M1 |
| RUN-266 | component | stop during Prepare wait | cancel in ConnectRetryWait | ABANDONED stop, phase prepare | M3 |
| RUN-267 | component | stop with upgrade flag | FlagPurpose upgrade | ABANDONED upgrade | M7 |
| RUN-268 | component | Run returns after stop writes | | Run returns; no RUNNING rows remain | M1 |
| RUN-275 | component | report sent | smtp sink | SUCCESS | M6 |
| RUN-276 | component | report 535 | | FAILED AAM-MAIL-01 | M6 |
| RUN-277 | component | report temp fail | | FAILED AAM-MAIL-02 | M6 |
| RUN-278 | component | maintenance dispatch | maint fake result FAILED FY-03 | row FAILED AAM-FY-03, detail.clock | M1 |
| RUN-279 | component | flush called | idle light worker, Wake | Notify.Flush called | M2 |
| RUN-280 | component | audit dispatch | 2 audit rows same occ | audit.Run called once with both rows | M6 |
| RUN-290 | component | T10 mode mismatch | row fy '' in fy mode | FAILED AAM-SYS-13 | M4 |
| RUN-291 | component | nas row, nas removed | | FAILED AAM-SYS-13 | M3 |
| RUN-292 | component | full night E2E (fakerclone) | cloud 3 passes, one transport blip | terminal set matches table s5.1 only | M4 |
| RUN-300 | component | maint all ok | clock OK | SUCCESS; backup file; purge called; Close clock | M1 |
| RUN-301 | component | clock skewed | | DB backup runs; retention, FY folders and deadline steps skipped; FAILED AAM-CLK-03 (s6.15 steps 2-6, s10) | M2 |
| RUN-302 | component | clock unverified forward-suspect | | DB backup and retention run; FY folders and deadline steps skipped; SUCCESS, WARN log (s10) | M2 |
| RUN-303 | component | clock unverified ok | offline, recent runs, `Plausible` | all steps run incl. deadline step, SUCCESS | M2 |
| RUN-303b | component | clock unverified not plausible | offline, `Plausible` false, not forward-suspect, day after the deadline, no good run | folders created (`fyOK`); deadline step skipped (no hold, no FY-01); SUCCESS | M4 |
| RUN-304 | component | db backup exists today | | refreshed atomically via `.tmp` (s6.15 step 2), no error | M1 |
| RUN-305 | component | keep 7 | 9 backup files + pre-001 + corrupt | 2 oldest bak deleted; others untouched | M1 |
| RUN-306 | component | vacuum fails low disk | DiskFree < 1 GiB | FAILED AAM-SYS-05, retention still ran | M1 |
| RUN-307 | component | retention | rows 91 and 89 days old, newest good row 200 days | 91-day rows purged except newest good; dirs purged | M1 |
| RUN-308 | component | folder creation activation day | Dec 31, folder missing | created; Close FY-03 | M4 |
| RUN-309 | component | folder creation fails | parent missing | FAILED AAM-FY-03 | M4 |
| RUN-310 | component | whole_drive | | no FY steps | M1 |
| RUN-311 | component | deadline day boundary | today = deadline / deadline+1 | nothing / held + Raise FY-01 critical | M4 |
| RUN-312 | component | qualifying good exists | active, good since active_since | repair: retired, no raise | M4 |
| RUN-313 | component | held stays | state held | no second raise | M4 |
| RUN-314 | component | FY-01 does not fail maintenance | | SUCCESS | M4 |
| RUN-315 | component | per target | cloud retired, nas active past deadline | raise only for nas | M4 |
| RUN-316 | unit | EnsurePrevFYState first use | | KVs active/active_since/deadline exactly | M4 |
| RUN-317 | component | calendar | 3 calendar years, daily maintenance + nightly runs (fakeclock) | exactly one FY-01 per (target, FY) with no good run; zero when a good run exists by the deadline | M4 |
| RUN-318 | component | extend then second expiry | extend_final, then deadline+7 passes | second raise (new lifecycle) | M4 |
| INT-RUN-001 | integration | flock released on crash | kill -9 holder | new process acquires (SPK-21) | M1 |
| INT-RUN-002 | integration | stop kills rclone | real Job Object, service stop | rclone gone within StopGrace + 5 s, row ABANDONED stop | M1 |

---

## s14 Mutation-check targets

- `remaining <= BudgetMinRemaining` vs `<` (RUN-040).
- `deadline_at - not_before > BudgetMinRemaining` (RUN-192).
- `count >= CrashLoopAbandons` vs `>` (RUN-223), and `status_reason != upgrade` exclusion (RUN-224).
- `n >= ShutdownFailNightsBeforeMail` (RUN-255).
- `free < bytes + MinFreeNASBytes` (RUN-107); `DiskFree < MinFreeRuntimeBytes` (RUN-056).
- `started_at >= fy_active_since` (RUN-163); `today > deadline` strictly (RUN-311).
- `deletesHeld` both operands (RUN-160); mode mapping table (RUN-122, RUN-124).
- retry eligibility `one per (occurrence, fy)` (RUN-191); `pass_order==1` for retirement (RUN-162/163).
- `IsGood` of the newest row per fy in `occurrenceOutcome` (RUN-250, RUN-253).
- attempts = 1 + `ConnectRetries` (RUN-057/058).
- keep-7 index boundary (RUN-305).

---

## s15 UNVERIFIED items and open questions

- SPK-21 (flock release on crash) gates INT-RUN-001. SPK-05/SPK-23 (final stats on kill / exit 10) affect `files_deleted` NULL handling (s6.7 step 3). SPK-07/SPK-25 (exit 3 on missing root/prefix) affect s6.6 steps 1 and 6. SPK-09 (dry-run lines, stats deletes in a dry-run) affects s6.7 step 1.
- Q1 (interpretation): "Connectivity retried 3 x 30 s" read as 1 + `ConnectRetries` attempts.
- Q2 (spec 08): a catch-up whose deadline has already passed is still enqueued by 03 s18.2 and ends MISSED/budget per pass (one `AAM-RUN-03` per pass). Reviewer may prefer the tick to record it as a gap.
- Q3: unknown `files_deleted` of a killed SYNC row is counted as its `--max-delete` (fail-safe, reduces allowance).
- Q4 (superseded by R3 D): ABANDONED light-job rows are retried inside `LightJobWindow` (s6.12 step 3c).
- Q5 (superseded by R3): the DB backup is never gated on the clock; retention is skipped only when SKEWED; FY steps follow `AllowsFYActions` / `AllowsDeadlineAction` (s6.15).
- Q6: `app` must decide how long startup may block in `AcquireLockWait` while a foreground `aam run` holds the lock (SCM start timeout).
- Errata candidates (also in the final report): E-a `deletes_held` (s6.8.6); E-b retry rows in 03 s18.14; E-c `StepLimitCheck` = remaining budget can fail a good transfer that ended near the deadline (suggest `+ HardKillGrace`); E-d 03 s3.3 says maintenance expires `allow_deletes`, 03 s18.2 step 2 says the tick (this spec follows the tick).
