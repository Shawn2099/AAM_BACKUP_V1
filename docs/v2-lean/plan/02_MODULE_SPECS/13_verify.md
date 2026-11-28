# 13 internal/core/verify and internal/core/audit - daily check and weekly audit verdicts, and the weekly_audit job

Status: rev 1, 2026-11-27, Opus spec writer. Binding references: `00`, `01`, `03`. Names not in `03` are marked
**PROPOSED-ADD**. Test prefix `VER` (pure `VER-001..VER-099`, audit component `VER-100..VER-199`).

---

## s1 Purpose and scope

- `internal/core/verify` (L0, pure, stdlib only, no `time.Now()`): three decision functions.
  1. `DecideDaily` - the verdict of the daily check after a transfer (03 s18.9), with AF-12 (a difference whose
     source time is at or after `sync_started_at` changed during the run) and the locked-file exclusion (F09).
  2. `DecideAudit` - the weekly audit verdict per pass: `VERIFIED`, `PENDING_BACKUP`, `AUDIT_INCOMPLETE`,
     `AUDIT_FAILED` (03 s18.11, v1 `core/integrity.py` + `core/audit_pending.py`).
  3. `DecideRetiredWatch` - has a retired FY folder changed after `fy_retired_at` (H18, 03 s18.11 last sentence).
- `internal/core/audit` (L3): the `weekly_audit` job of ONE target occurrence (03 s18.11): run its pass rows
  (the backup pass set fixed at enqueue), one NAS wake for all NAS passes, `--one-way` when deletes are held,
  verdicts, retired-FY watch, then Finish.

**Occurrence shape (decision of this spec, consistent with 03 s7.2 key `audit:<target>:-:..` and s18.1):** one
`weekly_audit` occurrence per target: rows `(weekly_audit, cloud, <due>)` and `(weekly_audit, nas, <due>)`, both
from the single schedule `jobs.weekly_audit` (job table, spec 08). The heavy worker runs them FIFO (cloud first,
lower ids). Each has its own deadline `scheduled_for + jobs.audit_max_hours`, so the second audit only gets what
is left of the window (v1 "one budget for all passes").

Implements: H18, F09, F13, F14 (audit uses `nas_woken_by_us`), F40; v1 V1/V2/V3/V3a semantics (docs/ARCHITECTURE.md s10.6).

---

## s2 Files (exactly as in 01 s4)

```text
internal/core/verify/daily.go         DecideDaily, DailyPrecheck (pure)
internal/core/verify/audit.go         DecideAudit (pure)
internal/core/verify/retiredwatch.go  DecideRetiredWatch (pure)
internal/core/verify/*_test.go        VER-001..VER-099
internal/core/audit/audit.go          weekly_audit job: passes, one NAS wake, check, verdicts, watch, Finish
internal/core/audit/audit_test.go     VER-100..VER-199 (component, fakerclone)
```

---

## s3 Public API

### s3.1 verify (pure)

