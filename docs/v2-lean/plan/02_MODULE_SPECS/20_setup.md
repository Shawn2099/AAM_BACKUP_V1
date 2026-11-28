# 20 internal/setup - `aam install` (first install, idempotent), `--upgrade`, `rollback`, `uninstall`: account, ACLs, firewall, service, watchdog task, secrets, probes

Status: spec rev 1, 2026-11-28 (Sonnet draft for Opus review). Binding references: `00` s4 (prefix `SET`), `01` s2, s4, `03` s3.7, s8.4,
s9 (constants), s10.1, s10.4, s10.5, s10.8, s15, s17 (SPK-11, SPK-20), s18.3, s18.14, `04` s17 (F-SETUP), s18 (F-START), s19 (F-UPGRADE /
F-ROLLBACK), `ERRATA` E-31, OD2, OD3, OD5, H1, H15, H16. Layer L4. Test prefix `SET`.
v1 ground truth: `deploy/04_check_readiness.ps1`, `deploy/06_install_services.ps1`, `deploy/probe_service_account.py` (replaced, not ported).

**Safety rule (00 s5.6, 05 s3):** setup tests never create a real Windows account, service, task, firewall rule or LSA right on the development
PC. Unit and component tests use `testsupport/fakewin` (FW). Integration tests (`INT-SET-*`) run only on the Windows Server 2016 VM. No test
sends a real shutdown or WoL (the shutdown probe only asks the NAS whether `shutdown /m` would be accepted, see s6.9).

---

## s1 Purpose and scope

`internal/setup` implements the verbs `install`, `install --upgrade`, `rollback` and `uninstall` (03 s15; frozen: `install`, `uninstall`).
All installer logic is Go (D13): the Inno script (spec 30) only collects answers, copies files and calls `aam.exe install`.

- **First install** (`install --answers <file>`): read and destroy the answers file, create or update the service account, create the
  `Root` tree with ACLs, write `config.toml` and `secrets.dpapi`, create and migrate the DB, write install settings, run the probes
  (NAS as the service identity first, ARP MAC, shutdown probe), create the Windows objects (Event Log source, firewall rule, service,
  Scheduled Task), start the service, call `doctor`, enqueue the first upload per passing target (F-SETUP steps 1-8).
- **Idempotent:** every step first reads the current state and changes nothing that is already right; a re-run exits 0 and keeps
  `installed_at` and the existing secrets (a re-run without `--answers` re-applies the Windows objects and ACLs only).
- **Upgrade** (`install --upgrade`): F-UPGRADE steps 1-7. **Rollback** (`rollback`): F-ROLLBACK. **Uninstall**: stop and remove the service,
  task and firewall rule, keep data by default (s6.10).
- Ends by calling `doctor` (`doctor.Run`, spec 19) and mapping its result to the printed report and the exit code (s6.8).

Not in scope: the wizard pages and file copying (spec 30), any backup logic, running rclone other than through `doctor` and the NAS probe, MSI,
self-update, automatic rollback (F-UPGRADE step 6 "no automatic rollback"), domain-account creation (a given `DOMAIN\user` is only used).

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `install.go` | `Install`, step runner, step list, exit-code mapping, report text |
| `answers.go` | `Answers`, `ReadAnswers` (read, zero, delete), validation, `ToConfig`, `ToSecrets` (pure parts) |
| `account.go` | `EnsureAccount`, `GrantRights`, random password (`crypto/rand`), `SplitAccount` (pure) |
| `acl.go` | `ApplyRootACL`, `ApplyParentACL`, `ApplyBinACLCheck` |
| `firewall.go` | `EnsureFirewall`, `FirewallName` (pure), `ListenPort` (pure) |
| `service.go` | `EnsureService`, `RemoveService`, `StartService`, `StopService` |
| `task.go` | `EnsureWatchdogTask`, `RemoveWatchdogTask`, task XML (pure) |
| `probes.go` | `ProbeNAS`, `ProbeShutdown`, `DiscoverMAC`, `BroadcastFor` (pure) |
| `upgrade.go` | `Upgrade`, flag handling, `.prev` swap |
| `rollback.go` | `Rollback` |
| `uninstall.go` | `Uninstall` |
| `*_test.go` | `SET-*` |

---

## s3 Public API

```go
type Deps struct {                                   // every side effect injected (tests use fakewin)
    Win     winsys.Setup                             // account, LSA, ACL, SCM, task, firewall, Event Log source, ARP, elevation
    Paths   paths.Paths
    Config  func(ctx context.Context, p paths.Paths) (*config.Config, error)  // config.Load wrapper
    Store   func(ctx context.Context, p paths.Paths) (StoreAPI, error)          // store.Open(CreateIfMissing: true) + Migrate
    Secrets *secrets.Store
    Doctor  func(ctx context.Context, quick bool) ([]doctor.Check, error)
    NAS     NASProbe                                  // WNet connect + list (cloud/nas wrappers), shutdown probe runner
    Enqueue func(ctx context.Context, job, target string) error                 // manual QUEUED row (CLI `run` path)
    Busy    func(ctx context.Context) (busy bool, until time.Time, err error)   // `aam status --busy`
    Now     func() time.Time
    Sleep   func(ctx context.Context, d time.Duration) error
    Prompt  Prompter                                  // upgrade [Wait]/[Install now] decision; nil = non-interactive (--quiet)
    Out     io.Writer
    Log     *slog.Logger
}

type Options struct {
    AnswersPath string  // --answers
    Upgrade     bool    // --upgrade
    Quiet       bool    // --quiet
    NewBinDir   string  // upgrade: folder holding the new aam.exe / rclone.exe (the installer's temp or {app} staging folder)
}

type Result struct {
    Exit   int          // 0, 1, 3 (03 s15)
    Steps  []StepResult // name, state done|unchanged|failed|skipped, detail
    Doctor []doctor.Check
    Report string       // printed text, no secrets
}

func Install(ctx context.Context, d Deps, o Options) Result  // first install or upgrade (o.Upgrade)
func Rollback(ctx context.Context, d Deps) Result
func Uninstall(ctx context.Context, d Deps, keepData, purge bool) Result

// pure helpers (unit-testable)
func SplitAccount(a string) (domain, user string)             // ".\AamBackupSvc" -> (".", "AamBackupSvc")
func GeneratePassword(r io.Reader) (string, error)            // 32 chars, 4 classes guaranteed
func FirewallName(listen string) (name string, port int, err error)  // "AAM Dashboard (TCP 8443)"
func WatchdogTaskXML(exe string, every, bootDelay time.Duration) []byte
func BroadcastFor(ip net.IP, mask net.IPMask) net.IP
func ProbeShutdownRefused(exit int, stderr string) bool       // s6.9
```

