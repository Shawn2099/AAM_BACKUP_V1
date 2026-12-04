# Production review 4: service lifecycle, dashboard, mail, setup (2026-12-04)

Repo `aam_rclone_go`, branch `aam-rclone-go` at 1c90943, Go module `v2/`. Read-only review; no repo file was changed. Throwaway tests ran in a copy under the scratchpad (`...\scratchpad\review4\`).

Scope covered: `internal/app`, `cli`, `setup`, `installer/aam.iss`, `watchdog` (skimmed), `web`, `notify`, `report`, `restore`, `doctor` and `support` (skimmed for leaks).

Marks: CONFIRMED means the code path was traced from a real caller (or a test ran); PLAUSIBLE means the mechanism is clear but needs a live box or an unusual timing. Items already in `docs/STATUS.md` section 3 are tagged "known" with their ID; I re-checked each against the code at this commit.

No CRITICAL finding. The service lifecycle, auth, CSRF, restore and report code are in good shape. The weak spots are the upgrade/rollback path, settings that are saved but not applied, and a few mail edge cases.

## HIGH

### R4-1 Failed upgrade leaves the service stopped, the new binaries in place, and the watchdog silent for 2 hours (known: I2, now with the watchdog interplay)
- File: `v2/internal/setup/upgrade.go:266-292` (steps 7 and 8), flag written at `:165`.
- Wrong: after the swap, any failure in `ApplyRootACL`, `RegisterEventSource`, `EnsureFirewall`, `EnsureService`, `EnsureWatchdogTask` or `StartService` calls `fail(...)` and returns. Only the copy steps (`:236-262`) call `restorePrev`. The service was stopped at `:200` and is never started; the old binary is not put back; `maintenance.flag` (purpose upgrade) is left behind.
- Scenario: upgrade on a server where `netsh` is slow or blocked (firewall step fails). Service stays Stopped. The watchdog treats a fresh `maintenance.flag` as maintenance (`watchdog/decide.go:260`, `sched.MaintenanceFlagMaxAge = 2h`), so it neither starts the service nor mails for up to 2 hours; the Inno report page shows exit 1 but nobody is watching a silent `/VERYSILENT` upgrade. A missed night follows.
- Status: CONFIRMED by reading (no test hits step 7 failure with a stopped service).
- Minimal fix: in `Upgrade`, make every `fail` after the stop (steps 5-8) go through one `abort` helper that runs `restorePrev` (rename `.prev` back, start service) or, for failures after the copy where the new binary is intact, only starts the service. Remove `maintenance.flag` on every failure path.
- Test: `setup` fake `WinOps` whose `InstallService`/`RegisterTask`/`StartService` returns an error; assert `StartService` was called afterwards (or `.prev` restored) and the flag file is gone.

### R4-2 Upgrade and rollback abort when the service is already stopped (known: I3)
- File: `v2/internal/winsys/service_windows.go:232` (`s.Control(svc.Stop)` returns the error), used by `setup/upgrade.go:200` and `setup/rollback.go:56`.
- Wrong: `ControlService(STOP)` on a stopped service returns ERROR_SERVICE_NOT_ACTIVE (1062); `StopService` returns it, `Upgrade` and `Rollback` call `fail("stop_service")`. The same for stop-pending (1061). Uninstall continues best effort, so only upgrade and rollback are blocked.
- Scenario: the service crashed three times and SCM gave up (P94: recovery stops after the third restart), the operator installs the fixed build or runs `aam rollback`: both refuse at the stop step. The path used to recover from a bad release does not work in the state that needs it. Worse, `Upgrade` has already written `maintenance.flag` (R4-1).
- Status: CONFIRMED by code; Win32 semantics known, not exercised against a live SCM.
- Minimal fix: in `winsys.StopService`, treat `windows.ERROR_SERVICE_NOT_ACTIVE` as success; when the state is Stop pending, skip `Control` and only poll.
- Test: windows-only test with a throwaway service, or a unit test of an `isNotActive(err)` helper; plus a `setup` test where fake `StopService` returns `winsys.ErrNotActive` and the upgrade proceeds.

### R4-3 Destination settings (bucket, prefix, NAS path/user/WOL/shutdown/retention) are saved but do not reach the next run (known: R7)
- Files: `v2/internal/app/app.go:140-146` (cloud target built once from `cfg.Cloud.Bucket/Prefix`), `v2/internal/app/nas_wiring.go:51-57` (NAS target built once), `v2/internal/web/h_settings.go:540-557` (save, `SetConfig`, redirect "Settings saved.").
- Wrong: only `dashboard.listen` carries the Restart flag. `Config()` is live, but `a.Targets` is fixed at compose time. After a save the page says "Settings saved." and the config file has the new bucket, while the running service keeps backing up to the old one until the next restart. `aam doctor` (a new process) reads the new bucket, so it disagrees with the service.
- Scenario: owner corrects a mistyped bucket on the dashboard at 15:00. Night run goes to the old bucket. Monitoring shows green. A restart weeks later switches bucket silently and the first-upload logic starts over against the new one.
- Status: CONFIRMED (grep: only `compose` reads `Cloud.Bucket`/`NAS.Path`/`NAS.WOL`).
- Minimal fix (no new behaviour): mark these keys `Restart: true` in `settingGroupTable` so the page says a restart is needed (notice `restart_needed`, restart button exists). Better: build the targets from `a.Config()` at use.
- Test: web test that saves `cloud.bucket` and expects the restart-needed redirect; app test that changes config and checks `Targets["cloud"].Root()`.

## MEDIUM

### R4-4 Dashboard port change leaves the firewall rule on the old port
- File: `v2/internal/setup/firewall.go:31` (only `install.go:255` and `upgrade.go:276` call `EnsureFirewall`); `web/h_settings.go:264` hint says only "needs a dashboard restart".
- Scenario: admin changes `dashboard.listen` from `:8443` to `:9443`, restarts. The service listens on 9443, the local-subnet rule still opens 8443. The dashboard works on the server itself but not from the office PCs. Fixing it needs `aam install --answers` or an upgrade; no message says so.
- Status: CONFIRMED by grep of callers.
- Fix: call `EnsureFirewall` from the service start (step 8) with the live listen address, or have the settings hint say to run the installer. Test: app test that starts with a changed listen and a fake `WinOps`; assert the rule port.

### R4-5 Re-running upgrade replaces the good `.prev` with the already-new binary
- File: `v2/internal/setup/upgrade.go:211-218` (`os.Remove(aamPrev)` then rename current to `.prev`), same for rclone at `:222-224`.
- Scenario: an upgrade fails at step 7 or 8 (R4-1). The operator runs setup again. Current `aam.exe` is the new, broken build; it becomes `aam.exe.prev`; the real previous version is deleted. `aam rollback` now "rolls back" to the broken build.
- Status: CONFIRMED by reading.
- Fix: do not overwrite an existing `.prev` when the current binary has the same hash/version as the staged one (or when `.prev` exists and the swap is a repeat). Test: run `Upgrade` twice with the same staged files; assert `.prev` still equals the original bytes.

### R4-6 A RESOLVED mail that fails to send is lost for good
- File: `v2/internal/notify/notify.go:951-958` (`closeIncident`), `:1040-1090` (`Flush` iterates `OpenIncidents` only).
- Scenario: a cloud fault was mailed; the next night is good while Gmail is briefly refusing (or the stored password is unreadable). The incident is closed first (`CloseOpenIncident`), then the RESOLVED send fails and `ignoreNotSent` drops it. The row is closed, so `Flush` never revisits it. The firm keeps the "ACTION" mail and never gets the all-clear (P164 promises one when resolved).
- Status: CONFIRMED by trace (A2/A4-style gap; not listed in STATUS).
- Fix (no new behaviour): in `Flush`, also send RESOLVED for closed incidents with `FirstMailedAt != nil` and no RESOLVED notification row yet (`LastNotificationFor` kind), with the same 30-minute resend rule. Test: notify test with `Send` failing once on close, then succeeding; assert exactly one RESOLVED goes out after the next `Flush`.

### R4-7 One slow SMTP server blocks every raise and the light worker for minutes
- File: `v2/internal/notify/notify.go:557` and `:1107` (`sendMu` held across `sendIncident` and the whole `Flush`); `mail/mail.go:11-17` (60 s per attempt, 3 attempts, 30 s and 2 min backoff, about 5.5 min per mail); `core/runner/runner.go:232` (`Flush` runs inline in the light worker loop).
- Scenario: SMTP host black-holes packets (no refusal). Each pending incident costs up to 5.5 min while `sendMu` is held; the heavy worker's `OnRunEnd` raise for the next finished run waits behind it, and the light worker (reports, maintenance rows) does not run until `Flush` returns. Nothing is lost, but run-end alerts and reports are delayed by minutes per incident; a stop request has to wait for ctx cancel.
- Status: PLAUSIBLE (mechanism clear; not run against a black-holed host).
- Fix: do the SMTP send outside `sendMu` (claim is already in the database via `ClaimIncidentSend`), or cap `Flush` to one attempt per tick. Test: `Send` that blocks 2 s; assert a second `Raise` on another key completes in under 1 s.

### R4-8 Installer re-run with new answers does not reach the running service
- File: `v2/internal/setup/install.go:268-283` (step 6 starts the service only if not running); `config.Save` at `:214`.
- Scenario: RUNBOOK tells the owner to fix a wrong bucket with `aam install --answers <file>`. The config file and secrets change, the running service keeps the old config and old targets (R4-3). The report says "start_service: unchanged".
- Status: CONFIRMED by reading.
- Fix: restart the service when the config diff is non-empty and no backup is running (or say "restart needed" in the report). Test: install re-run test with a changed bucket and a running fake service; assert stop/start or the report line.

### R4-9 After an SMTP password change the watchdog's fallback mail still holds the old one (known: A5)
- File: `v2/internal/web/h_secrets.go:98-125` (no `WriteLastGood`), `notify/lastgood.go:35` (only written at start and `SetConfig`).
- Scenario: the Gmail app password is replaced on the dashboard. The service mails fine. When the database or settings cannot be opened, the watchdog's direct mail uses `last_good_alerts.json` with the old (revoked) password and fails exactly when it is needed.
- Status: CONFIRMED. Fix: the secret handler calls a `ServerDeps` callback that runs `WriteLastGood` after a successful SMTP save (same for `aam set-secret`). Test: save secret through the handler, read `last_good_alerts.json`, decrypt, compare.

### R4-10 Every dashboard "Restart" (and every listen change) uses one of the three SCM recovery restarts
- File: `v2/internal/app/lifecycle.go:305-306` (exit code 9 is returned as a service-specific, non-zero exit), `setup/service.go:12-27` (recovery on non-crash failures on, restart after 1, 5, 15 minutes, then none, 24 h reset).
- Scenario: the restart button and the post-listen-change restart stop the service with exit 9. SCM counts it as a failure, restarts after 1 minute (the page says "about 2 minutes", consistent), and uses up a recovery slot. Four restarts in a day (or two restarts plus two real crashes) leave the service stopped until the watchdog starts it (once per 24 h, P102).
- Status: CONFIRMED by code; not run on SCM.
- Fix: for a planned restart report exit 0 and let `RequestRestart` start a new process another way, or document that restarts are limited to three a day. Test: lifecycle test asserting the exit code for `restartCh` (currently 9).

## LOW

### R4-11 Settings save has no in-process lock; two saves lose one update
- File: `v2/internal/web/h_settings.go:381-551`; `config/save.go:110` uses the fixed `config.toml.tmp` name.
- Scenario: two admin tabs, or a double click, post at once. Both diff against the same `cfg`, both write `config.toml.tmp`; the second can fail the round trip or overwrite the first's keys. PLAUSIBLE (single admin, small window). Fix: one `sync.Mutex` around read-diff-save-SetConfig. Test: concurrent `POST /settings` with different keys; both keys present afterward.

### R4-12 Logout cannot revoke a session cookie
- File: `v2/internal/web/auth.go:56-119` (stateless HMAC), `login.go:119`.
- A copied cookie stays valid up to 12 hours (admin freshness 30 min) after logout; only a password change or `--rotate-session-key` ends it. Cookie is `HttpOnly`, `Secure`, `SameSite=Lax`. By design (17 s6.4); note only.

### R4-13 Login gate: one global mutex held through the 1 s failure sleep, no limit on queued attempts (related: A11)
- File: `v2/internal/web/login.go:81-90`.
- A LAN client posting bad passwords in parallel keeps the mutex busy; a real login queues behind them until the 60 s write timeout. Each request body up to 1 MiB is read before auth (`server.go limitBody`). PLAUSIBLE; LAN only. Fix: refuse when more than N attempts wait (503). Test: 100 concurrent bad logins, a good login still answers within a few seconds.

### R4-14 Shutdown budget is longer than Windows gives a non-pre-shutdown service
- File: `v2/internal/app/lifecycle.go:301` (budget 15 s on `CmdShutdown`); only `AcceptShutdown` is set, not pre-shutdown.
- Windows 10/Server 2016 kill services about 5 s after shutdown unless pre-shutdown is used. An rclone run in progress at shutdown is killed hard; the row is swept as ABANDONED on the next start (B7 area). PLAUSIBLE; behaviour after kill is already designed for. Note only.

### R4-15 `secrets.Store` mutex is in-process only
- File: `v2/internal/secrets/secrets.go:80,179,231,274`.
- The dashboard (service) and `aam set-secret` (another process) both read, change and rewrite `secrets.dpapi`; two at once can drop one write. Very low probability. Fix: lock file or retry on changed mtime.

### R4-16 In-flight branches (flag only, not reviewed)
- P211 (stale-service removal) and P213 (default `source_mode`) touch `setup/install.go`, `setup/service.go` and `setup/uninstall.go`. Note for the merge: `RemoveService` (`setup/service.go:60`) ignores the stop error and `DeleteService` returns nil for a missing service, so the removal must keep deleting only services whose binary path matches `AAM Backup` (P211) and must still go through R4-2's not-active fix.

## Checked and fine

- HTTP: `recoverPanics` is outermost and re-panics only `ErrAbortHandler` (`web/server.go:213`); body cap 1 MiB for every non-GET before the gate; security headers on error pages too; no HSTS; CSP `default-src 'none'`.
- CSRF: no token, but Go's `CrossOriginProtection` wraps every route, so a cross-site or same-site POST with `Sec-Fetch-Site`/`Origin` is refused (login included); a request with neither header is not a browser. Cookie is `SameSite=Lax`.
- Auth: stateless token, constant-time MAC, password fingerprint binds sessions to the current hashes (password change ends all sessions), 12 h hard age, 30 min admin freshness, future-dated `issued` refused, `next` sanitizer refuses `//`, `\`, `://`, control characters and `/login`. No session fixation possible (nothing server-side; a new cookie is minted on every login). All state-changing routes are `accessAdminFresh`; `POST /logout` is viewer level. GET `/decisions` writes `persistPrevFY` but that is idempotent.
- Passwords: Argon2 via `password`, `CheckNew`, admin and viewer must differ, admin cannot be cleared, passwords never logged or echoed; set-password CLI refuses a password on the command line.
- Settings save: validates a clone with `config.Validate` before touching the live config, risky keys refused while a backup runs (409), `Save` validates again, records the change and writes via tmp + round trip + rename with a `.bak`; live config swapped only after a successful save.
- Secrets: web secret forms never log or echo values; the GCS key is validated and only the client email is shown; no secret reaches templates; support bundle scrubs raw, JSON-escaped and PEM forms, redacts secret-like config and settings keys (hashes included), and lists secrets as set or not set only.
- Reports: throwaway test (`review4\internal\report\zz_r4_test.go`) built HTML, PDF and CSV for empty input, odd fault codes, malformed `DetailJSON`, negative counters, a blank target and a firm name containing formula, HTML and Malayalam text. No panic, no error; CSV formula cells are prefixed with a quote; HTML escapes.
- Report download route: kind and extension allow-listed, period parsed strictly, periods that have not ended answer 404, no file path from the request.
- Restore: destination must be a drive-letter path, empty or new, not inside the source or the NAS share (junctions and mapped drives resolved, fail closed), free space checked, exact word YES, `copy --ignore-existing`, private ACL on created folders, relative paths with `..` and `:` refused.
- Service lifecycle: SCM checkpoints during start and the backup.lock wait, stop requests polled between start steps, ordered stop (sched, runner, web) with a bounded budget, goroutine panic guard that stops the service with code 8 and logs to the Event Log, configuration, reader-version and database failures give distinct exit codes, dashboard failure (certificate, port in use) never stops backups and retries every tick.
- Notify: one incident key per fault (year-folder and clock incidents are single across targets), SUPPRESSED rows instead of repeat mails, claim in the database so the service and watchdog do not both mail, RESOLVED only by the closer, reminders only for critical incidents every 7 days with a 30-minute cooldown after a failed try, dashboard-only codes never mailed, HTML mail via `html/template`.
- Uninstall: `--purge` needs `--yes`, removes the watchdog task before stopping the service, is best effort, and never touches destinations. Inno uninstall runs `--keep-data`.
- Service registration: path is quoted, always Local System, recovery actions set on every install and upgrade.
