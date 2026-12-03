# Review: watchdog rewrite (94dcdf4) and phase A (8f7cf73)

Date: 2026-12-03. Reviewer: independent agent. Read-only: the only file changed is this report.

Build and tests, run in `v2` on this PC:

- `go build ./...`: OK
- `go vet ./...`: OK
- `go test ./internal/watchdog/ ./internal/store/ ./internal/core/... ./internal/rclone/ ./internal/notify/`: all OK. The results came from the cache, which is valid for the current source. `core/target` has no tests.

How sure each finding is:

- **read** means I followed the code path end to end.
- **suspected** means the code path is clear, but whether it happens depends on Windows or Task Scheduler timing that I could not run here (Proof 15).

## Findings

| # | Severity | Where | Short | Sure |
|---|---|---|---|---|
| A | Wrong action on a machine (kills a healthy service in the middle of a backup) | `watchdog/decide.go:212-213` | Two stale readings in a row kill the service, but the readings have no minimum gap. Two passes seconds apart both see the old heartbeat. | read (path); suspected (timing) |
| B | Missed or duplicate alert (false "missed" alert, often every morning) | `store/watchdog_reads.go:19`, `watchdog/decide.go:341-363` | A destination whose run is QUEUED behind another heavy job at 07:00 is reported missed | read |
| C | Missed or duplicate alert (the same alert mailed twice) | `notify/notify.go:511-645` together with `runner/runner.go:209` and `notify.go:1023-1035` | The watchdog's Raise and the running service's Flush can both send the same new incident. There is no claim step (A3). | read (race window of a few seconds) |
| D | Missed or duplicate alert (watchdog alerts never mailed) | `notify/notify.go:686-689, 907-914`; `watchdog/watchdog.go:444-451` | A secrets failure or SMTP failure inside notify returns nil, so the direct fallback is never tried. Kill mails sent with OneOff are never retried. | read |
| E | Wrong action on a machine (a second start within 24 h) | `watchdog/state.go:62-69`, `watchdog/watchdog.go:162-172` | Any read error, not only a parse error, wipes the state file. LastStart is lost, and a second start can follow 10 minutes later. | read (path); suspected (cause, e.g. an antivirus lock) |
| F | Wrong action on a machine | `watchdog/watchdog.go:176-180` | A maintenance flag that exists but cannot be read is treated as absent. The watchdog may then start the service during an upgrade, or kill it while it is stopping. | read |
| G | Missed alert (requirement gap) | `notify/compose.go:38`, `watchdog/fallback.go:39` | P94 and ARCHITECTURE s14 say watchdog mail also goes "to us". No vendor or support recipient exists anywhere in the code. | read |
| H | Wrong action on a machine (low) | `watchdog/decide.go:168-183` | The watchdog uses its one start while Windows recovery is still waiting (1, 5 or 15 min), and also at boot before the delayed auto-start. The order P102 describes is broken. Later in the day this gives a false "stopped again" alert, followed by a RESOLVED mail. | read (path); suspected (timing) |
| I | Wrong action on a machine (low) | `watchdog/decide.go:206-237` | A heartbeat that cannot be written (C: full, permissions) looks the same as a frozen service. The service is killed every 20 min or more and a WARNING mail goes out with each kill. | read |
| J | Missed or duplicate alert (low) | `watchdog/watchdog.go:99`, `store/db.go:190-194` | The watchdog opens the database in tool mode. Between the exe swap and the service's migration it gets ErrNotMigrated, and a critical "database unreadable" mail goes out directly. 002 is the first real migration. | read (path); suspected (timing) |
| K | Missed or duplicate alert (low) | `watchdog/decide.go:277-282` | With an unwritable state file, direct mail is allowed only from 07:00 to 07:10 IST. A 10-minute task period gives 0, 1 or 2 mails a day, depending on where the pass lands. | read |
| L | Wrong but harmless (low) | `watchdog/decide.go:124-129` | A heartbeat dated in the future is always fresh, with no limit. After a clock step back of N hours, a frozen service goes unnoticed for N hours. | read |
| M | Missed or duplicate alert (low) | migration 002 together with `runner/firstupload.go:23` | COPY_ONLY rows become PARTIAL, which is not good. A target whose only good rows since `baseline_since` were COPY_ONLY goes back into first-upload state: failure mails go quiet again, and a second "first upload done" mail follows. | suspected (rare data) |
| N | Cleanup | `watchdog/decide.go:322-324` | The watchdog reads the literal `"first_upload"`; it should use a shared constant. A run still waiting in START_PENDING is never handled. | read |

