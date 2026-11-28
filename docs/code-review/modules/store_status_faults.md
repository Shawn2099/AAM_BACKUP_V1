# Code review: internal/store, internal/core/status, internal/core/faults

Read-only review. No code was modified. Date of review: 2026-11-29.

## Scope

Packages reviewed (Go module in `v2/`):

- `v2/internal/store/` - db.go, migrate.go, migrations/001_init.sql, runs.go, decisions.go, incidents.go, notifications.go, settings.go, configchanges.go, backup.go, retention.go
- `v2/internal/core/status/` - status.go, closes.go
- `v2/internal/core/faults/` - codes.go, faults.go, catalog.go

Specs used:

- `docs/v2-lean/plan/02_MODULE_SPECS/02_store.md` (s1-s16, test table s13)
- `docs/v2-lean/plan/02_MODULE_SPECS/03_status.md` (s1-s15, test table s13)
- `docs/v2-lean/plan/02_MODULE_SPECS/04_faults.md` (s1-s15, catalogue s6.4, variables s6.5, test table s13)
- `docs/v2-lean/plan/03_DATA_AND_FORMATS.md` s3.1-s3.8 (schema, DSN, settings keys)

Checks run:

- `go test ./internal/store/ ./internal/core/status/ ./internal/core/faults/` - all pass (result served from cache; source unchanged since last run).
- `go vet` on the three packages - clean.
- Scripted comparison of the 63 fault entries in catalog.go against 04 s6.4: code set, Kind, Critical, Status, Retry, Class, Who, Title, What, Risk, and placeholder set vs Vars. All 63 match on these fields (Steps not compared by script).
- Grep for every function named in 02 s3 and s16 across `v2/`.

## What matches spec

Store:

- DSN pragmas for writer and reader are identical to 03 s3.1 (`busy_timeout(10000)`, `journal_mode(WAL)`, `synchronous(FULL)`, `foreign_keys(1)`, `_txlock=immediate`, `query_only(1)`, `mode=ro`); pool sizes 1 and 4.
- `001_init.sql` matches 03 s3.2-s3.5 column by column (names, order, NOT NULL, defaults), has the three `runs` indexes, `decisions_open`, `incidents_open`, six tables, and the final `min_reader_version` insert. No CHECK constraints.
- `(*DB).Write` uses one writer connection and BEGIN IMMEDIATE via `_txlock`; commit on nil, rollback otherwise.
- Inside the store package, every in-tx write and in-tx read uses `tx.tx`; no store function called from a `Write` closure reads through the reader pool (callers are covered in S3). `applyMigrations`, `RecordConfigChange`, `SetSetting`, `PurgeRuns` and the other `(*DB)` wrappers that run writes go through `Write`.
- `InsertOccurrence` validates job/target/scheduled_for/deadline and QUEUED status before any insert (ErrMixedOccurrence); inserts run in the caller's tx.
- `NextRunnable` (not_before NULL or <= now, id order, job IN list), `MarkRunning` / `SetPhase` / `StartTransfer` / `Finish` / `MergeDetail` WHERE guards, `Supersede` and `DeleteQueuedRetries` restricted to QUEUED, `AbandonRunning`, `UnresolvedAbandoned` (r2.id > r.id and fy match), `CountAbandoned` excluding `upgrade`, `LastGoodForFY` / `LastGoodForTarget` / `HasGoodSince` ordering (`started_at DESC, id DESC`) and good set from `status.GoodStatuses()`.
- Boundaries: `OpenDecision` uses `expires_at > now` (strict), `HeldExpired` uses `held_until < now`, `PurgeRuns` uses strict `< cutoff`, `NotificationsBetween` half-open.
- `PurgeRuns` implements rules 1-5 of 02 s6.7 (newest good per (target, fy); newest scheduled per (job, target); incident-referenced rows kept).
- Migrations: contiguity check (`loadMigrations`), pre-copy `aam.pre-NNN.db` via VACUUM INTO before migrating a non-empty DB, one tx per migration with `PRAGMA user_version` set inside the tx, ErrMigration wrapping.
- Open order: quick_check, user_version, reader-version refusal (K > newest), tool-mode ErrNotMigrated, migration, reader pool. Tool mode never creates or restores.
- Auto-restore candidate check (`backupUsable`): quick_check, user_version >= 1, min_reader_version <= newest; damaged DB moved to `aam.db.corrupt-<ts>`, backups never deleted.
- Settings key builders match 03 s3.7 strings (`schedule_changed_at:<job>:<target>` with trailing colon for empty target, `fy_state:`, `final_deadline:`, `fy_active_since:`, `fy_retired_at:`, `first_run:`, `baseline_since:`, `adopted_marker_id:`).
- `ListBackups` ignores non-matching names and `.tmp` files; `PruneBackups` deletes all but the newest `keep`.

