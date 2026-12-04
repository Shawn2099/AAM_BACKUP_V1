# Design review: P224, P225, the P219 restart fixes, P73 under P223

2026-12-04. Read from the code on `aam-rclone-go` (4eacad0) and the uncommitted work in the worktrees of `fix-restart-p219` and `p224-p225-offnights`. Nothing was built or run. Each claim names the code it rests on.

## Summary

| Change | Worth it for v1? | Risk | Effort | Recommendation |
|---|---|---|---|---|
| A. P224: missed check night moves to the next night | Yes | Low | Small (1 pure rule, 1 runner input, simulator calendar) | Build, with the first-backup exclusion and the history fix below |
| B. P225: no mail for 1 off night, one mail for 2 or more | Yes | Medium (touches the morning check, P8) | Medium (watchdog pure rule, 1 store read, 1 notify line) | Build as "nights not attempted", decided from due times and rows |
| C1. Preshutdown gives ABANDONED "stop" | Yes, low value under P223 | Low | Done in the worktree | Merge; it is partial (B7) and C2 covers the rest |
| C2. A run cut by a reboot is not a crash | Yes | Low | Done in the worktree | Merge with one cap added (below) |
| D. P73: no daytime backup after a 09:00 boot | Already true | None | Tests and one doc line only | No product change. The Haiku reading was wrong |

Feature freeze (P217): A and B are owner-approved exceptions. C is a fix of P219-1 and R4-14. D adds nothing.

## What happens today at a 09:00 boot after off nights (facts for A, B, D)

1. The first tick runs 3 minutes after the start (`sched.StartupGrace`). `evalRow` (`core/sched/tick.go`) takes `schedule.Latest`, which is last night 23:00, and queues that occurrence with `DeadlineAt = due + budget`.
2. `schedule.Between` excludes both ends. One off night gives **no gap row**. k off nights give one gap row (MISSED "gap", `missed_count = k-1`, year "") plus last night's occurrence.
3. The heavy worker picks the occurrence. `backupRun.startDeadline` (`core/runner/pipeline.go:251`) sets the deadline to `schedule.RunDeadline(window, ref = scheduled_for, start = now, budget)`, which is never later than the 06:00 after the scheduled time. `headBudgetGone` is then true for every row, so every pass ends **MISSED "budget" (AAM-RUN-03) with no start**. No clock gate, snapshot, NAS wake or rclone runs.
4. The watchdog task also runs at boot. Its morning check (`watchdog.morningCheck`, `EvaluateDest`) is the first pass after 07:00. If it runs before step 3 it finds no row and mails AAM-SYS-03. If it runs after, the MISSED budget row counts as progress and nothing is mailed, however many nights were off. Today the result is a race.
5. Maintenance, the weekly report and the monthly report are light rows. They skip the head check (`headBudgetGone`) and **do run at boot**, late.

## A. P224: the missed check night

**Worth it: yes.** With a Friday-to-Monday shutdown both check nights (NAS Saturday, cloud Sunday) are missed every week, so today no full check would ever run. The change is one pure rule.

**Design.**

1. `core/verify/checkdue.go` `FullCheckDue`: the builder's change is right. With no record in `[last check night, tonight)` return `true, DueMissedNight ("check_missed")`.
2. **Add the first-backup exclusion (answer to the builder: yes).** P224 is about a check night that was missed. A destination and year with no backup row on or before that night had no check to miss. Add one input, `FullCheckDueInput.FirstRow time.Time`: the oldest `scheduled_for` among the earlier rows of this destination and year that the runner already loaded (zero when none). The missed-night branch applies only when `FirstRow` is set and `NightDate(FirstRow) <= last`. Without it a new install, every lane's night 1 and every new year folder run an extra full check.
3. `core/runner/pipeline_pass.go` `fullCheckHistory`: return the records and `FirstRow` from the same `BackupRowsNewestFirst(…, 20)` call (all rows except the row itself). **On a read error return "history unknown" and make the runner skip the catch-up**: today nil means "no retry"; with the new rule nil would mean "check due". Keep the old meaning. If all 20 rows are newer than the last check night, `FirstRow` is newer too and the catch-up is skipped, which is the safe side.
4. No store, config or status change. `detail.full_check_due` carries the new reason.
5. Docs: replace the "14 days" bullet in ARCHITECTURE section 12; close R2-7.

