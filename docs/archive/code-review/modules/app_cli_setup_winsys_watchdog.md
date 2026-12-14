# Code review: v2 app, cli, setup, winsys, watchdog (+ v2/cmd)

Date: 2026-11-29. Branch: v3-go (worktree docs/code-review). Read-only review; no code changed.
Known open issue F1 (runner.Deps.EnableGuards not set in app.New) is excluded.

## Scope

Packages reviewed in full (all non-test .go files):
- `v2/internal/app` (app.go, lifecycle.go, service.go)
- `v2/internal/cli` (main.go, cmd_run, cmd_status, cmd_install, cmd_uninstall, cmd_watchdog, cmd_set_secret, cmd_mailtest, cmd_version)
- `v2/internal/setup` (install.go, answers.go, account.go, acl.go, firewall.go, service.go, task.go)
- `v2/internal/winsys` (winsys.go, acl.go, parse.go, service_windows.go, task.go, task_windows.go, user_windows.go, eventlog_windows.go, process_windows.go, jobobject_windows.go, systool_windows.go, acl_windows.go)
- `v2/internal/watchdog` (watchdog.go, fallback.go, overdue.go, state.go)
- `v2/cmd/aam/main.go`

Specs read: `docs/v2-lean/plan/02_MODULE_SPECS/26_app.md`, `22_cli.md`, `20_setup.md`, `21_winsys.md` (targeted sections), `18_watchdog.md`, plus `03_DATA_AND_FORMATS.md` s9 (constants) and s10.8 (answers file fields), and `30_installer.md` (wizard field names).

Checks run:
- `go build ./...` (host OS): passes.
- `GOOS=windows go vet` on app, cli, setup, winsys, watchdog, cmd: passes.
- Grep of spec test IDs (APP-, CLI-, SET-, WDG-, WIN-) against `*_test.go`: most rule IDs have no test that names them (see Not reviewed).
- Tests were NOT executed.

Side note: an early build used `-mod=mod`, which rewrote `v2/go.mod`. It was restored with `git checkout -- v2/go.mod`. No other tracked file was touched. `v2/internal/clockcheck/` appeared as untracked during the review; it was not part of the initial status and was not reviewed.

## What matches spec

- app: startup order (chdir, applog, SeBackupPrivilege, config, secrets, store, New, last_good, SYS-10 OneOff, lock wait loop with heartbeat and StartPending checkpoints, flag-purpose sweep, flag delete, Running, Event Log 100). Lifecycle.go:91-230.
- app: exit codes 5 (config), 6 (reader version), 7 (DB open), 8 (panic via guard), 9 constant. Stop budget constants: StopGrace+StopWriteSlack = 30 s; ShutdownStopGrace+ShutdownSlack = 15 s <= 20 s.
- app: stop request handling during startup (pollControlDuringStart, abortStartup) returns Stopped 0 and Event Log 101.
- cli: elevation check for every verb except `version` and `watchdog` (main.go:138), exit 3. `version` runs without elevation. Config invalid -> exit 5 with Event Log 190 (run, mail-test).
- cli: `run` DB reader-version -> exit 6 with Event Log 191 (cmd_run.go).
- setup: answers file zeroed and deleted before parsing (answers.go:57-61, 44); account rights list is the two spec rights plus two deny rights (see A41); EnsureService uses delayed auto start, recovery 1/5/15 min, reset 1 day, FailureActionsOnNonCrash=true (setup/service.go:23-28); watchdog task runs as SYSTEM, IgnoreNew, boot delay 5 min, repetition 10 min (task.go, winsys/task.go); DPAPI machine scope (dpapi_windows.go:29).
- setup: Root ACL grants before inheritance removal (winsys/acl.go:27-31), set after folders exist.
- watchdog: rule 0 returns before any state write (watchdog.go:116-119); start limit 3/h (watchdog.go:146-147); STOP_PENDING since/kill logic and the HeartbeatMissing counter match spec s6.3/s6.4; heartbeat stale kill ignores the lock (OD4); strict rule 1 and 2 boundaries (`>`); SYS-12 checked before SYS-11 in the gate.
- winsys: Job Object with KILL_ON_JOB_CLOSE (jobobject_windows.go:21-39) is created for every rclone child and assigned (rclone/exec.go:215-244).
- winsys: SCM recovery and delayed start are configured with the spec values; CreateService path quoting is handled by x/sys EscapeArg (no finding).

