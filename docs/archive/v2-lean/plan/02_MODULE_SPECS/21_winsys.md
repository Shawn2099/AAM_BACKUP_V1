# 21 internal/winsys - the only package that touches Windows: SCM, Event Log, DPAPI, LSA, Job Objects, WNet, tools

Status: spec rev 1, 2026-11-28. Binding references: `00` s4-s5, `01` s2 (L1), s3 (one wrapper per library/tool), s4
(winsys files), `03` s9 (`EventSource`, `ServiceName`, `ServiceAccount`, `TaskName`, `FirewallRule`), s10.1, s10.5, s12,
`04` s11, s17, s18, s19, `09` s2 row 6, s3 (system tools), consumers: `02/01_config` s3.1 (Protect/Unprotect,
ComputerNames), `02/10_rclone` s3.1 (job object, HideWindowAttr), `02/12_nas` s3.1 (WNet, DiskFreeBytes, RunSystemTool,
ErrnoOf), `02/14_notify` (event log, Protect), `02/17_web` (ComputerNames, SetKeyACL), `02/18_watchdog`, `02/19_doctor`,
`02/22_cli` (WinOps), `02/23_restore` (RunElevated, IsElevated, DiskFree), `02/24_support` (OSVersion), `02/26_app`
(RunService, Status, BootTime), setup (spec 20, not yet written).
Layer L1. Test prefix `WIN` (`INT-WIN-*` for Windows integration; the build tag is `integration`).

---

## s1 Purpose and scope

winsys is the single seam to Windows. Every other package calls a plain Go function or interface of winsys; none imports
`golang.org/x/sys/windows` or starts `icacls`, `netsh`, `schtasks` or `shutdown` itself (01 s3). Everything is
OS-neutral at the API (`winsys.go`: types and error values, no build tag) with Windows implementations in
`*_windows.go`. (R3: all PURE logic - ACL argv builders, scheduled-task XML build/parse, firewall/`schtasks` output
parsing, service-status mapping, OEM decode, `RandomPassword`, right allow-list, tool allow-list - lives in UNTAGGED
files, so "unit on all OS" is literally true; the in-memory `Fake` is in untagged `fake.go` (NOT `!windows`) and is the
same type 29 `fakewin` wraps; one fake, no second copy.) So all packages build and their
component tests run on the Linux/Mac dev machine too. Real behaviour is proven only by `INT-WIN-*` on the Windows VM.

Areas:
1. **svc adapter**: run the Go program as a Windows service (`svc.Run`), translate SCM requests, report status.
2. **mgr**: install, configure, query, start, stop, delete the service; recovery actions; delayed auto start.
3. **RunSystemTool**: the only starter of `icacls`, `netsh`, `schtasks`, `shutdown` (not `sc.exe`).
4. **DPAPI**: machine-scope Protect/Unprotect.
5. **ACL helpers**: build `icacls` argv (pure) and apply them through RunSystemTool.
6. **Job Object**: kill-on-close job for rclone children.
7. **RunElevated**: ShellExecute `runas`.
8. **ComputerNames**, `OSVersion`, `BootTime`, `IsElevated`, `CurrentUser`, `IsWindowsService`.
9. **WNet**: `WNetAddConnection2W` / `WNetCancelConnection2W`, `ErrnoOf`.
10. **Others** listed in 01 s4 file tree: Event Log, LSA rights, local user management, `SendARP`, disk free, process
    find/terminate, console hidden input.

Out of scope: deciding anything (what ACLs, which account, when to start): callers decide, winsys executes and reports.
winsys has no knowledge of config, store or backup rules.

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `winsys.go` | shared types (`ServiceInfo`, `ServiceConfig`, `Status`, `ChangeRequest`, `ToolResult`, `TaskInfo`, `TaskSpec`, `FirewallRuleInfo`), consumer interfaces (`Setup`, `WNet`, `Ports`, s3.2), error values, `ErrnoOf` (all OS, no build tag) |
| `acl.go` (R3, untagged) | `ACLRootArgv`, `ACLRootRepairArgv`, `ACLSourceParentArgv`, `ACLKeyArgv` pure builders; `ApplyACL` (calls the injected tool runner) |
| `task.go` (R3, untagged) | `BuildTaskXML(TaskSpec) []byte` (UTF-16LE + BOM), `ParseTaskXML([]byte) (TaskInfo, error)` (pure) |
| `parse.go` (R3, untagged) | `ParseFirewallShow`, `DecodeOEM(b, cp, conv)`, `MapServiceStatus`, `RandomPassword`, `AllowedRight`, `AllowedTool`, `BootID`/`SameBoot` (pure) |
| `service_windows.go` | `RunService` (svc adapter), mgr: `InstallService`, `ConfigureService`, `SetRecovery`, `StartService`, `StopService`, `DeleteService`, `QueryService`, `QueryServiceConfig`, `IsWindowsService` |
| `systool_windows.go` | `RunSystemTool` |
| `acl_windows.go` | `SetKeyACL`, `ACLText`, `AccountSID` (Windows part only) |
| `privilege_windows.go` (R3) | `EnablePrivilege`, `PrivilegeEnabled` (AdjustTokenPrivileges / GetTokenInformation) |
| `dpapi_windows.go` | `Protect`, `Unprotect` |
| `jobobject_windows.go` | `NewKillOnCloseJob`, `Job.Assign`, `Job.Close` |
| `wnet_windows.go` | `WNetAddConnection`, `WNetCancelConnection`, `ErrnoOf` impl |
| `lsa_windows.go` | `AddAccountRight`, `RemoveAccountRight`, `AccountRights` |
| `user_windows.go` | `CreateLocalUser`, `SetLocalPassword`, `DeleteLocalUser`, `UserExists`, `VerifyLogon` (R3: LogonUserW, used by setup 20; the password is never logged) (`RandomPassword` is pure, in `parse.go`) |
| `eventlog_windows.go` | `RegisterEventSource`, `EventSourceRegistered`, `EventLog` |
| `disk_windows.go` | `DiskFreeBytes` |
| `arp_windows.go` | `SendARP` -> MAC |
| `process_windows.go` | `FindServicePid`, `TerminateProcess`, `BootTime`, `OSVersion`, `ComputerNames`, `IsElevated`, `CurrentUser`, `RunElevated`, `ReadHidden`, `LocalIPv4s`, `DHCPEnabled` (PROPOSED-ADD, s15) |
| `task_windows.go` | `RegisterTask`, `DeleteTask`, `QueryTask` (thin wrappers over `schtasks` via RunSystemTool; XML build/parse are the untagged `task.go`) |
| `fake.go` (R3, untagged, all OS) | `Fake`: in-memory implementation of every function above and of `Setup`/`WNet`/`Ports`; this is what 29 `fakewin` wraps (R3: replaces `fakes_other.go`/`!windows`) |
| `fake_test.go`, `*_windows_test.go` | WIN-*, INT-WIN-* |

---

## s3 Public API

