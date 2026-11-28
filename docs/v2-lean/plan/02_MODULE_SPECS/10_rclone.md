# 10 internal/rclone - run rclone.exe safely and turn its output into facts and one classified outcome

Status: spec rev 1, 2026-11-27 (Opus). Binding references: `00`, `01` s3/s4, `03` s5, s9, s11, s13, s16, s17, s18.
Layer L2. Test prefix `RCL`. Pure files are marked "pure" in s2; they never do I/O.

---

## s1 Purpose and scope

This package is the only place that starts `rclone.exe` (01 s3). It does five things:

1. **Builds argv** for every row of 03 s13.2 (pure builders; no other package writes rclone flag text).
2. **Runs** one rclone command (`Tool.Run`): inside a Windows Job Object (via `winsys`), with stdout/stderr
   captured to run-folder files with a cap, a wall limit, a hard deadline, a stall detector, a stop path with
   `StopGrace`, a sanitised environment, and one `commands.jsonl` line per command (via `runlog`).
3. **Parses** the rclone JSON log while it is being written (live tail): progress, final stats, line classes
   of 03 s13.5 (final attempt, errors, locked paths, copied paths, planned deletes/moves/copies, max-delete hit).
4. **Classifies**: the transfer result classifier of 03 s5 (pure) and the transport classifier (pure, a phrase
   table per target kind, ported from v1 `core/rclone_errors.py`).
5. **Small parsers**: `check --combined` files (symbols `= * + - !`), `version` output, `lsjson` root listing,
   `size --json` output.

Implements: D4 (rclone via os/exec in a Job Object), F07 (exit 7 by cause), F10 (stall = progress tuple not
growing; per-step wall limits), F17 (exit 3 handling is the caller's, this package reports it), F21/F30 (flag
parity, never-passed flags), F31 (named remote env; sanitising), E-11 (classifier rows 6 and 11), E-12
(`--track-renames` on both dry-runs and the NAS SYNC transfer, never on cloud transfers or any `copy`; 03 s13.2 rows 5, 8). M0 spike facts: locked file = exit 1 + "being used by another
process"; `--max-delete` = exit 7 after one delete; missing source = exit 3; stats every interval.

Out of scope: every business decision (guards, G3 numbers, FY, statuses of measurement steps, retries, mail).
The runner (`core/runner`) calls this package and decides.

---

## s2 Files (exactly as 01 s4)

| File | Content |
|---|---|
| `argv.go` | one builder per command of 03 s13.2; group expansion (LOG, STATS, NET, TREE, CLOUDX, NASX) (pure) |
| `exec.go` | `Tool`, `Request`, `Result`, `Tool.Run`; env sanitising; output caps; live tail loop; kill paths (I/O) |
| `jsonlog.go` | `ParseLine` JSON log line parser, `LogLine` type (pure) |
| `stats.go` | `Stats` type, `Progress` tuple, `StallDetector` (pure) |
| `lines.go` | `Scanner` (line classes 03 s13.5: attempts, final attempt, errors, locked, copied, planned, max-delete) (pure) |
| `classify.go` | `Classify(ClassifyInput) Outcome` (03 s5) (pure) |
| `transport.go` | `TransportFault(kind, lines, stderr) Fault`, phrase tables (pure) |
| `combined.go` | `ParseCombined(r)` for `--combined` files (pure) |
| `version.go` | `CheckVersion` (I/O through `Tool.Run`) and `ParseVersion` (pure) |
| `*_test.go`, `fuzz_test.go` | RCL-* |

`ParseLsjsonRoot` and `ParseSizeJSON` (s3.6) live in `lines.go` (pure). No other file may be added without
updating 01 first.

---

## s3 Public API

### s3.1 Kinds and constants

```go
type Kind string                 // the Target.Kind() value
const (
    KindGCS Kind = "gcs"         // target "cloud"
    KindSMB Kind = "smb"         // target "nas"
)
```

Constants owned here (03 s9): `RcloneVersion`, `TransfersCloud`, `CheckersCloud`, `TransfersNAS`, `CheckersNAS`,
`StatsInterval`, `StallLines`, `StepLimitProbe`, `StepLimitMarker`, `StepLimitSize`, `StepLimitDryRun`,
`WholeDriveExcludes`, `MaxDeleteText`, `LockedTexts`. Read-only use of `MarkerName` (core/target),
`StopGrace` (value from 03 s9; app passes it into `NewTool`), `HardKillGrace` (runner computes the deadline).

PROPOSED-ADD constants (owner `rclone`; needed to avoid literals; see report "Catalogue gaps"):

| Name | Value | Use |
|---|---|---|
| `StepLimitVersion` | 30 s | 03 s13.2 row 1 says "30 s" without a name |
| `OutputCap` | 64 MiB | 03 s11.1 cap of `<step>.stdout` / `<step>.stderr`, per invocation |
| `LogTailPoll` | 1 s | how often the live tail reads new bytes of `<step>.rclone.jsonl` |
| `MaxLogLineBytes` | 1 MiB | longest log line parsed; a longer line is truncated and counted as non-JSON |
| `FinalErrorsKept` | 1000 | final-attempt error lines (and stderr lines) kept in memory per Result; counts stay exact |

### s3.2 Argv builders (`argv.go`, pure)

Every builder returns `([]string, error)`. The slice is argv **after** `rclone.exe` (the Tool adds the exe).
Each flag and each value is its own element. Errors are `ErrBadArgs` wrapped with the reason (programming
errors; the runner never shows them to a user; they map to `AAM-SYS-13` in the runner).

```go
type TreeOpts struct {
    WholeDrive bool                         // adds one --exclude per WholeDriveExcludes
}

func BuildVersion() []string                                                       // row 1
func BuildProbe(k Kind, root, runDir string) ([]string, error)                     // row 2
func BuildMarkerRead(k Kind, root, runDir string) ([]string, error)                // row 3
func BuildSize(k Kind, remote, runDir string, t TreeOpts) ([]string, error)        // row 4
func BuildDryRun(k Kind, src, remote, runDir string, t TreeOpts) ([]string, error) // row 5

type TransferArgs struct {
    Kind        Kind
    Mode        string        // "SYNC" | "COPY_ONLY" (03 s4.5)
    Src, Remote string        // <src(p)>, <remote(p)>
    RunDir      string
    Tree        TreeOpts
    MaxDelete   int64         // SYNC only; >= 0
    MaxDuration time.Duration // >= 1 s; formatted as whole seconds (floor) + "s"
    BwLimit     string        // "" = flag omitted; else passed unchanged as ONE element
    BackupDir   string        // nas only, required for nas; must be "" for gcs
}
func BuildTransfer(a TransferArgs) ([]string, error)                               // rows 6-9

func BuildCheck(k Kind, src, remote, runDir string, t TreeOpts) ([]string, error)  // rows 10 (gcs), 11 (smb)
func BuildAudit(k Kind, src, remote, runDir string, t TreeOpts, oneWay bool) ([]string, error) // rows 12, 13
func BuildMarkerWrite(k Kind, root, runDir string) ([]string, error)               // row 14
func BuildRestore(k Kind, remote, folder, dest, runDir string, t TreeOpts) ([]string, error) // row 15

func LogPath(runDir, step string) string   // <runDir>\<step>.rclone.jsonl (03 s11.1); = runlog.Dir.StepLog(step)
func MarkerPath(k Kind, root string) string // root + "/" + MarkerName (gcs) or root + `\` + MarkerName (smb)
```

Callers: `core/runner` (measure.go, pass.go), `core/audit` (BuildAudit), `restore` (BuildRestore),
`doctor` (BuildProbe, BuildVersion), `setup` probes (through doctor).

### s3.3 Tool (`exec.go`)

```go
type Tool struct { /* unexported: exe, now, job factory, stopGrace, logger */ }

func NewTool(exe string, now func() time.Time, stopGrace time.Duration, log *slog.Logger) *Tool
//  exe = paths.RcloneExe() (absolute; testseams override AAM_TOOL_RCLONE is resolved by paths, 03 s16).

type Handler interface {        // optional streaming callbacks; called on the tail goroutine, in log order
    Copied(path string)         // every copied line (03 s13.5) of the whole log, all attempts
    Progress(p Progress)        // every stats line (runner throttles DB writes to 1 per 60 s, 03 s3.6)
}

type Request struct {
    Step         string        // one of 03 s11.1 step names (version, probe, marker_read, marker_write, size, dryrun, transfer, check, audit) or "restore"
    Args         []string      // from a builder
    Env          []string      // additions, "NAME=value" (Target.Env()); nil for nas
    RunDir       string        // absolute run folder (03 s11.1)
    Limit        time.Duration // wall limit; 0 = none
    HardDeadline time.Time     // zero = none; transfer: deadline_at + HardKillGrace
    StallWatch   bool          // true for dryrun, transfer, check, audit (s6.6)
    NoOutputLimit time.Duration // R3 D: time-based no-output trip; 0 = off; set with StallWatch (s6.6) from config `rclone.no_output_minutes`
    Redact       []string      // secret values to replace by "<redacted>" in commands.jsonl
    Handler      Handler       // may be nil
}

func (t *Tool) Run(ctx context.Context, req Request) (Result, error)
```

`Run` returns a non-nil `error` **only** for an invalid `Request` (`ErrBadRequest`: empty or unknown `Step`,
relative `RunDir`, empty `Args`). Nothing is spawned then. Every runtime failure is in `Result`.

The architecture's `Tool` interface (one line to swap for fakerclone) is kept: `core/runner` declares
`type RcloneRunner interface { Run(ctx, rclone.Request) (rclone.Result, error) }`; tests use the real Tool
with fakerclone (03 s16), never a Go mock of Run (so argv and env are tested end to end).

