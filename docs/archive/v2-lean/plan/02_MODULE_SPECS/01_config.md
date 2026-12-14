# 01 internal/config + internal/secrets - operator settings (config.toml) and stored secrets (secrets.dpapi)

## s1 Purpose and scope

`internal/config` owns `config.toml` (03 s8): the Go structs, defaults and bounds, a strict loader that names the
key and line of every decode error, validation (errors and warnings, incl. every cross-field rule and the
heavy-job schedule-overlap warning), an atomic Save (tmp + fsync + `.bak` + `config_changes` row +
`schedule_changed_at:<job>:<target>`), the change diff, and the risky-key / restart-key classification used by
`web` (Settings page).

`internal/secrets` owns `secrets.dpapi` (03 s10.5): load/save through machine-scope DPAPI, per-name get/set,
value validation for `aam set-secret` and the Settings page (Gmail app password, GCS key JSON, NAS password),
session-key generation and rotation. An unreadable or undecryptable file is fault `AAM-SYS-14` (fail closed).

Implements: architecture D9, s8, s8.1 secrets paragraph; H1 (setup writes config), H14 (new Gmail app password);
F35 (`schedule_changed_at`), F04 floor input; R-edit "about 25 operator keys"; OD3 (`nas.username` "" = service
account), OD5 (`healthcheck_url`).

Prefix: CFG-001..CFG-199 (config), CFG-201..CFG-299 (secrets), INT-CFG-201.. (Windows DPAPI integration).

## s2 Files

| File | Responsibility |
|---|---|
| `internal/config/config.go` | Config structs exactly as 03 s8; `MMDD`, `Hundredths` types; key table (`Keys`) |
| `internal/config/defaults.go` | defaults + bounds table (s8 below); `Default()` |
| `internal/config/load.go` | `Load(path)` strict decode (go-toml/v2 `DisallowUnknownFields`), secret-key special error |
| `internal/config/validate.go` | `Validate(cfg, env) []Problem` (errors and warnings) |
| `internal/config/save.go` | `Save(...)` atomic + `.bak` + diff + recorder call; `Diff`, `RiskyKeys`, `RestartKeys`, `ScheduleJobs`, `Effective` |
| `internal/config/bwlimit.go` | bwlimit / timetable syntax check (03 s8.3) |
| `internal/config/*_test.go` | CFG-001..199 |
| `internal/secrets/secrets.go` | Load/Save `secrets.dpapi`; Get/Set by name; validators; session key |
| `internal/secrets/secrets_test.go` | CFG-201..299 |

## s3 Public API

### s3.1 config types

```go
type Config struct {
    SchemaVersion int           `toml:"schema_version"`
    FirmName      string        `toml:"firm_name"`
    Source        Source        `toml:"source"`
    FY            FYConfig      `toml:"fy"`
    Cloud         Cloud         `toml:"cloud"`
    NAS           *NAS          `toml:"nas"`          // nil = [nas] table absent = NAS leg off
    Guards        Guards        `toml:"guards"`
    Rclone        Rclone        `toml:"rclone"`
    Jobs          Jobs          `toml:"jobs"`
    Notifications Notifications `toml:"notifications"`
    Dashboard     Dashboard     `toml:"dashboard"`
}
type Source struct { Mode string `toml:"mode"`; Path string `toml:"path"` }           // "fy" | "whole_drive"
type FYConfig struct { OverlapActivateOn MMDD `toml:"overlap_activate_on"`; OldYearDeadline MMDD `toml:"old_year_deadline"` }
type Cloud struct { Bucket, Prefix, Schedule string; MaxHours int; BWLimit, SeedBWLimit string }   // tags bucket, prefix, schedule, max_hours, bwlimit, seed_bwlimit
type NAS struct {
    Path, Username, Schedule string; MaxHours int; BWLimit string
    VersionsRetentionDays int `toml:"versions_retention_days"`
    WOL WOL `toml:"wol"`; ShutdownAfterBackup bool `toml:"shutdown_after_backup"`
}
type WOL struct { Enabled bool; MAC string; Broadcast string }                         // tags enabled, mac, broadcast
type Guards struct { MaxDeleteFiles int64; MaxDeletePercent Hundredths; MinDeleteFloorFiles int64 } // max_delete_files, max_delete_percent, min_delete_floor_files
type Rclone struct { NoOutputMinutes int `toml:"no_output_minutes"` }
type Jobs struct { WeeklyAudit string; AuditMaxHours int; WeeklyReport, MonthlyReport bool }      // weekly_audit, audit_max_hours, weekly_report, monthly_report
type Notifications struct { SMTPHost string; SMTPPort int; SMTPUsername, Sender string; Alerts, Reports []string; HealthcheckURL string }
                                // smtp_host, smtp_port, smtp_username, sender, alerts, reports, healthcheck_url
type Dashboard struct { Listen, PublicURL string }                                     // listen, public_url

type MMDD struct { Month, Day int }       // String() "MM-DD"; parsed from a TOML string
type Hundredths int64                     // percent * 100, exact; 10 -> 1000, 12.5 -> 1250; Float() float64; String() "12.5"

type Severity int                         // SevError, SevWarning
type Problem struct {
    Key      string   // dotted key, e.g. "nas.max_hours"; "" for whole-file problems (syntax)
    Line     int      // 1-based line in config.toml; 0 when not known (validation problems)
    Severity Severity
    Code     string   // short machine id: "unknown_key", "secret_in_config", "type", "syntax", "required", "bound", "format", "cross", "overlap", "path_missing", "wol_shutdown"
    Msg      string   // plain English, one sentence, names the key and the allowed range/format
}
type Invalid struct { Problems []Problem }       // error type; Error() = first problem's "key (line N): msg"
var ErrNotFound = errors.New("config: config.toml not found")
var ErrSecretInConfig = errors.New("a secret must not be in config.toml; use aam set-secret") // exact text 03 s8
```

### s3.2 config functions