```go
// ---- shared types (winsys.go, all OS) ----
type Cmd int
const ( CmdInterrogate Cmd = iota; CmdStop; CmdShutdown )
type ChangeRequest struct{ Cmd Cmd }
type State int
const ( StateStopped State = iota; StateStartPending; StateStopPending; StateRunning; StatePaused; StateNotInstalled )
type Accepts uint32                                  // AcceptStop | AcceptShutdown
type Status struct{ State State; Accepts Accepts; CheckPoint, WaitHint uint32; ExitCode uint32; ServiceSpecific bool }

type ServiceInfo struct{ State State; StartType string /* "automatic"|"manual"|"disabled" */; Delayed bool; Pid uint32 }
type ServiceConfig struct {
    Account string; StartType string; Delayed bool; BinaryPath, DisplayName, Description string
    Recovery []RecoveryAction; FailureResetPeriod time.Duration; FailureActionsOnNonCrash bool
}
type RecoveryAction struct{ Type string /* "restart"|"none" */; Delay time.Duration }
type ToolResult struct{ Exit int; Stdout, Stderr string; SpawnErr error; TimedOut bool }
type TaskInfo struct{ Exists, Enabled bool; User string; RepeatEvery time.Duration; BootDelay time.Duration; MultiplePolicy string; ExecPath, Args string }
type FirewallRuleInfo struct{ Exists, Enabled bool; Protocol, LocalPort, RemoteIP, Direction, Action, Program string }
// (R3) scheduled task input: StartBoundary is REQUIRED by the schtasks time trigger; TempDir is where the XML is written (caller passes Root\run)
type TaskSpec struct { Name, Exe string; Args []string; Every, BootDelay, TimeLimit time.Duration; StartBoundary time.Time; TempDir string }

// ---- svc adapter ----
func RunService(name string, handler func(args []string, r <-chan ChangeRequest, s chan<- Status) (svcSpecific bool, code uint32)) error
func IsWindowsService() (bool, error)

// ---- mgr ----
type InstallSpec struct{ Name, DisplayName, Description, BinaryPath string; Args []string; Account, Password string; Delayed bool }
func InstallService(sp InstallSpec) error                      // idempotent: exists -> ConfigureService
func ConfigureService(sp InstallSpec) error                    // updates binary path, account, password (only when non-empty), start type, delayed flag
func SetRecovery(name string, actions []RecoveryAction, reset time.Duration, onNonCrash bool) error
func StartService(name string) error
func StopService(name string, wait time.Duration) error        // sends Stop, waits for Stopped or error
func DeleteService(name string) error                          // not installed -> nil
func QueryService(name string) (ServiceInfo, error)            // R3 ONE convention: not installed -> (ServiceInfo{State: StateNotInstalled}, nil). ErrNotInstalled only from Start/Stop/Configure/QueryServiceConfig of a missing service
func QueryServiceConfig(name string) (ServiceConfig, error)    // missing -> ErrNotInstalled

// ---- RunSystemTool ----
func RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) ToolResult // OEM-decoded text (R3: the utf16 variant is dropped, s6.3)

// ---- ACL (pure builders + apply) ---- (R3: builders take the account's SID string, resolved by AccountSID; they never take a name)
func AccountSID(account string) (sid string, err error)        // LookupAccountName + ConvertSidToStringSid ("S-1-5-21-...")
func ACLRootArgv(root, serviceSID string) [][]string           // Root: grant FIRST, then inheritance off, then remove broad groups (s6.5)
func ACLRootRepairArgv(root, serviceSID string) [][]string     // same with /T /C (setup "repair" only)
func ACLSourceParentArgv(parent, serviceSID string) []string   // create-folder only on this folder (F34)
func ACLKeyArgv(path, serviceSID string) [][]string            // tls key read ACL (17 s6): grant, then inheritance off (s6.5)
func ACLPrivateDirArgv(dir, userSID string) [][]string         // R3 (30 s6.4, 22 `private-dir`): grant userSID + SYSTEM + Administrators full (OI)(CI), then inheritance off
func ApplyACL(ctx context.Context, argvs [][]string) error     // runs each via RunSystemTool, any non-zero = error with first stderr line
func SetKeyACL(path string) error                              // AccountSID(ServiceAccount constant) + ACLKeyArgv + ApplyACL
func ACLText(path string) (string, error)                      // icacls <path> output

// ---- firewall / tasks (thin builders; setup decides) ----
func FirewallAddArgv(ruleName string, port int) []string       // netsh advfirewall firewall add rule ... remoteip=localsubnet
func FirewallDeleteArgv(ruleName string) []string
func QueryFirewall(ruleName string) (FirewallRuleInfo, error)
func RegisterTask(spec TaskSpec) error                         // R3: XML (UTF-16LE+BOM) via schtasks /create /xml (SYSTEM, highest, no parallel, time limit, StartBoundary, trigger repetition)
func DeleteTask(name string) error
func QueryTask(name string) (TaskInfo, error)

// ---- DPAPI ----
func Protect(plain []byte) ([]byte, error)                     // CRYPTPROTECT_LOCAL_MACHINE | CRYPTPROTECT_UI_FORBIDDEN, no entropy. R3: NOT access control: any local account can Unprotect the blob (s6.4)
func Unprotect(blob []byte) ([]byte, error)                    // ErrDPAPI wraps the Win32 error

// ---- Job Object ----
type Job interface{ Assign(p *os.Process) error; Close() error }
func NewKillOnCloseJob() (Job, error)
func HideWindowAttr() *syscall.SysProcAttr                     // CREATE_NO_WINDOW + HideWindow; nil on non-Windows

// ---- elevation / identity ----
func IsElevated() bool
func RunElevated(exe string, args []string) error              // ShellExecuteW "runas", does not wait
func RunAs(account, password, exe string, args []string, limit time.Duration) (ToolResult, error) // CreateProcessWithLogonW (LOGON_WITH_PROFILE), waits up to limit, captures stdout/stderr; setup `probe-nas` only; the password is never logged (20 s6.9)
func CurrentUser() string                                      // "DOMAIN\user" (GetUserNameEx SAM compatible)
func ReadHidden(prompt string, in *os.File, out io.Writer) (string, error) // console no-echo; non-console: one line
func NotifyConsoleClose(fn func()) (stop func())               // R3: SetConsoleCtrlHandler: calls fn once on CTRL_C, CTRL_BREAK, CTRL_CLOSE, LOGOFF, SHUTDOWN (Windows allows ~5 s after CLOSE); fake: test triggers it. Used by restore (23 s6.9) and the foreground `aam run` (22)

// ---- privileges (R3, FIXLIST B) ----
func EnablePrivilege(name string) error                        // AdjustTokenPrivileges on the CURRENT process token; name in {SeBackupPrivilege}; ErrRightNotAllowed otherwise; fails when the account was not granted the right
func PrivilegeEnabled(name string) (bool, error)               // GetTokenInformation: held and enabled (doctor, tests)
func VerifyLogon(account, password string) error               // LogonUserW (LOGON32_LOGON_SERVICE), setup only; password never logged

// ---- names / OS ----
func ComputerNames() (computer, fqdn string, err error)       // NetBIOS name; DNS FQDN or "" when not domain joined
func OSVersion() string                                        // "Windows Server 2016 Standard 10.0.14393"
func BootTime() (time.Time, error)                             // R3: computed ONCE per process (sync.Once) from now - GetTickCount64, rounded to the second
func BootID() string                                           // R3: BootTime as RFC 3339 (the runner's `boot_id` string)
func SameBoot(a, b string) bool                                // R3: true when both parse and |a-b| <= BootIDTolerance (120 s); runner/watchdog/sweep MUST use this, never string equality (different processes compute BootTime at different instants)
func LocalIPv4s() ([]net.IP, error)
func DHCPEnabled(ip net.IP) (bool, error)                      // adapter config via GetAdaptersAddresses flags (R3: no longer PROPOSED; 19 uses it)

// ---- WNet ----
func WNetAddConnection(remote, user, password string, explicit bool) error // RESOURCETYPE_DISK, no local name, flags 0; explicit=false -> NULL user/password
func WNetCancelConnection(remote string, force bool) error
func ErrnoOf(err error) (uint32, bool)                         // Win32 code from a syscall.Errno wrapped anywhere in the chain

// ---- Event Log ----
func RegisterEventSource(name string) error                    // registry message-file entry = EventCreate.exe, TypesSupported 7, idempotent. R3: usable ids are 1..1000 only (EventCreate limit)
func EventSourceRegistered(name string) (bool, error)
func EventLog(id int, typ string /* "info"|"warning"|"error" */, msg string) error // source `EventSource`; R3: id outside 1..1000 -> ErrEventIDRange (nothing written); error is returned, never panics

// ---- LSA / users ----
func AddAccountRight(account, right string) error              // SeServiceLogonRight, SeBackupPrivilege (LsaAddAccountRights)
func RemoveAccountRight(account, right string) error
func AccountRights(account string) ([]string, error)
func CreateLocalUser(name, password, comment string) error     // NetUserAdd; exists -> SetLocalPassword; flags UF_DONT_EXPIRE_PASSWD, no console logon via deny right is NOT set here
func SetLocalPassword(name, password string) error
func DeleteLocalUser(name string) error                        // absent -> nil
func UserExists(name string) (bool, error)
func RandomPassword(n int) (string, error)                     // crypto/rand, 32 chars, meets complexity (upper, lower, digit, symbol); pure

// ---- disk / process / network misc ----
func DiskFreeBytes(path string) (int64, error)                 // lpFreeBytesAvailableToCaller; local or UNC (needs trailing `\`, caller adds)
func FindServicePid(name string) (uint32, error)
func TerminateProcess(pid uint32) error
func SendARP(ip net.IP) (mac string, err error)                // "AA:BB:CC:DD:EE:FF"; not found -> ErrNotFound

// ---- errors ----
var ( ErrNotInstalled, ErrNotElevated, ErrDPAPI, ErrNotFound, ErrToolTimeout,
      ErrNotService,        // R3: RunService when the process was not started by the SCM (26 s6.1: exit 1)
      ErrToolNotAllowed,    // R3: RunSystemTool name not in the allow-list
      ErrRightNotAllowed,   // R3: AddAccountRight / EnablePrivilege name not in the allow-list
      ErrEventIDRange,      // R3: EventLog id outside 1..1000
      ErrPrivilege error )  // R3: EnablePrivilege: the token does not hold the privilege (account right missing or not yet effective)
```