## Findings table

Severity: Important = wrong behaviour that a user or the owner would hit in normal operation or safety-relevant; Moderate = wrong behaviour in an edge case or spec rule not met with a real effect; Minor = deviation with little runtime effect.

| ID | Severity | File:line | Summary | Spec | Confidence |
|---|---|---|---|---|---|
| A1 | Important | cmd/cli: `cli/cmd_watchdog.go:25-29`; `watchdog/watchdog.go:133` | Watchdog is run with no `Win` adapter, so rules 1 and 2 (start stopped service, kill hung service) never run and Event Log 300 is never written | 18 s3, s5, s6.3-6.4 | High |
| A2 | Important | `watchdog/watchdog.go:214-217`; `notify/notify.go:655-656` | Watchdog notifier is built without `Secrets`, so no alert mail is ever sent (rule 3 SYS-03 and SVC-* incidents) | 18 s3.1 (notify), s6.6 | High |
| A3 | Important | `watchdog/watchdog.go:150-155` | Failed `StartService` is only logged: no AAM-SVC-01, not counted toward the hourly limit, retried every run with no alert | 18 s6.3, WDG-010 | High |
| A4 | Important | `cli/cmd_run.go:35-134` (esp. :51, :102, :111) | `run` is still the M0 stub: never takes backup.lock, never enqueues when the service runs, never sweeps; GCS key read from an env var; rclone stop grace 0 | 22 s5, s6.2, CLI-007/009/011 | High |
| A5 | Important | `cli/main.go:131`; `cli/cmd_status.go:13-48` | Dispatch lacks set-password, decide, doctor, restore, rollback, support-bundle, private-dir, `install --upgrade/--from`; `status` prints only schema version (no `--busy`, no `--json`) | 22 s1, s3, s6.1 table, s6.3-6.6 | High |
| A6 | Important | `winsys/user_windows.go:114-120` | `AddAccountRight` is a stub that returns nil. SeServiceLogonRight and SeBackupPrivilege are never granted; the service logon check then fails and the ACL-denied backup privilege is absent | 20 s6.3 step 3, 21 s6.12 (AddAccountRight) | High (stub); Medium (downstream logon error) |
| A7 | Important | `setup/install.go:259-263`; `cli/cmd_uninstall.go:23-30` | `--purge` deletes the whole Root (DB, config, secrets, logs) and deletes the service account by constant name, with no confirmation and no "we created it" check | 20 s6.10 step 5, SET-101..103 | High |
| A8 | Important | `winsys/acl.go:48` | Source-parent ACE is `(CI)AD`, which inherits into every subfolder; spec requires this folder only, no inheritance flags | 20 s6.4 step 3 (F34), SET-022 | High |
| A9 | Important | `setup/firewall.go:14-17,26,35-36`; `winsys/winsys.go:20`; `winsys/acl.go:90-101` | Firewall rule name is a constant (not per port). After a listen-port change the old rule is kept and the new port is never allowed; `profile=any` also missing | 20 s6.5 item 2, SET-042; 21 (FirewallAddArgv, profile=any) | High |
| A10 | Important | `setup/account.go:10-30`; `setup/install.go:143-147` | A given `service_account` is not verified and not left alone: the code calls CreateLocalUser/SetLocalPassword with a fresh random password on that account | 20 s6.3 step 2, SET-014 | High |
| A11 | Important | `setup/answers.go:16-52`; `setup/install.go` (no admin_hash write) | Answers schema does not match the wizard/spec (`cloud_bucket` vs `bucket`; no gcs_key_path, gmail_*, admin_password, nas_*); lenient JSON; admin password never stored, so no `admin_hash` | 20 s6.1 step 3, SET-030; 03 s10.8 (line 745-746); 30 pages 3-7 | High |
| A12 | Important | `setup/install.go:105-241` | Install never runs the NAS/GCS probes, first-upload enqueue, or doctor; it returns Exit 0 without checking that cloud auth works. Upgrade and rollback do not exist | 20 s5 steps 5 and 8, s6.5-6.9, s6.7, s6.11, SET-060..118 | High |
| A13 | Important | `app/lifecycle.go:255-256` (no web); `app/app.go:197-206`; `app/app.go:165` | Dashboard, cert (EnsureCert), web Serve and web Shutdown are not wired at all; RequestRestart has no caller (so exit 9 is unreachable); NewForeground is unused; the NAS target is never built; no web/nas/doctor/restore/support/report package exists in the tree | 26 s6.2 step 8, s6.7 step 4, s6.8, s3.1, APP-017/018 | High |
| A14 | Moderate | `app/lifecycle.go:153,209,292-320` | Stop: DB close and lock release are deferred until after `Stopped` is reported; on budget expiry the DB is closed while runner/sched goroutines may still write | 26 s6.7 steps 4-5 | Medium |
| A15 | Moderate | `app/lifecycle.go:237-253` | Goroutine guard does not mark RUNNING rows FAILED AAM-SYS-13; it only logs and writes Event Log 102 | 26 s6.5, APP-016 | High |
| A16 | Moderate | `winsys/process_windows.go:79-103` | EnablePrivilege does not detect ERROR_NOT_ALL_ASSIGNED (AdjustTokenPrivileges returns nonzero). Missing SeBackupPrivilege is silent, no WARN | 21 (EnablePrivilege, ERROR_NOT_ALL_ASSIGNED -> ErrPrivilege), WIN-040 | High |
| A17 | Moderate | `winsys/systool_windows.go:25` | RunSystemTool runs bare tool names through PATH lookup, not `%SystemRoot%\System32\<name>.exe` | 21 s (tool resolution, line 336, 587), WIN-006 | High |
| A18 | Moderate | `winsys/service_windows.go:145-149` | ConfigureService writes BinaryPathName unquoted when Args is empty. Bin is `C:\Program Files\AAM`, so every re-run/upgrade writes an unquoted path with spaces | 20 s6.5 item 3 (quoted path), 03 s10.1 Bin | High |
| A19 | Moderate | `watchdog/watchdog.go:110-195` | SCM calls (QueryService, StartService, TerminateProcess) are not bounded by WatchdogMaxRuntime and no per-rule recover exists; a hung SCM call keeps the run until Task Scheduler kills it, with no state save | 18 s6.1 steps 1-2, WDG-047/048 | High |
| A20 | Moderate | `watchdog/watchdog.go:205-210` | Any OpenDB error sends a CRITICAL SYS-11 mail, including a transient SQLITE_BUSY | 18 s6.5 step 2, WDG-032, mutation target 8 | High |
| A21 | Moderate | `watchdog/watchdog.go:198-203` | When the config gate fails, queued SVC raises (e.g. SVC-04 after a kill) are dropped instead of going through the fallback mail | 18 s6.5 step 7, WDG-037 | High |
| A22 | Moderate | `watchdog/watchdog.go:233-262` | Overdue uses a fixed 24 h period for every target (weekly/monthly schedules false-alarm) and has no first-upload skip | 18 s6.6 steps 1, 4 | High |
| A23 | Moderate | `setup/install.go:167-170`; `config/save.go:31` | First-install config is saved without validation (config.Save does not call Validate); an invalid schedule is written and the service then exits 5 | 20 s6.1 step 5, s6.4 step 6, SET-035 | High |
| A24 | Moderate | `setup/answers.go:44-46,57-61` | A read-only answers file makes shred fail, which aborts the install (exit 1). Spec says WARN and continue | 20 s6.1 step 2, SET-005 | High |
| A25 | Moderate | `setup/install.go:230-238` | If QueryService errors, start_service is reported "unchanged" and exit is 0; the service is never started | 20 s6.6 step 1 | High |
| A26 | Moderate | `setup/install.go:253-257`; `cli/cmd_uninstall.go` | Uninstall discards every step error and always exits 0 with "windows_objects: done" | 20 s6.10 step 7, SET-106 | High |
| A27 | Moderate | `setup/install.go:253-255` | Uninstall deletes the service before the watchdog task and writes no maintenance.flag, so a watchdog run can act on a service mid-removal | 20 s6.10 steps 2-3, SET-100, mutation target 7 | Medium |
| A28 | Moderate | `winsys/task_windows.go:68-76`; `setup/firewall.go:35-36` | QueryFirewall matches the English text "Enabled: Yes". On localized Windows it is never true, so each install adds another rule (netsh allows duplicate names) | 21 INT-WIN-011, 20 s6.5 item 2 | Medium |
| A29 | Moderate | `cli/cmd_mailtest.go:41-48`; `notify/banner.go:40,73` | mail-test builds the notifier with no DB, so a SENT never clears mail_banner; the 535 hint is also missing | 22 s6.7 steps 2-3, CLI-034/035 | High |
| A30 | Minor | `watchdog/watchdog.go:53,58` | OverdueGrace is 4 h (spec 2 h) and FailureRepeat is 24 h (spec 12 h) | 03 s9 table lines 622, 631; WDG-028 | High |
| A31 | Minor | `watchdog/overdue.go:34` | Overdue uses `!now.Before(dueSince)`, so equality is overdue. Spec says strict "equal is not overdue" | 18 s6.7, WDG-039 | High |
| A32 | Minor | `watchdog/watchdog.go:162` | STOP_PENDING with Pid 0 is silently ignored; spec requires ERROR log | 18 s6.3, WDG-016 | High |
| A33 | Minor | `cli/cmd_run.go:119` | Foreground BootID = `buildinfo.TS(now)`, not winsys.BootID (RFC 3339) | 21 s (BootID, SameBoot MUST) | Medium |
| A34 | Minor | `cli/cmd_version.go:19` | Output is "(expected rclone X)"; spec says "rclone X (pinned)" | 22 s6.8 | High |
| A35 | Minor | `cli/cmd_set_secret.go:17,21-23,59,67` | No name check at CLI (unknown name gives exit 1, spec exit 2); flag is `--file` (spec `--from-file`); no `--rotate-session-key`; no restart-required message | 22 s6.5, CLI-028/045 | High |
| A36 | Minor | `cli/cmd_uninstall.go:23-25` | `--keep-data --purge` is not refused with exit 2 (purge silently wins) | 20 s6.10 step 1, SET-104 | High |
| A37 | Minor | `cli/cmd_install.go:41` | `--report` is written with a plain WriteFile (not atomic), and the DASHBOARD / AAM-SETUP-NEEDS-NAS-USER marker lines are not produced | 22 s6.1 (install --report) | High |
| A38 | Minor | `setup/install.go:178-181` | Re-run with answers overwrites smtp_password and gcs_key_json, although config is kept | 20 s6.4 step 5 | High |
| A39 | Minor | `setup/install.go:189-202` | db.Write error is discarded, so failed installed_at / baseline writes are reported as success | 20 s6.4 step 5 | High |
| A40 | Minor | `winsys/acl.go:29` | Service identity gets Full control on Root; spec says Modify | 20 s6.4 step 2 | High |
| A41 | Minor | `setup/account.go:31` | Adds SeDenyInteractiveLogonRight and SeDenyRemoteInteractiveLogonRight, which spec forbids ("no other right") | 20 s6.3 step 3, SET-012 | High |
| A42 | Minor | `winsys/parse.go:48-63` | RandomPassword does not guarantee one lower/upper/digit/symbol (spec says guaranteed); about 0.4 % of passwords lack a symbol class | 20 s6.3 step 1, SET-010 | High |
| A43 | Minor | `winsys/task_windows.go:15-29` | RegisterTask rewrites the task every install (no compare of stored XML) | 20 s6.5 item 4, SET-046 | High |
| A44 | Minor | `cli/cmd_status.go:27` | Config-invalid path in status returns 5 without Event Log 190 | 22 s6.1 step 7 | High |

