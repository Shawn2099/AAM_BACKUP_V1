# 12 internal/nas - the "nas" target (one Windows SMB share: wake, connect, free space, versions purge, shutdown)

Status: spec rev 1, 2026-11-27 (Opus). Binding references: `00` s5.6, `01` s4, `03` s3.7, s6, s8.1, s9, s13.1,
s17, s18.5, s18.6, s18.14. v1 ground truth: `core/wol.py`, `core/smb_ready.py`, `core/shutdown.py`,
`core/lan_versions.py`, `docs/ARCHITECTURE.md` s10.4 gates LA3, LA4, LA9.
Layer L2. Test prefix `NAS`.

**Safety rule (00 s5.6):** never send a real shutdown or WoL against this development PC or its loopback
(a loopback NAS shutdown would power the PC off). Unit and component tests use fakes only. Integration tests
(`INT-NAS-*`) run against the Windows Server 2016 VM share; real shutdown only with the owner present.
`Finish` refuses any host that resolves to this machine (s6.9 step 5), as v1 `validate_shutdown_target` did.

---

## s1 Purpose and scope

Implements `core/target.Target` for target name `nas`, kind `smb`:
- `Root` = `nas.path`; `Remote(p)` = `nas.path\<fy>` (fy mode) or `nas.path` (whole_drive) (03 s13.1).
- `Env` = nil (03 s13.3: the SMB session comes from `WNetAddConnection2W` in the service logon session).
- Marker path (R3 ER-05): this package never builds a marker path. The only builder is `rclone.MarkerPath(rclone.KindSMB, root)`
  (spec 10 s6.3: `root + "\" + MarkerName` for the NAS, `/` for gcs); callers (guard, runner, doctor) pass `Root()`/`Remote(p)`
  of this package into it. `target.MarkerName` is the constant it uses.
- `Prepare(ctx, log, PrepareOptions)` (R3 item G): port 445 probe; if down, Wake-on-LAN (magic packet), set `nas_woken_by_us`, poll 445 every
  `WakePoll` up to `WakeTimeout`, `StabilityWait`; then `WNetAddConnection2W` to `\\host\share` with
  `nas.username` / `nas_password` (or the service identity when `nas.username` is `""`, OD3); error 1219 ->
  cancel + retry once (gates LA3, LA4 of v1).
- `FreeBytes`: `GetDiskFreeSpaceExW` on the UNC share root (gate LA9; `AAM-NAS-05` when unmeasurable).
- `VersionsDir` / `PurgeVersions`: the `--backup-dir` folder name (03 s13.1, F12) and the post-phase purge of
  `_versions` children older than `nas.versions_retention_days`, confined with `os.Root`.
- `Finish`: shutdown per 03 s18.14 (`shutdown.exe` argv, 445 close verify), plus the pure fail-night counter
  function the runner uses (F14, F42, H16).
- `DestIsLocal`: does the NAS host resolve to this machine (target guard `AAM-DST-07`, 03 s18.5 step 3).

`--ignore-case-sync` (F03; R3 item A: `--ignore-case` is a FILTER flag and is wrong here; the sync/check flag is
`--ignore-case-sync`; confirm the exact spelling with `rclone help flags` at M0 and re-test on a real SMB share):
the NAS is a Windows share and case-insensitive, like the NTFS source. Without the flag
a case-only rename would copy then delete the same file. The flag is in NASX (03 s13.1) on every NAS
size/dry-run/transfer/check/audit. M0 step 4 showed local NTFS keeps the file with or without the flag; the
real SMB behaviour is **SPK-03, an M3 acceptance test** (INT-NAS-004). A case-sensitive (Linux) NAS keeps v1
behaviour; `doctor` notes it (spec 19).

"NAS is not Windows" (H16): the setup probe (spec 20) sets `nas.shutdown_after_backup = false` when
`shutdown /m` cannot work. If it is still on and fails, the counter rule mails once after
`ShutdownFailNightsBeforeMail` nights (F42) and then shows on the dashboard only. Nothing else in this package
depends on the NAS OS.

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `smb.go` | `type SMB`, `New`, `Name`, `Kind`, `Root`, `Remote`, `Env`, `FreeBytes`, `DestIsLocal`, UNC parsing (`parseUNC`, pure) |
| `wake.go` | `Prepare` wake half: port probe, `MagicPacket` (pure), packet send, poll, stability wait, `nas_woken_by_us` writes |
| `connect.go` | `Prepare` connect half: WNet connect, 1219 handling, `MapWNetError` (pure) |
| `shutdown.go` | `Finish`, shutdown argv (pure), 445 close verify, `NextFailNights` (pure) |
| `versions.go` | `VersionsDir`, `VersionsRoot` (pure), `PurgeVersions` (os.Root), stamp parser (pure) |
| `*_test.go` | NAS-* |

---

## s3 Public API