### s3.2 Consumer interfaces (R3, FIXLIST F: defined HERE so 20, 22, 29 and 12 implement/consume one set)

`WinOps` subsets used by other packages (26 s3.1, 22 s3, 18 s3, 19 s3) are small interfaces declared by the consumers
(Go style); the method names MUST be the function names of s3 above. winsys provides one struct (`winsys.Real`, Windows)
that implements all of them by delegating to the functions above, and untagged `fake.go` provides `winsys.Fake` with the
same method set, configurable per test (29 `fakewin` is a thin wrapper that adds call recording and scripting).
The three interfaces that more than one package and the fakes share are declared in `winsys.go`:

```go
type WNet interface {   // used by nas (12); fake scripted by code, e.g. [1219, ok]
    Add(remote, user, password string, explicit bool) error
    Cancel(remote string, force bool) error
}
type Ports interface {  // TCP reachability (nas 445 probe, restore, doctor); real = net.Dialer; fake = scripted open/closed sequences
    Dial(ctx context.Context, network, addr string) (net.Conn, error)
}
type Setup interface { // used by setup (20); every method is a function of s3 (R3: 20 adapts its call names to these)
    IsElevated() bool
    UserExists(name string) (bool, error)
    CreateLocalUser(name, password, comment string) error
    SetLocalPassword(name, password string) error
    VerifyLogon(account, password string) error
    AccountSID(account string) (string, error)
    AddAccountRight(account, right string) error
    AccountRights(account string) ([]string, error)
    ApplyACL(ctx context.Context, argvs [][]string) error
    ACLText(path string) (string, error)
    InstallService(sp InstallSpec) error                    // idempotent (includes Configure)
    SetRecovery(name string, actions []RecoveryAction, reset time.Duration, onNonCrash bool) error
    QueryService(name string) (ServiceInfo, error)
    QueryServiceConfig(name string) (ServiceConfig, error)
    StartService(name string) error
    StopService(name string, wait time.Duration) error
    DeleteService(name string) error
    RegisterEventSource(name string) error
    RegisterTask(spec TaskSpec) error
    DeleteTask(name string) error
    QueryTask(name string) (TaskInfo, error)
    FirewallAddArgv(ruleName string, port int) []string
    FirewallDeleteArgv(ruleName string) []string
    QueryFirewall(ruleName string) (FirewallRuleInfo, error)
    RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) ToolResult // firewall/shutdown probes
    SendARP(ip net.IP) (string, error)
    LocalIPv4s() ([]net.IP, error)
    DHCPEnabled(ip net.IP) (bool, error)
    RemoveAccountRight(account, right string) error
    DeleteLocalUser(name string) error
}
```

### s3.1 Required from other modules

| Module | Needed | Used for |
|---|---|---|
| stdlib, `golang.org/x/sys/windows`, `.../svc`, `.../svc/mgr`, `.../svc/eventlog` | the OS calls | everything (only dependency; 09 s2 row 6) |
| `paths` (28) | not imported (L1 peers: none allowed except 28 s `secrets -> winsys`); callers pass paths | - |
| consumer-defined constants | `ServiceName`, `ServiceAccount`, `EventSource`, `TaskName`, `FirewallRule` are defined in 03 s9 and passed in by callers; the only constants winsys owns: `EventSource` default for `EventLog` and `ServiceAccount` for `SetKeyACL` (PROPOSED-ADD: `winsys.SetEventSource`/`SetServiceAccount` at startup to avoid importing config) | EventLog, SetKeyACL |

winsys imports nothing of the project.

---

## s4 Data owned

| Item | Access | Rule |
|---|---|---|
| Windows service `AamBackup` (SCM database) | create, configure, start, stop, delete | on setup's request only |
| Event Log source registration (registry `HKLM\SYSTEM\CurrentControlSet\Services\EventLog\Application\AamBackup`) | create | setup; `EventLog` writes need it |
| Scheduled Task `\AAM\Watchdog` | create, delete, query | setup's request |
| Firewall rule | netsh add/delete | setup's request |
| local user `AamBackupSvc`, account rights | create, password set, rights add/remove | setup's request |
| ACLs on `Root`, source parent, TLS key | icacls | setup / web request |
| Job Objects and WNet connections | per call | closed by callers |
| no files, no DB, no config | - | - |

---

## s5 States and transitions

SCM adapter (the service process):

| State reported | Trigger | Notes |
|---|---|---|
| StartPending (CheckPoint 1, WaitHint 30 s) | `RunService` calls handler | first status sent before the handler builds anything (26 s6.1) |
| any status sent by the handler | handler's `s <- Status` | forwarded to `svc.ChangeRequest` status channel; winsys fills `ServiceSpecific` + `ExitCode` when the handler returns |
| Running | handler | `Accepts` = `AcceptStop|AcceptShutdown` |
| StopPending | handler | |
| Stopped (exit code) | handler returns `(svcSpecific, code)` | |

SCM requests translated: `svc.Stop`, `svc.Shutdown` -> `CmdStop`/`CmdShutdown`; `svc.Interrogate` -> `CmdInterrogate`
(adapter echoes the last status itself *and* forwards the request so the handler may refresh); others dropped.

Service control from setup: `StopService` waits for `Stopped` (poll 500 ms up to `wait`), `StartService` returns once the
SCM accepted (does not wait for Running; callers poll `QueryService`).

---

## s6 Algorithms

### s6.1 svc adapter (`RunService`)
1. `svc.IsWindowsService()` false -> return `ErrNotService` (R3: declared in s3); cli decides what to do (26 s6.1: exit 1).
2. `svc.Run(name, adapter)`. `adapter.Execute(args, r, s)`: create channels `reqs` (buffered 4) and `st` (buffered 4);
   start a forwarder goroutine: every `svc.ChangeRequest` -> map to `ChangeRequest` and send (non-blocking drop with a
   DEBUG log when the handler is gone); every `winsys.Status` from `st` -> `svc.Status` with `Accepts` mapped
   (AcceptStop = `svc.AcceptStop`, AcceptShutdown = `svc.AcceptShutdown`; never `AcceptPauseAndContinue`).
3. Call `handler(args, reqs, st)` in the adapter goroutine. A handler panic is recovered: status Stopped with
   `ServiceSpecific=true`, `ExitCode=8` (26 s3 code 8). The handler's logger is not available at that point, so the adapter writes the
   panic text directly to the Event Log with id 102 (R3: was 1002, ids must be 1..1000, s6.11), text "service panic: <recovered value>".
4. Handler returns `(ss, code)`: send final `Stopped` with `ExitCode = code` when `ss` (service-specific exit code,
   `ERROR_SERVICE_SPECIFIC_ERROR`), else `Win32ExitCode = code`; `Execute` returns `(ss, code)`.
5. Status values for `svc`: `State` maps one-to-one; `CheckPoint` and `WaitHint` passed as given; `Stopped` never carries
   `AcceptStop`.
6. Never blocks the SCM: sends to `svc` status channel happen on the adapter goroutine only.

### s6.2 mgr: install and configure
`InstallService(sp)`:
1. Connect to SCM (`mgr.Connect`, `OpenService` fallback). Not elevated (access denied) -> `ErrNotElevated`.
2. If the service exists -> `ConfigureService`. Else `CreateService` with: type own process, start type automatic,
   error control normal, binary path = `"<exe>" <args quoted>`, display name, account `sp.Account` (`.\AamBackupSvc`), password
   `sp.Password`, `DelayedAutoStart = sp.Delayed`.
3. Set description. `ConfigureService`: reads current config, updates only fields that differ (binary path, account +
   password when `sp.Password != ""`, start type, delayed flag, display name, description), so re-running changes nothing
   that is already right (04 s17 step 7).
