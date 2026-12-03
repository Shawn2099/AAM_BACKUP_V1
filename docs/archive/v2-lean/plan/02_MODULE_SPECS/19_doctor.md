# 19 internal/doctor - readiness checks (quick and full), used by `aam doctor`, setup, support bundle and upgrade

Status: spec rev 1, 2026-11-28. Binding references: `00` s4-s5, `01` s4 (doctor files), `03` s15 (`doctor` verb, exit
codes), s9, s10, `04` s17 (F-SETUP step 8), s19 (upgrade step 6), H16, LA8, LA9, `02/11_cloud` s1, `02/12_nas` s1 and
s12, `02/22_cli` s3.1/s6.1, `02/24_support` s6, `07` M2.7, LIVE-36, C-DOC, V3 s5, s7.1, s8 (TLS, fixed IP), s10.
Layer L4 (lowest of L4: imported by `setup`, `support`, `cli`). Test prefix `DOC`.

---

## s1 Purpose and scope

`doctor` answers one question without changing anything: "can this box run backups right now, and if not, what exactly
is wrong and what should the person do?" It runs a fixed list of checks and returns one result per check:
PASS, WARN, FAIL or SKIPPED, each with a one-line detail.

Two modes (03 s15 `--quick`):
- **quick** (`quick=true`): local checks only; no network I/O, no SMB, no writes, finishes in a few seconds. Used by
  `aam install --upgrade` (shown after the service restart, F-UPGRADE step 6) and by `support-bundle` (24 s6 step 3).
- **full** (`quick=false`): quick checks plus the network checks (GCS reachability and access, SMTP login,
  NAS port/connect/free space/shutdown capability, clock vs Google, healthcheck URL). Used by `aam doctor` and by setup
  at the end of install (F-SETUP step 8; per-target results decide whether the first upload is enqueued).

Doctor never starts a backup, never writes to the source, the mirror, the bucket or the DB (read-only; DB opened
ModeTool and only read), never sends a mail (mail-test is a separate verb), never starts the service and never changes settings.
It is a diagnostic; failing checks never stop the service.

**Read-only rule with ONE named exception (R3 G):** doctor writes nothing except the probe file named
`.aam-install-probe` (constant `doctor.ProbeObjectName`; `setup` (20) uses the same constant for its GCS probe, so there is one name
and one rule). It is written and deleted at once, in exactly two places: (1) row 23 `gcs_role`: `<bucket>/<prefix>/.aam-install-probe`;
(2) row 38 `nas_versions_parent` (whole_drive only): `<parent of nas.path>\.aam-install-probe`. Nothing else is ever written.
On a versioned bucket the deleted probe leaves one noncurrent generation; accepted and documented.

Exit code (03 s15, 22 s6.1): 1 when any check is FAIL, else 0. WARN and SKIPPED never fail the run.

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `doctor.go` | `Check`, `Result`, `Run`, `Deps`, runner with per-check timeout, ordering, panic recovery, target tags |
| `checks_local.go` | config, secrets, DB, paths and ACL, disk, source, rclone binary, clock offline, TLS, log folder |
| `checks_cloud.go` | GCS reachability, key, bucket read, bucket-settings INFO row (no API call, R3 G), role probe |
| `checks_nas.go` | NAS port 445, connect, free space, marker readable, case-sensitivity, shutdown capability, local-host guard |
| `checks_mail.go` | SMTP connect + login (no mail), recipients, last mail outcome, healthcheck URL |
| `checks_service.go` | service, account rights, scheduled task, firewall rule, event source, heartbeat, watchdog state, fixed IP |
| `*_test.go` | DOC-* |

---

## s3 Public API