```go
type Result struct {
    Step        string
    Argv        []string        // exe + Args (as executed)
    EnvNames    []string        // names of Request.Env, in order
    SpawnErr    error           // non-nil: process never ran (or was killed at assign); see SpawnStage
    SpawnStage  string          // "files" | "job" | "start" | "assign" | ""
    Killed      string          // "" | "stall" | "wall" | "deadline" | "stop"  (03 s3.6 detail.killed)
    Exit        int             // process exit code; -1 when SpawnErr != nil or Killed != ""
    StartedAt   time.Time       // injected now() before spawn
    EndedAt     time.Time
    Stats       *Stats          // last stats object of the log; nil if none
    Summary     Summary         // line-class results (s3.4)
    StderrLines []string        // first FinalErrorsKept non-empty lines of this invocation's stderr
    StdoutPath  string          // <runDir>\<step>.stdout
    StdoutOffset int64          // byte offset where this invocation's stdout starts (file is appended)
    StdoutTruncated, StderrTruncated bool
    LogPath     string          // "" when Args has no --log-file
    CommandLogErr error         // commands.jsonl append failed (logged; never changes the outcome)
}

func ReadStdout(r Result, max int64) ([]byte, error) // this invocation's stdout bytes (from StdoutOffset), at most max
```

### s3.4 Log parsing (`jsonlog.go`, `stats.go`, `lines.go`, pure)

```go
type LogLine struct {
    Time       time.Time // zero if missing or unparsable
    Level      string    // lowercased: debug info notice warning error critical; "" for non-JSON
    Msg        string
    Object     string
    ObjectType string
    Size       int64     // 0 if missing
    Source     string
    Stats      *Stats    // non-nil when the line has a "stats" object
    NonJSON    bool
}
func ParseLine(b []byte) LogLine   // never panics; never returns an error (tolerant)

type Stats struct {
    Bytes, Checks, Deletes, DeletedDirs, Errors, Listed, Renames int64
    TotalBytes, TotalChecks, TotalTransfers, Transfers int64
    Transferring int64           // len of the "transferring" array (or the number if rclone writes a number)
    FatalError, RetryError bool
    ElapsedTime float64          // seconds
}
type Progress struct{ Bytes, Checks, Transfers, Deletes, Renames, Listed int64; TotalBytes, TotalTransfers int64; At time.Time }
func ProgressOf(s Stats, at time.Time) Progress

type StallDetector struct{ /* baseline tuple, unchanged count */ }
func NewStallDetector(limit int) *StallDetector    // limit = StallLines
func (d *StallDetector) Observe(s Stats) (stalled bool)

type PlanSummary struct {
    Deletes, Moves, Copies int64          // planned delete / move / copy lines in the final attempt
    CopyBytes   int64                     // sum of `size` of planned copy lines
    DeleteBytes int64                     // sum of `size` of planned delete lines
    Folders     map[string]FolderCount    // top folder (first path element, "." for root files) of planned deletes
}
type FolderCount struct{ Deletes, Bytes int64 }

type Summary struct {
    Attempts               int       // attempt marker lines seen
    FinalAttemptErrors     []LogLine // first FinalErrorsKept final-attempt error lines (03 s13.5)
    FinalErrorCount        int       // exact count of final-attempt error lines
    FinalNonLockedCount    int       // exact count of those that are not locked-file lines
    LockedPaths            []string  // objects of final-attempt locked-file lines, de-duplicated case-insensitively, first-seen order
    MaxDeleteHit           bool      // any line (any attempt, any level) whose msg contains MaxDeleteText
    Plan                   PlanSummary
    NonJSONLines           int
    CopiedCount            int64     // copied lines in the whole log (all attempts)
}

type Scanner struct{ /* segment state */ }
func NewScanner(h Handler) *Scanner
func (s *Scanner) Feed(l LogLine)             // one parsed line, in file order
func (s *Scanner) Finish() (Summary, *Stats)  // after the last line
```

### s3.5 Classifiers (`classify.go`, `transport.go`, pure)

```go
type Fault struct {
    Code      string // 03 s6 code, "" = no transport cause found
    Retryable bool   // 03 s6 Retry column of Code
    Class     string // tls dns network ratelimit key auth quota bucket permission smb_host smb_share smb_auth disk_full listing
    Phrase    string // the table phrase that matched (constant text, never the log line)
}
func TransportFault(k Kind, lines []LogLine, stderr []string) Fault

type ClassifyInput struct {
    R           Result
    Transport   Fault   // TransportFault(kind, R.Summary.FinalAttemptErrors, R.StderrLines)
    FirstUpload bool    // from runner (first-upload state, 00 glossary)
}
type Outcome struct {
    Status string // 03 s4.1
    Reason string // 03 s4.3
    Fault  string // 03 s6 code or ""
    Retry  bool   // "Retry row?" column of 03 s5 (true for rows 3 and 11; row 2 is decided by runner per s18.3)
    Row    string // "1".."13" plus "11a", the matching row (for logs and tests) (R3 ER-04: was int)
}
func Classify(in ClassifyInput) Outcome
```

`Classify` is used **only** for the `transfer` step (03 s5 note). Measurement steps use `TransportFault`
and their own rules in the runner (03 s18.5, s18.6, s18.9).

### s3.6 Small parsers and version (`combined.go`, `lines.go`, `version.go`)

```go
type CombinedEntry struct{ Sym byte; Path string } // Sym one of '=', '*', '+', '-', '!'
type Combined struct{ Entries []CombinedEntry; Count map[byte]int }
func ParseCombined(r io.Reader) (Combined, error)  // ErrUnparsable on any malformed line

type RootListing struct{ MarkerPresent bool; Others int }   // Others = entries other than MarkerName
func ParseLsjsonRoot(stdout []byte) (RootListing, error)    // lsjson array; ErrUnparsable if not a JSON array
type SizeOut struct{ Count, Bytes int64 }
func ParseSizeJSON(stdout []byte) (SizeOut, error)          // {"count":n,"bytes":b,...}; ErrUnparsable otherwise

func ParseVersion(stdout []byte) (version string, ok bool) // first line "rclone vX.Y.Z" -> "vX.Y.Z"
func (t *Tool) CheckVersion(ctx context.Context, runDir string) (version string, fault string)
//   fault "" = ok; "AAM-TOOL-01" mismatch/unparsable; "AAM-TOOL-03" cannot start / non-zero exit / killed
```

Sentinels: `ErrBadArgs`, `ErrBadRequest`, `ErrUnparsable`.

### s3.7 Required from other modules (for reconciliation; names per 01 s4)

| Module (file) | Function / type this spec calls | Used for |
|---|---|---|
| `winsys` (`jobobject_windows.go`, `fakes_other.go`) | `NewKillOnCloseJob() (Job, error)`; `(Job) Assign(p *os.Process) error`; `(Job) Close() error` (closing kills every process in the job) | s6.5 steps 6, 8, 10, 12 |
| `winsys` (`winsys.go`) | `HideWindowAttr() *syscall.SysProcAttr` (CREATE_NO_WINDOW + HideWindow; nil on non-Windows) | s6.5 step 7 |
| `runlog` (`commands.go`) | `AppendCommand(runDir string, c runlog.Command, redact []string) error` with `Command{Time time.Time; Step string; Argv, Env []string; Exit int; SpawnError, Killed string; LimitS int64; DurationMS int64}` (03 s11.2) | s6.5 step 14 |
| `runlog` (`rundir.go`) | `RcloneLogPath(runDir, step) string`, `StdoutPath(runDir, step)`, `StderrPath(runDir, step)` (03 s11.1 names) | s6.5 steps 2-4 |
| `paths` (`paths.go`) | `RcloneExe() string` (Bin\rclone.exe or testseams override) | app passes to NewTool |
| `core/target` (`target.go`) | `MarkerName` constant | MarkerPath, ParseLsjsonRoot |
| `core/status` | status name constants (03 s4.1) | Classify output |
| `core/faults` | fault code constants (03 s6) and `Retryable(code) bool` | Classify, TransportFault |

---

## s4 Data owned

- Writes (inside the run folder given by the caller, 03 s11.1): `<step>.stdout`, `<step>.stderr` (append mode,
  capped per invocation at `OutputCap`), and one `commands.jsonl` line per command (through `runlog`).
- rclone itself writes `<step>.rclone.jsonl` (`--log-file`) and `diff.txt` (`--combined`). This package reads
  them; it never writes or deletes them.
- Reads: nothing from the DB, config or secrets. The env additions arrive in `Request.Env`.
- Does **not** write `copied.txt`, `locked.txt`, `marker.json` (runner, 03 s11.1). It hands copied paths to
  `Handler.Copied` and locked paths in `Summary.LockedPaths`.

---

## s5 States and transitions

`Tool` is stateless between calls. One `Run` call has this internal state machine:

| State | Event | Next | Action |
|---|---|---|---|
| validating | bad request | done | return `ErrBadRequest` |
| validating | ok | spawning | |
| spawning | files / job / start / assign failure | done | `SpawnErr`, `SpawnStage`, Exit -1, commands line |
| spawning | HardDeadline already passed | done | no spawn; `Killed=deadline`, Exit -1, commands line |
| spawning | started and assigned | running | start timers + tail |
| running | process exits | draining | |
| running | wall timer | killing | `Killed=wall` |
| running | hard deadline timer | killing | `Killed=deadline` |
| running | stall detector true (only if StallWatch) | killing | `Killed=stall` |
| running | no byte appended to the rclone log for `NoOutputLimit` (R3 D; only if `NoOutputLimit > 0`) | killing | `Killed=stall` (detail `no_output`) |
| running | ctx done | stopping | start `StopGrace` timer |
| stopping | process exits before grace ends | draining | `Killed` stays "" (natural exit is classified) |
| stopping | grace ends | killing | `Killed=stop` |
| killing | - | draining | close Job Object, wait for the process |
| draining | tail reaches EOF | done | final line flush, `Scanner.Finish`, stderr read, commands line |

