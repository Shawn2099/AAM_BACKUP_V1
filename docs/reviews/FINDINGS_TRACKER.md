# Findings tracker (started 2026-12-04)

The single place to track review findings until release (gate G8, `ACCEPTANCE.md` section 2). Update a row here when its state changes; do not track findings anywhere else.

Sources:

- The four production reviews of 2026-12-04, at `1c90943`: `2026-12-04_prod_review_1_pipeline.md`, `2026-12-04_prod_review_2_schedule_time_fy.md`, `2026-12-04_prod_review_3_platform_store.md`, `2026-12-04_prod_review_4_service_web_mail.md`. Details, scenarios, proposed fixes and tests are there, under each ID.
- The older findings of `STATUS.md` section 3 (review of 2026-12-03), with their states from `V1_READINESS.md` section 3.

**Two ID schemes.** New findings are `R<review>-<n>` (R1-1 is review 1, finding 1). The older findings are `R1` to `R8`, `I1` to `I6`, `B1` to `B12`, `A1` to `A12`. `R1` (old, watchdog) and `R1-1` (new) are different findings. Section 2 lists the old ones.

**States**

| State | Meaning |
|---|---|
| open | No fix started |
| in fix | A fix branch is assigned; not merged |
| held | Fix waits for another merge (named) |
| fixed | Fix committed on its branch with a test that fails on the old code; not merged |
| merged | Fix is on `aam-rclone-go` |
| later | After v1, by owner ruling |
| note | Recorded only; no fix planned |
| waived, deferred | By a decision (named) |

A finding is closed only by a test that fails on the old code and passes on the new (`ACCEPTANCE.md` section 4). A "merged" row without such a test says so.

**Totals on 2026-12-04:** 56 new findings. No CRITICAL. 8 HIGH, 22 MEDIUM, 26 LOW (two of the LOW are branch notes). Merged so far: fix-upgrade-path, p211-p212-fixes, fix-store-growth (see each row). The three fix branches `fix-pipeline-r1`, `fix-upgrade-path` and `fix-store-growth` had no commit of their own when this was written, so their rows are "in fix", not "fixed". Later the same day: `fix-pipeline-r1` merged 01e2b12, `p224-p225-offnights` merged 675a988, `p227-restart-notice` merged 9014dba; `fix-restart-p219` merged 472337e.

**G8.** The gate's condition is unchanged: no open finding rated most serious (old R) or install (old I). Owner rule P220: every HIGH and MEDIUM finding is fixed or waived by the owner by name before release; LOW may stay as notes. Every HIGH is fixed (R2-1 merged c774ad9) or waived (R4-3, P227). Old R and I rows (section 2), merged abd8384 (`g8-r6-r8-i4`): R6 no longer applies (test), R8 fixed, I4's follow-up check fixed and its wait waived by the owner (P244). No HIGH or MEDIUM finding is open (2026-12-04); LOW notes remain.

## 1. Findings of the four reviews (2026-12-04)

"Checked" is the review's own mark: CONFIRMED (traced from the real caller, or run) or PLAUSIBLE (mechanism clear, not run). "Same as" is filled where the review says so; "(reading)" marks a match made by this tracker, not by the review.

### Review 1: backup run pipeline