Status:

- `Status` constants, `Parse` (exact, case-sensitive), `IsTerminal` (unknown = terminal), `Category` table with unknown -> action, `IsGood` (backup only; SUCCESS, COPY_ONLY, LOCKED_FILES), `GoodStatuses`.
- `Allowed` table (backup / weekly_audit / report-maintenance columns) and `ReasonAllowed` table match 03 s6.3 and s6.4.
- `Label` table including LOCKED_FILES plural boundaries (count <= 0 -> "Completed except open files"), `TriggerLabel` table, `IsCatchup` strict `>` 5 minutes.
- `ClosesIncident` rules R0-R9 match 03 s6.9 row by row (R1 empty-FY rule, R2 TARGET FY-agnostic, R3 G1/BACKSTOP FY-sensitive, R5 SYNC-only copy_only, R7 stale FY-agnostic, R8 audit VERIFIED / PENDING_BACKUP, verdict match exact PASS/ADOPTED).

Faults:

- 63 catalogue entries, equal to the 63 codes in 04 s6.4. Kind, Critical (exactly FY-01, RUN-05, SYS-11, SYS-12, SVC-01, SVC-03), Class, Retry, Status and Who match the spec header of every entry. Title, What and Risk strings match the spec text exactly (script comparison). Every placeholder used in the catalogue is in the s6.5 table and in the entry's Vars; no entry uses an undeclared variable.
- `varFallbacks` equals the 22 rows of the 04 s6.5 table (names and fallback text).
- `Lookup` (exact, unknown -> AAM-SYS-13 with false), `All` (sorted copy, cloneFault deep copies slices), `TargetPhrase`, `Retryable` (Retry == "yes"), `FatalTransport` (the 7 spec codes), code constants in `codes.go` (one per entry).
- `FormatBytes` and `FormatCount` give the values listed in FLT-013 and FLT-014 (including `1048575` -> `1024.0 KiB`).
- Placeholder substitution does not re-scan substituted values (no injection of braces); missing values use the fallback and are recorded in `Missing`.

## Findings table

Severity: Important / Moderate / Minor. Confidence: High only where the code and spec text were both quoted and checked; otherwise Medium or Low.

