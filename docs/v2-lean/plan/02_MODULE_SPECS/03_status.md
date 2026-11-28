# 03 internal/core/status - the status taxonomy as pure Go: parse, category, good, labels, Event Log id, incident closing

## s1 Purpose and scope

The one place that says what a run status means (03 s4). Every reader (runner, notify, watchdog, report, web,
cli) asks this package; nobody classifies a status by string prefix or suffix (v1 rule D6).

Implements:
- 03 s4.1 (statuses, jobs, category, IsGood, label, Event Log id), s4.2 (terminal), s4.3 (status reasons),
  s4.5 catch-up rule (`CatchupThreshold` is owned here, 03 s9).
- 03 s7.3 run-based closing rows (`run_failed`, `blocked`, `copy_only`, `crash_loop`, `stale`, `audit`) as the
  pure function `ClosesIncident`. Findings F06 (COPY_ONLY never closes a G3 incident; BLOCKED closes only when
  the same guard passes; one FY never closes another FY's incident).
- R-edits: none. OD1: `IsGood` includes LOCKED_FILES (E-01).

Layer L0 (stdlib only, no `time.Now()`, no I/O).

## s2 Files

- `internal/core/status/status.go` - Status type and constants, Parse, IsTerminal, Category, IsGood, Allowed, ReasonAllowed, Label, TriggerLabel, IsCatchup, EventID, Worst, All, Jobs (L0)
- `internal/core/status/closes.go` - Incident and Outcome types, ClosesIncident (L0)
- `internal/core/status/status_test.go` - STA-* (includes the exhaustive ClosesIncident table test)

## s3 Public API

```go
type Status string            // the DB text, exactly as 03 s4.1
const (
    Queued Status = "QUEUED"; Running = "RUNNING"; Success = "SUCCESS"; CopyOnly = "COPY_ONLY"
    LockedFiles = "LOCKED_FILES"; Partial = "PARTIAL"; Blocked = "BLOCKED"; Failed = "FAILED"
    CheckFailed = "CHECK_FAILED"; Missed = "MISSED"; Abandoned = "ABANDONED"; Retired = "RETIRED"
    Verified = "VERIFIED"; PendingBackup = "PENDING_BACKUP"; AuditIncomplete = "AUDIT_INCOMPLETE"
    AuditFailed = "AUDIT_FAILED"
)
type Category string          // "running" | "ok" | "attention" | "action" | "idle"
const CatRunning, CatOK, CatAttention, CatAction, CatIdle Category = ...
const CatchupThreshold = 5 * time.Minute     // 03 s9

func All() []Status                                   // the 16 statuses in 03 s4.1 table order
func Parse(s string) (Status, bool)                   // exact match only (case-sensitive); unknown -> (Status(s), false)
func IsTerminal(s Status) bool
func Category(s Status) Category                      // unknown status -> CatAction
func IsGood(job string, s Status) bool                // job-aware (s6.2)
func Allowed(job string, s Status) bool               // 03 s4.1 Jobs column (s6.3)
func ReasonAllowed(s Status, reason string) bool      // 03 s4.3
func Label(s Status, reason string, lockedCount int) string
func TriggerLabel(trigger, reason string, catchup bool) string
func IsCatchup(trigger string, scheduledFor, startedAt time.Time) bool
func EventID(s Status) int                            // 0 = no Event Log entry
func Worst(sts []Status) Status                       // s6.7

// closes.go
type Incident struct { Class, Guard, Target, FY, Job string }   // Job: see s6.9 rule R0
type Verdict  struct { Guard, Verdict string }                  // from runs.detail_json.verdicts (03 s3.6)
type Outcome  struct {
    Job, Target, FY string
    Status Status
    Mode string                // "SYNC" | "COPY_ONLY" | "" (runs.mode)
    Verdicts []Verdict
}
func ClosesIncident(inc Incident, out Outcome) (closes bool, note string)
```

Who calls what:

| Function | Callers |
|---|---|
| Parse, IsTerminal | store (row decode), runner, web, cli, watchdog |
| Category, Label, TriggerLabel, IsCatchup | web (view.go), report (model.go), notify (compose.go), cli `status` |
| IsGood | runner (finish, first-upload state, previous-FY rule), notify (first good run INFO), watchdog (overdue), report, store (newest-good-row retention query input list via `GoodStatuses()`) |
| Allowed, ReasonAllowed | store (assert on every terminal write; a violation is a programming error returned as `store.ErrBadStatus`) |
| EventID | runner (terminal.go) |
| Worst | notify (audit occurrence close), web (30-night strip cell), report |
| ClosesIncident | notify (incidents.go) after every terminal backup / audit row |

One more helper for SQL callers: `func GoodStatuses() []Status` returns `[SUCCESS, COPY_ONLY, LOCKED_FILES]` (backup
job only; the caller adds `job='backup'`). store must use it to build the `IN (...)` list, never a literal.

### s3.1 Required from other modules

None. This package imports only `time` and `strings`.

## s4 Data owned

None. Reads nothing. The status strings it defines are frozen (03 s2 item 5); it never writes a table.

## s5 States and transitions

The run lifecycle is owned by runner (spec 07). This package only states the legal shape:
`QUEUED -> RUNNING -> <terminal>`, `QUEUED -> MISSED` (superseded, budget) and `QUEUED` row deletion
(retry rows superseded, 03 s18.2 step 6) are the only transitions. A terminal row never changes status (03 s4.2).
`IsTerminal(QUEUED)=false`, `IsTerminal(RUNNING)=false`, every other known status `true`. Unknown status: `true`
(a row from a newer binary is never treated as still running).

## s6 Algorithms (all pure)

### s6.1 Category (03 s4.1)

| Category | Statuses |
|---|---|
| running | QUEUED, RUNNING |
| ok | SUCCESS, VERIFIED, PENDING_BACKUP |
| attention | COPY_ONLY, LOCKED_FILES, PARTIAL, AUDIT_INCOMPLETE |
| action | BLOCKED, FAILED, CHECK_FAILED, MISSED, ABANDONED, AUDIT_FAILED |
| idle | RETIRED |
| action | any unknown string (fail safe: never green for something we do not understand) |

### s6.2 IsGood(job, s)

1. If `job != "backup"`: return false (a report's or audit's SUCCESS/VERIFIED is "ok" but never resets data age).
2. Return `s` in {SUCCESS, COPY_ONLY, LOCKED_FILES}. Every other status, including unknown, is false.

### s6.3 Allowed(job, s) (03 s4.1 Jobs column + "reports and maintenance end SUCCESS or FAILED only")

| Status | backup | weekly_audit | weekly_report, monthly_report, maintenance |
|---|---|---|---|
| QUEUED, RUNNING, FAILED, ABANDONED | yes | yes | yes |
| SUCCESS | yes | no (audit good = VERIFIED) | yes |
| COPY_ONLY, LOCKED_FILES, PARTIAL, BLOCKED, CHECK_FAILED, RETIRED | yes | no | no |
| MISSED | yes | yes | no |
| VERIFIED, PENDING_BACKUP, AUDIT_INCOMPLETE, AUDIT_FAILED | no | yes | no |

ABANDONED is allowed for light jobs because the startup sweep turns every RUNNING row into ABANDONED (03 s18.3).
Unknown job or unknown status: false.

Note: 03 s4.1 says SUCCESS jobs = "all". For `weekly_audit` this spec returns **false** because the audit's good
outcome is VERIFIED (03 s18.11 lists only the four audit verdicts). Listed as errata candidate EC-STA-1.

### s6.4 ReasonAllowed(s, reason) (03 s4.3)

| Status | Allowed reasons |
|---|---|
| SUCCESS | `""`, `no_changes`, `nothing_to_do` |
| PARTIAL | `time_limit`, `first_upload`, `errors` |
| FAILED | `fault`, `unproven` |
| BLOCKED | `g1`, `target`, `backstop` |
| COPY_ONLY | `g3` |
| MISSED | `gap`, `budget`, `superseded` |
| ABANDONED | `crash`, `stop`, `upgrade` |
| RETIRED | `accepted`, `folder_retired` |
| CHECK_FAILED | `differences`, `could_not_check` |
| every other known status | `""` only |
| unknown status | false |

### s6.5 Label(s, reason, lockedCount)

| Status | Reason | Label |
|---|---|---|
| QUEUED | any | `Waiting` |
| RUNNING | any | `Running` |
| SUCCESS | `""` | `Completed` |
| SUCCESS | `no_changes` | `No changes` |
| SUCCESS | `nothing_to_do` | `Nothing to back up yet` |
| COPY_ONLY | any | `Protected, cleanup waiting` |
| LOCKED_FILES | any | lockedCount == 1: `Completed except 1 open file`; lockedCount >= 2: `Completed except N open files` (N in decimal, no separators); lockedCount <= 0: `Completed except open files` |
| PARTIAL | `time_limit` | `Partly done (time limit)` |
| PARTIAL | `first_upload` | `Partly done (first upload)` |
| PARTIAL | `errors` | `Partly done (some files failed)` |
| PARTIAL | anything else | `Partly done` |
| BLOCKED | any | `Safety stop: decision needed` |
| FAILED | any | `Failed` |
| CHECK_FAILED | any | `Copied, daily check failed` |
| MISSED | any | `Did not run` |
| ABANDONED | any | `Interrupted` |
| RETIRED | any | `FY retired, backup kept` |
| VERIFIED | any | `Verified` |
| PENDING_BACKUP | any | `Verified, newer files wait for tonight` |
| AUDIT_INCOMPLETE | any | `Audit could not finish` |
| AUDIT_FAILED | any | `Audit found differences` |
| unknown | any | the raw status string; empty string -> `Unknown` |

A SUCCESS with an unknown reason (not in s6.4) renders `Completed`.

### s6.6 IsCatchup and TriggerLabel

`IsCatchup(trigger, scheduledFor, startedAt)`: true iff `trigger == "scheduled"` and `startedAt` is not zero and
`startedAt.Sub(scheduledFor) > CatchupThreshold` (strictly greater; exactly 5 min is not a catch-up).

`TriggerLabel(trigger, reason, catchup)`:

| trigger | reason | catchup | Label |
|---|---|---|---|
| scheduled | - | false | `Scheduled` |
| scheduled | - | true | `Scheduled (catch-up)` |
| manual | - | - | `Manual` |
| retry | `transport` | - | `Retry after a network error` |
| retry | `after_crash` | - | `Re-run after an interruption` |
| retry | `upgrade` | - | `Re-run after an upgrade` |
| retry | `first_upload` | - | `First upload continues` |
| retry | other | - | `Retry` |
| other | - | - | the raw trigger string |

### s6.7 EventID(s) (03 s4.1 last column, 03 s12)

SUCCESS, VERIFIED, PENDING_BACKUP -> 200. COPY_ONLY, LOCKED_FILES, PARTIAL, AUDIT_INCOMPLETE -> 201.
FAILED, CHECK_FAILED, MISSED, ABANDONED, AUDIT_FAILED -> 202. BLOCKED -> 203. QUEUED, RUNNING, RETIRED -> 0.
Unknown -> 202 (fail safe: an unknown terminal status is logged as an error).

### s6.8 Worst(sts)

1. Empty slice -> returns `""` (Status zero value). Caller treats `""` as "nothing to show".
2. If any element is non-terminal (QUEUED or RUNNING) -> return RUNNING (the occurrence is not finished).
3. Else return the element with the highest rank in this fixed order (highest first):
   unknown > BLOCKED > FAILED > CHECK_FAILED > AUDIT_FAILED > ABANDONED > MISSED > PARTIAL > AUDIT_INCOMPLETE >
   COPY_ONLY > LOCKED_FILES > RETIRED > PENDING_BACKUP > VERIFIED > SUCCESS.
   Unknown statuses all rank equal; among several unknowns the first in the slice is returned.

### s6.9 ClosesIncident(inc, out) (03 s7.3 run-based rows; first matching rule decides)

Definitions: `good := IsGood(out.Job, out.Status)`; `sameT := inc.Target == out.Target`;
`sameFY := inc.FY == out.FY` (empty equals empty: whole_drive mode and target-wide classes).

| # | Class | Closes when (all conditions) | note |
|---|---|---|---|
| R0 | `run_failed` with `inc.Job` in {weekly_report, monthly_report, maintenance} | `out.Job == inc.Job` and `out.Status == SUCCESS` | `good_run` |
| R1 | `run_failed` (all other jobs, including `inc.Job == ""`) | `out.Job == "backup"`, good, sameT, `(inc.FY == "" || sameFY)` | `good_run` |
| R2 | `blocked`, `inc.Guard == "TARGET"` | `out.Job == "backup"`, sameT (FY ignored), `out.Verdicts` contains `{Guard:"TARGET", Verdict:"PASS"}` or `{Guard:"TARGET", Verdict:"ADOPTED"}` | `guard_passed` |
| R3 | `blocked`, `inc.Guard` in {`G1`, `BACKSTOP`} | `out.Job == "backup"`, sameT, sameFY, `out.Verdicts` contains `{Guard: inc.Guard, Verdict: "PASS"}` or `{..., "ADOPTED"}` | `guard_passed` |
| R4 | `blocked`, any other guard value (including `""`) | never | - |
| R5 | `copy_only` | `out.Job == "backup"`, good, `out.Mode == "SYNC"`, sameT, sameFY | `sync_good` |
| R6 | `crash_loop` | `out.Job == "backup"`, good, sameT, sameFY | `good_run` |
| R7 | `stale` | `out.Job == "backup"`, good, sameT (FY ignored) | `good_run` |
| R8 | `audit` | `out.Job == "weekly_audit"`, sameT (FY ignored), `out.Status` in {VERIFIED, PENDING_BACKUP} | `audit_ok` |
| R9 | `locked`, `clock`, `final`, `retired_changed`, `shutdown`, `service`, `system`, `mail`, unknown class | never (closed by their owner module, 03 s7.3) | - |

Verdict matching is exact and case-sensitive. `Verdict` values other than PASS/ADOPTED (BLOCK, COPY_ONLY, FAIL)
never close. When the function returns false, `note` is `""`.

Rule R0 needs `inc.Job`. (R3 ER-10: the `incidents` table HAS a `job` column, 03 s3.4; `store.Incident.Job` carries it; notify sets it on every raise from the raising run's job. `detail_json.job` is no longer used.) An incident with `job == ""` is treated as `inc.Job == ""` (rule R1).

Rule R8 and audit occurrences: an audit has one row per FY pass, and the `audit` incident is target-wide. To stop
a VERIFIED pass from closing an incident raised by an AUDIT_FAILED pass of the same audit, notify calls
`ClosesIncident` for class `audit` once per audit occurrence with `out.Status = Worst(statuses of all pass rows of
that occurrence)` (requirement on spec 14).

Rule R3 and BACKSTOP: a BACKSTOP incident closes only if a later run records `{"guard":"BACKSTOP","verdict":"PASS"}`.
Requirement on spec 07 (runner) and 09 (guard.Backstop): every SYNC-mode transfer that ended without
`MaxDeleteHit` records BACKSTOP PASS in `detail_json.verdicts` (spec 09 s6.6 defines it).

## s7 External commands and system calls

None.

## s8 Config keys and constants used

| Name | Use |
|---|---|
| `CatchupThreshold` (03 s9, owned here) | IsCatchup boundary (strict >) |

No config keys.

## s9 Logging and events

None (pure). Callers log.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| crash / power loss, clock jump, disk full, SMB flap, rclone hang, DB busy, config invalid, secrets unreadable | not applicable (pure, no state) |
| unknown status text read from the DB (newer binary, rollback F05) | Parse returns false; Category action, IsGood false, Label raw text, EventID 2002, IsTerminal true. Nothing panics. |
| unknown job text | IsGood false, Allowed false |

## s11 Security notes

Labels are plain text; HTML escaping is the template's job (web, notify). No secrets pass through this package.

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| any DB query, settings read, mail text, rclone exit codes | store, notify, rclone |
| the rclone result classifier (status from exit/log) | rclone `classify.go` (03 s5) |
| closing of non-run classes (`locked`, `clock`, `final`, ...) | notify / maint / decisions owners |
| colour values | web `app.css` |
| string-prefix classification of any kind | nowhere |

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| STA-001 | unit | All() lists exactly the 16 statuses of 03 s4.1 in order | - | 16 items, order as table | M0 |
| STA-002 | unit | Parse round-trip | every s in All() | (s, true) | M0 |
| STA-003 | unit | Parse is case-sensitive and exact | `success`, ` SUCCESS`, `SUCCESS `, `CLOUD_SUCCESS`, `` | (raw, false) each | M0 |
| STA-004 | unit | IsTerminal table | every status + `FOO` | false only for QUEUED, RUNNING | M0 |
| STA-005 | unit | Category table | every status + `FOO` | per s6.1; `FOO` -> action | M0 |
| STA-006 | unit | IsGood exhaustive | every status x jobs {backup, weekly_audit, weekly_report, monthly_report, maintenance, ``, `x`} | true only for (backup, SUCCESS/COPY_ONLY/LOCKED_FILES) - 3 of 112 cells | M0 |
| STA-007 | unit | GoodStatuses matches IsGood | - | set equals {s : IsGood("backup", s)} | M0 |
| STA-008 | unit | Allowed exhaustive | every status x the 5 jobs + unknown job | per s6.3 table | M0 |
| STA-009 | unit | ReasonAllowed exhaustive | every status x every reason string of s6.4 plus `""` and `x` | per s6.4 | M0 |
| STA-010 | unit | Label per row of s6.5 | every (status, reason) row | exact strings | M0 |
| STA-011 | unit | LOCKED_FILES plural boundaries | lockedCount -1, 0, 1, 2, 200, 1234 | `... open files`, `... open files`, `... 1 open file`, `... 2 open files`, `... 200 open files`, `... 1234 open files` | M0 |
| STA-012 | unit | Label of unknown status | `FOO`, `` | `FOO`, `Unknown` | M0 |
| STA-013 | unit | IsCatchup boundary | scheduled, start = sched + 4m59s / 5m / 5m1s; manual + 1 h; retry + 1 h; zero startedAt | false, false, true, false, false, false | M1 |
| STA-014 | unit | TriggerLabel table | every row of s6.6 | exact strings | M1 |
| STA-015 | unit | EventID table | every status + `FOO` | per s6.7 | M2 |
| STA-016 | unit | Worst empty / running | `[]`, `[SUCCESS, QUEUED]`, `[FAILED, RUNNING]` | ``, RUNNING, RUNNING | M2 |
| STA-017 | unit | Worst rank order | each adjacent pair of the s6.8 order, both slice orders | higher-ranked returned | M2 |
| STA-018 | unit | Worst with unknown | `[SUCCESS, FOO, BAR]` | FOO | M2 |
| STA-019 | unit | ClosesIncident exhaustive table | classes {run_failed, blocked, copy_only, locked, crash_loop, stale, clock, final, retired_changed, audit, shutdown, service, system, mail, `x`} x guards {``, G1, TARGET, BACKSTOP, G3} x out.Job {backup, weekly_audit, weekly_report, maintenance} x every status x Mode {SYNC, COPY_ONLY, ``} x target {same, other} x fy {same, other} x verdict sets {none, inc.Guard PASS, inc.Guard ADOPTED, inc.Guard BLOCK, other guard PASS} x inc.Job {``, backup, maintenance} | compared cell by cell with an independent oracle in the test file written from 03 s7.3 text (not calling production helpers); every true cell also checks the note | M2 |
| STA-020 | unit | COPY_ONLY never closes copy_only (F06) | copy_only incident; out = backup COPY_ONLY mode COPY_ONLY, same t/fy | false | M2 |
| STA-021 | unit | COPY_ONLY status never closes a G3-type block | blocked/G1 inc; out COPY_ONLY with verdict G3 COPY_ONLY only | false | M2 |
| STA-022 | unit | LOCKED_FILES SYNC closes copy_only | out LOCKED_FILES mode SYNC same t/fy | true, `sync_good` | M2 |
| STA-023 | unit | SUCCESS with mode "" (nothing_to_do) does not close copy_only | out SUCCESS mode `` | false | M2 |
| STA-024 | unit | other FY never closes run_failed / crash_loop / copy_only / G1 / BACKSTOP | out fy FY26-27, inc fy FY25-26 | false each | M2 |
| STA-025 | unit | TARGET block closes across FY | inc blocked TARGET fy FY25-26, out fy FY26-27 verdict TARGET ADOPTED same target | true `guard_passed` | M2 |
| STA-026 | unit | other target never closes TARGET / stale / audit | target nas vs cloud | false | M2 |
| STA-027 | unit | blocked closes on guard pass even when the run fails later | inc G1; out FAILED with verdict G1 PASS | true | M2 |
| STA-028 | unit | stale closes on good run of any FY | inc stale fy ``; out LOCKED_FILES fy FY26-27 same target | true | M2 |
| STA-029 | unit | audit closes on PENDING_BACKUP, not on AUDIT_INCOMPLETE or a backup SUCCESS | three outs | true, false, false | M6 |
| STA-030 | unit | run_failed raised by maintenance (R0) | inc.Job maintenance; out maintenance SUCCESS; out backup SUCCESS target cloud | true `good_run`; false | M2 |
| STA-031 | unit | run_failed raised by weekly_audit closes on good backup (R1) | inc.Job weekly_audit target nas fy F; out backup SUCCESS nas F | true | M6 |
| STA-032 | unit | weekly_audit VERIFIED does not close run_failed | out weekly_audit VERIFIED same t/fy | false | M6 |
| STA-033 | unit | non-run classes never close | each of locked, clock, final, retired_changed, shutdown, service, system, mail with a SUCCESS SYNC out | false | M2 |
| STA-034 | unit | verdict match is case-sensitive | verdict `pass`, guard `g1` | false | M2 |

## s14 Mutation-check targets

- IsGood: removing `job == "backup"` check; adding PARTIAL or VERIFIED to the good set (STA-006).
- Category of an unknown status changed to ok/idle (STA-005).
- IsCatchup `>` mutated to `>=` (STA-013).
- ClosesIncident: dropping `sameFY` in R1/R3/R5/R6 (STA-024); dropping `Mode == "SYNC"` in R5 (STA-020); dropping
  `good` in R5/R6/R7 (STA-019); accepting `BLOCK` or `COPY_ONLY` verdicts in R2/R3 (STA-019, STA-021); ignoring
  target in R2/R7/R8 (STA-026); making TARGET FY-sensitive (STA-025).
- Worst: swapping any adjacent pair of the rank order (STA-017).
- Label: LOCKED_FILES `== 1` mutated to `<= 1` (STA-011).

## s15 UNVERIFIED items and open questions

- (R3 ER-10, RESOLVED) `incidents.job` column (03 s3.4) replaces the proposed `detail_json.job`; store (02) carries `Incident.Job`.
- EC-STA-1 (errata candidate): 03 s4.1 SUCCESS "Jobs: all" vs s18.11 (audit verdicts only). This spec does not
  allow SUCCESS for `weekly_audit`.
- Requirement on spec 07: write BACKSTOP PASS verdicts (s6.9 R3). Requirement on spec 14: Worst-based audit
  close (R3 ER-12: occurrence-level, FAILED > INCOMPLETE > close; spec 13 wins over 14 s6.5) and setting `Incident.Job`.
- No UNVERIFIED facts (pure module).
