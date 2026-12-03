# 18 internal/watchdog - the SYSTEM scheduled task (rules 0-4: flag, SCM, heartbeat, fallback, overdue)

Status: spec rev 1, 2026-11-28. Binding references: `00` s5, `01` s4 (watchdog files), `03` s9 (watchdog constants),
s10.3, s10.4, s10.6, s10.7, s12 (Event Log 300), s15 (`watchdog` verb), `04` s11 (F-WATCHDOG, E2E-125..133),
`04` s29 E-12, G-15, G-18, GO_ARCHITECTURE_V3 s7.6, s9. v1 ground truth: `watchdog.py` (simplified, per V3 s17 table).
Layer L4. Test prefix `WDG`.

---

## s1 Purpose and scope

`aam.exe watchdog` runs as SYSTEM from the Scheduled Task `\AAM\Watchdog` every `WatchdogEvery` (10 min) and at boot
+ `WatchdogBootDelay` (5 min). It is the only thing that can notice that the service itself is gone, wedged or unable
to read its settings. It never starts a backup, never runs rclone and never opens a web port (01 s5). It must exit
within `WatchdogMaxRuntime` (60 s); exit code is always 0, errors are logged (03 s15).

Rules (numbers as in V3 s7.6; execution order is the flow's: 0, 1, 2, fallback gate (rule 4), then rule 3):

| Rule | What |
|---|---|
| 0 | fresh `maintenance.flag` -> do nothing (F16) |
| 1 | SCM: STOPPED + automatic -> start (max `ServiceStartsPerHour` per hour, then ACTION); STOP_PENDING longer than `StopPendingKill` -> terminate the process |
| 2 | heartbeat older than `HeartbeatStaleKill` (30 min, OD4) while RUNNING -> terminate the process, WARNING |
| 4 | fallback: config or DB unusable -> critical mail through `last_good_alerts.json`, per-code cooldown |
| 3 | overdue: enabled target whose newest good run is older than period + `max_hours` + `OverdueGrace` -> ACTION `AAM-SYS-03` |

Not in scope: starting jobs, deciding statuses, mail composition (notify), SMTP protocol (mail), restarting after a
crash by SCM recovery (setup configures it, spec 21), the heartbeat writer (sched tick, 08).

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `watchdog.go` | `Run`, `Deps`, ordering of the rules, runtime bound (context with `WatchdogMaxRuntime`) |
| `overdue.go` | `Overdue(...)` pure; period / limit calculation |
| `state.go` | `State`, `LoadState`, `SaveState` (`run\watchdog_state.json`, atomic), trimming |
| `fallback.go` | `ReadLastGood` use, `SendFallback`, cooldown per code |
| `*_test.go` | WDG-* |

---

## s3 Public API

```go
type Deps struct {                                   // every side effect injected (tests use fakes)
    Paths     paths.Paths
    Now       func() time.Time
    Win       WinOps                                 // winsys subset
    LoadConfig func(path string) (*config.Config, error) // config.Load; any error = invalid for rule 4 (distinguish ErrNotFound)
    OpenDB    func(ctx context.Context) (*store.DB, error) // store.Open(ctx, OpenOptions{Mode: ModeTool, Root}) (R3 H: ModeTool is WRITE-CAPABLE per 02 s3.1 - no restore, no migrate, never creates - because notify.Raise/CloseKey write incidents + notifications through it; a write waits on busy_timeout like any other process)
    Notify    Notifier                               // notify.Raise / CloseKey (used only when config + DB are fine)
    Fallback  FallbackSender                         // ReadLastGood + mail.Send (fallback.go default)
    Constants Constants                              // 03 s9 values, overridable in tests
    Log       *slog.Logger                           // applog "watchdog" file
}
type WinOps interface {
    QueryService(name string) (winsys.ServiceInfo, error)  // R3 F: owner name (21). State, StartType, Delayed, Pid. Not installed = (State: StateNotInstalled, nil) - one convention (21)
    StartService(name string) error
    TerminateProcess(pid uint32) error                    // by pid; Job Object of the service closes with it
    EventLog(id int, typ, msg string) error
}
type Notifier interface {
    Raise(ctx context.Context, e notify.Event) error
    CloseKey(ctx context.Context, key, note string) error // service_ok
}
type FallbackSender interface {
    Send(ctx context.Context, code string, now time.Time) error // builds mail from faults.Render + last_good_alerts.json
}
type Constants struct {
    OverdueGrace, HeartbeatStaleKill, WatchdogMaxRuntime, StopPendingKill, MaintenanceFlagMaxAge, FailureRepeat time.Duration
    FallbackMailTimeout time.Duration // R3 H: PROPOSED-ADD 15 s (bounds 5..30 s) = mail.Options.Timeout for every watchdog mail; with Attempts 1 so one mail costs <= 15 s of the 60 s budget
    HeartbeatMissingRuns int          // R3 H: 2
    ServiceStartsPerHour int
    ServiceName          string
}
type State struct {
    Starts       []time.Time          `json:"starts"`
    Kills        []time.Time          `json:"kills"`
    FallbackSent map[string]time.Time `json:"fallback_sent"`
    LastRun      time.Time            `json:"last_run"`
    StopPendingSince time.Time        `json:"stop_pending_since,omitempty"` // PROPOSED-ADD to 03 s10.6 (see s15)
    HeartbeatMissing int              `json:"heartbeat_missing,omitempty"`  // R3 H: consecutive runs that found the service RUNNING and no heartbeat file; reset to 0 on any run where the file exists or the service is not RUNNING. NEEDED FROM OWNER 03 s10.6 (field list)
}

func Run(ctx context.Context, d Deps)                 // never returns an error; cli always exits 0
func Overdue(t OverdueTarget, now time.Time, grace time.Duration) (overdue bool, dueSince time.Time) // pure
type OverdueTarget struct {
    Name       string        // "cloud" | "nas"
    LastGood   time.Time     // newest good backup row started_at; zero = none
    InstalledAt time.Time    // fallback when LastGood is zero
    Period     time.Duration // 24h daily, 7d weekly, month length monthly (from the schedule)
    MaxHours   time.Duration
    FirstUpload bool
    OpenIncident bool        // R3 D: true only when the target has an open incident of kind ACTION whose class has a repeat cadence (`notify.HasRepeatCadence(class, kind)`, 14 s6.7). WARNING incidents and ACTION classes that never repeat (final, retired_changed, shutdown, system, mail) do NOT suppress overdue
}
func LoadState(path string) (State, error)            // missing = empty; unparsable = empty + error text for the log
func SaveState(path string, s State) error            // atomic temp + rename; trims Starts to the last hour, Kills to last 24 h
```

Caller: `cli` (`watchdog` verb, `Run(ctx, deps)` built from `Paths`; ctx already bounded).

### s3.1 Required from other modules

| Module (file) | Needed | Used for |
|---|---|---|
| `winsys` (`service_windows.go`, `process_windows.go`, `eventlog_windows.go`) | R3 F, owner names (21): `QueryService(name) (ServiceInfo{State, StartType, Delayed, Pid}, error)`, `StartService(name)`, `TerminateProcess(pid)`, `EventLog(id, type, msg)` (Event Log ids are 1..1000 per 21 s6.11: the watchdog id is 300, formerly 3000; 03 s12 must follow - NEEDED FROM OWNER 03) | rules 1, 2, 4 |
| `paths` (28) | `Config`, `DB`, `MaintenanceFlag`, `Heartbeat`, `LastGoodAlerts`, `WatchdogState` (exists in 28, no longer PROPOSED-ADD), `WatchdogLog(day)`, `RunDir` | all |
| `config` (01) | `Load` (strict; only to detect invalid), `Validate` not called | rule 4 |
| `store` (02) | `Open(ModeTool)` + errors `ErrNoDatabase`, `ErrCorruptNoBackup`, `ErrNotMigrated`, `ErrReaderVersion`; R3 F, owner names: `LastGoodForTarget(ctx, target)`, `OpenIncidents(ctx, &target)` (filtered in the watchdog by `notify.HasRepeatCadence`), `GetTime("installed_at")`, `GetSetting("baseline_since:<t>")`, `HasGoodSince`; `Ping`; write path through notify (incidents, notifications) | rules 3, 4 |
| `notify` (14) | `Raise` for `AAM-SYS-03`, `AAM-SVC-01..04` (incidents in DB, class `stale` / `service`); `CloseKey("service:-:-:AAM-SVC-01..", "service_ok")`; `ReadLastGood(path, unprotect)`; `HasRepeatCadence(class, kind string) bool` (ADDED-R3, 14 s6.7: pure); `faults.Render` for the fallback body | rules 1-4 |
| `mail` (15) | `SendWith(ctx, smtpCfg, password, Mail, Options{Timeout: FallbackMailTimeout, Attempts: 1})` (fallback, no DB record possible; R3 H: never plain `Send`, whose defaults need up to ~4.5 min and would outlive `WatchdogMaxRuntime`) | rule 4 |
| `winsys` (`dpapi_windows.go`) | `Unprotect` (via `notify.ReadLastGood`) | rule 4 |
| `core/schedule` (06) | `Period(spec) time.Duration` and next/prev due for the target schedule (PROPOSED-ADD helper if only `Next/Prev` exist: period = distance of two consecutive occurrences) | rule 3 |
| `core/faults` (04) | codes `AAM-SYS-03`, `AAM-SYS-11`, `AAM-SYS-12`, `AAM-SVC-01..04`, `Render` | mails |
| `core/status` (03) | `IsGood` (the only "good row" definition) | rule 3 |
| `applog` (25) | logger `watchdog`, file `watchdog-YYYY-MM-DD.jsonl`, event `watchdog` | logging |

---

## s4 Data owned

| Item | Access | Rule |
|---|---|---|
| `Root\run\watchdog_state.json` (03 s10.6) | read + atomic rewrite every run | written last (rule 7 of the flow) |
| `Root\logs\watchdog-YYYY-MM-DD.jsonl` | append | |
| Event Log id 300 (R3: was 3000) | write | start, kill, fallback mail |
| incidents of class `stale` (`AAM-SYS-03`) and `service` (`AAM-SVC-*`) | via notify only | never written directly |
| `maintenance.flag`, `heartbeat`, `last_good_alerts.json`, `config.toml` | read only | |
| `aam.db` | read; writes ONLY incidents + notifications through notify (R3 H) | opened `ModeTool` (write-capable, 02 s3.1); the watchdog never migrates, restores, creates or moves the file |

---

## s5 States and transitions

Per run (single pass, no resident state apart from the state file):

| Step | Condition | Action | Next |
|---|---|---|---|
| start | - | ctx = Now + `WatchdogMaxRuntime`; load state; `LastRun = now` | rule 0 |
| rule 0 | flag present and age < `MaintenanceFlagMaxAge` | log and exit; the state file is not written at all (not even `LastRun`) | end |
| rule 0 | flag older | log "stale maintenance.flag ignored" | rule 1 |
| rule 1 | `QueryService` error | log ERROR; Event Log 300 (R3: was 3000); skip rules 1-2 | gate |
| rule 1 | `State == StateNotInstalled` | log, skip rules 1-2 (uninstalled box) | gate |
| rule 1 | STOPPED and start type Automatic (incl. delayed) | starts-in-last-hour >= limit -> raise `AAM-SVC-03` (once per `FailureRepeat`), no start; else start | gate |
| rule 1 | STOPPED and start type Disabled/Manual | nothing (owner stopped it on purpose) | gate |
| rule 1 | STOP_PENDING | `StopPendingSince` empty -> set to now; now - since > `StopPendingKill` -> terminate, `AAM-SVC-02` WARNING | gate |
| rule 1 | any state other than STOP_PENDING | clear `StopPendingSince` | rule 2 |
| rule 2 | RUNNING and heartbeat age > `HeartbeatStaleKill` | terminate; `AAM-SVC-04` WARNING | gate |
| rule 2 | RUNNING and heartbeat fresh | QUEUE a `service_ok` close for the open `service` incidents (delivered after the gate, s6.5 step 7) | gate |
| rule 2 | START_PENDING | skip (the service writes heartbeats while waiting for a foreground lock, 26 s6.2 step 6) | gate |
| gate | config invalid | fallback `AAM-SYS-12`, skip rule 3 | save |
| gate | DB unusable | fallback `AAM-SYS-11`, skip rule 3 | save |
| gate | both fine | rule 3 | save |
| save | - | write state atomically, exit | end |

---

## s6 Algorithms

### s6.1 Run skeleton
1. `ctx, cancel := context.WithTimeout(ctx, WatchdogMaxRuntime)`. Every blocking call (SCM, DB, mail) takes ctx.
   On `ctx.Done()` before finishing: log ERROR `watchdog_timeout` (which rule was running), save state with what was
   decided so far, return. A hung SCM call must not keep the task running: SCM and DB calls run in a goroutine with
   the result selected against ctx (the goroutine is abandoned; process exit ends it).
2. `defer recover()` around each rule: a panic in one rule is logged (ERROR, stack) and the next rule still runs.
3. Rules in the order of s5. State is saved at the end and also on timeout.

### s6.2 Rule 0 (maintenance flag)
Read `Root\run\maintenance.flag` (03 s10.4). Present, JSON parsed, `created_at` (else file mtime if unparsable) age
`< MaintenanceFlagMaxAge` -> log INFO `watchdog action=skip reason=maintenance`, return at once. Unparsable but file
younger than the limit by mtime counts as fresh (fail toward doing nothing during an upgrade). Older -> log WARN once
per run `stale maintenance.flag ignored` and continue. A clock jump back making the age negative counts as fresh.

### s6.3 Rule 1 (SCM)
`info := Win.QueryService(ServiceName)` (R3 F; `info.State == StateNotInstalled` = skip rules 1-2).
- STOPPED + Automatic: `recent := starts within (now - 1 h, now]`. `len(recent) >= ServiceStartsPerHour` ->
  `Notify.Raise(AAM-SVC-03, key service:-:-:AAM-SVC-03, ACTION critical)`; repeats follow the class `service` cadence
  (`FailureRepeat`, 03 s7.3); log; Event Log 300 (R3: was 3000) "automatic restarts paused"; no start. Otherwise `Win.StartService`;
  success -> append `now` to `Starts`; Event Log 300 (R3: was 3000) "service start requested (n of 3 this hour)"; failure ->
  `Raise(AAM-SVC-01)` + Event Log 300 (R3: was 3000), still append `now` to `Starts` (a failing start counts toward the limit).
  A start that succeeds but the service stops again at once is caught by the count, not by the result.
- STOP_PENDING: first sighting stores `StopPendingSince = now` (the task period is coarser than the limit, so the
  "pending since" is the first watchdog run that saw it, flow s11 step 3). `now - StopPendingSince > StopPendingKill`
  -> `Win.TerminateProcess(info.Pid)`; append to `Kills`; `Raise(AAM-SVC-02)`; Event Log 300 (R3: was 3000); clear
  `StopPendingSince`. Pid 0 -> log ERROR, nothing killed. The Job Object closes with the process and takes rclone with it.
- Service state RUNNING / START_PENDING / PAUSED: clear `StopPendingSince`.

### s6.4 Rule 2 (heartbeat)
Only when `RUNNING`. Read `Root\run\heartbeat` (03 s10.3): `at` parsed; unparsable -> file mtime. File missing (R3 H):
log WARN `heartbeat missing`, `State.HeartbeatMissing++`; the stale rule fires (kill) only when `HeartbeatMissing >=
HeartbeatMissingRuns` (2), i.e. the service has been RUNNING with no heartbeat file on two consecutive watchdog runs; the
counter is reset to 0 on any run where the file exists or the service is not RUNNING. A missing file never kills on the first sighting.
Age `> HeartbeatStaleKill` -> `TerminateProcess(pid)` whatever the lock state (OD4: a held `backup.lock` does not
protect a wedged process; the tick never waits on jobs); append `Kills`; QUEUE `Raise(AAM-SVC-04)` WARNING; Event Log 300 (R3: was 3000).
The next SCM recovery or rule 1 starts the service; its sweep marks the RUNNING row ABANDONED `crash` (F-CRASH).
Age negative (clock jumped back) -> fresh. Fresh and the DB readable -> QUEUE a `CloseKey(..., "service_ok")` for each open
incident with key `service:-:-:AAM-SVC-*` (RESOLVED mail when the incident was mailed). (R3 H, contradiction resolved: closes
and raises are NEVER executed inside rule 2; both are queued and run after the gate, s6.5 step 7. If the gate fails, the
queued closes are dropped - there is no usable DB to close anything in - and the queued raises go through the fallback.)

### s6.5 Rule 4 (fallback gate)
1. `LoadConfig(Paths.Config)`: `*config.Invalid`, unknown key, secret-in-config, or a parse error -> `invalid`. File
   missing (`ErrNotFound`) -> also `invalid` (service cannot run; same mail, text says "settings file is missing").
2. `OpenDB(ctx)` (ModeTool): `ErrNoDatabase`, `ErrCorruptNoBackup`, `quick_check` failure, `min_reader_version` newer than
   the binary's newest migration (03 s3.8), `ErrNotMigrated` -> `unusable`. A merely busy DB (`SQLITE_BUSY` after the
   busy timeout) is NOT unusable: log WARN, skip rule 3 this run, no mail (a transient lock must not mail critical).
