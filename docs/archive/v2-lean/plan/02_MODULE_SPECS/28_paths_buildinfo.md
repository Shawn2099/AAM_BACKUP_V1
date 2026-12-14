# 28 internal/paths + internal/buildinfo + the layer-import checker (PTH-005)

## s1 Purpose and scope

`paths` turns the path registry of 03 s10.1 into functions of one `Root` and one `Bin`, resolves them on Windows
(`%ProgramData%\AAM`, directory of the running exe) and, only in test builds, from `AAM_HOME`. `buildinfo` holds
`Version`, `Commit`, `BuildDate` (set by `-ldflags -X`), embeds `time/tzdata`, and owns the `Zone` constant with the
shared IST helpers. This spec also owns the package-rule tests (PTH-005..008) that encode 01 s2 (layers) and 01 s3
(one wrapper per library) as data and fail on a forbidden import.

Prefix PTH-001..; INT-PTH-001...

## s2 Files

| File | Responsibility |
|---|---|
| `internal/buildinfo/buildinfo.go` | `Version`, `Commit`, `BuildDate`, `Zone`, `IST()`, `TS()`, `ParseTS()`, `String()` (L0) |
| `internal/buildinfo/tz.go` | `import _ "time/tzdata"` (L0) |
| `internal/paths/paths.go` | `Paths` type and every 03 s10.1 path as a method (L1, pure methods) |
| `internal/paths/root_windows.go` | `Resolve()` on Windows: ProgramData + exe dir |
| `internal/paths/root_other.go` | `Resolve()` on non-Windows: `AAM_HOME` (tests only) |
| `internal/paths/seams_testseams.go` | `//go:build testseams`: `AAM_HOME` override on Windows; `AAM_TOOL_RCLONE` override |
| `internal/paths/paths_test.go` | PTH-001..004, 010.. |
| `internal/paths/imports_test.go` | PTH-005..008 (layer and wrapper rules) |

## s3 Public API

### buildinfo
```go
var Version = "0.0.0-dev"   // -ldflags "-X aam/internal/buildinfo.Version=2.0.0"
var Commit = "unknown"      // -X aam/internal/buildinfo.Commit=<git sha, 12 chars>
var BuildDate = ""          // -X aam/internal/buildinfo.BuildDate=<RFC 3339 UTC>
const Zone = "Asia/Kolkata" // 03 s9
func IST() *time.Location                  // loaded once (sync.Once) with time.LoadLocation(Zone); panics at first call if it fails (cannot happen with embedded tzdata; PTH-012 proves)
func TS(t time.Time) string                // t.In(IST()).Truncate(time.Second).Format(time.RFC3339) -> "2026-11-27T18:00:00+05:30"
func ParseTS(s string) (time.Time, error)  // time.Parse(time.RFC3339, s); returned In(IST())
func String() string                       // "aam 2.0.0 (commit abc123def456, built 2026-11-27T12:00:00Z)"
```
Called by: every package that writes or reads 03 s1 timestamps (store, runlog, applog, notify, report, web, cli,
watchdog, config Save), fy/schedule (IST location), cli `version`, runner (`runs.app_version`), heartbeat, marker writer.
`buildinfo` is L0: no `os`, no `time.Now()`.

