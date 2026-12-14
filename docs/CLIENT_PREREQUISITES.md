# Client prerequisites and install-day checklist

> **Superseded for 2.1.1 (2026-12-14):** use `docs/handover/BEFORE_YOU_INSTALL.md`. This page is the 2026-12-04 draft: it still says year folders are required and Gmail port 465 is refused; 2.1.1 offers "The whole folder or drive" (P248) and accepts port 465.


Draft 1, 2026-12-04. For us, the support team. It gathers what `RUNBOOK.md`, `DECISIONS.md` (to P245), `V1_READINESS.md` and the trial install (`experiments/2026-12-04_trial_14night_deploy.md`) say. Where they differ, the newest decision wins. The detail of each step stays in `RUNBOOK.md`.

**Not yet shown** means not yet proven on a real machine (`V1_READINESS.md`, `ACCEPTANCE.md`). Version 1 is not released: no release gate is met yet. Do not install at a client before the gates say so.

"We" is the support team. "Client" is the firm's IT contact or a partner.

## 1. Before install day

### Server

| Item | Why | Who | How to check |
|---|---|---|---|
| Windows Server 2016 x64, all Windows updates installed, root certificates included | Version 1 is for Server 2016 only (P140, P101). Old root certificates break the Google and Gmail connections. Nothing else is needed: no .NET, no VC++ runtime | Client | `winver` (the trial box was build 14393); Windows Update shows nothing pending. `aam doctor` names a certificate fault (**not yet shown**) |
| Client told: support for Server 2016 ends 13 January 2027 | No security updates after that unless Extended Security Updates are bought | We tell | A written note to the client |
| Built-in Windows parts usable: PowerShell 5.1, Task Scheduler, Volume Shadow Copy service not Disabled | Snapshots, the watchdog task and the service use them | Client | `Get-Service VSS` start type Manual or Automatic. A server with PowerShell blocked by policy, or a non-English Windows: **not yet shown** |
| Admin access: a local or domain administrator login, by remote desktop | Install, `aam doctor` and every `aam` command need an elevated shell (P39) | Client | We log in and open an elevated PowerShell |
| The source drive, with the data already in top-level year folders (`FY 26-27` style) | Year mode backs up only `FYxx-yy` folders at the source root (P113, P178). Install comes after the move (P173); year folders are required, with no whole-drive fallback in v1 (P241). The drive is chosen in the setup wizard on install day (P234, P123); the client's report shows the data on `D:`, which the client confirms (P172). Year-folder guide: `CLIENT_YEAR_FOLDERS_GUIDE.md` | Client | Survey item 11: list of top-level folders. One folder per year. Old years in one `Archive` folder |
| Shadow storage for the source drive on **another** drive, with a size cap | A backup reads a snapshot. The data drive has little free space (about 52 GB, P167). An administrator places it; the program only reports (P175, P105) | We, with the client | Record `vssadmin list shadowstorage` and `vssadmin list shadows` first. No existing shadow copy may be lost. About 1 GB per GB overwritten during a run; at least 300 MB |
| Time zone India; Windows Time syncing | Version 1 uses Indian time only (P89). The program never changes the clock (P188) | Client | `tzutil /g` gives `India Standard Time`; `w32tm /query /status`. On a domain controller: the domain's time server has an external source (P171, survey items 1 and 2) |
| Free space for the program's own data on the system drive | Database, logs and run logs are in `%ProgramData%\AAM`; the program is in `C:\Program Files\AAM Backup` | Client | `aam doctor` row `runtime_disk`: fails under 2 GiB free, warns under 4 GiB (a placeholder value in the code). Growth at the client's size: **not yet shown** |
| Antivirus product known | `aam.exe` and `rclone.exe` are unsigned (P108). The docs give no exclusion list: the rule is only that antivirus must not block or quarantine the two files | Client tells; we check | Survey item 9. Defender scan after install (proof 18, **not yet shown**). If a file is quarantined, exclude the install folder and report the false alarm |
| Server not asleep; update restarts not between 23:00 and 06:00 | The whole night window is needed (P60) | Client | Power plan; Windows Update active hours and restart time |
| Follow-up survey answered | Clock source, PDC role, shadow copies, VSS writers, data drive, long paths, antivirus, outbound ports, upload speed (P172) | Client | `CLIENT_FOLLOWUP_SURVEY.md`, all 12 items |

Risks for the first client that no machine has shown yet: a domain controller (P168; our test comes later, P209), about 434,000 files on 2 cores (the largest real run is 278 files; scale test P210), long paths disabled.

