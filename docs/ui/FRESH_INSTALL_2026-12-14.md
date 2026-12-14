# Fresh click-through install of AAM Backup 2.1.1 on the trial box (14 Dec 2026)

Result: **FAILED at Install (step 6). Steps 7 and 8 were not run.** The box has no AAM service right now.
Installer: `AAMBackupSetup-2.1.1.exe`, SHA256 `55545CDE...650AF2` (checked), commit 42e8c63e.
Evidence on the box: `C:\aam_trial_evidence\fresh_install_20261214_1055\` (`pre\`, `old_install\`, `old_programdata_moved\`, `run\`, `failed_2.1.1\`).
Tools: `tools/trial/fresh_install/` (driver.ps1 with Win32 messages, launch_task.ps1 for session 1, fi_lib.ps1, step scripts).
Screenshots: `docs/ui/installer/fresh_install_2026-12-14/` (PrintWindow of the setup window; see note at the end).

## Steps

| # | Step | Result |
|---|---|---|
| 1 | Pre-check (`aam status`, `version`, `doctor`), no run active | PASS (rc4; doctor: no FAIL, 2 WARN: night window, DHCP) |
| 2 | Stop service, copy ProgramData\AAM (2048 files) and Program Files\AAM Backup (10 files) | PASS, counts and bytes equal |
| 3 | Uninstall with `unins000.exe` (silent) | PARTIAL: service gone, no watchdog task, nothing on 8443, but the program folder still held 5 files (`aam.exe.prev`, `aam.exe.new-discard`, `rclone.exe.prev`, `rclone.exe.new-discard`, `aam.exe.prev.rc2upg-...`). The new setup then asked "folder already exists" (shot 04) |
| 4 | Move ProgramData\AAM aside | PASS |
| 5 | Values from the old config | PASS (used as listed in the task; mail smtp.gmail.com 587, user and sender client.test.innovizta@gmail.com) |
| 6 | Click through all pages | Pages PASS, tests PASS, **Install FAIL** |
| 7 | Post-checks, scheduled runs | NOT RUN |
| 8 | Times back to 21:45 / 21:46 | NOT RUN (config on the box now has 11:15 / 11:16) |
| 9 | Evidence, sheet, commit | this file |

## Test buttons (real texts)

- Test Cloud: `Passed. The key file is good. AAM Backup found the bucket. AAM Backup wrote and deleted a test file.`
- Send Test Email: `Passed. SENT to 2 email addresses.` (the driver was started three times before the last, complete run, so more test mails than one went out)
- Test NAS: `Passed. Login accepted. Test file written and removed.`
- Test Wake-Up and Test Shutdown: not pressed. Checks Before Install: all 8 rows Passed.
- Dialogs: "folder already exists" (answered Yes); "cloud backup time 11:15 is outside the night window (23:00 to 06:00)" (Yes); the same for the NAS time 11:16 (Yes). Backup times were typed at 11:06 as now+8 and now+9 minutes, rounded up.

## The failure

Install Report: `aam.exe install ended with exit code 1`; step `acl_source_parent: failed (icacls exit 1: )`. After that: no service, no `aam.db`, no dashboard, `aam status` says "aam.db missing". Files, config.toml, secrets.dpapi and the report were written. No answers file was left behind.

Cause (mechanism checked):
- `setup.ApplyParentACL` runs `icacls E:\ /grant *S-1-5-18:(AD)` because the source `E:\v2trial_source` sits directly under a drive root (`v2/internal/setup/acl.go`). `winsys.ApplyACL` runs it with a 30 second limit.
- On this box E: holds the aam_lab, aam_scale and aam_sim trees. The same command, run by hand afterwards, took about 5 minutes 30 seconds (11:08:24 to about 11:13:50), although E:\ already had `SYSTEM:(AD)` (the listing before the grant shows it). So the grant is not a cheap no-op: Windows walks the tree.
- The 30 second kill is reported as `icacls exit 1:` with no text (kill exit code), so the report does not say "timeout".
- rc4 has the same call (`git show ac37e6c7:v2/internal/setup/install.go`, line 280). It probably passed on 2026-12-04 because E: was smaller then (not checked).
- Impact: any client whose source folder is directly under a large drive root can fail the install. Release blocker candidate.
- Diagnostic change I made: I ran that same icacls grant on E:\ by hand (to time it). It changed nothing in the ACL (SYSTEM:(AD) was there already). I did not retry the install, because it would hit the same 30 second limit.

## Other findings

1. Welcome page shows a literal `%2`: "This setup installs AAM Backup %2 on this main server." (`WelcomeLabel2` in aam.iss line 70 should use `[name/ver]`). Shot 01.
2. The Install Report says "AAM Backup is installed with these settings ... Fix the cause on the dashboard" although no service and no dashboard exist. Misleading. "What To Do Next" gives `https://INNOVIZTA-SERVE:8443/` (name cut to 15 characters).
3. The report says "The NAS accepts the identity of AAM Backup. nas.username stays empty." and prints a Wake-on-LAN MAC and broadcast; config.toml has the typed NAS user and wake-up off. Wording needs a look.
4. NAS page: the tick box "Shut The NAS Down After Its Backup" is cut off at the bottom by the test buttons (shot 19).
5. The uninstaller leaves `.prev` / `.new-discard` files (step 3), which gives the "folder already exists" question on the next install.

