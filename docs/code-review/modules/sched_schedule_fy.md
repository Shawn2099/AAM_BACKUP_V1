# Code review: internal/core/sched, internal/core/schedule, internal/core/fy

Mode: read-only review. No code was changed and no tests were run. All findings come from reading the code against the specs.

## Scope

Code reviewed:
- `v2/internal/core/sched/tick.go` (333 lines), `jobs.go`, `heartbeat.go`, `tick_test.go`
- `v2/internal/core/schedule/spec.go`, `due.go`, `overlap.go`, `spec_test.go`, `due_test.go`, `due_property_test.go`
- `v2/internal/core/fy/fy.go`, `fy_test.go`

Specs:
- `docs/v2-lean/plan/02_MODULE_SPECS/08_sched_tick.md` (sections s3, s6.1 to s6.6, s8, s10, s13, s14)
- `docs/v2-lean/plan/02_MODULE_SPECS/06_schedule.md` (s3, s6.1 to s6.6, s13)
- `docs/v2-lean/plan/02_MODULE_SPECS/05_fy.md` (s2, s3, s5, s6.1 to s6.10, s13)

Supporting code read to check the findings: `v2/internal/core/runner/occurrence.go` (EnqueueOccurrence, FirstUploadState), `v2/internal/store/runs.go`, `settings.go`, `decisions.go`, `configchanges.go`, `v2/internal/app/app.go` (Uptime and Sched wiring), `v2/internal/buildinfo` (TS).

Repository facts checked by grep over `v2/` (non-test Go files):
- Nothing imports `aam/internal/core/fy` outside its own package and tests.
- `ExpectedPasses`, `EffectivePrev`, `OnGoodRun`, `OnDeadline`, `OnExtend`, `OnRetire`, `FoldersToCreate` do not exist in the repo.
- `store.ExpireDecisions` exists (`store/decisions.go:183`) but is never called by the tick.
- `RecordConfigChange` (the only writer of `schedule_changed_at`) has no production caller.

## What matches spec

- **Schedule grammar (06 s6.1).** Checks P1 to P9 run in the spec order, with the exact messages and the 40-rune truncation (SCD-012 has a test). Uppercase is checked before the spacing check. Monthly day is limited to 1 to 28 with no leading zero. `String()` round-trips.
- **Latest / Next / Between (06 s6.3 to s6.5).** Daily, weekly and monthly math is correct, including the weekly wrap and the monthly year wrap (Latest returns Dec 1 for Jan 1 08:29). `Between` is strictly exclusive at both ends. Leap February counts are correct (SCD-028). The 10-year count is correct (SCD-029, 3653).
- **Windows / FirstOverlap (06 s6.6).** Windows are half-open, so touching windows do not overlap (SCD-042). The 400-day span and the pre-reference start are as the spec says.
- **FY math (05 s6.1, items 2 to 5).** `Of` uses IST and the April 1 boundary. `Name`, `Parse` (including FY99-00), `Start`, `End` and `Contains` match the spec. Caveat: FY-002 to FY-004 are only partly tested (see T10).
- **Tick order (08 s6.3).** Heartbeat first, then grace, then maintenance flag, then holds, then candidate evaluation, then ascending-due enqueue with job-table order on ties.
- **Grace (08 s6.2, s6.3 step 2).** Uses `Uptime() < StartupGrace` (strict, so 3m00s is evaluated, TCK-003). Uptime is `nowFn().Sub(startTime)` in `app.go:155`. With the default `time.Now` this keeps the monotonic reading, so it is not wall clock.
- **Maintenance flag (08 s6.5).** Fresh iff `age < 2h && age > -2h`. Missing file means no flag. Other Lstat errors are logged and treated as no flag. Unparsable `created_at` falls back to mtime.
- **Heartbeat (08 s6.3 step 1).** Writes `heartbeat.tmp` and renames it. A failure is logged and the tick continues (TCK-002).
- **Core floor and due rules (08 s6.4 steps 4 to 6).** `!due.After(floor)` is skipped (TCK-012). Existing rows for `due` are not re-enqueued (E-16). `due <= last` is skipped (EC-TCK-2, the backward-jump rule).
- **Gap (08 s6.4 step 7).** `from = max(last, floor)`. `Between(from, due)` gives one gap row with the first missed time and the count (TCK-016 and TCK-017 arithmetic). Light jobs get no gap row (EC-TCK-3).
- **Budget and deadline (08 s6.4 step 8).** `deadline = due + budget`, or nil when the budget is 0. First-upload budget of 10 h is applied to `backup` rows with a target (`tick.go:278-282`).
- **Job table (08 s6.1).** Rows, workers, budgets and `HasMissed` match the table in `jobs.go`.
- **Panic recovery (08 s6.2 step 2).** `safeTick` recovers and logs.
- **Candidate ordering (08 s6.3 step 6).** Sorted by `due`, then table index (`tick.go:180-185`).