| Signature | Does | Called by |
|---|---|---|
| `Default() Config` | defaults of s8 for every key that has one; required keys empty; `NAS` nil | setup (answers -> config), tests |
| `Load(path string) (*Config, error)` | read + strict decode + defaults; error is `ErrNotFound`, an I/O error, or `*Invalid` (decode problems only, with lines) | app (startup, reload after Save), cli (every verb that needs config), watchdog (to detect SYS-12), doctor, support |
| `Validate(c *Config, env Env) []Problem` | bounds + formats + cross-field errors + warnings (s6.3) | app, cli, web (before Save), doctor (shows warnings), setup |
| `LoadAndValidate(path string, env Env) (*Config, []Problem, error)` | Load, then Validate; returns `*Invalid` with all error-severity problems if any; the `[]Problem` result holds the warnings | app, cli, watchdog |
| `Diff(old, new *Config) []Change` | key-by-key change list in s8.1 key order; `old == nil` lists every key with Old "" | Save, web (preview) |
| `RiskyKeys(ch []Change) []string` | keys of `ch` whose s8.1 "Risky" column is yes | web POST /settings |
| `RestartKeys(ch []Change) []string` | keys whose "Hot or restart" column is restart (`nas` table presence, `dashboard.listen`) | web (shows "restart needed"), app |
| `ScheduleJobs(ch []Change) []JobTarget` | (job, target) pairs whose tick floor must move (s6.6) | Save |
| `Effective(running, onDisk *Config) *Config` | the config the running service uses after a hot reload: `onDisk` with restart keys kept at `running` values (s6.7) | app (reload) |
| `Save(ctx, path string, old, new *Config, actor string, rec Recorder, now time.Time) error` | atomic save (s6.5) | web POST /settings, setup (first install, `old=nil`) |

```go
type Env struct {                      // all I/O used by Validate; tests pass fakes
    PathExists func(p string) (bool, error)
    LocalNames func() []string          // computer name, FQDN, "localhost" (lower-case compare)
    LocalIPs   func() []net.IP          // every local IPv4/IPv6 address
}
func DefaultEnv() Env                   // os.Stat; os.Hostname + "localhost" (+ FQDN when app injects winsys.ComputerNames); net.InterfaceAddrs
type Change struct { Key, Old, New string }  // values rendered per s6.5 step 2
type JobTarget struct { Job, Target string }
type Recorder interface {               // implemented by *store.DB (configchanges.go); config never imports store
    RecordConfigChange(ctx context.Context, rc ConfigChangeRecord) error
}
type ConfigChangeRecord struct {
    At time.Time; Actor string; Diff []Change
    ScheduleJobs []JobTarget             // write schedule_changed_at:<job>:<target> = At for each
    ClearDBRestored bool                 // always true for a real save (03 s3.7 db_restored_from "acknowledged by a config save")
}
var ErrNotApplied = errors.New("config: change recorded but config.toml could not be replaced")
```

### s3.3 secrets API

```go
type Secrets struct { SMTPPassword, GCSKeyJSON, NASPassword string; SessionKey []byte } // SessionKey exactly 32 bytes
const ( NameSMTPPassword = "smtp_password"; NameGCSKeyJSON = "gcs_key_json"; NameNASPassword = "nas_password" ) // 03 s10.5
var ErrNotFound   = errors.New("secrets: secrets.dpapi not found")
var ErrUnreadable = errors.New("secrets: secrets.dpapi cannot be read or decrypted")   // maps to AAM-SYS-14
var ErrUnknownName = errors.New("secrets: unknown secret name")
type Warning struct { Msg string }

// (R3 F: ONE secrets API = secrets.Store. The package-level Load/Save/Set of the first draft are now unexported helpers.)
type Cipher interface {                                    // R3 T: winsys.Protect/Unprotect adapter in production (secrets does NOT import winsys; app wires winsys.DPAPI{}); identity+magic-prefix cipher in tests (29)
    Protect(plain []byte) ([]byte, error)
    Unprotect(blob []byte) ([]byte, error)
}
type Store struct{ /* path, cipher, mutex */ }
func Open(path string, c Cipher) *Store                    // no I/O; every method below reads/writes the file fresh (CLI set-secret takes effect at once)
func (st *Store) Snapshot() (Secrets, error)               // ErrNotFound | ErrUnreadable (wrapped cause); was Load
func (st *Store) Get(name string) (string, error)          // ErrUnknownName; session_key not readable by name (use SessionKey)
func (st *Store) IsSet(name string) (bool, error)          // value non-empty; never returns the value (doctor, status, web "set/not set")
func (st *Store) Set(name string, value []byte) ([]Warning, error) // Snapshot -> validate+normalise -> replace one field -> atomic save
func (st *Store) SessionKey() ([]byte, error)              // exactly 32 bytes (web auth)
func (st *Store) RotateSessionKey() error                  // new key -> save (ends every dashboard session)
func (st *Store) Create() error                            // setup only: new file with empty passwords + new session key; refuses if file exists
func NormalizeSMTPPassword(v string) (string, []Warning, error)
func ValidateGCSKey(data []byte) (clientEmail string, err error)
func ValidateNASPassword(v string) error
func NewSessionKey() ([]byte, error)                       // crypto/rand, 32 bytes
```

| Function | Called by |
|---|---|
| `Store.Snapshot` (was `Load`) | app (startup and each use: runner prepare for gcs_key_json / nas_password, notify per send), watchdog (no: it uses last_good_alerts.json), web (auth: session key), cli `set-secret`, doctor |
| `Set`, `NormalizeSMTPPassword`, `ValidateGCSKey`, `ValidateNASPassword` | cli `set-secret`, web POST `/settings/secret`, setup (answers) |
| `Create`, `NewSessionKey` | setup (first install) |
| `RotateSessionKey` | cli `set-secret --rotate-session-key` |

### s3.4 Required from other modules
- `core/schedule.Parse(s) (Spec, error)` and `schedule.FirstOverlap(a Spec, aHours int, b Spec, bHours int) (Overlap, bool)` (spec 06; R3 F: there is no `Overlaps`) for the grammar check and the overlap warning.
- `secrets.Cipher` (above); production adapter = `winsys.DPAPI{}` implementing `Protect`/`Unprotect` (spec 21), machine scope, flags `CRYPTPROTECT_LOCAL_MACHINE | CRYPTPROTECT_UI_FORBIDDEN`, no entropy (spec 21). `fakes_other.go` provides a reversible fake on non-Windows.
- `winsys.ComputerNames() []string` (NetBIOS name + DNS FQDN) injected into `Env.LocalNames` by app/cli (spec 21 owns it; R3: no longer PROPOSED).
- `store.(*DB).RecordConfigChange` (spec 02) as the `Recorder`.
- `buildinfo.IST()`, `buildinfo.TS()` (spec 28) for timestamps (R3 F: `buildinfo.IST()` is the one name; `Location()` does not exist).

### s3.5 Provided to (consistent with 01 s4)
app (load, effective, reload), cli (load for every verb; exit 5 mapping), web (validate, diff, risky/restart, save; secrets set), setup (default, save, secrets create), watchdog (load only to detect invalid config), doctor (warnings), support (load, for the redacted copy), notify (reads Config fields), runner/sched/report (read Config fields only).

## s4 Data owned

