# lifecycle.md: setup, restore, support, buildinfo, password, lab, installer and build scripts

Snapshot: aam_review_snapshot @ 80e56ae. No BLOCKER found. The areas that were asked about and came out clean are listed at the end.

## Findings

### LIFE-001 MEDIUM: Upgrade reports success without checking the new service actually runs
`internal/setup/upgrade.go:380-396`
```go
if err := startFresh(d.Win, opts.StopWait); err != nil { return abort(...) }
steps = append(steps, StepResult{Name: "start_service", State: "done"})
...
docOut, derr := opts.DoctorQuick(ctx)
if derr != nil { steps = append(steps, StepResult{Name: "doctor_quick", State: "warn", ...}) }
return Result{Exit: 0, Warned: lpWarned, ...}
```
`winsys.StartService` (`winsys/service_windows.go:227`) only calls `s.Start()`. It does not wait for RUNNING and does not re-query the state. If the new aam.exe starts and then dies (DB migration refused, config rejected, panic at step N of startup), the upgrade still ends with Exit 0 and "AAM Backup is set up." in the Inno report. A failed quick doctor is only a "warn" step. There is no automatic return to the .prev binaries.
Scenario: pilot upgrade 2.0.2 to 2.0.3, the migration fails, the service is in a restart loop (60/300/900 s) and the installer says OK.
Rule: upgrade and rollback safety; the .prev copy exists but is never used automatically.
Confidence: LIKELY. Whether the SCM Start call returns before an early exit is Windows behaviour I did not run on a box.
Fix: after startFresh, poll QueryService for RUNNING for about 30-60 s and stay RUNNING. If it is not, call abort with restoreAam/restoreRclone. Make a failed quick doctor set Warned and a non-zero exit.

### LIFE-002 MEDIUM: Rollback can leave the machine with no aam.exe and no recovery message
`internal/setup/rollback.go:134-143` (`swapPrevBinary`), used at `rollback.go:100-109`
```go
if err := os.Rename(cur, discard); err != nil { return err }
...
return os.Rename(prev, cur)   // if this fails, cur is already gone
```
If the second rename fails (AV or backup agent holds `.prev`, or an ACL problem), `aam.exe` no longer exists and the service is stopped. `Rollback` returns `fail("swap_aam")`. Its defer deletes the maintenance flag, so the watchdog starts complaining, but the report gives no hint that the binary is missing. `Upgrade`'s abort path does print an "UNKNOWN STATE" text. Rollback does not.
Also, if rclone's swap fails after aam's swap succeeded, the machine is half rolled back with no message.
Confidence: LIKELY (code trace).
Fix: in `swapPrevBinary`, if the second rename fails, rename `discard` back to `cur` and return the combined error. Give Rollback the same problems/state text that Upgrade's abort has.

### LIFE-003 LOW: Upgrade moves rclone.exe away when the staging folder has no rclone.exe
`internal/setup/upgrade.go:319-335` and `344`
```go
if _, perr := os.Stat(rclonePrev); perr == nil && sameContent(rcloneExe, newRclone) { keep }
else { ... os.Rename(rcloneExe, rclonePrev) ... }
...
copyFileIfPresent(newRclone, rcloneExe, 0o755)   // silently does nothing when newRclone is absent
```
`sameContent` is false when `newRclone` is missing, so `Bin\rclone.exe` is renamed to `.prev` and nothing is copied back. The installer always stages rclone.exe, so only a hand-run `aam install --upgrade --new-bin <dir>` is exposed. In that case the upgrade succeeds, the service starts with no rclone, and every run fails with AAM-TOOL-03. No abort happens.
Confidence: VERIFIED (code trace).
Fix: rename the old rclone only if `newRclone` exists, or fail the precheck when it does not.

### LIFE-004 MEDIUM: A re-run of `install --answers` silently resets every dashboard-edited setting to defaults, and writes no config_changes row
`internal/setup/install.go:276-316`, `answers.go:226-281`
`ToConfig()` starts from `config.Default()` and `Save(... "setup", nil rec ...)` replaces config.toml. The installer's own answers omit schedules, hours, retention and the FY dates, so those return to defaults. Alert and report recipients, schedules and notification settings set later in the dashboard are replaced by the answers. Examples: a re-run to fix a wrong bucket, or the Inno silent path.
- This is decided behaviour (P197 comment).
- The only trace is one `.bak`. No `config_changes` row is written (rec is nil, "see D-151") and the report only says "restart needed" if the service is running.
- A second re-run overwrites the `.bak`, so the earlier settings are gone.
Rule: duplicate mails are acceptable, silently lost settings are not (missed alerts if recipients revert).
Confidence: VERIFIED as code behaviour. The business risk is a judgement.
Fix: after the DB opens, record the diff in `config_changes` (the DB is open a few lines later). Print the changed keys in the install report. Consider keeping a timestamped `.bak`.

