# 09 internal/core/guard (pure safety rules) and internal/source (source-side I/O for them)

## s1 Purpose and scope

`core/guard` decides, from measured facts only, whether a backup pass may touch the target and how:
G1 (source has a real file), the target guard (G4 + G5 merged: marker identity, adopt rules), G3 (mass-delete
allowance, decision cap, backstop), decision validity, and the evaluation order (`Decide`). It is pure (L0) and
table-tested on any OS. A missing measurement never reaches it: the runner fails the pass closed with the step's
fault (03 s18.5, s18.6) before calling it.

`internal/source` (L1) performs the source-side measurements and the one source-side write: the G1 walk
(`FirstRegularFile`), FY folder creation with `README_FY.txt`, and mtimes for AF-12 and the retired-FY watch.

Implements: 03 s18.5 (guards phase), s18.6 (plan phase and G3, [E-12], [E-13], [E-21]), s3.3 (decisions:
`allow_deletes` validity, cap, remaining cap, TTL; `adopt_target` execution), H3, H4, H5/H6, H7, F17, F20, F27,
F34, v1 guards.py (B1, XR-1). Test prefix GRD (pure GRD-0xx/1xx, source GRD-2xx, Windows INT-GRD-2xx).

## s2 Files

- `internal/core/guard/g1.go` - G1 rule (L0)
- `internal/core/guard/targetguard.go` - target guard and adopt rules (L0)
- `internal/core/guard/g3.go` - CountRealDeletes, Allowance, MaxDelete, Backstop (L0)
- `internal/core/guard/decisions.go` - ValidAllow, Cap, RemainingCap, ExpiresAt, ValidAdopt (L0)
- `internal/core/guard/decide.go` - Measurement, Inputs, Result, Decide (ordered rule list) (L0)
- `internal/core/guard/*_test.go` - GRD-001..199
- `internal/source/walk.go` - FirstRegularFile (L1)
- `internal/source/fyfolders.go` - CreateFYFolder + README_FY.txt (L1)
- `internal/source/mtimes.go` - Mtimes, NewestMtime (L1)
- `internal/source/source_test.go` - GRD-2xx
- PROPOSED-ADD `internal/source/source_windows_test.go` (`//go:build integration`) - INT-GRD-2xx (not in 01 s4)

## s3 Public API

### s3.1 core/guard

```go
type Mode string                  // "SYNC" | "COPY_ONLY"
type Verdict struct {             // one element of runs.detail_json.verdicts (03 s3.6)
    Guard   string                // "G1" | "TARGET" | "G3" | "BACKSTOP"
    Verdict string                // "PASS" | "BLOCK" | "COPY_ONLY" | "ADOPTED" | "FAIL"
    Code    string                // fault code or ""
    Metrics map[string]any
}
type Limits struct { MaxFiles, PercentHundredths, FloorFiles int64 }   // guards.* (percent stored x100, 03 s8.1)

// G1
type Walk struct { Missing, ParentMissing, Unlistable bool; FirstFile string }
func G1(w Walk, destFiles int64) (Verdict, G1Outcome)      // G1Outcome: G1Pass | G1NothingToDo | G1Block | G1Fail

// target guard
type TargetFacts struct {
    DestIsLocal   bool
    MarkerPresent bool
    RootEmpty     bool            // no entries other than the marker (03 s18.5 step 1); true also when RootMissing
    RootMissing   bool            // R3 D: probe exit 3 (root does not exist); implies RootEmpty
    FirstRun      bool            // R3 D: setting `first_run:<target>` is set (setup, owner confirmed NEW and empty target); the ONLY condition for a silent H7 adopt
    MarkerID      string          // valid lowercase UUID when MarkerPresent (else "")
    AdoptedID     string          // settings adopted_marker_id:<target>, "" = none
    Adopt         *AdoptDecision  // OPEN adopt_target decision of this target (newest), nil = none
}
type AdoptDecision struct { ID int64; Action string /* "write"|"read" */; SeenMarkerID string }
type AdoptAction struct {
    Kind           string  // "" | "write" | "read"
    AdoptID        string  // for "read": the id to adopt; for "write": "" (runner generates the UUID)
    SetBaseline    bool    // write baseline_since:<target> = now (adopt on an empty root)
    ClearFirstRun  bool    // R3 D: runner deletes setting first_run:<target> after the marker write succeeded
    DecisionID     int64   // 0 = automatic; else mark this decision USED after success
    CancelDecision int64   // decision that no longer matches: runner sets it CANCELLED
}
func TargetGuard(f TargetFacts) (Verdict, AdoptAction)

// G3
func CountRealDeletes(rawDeleteLines, moveLines int64) int64
func Allowance(destFiles, already int64, l Limits) int64
type G3Input struct {
    Target        string          // "cloud" | "nas"
    Raw, Moves    int64           // planned delete / move lines of the dry-run
    Uploads, Bytes int64
    DestFiles     int64           // size count (G3 denominator, marker excluded by TREE)
    Already       int64           // sum files_deleted of earlier rows of this (occurrence, fy)
    Limits        Limits
    Decision      *AllowDecision  // newest OPEN allow_deletes of (target, fy), nil = none
    Now           time.Time
}
type AllowDecision struct {
    ID int64; Target, FY string; State string; ExpiresAt time.Time
    Cap int64; UsedDeleted int64   // sum files_deleted of runs with decision_id = ID
}
type G3Result struct { Mode Mode; MaxDelete int64; DecisionID int64; Real, Allowance int64; Verdict Verdict }
func G3(in G3Input, fy string) G3Result
func Backstop(mode Mode, maxDeleteHit bool, decisionID int64) (v *Verdict, cancelDecision int64)

// decisions
func ExpiresAt(createdAt time.Time) time.Time               // createdAt + DecisionTTL
func ValidAllow(d AllowDecision, target, fy string, now time.Time) bool
func Cap(plannedReal int64) int64
func RemainingCap(d AllowDecision) int64

// order
type Measurement struct {
    Target      *TargetFacts        // nil = not yet measured
    AdoptDone   bool                // runner finished the adopt I/O requested earlier
    DestFiles   *int64
    FolderNeeded *bool              // set by the runner after a Walk with Missing (s6.7 step 5)
    FolderCreated bool
    Walk        *Walk
    Plan        *G3Input            // dry-run numbers + context
    FreeBytes   *int64              // NAS only
}
type Inputs struct {
    Target       string             // cloud | nas
    Mode         string             // source.mode: fy | whole_drive
    PassOrder    int                // 0, 1, 2
    FY           string
    MayCreate    bool               // clock allows FY actions (spec 27) and source.path exists
    MinFreeNAS   int64              // runner passes the constant MinFreeNASBytes
}
type Result struct {
    Need      string     // "" or the next step: "probe", "adopt", "size", "walk", "create_folder", "dryrun", "free_space"
    Phase     string     // "guards" | "plan": the phase the runner must write before acting on Need/outcome
    Outcome   string     // "" (when Need set) | "fail" | "block" | "nothing_to_do" | "proceed"
    Code      string     // fault code for fail/block
    Reason    string     // status_reason: "g1" | "target" | "fault" | "nothing_to_do" | "g3" | ""
    Adopt     AdoptAction
    Mode      Mode; MaxDelete int64; DecisionID int64
    Verdicts  []Verdict  // everything decided so far, in order
}
func Decide(m Measurement, in Inputs) Result
```