## Details

Each entry: what is wrong, a concrete failure scenario, and the spec basis. Quoted text is from the file at the cited line.

**A1.** `cmd_watchdog.go:25-29` builds `watchdog.Deps{Paths, Now, Log}` with no `Win`. `watchdog.go:133` is `if d.Win != nil {`, so rules 1 and 2 are skipped and every `d.Win.EventLog(300, ...)` is skipped. Scenario: the service stops after a crash; SCM recovery is the only restart path, the watchdog never starts it, and no Event Log 300 entry is written. Spec 18 s3 lists `Win WinOps` as a required dependency and s5 lists rule 1 as the start step. Same for a hung service: no kill.

**A2.** `watchdog.go:216` builds `notify.New(notify.Deps{DB, Config, Paths, Now, Log})` without `Secrets`. `notify.go:655-656`: `if n.d.Secrets == nil { return n.recordSecretsFailure(... "secrets provider not configured") }`. Scenario: overdue backup (rule 3) is detected and an ACTION incident is raised, but no mail is sent; only a failure row is recorded. Spec 18 s3.1 requires notify with the real secrets provider.

**A3.** `watchdog.go:150-155`: on `StartService` error only `d.Log.Error` runs. `Starts` is not appended and no `pendingRaise` is set. Spec 18 s6.3 requires `Raise(AAM-SVC-01)`, Event Log 300, and counting the failed start. Scenario: a service that cannot log on (A6) is retried every 10 minutes forever, with no alert and no limit. WDG-010.