4. `SetRecovery(name, actions, reset, onNonCrash)`: failure actions 1st restart after `1 min`, 2nd after `5 min`, 3rd
   after `15 min`, reset period 1 day (`FailureResetPeriod`, PROPOSED-ADD 24 h), `FailureActionsOnNonCrashFailures` = true
   (so a service-specific exit code 5/6/7/8/9 triggers recovery: 26 s15). Idempotent: compares and rewrites only on a
   difference.
5. A password is never logged and never included in any returned error text.

`QueryService`: `Query()` -> `ServiceInfo` with `Pid`; the delayed flag from `Config().DelayedAutoStart`. Not found ->
`ErrNotInstalled`. `QueryServiceConfig`: account (`ServiceStartName`), recovery actions via `RecoveryActions`,
`ResetPeriod`, `RecoveryActionsOnNonCrashFailures`.
`DeleteService`: stop first when running (callers do the graceful stop first; this only deletes), mark for delete; a
service still referenced returns nil after the mark.

### s6.3 RunSystemTool
Signature `RunSystemTool(ctx, name, args, limit)`; `name` must be one of the allow-list `icacls`, `netsh`, `schtasks`,
`shutdown` (any other value returns `ToolResult{SpawnErr: ErrToolNotAllowed}`, test WIN-005; the check is the pure
`AllowedTool(name)` in `parse.go`, untagged). Behaviour:
1. Resolve the executable as `%SystemRoot%\System32\<name>.exe` (never PATH; `netsh`, `icacls`, `schtasks` and `shutdown`
   live there; the service runs with a minimal PATH).
2. `exec.CommandContext` with `SysProcAttr = HideWindowAttr()`, no stdin (nul), stdout and stderr captured, each capped at
   `ToolOutputCap` (PROPOSED-ADD 256 KiB; excess dropped with a trailer). Environment: minimal (`SystemRoot`, `PATH` =
   `%SystemRoot%\System32`, `TEMP`).
3. Timeout: the smaller of `limit` and ctx deadline; on expiry the process is killed (its children too: assigned to a
   short-lived Job Object) and `TimedOut = true`, `Exit = -1`.
4. Output decoding: console tools write the **OEM** code page; stdout/stderr are decoded from OEM (`GetOEMCP`) to UTF-8
   by the pure `DecodeOEM(b, cp, conv)` (R3: `conv` = `MultiByteToWideChar` on Windows, a small test table elsewhere).
   `schtasks /query /xml` into a pipe (R3, fixed claim): the text is OEM-encoded although its XML declaration says
   `encoding="UTF-16"` (UNVERIFIED, INT-WIN-018). `QueryTask` therefore decodes OEM, strips the `<?xml ...?>` prolog
   and parses the rest; no UTF-16 variant of RunSystemTool exists. The XML we WRITE for `/create /xml` is UTF-16LE with
   BOM and a UTF-16 declaration (s6.6).
5. `Exit` is the process exit code; start failure -> `SpawnErr`, `Exit = -1`.
6. The command line (argv, not env) is returned to the caller for logging by callers; RunSystemTool itself logs nothing
   (no logger dependency) except through callers (nas: `commands.jsonl`). Argument values containing passwords are
   forbidden by contract: no password is ever passed through RunSystemTool (WNet and LSA calls are API calls).

### s6.4 DPAPI
`Protect(plain)`: `CryptProtectData` with `CRYPTPROTECT_LOCAL_MACHINE | CRYPTPROTECT_UI_FORBIDDEN`, no entropy, no
description. Output copied into a Go slice and the native buffer freed with `LocalFree`. Empty `plain` is allowed and
returns a valid blob. `Unprotect(blob)`: `CryptUnprotectData` same flags; failure (wrong machine, corrupt blob, empty
input) -> `fmt.Errorf("%w: %v", ErrDPAPI, win32 error)`. Plain buffers are zeroed by winsys after copying where it owns
them; callers zero their own.

**R3 (FIXLIST C) security truth:** a `CRYPTPROTECT_LOCAL_MACHINE` blob can be decrypted by ANY local account and any
process on this machine (that is what makes it readable by the service account, SYSTEM watchdog and an admin alike).
DPAPI here gives "not readable on another machine / not plain text on a copied disk", NOT access control. The ONLY
access control for `secrets.dpapi` (and `last_good_alerts.json`) is the NTFS ACL of `Root` (SYSTEM, Administrators,
service account; no Users). Consequences: nobody may relax the ACL on those files, `doctor` checks it (19), and
test INT-WIN-005 proves both halves: a non-admin local user can `Unprotect` a copy of the blob (documented limit) but
cannot open the real file. A future "per-user scope" option is not possible because the writer (service account) and
the reader (SYSTEM watchdog) differ. Non-Windows fake: reversible transform (XOR with a fixed key + header `AAMFAKE1`) so
round-trips work in tests and a real blob is never mistaken for a fake one.

### s6.5 ACL argv builders (pure)
All use `icacls` with SIDs for every principal (language-independent): SYSTEM `*S-1-5-18`, Administrators
`*S-1-5-32-544`; the service account is resolved ONCE by `AccountSID(".\AamBackupSvc")` (R3) and passed to the builders
as the SID string `S-1-5-21-...`, written `*S-1-5-21-...` in the argv. No builder ever takes an account name.
- `ACLRootArgv(root, serviceSID)` returns, in order (R3: GRANT FIRST, then remove inheritance, so a failure between
  steps can never leave the folder with an empty ACL / locked out):
  1. `icacls <root> /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F *<serviceSID>:(OI)(CI)M`
  2. `icacls <root> /inheritance:r` (explicit ACEs just granted stay; inherited ones go)
  3. `icacls <root> /remove:g *S-1-1-0 *S-1-5-32-545 *S-1-5-11` (Everyone, Users, Authenticated Users: they can exist as
     EXPLICIT ACEs on a pre-existing folder, which `/inheritance:r` keeps; Q1 decided: keep this step; exit 0 whether
     or not they were present)
  Flags `/T` are NOT used on the whole tree for existing data (ACL inheritance of new children covers them) except by
  setup's explicit "repair" call (argv builder `ACLRootRepairArgv`, with `/T /C`).
- `ACLSourceParentArgv(parent, serviceSID)`: `icacls <parent> /grant *<serviceSID>:(AD)` (this folder only, no `(OI)`/`(CI)`, "append
  data / create folders", F34).
- `ACLKeyArgv(path, serviceSID)`: two argvs in this order (R3: grant before inheritance removal):
  `icacls <path> /grant:r *S-1-5-18:F *S-1-5-32-544:F *<serviceSID>:R` then `icacls <path> /inheritance:r` (17 s6 step e).
  (`ACLKeyArgv` therefore returns `[][]string`; `SetKeyACL` applies both.)
- Paths are passed as single argv elements (no shell), quotes are not added by hand (Go quotes them).
- `ApplyACL` runs the list in order via RunSystemTool (limit `ToolLimitACL` = 120 s), stops at the first non-zero exit
  and returns an error with the step number, exit code and the first stderr line (no secret ever present).
- `ACLText(path)` = `icacls <path>` output decoded OEM (for doctor and tests).

### s6.6 Firewall and tasks
- `FirewallAddArgv(rule, port)` = `netsh advfirewall firewall add rule name="<rule>" dir=in action=allow protocol=TCP
  localport=<port> remoteip=localsubnet profile=any`. `FirewallDeleteArgv(rule)` = `... delete rule name="<rule>"`.
  Idempotence is the caller's: setup queries first (`QueryFirewall` = `... show rule name=<rule>` parsed by English
  field names; unparsable -> `Exists` from exit code, other fields empty; UNVERIFIED on localised Windows, s15).
- `RegisterTask(spec TaskSpec)` (R3): writes a temp XML (UTF-16LE **with BOM**, declaration `encoding="UTF-16"`) into
  `spec.TempDir` (the caller passes `Root\run`, which carries the restricted Root ACL; never `%TEMP%`) with: principal `S-1-5-18` (SYSTEM), run
  level highest, triggers = (a) time trigger with `StartBoundary` = `spec.StartBoundary` (REQUIRED by the Task Scheduler
  schema; RFC 3339 with offset; setup passes now) repeating every `spec.Every` indefinitely, (b) boot trigger with delay
  `spec.BootDelay`; settings: `MultipleInstancesPolicy = IgnoreNew`, `ExecutionTimeLimit` = `spec.TimeLimit` (setup passes `WatchdogMaxRuntime` x 5 = 5 min),
  `StartWhenAvailable`, `DisallowStartIfOnBatteries=false`, `StopIfGoingOnBatteries=false`; action `exe args`. Then
  `schtasks /create /tn <name> /xml <file> /f`; temp file removed. `/f` makes it idempotent and updates a changed task.
  Task name `\AAM\Watchdog` (folder `\AAM`).