## Findings table

| ID | Severity | File:line | Summary | Spec section | Confidence |
|---|---|---|---|---|---|
| T1 | Important | `v2/internal/core/sched/tick.go:301` | Backup and weekly_audit rows always enqueue the whole-drive pass `[{FY:"",Order:0}]`. The FY pass set, the previous-FY final copy and the FY settings init are never computed. | 08 s6.4 step 9 and step 11, 08 s6.1 "Pass set per job", 05 s6.2 | High |
| T2 | Important | `v2/internal/core/sched/tick.go:226-243`; `v2/internal/store/configchanges.go:52-54` | Schedule-change floor (F35) is never written at runtime. `RecordConfigChange` has no caller, so after a schedule edit a changed time can fire at once. | 08 s6.4 step 2, TCK-013, TCK-014, 08 s15 PROPOSED-ADD | High |
| T3 | Moderate | `v2/internal/core/sched/tick.go:227-228` | A DB read error on `schedule_changed_at` is ignored, so the floor falls back to `installed_at` for that tick. | 08 s6.4 step 2, 08 s10 "DB locked/busy" | High |
| T4 | Moderate | `v2/internal/core/sched/tick.go:310-326` | A DB read error on `installed_at` is treated like a missing key. The floor becomes the process start time, so gap rows for downtime before this process started are dropped. | 08 s6.4 step 2 (fallback only for absent or unparsable), 08 s10 | High |
| T5 | Moderate | `v2/internal/core/sched/tick.go:147-153` | Step 4 calls only `ReleaseDueHolds`. `store.ExpireDecisions` is never called, so OPEN `allow_deletes` decisions never become EXPIRED. | 08 s6.3 step 4, TCK-007 | High |
| T6 | Moderate | `v2/internal/core/sched/tick.go:230-231` | First-sight check tests "no scheduled rows" (`NewestScheduledFor(...,"scheduled")`), not "no rows at all" (`HasAnyRow`). With the setup manual first-upload row present, the floor is set at the first tick after install, and the occurrences before that tick are dropped without a gap row. | 08 s6.4 step 3 (HasAnyRow), 08 s3.1 (lists NewestScheduledFor) | Medium |
| T7 | Minor | `v2/internal/core/sched/tick.go:279` | `FirstUploadState` error is discarded. On a DB error the budget falls back to the normal max_hours instead of 10 h. | 08 s6.4 step 8, 08 s10 | High |
| T8 | Minor | `v2/internal/core/sched/tick.go:232-234` | Error from the first-sight `Store.Write` is discarded with `_ =` and not logged. The in-memory floor is used anyway. | 08 s6.4 step 3, 08 s9 (failures logged) | High |
| T9 | Moderate | `v2/internal/core/fy/` (missing `passes.go`, `final.go`, `folders.go`) | Only FY math exists. `ExpectedPasses`, `EffectivePrev`, `OnGoodRun`, `OnDeadline`, `OnExtend`, `OnRetire`, `FoldersToCreate`, `ActivationTime`, `NextActive`, `ParseMonthDay`, `DefaultDeadline` and the `Date` helpers are absent. | 05 s2, s3, s6.2 to s6.9, s13.2 to s13.5 | High |
| T10 | Moderate | `v2/internal/core/sched/tick_test.go`; `v2/internal/core/fy/fy_test.go` | Many spec test rules are not covered (see Details). | 08 s13, 05 s13 | High |

## Details

### T1 (Important): FY passes never computed; every backup and audit row is whole-drive

`tick.go:301`:
```go
Passes:       []runner.PassSpec{{FY: "", Order: 0}},
```
This line is used for every row, including `backup` cloud and nas and `weekly_audit`. The package does not import `fy` (repo-wide grep). `source.mode` is accepted as `fy` or `whole_drive` in `config/validate.go:54`, but the tick ignores it.