**A4.** `cmd_run.go` only accepts `backup --target cloud` (line 51). It opens the store directly (`ModeService`), never calls `AcquireLock`, never checks service state, and runs `RunM0Pass` (line 111). `rclone.NewTool(..., 0, ...)` (line 102) gives a zero stop grace. The GCS key comes from `AAM_GCS_KEY_FILE` (lines 22-32), not from secrets.dpapi. Scenario: the owner runs `aam run backup --target cloud` while the scheduled service pass is running; both write to the same DB and both drive rclone. Spec 22 s5 and s6.2 say the service path enqueues and the foreground path takes backup.lock and calls `RunForeground`.

**A5.** `main.go:131` lists only `run, status, install, uninstall, watchdog, set-secret, mail-test`; everything else gets "Unknown command". `cmd_status.go` prints only `DB schema version` (line 48). Scenario: the "not set up" dashboard recovery (`aam set-password admin`) and the installer's busy check (`aam status --busy`, 30 s6.6) cannot be run. Spec 22 s1, s6.1 table, s6.3, s6.6.

**A6.** `user_windows.go:114-120`:
`func AddAccountRight(account, right string) error { if !AllowedRight(right) {...}; _ = account; return nil }`, with the comment "best-effort stub for M1". Scenario: a fresh install creates `.\AamBackupSvc` but never gets SeServiceLogonRight. `VerifyLogon` (line 123) uses `LOGON32_LOGON_SERVICE` and fails without that right, so install stops at the account step. If it were skipped, the service would fail to start. SeBackupPrivilege is never granted, so ACL-denied files cannot be backed up (see A16). Spec 21 s6.12: `LsaAddAccountRights`.