3. `invalid` -> `code = AAM-SYS-12`; `unusable` -> `AAM-SYS-11`. `invalid` is checked first; when both, send only
   SYS-12 (config problem is what a person fixes first).
4. Cooldown: `FallbackSent[code]` younger than `FailureRepeat` -> no mail (log `suppressed`). Otherwise
   `Fallback.Send`: `ReadLastGood` (SMTP settings + recipients + DPAPI password) -> `mail.Send` to alerts, subject
   `[AAM CRITICAL] <firm> - <title>`, body from `faults.Render(code)` (3 steps: what happened, is data at risk, what to
   do). Send with `mail.SendWith(..., Options{Timeout: FallbackMailTimeout (15 s), Attempts: 1})` (R3 H): one attempt, no
   backoff sleeps, so a mail never exceeds ~15 s and the 60 s `WatchdogMaxRuntime` holds even with two or three mails queued;
   before each mail check `remaining(ctx) >= FallbackMailTimeout`, else skip it (retried next run). On success
   `FallbackSent[code] = now`, Event Log 300 (R3: was 3000) "fallback mail sent <code>". On send failure: Event Log
   300 "fallback mail failed", `FallbackSent` unchanged (retried next run, at most every 10 min). `last_good_alerts.json` missing/unreadable -> Event Log 300 (R3: was 3000) only
   "no fallback possible", no mail.