```go
type SMB struct { /* unexported: cfg, host, share, shareRoot, deps */ }

type Options struct {
    Path                  string // nas.path (validated UNC, 03 s8.1)
    Username              string // nas.username ("" = service identity)
    WoLEnabled            bool   // nas.wol.enabled
    WoLMAC                string // nas.wol.mac
    WoLBroadcast          string // nas.wol.broadcast (IPv4)
    ShutdownAfterBackup   bool   // nas.shutdown_after_backup
    VersionsRetentionDays int    // nas.versions_retention_days
    SourceMode            string // source.mode: "fy" | "whole_drive"
    Deps                  Deps
}

type Deps struct {                                  // every side effect is injected (tests use fakes)
    Now       func() time.Time
    Sleep     func(ctx context.Context, d time.Duration) error  // returns ctx.Err() if cancelled
    Dial      func(ctx context.Context, network, addr string) (net.Conn, error) // real: net.Dialer{Timeout: Port445DialTimeout}
    SendUDP   func(addr string, payload []byte) error            // real: net.DialUDP + Write (broadcast)
    WNet      WNet                                               // winsys wrapper
    DiskFree  func(path string) (int64, error)                   // winsys.DiskFreeBytes
    RunTool   func(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult
    Settings  Settings                                           // store wrapper
    Secrets   interface{ Get(name string) (string, error) }
    LocalAddrs func() ([]net.IP, string, error)                  // this machine's IPs + hostname
    LookupIP  func(ctx context.Context, host string) ([]net.IP, error)
    Log       *slog.Logger
}
type WNet interface {
    Add(remote, user, password string, explicit bool) error // explicit=false: NULL user and password (service identity)
    Cancel(remote string, force bool) error
}
type Settings interface {
    Get(ctx context.Context, key string) (string, bool, error)
    Set(ctx context.Context, key, value string) error
}

func New(o Options) (*SMB, error)                 // error only if Path is not \\host\share[...] (programming error; config validated it)

func (s *SMB) Name() string                       // "nas"
func (s *SMB) Kind() string                       // "smb"
func (s *SMB) Root() string                       // nas.path without trailing `\`
func (s *SMB) Remote(p target.Pass) string        // Root() + `\` + p.FY, or Root() when p.FY == ""
func (s *SMB) Env() []string                      // nil
func (s *SMB) Host() string                       // host part of the UNC
func (s *SMB) ShareRoot() string                  // `\\host\share`
func (s *SMB) Prepare(ctx context.Context, log *slog.Logger, o PrepareOptions) error // nil | *target.FaultError | ctx error (R3 G)

// Marker helpers (R3 F; owner = this spec, file core/target/target.go; 03 s10.2 format, 07 s6.6 and 09 use them):
//   type MarkerInfo struct { ID string /* lowercase UUID v4 */; Created, Target, AppVersion string }
//   func ParseMarker(b []byte) (MarkerInfo, error)   // invalid JSON or no valid marker_id -> error (runner raises AAM-DST-13)
//   func NewMarkerJSON(id string, now time.Time, targetName, appVersion string) []byte
//   func NewMarkerID(r io.Reader) (string, error)    // UUID v4 read from r (crypto/rand in production)
// PrepareOptions (R3 G; defined in core/target so the Target interface can carry it, nas uses the same type).
type PrepareOptions struct {
    NoWake bool // true: probe + connect only. Port closed -> NAS-01 retryable "port 445 closed (wake suppressed)"; NO magic packet, NO flag read/write.
                 // Used by doctor and setup probes, which must never wake or flag a NAS. Runner/audit pass the zero value.
}
func (s *SMB) FreeBytes(ctx context.Context) (int64, error)                  // (n, nil) | (0, *FaultError NAS-05)
func (s *SMB) DestIsLocal(ctx context.Context, root string) (bool, error)   // R3 ER-14: takes the root; host parsed from it ("" = s.Root()); s6.11
// Finish returns (FinishResult, error) (R3 ER-14): a non-nil error means "shutdown not verified", callers record it and never treat it as fatal.
func (s *SMB) Finish(ctx context.Context, in target.FinishInput) (target.FinishResult, error)

func (s *SMB) VersionsRoot() string                                 // s6.7
func (s *SMB) VersionsDir(fy string, syncStartedAt time.Time) string // s6.7; the --backup-dir value
func (s *SMB) PurgeVersions(ctx context.Context, in PurgeInput) PurgeResult

type PurgeInput  struct{ Now time.Time; ClockResult string /* "OK" | "SKEWED" | "UNVERIFIED" */ }
type PurgeResult struct{ Root string; Skipped string; Purged []string; Failed []PurgeFailure; Kept int }
type PurgeFailure struct{ Name, Error string }

func MagicPacket(mac string) ([]byte, error)                              // pure, 102 bytes
func MapWNetError(code uint32) (fault string, retryable bool)            // pure, s6.5 table
func ShutdownArgs(host string) []string                                   // pure, s6.9
func NextFailNights(prev int, r target.FinishResult) (next int, raise bool) // pure, s6.10
func ParseStamp(name, mode string) (time.Time, bool)                      // pure, s6.8
```

`target.FinishInput` / `target.FinishResult` (defined in `core/target`, field list owned here for reconciliation):

```go
type FinishInput struct {
    AllPassesGood bool   // every pass row of the occurrence (retry rows included, RETIRED excluded) IsGood (03 s18.14)
    RetryPending  bool   // a QUEUED transport/after_crash retry row of the occurrence exists
    RunDir        string // run folder of the last pass row (commands.jsonl of the shutdown command)
}
type FinishResult struct {
    Attempted bool   // shutdown.exe was run
    Verified  bool   // port 445 closed per s6.9
    Skipped   string // "" | retry_pending | shutdown_off | not_woken_by_us | woken_flag_expired | not_all_good | host_is_local | host_check_failed | settings_unreadable | not_applicable
    Error     string // short text, never a password
    Exit      int    // shutdown.exe exit, -1 if not run / spawn error
}
```

Callers: `app` (New), `core/runner` (prepare with `ConnectRetries`, measure, pass/post purge, finish),
`core/audit` (Prepare once for all NAS passes, Finish after the last pass), `doctor` (Prepare, FreeBytes,
DestIsLocal), `setup` probes use `MagicPacket` / `ShutdownArgs` only through `doctor`/`setup` code paths.

### s3.1 Required from other modules

