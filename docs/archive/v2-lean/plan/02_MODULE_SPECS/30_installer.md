# 30 installer/aam.iss - Inno Setup 7.1.1 script: wizard pages, files, call to `aam install`, upgrade in place, uninstaller

Status: spec rev 1, 2026-11-28 (Sonnet draft for Opus review). Binding references: `00` s4 (prefix `INS`), `01` s4 (`installer/aam.iss`, `wizard.md`,
`tools/fetch-rclone.ps1`, `tools/sign.ps1`, `third_party/rclone/v1.76.0/`), `03` s9 (`RcloneVersion`), s10.1 (paths), s10.8 (answers file), s15
(`install`, `uninstall`, `status --busy`), s17 (SPK-01, SPK-20), `04` s17 (F-SETUP), s19 (F-UPGRADE), H1, H13, H15, H16, `GO_ARCHITECTURE_V3` D13,
s10.3, s12, OD2, OD3, OD5, `20_setup.md`. Layer: build artefact (not Go). Test prefix `INS`.

**Safety rule (00 s5.6):** installer tests run only on the Windows Server 2016 VM or the trial box, never on the development PC (a real install creates
an account, service and firewall rule). Script logic is kept thin so most behaviour is tested in `20_setup` (SET) with fakes.

---

## s1 Purpose and scope

The installer is a single signed `AAM-Setup-<version>.exe` built by Inno Setup **7.1.1** (`ISCC.exe`). It does only:
1. show the wizard (pages collect answers, nothing is decided here);
2. copy files into `C:\Program Files\AAM` (`Bin`);
3. write the **answers file** (03 s10.8) into a private temp folder;
4. run `aam.exe install --answers <file>` (first install) or `aam.exe install --upgrade` (upgrade in place), elevated, and show its output;
5. show the last page (dashboard URL, certificate hint H13, "if you do not get Monday's weekly report, call us");
6. provide the uninstaller, which calls `aam uninstall` (keeps data).

All setup logic (account, ACLs, service, task, firewall, probes, doctor) is Go in `internal/setup` (D13; "PowerShell inside Inno" rejected). The script
contains no business rule. No MSI/WiX. No self-update (deferred).

Out of scope: the content of `doctor` checks, secret storage (`aam` stores them), code signing keys (an owner/CI concern, s6.8), GPO/MDM deployment,
a 32-bit build, languages other than English (PROPOSED-ADD: user-facing copy in `installer/wizard.md` is frozen text, English only).

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `installer/aam.iss` | the Inno Setup 7.1.1 script: `[Setup]`, `[Files]`, `[Code]` (wizard pages, answers writer, process calls), `[UninstallRun]` |
| `installer/wizard.md` | page-by-page text (titles, field labels, help, error messages), frozen user copy; `aam.iss` strings are generated from or checked against it (INS-050) |
| `tools/fetch-rclone.ps1` | downloads rclone v1.76.0 windows-amd64 zip, verifies SHA256 against `third_party/rclone/v1.76.0/SHA256` (SPK-01), extracts `rclone.exe` to `third_party/rclone/v1.76.0/rclone.exe` (git-ignored) |
| `tools/build.ps1` | `go build` aam.exe with ldflags (version, commit), runs `fetch-rclone`, `gen-licenses`, optional `sign`, then `ISCC installer\aam.iss` |
| `tools/sign.ps1` | Authenticode SHA-256 + RFC 3161 timestamp on `aam.exe`, `rclone.exe`, setup exe (M7) |
| `tools/gen-licenses.ps1` | writes `THIRD_PARTY_LICENSES.txt` (incl. rclone MIT text) |
| `third_party/rclone/v1.76.0/{SHA256,LICENSE}` | pinned hashes and licence |
| `installer/*_test` | none in Go; INS tests are scripts under `tools/ins-tests/` run on the VM (s13) |

---

## s3 Public API (the installer's interface)

```
AAM-Setup-<version>.exe [/SILENT | /VERYSILENT] [/DIR=<path>] [/ANSWERS=<file>] [/UPGRADE] [/LOG=<file>] [/SUPPRESSMSGBOXES]
```