### paths
```go
type Paths struct { Root, Bin string }     // absolute, no trailing separator
func New(root, bin string) Paths           // tests and setup; no I/O
func Resolve() (Paths, error)              // OS-specific, see s6.1
var ErrNoProgramData = errors.New("paths: %ProgramData% is not set or not absolute")
var ErrNoHome = errors.New("paths: AAM_HOME is not set (non-Windows builds need it)")

// Bin (03 s10.1)
func (p Paths) AamExe() string            // Bin\aam.exe
func (p Paths) RcloneExe() string         // Bin\rclone.exe; testseams: AAM_TOOL_RCLONE when set
func (p Paths) AamExePrev() string        // Bin\aam.exe.prev
func (p Paths) RcloneExePrev() string     // Bin\rclone.exe.prev
func (p Paths) Licenses() string          // Bin\THIRD_PARTY_LICENSES.txt
// Root
func (p Paths) Config() string            // Root\config.toml
func (p Paths) ConfigBak() string         // Root\config.toml.bak
func (p Paths) ConfigTmp() string         // Root\config.toml.tmp
func (p Paths) Secrets() string           // Root\secrets.dpapi
func (p Paths) DB() string                // Root\aam.db
func (p Paths) DBBackup(day time.Time) string     // Root\aam.db.bak-YYYY-MM-DD (IST date)
func (p Paths) PreMigration(n int) string         // Root\aam.pre-NNN.db (3 digits)
func (p Paths) DBCorrupt(at time.Time) string     // Root\aam.db.corrupt-YYYYMMDD-HHmmss (IST)
func (p Paths) RunDir() string            // Root\run
func (p Paths) Lock() string              // Root\run\backup.lock
func (p Paths) Heartbeat() string         // Root\run\heartbeat
func (p Paths) MaintenanceFlag() string   // Root\run\maintenance.flag
func (p Paths) WatchdogState() string     // Root\run\watchdog_state.json
func (p Paths) LogsDir() string           // Root\logs
func (p Paths) AppLog(day time.Time) string       // Root\logs\aam-YYYY-MM-DD.jsonl
func (p Paths) WatchdogLog(day time.Time) string  // Root\logs\watchdog-YYYY-MM-DD.jsonl
func (p Paths) RunLogsDir() string        // Root\run_logs
func (p Paths) TLSDir() string            // Root\tls
func (p Paths) TLSCert() string           // Root\tls\server.crt
func (p Paths) TLSKey() string            // Root\tls\server.key
func (p Paths) LastGoodAlerts() string    // Root\last_good_alerts.json
func (p Paths) SupportDir() string        // Root\support
func (p Paths) SupportZip(at time.Time) string    // Root\support\aam-support-YYYYMMDD-HHmmss.zip (IST)
func (p Paths) EnsureDirs() error         // MkdirAll run, logs, run_logs, tls, support (the only I/O method)
```
`RestoreRoot` (`C:\Restored`) is a constant owned by restore (03 s9), not a paths function.

Called by: app (Resolve, EnsureDirs, all), cli (Resolve), setup (New/Resolve, EnsureDirs, Bin files, ACL targets),
watchdog, doctor, support, store (via Root), config/secrets (file paths passed in), notify, web (TLS), rclone exec
(RcloneExe), maint (backups, run_logs, logs), runner (Lock, Heartbeat via sched).
Required from other modules: `buildinfo.IST()` (date formats).

## s4 Data owned
None (paths are names; files belong to the owners in 03 s10.1). `EnsureDirs` creates the five folders.

## s5 States and transitions
None.

## s6 Algorithms

### s6.1 Resolve
Windows (`root_windows.go`):
1. `pd := os.Getenv("ProgramData")`; empty or not `filepath.IsAbs` -> `ErrNoProgramData` (no fallback guess). Root = `pd\AAM`.
2. `exe, _ := os.Executable()`; `filepath.EvalSymlinks`; Bin = `filepath.Dir(exe)`. Error -> returned.
3. testseams build only: if `AAM_HOME` is set, Root = `AAM_HOME`, Bin = `AAM_HOME\bin` (seams_testseams.go hooks Resolve through a package var set in `init`).
Non-Windows (`root_other.go`): `AAM_HOME` required (`ErrNoHome`); Root = `AAM_HOME`, Bin = `AAM_HOME/bin`. Paths use `filepath.Join`, so separators follow the OS.

### s6.2 Name formatting (pure)
Dates use `t.In(buildinfo.IST())`: `YYYY-MM-DD` = `2006-01-02`; `YYYYMMDD-HHmmss` = `20060102-150405`; `NNN` = `%03d` (n 1..999, else panic: programming error).

### s6.3 RcloneExe override (testseams only)
`AAM_TOOL_RCLONE` set and absolute -> that path (fakerclone, 03 s16). Release builds ignore the variable (the file is excluded by its build tag). PTH-004 checks with `-tags testseams` and without.

