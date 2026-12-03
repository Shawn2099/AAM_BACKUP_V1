# 26 internal/app - composition root, service lifecycle (startup steps 1-8, stop), SCM adapter

## s1 Purpose and scope

`internal/app` builds every long-lived component in the order of 01 s6, runs the service lifecycle of
architecture s6.4 as corrected by 03 s3.8 and s18.3, adapts it to the SCM through winsys, recovers goroutine
panics, rewrites `last_good_alerts.json` after each valid config load, generates the TLS cert on first start,
and offers a restart request (dashboard `dashboard.listen` change). Implements F05 (reader version), F16
(maintenance.flag), F36 (StartupGrace), R11/R19 (DB auto-restore), OD4 interplay (heartbeat during lock wait).

## s2 Files

`internal/app/app.go` (New, NewForeground, config holder), `internal/app/lifecycle.go` (Start steps 1-8, Stop),
`internal/app/service.go` (Execute for the winsys adapter, RunService), `internal/app/*_test.go` (APP-*).

## s3 Public API

```go
func RunService() int                                      // cli calls it in service mode; returns process exit code
type App struct { /* store, notify, tool, targets, runner, sched, web, cfg atomic.Pointer, ... */ }
func New(p paths.Paths, cfg *config.Config, s *secrets.Store, log *slog.Logger, db *store.DB) (*App, error)
func NewForeground(p paths.Paths, cfg *config.Config, s *secrets.Store, log *slog.Logger) (*Foreground, error) // store+notify+tool+targets+runner; no sched, no web
func (a *App) Execute(args []string, r <-chan winsys.ChangeRequest, s chan<- winsys.Status) (svcSpecific bool, code uint32)
func (a *App) Config() *config.Config                      // web Deps.Config
func (a *App) SetConfig(c *config.Config)                  // web Deps.SetConfig (s6.6)
func (a *App) RequestRestart() error                       // web Deps.Restart (s6.8)
```

Service exit codes (service-specific, reported with `Stopped`; R3 one table, same numbers as 22 where they overlap):

