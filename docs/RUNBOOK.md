# Runbook: setup and go-live checklist

Draft 2, 2026-12-03. Checked against official pages and `ARCHITECTURE.md` draft 5. Sources are in `research/VERIFIED.md` (V-number = row there). **(to verify)** means not yet tested on real hardware or a real bucket. Confirm it during testing and correct this file.

## 1. Server (Windows Server 2016, stays on it: P101)

- [ ] Owner told: extended support ends **13 January 2027** (Microsoft's listed end). After that there are no security updates unless Extended Security Updates are bought; they are offered until January 2030 (V3).
- [ ] All available Windows updates installed, including root certificates, so Google and Gmail connections work. `aam doctor` reports any certificate (x509) fault **(to verify)**.
- [ ] Time zone is India (P89). Windows Time is syncing: `w32tm /query /status`. If the server is not in a domain, Windows will not correct an error over 15 hours by itself (V30); fix a clock that far out by hand.
- [ ] **Domain controller (P171).** Find out whether the server is one (`DomainRole` 4 or 5; the client's server is, P167). The program never changes the time there: it does not start the Windows Time service and does not run `w32tm /resync`. If the domain's time server has **no external source**, a person sets one at install; the program never does. Check which server holds the PDC emulator role and what its time source is (follow-up survey, P172).
- [ ] Internet reachable at night. Offline with nothing wrong the NAS backup still runs (P166, which replaces P72); the cloud cannot.
- [ ] Server does not sleep. Update restarts do not fall between 23:00 and 06:00 (P60).
- [ ] Volume Shadow Copy service start type is Manual or Automatic, not Disabled. With it disabled, snapshots fail [exp B5].
- [ ] Shadow copy storage for the source drive: record `vssadmin list shadowstorage` and `vssadmin list shadows`, and any "Previous Versions" schedule, **before** changing anything. With no storage set, a snapshot's changes can land on `C:` with no size limit [exp B-lifetime]. Our run needs about 1 GB per GB overwritten during the run; the minimum accepted size is about 300 MB [exp B4, B5]. Setting a size is done at install, see the next item (P175). Whether our snapshot pushes out existing ones is **(to verify, SC-47)**.
- [ ] **Shadow storage placed by an administrator (P175).** For the **configured source drive** (set in the program's config, not assumed to be `E:` or `D:`, P123; the client's data drive is to be confirmed by the survey, P172), place the shadow storage on **another drive** with a **size cap**. First check that no existing shadow copies would be lost (the lists recorded in the previous item). The program does not do this itself; setup only reports (P105). If a snapshot is lost in the middle of a run, the program retries that pass once from the live drive and skips files still locked (P175, P70).
- [ ] Antivirus does not block or quarantine `aam.exe` or `rclone.exe` (check after install with a Defender scan) **(to verify)**.
- [ ] All work, Indian and US, is saved inside the `FYxx-xx` folders (P65). Staff told not to rename a year folder (P78).

## 2. NAS (second Windows server)

- [ ] A dedicated **local user, not an administrator**, for backups. Strong password, set to **never expire** (SC-34).
- [ ] Only that user can write to the backup share. Staff have **read-only** access and can copy from it (P92). Set both the share and the folder (NTFS) permissions.
- [ ] A new, empty destination folder (P21).
- [ ] Remote shutdown: in Local Security Policy, grant the backup user **"Force shutdown from a remote system"** and **"Shut down the system"**. Being a non-admin avoids the remote UAC filtering of local admin accounts **(to verify, Proof 5; V27)**. Do not set `LocalAccountTokenFilterPolicy` without the owner.
- [ ] Firewall on the NAS allows file sharing (TCP 445) and remote shutdown (the built-in "Remote Shutdown" rule group) from the backup server only **(rule names to verify)**.
- [ ] Wake-on-LAN enabled in the BIOS and on the network adapter ("Wake on Magic Packet", "Allow this device to wake the computer"). Tested from a full shutdown **(to verify)**. The program's `shutdown /s` is always a full shutdown; Fast Startup applies only with `/hybrid` and only to Windows 10/11, so on a Windows Server NAS it is not a factor (V28).
- [ ] Fixed IP address; MAC address noted.
- [ ] Fallback if wake or shutdown fails: BIOS wake timer before 23:00 and a scheduled shutdown on the NAS after 06:00 (P90). A fixed shutdown time can cut a run that is still going.
- [ ] Nobody on the backup server maps the NAS under a different account (error 1219).
- [ ] Login as Local System tested; error 1312 not seen **(to verify, Proof 5)**.
- [ ] SMB signing left on (Windows default); no guest access (V29).

## 3. Google Cloud Storage (client owns the bucket, P40)

- [ ] Billing active on the client's account, with a budget alert.
- [ ] Bucket created for this backup only, empty; region chosen with the client.
- [ ] Public access prevention on; uniform bucket-level access on.
- [ ] Default storage class **Standard**. The program uploads Standard (`--gcs-storage-class STANDARD`); the lifecycle (P205) later moves old versions to Coldline and year-old objects (closed years, never changed) to Archive.
- [ ] **Object versioning on**, set and checked by the installer person at installation (P206; the program does not check it, its key cannot read bucket settings). Check in the Cloud Console or with `gcloud storage buckets describe gs://<bucket>` under an admin login.
- [ ] Apply the standard lifecycle: `gcloud storage buckets update gs://<bucket> --versioning --lifecycle-file=docs/gcs_lifecycle.json` (P205), then turn soft delete off with `gcloud storage buckets update gs://<bucket> --clear-soft-delete`, and check with `gcloud storage buckets describe gs://<bucket> --format="default(lifecycle_config,versioning_enabled,soft_delete_policy)"`. Both commands run under an admin login on the client's project, not with the program's key. Written to the current gcloud syntax; not yet run against a bucket in this project (trial B/A of 2026-12-05 uses the old demo bucket).
- [ ] **Lifecycle rules (P205, replaces the earlier single 90-day rule of P34/P74):** old versions to Coldline after 1 day; delete a version once 2 newer exist (current plus 2 previous); delete any old version 92 days after it stopped being current; any object 365 days old to Archive; abort unfinished uploads after 7 days. No rule deletes live objects.
- [ ] Soft delete **off** (P205), so deleted versions are not billed for an extra 7 days.
- [ ] Service account with object access to this bucket only (for example Storage Object Admin granted on the bucket). Reading bucket settings needs `storage.buckets.get` in addition, only if the program is ever made to check them **(exact roles to verify with a test bucket, Proof 7)**.
- [ ] Key file created and entered in the program. Some newer Google organisations block key creation by policy (V33) **(to verify on the client's project)**.

The NAS keeping period is changed in the program's settings; the cloud period only by editing this lifecycle rule (P112).

## 4. Email

- [ ] Sending account owned by the client, with 2-Step Verification and an app password. For a Google Workspace account the option may be hidden by the admin (V31).
- [ ] SMTP: `smtp.gmail.com`, port 587 with STARTTLS (the program refuses 465).
- [ ] Alert list (including our address for watchdog mail, P94) and report list (P28).
- [ ] Test mail received, not in spam.
- [ ] Rule: after any password change on that account, create a new app password and enter it; Google revokes the old one (V31). The dashboard shows "mail not sending".

## 5. Keys and passwords

- [ ] Cloud key, NAS user and password, mail app password and admin login copied to a pen drive kept off the server (P75). The saved copies on the server cannot be decrypted on another machine (V34), so the pen drive is the only way to rebuild.
- [ ] Told to the client: any program or person with a login on the server could recover the saved passwords (DPAPI machine scope, V34), so limit who can log in.

## 6. Install

- [ ] Version 1 is unsigned (P108): compare the installer's SHA-256 after copying it, unblock it if Windows marks it as downloaded, and report any antivirus false alarm to Microsoft.
- [ ] Have ready for the installer (P110): source folder, NAS address, share, user, password and MAC address, bucket and key file, mail account and app password, both mail lists, admin login.
- [ ] **Install removes stale services of older AAM Backup installs (P211).** Only from a fixed list of names (`AamBackupAgent`, `AamChaosAgent`, `AamChaosServer`, `AamF4Rig`, `AamPrefectServer`, `AamWatchdog`; never a pattern), and only when the service is proven AAM Backup: its display name contains "AAM Backup" or its program lies under `C:\AAMBackup\`, `C:\AAMBackup_v113\` or `C:\Program Files\AAM Backup` (or a `_pre_v1_` renamed copy). Anything else is kept and the install report says "kept: not an AAM Backup service" (so another program such as AAM Merger, or the lab services `AamLab_*`, is never touched). The stale task `\AAM Seed Test Files` goes by the same rule (exact name, action in those folders). The local user `AamBackupSvc` is deleted only when no remaining service uses it. An existing `AamBackup` service is reconfigured and the report says what it was (start type, account). A lab build skips every removal.
- [ ] The installer writes an answers file and runs `aam install --answers <file> --quiet [--report <file>]` as administrator. A first install (no `config.toml` yet) without `--answers`, or with answers that have no `admin_password`, stops with a usage error (exit 2) before anything is created (P198). A re-run **with** `--answers` rewrites `config.toml` from those answers and replaces the stored secrets that the answers give (P197), so a wrong bucket or key is corrected by running install again. Without `--answers` on an installed machine, install re-runs from the existing `config.toml` and leaves it as it is.

### Building the installer

From the repo root: `.\tools\build.ps1 -Installer [-Version 2.0.0]`. It builds `dist\aam.exe` and `dist\THIRD_PARTY_LICENSES.txt`, then runs Inno Setup 6 (`ISCC.exe`, looked for in `%LOCALAPPDATA%\Programs\Inno Setup 6`, `Program Files (x86)\Inno Setup 6`, `Program Files\Inno Setup 6`, then PATH; the build stops if it is missing) on `v2\installer\aam.iss`, and prints the SHA-256 of `dist\AAMBackupSetup-<version>.exe`. The installer bundles the pinned `v2\third_party\rclone\v1.76.0\rclone.exe` (not in git; the build stops without it). Record the SHA-256 for the copy check above.

### Wizard (`AAMBackupSetup-<version>.exe`, run as administrator)

- [ ] **First install** (no `%ProgramData%\AAM\config.toml`). The pages, in order: firm name, cloud bucket and folder in the bucket; source folder (browse); source layout (year folders, the default, or the whole folder or drive: `source_mode`); GCS key file (browse: `gcs_key_file`); mail account, app password (hidden) and optional sender; alert and report recipients (comma-separated); dashboard admin password (hidden, typed twice, at least 10 characters) and optional viewer password; NAS (optional: path, user, password, "Shut the NAS down after its backup", off by default; P146); NAS wake-up (only with a NAS path: MAC and broadcast, both or neither). Each page checks its main fields before going on (required fields, password length and match, viewer differs from admin, UNC form, key file and source folder exist, NAS user with NAS password, MAC and broadcast together); `aam install` checks the rest. Schedules, run hours, mail server and dashboard address are not asked: the program's defaults apply (P193) and are changed later on the dashboard.
- [ ] After copying the files the installer writes the answers to `answers.json` in a folder under its own temporary folder that only Administrators and SYSTEM can open, runs `aam.exe install --answers <file> --quiet --report <file>`, and deletes the folder (aam.exe zeroes and deletes the file as soon as it reads it; the installer deletes it again in any case). The answers are never written to the setup log.
- [ ] The last page shows the install report and aam.exe's output. The report (no secrets) is kept as `%ProgramData%\AAM\install-report-<yyyymmdd-hhnnss>.txt`. A non-zero exit is shown with its code; the program files stay installed (nothing is rolled back). If `config.toml` was not written, correct the cause and run setup again; if it was, fix the cause on the dashboard or with `aam install --answers <file>` (running setup again would be an upgrade).
- [ ] **Upgrade** (`config.toml` exists): no wizard pages. The new files are staged in the installer's temporary folder and the installed `aam.exe` runs `install --upgrade --quiet --new-bin <staging folder>`: it stops the service, keeps the old files as `aam.exe.prev` and `rclone.exe.prev`, copies the new ones into the install folder and starts the service. A service that is already stopped is not an error. If a step after the swap fails (ACLs, firewall, service, task, start), the upgrade puts the old files back, starts the old service, removes `maintenance.flag`, shows the failure in the report and exits non-zero; if that rollback also fails, the report says so (machine state unknown, the service may be stopped) and the flag is still removed so the watchdog alarms. Running the same upgrade again keeps the existing `.prev` files, so `aam rollback` still returns to the last different good build. The settings are kept; the report is kept as `%ProgramData%\AAM\upgrade-report-<time>.txt`. Setup refuses `/ANSWERS` on an installed machine (the file is left alone); apply new answers with `aam install --answers <file>`.
- [ ] **Silent install:** `AAMBackupSetup-<version>.exe /VERYSILENT /SUPPRESSMSGBOXES /ANSWERS=<absolute path of an answers file>`. The file is handed to `aam install --answers` as it is, so **aam.exe deletes it** (keep the original elsewhere, on the pen drive, if needed). A silent first install without `/ANSWERS` stops before copying anything (Inno Setup exit code 1). A silent upgrade needs no `/ANSWERS`. **Silent first install ran on the trial box, Windows Server 2016, on 2026-12-04 (exit 0; `experiments/2026-12-04_trial_14night_deploy.md`).** Command used, from an elevated shell, with the answers file in a folder only Administrators and SYSTEM can open: `Start-Process C:\stage\AAMBackupSetup-2.0.0.exe -Wait -PassThru -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/ANSWERS=C:\secure\answers.json','/LOG=C:\stage\setup.log'` (the exit code is in `.ExitCode`; `/LOG` is the Inno setup log). aam.exe deleted the answers file. Over ssh, run it from a `.ps1` file, not an inline command (quoting breaks `\v2...` paths). The wizard and the upgrade path are still not run on a machine. Without the setup program: copy the files and run `aam install --answers <file> --quiet --report <file>` as administrator.

### Answers file

JSON, one object; an unknown key is refused. Sample with every key: `docs/answers.sample.json` (placeholders only). The file is zeroed and deleted as soon as it is read, also when install then fails. Windows paths need `\\` in JSON.

| Key | Required | Meaning |
|---|---|---|
| `firm_name` | yes | Firm name shown in mail and the dashboard. |
| `source_mode` | no | `fy` (year folders, the default: P213) or `whole_drive`. The same default applies to a `config.toml` without `source.mode`. |
| `source_path` | yes | Source folder or drive, for example `E:\`. |
| `cloud_bucket` | yes | GCS bucket name. |
| `cloud_prefix` | no | Folder inside the bucket; empty for the bucket root. |
| `cloud_schedule` | no | For example `daily 18:00`; empty for the default. |
| `cloud_max_hours` | no | Cloud run budget, 1–23; 0 for the default. |
| `smtp_host`, `smtp_port` | no | Default `smtp.gmail.com`, 587. |
| `smtp_username` | yes (for mail) | Sending account. |
| `sender` | no | From address; default `smtp_username`. |
| `alerts`, `reports` | alerts yes | Mail lists (JSON arrays). |
| `healthcheck_url` | no | Outside heartbeat address (P100). |
| `dashboard_listen` | no | Default `0.0.0.0:8443`. |
| `public_url` | no | Dashboard address used in mail links. |
| `smtp_password` | yes (for mail) | Gmail app password; stored in the secrets store, spaces removed. |
| `gcs_key_json` | one of these two, or neither if the key was stored with `aam set-secret gcs_key_json` | The service-account key as JSON text. |
| `gcs_key_file` | | Absolute path of the key file. Install reads it and stores the key; the file is left where it is. |
| `admin_password` | **yes on a first install** (no `config.toml` yet); optional on a re-run (P198) | Dashboard admin password, at least 10 characters, no control characters. Only its hash is stored, as `aam set-password admin` does. On a re-run, giving one replaces the stored password; leaving it out keeps it. |
| `viewer_password` | no | Optional viewer login; same rules, must differ from the admin password. |
| `nas_path` | no | `\\host\share\folder`; empty means no NAS, and every other `nas_*` key must then be empty. |
| `nas_username`, `nas_password` | no | NAS login; the password goes to the secrets store. |
| `nas_schedule`, `nas_max_hours` | no | For example `daily 01:00`; budget 1–23, 0 for the default. |
| `nas_retention_days` | no | `_versions` keep period, 7–3650; 0 for the default (90). |
| `nas_wake_mac`, `nas_wake_broadcast` | no | Wake-on-LAN; both or neither. |
| `nas_shutdown_after_backup` | no | `true` to shut the NAS down after its backup. |

Secrets (`smtp_password`, the GCS key, `nas_password`, the dashboard passwords) never go into `config.toml`, a log or the install report (P150).

### Install checks

After the secrets are stored, install checks the destinations and prints the result in its report. **A failed check never stops the install (P197).**

- **Cloud:** lists the bucket folder, writes and deletes one empty object `.aam-install-probe`. If it fails (key, login, bucket, permission, quota, no internet, blocked TLS, missing `rclone.exe`), install still makes `config.toml`, the database, the service and the task. The report names the fault class in a `!!! WARNING` block and the `probes` step shows `warning`; the CLI ends with `Done, WITH WARNINGS`. The exit code stays 0, because the CLI has no separate "installed with warnings" code (exit codes: 0 ok, 1 failure, 2 usage, 3 not elevated). The failure is also raised on the dashboard as the open cloud incident for that fault (the incident the app would raise on the first run; the notifier mails it like any other). Fix it by running install again with corrected answers (a passing check closes that incident), or in the dashboard. Fault classes: key (`AAM-CLD-03`, `AAM-CLD-04`), bucket (`AAM-CLD-06`), bucket permission (`AAM-CLD-05`), account or quota (`AAM-CLD-07`), network (`AAM-CLD-01`), network/TLS (`AAM-CLD-02`), rclone missing (`AAM-TOOL-03`).
- **NAS (advisory):** port 445 check (no wake packet), ARP lookup of the MAC when `nas_wake_mac` is empty, the harmless `shutdown /m \\host /a` (abort) only when `nas_shutdown_after_backup` is true, and a small canary file created, read back and deleted in the NAS folder. A NAS that is off, unreachable or refusing is a warning; the install goes on and `config.toml` keeps the answers as given. These checks run as the administrator running install, not as Local System, and the report says so (P198); `aam doctor` is the check as the service. A value found by a check (for example the NAS MAC) is printed for you to enter in the dashboard Settings; it is never written to `config.toml`.
- A lab build skips both checks. The lab installer puts `admin_password` in its answers file.
- [ ] **Settings take effect after a restart (P227, R4-3, R4-8).** Bucket, prefix, NAS path, NAS user, wake-on-LAN, NAS shutdown, retention days and the dashboard address are read once when the service starts. Saving one on the dashboard answers "Saved. Takes effect after a restart: use Restart below (Settings → Restart)."; use the Restart section of the same page. All other settings (schedules, max hours, bandwidth limits, source folder, safety limits, jobs, mail, healthcheck) are read live. A re-run `aam install --answers <file>` that changes `config.toml` while the service is running prints "The service kept running with the old settings. New settings take effect after a restart: use Settings → Restart on the dashboard."; the installer does not restart the service itself.
- [ ] Service runs as Local System (P52). Recovery shows restart, restart, restart, then no action: `sc qfailure AamBackup`.
- [ ] Dashboard port change (`dashboard.listen`): after the restart the service moves the firewall rule to the new port itself at start (R4-4). The dashboard "Restart" button ends the service with code 9 and Windows recovery starts it again, so each use counts as one of the three recovery restarts (R4-10, design 26 s6.8); the count resets after 24 hours without failure. The second and third restart within 24 hours come back after 5 and 15 minutes instead of 1; the fourth does not come back until the watchdog starts it. Do not press Restart more than twice a day.
- [ ] Watchdog task `\AAM\Watchdog` present, running as SYSTEM.
- [ ] Logins created per person (P44).
- [ ] Optional: outside heartbeat address (P100).
- [ ] **The first full upload (about 400 GB) is one separate manual run (P177, P58),** done by us, continuous, not by the nightly schedule. Plan the time over the office link (P173). Install happens after the client has moved to the year-folder layout (P173), so the first run is a fresh upload. Copy each year folder to the destination under **exactly the same name as at the source** (for example `FY 26-27`, not `FY26-27`); the program keeps the source folder's name at the destination (FY-3, P117), so any other name makes the first nightly run copy the whole year again. Then run one backup (it stops at the destination check) and accept the destination with `aam decide adopt_target --target nas` and `--target cloud` (SAFE-2, P194). `aam doctor` shows this as the `first_upload` row.
  - **Exact hand-upload commands (one year folder; repeat per year; same filter as the program's own runs).** Use the `rclone.exe` the program ships (v1.76.0). Copy, do not sync: nothing at the destination is ever deleted by this step. `<Y>` is the year folder name exactly as at the source, for example `FY 26-27`. The program's tree filter is the same on both: `--skip-links --ignore-case` and excludes for the marker `/.AAM_TARGET_MOUNTED`, `~$*`, `~WRL*.tmp`, `Thumbs.db`, `desktop.ini`.
    - NAS (the NAS login must be open: `net use \\host\share /user:<user> *` asks for the password, nothing on the command line): `rclone.exe copy "E:\<Y>" "\\host\share\folder\<Y>" --skip-links --ignore-case --exclude "/.AAM_TARGET_MOUNTED" --exclude '~$*' --exclude "~WRL*.tmp" --exclude Thumbs.db --exclude desktop.ini --transfers 4 --checkers 4 --create-empty-src-dirs --retries 3 --low-level-retries 10 --log-file C:\aam_first_upload_nas.log --log-level INFO --stats 60s`
    - Cloud: the key is read from its file on the pen drive (P75), so it is never typed or pasted (a typed key would stay in the shell history): `$env:RCLONE_CONFIG_AAM_GCS_TYPE="google cloud storage"; $env:RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_FILE="D:\gcs-key.json"; $env:RCLONE_CONFIG_AAM_GCS_BUCKET_POLICY_ONLY="true"` (the environment variables belong to that one shell only) then `rclone.exe copy "E:\<Y>" "aam_gcs:<bucket>/<prefix>/<Y>" --skip-links --ignore-case --exclude "/.AAM_TARGET_MOUNTED" --exclude '~$*' --exclude "~WRL*.tmp" --exclude Thumbs.db --exclude desktop.ini --transfers 4 --checkers 8 --fast-list --gcs-no-check-bucket --gcs-storage-class STANDARD --buffer-size 64M --retries 3 --low-level-retries 10 --log-file C:\aam_first_upload_cloud.log --log-level INFO --stats 60s` (leave `<prefix>/` out when the bucket root is used). Close the shell afterwards and take the pen drive out.
    - Check each copy before adopting: the same line with `check` instead of `copy`, plus `--one-way --combined C:\check.txt` and without the transfer, log and stats flags; the exit code must be 0 and `C:\check.txt` must have only `=` lines. (Written to the current rclone syntax; run by hand against lab folders by `tools\trial\trial_adopt.ps1`, trial B of 2026-12-05.)
- [ ] **Small data (trial, a few hundred MB): no hand upload needed.** On a clean destination (empty NAS folder, empty bucket prefix) `aam run backup --target nas` and `--target cloud` queue a first run each; the service starts it within about a minute, writes the destination marker itself, and both runs end `SUCCESS` (trial box, 2026-12-04: 278 files, 350.6 MiB each, in about 1.5 and 0.8 minutes). `aam decide adopt_target` is for a hand-copied destination (P194) only. `aam doctor` `first_upload` turns PASS after the first good run.
- [ ] **SMTP password after install** (left out of the answers): `echo <app password> | ssh <box> "\"C:\Program Files\AAM Backup\aam.exe\" set-secret smtp_password"` (stdin is read when it is not a console). Whether the running service picks it up without a restart is to be shown.
- [ ] **Existing leftover `AamBackup` service** (for example an older install, Disabled, run as a local user): install reconfigures it in place: account becomes LocalSystem, start type Automatic (delayed), binary path rewritten to the new `aam.exe`, recovery restart 60 s, 300 s, 900 s (reset 86400 s). A Disabled leftover is therefore started again. The old local user account is not removed.
- [ ] **The archive folder upload is manual and outside the program (P178).** The client dumps old years into one archive folder at the source root (for example `E:\Archive`, next to `E:\FY 26-27` and `E:\FY 27-28`); we upload it once by hand. The program handles only the year folders and leaves the archive folder alone.

## 7. Before go-live: prove it

Proof numbers are from ARCHITECTURE section 18.

- [ ] Backup to a real second server and a real bucket.
- [ ] NAS wake, login and shutdown on the real hardware (P63, Proof 5).
- [ ] Open and locked files, including Tally (Proof 3).
- [ ] A same-size change saved within 2 seconds is still copied (Proof 13).
- [ ] Power cut, network loss, NAS off, wrong clock (on a domain controller: mail only, the program does not resync, P171).
- [ ] Windows restart while a backup runs (P219): the run row ends ABANDONED with reason `stop` (pre-shutdown), or `reboot` after a power cut or a hard restart, and the night is retried after 30 minutes. A restart is never counted toward AAM-RUN-05; two crashes of the service in one boot still are.
- [ ] Simulated year end (nothing new on 31 December; the next year on 1 January, P181) and the April final backup (with its full comparison).
- [ ] Watchdog: stopped service, crash loop (no fourth restart), frozen service, missed night; mails received (Proof 15).
- [ ] Upgrade over a running install (Proof 16).
- [ ] Know the 1 May case: if the server is off at 05:00 on 1 May and starts at 09:00, maintenance runs after the 06:00 deadline, so the old year is held that morning (AAM-FY-01) and P218's extra night of 1 May does not happen. Cure: P84's "7 more days" still applies.
- [ ] About two weeks unattended (proposed, not yet agreed).
- [ ] **Restore tried once** from the NAS and from the cloud, including an older version.

## 8. Restore (P214: the program restores a whole year folder; the rest is by hand)

- **Program restore (`aam restore`, the Restore shortcut):** a whole financial-year folder, latest copy, from the NAS or the cloud, into a new empty folder. It has no choice of sub-folder, file or older version. **It takes no flags: it asks questions** (cli/cmd_restore.go, restore/restore.go), run from an elevated shell (unelevated, it tries a UAC relaunch):
  1. With a NAS configured: `1` for the cloud or `2` for the NAS (without a NAS it uses the cloud and does not ask).
  2. The year, as a number from the list, newest first.
  3. The destination folder: a drive path such as `D:\Restore\FY26-27`, new or empty, **not** inside the source folder or the NAS share, with at least the year's size plus 1 GiB free.
  4. The word `YES` (anything else stops).
  It copies the year folder's contents straight into the destination (`rclone copy --ignore-existing`; the marker, `~$*`, `~WRL*.tmp`, `Thumbs.db` and `desktop.ini` are not restored) and ends with `Done. N files restored to <folder>.` Logs: `C:\Restored\<time>.restore-log` and a `<destination>.restore-log` folder beside the destination (a failed or half restore leaves the copied files and these logs; nothing is deleted).
  **Check it with hashes:** SHA-256 of every file in the restored folder and in the live source, compared by path (`Get-FileHash`, or `tools\trial\trial_lib.ps1` `Compare-Trees`, which writes a SAME / DIFF / MISSING / EXTRA report). 0 differences is the pass. Compare against the live source only while the source has not changed since the backup being restored.
- **By hand (below):** single files and older versions.

- **NAS, one file or a deleted file:** copy it from the backup folder (`<NAS path>\<year folder>\...`). Older and deleted files are under `<NAS path>\_versions\<yyyy-MM-dd_HHmm>_<FY>\...` (the time of the run that replaced or removed them, India time; the folder is inside the NAS path, beside the year folders) until the NAS keeping period ends (90 days by default). A file the last run could not finish may be only in `_versions` [exp A11]; look there too. By hand: `rclone.exe copyto "\\host\share\folder\_versions\<stamp>_<FY>\<path>" "D:\Restore\<name>"` (or Explorer), then compare the SHA-256 with a known good value when there is one. To find a name in all stamps: `Get-ChildItem "\\host\share\folder\_versions" -Recurse -File -Filter "<name>"`.
- **Cloud, an older version of one object.** The live object in the bucket is the latest copy. Older copies are noncurrent versions, kept by the P205 lifecycle (a version is deleted once 2 newer ones exist, or 92 days after it stopped being current; soft delete is off, so a deleted object is a noncurrent version too, not in a soft-delete bin). **`rclone` 1.76.0 cannot list or fetch noncurrent versions** (it has no `--gcs-versions`; checked with `rclone help flags gcs`). Use one of these, under an admin login on the client's project:
  - `gcloud storage ls --all-versions -l "gs://<bucket>/<prefix>/<year folder>/<path>"` lists the generations (each URL ends `#<generation>`, with its time). Fetch one: `gcloud storage cp "gs://<bucket>/<prefix>/<year folder>/<path>#<generation>" "D:\Restore\<name>"`. Quote the whole URL (the `#`).
  - Cloud console: open the bucket, find the folder, tick "Show deleted data" (older versions and deleted objects appear), open the version wanted and download it.
  - JSON API with the program's key (read-only scope): `GET https://storage.googleapis.com/storage/v1/b/<bucket>/o?versions=true&prefix=<url-encoded object name>` lists generations; `GET .../o/<url-encoded object name>?generation=<generation>&alt=media` downloads one. `tools\trial\trial_restore.ps1` (step `real_older_generation`) does this with a service-account token and compares the hash.
  To bring a deleted object back as the live copy, copy that generation back to its name (`gcloud storage cp "gs://...#<generation>" "gs://.../<same name>"`). Neither command above has been run on the client's bucket yet; the trial of 2026-12-05 covers the API route on the old demo bucket under a lab prefix.
- Restore to a new folder, never over the live source, and check the file opens (and, where it matters, its hash).

The restore trial script `tools\trial\trial_restore.ps1` is written for the trial box (2026-12-05). Until it has run, the steps above are checked against the code only, not on a machine. See `docs/experiments/TRIAL_RESTORE_ADOPT_README.md`.