### Server on and off (P219, P223, P225, P226)

- By default the NAS backup starts at 23:00 and the cloud follows; both stop at 06:00 (P193). Nothing runs in the daytime (P73).
- **If the server is off at 23:00, that night has no backup.** The usual pattern at the client is off after office hours, or from Friday evening to Monday morning (P223).
- One missed night sends no mail and is caught up in the next night's window. Two or more nights in a row send one critical mail the next morning, repeated every 7 days while it lasts (P225, P226). The dashboard always shows missed nights.
- A server that is switched off cannot send mail. Only the optional outside heartbeat (P100) would notice.
- A missed weekly full check runs on the next night a backup runs (P224).
- So the client must leave the server on overnight often enough. How often is an open question (section 5).
- Behaviour across a real restart is **not yet shown**: the trial box may be restarted when a step needs it, but never in the night window or during a lane (P238, replaces P143). A real restart proof is still open; restarts are also played in the simulator.

### NAS (second Windows server)

| Item | Why | Who | How to check |
|---|---|---|---|
| A share with a new, empty folder for the backup | Destinations start clean (P21) | Client, with us | `\\host\share\folder` opens and is empty |
| A dedicated local user, **not** an administrator; strong password that never expires | The service runs as Local System and logs in to the NAS with this user (P82, P104) | Client | `net user <name>` on the NAS. Only this user can write (share and NTFS); staff are read-only (P92) |
| Free space: the data, plus 90 days of changed and deleted files in `_versions` | The program refuses a NAS run below 5 GiB free and never deletes to make room. There is no 80% warning in version 1 (P207) | Client | Free space on the NAS disk against about 200 GB per year (P25) |
| Fixed IP address; MAC address noted; TCP 445 open from the backup server | Connection and Wake-on-LAN | Client | `Test-NetConnection <nas> -Port 445`. Install prints a detected MAC; it is not saved |
| Wake-on-LAN on in BIOS and on the network adapter | The NAS is normally off: wake, back up, shut down (P59) | Client | **Not yet shown** on real hardware (proof 5, P162, done last, P235). The client report shows Wake-on-LAN on for the backup server's adapters only; the NAS's own setting is unknown |
| Remote shutdown: the backup user has "Force shutdown from a remote system" and "Shut down the system"; firewall group "Remote Shutdown" allowed from the backup server | The program shuts the NAS down after its backup, if that setting is on | Client, with us | **Not yet shown** (proof 5). Never set `LocalAccountTokenFilterPolicy` without the owner |
| Fallback: BIOS wake timer before 23:00 and a scheduled shutdown after 06:00 | Used if wake or shutdown fails (P90) | Client | A fixed shutdown time can cut a run that is still going |
| Nobody on the backup server maps the NAS with another account | Windows error 1219 | Client | `net use` on the server |

### Google Cloud Storage (the client owns the bucket, P40)

| Item | Why | Who | How to check |
|---|---|---|---|
| A Google Cloud project with billing active and a budget alert | The client pays for storage | Client | Cloud Console, Billing |
| An admin login to that project for install day | We create and set the bucket (P206). The program's key cannot change or read bucket settings | Client lends it, or does the steps with us | We can open the bucket's settings page |
| A bucket for this backup only, empty; region chosen with the client; default class Standard; public access prevention on; uniform bucket-level access on | The cloud copy is an exact mirror of the source (P205) | We, at install | `gcloud storage buckets describe gs://<bucket>` |
| **Object versioning on, lifecycle `docs/gcs_lifecycle.json`, soft delete off** | Only the bucket keeps old versions. **Nothing in the program blocks a cloud run when versioning is off** (P206), and a deletion there cannot be undone | We, **before the first cloud run** | Section 2, step 4 |
| A service account with object access to this bucket only, and its JSON key file | The program uploads with it | We, with the admin login | Storage Object Admin on the bucket is the example in the RUNBOOK. The exact roles are **not yet shown** (proof 7). Some Google organisations block key creation |

Lifecycle (P205): old versions go to Coldline after 1 day. A version is deleted once 2 newer ones exist, or 92 days after it stopped being current. Any object 365 days old goes to Archive. Unfinished uploads are aborted after 7 days. So a file that changes every day has 2 nights of history in the cloud; the deep history is the NAS `_versions` (90 days).

### Mail