| ID | Sev. | Summary | Area | Checked | Same as | Fix | State |
|---|---|---|---|---|---|---|---|
| R1-1 | HIGH | A source holding only files rclone excludes (an Office lock file) passes the empty-source guard; the sync empties the destination; in April the year can be retired | `core/runner/measure.go`, `core/guard`, `rclone/argv.go` | CONFIRMED (year mode) | — | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-2 | HIGH | The stall watchdog kills rclone while it hashes one very large file (about 36 GB or more at the measured speed), every night | `rclone/stats.go`, `rclone/exec.go` | CONFIRMED mechanism; size PLAUSIBLE | — | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-3 | HIGH | A backup row whose state cannot be written (disk full) is retried in a tight loop for ever; a failed final write leaves the row RUNNING | `core/runner/runner.go`, `pipeline.go` | CONFIRMED | B8, B10 (reading) | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-4 | MEDIUM | A NAS repair overwrites the old version that the same night's sync saved in `_versions` | `core/runner/pipeline_check.go` | CONFIRMED | — | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-5 | MEDIUM | The quick check passes when it compared nothing | `core/verify/daily.go` | CONFIRMED | — | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-6 | MEDIUM | Old versions are purged on a destination the marker guard refused | `core/runner/pipeline.go` | CONFIRMED by trace | — | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-7 | MEDIUM | A source folder whose subfolders cannot be listed reads as "empty" | `core/runner/measure.go`, `source/walk.go` | CONFIRMED | B5 (reading) | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-8 | MEDIUM | The marker guard reads its stored facts without checking for errors; a failed read can adopt a foreign destination | `core/runner/measure.go` | CONFIRMED by reading | B6 (reading, same area) | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-9 | MEDIUM | The quick check has a fixed 30-minute limit whatever was copied | `core/runner/measure.go`, `pipeline_check.go` | PLAUSIBLE | — | `fix-pipeline-r1` | fixed, merged 01e2b12 |
| R1-10 | LOW | Transport faults are matched against message text that contains file paths (a folder named `Billing` reads as a billing fault) | `rclone/transport.go` | CONFIRMED by reading | B2 | none yet | note |
| R1-11 | LOW | The rerun probe reads one byte, so a file locked further in is "readable" | `source/probe.go` | PLAUSIBLE | — | none yet | note |
| R1-12 | LOW | A failed write of the year's destination name is only logged; the year can be uploaded twice | `core/runner/yearfolder.go` | CONFIRMED (test, store trigger) | — | `fix-core-lows` d59082b | fixed: the failed write ends the pass FAILED AAM-SYS-13 before the copy and before `sync_started_at`; test `TestR1_12_YearNameWriteFailureStopsCopy` (red before, green after); a service stop during the write ends ABANDONED, not SYS-13 (`TestR1_12_StopDuringYearNameWrite`). A legacy year (copied before P117, no name stored) whose name write fails now fails that pass with SYS-13 and retries the next night (DB write failure only) |
| R1-13 | LOW | A differing copy is excused when the source file's time is in the future | `core/verify/daily.go` | CONFIRMED by reading | — | none yet | open |
| R1-14 | LOW | The marker write can leave a `.partial` file that blocks the next run | `rclone/argv.go` | PLAUSIBLE | — | 3a23fd2 (`ParseLsjsonRoot` does not count the marker's own partial file) | fixed, merged (3a23fd2 is on `aam-rclone-go`); test `TestParseLsjsonRootIgnoresMarkerPartial` |
| R1-15 | LOW | Note for the P213 to P215 branch: all limits must read the same new deadline; a manual whole-drive cloud run has no deadline | `core/runner/occurrence.go`, `budget.go` | — | — | `fix-pipeline-r1` (to check) | open: a whole-drive cloud backup started by hand gets no deadline (core/runner/occurrence.go WriteOccurrence) |

### Review 2: scheduling, time, financial years

| ID | Sev. | Summary | Area | Checked | Same as | Fix | State |
|---|---|---|---|---|---|---|---|
| R2-1 | HIGH | The clock-ahead safety net (TIME-5, P160) is not wired; after a forward clock jump, backups stop silently for as long as the jump was | `core/schedule/clockahead.go`, `store/clockahead.go`, `core/sched/tick.go` | CONFIRMED mechanism; trigger PLAUSIBLE | old R3 (reading) | `fix-clock-r2` | fixed, merged c774ad9 |
| R2-2 | MEDIUM | An unconfirmed forward jump is saved as the last good time within a minute; an offline correction then pauses backups with no way out | `core/clockwatch/watch.go` | CONFIRMED by reading | — | `fix-clock-r2` | fixed, merged c774ad9 |
| R2-3 | MEDIUM | The maintenance retention purge uses a weaker clock gate than the documents and the NAS purge | `core/maint/maint.go` | CONFIRMED | — | `fix-clock-r2` | fixed, merged c774ad9 |
| R2-4 | MEDIUM | The old year is held up to 23 hours after the 06:00 deadline of P84, and the 1 May night can still retire it without a mail. The review asks for an owner ruling on the reading of P84 | `core/fy/final.go`, `core/sched/jobs.go` | CONFIRMED by test | — | none (P218) | closed by owner ruling P218: P84 reworded, no code change |
| R2-5 | MEDIUM | The night window (P89) and the 06:00 stop are not enforced anywhere | `core/schedule/window.go` | CONFIRMED by reading | `V1_READINESS.md` gap 23 | `p211-p212-fixes` | rest waived for v1 (P240) |
| R2-6 | LOW | An unreadable or corrupt `clock_state` pauses every backup for ever, with no mail | `core/clockwatch/watch.go` | PLAUSIBLE | — | `fix-clock-r2` | fixed, merged c774ad9 |
| R2-7 | LOW | The weekly full check is skipped for 14 days when the check night left no record (by design, undocumented) | `core/verify/checkdue.go` | CONFIRMED | — | docs | documented (ARCHITECTURE) |
| R2-8 | LOW | The NAS `_versions` purge keeps 89 days, and never runs unless internet time confirms the clock | `nas/versions.go` | CONFIRMED | — | none (review: no fix for v1) | note |
| R2-9 | LOW | A long manual run that overlaps 23:00 makes the night's scheduled NAS run MISSED | `core/runner`, `core/sched/tick.go` | PLAUSIBLE | — | `p211-p212-fixes` | fixed, merged 4e8d92d (tick counts only scheduled rows; TestTickManualRunOverlapping2300DoesNotMissScheduledNAS) |
| R2-10 | LOW | Durations are measured on the wall clock against stored deadlines | `core/runner/budget.go` | CONFIRMED | — | none yet | open |
| R2-11 | LOW | Daily database backups are pruned by the date in the file name; future-dated files from a jumped clock push out real ones | `store/backup.go`, `core/maint/housekeeping.go` | PLAUSIBLE | — | `fix-clock-r2` | fixed, merged c774ad9; prune needs a confirmed clock; offline limit accepted (P222) |
| R2-12 | LOW | Busy loop of clock checks if the deferral write fails | `core/runner/pipeline.go` | PLAUSIBLE | — | none yet | open |
| R2-13 | LOW | The two-digit year pivot disagrees with the canonical name (not reachable before 2070) | `core/fy/names.go` | CONFIRMED | — | none (a comment only) | note |

### Review 3: platform and store

| ID | Sev. | Summary | Area | Checked | Same as | Fix | State |
|---|---|---|---|---|---|---|---|
| R3-1 | HIGH | A transient error in `quick_check` (busy database) is treated as corruption and the live database is moved aside | `store/db.go`, `store/backup.go` | PLAUSIBLE (path read; fault not injected) | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-2 | MEDIUM | The flow trace folder is never purged | `flowtrace`, `core/maint/housekeeping.go` | CONFIRMED | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-3 | MEDIUM | The application log has no per-day size cap | `applog/applog.go` | PLAUSIBLE | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-4 | MEDIUM | The `VACUUM INTO` backup is renamed into place without an fsync of the produced file | `store/backup.go` | PLAUSIBLE | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-5 | MEDIUM | A stale `-wal` or `-shm` file is applied to a restored or newly created database | `store/db.go`, `store/backup.go` | PLAUSIBLE | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-6 | MEDIUM | Restoring an old database leaks VSS snapshots whose ledger rows are gone | `store/db.go`, `core/snap`, `store/snapshots.go` | PLAUSIBLE | — | `fix-platform-r3low` | fixed, merged 08936d0 (reported in a WARN, never deleted, per P151/P67) |
| R3-7 | LOW | `skipped_paths` and `snapshots` rows are never purged | `store/retention.go` | CONFIRMED | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-8 | LOW | Support bundle zips and `aam.db.corrupt-*` files are never removed | `paths`, `support/bundle.go`, `store/backup.go` | CONFIRMED | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-9 | LOW | Mail error text is cut at 300 bytes, which can split a UTF-8 character | `mail/retry.go` | CONFIRMED by reading | — | `fix-store-growth` | fixed, merged c9c0988 |
| R3-10 | LOW | One unreadable foreign shadow copy makes every snapshot list call fail | `winsys/snapshot_vss.go` | PLAUSIBLE | — | `fix-platform-r3low` | fixed, merged 08936d0 |
| R3-11 | LOW | `boot_id` is derived from the wall clock and can differ between processes or after a clock step | `winsys/process_windows.go` | PLAUSIBLE | — | `fix-platform-r3low` | fixed, merged 08936d0 |
| R3-12 | LOW | A config change is recorded before the file is replaced; a crash between the two leaves them disagreeing (accepted by design) | `config/save.go` | CONFIRMED by reading | — | none | note |

### Review 4: service, dashboard, mail, setup

| ID | Sev. | Summary | Area | Checked | Same as | Fix | State |
|---|---|---|---|---|---|---|---|
| R4-1 | HIGH | A failed upgrade leaves the service stopped, the new binaries in place and the watchdog silent for 2 hours | `setup/upgrade.go` | CONFIRMED by reading | I2 | `fix-upgrade-path` | fixed, merged 9012a22 (unit tests; live upgrade on the box at night 7) |
| R4-2 | HIGH | Upgrade and rollback abort when the service is already stopped | `winsys/service_windows.go`, `setup` | CONFIRMED by code | I3 | `fix-upgrade-path` | fixed, merged 9012a22 (unit tests; live upgrade on the box at night 7) |
| R4-3 | HIGH | Destination settings (bucket, prefix, NAS path, user, wake, shutdown, retention) are saved but do not reach the running service until a restart | `app/app.go`, `web/h_settings.go` | CONFIRMED | old R7 | notice in 9014dba | waived, deferred (P227) |
| R4-4 | MEDIUM | A dashboard port change leaves the firewall rule on the old port | `setup/firewall.go` | CONFIRMED | — | `fix-service-r4` | fixed, merged 70ece5e |
| R4-5 | MEDIUM | Re-running an upgrade replaces the good `.prev` with the already-new binary | `setup/upgrade.go` | CONFIRMED by reading | — | `fix-upgrade-path` | fixed, merged 9012a22 (unit tests; live upgrade on the box at night 7) |
| R4-6 | MEDIUM | A RESOLVED mail that fails to send is lost for good | `notify/notify.go` | CONFIRMED by trace | — | `fix-service-r4` | fixed, merged 70ece5e |
| R4-7 | MEDIUM | One slow SMTP server blocks every raise and the light worker for minutes | `notify`, `mail` | PLAUSIBLE | — | `fix-service-r4` | fixed, merged 70ece5e |
| R4-8 | MEDIUM | An installer re-run with new answers does not reach the running service | `setup/install.go` | CONFIRMED by reading | follows from R4-3 | notice in 9014dba | waived, deferred (P227) |
| R4-9 | MEDIUM | After an SMTP password change the watchdog's fallback mail still holds the old one | `web/h_secrets.go`, `notify/lastgood.go` | CONFIRMED | A5 | `fix-service-r4` | fixed, merged 70ece5e |
| R4-10 | MEDIUM | Every dashboard "Restart" uses one of the three service recovery restarts | `app/lifecycle.go`, `setup/service.go` | CONFIRMED by code | — | none | closed by owner ruling P221 (kept as designed; RUNBOOK explains it) |
| R4-11 | LOW | The settings save has no in-process lock; two saves lose one update | `web/h_settings.go` | PLAUSIBLE | — | `fix-service-r4` | fixed, merged 70ece5e |
| R4-12 | LOW | Logout cannot revoke a session cookie (by design) | `web/auth.go` | — | — | none | note |
| R4-13 | LOW | Login gate: one global lock held through the failure sleep, no limit on queued attempts | `web/login.go` | PLAUSIBLE | related: A11 | `fix-service-r4` | fixed, merged 70ece5e |
| R4-14 | LOW | The shutdown budget is longer than Windows gives the service; rclone is killed hard at shutdown (already designed for) | `app/lifecycle.go` | PLAUSIBLE | B7 area | `fix-restart-p219` | fixed, 472337e (preshutdown clean stop) |
| R4-15 | LOW | The `secrets.Store` lock is in-process only; the dashboard and `aam set-secret` can drop one write | `secrets` | — | — | none | open LOW: a cross-process lock does not fit in a small fix |
| R4-16 | LOW | Note for the P211 and P213 merge: the removal must delete only AAM Backup services and go through the R4-2 fix | `setup` | — | — | checked at merge 4e8d92d | done: legacy.go stops through winsys.StopService (R4-2 fix) and removes only proven AAM Backup services |
| P219-1 | MEDIUM | A run cut by a Windows restart counts as a crash; two restarts in one night lose the night (AAM-RUN-05, no retry) | core/runner/sweep.go, retry.go, store/runs.go | CONFIRMED by reading | — | fix-restart-p219 | fixed, 472337e; cut cap of 4 (P226 d) also 472337e |

### Found after the reviews (2026-12-04)

| ID | Sev. | Summary | Area | Checked | Same as | Fix | State |
|---|---|---|---|---|---|---|---|
| F-1 | LOW | Stopping an audit run before rclone starts leaves its row RUNNING until the next service start | core/audit/audit.go | CONFIRMED by failing test | — | `fix-audit-stop-running` | fixed, merged dbad99f (abandon on any post-start stop path) |
| F-2 | LOW | P225 build: a boot between 23:00 and 07:00 after one missed night still mails (needs a real late boot to confirm) | — | — | — | `p224-p225-offnights` | open (check against P229 and STATUS P225 line; see fable plan) |
| F-3 | LOW | P225 build: a late-queued MISSED budget row breaks a time-limit streak | — | — | — | `p224-p225-offnights` | open (check against P229 and STATUS P225 line; see fable plan) |
| F-4 | LOW | P225 build: with the server off most nights, the 7-day SYS-03 reminder repeats | — | — | — | `p224-p225-offnights` | open (check against P229 and STATUS P225 line; see fable plan) |
| F-5 | LOW | P225 build: no catch-up check in the first week after install | — | — | — | `p224-p225-offnights` | open (check against P229 and STATUS P225 line; see fable plan) |
| F-6 | LOW or unknown | A failed NAS run leaves a QUEUED retry row that blocks a later foreground `aam run` | `cli/cmd_run.go` | CONFIRMED (RUN-243 extended: the second foreground run is ErrBusy) | — | `fix-install-hygiene` | message fixed, behaviour kept: the archived spec 07 s6.17 (source material, not binding) says a foreground run's transport retry "stays QUEUED for the service" and ErrBusy is mapped to "already queued"; the code did not map it. The foreground path now prints "A backup of nas is already waiting or running. Nothing was run." and to start the service (`TestF6_RunForegroundBusyIsAlreadyQueued`). Read from the code: the retry keeps the manual row's deadline (scheduled_for + nas.max_hours), but while the service stays stopped nothing ends it, so the block lasts until the service starts; `RunForeground` does not run `Sweep` (spec says it should; only service start does), so a RUNNING row left by a crash also blocks it. **Open policy question for the owner:** should a foreground run take over or end a QUEUED retry while the service is stopped? Not built (P217) |
| F-7 | unknown (MEDIUM proposed) | SMB login with a bare local user name fails with WNet 1312; HOST\user works (likely the cause of the earlier unexplained 1312) | `nas/smb.go`, `nas/connect.go` | scale evidence (bare name connected in runs 3 and 5, then 1312; `HOST\user` connected); wiring test | — | `fix-install-hygiene` | code and unit tests; real SMB not shown: `nas.LoginUser` qualifies a bare name as `<host of nas.path>\<user>` at the one connect point (service, restore, install probe, doctor); config is not rewritten; doctor `nas_connect` names the effective login. Not rejected: `config.Validate` runs on every load, so a rejection would stop an existing service. A bare name is qualified with the NAS computer name; with an IP in `nas.path` a bare name is sent unchanged (an IP is not a login domain; the lab IP path with a bare name is the proven form), so give `NASNAME\user`. The RUNBOOK asks for `NASNAME\user` |
| UPG-1 | MEDIUM | A failed upgrade after a good one deletes `aam.exe.prev`, so `aam rollback` has nothing to return to (RUNBOOK section 6) | `setup/upgrade.go` | CONFIRMED by failing test (`TestUpgradeFailureKeepsEarlierPrev`) | related: R4-1, R4-5 | `upgrade-night7` 38fc085: the earlier `.prev` is set aside as `.prev.keep`, put back on abort, deleted after a good start | fixed, merged 71966a5 (Fable review) |
| SCM-1 | HIGH | SCM recovery never fires: Stopped status reported with exit 0. Dashboard Restart (exit 9) and a goroutine panic (exit 8) stopped the service but "restart after 60 s" never ran (trial box 2026-12-04 21:10: event 7036 clean stop, no 7031/7034) | `winsys/service_windows.go` (svcHandler.Execute) | CONFIRMED on the trial box and by reading x/sys v0.49.0 `svc/service.go` | — | `fix-scm-exitcode`: svcHandler no longer forwards a Stopped status to x/sys (svc.Status has no exit code, so x/sys reported SERVICE_STOPPED code 0 before Execute returned); x/sys now reports the final Stopped with the (svcSpecific, code) Execute returns. Test `TestSvcHandlerDropsStoppedStatusAndKeepsExitCode`; VM test INT-APP-002 now queries `winsys.ServiceName` (`AamBackup`, was `AamBackupSvc`) | fixed (needs a real Restart on the trial box to confirm) |
| RESTART-1 | MEDIUM | Owner found: POST /settings/restart answered 200 with the "Restarting" page, so a browser refresh re-posted it and could restart a second time (the admin session survives the restart; each restart is one Windows recovery failure, the 2nd comes back after 5 min) | `web/h_restart.go`, `web/routes.go`, `app/web_wiring.go` | CONFIRMED by reading | — | `fix-batch-203` 4cd0e6c: Post/Redirect/Get (303 to GET `/settings/restarting`, text only, viewer access; the restart waits 2 s so that GET is served first) and a guard: within 2 minutes of the service start (app uptime) the POST restarts nothing, 409 "Restarted just now; nothing to do." Tests `TestWEB719_RestartOK`, `TestR1_RestartingPageHasNoSideEffect`, `TestR1_RestartGuardJustStarted`, `TestWEB216b_GetSettingsRestarting`, `TestAPP017b_RestartRightAfterStartRefused` | fixed |
| CLI-M1 | MEDIUM | Usage text omitted `doctor`, `rollback`, `decide` (CLI flow findings 2026-12-04) | `cli/main.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: one verb table drives dispatch, the command list and help (`TestM1_UsageListsEveryVerb`) | fixed |
| CLI-M2 | MEDIUM | `aam run` with the service running only queues and gave no pointer to the result | `cli/cmd_run.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: prints "Queued. The service starts it within about a minute; follow it on the dashboard or with `aam status`." No `--wait` (P217) (`TestCLI007_RunServiceRunningEnqueues`) | fixed |
| CLI-M3 | MEDIUM | Quitting restore (`q`, EOF, no YES) exited 1 like a failure | `restore/restore.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: exit 0 "Cancelled. Nothing was restored."; failures and five wrong answers stay 1 (`TestRST014_QuitAtEachPrompt`, `TestRST012_ConfirmMustBeExactYES`, `TestM3_QuitAtElevationPrompt`) | fixed |
| CLI-M4 | MEDIUM | RUNBOOK said restore must go to another drive; the code allows the source drive outside the source folder | `docs/RUNBOOK.md` section 8 | CONFIRMED on the trial box | — | code kept (owner, via coordinator); RUNBOOK now says "any folder outside the source folder; another drive is better when it has room" | fixed (docs) |
| CLI-L1 | LOW | `aam help` was "Unknown command" | `cli/main.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: `help`, `help <verb>`, `/?` (`TestL1_HelpWord`) | fixed |
| CLI-L2 | LOW | `--help` exited 2 for several verbs; `status -h` and flag errors printed an empty "Usage of x:" | `cli/main.go`, `cli/cmd_*.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: help handled before the elevation gate for every verb (exit 0, verb usage on stdout); flag errors print the verb usage (`TestL2_EveryVerbHelpExitsZero`, `TestL2_ParseErrorPrintsUsage`) | fixed |
| CLI-L3 | LOW | doctor, mail-test, restore, support-bundle printed JSON app-log lines on stderr | `cli/main.go` (`openVerbLog`) | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: those verbs and status log to the file only; `run`, `install` and the rest keep the console copy (`TestL3_VerbLogConsole`) | fixed |
| CLI-L4 | LOW | doctor WARN "no database backup younger than 3 days" on a day-1 install; "cloud.schedule window overlaps with nas.schedule" WARN | `doctor/checks_local.go`; `config/validate.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: no backup on an install under 3 days old is PASS; unknown install time keeps the WARN (`TestDOC018_NoBackupOnYoungInstallL4`). Overlap: no change; equal schedules (the P193 defaults) already give no warning (4ad1041, `TestDefaultScheduleP193`); the trial had hand-set 21:13 and 21:20, which do overlap | fixed (backup part); overlap: no change needed |
| CLI-L5 | LOW | mail-test printed "Mail 1: SENT" without the list | `notify/notify.go` (`SendTest`), `cli/cmd_mailtest.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: "Mail to the alert list (a, b): SENT" (`TestL5_MailTestLine`, `TestCLI034_MailTestSamplesOnePerKindIncludingCritical`) | fixed |
| CLI-L6 | LOW | `aam watchdog` by hand printed nothing | `watchdog/watchdog.go`, `cli/cmd_watchdog.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: one-line summary via `Deps.Report` (`TestSummaryL6`, `TestRunReportsSummaryL6`, `TestL6_WatchdogReportsOnStdout`) | fixed |
| CLI-L7 | LOW | support-bundle warning did not mention the e-mail addresses in the settings | `cli/cmd_support_bundle.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: both warnings name them (also with `--no-filenames`) | fixed |
| CLI-L8 | LOW | restore said "Network paths are not allowed" for a relative path | `restore/restore.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: "Type a full path, for example D:\Restore." (`TestRST020_ContainmentRefusals` form cases) | fixed |
| CLI-L9 | LOW | TLS handshake errors (browser rejecting the self-signed certificate) logged at WARN every few minutes | `web/server.go` | CONFIRMED on the trial box | — | `fix-batch-203` 4cd0e6c: WARN at most once per hour per client IP, repeats at DEBUG (`TestL9_HandshakeErrorsOncePerHourPerClient`) | fixed |
| UI-H1 | HIGH | A source folder that is an existing file (`C:\Windows\notepad.exe`) was saved from the dashboard and went live; the P251 check tested only existence (UI flow findings 2026-12-04) | `web/h_settings.go`, `config/config.go`, `config/validate.go` | CONFIRMED on the trial box | — | `fix-batch-203` 89f08b3: `config.Env.IsDir`; the dashboard save of a changed path that is a file answers 422 "Source folder: this is a file, not a folder." and saves nothing; `Validate` warns `path_not_folder` (P251: the service still starts) (`TestUIH1_SourcePathThatIsAFileIsRefused`, `TestUIH1_SourcePathIsFileWarning`, `TestUIH1_DefaultEnvIsDir`). The trial box's `config.toml.bak` still holds the notepad path from the test (owner's call; the next save overwrites it) | fixed |
| UI-H2 | HIGH | Every weekly_audit run page showed "details unreadable"; AAM-AUD-01 promises the file list "on the dashboard" but no page had it | `web/h_runs.go`, `core/audit/audit.go` | CONFIRMED on the trial box (db copy) | — | `fix-batch-203` 80e56ae: the reader was the odd one out (`killed` is the kill-reason string in 03 s3.6 and in every writer; the page decoded `*bool`). The page reads the string and the old bool; the audit writes `killed` only when killed, like the runner. New "Safety audit" block: verdict, files that differ, pending, both ways, note or "Not run"; first 20 differing files from the run's `diff.txt` with "and N more" and the path of the full list (`rclone.FirstDifferences` streams, skips `=`); a purged run folder is a plain line (`TestUIH2_AuditRunDetailReadable` with run 5's real detail_json, `TestUIH2_AuditDetailKilledOnlyWhenKilled`, `TestFirstDifferences`) | fixed |
| UI-M1 | MEDIUM | Reports of a period before the install were AT RISK with a "last good backup" from after the period; a manual `aam run weekly_report`/`monthly_report` mailed them as "ATTENTION" | `report/model.go`, `report/run.go`, `report/html.go`, `report/pdf.go`, `store/runs.go` | CONFIRMED on the trial box | — | `fix-batch-203` 573e1d7: a period that ends at or before `installed_at` is "NOT INSTALLED YET" ("Not installed yet in this period: AAM was installed on <date>."), no badge rule, no AAM-RPT-01, no ATTENTION; the report job sends no mail for it (row SUCCESS, log `report_not_installed`); the download page still renders it. "Last good backup" and data per year come from the newest good row scheduled before the period end (`TestUIM1_BuildNotInstalledPeriod`, `TestUIM1_RunSendsNoMailBeforeInstall`, `TestUIM1_LastGoodBoundedByPeriodEnd`, `TestUIM1_ReportBeforeInstallIsNotInstalled`); e25ed36: the live-box calendar plans no report mail on an install day that is a Monday or the 1st (LB-CAL-06 documented delta). Open for the owner: a manual `aam run weekly_report` in the first week now ends SUCCESS with no mail and the reason only in the app log | fixed |
| UI-L1 | LOW | Logout did not end the session: the old cookie still worked (stateless token, up to 12 h) | `web/revoke.go`, `web/gate.go`, `web/routes.go`, `web/h_login.go` | CONFIRMED on the trial box | — | `fix-batch-203` 05c9eaa: cookie format kept (03 s10.9); logout puts the token id (SHA-256 prefix) in a revoked set in settings (`web_revoked_sessions`, entries expire with the cookie); the gate already reads settings per request, so it works at once and after a restart; only that cookie ends (a per-role "not before" would log out every browser of the role); a same-second re-login is taken out of the set (`TestUIL1_LogoutEndsTheCookieOnTheServer`, `TestUIL1_RevokedSetExpires`) | fixed |
| UI-L2 | LOW | Login log lines had no client address | `web/login.go`, `web/h_login.go` | CONFIRMED on the trial box | — | `fix-batch-203` 29d6bec: `remote=<host of RemoteAddr>` on every login record; forwarded headers are never used (`TestUIL2_LoginLogHasClientAddress`) | fixed |
| UI-L3 | LOW | A form over 1 MiB got a reset connection, not the 413 page | `web/server.go` (`limitBody`) | CONFIRMED on the trial box; reproduced by a real-TCP test | — | `fix-batch-203` 3616ed0: the rest of an oversize body is read and dropped (up to 16 MiB, inside the A11 deadline) before the 413 page (`TestUIL3_OversizeFormGets413Page`) | fixed |
| UI-L6 | LOW | Settings 422 page repeated a problem (load warning plus field error) and showed raw config keys | `web/h_settings.go` (`collectProblems`) | CONFIRMED on the trial box | — | `fix-batch-203` 7255a23: a warning about a field with an error is left out, the same text once, keys become the field label (under the field) or "section > label" (top of the page); config messages unchanged for CLI and doctor (`TestUIL6_SettingsProblemsOnceWithLabels`, `TestUIL6_CollectProblemsWords`) | fixed |
| UI-L4, UI-L5, UI-L7 | LOW | `done=` banners shown by any link; a partial settings POST turns checkboxes off; "Boot ID" drifts | `web` | CONFIRMED on the trial box | — | not fixed here: GitHub issue #75 | open |
| FY-NEXT-1 | LOW | Doc/decision mismatch: P246 says the next FY folder is backed up "once it exists in use"; the code uses only the date (`fy.overlap_activate_on`, default 01-01, editable in Settings > Financial year > "Overlap starts") | `core/fy/passes.go` (ExpectedPasses) | CONFIRMED by reading the code | — | doc only: `docs/CLIENT_YEAR_FOLDERS_GUIDE.md` ("Next year's folder") and `docs/INSTALL_DAY_CHECKLIST.md` now describe the date rule | open: client told (pilot). Open for the owner: keep date-only, or pick it up once in use Decided P254 (owner, 2026-12-04): date only (01-01); client told. |