## Details

### A. A healthy service can be killed by two quick passes

`chained` (`decide.go:212`) requires the same PID and a previous stale reading at most 25 minutes old. It sets no lower bound. The heartbeat is written by the scheduler tick every 60 s (`sched/tick.go:119`).

Failing situation:

1. A laptop or desktop resumes from sleep at 10:09:30.
2. Task Scheduler runs the missed pass at once (`StartWhenAvailable=true`, `winsys/task.go:42`). It reads the heartbeat from before the sleep, which is hours old. Stale reading 1 is recorded for PID 1234.
3. The 10:10:00 repetition runs 30 s later. The first tick after resume has not yet written a new heartbeat, or its first database call is slow after resume. Stale reading 2, same PID, gap 30 s, so the chain holds.
4. The second pass calls `TerminateProcess` on a healthy service. Any rclone run is killed, and a WARNING mail is sent.

Other ways to get two passes close together:

- someone runs `aam watchdog` by hand;
- the boot trigger fires next to an aligned repetition;
- a forward clock correction makes a 1-minute-old heartbeat look 30+ minutes old, and a second pass follows within a minute.

The design reason for "two checks" (ARCHITECTURE s14: "Two checks, so a clock correction alone does not trigger it") assumes the checks are about 10 minutes apart. The code does not enforce that.

Fix:

- Chain only when `now - LastStaleAt >= 5 min`. A reading sooner than that should neither count nor reset.
- Store the heartbeat `at` of the first stale reading, and kill only if the second reading has the same value (the heartbeat did not move).

### B. False "missed" when a run is waiting in the queue

`BackupRowsSince` returns rows with `started_at >= due` or `status = RUNNING`. A QUEUED row has no `started_at`, so it is dropped. `EvaluateDest` excuses a destination only if that same destination has a RUNNING row.

There is one heavy worker for backup and weekly_audit (`runner/queue.go:11`, `runner.go:179`), so one destination often waits for the other.

Failing situation:

1. The NAS is due at 02:00 and the cloud at 03:00. The NAS run (or the weekly audit, or a long first upload) is still running at 07:00.
2. The cloud occurrence is QUEUED.
3. The 07:00 check finds no cloud row, so it sends a critical "Backup overdue" (SYS03, ACTION) for the cloud.
4. The cloud runs at 09:00 and succeeds. The next pass sends RESOLVED.

During a multi-night first upload with max_hours that run past 07:00, this happens every morning. P95 ("still running and making progress raises no alarm") is meant to cover this case.

Fix: also return QUEUED rows whose `scheduled_for >= due`. Treat a queued occurrence like a running one when the service is alive.

### C. The same alert can be mailed twice

`Raise` commits a new incident (`FirstMailedAt` nil) and then sends it inside the watchdog process (`notify.go:643-644`). The notification row is written only after the SMTP exchange (`recordMailResult`).

The running service flushes about every 60 s (`runner.go:209`). `Flush` sends any open incident with `FirstMailedAt == nil` and no notification row (`notify.go:1023-1035`). `sendMu` is per process, so it does not protect against this.

Failing situation: the 07:00 morning check raises SYS03 while the service is running. The service's Flush runs during the watchdog's 1-15 s SMTP send, and both processes mail the same alert. The watchdog's guard against flushing while the service runs (`watchdog.go:270-277`) does not cover Raise.

The service's own reminder flushes and the watchdog's raiseOnce re-raise of an unmailed SVC01 have the same race.

Fix: A3. Claim the incident in the database (for example a `sending_until` column set in the same transaction) before any send, in both Raise and Flush.

### D. Watchdog alerts can be lost without any fallback

