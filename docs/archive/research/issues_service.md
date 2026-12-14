# Known problems: Windows service, installer and platform

Date: 2026-12-03. Scope: Go on Windows Server 2016 and later, Windows service (Local System) and recovery, Task Scheduler watchdog, Inno Setup installer, signing and antivirus, TLS roots, PowerShell/WMI use, sleep and Fast Startup, end of support. Method: code read (`v2/go.mod`, `v2/internal/setup/service.go`, `v2/internal/winsys/*.go`, `v2/internal/setup/upgrade.go`, `v2/installer/aam.iss`, `tools/sign.ps1`) and web search. Search results were not all fetched; where a claim rests on a snippet or a forum post, it is marked **not verified**. No project or personal details were sent to any website; searches used generic terms only.

## Ranked list (top 6 first)

### 1. Service recovery never gives up (code bug against P94)

- **Symptom:** after the third crash the SCM keeps restarting the service every 15 minutes, indefinitely. The product's own "stop after 3 restarts and mail" rule (ARCH section 14, P94) is not what Windows does.
- **Code:** `v2/internal/setup/service.go:23-27` sets three restart actions (1, 5, 15 min). `winsys/service_windows.go:182-185` maps only `restart` to `ServiceRestart`, so a fourth "no action" entry needs a new type.
- **Versions:** all Windows versions with the SCM (Server 2016 to Windows 11). Documented behaviour.
- **Likelihood for us:** certain by the documented rule; likely to matter when a crash loops.
- **Source:** Microsoft `SERVICE_FAILURE_ACTIONS` says: "If N is greater than cActions, the service controller repeats the last action." https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-service_failure_actionsa and MS-SCMR https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-scmr/a5b207c7-114e-48ae-a1c6-ef79c1fe1854
- **How to test:** on the trial box, make the service crash four times in a day (for example, a test build that exits). Run `sc qfailure AamBackup` and check the restart count and timing after the fourth crash. Expected: no restart after the third if the fix is in.
- **Mitigation:** append a fourth `NoAction` entry (`{Type: "none"}`) and map it in `winsys/service_windows.go`. Note that the SCM does not know about the 24 h reset and the product's own give-up; the watchdog is still the place where the mail is sent.

### 2. Inno Setup copies `aam.exe` over the running service binary before the upgrade stops the service

- **Symptom:** upgrade shows "file in use" or fails on `aam.exe`, or leaves a mixed install, because the service runs from `{app}\aam.exe`.
- **Code:** `v2/installer/aam.iss` has no `CloseApplications`, no `restartreplace` flag and no service stop in `[Code]`. Inno copies files in `[Files]`, then runs `install --upgrade` in `[Run]`. `setup/upgrade.go:198-199` stops the service, but only after Inno has already copied the new binary.
- **Versions:** Inno Setup 6.x and 7.x (the project uses 7.1.1 per the research note). Behaviour in current Inno docs is not verified here.
- **Likelihood for us:** medium. This is the normal upgrade path.
- **Source:** Inno Setup list: a service stop is best done in `PrepareToInstall`, because `CloseApplications` (Restart Manager) does not close services in all cases. https://groups.google.com/g/innosetup/c/bB5_F-K2pNE and https://jrsoftware.org/ishelp/topic_setup_closeapplications.htm (section on closing applications; service behaviour **not verified** from the page).
- **How to test:** on a Server 2016 VM with the service running, run the new installer with `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG`. Read the log for "in use" or "Retry" lines and check the final `aam.exe` version and service state.
- **Mitigation:** stop the service in `PrepareToInstall` with `net stop` and wait for STOPPED, then start it in `CurStepChanged(ssPostInstall)` or leave it to `install --upgrade`. Keep `setup/upgrade.go`.

### 3. Antivirus and SmartScreen flag unsigned Go and rclone binaries

- **Symptom:** Defender reports `Trojan:Win32/Wacatac` (or similar) on Go-built executables, quarantines `aam.exe` or `rclone.exe`, or SmartScreen shows "Windows protected your PC" for the installer downloaded by staff. Unsigned files start with zero reputation.
- **Code:** `tools/sign.ps1` signs with SHA-256 and a timestamp, and refuses to re-sign `rclone.exe` (it keeps the upstream hash). Whether the shipped build is signed with a real certificate is **not verified**.
- **Versions:** Go-built binaries on Windows 10 and 11, and Server 2016 Defender; rclone reports for v1.66 to v1.68 and an older CryptInject signature (user reports).
- **Likelihood for us:** high for an unsigned installer; the client's staff download it from the mail.
- **Sources:** Go false positives (forum, not authoritative) https://forum.golangbridge.org/t/trojan-script-wacatac-b-ml-alert-on-windows-for-any-golang-build/35777 and https://forum.golangbridge.org/t/my-compiled-exe-file-is-declared-as-a-virus/34038 ; rclone https://forum.rclone.org/t/rclone-1-5-6-windows-finds-trojan-win32-cryptinject-msr/26172 and https://forum.rclone.org/t/windows-defender-false-positive/48560 ; SmartScreen and unsigned apps https://learn.microsoft.com/windows/apps/package-and-deploy/smartscreen-reputation
- **How to test:** submit the built `aam-setup-*.exe`, `aam.exe` and `rclone.exe` to a Defender scan on a clean Server 2016 and Windows 11 VM. Check the SHA-256 of `rclone.exe` against the upstream release. Download the installer through a browser and note the SmartScreen result.
- **Mitigation:** Authenticode-sign `aam.exe` and the installer (the script exists; needs a certificate; Azure Artifact Signing eligibility is in the research note). Keep the rclone hash check. Report false positives to Microsoft. Document the staff exception steps in the handover.