- `DeleteTask`: `schtasks /delete /tn <name> /f`; "does not exist" (exit 1, OEM text) -> nil (detected by a follow-up
  `/query` exit code, not by text).
- `QueryTask`: `schtasks /query /tn <name> /xml` parsed (XML ignores the language of the OS): `Enabled`, principal
  `UserId`, repetition interval (`PT10M`), boot delay, `MultipleInstancesPolicy`, command and arguments.

### s6.7 Job Object
`NewKillOnCloseJob()`: `CreateJobObject(nil, nil)`; `SetInformationJobObject(JobObjectExtendedLimitInformation)` with
`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` (and `JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK` unset: children cannot break away).
`Assign(p)`: `OpenProcess(PROCESS_SET_QUOTA|PROCESS_TERMINATE)` then `AssignProcessToJobObject`; failure returned (caller
kills and fails, 10 s6.5 step 8). There is a window between `Start()` and `Assign()` where a child could be spawned. The rclone
package does not start the process suspended (`CREATE_SUSPENDED` is not used: Go `exec` cannot resume the main thread); the
window is accepted because rclone spawns no children before it has parsed its arguments (UNVERIFIED, INT-WIN-004).
`Close()`: `CloseHandle` -> every process in the job is terminated by the OS; idempotent (second call nil). The service's
own process is also placed in no job (nested jobs are allowed on Windows 8 / 2012+ and Server 2016, so a job created by
the runner works even if the service was started inside a job by the SCM host; UNVERIFIED, INT-WIN-004).
Non-Windows fake: tracks assigned `*os.Process` and kills them on `Close`.

### s6.8 RunElevated
`ShellExecuteW(hwnd 0, "runas", exe, joinArgs, "", SW_SHOWNORMAL)`. Returns nil when the call returned > 32 (the process
started; does not wait); user clicked "No" on UAC -> error `ErrNotElevated` text "elevation was declined"; any other
code -> error with the code. Arguments are quoted per `syscall.EscapeArg`; the exe path must be absolute. Used by
`restore` (23 s6: self-elevation) and the Start-menu shortcut flow; never used by the service.

### s6.9 Identity and names
- `IsElevated()`: `windows.GetCurrentProcessToken().IsElevated()`; non-Windows fake returns the fake's flag.
- `CurrentUser()`: `GetUserNameEx(NameSamCompatible)`; error -> `""`.
- `ComputerNames()`: `GetComputerNameEx(ComputerNameNetBIOS)` and `(ComputerNameDnsFullyQualified)`; FQDN equal to the
  NetBIOS name without a dot (not joined) -> `""`. Both failing -> error (callers fall back to `os.Hostname`, 17 s).
- `OSVersion()`: `RtlGetVersion` (not `GetVersionEx`, which lies under manifests) + product name from
  `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProductName`; text "<ProductName> <major>.<minor>.<build>".
- `BootTime()` (R3, Q2 decided): `now - GetTickCount64()` computed ONCE per process (`sync.Once`) and rounded to the
  second, so every call inside one process returns the identical value (no flapping). Two different processes (service,
  watchdog, a foreground `aam run`, `status`) compute it at different instants, so their values can differ by a second
  or more (tick counter is not wall-clock-locked; NTP steps shift it). Therefore callers never compare boot ids with
  `==`: `BootID()` returns the RFC 3339 string and `SameBoot(a, b)` returns true when both parse and `|a-b| <=
  BootIDTolerance` (120 s, constant owned here). A reboot always moves the value by at least the boot time of the
  machine (minutes), well above the tolerance. 07/18 use `SameBoot` (NEEDED FROM OWNER).
- `LocalIPv4s()`: `net.InterfaceAddrs` filtered to up, non-loopback, non-link-local IPv4.
- `ReadHidden(prompt, in, out)`: when `in` is a console, `SetConsoleMode` without `ENABLE_ECHO_INPUT`, read a line, restore
  mode (deferred, also on error and ctrl-c via the `defer`); not a console (pipe, test) -> read one line from `in`
  without printing. Trailing CR/LF removed. No echo of `*`.
- `FindServicePid(name)` = `QueryService(name).Pid`; `TerminateProcess(pid)`: `OpenProcess(PROCESS_TERMINATE)` +
  `TerminateProcess(handle, 1)`; pid 0 or own pid -> error (never terminate itself or "System").

### s6.10 WNet
`WNetAddConnection(remote, user, password, explicit)`:
- `NETRESOURCE{dwType: RESOURCETYPE_DISK, lpRemoteName: remote, lpLocalName: nil, lpProvider: nil}`; flags 0 (not
  `CONNECT_UPDATE_PROFILE`: no persistence across logons; the service re-connects on every occurrence).
- `explicit == false`: `lpUserName = nil`, `lpPassword = nil` (the calling identity, 12 s6.4).
- Returns `nil` on `NO_ERROR`; otherwise a `syscall.Errno` (retrievable by `ErrnoOf`). `ERROR_ALREADY_ASSIGNED` (85) and
  "already connected with the same credentials" (0) are success. 1219 is NOT hidden (nas handles it).
- The password string is converted to UTF-16 in a buffer zeroed after the call; never logged; the error text is the
  Win32 message only.
`WNetCancelConnection(remote, force)`: `WNetCancelConnection2W(remote, 0, force)`; `ERROR_NOT_CONNECTED` (2250) -> nil.
`ErrnoOf(err)`: `errors.As` to `syscall.Errno` (and `windows.Errno`); returns `(uint32(errno), true)`.

### s6.11 Event Log
`RegisterEventSource(name)`: creates the registry key with `EventMessageFile` = `%SystemRoot%\System32\EventCreate.exe`
and `TypesSupported` = 7 (the pattern of `eventlog.InstallAsEventCreate`). **R3 (Q3 decided): EventCreate.exe defines
event ids 1..1000 ONLY.** So every id this project writes is in 1..1000 and `EventLog` rejects anything else with
`ErrEventIDRange` (nothing written; a test, WIN-032, pins it). Renumbering of 03 s12 (binding for every spec that names
an id; each old id divided by ten, keeping the groups):

| old id (03 s12) | R3 id | meaning |
|---|---|---|
| 1000 | 100 | service started |
| 1001 | 101 | service stopped |
| 1002 | 102 | service panic (winsys adapter, s6.1) |
| 1900 | 190 | config invalid |
| 1901 | 191 | reader version refused (exit 6) |
| 1902 | 192 | database unrecoverable (exit 7) |
| 200-203 | backup result events |
| 210 | mail failed (AAM-MAIL-01/02) |
| 300 | watchdog events |