Spec: 08 s6.4 step 9 says backup and audit compute `e := fy.EffectivePrev(...)` and `passes := fy.ExpectedPasses(...)`, and pass `SettingsInit: e.Init` in step 11. 08 s6.1 says the pass set for backup and weekly_audit is `fy.ExpectedPasses`. 05 s6.2 defines the orders 0, 1, 2.

Failure scenario: source mode is `fy`. On 1 April the previous FY is still active. The tick enqueues only FY27-28 (order 0). No order-1 pass for FY26-27 is queued, so the final copy of the previous year is never taken and its state never changes. The same happens for the held and retired states.

Milestone note: the spec marks TCK-027 and FY-1xx as M4. If FY is out of scope for the current milestone, the code may be deliberately incomplete. Nothing in the code or docs marks it that way.

### T2 (Important): schedule-change floor is never written

Floor logic at `tick.go:226-243` reads `schedule_changed_at:<job>:<target>`. The only writer is `store.RecordConfigChange` (`configchanges.go:41-56`), which sets the key for each `rec.ScheduleJobs` entry. A repo-wide grep finds no production caller of `RecordConfigChange` and no non-test code that fills `ScheduleJobs`. The first-sight write (`tick.go:232`) runs only when no scheduled row exists at all, which is not the normal case after the first run.

Failure scenario 1: `cloud.schedule` is changed from `daily 18:00` to `daily 19:00` at 17:30, and the last scheduled row was yesterday 18:00. `Latest` gives yesterday 19:00. It is after `last`, no row exists for it, and `Between` finds no missed occurrence. The tick enqueues a backup with `scheduled_for` yesterday 19:00 and runs it at 17:30. The spec requires no run here (TCK-014 expects a run at 19:00 today).

Failure scenario 2: the schedule is changed from 18:00 to 17:00 at 17:30. `Latest` gives today 17:00, which is after the last row. The backup fires at 17:30 (TCK-013 expects nothing at once).

Confidence is High because the writer has no caller and the reader is in the tick.

### T3 (Moderate): DB error on schedule_changed_at silently drops the floor

`tick.go:227-228`:
```go
chg, err := s.d.Store.GetTime(ctx, chgKey)
if err == nil && chg == nil {
```
If `err != nil`, `chg` stays nil and the floor is just `installed_at`. Evaluation continues (`tick.go:241-242` and onward). A busy-database read during a schedule edit reproduces the T2 failure for that tick. Spec 08 s10 says a DB read failure makes "that row skipped this tick, retried next". The code instead continues with a weaker floor.

### T4 (Moderate): DB error on installed_at uses process start, dropping gap rows

`tick.go:310-326`:
```go
if t, err := s.d.Store.GetTime(ctx, store.KeyInstalledAt); err == nil && t != nil {
    return *t
}
... s.procStartWall = now.Add(-s.d.Uptime()) ...
s.d.Log.Error("installed_at missing", ...)
```
Any read error, not only a missing or unparsable value, falls back to the process start time. Spec 08 s6.4 step 2 allows that fallback only for absent or unparsable `installed_at`.

Failure scenario: the machine was off for 9 days after install. The service starts, and the first post-grace tick hits a busy-database error on `installed_at`. The floor becomes the start time of this process. `from = max(last, floor)` is then the start time, so the 9 days of missed nightly occurrences are not counted and no gap row is written. The spec expects one gap row (TCK-016 pattern).

### T5 (Moderate): ExpireDecisions is not called

Spec 08 s6.3 step 4 requires `store.ExpireDecisions(now)` and `notify.ReleaseDueHolds(now)`. `tick.go:147` says "decision expiry added in M5", and the call is absent. `store/decisions.go:183` already provides `DB.ExpireDecisions`. Spec TCK-007 is marked M2, so the milestone labels disagree.

Failure scenario: an `allow_deletes` decision with `expires_at` in the past stays OPEN, and the guard keeps acting on it.

### T6 (Moderate): first-sight rule uses a different condition than the spec

`tick.go:230-231`:
```go
last, lerr := s.d.Store.NewestScheduledFor(ctx, row.Job, row.Target, "scheduled")
if lerr == nil && last == nil {
```
Spec 08 s6.4 step 3 says: "If `chg` is absent and `store.HasAnyRow(job, target)` is false". Spec 08 s3.1 lists `NewestScheduledFor` and does not list `HasAnyRow`, so the spec disagrees with itself. The spec's stated purpose (install-time floor, no MISSED row for every night since install) fits `HasAnyRow`.