**Interactions.**

| Case | Result |
|---|---|
| At most once | Any finished record ends the owed state until the next check night. "Week" here means check night to check night. A Friday catch-up is followed by the regular Saturday check (two NAS checks in two nights). See the owner question. |
| AUDIT_INCOMPLETE, backup not good | Unchanged: the record says so and the next night retries (`DueRetryIncomplete`, `DueRetryWaited`). A catch-up night whose pass ends before the check step leaves no record and stays owed. |
| Two open years | History is per destination and year. Each year is owed on its own. The old year's pass already checks every night (P84); its records count as finished. A year opened after the last check night is excluded by `FirstRow`. |
| Destination off, then on | Older rows exist, so the first night back runs the check. This matches P165's manual rule. |
| "Run now" | Still never a check night on a scheduled destination; manual rows stay out of the history. |
| Friday-to-Monday pattern | Both catch-ups land on Monday night. The NAS check must fit in the NAS's 3 hours and the cloud check in the rest (P120). With much data one ends AUDIT_INCOMPLETE and retries on Tuesday. Self-correcting; watch it in the 14-night data. |

**Tests.** Table cases in `core/verify/checkdue_test.go`: no record with an older row (due), no record and no older row (not due), row exactly on the check night, catch-up finished then next night (not due), catch-up incomplete (retry). Through the runner (`core/runner` with the fake rclone): Saturday off, Sunday NAS pass carries `full_check` with `full_check_due = check_missed`, Monday pass carries none; a first-ever pass on a Wednesday carries none; an unreadable history gives none.

## B. P225: missed-night mail

**Worth it: yes.** Today's result is a race (fact 4), and a normal single off night can mail. The rule must not depend on whether the tick or the watchdog ran first.

**Design: decide from due times and rows, in the watchdog (the owner of the morning check).**

1. Pure, `watchdog/decide.go`. A night (due time D) is **attempted** when a row of the destination has `started_at` in `[D, next due)`, or is RUNNING or QUEUED with the service alive, or is MISSED "budget" for D and was **queued in time**. It is **not attempted** when there is no row, only a gap row, or only late-queued MISSED budget rows.
2. "Queued in time" is `enqueued_at` before that night's stop: `schedule.RunDeadline(DefaultWindow, D, D, 24h)`, which is the 06:00 after D. Do not use the stored `deadline_at`: the tick writes 02:00 for the NAS and `startDeadline` rewrites it. This keeps P201 for a cloud pass that starved behind a long NAS run.
3. New pure function `OffNights(dest, now, floor) []time.Time`: walk back from `LastDue`, at most 14 dues, while the night is not attempted and D is after `floor`. `floor` is the tick's own floor: the later of `installed_at` and `schedule_changed_at:backup:<target>`. Without it, nights while a destination was switched off would be listed.
4. `EvaluateDest` result: 0 off nights, today's verdict unchanged. Exactly 1 with the server off (the watchdog's previous pass, `State.LastRun` read before this pass updates it, is older than the due time; owner question 3), **not missed, no mail**, `Why` says "one night not run; next night catches up (P225)", and it is not added to `MissedDue`. 2 or more, missed, with the nights carried in `DestResult`.
5. `morningCheck` reads rows from 14 dues back (`store.BackupRowsSince` with the older time) and the floor (`GetTime`). `RunRow` gains `EnqueuedAt`. `EvaluateDest` already filters its own checks by `due`, so older rows do not change them; a table case must prove it.
6. Mail: `MissedVars` puts the nights into the existing `last_good` phrase ("nights not run: 4, 5, 6 Dec"). No new template, fault code or variable. It stays AAM-SYS-03 through notify, key `keyMissed`; `raiseOnce` sends nothing on mornings 3 and 4 while the incident is open (P164). The direct fallback mail uses the same code.
7. **`notify/runfacts_io.go` `timeLimitNights`: a late-queued MISSED budget row is not a "limited" night.** Otherwise three single off nights in a row send AAM-RUN-03 ("3 nights without a full night") on morning 3, after AAM-SYS-03 on morning 2: two mails for one cause. Put the "queued in time" test in `core/schedule` (L0) so `watchdog` and `notify` share one definition.
8. No change in `core/sched` or `core/runner`. The gap row and `missed_count` stay as they are; the dashboard and reports already show MISSED rows, so "the dashboard always shows missed nights" holds.

