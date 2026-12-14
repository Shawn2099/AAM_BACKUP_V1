# AAM Backup - Must-have feature checklist

This is the list we recheck the program against.
Checked on 2026-12-03, branch `ui`, commit `ab3e4ea`.

**Status words**

- **BUILT** - the code is there and `go test ./...` passes. The tests mostly use fake rclone, NAS, cloud and mail, so BUILT does not mean proven on real hardware (see section 4).
- **PARTIAL** - some of it is there.
- **MISSING** - not found in the code.

## 1. What we are building

A Windows program with a web UI that uses rclone to copy a source folder to a NAS and to Google Cloud Storage (GCS). It verifies the copies, sends reports, handles the financial year (FY, April to March), and runs by itself. It calls the user only when a person is really needed.

Not in scope: ransomware protection.

The product is the Go program in `v2/`.

## 2. Requirements and status

### 2.1 Backup

| ID | Requirement | Status | What the program does today |
|---|---|---|---|
| B1 | Copy source to NAS with rclone | BUILT | Default daily 01:00. Wake-on-LAN and shutdown are optional. Replaced or deleted files are kept in `_versions` for 90 days. |
| B2 | Copy source to GCS with rclone | BUILT | Default daily 18:00. Older versions rely on bucket versioning, set by hand in the Cloud Console. |
| B3 | Automatic scheduled runs | BUILT | Schedules are in Settings. Missed runs are recorded and caught up. |
| B4 | Manual run from the UI | BUILT | "Run backup now" per target (admin login). |
| B5 | Retry and recover without the user | BUILT | Network retry, crash and reboot recovery, watchdog restarts the service. |
| B6 | Choose per target: scheduled, manual only, or off | MISSING | Cloud is always on and every enabled target needs a schedule. NAS can be left unconfigured. Stated by the owner on 2026-12-03 (scenarios I01-I16). |

### 2.2 Verification

| ID | Requirement | Status | What the program does today |
|---|---|---|---|
| V1 | Verify after every backup | BUILT, with limits | Cloud: compares **file sizes only**. NAS: compares checksums of **only the files just copied**. Skipped when the run is PARTIAL, BLOCKED or FAILED. |
| V2 | Weekly verification | BUILT | Sunday 06:00. Full compare of source and destination for each target. |
| V3 | Manual verification from the UI | BUILT | "Run safety audit now" per target. This is the weekly full check, not the after-backup check. |

### 2.3 Reports

| ID | Requirement | Status | What the program does today |
|---|---|---|---|
| R1 | Weekly report | BUILT | Mailed Monday 08:00 with CSV and PDF. |
| R2 | Monthly report | BUILT | Mailed on day 1 at 08:00 with CSV and PDF. |
| R3 | View and download reports in the UI | BUILT | Past, finished periods only. |
| R4 | Generate a report by hand | MISSING | No "send report now" button. Not in your list of manual actions; see D5 in section 5. |

### 2.4 Financial year

| ID | Requirement | Status | What the program does today |
|---|---|---|---|
| F1 | Create the next FY folder on 31 December | BUILT | Next FY folder is created and backed up from 31 December (setting `fy.overlap_activate_on`). Needs the parent source folder to exist. |
| F2 | 1 January to 31 March: back up current and next FY | BUILT | Both are backed up, current first. |
| F3 | From 1 April: after a successful backup, retire the old FY | BUILT | The first good run started on or after 1 April retires it, for each target separately, with no mail. A run with locked files is PARTIAL in practice and does not count (tested, `LOCKED_FILES_PROOF.md`). |
| F4 | If the April backup is not complete, keep trying for some days | BUILT | The old FY stays in the nightly backup until 30 April (setting `fy.old_year_deadline`). |
| F5 | Still not successful: ask the user | BUILT | After the deadline: one critical mail, the old FY is **held** (no more automatic backups of it), and the dashboard offers "Try 7 more days" or "Accept and retire". |
| F6 | Keep only the latest FY after retirement | BUILT | Retire means "stop backing it up". Nothing is deleted from NAS or GCS. |
| F7 | Notice late changes in a retired FY | BUILT | One warning, found by the weekly audit. Extra, not in your list. |

### 2.5 Zero friction and alerts

