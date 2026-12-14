# Code review: internal/core/verify, internal/rclone, internal/cloud, internal/source

Read-only review. No code was changed and no tests were run. Line numbers refer to the files as they are in the working tree at review time (branch v3-go, uncommitted runner changes present).

## Scope

Code reviewed:

- `v2/internal/core/verify/daily.go` (165 lines)
- `v2/internal/rclone/` : `argv.go`, `exec.go`, `classify.go`, `transport.go`, `lines.go`, `jsonlog.go`, `stats.go`, `combined.go`, `version.go`
- `v2/internal/cloud/` : `env.go`, `gcs.go`
- `v2/internal/source/` : `walk.go`, `mtimes.go`
- Callers read only where needed to check wiring: `v2/internal/core/runner/runner.go` (about lines 556-615), `v2/internal/core/runner/measure.go` (lines 44-65, 620-635)
- Tests read for coverage only: `verify/daily_test.go`, `rclone/*_test.go`, `cloud/gcs_test.go`, `source/source_test.go`

Specs:

- `docs/v2-lean/plan/02_MODULE_SPECS/13_verify.md` (s3, s6.1-s6.3, s13 table rows VER-001..020, VER-060..102)
- `docs/v2-lean/plan/02_MODULE_SPECS/10_rclone.md` (s3.2, s6.2-s6.14, s9, s10, s11, s13.1 RCL IDs)
- `docs/v2-lean/plan/02_MODULE_SPECS/11_cloud.md` (s3, s6.1-s6.4, s11, s13 CLD IDs)
- `docs/v2-lean/plan/02_MODULE_SPECS/09_guard.md` (s3.2, s6.8-s6.10, s13.6 GRD IDs)

Milestones: the test table tags the source and verify rules as M2, M4 or M6 (for example GRD-220..225 are M4, GRD-241/242 and VER-060..075 are M6). Findings that depend on a later milestone are marked as such.

## What matches spec

- **verify `DecideDaily`** (daily.go:83-165): rows 1-5 of 13 s6.3 match in order, including the exit-0 contradictory case, `DiffTotal == 0`, locked-before-AF-12 ordering, `T >= SyncStartedAt` boundary, and `!` locked versus unlocked. Spec-literal, not a finding: exit 0 with `DiffParsed == false` returns pass (row 2, VER-004).
- **verify `DailyPrecheck`** and **`NormPath`** match 13 s6.2 and 13 s6.1.
- **argv builders** (argv.go) match 10 s6.2 rows 1-11 and 14: element order, `--max-delete` only in SYNC, `--max-duration` floor-to-seconds plus `s`, `--cutoff-mode SOFT`, `--check-first`, gcs flags, smb `--track-renames` and `--delete-after` only in SYNC, `--create-empty-src-dirs` and `--backup-dir` for smb, check rows 10/11 with `--one-way`. None of the never-passed flags (`--error-on-no-transfer`, `--ignore-errors`, `--partial-suffix`, `--config`) are emitted. `MarkerPath` and `LogPath` match 10 s6.3 and s3.2. Each argument is its own argv element (no shell), so the optional `--bwlimit` value cannot inject flags.
- **`ChildEnv`** (exec.go:118-144) matches 10 s6.4: drops inherited `RCLONE_*` (case-insensitive), drops parent entries shadowed by `add`, keeps `=C:` entries, appends `add` in order.
- **`Tool.Run`** (exec.go:147-353) matches 10 s6.5 steps 1-15 (validation, log offset, cap writers, HardDeadline before spawn, job object, spawn/assign failure stages, wall/deadline/stall/stop handling, `Exit` set only when not killed, `runlog.AppendCommand` with env names only). Stall and no-output triggers match s6.6/s6.7.
- **Stall detector** (stats.go:189-229) matches 10 s6.6 (tuple of six fields, reset on change, `unchanged >= limit`).
- **Scanner** (lines.go:89-173) matches 10 s6.8, including final-attempt selection (`prev` for 2+ markers, merged for 1 marker, `cur` for 0), locked-path de-duplication, and the MaxDelete text check.
- **`Classify`** (classify.go:40-114) matches 10 s6.10 rows 1-13 and 11a, including the fatal exit-7 and exit-16 code sets and the `allLocked` definition.
- **`TransportFault`** (transport.go) matches 10 s6.11: exclusion of locked lines, `failed to open source object`, per-file differ/not-in lines, count masking, `Msg`-only search, table order, S4 `access is denied` limited to `Object == ""`. G1-G10 and S1-S5 phrases match the spec text.
- **`ParseLine`, `ParseCombined`, `ParseVersion`, `CheckVersion`, `ParseLsjsonRoot`, `ParseSizeJSON`** match 10 s6.9, s6.12, s6.13, s6.14.
- **cloud `Root`, `Remote` (return value), `Env` order and names, `FreeBytes`, `DestIsLocal`, `Finish`** match 11 s6.1, s6.2 (return value), s6.3 step 5, s6.4. `Prepare` clears env and redact on entry, so a failed Prepare leaves env nil (11 s5). Key is passed in env only, not argv.
- **source `FirstRegularFile`** (walk.go:45-119) matches 09 s6.8 steps 1-6: Lstat classification, root ReadDir failure, case-insensitive ignore at any depth, symlink and irregular skip, regular file returns at once, sub-folders visited after the current folder, unlistable sub-folder counted, context check every 1000 entries. GRD-206 ordering gives `b.txt` for {`a\z.txt`, `b.txt`}.
- **source `Mtimes`** (mtimes.go) matches 09 s6.10 (Lstat, Missing, Err).

