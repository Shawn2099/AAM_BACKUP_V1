# AAM Backup installer, 2.1.1 final (14 Dec 2026)

Script: `v2/installer/aam.iss` (Inno Setup 6). Build: `.\tools\build.ps1 -Version 2.1.1-rc5 -Installer`.
Output: `dist\AAMBackupSetup-2.1.1-rc5.exe`. Screenshots of every page: `docs/ui/installer/`.
Decisions: P110, P245, P248, P251, P259, P274, P277, P280 to P282, P291, P292.

## 1. Dependencies (what the product needs at run time)

All of it is in the one setup file or is part of Windows. Setup does not download anything. Python is not needed.

| Need | Where it comes from |
|---|---|
| `aam.exe` | Packed in setup. Go program, `CGO_ENABLED=0`, static: no Visual C++ runtime, no .NET. SQLite is `modernc.org/sqlite` (pure Go). |
| `rclone.exe` v1.76.1 | Packed in setup (pinned file). Static Go program. Its SMB and Google Cloud Storage code is inside it. |
| `THIRD_PARTY_LICENSES.txt` | Packed in setup. |
| `nas_prepare_windows.ps1` | Packed in setup (new, P292), installed in `{app}\tools`. Only for a Windows PC that is the NAS. |
| Dashboard TLS certificate | The program makes its own (Go `crypto/x509`, `internal/web/tls.go`). Nothing to install. |
| Windows service, DPAPI, Event Log | Windows API calls from Go (`golang.org/x/sys/windows`). |
| VSS shadow copy | `Win32_ShadowCopy` through `powershell.exe` 5.1 (`snapshot_vss.go`) and `vssadmin.exe`. Both are part of Windows 10 and Server 2016. |
| Task Scheduler | `schtasks.exe` (Windows). |
| Firewall rule | `netsh.exe` (Windows). |
| ACLs | `icacls.exe` (Windows). |
| NAS shutdown | `shutdown.exe` (Windows). |
| Clock check, Event Log read, event write | `w32tm.exe`, `wevtutil.exe`, `eventcreate.exe` (Windows). |
| SMB to the NAS | rclone's own SMB client; the check uses a TCP connection to port 445 from Go. Wake-on-LAN is a UDP packet from Go. |

Allow-list of Windows tools the program starts: `icacls, netsh, schtasks, shutdown, eventcreate, vssadmin, powershell, w32tm, wevtutil`
(`internal/winsys/parse.go`). Every one is in `System32` on Windows 10, 11 and Server 2016, and is started by full path.
Not needed: Python, VC++ redistributable, .NET, PowerShell 7, WMI tools, any download.

Windows version: `MinVersion=10.0.14393` (Windows 10 1607 and Windows Server 2016, the oldest systems Go 1.27 supports), x64 only
(`ArchitecturesAllowed=x64compatible`). Before this change `MinVersion` was the Inno default (Windows 7), so setup started on a system
where the program cannot run. Setup needs administrator rights (`PrivilegesRequired=admin`). The "Checks Before Install" page also checks
the Windows version.

## 2. Install folder

`DisableDirPage=auto` with `UsePreviousAppDir=yes`. First install: the Install Folder page shows (default
`C:\Program Files\AAM Backup`, a folder on a local drive; a network path is refused). A later run of the setup finds the earlier install
(same AppId) and does not ask again. Upgrade: the page is always skipped and the folder is the one the service runs from
(`ServiceImageFile`, even when the earlier install was not made by Inno). Reinstall on kept data: skipped, default folder. Settings and
history are always in `%ProgramData%\AAM`, not in the install folder.

## 3. Pages (first install, in order)

Titles and captions are Title Case. Every field check is on Next. Every answer can be changed later in Settings.