```go
type Sym byte // '+', '-', '*', '!', '=' (03 s13 rows 10-13 --combined; SPK-06 for '-' and '!')
type Entry struct { Sym Sym; Path string }        // Path: relative, '/' separators, as written by rclone
type TimeInfo = source.TimeInfo   // defined in 09 s3.2 (R3 F)  // source time, see s6.1

type DailyInput struct {
    Exit        int
    Killed      string            // "" | stall | wall | deadline | stop  (stop never reaches here: caller -> ABANDONED)
    SpawnErr    bool
    DiffParsed  bool              // diff.txt existed and every line parsed
    Entries     []Entry
    SourceTimes map[string]TimeInfo // key = normalised path (s6.1), for '+' and '*' entries
    Locked      map[string]bool     // normalised paths of locked.txt
    SyncStartedAt time.Time
}
type DailyVerdict struct {
    Pass bool
    Reason string   // "" | "differences" | "could_not_check"
    Fault  string   // "" | AAM-CHK-01 | AAM-CHK-02
    DiffTotal, ExcusedAF12, ExcusedLocked, Failing int   // -> detail.verify (03 s3.6)
}
func DecideDaily(in DailyInput) DailyVerdict
func DailyPrecheck(kind string, copiedCount int, transfers *int64) (run bool, skipped string, v *DailyVerdict)
func NormPath(p string) string   // '\' -> '/', trim leading "/" and "./", lower-case (for map keys only)

type AuditInput struct {
    Exit       int
    Killed     string
    SpawnErr   bool
    TransportFault string           // rclone.TransportFault(...).Fault over final-attempt errors; "" = none
    DiffParsed bool
    Entries    []Entry
    SourceTimes map[string]TimeInfo  // '+' and '*': file source time; '-': nearest existing source ancestor folder (P-2)
    DestTimes   map[string]TimeInfo  // NAS '*' only: destination file mtime (P-4); nil for cloud
    RefStart   *time.Time            // started_at of the newest good backup row of (target, fy); nil = none
    Now        time.Time
    OneWay     bool
}
type AuditVerdict struct {
    Status   string // VERIFIED | PENDING_BACKUP | AUDIT_INCOMPLETE | AUDIT_FAILED
    Fault    string // "" | AAM-AUD-01 | AAM-AUD-02
    Differences, Pending int  // -> detail.audit
    Note     string           // short reason for run.jsonl ("transport", "unparsable", "contradictory", "killed:<k>")
}
func DecideAudit(in AuditInput) AuditVerdict

func DecideRetiredWatch(newest TimeInfo, retiredAt time.Time) (changed bool)
```

### s3.2 audit

```go
type RowWriter interface { // implemented by core/runner (spec 07); audit never writes runs rows itself
    HeadCheck(ctx context.Context, row store.Run) (ok bool, err error)            // budget head check; false => runner wrote MISSED/budget
    Start(ctx context.Context, row store.Run) (store.Run, error)                   // T11 + run folder, phase prepare
    Prepare(ctx context.Context, row store.Run, t target.Target) (PrepareOutcome, error) // runner prepare s6.5 (clock, version, disk, Target.Prepare + retries)
    SetPhase(ctx context.Context, id int64, phase string) error
    Finish(ctx context.Context, row store.Run, o Outcome) error                  // terminal tx + notify.OnRunEnd + Event Log
    Abandon(ctx context.Context, row store.Run) error                              // stop path (T14)
    FinishTarget(ctx context.Context, t target.Target, rows []store.Run, shutdownAllowed bool) error // runner finish.go s6.11 steps 4-7
}
type PrepareOutcome struct { OK bool; Status, Fault string; FYActionsAllowed bool; Stopped bool; Clock json.RawMessage }
type Outcome struct { Status, Reason, Fault string; Detail map[string]any }

type Deps struct {
    Store Store; Tool rclone.Tool; Targets map[string]target.Target; Notify Notifier
    Source SourceFS; Config func() *config.Config; Now func() time.Time; Log *slog.Logger
}
func New(d Deps) *Job
func (j *Job) Run(ctx context.Context, rows []store.Run, rw RowWriter) error // caller: runner heavy worker / RunForeground
```

### s3.3 Required from other modules (for reconciliation)