| ID | Severity | File:line | Summary | Spec | Confidence |
|---|---|---|---|---|---|
| S1 | Important | `v2/internal/store/` (no definition anywhere in `v2/`) | About 10 store functions required by 02 s3.3 / s16 (incl. ADDED-R3) are not implemented: `RunsBetween`, `NewestTransferredBackup`, `OccurrenceGood`, `MaxStartedAt`, `SumDeleted`, `HeavyBusy`, `RowsInPeriod`, `NewestTerminal`, `NewestWithStatus`, `BackupRowsNewestFirst`. Several are M2 test items (STO-037, STO-054, STO-058, STO-059, STO-061). | 02 s3.3, s6.8, s13, s16 | High |
| S2 | Important | `v2/internal/core/status/status.go` (no `EventID`, no `Worst`) | `EventID(Status) int` (03 s6.7) and `Worst([]Status) Status` (03 s6.8) do not exist. Spec tests STA-015..018 cannot exist. Runner needs EventID; notify audit close needs Worst (ER-12). | 03 s3, s6.7, s6.8, s13 | High |
| S3 | Moderate | `v2/internal/store/db.go:285-299`; `runs.go:242`, `:725`, `:743`, `:754`; `settings.go:106`, `:119`, `:143` | `Tx` has no read variant for `GetRun`, `LastGoodForTarget`, `HasGoodSince`, `Running`, `GetTime`, `GetInt`, `GetJSON`, though the spec marks them R,T. Inside a `Write` closure these reads go through the reader pool and cannot see the closure's uncommitted rows. Current caller `runner/terminal.go:23-58` relies on this (intentionally excludes the row being finished). | 02 s3.2, s3.3, s3.7 (R,T), s6.1 | High (mechanism); Medium (impact) |
| S4 | Moderate | `v2/internal/store/db.go:151-153`, `:167-170`, `:253` | Any error from `quick_check` (including SQLITE_BUSY or I/O error) is treated as corruption; ModeService then moves the live `aam.db` to `aam.db.corrupt-<ts>` and copies the newest backup into place, losing rows written since that backup. Spec says "scan error = damaged", so the code matches the spec, but the spec rule has no distinction between corruption and transient errors. | 02 s6.1 step 3-4, s6.3 | Low (trigger likelihood) |
| S5 | Moderate | `v2/internal/store/runs.go:198-239` | `Finish` accepts any terminal status from a QUEUED row (WHERE status IN ('QUEUED','RUNNING')). A backup row can become SUCCESS with `started_at` NULL. Such a row is excluded by `HasGoodSince` and sorts last in `LastGoodForFY`. Spec text is ambiguous ("QUEUED allowed for MISSED/budget" in 02 s3.3 vs "QUEUED or RUNNING -> any terminal" in 02 s5). | 02 s3.3 (Finish), s5 | Medium |
| S6 | Moderate | `v2/internal/store/db.go:180-187` | Missing or unparsable `min_reader_version` is silently accepted (`err == nil && ok`, `convErr == nil`). Spec says treat as damaged schema and return ErrMigration. A DB whose version row is lost is opened by an older binary with no refusal. | 02 s6.1 step 5 | High |
| S7 | Moderate | `v2/internal/store/backup.go:124-129` | Rename failure of the damaged `-wal` / `-shm` is ignored (`_ = os.Rename`). If it fails, the stale WAL stays beside the restored `aam.db`, and SQLite may replay it into the restored file. The spec PROPOSED-ADD in 02 s4 exists to prevent exactly this. Autorestore still reports success. | 02 s4 (PROPOSED-ADD), s6.3 step 2 | Medium |
| S8 | Moderate | `v2/internal/store/db.go:114-122`; `backup.go:116` | When `aam.db` is missing (not damaged), no stale `aam.db-wal` / `-shm` is moved aside before restoring. Same replay risk as S7. | 02 s4, s6.3 | Low |
| S9 | Moderate | `v2/internal/store/*_test.go` | Spec store tests with no test carrying their ID: STO-030 (Finish from QUEUED), STO-038, STO-039, STO-040, STO-046 (RecordConfigChange forced failure, nothing written; no test calls RecordConfigChange), STO-051 (PurgeRuns rules 4-5), STO-056, STO-058, STO-059, STO-061, INT-STO-001. Several target functions do not exist (S1). | 02 s13 | High |
| S10 | Moderate | `v2/internal/core/faults/faults_test.go:99-291` | FLT-004, FLT-005, FLT-007, FLT-008, FLT-009, FLT-010, FLT-011, FLT-016, FLT-019 are not in the test file. The `Render` substitution, fallback, Missing list, value cleaning and truncation (`faults.go:159`, `:185`, `:229`) have no direct test. | 04 s13 | High |
| S11 | Minor | `v2/internal/store/db.go:124-140` | ModeReadOnly returns before the `min_reader_version > newest` check. Spec says "all modes". Read-only inspection (support bundle) of a newer DB is not refused. | 02 s6.1 step 6, 03 s3.8 | High |
| S12 | Minor | `v2/internal/store/runs.go:592-619` | `AbandonRunning(reason)` writes any reason string; spec requires status/reason assertion on terminal writes (03 s4.3). Callers are expected to pass crash/stop/upgrade. | 03 s4.3, 02 s3.1 ErrBadStatus | Medium |
| S13 | Minor | `v2/internal/store/settings.go:119` | `GetInt` returns `int`; spec signature is `(int64, bool, error)`. | 02 s3.7 | High |
| S14 | Minor | `v2/internal/store/runs.go` (all write methods are `*Tx` only) | Spec 02 s3.2 says each write method also has a `(*DB)` wrapper. Only InsertNotification, CreateDecision, MarkDecision, PutIncident, CloseIncident, ExpireDecisions, PurgeRuns, RecordConfigChange, SetSetting have one. Missing for run writes (InsertRun, MarkRunning, Finish, Supersede, ...). | 02 s3.2 | High |
| S15 | Minor | `v2/internal/store/runs.go:230` | `Finish` writes `buildinfo.TS(t.EndedAt)` without a zero check; a zero EndedAt is stored as year 0001, making `PurgeRuns` treat the row as ancient. | 02 s6.7 rule 2 | Medium |
| S16 | Minor | `v2/internal/store/runs.go:460`; `:808-811` | `QueuedFor` uses `+job = ?` and `+target = ?`, which disables index use on those columns. Spec SQL intent is "runs_open + filter". No correctness impact. | 02 s3.3, s6.5 | Medium |
| S17 | Minor | `v2/internal/store/backup.go:62-69` | `PruneBackups(root, 0)` deletes every backup (no lower bound on `keep`). Caller (maint, not yet implemented) must validate `DBBackupsKept >= 1`. | 02 s3.8, 03 s9 | Medium |
| S18 | Minor | `v2/internal/store/settings.go:173-176` | `SettingsWithPrefix` uses `LIKE`, which is ASCII case-insensitive in SQLite. Prefix `fy_state:nas:` also matches `fy_state:NAS:...`. Only matters if target names can differ by case. | 02 s3.7 | High (SQLite behaviour); Low (impact) |
| S19 | Minor | `v2/internal/store/db.go:253` | `PRAGMA quick_check` without the `(1)` limit. Spec says `quick_check(1)`. Slower on large DBs, same result. | 02 s6.1 step 3 | High |
| S20 | Minor | `v2/internal/store/db.go:285-299` | `Write` has no `defer` rollback on panic. With one writer connection, a panic in `fn` leaves the transaction open and blocks all later writes in the process. | 02 s3.2 | Medium |
| S21 | Minor | `v2/internal/store/db.go:332-359` | `InspectPragmas` dereferences `d.w`, which is nil for ModeReadOnly (panic). `ExecWriterForTest`, `ExecReaderForTest`, `ExplainPlansForTest`, `InspectPragmas`, `ListObjects` are exported from production code. No production callers found. | 02 s3.2 | High |
| S22 | Minor | `v2/internal/store/runs.go:167-175` | `SetMode(..., nil)` overwrites `decision_id` with NULL. Spec says the same UPDATE, so this is a trap rather than a deviation. No caller sets decision_id before SetMode today. | 02 s3.3 | Low |
| S23 | Minor | `v2/internal/core/status/status.go:32-40` | Type is named `Cat` (constants typed `Cat`); spec says `type Category string` with `CatRunning Category`. API name mismatch only. | 03 s3 | High |
| S24 | Minor | `v2/internal/core/status/status_m2_test.go:18-114`; `status_test.go` | Test names reuse spec IDs STA-015..034 for ClosesIncident cases that do not match the spec test IDs (STA-015 is EventID in the spec). STA-019 exhaustive oracle table is absent. STA-016..018 (Worst) absent. | 03 s13 | High |