```go
// R3 F: ONE shape for every caller (20 setup, 22 cli, 24 support): Check{ID, State, Message, Target, Quick}. Older text in
// this spec and in other specs that says Name / Result / Detail means ID / State / Message.
type State string
const ( Pass State = "PASS"; Warn State = "WARN"; Fail State = "FAIL"; Skipped State = "SKIPPED"; Info State = "INFO" ) // R3 G: INFO = informational, never counted as a problem, never fails, not in Summarize's counts

type Check struct {
    ID      string // stable id, lower_snake, e.g. "config", "nas_connect" (s6.2 list)
    State   State
    Message string // one line, no secrets, no newlines; for FAIL/WARN it ends with the action ("run aam set-secret nas_password")
    Target  string // "" (global) | "cloud" | "nas": setup uses it to decide the first upload per target
    Quick   bool   // true if the check is part of quick mode
}
const ProbeObjectName = ".aam-install-probe" // R3 G: the single probe-file name (s1); also used by setup

type Deps struct {
    Paths    paths.Paths
    Now      func() time.Time
    Win      WinOps
    LoadConfig func(path string) (*config.Config, []config.Problem, error)
    LoadSecrets func(path string) (*secrets.Store, error)
    OpenDB   func(ctx context.Context) (*store.DB, error)   // store.Open ModeTool (read only here)
    Cloud    CloudProbe                                      // wraps cloud.GCS (Prepare) + rclone lsjson / probe-object copyto+deletefile via rclone.Tool; NO bucket-settings call (R3 G)
    NAS      NASProbe                                        // wraps nas.SMB: Prepare(ctx, log, PrepareOptions{NoWake:true}), FreeBytes, DestIsLocal(ctx, root), AdminShareProbe, VersionsRoot
    Mail     MailProbe                                       // = mail.Probe(ctx, Settings, password, Options) ProbeResult (15 s3; connect + STARTTLS + AUTH, no DATA)
    Clock    func(ctx context.Context) clockcheck.Result     // clockcheck.Checker.Check(ctx, now, lastStarted, clockcheck.ForFY) (27 s6.2 doctor row; ForFY so the forward-suspect warning applies; nothing is written to settings)
    HTTP     func(ctx context.Context, url string) (int, error) // healthcheck ping probe: HEAD/GET without the /start suffix
    RcloneVersion func(ctx context.Context) (string, error)
    Timeouts Timeouts                                        // PerCheck (PROPOSED-ADD 20 s), Total (PROPOSED-ADD 120 s)
    Log      *slog.Logger
}
type WinOps interface {                                      // winsys subset
    IsElevated() bool
    QueryService(name string) (winsys.ServiceInfo, error)     // R3 F: owner names (21 s3); not installed = State StateNotInstalled
    QueryServiceConfig(name string) (winsys.ServiceConfig, error) // account, start type, delayed flag, recovery actions, failure flag
    AccountRights(account string) ([]string, error)          // LSA enumerate: SeServiceLogonRight, SeBackupPrivilege
    QueryTask(name string) (winsys.TaskInfo, error)          // exists, principal, trigger interval, boot trigger, enabled, multiple-instance policy
    QueryFirewall(name string) (winsys.FirewallRuleInfo, error) // netsh show (RunSystemTool), parsed
    EventSourceRegistered(name string) (bool, error)
    DiskFreeBytes(path string) (int64, error)
    ACLText(path string) (string, error)                     // icacls <path> output (RunSystemTool)
    OSVersion() string
    ComputerNames() (computer, fqdn string, err error)
    LocalIPv4s() ([]net.IP, error)
    DHCPEnabled(ip net.IP) (bool, error)                     // adapter config (21 s3, no longer PROPOSED)
}

func Run(ctx context.Context, d Deps, quick bool) []Check      // R3 F: the one signature. Never returns an error; fixed order (s6.2); always returns every check of the mode
func Summarize(cs []Check) (fail, warn, skipped int)           // for cli / setup; INFO and PASS are not counted
func TargetsReady(cs []Check, target string) bool              // setup: no FAIL among global + that target's checks
func FormatLine(c Check) string                                 // "PASS  <id>  <message>" (cli prints; 22 s6.1)
```

`Run` has no side effects other than reads and short-lived connections; it is safe to run while the service is
running (read-only DB, no lock taken). Callers: `cli` (`doctor`), `setup` (end of install and upgrade), `support`
(quick only).

### s3.1 Required from other modules

| Module (file) | Needed | Used for |
|---|---|---|
| `winsys` | R3 F owner names: `IsElevated`, `QueryService`, `QueryServiceConfig` (account, start type, delayed-start flag, failure actions, FailureActionsOnNonCrash), `AccountRights`, `QueryTask`, `QueryFirewall` (parsed from `netsh advfirewall firewall show rule` through `RunSystemTool`), `EventSourceRegistered`, `DiskFreeBytes`, `ACLText` (`icacls`), `OSVersion`, `ComputerNames`, `LocalIPv4s`, `DHCPEnabled`, `Unprotect` (via secrets) | s6 service/local checks |
| `config` (01) | `Load`, `Validate` (problems incl. warnings, 03 s8 "Validation warnings ... shown in doctor and Settings") | config check |
| `secrets` (21/secrets, R3 F: ONE API) | `secrets.Store` methods `IsSet(name)`, `Get(name)` for `gcs_key_json` / `nas_password` / `smtp_password` to hand to the probes (never printed), `ValidateGCSKey(raw) error` (shape check, row 4) | secrets check, probes |
| `store` (02) | `Open(ModeTool)`, `Ping`, `UserVersion`, `NewestMigration`, `ListBackups`, `GetSetting`/`GetTime` (`installed_at`, `baseline_since:<t>`, `clock_last`, `db_restored_from`), mail history from `ListNotifications(ctx, limit)` (newest row; no `LastMailOutcome` function needed, R3 F) | DB checks |
| `cloud` (11) | `New`/`Prepare` (env from the key; no network), `Env()`, `RedactValues()`; the probes themselves are rclone commands run through `rclone.Tool` (`BuildProbe` = `lsjson --max-depth 1`, marker read, probe-object `copyto` + `deletefile` for row 23). **No `BucketSettings`**: the objectAdmin key cannot call `buckets.get`, so versioning/soft-delete/lifecycle cannot be read (R3 G) | cloud checks |
| `nas` (12) | `New`, `Prepare(ctx, log, PrepareOptions{NoWake: true})` (ADDED-R3 in 12: if 445 is closed doctor reports it and does NOT send a magic packet or touch `nas_woken_by_us`), `FreeBytes`, `DestIsLocal(ctx, root)`, `Host`, `ShareRoot`, `VersionsRoot`, `AdminShareProbe` (ADDED-R3 in 12, row 31); `ShutdownArgs` is NOT run (no real shutdown, ever, from doctor) | NAS checks |
| `mail` (15) | `Probe(ctx, Settings, password, Options) ProbeResult` (ADDED-R3 in 15) = dial, STARTTLS, AUTH, QUIT without sending a message | SMTP check |
| `clockcheck` (27) | `Checker.Check(ctx, now, lastStarted, clockcheck.ForFY)` (online when full; offline compare with `max(started_at)` from `store.MaxStartedAt(ctx, 0)` when quick); `Result{Kind, SkewS, Source, Plausible, ForwardSuspect, Reason}` | clock check |
| `rclone` (10) | `Tool.CheckVersion(ctx, runDir) (version, fault)`, `BuildVersion()` (the pinned version string) | rclone check |
| `source` (09) | none; the current FY folder is a read-only `os.Stat` through `Env.PathExists` (doctor never creates it) | source check |
| `core/fy` (05) | `fy.Of(now)`, `FY.Name()`, `FY.Prev()` | source check |
| `notify` (14) | `ReadLastGood(path, unprotect)` header only (to compare with config) | last_good check |
| `paths` (28) | all paths; `Build` info (`buildinfo.Version`) | all |
| `applog` (25) | logger; event `doctor` | logging |