Failure scenario (with the code's condition): install Mon 10:00, setup enqueues the manual first upload (a row with trigger manual), and the service is down until Wed 09:00. The first tick on Wed writes `chg = Wed 09:00`. Mon 18:00 and Tue 18:00 are below the floor, so no gap row and no enqueue. With `HasAnyRow` (as in step 3), the floor stays at installed_at and the tick writes one gap row (Mon 18:00, count 1) and enqueues Tue 18:00.

Confidence is Medium because the spec is internally inconsistent.

### T7 (Minor): FirstUploadState error ignored

`tick.go:279`: `if fu, _ := runner.FirstUploadState(ctx, s.d.Store, row.Target); fu {`. On a read error the budget is the normal `max_hours` rather than `FirstUploadSessionHours` (10 h). The first upload can then end `MISSED/budget` earlier than specified (08 s6.4 step 8, TCK-025).

### T8 (Minor): first-sight write error discarded

`tick.go:232-235`:
```go
_ = s.d.Store.Write(ctx, func(tx *store.Tx) error {
    return tx.SetTime(ctx, chgKey, now)
})
chg = &now
```
The write result is dropped and nothing is logged. The floor is used in memory only. The next tick repeats the first sight with a later `now`, so occurrences in that window can be lost. Spec 08 s9 requires failures to be logged.

### T9 (Moderate): FY package is incomplete

Files present: `fy.go` (math), `fy_test.go`. Files listed in spec 05 s2 and absent: `passes.go`, `final.go`, `folders.go`. Missing symbols from 05 s3: `ActivationTime`, `DefaultDeadline`, `ParseMonthDay`, `Date`, `DateOf`, `ParseDate`, `NextActive`, `ExpectedPasses`, `EffectivePrev`, `OnGoodRun`, `OnDeadline`, `OnExtend`, `OnRetire`, `FoldersToCreate`, and the types `Pass`, `Config`, `Stored`, `Effective`, `Setting`, `Change`, `State`.

Consequence: the final-run state machine (H11, OD1, E-07, decisions for extend and retire) has no implementation. This is the same gap as T1, from the other side. See T1 for the milestone note.

### T10 (Moderate): untested spec rules

Schedule package: well covered (SCD-001 to SCD-055 in spec_test.go, due_test.go, due_property_test.go; FuzzParse exists). I did not find SCD gaps.

Tick (`tick_test.go`, two tests):
- Covered in part: TCK-002 (heartbeat failure path is only a 30 s grace case), TCK-005 (fresh and stale only), TCK-016 (superseded, gap and queued rows present, but not `scheduled_for` or `missed_count`), TCK-018 (backward jump, but not the follow-up fire), TCK-020, TCK-203 (idempotence).
- Not present: TCK-003 (boundary 2m59s / 3m00s), TCK-004 (monotonic grace), TCK-006, TCK-007, TCK-010 (job table rows), TCK-011 to TCK-015 (install day, floor, schedule change, E-16), TCK-017, TCK-019, TCK-021 to TCK-035, TCK-201, TCK-202.
- The setup helper writes `schedule_changed_at` at install (`tick_test.go:32`), so no test exercises the first-sight path or the floor from a real config change. That is why T2 is not caught.

FY package (`fy_test.go`): one test function, covering FY-001 to FY-009 partly. Not present: FY-010 to FY-015, FY-101 to FY-112, FY-201 to FY-224, all of the calendar simulator (FY-301 to FY-310), and FY-401 to FY-409.

## Not reviewed

- `runner.EnqueueOccurrence` internals (superseding, deletion of retry rows, re-pointing `followup_run_id`), beyond the call contract used by the tick.
- `notify.ReleaseDueHolds` and `notify.OnRunEnd`.
- `store.HasGoodSince` and the `baseline_since` writer.
- `clockcheck` (spec 27) and whether `AllowsDeadlineAction` is needed by the tick (the tick does not call it).
- `config` validation of overlap warnings beyond the `FirstOverlap` call sites.
- Whether `buildinfo.TS` and `ParseTS` match the spec's "RFC 3339 IST" format for every stored value (only checked the call sites).
- Whether the FY-overlap claim in 06 s6.6 ("400 days covers every weekday for every day-of-month 1..28") holds; not verified by computation.
- Tests were not run. Findings are from reading code and specs only.
- Spec files other than 05, 06 and 08 were read only where cross-referenced.