## 2. Older findings (`STATUS.md` section 3, review of 2026-12-03)

States are from `V1_READINESS.md` section 3 (audit at `826fbac`) and from the reviews above. "Code only" means the fix was read in the code and no closing test was found.

### Still open (no closing test on record)

| ID | Summary | New ID | Fix | State |
|---|---|---|---|---|
| R3 | After the clock was ahead and is corrected, scheduled jobs stop silently | R2-1 (reading) | with R2-1 | fixed with R2-1, merged c774ad9 |
| R6 | One source folder that cannot be listed stops all copying | — | none needed: the dry run that failed was removed in 8f7cf73 (phase A); P70 rules. `TestR6_UnlistableFolderDoesNotStopCopying` (3786d0f, branch `g8-r6-r8-i4`): an unlistable sub-folder is skipped and named, other files copy, deletions go on, SKIPPED_FILES; an unlistable year folder fails only its own pass (AAM-SRC-02), the other year copies. The passes of a night come from the dates and config (`fy` pass plan), not from reading the folders, and `planYearFolder` lists only the source root, where a denied year folder's name is still visible. Fake rclone and a played denial; real ACL deny still untested (F6) | no longer applies (test), merged abd8384 |
| R7 | Changed destination settings need a restart | R4-3 | notice in 9014dba | waived, deferred (P227) |
| R8 | A report can show PROTECTED for a week with missed nights | — | `g8-r6-r8-i4` 55ded6f: the report fits each gap row to the period (loads gaps dated earlier that reach into it, counts only the nights inside, by the schedule). A gap that spans two periods now appears in both reports (CSV and exceptions), each time dated at its first night in that period with that period's count. `TestR8_GapBeforeThePeriodIsNotProtected` (fails on the old code), `TestR8_ClipGapsWithoutSchedule` | fixed, merged abd8384 |
| I2 | A failed upgrade does not restart the service or restore the old binary | R4-1 | `fix-upgrade-path` | fixed, merged 9012a22 |
| I3 | Rollback and upgrade abort when the service is already stopped | R4-2 | `fix-upgrade-path` | fixed, merged 9012a22 |
| I4 | Upgrade does not wait for a running backup or run the follow-up check | — | Follow-up check: `g8-r6-r8-i4` a34d8f6, the CLI now wires the quick doctor into `install --upgrade` (`TestI4_UpgradeRunsQuickDoctor`; quick mode has no NAS, cloud or SMTP probe and is capped at 120 s; a FAIL is a warning step, no rollback). The installer runs the *installed* aam.exe for the upgrade (`installer/aam.iss`), so this takes effect from the upgrade after the one that installs it: the night-7 upgrade runs the box's build (no wait, no follow-up check). Wait: not built. Today the upgrade stops the service at once; the running pass ends ABANDONED `upgrade` (not a crash), and the new service's start sweep queues a retry of the same night 5 s after start if the night's time limit (`deadline_at`) has not passed; past it, no retry and the next night's sync catches up (`TestI4_UpgradeOverRunningBackup`). `setup.Upgrade` has an unwired busy wait with no time limit (archived spec 20 s6.7); wiring it as it is could hang the silent installer. Proposal for the owner: wait only while the service runs and a heavy run is busy, at most until that run's `deadline_at`; a busy-check error exits 1 before anything is stopped | follow-up check fixed, merged abd8384; wait waived by the owner (P244) |
| B2 | File names in error text select the cloud fault code | R1-10 | none yet | open |
| B4 | A source or year folder that is a junction is reported unreadable | — | source root: resolved (`winsys.VolumeOf` RealPath, `Lease.DrivePath`) | source root: fixed, pinned by `TestB4_SourceRootJunctionCopied` (rig) and `TestVSS_6b_SourceThroughJunction` (real VSS). Year folder: not followed, fails closed (FAILED AAM-SRC-02, SRC-01 for a non-standard name; no copy, nothing created), pinned by `TestB4_YearFolderJunctionFailsClosed` (`fix-core-lows` d59082b); following it is new behaviour (P217): owner decision open |
| B5 | Unreadable subfolders can give a successful "nothing to back up" | R1-7 (reading) | `fix-pipeline-r1` | fixed by reading via R1-7, merged 01e2b12 (no own test) |
| B6 | Guard inputs read as "fine" when a database read fails | R1-8 (reading, same area) | `fix-pipeline-r1` | fixed by reading via R1-8, merged 01e2b12 (no own test) |
| B7 | Stopping the service during early phases records a crash | R4-14 names the area | none yet | open |
| B8 | The worker retries with no delay when a run cannot be started | R1-3 (reading) | `fix-pipeline-r1` | fixed by reading via R1-3, merged 01e2b12 (no own test) |
| B9 | A failed `copied.txt` write still allows SUCCESS | — | in the code since 8440189 (`quickCheck` returns AAM-CHK-02) | no longer applies: the pass ends CHECK_FAILED AAM-CHK-02 with no check run; pinned by `TestB9_CopiedListWriteFailureNeverSuccess` (`fix-core-lows` d59082b; red when the write error is ignored) |
| B10 | A failed final write leaves a run RUNNING until restart | R1-3, second effect (reading) | `fix-pipeline-r1` | fixed by reading via R1-3, merged 01e2b12 (no own test) |
| B11 | A running run can be reported as superseded | — | none yet | open |
| A4 | A lost report or one-off warning is never retried | — | none yet | open (research note `research/2026-12-04_remaining_work.md`: can wait for v1.1; not an owner ruling) |
| A5 | After an SMTP password change the fallback mail uses the old one | R4-9 | `fix-service-r4` | fixed via R4-9, merged 70ece5e (no own test) |
| A7 | `last_good_alerts.json` is not access-restricted | — | `fix-install-hygiene` | not reproduced by reading (ACL not measured on an install): no data file gets its own ACL (`secrets.RestrictFile` has no production caller; only the TLS key gets `SetKeyACL`); `secrets.dpapi`, `config.toml`, `aam.db` and this file sit in Root and inherit its SYSTEM + Administrators ACL. Placement locked by `TestA7_LastGoodAlertsInheritsRootACLLikeSecrets`; no code change |
| A10 | `support-bundle --no-filenames` still includes client file names | — | `fix-install-hygiene` | fixed (reproduced by `TestA10_NoFileNamesLeavesNoClientNameAnywhere`): run and incident `detail_json` emptied, and `exclude.txt`, `full_diff.txt`, `recheck_diff.txt`, `repair.txt`, `*.stdout`, `*.stderr` skipped; the manifest line stays truthful. Residual, not changed: a path inside an error message in the app logs or a non-`copied` `run.jsonl` line is not scrubbed |
| A11 | Unauthenticated requests can probably tie up memory and block login | related: R4-13 | `fix-install-hygiene` | fixed: the login half was closed by R4-13 (bounded gate); the memory half reproduced by `TestA11_StalledBodyIsCutOff` (a stalled body held the connection and up to 1 MiB for ever) and fixed with a 30 s body read deadline in `limitBody`, cleared after the read; also proven over HTTP/2 with TLS (`TestA11_StalledBodyIsCutOffOverHTTP2`, fails without the fix) |