## Details

### S1 Missing store functions (Important)

The following are in 02 s3.3 or s16 but have no definition under `v2/` (checked with grep, excluding tests):

| Function | Spec | Used by (per spec) | Spec test |
|---|---|---|---|
| `NewestTerminal` | 02 s3.3 line 150 | audit, report | - |
| `NewestWithStatus` | 02 s3.3 line 151 | web decision cap | - |
| `BackupRowsNewestFirst` | 02 s3.3 line 152 | notify (locked escalation) | STO-038 (M6) |
| `RowsInPeriod` | 02 s3.3 line 153 | report, web | STO-039 (M6) |
| `SumDeleted` | 02 s3.3 line 146 | runner plan | STO-037 (M2) |
| `HeavyBusy` | 02 s3.3 line 156, s6.8 | web, cli, setup | STO-040 (M5) |
| `MaxStartedAt` | 02 s3.3 line 161 | runner prepare, maint, doctor | STO-054, STO-061 (M2) |
| `RunsBetween` | 02 s16 | report, web | STO-059 (M2) |
| `NewestTransferredBackup` | 02 s16 | audit (13) | STO-059 (M2) |
| `OccurrenceGood` | 02 s16 | tick, report, notify | STO-058 (M2) |

No caller in the repository references these names, so nothing fails to compile and no runtime failure occurs today. The gap blocks the modules that the spec assigns to them. Milestone numbers come from the test table in 02 s13.

### S2 Status EventID and Worst (Important)