| Module (file) | Needed | Used for |
|---|---|---|
| `winsys` (`wnet_windows.go`) | `WNetAddConnection(remote, user, password string, explicit bool) error` (RESOURCETYPE_DISK, no local name, flags 0) and `WNetCancelConnection(remote string, force bool) error`; `ErrnoOf(err) (uint32, bool)` | s6.4, s6.5 |
| `winsys` (`disk_windows.go`) | `DiskFreeBytes(path string) (int64, error)` = `lpFreeBytesAvailableToCaller` of GetDiskFreeSpaceExW | s6.6 |
| `winsys` (`systool_windows.go`) | `RunSystemTool(ctx, name string, args []string, limit time.Duration) ToolResult{Exit int; Stdout, Stderr string; SpawnErr error; TimedOut bool}` (01 s3: the only starter of shutdown.exe) | s6.9 |
| `store` (`settings.go`) | `GetSetting(ctx, key) (string, bool, error)`, `SetSetting(ctx, key, value) error`, `KeyNASWokenByUs` (callers wrap these as `Settings`; R3 F) | `nas_woken_by_us` |
| `secrets` | `secrets.Store.Get("nas_password")`, `secrets.ErrUnreadable` (R3 F: one secrets API, spec 21/secrets) | s6.4 |
| `runlog` (`commands.go`) | `AppendCommand(runDir, Command, redact)` | shutdown command line |
| `core/target` | `Target`, `Pass`, `FaultError`, `FinishInput`, `FinishResult`, `PrepareOptions`, `MarkerName` | API. NEEDED FROM OWNER (03 s13.3 / core/target): `Target.Prepare(ctx, log, PrepareOptions)` (R3 G; spec 11 follows the same signature) |
| `rclone` (`MarkerPath`, spec 10 s6.3) | `MarkerPath(k, root)` | the only marker-path builder (R3 ER-05); not used inside this package |
| `core/faults` | codes `AAM-NAS-01..07`, `AAM-DST-11` (not raised here), `AAM-SYS-14` | errors |
| `core/runner` (`prepare`, `finish.go`) | retries `Prepare` up to `ConnectRetries` x `ConnectRetryWait` only for faults NAS-01 and NAS-07 (not NAS-02: the wake already waited `WakeTimeout`); persists `nas_shutdown_fail_nights` and clears `nas_woken_by_us` after `Verified`; raises `AAM-NAS-06`; closes class `shutdown`; writes `detail_json.shutdown` | s6.10 |

---

## s4 Data owned

| Item | Access | Rule |
|---|---|---|
| setting `nas_woken_by_us` (03 s3.7) | write: set in wake (s6.3 step 6), clear when seen down (s6.3 step 3); read: Finish | the runner clears it after a verified shutdown (03 s3.7 "runner (finish)") |
| setting `nas_shutdown_fail_nights` | not written here | runner persists `NextFailNights` |
| `<nas.path>\_versions\*` (fy) / `<parent>\_versions\*` (whole_drive) | delete due children only | s6.8 |
| WNet connection `\\host\share` | create / cancel | per occurrence |
| reads | secret `nas_password`; config via Options | |

---

## s5 States and transitions

Prepare (one call):

| State | Event | Next | Action |
|---|---|---|---|
| probing | any of `DownProbes` probes open | connecting | no WoL; flag unchanged |
| probing | all `DownProbes` closed | down | |
| down | - | down-seen | clear `nas_woken_by_us` if set |
| probing (`NoWake`) | all `DownProbes` closed | failed | NAS-01 retryable, no flag read/write, no packet (R3 G) |
| down-seen | WoL disabled | failed | NAS-01 retryable |
| down-seen | WoL enabled | waking | send `WakePackets` packets |
| waking | every packet send failed | failed | NAS-02 retryable |
| waking | - | polling | wake deadline = now + `WakeTimeout` |
| polling | probe open (first time) | stabilising | set `nas_woken_by_us = now` |
| polling | probe open (again) | stabilising | flag already set |
| polling | now >= deadline | failed | NAS-02 retryable |
| polling | closed | polling | sleep `WakePoll` |
| stabilising | sleep `StabilityWait`, re-probe open | connecting | |
| stabilising | re-probe closed | polling | (deadline unchanged) |
| connecting | WNet ok | ready | |
| connecting | 1219 (first) | reconnecting | Cancel(share, force) |
| reconnecting | WNet ok | ready | |
| reconnecting | 1219 | failed | NAS-04 |
| connecting / reconnecting | other error | failed | MapWNetError |
| any | ctx cancelled | failed | return ctx error (runner: stop) |

`nas_woken_by_us` lifecycle across occurrences (F14): set when our WoL made 445 open; stays set while the NAS
stays up (a later retry or occurrence finding it up does not clear it); cleared when Prepare sees the NAS down
(someone else switched it off) or by the runner after a verified shutdown.
(R3 item L) The flag value is the RFC 3339 time it was set and it EXPIRES: Finish ignores a flag older than
`NASWokenFlagMaxAge` (PROPOSED-ADD, default 36 h, bounds 12 h..7 d, config key `nas.woken_flag_max_age_hours` to be added by
spec 01 - NEEDED FROM OWNER 01_config). Without this, a flag left set by a run whose shutdown was skipped (e.g. not_all_good)
would, days later, shut down a NAS that staff had powered on. An unparsable value counts as expired. The age is measured
against the same `Now()` as the rest of Finish.

---

## s6 Algorithms