### Merged, waived or deferred

| ID | Summary | State | Evidence |
|---|---|---|---|
| R1, R2 | Watchdog cannot restart, kill or mail | merged; behaviour not shown on the box | `94dcdf4`, `a4f4dce`, `cli/cmd_watchdog.go`. The release build's task ran once on 2026-12-04 with result 0 (deploy doc); proof 15 not run |
| R4 | False VERIFIED | merged, with test | `TestR4_AuditNothingCompared`, `bf2e652` |
| R5 | Year retired with locked files | merged, with test | `TestYearRules_R5_NonSuccessNeverRetires`. R1-1 is another way to retire a year wrongly |
| I1 | Installer passed the wrong folders | merged; a fresh silent install ran on the box on 2026-12-04; the upgrade path is not run | `3daeff9`; `experiments/2026-12-04_trial_14night_deploy.md` |
| I5, I6 | Upgrade overwrites the account; unquoted service path | merged, with tests | `ACCEPTANCE.md` section 4. The box install wrote a quoted path (deploy doc) |
| B1 | NAS restore hang on a bare share | waived under P20 (restore out of scope). P214 puts whole-year `aam restore` in v1, so this waiver needs a new ruling | — |
| B3 | Recycle bin not excluded in other letter case | merged; code only, no test | `rclone/argv.go` (`--ignore-case`) |
| B12 | System tools started by bare name | merged, with test | `winsys/systool_windows_test.go` |
| A1, A2 | Old crash alerts mailed again; reminders every minute | merged, with tests | `core/runner/sweep_a1_test.go`, `notify/c1_test.go` |
| A3 | The same alert mailed twice | merged, with test | `store/incident_claim_test.go` |
| A6 | One mail per locked file | merged, with test | `ed203bf`, `notify/runfacts_test.go` |
| A8 | Doctor cannot read the heartbeat | merged | `04d6328` |
| A9, A12 | Status page wording; report styling | deferred (P129). P212 removes the whole-drive line in year mode, on `p211-p212-fixes` | `UI.md` 21, 22 |