**A7.** `install.go:259-263`: `if purge && !keepData { _ = d.Win.DeleteLocalUser(winsys.ServiceAccount); _ = os.RemoveAll(d.Paths.Root) }`. No `--yes`, no typed "DELETE", no check of the setup marker comment, no maintenance.flag. Scenario: `aam uninstall --purge` (one flag) deletes aam.db, config.toml, secrets.dpapi and the logs. Spec 20 s6.10 step 5 requires confirmation and deletion of the account only when we created it. SET-101..103.

**A8.** `winsys/acl.go:48`: `return []string{parent, "/grant", svc + ":(CI)AD"}`. `(CI)` is container inherit, so the ACE propagates to every subfolder of the client's source parent. Spec 20 s6.4 step 3 and F34: "applied to this folder only (no inheritance flags)"; SET-022. Scenario: the service identity can create folders in unrelated client subfolders. The rule was written to change only one folder's ACE.

**A9.** `firewall.go:14-17` returns `winsys.FirewallRule` (constant "AAM Backup Dashboard", winsys.go:20) for the default listen, and `:26` returns the same constant for any port. `EnsureFirewall` (lines 35-36) returns nil when a rule with that name exists and is enabled. Scenario: the owner changes `dashboard.listen` from `:8443` to `:9443`; the reinstall keeps the old rule (8443 allowed) and never adds 9443, so the dashboard is unreachable from the LAN. Spec 20 s6.5 item 2: name `AAM Dashboard (TCP <port>)`, and a same-name rule on another port is replaced; SET-042. `FirewallAddArgv` (acl.go:90-101) also omits `profile=any` that spec 21 (line 396) lists.