| ID | Requirement | Status | What the program does today |
|---|---|---|---|
| A1 | Everything automatic after setup | BUILT | User actions: allow a large deletion, adopt an unrecognised target, the April decision, fix faults that cannot heal themselves. |
| A2 | Mail only for critical issues | PARTIAL | No mail for routine success. Warnings are still mailed today; they must become dashboard only (D2). |
| A3 | Show critical issues on the dashboard | BUILT | Status page with "Decisions for you", running jobs and the last 30 nights. |
| A4 | Alert when the PC or service is dead | PARTIAL | The watchdog alerts for a stopped or overdue backup, but it runs on the same PC. If the PC is off, only an external ping (`healthcheck_url`) can tell you, and it is **empty by default**. The PRD says it should be on for managed clients. |

### 2.6 Needed for the above to work (not in your list)

| ID | Requirement | Status | Note |
|---|---|---|---|
| S1 | Restore files | BUILT | NAS: copy from Explorer. Cloud: `aam restore` (current versions only). A backup that cannot be restored has no value, so this should be a must-have. |
| S2 | Settings page with passwords and keys | BUILT | Secrets are stored encrypted. |
| S3 | Installer, upgrade, rollback | PARTIAL | Code exists. The installer script has wrong file paths (G1). |
| S4 | Stop mass deletion by mistake | BUILT | Too many deletions: copy only, then ask. Empty source: blocked. These were built partly against ransomware, but they also protect against ordinary mistakes. Recommended: keep. |
| S5 | Whole-drive mode (no FY folders) | BUILT | Extra, not in your list. |

## 3. Gaps found while checking

| # | Gap | Why it matters |
|---|---|---|
| G1 | `v2/installer/aam.iss` looks for `..\dist\aam.exe` (that is `v2\dist`) and `..\v2\third_party\...` (that is `v2\v2\...`). `tools/build.ps1` writes to the root `dist\` and rclone is in `v2\third_party\`. | The installer should fail to compile as written. Found by reading the paths; Inno Setup was not run. |
| G2 | `python-ui/` holds the newer dashboard and settings design, but it is Python and imports `core` and `models` modules that are not in this repo (and Prefect). The Go program serves its own plain pages from `v2/internal/web`. | The refined UI is not part of the product as built. UI work is later (D4). |
| G3 | After-backup check on cloud is size only (V1). | A same-size wrong file is found only by the weekly audit. |
| G4 | `healthcheck_url` is empty by default (A4). | A powered-off server sends nothing. |
| G5 | Spec and code disagree on monthly report time (08:30 vs 08:00) and maintenance time (06:00 vs 05:00) (decision log D-223). | Small, but should be settled. |
| G6 | A locked or denied file leaves the live NAS copy, and the run is PARTIAL rather than "completed except open files" (`LOCKED_FILES_PROOF.md`). | Possible loss of the NAS copy after 90 days; a file open every night blocks every good backup. |

## 4. Not yet proven in real conditions

I found no record that these passed. Sources: `M6_PROGRESS_2026-11-29.md`, `M6_EXIT_REVIEW.md`, `M7.md`, decision log. Work after 29 November may not be written up.

- NAS backup end to end against a real remote NAS (WNet error 1312 on the test server, D-242, unresolved).
- Wake-on-LAN and NAS shutdown on real hardware.
- Installer on a clean machine; upgrade then rollback.
- Code signing.
- Real Gmail delivery of weekly and monthly reports.
- Cloud restore with real rclone and a real bucket.
- The 2-week soak test.
- A real April rollover (only simulated).

## 5. Owner decisions and open questions

**Decided on 2026-12-03**

- D1: old FY copies **stay** on NAS and GCS.
- D2: warnings show on the **dashboard only**, no mail. Not yet changed in the code.
- D4: UI improvements come **later**.
- A manual-only target **still reminds** the user when its copy is old, and before the April deadline.
- Locked files on 1 April: **do not retire**. Retry every night for one month. (Assumed: then ask the user, as for any failed final backup.)
- VSS is **out of scope** for now. The locked-file risk was tested: see `LOCKED_FILES_PROOF.md`.
- Install is by EXE on Windows Server 2016, Windows 10 and 11, and must work whatever the machine setup (scenarios O01-O22).

**Still open** (not answered)

| ID | Question | My recommendation |
|---|---|---|
| D3 | Is 30 April the right last date before asking the user? | Keep 30 April; it can be changed in Settings. |
| D5 | Do you need a "send report now" button? | Only if clients ask for reports between schedules. |
| D6 | Should the cloud after-backup check compare checksums, not only size? | Yes, for the files just copied, if the run time stays acceptable. |
| D7 | Turn on the external "server is dead" ping for every client? | Yes. |

## 6. Acceptance scenarios to recheck

See `REAL_LIFE_SCENARIOS.md`.