### s3.2 internal/source

```go
var ErrSourceMissing, ErrSourceUnreadable, ErrParentMissing, ErrNotDir, ErrCreateFailed error
type WalkResult struct { FirstFile string; SkippedDirs int; FirstSkipErr string }
func FirstRegularFile(ctx context.Context, root string, ignore []string) (WalkResult, error)
type CreateResult struct { Created, ReadmeWritten bool; ReadmeErr error }
func CreateFYFolder(parent string, f fy.FY, now time.Time) (CreateResult, error)
func ReadmeText(f fy.FY, now time.Time) string
type Mtime struct { T time.Time; Missing bool; Err error }
func Mtimes(root string, rel []string) map[string]Mtime
func NewestMtime(ctx context.Context, folder string, ignore []string) (t time.Time, found bool, err error)
// R3 F: times for the audit and the retired-FY watch (13 s6.1, P-1, P-2, P-4, P-5). TimeInfo lives here so `source` stays below `verify`; verify aliases it.
type TimeInfo struct { T time.Time; Known bool }
func SourceTimes(root string, rel []string) map[string]TimeInfo   // max(mtime, creation time) of each file (P-1); a missing file is Known=false
func AncestorTimes(root string, rel []string) map[string]TimeInfo // mtime of the nearest existing ancestor folder of each path (P-2)
func DestTimes(root string, rel []string) map[string]TimeInfo     // plain mtime of destination files, local or UNC (P-4)
func NewestTime(ctx context.Context, folder string, ignore []string) (TimeInfo, error) // newest time of any entry, folders included (P-5)
```

### s3.3 Callers

| Function | Caller |
|---|---|
| Decide, TargetGuard, G1, G3 | core/runner measure.go + pass.go |
| Backstop | core/runner post (after classify) |
| Cap, ExpiresAt, ValidAllow | decision writer (web h_decisions.go, cli decide), runner (measure: pick the decision) |
| RemainingCap | runner (via G3), web (decisions page numbers) |
| FirstRegularFile, CreateFYFolder | runner measure.go (guards phase); CreateFYFolder also core/maint fyactions.go |
| Mtimes | core/verify callers (runner verify, core/audit) |
| NewestMtime | core/audit (retired-FY watch) |

### s3.4 Required from other modules

| Function | Module | Use |
|---|---|---|
| `fy.FY`, `fy.ExtendFinalDays` | fy (05) | README text; constant shared with decisions |
| `status` none | - | guard does not import status |
| `buildinfo.IST()` | buildinfo | README date in IST (R3 F: the one name) |
| runner measure.go | runner (07) | performs the steps Decide names (`probe`, `marker_read` inside `probe`, `adopt`, `size`, `walk`, `create_folder`, `dryrun`, `free_space`) and fails the pass closed on any measurement error with the 03 s18.5/s18.6 code |

## s4 Data owned

guard: none (pure). It defines the content of `runs.detail_json.verdicts` and `plan` numbers (03 s3.6) that the
runner writes. source: creates `<source.path>\<FY>` and `<...>\README_FY.txt` (03 s9 `ReadmeFYName`); reads the
source tree. It never deletes or modifies an existing file.

## s5 States and transitions

Decisions (03 s3.3) as seen by guard:

| Decision | State | Guard rule |
|---|---|---|
| allow_deletes | OPEN and `now < expires_at` and target/fy match | usable (ValidAllow) |
| allow_deletes | OPEN but `now >= expires_at` | not usable (maintenance/tick sets EXPIRED) |
| allow_deletes | USED / EXPIRED / CANCELLED | not usable |
| adopt_target | OPEN | executed by the next pass of the target if it still matches (s6.2) |

