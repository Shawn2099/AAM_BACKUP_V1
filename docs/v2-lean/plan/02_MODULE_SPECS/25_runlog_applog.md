# 25 internal/runlog + internal/applog - per-run folders, commands.jsonl, the one retention function, app logs

## s1 Purpose and scope

`runlog` creates and opens the per-run folder (03 s11.1, frozen layout), appends `commands.jsonl` lines with
secret redaction (03 s11.2), and provides `PurgeOlderThan`, the single retention function used for `run_logs\`
and `logs\` (architecture D8). `applog` is the only package that sets up `log/slog` handlers: the daily JSON app
log `logs\aam-YYYY-MM-DD.jsonl`, the separate watchdog log `logs\watchdog-YYYY-MM-DD.jsonl` (03 s11.3), and the
tee into a run's `run.jsonl`.

Implements: architecture D8, s11; ported from v1 `run_artefacts` + `purge_older_than`. Prefix: LOG-001..099 (applog),
LOG-101..199 (runlog).

## s2 Files

| File | Responsibility |
|---|---|
| `internal/runlog/rundir.go` | `Create`, `Open`, `Dir` methods, folder naming |
| `internal/runlog/commands.go` | `AppendCommand` with redaction |
| `internal/runlog/purge.go` | `PurgeOlderThan` |
| `internal/runlog/*_test.go` | LOG-1xx |
| `internal/applog/applog.go` | `Open`, daily file handler, `WithRunFile`, field/event constants, redaction |
| `internal/applog/applog_test.go` | LOG-0xx |

## s3 Public API

### runlog
```go
type Dir struct{ Path string }
func Create(runLogsDir string, startedAt time.Time, job, target, fy string, id int64) (Dir, error)
func Open(path string) (Dir, error)                       // must exist and be a directory
func Name(startedAt time.Time, job, target, fy string, id int64) (day, leaf string) // pure
func (d Dir) File(name string) string                     // d.Path\name; name must be one of the frozen names or a step file (below), else panic in tests / error
func (d Dir) StepLog(step string) string                  // <step>.rclone.jsonl
func (d Dir) Stdout(step string) string                   // <step>.stdout
func (d Dir) Stderr(step string) string                   // <step>.stderr
type Command struct {
    Time time.Time; Step string; Argv []string; Env []string   // Env "NAME=value" or "NAME"; only names are written
    Exit int; SpawnError string; Killed string; LimitS int64; DurationMS int64
}
func AppendCommand(d Dir, c Command, secrets []string) error
func PurgeOlderThan(dir string, age time.Duration, now time.Time) (removed []string, err error)
var ErrBadStep = errors.New("runlog: unknown step name")
```
Step names accepted (03 s11.1, frozen): `version`, `probe`, `marker_read`, `marker_write`, `size`, `dryrun`,
`transfer`, `check`, `audit`. Fixed file names: `run.jsonl`, `commands.jsonl`, `diff.txt`, `copied.txt`, `locked.txt`, `marker.json`.

Called by: runner (Create when the row becomes RUNNING, then `store.MarkRunning` with `RunDir`; Open in later
phases and retries), rclone exec (`StepLog`, `Stdout`, `Stderr`, `AppendCommand`), audit (Create/Open), maint (`PurgeOlderThan` for `run_logs` and
`logs`), support (reads folders), web (shows files of `runs.run_dir`).

### applog
```go
type Options struct { Prefix string /* "aam" | "watchdog" */; Console io.Writer /* nil = none; CLI foreground passes os.Stderr */; Now func() time.Time }
func Open(logsDir string, o Options) (*slog.Logger, io.Closer, error)
func WithRunFile(base *slog.Logger, path string) (*slog.Logger, io.Closer, error)   // tee: records go to base AND to path (run.jsonl)
func Discard() *slog.Logger                               // tests and early startup
// attribute keys (03 s11.3)
const ( KeyEvent = "event"; KeyRunID = "run_id"; KeyJob = "job"; KeyTarget = "target"; KeyFY = "fy"; KeyPhase = "phase"; KeyCode = "code" )
// event names (03 s11.3; not frozen but defined only here)
const ( EvServiceStart = "service_start"; EvServiceStop = "service_stop"; EvStartupStep = "startup_step"; EvTick = "tick";
        EvEnqueue = "enqueue"; EvMissed = "missed"; EvSuperseded = "superseded"; EvRunStart = "run_start"; EvPhase = "phase";
        EvRunEnd = "run_end"; EvGuard = "guard"; EvDecision = "decision"; EvIncident = "incident"; EvMail = "mail";
        EvHealthcheck = "healthcheck"; EvEventlog = "eventlog"; EvWatchdog = "watchdog"; EvConfigSaved = "config_saved";
        EvMigration = "migration"; EvDBRestore = "db_restore"; EvClock = "clock"; EvNASWake = "nas_wake";
        EvNASConnect = "nas_connect"; EvNASShutdown = "nas_shutdown"; EvRetention = "retention"; EvPanic = "panic" )