### LIFE-005 LOW: Inno "upgrade mode" traps a half-failed first install
`installer/aam.iss:261` and `internal/setup/upgrade.go:188`
`UpgradeMode := FileExists(config.toml)`. If the first install fails after `config.Save` (firewall, event source or service step fails), the next run of the setup is treated as an upgrade:
- the new files go to `{tmp}`, no wizard page is shown, and `Upgrade` fails its precheck "nothing to upgrade; run install" because no service exists;
- the program files in `{app}` are not refreshed;
- the report says "aam.exe install --upgrade ended with exit code 1... previous files kept as .prev", which is misleading.
Recovery is only the manual `aam.exe install` (which works without --answers because config.toml exists).
Confidence: LIKELY.
Fix: in the upgrade branch of RunAamInstall, if the service is not installed, run `aam.exe install --quiet` (a re-run without answers) instead of `--upgrade`. Or make `UpgradeMode` require both config.toml and the service.

### LIFE-006 LOW: answers file is destroyed before it is parsed or validated, and a UTF-8 BOM breaks it
`internal/setup/answers.go:192-209`
`ReadAnswers` shreds and deletes the file, then calls `ParseAnswers`. A parse or validate error (typo, a short password, or a BOM from Windows PowerShell 5.1 `Out-File -Encoding utf8`, which `encoding/json` rejects with "invalid character 'ï'") has already destroyed the file with its passwords. The Inno wizard writes BOM-less ASCII JSON, so this only hits the manual and silent `/ANSWERS=` path. Also, any later failed install step loses the answers, so an admin must re-create the file.
Confidence: VERIFIED (code).
Fix: strip a leading BOM. Parse and validate first, then shred, or shred only after a successful `Install` read.

### LIFE-007 LOW: firewall replace ignores failure, so a changed dashboard port can leave the old port open
`internal/setup/firewall.go:64-66` and `77-84`
`_ = RemoveFirewall(ctx, w)` then `netsh add rule`. `RemoveFirewall` ignores the netsh exit code (it returns nil unless the tool could not spawn). If the delete fails, a second rule with the same name is added. The old rule (old port, LocalSubnet) stays active, and `QueryFirewall` returns the first match on later runs. The exposure is only the local subnet.
Confidence: LIKELY.
Fix: check the delete exit code, treating "no rules match" as fine, and fail or warn otherwise.

### LIFE-008 LOW: install ignores database errors in the seed step and when starting a stopped service
`internal/setup/install.go:326`, `399-420`, `347-350`, `382`
- `seedInstallTargets` discards `db.Write` errors and all `SetTime`/`SetSetting` errors. If it fails, `installed_at` and `baseline_since_*` are missing, and the install still reports `config_db: done`. The brief says a missing baseline floor affects history and deletion guards.
- The re-run path ignores a `store.Open` error entirely.
- If `QueryService` returns an error, the report shows `start_service: unchanged` with no warning.
Confidence: LIKELY (the effect depends on the downstream treatment of a missing key).
Fix: return the error as a warning step. At minimum, log it.

### LIFE-009 LOW: `uninstall` on an absent service reports failure; purge can half-fail without saying why
`internal/setup/uninstall.go:57-59`, `winsys/service_windows.go:251`
`StopService` returns `ErrNotInstalled` for a missing service, so `aam uninstall` after a failed install or a second uninstall gives `stop_service: failed` and exit 1. With `--purge`, `os.RemoveAll(Root)` fails if the service did not stop within the wait (for example a stuck rclone child) or if logs are open. The step is just "purge_root failed" and Root is left half deleted. Data is never deleted without `--purge --yes`, so safety is preserved. No account is ever deleted (P248 holds).
Confidence: LIKELY.
Fix: treat `ErrNotInstalled` as done in `record("stop_service")`.

### LIFE-010 LOW: build script does not guard the release
`tools/build.ps1`
- It prints the rclone SHA256 but compares it to nothing, so a wrong or tampered `rclone.exe` is bundled silently. The runtime version check (AAM-TOOL-01) is the only guard.
- Default `-Version "2.0.0"` while the candidate is 2.0.3, and `aam.iss` has the same default. Building without `-Version` ships a mislabelled installer.
- It stamps `-dirty` but still builds. There is no `-tags testseams` anywhere in it (good).
- `sign.ps1` is a separate manual step. Nothing checks that aam.exe and the installer were signed.
Confidence: VERIFIED.
Fix: pin the expected rclone SHA256 in the script and compare. Make `-Version` mandatory. Refuse (or warn loudly) on `-dirty` unless `-AllowDirty`.