**A10.** `install.go:143-147`: if answers give a `service_account`, `EnsureAccount(d.Win, account)` runs. Its body (`account.go:18-30`) calls `UserExists`, then `SetLocalPassword(account, pw)` with a fresh random password. Scenario: an owner points the service at an existing local account, and the installer resets its password to a random value, breaking that account's other uses. For `DOMAIN\user`, `UserExists` strips only `.\` (user_windows.go:45-47) and fails. Spec 20 s6.3 step 2: a given account is only verified with `VerifyLogon`; "Setup never creates or changes a given account."

**A11.** `answers.go:16-52` fields: `cloud_bucket`, `smtp_password`, `gcs_key_json`, `smtp_host`, ... The spec (03 s10.8, lines 745-746; 30 pages 3-7; 20 s6.1 step 3) uses `gcs_key_path`, `bucket`, `prefix`, `nas_*`, `gmail_address`, `gmail_app_password`, `admin_password`, `alerts`. `ReadAnswers` requires `cloud_bucket` (line 52). `json.Unmarshal` is lenient (no DisallowUnknownFields). No `admin_password` is read, and no `admin_hash` is written (SET-030). Scenario: the Inno wizard writes `bucket` and `admin_password`; `aam install` rejects the file with "missing required fields", or if `cloud_bucket` is given, silently drops the bucket and the admin password.

**A12.** `install.go:105-241`: the step list is elevation, answers, account, dirs/ACL, config/secrets/DB, Windows objects, start service. Missing: probes (s6.9), canary, GCS auth probe (s6.9 item 6, SET-115/116), first-upload enqueue and doctor (s6.8), install mutex (SET-051), Upgrade (s6.7) and Rollback (s6.11). `install.go:240` returns Exit 0 unconditionally after start. Scenario: the owner installs with a wrong GCS key; the install reports success and the first backup fails the next night. Spec 20 s6.8 says a failing cloud GCS probe is an install failure (exit 1).

**A13.** `app/app.go:197-206` RequestRestart writes to `restartCh`; no caller exists in the tree (no web package). `lifecycle.go` never calls `web.EnsureCert` or `web.Serve` (spec 26 s6.2 step 8, s6.7 step 4). `NewForeground` (app.go:165) has no caller. The NAS target (spec 26 s6.3 "nas when [nas]") is not constructed; `app.New` builds only the cloud target (app.go:115-123). Packages `nas`, `web`, `doctor`, `restore`, `support`, `report` are not under `v2/internal`. Scenario: the service runs with no dashboard, no restart path (exit 9 unreachable), and no NAS target even when `[nas]` is configured.

**A14.** `lifecycle.go:292-320`: the order is cancel sched/work, wait up to `budget`, log 101, `sendStatus(Stopped)`, return. `defer db.Close()` (line 153) and `defer lk.Release()` (line 209) run after `Stopped` is sent. If the budget expires, the function still returns and closes the DB while runner goroutines may still be writing. Spec 26 s6.7 step 5: "Close store; release the lock ... Event Log 101; ... report Stopped". Scenario: the installer's `StopService` returns Stopped and it starts copying files while the lock is still held for a few ms; or a row write runs against a closed DB after a slow rclone stop.