Decide is stateless between calls: the runner re-calls it with more of the Measurement filled.

## s6 Algorithms

### s6.1 G1(w, destFiles) (pure; 03 s18.5 step 5)

| # | Condition | Verdict | Outcome / code |
|---|---|---|---|
| 1 | `w.ParentMissing` | G1 FAIL | fail `AAM-SRC-01` |
| 2 | `w.Missing` | G1 FAIL | fail `AAM-SRC-01` |
| 3 | `w.Unlistable` | G1 FAIL | fail `AAM-SRC-02` |
| 4 | `w.FirstFile != ""` | G1 PASS, metrics `{"first_file":..}` | pass |
| 5 | `destFiles > 0` | G1 BLOCK, metrics `{"dest_files":n}` | block `AAM-SRC-03`, reason `g1` |
| 6 | `destFiles == 0` | G1 PASS, metrics `{"nothing_to_do":true}` | nothing_to_do (SUCCESS `nothing_to_do`) |

v1 parity: `g1_source_has_files` (block when no file); v2 adds the nothing-to-do branch (empty source + empty
destination deletes nothing) and moves "source not listable" from the walk caller into the rule.

### s6.2 TargetGuard(f) (pure; 03 s18.5 step 3; first matching row wins)

Marker ids are compared after `strings.ToLower`.

| # | Condition | Verdict | AdoptAction |
|---|---|---|---|
| T1 | `f.DestIsLocal` | TARGET BLOCK `AAM-DST-07` | none (an adopt decision is not executed and stays OPEN) |
| T2 | `f.Adopt != nil` and `Action=="write"` and `!MarkerPresent` | TARGET ADOPTED | write, SetBaseline = `RootEmpty`, DecisionID = Adopt.ID |
| T3 | `f.Adopt != nil` and `Action=="read"` and `MarkerPresent` and `MarkerID == SeenMarkerID` | TARGET ADOPTED | read, AdoptID = MarkerID, DecisionID |
| T4 | `f.Adopt != nil` (no T2/T3 match: the target changed since the click) | evaluate T5-T10 below | plus CancelDecision = Adopt.ID |
| T5 | `!MarkerPresent && RootEmpty && AdoptedID == "" && FirstRun` | TARGET ADOPTED | write, SetBaseline true, ClearFirstRun (H7 automatic; R3 D) |
| T5b | `!MarkerPresent && RootEmpty && AdoptedID == "" && !FirstRun` (includes probe exit 3 `RootMissing`) | TARGET BLOCK `AAM-DST-09` (R3 D, 03 s18.5 step 3: the folder name came from config and the target never had a baseline - typo, renamed share, wrong prefix; the owner approves with `adopt_target write`; never a silent adopt) | - |
| T6 | `!MarkerPresent && RootEmpty && AdoptedID != ""` | TARGET BLOCK `AAM-DST-09` | - |
| T7 | `!MarkerPresent && !RootEmpty` | TARGET BLOCK `AAM-DST-10` | - |
| T8 | `MarkerPresent && AdoptedID == ""` | TARGET ADOPTED | read, AdoptID = MarkerID (an install with no adopted id adopts the present marker) |
| T9 | `MarkerPresent && MarkerID != AdoptedID` | TARGET BLOCK `AAM-DST-08` | - |
| T10 | `MarkerPresent && MarkerID == AdoptedID` | TARGET PASS | - |

Metrics: `{"marker_present":b,"root_empty":b,"marker_id":..,"adopted_id":..}`.
v1 comparison: G4 (destination changed vs last success, local destination) + G5 (canary). v2 replaces "destination
string changed" by marker identity (G4 v1 compared path strings; v2 compares the marker id in `settings`), keeps
"local = block" (v1 AAM-NAS-07 -> DST-07), canary missing on populated -> DST-10 (v1 NAS-10), canary missing on
empty -> automatic only when nothing was adopted yet (v1 always asked, NAS-09; v2 H7). v1 blocked when the host
could not be resolved; in v2 `DestIsLocal` is measured by the runner and an unresolvable host is a measurement
failure (FAILED, runner) before this rule.

### s6.3 CountRealDeletes, Allowance (pure; 03 s18.6 steps 3-5)

1. `CountRealDeletes(raw, moves) = raw` [E-12]: the dry-run runs with `--track-renames`, so rclone already reports
   renames as moves, not deletes. `moves` is accepted and ignored (kept so a future pairing rule has one place).
2. `Allowance(D, A, l)`:
   - `base := D + A` (destination size the occurrence started from, v1 XR-1).
   - `byPct := base * l.PercentHundredths / 10000` using integer division (floor; all values >= 0). Overflow guard:
     if `base > math.MaxInt64 / 10000` then `byPct = math.MaxInt64` (it then exceeds any MaxFiles).
   - `a := min(l.MaxFiles, max(l.FloorFiles, byPct)) - A`; return `max(0, a)`.
   Exact decimal percent: config stores the percent as hundredths (03 s8.1), so 0.3 % = 30 and there is no binary
   rounding (v1 used `Fraction(str(percent))` for the same reason).
   v1 parity: v1 `remaining_delete_allowance(dest, already, ...)` = `max(0, max_delete_allowance(dest + already) -
   already)`; identical. v1's G3 verdict was `planned + already > allowance(dest + already)`; v2's verdict
   `real > Allowance(D, A)` differs only when `A > allowance(D + A)` and `real == 0`: v1 blocked a run with zero
   planned deletes, v2 lets it SYNC with `--max-delete` computed below (zero planned deletes cannot delete
   anything measured). GRD-071 pins this.