- Standard Inno switches. `/ANSWERS=<file>` (custom): skip the wizard pages and use a prepared answers file (copy placed into the private temp folder
  and handled like the wizard's). `/UPGRADE` is implicit when the install folder already contains `aam.exe` (s6.2) and is accepted for scripts.
- Silent first install requires `/ANSWERS`; without it a silent run exits with a clear message (Inno exit code 1, message in the log).
- Build input: `ISCC /DAppVersion=<x.y.z> /DBinDir=<path> installer\aam.iss` -> `dist\AAM-Setup-<x.y.z>.exe` (+ optional `/Ssigntool` for Inno's SignTool, s6.8).
- Output of the setup to the person: Inno progress plus the verbatim text of `aam install` (its `Result.Report`, no secrets).

### s3.1 Required from other modules

| Module (spec) | Needed | Used for |
|---|---|---|
| setup (20) | `aam install --answers <file>` (exit 0/1/3, report text on stdout), `aam install --upgrade`, `aam uninstall --keep-data`; answers file fields = 03 s10.8; `aam status --busy` (exit 10 busy, text `busy until about HH:MM`) | s6.3-s6.7 |
| cli (22) | the verbs above, elevation behaviour (exit 3), `aam version` (prints the version for the upgrade comparison) | s6.2 |
| 03 s10.8 | answers JSON field names | s6.4 |
| 03 s9 | `RcloneVersion = v1.76.0`; `ServiceName`, `FirewallRule` text (for the uninstaller log) | s6.1 |
| paths (28) | `Bin = C:\Program Files\AAM`; files list `aam.exe`, `rclone.exe`, `THIRD_PARTY_LICENSES.txt` | `[Files]` |
| doctor (19) | output text shown unchanged | final page |
| winsys / app | none directly | |
| tools (`fetch-rclone`, `sign`, `build`) | verified, signed inputs | s6.1, s6.8 |
| wizard.md | frozen copy (this spec owns the field list; `wizard.md` the wording) | pages |

---

## s4 Data owned

| Item | Rule |
|---|---|
| `Bin` files: `aam.exe`, `rclone.exe`, `THIRD_PARTY_LICENSES.txt`, `unins000.exe`/`.dat` | installer writes; the service identity has read + execute (default Program Files ACL) |
| private temp folder `%TEMP%\aam-setup-<random>\` (ACL: current user + SYSTEM only), holding `answers.json` | created before the pages end, removed after `aam install` returns |
| Inno uninstall registry key (`AppId` fixed GUID, `Software\Microsoft\Windows\CurrentVersion\Uninstall\{...}`) | Inno |
| nothing under `Root` | `aam install` owns `Root` (setup spec) |

The installer never reads or writes `config.toml`, `secrets.dpapi` or the DB. It reads the previously installed version only from the existing
`aam.exe` (`aam version`) and the Inno registry value.

---

## s5 States and transitions (wizard)

| State | Next |
|---|---|
| Welcome | (existing install detected: upgrade path s6.2) or Licence |
| Licence -> Pages 1..9 (first install only) -> Ready -> Installing (files) -> Configuring (`aam install`) -> Last page | Finished / Error page |
| Upgrade: Welcome (upgrade text) -> Busy page (conditional) -> Installing -> Upgrading (`aam install --upgrade`) -> Last page | |

Back/Next allowed until Ready. After Configuring starts the Cancel button is disabled (a half install is repaired by running the setup again; `aam install` is idempotent).

---

## s6 Algorithms and behaviour rules

### s6.1 Build (tools)
1. `fetch-rclone.ps1`: download the pinned zip (`rclone-v1.76.0-windows-amd64.zip`) from the rclone release URL; compute SHA256; compare with
   `third_party/rclone/v1.76.0/SHA256` (the pinned zip hash recorded by SPK-01 and the hash of the extracted `rclone.exe`); mismatch -> **build fails**, file deleted. Also check
   `rclone.exe version` first line equals `rclone v1.76.0` (03 s13 row 1). The pin is a constant; changing it requires a new SHA256 file, re-recorded
   goldens and an Opus-approved commit (GO_ARCHITECTURE s10.3 "rclone changes only with our installer").
2. `build.ps1` builds `aam.exe` (`CGO_ENABLED=0`, `-ldflags "-s -w -X buildinfo.Version=... -X buildinfo.Commit=..."`), verifies `aam.exe version`, generates
   `THIRD_PARTY_LICENSES.txt` (go modules + rclone MIT), signs (s6.8) and compiles the script.

### s6.2 Detect install state
`InitializeSetup`: if `{commonpf64}\AAM\aam.exe` exists -> **upgrade mode** (use `aam.exe version` output for "Upgrading from 2.0.0 to 2.1.0"); equal or newer
installed version -> message "This version (or a newer one) is already installed. [Repair] [Cancel]" (Repair = copy files and `aam install --upgrade`; a downgrade is refused
by default and points to `aam rollback`). 32-bit or non-x64 Windows, or Windows older than Server 2016 / Windows 10 1607 -> refuse with a clear message (`MinVersion=10.0.14393`,
`ArchitecturesAllowed=x64compatible`, `ArchitecturesInstallIn64BitMode=x64compatible`). Not an admin -> Inno `PrivilegesRequired=admin` (UAC prompt).

### s6.3 Wizard pages (first install; text in `wizard.md`)
Pages collect only what 03 s10.8 holds. All validation here is for friendliness (non-empty, file exists, UNC shape); the real validation is `config.Validate`
in `aam install` (its errors are shown on the Error page).

| # | Page | Fields -> answers key |
|---|---|---|
| 1 | Your firm | firm name -> `firm_name` |
| 2 | What to back up | mode fy / whole_drive -> `source_mode`; folder picker -> `source_path` |
| 3 | Google Cloud | key file (browse; must be JSON) -> `gcs_key_path`; bucket -> `bucket`; optional prefix -> `prefix`; text "keep your own copy of this key file" |
| 4 | Second copy on a NAS | yes/no -> `nas_enabled`; UNC path -> `nas_path` (shown only when yes) |
| 5 | Email | Gmail address -> `gmail_address`; app password (spaces tolerated; stripped by `aam`) -> `gmail_app_password`; hint "App passwords need 2-step verification" |
| 6 | Who gets alerts and reports | alert recipients (comma list) -> `alerts`; report recipients -> `reports` (default = alerts) |
| 7 | Dashboard password | **one** admin password twice -> `admin_password` (min length per `password` spec, 17); no viewer password here (Settings later) |
| 8 | NAS user (conditional) | shown **only if** a previous `aam install` run returned the NAS-03 message (s6.4 step 5): NAS user -> `nas_username`, password -> `nas_password` |
| 9 | Monitoring | healthcheck URL (prefilled when the build defines `DefaultHealthcheckURL`, OD5) -> `healthcheck_url`; empty allowed |

Not asked (filled by `aam`): SMTP host/port, sender, `public_url`, NAS MAC, broadcast, schedules (defaults; the answers keys `cloud_schedule`,
`nas_schedule` stay absent unless `/ANSWERS` provides them), service account (`""` = create `.\AamBackupSvc`; `service_account` /
`service_account_password` only via `/ANSWERS`, for a domain account).

### s6.4 First install execution
1. Create the private temp folder (ACL restricted). Write `answers.json` (UTF-8 JSON, 03 s10.8) with the current-user-only ACL. Passwords are held in
   Inno variables only until written; they are never put on a command line, in the Inno log (`/LOG`), registry or `[Run]` parameters (the log would capture them).
2. `[Files]` copy (before the call, `Flags: ignoreversion`): `aam.exe`, `rclone.exe`, `THIRD_PARTY_LICENSES.txt` into `{app}`. Copy happens in `ssInstall`; the
   answers file is written at `ssPostInstall`.
3. Run `{app}\aam.exe install --answers "<tempfile>"` via `Exec` (`SW_HIDE`, wait), capture stdout/stderr to a temp log shown in a scrollable memo on the
   Configuring page (progress marquee). The output text comes from `Result.Report` (redacted, SET-050).
4. Exit handling: `0` -> last page. `3` (not elevated; cannot happen with `PrivilegesRequired=admin`, defensive) -> Error page. `1` -> Error page with the report;
   if the report contains the marker line `AAM-SETUP-NEEDS-NAS-USER` (PROPOSED-ADD, printed by `aam install` on the NAS-03 case, spec 20 s6.9) -> go back to
   page 8 and re-run step 1-3 with the extra fields (the earlier steps are idempotent, spec 20 s6.4 step 5; the answers file is rewritten).
5. In all cases delete the temp folder (best effort; `aam install` already zeroed and deleted the answers file itself, 03 s10.8).
6. The installer never retains passwords: Inno variables are cleared after the call (`''`).

### s6.5 Last page (H13)
Shows: dashboard URL (from `aam install` report line `DASHBOARD <url>`; PROPOSED-ADD fixed line prefix), "Your browser will warn once. Click Advanced, then
Continue.", "If you do not get Monday's weekly report, call us.", the per-target doctor summary lines from the report, and a [Open dashboard] checkbox. If any target's
doctor failed: the page title changes to "Installed - action needed" and lists the failing checks (spec 20 s6.8). The URL uses the computer name.

### s6.6 Upgrade in place (F-UPGRADE, H15)
1. Upgrade mode skips pages 1-9 (config is kept). After Ready, before copying any file, the installer calls `aam.exe status --busy` (the **installed**, old binary):
   exit 10 -> **Busy page**: "A backup is running until about HH:MM. [Wait] [Install now]". Wait: poll every 30 s, show the countdown, continue on idle. Install now:
   continue immediately ("the backup re-runs by itself", H15). Silent mode: behaves as Wait (never interrupts a backup).
2. The installer does **not** write `maintenance.flag`, stop the service or rename files itself: it copies the new files to a staging folder
   `{app}\staging\` (not `{app}` itself, so the running binaries are untouched), then runs `aam.exe install --upgrade` **from the staging copy** with
   `Options.NewBinDir` = the staging folder (the old `aam.exe` would be locked and renamed by the swap, so the new one runs the upgrade; PROPOSED-ADD flag `--from <dir>`
   of `install`, spec 20 `NewBinDir`). `aam install --upgrade` then performs F-UPGRADE steps 1-8 (flag, busy question again in case a backup started in between, stop, rename `.prev`,
   copy, re-apply, start, quick doctor).
3. Exit 0 -> last page with the quick doctor output. Exit 1 -> Error page: the report plus "Your previous version was restored where possible; run `aam rollback`
   or call us". The staging folder is removed afterwards. `{app}\*.prev` and `config.toml.bak` are left (rollback needs them).
4. An Inno-level `[Files]` copy of `aam.exe` straight over a running service is never done (the "files in use" restart-manager path is disabled: `CloseApplications=no`,
   `RestartApplications=no`).

### s6.7 Uninstall (Inno uninstaller)
`[UninstallRun]`: `{app}\aam.exe uninstall --keep-data` (default; `RunOnceId` set, waits; hidden). **Data are kept**: `C:\ProgramData\AAM`, the service account and the
cloud/NAS data are untouched; the uninstall confirmation text says so ("Your backups, settings and logs stay on this computer. To remove them too, ask support"; `--purge` is not offered by
the uninstaller UI). If `aam uninstall` fails (non-zero exit), the uninstaller reports it and does not delete `Bin` files (the service may still run); the exit code of `aam uninstall` decides. After success: delete `{app}`
(`aam.exe`, `rclone.exe`, licences, `.prev`, `staging`). A re-install later finds `Root` and the DB and keeps them (spec 20 s6.4 step 5).

### s6.8 Code signing note
Signing is a **build step, not installer logic**. `tools/sign.ps1` signs `aam.exe` and `rclone.exe` (before packaging, so the signed files are what Inno compresses) and the
setup exe (Inno `SignTool` directive with `/DSignTool` define so unsigned dev builds still compile). Authenticode SHA-256 + RFC 3161 timestamp (GO_ARCHITECTURE s12). The certificate and its
private key are **not** in the repository (public repo); the build reads a thumbprint or a hardware-token/CI secret from environment variables (`AAM_SIGN_THUMBPRINT`, `AAM_SIGN_TIMESTAMP_URL`);
without them `build.ps1` produces a clearly named **UNSIGNED** setup (`AAM-Setup-<v>-UNSIGNED.exe`) and `release` checks (07) refuse it. Per release: submit the binaries to Microsoft Defender
(WDSI) for false-positive review (GO_ARCHITECTURE s12; process, not code). No Defender exclusions are created by the installer. `rclone.exe` is signed by us only if
the upstream signature is absent; the pinned file hash (s6.1) is verified **before** signing (the signed file's hash differs; the installer test uses the pre-sign hash recorded in the build manifest
`dist\manifest.json`, PROPOSED-ADD).

### s6.9 Files and Inno settings (normative list)
`AppId` fixed GUID; `AppName=AAM Backup`; `DefaultDirName={commonpf64}\AAM`; `DisableDirPage=yes` (the install dir is fixed by 03 s10.1; `/DIR` accepted only in tests); `PrivilegesRequired=admin`;
`Compression=lzma2`; `SolidCompression=yes`; `OutputBaseFilename=AAM-Setup-{#AppVersion}`; `WizardStyle=modern`; `SetupLogging=yes` (the log must contain no answers, INS-040);
`UsePreviousAppDir=yes`; `CloseApplications=no`; `Uninstallable=yes`; `UninstallDisplayIcon={app}\aam.exe`; `[Files]` three files only plus the licence page text. No shortcuts needed except an optional
"Open dashboard" Start-menu internet shortcut (URL file; PROPOSED-ADD, off by default).

---

## s7 External commands

`aam.exe version`, `aam.exe status --busy`, `aam.exe install ...`, `aam.exe uninstall --keep-data` (all by `Exec`, hidden, with output redirected to a temp file under the private folder).
`ISCC.exe`, `signtool.exe`, `powershell -File tools\fetch-rclone.ps1` at build time only. No `sc.exe`, `netsh`, `icacls`, `schtasks`, `net user` (all inside `aam install`).

---

## s8 Config keys and constants used

None from `config.toml`. Constants: `RcloneVersion` (03 s9), `Bin` path (03 s10.1), `DashboardPort` default 8443 (shown from the `aam` report, not computed here). PROPOSED-ADD installer constants:
`BusyPollSeconds` = 30, `DefaultHealthcheckURL` (build define, OD5), `MinWindowsBuild` = 14393.

---

## s9 Logging and events

Inno `SetupLogging` log (`%TEMP%\Setup Log ....txt`): files copied, `Exec` command lines (no answers: the command line holds only the answers path) and exit codes, page transitions.
`aam install` output is shown in the wizard and also written by `aam` to `Root\logs\aam-*.jsonl` (spec 20 s9). No Event Log entry from the installer.

---

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| user cancels before the Configuring page | nothing is installed (files are copied only at ssInstall) |
| setup killed / power loss after file copy, before `aam install` | files present, no service; running the setup again repairs (idempotent) |
| power loss during `aam install` | rerun setup; `aam install` is idempotent (SET) |
| `aam install` exit 1 | Error page with the redacted report; the files stay; "run setup again after fixing" |
| files in use during upgrade | not applicable: copy goes to staging, the swap is done by `aam` after stopping the service |
| disk full | Inno reports at the copy; nothing partial is left active (Inno rolls back its own file install; `Root` is not touched by the installer) |
| clock wrong | not checked here (doctor/clockcheck) |
| rclone hash mismatch | build fails (s6.1); never packaged |
| answers file cannot be written | Error page before any call |
| silent run without `/ANSWERS` on a fresh machine | exit 1 with a log message |
| Defender removes `aam.exe` after copy | `aam install` call fails to start (Exec error) -> Error page; release process (WDSI) mitigates |
| user lacks admin | UAC; not elevated at all -> Inno aborts |

---

## s11 Security notes

- Passwords exist only in the answers file (restricted temp folder, zeroed and deleted by `aam install` first thing, 03 s10.8) and in installer memory until cleared; never on a command line or in the Inno log.
- The installer runs elevated and executes only our signed `aam.exe` from `{app}` (or the staging copy it just wrote); no download at install time (rclone is baked in, hash-verified at build).
- No firewall, account or ACL changes happen in the installer script: they are in `aam install` where they are tested (SET).
- Unsigned dev builds are clearly named and refused for release.
- The uninstaller never deletes data or the service account.

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| account, rights, ACLs, firewall, service, task, probes, doctor, first-upload enqueue | `setup` (20) |
| config and secret writing, password hashing | `aam install` via config/secrets/password |
| `maintenance.flag` handling, stop/start of the service | `setup` (20) |
| validation of answers beyond friendliness checks | `config.Validate` |
| downloading rclone at install time, self-update | not implemented (deferred) |
| code-signing keys | owner / CI secrets, not in the repo |

---

## s13 Tests

Scripted on the VM or trial box (`tools/ins-tests/*.ps1`, run by the milestone close-out, layer `integration`/`acceptance`), plus build-time checks run in CI (layer `unit`: PowerShell/Go scripts without installing).

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| INS-001 | unit (build) | rclone pin | `fetch-rclone.ps1` with the pinned zip | SHA256 equals `third_party/rclone/v1.76.0/SHA256`; `rclone.exe version` first line `rclone v1.76.0` | M0 |
| INS-002 | unit (build) | hash mismatch | zip with one byte changed | script fails, nothing extracted, no `rclone.exe` left | M0 |
| INS-003 | unit (build) | pin consistency | `RcloneVersion` const, `SHA256` file folder, `aam.iss` define, goldens folder `testdata/rclone/v1.76.0` | all say `v1.76.0` | M0 |
| INS-004 | unit (build) | licences | `gen-licenses.ps1` | `THIRD_PARTY_LICENSES.txt` contains rclone MIT text and every vendored module | M7 |
| INS-005 | unit (build) | build output | `build.ps1` without signing vars | `AAM-Setup-<v>-UNSIGNED.exe` produced; with vars: signed, `signtool verify /pa` ok, timestamp present | M7 |
| INS-006 | unit (build) | release refuses unsigned | release check on the unsigned name | fails | M7 |
| INS-010 | acceptance (VM) | clean first install | wizard answers via `/ANSWERS` silent | files in `Bin`; service `AamBackup` running as `.\AamBackupSvc`; doctor lines on the last output; exit 0 | M7 |
| INS-011 | acceptance (VM) | wizard pages and answers | UI automation or scripted answers | answers JSON (captured before `aam` deletes it, via a test hook copy) has exactly the 03 s10.8 keys from pages 1-9 | M7 |
| INS-012 | acceptance (VM) | silent without answers | `/VERYSILENT` only | exit 1, log says answers required; nothing installed | M7 |
| INS-013 | acceptance (VM) | repair on re-run | run setup twice | second run exit 0, `installed_at` unchanged | M7 |
| INS-014 | acceptance (VM) | OS gate | Windows < 1607 or x86 (build define test via `MinVersion` check in script text) | refused | M7 |
| INS-015 | acceptance (VM) | NAS user page | NAS rejects the service identity | page 8 shown; second run writes `nas.username` | M7 |
| INS-016 | acceptance (VM) | last page | after success | URL, certificate hint text, call-us text exactly as `wizard.md`; failing doctor target -> title "Installed - action needed" | M7 |
| INS-020 | acceptance (VM) | upgrade idle | v2.0.0 installed, run v2.0.1 setup | steps per F-UPGRADE: `.prev` files, `config.toml.bak`, service Running on v2.0.1, quick doctor shown; data untouched (E2E-195) | M7 |
| INS-021 | acceptance (VM) | upgrade while busy: Wait | fakerclone-free VM run with a long real/test backup | Busy page text with time; waits; installs after idle | M7 |
| INS-022 | acceptance (VM) | upgrade while busy: Install now | | run row ABANDONED `upgrade`; retry `reason=upgrade` after start (E2E-196) | M7 |
| INS-023 | acceptance (VM) | upgrade silent busy | `/VERYSILENT` while busy | waits, never interrupts | M7 |
| INS-024 | acceptance (VM) | downgrade refused | install v2.0.0 over v2.0.1 | refused with rollback hint | M7 |
| INS-025 | acceptance (VM) | upgrade failure | new `aam.exe` that fails to start (test build) | Error page; `aam rollback` hint; old files restored by `aam` where possible | M7 |
| INS-026 | acceptance (VM) | files not overwritten in use | service running during copy | Inno copies to `staging`, no "files in use" prompt | M7 |
| INS-030 | acceptance (VM) | uninstall keeps data | uninstall via Control Panel / `unins000.exe /VERYSILENT` | service, task, firewall rule gone; `Root` and account intact; `Bin` removed | M7 |
| INS-031 | acceptance (VM) | reinstall after uninstall | | finds DB; backups continue; no re-baseline | M7 |
| INS-032 | acceptance (VM) | uninstall while a backup runs | | service stopped through `aam uninstall`; row ABANDONED `stop` | M7 |
| INS-040 | acceptance (VM) | no secrets in Inno log | install with distinctive passwords `ZzPw-1` | `/LOG` file and temp folder contain none; `answers.json` gone | M7 |
| INS-041 | acceptance (VM) | temp folder ACL and cleanup | | folder ACL user + SYSTEM; deleted after run | M7 |
| INS-042 | acceptance (VM) | command line has no secrets | process audit during `Exec` | `aam.exe install --answers <path>` only | M7 |
| INS-050 | unit (build) | wizard text frozen | compare `aam.iss` strings with `wizard.md` | identical (golden check) | M7 |
| INS-051 | unit (build) | page field list | `aam.iss` page fields vs 03 s10.8 | every collected field is a 03 s10.8 key; no extra key | M7 |
| INS-060 | acceptance (VM) | signed binaries in package | signed release build | `aam.exe`, `rclone.exe` valid Authenticode; installed `rclone.exe` hash equals manifest | M7 |

---

## s14 Mutation-check targets

1. rclone hash comparison inverted or skipped (INS-002).
2. Passwords written into the `Exec` parameters or log (INS-040, INS-042).
3. Uninstaller passing `--purge` (INS-030).
4. Upgrade copying straight over `{app}\aam.exe` (INS-026).
5. Silent upgrade not waiting while busy (INS-023).
6. Answers key not in 03 s10.8 (INS-051).

---

## s15 UNVERIFIED items and open questions

| Item | Spike / test |
|---|---|
| Inno Setup 7.1.1 features used (`x64compatible`, `SetupLogging`, `[UninstallRun]` `RunOnceId`, custom command-line switch `/ANSWERS` parse in `[Code]`) | build + INS-010; version pinned in `tools/build.ps1` check |
| rclone v1.76.0 zip SHA256 `8B4FD273...A1DC` matches the published SHA256SUMS | SPK-01 (M0) |
| SendARP from the elevated installer (the NAS MAC) is done by `aam`, not Inno | SPK-20 |
| whether `rclone.exe` ships an Authenticode signature we should keep | check at SPK-01; s6.8 handles both cases |
| UI automation tool for wizard acceptance tests | open; manual checklist if none |
| Windows Server 2016 handling of `x64compatible` | INS-010 on the VM |

Open questions (for Opus):
- Q1: upgrade runs the new `aam.exe` from the staging folder with `install --upgrade --from <dir>` (s6.6). Alternative: the old `aam.exe` runs the upgrade and renames itself (Windows allows
  renaming a running exe, and the service stop releases it anyway). Spec 20 `Options.NewBinDir` assumes the staging design.
- Q2: refusing a downgrade by default (s6.2); `aam rollback` is the supported path.
- Q3: should the wizard let the person pick `service_account` (domain case)? Currently only through `/ANSWERS` (03 s10.8 has the field).
- Q4: where the signing certificate lives (owner decision outside this plan).

PROPOSED-ADD catalogue gaps (for 03 / 01): installer switch `/ANSWERS`; `aam install --from <dir>`; report marker lines `AAM-SETUP-NEEDS-NAS-USER` and `DASHBOARD <url>`; `dist\manifest.json`
(pre-sign hashes); build define `DefaultHealthcheckURL`; env vars `AAM_SIGN_THUMBPRINT`, `AAM_SIGN_TIMESTAMP_URL`; constants `BusyPollSeconds`, `MinWindowsBuild`; `tools/ins-tests/`; the `-UNSIGNED` file name
rule; the `{app}\staging\` folder in 03 s10.1.