Callers: `cli` (`cmd_install.go`, `cmd_uninstall.go`, `cmd_rollback.go`), Inno script via `aam.exe install` (spec 30).

### s3.1 Required from other modules

| Module (spec) | Needed | Used for |
|---|---|---|
| winsys (21), real names | `IsElevated()`; `UserExists(name)`; `CreateLocalUser(name, password, comment)`; `SetLocalPassword(name, password)`; `RandomPassword(n)`; `VerifyLogon(account, password)`; `AddAccountRight(account, right)` / `RemoveAccountRight` / `AccountRights(account)`; `AccountSID(account)`; ACLs as argv lists run by `ApplyACL(ctx, argvs)`: `ACLRootArgv`, `ACLRootRepairArgv`, `ACLSourceParentArgv`, `ACLKeyArgv`, `ACLPrivateDirArgv`, read back with `ACLText(path)`; services: `InstallService(InstallSpec{..., Args, Account, Password, Delayed})` (idempotent, calls `ConfigureService` when it exists), `SetRecovery(name, actions, reset, onNonCrash)`, `StartService`, `StopService(name, wait)`, `DeleteService`, `QueryService`, `QueryServiceConfig`; `RegisterEventSource(name)` / `EventSourceRegistered`; `RegisterTask(TaskSpec)`, `DeleteTask(name)`, `QueryTask(name)`; firewall: `FirewallAddArgv(ruleName, port)`, `FirewallDeleteArgv(ruleName)`, `QueryFirewall(ruleName)` (run through `RunSystemTool`); `SendARP(ip)`; `LocalIPv4s()`; `RunSystemTool(ctx, name, args, limit)`; `RunAs(account, password, exe, args, limit)` (s6.9 probe) | s6.3-s6.9 |
| paths (28) | `Bin`, `Root`, `Config`, `DB`, `Secrets`, `MaintenanceFlag`, `Logs`, `TLS` | all |
| config (01) | `Default() Config`, `Validate(c, env) []Problem`, `Save(ctx, path, old, new, actor, rec, now)` (atomic, `.bak`, 03 s8.4; `old=nil` on first install), `Diff`, key names | s6.4 |
| secrets (01) | `secrets.Open(path, cipher)`, `Store.Create()` (first install), `Store.Set(name, []byte) ([]Warning, error)`, `Store.Snapshot()`, `NewSessionKey()`, `ValidateGCSKey([]byte) (clientEmail, err)` | s6.4 |
| store (02) | `Open(ctx, OpenOptions{Mode: ModeCreate, Root, Now})` (creates and migrates), `db.Write(ctx, func(tx *store.Tx) error)` with `tx.SetSetting` / `GetSetting`, `Close` | settings `admin_hash`, `installed_at`, `baseline_since:<t>`, `first_run:<t>` |
| password (17) | `password.Hash(plain, rnd io.Reader) (string, error)` (Argon2id, 03 s10.9) | `admin_hash` |
| doctor (19) | `Run(ctx, quick)`, `Check{ID, Target, State, Message}` | s6.8 |
| cloud (11), nas (12) | `nas.New(...).Prepare`, `FreeBytes` through `NASProbe`; `MagicPacket` not used here | NAS probe |
| core/runner (07) | `Enqueue` manual occurrence with first-upload state (`deadline_at = now + FirstUploadSessionHours`) | s6.8 step 3 |
| cli (22) | verbs, exit-code mapping 0/1/3, elevation check before `Install` | all |
| app (26) | service honours `FailureActionsOnNonCrashFailures` (exit codes 5-8), writes flag deletion at start | s6.5, s6.6 |
| installer (30) | answers file written to a private temp folder, `{app}` populated | s6.1 |

---

## s4 Data owned

| Item | Access | Rule |
|---|---|---|
| Account `.\AamBackupSvc` | create, update password, grant rights | s6.3 |
| LSA rights `SeServiceLogonRight`, `SeBackupPrivilege` for the service identity | add only (never remove on uninstall `--keep-data`; removed on `--purge` for the account we created) | s6.3 |
| `Root` tree and ACLs | create, set ACL | 03 s10.1 |
| source parent folder ACE | add one ACE (create folders / append data, this folder only) | F34; never changes other ACEs, never touches client data |
| `config.toml`, `secrets.dpapi`, `aam.db` | first install only (never overwritten on re-run, upgrade keeps them) | s6.4 |
| settings `admin_hash`, `installed_at` (first install only), `baseline_since:<target>` | write | 03 s3.7, E-09 |
| `run\maintenance.flag` | write (upgrade, rollback, uninstall), service deletes it at start | 03 s10.4 |
| `Bin\*.prev`, `config.toml.bak` | upgrade writes, rollback reads | 03 s10.1 |
| Event Log source `AamBackup`, firewall rule, service `AamBackup`, task `\AAM\Watchdog` | create, update, delete | 03 s9 |

---

## s5 States and transitions

Install is an ordered list of idempotent steps. Each step has state `todo -> done | unchanged | failed | skipped`; the first `failed` step stops
the run (exit 1) except the probe steps, which only change answers (s6.9). Re-running always starts at step 1.

| Step | Name | Skipped when |
|---|---|---|
| 0 | elevation check | never (not elevated -> exit 3, nothing written) |
| 1 | read answers (zero + delete) | no `--answers` (re-run: use the installed config) |
| 2 | account | `service_account` given and verified (no creation) |
| 3 | files + ACLs | never |
| 4 | config + secrets + DB + settings | no answers (re-run) |
| 5 | probes (NAS, MAC, shutdown) | `nas_enabled=false` |
| 6 | Windows objects (event source, firewall, service, task) | never |
| 7 | start service | already running with the same binary |
| 8 | doctor, first-upload enqueue | never |

---

## s6 Algorithms

### s6.1 Answers (pure parse + destroy), step 1
1. Open `--answers` file, read all bytes into memory.
2. **Before anything else** overwrite the file with zero bytes of the same length, `Sync`, close, delete. A failure to zero or delete is a
   WARN (the data is already in memory) and a line in the report ("answers file could not be deleted: <path>"); it never stops the install.
