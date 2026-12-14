# Code review: config, secrets, paths, applog, runlog (read-only)

Date: 2026-11-29. Branch `v3-go` (worktree `docs/code-review`). No code was modified.

## Scope

Packages reviewed (all under `v2/internal/`):

- `config`: `config.go`, `defaults.go`, `load.go`, `validate.go`, `save.go`, `bwlimit.go`
- `secrets`: `secrets.go`
- `paths`: `paths.go`, `root_windows.go`, `root_other.go`, `seams_testseams.go`
- `buildinfo`: `buildinfo.go`, `tz.go` (needed for paths and IST)
- `applog`: `applog.go`
- `runlog`: `rundir.go`, `commands.go`, `purge.go`

Specs:

- `docs/v2-lean/plan/02_MODULE_SPECS/01_config.md` (config and secrets)
- `docs/v2-lean/plan/02_MODULE_SPECS/25_runlog_applog.md`
- `docs/v2-lean/plan/02_MODULE_SPECS/28_paths_buildinfo.md`
- `docs/v2-lean/plan/02_MODULE_SPECS/20_setup.md` and `21_winsys.md` (DPAPI and ACL parts only)

Checks run: `go test` for `config`, `secrets`, `paths`, `applog`, `runlog`, `buildinfo` (all pass). Two behaviours were confirmed with a scratch Go program outside the repo (`scratchpad/probe/main.go`), which copies the exact arithmetic from `load.go:407-408` and `bwlimit.go:99-101`.

## What matches spec

- Strict TOML decode with `DisallowUnknownFields`. Unknown keys and secret-named keys are reported with their key and line. Secret problems are ordered first and classified on the last key element (`load.go:335-365`, spec 01 s6.1 step 4).
- UTF-8 BOM is dropped. UTF-16 BOM is refused with "must be saved as UTF-8" (`load.go:117-125`, CFG-008/009).
- MMDD regex and calendar check. `02-29` is rejected (`load.go:390-403`, spec s6.1 step 6).
- Most field bounds in `validate.go` match the s8 table: `max_hours`, `versions_retention_days`, guard bounds, `no_output_minutes`, `smtp_port` range, firm name runes and control characters, bucket and prefix rules, UNC regex, `nas.username` regex and 104-char limit, MAC rules (one separator kind, not all-zero or all-FF), IPv4 broadcast, email rules (`net/mail` plus no display name), alert list limit and case-insensitive duplicates, healthcheck https-only with no userinfo or fragment, `dashboard.listen` and `public_url` forms.
- Cross rules: sender equals smtp_username case-insensitively, alerts and reports not both empty, NAS host is not this machine (loopback, names, local IPs), whole_drive NAS needs a folder below the share (`validate.go:197-217`).
- Warnings are separate from errors: `path_missing`, `wol_shutdown`, `schedule_overlap` (names differ from spec, see C9).
- `bwlimit`: empty, `off`, rate, and strictly increasing timetable (`bwlimit.go`).
- Secrets: DPAPI blob written to tmp, fsynced, then renamed. A failed write leaves the old file intact (`secrets.go:140-168`). Unreadable or undecryptable file maps to `ErrUnreadable` (fail closed, AAM-SYS-14). Session key must be 32 bytes. `session_key` is not settable by name. `NormalizeSMTPPassword`, `ValidateGCSKey` (type, client_email, private_key prefix, 64 KiB), and `ValidateNASPassword` (non-empty, no NUL, 256 runes) match s6.11. Errors do not echo the value. Plaintext is zeroed after use where the API allows. Config file never holds a secret (`load.go:338-364`).
- applog: daily `aam-YYYY-MM-DD.jsonl` named by IST date, rotation on IST date change, time as RFC 3339 with milliseconds and `+05:30`, `DEBUG` discarded, `WithRunFile` tee, dropped-records counter with WARN on recovery (`applog.go`, LOG-001..009 partly).
- runlog: `Name` uses IST (`rundir.go:61-75`, LOG-101..103). Job, target, fy and id are validated before any path is built. `Create` is idempotent. `AppendCommand` writes env names only, redacts argv by exact match or substring for secrets of 8+ bytes, and writes one line per call (LOG-106/107). `PurgeOlderThan` uses `os.Root`, only touches dated names, keeps the day exactly 90 days back and removes 91 (LOG-108).
- paths: registry names and IST date formats match 28 s3 (PTH-001..003). Overrides (`AAM_HOME`, `AAM_TOOL_RCLONE`) exist only under the `testseams` tag. `ProgramData` must be absolute. `buildinfo` embeds `time/tzdata` and loads `Asia/Kolkata` (PTH-012, PTH-013).