`status.go` ends at `TriggerLabel` (line 252). Neither function is defined anywhere in `v2/`. Spec 03 s6.7 fixes the numeric ids (200, 201, 202, 203, 0 with unknown -> 202). Spec 03 s6.8 fixes the rank order (unknown > BLOCKED > FAILED > CHECK_FAILED > AUDIT_FAILED > ABANDONED > MISSED > PARTIAL > AUDIT_INCOMPLETE > COPY_ONLY > LOCKED_FILES > RETIRED > PENDING_BACKUP > VERIFIED > SUCCESS, with any non-terminal -> RUNNING). Scenario: the runner's terminal path cannot compute the Event Log id, and an audit occurrence cannot be evaluated with the FAILED > INCOMPLETE > close rule of ER-12, so `ClosesIncident` would be called with the wrong `out.Status`.

### S3 Reads inside a write transaction (Moderate)

`(*DB).Write` (db.go:285-299) gives `fn` only a `*Tx`. The `Tx` type has read methods for `GetSetting`, `HasRowsFor`, `NewestScheduledFor`, `QueuedFor`, `GetIncident`, `OpenIncidents`, and others, but not for `GetRun`, `LastGoodForTarget`, `HasGoodSince`, `Running`, `GetTime`, `GetInt`, or `GetJSON`. A caller inside a closure that does this:

    err := db.Write(ctx, func(tx *store.Tx) error {
        id, _ := tx.InsertRun(ctx, ...)
        r, err := db.GetRun(ctx, id)   // reader pool: row not visible yet
        ...
    })

gets `ErrNotFound`, because the reader sees only committed data. The spec table 02 s3.2-s3.7 marks these as R,T, so the intended API has `tx` variants. Current caller `runner/terminal.go:23` opens a `Write` and calls `r.d.Store.GetTime` / `HasGoodSince` at lines 55-58. The result is correct today: the row being finished is intentionally excluded, and the read sees the pre-transaction state. The code depends on that accident of snapshot isolation and has no comment saying so. The post-commit `GetRun` calls in `runner/occurrence.go:258-264` and `runner/terminal.go:70` run after `Write` returns and are fine.

### S4 Corruption detection (Moderate, Low confidence)

`OpenWithMigrations` (db.go:150-172) calls `autoRestore` on any `quickCheck` error. `quickCheck` (db.go:251-260) returns the error for any query failure, not only for `SQLITE_CORRUPT` / `SQLITE_NOTADB`. The spec (02 s6.1 step 3) says "Open error, scan error, SQLITE_NOTADB, or a value other than ok = damaged", so this is the specified behaviour. The concern is that a busy timeout or I/O error at startup moves a healthy DB aside and restores up to 24 h old data. I did not find a concrete trigger in the code; the probability depends on how often another process holds the database at startup.

### S5 Finish from QUEUED (Moderate)

`Finish` (runs.go:198-239) rejects only non-terminal `t.Status`, then runs `UPDATE ... WHERE id = ? AND status IN ('QUEUED','RUNNING')`. A QUEUED backup row can be finished SUCCESS without `MarkRunning`, so `started_at` stays NULL. `HasGoodSince` (`started_at >= since`) then ignores it, and `LastGoodForFY` (`ORDER BY started_at DESC, id DESC`) puts it last (SQLite sorts NULL first ascending, so last descending). Result: first-upload state (E-09) and the previous-FY rule can read a protected backup as missing. The spec wording is ambiguous, so the fix may be a spec clarification rather than code; Medium confidence.

### S6 min_reader_version parsing (Moderate)

