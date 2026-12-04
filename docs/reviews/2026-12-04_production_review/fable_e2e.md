# End-to-end review (cross-cutting flows) - E2E-

Snapshot: `C:\Users\malliath\Desktop\aam_review_snapshot` @ 80e56ae (fix-batch-203). Paths are relative to `v2/`.
Nothing was written in the snapshot. Proof tests were run with `go test -overlay` from scratch files in
`scratchpad\e2etests\` (`report_e2e_test.go`, `web_e2e_test.go`, `runner_e2e_test.go`); the snapshot's
`git status` stayed clean.

Method: the seven flows were traced through the real callers (cmd/aam -> cli -> app.Execute -> sched.Tick ->
runner.EnqueueOccurrence -> executeBackupRun -> guard.Decide -> rclone argv/ClassifyPass -> verify ->
store.Finish -> notify.OnRunEnd -> mail/report -> web status, plus the watchdog morning check) and checked
against PRD draft 12 and DECISIONS up to P252 (P253/P254 are not in this snapshot). Findings already in
`docs/reviews/FINDINGS_TRACKER.md` (R1-*, R2-*, R3-*, R4-*, P227, P229, P233, P240, P244 waivers) are not
repeated.

## Summary

No BLOCKER for the Monday pilot **in FY mode**, on two conditions: U1 from the trial-box tests (NFC/NFD twins, one rclone flag, see the ranked list) and E2E-01 (a control on install night).
The core path is sound: a pass is SUCCESS only on exit 0 with a stats object, zero errors and no error line
(`rclone.ClassifyPass`), a missing measurement fails the pass, every exit path of `backupRun.run` ends its rows
and releases the snapshot, and the 31 March / 1 April and 1 January steps come out right, also after the box
was off (traces in "Flows that came out correct").

What I found is at the edges: what the user is shown (dashboard, report, mail) in cases the row model does
not carry, whole-folder mode, and rows that survive a mode change.

| ID | Sev | One line |
|---|---|---|
| E2E-01 | HIGH | An empty current-year folder that the program itself created is shown green "Protected"; nothing is backed up and nobody is told |
| E2E-02 | HIGH (whole-folder mode) | In whole-folder mode the "files not backed up for 3 nights" critical mail (AAM-LCK-01) and the odd-names mail (AAM-NAM-01) can never be raised |
| E2E-03 | MEDIUM | The weekly/monthly report counts a night as good when one open year ended MISSED (no time left) |
| E2E-04 | MEDIUM | A queued or retry row that carries a year, run after a switch to whole-folder mode, syncs the whole source into that year's destination folder (beyond issue #19) |
| E2E-05 | MEDIUM | Clock 5 to 59 minutes off: from 1 January the next-year pass fails every night with "Source folder not found"; in April the old year is never retired and never held, and its full comparison runs every night |
| E2E-06 | MEDIUM | A maintenance or report row whose state cannot be written is retried in a tight loop (the R1-3 fix covered backup rows only) |
| E2E-07 | MEDIUM | Open incidents without a destination (changed source drive AAM-SRC-05, AAM-FY-03, AAM-SYS-03) are not shown on the status page; critical classes do not move the report badge |
| E2E-08 | MEDIUM | The morning check counts any RUNNING row, and any QUEUED row of last night, as progress with no age limit |
| E2E-09 | LOW | `fy.old_year_deadline` edited after 1 April is saved and shown but ignored |
| E2E-10 | LOW | Switching whole-folder -> FY mode after 1 April opens last year for a final backup it never had (FY-9) |
| E2E-11 | LOW | A schedule moved to an earlier time after that time has passed skips tonight; a schedule moved later before 07:00 gives a false "overdue" mail |
| E2E-12 | LOW | A weekly full check that "could not check" leaves the row SUCCESS with no incident; first visible in the report after 14 days |
| E2E-13 | LOW | Year mode: the hidden whole-drive row still colours the overall answer |

## Findings (VERIFIED / LIKELY)

Code quotes are exact unless marked "abridged" (several lines joined or `...` for left-out lines); abridged ones: E2E-01 `g1.go`, E2E-04 `passSource`/`passRemote`, E2E-05 `AllowsDeadlineAction`, E2E-06 `maintrow.go`.

### E2E-01 HIGH - Empty current-year folder made by the program reads green "Protected" (VERIFIED, test)

`internal/core/guard/decide.go:133-139`
```go
if m.Walk.Missing && !m.Walk.ParentMissing && in.Mode == "fy" &&
    (in.PassOrder == 0 || in.PassOrder == 2) && in.MayCreate && !m.FolderCreated {
    return Result{
        Need:     "create_folder",
```
`internal/core/guard/g1.go:71-75` (source and destination both empty)
```go
return Verdict{Guard: "G1", Verdict: "PASS", Metrics: map[string]any{"nothing_to_do": true}}, G1NothingToDo
```
`internal/web/view.go:299-301` (evalRow rule 7; no rule looks at `nothing_to_do`)
```go
// Rule 7.
res.colour, res.text = ColourGreen, "Protected"
```
Also `core/maint/fyactions.go:93-110` (the 05:00 maintenance creates the current year's folder too).

What is wrong: when no folder at the source root matches the current year and the year was never backed up, the
program creates an empty `FYyy-yy` folder, the pass ends `SUCCESS nothing_to_do`, and that row is a full "good"
row everywhere: `status.IsGood`, hero rule 7 ("Protected", "Data age 9 h"), the watchdog morning check
("good run since"), the report night ("good"), `ClosesIncident`. Nothing ever says "this year holds no files".

Scenario (fresh install = the pilot): the client's year folder is named in a way `fy.MatchFolder` does not accept
(`2026-27`, `FY26-27 new`, `F.Y. 26-27`, or the year folder sits one level down), or `source.path` is set one
level too high or too low (it is editable in the dashboard, P251). Night 1: the program makes `D:\FY26-27`
(empty), NAS and cloud end SUCCESS, the dashboard is green "Yes. All backups are current.", the Monday report
says PROTECTED, no mail is ever sent. The firm's real data is not backed up. The year-folder guide says the
look-alike folder gets no warning (FY-4); it does not say the program then reports success for a folder it made
itself. Proof: `TestE2EHeroNothingToDoIsProtected` -> `colour=green text="Protected"`.

Rule broken: CORE-10 "a backup is never reported as successful unless it was"; brief item 7.

Fix: (pilot, no code) on install night confirm for the current year, on both destinations, that
`files_transferred` or `dest_files` is above zero and that the destination folder name is the client's own folder
name; record it in the install checklist. (v1 final, small) in `evalRow`, when the newest good row of a
current-year or previous-year scope is `nothing_to_do`, return amber with `status.Label` ("Nothing to back up
yet") instead of green "Protected", and make the report count such a night as attention for the current year;
log and show "year folder created by the program" for pass order 0. The next-year row (order 2) may stay green.

### E2E-02 HIGH (whole-folder mode only) - AAM-LCK-01 and AAM-NAM-01 are never raised (VERIFIED by reading)

`internal/notify/runfacts_io.go:51-62`
```go
var critical []store.SkippedPath
if run.FY != "" {
    rows, err := n.d.DB.SkippedPaths(ctx, run.Target, run.FY)
    ...
        critical = SkippedCriticalPaths(rows, run.ID)
        in.SkippedCritical = len(critical)
```
`internal/notify/runfacts_io.go:126`
```go
if out.Names && run.FY != "" {
```
What is wrong: whole-folder rows have `FY == ""` (`fy.ExpectedPasses` returns `{FY: ""}`). The runner does record
their skipped paths (`recordSkipped`, `pipeline_pass.go:1064-1077`, with `FY: row.FY`), but notify never reads
them, so `in.SkippedCritical` stays 0 and `out.Skipped` is never true.

Scenario: whole-folder mode, a file is locked every night and no snapshot can be made (or the snapshot is lost).
Every night ends SKIPPED_FILES, which is "good" for the morning check and amber on the dashboard. The critical
mail "Files have not been backed up for 3 nights or more" never comes, at night 3 or night 300. Names ending in
a dot or space are skipped every night with no mail at all.

Rule broken: P49 critical list ("files uncopied for several days"), P159/P184 (one mail for odd names); "both
modes must work".

Fix: drop the `run.FY != ""` conditions (the store key is `(target, fy, path_key)` and works with an empty FY);
add a whole-folder case to the runfacts tests. Before v1 final, not needed for the FY-mode pilot.

### E2E-03 MEDIUM - Report: a night with one year MISSED (no time left) counts as a good night (VERIFIED, test)

`internal/report/model.go:569-577` (buildNights)
```go
var passes, gaps []store.Run
for _, r := range rs {
    if status.Status(r.Status) == status.Missed {
        gaps = append(gaps, r)
    } else {
        passes = append(passes, r)
    }
}
```
What is wrong: every MISSED row of an occurrence is treated as a "gap row". A year pass that ended
`MISSED budget` (AAM-RUN-03: no time left for that year) is therefore dropped from `latestPerFY`, and the night is
judged on the other year alone.

Scenario (1 January to April, two open years): NAS night, FY26-27 ends SUCCESS at 01:58, FY27-28 gets no time
and ends MISSED budget. `buildNights` returns `count=1 good=true label="Completed"`; the report shows the night
as good in "N of N nights" and in the timeline. Only the exceptions list (rule 7, ATTENTION) mentions the row.
Proof: `TestE2ENightGoodWhenOneYearMissedBudget` ("night ... good=true"); the same night with the second year
FAILED gives `good=false`. Second effect: when both years end MISSED budget the group counts 2 nights for one.

Rule broken: FY-11 ("a run is successful only if every open year is"), REP-1.

Fix: treat only `status_reason == "gap"` (and "superseded") as gap rows; a MISSED budget row is a pass outcome
that is not good.

### E2E-04 MEDIUM - A row with a year, run under whole-folder mode, syncs the whole source into that year's folder (VERIFIED, test; beyond issue #19)

`internal/core/runner/fystate.go:19-25` (the only shape check, one direction)
```go
return cfg != nil && cfg.Source.Mode == fy.ModeFY && row.FY == ""
```
`internal/core/runner/pipeline_pass.go:35-49`
```go
func (b *backupRun) passSource(root string, plan *fy.PassPlan) string {
    if b.cfg.Source.Mode == "fy" && plan != nil { return source.JoinRel(root, plan.Folder.Source) }
    return root
}
func passRemote(tgt target.Target, row store.Run, plan *fy.PassPlan) string {
    p := target.Pass{FY: row.FY, PassOrder: row.PassOrder}
```
`internal/core/runner/retry.go:28-48` (`buildRetryRow` copies `FY` from the abandoned row) and `sweep.go:111`.

What is wrong: under `whole_drive`, `planYearFolder` returns nil, so the source is the whole root, but
`passRemote` still builds `<root>\<row.FY>` from the row. Nothing refuses a whole-folder run of a row that
names a year.

Scenario: FY mode, a backup is running. The mode is changed (config.toml by hand, or the installer re-run with
an answers file, P197) and the service is restarted to apply it; that restart cuts the run. Sweep writes
`after_crash`/`upgrade` retry rows with the old rows' FY (or QUEUED year rows are still waiting). They run in
whole-folder mode: `rclone sync D:\Data \\nas\share\aam\FY26-27 --backup-dir \\nas\share\_versions\<stamp>`.
The year's files at the destination are moved to `_versions` (NAS) or become old versions (cloud), the whole
drive is copied into the year folder, and the row can end SUCCESS. Proof: `TestE2EStaleFYRowUnderWholeDrive`
(`source="D:\\Data" dest=ROOT/FY26-27`).

Rule broken: CORE-5 (the destination mirrors the source), SAFE-3 intent; adds a concrete path to issue #19.

Fix: in `startRow` end the row FAILED AAM-SYS-13 when the mode is `whole_drive` and `row.FY != ""` (the mirror
of `fyRowShapeMismatch`), and make Sweep skip the retry row when the row's shape does not fit the current mode.

### E2E-05 MEDIUM - Clock 5 to 59 minutes off internet time: year steps stop with a misleading failure and no end (VERIFIED by reading)

`internal/clockcheck/check.go:73-83`
```go
func (r Result) AllowsFYActions() bool {
    return r.Kind != KindSkewed && r.Kind != KindOff && !r.ForwardSuspect && !r.HistoryBehind
}
func (r Result) AllowsDeadlineAction() bool {
    if r.Kind == KindOK { return true }
    return r.Kind == KindUnverified && r.Plausible && !r.ForwardSuspect
}
```
`internal/core/runner/measure.go:151` `MayCreate: !fyActionsGated(ctx)`; `core/guard/decide.go:133-143` (no
create -> `G1` -> `AAM-SRC-01`); `core/runner/fystate.go:51-54`; `core/maint/maint.go:141-163`.

ARCHITECTURE s11 says "5-59 minutes off: backups run with no mail, but no purge, year step or last-good
update". The consequences of "no year step" were not followed through:

1. From 1 January the next year's pass exists (it is planned by date), the folder is not created (maintenance
   skips step 4, the guard has `MayCreate=false`), and the pass ends FAILED AAM-SRC-01 "Source folder not found"
   every night, mailed once. The mail points at the source, not at the clock (AAM-CLK-02 is dashboard-only).
2. In April the old year's final pass runs its full comparison every night (`fy.FinalCompareRequired`), but
   `retirePrevFYInTx` returns at `fyActionsGated`, so the year is never retired. `checkDeadlines` runs only when
   `AllowsDeadlineAction()` (false for OFF), so the year is never held either and AAM-FY-01 is never mailed.
   The old year stays open, with hours of hashing every night, for as long as the clock is off.

Scenario: a domain controller with no outside time source (TIME-6, P172 not yet answered) drifts 6 minutes.

Rule broken: TIME-4 ("the next year folder is created unless the date is plainly wrong", P56/P68), FY-5/FY-8
(held with a mail after the deadline), MAIL-2 (the mail names the wrong cause).

Fix: allow folder creation and the deadline hold on OFF (a clock under 1 hour off cannot be wrong about the
date except within an hour of midnight on the boundary day); or keep the gate and raise one mailed fault that
says "year steps are waiting for the clock". Either way before 1 January. For the pilot: `aam doctor` on install
day must show the clock within 5 minutes of internet time.

### E2E-06 MEDIUM - Light rows (maintenance, reports) spin in a tight loop when their state cannot be written (LIKELY)

`internal/core/runner/maintrow.go:32-42`
```go
if err := r.d.Store.Write(ctx, func(tx *store.Tx) error {
    return tx.MarkRunning(ctx, row.ID, store.RunStart{...})
}); err != nil {
    r.d.Log.Error("mark running failed", ...)
    return
}
```
(the same in `executeReportRow`, `maintrow.go:92-105`, and `_ = r.finishTerminal(...)` at `maintrow.go:24`,
`:70`, `:84`, `:130`) with `runner.go:217-230`
```go
row, err := r.nextRunnable(ctx, jobs, r.now())
...
r.executeRow(ctx, *row)
```
What is wrong: the row stays QUEUED, `executeRow` returns at once, and the inner loop of `workerLoop` picks the
same row again with no wait. R1-3 fixed exactly this for backup rows (`b.writeFailed` -> `Sleep(TickInterval)`,
`pipeline.go:116-122`); the light worker has no such back-off.

Scenario: the program disk is full or the database is locked at 05:00 (maintenance) or Monday 08:00 (report).
The light worker runs one core flat out, writes an error line per iteration and a run folder per minute, until
the disk is freed. On the client's domain controller (P168: nothing may destabilise it).

Fix: return an error (or a bool) from the light-row executors and sleep `TickInterval` in `workerLoop` when a
row did not leave QUEUED, as the backup path does.

### E2E-07 MEDIUM - Incidents without a destination are invisible on the status page; critical classes do not move the report badge (VERIFIED by reading)

`internal/web/view.go:326-331`
```go
for _, inc := range incs {
    if inc.Target != target {
        continue
    }
```
`internal/report/model.go:187-195` (`atRiskIncidentClasses`: run_failed, blocked, crash_loop, stale, clock,
final, audit, yearfolder; `attentionIncidentClasses`: locked, shutdown, names).

What is wrong: the hero is the only place the status page uses incidents, and it skips every incident whose
target is empty. `grep` finds no use of `source_volume`, `without_snapshot` or `over_limit` in `internal/web`.
- AAM-SRC-05 "The source drive has changed" (critical, key `serial:-:-:...`): P147 asks for "one critical mail
  and a dashboard notice". There is no dashboard notice; all rows stay green "Protected".
- AAM-FY-03 (class system, mail policy "dashboard only"): recorded, not mailed, and not on the dashboard.
- AAM-SYS-03 is raised by the watchdog with no target, so the "stale incident matches every row of the target"
  rule in `applyIncidents` never applies (the overdue rule 4 covers most of it).
- A large deletion (AAM-DEL-01, has target and year) turns the row red but the text stays "Protected".
- Report: open critical incidents of class serial, snapshot (AAM-SNP-01), deletion, system and service are
  listed under open faults but do not change the badge; the report can say PROTECTED with AAM-SNP-01 open.

Rule broken: P147, SAFE-4 ("show it on the dashboard"), mail policy text "recorded and shown".

Fix: list every open incident on the status page (title, since, destination or "all"), and add serial,
snapshot and deletion to the report's badge rules.

### E2E-08 MEDIUM - Morning check: RUNNING and QUEUED rows count as progress with no age limit (LIKELY)

`internal/store/watchdog_reads.go:20-26` (`OR status = 'RUNNING'` with no date) and
`internal/watchdog/decide.go:553-556`
```go
case st == status.Running && serviceAlive:
    y.progress, y.seen = true, true
case st == status.Queued && scheduled && serviceAlive:
    y.progress, y.seen = true, true
```
What is wrong: "alive" is the heartbeat, written by the scheduler goroutine. The heavy worker is a different
goroutine. If it is stuck in a call with no time limit of its own (snapshot create or delete, an SMB call,
`Snapshots.CleanLeftovers`), or the startup Sweep failed and left an old RUNNING row
(`app/lifecycle.go:257-259` only logs the error), then the stuck row keeps its year "in progress" and every
night's new QUEUED rows count as progress too. The tick supersedes them each night (MISSED superseded ->
AAM-RUN-06, dashboard-only). No AAM-SYS-03 mail is sent for as long as this lasts; only the dashboard turns red
after about 29 hours (rule 4).

Rule broken: MAIL-3 / P8 ("backups that have stopped are noticed within 24 hours where the machine is on").
I did not find a concrete call that hangs for ever, hence LIKELY and MEDIUM.

Fix: count RUNNING or QUEUED as progress only while `now < deadline_at + HardKillGrace` (the row carries it),
otherwise treat it as an attempt that did not progress; make a failed startup Sweep retry on the next tick.

### E2E-09 LOW - `fy.old_year_deadline` changed after 1 April has no effect (VERIFIED by reading)

`internal/core/fy/final.go:156-165`: a stored `final_deadline:<target>:<FY>` always wins; the config value is
used only when the key is absent, and the key is written at first use on 1 April (first tick, first status page
view, or the 05:00 maintenance). The settings page accepts and shows a new date; the hold still happens on the
old one. "7 more days" is the working remedy. Fix: say so next to the field, or rewrite the stored deadline when
the setting changes while the year is active.

### E2E-10 LOW - Whole-folder -> FY mode after 1 April opens last year (LIKELY)

`internal/core/fy/final.go:178-213` (`firstUse` looks only at `installed_at`) and `web/h_status.go:316-338`
(`persistPrevFY` writes the state in any mode). An install made before April that later switches to FY mode has
last year "active": an order-1 pass is planned for a year folder the program never backed up as a year. If the
folder is missing the pass fails with AAM-SRC-01 every night, and at the next deadline check the year is held
with a critical AAM-FY-01. FY-9 says a final backup is taken only of a year the program was already backing up.
Belongs with issue #19 (mode switch rule). Fix: at a mode switch to FY, treat the switch time as the install
floor.

### E2E-11 LOW - Schedule changes around the due time (VERIFIED by reading)

`internal/core/sched/tick.go:290-300` (`floor = schedule_changed_at`; `if !due.After(floor) return`): a schedule
moved from 23:00 to 22:00 at 22:30 queues nothing tonight and writes no MISSED row. The night is not silent: the
07:00 morning check mails "no good run since". And `watchdog/decide.go:498-510` (`EvaluateDest` uses `Floor` only
in `OffNights`): a schedule moved to a later time between last night's run and 07:00 gives a false AAM-SYS-03.
Fix: when the saved schedule's latest due time is before `now` and tonight has no row, queue it; pass the floor
to the "no good run" branch.

### E2E-12 LOW - A full check that could not check leaves no trace for the user (VERIFIED by reading)

`core/verify/fullcheck.go:153-166` gives `could_not_check`; `pipeline_pass.go:657-661` changes the status only
on `CheckFails`; `FullCheckDue` ends the retries on any result but incomplete. The row is SUCCESS, no incident,
hero green. The first signal is report rule 11 after 14 days. For the old year's final backup this is safe (not
clean, not retired). Fix: raise AAM-AUD-02 (dashboard-only) for a backup row whose full check could not check,
and retry it the next night as an incomplete one is.

### E2E-13 LOW - Year mode: the hidden whole-drive row colours the overall answer (VERIFIED by reading)

`internal/web/view.go:131-142`: in year mode the whole-drive row is evaluated and added to `results` but not
shown. An incident with no year (AAM-RUN-06 for a gap row, FY "") turns only that hidden row amber, so the page
says "Yes, but something needs attention." above rows that are all green. Fix: show the reason, or apply
year-less incidents to the visible rows.

## SUSPECT (not counted)

- `core/sched/tick.go` + `runner/sweep.go`: an ABANDONED light row ended by `endClockAhead` (reason
  clock_ahead, future-dated deadline) is "unresolved" at the next start, so Sweep writes a retry row for a
  report or maintenance dated in the future. P160 accepts a repeated report; not traced to the end.
- `runner/sweep.go:59-77`: a manual row with no deadline (whole-folder cloud "Run now", known note R1-15) that
  was abandoned is retried at the next start whenever its retry row was deleted by a later scheduled enqueue
  (`DeleteQueuedRetries`); it can come back more than once.
- `runner/pipeline_pass.go:446-447`: `_ = StartTransfer`, `_ = SetMode`. A failed write leaves
  `sync_started_at` empty; I found no rule that reads it for a decision (the final-backup rule reads
  `started_at`), so no wrong result follows.
- Create-folder under a snapshot (`measure.go:275-308`): when the guard finds the year's folder on the drive
  under another name and it already holds files, the sync reads the snapshot taken before, where that folder
  does not exist: one FAILED AAM-SRC-01 night, right the next night.
- One NAS-down night in January to March gives one "NAS not reachable" mail per open year (the incident key
  carries the year) plus the morning AAM-SYS-03. Duplicates are accepted (P230); noted only.
- `cli/cmd_status.go:79`: `aam status` prints only the newest backup row per destination; with two open years
  the other year's failure is not shown (the open-incident count is).

## Flows that came out correct

1. **Normal night, FY mode, both destinations.** Tick: both due 23:00; candidates sorted NAS first
   (`tieRank`); NAS rows get lower ids, `NextRunnable` orders by id, one heavy worker. Rows: one QUEUED row per
   open year per destination, deadline due+budget, rewritten at the real start to min(start+budget, 06:00)
   (`startDeadline`, P215). Run: S1 order by night, S2 clock, first row RUNNING, S3/S4 one snapshot, S5 prepare,
   per year guards -> test write -> sync -> quick check -> (check night) full check -> terminal row with counts
   and detail; `OnRunEnd` in the same step (S7f) so a later power cut cannot lose the incident; S9 snapshot
   release, purge only with marker PASS and clock OK, NAS shutdown only when every row of the occurrence is
   terminal; S10 ping. No mail on a good night. Cloud starts straight after, with its own deadline to 06:00.
2. **First nights at the pilot.** Empty destination + `first_run` -> silent adopt (T5), marker written and read
   back, baseline set at the run start. Time-limit nights end PARTIAL first_upload: no mail, amber "first
   upload", counted as progress by the morning check. Populated root without marker -> BLOCKED AAM-DST-10.
3. **FY calendar.** 31 Dec 23:00 occurrence has no next-year pass; 1 Jan 05:00 maintenance creates the folder in
   the current folder's style; the 1 Jan 23:00 occurrence adds the order-2 pass. 31 Mar 23:00 rows are orders
   0 and 2 and can never retire anything, also when they run past midnight. From the first enqueue on 1 April
   last year is "active since 1 April", order 1, with a full comparison every night; a clean one retires it in
   the terminal transaction (`retirePrevFYInTx`), SKIPPED_FILES and quick-check-only passes do not. Not clean
   by 05:00 on 2 May -> held, AAM-FY-01 (P218 as built). Empty old year -> held at once, AAM-FY-04 (P185).
   Overlap 03-30: next year from the 30 March occurrence. Box off 30 March to 2 April: the 09:00 start runs the
   05:00 maintenance late (creates FY27-28), the missed 1 April occurrence ends MISSED budget, the night of
   2 April backs up the new year and takes the final backup of the old one (FY-10). `ExpectedPasses` reads the
   date at enqueue, the retire rule reads the row's own start, so no step depends on the service being up at
   midnight.
4. **Failures.** NAS down: 4 prepare attempts, every year FAILED with one transport retry 30 minutes later,
   the mail held until the retry ends, cloud runs regardless (CORE-8). Network drop: FAILED with retry. Locked
   files: rerun with exclude list -> SKIPPED_FILES, deletions applied (P70). Large deletion: applied, one
   critical mail per destination, year and night (P43, P164). NAS under 5 GiB: AAM-DST-11. Program disk under
   1 GiB: AAM-SYS-05 before the NAS is woken. Power cut: RUNNING rows -> ABANDONED "reboot" (not counted as a
   crash), retry after 30 minutes if the night's deadline has not passed, snapshot leftovers deleted from the
   ledger at start and at S3, NAS partials deleted before the next NAS sync. Crash: exit 8, SCM restart, same
   sweep with "crash", two crashes of one pass -> AAM-RUN-05.
5. **Settings.** `Config()` is live for source path, schedules, hours, FY dates and guards; destinations are
   built once at start (P227, the page says so). Risky keys (source, bucket, NAS path, guards) are refused while
   a heavy job runs. A run reads its config once (`b.cfg`). A new source without the year folder stops with
   AAM-FY-05; a different volume mails AAM-SRC-05.
6. **Off nights.** One night off: late-queued row ends MISSED budget, not counted as a time-limit night, the
   watchdog excuses it, no mail, dashboard red after 29 h. Weekend off: gap row for the earlier nights + late
   MISSED row, one AAM-SYS-03 the next morning listing the nights, nothing runs in the daytime, Monday night
   catches up and the missed weekly check runs then (P224).

## Verification of area findings (every HIGH and MEDIUM)

All five reports were present (`core.md`, `io.md`, `data.md`, `surface.md`, `lifecycle.md`). None has a BLOCKER.
Each row was checked against the snapshot code by me; "test" means I ran something.

| Finding | Verdict | Reason |
|---|---|---|
| SURF-01 HIGH: whole-folder mode status page permanently red | CONFIRMED | `web/view.go:189-194`: `heroFYLines` returns the current-FY line before the mode test; `buildHeroFY` evaluates it with `scope{fy:"FY26-27"}`; whole-folder rows have FY "", so rule 3 gives red "Not backed up yet" and `overallAnswer` takes the worst row. |
| CORE-1 MEDIUM: deadline written before the clock gate | CONFIRMED | `pipeline.go:182` calls `startDeadline` (which does `tx.SetDeadline`) before `clockStep` at `:211`. With a clock in 2020, `RunDeadline` stores 2020+budget; S2 defers with `not_before`; `startDeadline:264` then skips rows with `NotBefore != nil`, so after the clock is fixed `headBudgetGone` ends them MISSED. Needs QUEUED rows across a reboot with a dead battery; P231 calls that case a must. |
| CORE-2 MEDIUM: clock "OFF" stops year steps | CONFIRMED | Same as my E2E-05 (traced independently). |
| CORE-3 MEDIUM: tight loop outside the backup path | CONFIRMED | Same as my E2E-06; also true for `destoff.go` (`return true` with the row still QUEUED) and a failed `writeDefer` (`pipeline.go:452-455`). |
| IO-1 MEDIUM: probe reads one byte | CONFIRMED | `source/probe.go:41-48` reads `var b [1]byte`. This is tracker R1-11 (LOW, "plausible"); the reviewer's lock test makes it real. It applies only when the pass reads the drive (no snapshot). Result is PARTIAL with deletions not applied, not a false success. |
| IO-2 MEDIUM: live retry reuses the `_versions` stamp | CONFIRMED (mechanism), policy view below | `pipeline_pass.go:419` `versionsAt = p.live.syncStarted`, `:455` `VersionsDir(row.FY, versionsAt)`. The repair already has its own folder for exactly this overwrite (`repairVersionsDir`, R1-4). |
| IO-3 MEDIUM: Root owner not set | CONFIRMED | `winsys/acl.go:28-34` (`ACLRootArgv`: grant, `/inheritance:r`, `/remove:g`; the reviewer's line numbers are off) and `:37-43`; `setup/install.go:181-184` runs `EnsureDirs` then `ApplyRootACL`. No `/setowner` anywhere (`grep`); DPAPI is machine scope (`dpapi_windows.go:29`). Needs a non-admin who created `C:\ProgramData\AAM` before install; on a domain controller ordinary users cannot log on locally, so exposure at the pilot is small. Check the owner on install day. |
| DATA-01 MEDIUM: weekly report never covers Monday night | CONFIRMED | `report/period.go:43-51`: period Tuesday 00:00 to Tuesday 00:00, built on its last day at Monday 08:00 (`run.go:129-135`). A Monday 23:00 row falls in the period already mailed and before the next one starts. |
| DATA-02 MEDIUM: a failed report is never retried | CONFIRMED | `report/run.go:107-121` returns FAILED MAIL-01/02; `maintrow.go:118-130` ends the row with no retry; `HasRowsFor` stops a second row; `notify.go:424-427` drops class "mail". |
| DATA-03 MEDIUM: a row whose `OnRunEnd` failed is never alerted | CONFIRMED | `terminal.go:171-177`; `OnRunEnd` returns early at steps 1, 2, 4; Sweep reconciles ABANDONED rows only. Backstop exists for backups: the morning check reads rows, so a failed night is still mailed as AAM-SYS-03 (without the cause). |
| LIFE-001 MEDIUM: upgrade does not check the service stays up | CONFIRMED by reading | `setup/upgrade.go:380-396`, `startFresh` (`:405-413`) ends in `StartService`, no wait for RUNNING; a failed quick doctor is "warn" with `Exit: 0`. Not run on a box. Matters on Sunday (trial-box upgrade): check `sc query` and `aam doctor` by hand after it. |
| LIFE-002 MEDIUM: rollback can leave no aam.exe | CONFIRMED | `setup/rollback.go:102-111`: rename cur away, then `os.Rename(prev, cur)` with no undo. |
| LIFE-004 MEDIUM: re-run of install resets dashboard-edited settings | CONFIRMED as behaviour | `setup/answers.go:227` starts from `config.Default()`; `install.go:221-232` loads the old file only as the diff base (nothing is merged from it) and saves with a nil recorder. Decided by P197; the missing `config_changes` row and the lost recipients are the real gap. |
| SURF-02 MEDIUM: manual destination red | CONFIRMED | `view.go:448-454`: `schedule.Parse("manual")` fails, period 0, overdue after `max_hours + 2 h`. `manual` is provisional (P180); not on the pilot path. |
| SURF-03 MEDIUM: worker panics not recovered | CONFIRMED | `runner.go:197-207`: `Run` starts two goroutines with no `recover`; only `backupRun.run`/`closeOut` have one. A panic in audit, maintenance, report or Flush ends the process with Go's exit 2 and no log line; SCM still restarts it. |
| SURF-04 MEDIUM: doctor pings the healthcheck URL | CONFIRMED by reading, no v1 effect | `notify/healthcheck.go:85-88` sends HEAD to the base URL. No outside heartbeat is used in v1 (P228 c), so the URL is empty. |

### Findings from the tests on the real trial install (`docs/reviews/2026-12-04_production_review/user_scenarios.md`, branch user-scenarios)

| Finding | Verdict | Rating | Reason |
|---|---|---|---|
| U1 NFC/NFD twins: one file silently missing | CONFIRMED (test with the pinned rclone v1.76.0) | **HIGH**: the only proven path where a file is not backed up and every surface says success | Scratch repro, local to local, product flags: `rclone sync` exit 0, `errors:0`, one NOTICE line `Duplicate object found in source - ignoring`, 2 of 3 files copied. `rclone check` then reports every file `=` with exit 0, so **the quick check and the weekly full check cannot see it either**. `rclone/argv.go` sets no `--no-unicode-normalization` and nothing in `internal/rclone` reads the "Duplicate" line (`grep`). With `--no-unicode-normalization` added, all 3 files were copied (same test). Further runs in the same scratch folder: (a) flag added to a sync into the old 2-file destination: exactly one `Copied (new)`, no delete, 3 files; the next sync transfers 0. (b) `rclone check` **without** the flag against the complete 3-file destination still lists only 2 `=` lines, also with `--files-from-raw` naming all three; **with** the flag it lists 3. So the flag is needed on the check commands too: with a sync-only fix the quick check gets a listed file with no entry, which the R1-5 coverage rule turns into CHECK_FAILED on the night the twin is copied. (c) `rclone size` counts 3 either way. The same NOTICE exists for two folders. |
| U2 lone-surrogate names classed as locked | CONFIRMED by reading | MEDIUM | `guard/oddnames.go:19-27` knows only names ending in a dot or space; `skiperrors.go` takes "failed to open source object" as a locked-file candidate; the probe cannot open the name either, so the rerun is refused or the path is listed as locked. The pass is PARTIAL AAM-RUN-02 every night and rclone applies no deletions for that year on that destination while the file exists. Not silent (see U5). |
| U3 a file named `NUL` fails on the NAS | CONFIRMED by reading | LOW to MEDIUM | Reserved device names are not in the bad-name rule; the error is on the destination side, so no rerun. Same lasting effect as U2 on the NAS only. Such a file can only be made through a `\\?\` path. |
| U4 AAM-DEL-01 never closes | REJECTED as a defect; works as written | note | `notify/runfacts_io.go:235-249` (`closeDeletionNotices`): the notice of a night is closed, note "notice_done", by the first row of the same destination and year on a **later night**; tonight's stays open on purpose so a retry does not mail again. The test looked on the same night. No RESOLVED mail is by design (`notify.go:165-172`: "a one-off event, not a lasting state"; `shouldSendResolved` has no "deletion"). If the owner wants a RESOLVED mail for deletions, that is a new decision against P164's wording, not a bug. |
| U5 PARTIAL (AAM-RUN-02) with no mail | Intended, CONFIRMED | note | `faults/mailpolicy.go:81`: "C1 warning; a destination with no good run is mailed by the morning check, AAM-SYS-03 (P8)". `watchdog/decide.go:557-559` counts a PARTIAL-with-errors pass as "an attempt that did not progress", so the 07:00 check mails. The trial used hand runs in the evening, before any morning check. Weak point: the mail says "Backup overdue" and does not name the files. |
| Alternate data streams not copied; junctions and symlinks not followed (`--skip-links`) | CONFIRMED (`argv.go:141-143`) | document | Both are silent. Put them in the client guide and RUNBOOK ("what is not backed up"). |

## Owner policy views

**IO-2 (live retry and the `_versions` stamp, P175).** Give the live retry its own stamp, as the repair has
(`repairVersionsDir`). "One `_versions` folder per night" (ARCHITECTURE s6 d6) is a tidiness rule; "every changed
or deleted file stays recoverable for 90 days" (CORE-6, SAFE-6) is a requirement, and where they collide the
requirement wins. The same reasoning already won for the repair (R1-4). The skip rerun can keep the night's stamp:
it reads the same snapshot, so it never moves a file twice. This is a bug fix inside P175, not new behaviour, so
it fits the freeze (P217). It needs a lost snapshot plus a file that changes twice in one run, so it can wait for
v1 final; it does not gate the pilot.

**CORE-8 (Run now cut at 06:00).** Today a press at 05:30 gets 30 minutes and a press at 06:01 gets the full
budget and runs through office hours. That is inconsistent, and P86 ("Run now works in the daytime") says a
person's press is honoured. My view: a manual run is limited by its budget alone; the 06:00 stop (P215, CFG-3) is
a rule for scheduled and catch-up runs. One line in `startDeadline` (`pipeline.go:279-283`). Keep it LOW and
after the pilot: nobody presses Run now at 05:30, and at 05:59 the result is a visible MISSED row, not a false
success. If the owner prefers the strict reading (nothing new may start work that crosses 06:00), then the page
should refuse the press between about 05:00 and 06:00 with a sentence, instead of writing AAM-RUN-03.

## Ranked list

**Before the Monday 2026-12-07 pilot (FY mode)**

1. **U1 (NFC/NFD twins).** Add `--no-unicode-normalization` to every rclone command that walks the tree (sync,
   size, quick check, full check, repair, audit, restore) and prove it on the trial box on Sunday, when the pilot
   build goes there anyway (P250): the café twins must both reach the NAS and the real bucket, a second night
   must copy nothing, and the weekly check must pass. An existing destination is safe: names are stored as they
   are, so only the missing twin is copied. The flag must go on the check commands as well as the sync (see the U1 row, b). If it cannot be
   proven by Sunday night, ship the fail-closed half instead: count the NOTICE "Duplicate object/directory found
   in source - ignoring" as an error line. Be clear what that gives: rclone still exits 0, so the pass becomes
   FAILED "unproven" AAM-TOOL-04 (`classifyExitZero`), mailed once, every night until someone renames one twin;
   the mail says "tool result could not be trusted" and names no file unless the object of that line is also put
   in the row detail. It is honest but not friendly, so the flag is the fix to aim for. Do not go to the client
   with neither.
2. **E2E-01 install-night control (no code).** For the current year on NAS and cloud: files copied or files at
   the destination above zero; the destination folder is the client's own year folder; `source.path` is the
   folder that holds the year folders. Without it the pilot can be green and empty.
3. **Install-day checks (no code):** clock within 5 minutes of internet time and the domain time source known
   (E2E-05/CORE-2, TIME-6); owner of `C:\ProgramData\AAM` is SYSTEM or Administrators (IO-3); after the Sunday
   upgrade of the trial box, `sc query AamBackup` RUNNING after two minutes and `aam doctor` clean (LIFE-001).
4. Tell the client in writing what is not backed up: alternate data streams, junctions and links, names ending
   in a dot or space, look-alike year folders, anything outside the year folders (P242).

The 2.0.3 branch has gained 573e1d7..f5c161a (UI-M1, L1, L2, L3, L6) after the snapshot. I did not review those
commits; they need the normal gates (`tools\ci.ps1`) and one look at the diff before the pilot build is cut.

**For v1 final (~2026-12-18), in this order**

1. E2E-05 / CORE-2 (year steps on a clock 5 to 59 minutes off): must be in before 1 January.
2. E2E-03 (report nights with two open years) and DATA-01 (Monday night in no weekly report): before 1 January
   and before the client starts trusting the Monday report.
3. E2E-01 code fix (no green "Protected" for an empty current or old year).
4. CORE-1 (deadline under an unchecked clock; P231 says backward clocks are a must).
5. E2E-06 / CORE-3 (tight loops) and SURF-03 (worker panics with no log): stability on the domain controller.
6. U2, U3 (bad-name classes: invalid UTF-16 and reserved device names join the AAM-NAM-01 path, so they are
   skipped, named and mailed once, and deletions go on) and IO-1 (probe reads to the end).
7. IO-2 (own stamp for the live retry).
8. DATA-02 (retry a failed report), DATA-03 (reconcile rows with no incident at start), E2E-07, E2E-08.
9. LIFE-001, LIFE-002 (upgrade and rollback safety: needed before the v1 final is shipped as an upgrade, so in
   practice near the top of the build order), LIFE-004 (record the change and print the changed keys), IO-3
   (`/setowner`).
10. Whole-folder mode set, before that mode is offered to any client: SURF-01, E2E-02, E2E-04, E2E-10, issue #19.
11. Notes and small fixes: E2E-09, E2E-11, E2E-12, E2E-13, CORE-8, SURF-02, SURF-04, U4 (decision only), U5
    (name the files in the morning mail).

**Go / no-go**

**GO for the pilot in FY mode, conditional on item 1 (U1) and items 2 and 3 above.** No reviewer found a
BLOCKER, and the backup path itself held in every trace: guards, sync, classification, verification, year
rollover, restart handling. The trial-box tests agree: long paths, locked files through the snapshot, bad names,
large deletion and crash restart all passed. U1 is the exception that matters: it is rare (two names in one
folder that differ only in Unicode form, typically files that came from a Mac or a zip), but it is silent, it
survives every check the product has, and the fix is one flag that I ran successfully. I would not install at a
client without either the flag proven on the trial box or the duplicate line made a failure.

NO-GO for offering whole-folder mode to any client until SURF-01, E2E-02 and E2E-04 are fixed.

## Files read fully

`core/sched/tick.go`, `core/sched/jobs.go`, `core/runner/runner.go`, `occurrence.go`, `budget.go`, `pipeline.go`,
`pipeline_pass.go`, `pipeline_check.go`, `finish.go`, `terminal.go`, `retry.go`, `sweep.go`, `fystate.go`,
`yearfolder.go`, `queue.go`, `lock.go`, `destoff.go`, `maintrow.go`, `locked.go`, `decision.go`, `measure.go`,
`clockgate.go`, `core/schedule/window.go`, `due.go`, `overlap.go`, `mode.go`, `clockahead.go`, `stamps.go`,
`core/fy/final.go`, `passes.go`, `finalcheck.go`, `fy.go`, `monthday.go`, `resolve.go`, `folders.go`,
`core/maint/fyactions.go`, `maint.go`, `core/guard/decide.go`, `g1.go`, `targetguard.go`, `large_deletion.go`,
`runrules.go`, `core/status/status.go`, `closes.go`, `core/target/target.go`, `treerule.go`,
`core/verify/fullcheck.go`, `finalclean.go`, `checkdue.go`, `core/faults/mailpolicy.go`, `rclone/pass.go`,
`classify.go`, `notify/notify.go`, `runfacts.go`, `runfacts_io.go`, `lastgood.go`, `config/validate.go`,
`diff.go`, `save.go`, `defaults.go`, `destmode.go`, `app/lifecycle.go`, `report/gaps.go`, `web/h_status.go`,
`cli/cmd_status.go` (the print part), `source/probe.go`, `core/guard/oddnames.go`, `report/period.go`.

Skimmed (the parts on the traced paths): `rclone/argv.go`, `core/fy/names.go`, `core/faults/catalog.go`,
`store/runs.go`, `store/watchdog_reads.go`, `watchdog/decide.go`, `watchdog/watchdog.go`, `report/model.go`,
`web/view.go`, `web/h_settings.go`, `web/banners.go`, `web/prompts.go`, `app/app.go`, `clockcheck/check.go`,
`nas/smb.go`, `nas/versions.go`, `cloud/gcs.go`, `cloud/local.go`, `runlog/rundir.go`, `core/verify/manualcheck.go`, `report/run.go`, `rclone/skiperrors.go`, `rclone/transport.go`, `rclone/evidence.go`, `setup/install.go`, `setup/upgrade.go`, `setup/rollback.go`, `setup/answers.go`, `winsys/acl.go`, `notify/healthcheck.go`.

Not read (left to the area reviewers): `rclone/exec.go` and the log parsers, `core/snap`, `winsys`,
`core/clockwatch`, `core/audit`, `nas/wake.go`, `nas/shutdown.go`, `mail`, `setup`, `restore`, `support`, `doctor`,
`store/db.go`, `store/backup.go`, `web` auth and handlers other than status and settings.

COVERAGE: 66 files read fully, 32 skimmed