## 3. Fix branches (2026-12-04)

| Branch | Covers | State when written |
|---|---|---|
| `fix-pipeline-r1` | R1-1 to R1-9 | Merged 01e2b12 (R1-15 still open) |
| `fix-upgrade-path` | R4-1, R4-2, R4-5 | Merged 9012a22 (commit b37bba1), 2026-12-04 |
| `fix-store-growth` | R3-1 to R3-9 | Merged c9c0988 (was pushed 6f04a68 + a63102a, rebased); R3-6 not done |
| `p211-p212-fixes` | P211 to P215 (decisions, not review findings). R1-15, R4-16 and R2-9 are checked against it | Merged 4e8d92d, 2026-12-04 |
| `fix-clock-r2` | R2-1, R2-2, R2-3, R2-6, R2-11 (clock) | Merged c774ad9 |
| `fix-platform-r3low` | R3-6, R3-10, R3-11 | Merged 08936d0 |
| `fix-service-r4` | R4-4, R4-6, R4-7, R4-9, R4-11, R4-13 | Merged 70ece5e |
| `g7-crypto-bump` | G7-1, G7-3 (x/crypto bump, licences) | Merged 40cb0e0 |
| `fix-restart-p219` | R4-14, P219-1, cut cap (P226 d) | Merged 472337e |
| `p224-p225-offnights` | P224 (missed check night caught up the next night); P225 and P226 a, c (off-night mail rule, AAM-SYS-03 critical) | Merged 675a988 |
| `p227-restart-notice` | R4-3 and R4-8 waived per P227; restart notice on the dashboard and installer | Merged 9014dba |
| `fix-clock-pb` | PB1, PB2, no-last-good floor, CLK-03 wording, review C1–C3 (`docs/reviews/2026-12-04_fix_clock_pb_review.md`; limits in P233) | Merged 3623446 |
| `sim-honesty-f1-f8` | Harness audit F1, F3, F4, F5, F7, F8 (`docs/reviews/2026-12-04_harness_honesty_audit.md`) | Merged d2112b3 |
| `fix-batch-203` | RESTART-1, CLI-M1 to CLI-M4, CLI-L1 to CLI-L9 (`docs/reviews/2026-12-04_cli_flow_findings.md` on `cli-flow-findings`) | Fixed 4cd0e6c, not merged |