db.go:180-187:

    if uv > 0 {
        minVerStr, ok, err := getSettingQ(ctx, wPool, KeyMinReaderVersion)
        if err == nil && ok {
            if minVer, convErr := strconv.Atoi(minVerStr); convErr == nil && minVer > newest {

A missing row, a query error, or a non-integer value all fall through and the DB opens. Spec 02 s6.1 step 5: "missing or unparsable -> treat as damaged schema: ErrMigration". Scenario: a DB migrated by a newer binary has its `settings` row for `min_reader_version` damaged; the older binary opens it, sees `uv` greater than its newest, applies nothing (db.go:195-205 skip path) and writes with the old code.

### S7 and S8 Stale WAL during restore (Moderate, Low to Medium confidence)

backup.go:124-129 renames `-wal` / `-shm` after the main file and ignores errors:

    for _, suffix := range []string{"-wal", "-shm"} {
        src := dbPath + suffix
        if _, stErr := os.Stat(src); stErr == nil {
            _ = os.Rename(src, corruptPath+suffix)
        }
    }

If the rename fails, the old WAL remains at `aam.db-wal` and is next to the restored file. Spec 02 s4 (PROPOSED-ADD) says exactly that a stale WAL beside a restored DB must not be replayed. The function then returns success (backup.go:153). S8 is the same issue in the missing-file path (db.go:114-116 calls `autoRestore(..., exists=false)`), where the code never looks for `-wal` / `-shm` at all.

### S9 Store test coverage (Moderate)

Searched the store test files for each spec ID in 02 s13. No test carries these IDs: STO-030, STO-038, STO-039, STO-040, STO-046, STO-051, STO-056, STO-058, STO-059, STO-061, INT-STO-001. Some behaviour may be covered under another name (for example, Finish from QUEUED for MISSED is exercised at store_m1_test.go:287), so treat this as a traceability gap, not proof of an untested rule. Rules that are clearly untested: RecordConfigChange atomicity (STO-046), PurgeRuns rules 4-5 (STO-051), Incident.Job round trip (STO-056).

### S10 Fault rendering tests (Moderate)

faults_test.go defines FLT-001, 002, 003, 006, 012, 013, 014, 015, 017, 018, 020, 021. The following spec tests have no test in the package: FLT-004 (placeholder/Vars consistency), FLT-005 (non-empty What/Risk/Steps/Who), FLT-007 (Render with all vars, cloud phrase), FLT-008 (Render with no vars, Missing list, no leftover braces), FLT-009 (NEXT/FWD tokens never stored), FLT-010 (value cleaning and 500-rune truncation), FLT-011 (literal durations equal constants), FLT-016 (retired entry), FLT-019 (plain-English lint). The rendering code in faults.go (`cleanVar` line 159, `substitute` line 185, `Render` line 229) is what every mail body uses. The spot checks I ran (script) show the catalogue data is right, but the code paths are not covered by a test.

### S11 ModeReadOnly and reader-version check (Minor)

db.go:124-140 returns before the reader-version block at db.go:180-187. Spec 02 s6.1 step 6 says "K > newest -> ErrReaderVersion (all modes)". Impact is limited to inspection tools.

### S12 AbandonRunning reason (Minor)

runs.go:592-619 uses the `reason` argument directly in `status_reason`. Spec 03 s4.3 limits ABANDONED reasons to crash, stop, upgrade. `Finish` and `InsertRun` validate with `status.ReasonAllowed`; this path does not.

### S13 GetInt signature (Minor)

settings.go:119 returns `(int, bool, error)`. Spec 02 s3.7 lists `GetInt(ctx, key) (int64, bool, error)`. On 64-bit platforms there is no practical difference; the mismatch matters for callers written against the spec.

### S14 Missing (*DB) wrappers (Minor)

Spec 02 s3.2: "Convenience: each write method also has a (*DB) wrapper that runs it in its own Write." Only some have one. Callers that need a single-row write must write their own `Write` closure.

### S15 Zero EndedAt (Minor)

runs.go:230 passes `buildinfo.TS(t.EndedAt)` as-is. A zero time formats as `0001-01-01T00:00:00+05:30`, which sorts before every real timestamp. PurgeRuns rule 2 (`COALESCE(ended_at, scheduled_for) < cutoff`) would delete such a row once it is not the newest good or newest scheduled row. Only matters if a caller passes a zero EndedAt.

### S16 Index-defeating prefix (Minor)

runs.go:460 and the EXPLAIN query at runs.go:808 use `+job` and `+target`. The `+` makes SQLite ignore the index on those columns. Spec 02 s3.3 gives "runs_open + filter" as the intent. Correctness is unaffected. Spec 02 s6.5 requires the literal `status IN ('QUEUED','RUNNING')` term, which is present.

### S17 PruneBackups with keep <= 0 (Minor)

backup.go:67-69 clamps negative `keep` to 0, and then `baks[0:]` deletes every backup, including the only usable restore source. No caller exists yet (maint is not implemented). Config validation of `DBBackupsKept` (03 s9 default 7) should enforce `>= 1`, and PruneBackups should refuse keep < 1.

### S18 LIKE is case-insensitive (Minor)

settings.go:175 uses `"key" LIKE ? ESCAPE '\'`. SQLite's LIKE is ASCII case-insensitive by default. The escaping of `%`, `_` and `\` is correct, so the only issue is case folding. Target names are probably lowercase by config validation, which limits the impact.

### S19 quick_check(1) (Minor)

db.go:253 runs `PRAGMA quick_check`. Spec 02 s6.1 step 3 says `quick_check(1)`. `quickCheck` reads only the first row, so the result is the same; the full check takes longer on a large DB.

### S20 Panic inside Write (Minor)

db.go:289-298:

    sqlTx, err := d.w.BeginTx(ctx, nil)
    ...
    if err := fn(tx); err != nil {
        _ = sqlTx.Rollback()
        return err
    }
    return sqlTx.Commit()

There is no `defer` for rollback on panic. With `SetMaxOpenConns(1)` (db.go:244), the single writer connection stays checked out, and every later `Write` in the process blocks until busy timeout (10 s, then error). Only matters if a `fn` panics.

### S21 Test helpers and nil writer on ReadOnly (Minor)

`InspectPragmas` (db.go:332-347) uses `d.w` first. For `ModeReadOnly` `d.w` is nil (db.go:133 does not set it), so the call panics. The exported `*ForTest` helpers and `ExplainPlansForTest` live in production code. No production callers were found, so this is latent.

### S22 SetMode clears decision_id (Minor)

runs.go:167-175 writes `decision_id = ?` with a nil pointer when the caller passes nil. Spec 02 s3.3 specifies the same UPDATE. A later `SetMode(id, mode, nil)` after `SetDecisionID` would clear the link. `SetDecisionID` has no callers today.

### S23 Category type name (Minor)

status.go:32 `type Cat string` and `CatRunning Cat`. Spec 03 s3 `type Category string`, `const CatRunning, ... Category`. Only the name differs; no behavioural effect.

### S24 Status test IDs (Minor)

status_m2_test.go labels its ClosesIncident cases "STA-015" through "STA-034", while spec 03 s13 uses STA-015 for EventID, STA-016..018 for Worst and STA-019 for the exhaustive ClosesIncident oracle. The exhaustive table with an independent oracle (STA-019) is not present. The ClosesIncident cases that exist are not mapped one-to-one to the spec IDs STA-019..034, so the traceability from spec test to code test is lost.

### F1 Rendering tests and catalogue (Moderate)

See S10. In addition, the catalogue data was checked:

- Titles, What and Risk: identical to 04 s6.4 for all 63 entries.
- Kind, Critical, Class, Retry, Status and Who: identical to the entry headers for all 63 entries (the script normalises Who to a set-by-order string; order also matches).
- Placeholders: every `{name}` used is in the 04 s6.5 table, and every name in Vars occurs in the text.
- Steps: not compared by script. Spot-checked DST-08 and SRC-01 by eye; they match.

The "Class" field keeps `blocked` for the guard variants (spec header shows `blocked (G1)`, `blocked (TARGET)`, `blocked (BACKSTOP)`). The spec's `Fault` struct (04 s3) has no Guard field, so the catalogue is consistent with the spec type; the guard is recorded only in the Status text. Not reported as a finding.

## Not reviewed

- Callers in runner, sched, notify, watchdog, report, web, cli, setup, maint and rclone. Only the calls into store that matter for S3 and S5 were read. Whether those callers handle ErrConflict, ErrNotFound and ErrBadStatus correctly was not checked.
- Spec 03 s4 (frozen status taxonomy) and 03 s6 (fault table) as written in 03_DATA_AND_FORMATS.md. The review used 02/03/04 module specs for status and faults, plus 03 s3 for the schema and settings keys. Differences between 03 s4 and 03 s6 and the module specs were not checked.
- Errata files (ERRATA.md, ERRATA_RESOLUTIONS.md, OWNER_DECISIONS_2026-11-28.md) were only grepped for the reviewed names. No erratum changed the reviewed items. Other erratum items were not checked.
- Fault Steps text (not script-compared), and whether the mail text matches the v1 port intent (04 s1).
- The `modernc.org/sqlite` driver behaviour for `_txlock`, `_pragma` in DSN and `file:` path escaping (02 s15 says STO-003 proves it on Windows; not re-run).
- Race detector, fuzzing, the integration test INT-STO-001 (absent), and any Windows-specific behaviour of rename / replace in autoRestore and VacuumInto (os.Rename replaces existing files on Windows; relevant to S7 and to the corrupt-file name collision within one second).
- Performance of the indexes (EXPLAIN plans in STO-031 were not run).
- Concurrency between a service and a CLI migrating the same DB at the same moment (only noted, not analysed).