3. Parse JSON strictly (unknown field -> exit 1, "answers file: unknown field <name>"). Fields: 03 s10.8. Required: `firm_name`,
   `source_mode` (`fy` | `whole_drive`), `source_path`, `gcs_key_path`, `bucket`, `gmail_address`, `gmail_app_password`, `alerts`, `admin_password`.
   `nas_enabled=true` requires `nas_path`. Missing/empty required -> exit 1 listing every problem (not only the first).
4. Derived (never asked): `smtp_host=smtp.gmail.com`, `smtp_port=587`, `sender = gmail_address`, `public_url` from `https://<computer name>:<port>`,
   `nas.wol.mac` (ARP, s6.9), `nas.wol.broadcast` (NIC mask). `gmail_app_password` has spaces stripped (F-SETTINGS step 6).
5. `ToConfig` builds `config.Config` with defaults for every key not in the answers, then `config.Validate`; an error-level problem ->
   exit 1 with the problem (no secret in the message). `ToSecrets` builds `smtp_password`, `gcs_key_json` (read from `gcs_key_path`, validated:
   `type=service_account`, `client_email`, `private_key`), `nas_password`, new `session_key` (32 random bytes).
   The GCS key file the wizard pointed to is **not** deleted or moved by setup (the owner keeps their copy; the installer says so, spec 30).

### s6.2 Elevation, step 0
`Win.IsElevated()` false -> print "Run as administrator", `Exit=3`, no step runs, nothing written (E2E-179).

### s6.3 Account and rights (OD2), step 2
1. `service_account == ""`: account = `.\AamBackupSvc` (03 s9 `ServiceAccount`). `LookupAccount`:
   - missing -> `GeneratePassword` (32 chars from `crypto/rand`, at least one lower, upper, digit, symbol; symbols limited to a set safe for the
     SCM and `net`), `CreateLocalUser(name, pw, UF_DONT_EXPIRE_PASSWD | UF_PASSWD_CANT_CHANGE)`, comment "AAM Backup service account";
   - exists -> **reset** its password to a new random value (the password is only ever stored in the SCM config, so a re-run can always re-sync
     it with the service) and make sure the account is enabled and `PasswordNeverExpires`. Rejected alternative: keep the old password
     (unknown to a re-run).
2. `service_account` given (`DOMAIN\user` or `.\name`): `VerifyLogon(domain, user, service_account_password)`; failure -> exit 1
   "the service account password was not accepted". Setup never creates or changes a given account.
3. `AccountRights(account)`: add only the missing of `SeServiceLogonRight`, `SeBackupPrivilege` (`LsaAddAccountRights`, E-31). `SeRestorePrivilege`
   is not granted (restore writes into a new folder, E-31). No `secedit`, no local-policy export.
4. Never add the account to Administrators. Never grant "Log on locally" or remote logon rights.
5. The account password is held in memory only until step 6 passes it to the SCM; it is never logged, written to disk, put in an argv or placed in
   the report.

### s6.4 Files, ACLs, config, secrets, DB, steps 3-4
1. Create `Root`, `Root\run`, `Root\logs`, `Root\run_logs`, `Root\tls` (existing folders kept).
2. `ApplyRootACL`: remove inheritance, then Full control (object+container inherit) for `SYSTEM` and `BUILTIN\Administrators`, Modify for the
   service identity. Idempotent: `GetACL` compared with the wanted spec; set only on difference. Applied after the folders exist and before any
   file is written, so no file ever inherits a permissive ACL. `Root\tls\server.key` ACL is set by `web` at cert creation
   (03 s10.1); setup only creates the folder.
3. `ApplyParentACL(source.path parent)`: add one ACE for the service identity, "create folders / append data" (`FILE_ADD_SUBDIRECTORY`), applied to
   **this folder only** (no inheritance flags) (F34). Existing ACEs are never removed or reordered. In `whole_drive` mode no parent ACE is needed
   (no FY folder creation) and nothing is changed. If the parent does not exist -> exit 1 "source folder not found". Setup never writes to client
   data other than this one ACE.
4. `Bin` ACL: **checked, not changed** (default Program Files ACL gives read + execute to Users and the service identity); an unexpected deny
   ACE for the service identity -> WARN in the report (doctor repeats the check).
5. First install only (no `config.toml` yet): `config.Save` (atomic, 03 s8.4) of the `ToConfig` result; `secrets.Store.Set` for each secret
   (one atomic rewrite of `secrets.dpapi`, machine-scope DPAPI, 03 s10.5); `store.Open(CreateIfMissing)` + `Migrate`; settings:
   `admin_hash` = `password.Hash(admin_password, crypto/rand.Reader)`, `installed_at = now` (**only when absent**), `baseline_since:<target> = now` for
   each enabled target (E-09). Re-run: `config.toml`, `secrets.dpapi`, `admin_hash`, `installed_at` and `baseline_since` are **kept**; a re-run with
   `--answers` that differs from the installed config does not overwrite it (report "already installed; use Settings or `aam set-secret`").
   Rationale: avoids silently replacing keys and passwords (rule: fail closed, human decides).
6. A secret in `config.toml` is impossible by construction (`ToConfig` has no secret fields); `config.Save` re-validates.

### s6.5 Windows objects, step 6
1. `RegisterEventSource("AamBackup")` (registry key under `Application`, message file = `aam.exe`). Exists -> unchanged.
2. **Firewall** (`firewall.go`): `FirewallName(dashboard.listen)` -> name `AAM Dashboard (TCP <port>)` (default `0.0.0.0:8443` -> port 8443).
   Rule: inbound, allow, TCP, local port = `<port>`, `remoteip=localsubnet`, profiles all, program `Bin\aam.exe`. Query first; equal -> unchanged;
   differing -> update; a rule with the same name on another port (listen changed) is replaced. Outbound traffic (SMTP, GCS, WoL UDP 9)
   needs no rule (E-31).
3. **Service** (`service.go`): name `AamBackup`, display `AAM Backup`, description fixed text, binary `"<Bin>\aam.exe" service` (the verb
   dispatch for service mode is owned by `cli`; the fixed argument is the verb `service`, 03 s15), start type **Automatic (Delayed Start)**, account from step 3 with
   its password, dependencies none (the DB and files are local). Recovery: first failure restart after 1 min, second 5 min, third 15 min,
   reset period 1 day; **`FailureActionsOnNonCrashFailures = true`** (spec 26 s15: service-specific exit codes 5-8 trigger recovery). Exists ->
   `ConfigureService` with the same values (always re-sets the account password, s6.3 step 1). Creating or reconfiguring a running service while
   it runs is refused: stop first (s6.6).