## Findings table

| ID | Severity | File:line | Problem | Spec | Confidence |
|---|---|---|---|---|---|
| V1 | Moderate | runner.go:581-589; measure.go:45-48; source/mtimes.go:19 | Daily check excusal uses mtime only. Creation time (P-1) is never read, and `SourceFS` has no `SourceTimes`. | 13 s6.1 (P-1), 13 s3.3, 09 s3.2, 13 s13 VER-020 (M2) | High |
| V2 | Minor | rclone/exec.go:27, 44 | `Tool.logger` is stored and never used. The `tool` INFO event after every command and the WARN on kill are not emitted. | 10 s9 | High |
| V3 | Minor | core/runner/runner.go:556-558 | Check step sets `StallWatch: true` but no `NoOutputLimit`, so the no-output trip is off for `check` (the spec applies it to the same steps as StallWatch). | 10 s6.6 (R3 D) | High |
| V4 | Minor | cloud/env.go:32 | `private_key` is checked only for the substring `PRIVATE KEY`, not for `-----BEGIN` as the spec requires. A value such as `PRIVATE KEY` passes. | 11 s6.3 step 3; 11 s13 CLD-011 (not-PEM case) | High |
| V5 | Minor | cloud/gcs.go:31, 45, 63-68, 92, 103 | Spec behaviours missing: `mode` is stored and never read (no fy/whole_drive assertion, no ERROR log in `Remote`); `log` is never used (no INFO `phase` event in `Prepare`); the AAM-SYS-14 Detail is a fixed string, not the error text. | 11 s6.2, s6.3 steps 1 and 6; 11 s13 CLD-006 | High |
| V6 | Minor | source/walk.go:46-55 | A source root that is a junction (Go reports ModeIrregular, so `IsDir()` is false) returns ErrSourceUnreadable. The spec says a junction root is opened normally. Not executed on Windows. | 09 s6.8 step 1 | Low |
| V7 | Minor | source/walk.go:104-115 | Sibling sub-folders are listed (`os.ReadDir`) and counted in `SkippedDirs` when the parent is expanded, even if the walk returns on the first file before visiting them. | 09 s6.8 steps 3-4; GRD-206 | Low |
| V8 | Minor | rclone/exec.go:530-540 | `readStderrLines` uses `bufio.Scanner` with the default 64 KiB token limit and never checks `sc.Err()`. A longer stderr line silently truncates the list, so later error phrases can be missed by `TransportFault`. | 10 s6.5 step 13; 10 s6.11 | Low |
| V9 | Minor (M4/M6) | core/verify/daily.go:18-22; source/*.go | `source` has no `TimeInfo`, `SourceTimes`, `AncestorTimes`, `DestTimes`, `NewestTime`, `NewestMtime`, `CreateFYFolder`, `ReadmeText`. `verify.TimeInfo` is a separate struct rather than the spec alias. Tests GRD-220..225 are M4 and GRD-241/242 are M6. | 09 s3.2; 13 s3.1 | High (absence); milestone-scheduled |
| V10 | Minor (M6) | rclone/argv.go (no BuildAudit, BuildRestore); no core/audit; verify has no DecideAudit or DecideRetiredWatch | Audit and retired-FY rules are absent. The VER-060..075 and VER-100..102 tests are M6. | 10 s3.2 rows 12/13 and 15; 13 s3.1, s3.2, s6.4-s6.6 | High (absence); milestone-scheduled |
| V11 | Minor | cloud/gcs_test.go; verify/daily_test.go | Spec test rules not covered: CLD-006 (mismatch and ERROR log), CLD-009 (blank key), CLD-010 (JSON array), CLD-011 (4 of 5 subtests), CLD-013 (failure after success leaves env nil), CLD-014 (key rotation), CLD-016 (no secret in logs). VER-020 is tested only with the verdict input passed directly, not through the source helper or runner. | 11 s13; 13 s13 VER-020 | High |

## Details

### V1 (Moderate) Creation time not used for the daily excusal

Runner builds the source times from mtime only:

```go
mt := r.sourceFS().Mtimes(src, needTimes)          // runner.go:585
...
srcTimes[verify.NormPath(p)] = verify.TimeInfo{T: info.T, Known: true}
```

`SourceFS` (measure.go:45-48) exposes only `FirstRegularFile` and `Mtimes`. `source` has no `SourceTimes`.

Spec 13 s6.1 (P-1) says `T = max(mtime, creation time)` for a file, because "Windows copy and move keep the original mtime, so a file copied into the source during or after the backup would otherwise look old". Spec 13 s3.3 and 09 s3.2 both say the runner `SourceFS` "already lists `SourceTimes`". It does not. P-1 is labelled PROPOSED in the spec, so the severity depends on whether the owner accepted it, but the code and the spec 13 s3.3 statement disagree either way.

Failure scenario: during a NAS or cloud run, the owner copies a file from an old archive into the source folder with Explorer. The file keeps its old mtime and gets a new creation time. The daily check sees it as `+` (or `*`) with mtime before `SyncStartedAt`. `DecideDaily` row 5 then counts it as a failing difference, and the run is marked `AAM-CHK-01` even though the file arrived after the sync started. VER-020 (M2) expects this case to be excused.

### V2 (Minor) Tool logger unused

exec.go:27 declares `logger *slog.Logger` and exec.go:44 assigns it. No method reads it (grep of the rclone package finds no other use). Spec 10 s9 requires a `tool` INFO event after every command (`step`, `exit`, `killed`, `spawn_stage`, `duration_ms`) and a WARN on kill. The kill reason is still recorded in `commands.jsonl` through `runlog.AppendCommand`, so the impact is limited to the application log.

### V3 (Minor) No no-output trip for check

runner.go:556-558:

```go
Limit:      StepLimitCheck,
StallWatch: true,
```

No `NoOutputLimit` is set here, while dryrun (measure.go:630-631), transfer (runner.go:410-411) and pass (pass.go:184-185) all set it. Spec 10 s6.6 (R3 D) applies the no-output trip "to the same steps as StallWatch", and `check` is one of them. Impact is bounded by `StepLimitCheck`, so a silent hang ends at the wall limit rather than at the no-output limit.

### V4 (Minor) Weak PEM check

env.go:32:

```go
if !strings.Contains(obj.PrivateKey, "PRIVATE KEY") {
```

Spec 11 s6.3 step 3 requires `private_key` to contain `-----BEGIN` (PEM). The test CLD-011 "key not PEM" subtest (spec 11 s13) would not catch a value like `"PRIVATE KEY"`. The validator accepts it, and rclone then fails later with an auth error (CLD-03 path) instead of CLD-04 at Prepare.

### V5 (Minor) Cloud spec behaviours not implemented

- `mode` (gcs.go:31, set at gcs.go:45) is never read. Spec 11 s6.2 says `Remote` logs ERROR and returns `Root()` when `p.FY` and the source mode disagree. The return value matches, but the ERROR log and CLD-006 are missing. The spec itself relies on the runner never building such a pass.
- `log` (gcs.go:33, set at gcs.go:47) is never used. Spec 11 s6.3 step 6 requires an INFO `phase` event with the client_email domain only. Nothing is logged, so CLD-016 (no secret in logs) passes only because nothing is logged.
- gcs.go:103: `Detail: "cannot read gcs_key_json"` with the error in `Err`. Spec 11 s6.3 step 1 says Detail = err text. This is not a leak; it is a deviation.

### V6 (Minor, Low confidence) Junction source root

walk.go:46-55 applies `os.Lstat(root)` and then `!info.IsDir()`. Spec 09 s6.8 step 1 says "A root that is itself a junction is opened normally". If Go 1.26 on Windows reports a junction root as ModeIrregular (as the spec's own parenthetical in step 3 says for entries), `IsDir()` is false and the walk returns `ErrSourceUnreadable` (`AAM-SRC-02`). This could not be executed in this review. The failure is fail-closed (nothing is deleted), but the source is reported as unreadable.

### V7 (Minor, Low confidence) Eager sibling listing

walk.go:104-115 calls `os.ReadDir(sub)` for every sub-folder of a folder when that folder is expanded, before any of them is visited. Scenario: root contains `a\` (with a file) and `b\` (unreadable). The walk returns `a\...` and never needs `b\`, but `SkippedDirs` is 1 and `FirstSkipErr` is set, so the caller logs an unneeded WARN `guard`. Result (`FirstFile`) is unchanged.

### V8 (Minor, Low confidence) Stderr scanner stops silently

exec.go:530-540:

```go
sc := bufio.NewScanner(f)
for sc.Scan() { ... }
return lines
```

A stderr line over 64 KiB makes `Scan` return false, and `sc.Err()` is ignored, so the remaining lines are dropped. `StderrLines` is the input to `TransportFault` (10 s6.11), so a fatal phrase after such a line would be missed and the run would fall to a generic row. Needs an oversized stderr line to trigger.

### V9 (Minor, milestone-scheduled) Source and verify helper APIs absent

Spec 09 s3.2 lists `CreateFYFolder`, `ReadmeText`, `NewestMtime`, `SourceTimes`, `AncestorTimes`, `DestTimes`, `NewestTime` and the `TimeInfo` type. None exist in `v2/internal/source`. `verify.TimeInfo` (daily.go:18-22) is a separate struct; spec 13 s3.1 says `type TimeInfo = source.TimeInfo`. Test rows GRD-220..225 are M4 and GRD-241/242 are M6, so this is not a defect at M2, but V1 depends on `SourceTimes` being added.

### V10 (Minor, milestone-scheduled) Audit and restore absent

Not present: `core/audit`, `verify.DecideAudit`, `verify.DecideRetiredWatch`, `rclone.BuildAudit` (10 s3.2 rows 12/13), `rclone.BuildRestore` (row 15). The VER-060..075 and VER-100..102 rows are M6. No finding beyond absence.

### V11 (Minor) Spec test rules not covered

- CLD-006: no test for the fy/whole_drive mismatch (see V5).
- CLD-009: no test for a blank key ("spaces"); the existing case is an empty string.
- CLD-010: no test for a JSON array key; only `not json` and an `authorized_user` object are tested (gcs_test.go:79-80).
- CLD-011: only the `authorized_user` type subtest exists; missing client_email, email without `@`, missing private_key, and not-PEM are untested.
- CLD-013: the case "ok, then key removed, second Prepare fails and Env nil" is not tested.
- CLD-014: key rotation (A then B) is not tested.
- CLD-016: no test captures slog output.
- VER-020: the verdict is tested with `SourceTimes` passed directly (daily_test.go:81-90), so the P-1 creation-time input is never produced by real code (see V1).

## Not reviewed

- Runner wiring beyond the lines cited (the rest of runner.go, pass.go, measure.go, finish, FY folder creation, the guard calls in core/guard).
- `winsys` job object and `HideWindowAttr`, `runlog.AppendCommand` and `commands.go` redaction, `target` and `secrets` packages, `faults` code table, `status` package.
- Golden rclone logs (`testdata/rclone/`) and the rclone exit-code table (SPK-04, unverified in spec). Exit-code semantics were checked against the spec only.
- Behaviour on real rclone, GCS, SMB or Windows. No test was run and no command was executed against rclone or the filesystem.
- Go's Windows `Lstat`/`ReadDir` mode bits for junctions (V6 is an inference, Low confidence).
- Import layering rules (PTH-005) and concurrency under the heavy worker beyond what `Tool.Run` and `GCS` show.