No message DLL is shipped (no new build work): the text appears with the standard "the description for event id ...
cannot be found" prefix when the registered message file does not contain the id; INT-WIN-012 records exactly what the
Event Viewer shows for ids 100..300 and whether the inserted string is shown (EventCreate's message is `%1`).
`EventSourceRegistered` reads the key. `EventLog(id, typ, msg)`: `ReportEventW` with the given id; error returned
(callers log, never fail). Message truncated to 30 000 chars. Fake: appends to an in-memory slice for assertions.

### s6.12 LSA rights and local users
- `AddAccountRight(account, right)`: `LsaOpenPolicy(POLICY_ALL_ACCESS)`, resolve the account SID (`LookupAccountName`),
  `LsaAddAccountRights`; granting an existing right is success. Allowed `right` values: `SeServiceLogonRight`,
  `SeBackupPrivilege` (anything else -> `ErrRightNotAllowed`, least privilege, ER E-31: no SeRestorePrivilege).
- `RemoveAccountRight`, `AccountRights` (`LsaEnumerateAccountRights`; account without rights -> empty list, no error).
- `CreateLocalUser(name, pw, comment)`: `NetUserAdd` level 1 with `UF_SCRIPT | UF_DONT_EXPIRE_PASSWD`, `USER_PRIV_USER`,
  no home dir; existing user -> `SetLocalPassword`. `SetLocalPassword`: `NetUserSetInfo` level 1003. `DeleteLocalUser`:
  `NetUserDel`, absent -> nil. `RandomPassword(32)`: `crypto/rand`, alphabet of letters, digits and `!#%+-=?@_`, guaranteed at least one of each
  class (pure; retries until satisfied).
- No Administrators group membership is added. No `SeDenyInteractiveLogonRight`/`SeDenyNetworkLogonRight` set (not in plan).

### s6.12a EnablePrivilege (R3, FIXLIST B)
**Not proven.** The spike that demonstrated reading ACL-denied files ran as an administrator, and rclone does NOT
enable `SeBackupPrivilege` itself; a privilege that is merely *granted* to an account (LSA right) is present but
**disabled** in the process token. Therefore:
1. `EnablePrivilege("SeBackupPrivilege")` (allow-list: only that name, else `ErrRightNotAllowed`):
   `OpenProcessToken(TOKEN_ADJUST_PRIVILEGES|TOKEN_QUERY)`, `LookupPrivilegeValue`, `AdjustTokenPrivileges` with
   `SE_PRIVILEGE_ENABLED`; `ERROR_NOT_ALL_ASSIGNED` (1300) -> `ErrPrivilege` (the account lacks the right, or the logon
   session predates the grant: restart the service).
2. The SERVICE calls it once in startup (26 s6.2 step 1) before any rclone child is spawned; child processes inherit the
   enabled state of the parent token's privileges (UNVERIFIED, SPK-11). It logs `privilege_enabled` or WARN and
   continues (backups of readable files still work; ACL-denied files then fail as locked/denied).
3. Even with the privilege enabled, opening a file bypasses its ACL only when the caller passes
   `FILE_FLAG_BACKUP_SEMANTICS`; rclone's Go `os.Open` does so for directories but NOT necessarily for regular files.
   Whether rclone can read an ACL-denied file at all is therefore UNVERIFIED. **SPK-11 must be executed as
   `.\AamBackupSvc` (never as admin)**, on a file whose ACL denies that account, with `EnablePrivilege` called in the
   parent; the spike verdict decides whether OD2 ("back up ACL-denied files") holds or becomes an accepted limitation.
   Nothing in the plan may say "proven" until then.

### s6.13 DiskFreeBytes, SendARP
`DiskFreeBytes(path)`: `GetDiskFreeSpaceExW(path)`; returns `lpFreeBytesAvailableToCaller` as int64 (clamped at
MaxInt64). UNC paths must end in `\` (the function appends one when the path is `\\h\s` exactly). `SendARP(ip)`:
`iphlpapi.SendARP(dest, 0, &mac, &len)`; non-zero -> `ErrNotFound` (not on this subnet / not answering) or the Win32
error; MAC formatted upper-case with colons. Only IPv4 literals; a hostname must be resolved by the caller.

---

## s7 External commands and system calls

| Call | Where | Handling |
|---|---|---|
| `svc.Run`, `mgr.*` (SCM) | s6.1, s6.2 | access denied -> `ErrNotElevated` |
| `icacls`, `netsh`, `schtasks`, `shutdown` via `RunSystemTool` | s6.3 | the only allowed names; exit code returned |
| `CryptProtectData`/`CryptUnprotectData` | s6.4 | `ErrDPAPI` |
| `OpenProcessToken`, `LookupPrivilegeValue`, `AdjustTokenPrivileges`, `LogonUserW`, `LookupAccountName`, `ConvertSidToStringSid` (R3) | s6.12a, s6.5, `VerifyLogon` | error |
| `CreateJobObject`, `SetInformationJobObject`, `AssignProcessToJobObject` | s6.7 | error |
| `ShellExecuteW` | s6.8 | |
| `WNetAddConnection2W`, `WNetCancelConnection2W` | s6.10 | Errno |
| `ReportEventW`, registry write | s6.11 | |
| `LsaOpenPolicy`, `LsaAddAccountRights`, `LsaEnumerateAccountRights`, `NetUserAdd/SetInfo/Del` | s6.12 | |
| `GetDiskFreeSpaceExW`, `SendARP`, `GetComputerNameExW`, `GetUserNameExW`, `RtlGetVersion`, `GetTickCount64`, `OpenProcess`, `TerminateProcess`, `GetAdaptersAddresses` | s6.9, s6.13 | |

No `sc.exe`, no PowerShell, no `taskkill`, no `wmic`.

---

## s8 Config keys and constants used

No config keys (winsys does not import config). Constants passed in by callers or set at startup: `EventSource`,
`ServiceName`, `ServiceAccount`, `TaskName`, `FirewallRule` (03 s9). Constants owned here (PROPOSED-ADD into 03 s9):
`RecoveryDelays` = 1 min, 5 min, 15 min, `FailureResetPeriod` = 24 h, `ToolOutputCap` = 256 KiB, `ToolLimitACL` = 120 s,
`ToolLimitNetsh` = 60 s, `ToolLimitSchtasks` = 60 s, `BootIDTolerance` = 120 s (R3), `ServiceStopWait` default 60 s (setup passes its own),
`ServiceStartPendingHint` = 30 s (26 s6.1).

---

## s9 Logging and events

winsys has no logger; it returns errors and results. Exception: `RunSystemTool` and `ApplyACL` return the command line
data (`ToolResult` plus the argv known to the caller) and callers log events `systool` (INFO: name, exit, elapsed_ms;
never env or output beyond the first stderr line). The Event Log writer is winsys itself (`EventLog`); which ids and
texts are written is decided by callers (03 s12).

---

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| not elevated | mgr/LSA/NetUser/registry calls return `ErrNotElevated` (access denied mapped); callers exit 3 |
| service exists (install) | idempotent reconfigure |
| service not installed (query) | R3: `QueryService` returns `ServiceInfo{State: StateNotInstalled}` with a nil error (watchdog/doctor test the state); `ErrNotInstalled` only from the other functions |
| SCM busy / `ERROR_SERVICE_CANNOT_ACCEPT_CTRL` | returned error; callers retry as they choose |
| tool timeout | `TimedOut`, process tree killed |
| tool missing (cut-down Server Core without `schtasks`?) | `SpawnErr` |
| DPAPI blob from another machine | `ErrDPAPI` (caller maps to AAM-SYS-14) |
| Event Log full / source missing | `EventLog` returns the error, callers ignore it |
| `AssignProcessToJobObject` fails (process already in a job without nesting) | error; rclone package kills the process and fails the pass (SpawnErr `assign`) |
| WNet session errors | raw Errno to the caller (nas maps them) |
| clock jump | no timers except tool/stop waits (monotonic; `time.Since`) |
| runtime disk full | temp XML write for `RegisterTask` fails -> error |
| crash during install | idempotent re-run |

---

## s11 Security notes

- Passwords: only inside API calls (`NetUserAdd`, `NetUserSetInfo`, `CreateService`, `WNetAddConnection2W`); never argv,
  never env, never logged; `RunSystemTool` contract forbids secrets in args.
- `RunSystemTool` allow-list and absolute path prevent PATH hijack when running as SYSTEM or the service account.
- DPAPI machine scope (R3, FIXLIST C, corrected): **any local account** (not only administrators) can decrypt a
  `CRYPTPROTECT_LOCAL_MACHINE` blob. The ONLY control is the NTFS ACL on `secrets.dpapi` / `Root` (no Users, no Everyone);
  the file must never be copied to a location with a weaker ACL (support-bundle never includes it, 24). Test: a non-admin
  local user cannot read the file (INT-WIN-005, doctor row on the ACL).
- `AddAccountRight` allow-list: only `SeServiceLogonRight` and `SeBackupPrivilege`.
- `TerminateProcess` refuses the own pid and pid 0; the watchdog passes the pid of the named service only.
- `RunElevated` shows the standard UAC prompt; no silent elevation.
- ACL builders use SIDs for built-in principals: not affected by localisation, no `Everyone` write ever granted.

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| deciding when to install, which account, which ports, which ACL targets | `setup` (20) |
| service business logic (startup order, stop sequence) | `app` (26) |
| mapping WNet errors to AAM-NAS codes | `nas` (12) |
| content/structure of `secrets.dpapi` | `secrets` (01) |
| watchdog rules, doctor checks | `watchdog`, `doctor` |
| rclone argv, process supervision beyond Job Object | `rclone` (10) |
| any import of project packages | nobody (winsys is a leaf of L1) |
| a logger, config, or DB | callers |

---

## s13 Tests

Unit tests on all OS use pure functions and the untagged `fake.go` (R3); `INT-WIN-*` run on the Windows VM (`-tags integration`),
never on the development PC for service/LSA/user/firewall/task rows (they change the machine). `WNet` and `shutdown`
real-network rows follow 12 s safety rule (no real shutdown from the dev PC).

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| WIN-001 | unit | ACLRootArgv (R3 order) | root `C:\ProgramData\AAM`, SID `S-1-5-21-1-2-3-1001` | exactly 3 argvs in order: `/grant:r` (SYSTEM, Administrators, service SID) THEN `/inheritance:r` THEN `/remove:g`; SIDs only (no account names); path one element | M1 |
| WIN-002 | unit | ACLSourceParentArgv | parent `D:\Data`, SID | `icacls D:\Data /grant *S-1-5-21-...:(AD)` (no `(OI)`/`(CI)`) | M1 |
| WIN-003 | unit | ACLKeyArgv (R3 order) | key path, SID | argv 1 `/grant:r *S-1-5-18:F *S-1-5-32-544:F *<sid>:R`, argv 2 `/inheritance:r` | M1 |
| WIN-004 | unit | ACL path with spaces / unicode | `C:\Program Files\AAM x\ä` | single argv element unchanged | M1 |
| WIN-005 | unit | RunSystemTool allow-list | names `icacls`, `netsh`, `schtasks`, `shutdown`, `cmd`, `..\evil`, `sc` | first four accepted; others `ErrToolNotAllowed` without spawning | M1 |
| WIN-006 | unit | tool path resolution | fake `SystemRoot` | executable = `<root>\System32\<name>.exe`, never PATH | M1 |
| WIN-007 | component | tool timeout | fake process sleeps 5 s, limit 100 ms | `TimedOut`, `Exit -1`, process killed within 1 s | M1 |
| WIN-008 | component | tool output cap | fake writes 1 MiB | stdout length <= cap + trailer | M1 |
| WIN-009 | component | tool exit code and OEM decoding | fake prints OEM bytes `\x84` (cp850 ae) | exit passes; text decoded to UTF-8 | M1 |
| WIN-010 | component | ApplyACL stops at first failure | 2nd argv fails | third not run; error names step 2 and exit | M1 |
| WIN-011 | unit | Protect/Unprotect fake round trip | bytes, empty, 1 MiB | equal after round trip; blob != plain; real-looking blob rejected by fake | M0 |
| WIN-012 | unit | Unprotect corrupt | random bytes | `ErrDPAPI` | M0 |
| WIN-013 | unit | WNet fake | explicit / not explicit | recorded (remote, user, explicit); password not in any error text | M3 |
| WIN-014 | unit | ErrnoOf | `fmt.Errorf("x: %w", syscall.Errno(1326))`, nil, plain error | (1326,true), (0,false), (0,false) | M3 |
| WIN-015 | unit | Job fake | assign 2 fake processes, Close twice | both killed; second Close nil | M1 |
| WIN-016 | unit | HideWindowAttr | on Windows / non-Windows | non-nil with CREATE_NO_WINDOW + HideWindow / nil | M1 |
| WIN-017 | unit | svc adapter status mapping | handler sends StartPending, Running(Accept Stop|Shutdown), StopPending, Stopped(code 5, specific) | adapter forwards exact fields; Stopped carries exit code as service-specific | M1 |
| WIN-018 | unit | svc adapter request mapping | `svc.Stop`, `svc.Shutdown`, `svc.Interrogate`, `svc.Pause` | Stop, Shutdown, Interrogate forwarded; Pause dropped | M1 |
| WIN-019 | unit | svc adapter handler panic | handler panics | Stopped with specific code 8; no process crash | M1 |
| WIN-020 | unit | svc adapter slow handler | handler does not read requests | forwarder never blocks the SCM goroutine (drop with log) | M1 |
| WIN-021 | unit | InstallSpec idempotence (fake mgr) | install twice, then change account | second install no-op; third updates account only | M1 |
| WIN-022 | unit | SetRecovery argument shape | actions 1/5/15 min, reset 24 h, onNonCrash true | passed through unchanged; second identical call writes nothing | M1 |
| WIN-023 | unit | QueryService not installed (R3: one convention) | fake | `ServiceInfo{State: StateNotInstalled}` and nil error; `StartService`/`QueryServiceConfig` of the same name -> `ErrNotInstalled` | M1 |
| WIN-024 | unit | StopService wait | fake goes Stopped after 3 polls / never | nil / timeout error | M1 |
| WIN-025 | unit | RandomPassword | 1000 samples | length 32; each has upper, lower, digit, symbol; all distinct | M1 |
| WIN-026 | unit | Right allow-list | `SeBackupPrivilege`, `SeServiceLogonRight`, `SeRestorePrivilege`, `SeDebugPrivilege` | first two accepted; others `ErrRightNotAllowed` | M1 |
| WIN-027 | unit | CreateLocalUser fake | new, existing, delete absent | created / password set / nil | M1 |
| WIN-028 | unit | FirewallAddArgv | rule, port 8443 | exact netsh argv with `remoteip=localsubnet`; rule name one element; no shell | M1 |
| WIN-029 | unit (all OS) | BuildTaskXML (R3) | TaskSpec every 10 min, boot 5 min, StartBoundary `2026-11-28T09:00:00+05:30`, limit 5 min | UTF-16LE with BOM; XML parses; principal SYSTEM `S-1-5-18`, `IgnoreNew`, `<StartBoundary>` present, repetition `PT10M`, boot delay `PT5M`, `ExecutionTimeLimit PT5M` | M1 |
| WIN-030 | unit | QueryTask parse | XML fixtures: ok, disabled, other user, no boot trigger | fields as expected | M1 |
| WIN-031 | unit | QueryFirewall parse | fixtures: present (English), absent (exit 1) | Exists true/false; fields parsed | M2 |
| WIN-032 | unit | EventLog fake (R3) | id 300 warning, long message; ids 0, 1001, 3000 | recorded; truncated at 30 000; ids outside 1..1000 -> `ErrEventIDRange`, nothing recorded | M1 |
| WIN-033 | unit | ComputerNames fallback | FQDN = NetBIOS | fqdn "" | M1 |
| WIN-034 | unit | BootTime / SameBoot (R3) | two BootTime calls in one process; `SameBoot` of values 60 s apart, 121 s apart, unparsable | identical value (cached); true / false / false | M1 |
| WIN-040 | unit | EnablePrivilege allow-list (R3) | `SeBackupPrivilege`, `SeDebugPrivilege`, `SeRestorePrivilege` | first calls the (fake) token adjust once; others `ErrRightNotAllowed`; `ERROR_NOT_ALL_ASSIGNED` -> `ErrPrivilege` | M1 |
| WIN-041 | unit | right allow-list incl. SID path | AccountSID fake -> argv builders | no builder accepts a non-SID string (`DOMAIN\x` -> panic/err in test) | M1 |
| WIN-042 | unit (all OS) | ParseTaskXML / DecodeOEM / MapServiceStatus run on Linux CI (R3) | fixtures | pass without build tag `windows` (proves the layout of s2) | M1 |
| WIN-043 | unit | Fake satisfies Setup, WNet, Ports (R3) | compile-time `var _ Setup = (*Fake)(nil)` etc. | compiles on every OS | M0 |
| WIN-035 | unit | DiskFreeBytes UNC path normalisation | `\\h\s` / `\\h\s\` | both call with trailing `\` | M3 |
| WIN-036 | unit | TerminateProcess guards | pid 0, own pid | error, nothing killed | M1 |
| WIN-037 | unit | ReadHidden non-console | stdin `secret\r\n` | `secret`; nothing written to out | M1 |
| WIN-038 | unit | no secret in errors | password `Pw!123` into every fake that takes one | no returned error or fake log contains it | M1 |
| WIN-039 | unit | layer rule | `go list -deps` of winsys | imports no project package | M0 |
| INT-WIN-001 | integration (VM) | service lifecycle | install, start, query, stop, delete | states match; install twice no change; recovery actions read back = 1/5/15 min + non-crash flag | M1 |
| INT-WIN-002 | integration (VM) | start type / delayed | install | `QueryServiceConfig` shows Automatic + Delayed; account `.\AamBackupSvc` | M1 |
| INT-WIN-003 | integration (VM) | SCM adapter end to end | test exe via `RunService`: stop request, service-specific exit 5 | Stopped(5) reported; with the failure flag the SCM restarts it (INT-APP-002) | M1 |
| INT-WIN-004 | integration (VM) | Job Object | spawn `cmd /c ping -n 60 127.0.0.1` child tree, `Close` | all processes gone; assign after start window with a grandchild behaviour recorded; job nested inside SCM-started service OK | M1 |
| INT-WIN-005 | integration (VM) | DPAPI machine scope + ACL is the only control (R3) | blob made by `.\AamBackupSvc`, read by SYSTEM, an admin AND a plain non-admin local user (on a copy); moved to another VM; the real `secrets.dpapi` under the Root ACL opened by the non-admin user | SYSTEM + admin + non-admin all `Unprotect` the copy (documented limit); other machine fails `ErrDPAPI`; the non-admin user gets ACCESS DENIED opening the real file | M1 |
| INT-WIN-006 | integration (VM) | ACL on Root | apply argv; read `ACLText` | inheritance off; exact principals; account can create + write, cannot change ACL; Users cannot read | M1 |
| INT-WIN-007 | integration (VM) | source parent create-folder | apply `(AD)` | service account can create folder, cannot create file or delete others | M1 |
| INT-WIN-008 | integration (VM) | LSA rights | add both rights, enumerate, remove | lists match; service logon works with the new account | M1 |
| INT-WIN-009 | integration (VM) | NetUser | create, set password, logon via service start, delete | works; `PasswordNeverExpires` set | M1 |
| INT-WIN-010 | integration (VM) | scheduled task | register, query XML, run now, delete | principal SYSTEM; second instance ignored while running; time limit applies | M1 |
| INT-WIN-011 | integration (VM) | firewall rule | add, show, delete | `remoteip=localsubnet`; show parse works on English and, if available, German Windows | M2 |
| INT-WIN-012 | integration (VM) | Event Log (R3 ids) | register, write ids 100, 101, 190, 200, 300; id 1001 rejected | events appear in Application log with the text; what the Event Viewer shows for the description recorded | M1 |
| INT-WIN-013 | integration (VM pair) | WNet add/cancel | share on the VM; same creds twice; other creds (1219) | success / success / Errno 1219; cancel(force) then ok | M3 |
| INT-WIN-014 | integration (VM) | DiskFreeBytes local + UNC | | matches `Get-PSDrive` within 1 % | M3 |
| INT-WIN-015 | integration (VM) | SendARP | IP of the NAS VM | MAC matches `arp -a` (SPK-20) | M7 |
| INT-WIN-016 | integration (VM) | ComputerNames / OSVersion / BootTime / IsElevated | elevated and normal user | values plausible; BootTime stable over 5 minutes | M1 |
| INT-WIN-017 | integration (VM) | RunElevated | start `aam.exe version` elevated by a non-admin UAC session (manual, owner present) | UAC prompt; process starts; decline returns error | M7 |
| INT-WIN-018 | integration (VM) | RunSystemTool OEM and XML decoding | `schtasks /query /xml`, `icacls` on a folder named `äö` | text decoded correctly | M1 |
| INT-WIN-019 | integration (VM) | not elevated | each mgr/LSA/user call as a normal user | `ErrNotElevated` | M1 |
| INT-WIN-021 | integration (VM) | SeBackupPrivilege as the service account (R3, SPK-11) | run a test exe as `.\AamBackupSvc` service: `PrivilegeEnabled` before/after `EnablePrivilege`; child process inherits it; open a file whose ACL denies the account with and without BACKUP_SEMANTICS | recorded verdict; NOT run as admin; decides OD2 | M3 |
| INT-WIN-020 | integration (VM, owner present) | `shutdown /m` (SPK-18) | covered by INT-NAS-005; only the RunSystemTool path here: `shutdown /a` | exits as expected | M3 |

---

## s14 Mutation-check targets

1. RunSystemTool allow-list (a mutation accepting any name fails WIN-005).
2. ACL builders: removing `/inheritance:r`, granting `(OI)(CI)` on the source parent, SID for Administrators (WIN-001, WIN-002, WIN-003).
3. Recovery flag `FailureActionsOnNonCrash` and delays (WIN-022, INT-WIN-001).
4. svc: service-specific exit code passed through (WIN-017); handler panic -> code 8 (WIN-019).
5. WNet: `explicit=false` passes NULL (WIN-013); 1219 not swallowed (INT-WIN-013); "not connected" on cancel is nil.
6. Right allow-list (WIN-026).
7. TerminateProcess refusing own pid / 0 (WIN-036).
8. Job Close idempotent and kills all (WIN-015, INT-WIN-004).
9. Password never in errors (WIN-038).

---

## s15 UNVERIFIED items and open questions

| Item | Spike / test |
|---|---|
| delayed auto start + recovery on non-crash failures restart after a service-specific exit | INT-WIN-001/003, INT-APP-002 |
| Job Object nesting when the SCM or a parent already placed the process in a job; assign window | INT-WIN-004 (rclone spec INT-RCL-001) |
| DPAPI machine-scope blob readable by SYSTEM (watchdog) and written by the service account | INT-WIN-005 |
| Event Log display of ids 100..300 with `EventCreate.exe` as message file (ids are limited to 1..1000, R3) | INT-WIN-012 |
| `schtasks /query /xml` into a pipe is OEM text with a UTF-16 declaration (R3 handling: strip prolog) | INT-WIN-018 |
| child of the service inherits an enabled `SeBackupPrivilege`; rclone can read an ACL-denied file at all | INT-WIN-021 / SPK-11 (as `.\AamBackupSvc`) |
| `icacls`, `netsh`, `schtasks` output on a localised Windows; parsing uses XML (schtasks) and exit codes where possible | INT-WIN-011, INT-WIN-018 |
| `SendARP` from an elevated installer returns the NAS MAC | SPK-20 (INT-WIN-015) |
| `WNetAddConnection2W` session inherited by the rclone child | SPK-26 (INT-NAS-002) |
| `shutdown /m` as the service identity | SPK-18 |
| backup semantics as `.\AamBackupSvc` with `SeBackupPrivilege` (R3: NOT proven; the earlier spike ran as admin; `EnablePrivilege` s6.12a is required) | SPK-11 must pass as `.\AamBackupSvc` (INT-WIN-021) |
| `RunElevated` from a standard-user shortcut (Start menu) | SPK-30 (referenced by 23 s15) |

PROPOSED-ADD catalogue gaps (items other specs already assume, not yet in 01/03):
- Functions: `ComputerNames`, `BootTime`, `OSVersion`, `IsWindowsService`, `IsElevated`, `CurrentUser`, `ReadHidden`,
  `RunElevated` (23), `SetKeyACL` (17), `DiskFree` alias of `DiskFreeBytes` (07 names it `DiskFree`), `ErrnoOf` (12),
  `ServiceInfo` / `ServiceConfig` / `AccountRights` / `QueryTask` / `QueryFirewall` / `EventSourceRegistered` / `LocalIPv4s` /
  `DHCPEnabled` (19), `TerminateProcess` / `FindServicePid` (18), `HideWindowAttr` (10).
- 01 s4 files `task_windows.go`, `privilege_windows.go`, and the untagged `acl.go`, `task.go`, `parse.go`, `fake.go` (R3; the layout list names `fakes_other.go` and `acl_windows.go` only).
- 03 s9 constants: `RecoveryDelays`, `FailureResetPeriod`, `ToolOutputCap`, `ToolLimitACL`, `ToolLimitNetsh`, `ToolLimitSchtasks`, `BootIDTolerance`.
- 03 s12 Event Log renumbering to 1..1000 (table in s6.11) incl. id 102 "service panic" (recovered handler panic before the handler logger exists; `app` normally logs it). **03 s12 and every spec naming an old id must follow this table (NEEDED FROM OWNER).**
- 28 `layer` map: winsys is a leaf (imports nothing of the project); `secrets -> winsys` already PROPOSED there.
- 17 and 26 call the winsys functions by the names above; where they used other spellings, this file's names are the binding ones.

Questions closed in R3 (were open for Opus):
- Q1 ACL step 3 kept (explicit ACEs on a pre-existing folder survive `/inheritance:r`), s6.5.
- Q2 `BootTime` cached per process + `SameBoot` tolerance 120 s, s6.9 (callers 07/18 must use `SameBoot`).
- Q3 ids limited to 1..1000, renumbering table in s6.11; no message DLL.
- Q4 `SetEventSource` / `SetServiceAccount` startup globals stay (tests reset them).