| Item | Why | Who | How to check |
|---|---|---|---|
| A sending Gmail or Google Workspace account owned by the client, with 2-Step Verification and an **app password** | The program sends by `smtp.gmail.com`, port 587, STARTTLS. It refuses port 465 | Client | The app password option is visible in the account (a Workspace admin can hide it) |
| Alert recipients | Trouble mails. Add **our support address** here: watchdog mail must reach us (P94), and the answers file has no separate support list | Client names the people | A list of addresses |
| Report recipients | Weekly and monthly reports (P28) | Client | A list of addresses |

### Network

| Item | Why | Who | How to check |
|---|---|---|---|
| Outbound HTTPS (443) to `storage.googleapis.com`, `www.googleapis.com` and Google's login host named as `token_uri` in the key file (normally `oauth2.googleapis.com`) | Cloud uploads. The time check also reads the time from `storage.googleapis.com`, then `www.googleapis.com` | Client | `Test-NetConnection storage.googleapis.com -Port 443` (survey item 10). No proxy that breaks TLS |
| Outbound TCP 587 to `smtp.gmail.com` | Mail | Client | `Test-NetConnection smtp.gmail.com -Port 587` |
| Inbound TCP 8443 on the server, from the office network only | The dashboard is HTTPS on `0.0.0.0:8443`. Install adds the Windows Firewall rule "AAM Backup Dashboard" itself | We; the client for any other firewall | From a staff PC: `https://<server>:8443`. The certificate is self-signed, so the browser warns once. Do not open this port to the internet |
| Internet available at night | Without it the cloud run fails. The NAS run still goes (P166) | Client | Router and ISP stay on at night |

### An older AAM Backup install on the server

- Install removes stale services of older AAM Backup installs and the task `\AAM Seed Test Files` (P211). It never deletes a Windows account: a local user `AamBackupSvc` left by an older install is kept; the report names it when an old service ran as it (P248). It uses a fixed list of names and removes only what is proven to be AAM Backup. Another program, such as AAM Merger, is kept and the report says so. **Not yet shown** on a real machine: the trial install used a build from before P211.
- An existing `AamBackup` service is reconfigured in place. A Disabled one is enabled and started.
- P211 does not remove old folders. An old `%ProgramData%\AAM\config.toml` makes setup run as an upgrade from an unsupported build (P148). **Before install, move the old `%ProgramData%\AAM` and `C:\Program Files\AAM Backup` aside**, as on the trial box (`*_pre_v1_<date>`).
- Old secrets cannot be read on another machine. Have the key and the passwords ready again.
- **Before install, run `net user AamBackupSvc` on the server and report the output** (does the account exist, is it a member of groups). Install never deletes it (P248; the service runs as Local System and uses no account of its own); the output tells us what the old install left on the server.

## 2. Install day

1. **Check section 1.** Survey answered; data in year folders; old install moved aside; NAS on and reachable for today.
2. **Installer.** Copy `AAMBackupSetup-<version>.exe` to the server. Compare its SHA-256 with the build's. Unblock it if Windows marks it as downloaded.
3. **Shadow storage.** Record the two `vssadmin` lists, then place the storage for the source drive on another drive with a size cap (P175): `vssadmin add shadowstorage /for=D: /on=E: /maxsize=<N>GB`. If an association for `D:` already exists, stop and ask the owner; never delete or shrink it. The cap is the owner's call. Confirm `E:` does not hold the AD database.
4. **Bucket, before any cloud run.** With the admin login: create the bucket, then
   `gcloud storage buckets update gs://<bucket> --versioning --lifecycle-file=docs/gcs_lifecycle.json`.
   Turn soft delete off: `gcloud storage buckets update gs://<bucket> --clear-soft-delete`. `gcloud` runs from our PC or Cloud Shell, not on the client's server. Check:
   `gcloud storage buckets describe gs://<bucket> --format="default(lifecycle_config,versioning_enabled,soft_delete_policy)"`.
   Create the service account and its key file.
5. **Answers file.** Start from `docs/answers.sample.json`. Write it on the server in a folder only Administrators and SYSTEM can open.
   - Leave `cloud_schedule` and `nas_schedule` empty: the defaults are 23:00 (P193).
   - `source_path` is the data drive root (client: `D:\\` in JSON), never a year folder; the sample shows a placeholder. `gcs_key_file` is `C:\\aam_stage\\gcs-key.json`, not a data drive.
   - `source_mode` is `fy`. `admin_password` is required, at least 10 characters (P198).
   - Our support address goes into `alerts`.
   - `nas_shutdown_after_backup` and the wake keys only if the NAS is set up and proven for them.
   - The file holds passwords. `aam.exe` zeroes and deletes it as soon as it reads it. Keep no other copy on the server.