**A15.** `lifecycle.go:237-253`: the guard logs, writes Event Log 102, signals panicCh, and returns. It does not mark RUNNING rows FAILED AAM-SYS-13 via the runner terminal path. Scenario: the sched goroutine panics mid-run; the row stays RUNNING until the next startup sweep marks it ABANDONED `crash`, and the owner gets no SYS-13 mail. Spec 26 s6.5, APP-016.

**A16.** `process_windows.go:103`: `return windows.AdjustTokenPrivileges(...)`. AdjustTokenPrivileges returns nonzero even when the privilege is not held; the caller must check GetLastError == ERROR_NOT_ALL_ASSIGNED (1300). Scenario: the account lacks SeBackupPrivilege (see A6). `lifecycle.go:103-105` logs nothing beyond a WARN that is never reached, so backups silently skip ACL-denied files. Spec 21 (EnablePrivilege, ERROR_NOT_ALL_ASSIGNED -> ErrPrivilege) and WIN-040.

**A17.** `systool_windows.go:25`: `exec.CommandContext(runCtx, name, args...)` with name `icacls`, `netsh`, `schtasks`, `shutdown`, `eventcreate`. Spec 21 line 336: resolve `%SystemRoot%\System32\<name>.exe` "never PATH"; line 587 ties this to SYSTEM and service-account hijack protection. Scenario: a PATH directory writable by a non-admin is searched before System32 when the installer or a SYSTEM task calls `icacls`/`schtasks`.

**A18.** `service_windows.go:145-149`: `bin := sp.BinaryPath; if len(sp.Args) > 0 { bin = quoted + args }`, then `cur.BinaryPathName = bin`. `setup/service.go` passes no Args, so an existing service gets `C:\Program Files\AAM\aam.exe` unquoted. Spec 20 s6.5 item 3: binary is `"<Bin>\aam.exe" service`. Scenario: re-running the installer (which calls `InstallService` -> `ConfigureService` for an existing service) leaves the unquoted-path condition in place, which is the unquoted-service-path weakness. Exploitability is limited by the C:\ ACL, so Moderate.

**A19.** `watchdog.go:110-111` creates `runCtx` with the 60 s limit, but only the DB, notify and mail calls use it. `QueryService`, `StartService`, `TerminateProcess` (lines 134, 150, 163, 175, 185) are called directly, and rules have no `recover` (spec 18 s6.1 step 2). Scenario: a hung SCM call holds the run until Task Scheduler's 5-min limit kills it; state is not saved; a panic in rule 2 also skips rule 3. WDG-047/048.

**A20.** `watchdog.go:205-210`: `if dbErr != nil { sendFallbackWithCooldown(... SYS11 ...) }`. A busy DB is not distinguished. Scenario: the service is mid-write when the watchdog opens the DB; after busy_timeout the watchdog sends a CRITICAL "database unusable" mail. Spec 18 s6.5 step 2: a busy DB is WARN, no mail, rule 3 skipped; WDG-032; mutation target 8.

**A21.** `watchdog.go:198-203`: when `cfgErr != nil` the function sends SYS-12 and returns. `pendingRaise` (SVC-02/04 from rules 1-2) is never delivered through the fallback. Scenario: a stale heartbeat triggers a kill (SVC-04) while config is invalid; no mail says the service was killed. Spec 18 s6.5 step 7 and WDG-037 (sent through fallback, same cooldown).

**A22.** `watchdog.go:248-255`: `Period: 24 * time.Hour` is fixed. `OverdueTarget.FirstUpload` is never set, so the first-upload skip (spec 18 s6.6 step 1) does not run. Scenario: a weekly-schedule target is overdue every day; a brand-new install alerts before its first upload window ends. Spec 18 s6.6 step 4 (period from schedule), WDG-040/042.

**A23.** `install.go:166-170` calls `config.Save` only. `save.go` has no call to `Validate` (grep). Spec 20 s6.1 step 5: "config.Validate; an error-level problem -> exit 1"; SET-035: "nothing in Root except folders". Scenario: the wizard sends an invalid schedule; config.toml is written, the service starts, and exits 5 (config invalid) with no install error.

