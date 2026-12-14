# Production review: v2/internal/core (report core.md, prefix CORE-)

Snapshot: `aam_review_snapshot` at 80e56ae. Paths are relative to `v2/`. No code was changed.

Summary: no BLOCKER found. The pure rules (fy, guard, verify, schedule, status) match the business rules I checked: FY windows, P181 activation, P218 deadline timing, P185 empty final, P186 incomplete final, P78/P192 year folder stops, T1-T10, G1 "missing measurement = FAILED", deletion limit maths, P224 catch-up, and NAS-first on a tie. The defects are in how the runner applies time and clock facts, and in error paths that loop.

## Findings (VERIFIED / LIKELY)

### CORE-1 MEDIUM: a deadline is written under an unchecked clock before the clock gate; a backward clock at boot loses the night (P231)
`core/runner/pipeline.go:180-200`
```go
now := r.now()
b.orderRows()
b.startDeadline(ctx, now)
...
if p.row.DeadlineAt != nil && headBudgetGone(p.row, now) {
```
`startDeadline` (`pipeline.go:261-293`) calls `tx.SetDeadline`, which stores `min(now+budget, 06:00 stop)` for every row that has not started. It does this before `clockStep` (S2) has judged the clock. Later calls skip any row that has `not_before` set (`p.row.NotBefore != nil`), and S2 sets `not_before` when it pauses.

How it fails: the scheduled rows are QUEUED at 23:00, then there is a power cut. On reboot a dead CMOS battery (P219, P231) sets the clock to 2020. The worker picks the QUEUED rows. `startDeadline` stores deadline 2020-01-01 06:00. S2 says the clock is SKEWED and defers the rows (`PauseRecheckAt` gives a `not_before` in 2020). The clock is corrected minutes later. The rows are picked again, the stored 2020 deadline counts as gone, and every year ends MISSED/budget with AAM-RUN-03. The night still had hours left and is lost.

With a forward jump that S2 has not yet seen, the same S1 "gone" check at lines 184-200 ends all rows MISSED before S2 runs, stamped with the future time.

Rule broken: P231 ("no backup ... no rows ... stamped with [the wrong date] ... clean resume once the clock is right") and TIME-3.

Confidence: VERIFIED (traced: SetDeadline, then DeferQueued, then the re-pick skip at line 264, then headBudgetGone).

Fix: before S2, compute the deadline in memory only and do not run the "gone" check. Persist the deadline and check the budget only after S2 lets the run go (the second `startDeadline` call at line 218 already exists for this).

### CORE-2 MEDIUM: a clock 5 to 60 minutes off internet time ("OFF") turns off next-year folder creation, retirement and the deadline hold
- `core/runner/measure.go:151`: `MayCreate:  !fyActionsGated(ctx),`
- `core/maint/maint.go:141-163`: `fyOK := clk.AllowsFYActions()` / `deadlineOK := clk.AllowsDeadlineAction()`
- These use `clockcheck/check.go:73-83`. `AllowsFYActions` is false for `KindOff`. `AllowsDeadlineAction` is true only for OK, or for UNVERIFIED that is plausible.

P188 lets backups run when the clock is OFF. But while the clock stays OFF:
- (a) Maintenance does not create next year's folder on 1 January, and the guard may not create it either. Each night the next-year pass then falls through to G1 with the folder Missing and ends FAILED AAM-SRC-01 ("Source folder not found"), with a critical mail and a red night. The real cause is the clock, so the mail is misleading.
- (b) `retirePrevFYInTx` skips retirement because FY actions are gated.
- (c) `checkDeadline` never holds the year, so the AAM-FY-01 mail ("old year not finished", P49) is never sent.

The client is a domain controller (P234), whose clock can easily drift more than 5 minutes.

Rules broken: P56 ("next year's folder is created in any case") and TIME-4 ("created unless the date is plainly wrong"). P188 does not say that OFF blocks year steps; only the code comment says so. Also P49 (FY-01 mail) and P230 (FY activation must work).