## Findings table

| ID | Severity | Location | Finding | Spec | Confidence |
|---|---|---|---|---|---|
| C1 | Important | `v2/internal/config/save.go:52-60` | `Save` has no fsync, no `.bak`, no round-trip check, no validation before write. A power loss after rename can leave an empty or truncated `config.toml` with no backup. | 01 s6.5 steps 1, 3, 4, 6; s10 | High |
| C2 | Important | `v2/internal/config/save.go:31` (whole API); `v2/internal/setup/install.go:168` | The spec API is missing: `Diff`, `RiskyKeys`, `RestartKeys`, `ScheduleJobs`, `Effective`, `Recorder`, `ConfigChangeRecord`, `ErrNotApplied`, and the `Save(ctx, path, old, new, actor, rec, now)` signature. No `config_changes` row is written. | 01 s3.2, s6.5 step 5, s6.6 to s6.8; CFG-049..061 | High |
| C3 | Important | `v2/internal/config/load.go:407-408` | `Hundredths(x * 100)` on int64 overflows. `4611686018427387954` becomes `5000` (50%) and passes the 0..10000 bound. The guard limit `max_delete_percent` is silently raised. | 01 s6.1 step 3 (out-of-range integers must become a bound error); s8 `guards.max_delete_percent` | High |
| C4 | Moderate | `v2/internal/config/config.go:218-224`; `v2/internal/app/lifecycle.go:112`; `v2/internal/cli/cmd_run.go:55` | `DefaultEnv` does not add the FQDN of this machine. `winsys.ComputerNames()` (exists in `winsys/process_windows.go:65`) is never injected. A NAS path using this PC's FQDN passes rule 23. | 01 s3.2 (DefaultEnv), s3.4 (injection), s6.3 rule 23 | High |
| C5 | Moderate | `v2/internal/secrets/secrets.go:56, 159-171`; `v2/internal/app/lifecycle.go:126`; `v2/internal/cli/cmd_set_secret.go:52`; `v2/internal/cli/cmd_install.go:28` | `RestrictFile` is never assigned in production code (grep for `RestrictFile` finds only `secrets.go` and its test). The file ACL on `secrets.dpapi` is not reapplied after each save. DPAPI is machine-scope, so the file ACL is the only control. | 01 s6.10 step 3; 01 s11; 21 s6.4 | High (fact); impact depends on Root ACL |
| C6 | Minor | `v2/internal/config/validate.go:205-217` | Rule 25 (`source.path` not inside `nas.path` and the reverse) is not implemented. | 01 s6.3 rule 25 | High |
| C7 | Minor | `v2/internal/config/validate.go:156-157` | `smtp_port == 465` is rejected. The spec range is 1..65535 with no exception. A valid port is refused. | 01 s8 `notifications.smtp_port`; CFG-025 | High |
| C8 | Minor | `v2/internal/config/validate.go:336-350` (and call sites 82, 105, 145, 233-241) | Schedule grammar is checked with a private regex instead of `schedule.Parse`. Behaviour looks equivalent today, but the spec requires the one parser. | 01 s6.3 rule 8; s3.4 | High (fact); impact Low |
| C9 | Minor | `v2/internal/config/validate.go:237, 244, 249` | Overlap warning code is `schedule_overlap` (spec: `overlap`). Message does not name both jobs or the first overlapping time. `validate_m1_test.go` asserts the non-spec code. | 01 s3.1 `Code` list; s6.3 rule 28 | High |
| C10 | Minor | `v2/internal/config/bwlimit.go:99-101` | `strconv.Atoi` accepts a sign, so `+8:00`, `-0:30` and `08:+5` pass. The spec wants two-digit HH 00..23 and MM 00..59. The value is passed to rclone unchanged, so rclone may reject it at run time. | 01 s6.4; 03 s8.3 | High (acceptance, probe-confirmed); runtime effect Low |
| C11 | Minor | `v2/internal/config/validate.go:288-301` (source), `:19` (UNC regex) | Windows-invalid path characters are accepted: `:` after the drive (NTFS stream syntax, e.g. `E:\Data:x`), `* ? < > | "`, reserved device names (`CON`, `NUL`), and trailing dots or spaces in segments. Spec does not list these, so it is a gap in the spec rule, not a code deviation. `PathExists` gives only a warning. | 01 s6.3 rule 4 (silent on these) | High (fact); impact Low |
| C12 | Minor | `v2/internal/applog/applog.go:118-120` | After a failed open, the 60 s throttle computes `t.Sub(s.lastFailAt) < LogReopenAfter`. If the clock steps backwards, the difference is negative and every record is dropped until the clock passes the old failure time plus 60 s. | 25 s6.4 step 4; s10 "clock jump back" | High |
| C13 | Minor | `v2/internal/applog/applog.go:214-229` | Redaction only matches the attribute key against 8 names. Values, the message text and nested group contents are not scanned. Keys such as `private_key`, `gcs_key`, `token`, `client_secret` are not in the list. A `secrets.Secrets` struct logged under a neutral key would be written in full. | 25 s6.4 step 2 (list); s11 | Low (depends on caller behaviour) |
| C14 | Minor | `v2/internal/secrets/secrets.go:100-101` | `json.Unmarshal` error text is wrapped into the error. Go's JSON syntax error message includes the offending byte. The plaintext is the decrypted payload, so one byte of secret can reach the error returned to `Set` and the CLI. | 01 s11 ("`Set` never echoes a value in an error message") | Low (needs a corrupt-but-decryptable payload) |
| C15 | Minor | `v2/internal/paths/paths.go:35-40` | `New` trims trailing separators after `Clean`. `New("C:\\", ...)` gives `C:`, and `Config()` becomes `C:config.toml` (drive-relative). Production uses `ProgramData\AAM`, so only test or setup callers with a drive root are affected. | 28 s3 ("absolute, no trailing separator") | High (fact); reachability Low |
| C16 | Minor | `v2/internal/applog/applog_test.go` (no LOG-006); `v2/internal/config/*_test.go` (no CFG-013..015, 019, 021..024, 026, 034..039, 043, 046..047, 049..061) | Spec tests are missing. The write-failure and recovery rule (LOG-006) has no test. Several config rules (MMDD edges, guard bounds, listen and public_url forms, NAS path, username, WoL, overlap, Diff, Save, RiskyKeys, RestartKeys, Effective) have no test. | 01 s13; 25 s13 | High |
| C17 | Minor | `v2/internal/config/config.go:104` (`Notifications.HealthcheckURL`); `validate.go:184` | `healthcheck_url` is a ping URL that acts as a credential. It is stored in plaintext in `config.toml`, and would be written to `config_changes` once `Save` records diffs. Spec OD5 chose config, so this is an awareness item. | 01 s11 (config never holds a secret); OD5 | Low |