- `sendIncident` returns `recordSecretsFailure(...)`, which is nil when the insert works, if `Secrets()` fails (`notify.go:686-689`). `OneOff` does the same (`:907-909`).
- `OneOff` returns nil after a failed SMTP attempt (`:911-914`).
- `deliver` (`watchdog.go:446-451`) falls back to direct mail only when notify returns an error. So:
  - a DPAPI or secrets failure under SYSTEM (exactly the R2 risk) means no watchdog mail ever. The direct sender in `last_good_alerts.json` has its own password but is never tried.
  - The kill mails (SVC04, SVC02) use OneOff. They are sent once. If SMTP is down at that moment they are lost: no incident, no retry, no fallback.
  - For Raise-based alerts the incident stays unmailed. The watchdog retries every pass, but with broken secrets it keeps failing for ever.

Fix:

- Have notify return a distinct error, or an outcome, for "not sent because of secrets or config". The watchdog should then use the direct fallback.
- Send the kill alerts as incidents (raise, then close at once), or retry OneOff through the queue.

### E. A read error wipes the state file

`LoadState` treats every error except "not exist" as corrupt. `run()` then writes a fresh state over the file at once (`watchdog.go:166-171`).

Failing situation:

1. The watchdog starts the service at 08:00, and the service stops again at 09:00.
2. At 09:10 the state read fails briefly (an antivirus or backup agent holds the file, or a sharing violation). The state is reset.
3. 09:10: the start is deferred by one pass (`StateReset`).
4. 09:20: LastStart is zero, so the watchdog starts the service a second time within 24 h (P94, P102).

The same reset also loses `LastMorningCheck` (a second morning check runs), `Alerts` (a second direct mail) and `MissedDue` (the open missed alert can then only close at a later morning check).

Fix:

- Reset only on a parse error.
- On a read error, run alert-only and do not overwrite the file.
- On a real reset, set `LastStart = now`, so a reset can never give an extra start.

### F. An unreadable maintenance flag counts as "no flag"

`ReadMaintenanceFlag` errors are logged and treated as absent. If `maintenance.flag` exists but cannot be read, for example while upgrade/rollback is writing it, the watchdog can:

- start a service that the upgrade is stopping on purpose, or
- kill one that has been stop-pending for more than 10 minutes during the upgrade.

Fix: if the flag exists but cannot be read, treat it as present (fail closed).

### G. Watchdog mail does not reach the vendor (P94)

ARCHITECTURE s14 says: "Its mail goes to the firm's alert list and to us (P94)". `Recipients` uses only `notifications.alerts`, falling back to `reports`. The direct fallback uses the alerts and reports lists in `last_good_alerts.json`. No support or vendor address exists in the config or the code.

This is a requirement gap, not a code bug. The owner should confirm whether "us" is meant to be a fixed address in the build, or a config key.

### H. The watchdog's one start can come before Windows recovery has finished

Recovery restarts after 1, 5 and 15 minutes (`setup/service.go:12-17`). During each delay the SCM reports STOPPED. The watchdog cannot tell "waiting for recovery" from "given up".

Failing situation:

1. The service crashes for the second time in 24 h. Windows waits 5 minutes before restarting it.
2. A watchdog pass in that window starts it, and LastStart is set.
3. A third crash later that day: Windows waits 15 minutes. The watchdog sees STOPPED within 24 h of its own start, so it sends "stopped again" (SVC01, critical).
4. Windows restarts the service. The service is healthy again and a RESOLVED mail goes out.

So the owner gets a critical alert and a RESOLVED mail for something Windows fixed by itself.

The same happens at boot. The service is delayed auto-start (`Delayed: true`), and the catch-up or repetition pass can land before the delayed start. The watchdog then "starts" the service on almost every boot and uses up the day's start.

Fix: act only on a service that has been STOPPED for more than 16 minutes. Keep `StoppedSince` the same way `StopPendingSince` is kept. This covers both the recovery delays and the delayed start.

### I. A heartbeat that cannot be written is treated as a freeze

`Tick` logs a failed heartbeat write and carries on (`sched/tick.go:119-122`). When C: is full or the `run` folder's ACL is broken, the service keeps working, but the watchdog kills it after two passes. Windows or the watchdog then restarts it, and the next kill follows.

Each kill sends a WARNING mail titled "stopped responding". The real cause, disk full, is never named.

Fix ideas:

- Before killing, check whether the heartbeat file can be written at all.
- Name "heartbeat missing" separately from "heartbeat old" in the mail.

### J. A misleading "database unreadable" mail during an upgrade

The watchdog opens the database with `ModeTool`, which refuses a database that is not yet migrated (`ErrNotMigrated`). After the new exe is in place and before the service has run migration 002, a pass sends critical SYS11 directly. It does this even under a fresh maintenance flag.

The tool-mode open also runs `PRAGMA quick_check` over the whole database every 10 minutes. This is not wrong, but it is heavy on a large database.

Fix:

- Under a fresh maintenance flag, or for ErrNotMigrated, log and skip the database work instead of alerting.
- Consider a lighter open for the watchdog.

### K. Direct-mail slot with an unwritable state

The slot is [07:00, 07:10) IST and passes run every 10 minutes, so normally there is one pass in the slot. A late pass (StartWhenAvailable, or a boot inside the slot) can give 0 mails or 2 mails. This is a low risk, but a 0 means a critical "cannot write state" alert is never mailed directly.

### L. A future-dated heartbeat is always fresh

This follows the design ("a heartbeat dated in the future is not stale"). After a clock step back of N hours, though, a frozen service is protected for N hours.

Fix: cap the tolerance, for example treat a heartbeat as stale when it is more than 30 minutes in the future and the same value was seen on the previous pass.

### M. COPY_ONLY rows become PARTIAL and can restart the first-upload state

Old `IsGood` counted COPY_ONLY as good. Migration 002 rewrites those rows to PARTIAL/errors. `FirstUploadState` is "no good row since `baseline_since`". A target whose only good rows since its baseline were COPY_ONLY (a new install that hit the old deletion cap every night) goes back into first-upload state after the upgrade. Failure mails then go quiet (P76) until the next good run, and a second "first upload done" mail follows.

This is rare. Check it on the survey data from the existing install.

The same rewrite moves the dashboard and report "last good" date back to an older SUCCESS row. That is correct under the new rules, but the owner should know to expect it.

## Checked and found correct

Watchdog:

- The kill re-queries the service and terminates only if the PID is the same and the state is still RUNNING or STOP_PENDING (`watchdog.go:297-311`). The PID comes from the SCM for an own-process service, so it is the service's own process. rclone is in a job object with KILL_ON_JOB_CLOSE (`winsys/jobobject_windows.go`).
- A restart by Windows between the two readings (a new PID) restarts the stale count. PID reuse inside the 10-minute chain would also need a stale heartbeat, so it is not a practical risk.
- The state is written before a start or kill (`watchdog.go:196-206`). If it cannot be written, nothing is started or killed (`GateUnwritable`).
- A failed start attempt still counts as the day's start. This is intended, and it is alerted.
- ERROR_SERVICE_ALREADY_RUNNING (1056) is treated as started, not as a failure.
- A disabled or manual service is never started. If the start type cannot be read, it maps to "manual", so nothing is started (safe side).
- The start-limit clock handling (`recentStart`) is right for small steps forward and back. A step of more than 24 h can allow one extra start; that is accepted.
- `SaveState`: temp file, `Sync`, `Close`, then `os.Rename`. On Windows, Go's `os.Rename` uses MoveFileEx with replace-existing, so the rename over an existing file is atomic. A fixed `.tmp` name is fine because Task Scheduler uses `IgnoreNew`, so passes do not overlap. A hand-run pass during a scheduled one could collide; that is low risk.
- The heartbeat is written atomically by the service (`sched/heartbeat.go`), so a half-written heartbeat is not possible. A missing or unparsable heartbeat counts as a stale reading. That is the intended rule, but see I.
- Panics: no nil dereference was found in `run()`. The state is saved before any action, so a panic later in the pass loses only the morning date, which is retried.
- The morning check:
  - uses `schedule.Latest`, which is correct for weekly, monthly and daily schedules;
  - uses IST dates, so it runs once per date;
  - cloud is always configured;
  - the NAS is skipped when not configured, and its open missed entry is dropped (`StillMissed`);
  - nothing counts as due before `installed_at`;
  - a RUNNING row with a fresh heartbeat counts as in progress;
  - a database read error records no morning date and raises SYS11;
  - the missed date is recorded only after the alert was stored or sent.