Confidence: VERIFIED (traced: DecideClock gives NoteInternetOff, resultOf gives KindOff, then the gates above).

Fix: let OFF allow folder creation, and allow the deadline step when the date is not near a boundary. For example, treat OFF like plausible UNVERIFIED for `AllowsFYActions` and `AllowsDeadlineAction` unless `|offset|` crosses midnight IST of 1 Jan or 1 Apr. Or get an owner decision.

Note: under UNVERIFIED and OFF, `guard.PurgeAllowed` also stops the NAS `_versions` purge and the retention purge. A server that never reaches the Google time URL therefore never purges, and the NAS grows until AAM-DST-11. This is by design (R2-3), but it is a pilot risk worth stating.

### CORE-3 MEDIUM: the worker spins in a tight loop when a store write keeps failing (no tick back-off outside the backup path)
- `core/runner/destoff.go:268-273`: when `skipOffTarget` fails its write it returns `true` with the row still QUEUED.
- `core/runner/maintrow.go:39-42` and `:102-105`: when `MarkRunning` fails it just `return`s, so the row stays QUEUED, and a new run folder was already made by `runlog.Create`.
- `core/runner/pipeline.go:452-455`: when `writeDefer` fails, the paused rows keep no `not_before`, so they are picked again at once and each pick runs a full clock check, an HTTP call to Google.

`workerLoop` (`runner.go:217-230`) calls `nextRunnable` again straight away, and `ORDER BY id` returns the same row. The backup path has a one-tick back-off for this (`b.writeFailed`, review R1-3), but these paths do not.

How it fails: the database is read-only, its disk I/O fails, or it is locked for a long time. The light worker (or the heavy worker, for dest-off and clock pause) then spins at 100% CPU, writes an error log line per loop, and with maintenance or reports creates up to one run folder per second until the disk is full.

Rule broken: the brief's rule that rows must not be left stuck; plus resource exhaustion.

Confidence: LIKELY (the trigger is a persistent store failure).

Fix: on any "row state not written" path, sleep `TickInterval` before going back to the queue, as `executeBackupRun` does. Remove the empty run folder as `startRow` does.

### CORE-4 LOW: a Verify now that hits a store or row-writer error after Start stays RUNNING until restart and blocks later Verify now; a row that fails before Start can starve the heavy worker
`core/audit/audit.go:260-262`, `:344-347`, `:357-360`, `:366-370`, `:396-402`, `:473-476`. Every one of these is `return "", false, fmt.Errorf(...)`. The deferred abandon only covers `ctx.Err() != nil`, so the row has been marked RUNNING by `rw.Start` and is never finished. `executeAuditOccurrence` (`runner/finish.go:216-219`) only logs and sleeps.
- While the row stays RUNNING, `Enqueue` refuses every later Verify now for that target with `ErrBusy` until the next service start.
- If `Run` fails before any row is finished, for example with `audit: no target "nas"` after the NAS was removed from config and the service restarted while a Verify now was QUEUED, the QUEUED audit row has the lowest id. `NextRunnable` (`ORDER BY id`) picks it on every loop, so backups on the heavy worker never run.

Confidence: LIKELY.

Fix: in `audit.Run`, finish the current row as FAILED AAM-SYS-13 when the error is not a stop. A target that is not configured should end its rows FAILED (as `backupRun.run` does at `pipeline.go:201-205`).

### CORE-5 LOW: a year folder that exists on the drive but not in the snapshot is synced from a path that does not exist
`core/runner/pipeline_pass.go:293-297`
```go
gr := r.runGuardsAndPlan(...)
if plan != nil && plan.Folder.Source != "" {
    readSrc = b.passSource(b.snap.ReadPath(), plan)
```
When `create_folder` finds that the folder already exists on the drive (it was made after S4, for example by staff during the night), the guard walk reads the drive (`measure.go:266-268`) and finds files, so the pass proceeds. The sync then reads `<snapshot>\<folder>`, which is not in the snapshot. The pass ends FAILED, with a mail. `rememberYearFolder` has already fixed the destination name. There is no data loss (rclone deletes nothing on a source-root error), and the next night is fine.