### s6.4 Layer-rule data and checker (imports_test.go)
Data (from 01 s2/s3, as Go tables in the test):
- `layer` map: L0 `buildinfo`, `core/status`, `core/faults`, `core/fy`, `core/schedule`, `core/guard`, `core/verify`, `core/target`, `password`; L1 `paths`, `winsys`, `applog`, `runlog`, `config`, `secrets`, `store`, `mail`, `clockcheck`, `source`; L2 `rclone`, `cloud`, `nas`; L3 `notify`, `report`, `core/audit`, `core/maint`, `core/runner`, `core/sched`; L4 `doctor`, `setup`, `restore`, `support`, `web`, `watchdog`, `app`, `cli`; L5 `cmd/aam`; test `testsupport/...`.
- L3 order: `notify` < `report` < `core/audit` < `core/maint` < `core/runner` < `core/sched` (left importable by right).
- L4 order: `doctor` < `setup` < {`restore`, `support`} < {`web`, `watchdog`} < `app` < `cli`.
- L1 peer imports allowed (PROPOSED-ADD, not in 01 s2): `secrets -> winsys` (DPAPI), `store -> config` (types `ConfigChangeRecord`), `store -> core/status` is L0 so already allowed. Every other L1 -> L1 import fails.
- `cmd/aam` may import only `cli` (+ stdlib `os`).
- Wrapper table (01 s3) as (import path prefix -> allowed package, allowed files): `modernc.org/sqlite` -> store `db.go`; `github.com/pelletier/go-toml/v2` -> config `load.go`, `save.go`; `github.com/gofrs/flock` -> core/runner `lock.go`; `github.com/wneessen/go-mail` -> mail `send.go`; `github.com/johnfercher/maroto/v2` -> report `pdf.go`; `golang.org/x/sys/windows...` -> winsys `*_windows.go`; `golang.org/x/crypto/argon2` -> password `argon2id.go`; `os/exec` -> rclone `exec.go`, winsys `systool_windows.go`; `log/slog` handler constructors (`slog.NewJSONHandler`, `slog.NewTextHandler`, `slog.SetDefault`) -> applog only; `net/http` -> clockcheck `check.go`, notify `healthcheck.go`, web (any file), notify `notify.go` (only the `*http.Client` type in Deps); `html/template` -> web, notify (templates), report (templates).
- L0 forbidden stdlib imports: `os`, `os/exec`, `net`, `net/http`, `io/fs` file access (`os` covers it), `syscall`; forbidden call `time.Now` (AST selector scan) in L0 packages.
- `testsupport/...` imported only from `_test.go` files or files with build tag `testseams`.

Checker:
1. PTH-005 (packages): run `go list -f '{{.ImportPath}}|{{join .Imports ","}}' ./...` from the module root (via `os/exec` in the test - test files are exempt from the wrapper rule). For each `aam/internal/X` importing `aam/internal/Y`: fail unless layer(Y) < layer(X), or same layer and allowed by the L3/L4 order or the L1 peer list. Message names both packages and the rule.
2. PTH-006 (files): parse every non-test `.go` file with `go/parser` (`ImportsOnly`, build tags ignored so Windows-only files are checked on Linux too); for each import matching a wrapper prefix, fail unless the (package, file) is allowed.
3. PTH-007 (L0 purity): for each L0 package's non-test files: forbidden imports, and an `ast.Inspect` for `time.Now` selector expressions.
4. PTH-008 (testsupport): any non-test, non-`testseams` file importing `aam/internal/testsupport` fails.

## s7 External commands and system calls
`os.Getenv`, `os.Executable`, `filepath.EvalSymlinks`, `os.MkdirAll` (EnsureDirs). Tests run `go list` (`os/exec`).

## s8 Config keys and constants used
None of config. Constant `Zone` (owned here). Env: `ProgramData` (Windows), `AAM_HOME` and `AAM_TOOL_RCLONE` (testseams only).

## s9 Logging and events
None (callers log `startup_step` on Resolve errors).

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| ProgramData missing in the service environment | `ErrNoProgramData`; app exits non-zero before any log file exists. 03 s12 has no Event Log ID for this (open question s15; proposal 1900). The watchdog (SYSTEM) resolves on its own and sees the service down |
| exe path unresolvable | error; app exits |
| Disk full in EnsureDirs | error returned; app exits (startup step) |
| Clock jumps | only names with dates; no logic |
| Others (SMB, rclone, DB, config, secrets) | n/a |