### s6.4 G3(in, fy) (pure; 03 s18.6 steps 6-7)

1. `real := CountRealDeletes(in.Raw, in.Moves)`; `allow := Allowance(in.DestFiles, in.Already, in.Limits)`.
2. `extra := in.Moves` if `in.Target == "cloud"` (cloud transfers do not track renames, so each move becomes a copy
   plus a delete), else `0`.
3. If `real <= allow`: Mode SYNC, `MaxDelete = allow + extra`, verdict G3 PASS.
4. Else if `in.Decision != nil` and `ValidAllow(*in.Decision, in.Target, fy, in.Now)` and
   `RemainingCap(*in.Decision) >= real`: Mode SYNC, `MaxDelete = RemainingCap + extra`, `DecisionID = d.ID`,
   verdict G3 PASS with metrics `decision_id`, `decision_cap`.
5. Else: Mode COPY_ONLY, MaxDelete 0 (not passed: `copy` has no `--max-delete`), verdict G3 COPY_ONLY code
   `AAM-DEL-01`; Reason `g3` for the runner's terminal status.
6. Metrics for every verdict: `planned_deletes_raw`, `planned_moves`, `planned_real`, `planned_uploads`,
   `planned_bytes`, `allowance`, `already_deleted`, `max_delete`, `decision_cap` (03 s3.6 `plan`).