The first kill reason wins. Later timers are ignored once a kill reason is set.

`StallDetector` state: `baseline` (tuple or none), `unchanged` (int). See s6.6.
`Scanner` state: `prev` segment, `cur` segment, `markers` count. See s6.8.

---

## s6 Algorithms

### s6.1 Group expansion (pure)

Exact element order (03 s13.1):

- `LOG(step)` = `--use-json-log`, `--log-file`, `LogPath(runDir, step)`, `--log-level`, `INFO`
- `STATS` = `--stats`, `1m` (from `StatsInterval`), `--stats-log-level`, `NOTICE`
- `NET` = `--retries`, `3`, `--retries-sleep`, `30s`, `--low-level-retries`, `10`, `--timeout`, `5m`, `--contimeout`, `60s`
- `TREE` = `--modify-window`, `2s`, `--skip-links`, `--exclude`, `/.AAM_TARGET_MOUNTED`, then, only when
  `TreeOpts.WholeDrive`, one pair `--exclude`, `<p>` per entry of `WholeDriveExcludes` in the 03 s9 order.
- `CLOUDX` = `--fast-list`, `--checkers`, `8` (`CheckersCloud`)
- `NASX` = `--ignore-case-sync`, `--checkers`, `4` (`CheckersNAS`)
  (R3 fix A: `--ignore-case` is a FILTER flag; the sync/check flag is `--ignore-case-sync`. Confirm with `rclone help flags` at M0 and re-test on a real SMB share, SPK-03/SPK-17.)
- `X(k)` = CLOUDX for `gcs`, NASX for `smb`.

The values `3`, `30s`, `10`, `5m`, `60s`, `2s`, `INFO`, `NOTICE` are the frozen text of 03 s13.1; they are
written once, in `argv.go`, as unexported constants named after the flag (not tunables).

### s6.2 Builders (pure); order = command, positionals, row flags in 03 order, then groups in 03 order