## State left on the box

rc4 is uninstalled; 2.1.1 is half installed (files in `C:\Program Files\AAM Backup`, no service). `C:\ProgramData\AAM` holds the failed-install data (copy in `failed_2.1.1\`); the old rc4 data is in `old_install\` and `old_programdata_moved\`. A new Admin password exists only as `C:\v2trial_stage\fresh_secrets\admin_password.dpapi` (never used by a running dashboard). Tonight's runs (21:45) will not happen until a service is installed. C:\AAMBackup was not touched.

## Note on screenshots

The console screen of the box does not repaint (the taskbar clock in a full-screen CopyFromScreen still shows 12-12-2026 21:08 and the setup window is not in it). So each picture is made with PrintWindow of the setup window or dialog, in session 1. Password fields are masked in all images (checked: shots 11, 13, 19). The Finish page picture is 25; Install Report is 24.

## Fixes

Fixed on branch 2.1.1-fixes. The source-parent ACL timeout (the install failure itself) is fixed by someone else in `winsys/acl.go` and `setup/acl.go`; it is not part of this list.

1. Welcome page `%2`: `WelcomeLabel2` in `v2/installer/aam.iss` now uses `[name/ver]`. No other `[Messages]` entry has an unfilled `%n` (the only others are `%n` line breaks).
2. Install Report and Finish page: when `aam.exe install` fails and no Windows service exists, the head line says "AAM Backup is NOT installed", names the step that failed (first report line with "failed"), and says what to do. "What To Do Next" no longer gives a dashboard address or "Run Backup Now" in that case. The Finish page heading becomes "AAM Backup Is Not Installed" and the text names the step.
3. Dashboard address: the installer report uses the full DNS host name (Tcpip Hostname plus primary DNS suffix from the registry). The program uses `winsys.DNSHostName()` (`GetComputerNameEx`, FQDN) in `notify.DashboardURL`, so mails and reports no longer use the 15 character NetBIOS name. Tests: `TestPickDNSName` (winsys) and `TestDashboardURLUsesDNSHostName` (notify).
4. NAS lines in the install report: when the answers hold a NAS user, the report no longer says "nas.username stays empty". A MAC found by setup now reads "Setup found this NAS MAC address: X (broadcast address Y). This is only information. Setup did not turn on wake-up. To use wake-up, type it in Settings." (`setup/probes.go`).
5. NAS page: the "Shut The NAS Down After Its Backup" box now has a fixed height (`ScaleY(24)`) and the test buttons start 14 scaled pixels below it.
6. Uninstall: `[UninstallDelete]` removes `*.prev`, `*.prev.*`, `*.new-discard`, `*.new`, `*.old` and the `tools` folder in the program folder, then the folder if empty. It does not touch ProgramData (the uninstall still runs `aam uninstall --keep-data`).


---

# Run 2 (new installer 53ac7b74, same day)

Result: **PASS.** The service runs with the 21:45 (cloud) and 21:46 (NAS) schedule. Installer SHA256 `69F378F8...C35B70` (checked). Pictures: `docs/ui/installer/fresh_install_2026-12-14/run2/` (setup pages 01 to 24, `dash_*` for the dashboard). Evidence on the box: `...\fresh_install_20261214_1055\run2\` (driver.log, results.json, install_report.txt, post\, dash\); `clean_failed_attempt.txt`; `failed_2.1.1_programdata\`.

| Step | Result |
|---|---|
| Clean the failed attempt | PASS. The registered uninstaller ran (exit 0); `C:\ProgramData\AAM` of the failed attempt moved to `failed_2.1.1_programdata\`; no service, task or rule of the failed attempt existed. Leftovers in Program Files\AAM Backup (5 files `aam.exe.prev`, `aam.exe.new-discard`, `aam.exe.prev.rc2upg-...`, `rclone.exe.prev`, `rclone.exe.new-discard`) are from the old rc upgrades, not from the failed attempt; the old (rc4-era) uninstaller did not remove them. I deleted the folder by hand (copies are in `old_install\`). The new uninstaller was not run, so "no .prev files after uninstall" is not tested here. |
| Pages 1 to 20 | PASS, each with a picture. No "folder exists" question this time. |
| Test Cloud | `Passed. The key file is good. AAM Backup found the bucket. AAM Backup wrote and deleted a test file.` |
| Send Test Email | `Passed. SENT to 2 email addresses.` |
| Test NAS | `Passed. Login accepted. Test file written and removed.` |
| Backup times | typed at 11:39: cloud 11:48, NAS 11:49 (now+8 and +9, rounded up). Two "outside the night window" questions (pictures 17 and 19), answered Yes. |
| Checks Before Install | all 8 rows Passed |
| Install, report, finish | PASS. The report ends with `Done.`; Finish page has "Open The Dashboard" ticked (picture 24). Install took 7 seconds. |
| Post-checks | `aam version` is 2.1.1, commit 53ac7b74; service Running, LocalSystem, Auto (delayed); task `\AAM\Watchdog` Ready; port 8443 listening and the dashboard answers (pages and pictures through a headless browser); `aam doctor`: 0 FAIL, 3 WARN (night window vs the trial times, watchdog never run at first look, DHCP address), no FAIL |
| Scheduled runs | both SUCCESS, no "Use This Destination" decision was needed, no adopt block (see below) |
| Times back | PASS. Set in the real Settings form as Admin (picture `dash_settings_after_save`). `aam status`: next backup cloud 2026-12-14 21:45, NAS 2026-12-14 21:46 |

Run rows (Backup History, run pages `dash_run_1.png`, `dash_run_2.png`):
- Cloud, FY26-27, 14 Dec 11:48, SUCCESS (scheduled), 108 files copied (38.6 MB), 11 deleted, "Daily check: all files are the same."
- NAS, FY26-27, 14 Dec 11:49, SUCCESS (scheduled), 106 files copied (38.3 MB), 11 deleted, "Daily check: all files are the same."
The source tree changed since the old backups (churn task), so some files were copied and 11 removed; the run adopted the existing data (no decision card, no first full upload message).

Visible fixes: Welcome page now says "AAM Backup version 2.1.1" (picture 01); the NAS tick box is fully visible (picture 18); the report URL is `https://innovizta-server:8443/`; the NAS lines read "Setup wrote the NAS user that you typed to config.toml anyway" and the MAC line says it is information only; config.toml has the typed NAS user and wake-up off.

New observations:
- The installer's cleanup removed other services on the box: `AamBackupAgent`, `AamChaosAgent`, `AamChaosServer`, `AamPrefectServer`, `AamWatchdog` (kept `AamF4Rig`, it is not AAM Backup) and the task `\AAM Seed Test Files`. These were old lab leftovers, but a client box could hold something similar. Check that the cleanup is meant to match only AAM Backup names.
- Settings shows a note that the cloud (7 h) and NAS (3 h) schedules 21:45 and 21:46 can run at the same time.
- .NET (PowerShell 5.1) on Server 2016 cannot complete a TLS handshake with the dashboard ("unexpected error on a send"); a browser can. Possibly a cipher mismatch; not looked into.
- The dashboard's content security policy blocks `fetch()` from its own pages (so tools must submit forms).
- The tools: the dashboard is driven with headless Brave over DevTools (`dash_lib.ps1`, `dash_shot.ps1`, `dash_runs.ps1`, `dash_set_times.ps1`).