5. Rule 3 is skipped in both cases. Rules 1 and 2 already ran.
6. Both fine and `FallbackSent` has entries: entries for codes that no longer apply are removed (so a later problem mails
   immediately, not after the old cooldown).
7. Queued notifications (R3 H, single rule): rules 1-2 execute their ACTIONS immediately (start, terminate, Event Log
   300) but only QUEUE their notifications (`Raise` and `CloseKey`) in memory. After the gate they are delivered:
   gate fine -> `Notify.Raise` / `Notify.CloseKey` through the write-capable `ModeTool` DB (notify needs a working config and DB); gate
   failed -> each queued Raise goes through `Fallback.Send` with the same code and the same cooldown map; each queued CloseKey
   is dropped (flow s11 step 5 last paragraph). Rule 3's Raise is delivered in the same way (it only runs when the gate is fine).

### s6.6 Rule 3 (overdue)
For each enabled target `t` (from the config; cloud, nas):
1. First-upload state (same definition as the runner: `baseline_since:<t>` is set and `!HasGoodSince(t, baseline_since)`) -> skip (dashboard shows progress).
2. (R3 D) Open incident of the target (`OpenIncidents(&t)`, never other targets and never global `system`/`service`) that is of
   kind ACTION and whose class has a repeat cadence (`notify.HasRepeatCadence(class, kind)`) -> skip: that incident is already
   being reminded by the repeat rules, a second overdue mail would be noise. A WARNING incident never suppresses overdue
   (a harmless warning must not hide a backup that stopped running). With the G-15 fix the gap incident closes in fy mode, so overdue is not suppressed later.