### s6.1 UNC parsing (pure, `parseUNC`)
Input `nas.path`, e.g. `\\nas01\backup\Data\`. Strip trailing `\`. Must start with `\\`; split the rest on `\`;
element 0 = host, element 1 = share (both non-empty), rest = folders. `Root` = stripped path.
`ShareRoot` = `\\host\share`. Case kept as configured.

### s6.2 Port 445 probe (I/O, `portOpen`)
`Dial(ctx, "tcp", net.JoinHostPort(host, "445"))` with `Port445DialTimeout`; success -> close the conn, return
(true, ""); error -> (false, err text). DNS failure counts as closed.

### s6.3 Prepare, wake half (I/O)
1. Down check: up to `DownProbes` (PROPOSED-ADD constant, 3) probes, `WakePoll` apart. Any open -> skip to
   s6.4 (no WoL, no stability wait, flag unchanged). Reason: one lost 3 s dial to a busy NAS must not make us
   "wake" a NAS that staff are using and later shut it down.
2. Log `nas_wake` `action=down`.
3. Read `nas_woken_by_us`; if non-empty, `Set("nas_woken_by_us", "")` (seen down). Store error: WARN, continue.
   `o.NoWake`: skip this step, and return `FaultError{AAM-NAS-01, Retryable:true, Detail:"port 445 closed (wake suppressed)"}`
   right after step 2 (R3 G: doctor/setup never wake, never touch the flag).
4. If `!WoLEnabled` -> `FaultError{Code:"AAM-NAS-01", Retryable:true, Detail:"port 445 closed and Wake-on-LAN is off"}`.
5. `pkt := MagicPacket(WoLMAC)`; send `WakePackets` (PROPOSED-ADD, 3) packets to `WoLBroadcast:9` (UDP),
   `WakePacketGap` (PROPOSED-ADD, 1 s) apart (no gap after the last). A send error is logged (WARN) and the
   loop continues. All sends failed -> `FaultError{AAM-NAS-02, Retryable:true, Detail:"magic packet could not be sent: <err>"}`.
6. `deadline = Now() + WakeTimeout` (measured from the end of sending). Loop:
   a. probe; open and the flag not yet set by this call -> `Set("nas_woken_by_us", Now() RFC 3339 IST)`
      (store error: WARN, continue; a missing flag only means no shutdown - the safe direction); log
      `nas_wake action=up elapsed_s`.
   b. open -> `Sleep(StabilityWait)`; re-probe; open -> go to s6.4; closed -> log `action=dropped`, continue at c.
   c. `Now() >= deadline` -> `FaultError{AAM-NAS-02, Retryable:true, Detail:"no answer on port 445 within 900 s"}`
      (log `action=timeout`).
   d. `Sleep(WakePoll)`; any Sleep error (ctx cancelled) -> return it.

`MagicPacket` (pure): MAC accepted as `XX:XX:XX:XX:XX:XX` or `XX-XX-XX-XX-XX-XX`, hex any case; output = 6 bytes
`0xFF` followed by the 6 MAC bytes repeated 16 times (102 bytes). All-zero or `FF:FF:FF:FF:FF:FF` -> error
(config already refuses them).

v1 differences (deliberate, per brief): v1 also sent to `255.255.255.255` and used 5 rounds x 10 s; v2 sends to
the configured directed broadcast only, 3 packets 1 s apart (s15 Q1).

### s6.4 Prepare, connect half (I/O)
1. `explicit = Username != ""`.
2. explicit: `pw, err := Secrets.Get("nas_password")`. `ErrUnreadable`/other error ->
   `FaultError{AAM-SYS-14}`. `pw == ""` -> `FaultError{AAM-NAS-03, Retryable:false, Detail:"no NAS password stored"}`.
   Not explicit: password not read; `WNet.Add(ShareRoot, "", "", false)` passes NULL user and password
   (the service identity `.\AamBackupSvc`, OD3).
3. `err := WNet.Add(ShareRoot, Username, pw, explicit)`. nil -> log `nas_connect result=ok`, return nil.
4. Code 1219 (`ERROR_SESSION_CREDENTIAL_CONFLICT`): `WNet.Cancel(ShareRoot, true)` (error ignored, logged),
   then `WNet.Add` once more: nil -> ok; 1219 -> `FaultError{AAM-NAS-04, Retryable:false}`; other -> step 5.
5. Other code -> `fault, retry := MapWNetError(code)`; `FaultError{fault, retry, Detail:"WNet error <code>"}`.
   An error without a Win32 code -> AAM-NAS-07 retryable.

Already connected with the same credentials returns success, so Prepare is idempotent (the audit and every
pass call it).

### s6.5 MapWNetError (pure)

| Win32 code(s) | Name | Fault | Retryable |
|---|---|---|---|
| 5, 86, 1326, 1327, 1328, 1329, 1330, 1331, 1385, 1907, 1909, 1244, 1311 | access denied, invalid password, logon failure, account restriction / hours / workstation, password expired, account disabled, logon type not granted, must change password, locked out, not authenticated, no logon servers | AAM-NAS-03 | no |
| 53, 1231, 1232, 1203, 1222, 1219 (only if reached here) | bad netpath, network/host unreachable, no net or bad path, no network | AAM-NAS-01 | yes (1219: AAM-NAS-04, no) |
| 67, 64, 59, 58, 121, 1208, 1200, 2202, any other | bad net name, netname deleted, unexpected net error, bad server op, semaphore timeout, extended error, bad device, bad username, unknown | AAM-NAS-07 | yes |

Note 1311 (no logon servers) is a domain-controller problem; it is grouped with login failures (no retry)
because a retry 30 min later rarely helps and the person must act.

### s6.6 FreeBytes (I/O)
`DiskFree(ShareRoot + "\\")` (trailing backslash required for UNC). Ok -> (n, nil) (0 is a valid value);
error -> `(0, FaultError{AAM-NAS-05, Retryable:true})`. The runner applies 03 s18.6 step 8
(`FreeBytes >= planned bytes + MinFreeNASBytes`, else AAM-DST-11).

### s6.7 VersionsRoot / VersionsDir (pure)
- fy mode: root = `Root() + "\_versions"`; dir = root + `\` + stamp + `_` + fy.
- whole_drive: root = parent of `Root()` (drop the last `\` element; config guarantees at least one folder
  below the share) + `\_versions`; dir = root + `\` + stamp.
- stamp = `syncStartedAt.In(IST).Format("2006-01-02_1504")` (03 s13.1; IST via the embedded tzdata zone
  `Zone`). Example: `\\nas\b\Data\_versions\2026-11-27_0100_FY26-27`.
In fy mode the `_versions` folder sits at the mirror root beside the FY folders; each pass syncs only
`Root\<fy>`, so `_versions` is never inside a synced tree. In whole_drive mode it is a sibling of the mirror
root (F12).
(R3 item L) whole_drive: the sibling `_versions` lives in the PARENT of the mirror folder, so the NAS account needs
create/write/delete rights on that parent folder, not only on `nas.path`. If it lacks them rclone `--backup-dir`
fails at the first overwrite or delete (NAS-07/transfer fault). Document this in setup help, and doctor row 33
(spec 19, ADDED-R3: `nas_versions_parent_write`, whole_drive only) writes and deletes a probe file `.aam-install-probe`-style
in `VersionsRoot()`'s parent check: creates `VersionsRoot()` if missing, writes and removes `.aam-probe`.

### s6.8 PurgeVersions (I/O, os.Root)
1. `in.ClockResult == "SKEWED"` -> Skipped `clock_skewed` (a wrong clock could make every folder look old).
   OK and UNVERIFIED proceed.
2. `r, err := os.OpenRoot(VersionsRoot())`. Not exist -> Skipped `absent`. Other error -> Skipped
   `unreadable` + Failed entry with the error.
3. List entries of `"."` through the root. For each entry name:
   a. `r.Lstat(name)`: not a directory, or a symlink / irregular (junction) -> keep (count `Kept`), log DEBUG.
   b. `t, ok := ParseStamp(name, SourceMode)`: not ok -> keep.
   c. `ageDays = civil days(today IST of in.Now) - civil date(t)`. `ageDays < VersionsRetentionDays` -> keep
      (this includes future stamps, negative age).
   d. Due: `r.RemoveAll(name)` (Go 1.25 `os.Root.RemoveAll`; cannot escape the root and does not follow links
      out of it). Ok -> Purged; error -> Failed{name, err}, continue with the next.
4. Never removes the `_versions` folder itself, a file directly in it, or anything outside it.
5. Return the result. Errors here are warnings only (post phase, architecture s6.2).

`ParseStamp` (pure): fy mode requires `^(\d{4}-\d{2}-\d{2}_\d{4})_FY\d{2}-\d{2}$`; whole_drive requires
`^(\d{4}-\d{2}-\d{2}_\d{4})$`; group 1 parsed with `time.ParseInLocation("2006-01-02_1504", s, IST)`; an
invalid date/time (e.g. month 13, hour 25) -> not ok.
Boundary: retention 90, stamp date 90 days before today -> purged; 89 -> kept (v1 `>=` parity).

### s6.9 Finish (I/O) - 03 s18.14
Checks in this order (first hit returns `Skipped`, nothing run, `Attempted=false`, `Exit=-1`):
1. `in.RetryPending` -> `retry_pending` (Finish is postponed to after the retry; the runner calls it again).
2. `!ShutdownAfterBackup` -> `shutdown_off`.
3. `Get("nas_woken_by_us")`: error -> `settings_unreadable`; empty or missing -> `not_woken_by_us`; value unparsable or
   `Now() - value > NASWokenFlagMaxAge` (or value in the future by more than 5 min) -> `woken_flag_expired` (R3 L).
4. `!in.AllPassesGood` -> `not_all_good`.
5. `DestIsLocal`: true -> `host_is_local`; error -> `host_check_failed` (both logged ERROR; never shut down this machine).
6. `Attempted=true`. `RunTool(ctx, "shutdown", ShutdownArgs(host), ShutdownCommandLimit)` where
   `ShutdownArgs(host)` = `/m`, `\\` + host, `/s`, `/t`, `60` (`ShutdownDelay` seconds), `/f`, `/c`,
   `AAM Backup finished` (one element). Append a `commands.jsonl` line to `in.RunDir` (step `shutdown`,
   PROPOSED-ADD to the 03 s11.1 step list for commands.jsonl only).
7. SpawnErr / TimedOut -> Error "shutdown command did not run: ...", go to 9. Exit 0 (accepted) or 1190
   (`ERROR_SHUTDOWN_IS_SCHEDULED`) -> step 8. Other exit -> Error "shutdown refused (exit N): <first stderr line>", go to 9.
8. Verify: `start = Now()`; loop: probe 445; closed -> `closedInRow++` else 0; `closedInRow >= ShutdownClosedProbes`
   (PROPOSED-ADD, 2, v1 parity) -> `Verified=true`, break; `Now() - start >= ShutdownVerifyTimeout` -> Error
   "NAS still answers on port 445 after 10 min (shutdown cancelled or ignored)", break; `Sleep(WakePoll)`.
9. `WNet.Cancel(ShareRoot, true)` best effort (after the shutdown, because the existing SMB session may be what
   authorises `shutdown /m` when `nas.username` is set; SPK-18). Also done after a Skipped result, except
   `retry_pending`.
10. Log `nas_shutdown` (attempted, verified, exit, elapsed_s, error). Return the result.

The weekly audit calls Finish once after its last NAS pass with `AllPassesGood` computed by `core/audit`
(s15 Q3).

### s6.10 NextFailNights (pure) - used by runner/finish.go

| prev | result | next | raise AAM-NAS-06 |
|---|---|---|---|
| any | `Verified` | 0 | no (runner also clears `nas_woken_by_us`, closes class `shutdown` with `shutdown_ok`) |
| p | `Attempted && !Verified` | p + 1 | yes only when p + 1 == `ShutdownFailNightsBeforeMail` |
| p | `!Attempted` (Skipped) | p | no |

### s6.11 DestIsLocal (I/O)
1. `ips, hostname, err := LocalAddrs()`; error -> (false, err).
2. host equals (case-insensitive) `localhost`, `hostname`, or `hostname` + any domain suffix (`host` before the
   first `.` equals `hostname`) -> true.
3. host is an IP literal, else `LookupIP(ctx, host)` (error -> (false, err)).
4. Any resolved IP is loopback (127.0.0.0/8, ::1), unspecified, or in `ips` -> true. Else false.

---

## s7 External commands and system calls

| Call | Where | Result handling |
|---|---|---|
| TCP dial host:445 | probe | open/closed only |
| UDP send to broadcast:9 | wake | per-packet error logged; all failed = NAS-02 |
| `WNetAddConnection2W` / `WNetCancelConnection2W` (winsys) | connect, Finish | s6.4, s6.5 |
| `GetDiskFreeSpaceExW` (winsys) | FreeBytes | error = NAS-05 |
| `shutdown.exe /m \\<host> /s /t 60 /f /c "AAM Backup finished"` (winsys `RunSystemTool`) | Finish | 0 / 1190 accepted; other = not accepted; s6.9 |
| `os.OpenRoot`, `Root.Lstat`, `Root.RemoveAll` | PurgeVersions | s6.8 |
| DNS lookup | DestIsLocal | error -> caller fails closed |

The rclone commands using `Root`/`Remote`/`VersionsDir` are 03 s13.2 rows 2-5, 8, 9, 11, 13-15 (with NASX).

---

## s8 Config keys and constants used

| Name | Use |
|---|---|
| `nas.path` | host, share, Root, Remote, versions |
| `nas.username` | explicit credentials or service identity |
| `nas.wol.enabled`, `nas.wol.mac`, `nas.wol.broadcast` | wake |
| `nas.shutdown_after_backup` | Finish step 2 |
| `nas.versions_retention_days` | purge |
| `source.mode` | Remote, versions root, stamp pattern |
| `WakeTimeout` / `WakePoll` / `StabilityWait` | wake loop; `WakePoll` also the shutdown verify interval |
| `Port445DialTimeout` | probe |
| `ShutdownDelay` | `/t` value |
| `ShutdownVerifyTimeout` | verify loop |
| `ShutdownFailNightsBeforeMail` | NextFailNights |
| `ConnectRetries` / `ConnectRetryWait` | runner, not here |
| PROPOSED-ADD `DownProbes` = 3, `WakePackets` = 3, `WakePacketGap` = 1 s, `ShutdownClosedProbes` = 2, `ShutdownCommandLimit` = 120 s | see s6.3, s6.9 |

---

## s9 Logging and events

| Event | Level | When | Fields |
|---|---|---|---|
| `nas_wake` | INFO | action `up_already`, `down`, `sent`, `up`, `dropped`, `timeout`, `flag_cleared`, `flag_set` | `target=nas`, `host`, `elapsed_s`, `attempt` |
| `nas_wake` | WARN | packet send error, settings write error | `error` |
| `nas_connect` | INFO / ERROR | ok / 1219 cancel / fault | `result`, `win32`, `code` |
| `nas_shutdown` | INFO / WARN | every Finish | `skipped`, `attempted`, `verified`, `exit`, `elapsed_s`, `error` |
| `retention` | INFO / WARN | PurgeVersions | `scope=nas_versions`, `purged`, `failed`, `skipped` |

No Event Log writes, no notifications (runner/notify raise AAM-NAS-* from the FAILED row and AAM-NAS-06 from
the counter). Passwords never appear in any field.

---

## s10 Failure behaviour

| Situation | Behaviour | Status / fault |
|---|---|---|
| crash / power loss during wake | flag may be set while the run is ABANDONED; the after_crash retry finds the NAS up and keeps the flag, so a good retry still shuts it down (F14) | ABANDONED -> retry |
| crash during shutdown verify | the shutdown is already scheduled; next Prepare sees down -> flag cleared, WoL | none |
| clock jump forward | wake/verify loops end early (deadline reached) -> NAS-02 / not verified; purge skipped only if the clock check says SKEWED (s15 Q2) | NAS-02 retry |
| clock jump back | loops last longer, bounded by the runner hard deadline / ctx | - |
| runtime disk full | not used here (commands.jsonl append failure only logged) | - |
| SMB flap after connect | rclone fails with SMB phrases | FAILED NAS-01/07 + retry row (10 s6.11) |
| NAS does not wake | NAS-02 after `WakeTimeout`; no shutdown (flag not set) | FAILED NAS-02, retry row |
| error 1219 twice | NAS-04 | FAILED, no retry |
| wrong password / account | NAS-03 | FAILED, no retry |
| share not published yet after boot (67) | NAS-07 | retry via ConnectRetries, then retry row |
| rclone hang on UNC | rclone Tool limits | AAM-TOOL-02 |
| DB locked/busy (settings) | flag write WARN, continue (no shutdown = safe); Finish read error -> Skipped settings_unreadable | none |
| config invalid | `New` not called | - |
| secrets unreadable | explicit credentials -> SYS-14 | FAILED SYS-14 |
| NAS is not Windows (shutdown refused nightly) | counter; mail once at 3 nights | WARNING AAM-NAS-06 once (H16, F42) |
| host resolves to this machine | Finish refuses; guard BLOCKED AAM-DST-07 earlier | BLOCKED DST-07 |

---

## s11 Security notes

- The NAS password goes only into the `WNetAddConnection2W` call (never argv, env, log, DB). With
  `nas.username = ""` no password is read at all (OD3).
- Purge is confined by `os.Root` to the `_versions` folder; names must match the stamp pattern; links are not
  followed. It never deletes the mirror.
- Shutdown is refused for this machine (loopback/local IP/hostname), double-checking config validation.
- `nas_woken_by_us` limits shutdowns to NAS boxes we woke; staff can cancel within `ShutdownDelay` with
  `shutdown /a` on the NAS.
- Accepted risk: ransomware on the server can reach the NAS mirror (owner accepted; `_versions` keeps 90 days).

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| rclone argv, running rclone | `rclone` |
| free-space comparison and AAM-DST-11 | `core/runner` (03 s18.6 step 8) |
| marker / target guard decisions | `core/guard`, `core/runner` |
| retry policy (`ConnectRetries`, retry rows) | `core/runner` |
| fail-night persistence, AAM-NAS-06 raise, clearing the flag after verify | `core/runner` (+ `notify`) |
| MAC discovery (ARP), shutdown probe at install | `setup` (SPK-20) |
| case-sensitivity note for a Linux NAS | `doctor` |

---

## s13 Tests

All unit/component tests use the `Deps` fakes (`testsupport/fakewin` for WNet, ports, shutdown). No test sends
a real packet or shutdown on the development PC.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| NAS-001 | unit | parseUNC | `\\nas01\b\Data\`, `\\10.0.0.5\b`, `\\nas\b\a\b` | host/share/Root/ShareRoot | M3 |
| NAS-002 | unit | parseUNC bad | `C:\x`, `\\host`, `\\\b` | New error | M3 |
| NAS-003 | unit | Remote | fy `FY26-27` / whole_drive | `\\nas01\b\Data\FY26-27` / Root | M3 |
| NAS-004 | unit | VersionsDir fy | syncStartedAt 2026-11-26T19:30Z | `\\nas01\b\Data\_versions\2026-11-27_0100_FY26-27` (IST) | M3 |
| NAS-005 | unit | VersionsDir whole_drive | path `\\nas01\b\Data` | `\\nas01\b\_versions\2026-11-27_0100` | M3 |
| NAS-006 | unit | MagicPacket | `00:11:22:AA:bb:cc`, `00-11-22-aa-BB-CC` | 102 bytes, 6xFF + 16 x MAC | M3 |
| NAS-007 | unit | MagicPacket bad | `00:11:22`, `zz:..`, all zero, all FF | error | M3 |
| NAS-008 | component | already up | first probe open | no SendUDP, flag untouched, no StabilityWait sleep, WNet.Add called | M3 |
| NAS-009 | component | up on probe 2 of 3 | closed, open | same as NAS-008 | M3 |
| NAS-010 | component | down clears flag | 3 closed, flag set, WoL on | flag cleared before the first packet | M3 |
| NAS-011 | component | down, WoL off | | NAS-01 retryable; flag cleared; no packet | M3 |
| NAS-012 | component | packets | WoL on | 3 sends to `192.168.1.255:9`, sleeps of 1 s between (2 sleeps), payload = MagicPacket | M3 |
| NAS-013 | component | packet errors | first send fails / all fail | continue / NAS-02 | M3 |
| NAS-014 | component | wake ok | open at poll 5 | flag = fake Now RFC 3339 IST; Sleep(StabilityWait) once; connect | M3 |
| NAS-015 | component | stability drop | open, re-probe closed, later open, re-probe open | two stability waits; flag set once; ok | M3 |
| NAS-016 | component | wake timeout boundary | fake clock: open at deadline - 1 poll / never | ok / NAS-02 retryable | M3 |
| NAS-017 | component | flag write fails | Settings.Set error | WARN, Prepare continues ok | M3 |
| NAS-018 | component | ctx cancelled while polling | | ctx error returned, flag not set | M3 |
| NAS-019 | component | service identity | Username "" | Add(share, "", "", false); Secrets.Get never called | M3 |
| NAS-020 | component | explicit creds | Username `NAS\aam`, password `pw` | Add(share, `NAS\aam`, `pw`, true) | M3 |
| NAS-021 | component | password missing / unreadable | "" / ErrUnreadable | NAS-03 / SYS-14 | M3 |
| NAS-022 | component | 1219 then ok | | Cancel(share, true) once; second Add ok | M3 |
| NAS-023 | component | 1219 twice | | NAS-04 not retryable; Cancel once; Add twice | M3 |
| NAS-024 | unit | MapWNetError table | every code of s6.5 + 999 | per row | M3 |
| NAS-025 | component | error without code | | NAS-07 retryable | M3 |
| NAS-026 | component | Prepare twice | NAS up | second call no WoL, ok | M3 |
| NAS-027 | component | FreeBytes | ok 0 / ok 5 GiB / error | (0,nil) / (n,nil) / NAS-05 retryable; path `\\nas01\b\` | M3 |
| NAS-028 | unit | DestIsLocal | host = hostname (other case), `HOSTNAME.corp.local`, `localhost`, `127.0.0.5`, `::1`, local IP, other IP, lookup error | true x6 / false / error | M3 |
| NAS-029 | component | Finish skip order | each Skipped reason alone, and retry_pending + shutdown_off together | the first in s6.9 order; RunTool never called | M3 |
| NAS-030 | unit | ShutdownArgs | host `nas01` | `[/m \\nas01 /s /t 60 /f /c AAM Backup finished]` (8 elements) | M3 |
| NAS-031 | component | shutdown exits | 0 / 1190 / 5 / spawn error / timeout | verify / verify / Attempted, not verified, Error has `exit 5` / Error / Error | M3 |
| NAS-032 | component | verify | probes open x20 then closed,closed / open,closed,open,closed,closed / always open | verified / verified at the 5th / not verified after ShutdownVerifyTimeout | M3 |
| NAS-033 | component | WNet cancel after Finish | verified / skipped not_all_good / retry_pending | Cancel called / called / not called | M3 |
| NAS-034 | component | commands.jsonl | attempted shutdown | one line, step `shutdown`, argv as NAS-030 | M3 |
| NAS-035 | unit | NextFailNights | (0,V), (0,F), (1,F), (2,F), (3,F), (5,V), (2,Skipped) | 0,no / 1,no / 2,no / 3,yes / 4,no / 0,no / 2,no | M3 |
| NAS-036 | unit | ParseStamp | fy: `2026-11-27_0100_FY26-27` ok; `2026-13-01_0100_FY26-27`, `2026-11-27_2500_FY26-27`, `2026-11-27_0100_FY26-27x`, `2026-11-27_0100` -> no; whole_drive: `2026-11-27_0100` ok, fy name -> no | | M3 |
| NAS-037 | component | purge age boundary | temp dir; retention 90; stamps 91, 90, 89 days old, tomorrow | 91, 90 purged; 89, tomorrow kept | M3 |
| NAS-038 | component | purge keeps | file in `_versions`, non-matching dir, symlink/junction dir pointing to a folder outside | all kept; outside folder untouched | M3 |
| NAS-039 | component | purge confinement | due folder containing a link to an outside folder with a file | due folder removed; outside file still exists | M3 |
| NAS-040 | component | purge skips | `_versions` absent / clock SKEWED / UNVERIFIED | absent / clock_skewed / runs | M3 |
| NAS-041 | component | purge partial failure | one due folder with a read-only locked file (fake remove error) | others purged; Failed lists it | M3 |
| NAS-042 | component | purge whole_drive root | whole_drive mode | lists `<parent>\_versions` | M3 |
| NAS-043 | unit | no secret in logs | explicit creds Prepare ok/fail | log text has no password | M3 |
| NAS-044 | component | woken flag expiry (R3 L) | flag = Now-35h / Now-37h / garbage / Now+10min; all other Finish conditions met | 35h: shutdown runs; 37h, garbage, future: Skipped `woken_flag_expired`, RunTool never called | M3 |
| NAS-045 | component | NoWake (R3 G) | all probes closed, WoL on, flag set, `PrepareOptions{NoWake:true}` | NAS-01 retryable; SendUDP never called; flag unchanged; Settings.Set never called | M3 |
| NAS-046 | component | NoWake with NAS up | probe open | WNet.Add called, nil; no flag write | M3 |
| INT-NAS-001 | integration (VM share) | WNet explicit + 1219 | pre-connect the same share with other creds, then Prepare | cancel + retry ok | M3 |
| INT-NAS-002 | integration (VM) | session inherited by rclone | service runs as `.\AamBackupSvc`; WNet with NAS user; rclone lsjson UNC | exit 0 (SPK-26) | M3 |
| INT-NAS-003 | integration (VM) | free space UNC | | value matches `Get-PSDrive`/share size within 1 % | M3 |
| INT-NAS-004 | acceptance (VM share + trial box NAS share) | case-only rename (SPK-03) | `Report.xlsx` -> `report.xlsx` on source; row 8 sync | mirror keeps the file; nothing in `_versions` for it; deletes 0 | M3 |
| INT-NAS-005 | integration (VM, owner present) | real shutdown | WoL-flag set, Finish | 445 closes within 10 min, Verified (SPK-18) | M3 |
| INT-NAS-006 | integration (VM pair) | magic packet on the wire | UDP listener VM on the subnet | 3 packets of 102 bytes received on port 9 (broadcast socket works) | M3 |
| INT-NAS-007 | integration (VM share) | purge on UNC with os.Root | due/kept folders, a junction | as NAS-037/038 on SMB | M3 |
| INT-NAS-008 | integration (VM share) | track-renames + backup-dir + delete-after on SMB | rename + delete | moves not counted by `--max-delete`; deleted file in `_versions` (SPK-10 M3) | M3 |
| INT-NAS-009 | integration (trial box) | backup semantics as AamBackupSvc | DENY ACE test file | copied (SPK-11, OD2, mandatory) | M3 |

---

## s14 Mutation-check targets

1. Down check: "any of DownProbes open" mutated to "all open" or to one probe.
2. Flag set only after 445 opens (moving the set before the packets must fail NAS-016 never-opens case).
3. Flag cleared only when seen down (mutation clearing on "already up" fails NAS-008).
4. Stability re-probe required (skipping it fails NAS-015).
5. 1219 retry exactly once (no retry / two retries fail NAS-022/023).
6. MapWNetError rows (moving 1326 to NAS-07 fails NAS-024).
7. Finish check order and each condition (removing `AllPassesGood` or the flag check fails NAS-029).
8. Verify `closedInRow >= ShutdownClosedProbes` vs `>`; reset on open.
9. NextFailNights `== ShutdownFailNightsBeforeMail` vs `>=` (repeat mails) and reset on verified.
10. Purge `ageDays < retention` keep vs `<=`; future stamp kept; non-dir kept.
11. DestIsLocal loopback range check (127.0.0.5 must be local).
12. Flag age check in Finish (`>` vs `>=`, removing it fails NAS-044); NoWake branch (removing it fails NAS-045).

---

## s15 UNVERIFIED items and open questions

| Item | Spike |
|---|---|
| case-only rename on real SMB with `--ignore-case-sync --track-renames` (R3 A; flag name via `rclone help flags` at M0) | SPK-03 (M3 acceptance) |
| WNet session inherited by rclone child as `.\AamBackupSvc` | SPK-26 |
| `shutdown /m` as the service identity; whether the WNet session authorises it with `nas.username` set | SPK-18 |
| track-renames + backup-dir + delete-after on SMB | SPK-10 |
| backup semantics as the service account | SPK-11 |
| lsjson exit 3 for a missing NAS folder | SPK-25 |
| Go UDP broadcast socket option on Windows (SO_BROADCAST) | INT-NAS-006 (PROPOSED-ADD spike if it fails) |
| `os.Root` behaviour with junctions on an SMB share | INT-NAS-007 |

Open questions (for Opus):
- Q1: v1 sent each magic packet to `255.255.255.255` as well as the directed broadcast, 5 rounds x 10 s. The
  brief fixes 3 packets 1 s apart to the configured broadcast. Keep, or add the limited broadcast too?
- Q2: purge with a clock that is UNVERIFIED (offline check) is allowed. A wrong forward clock that the offline
  check cannot detect could purge early. Accept (only folders older than 90 days by the wrong clock), or
  require OK?
- Q3: 03 s18.14 defines "every pass row good" for backup occurrences only. For the weekly audit, which audit
  statuses count as good for the shutdown (VERIFIED, PENDING_BACKUP; AUDIT_FAILED?)? Spec 13/07 must decide;
  this package only takes `AllPassesGood`.
- Q4: a change of `source.mode` leaves the old `_versions` root unpurged (and in fy -> whole_drive the old
  `nas.path\_versions` becomes part of the mirror tree). `source.mode` is a risky key; document in the
  settings help or doctor.