**A24.** `answers.go:44` calls `shredAndRemove`, which returns an error from `os.OpenFile(path, os.O_WRONLY, 0)` (line 58) on a read-only file, and `ReadAnswers` returns that error, so `Install` fails with `fail("answers", ...)`. Spec 20 s6.1 step 2 and SET-005: "A failure to zero or delete is a WARN ... it never stops the install."

**A25.** `install.go:230-238`: `if err == nil && svcInfo.State != winsys.StateRunning { start } else { "unchanged" }`. A QueryService error falls into "unchanged" and Exit 0. Spec 20 s6.6 step 1: wait for Running up to ServiceStartWait, else step failed.

**A26.** `install.go:253-257`: `_ = RemoveService(d.Win)`, `_ = RemoveWatchdogTask(d.Win)`, `_ = RemoveFirewall(ctx, d.Win)`, `_ = d.Win.RemoveEventSource(...)`, then `steps = append(..., "windows_objects", "done")`, then return Exit 0. Spec 20 s6.10 step 7: "a failed step -> exit 1 after trying the remaining steps (each failure listed)"; SET-106.

**A27.** `install.go:253-254`: service removal first, then watchdog task. Spec 20 s6.10 steps 2-3 and mutation target 7: write maintenance.flag (uninstall), then delete the task before the service. Scenario: StopService times out after 30 s while rclone runs; DeleteService marks the service for deletion; a watchdog run in that window can see it in STOP_PENDING or RUNNING and terminate it, with no flag to stop the watchdog.

**A28.** `task_windows.go:76`: `Enabled: strings.Contains(res.Stdout, "Enabled:                              Yes")`. `netsh` output is localized. Scenario: on German Windows the check is always false; `EnsureFirewall` runs `netsh add rule` on every install and creates duplicate rules (netsh does not reject a duplicate name, medium confidence). Spec 21 INT-WIN-011: show parse must work on English and, if available, German.

**A29.** `cmd_mailtest.go:41-48` builds `notify.New(notify.Deps{Config, Secrets, Send, Paths, Now, Log})`; there is no DB field. `banner.go:40-42` and `:73-75` return early when `DB == nil`, so `clearBanner` never runs on SENT. The 535 hint is also absent (spec 22 s6.7 step 2 says print "Gmail rejected the app password...").

**A30-A44** are listed in the table; each cites the exact line and spec section.

## Spec-vs-spec conflicts (not counted as findings)

- Watchdog task time limit: 20 s6.5 item 4 says 10 min; 21 WIN-029 and the code say 5 min (`setup/task.go:12`). Code follows 21.
- Secrets reload: 22 s6.5 step 4 says "restart required"; 26 s6.2 step 2 and APP-025 say secrets are read fresh on every use. Code follows 26 (notify reads through Snapshot each time).
- FirewallRule name: 03 s9 defines a constant; 20 s6.5 requires a per-port name. Code uses the constant (see A9).
- Watchdog constants: 18 s8 lists WatchdogKillsKept as PROPOSED; not an issue here.

## Not reviewed

- `v2/internal/rclone/exec.go` beyond the job-object create/assign lines (215-244); process-kill path inside rclone not reviewed.
- Internals of `store`, `notify` (beyond the lines cited), `sched` (heartbeat.go, tick.go), `config` (Load, Validate, defaults), `paths`, `applog`, `secrets` (Snapshot, NormalizeSMTPPassword), `mail`.
- `v2/internal/winsys/dpapi_windows.go`, `fakes_other.go`, and all `*_test.go` (test IDs were grepped, not read).
- `v2/internal/clockcheck/` (appeared untracked during the review).
- Test execution: no `go test` run.
- Spec sections not read in full: 21_winsys (only targeted sections), 30_installer (only the page fields), 03 (only s9 and s10.8 lines).
- Packages the spec requires but that are absent from the tree (web, nas, doctor, restore, support, report, password, core/audit, core/maint); their absence is reported as A13 only.
- F1 (runner.Deps.EnableGuards) excluded as instructed.