3. `last_good` = `LastGoodForTarget(t)` (newest backup row of `t` whose status `IsGood`, `started_at`); none -> `GetTime("installed_at")`.
4. `Overdue`: `now > last_good + Period + MaxHours + OverdueGrace`.
   `Period`: daily 24 h; weekly 7 d; monthly: days of the month of `last_good` (calendar month length); an `every`/cron
   schedule is not in v2. `MaxHours` = config `max_hours` of the target (0/unset -> `DefaultMaxHours` from 03 s8).
5. Overdue -> `Raise(AAM-SYS-03, class stale, key stale:<t>:-:AAM-SYS-03, ACTION)`; repeats `FailureRepeat` by notify.
   Not overdue and an open `stale` incident exists -> nothing here (closed by the runner on any good row of the target).
6. Only enabled targets; a disabled target is never overdue. Weekly audit and reports are not "targets" here.

### s6.7 `Overdue` (pure)
`FirstUpload || OpenIncident` (the R3 D definition above) -> (false, zero). `base = LastGood` or `InstalledAt` when zero; both zero -> (false, zero)
(cannot judge). `dueSince = base + Period + MaxHours + Grace`; `overdue = now.After(dueSince)` (strict, equal is not
overdue). Returns `dueSince` for the mail text.

### s6.8 State file
`LoadState` tolerant. `SaveState` trims `Starts` to entries `> now - 1 h` and `Kills` to `> now - 24 h`, writes
`.tmp` + fsync + rename in `Root\run`. Write failure: logged, never fatal. Future timestamps (clock jumped back) in
`Starts` count as recent (fail toward not restarting forever); in `FallbackSent` a future time counts as just-sent
(suppresses until the clock catches up, bounded: > `2 x FailureRepeat` in the future is treated as unparsable and
dropped).