---

## s4 Data owned

None. Doctor writes nothing except its own log lines (application log of the calling process). It does not write
`clock_last` (27 s: "All callers except doctor write settings.clock_last").

---

## s5 States and transitions

Stateless. Per check: `pending -> running -> {PASS, WARN, FAIL, SKIPPED}`. A check that panics = FAIL with detail
`internal error: <check name>` (logged with stack). A check that exceeds `Timeouts.PerCheck` = FAIL `timed out after N s`
for network checks that mean "unreachable", otherwise SKIPPED `timed out` where the cause is unknown (s6.1 rule 4).

---

## s6 Algorithms

### s6.1 Runner rules
1. Fixed order (s6.2). Output order = definition order, always the complete list of the mode (quick = the rows flagged Q).
2. Dependencies: a check that needs another's output returns SKIPPED with `needs <name>` when that one is FAIL
   (e.g. every secrets-dependent probe is SKIPPED when `secrets` FAIL; every NAS check SKIPPED when `nas` is not
   configured with detail `NAS not configured`; cloud checks SKIPPED when `config` FAIL).
3. Elevation: not elevated -> checks that need it (`service`, `account_rights`, `task`, `firewall`, `acl`,
   `event_source`, `secrets` decrypt, `db` read of Root) return SKIPPED `needs elevation` (03 s15 as superseded by
   ER-02: cli exits 3 for an unelevated doctor; this rule is the library-level behaviour when `Run` is called directly or
   by tests). One extra check `elevated` is WARN when not elevated.
4. Per-check timeout `Timeouts.PerCheck` (20 s), total `Timeouts.Total` (120 s; remaining checks after the total
   deadline are SKIPPED `total time limit`). Network failure (dial/timeout/DNS) = FAIL for the check "reachable"; for
   deeper checks it is SKIPPED `needs <reachability check>`.
5. Targets: checks carry `Target` so that setup can decide per target (04 s17 step 8). A global FAIL (config, secrets,
   DB, service not installed, disk) blocks every target; `TargetsReady` encodes this.
6. No check prints, logs or returns a secret, a key, a password or a signed URL. Details use names, counts, codes.
7. Every FAIL/WARN detail ends with a short instruction when one exists ("...: run aam set-secret smtp_password").
   Fault codes are quoted when a fault exists (`AAM-SYS-14`), because runs would fail with them.

### s6.2 Check list (the contract; names are stable ids)

Q = in quick mode. G = global, C = cloud, N = nas.

