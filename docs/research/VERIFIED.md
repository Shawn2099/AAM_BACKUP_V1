# Verification of the research claims (2026-12-03)

The six files in this folder were written by a small, fast model. This file checks the claims that would change a design or a tool choice, against official pages fetched on 2026-12-03, the code under `v2/`, and the trial-box experiments (`../experiments/2026-12-03_locks_vss.md`, cited as [exp X]). Claims that change nothing are not listed. Unless this file confirms a claim, treat it as unverified.

- **CONFIRMED**: an official source or the code says so.
- **WRONG**: the claim, or its likelihood or fix, is wrong.
- **UNVERIFIED**: no primary source. Settle it by test.

## Service, watchdog, install

| # | Claim (file) | Verdict | Evidence and what it means |
|---|---|---|---|
| 1 | Service recovery never gives up: after 3 failures the SCM repeats the last action (restart every 15 min) (service_install, issues_service) | **CONFIRMED** | Microsoft `SERVICE_FAILURE_ACTIONS` remarks: "If N is greater than cActions, the service controller repeats the last action in the array." Code: 3 restart entries, `setup/service.go:23-27`. This breaks P94. |
| 1a | Fix needs a new recovery type in `winsys/service_windows.go` (same files) | **WRONG** | `SetRecovery` already maps any type other than `"restart"` to `mgr.NoAction` (`winsys/service_windows.go:184-189`). Only a fourth entry `{Type: "none"}` in `setup/service.go` is needed. |
| 2 | The installer copies `aam.exe` over the running service before anything stops it (issues_service) | **CONFIRMED** (code) | `installer/aam.iss` has no `PrepareToInstall` and no service stop. `[Files]` runs before `[Run] install --upgrade`. Whether Inno's Restart Manager (`CloseApplications`) stops services is **UNVERIFIED**. Stop the service explicitly in `PrepareToInstall`. |
| 3 | Windows Server 2016 extended support ends 12 or 13 January 2027; sources "conflict" (issues_service) | **CONFIRMED** (13 January); no real conflict | Microsoft Lifecycle page: extended end 1/13/2027 06:59:59 PT (evening of 13 January in India). Use "13 January 2027". ESU years run to January 2030. |
| 4 | Azure Artifact Signing is not open to an Indian firm (service_install) | **CONFIRMED** | Quickstart: Public Trust certificates are for organisations in the US, Canada, EU, UK, Australia, NZ, Japan, South Korea, Singapore, Switzerland, Norway and Israel. Individuals must be in the US or Canada. India is not listed. A bought OV code-signing certificate is the route. |
| 5 | Go 1.21 and later need Windows 10 or Server 2016 (issues_service) | **CONFIRMED** | go.dev/wiki/MinimumRequirements. No Windows cut-off is announced for Go 1.26 or 1.27. `go.mod` sets `go 1.26.10` and `toolchain go1.27.4`, so check each new toolchain. |
| 6 | Task Scheduler cannot replace the watchdog or the scheduler (service_install) | **Agreed** (design reasoning, not a source) | The SCM sees only process exit, so a hung service is invisible to it. The `runs` table logic (P53) is ours. |
| 7 | lumberjack does not rotate at midnight, so keep `applog` (service_install) | **Agreed** (design reasoning) | Its README describes size and age rotation; `applog` rotates at IST midnight. No gain from swapping. |
| 8 | A Fast Startup boot can skip At Startup tasks (issues_service) | **UNVERIFIED**, low | User reports only, Windows 10/11 client case. The watchdog also has a 10-minute repeat trigger (`setup/task.go`). |
| 9 | Unsigned Go binaries and rclone trigger Defender or SmartScreen (issues_service) | **UNVERIFIED**, plausible | Forum posts only. It is a reason to sign; settle it with a Defender scan on a clean VM. |
| 10 | Server 2016 TLS root store out of date breaks GCS and SMTP (issues_service) | **UNVERIFIED** | No Google-specific advisory was found. The doctor already reports x509 faults. |

## Snapshots (VSS)