### 4. Windows Server 2016 leaves extended support in January 2027

- **Symptom:** after the end date, no more security updates unless ESU is bought. Affects TLS roots, Defender updates and the whole host, and so the promise in P64 ("any supported server").
- **Versions:** Windows Server 2016.
- **Likelihood for us:** certain. Dates conflict between sources: 12 Jan 2027 (Microsoft blog) and 13 Jan 2027 (Message Center MC1551896). **Not verified** against the Lifecycle page, which did not render in search.
- **Sources:** https://learn.microsoft.com/lifecycle/products/windows-server-2016 ; https://mc.merill.net/message/MC1551896 ; https://www.bleepingcomputer.com/news/microsoft/microsoft-windows-server-2016-reaches-end-of-support-in-60-days/
- **How to test:** check the client box's OS build and `Get-ComputerInfo` edition; confirm the date on the Lifecycle page before the owner decides.
- **Mitigation:** not a code fix. Tell the owner: plan an OS upgrade or ESU. Keep the app's Server 2016 support statement tied to the date.

### 5. TLS root trust on an unpatched Server 2016 (GCS and SMTP)

- **Symptom:** rclone (GCS) or SMTP fails with `x509: certificate signed by unknown authority`, which `transport.go:45` classifies as a TLS fault. Cause is an out-of-date Windows root store, because Go on Windows uses the Windows certificate store for chain checks (**not verified** from a Go doc in this session).
- **Code:** rclone rule `AAM-CLD-02` (`rclone/transport.go:45`); SMTP uses system roots (`mail/mail.go:25`).
- **Versions:** Server 2016 without recent root updates; offline servers. Microsoft notes a root-store size issue (KB 2801679) that can break TLS when the trusted list is over its limit.
- **Likelihood for us:** medium. The server is an offline-capable file share; the NAS is separate.
- **Sources:** https://support.microsoft.com/kb/293781 (required trusted roots) ; https://support.microsoft.com/kb/2801679 ; https://learn.microsoft.com/en-us/windows-server/identity/ad-cs/configure-trusted-roots-disallowed-certificates . No 2026 Server 2016-specific advisory about Google roots was found (**not verified**).
- **How to test:** on the client-like Server 2016 VM, run `aam mailtest` and a GCS list with rclone; check certificate chains with `certutil -verifyCTL` (**not verified** on 2016) and Event ID 36885 in the System log.
- **Mitigation:** make sure Windows Update root sync works (or import `authrootstl.cab` on isolated servers, per Microsoft guidance). Keep the doctor check that surfaces `x509` faults.

### 6. Task Scheduler watchdog may not fire after Fast Startup or with At Startup triggers

- **Symptom:** tasks with an At Startup trigger do not run after a shutdown when Fast Startup is on (user reports; the Windows 11 / client case). Server 2016 does not enable Fast Startup by default, so the risk is mainly on the Windows 10/11 test machines.
- **Code:** `winsys/task.go` uses `BootTrigger` plus a time trigger, `S-1-5-18`, `StartWhenAvailable=true`, `DisallowStartIfOnBatteries=false`, no `WakeToRun`. Sleep and wake are not handled for the watchdog task.
- **Versions:** Windows 10 and 11 (Fast Startup); Server 2016 not verified.
- **Likelihood for us:** low to medium; the watchdog also has a 10-minute time trigger so it would catch up.
- **Sources:** https://www.askwoody.com/forums/topic/fast-start-and-task-scheduler-for-tasks-set-to-run-at-system-startup ; https://learn.microsoft.com/en-us/answers/a/1908464 (wake settings and "run as soon as possible after a missed start") ; https://www.dell.com/support/kbdoc/en-ca/000200860/windows-scheduled-tasks-do-not-start-automatically-no-errors
- **How to test:** on Windows 11 with Fast Startup on, shut down (not restart), power on, and check the watchdog `LastRunTime` after 10 minutes. Repeat with Fast Startup off.
- **Mitigation:** keep the time trigger as the main driver; add `WakeToRun` only if a sleep scenario is confirmed. Do not rely on At Startup alone.

## Also checked, lower likelihood

- **Go on Server 2016:** Go 1.21 raised the floor to Windows 10 and Server 2016 (Go Wiki). Go 1.26 and 1.27 release notes did not show a new Windows cut-off in search (**not verified** against the release notes themselves). Tracking issue: https://golang.org/issue/52188. Sources: https://go.dev/wiki/MinimumRequirements . Test: run the built `aam.exe` on a real Server 2016 VM before each release.
- **WMIC removal:** Microsoft removed the WMIC tool from Windows 11 24H2/25H2 in 2026 (WMI itself is unaffected). The code does not call `wmic` (`winsys/parse.go` allows `icacls, netsh, schtasks, shutdown, eventcreate`). Risk is low. Source: https://support.microsoft.com/help/5067470 . Keep to CIM/`Get-CimInstance` if PowerShell is used for `Win32_ShadowCopy` (ARCH section 5).
- **Automatic reboots after updates:** user reports of Server 2016 reboots and delayed-start services that do not stay up (not verified). Rackspace notes "Limit restart delays" can cause restarts outside active hours. Source: https://docs.rackspace.com/docs/windows-server-2016-scheduled-reboot-for-updates-skipped-for-7-days . Test: reboot the VM through Windows Update and check the service state and event IDs 7022, 7009, 7031.
- **Server sleep:** no evidence found that Server 2016 sleeps by default; not verified.

## Not checked

- Actual Authenticode status of the shipped binaries and the certificate choice.
- The Inno Setup service behaviour in the current docs (fetched only via list posts).
- Any Server 2016 trial result for items 1, 2 and 5.