| Module (spec) | Expected | Use |
|---|---|---|
| runner (07) | implements `RowWriter`; dispatches all runnable QUEUED rows of one audit occurrence to `Job.Run` | rows |
| rclone (10) | (R3 F, real names) `rclone.BuildAudit(kind, src, remote, runDir, TreeOpts, oneWay) ([]string, error)` (03 s13 rows 12/13); `Tool.Run(ctx, Request) (Result, error)`; `rclone.ParseCombined(io.Reader) (Combined, error)` (`Combined.Entries []CombinedEntry{Sym byte; Path}`; `ErrUnparsable`); `Result.Summary.FinalAttemptErrors []LogLine`; `rclone.TransportFault(kind, lines []LogLine, stderr []string) rclone.Fault` (`.Code == ""` = none; must return "" for the normal mismatch lines "N differences found", "sizes differ", "md5 differ" - v1 F-T4-2) | check |
| store (02) | (R3 F, real names) reference run = `LastGoodForFY(ctx, target, fy) (*Run, error)` (was `NewestGoodBackup`); `NewestTransferredBackup(ctx, target, fy)` and `SettingsWithPrefix(ctx, "fy_state:<t>:")` (both ADDED-R3, 02 s16); `GetSetting`/`GetTime`; first-upload helper `HasGoodSince(ctx, target, since)` (was `HasGoodBackupSince`) | reference, one-way, watch |
| source (09 s3.2, `internal/source`) | the owner has `Mtimes(root, rel) map[string]Mtime{T, Missing, Err}` and `NewestMtime(ctx, folder, ignore)` (mtime only). **Provided by 09 s3.2 (R3 F):** creation time (P-1), ancestor times (P-2), UNC destination mtimes (P-4) and newest-including-folders (P-5): `source.SourceTimes(root, rel []string) map[string]source.TimeInfo` (= max(mtime, creation); for audit `+` also parent folder mtime), `source.AncestorTimes(root, rel)`, `source.DestTimes(root, rel)` (plain mtime), `source.NewestTime(ctx, folder, ignore) (source.TimeInfo, error)` (folders included). Runner `SourceFS` (07 s3.1) already lists `SourceTimes` | times |
| notify (14) | `Raise(Event{Code AAM-FY-02, Target, FY, Class retired_changed})`; `AuditEnd(ctx, target, allOK bool, lastRunID int64) error` (defined in 14 s3, R3 F: occurrence-level close; 13 wins over any per-row rule) | incidents |
| target (L0/11/12) | `Prepare` (through RowWriter), `Root`, `Remote(p)`, `Env`, `Kind` | argv |
| runner/firstupload (07) | `firstUploadState(t)` exposed to audit as a `RowWriter`-free helper: `store.HasGoodSince` + `baseline_since` (R3 F names) | s6.4 step 3 |

---

## s4 Data owned

- verify: none (pure).
- audit: through `RowWriter` only: the audit rows' phases (`prepare`, `check`, `post`), terminal status,
  `detail.audit` (`verdict, differences, pending, one_way, retired_changed`), `detail.clock`, `detail.transport`,
  `detail.exit_code`, `detail.killed`, `run_dir` files `audit.rclone.jsonl`, `diff.txt`.
- reads: `runs` (reference good run, newest transferred backup row), settings `fy_state:<t>:*`,
  `fy_retired_at:<t>:<fy>`, `baseline_since:<t>`, `nas_woken_by_us` (through Finish), source folder times.
- audit never writes settings, decisions, or any target data. `rclone check` is read-only (no sync/copy/delete flags).

---

## s5 States and transitions

Audit row: `QUEUED -> RUNNING(prepare) -> RUNNING(check) -> RUNNING(post) -> VERIFIED | PENDING_BACKUP |
AUDIT_INCOMPLETE | AUDIT_FAILED | FAILED`; `QUEUED -> MISSED(budget)`; `RUNNING -> ABANDONED(stop|upgrade|crash)`.
All writes through the runner (spec 07 s5.1 T9-T15). verify is stateless.

---

## s6 Algorithms

### s6.1 Path keys and source time [pure rules, I/O in source]