| # | Claim | Verdict | Evidence and what it means |
|---|---|---|---|
| 11 | `Win32_ShadowCopy`: "Minimum supported client: None supported" (engine_vss, issues_engine) | **CONFIRMED** (documentation) | Archived Microsoft page, Requirements table. Whether `Create` actually works on Windows 10/11 is **UNVERIFIED**; it is widely used there, but we have not tested it. Windows 10/11 snapshots are untested (Proof 1). |
| 12 | `vssadmin create shadow` is Server-only (ARCHITECTURE section 5, engine_vss) | **UNVERIFIED** | The current Learn table lists `delete shadows`, `list *` and `resize shadowstorage` as "Client and Server". It does not list `create shadow` or `add shadowstorage` at all. So `vssadmin` can clean up on any edition, but cannot be relied on to create. |
| 13 | Use the go-vss library instead of "our Go WMI code" (engine_vss) | **WRONG** premise | `v2/` has no WMI code today (grep: no `go-ole`, no WMI). Snapshot code is new either way. The lab proved PowerShell CIM and WMI as SYSTEM on Server 2016 [exp B1]. go-vss is untested on Server 2016. Use PowerShell 5.1 (built in on every target), called by full path. |
| 14 | `wmic` is removed from new Windows 11 builds (engine_vss, issues_service) | **UNVERIFIED** (not fetched), irrelevant | The code allow-list (`winsys/parse.go:30`) has no `wmic`. Use `Get-CimInstance` and `Invoke-CimMethod`. |
| 15 | When storage runs short, VSS deletes the oldest snapshots first; a small cap drops our snapshot mid-run (issues_engine) | **CONFIRMED** (mechanism) | Lab: event 36, rclone exit 3, nothing lost [exp B5]. Whether our snapshot can evict the firm's "Previous Versions" copies is **UNVERIFIED** (SC-47). |
| 16 | "Corrupted on transfer: sizes differ" from a VSS snapshot to SMB (issues_engine) | **UNVERIFIED**; likelihood overstated (medium, should be low) | One forum thread on rclone 1.64 with a Samba NAS, no resolution. Lab B2: no mismatch on 3 GB. |
| 17 | VSS does not bypass ACL deny | **CONFIRMED** (lab) | [exp B2]. The skip-and-rerun logic stays. |

## rclone

| # | Claim | Verdict | Evidence and what it means |
|---|---|---|---|
| 18 | `--modify-window 2s` can hide a same-size change made within 2 s (issues_engine) | **CONFIRMED** (mechanism); likelihood overstated (medium, should be low) | rclone docs: the default is 1ns unless a remote overrides it. The product adds 2s (`rclone/argv.go:120`) for "FAT/SMB times" (archived design); both sides here are NTFS. In B4 the lab wrote changes 1-2 s apart, which real staff rarely do. Rerun B4 without the flag before removing it (Proof 13). |
| 19 | `rclone check` compares sizes and hashes; `--download` compares data; symbols `= - + * !` (engine_vss) | **CONFIRMED** | rclone.org check page. Local to GCS share MD5, so dropping `--size-only` makes the cloud check compare contents (inferred; Proof 14). |
| 20 | `--cutoff-mode SOFT` stops starting new transfers (engine_vss) | **CONFIRMED** | rclone docs and [exp A11]. |
| 21 | `--retries` default 3 (engine_vss: "not reached") | **CONFIRMED** | rclone docs. |
| 22 | `--track-renames` re-copies instead of renaming (issues_engine) | **UNVERIFIED**, low | Old forum threads. Lab A2b and A12 saw server-side renames with the product flags. |
| 23 | rclone has no built-in VSS option | **CONFIRMED** (by absence) | Nothing in the docs. The product makes the snapshot itself. |
| 24 | rclone uses huge memory listing millions of objects in one GCS folder (issues_engine) | **UNVERIFIED**, low here | One forum thread. Count files per folder on the client before worrying. |

## NAS