**Interactions.**

| Case | Result |
|---|---|
| Gap row (`missed_count`) | Not read by the rule. It covers only k-1 nights and is written after the watchdog's boot pass. |
| P201 per-year check | Unchanged for attempted nights. An off night has no year rows or only late ones, so years are not named. |
| Clock pause (CLK) | Pause before 23:00: the tick queues nothing, so paused nights look like off nights. Morning 1: no SYS-03 (AAM-CLK-03 was already mailed). Morning 2: one SYS-03. Pause after the run was queued: the runner's clock gate holds it and it ends MISSED budget, queued in time, so it stays progress as today. |
| Destination off | Not in the check. After switching on, the floor stops the walk. |
| Server off versus service down, server on | The rows cannot tell them apart. A stopped or frozen service, a paused clock and an unreadable database have their own mails (AAM-SVC-01, SVC-03/04, CLK-03). Two cases have none and would slip from morning 1 to morning 2 if treated alike: a service set to disabled or manual by hand, and a service that runs but queues nothing all night (the tick only logs an `evalRow` or enqueue error). `State.LastRun` (the watchdog's previous pass) can tell them apart with no new state: the server was off only if the previous pass is older than the due time. It fails for a boot between the due time and 07:00, which then mails as today. See owner question 3. |
| Boot between 00:00 and 07:00 after 2 or more off nights | Last night is then attempted, the streak is 0 and no mail lists the earlier nights. Rare under P223. Accepted; the weekly report shows them. |
| Weekend | Monday at boot: one SYS-03 listing Friday, Saturday, Sunday. After Monday night's good run: one RESOLVED mail. So an every-weekend shutdown gives two mails a week. This follows from "a weekend included" and P164. |
| A run cut at shutdown | That night is attempted (it started). It keeps today's mails (AAM-RUN-04 at the next start, and SYS-03 if no year progressed). |
| Dashboard and reports | An off night shows as MISSED "budget" (AAM-RUN-03, "ran out of time"). The wording is wrong for an off server. Text only; later (UI.md). |

**Tests.** Table cases in `watchdog/decide_test.go`: 1 off night with no rows; the same after the tick wrote late budget rows (same answer: proves the race is gone); 1 not-attempted night with a watchdog pass during the night (mailed as today); 2 and 3 off nights with and without the gap row; cloud MISSED budget queued in time behind the NAS (still progress); a FAILED started night (today's verdict); floor inside the walk; 14-night bound. Through the real path (`app` composition with the fake clock, as `p219_restart_test.go` does): stop Friday 17:00, start Monday 09:00, run the watchdog pass both before and after the first tick, expect one SYS-03 naming three nights each time and no RUN-03 mail; one off night, expect no mail; three single off nights, expect one SYS-03 and no RUN-03.

## C. Restart fixes (worktree of `fix-restart-p219`, uncommitted)

**C1, preshutdown: yes.** Value is low under P223 (shutdowns come at 17:00, when only a "Run now" could be running) but the change is small and built. `golang.org/x/sys v0.49.0` has `svc.PreShutdown` and `AcceptPreShutdown` (checked in the module cache). The 30-second stop fits the 180-second default. It is partial: tracker B7 says a stop in the early phases still records "crash". C2 covers that when the stop was a shutdown, because the next start is a new boot.

**C2, reboot is not a crash: yes.** The design is right: `Sweep` picks the reason per row (`AbandonRunningBy`), "reboot" when `winsys.DifferentBoot(run.BootID, r.d.BootID)`, and `CountAbandoned` counts "crash" only. The import (`runner` to `winsys`) goes downward. The only product code that reads the reason "crash" is the count in `store/runs.go` (grep over `internal` and `cmd`, tests included); notify maps any ABANDONED row to AAM-RUN-04. Existing tests pass "crash" to `AbandonRunning` themselves, and the simulator's "crash" event kills only the service, which stays the same boot.

| Point | Finding |
|---|---|
| Boot id rounded to the minute | Handled: `DifferentBoot` needs more than `BootIDTolerance` (120 s) and treats an unreadable value as "same boot", so the safe reading (crash) wins. |
| Clock step over 120 s inside one boot | The boot id is `now - uptime`, so it shifts. A real crash after such a step is labelled "reboot" and gets one more retry. Bounded by the deadline, Windows' 3 restarts and the watchdog's one start per 24 hours. Accept; write it in the comment. |
| **Correction: reboot loop caused by the backup** | "reboot" rows are no longer capped, so a backup that takes the machine down is retried 30 minutes after every boot until 06:00, every night. Add a second limit in `Sweep`: AAM-RUN-05 also when crash plus reboot rows of one pass reach 4. One more count in `store/runs.go`. Two reboots still keep the night, which is what P219-1 asks. |
| Past the deadline | A "reboot" or "stop" row found at 09:00 gets no retry (`BudgetGone`) and AAM-RUN-04 is mailed at once. Correct: it is a real interrupted run, and P225 says other failures keep their mails. Add this as a test. |
| `executeSeams` | A package variable in production code for tests. Acceptable; keep it unexported and zero in release builds. |

**Tests (some are in the worktree already).** Through `app`: preshutdown during a run ends ABANDONED "stop"; power cut then start with a new boot id gives "reboot" and a retry; two such cuts in one night still retry; the fourth trips RUN-05; a crash with the same boot id twice trips RUN-05 as before; boot ids 60 s apart count as the same boot.

## D. P73: nothing runs in the daytime after a 09:00 boot

**Settled: already guaranteed for scheduled and catch-up runs.** Facts 1 to 3. The catch-up occurrence is *queued* within minutes of boot, which is what the Haiku check saw, but it ends MISSED "budget" in the head check and starts nothing. `RunDeadline` never returns a time later than the 06:00 after the scheduled time, `cloud.max_hours` and `nas.max_hours` are validated to 1..23 (`config/validate.go`) so a scheduled row always has a deadline, and a retry row keeps its occurrence's deadline (`startDeadline` skips rows with `not_before`; `Sweep` writes no retry past the deadline).

| Case | Result |
|---|---|
| "Run now" (P86) | Unchanged: `ref = now`, so it runs at any hour. |
| Boot at 03:00 | Last night's run starts and stops at 06:00. Correct. |
| Schedule set to a daytime hour | Runs in the daytime by the user's own setting. Not a boot problem. |
| A cloud "Run now" in whole-drive mode cut by a shutdown | The manual row has no deadline, so `Sweep` retries it 30 minutes after the next boot, in the daytime. FY mode (the client) sets a deadline and is not affected. It is a retry of a manual run. Later. |
| Light jobs | Maintenance and reports do run at boot (fact 5). They are light and are meant to. |

**Do:** no product change. Add one test through `sched.Tick` and the runner with a spy on the rclone starter: last row Sunday night, clock at Tuesday 09:00, expect MISSED "budget" rows with `started_at` empty and zero rclone starts; then 23:00 runs normally. Fix the stale line in ARCHITECTURE section 3 ("catch-up at any hour, and budget counted from the scheduled time").

## Simulator expectations

**Livebox lanes** (`internal/livebox`).

- `calendar.go:323` plans `FullCheck` from `verify.IsCheckNight` only, and `oracles_rows.go` `matchFullChecks` reports a `full_check` on any other night as a violation. The calendar must plan through the same rule (`verify.FullCheckDue` with the planned history), or every lane day after a missed check night fails.
- With the first-backup exclusion a healthy lane has no changed row. Without it, night 1 of every lane changes.
- The lane calendar (`livebox/calendar.go`) has no server-off or restart day; the `-lb.faults` days in `app/livebox_faults_test.go` were not read one by one, so check them for a fault on a Saturday or Sunday night. Add one short lane, or days in an existing one: one off night (no mail), a weekend (one SYS-03, one RESOLVED), and a check night inside the off period.

**L20** (`tools/harness/l20_calendar.py`, branch `l20-two-year`). The sim judge reads statuses and mails, not `full_check`, so P224 changes run length and detail, not verdicts.

| Row (weekday) | Today | After |
|---|---|---|
| 2026-12-04 (Fri), night 1 | no check | Same, only with the exclusion |
| 2026-12-13 (Sun) | NAS back after Saturday's failed check night | NAS full check that night (P224) beside the cloud's regular check; `cloud="any"` stays |
| 2027-03-12 (Fri) | `mails=["?"]` | Exact: AAM-SYS-03 at boot naming 9 nights for both destinations (3 to 11 March), the late weekly report of 8 March, both full checks that night (Saturday 6 and Sunday 7 March were missed), and `~RESOLVED:AAM-SYS-03` in the same row (the watchdog resolves it on its first pass after the good run, as rows 2026-12-13 and 2028-07-07 already have it). 2027-03-13: regular NAS check again |
| 2027-05-03 (Mon) | NAS back | NAS full check that night |
| 2027-11-01, 2027-11-22 | destination switched on again | Full check on the first night back; no SYS-03 (floor) |
| 2028-01-02 (Sun) | `mails=["?"]` | Exact: SYS-03 naming 30, 31 December and 1 January, the late monthly report, NAS catch-up check (Saturday 1 January missed) beside the cloud's regular one; the new FY28-29 folder gets none; `~RESOLVED:AAM-SYS-03` in the same row |
| 2028-01-17 (Mon) | `budget`, no mail | Same statuses and no mail. The note changes: boot 05:58 plus 3 minutes is after 06:00, so it is one off night (P225), not "progress" |
| 2028-02-24 (Thu) | `mails=["?"]` | Exact: SYS-03 naming 21, 22, 23 February and `~RESOLVED:AAM-SYS-03` in the same row. No check night was missed |
| 2028-07-07 (Fri) | NAS back | NAS full check that night, and the regular one on Saturday 8 July |
| Power cuts (2026-12-09, 2027-02-09, 2027-04-12, 2027-10-06, 2028-03-10, 2028-10-20) | swept as "crash" | Reason "reboot" (C2). Statuses and mails unchanged |
| NAS-unreachable rows (`~AAM-SYS-03`) | | Unchanged: those nights are attempted |

## Other parts of the off-nights pattern

| Item | What happens | Rating |
|---|---|---|
| Maintenance 05:00, server off at 05:00 every day | The 05:00 row is queued at boot and runs late (light job, no MISSED). Database backup, purge and the year checks then run at about 09:03 each day | Fine as is |
| Weekly report (Monday 08:00), monthly (1st, 08:00) | Sent at the next boot; only the latest missed one is sent; the period comes from the scheduled time | Fine as is |
| 1 April year step | Passes are derived from `now` when the occurrence is queued, and maintenance runs at boot, so the step happens on return. L20 plays it at New Year only | Later: add a server-off span across 1 April to L20 |
| 1 May deadline (P84, P218) | `checkDeadline` uses the maintenance run's `now`. With the server off at 05:00 on 1 May, maintenance runs at 09:03, after `FinalDeadlineAt` (06:00). The old year is held and AAM-FY-01 mailed that morning; P218's extra night of 1 May does not happen. This is P84 as first written, and "7 more days" still works. Off on 1 and 2 May: the hold comes at the first boot | Fine as is; write one line in RUNBOOK |
| Server off for many days | No mail while it is off: P225's mail comes at the next boot. Only the optional outside heartbeat (P100) notices | Known limit; fine as is |
| Server off most nights | After the one SYS-03 nothing more is mailed: the incident stays open, SYS-03 is not critical, so no 7-day reminder. Only the weekly report lists it | Owner question |
| Watchdog and reboots (P94) | The watchdog waits 16 minutes (`StoppedGrace`) before it starts a stopped service, so the automatic start at boot goes first. That Windows recovery counts only unexpected exits, not a shutdown, is general Windows behaviour and was not read from code | Fine as is; confirm on the trial box when a reboot is allowed |

## Owner questions

1. **Server off most nights.** After the single P225 mail, should a reminder follow while no backup has run? Options: (a) no, the weekly report is enough; (b) mark AAM-SYS-03 critical so the existing 7-day reminder applies. Recommended: (b), a one-word catalog change, if the owner agrees that "no backup for a week" is critical.
2. **"At most one full check per week" (P224).** As designed, a catch-up on Friday is followed by the regular check on Saturday. Options: (a) accept, one check per check-night cycle; (b) skip the regular night when a check finished in the last 6 nights. Recommended: (a). It is simpler and the cost is only time in the night window.
3. **One missed night with the server on (P225).** P225 names nights missed because the server was off. Options: (a) treat every not-attempted night alike: simplest, but the two cases in section B are mailed a day later; (b) suppress the single-night mail only when the watchdog's previous pass (`State.LastRun`) is older than the due time, so a night missed with the server on is mailed on morning 1 as today. Recommended: (b). It is one comparison in the pure rule and keeps P8 for everything P225 did not name.