4. **Watchdog task** (`task.go`): path `\AAM\Watchdog`, runs `"<Bin>\aam.exe" watchdog` as `SYSTEM` (highest privileges), triggers: at boot with
   delay `WatchdogBootDelay` (5 min) and a repetition every `WatchdogEvery` (10 min) indefinitely; settings: run on batteries, do not stop on
   battery, start when available, multiple instances = ignore new, execution time limit 10 min. The XML is generated by `WatchdogTaskXML`
   (pure, golden-testable); `UpsertTask` compares the stored XML canonicalised and updates only on difference.
5. Defender exclusions are **not** created (signing + WDSI instead, `GO_ARCHITECTURE` s12; opt-in only by the owner, not by setup).

### s6.6 Start service and flag handling, step 7
1. Install: if the service is stopped, `StartService`; wait up to `ServiceStartWait` (PROPOSED-ADD, 60 s) for `Running` polling every 1 s
   (uses `Sleep`). Not running in time -> step failed (exit 1), report "service did not start; see Event Log and logs\aam-*.jsonl" with the last
   Event Log 190/191 text if present. The service creates the TLS cert on first start (F-START step 8).
2. A leftover `maintenance.flag` is not touched on a first install (none exists); the service deletes it at start.

### s6.7 Upgrade (`install --upgrade`), F-UPGRADE
1. Require elevation. Require an installed system (`config.toml` and service exist) else exit 1 "nothing to upgrade; run install".
2. Write `run\maintenance.flag` `{"purpose":"upgrade","created_at":now,"by":<user>}` atomically.
3. `Busy()`: busy and interactive -> `Prompt.Upgrade(until)`: **Wait** polls `Busy` every `UpgradeBusyPoll` (PROPOSED-ADD, 30 s) until idle,
   then (G-18) rewrites the flag with a fresh `created_at`; **Install now** continues. `--quiet` (no prompt) behaves as **Wait** (the
   safe choice; the installer's silent mode never interrupts a backup). A busy poll error -> treated as busy.
4. `StopService` (the service writes the RUNNING row ABANDONED `upgrade` because the flag says so) and wait for `Stopped` up to
   `StopGrace + 30 s`; still running -> exit 1, flag left (expires after `MaintenanceFlagMaxAge`), report.
5. Rename `Bin\aam.exe` -> `aam.exe.prev` and `Bin\rclone.exe` -> `rclone.exe.prev` (an existing `.prev` is replaced), copy
   `config.toml` -> `config.toml.bak`.
6. Copy the new `aam.exe` and `rclone.exe` from `NewBinDir` to `Bin` (write to `<name>.new`, fsync, rename; on a failed copy the `.prev` files
   are renamed back and the service is started with the old binaries: exit 1). `THIRD_PARTY_LICENSES.txt` is copied likewise.
7. Re-apply steps 3 (ACLs), 6 (event source, firewall, service config, task) idempotently; the account password is **not** reset on upgrade
   (the SCM entry keeps it; `ConfigureService` is called without changing the password; `service_account` in the config path is not re-asked).
   Rejected alternative: reset on every upgrade (needlessly breaks a given domain account).
8. `StartService` (F-START migrates with `aam.pre-<NNN>.db`, sweeps with purpose `upgrade`, deletes the flag at step 7). Then
   `doctor.Run(quick=true)`; the result is printed, **no automatic rollback**. Exit 0 when the service runs, 1 when it does not start.

### s6.8 Doctor and first upload, step 8 (F-SETUP step 8)
1. `doctor.Run(ctx, false)` (full). Print every check (id, state, message).
2. For each enabled target T whose checks are all `PASS` or `WARN`: `Enqueue("backup", T)` (a manual occurrence; the target is in first-upload state
   because no good run exists past `baseline_since`, so `deadline_at = now + FirstUploadSessionHours`). A target with any `FAIL`: no enqueue; the
   nightly schedule still runs it; the report lists the failing checks and names `aam doctor`.
3. **Exit code (resolves the open point in 04 s17 step 8):** PROPOSED-ADD `0` when the install steps all succeeded, whatever the doctor result
   (a failing doctor is reported on screen, because the installation itself is complete and the wizard must not roll anything back); `1` only for a
   failed install step (s5). The printed last lines state "Backups are not protecting <target> yet" for each failing target. Alternative (Opus to
   decide): exit 1 on a failing doctor.
4. Upgrade: doctor runs `--quick` (F-UPGRADE step 6), no enqueue.

### s6.9 Probes, step 5 (`probes.go`) - only when `nas_enabled`
1. **NAS as the service identity (OD3):** `nas.Prepare` with `Username=""` run **as the service account** (setup spawns a short helper process
   `aam.exe probe-nas` under the account via `winsys.RunAs(account, password)`; PROPOSED-ADD hidden verb of `cli`, not frozen, not in 03 s15).
   Success -> `nas.username` stays `""`. `AAM-NAS-03` (access denied, wrong credentials) -> the answers must carry `nas_username` and
   `nas_password`; if absent, install exits 1 "the NAS refuses the service account; provide a NAS user" (the wizard asks then, spec 30
   page 8) - on the re-run with the NAS user: probe again with explicit credentials; success -> `nas.username` written, `nas_password` stored.
   Another NAS fault (unreachable, bad path) -> WARN in the report, config kept (doctor shows the same check later). No wake attempt is made
   if the NAS is off (the probe only does the port check; "NAS is off" -> WARN, MAC unknown, see 3).
2. **Free space and share list** are not probed (doctor does that).
3. **ARP MAC (SPK-20):** if `nas.wol.mac` empty: resolve the NAS host to IPv4 (`LookupIP`), `SendARP`; success -> `nas.wol.mac`; the broadcast
   `nas.wol.broadcast = BroadcastFor(local ip on the same subnet, mask)`. Failure (NAS off, other subnet) -> `nas.wol.enabled=false`,
   report "NAS did not answer; Wake-on-LAN is off until you set the MAC in Settings"; install not failed.
4. **Shutdown probe (H16):** `RunSystemTool("shutdown", ["/m", "\\\\<host>", "/s", "/t", "0", "/c", "aam-probe"], ...)` is **never** run (it
   would power the NAS off). Probe instead with the harmless pair `shutdown /m \\<host> /a` (abort a pending shutdown): exit 1116
   (`ERROR_NO_SHUTDOWN_IN_PROGRESS`, "unable to abort ... no shutdown in progress") means the remote shutdown service is reachable and the
   identity is accepted -> `nas.shutdown_after_backup` stays as answered. Exit 5 (access denied), 53 (path not found), 1722 (RPC unavailable) or a
   spawn error -> `ProbeShutdownRefused` true -> `nas.shutdown_after_backup=false`, report "this NAS cannot be shut down remotely; it will stay
   on". UNVERIFIED (SPK-18, SPK-27): the exit code table of `/a` against a Windows Server 2016 and a non-Windows NAS.
5. **NAS write canary (tests SET-110..114):** after step 1 succeeded (the connection exists as the identity that will
   run the backups) create `<nas.path root>\.aam-install-canary-<random8>.tmp` (a few bytes), read it back, delete it. It never touches, lists
   for deletion or overwrites any existing name; the name is unique and carries a prefix no data file has. Delete failure after a successful
   create -> WARN naming the leftover file (the operator may remove it); nothing else is attempted. Create failure: access denied / read-only
   share -> `AAM-NAS-03` ("NAS refused ... may no longer write to {dest}"; install exits 1 only when `nas_enabled` was answered yes AND no
   NAS user can be offered, as in step 1); share or path not found, network drop -> `AAM-NAS-07`; not reachable -> `AAM-NAS-01` (WARN, NAS off
   rule of step 5). Runs through `nas` (12) `Prepare` + a small `winsys`/`os` create-delete, never through `rclone`. Skipped when
   the NAS is off (degrades to WARN).
6. **GCS auth probe:** with the cloud spec (11) `Prepare` (key from the decrypted answers/secrets) and the bundled `rclone.exe` run
   `lsjson` on the marker folder `<cloud root>` with `--max-depth 1` (read/list check, 03 s13 row 4 style) and then the zero-byte marker
   write `copyto` of an empty `install-probe.json` to `<cloud root>/.aam-install-probe` using row 14 (`--gcs-no-check-bucket`) followed by
   `deletefile` of that same object (delete needs `objectAdmin`; a delete failure is a WARN naming the object, a write failure is the fault).
   Never uses `sync`, never touches data objects, never lists beyond depth 1. Faults: key unreadable/invalid -> `AAM-CLD-04`; Google refused
   the login -> `AAM-CLD-03`; list ok but write refused (missing role) -> `AAM-CLD-05`; bucket missing -> `AAM-CLD-06`; account/quota -> `AAM-CLD-07`;
   no internet -> `AAM-CLD-01`; TLS inspection -> `AAM-CLD-02`. A failing GCS probe is an install FAIL for the cloud target (exit 1, nothing
   enqueued in step 8) because the cloud target is mandatory; the report names the fault code and the dashboard Settings page.
7. All probes need the NAS to be on (the GCS probe needs only the internet). When the NAS is off at install time every probe step degrades as above, with a clear report; the owner
   re-runs install or sets values in Settings.

### s6.10 Uninstall (`uninstall [--keep-data] [--purge]`)
1. Require elevation. `--keep-data` defaults to true; `--purge` implies `keep-data=false` (flag conflict `--keep-data --purge` -> usage exit 2).
2. Write `maintenance.flag` `{"purpose":"uninstall",...}` (the watchdog and the tick stand still).
3. Stop the service (F-STOP, running row ABANDONED `stop`), wait up to `StopGrace + 30 s`. Delete service `AamBackup`. Delete the task
   `\AAM\Watchdog` **before** the service so the watchdog cannot restart it. Delete the firewall rule. Unregister the Event Log source
   (events stay readable as raw text; PROPOSED-ADD: keep the source when `--keep-data`, so past entries still resolve their text).
4. Default (**keeps data**): `Root` (config, secrets, DB, run logs, TLS) stays untouched; the service account and its LSA rights stay; the
   account is left as is, not disabled (a reinstall re-syncs its password, s6.3). `Bin` files are removed by the Inno uninstaller
   (spec 30), not by setup; `aam uninstall` run by hand leaves `Bin` in place (it cannot delete the running exe).
5. `--purge` (never the default, requires `--yes` or an interactive typed confirmation "DELETE"; the Inno uninstaller never passes it): delete
   `Root` entirely, remove the account `.\AamBackupSvc` **only if** its comment equals the setup marker comment (we created it), remove the LSA
   rights of that account. Never deletes the source folder, the GCS bucket, the NAS mirror, `_versions` or the restore folder `RestoreRoot`.
6. The maintenance flag lives under `Root`; it is deleted last when `Root` is purged, else left (ignored after `MaintenanceFlagMaxAge`).
7. Exit 0; a failed step -> exit 1 after trying the remaining steps (uninstall is best effort, each failure listed).

### s6.11 Rollback (`rollback`), F-ROLLBACK
Require elevation and the existence of `aam.exe.prev` (else exit 1 "nothing to roll back to"). Flag `purpose=rollback`; stop service;
swap current -> `*.new-discard`, `*.prev` -> current for `aam.exe` and `rclone.exe`; restore `config.toml.bak` over `config.toml` **only when**
the upgrade changed the config schema (`schema_version` of `.bak` != current) - otherwise leave the config; start the service; wait for Running.
The old binary refusing the DB (exit 5/6 + Event Log 191) -> report failure and "use aam.pre-<NNN>.db, see docs/runbooks/upgrade-rollback.md", exit 1.

---

## s7 External commands and system calls (all through `winsys`)

`NetUserAdd` / `NetUserSetInfo`, `LogonUser`, `LsaAddAccountRights`, `SetNamedSecurityInfo`, SCM (`CreateService`, `ChangeServiceConfig(2)`,
`StartService`, `ControlService`), Task Scheduler COM or `schtasks /create /xml` (decision belongs to winsys spec 21; setup only passes XML),
Windows Firewall COM `INetFwPolicy2` (or `netsh advfirewall`, same remark), Event Log source registry key, `SendARP`, `shutdown.exe /m ... /a`
(abort probe), file operations. No PowerShell, no `secedit`, no `icacls.exe` (E-31 / D11: API calls, so there is no argv quoting problem and
no locale-dependent output parsing).

---

## s8 Config keys and constants used

`ServiceName`, `ServiceDisplay`, `ServiceAccount`, `TaskName`, `FirewallRule`, `EventSource` (03 s9); `WatchdogEvery`, `WatchdogBootDelay`,
`MaintenanceFlagMaxAge`, `StopGrace`, `FirstUploadSessionHours`; keys `dashboard.listen`, `source.mode`, `source.path`, `nas.*`, `healthcheck_url`
(wizard-prefilled for managed clients, OD5: answers file field). PROPOSED-ADD constants: `ServiceStartWait` = 60 s, `UpgradeBusyPoll` = 30 s,
`ServiceRecovery` = 1 / 5 / 15 min + reset 1 day, `PasswordLength` = 32.

---

## s9 Logging and events

Setup logs through `slog` into `Root\logs\aam-*.jsonl` once `Root` exists (before: stdout only). Events: `setup_step` (`step`, `state`, `detail`),
`setup_account`, `setup_acl`, `setup_service`, `setup_task`, `setup_firewall`, `setup_probe`, `setup_upgrade`, `setup_rollback`, `setup_uninstall`.
No password, key or secret in any field or in the printed report (redaction test SET-050). Event Log: 1000/1001 are written by the service, not
by setup.

---

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| not elevated | exit 3, nothing written |
| answers file unreadable / invalid | exit 1, file zeroed anyway if it could be read |
| crash or power loss mid-install | re-run is safe: every step is idempotent; secrets and config written atomically; a half-created account/service is detected and finished |
| disk full | the failing write step reports; exit 1; no partial `config.toml` (atomic rename) |
| clock | `installed_at` uses `Now`; a wrong clock is reported by doctor (clockcheck), not by setup |
| account creation refused (password policy) | exit 1 with the Windows message; the random password uses 4 classes and 32 chars to satisfy Windows policy; domain-joined policy that still refuses -> person must supply a service account |
| service start fails (bad account right, config invalid) | exit 1, Event Log/log hint (s6.6) |
| NAS off during install | probes degrade (s6.9), install continues |
| upgrade: `.prev` rename fails (file locked) | abort before copying; service restarted with old files; exit 1 |
| upgrade: new files copy fails midway | `.prev` restored, service started, exit 1 |
| upgrade started while busy and `--quiet` | waits (never interrupts) |
| Defender quarantines `aam.exe` | out of scope (signing, spec 30) |
| two installers at once | refused by a named mutex `Global\AamSetup` (PROPOSED-ADD) -> exit 1 "another setup is running" |

---

## s11 Security notes

- The answers file contains passwords: zeroed + deleted first (s6.1), held only in memory afterwards; the Inno side writes it into a private temp
  folder (spec 30).
- The service account has only logon-as-service and backup privilege (least privilege, E-31), a 32-char random password known only to the SCM.
  Residual: `SeBackupPrivilege` lets the service read any file on the box (required by OD2 to back up ACL-denied files; SPK-11).
- No ACL changes on client data except the single create-folder ACE on the source parent (this folder only); whole_drive mode changes none.
  Any fallback that rewrites ACLs on client data requires the owner's explicit go (GO_ARCHITECTURE s12).
- `Root` ACL: inheritance removed so DPAPI blob, DB and key files are not readable by Users.
- The uninstall never deletes client data, the mirror or the cloud.

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| wizard pages, file copying, signing, uninstaller UI | `installer/aam.iss` (30) |
| doctor checks themselves | `doctor` (19) |
| cert generation | `web` (17) |
| service run loop, exit codes 5-8 | `app` (26) |
| watchdog logic | `watchdog` (18) |
| first-upload scheduling logic and state | `core/runner` (07) |
| config schema, secret storage format | `config` / `secrets` (01) |
| low-level API wrappers | `winsys` (21) |

---

## s13 Tests

Fakes: `testsupport/fakewin` (FW: account, LSA, ACL, SCM, task, firewall, ARP, shutdown, elevation), `tempenv`, `fakeclock`, `fakerclone`.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| SET-001 | component | not elevated | `IsElevated=false` | exit 3; no FW call except the elevation query; no file in `Root` | M1 |
| SET-002 | component | answers zeroed first | valid file; FW fails at account step | file gone; before the first FW mutation the file had been overwritten with 0x00 (FW records file state at call time) | M1 |
| SET-003 | unit | answers parse strict | unknown field / missing required (3 of them) | exit 1; message lists all three; no secret in message | M1 |
| SET-004 | unit | answers derived values | gmail address, `gmail_app_password` with spaces `abcd efgh ijkl mnop` | sender = gmail; smtp 587; password without spaces | M1 |
| SET-005 | component | answers file undeletable | read-only file | WARN + report line; install continues | M1 |
| SET-010 | unit | GeneratePassword | 1000 draws with a seeded reader | length 32; each has lower, upper, digit, symbol; no two equal | M1 |
| SET-011 | unit | SplitAccount | `.\AamBackupSvc`, `PC\u`, `DOM\u`, `u` | per row; plain `u` = local | M1 |
| SET-012 | component | account created | account missing, `service_account=""` | `CreateLocalUser` once with `PASSWD_NEVER_EXPIRES`; rights `SeServiceLogonRight`, `SeBackupPrivilege` added; no other right | M1 |
| SET-013 | component | account exists | account present, rights present | password reset, no right call (unchanged), no create | M1 |
| SET-014 | component | given domain account | `DOM\svc` + password OK / wrong | no create; rights added / exit 1 on bad password | M1 |
| SET-015 | component | right already present | rights list holds both | no `AddAccountRight` call | M1 |
| SET-016 | component | password never leaks | full install run | account password absent from log, report, stdout, FW file writes; present only in `ConfigureService` call | M1 |
| SET-020 | component | Root ACL spec | fresh | `SetACL(Root)`: inheritance removed, Full SYSTEM + Administrators, Modify service identity; applied before `config.toml` written (call order) | M1 |
| SET-021 | component | ACL idempotent | run twice | second run no `SetACL` call | M1 |
| SET-022 | component | source parent ACE | fy mode | exactly one ACE added: `FILE_ADD_SUBDIRECTORY`, no inheritance flags; no other ACE changed | M1 |
| SET-023 | component | whole_drive | mode whole_drive | no parent ACL call | M1 |
| SET-024 | component | source parent missing | path not existing | exit 1 "source folder not found" | M1 |
| SET-025 | component | Bin deny ACE | FW ACL has deny for service identity | WARN, install continues | M1 |
| SET-030 | component | config + secrets + DB written | answers complete | `config.toml` validates; `secrets.dpapi` has 4 names; DB at newest migration; settings `admin_hash` verifies the password; `installed_at` set | M1 |
| SET-031 | component | no secret in config | | `config.toml` text has none of the 4 secret values | M1 |
| SET-032 | component | re-run keeps | second install with other answers | `installed_at`, `admin_hash`, secrets, config unchanged; exit 0; report says "already installed" | M1 |
| SET-033 | component | baseline per target | cloud + nas enabled / cloud only | `baseline_since:cloud` (+ `:nas`) = now; none for disabled | M1 |
| SET-034 | component | GCS key invalid | JSON without `private_key` | exit 1, key not stored | M1 |
| SET-035 | component | invalid config | schedule garbage | exit 1 with problem; nothing in `Root` except folders; no service created | M1 |
| SET-040 | unit | FirewallName | `0.0.0.0:8443`, `:9443`, `127.0.0.1:80`, bad | `AAM Dashboard (TCP 8443)`, `(TCP 9443)`, `(TCP 80)`, error | M1 |
| SET-041 | component | firewall rule | fresh | inbound allow TCP 8443, `remoteip=localsubnet`, all profiles, program path | M1 |
| SET-042 | component | firewall idempotent / port changed | same / listen 9443 | unchanged / old rule removed, new created | M1 |
| SET-043 | component | service config | fresh | name `AamBackup`, display `AAM Backup`, delayed auto start, account, recovery 1/5/15 min, reset 1 day, `FailureActionsOnNonCrashFailures=true`, binary path quoted | M1 |
| SET-044 | component | service exists | existing equal | `ConfigureService` still called with new password; no `CreateService` | M1 |
| SET-045 | unit | WatchdogTaskXML golden | defaults | equals `testdata/setup/watchdog_task.xml`: SYSTEM, highest, boot delay PT5M, repetition PT10M, ignore new instance | M1 |
| SET-046 | component | task idempotent | run twice | second run no `UpsertTask` write | M1 |
| SET-047 | component | event source | fresh / present | registered / unchanged | M1 |
| SET-048 | component | start timeout | FW service never reaches Running | exit 1 after `ServiceStartWait` (fake clock); hint text present | M1 |
| SET-049 | component | step order | full install | call order: elevation, answers, account, folders+ACL, config/secrets/DB, probes, event source, firewall, service, task, start, doctor | M1 |
| SET-050 | unit | report redaction | install with passwords `Pw!1` | none of the answer secrets in `Result.Report` or log lines | M1 |
| SET-051 | component | install mutex | second concurrent `Install` | exit 1 "another setup is running" | M1 |
| SET-060 | component | doctor all pass, enqueue | cloud + nas pass | `Enqueue(backup, cloud)` and `(backup, nas)`; exit 0 | M1 |
| SET-061 | component | doctor fails one target | nas checks FAIL | only cloud enqueued; report names nas failure; exit 0 (PROPOSED-ADD rule); last-lines text present | M1 |
| SET-062 | component | doctor fails install step | step 6 failed | exit 1; doctor not run | M1 |
| SET-070 | component | NAS ok as service identity | WNet ok | `nas.username` stays `""`; `nas_password` not stored | M3 |
| SET-071 | component | NAS needs own user | service identity NAS-03, answers carry user | probe again with explicit; `nas.username` + `nas_password` stored | M3 |
| SET-072 | component | NAS refuses, no user given | NAS-03, no user in answers | exit 1 "provide a NAS user" | M3 |
| SET-073 | component | ARP ok | SendARP returns MAC; NIC 192.168.1.20/24 | `nas.wol.mac` set; broadcast `192.168.1.255` | M3 |
| SET-074 | component | ARP fails | no answer | `wol.enabled=false`, report line; exit 0 | M3 |
| SET-075 | unit | BroadcastFor | 192.168.1.20/24, 10.0.5.7/16, 172.16.1.1/20 | `.255`, `10.0.255.255`, `172.16.15.255` | M3 |
| SET-076 | unit | ProbeShutdownRefused | exits 1116, 5, 53, 1722, spawn error, 0 | false, true, true, true, true, false (0 = unexpected: treated as accepted, WARN) | M3 |
| SET-077 | component | non-Windows NAS (E2E-178) | FW `/a` refused | `nas.shutdown_after_backup=false`; report text | M3 |
| SET-078 | component | the real shutdown never sent | any probe path | FW saw no `/s` argv | M3 |
| SET-079 | component | NAS off at install | port 445 closed | probes degrade, install exit 0 | M3 |
| SET-110 | component | NAS canary ok | share writable (FW fake share) | temp file created with the unique `.aam-install-canary-` name, read back, deleted; share listing identical before/after | M3 |
| SET-111 | component | NAS canary never touches data | share with 100 existing files incl. a file named like the canary prefix | no existing file changed or deleted (FW recorder: only the one new name written/removed) | M3 |
| SET-112 | component | NAS canary denied | create returns access denied | `AAM-NAS-03`; with no NAS user in answers install exit 1 "provide a NAS user" | M3 |
| SET-113 | component | NAS canary path error / delete fail | create returns path not found; create ok + delete fails | `AAM-NAS-07`; WARN naming leftover file, exit 0 | M3 |
| SET-114 | component | NAS canary skipped NAS off | port 445 closed | no create attempted; WARN | M3 |
| SET-115 | component | GCS probe ok | fakerclone: lsjson ok, copyto ok, deletefile ok | probe PASS; the marker-write argv is row 14; no `sync`/`copy` of data argv recorded | M3 |
| SET-116 | component | GCS probe list refused | fakerclone fixtures for bad key / 401 / bucket 404 / 403 on write / quota / network / TLS | `AAM-CLD-04` / `-03` / `-06` / `-05` / `-07` / `-01` / `-02`; install exit 1, no enqueue for cloud | M3 |
| SET-117 | component | GCS probe delete fails | write ok, deletefile 403 | WARN naming the object; install continues | M3 |
| SET-118 | unit | probes never touch data | argv recorded in SET-115/116 | only `lsjson`, `copyto` (marker path), `deletefile` (marker path) | M3 |
| SET-080 | component | upgrade idle | installed, not busy | flag written; stop; `.prev` x2; `.bak`; new files; re-apply; start; quick doctor; exit 0 | M7 |
| SET-081 | component | upgrade busy, Wait | Busy true x3 then false | polls 30 s steps (fake clock); flag rewritten with fresh `created_at` before stop | M7 |
| SET-082 | component | upgrade busy, Install now | Prompt returns install-now | stop immediately | M7 |
| SET-083 | component | upgrade `--quiet` busy | no Prompt | waits, never stops while busy | M7 |
| SET-084 | component | upgrade copy fails | new file copy error | `.prev` renamed back; service started; exit 1 | M7 |
| SET-085 | component | upgrade no install | no config | exit 1 "nothing to upgrade" | M7 |
| SET-086 | component | upgrade keeps data | | config, secrets, DB, `installed_at` unchanged; account password not reset | M7 |
| SET-087 | component | upgrade stop timeout | service never stops | exit 1; flag left | M7 |
| SET-090 | component | rollback ok | `.prev` present | files swapped; start Running; config untouched when schema same | M7 |
| SET-091 | component | rollback config restore | `.bak` schema differs | `config.toml` restored | M7 |
| SET-092 | component | rollback no prev | | exit 1 | M7 |
| SET-093 | component | rollback refused by DB | FW service exits 5 | exit 1, runbook hint | M7 |
| SET-100 | component | uninstall keep data | default | task deleted before service; service, firewall deleted; `Root` intact; account + rights intact | M7 |
| SET-101 | component | uninstall purge | `--purge --yes` | `Root` gone; account removed only when created by us | M7 |
| SET-102 | component | purge given account | `DOM\svc` | account untouched | M7 |
| SET-103 | component | purge without confirm | no `--yes`, non-interactive | exit 1, nothing deleted | M7 |
| SET-104 | unit | flag conflict | `--keep-data --purge` | exit 2 | M7 |
| SET-105 | component | uninstall never touches client data | purge | source folder, FW restore root untouched (FW file recorder) | M7 |
| SET-106 | component | uninstall partial failure | firewall delete fails | other steps still run; exit 1; failures listed | M7 |
| INT-SET-001 | integration (VM) | real account + rights | fresh VM, `aam install` | account exists, rights via `secpol` export contain both, service logs on | M1 |
| INT-SET-002 | integration (VM) | service runs as the account | | Event Log 1000; `Root` writable, `Bin` not | M1 |
| INT-SET-003 | integration (VM) | re-run idempotent | install twice | 2nd run changes nothing; SCM config same | M1 |
| INT-SET-004 | integration (VM) | SCM recovery after exit 9 (restart request) | request restart | service back Running within 2 min (links INT-APP-002) | M5 |
| INT-SET-005 | integration (VM) | firewall scope | | `netsh advfirewall` shows rule, remote scope = local subnet | M1 |
| INT-SET-006 | integration (VM) | watchdog task fires | | task runs as SYSTEM every 10 min; `watchdog-*.jsonl` written | M1 |
| INT-SET-007 | integration (VM) | backup semantics as account (SPK-11) | DENY ACE test folder | file read by rclone (mandatory, OD2) | M3 |
| INT-SET-008 | integration (VM) | ARP + shutdown abort probe (SPK-20, SPK-18) | Windows NAS VM on / off | MAC found; `/a` exit 1116 | M7 |
| INT-SET-011 | integration (trial box, test prefix) | real NAS canary + GCS auth probe | install probes on the trial NAS share and the test bucket prefix | canary created/removed; probe marker written/removed; bad key -> `AAM-CLD-03/04`, read-only share -> `AAM-NAS-03` | M3 |
| INT-SET-009 | integration (VM) | upgrade + rollback real | two builds | per F-UPGRADE / F-ROLLBACK | M7 |
| INT-SET-010 | integration (VM) | uninstall keep data / purge | | per s6.10; reinstall after keep-data finds the old DB and re-syncs account password | M7 |

---

## s14 Mutation-check targets

1. Answers zeroing before any other step (SET-002); moving it after the account step must fail.
2. Account rights set exactly `SeServiceLogonRight` + `SeBackupPrivilege` (adding `SeRestorePrivilege`, SET-012).
3. `installed_at` written only when absent (SET-032).
4. Parent ACE no inheritance (SET-022) and only in fy mode (SET-023).
5. Uninstall default keeps `Root` (SET-100); `--purge` requires confirmation (SET-103); account removed only when we created it (SET-101/102).
6. Upgrade waits while busy in quiet mode (SET-083); `.prev` restored on a failed copy (SET-084).
7. Task deleted before service on uninstall (SET-100).
8. Shutdown probe never sends `/s` (SET-078).

---

## s15 UNVERIFIED items and open questions

| Item | Spike / test |
|---|---|
| backup semantics (ACL-denied file) as `.\AamBackupSvc` | SPK-11 (M3, mandatory), INT-SET-007 |
| `shutdown /m \\host /a` exit codes against Windows and non-Windows NAS (probe design, s6.9) | PROPOSED-ADD spike SPK-27, with SPK-18 |
| `SendARP` from the elevated installer | SPK-20, INT-SET-008 |
| SCM `FailureActionsOnNonCrashFailures` restarts after exit 5-8 | INT-APP-002, INT-SET-004 |
| API route for task and firewall (COM vs `schtasks` / `netsh`) | winsys spec 21 (setup only passes the XML / spec) |
| domain policy refusing a local account creation | VM test with a domain-joined case (not planned) |

Open questions (for Opus):
- Q1: exit code when `doctor` fails (s6.8 step 3: proposed 0 plus loud report). 04 s17 leaves it open.
- Q2: re-run with `--answers` on an installed system keeps the old config (s6.4 step 5). Alternative: apply the new answers. Kept the safe form.
- Q3: the helper verb `probe-nas` (s6.9) is not in the frozen verb list (03 s15); alternative: do the NAS probe with the installer's own
  elevated token via `WNetAddConnection2W` using the account's explicit credentials (not identical to the service logon session).
- Q4: uninstall keeps the Event Log source when data is kept (PROPOSED-ADD).

PROPOSED-ADD catalogue gaps (for 03): constants `ServiceStartWait`, `UpgradeBusyPoll`, `ServiceRecovery`, `PasswordLength`; named mutex
`Global\AamSetup`; hidden verb `probe-nas` (Q3); `aam uninstall --yes`; setup marker comment text on the account; a `testdata/setup/watchdog_task.xml`
golden; SPK-27 (shutdown abort probe exit codes); service-mode verb argument `service` documented in 03 s15 (setup needs the exact SCM binary path).