| Code | Meaning | Event Log (R3 ids, 21 s6.11) |
|---|---|---|
| 0 | normal stop | 101 |
| 1 | could not start before the logger existed (chdir/paths) | none |
| 5 | config invalid (03 s15: "config invalid") | 190 |
| 6 | **reader-version refusal**: database needs a newer program (ER-03, 03 s3.8, s15) | 191 |
| 7 | **database unrecoverable or migration failed** (ER-03, 03 s15; store `ErrNoDatabase`, `ErrCorruptNoBackup`, `ErrMigration`) | 192 |
| 8 | goroutine panic (same code as the winsys adapter's recovered handler panic) | 102 / log |
| 9 | restart request (`RestartExitCode`, PROPOSED-ADD; moved from 7 so 7 matches 03 s15) | 101 |

### s3.1 Required from other modules

| Module (spec) | Needed |
|---|---|
| winsys (21) | `RunService(name, handler func(args, <-chan ChangeRequest, chan<- Status) (bool, uint32)) error`; types `ChangeRequest{Cmd}`, `Status{State, Accepts, CheckPoint, WaitHint}`, `Cmd` Stop/Shutdown/Interrogate, states StartPending/Running/StopPending/Stopped, `AcceptStop|AcceptShutdown`; `EventLog(id, type, msg)` (ids 1..1000); `ComputerNames()`; `BootID()`; `EnablePrivilege("SeBackupPrivilege")` (R3, 21 s6.12a) |
| paths (28) | `Bin`, `Root`, `Config`, `DB`, `Secrets`, `MaintenanceFlag`, `Heartbeat`, `LastGoodAlerts`, `LogsDir` (R3: 28's names, `Logs` was wrong) |
| applog (25) | `Open(dir, Options{Prefix: "aam"})` (R3) |
| config (01) | `LoadAndValidate(path, env) (*Config, []Problem, error)` (strict; secret-in-config error; `*Invalid` on error), `Validate(c, env)` |
| secrets (01) | R3: `secrets.Open(path, cipher)` (no I/O); the `*Store` is passed to every user, and each use reads the file fresh (`Snapshot` returns `ErrUnreadable` -> AAM-SYS-14); see s6.2 step 2 |
| store (02) | R3: `Open(ctx, OpenOptions{Mode: ModeService, Root, Now}) (*DB, OpenReport, error)` doing quick_check, auto-restore AND migration (pre-migration `VACUUM INTO aam.pre-NNN.db`) itself; errors `ErrReaderVersion` (-> code 6), `ErrNoDatabase` / `ErrCorruptNoBackup` / `ErrMigration` (-> code 7); `OpenReport{RestoredFrom, PreMigration, Applied}`; `(*DB).Close` |
| notify (14) | `New(...)`, `(*Notifier).WriteLastGood(cfg) error`, `OneOff(ctx, kind, code, vars, runID)` (R3: AAM-SYS-10 WARNING after an auto-restore) |
| rclone (10) | `NewTool(bin, stopGrace)` |
| cloud (11), nas (12) | target constructors (nas only when `[nas]` exists) |
| core/runner (07) | `New(Deps)`, `AcquireLock() (*Lock, error)` (R3: app polls it in its own loop, s6.2 step 6; `AcquireLockWait` blocks and cannot serve the SCM, so app does not use it), `Sweep(ctx, flagPurpose)`, `Run(ctx)` (both workers), `Wake()`; writes ABANDONED `stop`/`upgrade` rows on context cancel and recovers per-pass panics as FAILED `AAM-SYS-13` |
| core/sched (08) | `New(Deps)`, `Run(ctx, startedAt)` (applies `StartupGrace` and the flag rule itself), package function `WriteHeartbeat(p paths.Paths, now time.Time, pid int, bootID string) error` (08 s3.1) |
| web (17) | `New(Deps)`, `EnsureCert`, `Server.Serve(ctx, cert)` |
| report, core/audit, core/maint, clockcheck, source | passed to runner Deps |

## s4 Data owned

Writes: `Root\run\maintenance.flag` deletion (step 7, 03 s10.4); `last_good_alerts.json` via notify (s10.7);
TLS files via web (s10.1); Event Log 100, 101, 190, 191, 192 (R3 ids; were 1000, 1001, 1900, 1901, 1902; 03 s12). Owns the live config pointer.

## s5 States and transitions

| State | SCM status | Next |
|---|---|---|
| starting | StartPending (checkpoint +1 per step / per wait poll) | running, or stopped(code) |
| running | Running, accepts Stop + Shutdown | stopping |
| stopping | StopPending, WaitHint = s6.7 budget: admin Stop = `StopGrace` + `StopWriteSlack` (30 s); system Shutdown = `ShutdownStopGrace` + `ShutdownSlack` (R3: 15 s, inside the 20 s OS limit) | stopped |
| stopped | Stopped (code) | - |

## s6 Algorithms

### s6.1 RunService
`winsys.RunService(ServiceName, execute)`; error (not started by SCM) -> return 1. `execute` builds nothing
before it sends the first StartPending (CheckPoint 1, WaitHint 30 s).

### s6.2 Startup (inside Execute, exactly in this order)
Stop requests during startup (R3, FIXLIST O): the startup code owns the `r <-chan ChangeRequest` channel from the first
line. After EVERY numbered step below (and inside every wait loop) it does a non-blocking read of `r`; `CmdStop` /
`CmdShutdown` -> abort startup: release anything acquired, send StopPending then Stopped code 0, return (Event Log 101);
`CmdInterrogate` -> echo the current status. A stop is therefore never ignored while the service is still "starting".
1. `os.Chdir(paths.Bin)` (R3: `Bin` is a field of 28's `Paths`; SCM starts in System32). Error -> nothing can be logged yet ->
   report Stopped code 1. Then open applog (`applog.Open`); failure -> logger to `io.Discard` (continue). Log `startup_step`
   for every step below with `step=N`. Then `winsys.EnablePrivilege("SeBackupPrivilege")` (R3, 21 s6.12a): the enabled
   privilege is inherited by every rclone child; failure -> WARN `privilege` (continue: files the account can read normally still back up).
2. `config.LoadAndValidate`. Error-level problem (incl. "a secret must not be in config.toml") -> Event Log
   190 (message = first problem), Stopped code 5. Warnings logged WARN. Then `secrets.Open(path, cipher)` (no I/O) and
   pass the `*secrets.Store` to every user. **Secrets are read FRESH on every use** (01 s3.3; decision 2026-11-28): a
   CLI `aam set-secret` (22 s6.5) or a dashboard `Set` takes effect at once, no restart, no file watcher. Unreadable at
   startup -> log ERROR `AAM-SYS-14` and continue; a use that needs the secret then fails with SYS-14 (runs fail at
   prepare; web shows the broken gate; `last_good_alerts.json` is not rewritten by this).
3. `store.Open(ctx, OpenOptions{Mode: ModeService, Root, Now})` (R3: one call does quick_check, auto-restore, the
   reader-version check and the migration, store 6.1): restored -> remember `OpenReport.RestoredFrom` (store wrote
   `db_restored_from` and moved the bad file to `aam.db.corrupt-*`). Errors: `ErrReaderVersion` -> Event Log 191
   ("database is newer than this program"), Stopped code **6**; `ErrNoDatabase`, `ErrCorruptNoBackup` -> Event Log 192,
   Stopped code **7**.
4. (R3) Reader-version outcome of step 3 handled above; log `startup_step` step=4 with `user_version` and
   `min_reader_version`. Rollback case (database `user_version` newer but `min_reader_version` <= newest): `Open` applies
   nothing and returns success (03 s3.8, APP-007).
5. Migration was done inside `Open` (pre-migration `VACUUM INTO aam.pre-NNN.db` when migrations were pending;
   `OpenReport.PreMigration/Applied` are logged as `migration`). `ErrMigration` -> Event Log 192, Stopped code **7**.
   Then compose (s6.3), `notify.WriteLastGood(cfg)` (failure: WARN), and if `RestoredFrom != ""` raise
   WARNING `AAM-SYS-10` via `notify.OneOff`.
6. Lock: `runner.AcquireLock()`; `ErrLockHeld` (a foreground `aam run`) -> loop with a `select` over (a) the control
   channel `r` (R3: Stop/Shutdown abort as above, Interrogate echoes status) and (b) a ticker of `TickInterval`: on each tick
   call `sched.WriteHeartbeat(paths, now, pid, bootID)` (so the watchdog's 30-min rule does not kill a waiting service) and send
   StartPending with CheckPoint+1, WaitHint 2 x `TickInterval`, then retry `AcquireLock`. Acquired -> read the flag purpose
   (`upgrade|rollback|uninstall` or "" when absent or older than `MaintenanceFlagMaxAge`) and `runner.Sweep(ctx, purpose)`.
7. Delete `run\maintenance.flag` if it exists (failure WARN).
8. Cert: `web.EnsureCert`; error -> log ERROR `tls_cert`, dashboard disabled (backups continue). Report
   Running (Accepts Stop|Shutdown). Event Log 100 "service started <Version>"; log `service_start`. Start
   goroutines through `guard` (s6.5): sched `Run(ctx, startedAt)` (no enqueue before `StartupGrace`, 03 s18.2),
   runner workers, web `Serve` (on error: log, retry every `TickInterval` until stop).

### s6.3 Composition (01 s6 order)
applog -> store -> notify (with mail) -> `rclone.Tool` -> targets (cloud; nas when `[nas]`) -> core/runner
(targets, tool, store, notify, report, audit, maint, clockcheck, source) -> core/sched -> web (Deps from s3:
Config, SetConfig, Restart, Runner, Store, Secrets, Now). `Now` = `time.Now` (testseams: `AAM_FAKE_NOW`).

### s6.4 Execute loop
Running: for each request: Interrogate -> echo current status; Stop or Shutdown -> Stop sequence (s6.7) then
return; others ignored (DEBUG log).

### s6.5 Goroutine guard (panic recovery)
Each long-lived goroutine runs as `guard(name, fn)`: `defer recover()` -> log ERROR `panic` (name, stack); mark
every RUNNING row with this pid FAILED `AAM-SYS-13` via the runner's terminal path (so notify/Event Log run);
then start the Stop sequence with exit code 8, so SCM recovery restarts the service (setup configures recovery
1/5/15 min and failure actions on non-crash exits). Per-pass panics inside the runner and per-request HTTP
panics are recovered by those modules and never reach the guard.

### s6.6 SetConfig (live config)
Store the pointer atomically; `notify.WriteLastGood(new)` (WARN on failure). Restart-only keys
(`dashboard.listen`, `[nas]` presence) take effect only after a restart.

### s6.7 Stop sequence
Time budget (R3, FIXLIST O): Windows gives a service about 20 s at **system shutdown**, but no fixed limit for an
administrator Stop/upgrade (the WaitHint we send is honoured). No preshutdown notification is used (decided).
- `CmdStop` (admin, upgrade, restart request): budget `B = StopGrace + StopWriteSlack` (20 s + 10 s = 30 s).
- `CmdShutdown` (machine shutting down): budget `B = ShutdownStopGrace + ShutdownSlack` = 10 s + 5 s = **15 s <= 20 s**
  (PROPOSED-ADD constants, 03 s9); the work context is cancelled at once, the service does not wait longer than `B`;
  RUNNING rows that did not finish are made ABANDONED `crash` by the next startup sweep (acceptable: the machine is going down anyway).
1. StopPending (WaitHint `B`).
2. Cancel the sched context (no new rows; the runner stops taking queue rows when its work context is cancelled in step 3).
3. Cancel the work context: rclone gets its own stop grace (the `rclone.Tool` was built with `StopGrace`; on `CmdShutdown`
   the service stops waiting for it after `ShutdownStopGrace`), then the Job Object is closed (rclone package; process exit also kills
   the tree via kill-on-close); the runner writes the running row ABANDONED `stop` (or `upgrade` when a fresh flag says
   upgrade), phase kept.
4. `web` Shutdown (5 s context, or 2 s on `CmdShutdown`). Wait for all goroutines up to `B`; rows not finished
   in time stay RUNNING and become ABANDONED `crash` at the next sweep.
5. Close store; release the lock (file kept). Event Log 101; log `service_stop`; report Stopped with the code.

### s6.8 RequestRestart
Run the Stop sequence asynchronously with exit code `RestartExitCode`; SCM failure actions restart the service
(about 1 min); the watchdog is the backstop (<= `WatchdogEvery`). Web refuses it while a heavy job runs (17 s6.11).

## s7 External commands and system calls

SCM (via winsys), Event Log, file delete/chdir, flock (runner). No rclone directly.

## s8 Config keys and constants used

`ServiceName`, `StartupGrace`, `TickInterval`, `StopGrace`, `MaintenanceFlagMaxAge`, `WatchdogEvery`;
PROPOSED-ADD `StopWriteSlack` = 10 s, `ShutdownStopGrace` = 10 s, `ShutdownSlack` = 5 s (R3: the shutdown pair must sum to <= 20 s; a
unit test pins `ShutdownStopGrace + ShutdownSlack <= 20 s`), `RestartExitCode` = 9; `dashboard.listen` (web).

## s9 Logging and events

`service_start`, `service_stop`, `startup_step`, `migration`, `db_restore`, `panic`, `privilege`. Event Log 100, 101, 190,
191, 192 (R3 ids). Notification: WARNING `AAM-SYS-10` after an auto-restore.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| Crash / power loss | RUNNING rows -> ABANDONED crash at next startup sweep; after_crash retry rows per 03 s18.3 |
| Clock jump | no relative timers here; sched handles due times |
| Runtime disk full | startup continues; runner fails passes before transfer; log writes may fail silently |
| SMB flap / rclone hang | runner/rclone rules |
| DB locked/busy | busy_timeout; open failure -> 192 + code 7 (ER-03) |
| Config invalid | 190, code 5; watchdog fallback mail via `last_good_alerts.json` |
| Database newer than program | 191, code 6 (R3, ER-03) |
| Secrets unreadable | service runs; SYS-14 on runs; dashboard broken page |
| Stop request while still starting / waiting for the lock | startup aborts cleanly, Stopped code 0 (R3) |
| System shutdown (20 s OS limit) | `CmdShutdown` budget is 15 s (s6.7); rows left RUNNING become ABANDONED crash next boot |

## s11 Security notes

No secrets logged. Restart only through an admin-fresh web request. The service never runs elevated tools
beyond its rights (identity `.\AamBackupSvc`).

## s12 Must NOT be in this module

Sweep rules (runner), due evaluation (sched), cert format (web), DB restore mechanics (store), mail (notify).

## s13 Tests

Fakes: winsys fake SCM channel, tempenv, fakerclone.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| APP-001 | component | Normal startup order | valid env | steps 1..8 logged in order; Running sent after sweep and flag delete; Event Log 100; `EnablePrivilege` called before any tool spawn | M1 |
| APP-002 | component | Config invalid | unknown key | 190, Stopped code 5, DB not opened | M1 |
| APP-003 | component | Secret in config | `smtp_password=` | 190 code 5 | M1 |
| APP-004 | component | DB auto-restored | corrupt aam.db + good bak | continues; SYS-10 WARNING raised once | M1 |
| APP-005 | component | DB unrecoverable (ER-03 code 7) | corrupt, no bak | 192, code **7** | M1 |
| APP-006 | component | Reader version refused (R3 code 6, ER-03) | min_reader_version = newest+1 | 191, code **6** (not 5), no migration | M1 |
| APP-007 | component | Rollback case | user_version > newest, min_reader <= newest | starts, nothing applied | M7 |
| APP-008 | component | Pending migration | | pre-NNN copy exists before migrate | M1 |
| APP-009 | component | Lock held by foreground | other holder 3 ticks | heartbeat written each tick, checkpoints increase, sweep after acquire | M1 |
| APP-010 | component | Flag purpose to sweep | fresh flag upgrade / old flag | Sweep("upgrade") / Sweep("") | M1/M7 |
| APP-011 | component | Flag deleted only on success | startup fails at step 3 | flag still there | M1 |
| APP-012 | component | last_good written | | file rewritten after load; not rewritten when secrets unreadable | M1 |
| APP-013 | component | Secrets unreadable | | service Running, log SYS-14 | M1 |
| APP-014 | component | Stop during transfer | Stop request, hanging fakerclone | row ABANDONED stop, 101, Stopped 0 within StopGrace+slack | M1 |
| APP-021 | component | Stop while waiting for the lock (R3) | other holder; Stop request arrives during the wait loop | startup aborts, Stopped 0 within one tick, Event Log 101, DB closed | M1 |
| APP-022 | component | Stop during an early startup step (R3) | Stop queued before step 3 completes | abort after the step, Stopped 0 | M1 |
| APP-023 | component | Shutdown budget (R3) | `CmdShutdown` with hanging fakerclone | Stopped within `ShutdownStopGrace + ShutdownSlack` (15 s of fake clock) <= 20 s; row stays RUNNING or ABANDONED | M1 |
| APP-024 | unit | Constants (R3) | | `ShutdownStopGrace + ShutdownSlack <= 20 s` | M1 |
| APP-025 | component | Secrets read fresh (decision 2026-11-28) | secrets file changed after start; CLI `set-secret` | next use sees the new value, no restart; web `Set` the same | M1 |
| APP-026 | component | Exit code table (R3) | each failure | 5 config, 6 reader, 7 DB unrecoverable / migration, 8 panic, 9 restart | M1 |
| APP-015 | component | Interrogate | | current status echoed | M1 |
| APP-016 | component | Goroutine panic | sched panics | RUNNING row FAILED SYS-13, Stopped code 8 | M1 |
| APP-017 | component | Restart request | | Stopped code 9 | M5 |
| APP-018 | component | Cert failure | EnsureCert error | Running; no web; backups proceed | M5 |
| APP-019 | component | SetConfig | | Config() returns new; last_good rewritten | M5 |
| APP-020 | unit | Composition order | | constructors called in 01 s6 order | M1 |
| INT-APP-001 | integration | Real SCM start/stop on VM | | 100/101 in Event Log, CWD = Bin | M1 |
| INT-APP-002 | integration | Restart via failure actions | | service back Running within 2 min | M5 |

## s14 Mutation-check targets

Step order (Running after sweep, APP-001); `>` in reader-version check (APP-006/007); flag deleted only after
success (APP-011); heartbeat during lock wait (APP-009).

## s15 UNVERIFIED items and open questions

- RESOLVED (R3, ER-03): reader-version refusal = exit 6 (03 s3.8, s15 done); config invalid stays 5; DB
  unrecoverable / migration failed = 7 (03 s15, 02 and 04 agree); panic 8; restart request 9 (`RestartExitCode`, only SCM recovery sees it).
- PROPOSED-ADD `StopWriteSlack` = 10 s, `ShutdownStopGrace` = 10 s, `ShutdownSlack` = 5 s, `RestartExitCode` = 9.
- UNVERIFIED: SCM failure actions with `FailureActionsOnNonCrashFailures` restart after a service-specific
  exit (INT-APP-002); setup (20) must set that flag. Watchdog (18) should not treat a long START_PENDING with a
  fresh heartbeat as hung.
- Pre-shutdown notification (more than 20 s at system shutdown) is not used (decided R3): the shutdown budget is 15 s, s6.7.