6. **Install.** Either way is run as administrator.
   - Silent (shown on the trial box, exit 0): `Start-Process <setup.exe> -Wait -PassThru -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/ANSWERS=<absolute path>','/LOG=<log file>'`.
   - Wizard: the same questions on pages; it writes and deletes its own answers file. **Not yet shown.**
7. **Install report** (`%ProgramData%\AAM\install-report-<time>.txt`, no secrets). A failed check does not stop the install (P197): read every `!!! WARNING` block. Read which old services were removed or kept (P211). Fix a wrong bucket or key with `aam install --answers <file>` and corrected answers.
8. **Service and task.** `sc qc AamBackup`: LocalSystem, automatic (delayed). `sc qfailure AamBackup`: restart after 60, 300 and 900 seconds. Task `\AAM\Watchdog` present, runs as SYSTEM, last result 0 after about 10 minutes.
9. **`aam doctor`** from an elevated shell (`C:\Program Files\AAM Backup\aam.exe doctor`). It exits 1 on any FAIL. The check that counts is the one run as the service account: run `tools/client/doctor_as_system.ps1` (a one-shot SYSTEM task; output in `%ProgramData%\AAM\doctor_system_<time>.txt`; it removes the task). Expected on a new install: warnings for "no database backup younger than 3 days" and, with DHCP, the network address. The `gcs_bucket_settings` row is skipped, because the key cannot read bucket settings.
10. **`aam mail-test`.** A test mail reaches both lists and is not in spam. `aam mail-test --samples` also sends the sample mails. If the password was left out of the answers: `aam set-secret smtp_password` (read from stdin). Whether the running service picks it up without a restart is not yet shown; restart it from the dashboard to be sure.
11. **Dashboard login.** From a staff PC open `https://<server>:8443`, accept the certificate warning, log in as admin. There are two logins only, admin and an optional viewer; per-person logins are not built. A changed setting takes effect after a restart, and the page says so (P227). Do not press Restart more than twice a day (P221).
12. **First backup.** One of two ways.
    - **Small data, clean destinations** (shown on the trial box: 278 files, 350 MB): `aam run backup --target nas`, then `--target cloud`. The service starts each within a minute, writes the destination marker itself and ends SUCCESS. No `adopt_target`.
    - **The client's size (about 400 GB): hand first upload and adopt** (P177, P194, P196). We copy each year folder with rclone to the NAS folder and the bucket, in one continuous run, under **exactly the source folder's name** (`FY 26-27`, not `FY26-27`). Another name makes the first nightly run copy the year again. Then run one backup per destination; it stops at the destination check. Accept with `aam decide adopt_target --target nas` and `--target cloud`. The next run finds the files there. `aam doctor` row `first_upload` turns PASS after the first good run. Commands: `RUNBOOK.md` section 6, "Exact hand-upload commands". Written, not yet run at size. Plan the time from the speed test at the server (survey item 12). The hand upload is done **before** the install (step 6; checklist D): do not install until both copies passed their check.
13. **Archive folder.** Old years in `Archive` are uploaded once by hand, outside the program (P178). The program never touches that folder.
14. **Check the bucket again.** Repeat the `describe` of step 4. In the Console, turn on "Show deleted data": after a file is changed and backed up twice, the old copy is listed as a noncurrent version.
15. **Leave no secrets behind.** The answers file is gone (check). Delete the key file named in `gcs_key_file` and any working copy from the server; install leaves that file where it was. `config.toml`, the logs and the install report hold no secret (P150).
16. **Pen drive (P75).** Cloud key, NAS user and password, mail app password and the admin login go on a pen drive kept off the server. The saved copies on the server cannot be decrypted on another machine, so the pen drive is the only way to rebuild.
17. **Defender scan** of the install folder (proof 18, **not yet shown**).

### The next morning

A good night, as in the trial's morning check:

1. Service `AamBackup` is Running. `%ProgramData%\AAM\run\heartbeat` is under 2 minutes old. `\AAM\Watchdog` last result is 0.
2. The dashboard Status page says all backups are current. Last night shows Completed for the NAS and the cloud. The Runs page has two scheduled runs from about 23:00, both ended before 06:00.
3. No new alert mail. No open problem on the dashboard.
4. A file changed yesterday is on the NAS and in the bucket. A file deleted yesterday is under `_versions\<year>\<run time>` on the NAS.
5. `aam doctor` as SYSTEM: no FAIL. `aam status` prints each destination's last run (P212).
6. If the NAS is woken and shut down by the program: it is off again. **Not yet shown.**