- `NormPath`: replace `\` with `/`; strip leading `/` and `./`; lower-case. Used only for map keys and the locked set
  (Windows source is case-insensitive; 03 s18.12 compares locked paths case-insensitively).
- **Source time (P-1, PROPOSED refinement of 03 s18.9/s18.11 "source mtime")**: for a file,
  `T = max(mtime, creation time)` (v1 `lan_sync._make_changed_since`; v1 `audit_pending._new_file_is_pending` also uses
  the parent folder mtime for `+`). Reason: Windows copy and move keep the original mtime, so a file copied into the
  source during or after the backup would otherwise look old and give a false CHECK_FAILED / AUDIT_FAILED.
  For `+` entries in the audit, `T = max(mtime, creation time, parent folder mtime)` (v1). A stat error =
  `Known=false`.
- **Ancestor time (P-2)**, audit `-` entries only: mtime of the nearest existing source folder on the path of the
  entry (walk up to `<src(p)>`; `<src(p)>` itself missing = `Known=false`). A delete or rename updates that folder (v1).

### s6.2 `DailyPrecheck` [pure]

| kind | copiedCount | transfers | Result |
|---|---|---|---|
| cloud | any | any | run |
| nas | 0 | nil or 0 | skip, `skipped="nothing_copied"`, pass |
| nas | 0 | > 0 | no run; verdict CHECK_FAILED `could_not_check` `AAM-CHK-02` |
| nas | > 0 | any | run |

### s6.3 `DecideDaily` [pure] (first matching row wins)

| # | Condition | Verdict |
|---|---|---|
| 1 | `SpawnErr` or `Killed != ""` | could_not_check `AAM-CHK-02` |
| 2 | `Exit == 0` and (`!DiffParsed` or every entry is `=`) | pass (counts 0) |
| 3 | `Exit == 0` and a non-`=` entry exists | could_not_check (contradictory evidence, fail closed) |
| 4 | `Exit != 1` or `!DiffParsed` | could_not_check |
| 5 | `Exit == 1`: classify every non-`=` entry (below) | see below |

Entry classification for row 5, per entry (key `k = NormPath(Path)`):
- `+` or `*`: if `Locked[k]` -> excused_locked; else if `SourceTimes[k].Known` and `T >= SyncStartedAt` -> excused_af12
  (boundary inclusive, 03 s18.9 ">="); else failing difference.
- `!`: if `Locked[k]` -> excused_locked; else failing error.
- `-` (not expected with `--one-way`): failing error.
Result of row 5: `DiffTotal` = number of non-`=` entries. If `DiffTotal == 0` -> could_not_check (exit 1 with no
difference is contradictory). Else if any failing difference -> `differences` `AAM-CHK-01`. Else if any failing
error -> `could_not_check` `AAM-CHK-02`. Else pass (every difference excused).
Excused-before-AF-12 order: a locked path is counted only in `ExcusedLocked`.

### s6.4 audit `Job.Run` [io] (one target occurrence, rows in id order)

1. `t := Targets[rows[0].Target]`; `cfg := Config()`. Pass rows are processed in id order (= pass order).
2. For each row `r`:
   a. `ok := rw.HeadCheck(r)` (03 s18.4; false = runner wrote MISSED/budget `AAM-RUN-03`); continue to next row.
   b. `r = rw.Start(r)` (phase `prepare`). `po := rw.Prepare(r, t)` - the runner's prepare (clock, rclone version,
      runtime free, `Target.Prepare` with `ConnectRetries`). `Target.Prepare` is idempotent: the NAS is woken at most
      once per occurrence because nothing shuts it down until step 4 (one NAS wake for all NAS passes).
      - `po.Stopped` -> `rw.Abandon(r)`; stop processing (remaining rows stay QUEUED).
      - not OK with a local fault (`AAM-CLK-03`, `AAM-TOOL-01`, `AAM-TOOL-03`, `AAM-SYS-05`, `AAM-SYS-13`) -> `Finish(FAILED, fault)`.
      - not OK with a `Target.Prepare` fault (NAS-*, CLD-*, SYS-14) -> `Finish(AUDIT_INCOMPLETE, AAM-AUD-02,
        detail.transport.fault = <code>)`. For every later row of this occurrence the same Prepare is attempted again
        (idempotent; a NAS that came up late is used).
   c. **First-upload guard (P-3, PROPOSED)**: if the target is in first-upload state (spec 07 s6.10.1) ->
      `Finish(AUDIT_INCOMPLETE, AAM-AUD-02, detail.audit.verdict = "first_upload")`; notify should not mail it
      (PROPOSED-ADD to 03 s7.4). Reason: during the first upload every file is "missing" with an old time.
   d. **One-way** (F13; R3 D): `b := store.NewestTransferredBackup(target, fy)` (newest by id, so a later FAILED/ABANDONED transferred row
      counts). Two-way (no `--one-way`) ONLY when ALL hold: `b != nil`, `b` is good (`status.IsGood`), `b.mode == SYNC`, and
      `b.detail.deletes_held == false` (field present and false). Every other case (nil, not good, COPY_ONLY, missing field, unparsable) =
      `oneWay = true`. An unknown or unhealthy state chooses one-way: extra destination files never lose data and a `-` entry
      cannot fail the audit. (Replaces "oneWay = b == nil || deletes_held != false", which ignored a failed newest row.)
   e. `rw.SetPhase(check)`. Step `audit` (03 s13 row 12 cloud, row 13 nas; `--one-way` when `oneWay`), limit =
      `deadline_at - now` (remaining audit budget; <= `BudgetMinRemaining` -> runner writes MISSED/budget via HeadCheck
      semantics: call `rw.Finish(MISSED, budget, AAM-RUN-03)`).
      `Killed == stop` -> `rw.Abandon(r)`, stop processing.
   f. Parse `diff.txt` (`ParseCombined`), final-attempt errors -> `TransportFault`. Times: `SourceTimes` for `+`/`*`,
      `AncestorTimes` for `-`, NAS only `DestTimes` for `*` (each with limit = remaining budget; a timeout = unknown).
      `ref := store.LastGoodForFY(target, fy)` (R3 F name).
   g. `v := verify.DecideAudit{...}`. `rw.SetPhase(post)`.
   h. If `r` is the last row of the occurrence: run the retired-FY watch (s6.6) when `po.FYActionsAllowed` and mode
      `fy`; put the changed FY names into this row's `detail.audit.retired_changed`.
   i. `rw.Finish(v.Status, "", v.Fault, detail.audit{verdict, differences, pending, one_way})`.
3. After the last row is terminal (or a stop): if not stopped, `notify.AuditEnd(ctx, target, allOK, lastRowID)` where
   allOK = every row VERIFIED or PENDING_BACKUP. (R3 F / ER-12: the audit incident is closed at occurrence level only:
   AUDIT_FAILED > AUDIT_INCOMPLETE > close. Per-row OnRunEnd never closes class `audit`, see 14 s6.5.)
4. **Finish** (not on stop): `rw.FinishTarget(t, rows, shutdownAllowed = true)`. For an audit, the NAS is shut down when
   `nas.shutdown_after_backup` and `nas_woken_by_us` are set, whatever the verdicts (v1 `integrity_audit_flow`:
   "one lan_shutdown_task after the last pass, only if a wake happened"). Errata E-e: 03 s18.14 only states the
   backup rule. A pending after_crash row of this occurrence postpones Finish (same rule as backups).
5. No healthcheck pings for audits (03 s18.13 names backup occurrences only). No transport retry rows for audits.

### s6.5 `DecideAudit` [pure] (first matching row wins)

| # | Condition | Status | Fault |
|---|---|---|---|
| 1 | `SpawnErr` or `Killed` in stall, wall, deadline | AUDIT_INCOMPLETE (`Note killed:<k>`) | AAM-AUD-02 |
| 2 | `Exit == 0` and (`!DiffParsed` or every entry `=`) | VERIFIED | - |
| 3 | `Exit == 0` and a non-`=` entry | AUDIT_INCOMPLETE (contradictory) | AAM-AUD-02 |
| 4 | `TransportFault != ""` | AUDIT_INCOMPLETE (transport) | AAM-AUD-02 |
| 5 | `Exit != 1` or `!DiffParsed` | AUDIT_INCOMPLETE (unparsable) | AAM-AUD-02 |
| 6 | `Exit == 1` and no non-`=` entry | AUDIT_INCOMPLETE (contradictory) | AAM-AUD-02 |
| 7 | `Exit == 1`: classify each non-`=` entry (below); every entry pending | PENDING_BACKUP | - |
| 8 | otherwise | AUDIT_FAILED | AAM-AUD-01 |

Per-entry "pending" rule (rows 7/8). Unknown is never pending:
- `RefStart == nil` -> no entry is pending.
- `+`: `SourceTimes[k].Known` and `*RefStart < T <= Now` (03 s18.11 "> started_at"; `<= Now` because a future time proves nothing, v1 `_after`).
- `*`: as `+`; and (P-4, NAS only) if `DestTimes[k].Known` and `|dest - src| <= 2 s` -> not pending (same version on
  both sides with other bytes = corruption, v1 `_changed_file_is_pending`; 2 s = the TREE `--modify-window`).
- `-` (only when `!OneWay`; P-2): ancestor time Known and `*RefStart < T <= Now`.
- `!`: never pending (read error, fail closed, v1 BUG-04).
`Differences` = number of non-`=` entries; `Pending` = number of pending entries.

### s6.6 Retired-FY watch [io driver + pure rule]

1. `m := SettingsWithPrefix("fy_state:<t>:")`; for each FY with value `retired` and a parsable `fy_retired_at:<t>:<fy>`
   (missing = skip, e.g. the install-floor case of spec 07 s6.15.6).
2. `n := Source.NewestTime(source.path\<fy>)` (P-5: newest of mtime and creation time over every file AND folder
   under it, folders included; a missing folder or error = `Known=false`, logged WARN, no raise).
3. `DecideRetiredWatch(n, retiredAt)` [pure] = `n.Known && n.T > retiredAt` (strict).
4. Changed -> `notify.Raise(AAM-FY-02 WARNING, class retired_changed, target, fy)` (notify keeps one open incident; the
   class never repeats; closed only by `extend_final`/`retire_folder`). The FY name goes into `retired_changed`.

---

## s7 External commands

| Call | 03 ref | Limit | Exit handling |
|---|---|---|---|
| `rclone check` audit cloud / nas | s13 rows 12 / 13 | remaining audit budget | s6.5 |
| `rclone check` daily (called by runner) | rows 10 / 11 | `StepLimitCheck` | s6.3 |
| prepare steps | via runner (spec 07 s6.5) | | |
| stat of source / UNC destination paths | `source` package | remaining budget | timeout = unknown |

---

## s8 Config keys and constants

Config: `source.mode`, `source.path` (`<src(p)>`, watch folders), `jobs.audit_max_hours` (deadline, via runner),
`nas.shutdown_after_backup` (Finish, via runner). Constants: `StepLimitCheck`, `BudgetMinRemaining` (PROPOSED-ADD,
spec 07), `MarkerName` (excluded by TREE argv). The 2 s window in P-4 is the TREE `--modify-window 2s` value:
**PROPOSED-ADD** constant `ModifyWindow = 2 s` (owner rclone) so argv and P-4 share one name.

---

## s9 Logging and events

`run_start`, `phase`, `run_end` (through RowWriter), `incident` (FY-02 raise, by notify), `nas_wake`/`nas_shutdown`
(by nas/runner). audit logs one `phase` event per row with fields `verdict, differences, pending, one_way, note`.
Event Log per row through the runner (R3 ids 1..1000 per 21 s6.11: 200 VERIFIED/PENDING_BACKUP, 201 AUDIT_INCOMPLETE, 202 AUDIT_FAILED/FAILED/MISSED/ABANDONED).

---

## s10 Failure behaviour

| Failure | Behaviour | Status |
|---|---|---|
| Crash mid-audit | sweep: ABANDONED crash + after_crash row if budget left (spec 07 s6.12) | ABANDONED |
| Clock jump | prepare `SKEWED`/`Behind` -> FAILED `AAM-CLK-03`; ForwardSuspect -> retired watch skipped | FAILED |
| Runtime disk full | prepare FAILED `AAM-SYS-05` | FAILED |
| SMB flap / GCS outage | transport fault -> AUDIT_INCOMPLETE (never "differences", v1 WP7) | AUDIT_INCOMPLETE |
| rclone hang | stall/wall/deadline kill -> AUDIT_INCOMPLETE | AUDIT_INCOMPLETE |
| DB busy | RowWriter retries (spec 07 s6.16) | - |
| Secrets unreadable | cloud Prepare `AAM-SYS-14` -> AUDIT_INCOMPLETE | AUDIT_INCOMPLETE |
| Source stat errors | entries with unknown times are not pending -> AUDIT_FAILED (fail closed) | AUDIT_FAILED |
| Stop | ABANDONED stop; remaining rows stay QUEUED; no Finish | ABANDONED |

---

## s11 Security notes

The audit only runs `rclone check` (read-only). It never writes to a target, never adopts markers, never changes
settings. Paths from `diff.txt` are used only as map keys and as stat paths joined under `<src(p)>` / `<remote(p)>`;
a path containing `..` or a drive/root is treated as unknown time (never stat outside the root, v1 `_safe_relative`).

---

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| runs row writes, prepare steps, Finish counters | runner (07) |
| argv, combined/log parsing, transport phrases | rclone (10) |
| incident keys, closing, mails | notify (14) |
| stat implementation | source (09) |
| verify: any I/O or clock read | - |

---

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| VER-001 | unit | daily spawn error | SpawnErr | could_not_check AAM-CHK-02 | M2 |
| VER-002 | unit | daily killed | Killed wall / stall / deadline | could_not_check | M2 |
| VER-003 | unit | exit 0 clean | entries all `=` | pass | M2 |
| VER-004 | unit | exit 0 no diff file | DiffParsed false | pass | M2 |
| VER-005 | unit | exit 0 contradictory | one `+` | could_not_check | M2 |
| VER-006 | unit | exit 2 | | could_not_check | M2 |
| VER-007 | unit | exit 1 unparsable | DiffParsed false | could_not_check | M2 |
| VER-008 | unit | exit 1 no entries | | could_not_check | M2 |
| VER-009 | unit | AF-12 boundary | T = SyncStartedAt / T = SyncStartedAt - 1 s | excused / failing differences | M2 |
| VER-010 | unit | locked excused | `+ a.xlsx`, Locked has `A.XLSX` | pass, ExcusedLocked 1 | M2 |
| VER-011 | unit | locked counted once | locked AND T after start | ExcusedLocked 1, ExcusedAF12 0 | M2 |
| VER-012 | unit | unknown time | Known false | failing -> differences AAM-CHK-01 | M2 |
| VER-013 | unit | `!` not locked | | could_not_check AAM-CHK-02 | M2 |
| VER-014 | unit | `!` locked | | pass | M2 |
| VER-015 | unit | `-` entry | | could_not_check | M2 |
| VER-016 | unit | difference beats error | one failing `*` + one `!` | differences | M2 |
| VER-017 | unit | counts | 3 excused AF-12, 1 locked, 1 failing | DiffTotal 5, counts exact | M2 |
| VER-018 | unit | path normalisation | `\Clients\A.txt` vs `clients/a.txt` | same key | M2 |
| VER-019 | unit | precheck table | all rows of s6.2 | as table | M3 |
| VER-020 | unit | creation time (P-1) | mtime old, creation after start | excused (source helper input) | M2 |
| VER-060 | unit | audit spawn / killed | | AUDIT_INCOMPLETE AAM-AUD-02 | M6 |
| VER-061 | unit | audit exit 0 clean | | VERIFIED | M6 |
| VER-062 | unit | audit exit 0 contradictory | `*` entry | AUDIT_INCOMPLETE | M6 |
| VER-063 | unit | transport beats differences | exit 1, entries, TransportFault AAM-NAS-07 | AUDIT_INCOMPLETE | M6 |
| VER-064 | unit | exit 2 / unparsable | | AUDIT_INCOMPLETE | M6 |
| VER-065 | unit | exit 1 no entries | | AUDIT_INCOMPLETE | M6 |
| VER-066 | unit | all pending | `+` T > RefStart | PENDING_BACKUP, Pending 1 | M6 |
| VER-067 | unit | boundary | T == RefStart | AUDIT_FAILED (strict >) | M6 |
| VER-068 | unit | future time | T = Now + 1 s | AUDIT_FAILED | M6 |
| VER-069 | unit | no reference | RefStart nil | AUDIT_FAILED | M6 |
| VER-070 | unit | `!` never pending | | AUDIT_FAILED | M6 |
| VER-071 | unit | `-` ancestor changed (P-2) | OneWay false, ancestor T > ref | PENDING_BACKUP | M6 |
| VER-072 | unit | `-` ancestor unknown | | AUDIT_FAILED | M6 |
| VER-073 | unit | NAS same mtime corruption (P-4) | `*`, src T > ref, dest within 2 s | AUDIT_FAILED | M6 |
| VER-074 | unit | NAS dest older | dest differs by 3 s | PENDING_BACKUP | M6 |
| VER-075 | unit | mixed | 2 pending + 1 real | AUDIT_FAILED, Differences 3, Pending 2 | M6 |
| VER-080 | unit | retired watch | n.T > retiredAt / == / unknown | true / false / false | M6 |
| VER-100 | component | cloud audit clean | fakerclone check exit 0 | row VERIFIED, detail.audit | M6 |
| VER-101 | component | one-way on deletes_held | newest transferred row deletes_held true | argv has `--one-way`, detail one_way true | M6 |
| VER-102 | component | two-way | newest transferred row SUCCESS, mode SYNC, deletes_held false | no `--one-way` | M6 |
| VER-102a | component | one-way unless healthy SYNC (R3 D) | newest transferred row: FAILED (deletes_held false); COPY_ONLY; SUCCESS SYNC with deletes_held field absent | argv has `--one-way` in all three | M6 |
| VER-103 | component | no transferred row | | one-way | M6 |
| VER-104 | component | newest row not transferred | newest FAILED in guards (`sync_started_at` NULL), older SYNC SUCCESS held false | two-way (the older TRANSFERRED row is used; a row that never transferred is skipped, but a transferred FAILED row is not, VER-102a) | M6 |
| VER-105 | component | NAS one wake | 3 passes | Target.Prepare first call wakes (fakewin magic packet once), Finish once after last row | M6 |
| VER-106 | component | NAS shutdown after audit | woken, verdict AUDIT_FAILED | FinishTarget called with shutdownAllowed | M6 |
| VER-107 | component | prepare transport fault | NAS-02 | AUDIT_INCOMPLETE AAM-AUD-02, detail.transport.fault NAS-02 | M6 |
| VER-108 | component | prepare local fault | version mismatch | FAILED AAM-TOOL-01 | M6 |
| VER-109 | component | budget | second row with 30 s left | MISSED budget | M6 |
| VER-110 | component | stop | cancel during check | ABANDONED stop, later rows QUEUED, no Finish, no AuditEnd | M6 |
| VER-111 | component | retired watch raises | retired FY folder file newer than fy_retired_at | Raise FY-02, last row retired_changed ["FY25-26"] | M6 |
| VER-112 | component | watch skipped untrusted clock | ForwardSuspect | no raise | M6 |
| VER-113 | component | watch skip no retired_at | fy_state retired, no fy_retired_at | no raise | M6 |
| VER-114 | component | AuditEnd once | 2 rows VERIFIED + AUDIT_FAILED | AuditEnd(allOK=false) once after the last row | M6 |
| VER-115 | component | first-upload guard (P-3) | target in first upload | AUDIT_INCOMPLETE verdict first_upload, no check run | M6 |
| VER-116 | component | read-only | full audit | fakerclone call log contains only version and check commands | M6 |
| VER-117 | component | whole_drive | | one pass, no watch | M6 |
| INT-VER-001 | integration | real rclone local->local `-` and `!` symbols | dest-only file, unreadable file | parser and verdict as s6.5 (SPK-06) | M0/M6 |

---

## s14 Mutation-check targets

- AF-12 `T >= SyncStartedAt` vs `>` (VER-009).
- audit `RefStart < T` vs `<=` (VER-067); `T <= Now` (VER-068).
- Rule order: transport before differences (VER-063); locked before AF-12 (VER-011); difference before error (VER-016).
- `oneWay = !(b != nil && good && SYNC && deletes_held == false)` (VER-101..104, 102a).
- P-4 `<= 2 s` (VER-073/074); watch `>` strict (VER-080).
- `DailyPrecheck` transfers `> 0` (VER-019).

---

## s15 UNVERIFIED items and open questions

- SPK-06: the `-` and `!` symbols of `--combined`, and the exit code when only `!` entries exist. SPK-17: `--files-from-raw`
  path form on UNC. Until proven, rows 13-15 of s6.3 and the `!` rules in s6.5 are fail-closed assumptions.
- P-1..P-5 are PROPOSED refinements taken from v1 ground truth (`audit_pending.py`, `lan_sync.py`); Opus accepts or
  drops each (tests VER-020, VER-071..074, VER-115, P-5 in VER-111 are tagged with the P number).
- v1 also failed the audit when the waiting deletes exceeded the G3 limits (tripwire). Not carried over (the next
  backup's G3 covers it); reviewer to confirm.
- v1 used `--checkers 1` for the hash audit on the slow HDD; 03 s13 row 12/13 use CLOUDX/NASX checkers 8/4. Spec 10 question.
- A retired FY folder that was deleted entirely raises nothing (Known=false). Reviewer to confirm.