| Row | Builder | Output |
|---|---|---|
| 1 | BuildVersion | `version` |
| 2 | BuildProbe | `lsjson`, root, `--max-depth`, `1`, `--no-mimetype`, LOG(probe), NET |
| 3 | BuildMarkerRead | `cat`, MarkerPath(k, root), LOG(marker_read), NET |
| 4 | BuildSize | `size`, `--json`, remote, LOG(size), NET, TREE, then X(k) (`CLOUDX` for gcs, `NASX` for smb) |
| 5 | BuildDryRun | `sync`, src, remote, `--dry-run`, `--track-renames`, LOG(dryrun), STATS, NET, TREE, X(k) |
| 6 | BuildTransfer gcs SYNC | `sync`, src, remote, `--max-delete`, N, `--max-duration`, `<S>s`, `--cutoff-mode`, `SOFT`, `--check-first`, `--transfers`, `4`, `--gcs-no-check-bucket`, `--gcs-storage-class`, `STANDARD`, `--buffer-size`, `64M`, [`--bwlimit`, tt], LOG(transfer), STATS, NET, TREE, CLOUDX |
| 7 | BuildTransfer gcs COPY_ONLY | as row 6 with `copy` and without the `--max-delete`, N pair |
| 8 | BuildTransfer smb SYNC | `sync`, src, remote, `--max-delete`, N, `--max-duration`, `<S>s`, `--cutoff-mode`, `SOFT`, `--check-first`, `--transfers`, `4`, `--track-renames`, `--delete-after`, `--create-empty-src-dirs`, `--backup-dir`, versions, [`--bwlimit`, tt], LOG(transfer), STATS, NET, TREE, NASX |
| 9 | BuildTransfer smb COPY_ONLY | `copy`, src, remote, `--max-duration`, `<S>s`, `--cutoff-mode`, `SOFT`, `--check-first`, `--transfers`, `4`, `--create-empty-src-dirs`, `--backup-dir`, versions, [`--bwlimit`, tt], LOG(transfer), STATS, NET, TREE, NASX |
| 10 | BuildCheck gcs | `check`, src, remote, `--one-way`, `--size-only`, `--combined`, `<runDir>\diff.txt`, LOG(check), STATS, NET, TREE, CLOUDX |
| 11 | BuildCheck smb | `check`, src, remote, `--one-way`, `--files-from-raw`, `<runDir>\copied.txt`, `--combined`, `<runDir>\diff.txt`, LOG(check), STATS, NET, TREE, NASX |
| 12/13 | BuildAudit | `check`, src, remote, `--combined`, `<runDir>\diff.txt`, [`--one-way` when oneWay], LOG(audit), STATS, NET, TREE, X(k) |
| 14 | BuildMarkerWrite | `copyto`, `<runDir>\marker.json`, MarkerPath(k, root), [gcs only: `--gcs-no-check-bucket` - PROPOSED-ADD, see s15 Q1], LOG(marker_write), NET |
| 15 | BuildRestore | `copy`, remote (+ `/` + folder when folder != ""), dest (+ `\` + folder when folder != ""), `--ignore-existing`, LOG(<step>), STATS, NET, TREE, X(k) |

`--transfers 4` uses `TransfersCloud` (gcs) or `TransfersNAS` (smb). Restore (row 15) has no step name in
03 s11.1; the restore spec (23) owns its log step name (PROPOSED-ADD `restore`, report).

Validation (all builders; each failure = `ErrBadArgs`):
1. `k` not `gcs` or `smb`.
2. Empty root / remote / src / runDir; runDir not absolute (`filepath.IsAbs`).
3. Transfer: `Mode` not `SYNC`/`COPY_ONLY`; `MaxDuration < 1s`; SYNC with `MaxDelete < 0`; smb with
   `BackupDir == ""`; gcs with `BackupDir != ""`; `BwLimit` containing a space is allowed (timetable), it is
   passed as one element (validated by `config`, 03 s8.3).
4. `<S>` = `int64(MaxDuration / time.Second)` (floor). 59.9 s -> `59s`.
5. `N` = decimal `MaxDelete` (0 is valid and emitted as `0`). (R3 ER-01, DECIDED 2026-11-28 (OWNER_DECISIONS #1; final value after T-ER01): the caller computes `MaxDelete` per the ER formula, cloud `allowance + moves` / with a decision `remaining_cap + moves`; NAS `allowance` / `remaining_cap`. The builder only emits the number; it never derives it. Old wording `expected + allowance` is withdrawn.)

Never passed (03 s13.2 footer): `--error-on-no-transfer`, `--partial-suffix`, `--ignore-errors`, `--config`,
`--track-renames` on any gcs transfer or any `copy`, `--backup-dir` on gcs. A property test (RCL-024) proves
no builder emits them.

### s6.3 MarkerPath (pure)

gcs: `root + "/" + MarkerName`. smb: `strings.TrimRight(root, "\\") + "\\" + MarkerName`. (03 s13.2 writes
`<root>/.AAM_TARGET_MOUNTED` for both; the backslash for UNC roots is a clarification.)
(R3 ER-05: `rclone.MarkerPath` is the ONE owner of marker path construction; `12_nas` and `09_guard` call it and never build the path themselves. SPK-12 verifies `--gcs-no-check-bucket` on the marker write.)

### s6.4 Env sanitising (pure helper inside exec.go: `childEnv(parent, add []string) []string`)

1. For each `parent` entry `NAME=value` (keep entries whose name starts with `=`, e.g. `=C:=C:\`):
   drop it if `strings.HasPrefix(strings.ToUpper(NAME), "RCLONE_")`.
2. Drop any remaining parent entry whose upper-cased name equals the upper-cased name of an `add` entry.
3. Append `add` in order.
4. Parent order is kept. Result is deterministic.

### s6.5 Tool.Run (I/O)

1. Validate `req` (`Step` in the 03 s11.1 list; `RunDir` absolute; `len(Args) > 0`). Else `ErrBadRequest`.
2. `LogPath` = the element after `--log-file` in `Args` if present, else "". Record `logOffset` = current size
   of that file (0 if absent). The tail starts at `logOffset` (rclone appends; a step can run twice in one run
   folder, e.g. `marker_read` after `marker_write`, and each Result sees only its own lines).
3. Open `<step>.stdout` and `<step>.stderr` with create + append; record `StdoutOffset` = size before writing.
   Failure: `SpawnErr`, stage `files`.
4. Wrap each in a cap writer: bytes beyond `OutputCap` (counted per invocation) are discarded but still
   accepted (the pipe never blocks); set the `*Truncated` flag.
5. If `HardDeadline` is set and `!HardDeadline.After(now())`: no spawn; `Killed=deadline`, Exit -1; go to 13.
6. `job := winsys.NewKillOnCloseJob()`. Failure: `SpawnErr`, stage `job`.
7. `cmd := exec.Command(exe, Args...)`, `cmd.Dir = RunDir`, `cmd.Env = childEnv(os.Environ(), req.Env)`,
   `cmd.Stdout/Stderr` = cap writers, `cmd.SysProcAttr = winsys.HideWindowAttr()`. `Start()` failure:
   close job, `SpawnErr`, stage `start` (missing exe, access denied).
8. `job.Assign(cmd.Process)`. Failure: `cmd.Process.Kill()`, `cmd.Wait()`, close job, `SpawnErr`, stage `assign`.
9. Start the tail goroutine when `LogPath != ""` (s6.7) with a `Scanner` and, if `StallWatch`, a
   `StallDetector(StallLines)`; it signals `stall` on a channel.
10. Wait (select) on: process exit; wall timer (`Limit > 0`); deadline timer (`HardDeadline - now()`);
    stall signal; `ctx.Done()`. Kill = `job.Close()` then `cmd.Wait()`. Stop: on `ctx.Done()` start a
    `stopGrace` timer; if the process exits first, no kill reason is set; else `Killed=stop` and kill.
    Note: a Windows service has no console, so rclone cannot be sent Ctrl+C; the grace only lets a command
    that is about to finish end by itself (s15 Q2).
11. After exit: tell the tail to drain to EOF, parse a last line without newline, stop it.
12. Close stdout/stderr files; `job.Close()` (idempotent).
13. Fill `Result`: `Exit = cmd.ProcessState.ExitCode()` unless `SpawnErr != nil` or `Killed != ""` (then -1);
    `Summary, Stats = scanner.Finish()`; `StderrLines` = first `FinalErrorsKept` non-empty lines read from the
    stderr file from its start offset (CR stripped); `EndedAt = now()`.
14. `runlog.AppendCommand(RunDir, Command{Time: StartedAt, Step, Argv: exe+Args, Env: EnvNames, Exit,
    SpawnError: SpawnErr text or "", Killed, LimitS, DurationMS}, Redact)`. `LimitS` = `Limit` seconds, or
    for a deadline-only call the seconds from start to `HardDeadline`, or 0. Failure -> `CommandLogErr`, WARN log.
15. Return `(Result, nil)`.

Timers are runtime timers (monotonic). Timestamps come from the injected `now` (03 s1: only certain packages
read the clock; the composition root injects it).

### s6.6 Stall detector (pure)

Tuple = (`bytes`, `checks`, `transfers`, `deletes`, `renames`, `listed`) (03 s13.4).
1. First stats line: `baseline = tuple`, `unchanged = 0`, return false.
2. Each later stats line: if tuple == baseline -> `unchanged++`; else `baseline = tuple`, `unchanged = 0`.
3. Return `unchanged >= limit`.

So with `StallLines` = 30 and `--stats 1m`, 30 further unchanged lines (about 30 min) kill. Fields outside the
tuple (`speed`, `totalBytes`, `elapsedTime`, `transferring`, `errors`) never reset it.
Applies to steps `dryrun`, `transfer`, `check`, `audit` (`Request.StallWatch = true`; the runner and audit set
it). Not to `version`, `probe`, `marker_read`, `marker_write`, `size` (no STATS group; their wall limits
`StepLimitVersion`/`StepLimitProbe`/`StepLimitMarker`/`StepLimitSize` cover hangs). Restore: off (interactive).
It relies on SPK-24 (stats lines keep coming when nothing progresses).

(R3 D) **Time-based no-output trip** (second stall rule, same `Killed=stall`): the progress-line detector above cannot fire if
rclone hangs so hard that it prints NO stats lines at all (e.g. a blocked SMB syscall). The tail therefore records
`lastGrowth` = `now()` of the last poll that read at least one new byte of the log (initialised at spawn). Each poll, when
`NoOutputLimit > 0` and `now() - lastGrowth >= NoOutputLimit`, it sends the stall signal once with detail `no_output`.
Config key `jobs.stall_no_output_minutes` (01 s8; ADDED-R3; default 45, min 10, max 240; must be > 3 x the 1-minute stats
interval by construction of the min). Applies to the same steps as `StallWatch`. The detail is logged (`reason`: `no_progress`
or `no_output`) but the classified outcome is identical (row 3). Tests: RCL-110 / RCL-111 below.

### s6.7 Live tail (I/O, on one goroutine)

1. Every `LogTailPoll`: if the file is not open, try to open it (read-only, shared); not existing yet = try
   again next poll.
2. Read all new bytes from the current offset; split on `\n`; keep an incomplete last piece in a buffer.
3. A complete line longer than `MaxLogLineBytes` is cut to that length and parsed (it becomes non-JSON).
4. For each line: `l := ParseLine(line)`; `scanner.Feed(l)`; if `l.Stats != nil`: call
   `Handler.Progress(ProgressOf(*l.Stats, now()))` if a Handler is set, and if `StallWatch` feed the detector;
   on true send the stall signal once.
5. On drain: read to EOF, then treat a non-empty buffer as a final line.

### s6.8 Scanner (pure) - 03 s13.5

Per line, in order:
1. If `MaxDeleteText` is in `Msg` (case-sensitive substring): `MaxDeleteHit = true`.
2. If level `info` and `Msg` starts with `Copied (new)` or `Copied (replaced existing)` and `Object != ""`:
   `CopiedCount++`, `Handler.Copied(Object)`.
3. If `NonJSON`: `NonJSONLines++`, stop here.
4. Attempt marker (`Msg` matches `^Attempt (\d+)/(\d+) (failed|succeeded)`): `markers++`; `prev = cur + this
   marker`; `cur = new segment`; stop here.
5. Otherwise add to `cur`: if level `error` or `critical` -> error line (kept up to `FinalErrorsKept`, counted
   exactly, locked flag = `Object != ""` and `Msg` contains any `LockedTexts` case-insensitively, locked object
   recorded); if level `notice` and `Msg` starts with `Skipped delete as --dry-run is set` -> delete count,
   `size`, top folder; `Skipped move as --dry-run is set` -> move count; `Skipped copy as --dry-run is set` ->
   copy count and bytes.
6. `Finish`: final attempt = `prev` if `markers >= 2`, else (0 or 1 markers) the whole log = `prev + cur` for 1
   marker or `cur` for 0. With 2+ markers, lines after the last marker are **not** in the final attempt
   (03 s13.5 literally). Summary fields come from the final-attempt segment; `Stats` = last stats object seen
   anywhere.

Top folder: `Object` split on `/` (and `\`); first element if there are 2+ elements, else `.`.
Locked-path de-duplication: compare `strings.ToLower`; keep first spelling.

### s6.9 ParseLine (pure)

1. Strip one trailing `\r`; strip a leading UTF-8 BOM.
2. Empty or whitespace -> caller skips (Scanner ignores a zero LogLine with `Msg == "" && !NonJSON`).
3. Not starting with `{` or `json.Unmarshal` fails -> `LogLine{NonJSON: true, Msg: string(line)}`.
4. Decode with numbers as `json.Number`; `level` lowercased; `time` parsed with RFC 3339 nano (failure = zero);
   `size` -> int64 (float truncated, invalid = 0); `stats` decoded per field (missing = 0; `transferring`
   array -> length, number -> value). Unknown keys ignored. Never panics.

### s6.10 Classify (pure) - 03 s5, first matching row wins

Let `r = in.R`, `errs = r.Summary.FinalErrorCount`, `allLocked = errs > 0 && r.Summary.FinalNonLockedCount == 0`,
`fatal = r.Stats != nil && r.Stats.FatalError`.

| Row | Condition | Outcome |
|---|---|---|
| 1 | `r.SpawnErr != nil` | FAILED / fault / AAM-TOOL-03 |
| 2 | `r.Killed == "stop"` | ABANDONED / stop / "" (runner may rewrite reason to `upgrade`, s18.3) |
| 3 | `r.Killed` in stall, wall, deadline | FAILED / fault / AAM-TOOL-02, Retry true |
| 4 | `r.Summary.MaxDeleteHit` | BLOCKED / backstop / AAM-DEL-03 |
| 5 | `r.Exit == 10` | PARTIAL / `first_upload` (Fault "") if FirstUpload, else `time_limit` / AAM-RUN-01 |
| 6 | `r.Exit` not in {0,7,10} and `allLocked` and `!fatal` | LOCKED_FILES / "" / "" |
| 7 | `r.Exit == 0 && r.Stats != nil && r.Stats.Errors == 0 && errs == 0` | SUCCESS / `no_changes` if Transfers+Deletes+Renames == 0 and Bytes == 0, else "" |
| 8 | `r.Exit == 0` | FAILED / unproven / AAM-TOOL-04 |
| 9 | `r.Exit == 3` | FAILED / fault / AAM-SRC-01 |
| 10 | `r.Exit == 7` | FAILED / fault / Transport.Code if in {AAM-CLD-03, AAM-CLD-05, AAM-CLD-06, AAM-CLD-07, AAM-NAS-03}, else AAM-TOOL-04 |
| 11 | `r.Exit` in {1,2,4,5,6,8} and `Transport.Retryable` | FAILED / fault / Transport.Code, Retry true |
| 11a | `r.Exit` in {1,6} and `Transport.Code` in {AAM-CLD-03, AAM-CLD-04, AAM-CLD-05, AAM-CLD-06, AAM-CLD-07, AAM-NAS-03, AAM-DST-11} (R3 ER-04, 03 s5 row 11a) | FAILED / fault / Transport.Code, Retry false (never PARTIAL, no retry) |
| 12 | `r.Exit` in {4,5}, or (`r.Exit` in {1,6} and `r.Stats != nil` and `r.Stats.Errors > 0` and `!fatal`) | PARTIAL / errors / AAM-RUN-02 |
| 13 | otherwise | FAILED / fault / AAM-TOOL-04 |

`Outcome.Row` is set (string, so `11a` is representable). (R3 ER-04: Errata candidate E1 is RESOLVED by row 11a; a fatal transport fault on exit 1/6 can no longer fall to row 12. A fatal class keeps its own code, never the generic AAM-DST-12 / AAM-TOOL-04.)

### s6.11 TransportFault (pure)

Input lines = `FinalAttemptErrors` (callers may pass other error lines for measurement steps) plus each stderr
line as `LogLine{Level:"error", Msg: line}`.

1. Exclude lines: locked-file lines; lines whose `Msg` contains `failed to open source object` (source side,
   SPK-11 / LOCKED handling); check per-file result lines (`Msg` matches `(?i)\b[a-z0-9-]+ differ\s*$` or
   `(?i)^file not in `) (v1 D4).
2. In the remaining `Msg` texts, mask the count before `differences found`, `errors while checking`, `errors`
   (v1 `_SUMMARY_COUNT_RE`, replace the digits by `N`) so "403 differences found" never looks like HTTP 403.
3. Only `Msg` is searched, never `Object` (a file named `403 Smith.pdf` cannot match).
4. For each row of the kind's table, in table order: for each line in order: if the row's pattern matches
   (case-insensitive) -> return `Fault{Code, Retryable, Class, Phrase}`.
5. No match -> `Fault{}`.

Table `gcs` (order matters; most specific first; v1 order TLS, DNS, NETWORK before AUTH):

| # | Class | Patterns (case-insensitive regex) | Code | Retryable |
|---|---|---|---|---|
| G1 | tls | `x509:` `certificate signed by unknown authority` `failed to verify certificate` `self[- ]signed certificate` `tls: failed to verify` | AAM-CLD-02 | yes |
| G2 | dns | `no such host` `getaddrinfo` `name resolution` `dial tcp: lookup` `server misbehaving` | AAM-CLD-01 | yes |
| G3 | network | `dial tcp` `connectex` `connection refused` `connection reset` `forcibly closed` `i/o timeout` `timed out` `timeout awaiting response headers` `tls handshake timeout` `context deadline exceeded` `network is unreachable` `no route to host` `broken pipe` `unexpected eof` `wsarecv` `wsasend` `server sent goaway` `googleapi: error 5\d\d` `cannot fetch token: 5\d\d` `backenderror` `internal error` `service unavailable` | AAM-CLD-01 | yes |
| G4 | ratelimit | `ratelimitexceeded` `userratelimitexceeded` `googleapi: error 429` `too many requests` | AAM-CLD-01 | yes |
| G5 | key | `could not parse json key` `failed to parse credentials` `error processing credentials` `private key should be a pem` `didn't find section in config file` | AAM-CLD-04 | no |
| G6 | auth | `oauth2: cannot fetch token` `invalid_grant` `invalid_client` `unauthorized_client` `googleapi: error 401` `invalid jwt` `\b401 unauthori[sz]ed` | AAM-CLD-03 | no |
| G7 | quota | `billing` `accountdisabled` `account disabled` `quotaexceeded` `quota exceeded` `usersuspended` `project .* (closed|disabled)` | AAM-CLD-07 | no |
| G8 | bucket | `bucket does not exist` `bucket not found` `notfound: bucket` `the specified bucket does not exist` | AAM-CLD-06 | no |
| G9 | permission | `googleapi: error 403` `\b403 forbidden` `forbidden` `does not have storage\.` `permission denied` `accessdenied` `access denied` `insufficient permission` | AAM-CLD-05 | no |
| G10 | listing | `error listing` `couldn't list` `failed to list` | "" | no |

Table `smb`:

| # | Class | Patterns | Code | Retryable |
|---|---|---|---|---|
| S1 | disk_full | `there is not enough space on the disk` `not enough space` `disk full` `the disk is full` `no space left on device` | AAM-DST-11 | no |
| S2 | smb_host | `the network path was not found` `the network location cannot be reached` `the remote computer is not available` `no such host` `dial tcp` `connectex` `i/o timeout` `network is unreachable` `no route to host` `winerror 53` `winerror 1231` | AAM-NAS-01 | yes |
| S3 | smb_share | `the specified network name is no longer available` `the network name cannot be found` `an unexpected network error occurred` `the semaphore timeout period has expired` `the specified server cannot perform the requested operation` `connection reset` `winerror 64` `winerror 67` `winerror 59` `winerror 121` | AAM-NAS-07 | yes |
| S4 | smb_auth | `the user name or password is incorrect` `logon failure` `the specified network password is not correct` `account is disabled` `password has expired`; and `access is denied` **only on a line with `Object == ""`** (session level; a per-file access denied is not a login problem) | AAM-NAS-03 | no |
| S5 | listing | `error listing` `couldn't list` `failed to list` | "" | no |

Every exact phrase is UNVERIFIED until a golden contains it (s13 golden plan; SPK-08, SPK-12 for GCS texts).
`Retryable` must equal the 03 s6 Retry column of `Code` (test RCL-071 checks this against `core/faults`).

### s6.12 ParseCombined (pure)

1. Read lines; strip a trailing `\r`; strip a UTF-8 BOM on the first line; skip empty lines.
2. Each line must be: byte 0 in `= * + - !`, byte 1 a space, and at least one more byte. The rest is the path
   exactly (spaces kept; rclone `/` separators kept). Else return `ErrUnparsable` (whole file).
3. `Count[sym]++`. Empty file -> zero entries, no error.
Symbols `-` and `!` are UNVERIFIED (SPK-06, M0).

### s6.13 Version (I/O + pure)

`ParseVersion`: first line of stdout, trailing `\r`/spaces trimmed; must match `^rclone (v\d+\.\d+\.\d+\S*)$`.
`CheckVersion`: `Run(Request{Step:"version", Args: BuildVersion(), RunDir, Limit: StepLimitVersion})`.
- SpawnErr, Killed != "", or Exit != 0 -> `("", "AAM-TOOL-03")`.
- Parse fails -> `("", "AAM-TOOL-01")`.
- version != `RcloneVersion` (exact string equality, `v1.76.0`) -> `(version, "AAM-TOOL-01")`.
- else `(version, "")`. The runner stores it in `runs.rclone_version`.

### s6.14 ParseLsjsonRoot / ParseSizeJSON (pure)

`ParseLsjsonRoot`: JSON array of objects with `Name`; `MarkerPresent` = an entry with `Name == MarkerName`
(exact) and `IsDir == false`; `Others` = number of other entries. Non-array -> `ErrUnparsable`.
`ParseSizeJSON`: object with integer `count` and `bytes` (both required) -> SizeOut; else `ErrUnparsable`.
Exit-code rules (exit 3 = missing etc.) are the runner's (03 s13.2 rows 2-4, s18.5).

---

## s7 External commands and system calls

| Call | Where | Handling |
|---|---|---|
| `rclone.exe` (03 s13.2 rows 1-15) | `Tool.Run` | exit code reported as is; meaning decided by `Classify` (transfer) or the runner (other steps) |
| `winsys.NewKillOnCloseJob`, `Job.Assign`, `Job.Close` | `Tool.Run` | failure before start = SpawnErr `job`; assign failure = kill + SpawnErr `assign` |
| file create/append in run folder | `Tool.Run` | failure = SpawnErr `files` (runtime disk full is pre-checked by the runner, `MinFreeRuntimeBytes`) |
| `runlog.AppendCommand` | `Tool.Run` | failure = `CommandLogErr` + WARN; outcome unchanged |

Exit codes recorded by M0 (v1.76.0): 0 ok, 1 errors (locked file), 3 directory not found, 7 fatal (max-delete
backstop), 10 max-duration reached (SPK-23 UNVERIFIED). The full documented table is SPK-04.

---

## s8 Config keys and constants used

No config keys are read here (the runner passes `bwlimit` values and computed numbers). Constants: s3.1.
`StopGrace` is passed in by `app`; `HardKillGrace` is used by the runner to compute `HardDeadline`;
`StepLimitProbe`, `StepLimitMarker`, `StepLimitSize`, `StepLimitDryRun` are defined here and passed by the
runner as `Request.Limit`; `StepLimitCheck` (runner) likewise.
(R3 ER-12: `StepLimitCheck = max(remaining, StepLimitCheckMin = 10 min)` capped at `deadline_at + HardKillGrace`; owned by the runner, 07 s6.4.)

(R3 B, SeBackupPrivilege) rclone does NOT enable `SeBackupPrivilege` itself, and the M0 spike ran as an administrator, so reading
files with restrictive ACLs as `.\AamBackupSvc` is NOT proven. Contract: the service process calls
`winsys.EnablePrivilege("SeBackupPrivilege")` (spec 21, AdjustTokenPrivileges) once at startup, before the first `Tool.Run`;
the privilege is inherited by the child process token only if enabled in the parent. If the account lacks the right, the
call's error is logged WARN and the run continues (unreadable files then show as locked/denied). SPK-11 must pass as
`.\AamBackupSvc` (not as admin) before this is called verified.

---

## s9 Logging and events

The Tool logs through the logger given to `NewTool` (the runner passes a logger that already carries `run_id`,
`job`, `target`, `fy`, `phase`).

| Event | Level | When | Fields |
|---|---|---|---|
| `tool` (PROPOSED-ADD to 03 s11.3) | INFO | after every command | `step`, `exit`, `killed`, `spawn_stage`, `duration_ms` |
| `tool` | WARN | kill for stall / wall / deadline / stop | same + `reason` |
| `tool` | WARN | commands.jsonl append failed, output truncated | `step`, `error` |

No Event Log IDs and no notifications are raised by this package.

---

## s10 Failure behaviour

| Situation | Behaviour | Status / fault (decided by runner via Classify) |
|---|---|---|
| aam.exe crash / power loss mid-command | Job Object handle closes -> OS kills rclone; no commands line for that command | row found RUNNING at startup -> ABANDONED crash (03 s18.3) |
| clock jump forward/back | timers are monotonic, so limits stay correct; `StartedAt/EndedAt` show the jump; HardDeadline is converted to a duration once at start | none extra |
| runtime disk full | file open fails -> SpawnErr `files`; or log writes by rclone fail -> rclone errors | FAILED AAM-TOOL-03 (runner pre-checks `MinFreeRuntimeBytes`, AAM-SYS-05) |
| SMB flap mid-transfer | rclone retries; ends exit 1 with SMB phrases | row 11 FAILED AAM-NAS-01/07 + retry row |
| rclone hang (no progress) | stall detector after `StallLines` stats lines, or wall/deadline | FAILED AAM-TOOL-02, retry row |
| rclone hang in a non-stats step | wall limit | runner: measurement failure (AAM-DST-12 / AAM-DEL-02 etc.) |
| DB locked/busy | not used here | - |
| config invalid | not read here | - |
| secrets unreadable | not read here (env arrives from the cloud target) | - |
| log file never created | Summary empty, Stats nil | exit 0 -> row 8 FAILED unproven (fail closed) |
| garbage in log | NonJSON lines counted, ignored | exit code decides |

---

## s11 Security notes

- Secrets never go into argv (03 s11.2); `Redact` is defence in depth. `commands.jsonl` lists env **names** only.
- The child env drops every inherited `RCLONE_*` variable, so a planted `RCLONE_CONFIG` / `RCLONE_*` in the
  service environment cannot redirect the remote or add flags.
- `exe` is an absolute path (no PATH search); `cmd.Dir` = the run folder.
- Whether rclone reads a config file at all is SPK-08 (03 s13.3 "no config file read"); M0 showed
  "Config file not found - using defaults" for the spike account (s15 Q3).
- Goldens contain only synthetic data with scrubbed host, bucket, prefix and account names (s13.3).

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| guard rules, G3 numbers, allowance, mode choice | `core/guard`, `core/runner` |
| meaning of exit 3 for probe/size, marker JSON (03 s10.2) parsing | `core/runner` (+ `core/target` types) |
| writing `copied.txt`, `locked.txt`, `marker.json` | `core/runner` |
| retry rows, deferral, incidents, mail | `core/runner`, `notify` |
| daily check / audit verdicts over `diff.txt` | `core/verify` |
| target roots, remotes, env values, versions dir | `cloud`, `nas` |
| reading the clock directly | injected `now` |

---

## s13 Tests

### s13.1 Test table

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| RCL-001 | unit | row 1 | BuildVersion | `[version]` | M0 |
| RCL-002 | unit | row 2 gcs | k=gcs, root `aam_gcs:bkt/pfx`, runDir `C:\R` | exact slice per s6.2 incl. LOG path `C:\R\probe.rclone.jsonl` and NET | M0 |
| RCL-003 | unit | row 2 smb | root `\\nas\b\Data` | exact slice | M3 |
| RCL-004 | unit | row 3 gcs | root `aam_gcs:bkt/pfx` | `cat aam_gcs:bkt/pfx/.AAM_TARGET_MOUNTED` + LOG + NET | M0 |
| RCL-005 | unit | row 3 smb | root `\\nas\b\Data\` | `\\nas\b\Data\.AAM_TARGET_MOUNTED` (one backslash) | M3 |
| RCL-006 | unit | row 14 both kinds | | gcs incl. `--gcs-no-check-bucket` (PROPOSED), smb without | M2 |
| RCL-007 | unit | row 4 gcs fy | remote `.../FY26-27` | + CLOUDX at the end | M0 |
| RCL-008 | unit | row 4 smb | | ends with NASX = `--ignore-case-sync --checkers 4` (R3 A), no `--fast-list` | M3 |
| RCL-009 | unit | TREE whole_drive | WholeDrive=true | 6 extra `--exclude` pairs in 03 s9 order after the marker exclude | M0 |
| RCL-010 | unit | row 5 gcs | | contains `--dry-run --track-renames`, CLOUDX; no `--max-delete` | M0 |
| RCL-011 | unit | row 5 smb | | NASX | M3 |
| RCL-012 | unit | row 6 exact | N=520, D=21540s, bw "" | full exact slice | M0 |
| RCL-013 | unit | row 7 | COPY_ONLY gcs | `copy`; no `--max-delete`, no `--track-renames` | M0 |
| RCL-014 | unit | row 8 exact | versions `\\nas\b\Data\_versions\2026-11-27_0100_FY26-27` | exact slice | M3 |
| RCL-015 | unit | row 9 | COPY_ONLY smb | `copy`; no `--max-delete`, `--track-renames`, `--delete-after`; has `--backup-dir`, `--create-empty-src-dirs` | M3 |
| RCL-016 | unit | bwlimit | "" / `08:00,512k 18:00,off` | omitted / one element after the last row flag, before LOG | M0 |
| RCL-017 | unit | max-duration | 21540.9 s / 1 s / 999 ms | `21540s` / `1s` / ErrBadArgs | M0 |
| RCL-018 | unit | max-delete | 0 / -1 | `0` emitted / ErrBadArgs | M0 |
| RCL-019 | unit | row 10 | | `--one-way --size-only --combined C:\R\diff.txt` + groups + CLOUDX | M2 |
| RCL-020 | unit | row 11 | | `--files-from-raw C:\R\copied.txt` before `--combined` | M3 |
| RCL-021 | unit | rows 12/13 | oneWay false/true | `--one-way` absent / present right after the diff path | M6 |
| RCL-022 | unit | row 13 | smb | NASX | M6 |
| RCL-023 | unit | row 15 | folder "" / `Clients\ABC` | remote and dest joined per s6.2; `--ignore-existing` | M6 |
| RCL-024 | unit (property) | never-passed flags | every builder x kind x mode x whole_drive | none of the s6.2 never-passed flags; no `--config`; gcs transfer without `--track-renames`/`--backup-dir`; `copy` without `--track-renames`/`--max-delete` | M0 |
| RCL-025 | unit | validation | unknown kind, empty src, relative runDir, smb without BackupDir, gcs with BackupDir, bad Mode | ErrBadArgs each | M0 |
| RCL-026 | unit | LogPath | each 03 s11.1 step | `<runDir>\<step>.rclone.jsonl` | M0 |
| RCL-027 | unit | childEnv drop | parent `RCLONE_X=1`, `rclone_y=2`, `RCLONEX=3`, `=C:=C:\`, `PATH=p` | keeps `RCLONEX`, `=C:`, `PATH`; drops the two RCLONE_ (case-insensitive) | M0 |
| RCL-028 | unit | childEnv override | parent `PATH`, add `Path=q`, add `RCLONE_CONFIG_AAM_GCS_TYPE=...` | one `Path=q` at the end; additions in order | M0 |
| RCL-029 | unit | ParseLine full | line with all 03 s13.4 keys | every field set | M0 |
| RCL-030 | unit | ParseLine non-JSON | `panic: x`, `{bad` | NonJSON true, Msg kept | M0 |
| RCL-031 | unit | CRLF / BOM / empty | | stripped; empty skipped | M0 |
| RCL-032 | unit | stats types | floats, `transferring` array of 3, number 2 | ints truncated; Transferring 3 / 2 | M0 |
| RCL-033 | unit | unknown keys | extra fields | ignored | M0 |
| RCL-034 | unit | long line | 2 MiB line | truncated to MaxLogLineBytes, NonJSON | M0 |
| RCL-035 | unit | level case | `"level":"ERROR"` | `error` | M0 |
| RCL-036 | fuzz | FuzzParseLine | random bytes + seed corpus of goldens | never panics; valid JSON keeps level/msg | M0 |
| RCL-037 | unit | attempt marker | `Attempt 1/3 failed with 1 errors and: x`, `Attempt 2/3 succeeded`, `attempt 1/3 failed`, `Attempt x/3 failed` | match, match, no, no | M0 |
| RCL-038 | unit | final attempt | 0, 1, 2, 3 markers; error lines in every segment and after the last marker | 0/1: all errors; 2: errors between marker 1 and 2 only; 3: between 2 and 3 only; after-last excluded | M0 |
| RCL-039 | unit | error levels | warning, error, critical, marker at error level | warning no; error yes; critical yes; marker never | M0 |
| RCL-040 | unit | locked lines | each LockedTexts in upper case with object; same without object | locked; not locked (counts as non-locked) | M0 |
| RCL-041 | unit | copied lines | `Copied (new)`, `Copied (replaced existing)`, `Copied (server-side copy)`, notice `Copied (new)`, no object | handler gets the first two only | M0 |
| RCL-042 | unit | planned lines | 3 deletes (2 in `A/`, 1 at root), 2 moves, 4 copies with sizes; plus a retry segment | counts from final attempt only; Folders `A`=2, `.`=1; bytes summed | M0 |
| RCL-043 | unit | max-delete hit | text in a non-final segment at notice level | MaxDeleteHit true | M0 |
| RCL-044 | unit | error cap | 1500 final errors | 1000 kept, FinalErrorCount 1500 | M0 |
| RCL-045 | unit | locked dedupe | `A.xlsx`, `a.xlsx`, `B.pst` in final attempt; `C` only in attempt 1 | `[A.xlsx, B.pst]` | M0 |
| RCL-046 | unit | final stats | 3 stats lines / none | last one / nil | M0 |
| RCL-047 | unit | stall boundary | baseline + 29 unchanged / + 30 | false / true at the 30th | M0 |
| RCL-048 | unit | stall reset per field | change only bytes, checks, transfers, deletes, renames, listed (6 subtests) at line 15 | counter resets; no stall at line 30 | M0 |
| RCL-049 | unit | stall non-tuple | only speed, totalBytes, elapsedTime, errors change | stall at 30 | M0 |
| RCL-050 | unit | Classify row 1 | SpawnErr set, also Killed=stall | FAILED fault TOOL-03, Row "1" | M0 |
| RCL-051 | unit | row 2 | Killed=stop, MaxDeleteHit | ABANDONED stop, Row "2" | M0 |
| RCL-052 | unit | row 3 | Killed stall / wall / deadline (+ Exit 10) | FAILED TOOL-02 Retry true | M0 |
| RCL-053 | unit | row 4 | MaxDeleteHit, Exit 7, transport CLD-05 | BLOCKED backstop DEL-03 | M0 |
| RCL-054 | unit | row 5 | Exit 10 FirstUpload false / true | PARTIAL time_limit RUN-01 / PARTIAL first_upload, Fault "" | M0 |
| RCL-055 | unit | row 6 | Exit 1, 2 locked errors, !fatal; variants: one non-locked error; fatal true; Exit 0; Exit 7 | LOCKED_FILES; others fall through to later rows | M0 |
| RCL-056 | unit | row 7 | Exit 0, stats errors 0, no errs; transfers 0 bytes 0 / transfers 1 / renames 1 / bytes 1 | no_changes / "" / "" / "" | M0 |
| RCL-057 | unit | row 8 | Exit 0 with Stats nil / stats errors 1 / one final error | FAILED unproven TOOL-04 | M0 |
| RCL-058 | unit | row 9 | Exit 3, transport retryable | FAILED SRC-01 | M0 |
| RCL-059 | unit | row 10 | Exit 7 with each fatal code; with CLD-01 retryable; with none | that code; TOOL-04 (no retry); TOOL-04 | M0 |
| RCL-060a | unit | row 11a (R3 ER-04) | Exit 1 and Exit 6 each with each fatal code CLD-03..07, NAS-03, DST-11; Exit 1 with CLD-01 | FAILED that code, Retry false, Row "11a"; (CLD-01 stays row 11) | M0 |
| RCL-060 | unit | row 11 | Exit 1,2,4,5,6,8 each with retryable fault | FAILED that code Retry true | M0 |
| RCL-061 | unit | row 12 | Exit 4/5 without stats; Exit 1/6 with stats errors 2 and !fatal | PARTIAL errors RUN-02 | M0 |
| RCL-062 | unit | row 13 | Exit 2 no transport; Exit 8; Exit 1 stats nil; Exit 1 fatal; Exit 9; Exit 255 | FAILED TOOL-04 | M0 |
| RCL-063 | unit | precedence table | 12 pairs where two rows hold (s14) | earlier row wins | M0 |
| RCL-064 | component | goldens through Scanner + Classify | each golden of s13.3 with its expected Outcome | match | M0 (cloud M2, nas M3 files) |
| RCL-065 | unit | gcs phrases | one sample line per pattern of G1-G10 | Code/Retryable/Class per row | M0 |
| RCL-066 | unit | smb phrases | one sample per pattern of S1-S5 | per row | M3 |
| RCL-067 | unit | gcs order | token fetch + `no such host`; `x509` + `403`; `rateLimitExceeded` 403; `quotaExceeded` 403; `billing` 403; 404 bucket | CLD-01 dns; CLD-02; CLD-01; CLD-07; CLD-07; CLD-06 | M0 |
| RCL-068 | unit | exclusions | `File not in bucket`, `md5 differ`, `2 differences found`, `403 errors while checking`, locked line, `failed to open source object: Access is denied`, object `403 Smith.pdf` | no match | M0 |
| RCL-069 | unit | smb access denied | `Access is denied.` with object / without | none / NAS-03 | M3 |
| RCL-070 | unit | kind isolation | smb phrase under gcs, gcs phrase `googleapi: Error 403` under smb | none (smb table has no `403`) | M0 |
| RCL-071 | unit | retryable consistency | every row with Code != "" | Retryable == faults.Retryable(Code) | M0 |
| RCL-072 | unit | stderr lines | `Failed to create file system ... didn't find section in config file` only on stderr | CLD-04 | M0 |
| RCL-073 | unit | empty input | no lines | Fault{} | M0 |
| RCL-074 | unit | combined ok | `= a`, `* b c.txt`, `+ d`, `- e`, `! f`, CRLF, BOM | 5 entries, path `b c.txt`, counts | M0 |
| RCL-075 | unit | combined bad | `x a`, `*a`, `* `, `**b` | ErrUnparsable | M0 |
| RCL-076 | unit | combined empty | empty file / only blank lines | 0 entries, nil | M0 |
| RCL-077 | unit | ParseVersion | `rclone v1.76.0\r\n- os/...`, `rclone v1.76.0-beta`, `rclone  v1.76.0`, `` | v1.76.0 ok; v1.76.0-beta ok; not ok; not ok | M0 |
| RCL-078 | component | CheckVersion | fakerclone stdout v1.76.0 / v1.76.1 / exit 1 / missing exe | "" / TOOL-01 / TOOL-03 / TOOL-03 | M0 |
| RCL-079 | unit | ParseLsjsonRoot | `[]`, marker only, marker + 1, dir named like marker, `{}` | (false,0), (true,0), (true,1), (false,1), ErrUnparsable | M0 |
| RCL-080 | unit | ParseSizeJSON | `{"count":3,"bytes":10,"sizeless":0}`, `{"count":3}`, `x` | ok / Err / Err | M0 |
| RCL-081 | component | Run success | fakerclone exit 0, stdout text, log golden | Exit 0; Stats; stdout file; commands line with argv, env names, exit 0, limit_s, duration_ms | M0 |
| RCL-082 | component | spawn error | exe path missing | SpawnErr, stage start, Exit -1, commands `spawn_error` set | M0 |
| RCL-083 | component | wall | `hang`, Limit 2 s | Killed wall; process gone; Exit -1 | M0 |
| RCL-084 | component | hard deadline | hang, HardDeadline now+2 s | Killed deadline | M0 |
| RCL-085 | component | deadline passed | HardDeadline = now-1 s | no fakerclone call logged; Killed deadline; commands line written | M0 |
| RCL-086 | component | stall kill | stats every 10 ms, bytes_step 0, count 100, StallWatch | Killed stall after the 31st stats line (baseline + 30) | M0 |
| RCL-087 | component | no stall when progressing | bytes_step 1 | no kill, Exit 0 | M0 |
| RCL-110 | component | no-output trip (R3 D) | fakerclone writes one line then hangs, `NoOutputLimit` 100 ms, StallWatch true | `Killed=stall`, reason `no_output`, within 2 polls | M0 |
| RCL-111 | component | no-output off / growing log (R3 D) | NoOutputLimit 0 with hang; NoOutputLimit 100 ms with a line every 20 ms | no kill; no kill | M0 |
| RCL-088 | component | stall watch off | same as RCL-086 with StallWatch false, count 40 | no kill | M0 |
| RCL-089 | component | stop kills after grace | hang, cancel ctx, stopGrace 1 s (package-internal field) | Killed stop after >= 1 s | M0 |
| RCL-090 | component | stop natural exit | sleep 300 ms then exit 0, cancel at 100 ms, grace 1 s | Killed "", Exit 0 | M0 |
| RCL-091 | component | stdout cap | 65 MiB stdout (OutputCap overridable in test to 1 MiB) | file = cap, StdoutTruncated, exit 0 (no deadlock) | M0 |
| RCL-092 | component | append offsets | two runs of `marker_read` in one RunDir with different logs | second Result sees only its own lines and stdout | M0 |
| RCL-093 | component | env reaches child | parent `RCLONE_LEAK=1`, Env `RCLONE_CONFIG_AAM_GCS_TYPE=...` | fakerclone call log names contain the addition, not RCLONE_LEAK | M0 |
| RCL-094 | component | redaction | Args contain the Redact value | commands.jsonl shows `<redacted>` | M0 |
| RCL-095 | component | Progress callback | 5 stats lines | 5 calls with matching values | M0 |
| RCL-096 | component | Copied callback | golden with 3 copied lines | 3 calls | M0 |
| RCL-097 | unit | bad request | empty Step, `foo` Step, relative RunDir, no Args | ErrBadRequest; nothing spawned | M0 |
| RCL-098 | component | no log file | fakerclone writes no log | Stats nil, Summary empty, no error | M0 |
| RCL-099 | component | partial last line | log ends without newline | last line parsed | M0 |
| RCL-100 | unit | golden manifest | MANIFEST.json | every entry `rclone_version` == RcloneVersion; every listed file exists; no file unlisted | M0 |
| INT-RCL-001 | integration (VM) | Job Object kill on parent death | helper process starts Tool with fakerclone hang, helper killed | fakerclone process gone within 5 s | M0 |
| INT-RCL-002 | integration (box/VM) | real rclone max-delete | local sync, 5 deletes, `--max-delete 1` | Exit 7, MaxDeleteHit, Classify BLOCKED DEL-03 | M0 |
| INT-RCL-003 | integration | locked file 32 and 33 | FileShare.None; LockFileEx byte range | LOCKED_FILES both (SPK-02) | M0 |
| INT-RCL-004 | integration | missing source | | Exit 3, FAILED SRC-01 | M0 |
| INT-RCL-005 | integration | max-duration | `--max-duration 5s --bwlimit 1M` 200 MiB | Exit 10, final stats present (SPK-23) | M0 |
| INT-RCL-006 | integration | stats while stalled | Tool with hand-built args `--stats 1s --bwlimit 1` | stats lines keep coming; detector stalls at 30 (SPK-24) | M0 |
| INT-RCL-007 | integration | stats at kill | kill mid-transfer | record whether a final stats line exists (SPK-05) | M0 |
| INT-RCL-008 | integration | combined `-` and `!` | two-way check with dest-only + unreadable file | ParseCombined gets `-` and `!` (SPK-06) | M0 |
| INT-RCL-009 | integration | version real | real exe | `v1.76.0`, fault "" | M0 |
| INT-RCL-010 | integration | dry-run lines | local delete/rename/copy, `--track-renames` | Plan counts == stats deletes/renames where filled (SPK-09) | M0 |
| INT-RCL-011 | integration | track-renames + backup-dir + delete-after local | | renames not counted by `--max-delete` (SPK-10) | M0 |

### s13.2 Fakerclone use

Component tests build fakerclone once per `TestMain` (`testsupport/fakerclone`), point `Tool.exe` at it and
use 03 s16 rules (`exit`, `stdout`, `log`, `stats`, `hang`, `sleep_ms`, `golden`). On Linux the Job Object is
the `winsys` fake (kill = process kill), so component tests run on both OSes; INT-RCL-001 proves the real one.

### s13.3 Golden logs plan (`testdata/rclone/v1.76.0/`)

Recorded with `tools/record-goldens.ps1` **on the trial box**, in a scratch folder `C:\aam-v2-goldens\` that
the script creates and deletes (synthetic files only: generated text and `fsutil file createnew` files; never client data). NAS-side goldens use the
default admin share `\\localhost\C$\aam-v2-goldens\dst` (no new share, no shutdown, no WoL). GCS goldens use
the test bucket under prefix `aam-v2-test/goldens/` (00 s5.6). After recording the script scrubs: host name ->
`HOST`, bucket -> `BUCKET`, prefix -> `PREFIX`, `client_email` -> `SA@PROJECT`, the scratch path -> `C:\G`,
and writes `MANIFEST.json` (PROPOSED-ADD file: one object per golden: `file`, `rclone_version`, `recorded_at`,
`command`, `exit`, `synthetic` bool, `spike`). A golden that cannot be recorded (TLS interception, quota) is
hand-written from the documented message, marked `synthetic: true`, and replaced when a real one is seen.
Re-recording needs Opus approval (00 s5.3).

| File | Must contain | How | Expected Outcome / use | M |
|---|---|---|---|---|
| `version.stdout` | `rclone v1.76.0` first line | `rclone version` | RCL-078 | M0 |
| `probe_marker.stdout`, `probe_marker.rclone.jsonl` | lsjson array with marker + 1 dir | local root | RootListing(true,1) | M0 |
| `probe_missing.rclone.jsonl` (+ exit 3) | "directory not found" | lsjson on missing local folder | runner: root missing (SPK-25) | M0 |
| `probe_unc_missing.rclone.jsonl` | missing folder on `\\localhost\C$` | lsjson | exit 3 (SPK-25) | M3 |
| `probe_gcs_missing_prefix.*` | lsjson of an absent prefix | GCS test prefix | exit 0 `[]` or 3 (SPK-07) | M0 |
| `marker_read_ok.stdout` | marker JSON | cat | runner parse | M0 |
| `marker_read_missing.rclone.jsonl` | exit 3 or "object not found" | cat missing | missing | M0 |
| `size_ok.stdout` | `{"count":..,"bytes":..}` | size --json | ParseSizeJSON | M0 |
| `size_gcs_missing_prefix.*` | | GCS | SPK-07 | M0 |
| `dryrun_mixed.rclone.jsonl` | Skipped delete/move/copy lines + final stats | local, `--track-renames` | Plan counts (SPK-09) | M0 |
| `dryrun_backupdir.rclone.jsonl` | same with `--backup-dir` | local | SPK-09 variant | M0 |
| `transfer_ok.rclone.jsonl` | Copied (new) + replaced lines, stats | local sync | SUCCESS "" | M0 |
| `transfer_nochange.rclone.jsonl` | "There was nothing to transfer" | identical trees | SUCCESS no_changes | M0 |
| `transfer_locked32.rclone.jsonl` | "being used by another process", exit 1 | FileShare.None | LOCKED_FILES | M0 |
| `transfer_locked33.rclone.jsonl` | lock-region text | LockFileEx | LOCKED_FILES (SPK-02) | M0 |
| `transfer_maxdelete.rclone.jsonl` | `--max-delete threshold reached`, exit 7 | 5 deletes, limit 1 | BLOCKED DEL-03 | M0 |
| `transfer_nosrc.rclone.jsonl` | "directory not found", exit 3 | missing source | FAILED SRC-01 | M0 |
| `transfer_maxduration.rclone.jsonl` | exit 10 + final stats | `--max-duration 5s --bwlimit 1M` | PARTIAL time_limit (SPK-23) | M0 |
| `transfer_stall.rclone.jsonl` | 35 stats lines without progress | `--stats 1s --bwlimit 1` (hand-built args) | detector stalls (SPK-24) | M0 |
| `transfer_killed.rclone.jsonl` | log at kill | kill mid-copy | SPK-05 evidence | M0 |
| `transfer_retry_ok.rclone.jsonl` | `Attempt 1/3 failed`, `Attempt 2/3 succeeded` | file locked for 40 s then released | final-attempt logic, SUCCESS | M0 |
| `transfer_unc_badhost.rclone.jsonl` | "The network path was not found" | dest `\\aam-nonexistent-host\x` | FAILED NAS-01 retry | M3 |
| `transfer_disk_full.rclone.jsonl` | "There is not enough space on the disk" | synthetic unless a small VHD is approved | S1 DST-11, row 11a (R3 ER-04) | M3 |
| `transfer_gcs_bucket404.rclone.jsonl` | bucket-not-found text | non-existent bucket name with the test key | FAILED CLD-06 | M2 |
| `transfer_gcs_badkey.rclone.jsonl` | key parse error | corrupted copy of the test key in env | CLD-04 | M2 |
| `transfer_gcs_403.rclone.jsonl` | 403 permission text | test key with read-only role (owner provides) or synthetic | CLD-05 | M2 |
| `transfer_gcs_tls.rclone.jsonl` | x509 text | synthetic | CLD-02 retry | M2 |
| `transfer_gcs_dns.rclone.jsonl` | `no such host` | synthetic (or hosts-file block on a VM) | CLD-01 retry | M2 |
| `check_oneway.combined`, `check_oneway.rclone.jsonl` | `=`, `*`, `+` | M0 spike step 7 setup | ParseCombined | M0 |
| `check_twoway.combined` | `-` and `!` | SPK-06 | ParseCombined | M0 |
| `check_filesfrom.rclone.jsonl` | `--files-from-raw` run | local | verify spec input | M3 |

---

## s14 Mutation-check targets

1. Stall: `unchanged >= limit` mutated to `>`; tuple missing any one of the 6 fields; non-tuple field added.
2. Classify row order: swap rows 3/4, 4/5, 5/6, 6/7, 9/10, 10/11, 11/12 (RCL-063 pairs: stall+maxdelete,
   maxdelete+exit10, exit10+locked, locked+exit0, exit3+retryable, exit7+retryable, exit1 retryable+errors).
3. Row 6 `allLocked` mutated to "any locked"; `!fatal` removed; exit set {0,7,10} changed.
4. Row 7 `Stats.Errors == 0` removed; `no_changes` sum missing renames or bytes.
5. Row 10 and row 11a fatal sets lose or gain a member.
6. Row 12 `Errors > 0` mutated to `>= 0`.
7. Final-attempt boundary (`markers >= 2`), inclusion of the last marker, exclusion of lines after it.
8. Locked match case-insensitivity; `Object != ""` condition.
9. Transport row order (G1..G9, S1..S4); `Object == ""` condition on S4; exclusion rules.
10. childEnv `ToUpper` comparison; prefix `RCLONE_` (with underscore).
11. Output cap boundary (== cap kept, cap+1 truncated).
12. Version: exact equality (a prefix match `v1.76` must fail RCL-078).
13. Combined: symbol set membership; byte-1 space check.
14. max-duration floor vs round.

---

## s15 UNVERIFIED items and open questions

| Item | Spike |
|---|---|
| exit code table, labels of 3 / 7 | SPK-04 |
| lock-region (Win32 33) text | SPK-02 |
| final stats line at kill | SPK-05 |
| `-` / `!` combined symbols | SPK-06 |
| dry-run line texts; stats deletes/renames filled in dry-run | SPK-09 |
| track-renames moves vs `--max-delete` | SPK-10 |
| exit 10 + final stats with `--cutoff-mode SOFT` | SPK-23 |
| stats lines while stalled | SPK-24 |
| every transport phrase of s6.11 that no golden contains yet | goldens + SPK-08, SPK-12 |
| no config file read by rclone with named-remote env | SPK-08 |

Open questions (R3: Q1 closed, others OWNER-CONFIRM/M0). **Q1 resolved by ER-05 (flag added to row 14); classifier row 11a added by ER-04 (fatal fault on exit 1/6 = FAILED).**
- Q1: 03 s13.2 row 14 (`copyto` marker write) has no `--gcs-no-check-bucket`. With `roles/storage.objectAdmin`
  (no `storage.buckets.get`) the first upload may try to check/create the bucket and fail (SPK-12). This spec
  adds the flag for gcs as PROPOSED-ADD; alternative: put `RCLONE_CONFIG_AAM_GCS_NO_CHECK_BUCKET=true` in the
  03 s13.3 env so every command has it.
- Q2: `StopGrace` cannot ask rclone to stop (no console in a service). It only lets a nearly finished command end
  by itself. Accept, or drop the wait.
- Q3: should the Tool also pass `--config` pointing to an empty in-memory config (e.g. `--config ""`)? 03 forbids
  `--config` with a file path; an empty value is not a path. Decide after SPK-08.
- Q4: the Job Object is assigned just after `Start` (rclone runs unassigned for microseconds; rclone starts no
  children at that time). Acceptable; a suspended-start alternative needs raw CreateProcess.