A bad night: a run FAILED, MISSED or PARTIAL; an open incident; a heartbeat older than 10 minutes; or no new run at all. Look in `%ProgramData%\AAM\logs\aam-<date>.jsonl` for `AAM-` codes. Was the server on at 23:00?

After the first Saturday and Sunday: the weekly full check ran (NAS on Saturday night, cloud on Sunday night, P88). After the first Monday: the weekly report arrived.

## 3. Handover to the client

### What staff must know

- **Save everything inside the year folders**, Indian and US work alike (P65). Anything outside a year folder is not backed up (P16).
- **Never rename, move or delete a year folder**, and never make a second folder for the same year. That year's backup stops, with a critical mail, until the name is put right (P78, P192).
- The program creates next year's folder on 1 January. Use that one. After 1 April, do not work in the old year's folder: it is closed after its final backup and later changes are not backed up (P111, P179).
- A file or folder name must not end in a dot or a space. Such names are skipped and listed in a mail (P159).
- Close Tally and other programs at night where possible. An open file may be backed up as of its last save (P158).
- **Leave the server on at night**, as agreed (section 5). A backup runs only between 23:00 and 06:00.
- Leave the NAS alone. Staff can open and copy from the backup share; they cannot write to it (P92).
- Do not change the bucket's settings (P206). After a password change on the mail account, tell us: the app password must be made again.
- Keep the pen drive safe and off the server. Limit who can log in to the server: a person with a login there could recover the saved passwords.

### What the mails mean

- Mail comes only on trouble, plus the weekly and monthly reports (P93). **No mail means the night was fine.**
- One fault, one mail; one more when it is resolved. A critical fault is repeated every 7 days while it stays open (P164).
- Critical: backups failing or stopped, nights missed, a wrong server clock, unusually many deletions, the old year not finished, a year folder missing or doubled, a destination full or not recognised, files uncopied for several days (P49).
- "Unusually many deletions" does not stop anything. The files were removed from the backup as at the source and stay recoverable for 90 days on the NAS. If the deletion was a mistake, call us soon.
- The weekly report shows, per destination and year, whether it is backed up, plus deletions, uncopied files, space left and open problems.
- Alert, resolved and report mails through real Gmail are **not yet shown**; only test mails were sent.

### Whom to call

- **Us, for every critical mail, for any restore, and before moving or renaming anything large.** We work by remote desktop (P39).
- Restore: the program restores a whole year folder, from the NAS or the cloud, into a new empty folder (P214). Single files and older versions are restored by us, by hand. No restore of any kind is shown yet (**not yet shown**).
- Updates are installed by us, by hand, with a new installer (P41). Upgrade and rollback are **not yet shown**.

### What we monitor

- The alert mails (our address is on the alert list) and the weekly report.
- The dashboard and `aam doctor`, by remote desktop, when a mail or the client asks.
- Missed nights: is the server on at night often enough.
- NAS free space. There is no early warning in version 1, only the refusal below 5 GiB (P207).
- The bucket: billing and the budget alert, and that versioning and the lifecycle are unchanged. The program does not check them.
- The mail app password (it stops working after a password change) and the NAS password (must not expire).
- The end of Server 2016 support on 13 January 2027.
- The watchdog restarts a stopped service and mails us. Its behaviour on a real machine is **not yet shown** (proof 15).

## 4. Not yet shown, in one list

The wizard, upgrade, rollback and uninstall. Removal of old services (P211). The hand first upload and adopt. Any restore. NAS wake and shutdown. Alert, resolved and report mails through Gmail. Watchdog behaviour. A real server restart. Deletions, renames, the weekly full check and repair against the real bucket. The exact Google roles. A domain controller. The client's scale. Long paths disabled. Antivirus on the unsigned build. A server with PowerShell locked down. The dashboard actions (settings save, Run now, decisions, report download).

## 5. Owner answers (P228, 2026-12-04)

1. **Nights on.** Ask the client to leave the server on at night. It may be off at weekends; missed nights are caught up the next night and mailed per P225/P226.
2. **NAS wake and shutdown.** Used from the first install. They are not yet proven on real hardware, so proof 5 (wake, backup, shutdown on a real NAS) must be shown before the client install, done last, just before go-live (P235, `INSTALL_DAY_CHECKLIST.md` step J).
3. **Outside heartbeat (P100).** Not for v1.
4. **Google admin access.** The client grants our Google account the Storage Admin role on their project for the set-up; it can be removed afterwards.

Waiting on the client's survey, not on the owner: which drive holds the data, the time source, existing shadow copies and where shadow storage can go, the antivirus product.