---

## s7 External commands and system calls

SCM query/start (winsys), `OpenProcess`/`TerminateProcess` (winsys), Event Log write (winsys), file reads, SMTP
(through mail), DPAPI unprotect (through notify). No `sc.exe`, no `taskkill`, no rclone.

---

## s8 Config keys and constants used

Constants: `WatchdogEvery`, `WatchdogBootDelay` (task, setup), `WatchdogMaxRuntime`, `HeartbeatStaleKill`,
`ServiceStartsPerHour`, `StopPendingKill`, `MaintenanceFlagMaxAge`, `OverdueGrace`, `FailureRepeat`, `ServiceName`.
Config keys read: the enabled flag, schedule, `max_hours` of each target (through `config.Load`); nothing else.
PROPOSED-ADD: `HeartbeatMissingRuns` = 2 (consecutive runs without a heartbeat file before kill, s6.4; counter = `State.HeartbeatMissing`), `FallbackMailTimeout` = 15 s (R3 H).

---

## s9 Logging and events

| Event | Level | When | Fields |
|---|---|---|---|
| `watchdog` | INFO | every run end | `rules_run`, `actions`, `elapsed_ms` |
| `watchdog` | INFO | an action | `action` (`skip_maintenance`, `start`, `kill_stop_pending`, `kill_heartbeat`, `restarts_paused`, `fallback_sent`, `fallback_suppressed`, `overdue_raised`), `target`, `code` |
| `watchdog` | WARN | stale flag, missing heartbeat, DB busy, state write failure | `error` |
| `watchdog` | ERROR | SCM error, timeout, panic, no fallback possible | `rule`, `error` |