## 4. Release checks (gate G7), run 2026-12-04

Reported by the release-check agent on 2026-12-04. **G7 is partly done.** Done: the `x/crypto` bump and the licence file regeneration (merged 40cb0e0). Open: the `testseams` and `integration` tagged tests. The sim and livebox tagged tests were run and pass at d2112b3 (2026-12-04). The tagged vet (livebox and sim) passes at each merge.

| ID | Sev. | Check | Result | Action | Blocks G7 | State |
|---|---|---|---|---|---|---|
| G7-1 | LOW | `govulncheck` | 0 vulnerabilities in called code. GO-2026-5932 is in `golang.org/x/crypto` v0.58.0; the vulnerable symbol is not called. The fix is in v0.58.1-0.20261009181718-2f1f834330b2 | Bump `x/crypto` once the fix branches have merged, before packaging | yes | done: bumped, merged 40cb0e0; re-run 2026-12-04 at 2f5baf5 (govulncheck v1.10.0, go1.27.4): "No vulnerabilities found." |
| G7-2 | — | Release build ignores lab settings | PASS. The release windows/amd64 binary has no `testseams`, lab, sim or livebox code, and 0 hits for `AAM_HOME`, `AAM_TOOL_RCLONE`, `AAM_LAB_FILE` and `--lab-file` | none | no | done; re-checked 2026-12-04 at 2f5baf5 on the fresh release build (`tools/build.ps1`, SHA-256 83FB0DF5...0BEB52): 0 hits for all six strings (`AAM_HOME`, `AAM_TOOL_RCLONE`, `AAM_LAB_FILE`, `--lab-file`, `testseams`, `aamsim`); `aam.exe version` prints 2.0.0 |
| G7-2a | LOW | `internal/paths/root_other.go:19` reads `AAM_HOME` in non-Windows builds without a build tag | Not in the release (Windows only) | optional | no | note |
| G7-3 | — | Licences file | PASS. All 27 release modules are listed with matching versions. The file is dated 2026-12-02 | Regenerate `dist\THIRD_PARTY_LICENSES.txt` with `tools/build.ps1` after the `x/crypto` bump | yes (after the bump) | done: regenerated after the bump, merged 40cb0e0; regenerated again 2026-12-04 at 2f5baf5: no content change |
| G7-4 | — | `go vet ./...` and `go test ./...` | PASS, 42 packages. Untagged only: the `livebox`, `testseams` and `integration` tags were not run at the time (livebox and sim were run later at d2112b3, see State) | Run the tagged vet (and the tagged tests where they can run) | yes (tagged vet) | done: 2026-12-04 at 2f5baf5, `tools/ci.ps1` passes (vet, livebox vet, sim vet, tests, sim tests, govulncheck) and `go test -tags testseams ./...` passes. Not run: `integration` tag and `AAM_TEST_RCLONE` suite (not on the dev PC while it is the NAS) |

All of these are rerun on the final build (`PLAN.md` section 0, step 7).

## 5. How to update

1. A fix is committed on its branch with its test: state "fixed"; add the commit and the test name in the Fix cell.
2. The branch is merged: state "merged"; add the merge commit.
3. A finding is ruled later, waived or "no longer applies": say so, with the decision number or the reason.
4. `STATUS.md` section 3 stays as the historical list. This file holds the current state.