| Item | Ref | Access |
|---|---|---|
| `Root\config.toml`, `config.toml.bak`, `config.toml.tmp` | 03 s10.1, s8.4 | write (Save), read (Load) |
| `Root\secrets.dpapi` (+ `secrets.dpapi.tmp`, PROPOSED-ADD temp name) | 03 s10.5 | write/read |
| `config_changes` row, `schedule_changed_at:<job>:<target>`, `db_restored_from` = '' | 03 s3.5, s3.7 | written only through `Recorder` (store owns SQL) |

It reads nothing else.

## s5 States and transitions

config: none (stateless functions). secrets file: `absent` -> `Create` -> `present`; `present` -> `Set`/`RotateSessionKey` -> `present`; a file that fails to decrypt is `unreadable` (no automatic transition; a person re-runs setup or `set-secret` for every name, which calls `Create` only after the operator deletes the bad file - H1 path; doctor shows the steps of `AAM-SYS-14`).

## s6 Algorithms

### s6.1 Load (I/O: read file; rest pure)
1. Read the whole file. Missing -> `ErrNotFound`. Other read error -> wrapped error (caller: exit 5 + Event Log 190).
2. If it starts with UTF-8 BOM `EF BB BF`, drop the 3 bytes. If it starts with `FF FE` or `FE FF` (UTF-16) -> `*Invalid{Key:"", Code:"syntax", Msg:"config.toml must be saved as UTF-8"}`.
3. Decode with go-toml/v2 `NewDecoder(r).DisallowUnknownFields()` into a private `raw` struct mirroring Config where every scalar is a pointer (`*int64`, `*string`, `*bool`, `*float64`), lists are `*[]string` and `nas` is `*rawNAS` (nil = table absent). Integers decode as `int64` first, so values outside `int` range become a bound error, not a panic.
4. Decode error handling:
   - `*toml.StrictMissingError`: for each entry `e` in `.Errors`: key = `strings.Join(e.Key(), ".")`, line = `e.Position()` row. If the **last element** of the key (lower-case) is one of `password`, `smtp_password`, `nas_password`, `gcs_key`, `gcs_key_json`, `session_key` -> Problem Code `secret_in_config`, Msg = `ErrSecretInConfig` text + " (key <key>)". Otherwise Code `unknown_key`, Msg "unknown setting <key>". All entries are reported (not only the first). Secret problems are ordered first.
   - `*toml.DecodeError` (syntax or type mismatch): one Problem, Code `syntax` or `type` (type when the message contains "cannot decode"), Line = `Position()` row, Key = `strings.Join(Key(), ".")` when non-empty.
   - Any other error: one Problem Code `syntax`, Line 0.
   Return `*Invalid`.
5. Build Config from raw: absent optional keys take the s8 default; absent required keys -> Problem Code `required`, Line 0, Msg "<key> is required". Required: `schema_version`, `firm_name`, `source.mode`, `source.path`, `cloud.bucket`, `notifications.smtp_username`, `notifications.sender`; inside a present `[nas]`: `nas.path`. An empty `[nas]` table with no `path` is a `required` error (not "NAS off").
6. Conversions (Code `format`): MMDD from `"MM-DD"` (regex `^[0-9]{2}-[0-9]{2}$`, month 1..12, day valid for that month with February = 28 days; `02-29` is rejected because it does not exist every year); `max_delete_percent` float -> Hundredths: `h = round(v*100)`; if `|v*100 - h| > 1e-6` -> Problem "at most 2 decimals"; integer TOML values are accepted for the percent (UNVERIFIED that go-toml/v2 decodes a TOML integer into `*float64`; CFG-024 proves it; if not, `raw` uses `any` and accepts int64 or float64).
7. Return `*Invalid` if any problem from steps 4-6, else `*Config`. Load never calls Validate.

### s6.2 Defaults and bounds
See s8 table. `Default()` returns it; Load fills absent keys from it.

### s6.3 Validate (pure except `env` calls)
Returns problems in s8.1 key order, then cross-field rules, then warnings. Each rule below is one Problem when it fails.