| # | Claim | Verdict | Evidence and what it means |
|---|---|---|---|
| 25 | Error 1312 hits a LocalSystem service that gives explicit NAS credentials; likelihood high (issues_nas) | **UNVERIFIED**; likelihood overstated (should be medium) | The source is a forum thread about an SSH service. The archived 1312 (M6 progress, 2026-11-29) arose in an SSH-session test with a suspected SSH network-logon cause, not in the service. Settle it by Proof 5. P52 chose Local System, and a dedicated account was never tested for snapshots ([exp B1]: only LOCAL SERVICE failed; `AamBackupSvc` was not tested), so the fallback is rclone's own SMB backend, which logs in by itself (Proof 5b). |
| 26 | 1219 if the NAS is mapped under another account | **UNVERIFIED** for us; documented Windows behaviour | Keep the existing cancel-and-retry. |
| 27 | Remote shutdown by a local admin account on a workgroup NAS is refused because UAC filters the token (KB 951016) (issues_nas) | **UNVERIFIED** (KB not fetched); plausible | The right "Force shutdown from a remote system" is documented (default Administrators). Simplest test: a non-admin NAS account granted that right directly, so no filtering applies. |
| 28 | Wake-on-LAN from a full shutdown is unsupported; likelihood high (issues_nas) | **CONFIRMED for Windows 10 and 7 only**; overstated for us | The KB "applies to Windows 10 1809/1903, Windows 7". The cause is Fast Startup, which is not a Server default. For a Windows Server NAS, wake from S5 depends on firmware and the network card (medium). Proof 5. |
| 29 | SMB signing required by default on Windows 11 24H2 and Server 2025 clients (issues_nas) | **UNVERIFIED** (blog not fetched), low | Our NAS is a Windows server, which signs. |

## Time, mail, cloud, secrets

| # | Claim | Verdict | Evidence and what it means |
|---|---|---|---|
| 30 | `w32tm` will not correct more than 15 h on a stand-alone server; it logs an event instead (nas_support) | **CONFIRMED** | Learn W32Time settings: `MaxPos/NegPhaseCorrection` default 54,000 s for stand-alone clients and servers. (172,800 is the value when the Group Policy is enabled.) `w32tm` needs local Administrators, which SYSTEM has. Secure time seeding (`UtilizeSslTimeData` = 1 except Server 2025) may still fix a grossly wrong clock (**UNVERIFIED** for us). Fits P87: resync and alert, never set the clock. |
| 31 | Gmail app passwords are revoked when the account password changes; likelihood high (issues_nas) | **CONFIRMED**; likelihood overstated (medium for a dedicated sender account) | Google page: "we revoke your app passwords when you change your Google Account password." The option may not appear on work accounts. Dashboard and watchdog must show "mail not sending" (SC-41). |
| 32 | GCS soft delete is on by default (7 days) and lifecycle-deleted noncurrent versions become soft-deleted (issues_engine) | **CONFIRMED** | Google soft-delete page: "enabled by default", 7 days; "Deleted noncurrent objects become soft-deleted", billed until retention ends. So old versions cost about 90 + 7 days. A cost point, not a design change. |
| 33 | Organisations created recently may block service-account key creation by default (issues_nas) | **UNVERIFIED** (not fetched) | Matters only for a new install with a new Google organisation. Setup reports it. |
| 34 | DPAPI `LOCAL_MACHINE`: any local user can decrypt; blobs do not move to another machine (nas_support, issues_nas) | **CONFIRMED** | Microsoft CryptProtectData page: with `CRYPTPROTECT_LOCAL_MACHINE` "any user on the computer where the encryption was done can decrypt the data"; "decryption usually can only be done on the computer where the data was encrypted". Code uses that flag (`winsys/dpapi_windows.go`, per research). It lets the SYSTEM watchdog task decrypt the mail password (fixes R2). Server replacement needs the pen-drive copy (P75). |
| 35 | Keep go-mail, modernc sqlite, go-toml, maroto, stdlib web; no swaps (nas_support) | **CONFIRMED** (code: these are the libraries in `go.mod`); licences and activity **UNVERIFIED** | No clear gain from swapping a working library. |
| 36 | `x/sys`, `go-mail`, `go-toml`, `maroto`, `sqlite` are direct imports marked `// indirect` (nas_support) | **CONFIRMED** (code) | `v2/go.mod`. `go mod tidy` fixes it at build time. |
| 37 | healthchecks.io free tier fits the optional heartbeat (service_install) | **CONFIRMED (code)**; pricing **UNVERIFIED** | The ping code exists (`notify/healthcheck.go`). Optional (P100). |

## Weak-source pattern

The research files often rate a risk "H" from one forum thread or a search snippet (items 16, 25, 28, 31). The ratings above replace theirs. Where a file says "verified" without a fetched official page, treat it as unverified.