**Deviation from the literal text of 03 s18.6 step 6 (errata candidate EC-GRD-1).** 03 writes
"`--max-delete N` = `expected + allowance`" with `expected = real + moves` (cloud) / `real` (NAS). Read literally
that permits `real + allowance` real deletions, up to twice the G3 limit, which breaks v1's B1 rule ("G3 can never
pass what the backstop then stops; a change between the dry-run and the sync cannot exceed the G3 limits"). This
spec uses `N = allowance + (expected - real)`, i.e. `allowance + moves` for cloud and `allowance` for NAS, so the real
command can never delete more real files than G3 allowed. Step 7's `min(N_with_cap, remaining_cap + moves)` reduces
to `remaining_cap + extra` under the same reading. **Status (R3): adopted in 03 s18.6 as ER-01, DECIDED 2026-11-28 (OWNER_DECISIONS #1; final value after T-ER01).** The wording `N = expected + allowance` (03 E-12(b), 04 s29 E-01/E-02, 07_ACCEPTANCE) is withdrawn everywhere; this section is the formula.

### s6.5 Decisions (pure; 03 s3.3, s18.6 step 9)

- `ExpiresAt(c) = c + DecisionTTL` (48 h).
- `ValidAllow(d, t, fy, now)`: `d.State == "OPEN" && d.Target == t && d.FY == fy && now.Before(d.ExpiresAt)`.
  (At exactly `expires_at` it is invalid.)
- `Cap(N)`: `tol := max(DecisionToleranceFloor, ceil(N * DecisionTolerancePercent / 100))` with integer ceiling
  `(N*20 + 99) / 100`; return `N + tol`. N < 0 is treated as 0. Example: N=0 -> 20; N=100 -> 120; N=101 -> 101+21=122;
  N=1000 -> 1200.
  N is `planned_real` of the newest COPY_ONLY row of (target, fy) at click time (the web handler reads it).
- `RemainingCap(d) = max(0, d.Cap - d.UsedDeleted)`.
- USED: set by the runner when a SYNC-mode run with `decision_id = d.ID` ends good (03 s3.3). CANCELLED: Backstop
  (s6.6).

### s6.6 Backstop(mode, maxDeleteHit, decisionID)

1. `mode == COPY_ONLY` (or no transfer happened): return nil (no BACKSTOP verdict).
2. `maxDeleteHit`: verdict BACKSTOP BLOCK `AAM-DEL-03`; `cancelDecision = decisionID` (0 if none). The classifier
   (03 s5 row 4) already made the status BLOCKED backstop.
3. Else: verdict BACKSTOP PASS (this is what closes a BACKSTOP incident, spec 03 s6.9 R3).
v1 parity: `backstop_blocked` - always a human decision; a G3 approval the run carried does not cover it.

### s6.7 Decide(m, in) - the single order (03 s18.5 order 1-5, then s18.6)

Every call recomputes from the start (pure). Verdicts accumulate in this order.

1. `m.Target == nil` -> Need `probe`, Phase `guards`. (The runner's probe step covers 03 s13 row 2, and row 3
   `marker_read` when the marker is present, then fills TargetFacts including `DestIsLocal`, `AdoptedID`, `Adopt`.)
2. `v, act := TargetGuard(*m.Target)`; append v. BLOCK -> Outcome block, Code, Reason `target`.
   ADOPTED and `!m.AdoptDone` -> Need `adopt` with `Adopt = act`, Phase `guards` (runner: `write` = s13 row 14 then
   row 3 re-read and compare, set `adopted_marker_id`, `baseline_since` if SetBaseline, decision USED; `read` =
   re-read row 3, confirm id, set `adopted_marker_id`, decision USED; a CancelDecision is applied in the same tx; any
   failure -> FAILED with the transport fault the classifier names; R3 D: a fatal class (CLD-03/05/06/07, NAS-03) reports its OWN code and is never retried; only an unclassified failure is generic `AAM-DST-12`). A T4 cancel with a BLOCK verdict is returned in
   `Adopt.CancelDecision` together with the block.
3. `m.DestFiles == nil` -> Need `size`, Phase `guards` (exit 3 with a PASS/ADOPTED marker counts 0, F17: runner).
4. `m.Walk == nil` -> Need `walk`.
5. Folder creation [E-13]: if `m.Walk.Missing && !m.Walk.ParentMissing && in.Mode == "fy" && in.PassOrder in {0, 2}
   && in.MayCreate && !m.FolderCreated` -> Need `create_folder` (runner calls `source.CreateFYFolder`, failure ->
   FAILED `AAM-SRC-04`; success -> sets FolderCreated and clears Walk so step 4 asks for `walk` again).
   Previous-FY folders (order 1) are never created; `MayCreate=false` (clock suspect, spec 27) skips creation so G1
   fails `AAM-SRC-01`.
6. `v, o := G1(*m.Walk, *m.DestFiles)`; append. fail -> Outcome fail (Reason `fault`); block -> Outcome block
   (Reason `g1`); nothing_to_do -> Outcome nothing_to_do (Reason `nothing_to_do`, no transfer, no verify).
7. `m.Plan == nil` -> Need `dryrun`, Phase `plan` (runner: s13 row 5; measurement failure -> FAILED `AAM-DEL-02`,
   retryable if the transport classifier says so; mismatch of delete lines vs stats `deletes` is a failure).
8. `r := G3(*m.Plan, in.FY)`; append r.Verdict; set Mode, MaxDelete, DecisionID.
9. NAS only (`in.Target == "nas"`): `m.FreeBytes == nil` -> Need `free_space`, Phase `plan` (unmeasurable ->
   FAILED `AAM-NAS-05`, runner). If `*m.FreeBytes < m.Plan.Bytes + MinFreeNASBytes` -> Outcome fail
   `AAM-DST-11`, Reason `fault` (with the G3 verdict already recorded). Applies to SYNC and COPY_ONLY.
10. Outcome proceed (with Mode, MaxDelete, DecisionID).

### s6.8 source.FirstRegularFile(ctx, root, ignore) (I/O)

1. `os.Lstat(root)`: not exist (`errors.Is(err, fs.ErrNotExist)`, includes ERROR_PATH_NOT_FOUND) -> ErrSourceMissing.
   Other error -> ErrSourceUnreadable (wrapped). Not a directory -> ErrSourceUnreadable. (A root that is itself a
   junction is opened normally; only entries below the root are filtered.)
2. `os.ReadDir(root)` error -> ErrSourceUnreadable (root unlistable = `AAM-SRC-02`, v1 parity: only the root
   failing raises).
3. Depth-first with an explicit stack (no recursion), visiting entries in `os.ReadDir` order (sorted by name) so the
   result is deterministic. For each entry:
   - name equal, case-insensitively (`strings.EqualFold`), to any `ignore` name -> skip (files and folders, any depth).
   - `t := entry.Type()`: `t&fs.ModeSymlink != 0` or `t&fs.ModeIrregular != 0` -> skip (Go >= 1.23 on Windows
     reports junctions/mount points and other non-symlink reparse points as ModeIrregular; dedup files stay
     regular). v1 parity: symlinks and junctions are never followed (the mirror uses `--skip-links`).
   - `t.IsRegular()` -> return its path relative to root (forward slashes not used: `filepath.Rel`).
   - `t.IsDir()` -> push.
   - anything else (device, socket) -> skip.
4. A sub-folder that cannot be listed: skip it, `SkippedDirs++`, keep the first error text (v1 parity). The caller
   logs it (WARN `guard`). Safe: if all files are in unreadable folders G1 blocks (destination has files); otherwise
   rclone sees the IO errors and deletes nothing.
5. Check `ctx.Err()` every 1,000 entries; cancelled -> return ctx error (runner: ABANDONED/stop path).
6. No file found -> `WalkResult{FirstFile: ""}`, nil error.
Zero-byte files count as real files (v1). Long paths: Go's `os` adds the `\\?\` prefix itself.
The runner maps: ErrSourceMissing + parent exists -> `Walk.Missing`; ErrSourceMissing + parent missing (or
whole_drive) -> `Walk.ParentMissing`/`Missing`; ErrSourceUnreadable -> `Walk.Unlistable`.
`ignore` = `G1IgnoreNames` (03 s9).

### s6.9 source.CreateFYFolder(parent, f, now) (I/O)

1. `os.Lstat(parent)`: not exist or not a directory -> ErrParentMissing (runner: `AAM-SRC-01`).
2. `p := filepath.Join(parent, f.Name())`. `os.Lstat(p)`: is a dir -> return `{Created:false}`, nil (also when the
   existing name differs only in case: NTFS is case-insensitive). Exists but not a dir -> ErrNotDir (`AAM-SRC-04`).
3. `os.Mkdir(p, 0o755)` (one level only, never MkdirAll). `fs.ErrExist` (race) -> re-Lstat: dir -> `{Created:false}`.
   Other error -> ErrCreateFailed wrapping it (`AAM-SRC-04`).
4. README only for a folder we just created: `os.OpenFile(p\README_FY.txt, O_WRONLY|O_CREATE|O_EXCL, 0o644)`, write
   `ReadmeText(f, now)`, `Sync`, `Close`. Any error -> `ReadmeWritten=false, ReadmeErr=err`; the function still
   returns nil error (the README is a note for people; G1 ignores it). An existing client folder is never touched.
5. `ReadmeText` (ASCII, CRLF line ends, no BOM):
   ```
   This folder is for the <FY> financial year (1 April <Y> to 31 March <Y+1>).
   It was created automatically by AAM Backup on <D Mon YYYY>.
   Everything saved in this folder is backed up every night.
   You may keep or delete this note; the backup does not need it.
   ```
   v1 wrote a placeholder whose purpose was to satisfy G1; in v2 the placeholder name is in `G1IgnoreNames`, so the
   text no longer claims it helps the backup tell an empty year from a missing drive.

### s6.10 source.Mtimes / NewestMtime (I/O)

- `Mtimes(root, rel)`: for each rclone relative path (forward slashes), `filepath.Join(root, filepath.FromSlash(r))`,
  `os.Lstat` -> `Mtime{T: ModTime()}`; not exist -> `Missing: true`; other error -> `Err`. Used by AF-12 (verify:
  `T >= sync_started_at` is excused) and PENDING_BACKUP.
- `NewestMtime(ctx, folder, ignore)`: walk as s6.8 (same skip rules) over all entries; consider the mtime of every
  regular file and every directory, including `folder` itself (deleting a file changes its folder's mtime; a deletion
  in closed books must be seen). Return the maximum; `found=false` when the folder does not exist (`err` nil);
  unlistable root -> error (audit: no warning, logged). Ignore names (desktop.ini, thumbs.db, ...) are skipped
  because Explorer rewrites them.

## s7 External commands and system calls

guard: none. source: `os.Lstat`, `os.ReadDir`, `os.Mkdir`, `os.OpenFile` only (no winsys, no exec).

| Call | Error | Result |
|---|---|---|
| Lstat root | not exist | ErrSourceMissing |
| Lstat/ReadDir root | access denied / other | ErrSourceUnreadable |
| ReadDir sub-folder | any | skipped, counted |
| Mkdir | exists | not created (ok) |
| Mkdir | access denied / other | ErrCreateFailed |
| README create | any | ReadmeErr only |

## s8 Config keys and constants used

| Name | Use |
|---|---|
| `guards.max_delete_files`, `guards.max_delete_percent` (hundredths), `guards.min_delete_floor_files` | Limits |
| `source.mode` | Inputs.Mode |
| `DecisionTTL` 48 h | ExpiresAt / ValidAllow |
| `DecisionToleranceFloor` 20, `DecisionTolerancePercent` 20 | Cap |
| `MinFreeNASBytes` 5 GiB | s6.7 step 9, received as `Inputs.MinFreeNAS` (constant owned by runner, 03 s9) |
| `ExtendFinalDays` | defined in fy (spec 05 s8), referenced by the decision writer |
| `G1IgnoreNames`, `ReadmeFYName`, `MarkerName` | source |

## s9 Logging and events

guard: none (pure). The runner logs event `guard` per verdict (fields guard, verdict, code, metrics) and `decision`
when an adopt/allow decision is used or cancelled. source returns data; callers log `SkippedDirs` (WARN `guard`) and
README failures (WARN `guard`, field `readme_error`).

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| crash mid-guards | row ABANDONED with phase `guards`/`plan`: nothing changed on the target (03 s4.4); a half-done adopt write is re-evaluated next pass (marker present, id not adopted -> T8 read adopts the marker we wrote; acceptable: it is ours) |
| crash during CreateFYFolder | folder may exist without README: next run sees the folder, writes no README (harmless) |
| clock jump | decisions: validity uses `now` (a backward jump can make an expired decision valid again until real time passes; the tick/maintenance EXPIRED state flip is final, and ValidAllow requires OPEN) |
| runtime disk full | not relevant to guard; source writes only to the source volume |
| SMB flap / rclone hang | measurement failures, runner (fail closed) |
| DB busy, config invalid, secrets | not relevant |
| source volume read-only | CreateFYFolder ErrCreateFailed -> FAILED `AAM-SRC-04` |

## s11 Security notes

- The walk never follows reparse points, so a junction cannot redirect G1 to another volume.
- CreateFYFolder needs only "create folders" on `source.path` (03 s10.1); it never changes ACLs.
- `FirstFile` (a client path) goes to `detail_json` and logs, visible to dashboard viewers (as v1).

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| running rclone, reading the marker, size, dry-run | runner + rclone |
| writing settings, decisions, runs | store via runner/web |
| status classification of transfer results | rclone classifier |
| mail | notify |
| previous-FY state | fy |

## s13 Tests

### s13.1 Target guard (unit, M2)

| ID | Scenario | Inputs | Expected |
|---|---|---|---|
| GRD-001 | T1 local wins over everything | DestIsLocal + adopt write | BLOCK DST-07, no adopt, no cancel |
| GRD-002 | T2 decision write on populated root (H5) | Adopt write, marker missing, RootEmpty false | ADOPTED write, SetBaseline false, DecisionID |
| GRD-003 | T2 decision write on empty root (DST-09 case) | RootEmpty true | SetBaseline true |
| GRD-004 | T3 decision read matching | marker X, seen X | ADOPTED read X |
| GRD-005 | T4 decision read, marker changed | marker Y, seen X, adopted Z | CancelDecision, BLOCK DST-08 |
| GRD-006 | T4 decision write but marker now present | marker X == adopted X | CancelDecision, PASS |
| GRD-007b | T5b unflagged empty / missing root (R3 D) | no marker, RootEmpty, RootMissing true and false, no adopted, FirstRun false | BLOCK AAM-DST-09 both; no adopt action |
| GRD-007 | T5 first-ever empty target (H7), FirstRun true (R3 D) | no marker, empty, no adopted | ADOPTED write, SetBaseline |
| GRD-008 | T6 | adopted exists | BLOCK DST-09 |
| GRD-009 | T7 | populated, no marker | BLOCK DST-10 (with and without adopted id) |
| GRD-010 | T8 | marker X, adopted "" | ADOPTED read X, SetBaseline false |
| GRD-011 | T9 | X vs Y | BLOCK DST-08 |
| GRD-012 | T10 case-insensitive id | `ABC...` vs `abc...` | PASS |
| GRD-013 | exhaustive truth table | all 2^4 combos of (local, present, empty, adopted?) x id equal/unequal x adopt {nil, write, read-match, read-mismatch} | per independent oracle from 03 s18.5 step 3 |

### s13.2 G1 (unit, M2)

| ID | Scenario | Expected |
|---|---|---|
| GRD-040 | ParentMissing | FAIL SRC-01 |
| GRD-041 | Missing | FAIL SRC-01 |
| GRD-042 | Unlistable | FAIL SRC-02 |
| GRD-043 | file found, dest 0 and dest 5 | PASS both |
| GRD-044 | no file, dest 1 | BLOCK SRC-03 reason g1 |
| GRD-045 | no file, dest 0 | PASS + nothing_to_do |
| GRD-046 | precedence: Missing and FirstFile set (impossible combo) | FAIL SRC-01 (rule order) |

### s13.3 G3 and allowance (unit, M2)

| ID | Scenario | Inputs | Expected |
|---|---|---|---|
| GRD-060 | CountRealDeletes ignores moves | (10, 7) | 10 |
| GRD-061 | percent floor exact | D 1000, 10.00 % (1000), floor 20, max 500 | 100 |
| GRD-062 | floor wins | D 50, 10 % -> 5 | 20 |
| GRD-063 | max wins | D 1,000,000, 10 % | 500 |
| GRD-064 | decimal percent exactness | D 1000, 0.3 % (30) | 3 (v1 Fraction case; float would give 2) |
| GRD-065 | percent rounding down | D 999, 10 % | 99 |
| GRD-066 | 0 % and floor 0 | - | 0 |
| GRD-067 | already counted (XR-1) | D 900, A 100, 10 %, floor 0 | 100 - 100 = 0 |
| GRD-068 | already exceeds | D 900, A 150 | 0 (never negative) |
| GRD-069 | overflow guard | D MaxInt64/100 | min(MaxFiles, ...) - A, no panic |
| GRD-070 | v1 parity table | 200 random (D, A, pct with 2 decimals, floor, max) | equals a test-local port of v1 `remaining_delete_allowance` using big.Rat |
| GRD-071 | zero planned with A > allowance | real 0, A 150 | SYNC, MaxDelete 0 + extra (v1 would block; documented difference) |
| GRD-072 | boundary real == allowance | 100 vs 100 | SYNC |
| GRD-073 | boundary real == allowance + 1, no decision | 101 vs 100 | COPY_ONLY DEL-01 |
| GRD-074 | cloud MaxDelete adds moves | real 10, moves 7, allow 100, cloud / nas | 107 / 100 |
| GRD-075 | decision covers | real 300, allow 100, cap 360, used 0 | SYNC, MaxDelete 360 (+moves cloud), DecisionID |
| GRD-076 | decision remaining exact | cap 360, used 60, real 300 | SYNC (remaining 300 >= 300) |
| GRD-077 | decision remaining short | used 61 | COPY_ONLY |
| GRD-078 | decision expired at exactly expires_at | now == expires_at | COPY_ONLY |
| GRD-079 | decision other fy / other target / USED state | - | COPY_ONLY |
| GRD-080 | metrics keys present | any | all keys of s6.4 step 6 |

### s13.4 Decisions and backstop (unit, M2)

| ID | Scenario | Expected |
|---|---|---|
| GRD-120 | Cap table | N 0 -> 20, 1 -> 21, 99 -> 119, 100 -> 120, 101 -> 122, 1000 -> 1200, -5 -> 20 |
| GRD-121 | ExpiresAt | created + 48 h exactly |
| GRD-122 | ValidAllow 1 ns before expiry | true |
| GRD-123 | RemainingCap never negative | used > cap -> 0 |
| GRD-124 | Backstop hit with decision | BLOCK DEL-03, cancel = id |
| GRD-125 | Backstop clean SYNC | PASS |
| GRD-126 | Backstop COPY_ONLY | nil |

### s13.5 Decide order (unit, M2; FY parts M4)

| ID | Scenario | Expected |
|---|---|---|
| GRD-150 | empty measurement | Need probe, Phase guards |
| GRD-151 | target BLOCK stops before size | no Need size; verdicts [TARGET] |
| GRD-152 | ADOPTED requests adopt once | Need adopt; with AdoptDone -> Need size |
| GRD-153 | full happy path sequence | Needs in order probe, size, walk, dryrun, (nas) free_space, then proceed; phases guards x3, plan x2 |
| GRD-154 | folder creation allowed (order 0 and 2, fy mode) | Missing walk -> Need create_folder -> after FolderCreated Need walk -> G1 |
| GRD-155 | folder creation refused for order 1, whole_drive, MayCreate false, ParentMissing | G1 FAIL SRC-01, no create |
| GRD-156 | created folder then empty: nothing_to_do vs block | dest 0 / dest 4 |
| GRD-157 | NAS free space boundary | free == bytes + 5 GiB -> proceed; 1 byte less -> fail DST-11 |
| GRD-158 | cloud never asks free_space | - |
| GRD-159 | verdict order | [TARGET, G1, G3] |
| GRD-160 | T4 cancel returned with block | CancelDecision set on a block outcome |

### s13.6 source (GRD-2xx component on temp dirs; INT on Windows)

| ID | Layer | Scenario | Expected | M |
|---|---|---|---|---|
| GRD-201 | component | missing root | ErrSourceMissing | M2 |
| GRD-202 | component | root is a file | ErrSourceUnreadable | M2 |
| GRD-203 | component | only empty folders | FirstFile "" | M2 |
| GRD-204 | component | only ignore names at depth (Thumbs.DB, desktop.ini, `System Volume Information\x.txt`, README_FY.txt, .AAM_TARGET_MOUNTED) | FirstFile "" | M2 |
| GRD-205 | component | zero-byte file deep down | found, relative path | M2 |
| GRD-206 | component | deterministic first file | two files `b.txt`, `a\z.txt` | Binding rule: iterate a folder's entries in name order; a regular file returns at once; sub-folders are pushed (in reverse name order) and visited only after the current folder's entries are done. For {`a\z.txt`, `b.txt`} the result is `b.txt` | M2 |
| GRD-207 | component | unreadable sub-folder (non-Windows: chmod 000) | skipped, SkippedDirs 1, continues | M2 |
| GRD-208 | component | ctx cancelled | ctx error | M2 |
| GRD-209 | component | symlink to a folder with files is not followed | FirstFile "" | M2 |
| GRD-220 | component | CreateFYFolder creates folder + README with exact text and CRLF | Created, ReadmeWritten | M4 |
| GRD-221 | component | existing folder (also different case on Windows) | Created false, README not written | M4 |
| GRD-222 | component | parent missing | ErrParentMissing | M4 |
| GRD-223 | component | name exists as a file | ErrNotDir | M4 |
| GRD-224 | component | README fails (pre-create a dir named README_FY.txt) | nil error, ReadmeErr set | M4 |
| GRD-225 | component | never overwrites an existing README | content unchanged | M4 |
| GRD-240 | component | Mtimes hit / missing | values | M2 |
| GRD-241 | component | NewestMtime sees a deletion (dir mtime) | newer than before | M6 |
| GRD-242 | component | NewestMtime ignores desktop.ini touch | unchanged | M6 |
| INT-GRD-201 | integration (Windows) | junction (`mklink /J`) to a folder with files | skipped, FirstFile "" | M2 |
| INT-GRD-202 | integration | directory symlink and file symlink | skipped | M2 |
| INT-GRD-203 | integration | ACL-denied sub-folder (DENY ACE for the test user) | skipped, counted | M2 |
| INT-GRD-204 | integration | path longer than 260 chars | found | M2 |
| INT-GRD-205 | integration | CreateFYFolder + README as `.\AamBackupSvc` with only "create folders" on the parent (SPK-28) | records whether README succeeds | M4 |

## s14 Mutation-check targets

- Allowance: `/ 10000` vs `/ 100`; `min`/`max` swapped; `- A` removed; `max(0, ...)` removed (GRD-061..068).
- G3: `real <= allow` vs `<` (GRD-072); `RemainingCap >= real` vs `>` (GRD-076); `extra` for nas (GRD-074);
  `now.Before(expires)` vs `!After` (GRD-078).
- Cap: ceiling vs floor (GRD-120 N=101); `max(floor, pct)` vs `+` (N=0).
- TargetGuard: T5 `AdoptedID == ""` removed (GRD-008); T5 `FirstRun` condition removed (GRD-007b, R3 D); T1 after T2 (GRD-001); id compare case (GRD-012).
- G1: `destFiles > 0` vs `>= 0` (GRD-045).
- Decide: target guard after size (GRD-151); folder creation for order 1 (GRD-155); free-space `<` vs `<=` (GRD-157).
- Walk: following ModeIrregular (INT-GRD-201); ignore compare case-sensitive (GRD-204).

## s15 UNVERIFIED items and open questions

- EC-GRD-1: `--max-delete` formula (s6.4). Needs Opus confirmation.
- PROPOSED-ADD spike SPK-27: `--max-delete 0` on v1.76.0 means "no deletes allowed" (not "unlimited"); needed
  because GRD-071/073-type cases pass `--max-delete 0` + extra. If 0 meant unlimited, the runner must use COPY_ONLY
  whenever MaxDelete == 0.
- PROPOSED-ADD spike SPK-28: README write by `.\AamBackupSvc` inside a folder it created with parent-only
  "create folders" right (INT-GRD-205).
- PROPOSED-ADD file `internal/source/source_windows_test.go` (`//go:build integration`) for INT-GRD-2xx.
- SPK-09 (dry-run lines and stats), SPK-10 (moves vs `--max-delete` on NAS) affect `Moves`/`extra`.
- UNVERIFIED: Go >= 1.23 ModeIrregular for junctions and OneDrive cloud placeholders (skipped as not regular);
  INT-GRD-201 proves junctions; cloud placeholders are out of scope (server source).
- `MinFreeNASBytes` is a runner constant (03 s9); guard receives it as an input value from the runner.
- GRD-206 contains the binding traversal rule; builders follow its "Binding rule" text.