```
Called by: app (service logger, prefix aam), cli (prefix aam, Console stderr for foreground verbs), watchdog
(prefix watchdog), runner (`WithRunFile` per pass row: `run.jsonl`). Every other package only receives a
`*slog.Logger` and calls `logger.Info(msg, applog.KeyEvent, applog.EvX, ...)`.

Required from other modules: `buildinfo.IST()`, `buildinfo.TS()` (28). Nothing else (runlog and applog do not import each other).

## s4 Data owned
- `Root\run_logs\<YYYY-MM-DD>\<leaf>\` folders and `commands.jsonl` (03 s11.1-s11.2). Other files in the folder are written by their owners (03 s11.1 table).
- `Root\logs\aam-YYYY-MM-DD.jsonl`, `Root\logs\watchdog-YYYY-MM-DD.jsonl` (03 s10.1, s11.3).

## s5 States and transitions
applog file handler: `open(day D)` -> record of a later IST day -> close D, open D' (rotation) -> write error -> `degraded` (records dropped, counter incremented, retry open at the next record after 60 s; PROPOSED-ADD constant `LogReopenAfter` = 60 s). runlog: stateless.

## s6 Algorithms

### s6.1 Name / Create (runlog; Name pure)
1. `t := startedAt.In(IST)`; day = `t.Format("2006-01-02")`; hhmm = `t.Format("1504")`.
2. leaf: target != "" -> `<hhmm>_<job>_<target>` + (`_<fy>` if fy != "") + `_<id>`; target == "" -> `<hhmm>_<job>_<id>`.
3. job, target, fy are validated: job in 03 s1 job names, target in {cloud, nas, ""}, fy "" or matches `^FY[0-9]{2}-[0-9]{2}$`; id > 0. Else error (no path built from unchecked input).
4. Create: `os.MkdirAll(runLogsDir\day\leaf)`. Already exists -> return it (idempotent; ids are unique, so only a retry of Create for the same row hits this). Return `Dir{Path}` (absolute).

### s6.2 AppendCommand (I/O)
1. Redact argv: for each element e: if e equals any non-empty secret, or contains any secret of length >= 8 (PROPOSED-ADD constant `RedactMinLen` = 8; 03 s11.2 requires only "equal"), replace e with `<redacted>`.
2. Env: keep only the part before the first `=` of each entry.
3. Line = JSON object with keys in this order: `time` (`buildinfo.TS`), `step`, `argv`, `env`, `exit`, `spawn_error`, `killed`, `limit_s`, `duration_ms` (03 s11.2), plus `\n`.
4. Open `commands.jsonl` with O_APPEND|O_CREATE|O_WRONLY, one `Write` of the whole line, Close. A package mutex serialises appends within the process.
5. Errors returned to the caller (rclone exec logs WARN and continues; the command result is still used).

### s6.3 PurgeOlderThan (I/O; the one retention function)
1. `today := IST date of now`; `limitDays := int(age / 24h)` (age must be a whole number of days >= 1, else error).
2. `root, err := os.OpenRoot(dir)` (Go 1.25; blocks escaping the folder). Missing dir -> nothing removed, nil error.
3. For each entry name of the top level of `dir`:
   - date = name if it matches `^\d{4}-\d{2}-\d{2}$` and is a directory (run_logs day folders); or the date inside `^(aam|watchdog)-(\d{4}-\d{2}-\d{2})\.jsonl$` for regular files (logs). Any other name is left alone (never delete unknown files).
   - Remove when `date.AddDate(0,0,limitDays) < today` (so with 90 days: the day 90 days ago is kept, 91 days ago is removed). Directories via `root.RemoveAll(name)`, files via `root.Remove(name)`.
   - Never remove today's app log file even if the clock is wrong backwards (the rule above cannot select it).
4. Return removed names; the first error is returned after trying all entries.

### s6.4 applog handler (I/O)
1. `slog.NewJSONHandler(fileWriter, &slog.HandlerOptions{Level: slog.LevelInfo, ReplaceAttr: r})` wrapped by a handler that picks the file by the record's IST date.
2. ReplaceAttr: time -> RFC 3339 IST with milliseconds (`2026-11-27T18:00:00.123+05:30`); level -> `DEBUG|INFO|WARN|ERROR`; attributes whose key (lower-case) is one of `password`, `smtp_password`, `nas_password`, `gcs_key_json`, `session_key`, `secret`, `admin_hash`, `viewer_hash` -> value `<redacted>` (defence in depth).
3. File: `logsDir\<prefix>-<IST date>.jsonl`, O_APPEND|O_CREATE; each record one `Write` under a mutex. Rotation when the record's IST date differs from the open file's date.
4. Write/open error: drop the record, increment a dropped counter, try to reopen at most once per `LogReopenAfter`; when the file reopens, the first record written is a WARN `startup_step` "N log records were dropped". Logging never blocks a caller and never panics.
5. Console (CLI): records also written to `Console` in the same JSON format.
6. `WithRunFile`: a handler that forwards to base and also writes to `path` (same JSON, no rotation); Close closes only the run file.
7. Level is fixed INFO (no config key). DEBUG records are discarded.

## s7 External commands and system calls
File system only (MkdirAll, OpenFile append, os.Root Remove/RemoveAll, ReadDir).

| Call | Error handling |
|---|---|
| MkdirAll in Create | returned; runner treats as runtime-disk failure (FAILED before transfer, spec 07) |
| append commands.jsonl | returned; caller logs WARN |
| purge remove | collected; first error returned; maint logs WARN `retention` |
| log file write | s6.4 step 4 |

## s8 Config keys and constants used
No config keys. Constants: `RetentionDays` (passed by maint as `age`); PROPOSED-ADD `RedactMinLen` (8), `LogReopenAfter` (60 s).

## s9 Logging and events
runlog logs nothing. applog emits only the dropped-records WARN. Event names are the constants above.

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| Crash / power loss | last JSON line may be truncated; readers skip an unparsable last line |
| Clock jump forward | new day file; purge may remove earlier than 90 real days (bounded by the date in the name) |
| Clock jump back | records written to the older day's file (append); purge keeps more |
| Runtime disk full | Create fails (run does not start); log records dropped with counter |
| SMB flap, rclone hang, DB busy, config invalid, secrets | n/a |

## s11 Security notes
- Secrets never placed in argv by design; redaction is defence in depth. Env values never written.
- Folder names are built only from validated job/target/fy/id (no user path text).
- Purge uses `os.Root` so a crafted name cannot escape `dir`.

## s12 Must NOT be in this module
Writing step logs, stdout/stderr capture and the 64 MiB cap (rclone exec); `copied.txt`/`locked.txt`/`marker.json` content (runner); deciding retention age (maint); log shipping.

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| LOG-001 | component | record written to daily file | Info with event | `aam-<date>.jsonl` line with time/level/msg/event | M0 |
| LOG-002 | component | rotation at IST midnight | fake Now 23:59:59 then 00:00:00 | two files | M0 |
| LOG-003 | unit | time format IST ms | UTC input | `+05:30`, 3 decimals | M0 |
| LOG-004 | component | redaction of secret keys | attr `smtp_password` | `<redacted>` | M0 |
| LOG-005 | component | watchdog prefix | Prefix watchdog | `watchdog-<date>.jsonl` | M1 |
| LOG-006 | component | write failure drops and recovers | read-only dir then writable | no panic; later WARN with dropped count | M0 |
| LOG-007 | component | WithRunFile tee | | same record in app log and run.jsonl | M0 |
| LOG-008 | component | DEBUG discarded | | no line | M0 |
| LOG-009 | component | concurrent writers | 10 goroutines x 100 | 1000 valid lines | M0 |
| LOG-101 | unit | Name with fy | 2026-11-27 18:05 IST, backup, cloud, FY26-27, 42 | day `2026-11-27`, leaf `1805_backup_cloud_FY26-27_42` | M0 |
| LOG-102 | unit | Name whole_drive and non-target | fy ""; job maintenance target "" | `1805_backup_nas_42`; `0600_maintenance_7` | M0 |
| LOG-103 | unit | Name uses IST for a UTC time | 2026-11-27T20:00Z | day 2026-11-28, `0130` | M0 |
| LOG-104 | unit | invalid inputs | job `x`, target `c`, fy `FY26`, id 0, fy `..` | errors | M0 |
| LOG-105 | component | Create idempotent | twice | same path, no error | M0 |
| LOG-106 | component | AppendCommand line format | Command | exact key order and values; env names only | M0 |
| LOG-107 | unit | redaction equal and contains | secret `abcdefgh12`; argv `x=abcdefgh12`; short secret `ab` inside `abc` | `<redacted>`, `<redacted>`, `abc` kept | M0 |
| LOG-108 | component | PurgeOlderThan boundary | days today-89, -90, -91 | -91 removed only | M1 |
| LOG-109 | component | purge logs dir | `aam-`, `watchdog-` files, `other.txt` | dated removed, other kept | M1 |
| LOG-110 | component | purge missing dir | | nil error | M1 |
| LOG-111 | component | purge age not whole days | 36 h | error | M1 |
| LOG-112 | unit | Dir.File unknown name / step | `x.txt`, step `foo` | error | M0 |

## s14 Mutation-check targets
Purge `<` vs `<=` (LOG-108); IST vs UTC in Name (LOG-103); redaction min length `>= 8` (LOG-107); rotation date compare (LOG-002).

## s15 UNVERIFIED items and open questions
- `os.Root.RemoveAll` exists in Go 1.25 (stated in Go 1.25 release notes; LOG-108 proves on the pinned toolchain; fallback `os.RemoveAll` after a `filepath.IsLocal` check).
- PROPOSED-ADD constants `RedactMinLen`, `LogReopenAfter`.