Confidence: LIKELY.

Fix: when `m.FolderCreated` and the folder was not in the snapshot listing, sync from `driveSrc` and mark the row `without_snapshot`.

### CORE-6 LOW: the deadline repair path looks only at the newest SUCCESS pass
`core/maint/fyactions.go:391-400`
```go
lastSuccess, err = tx.LastSuccessForFY(ctx, target, e.FY.Name())
...
hasQualifying := lastSuccess != nil && ... && verify.FinalCompareClean(lastSuccess.DetailJSON)
```
Suppose a clean final comparison ran on a night when FY actions were gated (CORE-2, or ForwardSuspect), and a later SUCCESS pass had an incomplete comparison (P186). At the deadline the year is held with an FY-01 mail even though a qualifying final backup exists.

Rule broken: P14/P84 (one qualifying final backup is enough).

Confidence: VERIFIED (code read).

Fix: look for any SUCCESS row of the year with `started_at >= ActiveSince` and a clean `full_check`, not only the newest one.

### CORE-7 LOW: an AAM-CHK-01 raised by the nightly quick check stays open until the next weekly full check
`core/status/closes.go:359-364`: `if inc.Fault == FaultCheckDifferences { ... out.FullCheckClean ... }`. DecideDaily raises the same code (`verify/daily.go:467`). A quick-check difference that the next night's sync repairs therefore keeps the incident open, keeps the dashboard red and delays the resolved mail for up to 7 days, even though later nights are SUCCESS with a passing quick check.

Rule broken: MAIL-2 (a resolved mail when the fault ends).

Confidence: VERIFIED (code read).

Fix: when the incident came from the quick check (no `full_check` in the raising row), also close it on a later good pass of the same target and year whose quick check passed.

### CORE-8 LOW: a manual "Run now" late in the night window gets only the minutes left before 06:00
`core/runner/pipeline.go:279-283` uses `ref = now` for a manual row, and `schedule.RunDeadline` caps the run at `NightStop(now)`. A Run now at 05:30 gets 30 minutes. At 05:59 or later the pass ends MISSED/budget with AAM-RUN-03 ("A financial year was skipped: no time left"). From 06:00 on it gets the full budget.

Rule broken: P86 (Run now works). This is a borderline business question.

Confidence: VERIFIED.

Fix: for a manual row started inside the window, use the next window's stop, or the budget alone.

## SUSPECT (not counted)
- `verify/fullcheck.go:182-194`: the second check after a repair has no coverage rule (unlike R1-5 for the quick check). Exit 0 with no entries counts as `repaired`, which is clean, which can retire the old year and close CHK-01. The list comes from the full check's own output and is read from the same snapshot, so a path mismatch is unlikely. When running from the drive, a file deleted between the check and the second check is silently counted as repaired.
- `maint` at 05:00 runs at the same time as a heavy final pass still running on the night of 1 May. The year is held and FY-01 is mailed. Then the pass ends clean, and `fy.OnGoodRun` retires the year from held. The result is one needless critical mail. Duplicate mails are accepted, so this is noise only.
- `runner/pipeline.go:268-274`: after a crash between the first `startDeadline` and `MarkRunning`, the next start reads budget = stored deadline − scheduled_for, which is inflated by the delay before the first attempt. It is capped by the 06:00 stop for scheduled rows, so it matters only for manual rows.
- `core/runner/occurrence.go:364`: `Enqueue` reads `OpenOccurrenceExists` through the read pool, not inside its write tx, so a Run now that races a scheduler tick can queue two occurrences for the same night. The result is a duplicate backup, which is harmless.