## s11 Security notes
- `AAM_HOME` and `AAM_TOOL_RCLONE` overrides exist only in `testseams` builds (PTH-004), so a release binary cannot be pointed at another rclone or data folder by an environment variable.
- Bin is derived from the running exe, so the service never runs an rclone from the working directory.

## s12 Must NOT be in this module
ACL setting (setup), file creation other than the five folders (owners), restore folder naming (restore), timestamps for the DB other than the shared helpers.

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| PTH-001 | unit | every registry path | New(`C:\ProgramData\AAM`, `C:\Program Files\AAM`) | each method equals the 03 s10.1 path exactly (Windows) | M0 |
| PTH-002 | unit | dated names in IST | 2026-11-27T20:00Z | `aam.db.bak-2026-11-28`, `aam.db.corrupt-20261128-013000`, `aam-2026-11-28.jsonl`, support zip | M0 |
| PTH-003 | unit | PreMigration | 1, 12, 999 | `aam.pre-001.db`, `-012`, `-999`; 0 and 1000 panic | M0 |
| PTH-004 | unit | overrides only with testseams | AAM_HOME, AAM_TOOL_RCLONE set; run with and without `-tags testseams` | honoured / ignored (Windows) | M0 |
| PTH-005 | unit | layer rule | `go list` output of the module | no forbidden package import; a fixture module with `core/guard -> store` fails with a clear message | M0 |
| PTH-006 | unit | wrapper rule per file | parsed files | only allowed files import each wrapped library; fixture `notify -> go-mail` fails | M0 |
| PTH-007 | unit | L0 purity | L0 packages | no `os`/`net`/`os/exec`/`syscall`, no `time.Now`; fixture fails | M0 |
| PTH-008 | unit | testsupport isolation | | no production import | M0 |
| PTH-009 | unit | cmd/aam imports only cli | | | M0 |
| PTH-010 | unit | Resolve non-Windows | AAM_HOME unset / set | ErrNoHome / Root, Bin | M0 |
| PTH-011 | unit | Resolve Windows ProgramData empty / relative | | ErrNoProgramData | M0 |
| PTH-012 | unit | IST loads from embedded tzdata | `ZONEINFO` pointed at an empty dir | offset +05:30 for 2000-01-01 and 2100-01-01; name Asia/Kolkata | M0 |
| PTH-013 | unit | TS / ParseTS | time with ns, UTC input; `2026-11-27T18:00:00+05:30`; `2026-11-27 18:00` | second precision +05:30; round trip; parse error | M0 |
| PTH-014 | unit | String with ldflags defaults | | `aam 0.0.0-dev (commit unknown, built )` format | M0 |
| PTH-015 | component | build with -ldflags | `go build -ldflags "-X ...Version=9.9.9"` then `aam version` | prints 9.9.9 | M0 |
| PTH-016 | component | EnsureDirs | temp Root | 5 folders; idempotent | M0 |
| INT-PTH-001 | integration | Resolve as `.\AamBackupSvc` service and as SYSTEM task | VM | Root = `C:\ProgramData\AAM`, Bin = install dir | M1 |

## s14 Mutation-check targets
Layer comparison `<` vs `<=` and L3/L4 order direction (PTH-005 fixtures both ways); testseams build tag on the seams file (PTH-004); IST vs UTC formatting (PTH-002, PTH-013).

## s15 UNVERIFIED items and open questions
- `%ProgramData%` present in the environment of a service running as `.\AamBackupSvc` and of the SYSTEM task (INT-PTH-001, M1).
- PROPOSED-ADD to 01 s2: L1 peer imports `secrets -> winsys`, `store -> config` (EC-PTH-1).
- PROPOSED-ADD: `AAM_TOOL_RCLONE` override lives in `paths/seams_testseams.go` (01 s4 names only `AAM_HOME` there).
- Startup failure before config/DB (Resolve error) has no Event Log ID in 03 s12 (open question; proposal: 1900 with message "paths: ...").