| # | Page | Fields and checks |
|---|---|---|
| 1 | Welcome To AAM Backup Setup | text only |
| 2 | Before You Start | list of what to have ready (`before_you_start.txt`) |
| 3 | Install Folder | folder (local drive only) |
| 4 | Firm And Cloud | Firm Name (1 to 80), Cloud Bucket Name (GCS rules), Folder In The Bucket (optional) |
| 5 | Source Folder | folder chooser; must exist |
| 6 | Source Layout | year folders only, or the whole folder or drive |
| 7 | Cloud Key | key file (JSON, read and checked). Buttons: **Test Cloud**, **Skip This Test** |
| 8 | Internet | proxy (optional, `http://host:port`) |
| 9 | Email Server | Gmail, Microsoft 365 or other; server name; port (587 or 465; other ports ask once) |
| 10 | Email Account | account, app password (Gmail: 16 letters, asks once if not), sender (optional) |
| 11 | Email Recipients | alerts (one or more), reports (optional). Buttons: **Send Test Email**, **Skip This Test** |
| 12 | Dashboard Logins | **Admin Name** (default Admin; 1 to 40 characters; letters, digits, space . - _ '), Admin Password and again (10 characters at least, 1024 at most, no control character, not equal to the name) |
| 13 | Dashboard User (Optional) | User Password and again (same rules; not the Admin password). Empty = no User login now. The User login name is "User". |
| 14 | Dashboard Port | 1024 to 65535, default 8443 (the port is also tested on the check page) |
| 15 | Backup Times (P291) | Cloud Backup Starts At (HH:MM, default 23:00), Cloud Time Limit (1 to 23 hours, default 7), NAS Backup Starts At (23:00), NAS Time Limit (3) |
| 16 | Night Window And Reports (P291) | Night Window Starts (18:00 to 23:30, steps of 30 minutes, default 23:00), Ends (03:00 to 07:00, steps of 30 minutes, default 06:00), Send The Weekly Report, Send The Monthly Report (both on). A backup time outside the window asks once. |
| 17 | NAS (Optional) | NAS Path (UNC, not this server), NAS User, NAS Password, Shut The NAS Down After Its Backup. Buttons: **Test NAS**, **Skip This Test**, **How To Prepare The NAS** (P292) |
| 18 | NAS Wake-Up (Optional) | MAC address, broadcast address (both or neither; skipped when there is no NAS). Buttons: **Test Wake-Up** (sends the packet, then waits up to 3 minutes for port 445), **Test Shutdown** (needs two ticks and a Yes: it really shuts the NAS down), **Skip This Test** |
| 19 | Checks Before Install | `aam check --only preinstall`: Administrator Rights, Windows Version, Free Disk Space, Dashboard Port, Source Folder, Clock, Long Paths, Volume Shadow Copy. **Check Again**. A Failed row blocks Next; a Warning does not. |
| 20 | Ready To Install | memo of every answer. Passwords show as "set (hidden)". Backup times and the result of each test are listed. |
| 21 | (install) then Install Report | the report, saved as `%ProgramData%\AAM\install-report-<time>.txt` (sections: Checks Before Install, Backup Times, Install, What To Do Next) |
| 22 | Finish | "AAM Backup Setup Is Complete" and the tick **Open The Dashboard** (opens `https://localhost:<port>/`; the browser warns about the own certificate: choose Advanced, then continue) |

Upgrade: Welcome, Checks Before Install (`--upgrade`), Ready To Install (says that the settings, history and dashboard logins are kept and the
port stays as set), Install Report, Finish. No question pages; the kept config.toml, the logins and the Backup Times are never touched.
Reinstall on kept data: Welcome, "Earlier Settings Found", Checks Before Install, Ready To Install, Report, Finish.
Silent: `/VERYSILENT /ANSWERS=<file>` is unchanged (no pages).

Test buttons: every test says "Passed", "Warning", "Failed" or "Not Tested" in plain words with a "what to do" line. **Next is never blocked by a
test.** After a Failed test, Next asks once ("Do you want to continue?", default No); the report then says "Failed, continued". A skipped
test says "Not Tested (skipped)". If a value is edited after its test, the result turns to "values changed" and the report says Not Tested.
Real `aam check` texts seen on the dev PC (harmless values):

- mail, no answer: `No answer from 127.0.0.1 on port 2525.` / `A firewall or the internet provider can block it. Try port 587 or port 465.`
- NAS not found: Warning `AAM Backup did not find the NAS 192.0.2.55. The NAS can be asleep.` with the Wake-on-LAN hint
- cloud, bad key file: `This is not a Google service account key file (JSON).` / `Download the key again from the Google Cloud console.`
- wake-up sent: `Wake-up message sent to ...`; then the wait; NAS port 445 closed: `The NAS does not answer on port 445`
- not administrator: `Setup does not run with administrator rights` / `Close the setup. Start it again with Run as administrator.`

## 4. What can be changed later (dashboard Settings)

Everything in the pages above: firm name, source folder, cloud bucket, folder and key, proxy, email server, account, password, recipients,
NAS (path, user, password, shutdown, wake-up), backup times, time limits, night window, weekly and monthly report switches, the dashboard port
(restart needed), the Admin password and the Users (Users page; more Users can be made there). Not changeable in the dashboard: the install
folder (run the setup again) and the source mode (fixed fact). The report day and time are fixed (Monday morning) and are not settings.

## 5. Changes made in this round

- `MinVersion=10.0.14393`; `DisableWelcomePage=no`; `InfoBeforeFile` (Before You Start); `[Messages]` in STE style and Title Case; `SetupLogging=yes`.
- Page order: Welcome, Before You Start, Install Folder, then the questions (before, the question pages came before the folder page).
- Upgrade keeps the service's folder (the dir page is skipped, and `DirEdit` is set from the service path).
- Words: page titles, field labels, buttons, check rows and report headings in Title Case; "Passed / Warning / Failed / Not Tested" instead of
  PASS / FAIL / NOT TESTED; "Test Email" (was "Mail trial"); dashboard names ("Run Backup Now", "Check Now", "Send Test Email", "Check The Connections").
- Dashboard Logins: Admin Name added (answers key `admin_name`, P281); the User login moved to its own page; labels "Admin" and "User".
- Ready To Install memo (`UpdateReadyMemo`), finish page with "Open The Dashboard" (`[Run]`, only when the install worked).
- Next after a Failed test asks once.
- Backup Times and Night Window And Reports pages (P291). Go: answers keys `weekly_report`, `monthly_report` in `setup/answers.go`
  (the other keys existed); test `TestP291_DefaultTimesChangeNothing` and a row in `TestI1_ApplyTable`; `installer_keys_test.go` follows the new strings.
- NAS help button and `nas_prepare_windows.ps1` (P292); the script is packed in `{app}\tools`.
- `docs/WIZARD_REHEARSAL.md` report strings follow the new words.

## 6. Screenshots and how they were made

`docs/ui/installer/01_welcome.png` to `24_ready_to_install.png` and `20_nas_help_message.png`. They come from a compile of the same script with only
three lines changed for the shot (`PrivilegesRequired=lowest`, another output name, and Next not blocked by the check page), driven by
a Python script that sets the edit boxes and presses the buttons through Win32 messages, then Cancel on the Ready page. Nothing was installed:
the install step was never reached. The shot build was not run as administrator (UAC cannot be pressed from the script), so
the answers folder cannot be locked with `icacls` and the test buttons and the check page show their "did not run" states
(for example "The test did not start ... You can skip it"). The real result texts of the tests are in section 3 above (from `aam check`).
The Finish page and the Install Report page are not in the pictures (they come after the install step).

## 7. Open points

- A real run as administrator on a clean machine (the planned fresh wizard rehearsal, `docs/WIZARD_REHEARSAL.md`) still has to confirm the
  check page, each test button with real values, the Finish page and "Open The Dashboard". Not done here: no install on the dev PC or the trial box.
- The check "Volume Shadow Copy" says "missing" when the program has no rights to query the service (seen as a normal user). Under setup (administrator) this does not happen.
- The disk check looks at `C:` and not at the chosen install folder or source drive.
- The Welcome text says "installs" also for an upgrade.
- Images (banner, side picture) are the Inno defaults; no branded images.
- The Admin name check accepts any non-ASCII character; `aam.exe` checks letters and marks again at install.

## Review fixes (combined review 2026-12-14, NO-GO then fixed)

- `nas_prepare_windows.ps1` no longer enables the built-in "File and Printer Sharing" group (several of its rules cover Private and Public in one rule, so port 445 stayed open on Public networks, and the old disable step also turned off Domain rules). It now adds its own rule "AAM Backup NAS SMB-In (Private)": TCP 445 in, Private profile only, and changes no built-in rule.
- The Dashboard Port page had the port box twice (only the first was read). The second box is removed.
- The NAS backup time is now also checked against the night window on the NAS page (the NAS page comes after the window page, so the old check almost never ran).