Event Log 300 (R3: was 3000) (Warning) for: start, kill, restarts paused, fallback mail sent/failed/not possible. No secret in any
field. Log file `watchdog-YYYY-MM-DD.jsonl` (applog, separate from the service log).

---

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| SCM call hangs | `WatchdogMaxRuntime` ends the run; state saved; logged (E2E-133) |
| config invalid | rule 4 fallback SYS-12; rule 3 skipped; rules 1-2 still act |
| DB corrupt and no backup | fallback SYS-11 |
| DB busy | no mail, rule 3 skipped, logged |
| `last_good_alerts.json` missing | Event Log only |
| SMTP down | fallback not recorded as sent; retried next run |
| service not installed (after uninstall) | rules 1-2 skip; task is removed by uninstall; harmless |
| clock jump forward | heartbeat looks stale -> a kill at most; `ClockWrong` not known here; accepted: a kill equals a power cut (F-CRASH) |
| clock jump back | ages negative = fresh; state timestamps handled (s6.8) |
| watchdog killed mid-run | no state written; next run repeats the rule (kill is idempotent; start is guarded by SCM state) |
| two watchdog runs overlap (task takes > 10 min) | Task Scheduler setting "do not start a new instance" (setup, spec 21 `RegisterTask`); additionally state writes are atomic |
| heavy backup running while service is healthy | rule 2 never looks at the lock; heartbeat is written by the tick thread |
| upgrade in progress | rule 0 (flag) |
| uninstall `--keep-data` | flag purpose `uninstall` stops the watchdog until the task is removed |

---

## s11 Security notes

Runs as SYSTEM: reads only; terminates only the process of the named service (pid from SCM, never a name match);
never executes a path from config; `last_good_alerts.json` password is machine-scope DPAPI (SYSTEM can decrypt);
mail body contains no secret. The fallback mails only to the alert recipients stored in `last_good_alerts.json`.
No network listener.

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| writing the heartbeat | `core/sched` (`WriteHeartbeat`) |
| closing `stale` incidents on a good run | `core/runner` |
| restart policy beyond 3/hour, SCM recovery settings | `setup` / `winsys` |
| mail composition and SMTP | `notify`, `mail` |
| starting backups, running rclone, touching backup data | never |
| DB restore / migrate | `store` / `app` |

---

## s13 Tests