- A repeat Raise on an open, mailed incident is SUPPRESSED (`notify.go:612-638`), so the daily morning check does not mail again. `raiseOnce` deduplicates SVC01 and SYS13.
- The incident keys built in the watchdog (`watchdog.go:315-318`) match the catalog classes: SVC01 is `service`, SYS13 is `run_failed`. So CloseKey and raiseOnce find the incidents that Raise creates.
- The wiring: `defaultWinOps` satisfies `watchdog.WinOps` (compile-time check). Secrets, MailSend, EventLog and Fallback are passed. Missing wiring returns ErrWiring and exit code 1.

Phase A:

- `status.IsGood` (SUCCESS, SKIPPED_FILES) is used in:
  - runner (`foregroundGood`, `occurrenceGood`, `firstUploadDone`);
  - store (`GoodStatuses` for `LastGoodForFY`, `LastGoodForTarget`, `HasGoodSince`, `OccurrenceGood`, retention);
  - `ClosesIncident`, notify's locked-files handling, report, web, and the watchdog.
- `status.RetiresYear` (SUCCESS only) is used at both places where a year retires:
  - `runner/fystate.go:43`;
  - `maint/fyactions.go:130-138`, through `LastSuccessForFY`. The "last backed up" date in the mail still comes from LastGood.

  No other retirement path reads status. I found no "last good" decision that bypasses these helpers.
- No reference is left to the removed codes or reasons (AAM-DEL-01/02/03, AAM-FY-02, `backstop`, `allow_deletes`, `deletes_held`, dry run, COPY_ONLY, LOCKED_FILES), except in comments, the migration, and `web/h_runs.go:348` (a stale comment). Old rows that keep such fault codes render through the catalog's unknown-code entry, which is harmless. Status and reason are validated only on write, so old BLOCKED/backstop rows still load.
- The removed `ExpireDecisions` expired only `allow_deletes`. Other decision kinds are not affected, and `OpenDecision` filters on `expires_at` anyway.
- Migration 002:
  - It runs in one transaction together with `PRAGMA user_version = 2`, so it applies once or not at all.
  - Each statement is idempotent on its own.
  - The schema has no CHECK constraints that would reject SKIPPED_FILES.
  - It closes the incidents of the removed mechanisms without mail.
  - `VACUUM INTO aam.pre-002.db` runs first. If that fails (for example a full disk), the service refuses to start and the problem is alerted. That is safe, but note it on low-disk boxes.
  - Older binaries already enforce `min_reader_version` (`store/db.go:180-188`, present before this commit), so they refuse the migrated database. Rollback needs the runbook restore of `aam.pre-002.db`; `setup/rollback.go:89` says so.
- Audit one-way rule: two-way only when the newest transferred row is SUCCESS. SKIPPED_FILES, PARTIAL and CHECK_FAILED stay one-way. This is correct, because rclone skips all deletions after any read error.
- NAS free-space guard:
  - It runs after G1 and before the transfer.
  - A measurement error is FAILED NAS-05, retryable. A missing measurement is never read as "fine".
  - A value below 5 GiB is FAILED DST-11.
  - Cloud is not checked, because the guard keys on the target name.
- First upload after the removal:
  - Nightly runs continue the upload within their normal budget.
  - The classifier still produces PARTIAL/first_upload, which the watchdog and notify recognise.
  - No session, continuation or seed bandwidth limit is left.
  - The NAS deadline is `nas.max_hours`.
- The settings page still shows the three deletion limits, but with a "not in use yet" hint (docs/UI.md row 19), so the owner is not misled.

## Not reviewed

- Whether every database call in the scheduler tick has a time limit (P121). If one can block, finding A can also happen without a burst of passes.
- The web and dashboard changes beyond the status and decision references, and the live-box simulator changes.
- Real Windows behaviour: SCM, Task Scheduler catch-up after sleep, Go timers after resume, antivirus locks. All of this is Proof 15 on the trial box.
- `internal/winsys`, `internal/doctor`, `internal/livebox` and `internal/core/faults` beyond the lines quoted, because another agent may be editing them.
- The interim behaviour the commit itself declares: deletions are applied with no large-deletion mail yet, and a run with locked files skips its deletions.