## Checked and found correct (no finding)
- FY maths and the boundaries:
  - `fy.Of`, ActivationTime and NextActive in IST; P181 1 January activation; 31 March night rows keep order 0/2, so they never count as the final backup; order-1 rows exist only from 1 April.
  - firstUse active since 1 April 00:00 IST; install floor (FY-9).
  - FinalDeadlineAt is deadline+1 06:00, and the hold comes at the 05:00 maintenance after it (P218).
  - OnExtend: max(deadline, today)+7 and active_since=now (E-07).
- P185 empty final, held through OnEmptyFinal in the terminal tx, then FY-04. P186 incomplete final stays SUCCESS with no retirement.
- Guards:
  - Decide order: probe, target, size, walk, then P192 several, then P78 gone, then create, then G1, then NAS free space.
  - Every measurement failure gives FAILED with a code (probe, marker, size, walk, free space, DestIsLocal, adopted id unreadable).
  - TargetGuard T1-T10 matches the brief (empty root with first_run is adopted; populated root without a marker is DST-10).
- Deletion limit: Hundredths units verified against config (1000 = 10%). The large-deletion check counts against the year folder's own count before the sync.
- Verification:
  - DecideDaily coverage rule (R1-5); DecideFullCheck never VERIFIED on zero compared; DecideAudit, and the one-way rule (only a SUCCESS sync is two-way).
  - FullCheckDue with P224/P226b.
- Scheduler: NAS-first tie (P193); gap MISSED rows; floor and future-floor handling; nothing queued while the clock is paused (P160); dest-off/manual modes (P165/P183).
- Run lifecycle:
  - closeOut ends every open row, releases the snapshot on every path (panic included) and purges only with a confirmed clock and a confirmed marker.
  - Notify hears of each row at its terminal tx (S7f).
  - Sweep: reboot cuts are not counted as crashes (P219/P226d).
- Retirement runs inside the terminal tx and reads `detail.full_check` from the same patch.

## Files read fully (73)
- audit/audit.go
- clockwatch/watch.go
- faults/codes.go, faults/faults.go, faults/mailpolicy.go
- fy/final.go, fy/finalcheck.go, fy/folders.go, fy/fy.go, fy/monthday.go, fy/names.go, fy/passes.go, fy/resolve.go
- guard/audit_oneway.go, guard/decide.go, guard/g1.go, guard/large_deletion.go, guard/oddnames.go, guard/runrules.go, guard/snapshotlost.go, guard/targetguard.go
- maint/fyactions.go, maint/housekeeping.go, maint/maint.go
- runner/budget.go, clockgate.go, decision.go, destoff.go, finish.go, firstupload.go, lock.go, locked.go, maintrow.go, measure.go, occurrence.go, pass.go, pipeline.go, pipeline_check.go, pipeline_pass.go, post.go, queue.go, reasons.go, retry.go, runner.go, snapshot.go, sweep.go, terminal.go, yearfolder.go
- sched/destoff.go, sched/heartbeat.go, sched/jobs.go, sched/tick.go
- schedule/clock.go, clockahead.go, due.go, mode.go, overlap.go, spec.go, stamps.go, window.go
- snap/snap.go
- status/closes.go, status/status.go
- target/finish_occurrence.go, target/target.go, target/treerule.go, target/versions_purge.go
- verify/audit.go, checkdue.go, daily.go, finalclean.go, fullcheck.go, manualcheck.go

Skimmed: faults/catalog.go (codes, classes, kinds, statuses only), runner/trace.go (redaction and closeAll read; span plumbing skimmed).

Callers outside the area that I checked: clockcheck `AllowsFYActions`/`AllowsDeadlineAction`/`DetailJSON`; store `NextRunnable`, `LastSuccessForFY`/`LastGoodForFY`/`HasGoodSince`, `PurgeRuns`/`PurgeIncidents`, `YearBackedUpAnywhere`; config `DestMode` and the Hundredths defaults; source `CreateFYFolder`; notify `RetiredFY` close and the dest-off mail suppression; runlog `Create`.

COVERAGE: 73 files read fully, 2 skimmed