## Details

### C1 Save durability and rollback (Important)

`save.go:52-60`:

```go
b, err := toml.Marshal(sc)
...
tmp := path + ".tmp"
if err := os.WriteFile(tmp, b, 0o600); err != nil { return err }
return os.Rename(tmp, path)
```

Spec 01 s6.5 requires: validate first (step 1); fsync the tmp file (step 3); round-trip the tmp bytes through `Load` and compare with `new` (step 4); copy the old file to `config.toml.bak` and fsync it (step 6). None of these happen. Concrete failure: the service saves a schedule change from the Settings page, the rename is journaled, power is lost before the data blocks are flushed. On restart, `config.toml` is zero-length or truncated. `Load` reports a syntax error, `LoadAndValidate` fails, the service exits 5 and the watchdog raises AAM-SYS-12. There is no `.bak` to restore from. The only current caller is setup (`install.go:168`), which runs once, so the impact today is in the future Settings path.

### C2 Missing config API for audited saves (Important)

Grep for `func Diff`, `func RiskyKeys`, `func RestartKeys`, `func ScheduleJobs`, `func Effective` returns nothing. `Save` has signature `Save(path string, cfg *Config) error` (`save.go:31`) instead of spec s3.2's `Save(ctx, path, old, new, actor, rec, now)`. Consequences:

- No `config_changes` audit row and no `schedule_changed_at:<job>:<target>` floor (spec 03 s3.7, F35). A schedule change cannot be proven later.
- The Settings page (spec 17) cannot implement the risky-key 409 rule (s6.8) or the restart-needed display (s6.7).
- The 13 spec tests CFG-049..061 cannot exist yet.

### C3 Guard percent overflow accepted (Important)

`load.go:405-408`:

```go
func parseHundredths(v any) (Hundredths, error) {
	switch x := v.(type) {
	case int64:
		return Hundredths(x * 100), nil
```

`x*100` wraps modulo 2^64. Probe output (scratch program, same arithmetic):

```
max_delete_percent=4611686018427387954 -> Hundredths=5000 (valid range 0..10000: true)
max_delete_percent=50                  -> Hundredths=5000 (valid range 0..10000: true)
max_delete_percent=-4611686018427387854 -> Hundredths=5000 (valid range 0..10000: true)
```

Failure scenario: an operator (or a bad form submission) writes `max_delete_percent = 4611686018427387954`. The file loads and validates, and the deletion guard allows up to 50% instead of 10%. Spec 01 s6.1 step 3 says integers outside the range must become a bound error, not a silent conversion. Fix direction (not applied): reject any `int64` whose `x` is outside `0..100` before multiplying, or check `x > math.MaxInt64/100`.

### C4 Own-host NAS check misses FQDN (Moderate)

`config.go:218-224` builds `LocalNames` from `"localhost"` and `os.Hostname()` only. Spec 01 s3.2 says DefaultEnv adds the FQDN "when app injects winsys.ComputerNames", and s3.4 says app and cli must inject it. `winsys.ComputerNames()` returns `(computer, fqdn, err)` (`winsys/process_windows.go:65`) and is not referenced outside winsys and its test. `lifecycle.go:112` and `cmd_run.go:55` both use `config.DefaultEnv()`.

Scenario: `nas.path = \\PC01.firm.local\Backup` on machine `PC01`. Rule 23 compares `pc01.firm.local` against `pc01`, finds no match, and accepts the config. Runtime guard AAM-DST-07 may catch it later, but spec 01 says this check is the config-level control.

### C5 secrets ACL hook not wired (Moderate)

`secrets.go:56` declares `RestrictFile`. `saveLocked` calls it on tmp and on the final path (`secrets.go:159-171`). No production code assigns it (grep finds no assignment outside the test). `lifecycle.go:126` and the CLI create the store with `secrets.Open(...)` and nothing else. Spec 01 s6.10 step 3 says the hook must be wired from winsys by app or setup so Save does not widen the ACL, and spec 01 s11 and 21 s6.4 say the file ACL is the only access control. Today the file inherits the `Root` ACL. The impact is conditional on how `Root` is ACL'd by setup, which was not reviewed (20 s6.4).