Fakes: `fakewin` (SCM states, pid, terminate log, Event Log), `fakestore` or real SQLite in a temp dir, fake clock,
fake `FallbackSender`, real SMTP test server for one end-to-end fallback row.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| WDG-001 | component | rule 0 fresh flag | flag 1 h old, service STOPPED | no SCM call, no state write, exit | M1 |
| WDG-002 | component | rule 0 stale flag | flag 3 h old (> 2 h) | WARN logged; rules run | M1 |
| WDG-003 | component | flag boundary | age = `MaintenanceFlagMaxAge` and -1 s | at the limit: rules run (strict `<`); -1 s: skip | M1 |
| WDG-004 | component | flag unparsable | garbage JSON, mtime 10 min | treated as fresh by mtime | M1 |
| WDG-005 | component | flag created_at in future | clock back | fresh | M1 |
| WDG-006 | component | STOPPED + automatic | state empty | one start, `Starts` has 1, Event Log 300 (R3: was 3000) | M1 |
| WDG-007 | component | STOPPED + manual / disabled | | no start | M1 |
| WDG-008 | component | 4 runs in 50 min STOPPED | fake clock +10 min each, service stays stopped | starts 1-3 made; 4th: no start, one CRITICAL `AAM-SVC-03` | M1 |
| WDG-009 | component | restarts-paused repeat | 5th run same hour; run at +`FailureRepeat` | no second mail; repeat after the cadence | M1 |
| WDG-010 | component | start call fails | `StartService` error | CRITICAL `AAM-SVC-01`; `Starts` still counted | M1 |
| WDG-011 | component | starts trimmed | starts at -61 min, -59 min | after run only the -59 entry (+ new) remain | M1 |
| WDG-012 | component | STOP_PENDING first sighting | | `StopPendingSince = now`, no kill | M1 |
| WDG-013 | component | STOP_PENDING > limit | seen at t0, again at t0+11 min | terminate(pid) once; WARNING `AAM-SVC-02`; Event Log 300 (R3: was 3000); since cleared | M1 |
| WDG-014 | component | STOP_PENDING boundary | exactly `StopPendingKill` / +1 s | no kill / kill | M1 |
| WDG-015 | component | STOP_PENDING then RUNNING | | since cleared | M1 |
| WDG-016 | component | pid 0 | STOP_PENDING long | ERROR logged, no terminate call | M1 |
| WDG-017 | component | heartbeat stale | RUNNING, heartbeat 31 min | terminate; WARNING `AAM-SVC-04`; `Kills` has 1 | M1 |
| WDG-018 | component | heartbeat boundary | 30 min exactly / 30 min + 1 s | no kill / kill | M1 |
| WDG-019 | component | stale heartbeat, lock held by a running job | `backup.lock` held | still killed (OD4) | M1 |
| WDG-020 | component | heartbeat fresh closes incident | open `service` incident, heartbeat 1 min | `CloseKey` service_ok; RESOLVED when mailed | M1 |
| WDG-021 | component | heartbeat unparsable | bad JSON, mtime 40 min | falls back to mtime -> kill | M1 |
| WDG-022 | component | heartbeat missing | no file, service RUNNING | run 1: WARN, `heartbeat_missing`=1, no kill; run 2: counter 2 -> kill + SVC-04; file reappears: counter reset to 0 (R3 H) | M1 |
| WDG-055 | component | fallback mail bounded (R3 H) | SMTP sink stalls; two queued codes | each mail ends within `FallbackMailTimeout` (Attempts 1, no backoff); whole run < `WatchdogMaxRuntime`; mail skipped when remaining < timeout | M1 |
| WDG-056 | component | incident writes through ModeTool (R3 H) | config + DB fine; stale heartbeat | `Raise(SVC-04)` row appears in `incidents`/`notifications` of the same DB file the service uses; the open does not migrate/restore | M1 |
| WDG-057 | component | queued close dropped when gate fails (R3 H) | fresh heartbeat + open `service` incident, config invalid | no `CloseKey`; no DB write; SYS-12 fallback sent | M1 |
| WDG-058 | component | WARNING never suppresses overdue (R3 D) | open WARNING incident (cloud) + overdue; then open ACTION `run_failed`; then open ACTION `final` | raised; skipped; raised (final never repeats) | M1 |
| WDG-023 | component | START_PENDING | state START_PENDING, heartbeat old | no kill | M1 |
| WDG-024 | component | clock back | heartbeat `at` in future | fresh, no kill | M1 |
| WDG-025 | component | not installed | `ServiceInfo` not found | rules 1-2 skipped, rule 4/3 still evaluated | M1 |
| WDG-026 | component | SCM error | ServiceInfo error | ERROR + Event Log; no panic; later rules run | M1 |
| WDG-027 | component | config invalid fallback | unknown key in config.toml | one CRITICAL `AAM-SYS-12` via last_good; rule 3 skipped | M1 |
| WDG-028 | component | fallback cooldown | runs at +0, +12 h less 10 min, +12 h | mail, suppressed, mail | M1 |
| WDG-029 | component | config missing | no config.toml | SYS-12 text "missing" | M1 |
| WDG-030 | component | DB corrupt, no backup | | CRITICAL `AAM-SYS-11` | M1 |
| WDG-031 | component | DB min_reader_version newer | | SYS-11 | M1 |
| WDG-032 | component | DB busy | lock held beyond busy timeout | WARN; no mail; rule 3 skipped | M1 |
| WDG-033 | component | both config invalid and DB bad | | only SYS-12 | M1 |
| WDG-034 | component | last_good missing | | Event Log only; no mail; no crash | M1 |
| WDG-035 | component | SMTP down | fallback send fails | `FallbackSent` unchanged; retried next run | M1 |
| WDG-036 | component | fallback entry cleared | config valid again | `FallbackSent` emptied; next problem mails at once | M1 |
| WDG-037 | component | queued notification delivery | rules 1-2 raise SVC-04 while config invalid | sent through fallback, same cooldown map | M1 |
| WDG-038 | unit | Overdue basic | daily, last good 31 h ago, max 6 h, grace 2 h | not overdue (31 < 32); at 33 h: overdue | M1 |
| WDG-039 | unit | Overdue boundary | now = dueSince / +1 ns | false / true | M1 |
| WDG-040 | unit | Overdue first upload / open incident | flags | false | M1 |
| WDG-041 | unit | Overdue no good row | `InstalledAt` used; both zero | by installed_at; false | M1 |
| WDG-042 | unit | Overdue periods | weekly 7 d, monthly Feb (28) / Mar (31) | limits per month length | M1 |
| WDG-043 | component | rule 3 raise | cloud daily overdue | one ACTION `AAM-SYS-03`; second run: repeat only after `FailureRepeat`; good row -> RESOLVED | M1 |
| WDG-044 | component | rule 3 skips | first-upload target; target with an open ACTION incident that repeats; disabled target | none raised | M1 |
| WDG-045 | component | rule 3 uses IsGood | newest row PARTIAL, older SUCCESS | `last_good` = the good one | M1 |
| WDG-046 | component | open incident of other target | nas incident, cloud overdue | cloud still raised | M1 |
| WDG-047 | component | runtime bound | SCM call blocks forever | returns within `WatchdogMaxRuntime`; state saved; ERROR logged | M1 |
| WDG-048 | component | panic in a rule | fake panics in rule 2 | logged; rule 4 and 3 still run | M1 |
| WDG-049 | unit | state round trip | all fields | equal after save/load; atomic temp file gone | M1 |
| WDG-050 | unit | state missing / garbage | | empty state; error text returned | M1 |
| WDG-051 | unit | state clock-forward entries | future `FallbackSent` (> 2 x repeat) | dropped | M1 |
| WDG-052 | component | state write fails | read-only dir | logged, run completes | M1 |
| WDG-053 | component | no secret in log / Event Log | fallback with password | log text has no password | M1 |
| WDG-054 | component | exit always 0 | every error row above | `Run` never returns error / panics (cli returns 0) | M1 |
| INT-WDG-001 | integration (VM) | real task run | `schtasks /run` with service stopped | service started, Event Log 300 (R3: was 3000) | M1 |
| INT-WDG-002 | integration (VM) | terminate real service | hung service (test hook) | process gone, rclone child gone (Job Object) | M1 |
| INT-WDG-003 | integration (VM) | DPAPI as SYSTEM | `last_good_alerts.json` written by `.\AamBackupSvc` | decrypted by SYSTEM task | M1 |
| INT-WDG-004 | integration (VM) | Task Scheduler no overlap | slow run | second instance not started | M1 |