| # | Name | Q | Tgt | PASS | WARN | FAIL | SKIPPED |
|---|---|---|---|---|---|---|---|
| 1 | `version` | Q | G | always: `aam <version>, <OS version>, rclone <v>` | rclone version differs from pinned `BuildVersion` (detail both) | rclone binary missing or `version` exits non-zero | - |
| 2 | `elevated` | Q | G | elevated | not elevated | - | - |
| 3 | `config` | Q | G | loads and validates with no problems | validation warnings only (listed, max 3 + count): heavy-job windows overlap, case-sensitive NAS note, `public_url` and similar | missing, unparsable, unknown key, secret in config, any validation error (first problem + line) | - |
| 4 | `secrets` | Q | G | file decrypts; required secrets present for the enabled targets: `smtp_password`, `gcs_key_json` (cloud), `nas_password` (when `nas.username != ""`), `session_key` valid | an optional secret absent (e.g. nas_password when service identity is used: PASS, not WARN) | file unreadable (`AAM-SYS-14`), required secret missing, `gcs_key_json` fails shape validation | needs config / elevation |
| 5 | `database` | Q | G | opens ModeTool, `quick_check` ok, `user_version == NewestMigration` | `user_version > newest` (rolled-back binary); a `db_restored_from` setting set in the last 7 d; no `aam.db.bak-*` younger than 3 d (maint backs up daily) | missing, corrupt, reader version newer than binary, not migrated | needs elevation |
| 6 | `runtime_disk` | Q | G | free bytes of `Root` volume >= 2 x `MinFreeRuntimeBytes` | below 2 x but above `MinFreeRuntimeBytes` | below `MinFreeRuntimeBytes` (`AAM-SYS-05` would raise) | - |
| 7 | `root_acl` | Q | G | `icacls Root`: inheritance removed; SYSTEM, Administrators full; service identity modify; no other write principals (03 s10.1) | extra read principals | service identity lacks Modify, or `Users`/`Everyone` write | needs elevation |
| 8 | `log_folders` | Q | G | `logs`, `run_logs`, `run`, `tls` exist and are writable by a test create/delete of a temp file in `run` and `logs` | oldest `run_logs` day older than `RetentionDays` + 14 d (maint not purging) | not writable | needs elevation |
| 9 | `source_folder` | Q | G | `source.path` exists, readable; fy mode: current FY folder exists (or can be created: parent ACL grants create-folder) and is not empty | whole_drive: system volume path warnings; current FY folder missing but creatable; FY folder empty | `source.path` missing/unreadable; fy mode: previous or current FY folder is a reparse point (guard would block) | - |
| 10 | `backup_privilege` | Q | G | `.\AamBackupSvc` holds `SeBackupPrivilege` and `SeServiceLogonRight` (LA8) | - | either right missing (rclone would see access errors, PARTIAL `errors`) | needs elevation / service identity is not a local account we can query |
| 11 | `service` | Q | G | `AamBackup` installed; account = configured account; Automatic with delayed start; recovery 1/5/15 min and the "also on non-crash failures" flag set (26 s15); state RUNNING | stopped (watchdog will start it); recovery actions differ from setup values; start type automatic but not delayed | not installed; wrong account; Disabled | needs elevation |
| 12 | `heartbeat` | Q | G | service RUNNING and heartbeat age < `TickInterval` x 3 | RUNNING and age between that and `HeartbeatStaleKill` | RUNNING and age > `HeartbeatStaleKill` (watchdog will kill it) | service not running |
| 13 | `watchdog_task` | Q | G | task `\AAM\Watchdog` exists, enabled, SYSTEM, repeat = `WatchdogEvery`, boot trigger with delay `WatchdogBootDelay`, no parallel instances; `watchdog_state.json` last_run younger than 2 x `WatchdogEvery` | task ok but last_run missing or older than 2 x `WatchdogEvery` (never ran / not firing) | task missing, disabled, not SYSTEM | needs elevation |
| 14 | `event_source` | Q | G | Event Log source `AamBackup` registered | - | not registered (Event Log writes would fail silently) | needs elevation |
| 15 | `firewall` | Q | G | rule `FirewallRule` exists, enabled, TCP `dashboard.listen` port, `remoteip=localsubnet` | rule exists but remote scope differs (e.g. Any: detail) | rule missing or port differs from `dashboard.listen` | needs elevation; dashboard bound to 127.0.0.1 only -> PASS `loopback only` |
| 16 | `tls_cert` | Q | G | `tls\server.crt` parses, not expired, not expiring in 60 d, key present, key ACL ok, SAN includes computer name | SAN lacks a current IPv4 or the FQDN (cert unchanged by design, V3 s10: only informs); expiring < 60 d | missing after the service ran once, unreadable, expired | service never started (no cert yet) |
| 17 | `network_address` | Q | G | primary IPv4 is static or DHCP-reserved is not detectable: static -> PASS | DHCP-enabled adapter (detail: "recommend a fixed IP or DHCP reservation", V3 s10) | - | cannot determine |
| 18 | `last_good_alerts` | Q | G | `last_good_alerts.json` exists, parses, `written_at` >= config.toml mtime - 1 min, same recipients and SMTP host as config | older than config (watchdog fallback would use old values) | missing or unreadable while a valid config exists (fallback mail impossible) | config invalid |
| 19 | `clock` | Q | G | quick: offline check OK (not behind newest `started_at` - `ClockBehindSlack`, not forward > `ClockForwardOfflineLimit`); full: `clockcheck` online skew < `ClockSkewLimit` | offline "unverified"; skew between half the limit and the limit; offline forward suspect (more than `ClockForwardOfflineLimit` after the newest row; ForFY) | skew >= `ClockSkewLimit` or clock behind newest row (FY actions would be refused) | full: could not reach Google (falls back to the offline result in the detail) |
| 20 | `gcs_reachable` |  | C | `storage.googleapis.com:443` TCP + TLS handshake ok | - | cannot connect (proxy/firewall/DNS) | cloud disabled |
| 21 | `gcs_access` |  | C | `lsjson --max-depth 1` of `gcs:<bucket>/<prefix>` exit 0 or exit 3 with an empty brand-new prefix (SPK-07/25) using the key from secrets; marker file state reported (`absent (new target)`, `present`) | marker present but `marker_id` differs from the stored adopted id (guard would BLOCK: `AAM-DST-xx`) - detail only | auth failure (`invalid_grant`, 401/403), bucket not found | needs `gcs_reachable` / secrets |
| 22 | `gcs_bucket_settings` |  | C | read `storage.buckets.get`: object versioning ON; soft-delete policy reported; lifecycle keeps >= 2 noncurrent versions or documented rule | versioning OFF (data loss window), lifecycle deletes noncurrent after < `NoncurrentMinDays` (PROPOSED-ADD, 30), soft-delete 0; key has `objectAdmin` only so settings are not changeable (info) | - | cannot read (`storage.buckets.get` denied, SPK-14): SKIPPED `bucket settings not readable with this key; check in Cloud Console` |
| 23 | `gcs_role` |  | C | the key can write and delete under the prefix: create + delete a 0-byte probe object `_aam_doctor_probe_<rand>` under the prefix (this is the only write doctor ever makes; rclone `copyto` of an empty stream, then `deletefile`) - PROPOSED-ADD, s15 Q1 | key can list but not write | list ok, write denied | needs `gcs_access` |
| 24 | `nas_configured` |  | N | `[nas]` present and `nas.path` valid UNC, `source.mode` consistent | whole_drive with `nas.path` directly at share root (validation already refuses) -> n/a | - | `[nas]` absent: all N checks SKIPPED `NAS not configured` |
| 25 | `nas_not_local` |  | N | `nas.SMB.DestIsLocal` false | - | true (target guard would BLOCK `AAM-DST-07`), or lookup failed (fails closed: detail) | - |
| 26 | `nas_port` |  | N | TCP 445 open | closed and WoL enabled (detail: "NAS is off; a backup would wake it") | closed and WoL disabled (`AAM-NAS-01`) | - |
| 27 | `nas_connect` |  | N | `WNetAddConnection2W` as configured (service identity if `nas.username == ""`, else NAS user + secret) succeeds; share root listable | `1219` resolved by cancel+retry (detail) | mapped fault: access denied/logon failure -> `AAM-NAS-03`, bad path -> `AAM-NAS-01`, other -> `AAM-NAS-07` | NAS off and WoL on: SKIPPED `NAS is off` (doctor never wakes it, s15 Q2) |
| 28 | `nas_space` |  | N | `FreeBytes` >= `MinFreeNASBytes` | < 2 x `MinFreeNASBytes` | unmeasurable (`AAM-NAS-05`) or < `MinFreeNASBytes` | needs connect |
| 29 | `nas_marker` |  | N | `.AAM_TARGET_MOUNTED` present and valid JSON with `marker_id` equal to the adopted one, or absent in an empty root (new target) | absent in a non-empty root (guard would BLOCK until approved) | present but invalid JSON (`AAM-DST-13`) | needs connect |
| 30 | `nas_case` |  | N | root is case-insensitive (create temp `aam_probe_a` + stat `AAM_PROBE_A`: exists) - read/write probe in `nas.path\_versions`' parent is NOT done; the probe is a stat of a name that differs only in case from the marker file | case-sensitive share: "--ignore-case behaviour UNVERIFIED on a Linux NAS" (V3 s5, 12 s1) | - | needs connect; marker absent (nothing to compare) |
| 31 | `nas_shutdown` |  | N | `nas.shutdown_after_backup = false`, or the NAS answers an SMB negotiate as Windows (dialect + OS string from the session) | shutdown on and OS unknown / not Windows (H16: `AAM-NAS-06` after 3 nights) | - | needs connect. Doctor never runs `shutdown.exe` (12 s safety rule) |
| 32 | `smtp` |  | G | `mail.Probe` (STARTTLS + AUTH) ok with stored password | - | 535 (revoked app password: "create a new app password"), timeout, TLS failure | no `smtp_password` (FAIL in secrets) |
| 33 | `recipients` | Q | G | alerts list non-empty and every address parses | reports list empty (falls back to alerts); duplicate addresses | alerts list empty and reports list empty | - |
| 34 | `mail_history` | Q | G | newest notification row not FAILED, or no rows | last `FailureRepeat`-window mail ended FAILED (`AAM-MAIL-01/02`): dashboard shows a banner | - | DB not opened |
| 35 | `healthcheck_url` |  | G | `healthcheck_url` empty (feature off) -> PASS `not configured`; set -> HTTP reachable (2xx/3xx/4xx = reachable; a 4xx is reported in detail only) | URL set, answers 4xx/5xx | URL set, no connection (DNS, TLS, timeout) | - |
| 36 | `installed_state` | Q | G | `installed_at` setting present; `baseline_since:<t>` present for each enabled target | missing `baseline_since` (E-09) | `installed_at` missing (setup did not finish) | needs DB |
| 37 | `first_upload` | Q | C/N | no first-upload state, or: "first upload in progress, N GB left" (reads runner's detail) -> PASS | - | - | - |

Targets: rows 20-23 `C`; 24-31 `N`; 9, 36 and 37 carry the target when they speak about one (cloud/nas) and the other
rows are global. `TargetsReady(cs, "cloud")` = no FAIL in rows with Target `""` or `"cloud"`.

### s6.3 Detail text rules
One line, <= 160 characters, ASCII hyphens, no trailing period, no newline. Result words first in the printed line
(`FormatLine`). Example lines: `PASS  nas_connect  connected as service identity, share listable`;
`FAIL  nas_connect  access denied (AAM-NAS-03): run aam set-secret nas_password or set nas.username`.

### s6.4 Quick vs full summary
| | quick | full |
|---|---|---|
| Rows | those flagged Q (1-19 except network parts of 19, 33, 34, 36, 37) | all rows |
| Network, SMB, SMTP | none | yes |
| Writes | none | one probe object (row 23) and one probe file in the NAS root? no: s6.2 row 30 stat only; row 23 only |
| Typical time | < 5 s | < 60 s (bounded 120 s) |
| Callers | upgrade, support bundle | `aam doctor`, install end |

### s6.5 Behaviour when the service is running
Doctor opens the DB ModeTool (read-only, WAL, busy timeout), takes no `backup.lock`, and does not call `Prepare` on a
target that the runner is using. NAS `Prepare` (connect) is idempotent (12 s6.4), but when the heavy worker is in a NAS
pass the check re-uses the existing connection and does not call `Cancel`. Doctor therefore never calls
`WNetCancelConnection` except to resolve its own 1219.

---

## s7 External commands and system calls

| Call | Where | Handling |
|---|---|---|
| SCM query/config, LSA enumerate rights, Task Scheduler query (`schtasks /query /xml` via `RunSystemTool`), `netsh advfirewall firewall show rule` (`RunSystemTool`), `icacls` (`RunSystemTool`), registry read for Event Log source | winsys | parse; unparsable output = WARN with `could not read <what>` (not FAIL) except where a missing object is the finding |
| `rclone lsjson`, `rclone version` | `cloud` / `rclone` through `Tool.Run` | exit mapped by the cloud/rclone modules |
| TCP/TLS dial, SMB connect, DNS | probes | bounded by `PerCheck` |
| SMTP dial + AUTH, no DATA | `mail.Probe` | |
| HTTP GET healthcheck | `Deps.HTTP` | no `/start` or `/fail` suffix |

No `shutdown.exe`, no magic packet, no rclone sync/copy of data (only the optional zero-byte probe, row 23).

---

## s8 Config keys and constants used

Reads (does not modify): `source.*`, `cloud.*`, `nas.*`, `smtp.*`, `alerts`, `reports`, `dashboard.listen`,
`public_url`, `healthcheck_url`, target schedules. Constants: `MinFreeRuntimeBytes`, `MinFreeNASBytes`, `RetentionDays`,
`TickInterval`, `HeartbeatStaleKill`, `WatchdogEvery`, `WatchdogBootDelay`, `ClockSkewLimit`, `ClockBehindSlack`,
`ClockForwardOfflineLimit`, `ServiceName`, `ServiceAccount`, `TaskName`, `FirewallRule`, `EventSource`, `MarkerName`.
PROPOSED-ADD constants: `DoctorCheckTimeout` = 20 s, `DoctorTotalTimeout` = 120 s, `TLSExpiryWarnDays` = 60,
`NoncurrentMinDays` = 30, `DBBackupWarnAge` = 3 d, `DoctorProbePrefix` = `_aam_doctor_probe_`.

---

## s9 Logging and events

Event `doctor` (INFO): `mode` (quick/full), `pass`, `warn`, `fail`, `skipped`, `elapsed_ms`; one DEBUG line per check
(`check`, `result`, `elapsed_ms`; detail is already free of secrets). No Event Log entries. No notifications.

---

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| config invalid | `config` FAIL (problem + line); dependent checks SKIPPED `needs config`; local checks that do not need config still run (service, task, disk, tls, database via default Paths) |
| secrets unreadable | `secrets` FAIL `AAM-SYS-14`; probes SKIPPED |
| DB corrupt | `database` FAIL; DB-dependent rows SKIPPED |
| service not running | `service` WARN; heartbeat SKIPPED; all other checks run |
| network down | rows 20, 32, 35 FAIL; deeper checks SKIPPED; exit 1 (FAIL) |
| NAS off | `nas_port` WARN/FAIL per WoL; deeper N rows SKIPPED; doctor never wakes it |
| a check panics | FAIL `internal error`; others continue |
| doctor killed / ctx cancelled | partial list is returned with the rest SKIPPED `cancelled` |
| not elevated | s6.1 rule 3 |
| clock jump | clock row reports; no relative timers used besides ctx |
| runtime disk full | `runtime_disk` FAIL; log writes may fail silently |

---

## s11 Security notes

Read-only, except the optional zero-byte probe object (row 23) that lives under the configured prefix and is deleted at
once (failure to delete is a WARN naming the object). Secrets (key JSON, passwords) are read only to authenticate probes
and are never placed in a detail, a log field or `--json` output. `--json` output contains the same text as the lines.
The support bundle includes doctor output, so details must stay secret-free (SUP scrubber is a second line of defence).

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| fixing anything (creating folders, starting the service, rewriting `last_good_alerts.json`, registering sources) | `setup`, `app`, `notify` |
| real shutdown, WoL, rclone sync/copy | `nas`, `rclone` |
| deciding statuses, incidents, notifications | runner / notify |
| exit code mapping and printing | `cli` (22 s6.1) |
| clock decision logic | `clockcheck` |
| first-upload enqueue | `setup` (uses `TargetsReady`) |

---

## s13 Tests

Fakes: `fakewin` (service/task/firewall/ACL/rights/disk), `fakecloud`, `fakenas`, fake mail probe, fake clock, temp Root.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| DOC-001 | unit | Check list contract | `Run(full)` on all-good fakes | exactly the 37 names of s6.2 in order, all PASS (targets tagged) | M2 |
| DOC-002 | unit | Quick list | `Run(quick)` | only rows flagged Q; no network fake was called (call counters 0) | M2 |
| DOC-003 | unit | Result words | each Result | `FormatLine` prints `PASS|WARN|FAIL|SKIPPED  name  detail` | M2 |
| DOC-004 | unit | Summarize / exit mapping | one FAIL + WARN + SKIPPED | (1,1,1); only WARN+SKIPPED -> fail=0 | M2 |
| DOC-005 | unit | TargetsReady | FAIL in `nas_connect` / FAIL in `config` | cloud ready / cloud not ready | M2 |
| DOC-006 | component | `version` | rclone version differs from pinned | WARN with both versions | M2 |
| DOC-007 | component | `version` | rclone binary missing | FAIL | M2 |
| DOC-008 | component | `config` | unknown key | FAIL with line; cloud/nas rows SKIPPED `needs config` | M2 |
| DOC-009 | component | `config` | secret in config.toml | FAIL, text names the key and `aam set-secret` | M2 |
| DOC-010 | component | `config` warnings | heavy windows overlap | WARN listing the warning | M2 |
| DOC-011 | component | `secrets` | unreadable blob | FAIL `AAM-SYS-14`; probes SKIPPED | M2 |
| DOC-012 | component | `secrets` | nas.username empty, nas_password absent | PASS | M2 |
| DOC-013 | component | `secrets` | nas.username set, nas_password absent | FAIL | M2 |
| DOC-014 | component | `secrets` | gcs_key_json lacks `private_key` | FAIL (shape) | M2 |
| DOC-015 | component | `database` | good DB | PASS | M2 |
| DOC-016 | component | `database` | corrupt, backup exists | FAIL (doctor never restores) | M2 |
| DOC-017 | component | `database` | `user_version` > newest | WARN | M2 |
| DOC-018 | component | `database` | restored recently / no recent .bak | WARN each | M2 |
| DOC-019 | component | `runtime_disk` | free = 3x / 1.5x / 0.5x min | PASS / WARN / FAIL | M2 |
| DOC-020 | component | `root_acl` | icacls text fixtures: correct / Users:(M) / inheritance on | PASS / FAIL / FAIL | M2 |
| DOC-021 | component | `log_folders` | read-only `run` | FAIL | M2 |
| DOC-022 | component | `source_folder` | missing path / missing current FY folder (creatable) / FY folder is junction | FAIL / WARN / FAIL | M2 |
| DOC-023 | component | `backup_privilege` | rights list with / without `SeBackupPrivilege` | PASS / FAIL | M2 |
| DOC-024 | component | `service` | correct / stopped / not installed / wrong account / no delayed start / no non-crash flag | PASS / WARN / FAIL / FAIL / WARN / WARN | M2 |
| DOC-025 | component | `heartbeat` | age 1 min / 20 min / 31 min / service stopped | PASS / WARN / FAIL / SKIPPED | M2 |
| DOC-026 | component | `watchdog_task` | ok / missing / not SYSTEM / last_run 40 min old | PASS / FAIL / FAIL / WARN | M2 |
| DOC-027 | component | `event_source` | registered / not | PASS / FAIL | M2 |
| DOC-028 | component | `firewall` | rule ok / remote=Any / missing / port mismatch / loopback listen | PASS / WARN / FAIL / FAIL / PASS | M2 |
| DOC-029 | component | `tls_cert` | ok / expiring in 30 d / expired / absent+service never started / SAN lacks IP | PASS / WARN / FAIL / SKIPPED / WARN | M2 |
| DOC-030 | component | `network_address` | static / DHCP / unknown | PASS / WARN / SKIPPED | M2 |
| DOC-031 | component | `last_good_alerts` | current / older than config / missing | PASS / WARN / FAIL | M2 |
| DOC-032 | component | `clock` quick (ForFY) | offline ok / behind newest row / forward > 8 d | PASS / FAIL / WARN | M2 |
| DOC-033 | component | `clock` full | skew 1 min / 11 min / unreachable | PASS / FAIL / SKIPPED with offline text | M2 |
| DOC-034 | component | `gcs_reachable` | dial fails | FAIL; gcs_access, bucket, role SKIPPED | M2 |
| DOC-035 | component | `gcs_access` | auth error / bucket missing / ok empty prefix / marker mismatch | FAIL / FAIL / PASS / WARN | M2 |
| DOC-036 | component | `gcs_bucket_settings` | versioning on / off / denied (SPK-14) / short lifecycle | PASS / WARN / SKIPPED / WARN | M2 |
| DOC-037 | component | `gcs_role` | write ok + deleted / write denied / delete fails | PASS / FAIL / WARN naming the object | M2 |
| DOC-038 | component | NAS not configured | no `[nas]` | rows 24-31 SKIPPED `NAS not configured`; no FAIL | M3 |
| DOC-039 | component | `nas_not_local` | host = this machine / lookup error | FAIL / FAIL (fail closed) | M3 |
| DOC-040 | component | `nas_port` | open / closed+WoL / closed no WoL | PASS / WARN / FAIL (`AAM-NAS-01`) | M3 |
| DOC-041 | component | doctor never wakes | 445 closed, WoL on | `SendUDP` call count 0; `nas_connect` SKIPPED | M3 |
| DOC-042 | component | `nas_connect` | ok / 1326 / 53 / 1219-then-ok | PASS / FAIL NAS-03 / FAIL NAS-01 / WARN | M3 |
| DOC-043 | component | `nas_space` | ok / low / error | PASS / FAIL / FAIL (NAS-05) | M3 |
| DOC-044 | component | `nas_marker` | matching / invalid JSON / absent empty / absent non-empty | PASS / FAIL / PASS / WARN | M3 |
| DOC-045 | component | `nas_case` | insensitive / sensitive | PASS / WARN | M3 |
| DOC-046 | component | `nas_shutdown` | off / Windows NAS / Linux NAS with shutdown on | PASS / PASS / WARN; `RunTool` call count 0 | M3 |
| DOC-047 | component | `smtp` | ok / 535 / timeout | PASS / FAIL (new app password) / FAIL | M2 |
| DOC-048 | component | `recipients` | alerts+reports / only alerts / none | PASS / WARN / FAIL | M2 |
| DOC-049 | component | `mail_history` | last FAILED / none | WARN / PASS | M2 |
| DOC-050 | component | `healthcheck_url` | empty / ok / 404 / unreachable | PASS / PASS / WARN / FAIL | M2 |
| DOC-051 | component | `installed_state` | missing installed_at / missing baseline | FAIL / WARN | M2 |
| DOC-052 | component | not elevated | `IsElevated=false` | elevation-dependent rows SKIPPED; `elevated` WARN | M2 |
| DOC-053 | component | panic in a check | fake panics | that row FAIL `internal error`; all others present | M2 |
| DOC-054 | component | per-check timeout | probe blocks | row FAIL/SKIPPED per s6.1 rule 4 within `PerCheck`; total bounded | M2 |
| DOC-055 | component | total deadline | many slow probes | remaining rows SKIPPED `total time limit` | M2 |
| DOC-056 | component | ctx cancelled | cancel at row 5 | partial list; rest SKIPPED `cancelled` | M2 |
| DOC-057 | component | no writes | full run | file system and fake DB unchanged except the probe object (row 23) | M2 |
| DOC-058 | component | no secret in output | all probes with known secret values | `--json` and lines contain none of them | M2 |
| DOC-059 | component | service running, DB busy | writer holds lock | `database` PASS (read-only), no lock taken | M2 |
| DOC-060 | unit | detail rules | all details | <= 160 chars, one line, ASCII | M2 |
| INT-DOC-001 | integration (VM) | full doctor on a clean install | after `aam install` | no FAIL; WARN only for known items | M2 |
| INT-DOC-002 | integration (trial box) | bucket settings with objectAdmin key | real test bucket (SPK-14) | versioning/soft-delete reported or SKIPPED text; no crash | M2 |
| INT-DOC-003 | integration (VM) | real service/task/firewall/ACL parsing | installed VM | rows 7, 11-15 PASS; parsed from real `icacls`/`netsh`/`schtasks` output | M2 |
| INT-DOC-004 | integration (VM share) | NAS rows on a Windows share | share up | rows 24-31 PASS; case-insensitive detected | M3 |

---

## s14 Mutation-check targets

1. Quick mode must not call any network fake (DOC-002); adding a network call to a Q row fails it.
2. Exit mapping: FAIL only (not WARN/SKIPPED) gives exit 1 (DOC-004).
3. `TargetsReady`: a global FAIL blocks every target (DOC-005).
4. Doctor must not wake the NAS or run `shutdown` (DOC-041, DOC-046).
5. Fail-closed on `DestIsLocal` error (DOC-039).
6. Secret scrubbing of details (DOC-058).
7. Severity of rows: backup privilege FAIL, DHCP only WARN, versioning off only WARN (DOC-023, DOC-030, DOC-036).

---

## s15 UNVERIFIED items and open questions

| Item | Spike / test |
|---|---|
| reading bucket versioning/soft-delete/lifecycle with an `objectAdmin` key (needs `storage.buckets.get`) | SPK-14 (M2), INT-DOC-002 |
| parsing `icacls`, `netsh advfirewall firewall show rule`, `schtasks /query /xml` output on German/English Windows Server 2016 (localised text); prefer XML / `/v` field names, fall back to WARN | INT-DOC-003 |
| `Prepare` of `nas.SMB` without WoL (`NoWake`) | needs PROPOSED-ADD on 12 (below) |
| SMB negotiate OS string to decide "is Windows" for row 31 (alternatively `NetServerGetInfo`) | INT-DOC-004 / SPK-18 follow-up |
| detecting DHCP vs static address from Go (`GetAdaptersAddresses` flags) | INT-DOC-001 |
| localised Windows account names for rights enumeration | INT-DOC-001 |

PROPOSED-ADD catalogue gaps:
- `nas.SMB.Prepare` option `NoWake` (doctor must never send WoL); today `Prepare(ctx, log)` has no option.
- `mail.Probe` (connect + STARTTLS + AUTH + QUIT, no message) in 15.
- `cloud` `BucketSettings` and a probe-object write/delete helper in 11.
- `winsys`: `ServiceConfig`, `AccountRights`, `TaskInfo`, `FirewallRule`, `ACLText`, `LocalIPv4s`, `DHCPEnabled`,
  `EventSourceRegistered`, `OSVersion` (spec 21 lists all of them).
- `store` `ListNotifications` / `LastNotificationFor` for the last mail outcome; `clockcheck.Checker.Check` with `ForFY`.
- Constants of s8 (`DoctorCheckTimeout` etc.) into 03 s9.
- Config validation "warnings" list must be returned as data by `config.Validate` (03 s8 already says so).

Open questions (for Opus):
- Q1: row 23 (`gcs_role` zero-byte write probe) is the only write doctor makes. Keep (proves objectAdmin write/delete on the
  prefix, which a backup depends on) or drop and infer from lsjson (read only)? A probe object inside a mirror prefix
  would appear in the bucket versions list as a deleted object.
- Q2: when the NAS is off and WoL is on, doctor reports SKIPPED rather than waking it. Setup (F-SETUP step 8) therefore
  cannot prove the NAS connect leg for a NAS that is off at install time; the first backup would wake it. Accept, or give
  setup a `--wake` option (sends WoL; not for `aam doctor` by default)?
- Q3: unelevated `doctor` (03 s15 "no", superseded by ER-02 exit 3): which rows would still run unelevated if ER-02 is
  reverted? Rule s6.1 rule 3 supports both.
