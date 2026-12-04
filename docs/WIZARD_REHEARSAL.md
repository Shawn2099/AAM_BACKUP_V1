# Wizard rehearsal (after the pilot, on the formatted trial server; P250, P251)

The client install on Mon 2026-12-07 uses the setup wizard, `AAMBackupSetup-<version>.exe`. The fresh-install pages have run on no machine yet (the silent install with an answers file has). **P251: the fresh wizard install is rehearsed only after everything is tested and final, on the trial server after the owner formats it. It is not a pilot gate.** Before the pilot, the Sunday trial-box upgrade runs through the same exe (the wizard's upgrade path, no pages). The source folder is chosen on the "Source folder" page and can be changed later in dashboard Settings (a missing folder is refused with HTTP 422; refused while a backup runs; applies to the next run without a restart). This page says what the wizard does, what to enter, where to rehearse it and what must pass. No client names, hosts, addresses or user names are written here; the values below are placeholders.

## 1. Facts read from the code

Source: `v2/installer/aam.iss` (Inno Setup 6), `v2/internal/cli/cmd_install.go`, `v2/internal/setup/`, `RUNBOOK.md` section 6.

- **It runs as administrator, in an interactive session** (remote desktop is fine; over ssh only the silent install works). It is a normal Windows setup exe built by `tools\build.ps1 -Installer -Version <v>`.
- **First install versus upgrade is decided by one file:** `%ProgramData%\AAM\config.toml`. Absent: first install, the wizard pages show. Present: upgrade, **no pages**; the new files go to a staging folder and the installed `aam.exe` runs `install --upgrade --quiet --new-bin <staging>`. So **the wizard can upgrade** (that is how the Sunday trial-box upgrade runs, `experiments/NIGHT7_UPGRADE_README.md`), and it keeps all settings. It refuses `/ANSWERS` on an installed machine and leaves the file alone.
- **A fresh wizard install on the trial box is therefore impossible** while the real install is there: setup would upgrade it and show no pages. It becomes possible after the owner formats the trial server (P251); that is when this rehearsal runs.
- **Pages, in order:** Firm and cloud; Source folder; Source layout; Cloud key; Mail account; Mail recipients; Dashboard logins; NAS (optional); NAS wake-up (optional, shown only when a NAS path was typed); then the install; the last page shows the install report (`%ProgramData%\AAM\install-report-<time>.txt`).
- **What each page checks before Next:** firm name and bucket not empty; source folder exists; key file exists; mail account and app password not empty; at least one alert address; admin password at least 10 characters, typed twice, equal; viewer password (optional) at least 10, equal twice, different from admin; NAS path starts with `\\` if given; a NAS password needs a NAS user; NAS user, password or shutdown box without a NAS path is refused; wake MAC and broadcast both or neither.
- **After the last page:** the wizard writes `answers.json` into a folder under its own temp folder that only Administrators and SYSTEM can open, runs `aam.exe install --answers <file> --quiet --report <file>`, and deletes the folder (aam.exe also zeroes and deletes the file). The answers are not in the setup log. A failed check in `aam install` does not stop the install (P197): read the warnings in the report.
- **What the wizard cannot set** (the program's defaults apply, P193; change them afterwards on the dashboard Settings page or with an answers file through `aam install --answers`):
  - schedules and run hours (default `daily 23:00`; cloud for 7 h, NAS for 3 h); weekly check days;
  - the mail server and port (default `smtp.gmail.com`, 587, so a Gmail account with an app password is assumed);
  - the dashboard address and public URL (default listens on port 8443, self-signed certificate);
  - the NAS keep period for `_versions`, the health-check URL, the install folder (the setup uses `Program Files\AAM Backup`; no folder page);
  - there is no FY-versus-year-name option: **FY mode** is the layout choice "Year folders only", which is the default.
- **What it can set that the silent file can too:** firm, source path and mode (`fy` or `whole_drive`), bucket and prefix, key file, mail account, sender, alert and report lists, admin and viewer passwords, NAS path, user, password, wake MAC and broadcast, shutdown after backup.
- **The key file** must be on the machine at install time (for example `C:\aam_stage\gcs-key.json`); the wizard stores it encrypted and leaves the file, so delete it afterwards.
- **A silent first install without `/ANSWERS` stops at once**, so the wizard needs the real screen.
- The wizard cannot be tested in the Go tests; it is a compiled Inno script. `installer_keys_test.go` only checks its answer key names against `setup.Answers`.

## 2. Screens and values (this list goes into the checklist, step E, as a values table)

Fill in on paper before the day. Never write a password in a document.

| Screen | Field | Value for the client | Note |
|---|---|---|---|
| Firm and cloud | Firm name | the client's firm name | appears in mail and on the dashboard |
| | Cloud bucket name | `<bucket>` made in step C | the client's bucket, empty, for this backup only |
| | Folder inside the bucket | empty (bucket root), or `<prefix>` | decide before; the hand-uploaded archive goes to a prefix outside this one |
| Source folder | Folder | the data drive root (the client's is `D:\`) | never a year folder; the drive root that holds the FY folders |
| Source layout (FY mode) | choice | **Year folders only** (the default) | the pilot starts in FY mode (P249); "The whole folder or drive" stays in the wizard (P248) but is not used |
| Cloud key | Key file | `C:\aam_stage\gcs-key.json` | delete after install |
| Mail account | Mail account | the Gmail account that sends | |
| | App password | the app password | hidden |
| | Sender (optional) | empty (the account is used) | |
| Mail recipients | Alerts go to | the client contact **and our support address** | commas |
| | Reports go to | the report list | optional |
| Dashboard logins | Admin password, twice | at least 10 characters | kept on the pen drive, not in a document |
| | Viewer password, twice (optional) | empty, or a different password of 10 or more | |
| NAS | NAS path | `\\NASNAME\share\folder` | must start with `\\` |
| | NAS user | **`NASNAME\user`**, never a bare `user` (Win32 1312) | the NAS computer name, then the account |
| | NAS password | the NAS password | hidden |
| | Shut the NAS down after its backup | **off** | on only after proof 5 |
| NAS wake-up | MAC and broadcast | **both empty** | both or neither; only after proof 5 |

After the last page: read the report; `long_paths` line; `aam doctor` as SYSTEM (`tools/client/doctor_as_system.ps1`); `aam mail-test`; dashboard from another PC.

## 3. Where to rehearse (answered, P251: the trial server after the format; the options below are kept for reference)

| Option | What it proves | Cost and risk |
|---|---|---|
| (a) A clean Windows Server 2016 virtual machine or spare machine, no AAM install | All of it: pages, checks, install, service, watchdog, report, doctor | Needs a machine and a test bucket prefix `aam-v2-test...`, a small two-year-folder source, a NAS folder on the dev PC. Best |
| (b) The dev PC | The same, on Windows 11 | It is the NAS of the lanes and the real night. Install, then at once set both schedules to `manual`; at the end `aam uninstall --keep-data`. Never when a lane or the real night is running; never `cleanup --purge` |
| (c) Dry walk on any machine without an install | The screens and their checks only | Cancel before the files are copied (the answers file and the install start only after the last page). Confirm on the first walk that nothing was changed: no `%ProgramData%\AAM`, no service |
| The trial server, after the owner formats it (P251) | All of it; the chosen place | Only after the pilot and when everything is final. Before the format it is not possible: setup would upgrade the real install and show no pages |

## 4. Steps

1. **Build** the pilot installer from the pilot commit (`tools\build.ps1 -Installer -Version 2.0.1`); copy it, hash equal, `Unblock-File` (`RUNBOOK.md` section 6).
2. **Stage** on the machine (option a or b): `C:\aam_stage\` with the installer and a **test** key file for the test prefix. Real secrets only from memory, never printed or committed.
3. **Walk the checks first:** on each page, enter a bad value and see the refusal (empty bucket, short admin password, two different passwords, NAS path without `\\`, NAS user with no path, one wake field only).
4. **Install with good values** from the table (test names). Write down every screen that was unclear to a non-technical person.
5. **Read the report.** Expected: `long_paths` done or unchanged; no `!!! WARNING` that is not understood; service `AamBackup` as LocalSystem, automatic (delayed); task `\AAM\Watchdog`; answers file gone.
6. **Doctor as SYSTEM:** 0 fail. **Mail test:** arrives. **Dashboard** from another PC: login works.
7. **First copies:** the program makes the year marker and copies the FY folders to the NAS folder and the test prefix; both runs SUCCESS (small data). The two FY folders both exist at the source root and no extra folder appeared.
8. **Upgrade through the same exe:** run the installer again; no pages show; settings unchanged; `aam version` as expected. This rehearses the final-v1 upgrade path of the client.
9. **Remove** (option a: discard the machine; option b: `aam uninstall --keep-data`); delete the staged key.

## 5. Pass

- Every page check refused its bad value; the good values installed.
- Report clean (or each warning explained), doctor 0 fail, mail test and dashboard login worked, both first runs SUCCESS.
- The second run of the exe upgraded without pages and kept the settings.
- A one-page list of unclear screens and wording problems, handed to the owner.
- Until this rehearsal has run, the fallback at the client is the silent install with an answers file (it has run on a real machine; `INSTALL_DAY_CHECKLIST.md` step E, failure path); the owner decides.