---

## s14 Mutation-check targets

1. Rule 0 flag age `<` vs `<=`; stale flag must not stop rules (WDG-003).
2. `len(recent) >= ServiceStartsPerHour` vs `>`; trimming window 1 h (WDG-008, WDG-011).
3. STOP_PENDING since stored once and cleared on any other state (WDG-012, WDG-015).
4. Heartbeat `>` vs `>=` and ignoring the lock (WDG-018, WDG-019).
5. Fallback cooldown per code and SYS-12 before SYS-11 (WDG-028, WDG-033).
6. Rule 3 skips: first-upload and open incident; only enabled targets (WDG-044).
7. `Overdue` strict `After`; grace and max_hours both added (WDG-038/039).
8. DB busy not treated as unusable (WDG-032).

---

## s15 UNVERIFIED items and open questions

| Item | Spike / test |
|---|---|
| a Task Scheduler task as SYSTEM can decrypt a machine-scope DPAPI blob written by `.\AamBackupSvc` | INT-WDG-003 (M1) |
| `TerminateProcess` on a service process in STOP_PENDING needs `PROCESS_TERMINATE`; SYSTEM has it | INT-WDG-002 |
| SCM `ServiceInfo` start type reports "Automatic (Delayed Start)" as automatic | INT-WIN-002 |
| a killed service restarts by SCM recovery (1/5/15 min) after a kill: both SCM recovery and watchdog rule 1 may start it; the starts counter only counts watchdog starts | INT-WDG-001/INT-APP-002 |

PROPOSED-ADD catalogue gaps (not in 03 / 01 yet):
- 03 s10.6: field `stop_pending_since` in `watchdog_state.json` (rule 1 needs it; the flow says "kept in state").
- (R3: `paths.WatchdogState()` now exists in 28; store helpers are `LastGoodForTarget` / `OpenIncidents`; winsys `QueryService` + `TerminateProcess` exist in 21.)
- Constant `HeartbeatMissingRuns` = 2 (missing heartbeat file does not kill on first sighting); state field `heartbeat_missing`.
- Constants `WatchdogKillsKept` = 24 h (trim of `kills`); `FallbackMailTimeout` = 15 s.
- Task Scheduler setting "do not start a new instance if already running" and task time limit 5 min (spec 21 `RegisterTask`).

Open questions (for Opus):
- Q1: a hung `START_PENDING` (service stuck in startup, not waiting for a foreground lock) is never killed by rules 1-2.
  Add `StartPendingKill` (PROPOSED, 10 min) or leave to SCM (26 s15 only says "should not treat a long START_PENDING with
  a fresh heartbeat as hung")?
- Q2 (R3 H, DECIDED): rules 1-2 act at once but queue their notifications; s6.5 step 7 delivers them after the gate (closes only when the gate is fine).