### LIFE-011 LOW: restore leaves an existing (empty) destination without the private ACL
`internal/restore/restore.go:315-317`, `833-839`
An existing empty folder keeps its ACL (a notice is printed), so restored client data may become readable to every user that folder allows. A new folder gets the private ACL. This is the spec's documented behaviour (noPermsNotice). It is listed so the owner decides if it is acceptable.
Confidence: VERIFIED. Severity LOW by design.

## SUSPECT (not counted)
- `setup/rollback.go:102-109`: `readSchemaVersion` failures of the current config (curErr) fall into the "unchanged" branch, so a config the old binary cannot read is not restored and the report says "unchanged". Rare; needs a corrupt or unknown-schema config.
- `setup/install.go:330-335`: if `setDashboardPasswords` fails after config.Save, a later re-run without answers (allowed because config.toml now exists) installs with no admin hash and no `dashboard_password` step in the report.
- `restore.go`: destinations given with forward slashes (`D:/Restore`) are refused with a "type a full path" message. This is safe but confusing.
- `support/bundle.go`: scrub needles shorter than 8 characters are not removed (`supportMinNeedle`). A NAS or SMTP password under 8 characters would not be scrubbed if it ever reached a log. SMTP app passwords are 16 characters. I did not check the NAS password minimum in `secrets`.

## Checked and found sound (so the coverage is visible)
- **P248 and service account.** `EnsureService` always sets Local System. No code path deletes a Windows account (grep over non-test code: only `cmd/aamsim` lab cleanup, which is not in the product binary). Legacy `AamBackupSvc` is only reported. `RemoveStale` uses a fixed name list and also requires proof (display name or binary dir) that the service is AAM Backup.
- **ACLs.** Root gets SYSTEM and Administrators only, with grant first and then `/inheritance:r` (correct order). Secrets inherit it. The answers folder in the installer is ACL'd before the file is written.
- **Uninstall.** It leaves data by default. `--purge` needs `--yes`, and the Inno uninstall passes `--keep-data`. The watchdog task is removed before the service stops.
- **Restore safety.**
  - Never into the live source: `within()` resolves junctions and symlinks, and compares element-wise and case-insensitively.
  - NAS share and mapped drives are refused through `insideNASShare`.
  - A non-empty destination is refused. The copy uses `--ignore-existing` and a typed YES.
  - Path rules: UNC and relative paths are refused; `..` is cleaned before the checks.
  - Hash checking: rclone's default post-copy hash check is not turned off (no `--ignore-checksum` or `--size-only` in restore).
- **Support bundle.** Secrets are scrubbed in raw, JSON-escaped, newline-escaped, URL-escaped and per-line forms, plus a PEM regex. `secrets.txt` and `settings.json` show set or not set only. Config is redacted line by line. A size cap, atomic `.tmp` and rename, and cleanup on error are in place. No secret value is printed.
- **Release build and test seams.** `AAM_HOME`, `AAM_TOOL_RCLONE` and `AAM_LAB_FILE` are read only in files tagged `testseams` (`paths/seams_testseams.go`, `lab/load_testseams.go`, `winsys/labtool_testseams.go`). `build.ps1` builds `./cmd/aam` without tags. In a release build `lab.Active()` is nil and `resolveHook` is nil. `lab_release_test.go` proves it.
- **Password.** Argon2id m=64 MiB, t=3, p=2, 16-byte salt, constant-time compare. PHC parameters are bounded before any hashing. The `CheckNew` rules (length, control characters) are sound.
- **buildinfo.** IST timestamps use embedded tzdata. The only gap is that a missing zone panics, which cannot happen with the embedded data.
- **Upgrade design.** `.prev.keep` protects the older rollback target, the maintenance flag is removed on failure, and `startFresh` handles an SCM restart during the swap.

Files read fully:
- `setup`: acl, answers, firewall, install, install_checks, legacy, longpaths, probes, probes_canary, rollback, service, task, uninstall, upgrade
- `restore/restore.go`, `support/bundle.go`
- `buildinfo/buildinfo.go`, `buildinfo/tz.go`
- `password/argon2id.go`
- `lab/lab.go`
- `tools/build.ps1`, `tools/sign.ps1`, `tools/ci.ps1`, `tools/gen-licenses.ps1`
- `v2/installer/aam.iss`
- `winsys/acl.go` (partly)
- `paths/seams_testseams.go`
- `cli/cmd_install.go`, `cli/cmd_uninstall.go` (excerpts)
- `winsys/service_windows.go` (Start, Stop, Delete excerpts)

Skimmed:
- `lab/load_testseams.go` (header only, test-build only)
- `tools/trial/*` (trial-box test tooling, not shipped: `upgrade_common.ps1`, `make_answers_on_box.ps1`, `run_install.ps1`)
- `tools/client/doctor_as_system.ps1` and the other trial scripts not opened

COVERAGE: 28 files read fully, 4 skimmed