### C6 Rule 25 missing (Minor)

Spec 01 s6.3 rule 25: `source.path` must not be inside `nas.path` and `nas.path` must not be inside `source.path`. `validate.go:205-217` checks host and whole_drive folder depth only. Spec says the rule is defence only, since UNC cannot be inside a drive path, so impact is low.

### C7 smtp_port 465 rejected (Minor)

`validate.go:156`: `if c.Notifications.SMTPPort < 1 || c.Notifications.SMTPPort > 65535 || c.Notifications.SMTPPort == 465`. Spec 01 s8 gives 1..65535 and CFG-025 lists the edges 0, 1, 65535, 65536 only. The message says "(not 465)" but no spec or comment explains the exception. Port 465 (implicit TLS) is refused, which the spec does not require.

### C8 Duplicate schedule grammar (Minor)

`validate.go:25-27` and `validScheduleGrammar` (`:336-350`) reimplement the schedule grammar. Spec 01 s6.3 rule 8 and s3.4 say the check must be `schedule.Parse`. Parse also drives the overlap warning (`:233-241`), so two grammars can drift.

### C9 Overlap warning code and content (Minor)

Spec 01 s3.1 lists code `overlap`. Spec s6.3 rule 28 says the warning lists the two jobs and the first overlapping time. Code uses `schedule_overlap` with generic text (`validate.go:237, 244, 249`). `validate_m1_test.go:37` and `:42` assert `schedule_overlap`, so the test enforces the deviation. Machine consumers (web, doctor) that key on the spec code will miss it.

### C10 bwlimit accepts signed numbers (Minor)

`bwlimit.go:99-101`: `hh, errH := strconv.Atoi(hhmm[:2])` and `mm, errM := strconv.Atoi(hhmm[3:])`. Probe confirmed `strconv.Atoi("+8") = 8, nil`, `Atoi("-0") = 0, nil`, `Atoi("+5") = 5, nil`. So `+8:00,2M` passes. Spec 01 s6.4 says HH is `00..23` and the value is passed to rclone unchanged (03 s8.3). If rclone rejects the string, every backup fails at run time with a config that validated clean. Confirmed acceptance; rclone behaviour not tested.

### C11 Windows path characters (Minor)

`validSourcePath` (`validate.go:288-301`) allows `E:\Data:stream`, `E:\a*b`, `E:\CON`, and segments with trailing dots or spaces. `uncRe` (`:19`) allows `*`, `?` and `:` in server and share names. Spec 01 s6.3 rule 4 does not list these, so the rule is silent. Consequence: `PathExists` (`:220-226`) returns a warning, not an error, so the config is accepted and the first backup run is where the failure shows. Spec gap, not a code bug. The task asked for Windows path errors, so it is listed.

### C12 Clock jump back suppresses logging (Minor)

`applog.go:118-120`:

```go
if !s.lastFailAt.IsZero() && t.Sub(s.lastFailAt) < LogReopenAfter {
    s.dropped++
    return
}
```

Scenario: `openForDay` fails at 18:00 (disk full). The clock steps back to 16:00. `t.Sub(lastFailAt)` is -2h, which is `< 60s`, so every record is dropped until the clock passes 18:01 again. Spec 25 s10 says a backward clock jump should only cause records to go to an older file, not suppress logging. Fix direction: compare with `>= 0` or use a monotonic reading.

### C13 Redaction is key-only (Minor)

`replaceAttr` (`applog.go:214-229`) matches `a.Key` only. `sensitiveKeys` (`:61-70`) matches the spec list in 25 s6.4 step 2. Gaps for defence in depth: a whole struct logged under a neutral key (e.g. `slog.Any("s", secrets.Secrets{...})`) is serialized with its exported fields; key names such as `private_key`, `gcs_key`, `token`, `client_secret` are not redacted; the message text is never scanned. No current caller was found that logs these values (not exhaustively checked).