Field rules (error):
1. `schema_version == 1` (Code `bound`, Msg "schema_version must be 1").
2. `firm_name`: 1..80 Unicode characters (runes, after no trimming), no rune < 0x20 or == 0x7F.
3. `source.mode` in {`fy`, `whole_drive`}.
4. `source.path`: matches `^[A-Za-z]:\\` (drive-letter absolute), no `\\` prefix (UNC), no `/`, no `..` element, no trailing `\` except a drive root (`E:\`), no control chars.
5. MMDD ranges: `fy.overlap_activate_on` in 10-01..12-31 or 01-01..03-31 (compare (month, day) tuples); `fy.old_year_deadline` in 04-02..06-30.
6. `cloud.bucket`: 3..63 chars, only `[a-z0-9._-]`, first and last char `[a-z0-9]`, no `..`, not a dotted quad `^[0-9]{1,3}(\.[0-9]{1,3}){3}$`.
7. `cloud.prefix`: "" or (max 200 chars, no leading or trailing `/`, no `..` element, no `\`, no control chars).
8. Schedules `cloud.schedule`, `nas.schedule`, `jobs.weekly_audit`: `schedule.Parse` succeeds (03 s8.2); Msg names the grammar.
9. Integer bounds (s8 table; Code `bound`, Msg "<key> must be between <min> and <max>").
10. `cloud.bwlimit`, `cloud.seed_bwlimit`, `nas.bwlimit`: `bwlimit.Check` (s6.4).
11. `nas.path` (when NAS present): matches `^\\\\[^\\/]+\\[^\\/]+(\\[^\\/]+)*$` (UNC `\\host\share[\folder...]`), no `..` element, no trailing `\`.
12. `nas.username`: "" or `^[^\\@/:*?"<>|]+$` (user) or `^[^\\]+\\[^\\]+$` (DOMAIN\user or HOST\user). Max 104 chars (Windows limit; PROPOSED-ADD bound, see s15).
13. `nas.wol.mac` (when `nas.wol.enabled`): `^[0-9A-Fa-f]{2}([:-][0-9A-Fa-f]{2}){5}$` with one separator kind throughout; not `00:00:00:00:00:00`; not `FF:FF:FF:FF:FF:FF`. Required when enabled.
14. `nas.wol.broadcast` (when enabled): `net.ParseIP` is IPv4. Required when enabled.
15. Email addresses (`smtp_username`, `sender`, each of `alerts`/`reports`): `net/mail.ParseAddress` succeeds, the result has no display name (`addr.Name == ""`) and `addr.Address == input` after trimming spaces; contains exactly one `@` with a dot in the domain.
16. `notifications.alerts`, `notifications.reports`: each at most 20 entries; duplicates (case-insensitive) within one list are an error.
17. `notifications.smtp_host`: hostname `^[A-Za-z0-9]([A-Za-z0-9-]{0,62})(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}))*$` or an IP.
18. `notifications.healthcheck_url`: "" or `url.Parse` ok with Scheme `https`, non-empty Host, no user info, no fragment.
19. `dashboard.listen`: `net.SplitHostPort` ok; host "" or a valid IP or hostname; port integer 1..65535.
20. `dashboard.public_url`: "" or `https://` URL with host, no path other than "" or "/", no query, no fragment.

Cross-field rules (error, Code `cross`):
21. `notifications.sender` equals `notifications.smtp_username` (case-insensitive compare of the whole address). Msg "Gmail sends only as the logged-in account: sender must equal smtp_username".
22. `alerts` and `reports` not both empty.
23. NAS host not this machine: host = the part between `\\` and the next `\`. Error if (lower-case) host equals any `env.LocalNames()` entry, or `localhost`, or parses as an IP that is in `env.LocalIPs()`, in 127.0.0.0/8, or equals `::1`. No DNS lookup (the runtime target guard `AAM-DST-07` covers names that resolve to this machine).
24. `whole_drive` mode with NAS: `nas.path` has at least one folder below the share (3+ path elements after `\\`), because the `_versions` sibling lives in the parent (03 s13.1).
25. `source.path` not inside `nas.path` and `nas.path` not inside `source.path` (case-insensitive prefix compare on `\`-terminated forms). (With a local source and a UNC NAS path this can only fail for a `\\?\`-style source, which rule 4 already refuses; the rule stays as defence.)

Warnings (Severity warning; never refuse):
26. Code `path_missing`: `env.PathExists(source.path)` false -> "source.path does not exist now". An error from PathExists -> same warning with the error text.
27. Code `wol_shutdown`: `nas.shutdown_after_backup == true` and `nas.wol.enabled == false` -> "the NAS is shut down only when this program woke it; with Wake-on-LAN off it is never shut down".
28. Code `overlap`: heavy-job window overlap. Windows: cloud (`cloud.schedule`, `cloud.max_hours`), nas if present (`nas.schedule`, `nas.max_hours`), audit (`jobs.weekly_audit`, `jobs.audit_max_hours`). For each pair, `schedule.FirstOverlap(a, ha, b, hb)` (R3 F; spec 06 s6.6 defines the reference span; the warning lists the two jobs and the first overlapping time, e.g. "the cloud backup (18:00 + 6 h) can still run at 01:00 when the NAS backup starts; the second one waits"). Skipped when either schedule failed to parse (that is already an error).
Validate stops nothing: it always returns the full list.

### s6.4 bwlimit.Check (pure)
Input string `s`. Accept: `""`; `off`; a rate `^[0-9]+(\.[0-9]+)?[KMGkmg]?$`; a timetable = one or more entries separated by single spaces, each `HH:MM,<rate|off>` with HH 00..23, MM 00..59, strictly increasing times. Anything else -> error naming the first bad entry. Value is passed to rclone unchanged (03 s8.3).

### s6.5 Save (I/O)
Input: path, old (nil on first write), new, actor (`web:admin`, `setup`, `cli:<DOMAIN\user>`), rec, now.
1. `Validate(new, DefaultEnv())`; any error problem -> return `*Invalid` (nothing written).
2. `ch := Diff(old, new)`. Value rendering: int/int64 decimal; Hundredths via `String()` (`10`, `12.5`, `12.25`); bool `true`/`false`; string as-is (no quotes); MMDD `MM-DD`; lists as JSON array text `["a@b.in","c@d.in"]`; the `nas` table itself as key `nas` with `absent`/`present` (emitted only when presence changes; when it becomes absent, the `nas.*` keys are not listed individually). If `len(ch) == 0` and `old != nil`: return nil (no file write, no row).
3. Marshal `new` with go-toml/v2 (table order of s8.1, `nas` omitted when nil, `wol` as `[nas.wol]` sub-table). Write `config.toml.tmp` (O_CREATE|O_TRUNC|O_WRONLY), `Sync`, `Close`. Failure -> remove tmp, return error (nothing changed).
4. Re-decode the tmp bytes with `Load` semantics (round-trip check); a difference from `new` (`Diff(new, reloaded)` non-empty) -> remove tmp, return error "save round-trip failed" (fail closed).
5. `rec.RecordConfigChange(ctx, {At: now, Actor, Diff: ch, ScheduleJobs: ScheduleJobs(ch), ClearDBRestored: true})` (one store tx). When `old == nil`: `ScheduleJobs` empty (the install floor is `installed_at`). Failure -> remove tmp, return error (nothing changed).
6. If `config.toml` exists: copy it to `config.toml.bak` (overwrite; one copy), `Sync`. Failure -> step 8.
7. `os.Rename(tmp, config.toml)` (replaces on Windows). Failure -> step 8.
8. (R3 ER-06) Rename failure (only when 6 or 7 failed after 5 committed): call `rec.RecordConfigChange` a second time with `Actor: "system:rename_failed"`, `Diff` = ONE entry `{Key: "rename_failed", Old: "", New: <cause text without secrets>}`, no ScheduleJobs, `ClearDBRestored:false`; remove tmp; return `ErrNotApplied` wrapping the cause. The first row is NOT reverted or swapped: history may show an unapplied change (followed by its `rename_failed` row), but it never hides an applied one.
9. Log event `config_saved` with `actor` and the list of keys (values never logged for lists of emails beyond count).
Order note: (R3 ER-06, decided) the `config_changes` row (and `schedule_changed_at`) is written **before** the atomic rename so a crash cannot leave a changed schedule without its F35 floor; 03 s8.4 is aligned to this. EC-CFG-1 is closed.

### s6.6 ScheduleJobs (pure)
Mapping from changed key to tick floors (03 s3.7 `schedule_changed_at:<job>:<target>`):

| Changed key | (job, target) pairs |
|---|---|
| `cloud.schedule` | (backup, cloud) |
| `nas.schedule`, `nas` (presence) | (backup, nas), (weekly_audit, nas) when presence changed; only (backup, nas) for `nas.schedule` |
| `jobs.weekly_audit` | (weekly_audit, cloud), (weekly_audit, nas) - see Errata candidate EC-CFG-2: the job-table key of the audit is defined by spec 08; if it is `(weekly_audit, "")`, the mapping is that single pair |
| `jobs.weekly_report` | (weekly_report, "") |
| `jobs.monthly_report` | (monthly_report, "") |

Any other key: none. Duplicates removed; order as listed.

### s6.7 Effective (pure) - hot vs restart
`Effective(running, onDisk)` returns a copy of `onDisk` where: `Dashboard.Listen` = `running.Dashboard.Listen`; NAS presence follows `running` (if `running.NAS == nil` the result has `NAS = nil`; if `running.NAS != nil` and `onDisk.NAS == nil` the result keeps `running.NAS`; if both present the result uses `onDisk.NAS`). All other keys come from `onDisk` and take effect at the moment named in s8.1 column "Hot or restart" because readers read the current pointer: "next job" = read once when a pass starts (runner keeps that snapshot for the whole pass), "next mail" = read per send, "tick" = read per tick, "next maintenance/audit/post" = read when that step starts. `RestartKeys(Diff(effective, onDisk))` non-empty = the Settings page shows "restart needed" and the restart button (03 s14 `/settings/restart`).

### s6.8 Risky-key refusal contract (used by web, spec 17)
1. web builds `new` from the form, calls `Validate`; errors -> re-render 400 with problems.
2. `ch := Diff(current, new)`; empty -> "nothing changed" (no save).
3. `risky := RiskyKeys(ch)`. Risky keys: `source.mode`, `source.path`, `cloud.bucket`, `cloud.prefix`, `nas` (presence), `nas.path`, `nas.username`, `guards.max_delete_files`, `guards.max_delete_percent`, `guards.min_delete_floor_files`.
4. If `risky` non-empty and `store.HeavyBusy(ctx)` is true (spec 02: a RUNNING backup/weekly_audit row, or a QUEUED one of an occurrence that already started): HTTP 409, nothing saved, message "These settings can be changed when no backup or audit is running: <keys>. Busy until about HH:MM." Non-risky keys in the same form are **also not saved** (all-or-nothing).
5. Else `Save(...)`, then app reload (`LoadAndValidate` + `Effective` + notify writes `last_good_alerts.json`).
A job that starts between steps 4 and 5 reads either the old or the new config for its whole pass (snapshot rule s6.7); this race is accepted.

### s6.9 secrets Load (I/O)
1. Read file. Missing -> `ErrNotFound`. Read error -> `ErrUnreadable` (wrapped).
2. `cipher.Unprotect(blob)`; error -> `ErrUnreadable`.
3. JSON decode into `{version int, smtp_password, gcs_key_json, nas_password, session_key string}` (unknown fields ignored). Invalid JSON, `version != 1`, or `session_key` not base64 std encoding of exactly 32 bytes -> `ErrUnreadable`.
4. Zero the plaintext byte slice after decoding (best effort). Return Secrets.

### s6.10 secrets Save (I/O)
1. Marshal `{"version":1,"smtp_password":..,"gcs_key_json":..,"nas_password":..,"session_key":base64}`. `len(SessionKey) != 32` -> error (never write a file the loader would refuse).
2. `cipher.Protect`; zero plaintext.
3. Write `secrets.dpapi.tmp`, Sync, Close, Rename over `secrets.dpapi`. (R3 C: the new file inherits the Root ACL; the setup/installer step sets the explicit ACL on `secrets.dpapi` and Save must not widen it: invoke an injected `RestrictFile func(path string) error` hook if non-nil, wired from `winsys` by `app`/`setup` so `secrets` never imports `winsys`.) Failure -> remove tmp, return error; the old file stays intact.

### s6.11 Set and validators (pure validators; Set does I/O)
- `NormalizeSMTPPassword(v)`: remove every rune where `unicode.IsSpace` is true. Empty result -> error "the app password is empty". Warning (not error) when the result is not exactly 16 ASCII letters `[A-Za-z]{16}`: "Gmail app passwords are 16 letters. Check that you pasted the app password, not your Google password."
- `ValidateGCSKey(data)`: trim surrounding whitespace; must be a JSON object; `type == "service_account"`; `client_email` non-empty and contains `@`; `private_key` non-empty and starts with `-----BEGIN PRIVATE KEY-----`. Each failure has its own message (e.g. "this file is not a Google service-account key (type is \"authorized_user\")"). Returns `client_email` (shown to the user; never the key). Stored value = trimmed original text (not re-marshalled). Size above 64 KiB -> error (PROPOSED-ADD constant `GCSKeyMaxBytes` = 64 KiB).
- `ValidateNASPassword(v)`: non-empty, no NUL rune, max 256 runes (PROPOSED-ADD bound with the constant above).
- `Store.Set(name, value)`: unknown name -> `ErrUnknownName`. `session_key` is not settable through Set (only `RotateSessionKey`). Validate/normalise per name; `Snapshot` (ErrNotFound -> error "run setup first"; ErrUnreadable -> error carrying `AAM-SYS-14`); replace field; `Save`; zero `value`. Returns warnings.
- After a successful `Set(smtp_password)` the caller (cli, web) asks notify to rewrite `last_good_alerts.json` (spec 14).

## s7 External commands and system calls
No external commands. System calls: file read/write/rename/fsync (os), `winsys.Protect/Unprotect` (DPAPI), `os.Stat` (Env.PathExists), `net.InterfaceAddrs`, `os.Hostname`.

| Call | Failure handling |
|---|---|
| read config.toml | missing -> `ErrNotFound`; other -> wrapped error; caller exit 5 / Event Log 190 |
| write tmp / fsync / rename | s6.5 steps 3, 6-8 |
| DPAPI Unprotect | `ErrUnreadable` -> `AAM-SYS-14` at the caller |
| DPAPI Protect | Save error; old file untouched |
| `net.InterfaceAddrs` error | rule 23 checks names only and adds warning "local addresses could not be listed" (Code `cross`, Severity warning) |

## s8 Config keys and constants used

All keys of 03 s8.1. Defaults and bounds (the table Load and Validate implement):

| Key | Type (Go) | Default | Min | Max | Other validation | Hot/restart | Risky |
|---|---|---|---|---|---|---|---|
| `schema_version` | int | required | 1 | 1 | - | - | - |
| `firm_name` | string | required | 1 char | 80 chars | no control chars | next mail | no |
| `source.mode` | string | required | | | `fy`/`whole_drive` | next job | yes |
| `source.path` | string | required | | | rule 4, 25, warning 26 | next job | yes |
| `fy.overlap_activate_on` | MMDD | `12-31` | | | 10-01..12-31 or 01-01..03-31 | next job | no |
| `fy.old_year_deadline` | MMDD | `04-30` | 04-02 | 06-30 | | next maintenance | no |
| `cloud.bucket` | string | required | 3 chars | 63 chars | rule 6 | next job | yes |
| `cloud.prefix` | string | `""` | 0 | 200 chars | rule 7 | next job | yes |
| `cloud.schedule` | string | `daily 18:00` | | | grammar | tick | no |
| `cloud.max_hours` | int | 6 | 1 | 23 | | next job | no |
| `cloud.bwlimit` | string | `""` | | | s6.4 | next job | no |
| `cloud.seed_bwlimit` | string | `08:00,2M 20:00,off` | | | s6.4; used only while the cloud target is in first-upload state (07 s6.10.6); `""`/`off` = no seed limit | next job | no |
| `nas` | table | absent | | | | restart | yes |
| `nas.path` | string | required in [nas] | | | rules 11, 23, 24, 25 | next job | yes |
| `nas.username` | string | `""` | | 104 chars (PROPOSED) | rule 12 | next job | yes |
| `nas.schedule` | string | `daily 01:00` | | | grammar | tick | no |
| `nas.max_hours` | int | 4 | 1 | 23 | | next job | no |
| `nas.bwlimit` | string | `""` | | | s6.4 | next job | no |
| `nas.versions_retention_days` | int | 90 | 7 | 3650 | | next post | no |
| `nas.wol.enabled` | bool | false | | | | next job | no |
| `nas.wol.mac` | string | `""` | | | rule 13 | next job | no |
| `nas.wol.broadcast` | string | `""` | | | rule 14 | next job | no |
| `nas.shutdown_after_backup` | bool | false | | | warning 27 | next job | no |
| `guards.max_delete_files` | int64 | 500 | 0 | 100000000 | | next job | yes |
| `guards.max_delete_percent` | Hundredths | 10 (1000) | 0 | 100 (10000) | max 2 decimals | next job | yes |
| `guards.min_delete_floor_files` | int64 | 20 | 0 | 100000 | | next job | yes |
| `jobs.weekly_audit` | string | `weekly sun 06:00` | | | grammar | tick | no |
| `jobs.audit_max_hours` | int | 8 | 1 | 23 | | next audit | no |
| `rclone.no_output_minutes` | int | 45 | 10 | 240 | rclone no-output stall trip (10 s6.6; passed as `Request.NoOutputLimit`); independent of StallMinutes | next job | no |
| `jobs.weekly_report` | bool | true | | | | tick | no |
| `jobs.monthly_report` | bool | true | | | | tick | no |
| `notifications.smtp_host` | string | `smtp.gmail.com` | | | rule 17 | next mail | no |
| `notifications.smtp_port` | int | 587 | 1 | 65535 | | next mail | no |
| `notifications.smtp_username` | string | required | | | email | next mail | no |
| `notifications.sender` | string | required | | | email, rule 21 | next mail | no |
| `notifications.alerts` | []string | `[]` | 0 | 20 entries | email each, rule 16, 22 | next mail | no |
| `notifications.reports` | []string | `[]` | 0 | 20 entries | email each, rule 16, 22 | next mail | no |
| `notifications.healthcheck_url` | string | `""` | | | rule 18 | next job | no |
| `dashboard.listen` | string | `0.0.0.0:8443` | port 1 | port 65535 | rule 19 | restart | no |
| `dashboard.public_url` | string | `""` | | | rule 20 | next mail | no |

Constants: none of 03 s9 is used by config. secrets uses none of 03 s9 (session key length 32 bytes is from 03 s10.5).

## s9 Logging and events
- `config_saved` (INFO): `actor`, `keys` (comma list), `schedule_jobs`. On `ErrNotApplied`: ERROR `config_saved` with `code` = "" and `msg` "config change could not be applied".
- Load/Validate log nothing themselves; callers log (app: `startup_step` with first problem; Event Log 190 written by app/cli, 03 s12).
- secrets logs nothing; values are never passed to a logger. Callers log `AAM-SYS-14` with `code`.

## s10 Failure behaviour

| Situation | What happens |
|---|---|
| Crash / power loss during Save | Before step 5: tmp left, config and DB unchanged; next Save truncates tmp. Between 5 and 7: DB row exists, file unchanged; on next start the service loads the old file; the stray row is visible in history (R3 ER-06: the `rename_failed` row cannot be written after a crash; accepted). After 7: done. |
| Crash during secrets Save | tmp left; old `secrets.dpapi` intact (rename is the commit). |
| Clock jump | Only `At` timestamps; no effect on logic. |
| Runtime disk full | tmp write fails -> error, nothing changed. |
| SMB flap, rclone hang | n/a |
| DB locked/busy | `RecordConfigChange` returns busy error after `busy_timeout` -> Save returns error, nothing changed. |
| Config invalid at startup | Load/LoadAndValidate returns `*Invalid`; app writes Event Log 190 (first problem text), exits 5; the watchdog sends `AAM-SYS-12` through `last_good_alerts.json` (spec 18). |
| Secret key in config.toml | Problem `secret_in_config`, same exit 5 + 190 path; Msg is the exact 03 s8 text. |
| Secrets unreadable | `ErrUnreadable`; callers: runner prepare FAILED `AAM-SYS-14`; notify outcome FAILED_PERM with error `AAM-SYS-14`; web session check fails closed (login page shows "stored passwords cannot be read: run aam set-secret"); watchdog unaffected (own blob). |

## s11 Security notes
- config.toml never holds a secret (s6.1 step 4); `config_changes.diff_json` therefore never does either.
- secrets plaintext is zeroed after use where the API allows (`[]byte` inputs and decode buffers); Go strings cannot be zeroed (accepted).
- DPAPI machine scope (`CRYPTPROTECT_LOCAL_MACHINE`): the blob is decryptable by ANY local account on this machine, not only administrators. The ONLY access control is the file ACL on `secrets.dpapi` (SYSTEM, Administrators, `AamBackupSvc` only; 03 s10.1). (R3 C) Test CFG-214 / INT-CFG-203: a non-admin local user cannot open the file.
- The GCS key is validated but never logged; only `client_email` is shown.
- `Set` never echoes a value in an error message.

## s12 Must NOT be in this module
- SQL (store owns `config_changes` and settings writes; config uses `Recorder`).
- Deciding whether a heavy job is running (store `HeavyBusy`, web makes the 409).
- Writing `last_good_alerts.json` (notify), Event Log (app/cli), exit codes (cli/app).
- Parsing schedules beyond calling `core/schedule` (spec 06 owns the grammar).
- Calling DPAPI directly (winsys owns the syscall).

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| CFG-001 | unit | minimal valid whole_drive cloud-only config | testdata/config/min_whole_drive.toml | Load ok; defaults filled (schedule `daily 18:00`, max_hours 6, smtp 587, listen `0.0.0.0:8443`, percent 1000) | M0 |
| CFG-002 | unit | full example of architecture s8 | full.toml | Load ok; every field equals the file | M0 |
| CFG-003 | unit | unknown key | `[cloud] buckt = "x"` at line 7 | `*Invalid`, Code unknown_key, Key `cloud.buckt`, Line 7 | M0 |
| CFG-004 | unit | two unknown keys | two lines | two problems, both lines | M0 |
| CFG-005 | unit | secret keys, each of 6 names, at top level and inside a table | `[notifications] smtp_password="x"` etc. | Code secret_in_config, Msg contains exact 03 s8 text, Line correct; ordered before other problems | M0 |
| CFG-006 | unit | type mismatch | `max_hours = "6"` | Code type, Key `cloud.max_hours`, Line | M0 |
| CFG-007 | unit | syntax error | unclosed string | Code syntax, Line | M0 |
| CFG-008 | unit | UTF-8 BOM | BOM + valid | Load ok | M0 |
| CFG-009 | unit | UTF-16 file | FF FE ... | Code syntax "must be saved as UTF-8" | M0 |
| CFG-010 | unit | each required key missing (7 keys + nas.path in [nas]) | table | Code required, Key named | M0/M3 |
| CFG-011 | unit | empty `[nas]` table | `[nas]` only | required `nas.path` | M3 |
| CFG-012 | unit | [nas] absent | | `NAS == nil` | M0 |
| CFG-013 | unit | MMDD formats | `12-31` ok, `1-31`, `13-01`, `02-30`, `02-29`, `ab-cd` | ok / format errors | M4 |
| CFG-014 | unit | overlap_activate_on range edges | 09-30 err, 10-01 ok, 12-31 ok, 01-01 ok, 03-31 ok, 04-01 err | as listed | M4 |
| CFG-015 | unit | old_year_deadline edges | 04-01 err, 04-02 ok, 06-30 ok, 07-01 err | as listed | M4 |
| CFG-016 | unit | schema_version edges | 0, 1, 2 | err, ok, err | M0 |
| CFG-017 | unit | firm_name length | 0, 1, 80, 81 runes (80 = multi-byte runes) ; tab inside | err, ok, ok, err; err | M0 |
| CFG-018 | unit | cloud.max_hours edges | 0,1,23,24 | err,ok,ok,err | M0 |
| CFG-019 | unit | nas.max_hours edges | 0,1,23,24 | err,ok,ok,err | M3 |
| CFG-020 | unit | jobs.audit_max_hours edges | 0,1,23,24 | err,ok,ok,err | M6 |
| CFG-021 | unit | nas.versions_retention_days edges | 6,7,3650,3651 | err,ok,ok,err | M3 |
| CFG-022 | unit | guards.max_delete_files edges | -1,0,100000000,100000001 | err,ok,ok,err | M2 |
| CFG-023 | unit | guards.min_delete_floor_files edges | -1,0,100000,100001 | err,ok,ok,err | M2 |
| CFG-024 | unit | max_delete_percent edges + decimals | -0.01, 0, 100, 100.01; 10 (int); 12.5; 12.25; 12.255; 0.1+0.2 style 0.3 | err, ok(0), ok(10000), err; 1000; 1250; 1225; format err; 30 | M2 |
| CFG-025 | unit | smtp_port edges | 0,1,65535,65536 | err,ok,ok,err | M1 |
| CFG-026 | unit | dashboard.listen port edges + forms | `:0`,`:1`,`0.0.0.0:65535`,`:65536`, `8443`, `x:y` | err,ok,ok,err,err,err | M5 |
| CFG-027 | unit | bucket edges | 2,3,63,64 chars; `Abc`; `-ab`; `ab-`; `a..b`; `192.168.1.1`; `a_b.c` | err,ok,ok,err;err;err;err;err;err;ok | M0 |
| CFG-028 | unit | prefix | `""`, 200 chars, 201 chars, `/a`, `a/`, `a/../b`, `a\b`, `a/b` | ok,ok,err,err,err,err,err,ok | M0 |
| CFG-029 | unit | alerts/reports count | 20, 21 entries; duplicate case-insensitive | ok, err; err | M1 |
| CFG-030 | unit | email forms | `a@b.in` ok; `A <a@b.in>` err; `a@b` err; ` a@b.in` ok after trim? (no: Address must equal trimmed input -> ok) ; `a@@b.in` err | as listed | M1 |
| CFG-031 | unit | sender != smtp_username | different | Code cross rule 21; equal with different case -> ok | M1 |
| CFG-032 | unit | alerts and reports both empty | | Code cross rule 22 | M1 |
| CFG-033 | unit | source.path forms | `E:\Data` ok, `E:\` ok, `\\srv\s` err, `E:/Data` err, `Data` err, `E:\Data\` err, `E:\a\..\b` err | as listed | M0 |
| CFG-034 | unit | nas.path forms | `\\h\s` ok, `\\h\s\f` ok, `\\h` err, `\\h\s\` err, `C:\x` err, `\\h\s\..\x` err | as listed | M3 |
| CFG-035 | unit | NAS host is this machine | host = LocalNames entry (case diff), `localhost`, `127.0.0.5`, local IP, `::1`, other IP | err x5, ok | M3 |
| CFG-036 | unit | whole_drive + NAS at share root | `\\h\s` | err rule 24; `\\h\s\f` ok; fy mode `\\h\s` ok | M3 |
| CFG-037 | unit | nas.username forms | "", `u`, `D\u`, `H\u`, `a\b\c`, `u@x` | ok,ok,ok,ok,err,err | M3 |
| CFG-038 | unit | WoL mac | enabled + `00:11:22:33:44:55` ok, `00-11-22-33-44-55` ok, mixed separators err, all-zero err, all-FF err, empty err; disabled + empty ok | as listed | M3 |
| CFG-039 | unit | WoL broadcast | enabled + `192.168.1.255` ok, `::1` err, `x` err, "" err | as listed | M3 |
| CFG-040 | unit | schedule grammar errors per key | `daily 1:00`, `Daily 01:00`, `weekly sun 24:00`, `monthly 29 08:00` | errors naming the key | M1 |
| CFG-041 | unit | bwlimit | "", `off`, `4M`, `1.5k`, `08:00,4M 20:00,off`, `20:00,off 08:00,4M`, `08:00,4X`, `8:00,4M`, two spaces | ok x5, err x4 | M0 |
| CFG-214 | unit | seed_bwlimit | default; `""`; `off`; `08:00,2M 20:00,off`; `08:00,2X`; `8:00,2M` | default accepted; `""`, `off` ok; valid timetable ok; last two err (same checker as CFG-041) | M3 |
| CFG-042 | unit | healthcheck_url | "", `https://hc-ping.com/u`, `http://x`, `https://u:p@x/`, `https://x/#f` | ok,ok,err,err,err | M1 |
| CFG-043 | unit | public_url | "", `https://h:8443`, `https://h/x`, `http://h` | ok,ok,err,err | M5 |
| CFG-044 | unit | smtp_host | `smtp.gmail.com`, `10.0.0.1`, `bad_host`, "" | ok,ok,err,err | M1 |
| CFG-045 | unit | warning path_missing | PathExists false; PathExists error | one warning each; LoadAndValidate returns no error | M0 |
| CFG-046 | unit | warning wol_shutdown | shutdown true, wol false; both true | warning; none | M3 |
| CFG-047 | unit | overlap warning | cloud 18:00+6h vs nas 01:00+4h (no overlap); cloud 22:00+6h vs nas 01:00 (overlap); audit sun 06:00+8h vs cloud 18:00+6h (no); audit sun 14:00+8h vs cloud 18:00 (overlap); nas absent | none; warning names cloud+nas; none; warning; only cloud/audit pair | M1 |
| CFG-048 | unit | Validate returns all problems, none short-circuits | 5 errors in one file | 5 problems in s8.1 order | M0 |
| CFG-049 | unit | Diff rendering | int, percent 12.5, bool, list, MMDD, nas added, nas removed | exact Old/New strings; `nas` absent->present; no nas.* lines on removal | M5 |
| CFG-050 | unit | Diff empty | same config | `[]` ; Save writes nothing, no Recorder call | M5 |
| CFG-051 | unit | RiskyKeys | each of 10 risky keys; `cloud.max_hours` | listed; not listed | M5 |
| CFG-052 | unit | RestartKeys | `dashboard.listen`; `nas` presence; `nas.max_hours` | listed; listed; not | M5 |
| CFG-053 | unit | ScheduleJobs mapping | each row of s6.6 | exact pairs; `old=nil` -> empty | M1 |
| CFG-054 | unit | Effective | running NAS nil + disk NAS -> nil; running NAS + disk nil -> running; both -> disk; listen kept | as listed | M5 |
| CFG-055 | component | Save happy path | temp dir, fake Recorder | tmp gone; `.bak` = old bytes; new file round-trips; Recorder got diff + ScheduleJobs + ClearDBRestored | M5 |
| CFG-056 | component | Save invalid new | sender != username | `*Invalid`; no file change; no Recorder call | M5 |
| CFG-057 | component | Save Recorder fails | Recorder error | error; config.toml unchanged; no `.bak` change; tmp removed | M5 |
| CFG-058 | component | Save rename fails (target file locked/readonly dir seam) | | `ErrNotApplied`; second Recorder call with actor `system:rename_failed` and the single `rename_failed` Change; first row untouched (R3 ER-06) | M5 |
| CFG-059 | component | Save first install | old nil, no file | file written; no `.bak`; Recorder diff lists all keys with Old ""; ScheduleJobs empty | M1 |
| CFG-060 | component | round trip for Windows paths | `source.path = 'E:\Data'` | Save then Load equals | M5 |
| CFG-061 | unit | `.bak` keeps one copy | Save twice | `.bak` = state before the second save | M5 |
| CFG-201 | unit | secrets round trip (fake DPAPI) | Create, Set each name, Load | equal; session key 32 bytes | M0 |
| CFG-202 | unit | Load missing | | `ErrNotFound` | M0 |
| CFG-203 | unit | Unprotect fails | fake returns error | `ErrUnreadable` | M0 |
| CFG-204 | unit | bad JSON / version 2 / session_key 31 bytes / not base64 | | `ErrUnreadable` each | M0 |
| CFG-205 | unit | unknown JSON field | extra field | Load ok | M0 |
| CFG-206 | unit | SMTP password normalisation | `abcd efgh ijkl mnop`; tab + NBSP; `abc`; `abcd1234efgh5678`; "   " | 16 letters no warning; stripped; warning; warning (digits); error empty | M1 |
| CFG-207 | unit | GCS key validation | valid; type authorized_user; no client_email; no private_key; not JSON; 65 KiB | ok returns email; 5 distinct errors | M0 |
| CFG-208 | unit | NAS password | "", "x", NUL inside, 257 runes | err, ok, err, err | M3 |
| CFG-209 | unit | Set unknown name / session_key | `foo`, `session_key` | `ErrUnknownName` both | M1 |
| CFG-210 | unit | Save atomicity | fake Protect error | old file unchanged; no tmp left | M0 |
| CFG-211 | unit | Create refuses existing file | | error; file unchanged | M1 |
| CFG-212 | unit | RotateSessionKey | | key differs; other fields unchanged | M5 |
| CFG-213 | unit | Save refuses session key len != 32 | 0 bytes | error; nothing written | M0 |
| CFG-214 | unit | secrets file ACL (R3 C) | Fake winsys ACL recorder: `secrets.Store.Save` / Create | file created with the restricted DACL only (SYSTEM, Administrators, service account); no inherited Users ACE | M1 |
| INT-CFG-203 | integration | non-admin cannot read `secrets.dpapi` (R3 C) | VM: standard local user `aamtest` tries `os.ReadFile(secrets.dpapi)` | access denied (blob is machine-scope DPAPI, so the ACL is the only control) | M1 |
| INT-CFG-201 | integration | real DPAPI machine scope: protect as admin, unprotect as `.\AamBackupSvc` and as SYSTEM | VM | plaintext equal | M1 |
| INT-CFG-202 | integration | copy `secrets.dpapi` to another machine | VM pair | `ErrUnreadable` | M1 |

## s14 Mutation-check targets
- `max_hours` bounds `< 1` / `> 23` (CFG-018/019/020 kill `<=`/`>=` swaps).
- percent decimals tolerance `> 1e-6` and `round` vs `trunc` (CFG-024 12.255 and 0.3).
- secret-name check on the **last** key element (CFG-005 in a table).
- sender == smtp_username case-insensitivity (CFG-031).
- `alerts` AND `reports` both empty (`&&` vs `||`, CFG-032).
- MAC all-zero / broadcast checks (CFG-038).
- NAS local-host checks incl. 127.0.0.0/8 (CFG-035).
- Save step order: Recorder before rename (CFG-057 kills a swap: file would change).
- Effective NAS presence rules (CFG-054).
- `len(ch) == 0` short-circuit (CFG-050).
- SMTP password 16-letter regex is a warning, not an error (CFG-206).

## s15 UNVERIFIED items and open questions
- go-toml/v2 decodes a TOML integer into `*float64` (CFG-024 proves; fallback stated in s6.1 step 6).
- go-toml/v2 `StrictMissingError` entries expose `Key()` and `Position()` (v2.4.3 API; CFG-003 proves).
- PROPOSED-ADD constants: `GCSKeyMaxBytes` = 64 KiB, `NASPasswordMaxRunes` = 256, bound `nas.username` max 104 chars; temp file name `secrets.dpapi.tmp`.
- PROPOSED-ADD in spec 21: `winsys.ComputerNames()`.
- EC-CFG-1 (Save order) and EC-CFG-2 (audit job-table key) in the final report.