### C14 JSON error can contain a plaintext byte (Minor)

`secrets.go:100-101`: `json.Unmarshal(plain, &p)` error is wrapped with `%v` and returned up through `Set` as `AAM-SYS-14: %w` (`:281`). The Go JSON syntax error message names the offending byte. `plain` is the decrypted payload, so the message can contain one secret character. Spec 01 s11 says `Set` never echoes a value. Likelihood is low: the payload is written by this code, so a parse failure needs a corrupt decrypted blob.

### C15 `paths.New` and drive roots (Minor)

`paths.go:35-40`: `strings.TrimRight(filepath.Clean(root), "/\\")`. `filepath.Clean("C:\\")` is `C:\`, and trimming gives `C:`. `filepath.Join("C:", "config.toml")` is `C:config.toml` (drive-relative, resolved against the current directory on that drive). Spec 28 s3 says `Paths` is "absolute, no trailing separator", so the trim is right for directories but drops the root separator for drive roots. Reachable only if a caller passes a drive root to `New`.

### C16 Untested spec rules (Minor)

- `applog`: LOG-006 (write failure drops, then recovers with a WARN carrying the dropped count) has no test. The applog tests (`applog_test.go`, `applog_m1_test.go`) contain LOG-001..005 and 007..009 only.
- `config`: only 15 test functions. Not covered: MMDD edges (CFG-013..015), guard bounds (CFG-022..024), `smtp_port` edges beyond the M1 test, `dashboard.listen` and `public_url` forms (CFG-026, 043), NAS path, username, WoL and broadcast (CFG-034..039), `path_missing` and `wol_shutdown` warnings (CFG-046), overlap warning cases (CFG-047), and the whole Diff, Save, Risky, Restart, Effective group (CFG-049..061, see C2).
- `secrets`: all CFG-201..214 are inside one test (`TestCFG201_to_214_SecretsStore`). That is acceptable structurally, but the individual edge cases (NUL, 257 runes, 65 KiB key, Save with 0-byte session key) are not separately visible.

### C17 healthcheck URL is a credential (Minor, Low)

`healthcheck_url` (`validate.go:184`, default `""` in `defaults.go`) is a plain config key. The ping URL carries a token in its path. Spec OD5 deliberately made it a config key, so this is a risk to note, not a deviation. Once C2 is fixed, the URL will appear in the `config_changes` diff in plaintext. A reviewer may want to decide whether the diff should mask it.

## Not reviewed

- `v2/internal/core/schedule` (`Parse` and `FirstOverlap`, spec 06): only read `Parse`'s first part to compare grammar (C8).
- `v2/internal/winsys` DPAPI implementation, ACL code, and `ComputerNames` internals (spec 21). Only the spec and callers were checked.
- `v2/internal/setup` ACL and `install.go` beyond line 175 (spec 20 s6.4): C5 impact depends on it.
- `v2/internal/store` (`RecordConfigChange`, spec 02) and `v2/internal/web` (spec 17): not in scope and absent for the config Save API (C2).
- Retention wiring: `PurgeOlderThan` has no production caller in this tree. `core/maint` does not exist yet (`v2/internal/core` has no `maint`), so spec 25 s6.3 consumers cannot be checked. Support package (`internal/support`) is also absent, so spec 28 and 25 consumers were not checked.
- `rclone` bwlimit parser behaviour for signed numbers (C10 runtime effect).
- Integration tests (`INT-CFG-*`, `INT-PTH-001`, `INT-WIN-005`) and any VM-based checks. No Windows DPAPI or ACL behaviour was executed.
- Race detector and fuzzing of `load.go`, `bwlimit.go`, and `validate.go`.
- `v2/internal/paths/imports_test.go` layer checker rules (PTH-005..008): executed as part of `go test` (passes) but not read in detail.
- Uncommitted changes in `v2/internal/core/runner/*` and `export_test.go`/`review_fixes_test.go` (git status at start): out of scope.
