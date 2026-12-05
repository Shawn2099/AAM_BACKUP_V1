# Install day checklist (one page, AAM Backup 2.1)

For the owner and the staff doing the install by remote desktop. Do the steps in order and tick each one. Detail is in `RUNBOOK.md` (linked, not repeated); what the client must provide is in `CLIENT_PREREQUISITES.md`. **This is the pilot install (P249, Mon 2026-12-07); final version 1 follows the 14 nights as an upgrade. Do not start before the pilot gates are read with the owner (`PILOT_PLAN.md` section 5).** Record the pilot build's commit and the installer's SHA-256 here before the day: commit `________`, SHA-256 `________`. Items marked *not yet shown* have not run on a real machine.

**First copies (P250):** the old archive is uploaded by hand, outside the program (step D). The current FY folder(s) are taken up by the program itself to the NAS and the cloud on its first nights; it makes the year marker. The first cloud copy may take days (step M).

## A. Before the day

- [ ] **Access.** Administrator login by remote desktop; a PowerShell window run as administrator opens. The server is on and stays on for the night (P228). Long copies and installs: **disconnect the remote desktop session, never sign out** (signing out ends the copy), or run the copy as a one-shot SYSTEM scheduled task.
- [ ] **The top-level FY folders exist at the source root** (the client moved the data, P249), in one naming style, and the current year's folder holds the live work. Date of the move, who did it, and that Tally was opened after it are written here: `________`. If not: **stop, no install.**
- [ ] **Client NAS test.** Before install: `Test-NetConnection <nas> -Port 445`, then `net use \\<nas>\<share> /user:NASNAME\user` from a PowerShell window run as administrator, then `net use \\<nas>\<share> /delete`. After install: `aam doctor` row `nas_connect` is the test of the client's NAS, with the login named as `NASNAME\user`. If the test fails: stop.
- [ ] **Both the wizard values and the fallback answers file are ready:** the wizard values (step E table) filled in on paper, **and** a filled silent-install answers file (from `docs/answers.sample.json`; format: `RUNBOOK.md` section 6, "Answers file") kept **on the pen drive only**, never in the repo and never on the server until it is needed. `aam install` zeroes and deletes the file when it reads it, so the master copy stays on the pen drive. The fresh wizard rehearsal is after the pilot (P251).
- [ ] **Survey answered**, all 13 items (`CLIENT_FOLLOWUP_SURVEY.md`, with its "pre-filled from the client report" table). Nothing open that blocks install: time source (item 1), shadow storage (4, 6, 7), antivirus (9).
- [ ] **Year folders in the agreed layout** (`CLIENT_YEAR_FOLDERS_GUIDE.md`; survey item 11 shows the top-level list). Year folders sit in the drive root, one per year, one naming style. Old years in one `Archive` folder.
- [ ] **Old AAM Backup install moved aside:** `%ProgramData%\AAM` and `C:\Program Files\AAM Backup` renamed `*_pre_v1_<date>` if they exist (`CLIENT_PREREQUISITES.md`, "An older AAM Backup install").
- [ ] **Proof 5 not yet needed;** it is step J (P235).
- [ ] **Install pack on the server** (all in a folder only Administrators and SYSTEM can open, for example `C:\aam_stage\`): the setup exe and its SHA-256 (matches the build's; unblocked, `RUNBOOK.md` section 6); the standalone pinned `rclone.exe` v1.76.0 (SHA-256 `ACD80683E23151E93BBE0D6FFA74D26E542EC510332F630BEECB9944F8D1A623`); `gcs_lifecycle.json` (from `docs/`); the wizard values on paper (the answers file stays on the pen drive until the fallback needs it); the doctor script `tools/client/doctor_as_system.ps1`; this checklist.
- [ ] **Release record:** the setup exe's SHA-256 and the commit are written down; after install `aam version` shows that commit (the build stamps it).
- [ ] Pen drive, ready for the secrets (step N). **Name who brings the pen drive, and how the key file reaches the server** (pen drive or another way), before the day. The key goes to `C:\aam_stage\gcs-key.json` (Administrators and SYSTEM only), never to the data drive, and is deleted afterwards.

## B. Free space and shadow storage (`RUNBOOK.md` section 1)

- [ ] Free space now on every drive. The data drive had about 52 GB free in June: enough for the program (it reads a snapshot) but tight for anything else.
- [ ] Record `vssadmin list shadowstorage` and `vssadmin list shadows` **first**. Lose no existing shadow copy.
- [ ] Place shadow storage for the data drive on **another drive**, with a size cap (P175): `vssadmin add shadowstorage /for=D: /on=E: /maxsize=<N>GB` (data drive and target drive as the client's report shows; replace `<N>`). **If `vssadmin list shadowstorage` already shows an association for `D:`, stop and ask the owner; never delete or shrink it.** The cap figure is the owner's call. Confirm `E:` does not hold the AD database (survey item 6). The cap: about 1 GB per GB overwritten during a run, at least 300 MB. Record the cap chosen.
- [ ] VSS service not Disabled; time zone India; update restarts not inside the night window (23:00 to 06:00 unless changed, P60, P261).
- [ ] **Clock check (P271, issue #67).** The server clock is within 1 minute of true time: `w32tm /stripchart /computer:time.windows.com /samples:3 /dataonly`, or the `aam doctor` clock row. **Repeat it in late December (by about 2026-12-28), before the 1 January FY folder step:** a clock 5 to 60 minutes off disturbs next-year folder creation and the deadline hold (#39).
- [ ] **`aam check` (I2 #105):** from a PowerShell window run as administrator, `aam check --answers <file>` (or the wizard's check page). Read every line: FAIL means fix it before install, WARN means read it. Exit 0 only means the checks ran. Exit codes: `RUNBOOK.md` section 6, "Check before you install".

## C. Bucket (`RUNBOOK.md` section 3; P205, P206)

- [ ] Client's Google project: billing on, budget alert, our Google account granted Storage Admin for today (P228d).
- [ ] New empty bucket for this backup only. Public access prevention on, uniform access on, class Standard.
- [ ] `gcloud` runs from **our PC or Cloud Shell**, never on the client's server. `gcloud storage buckets update gs://<bucket> --versioning --lifecycle-file=docs/gcs_lifecycle.json`, then soft delete **off**: `gcloud storage buckets update gs://<bucket> --clear-soft-delete`.
- [ ] `describe` shows versioning on, the lifecycle, soft delete off. **Nothing in the program checks this (P206).** Do not go on without it.
- [ ] Service account with object access to this bucket only; key file made.

## D. The old archive by hand; the current year by the program (P250, P178, P194)

**Decision P250:** only the old archive (older years) is uploaded by hand, outside the program, before or after the install, in the client's time. The **current FY folder(s) are not hand-uploaded and not adopted**: the program makes the year marker and does the first copy to the NAS and the cloud on its first nights. The hand-upload-and-adopt route of `RUNBOOK.md` section 6 ("The first full upload", "Exact hand-upload commands") is not part of the pilot; it stays there for later use.

- [ ] **Archive by hand** (only if the client wants it on the NAS and in the bucket): the `Archive` folder goes to its **own NAS folder and bucket prefix, outside `nas_path` and `cloud_prefix`** (the commands in `RUNBOOK.md` section 6, same copy and check lines). Stage `C:\aam_stage\` (Administrators and SYSTEM only) with the pinned `rclone.exe` v1.76.0 (check its SHA-256 against the build's) and the key file at `C:\aam_stage\gcs-key.json`. NAS user written `NASNAME\user`. Speed test done (survey item 12); office hours: `--bwlimit`. After the NAS copy: `net use \\host\share /delete`. After the cloud copy: delete the key file. Later changes inside the archive are not backed up (P178).
  - **Where the hand-uploaded old archive goes:**
    - Cloud: a separate top-level folder in the bucket, e.g. `<bucket>/old-archive/`, never equal to `cloud.prefix` and never named like a year folder; a separate bucket is cleanest. The program syncs `<bucket>/<prefix>/<FY folder>` and deletes extras only inside that.
    - NAS: a sibling folder outside `nas.path`, e.g. `\\NAS\share\OldArchive`; never inside `nas.path`, never named `_versions` (the program writes `<nas.path>\<FY>` and `<nas.path>\_versions`).
    - The bucket lifecycle rules (`docs/gcs_lifecycle.json`) apply to the whole bucket: upload the archive once (re-uploading creates old versions that are deleted after 92 days or 2 newer versions); after 365 days objects move to the ARCHIVE storage class (cheaper to keep, costlier to read). Live objects are never deleted.
    - Never switch to whole-folder mode with an archive inside the program's destination root (whole mode syncs the root).
- [ ] **Do not touch the current year's folder(s)** on the destinations, and do not copy them by hand. Install may go ahead with empty destinations for them: the program does the first copies.
- [ ] **Tell the client (and write it in the notes):** the first cloud copy of the current year may take days (about 8 h at 100 Mbit/s up to about 81 h at 10 Mbit/s for the whole 366 GB drive, of which the current year is a share; survey item 12). The NAS copy is faster. Until the first copies finish, nights stopped by the time limit during the first upload show "Not yet: the first upload is still running" with bytes done, raise no incident and send no mail or morning "backup overdue" mail. Real failures (files that could not be copied, guard blocks, a server that did not run for 2 nights) still alert. Test: `TestPilot_FirstUploadNightsQuietThenSuccess` (`v2/internal/core/runner/first_upload_nights_test.go`). Office hours are not limited (no bandwidth change, P249).
- [ ] **Tell the client (P253), in these words:** on the night of 1 April the program makes a final backup of last year's folder and then stops backing it up. Any change to last year's folder after that is NOT backed up, and there is no warning. Save new work in the new year's folder. If you must change last year's files after 1 April, tell us first.
- [ ] **Tell the client (one line):** do not save work in next year's folder before 1 January (or the date set in Settings); files saved there earlier are not backed up until then.
- [ ] After the first night, step I and L: both destinations show the current year, no second folder for a year, `aam doctor` row `first_upload` passes when the copy is done.

## E. Install with the wizard (`RUNBOOK.md` section 6, "Wizard"; `WIZARD_REHEARSAL.md`; the client install uses the wizard, P250; *not yet shown on a machine: the client install is its first fresh run*)

Run `AAMBackupSetup-<version>.exe` as administrator in the remote desktop session, on a machine with no `%ProgramData%\AAM\config.toml` (if there is one, setup upgrades and shows no pages). The pages and the values to enter (placeholders; passwords are on the pen drive, never on paper in this file). What the wizard cannot set (schedules, mail server, dashboard address, NAS keep period) takes the program's defaults (P193) and is changed on the dashboard afterwards.

| Screen | Field | Enter |
|---|---|---|
| Firm and cloud | Firm name | the client's firm name |
| | Cloud bucket name | `<bucket>` from step C |
| | Folder inside the bucket | empty (bucket root), or `<prefix>` |
| Source folder | Folder | the data drive root, `D:\` for the client; **never a year folder** |
| Source layout | **FY mode** | **Year folders only** (default, P213). The client starts in year-folder mode (P249); the whole-folder option stays in the wizard (P248) but is not used |
| Cloud key | Key file | `C:\aam_stage\gcs-key.json` |
| Mail account | Account, app password, sender | the Gmail account; the app password; sender empty |
| Mail recipients | Alerts, Reports | alerts: client contact **and our support address**; reports: the report list |
| Dashboard logins | Admin password twice (10 or more characters); viewer optional | from the pen drive |
| NAS | NAS path | `\\NASNAME\share\folder` (starts with `\\`) |
| | NAS user | **`NASNAME\user`**, never a bare name (Win32 1312) |
| | NAS password; shutdown box | the password; **box off** unless proof 5 passed |
| NAS wake-up | MAC and broadcast | **both empty** until proof 5 has passed (step J) |

Schedules are not asked: 23:00 is the default (P193).

- [ ] **Schedules:** keep the default (NAS and cloud both daily 23:00; the NAS runs first) or set the NAS a few minutes before the cloud; never the cloud first (P253).
- [ ] **Financial year > Overlap starts:** default 01-01; set 03-31 if the client wants one year at a time (owner choice per client).

- [ ] NAS user entered as `NASNAME\user` (the NAS computer name, for example `nas-server\aambackup`), never a bare `aambackup` (Windows error 1312, F-7). A bare name is qualified with the NAS computer name; with an IP in the NAS path a bare name is sent unchanged, so give `NASNAME\user`.
- [ ] Install report read, every `!!! WARNING` block explained (`%ProgramData%\AAM\install-report-<time>.txt`). A failed check does not stop the install (P197).
- [ ] Report line `long_paths: done` or `unchanged` (P245: Windows long paths enabled). `warning` means the registry write failed: set `HKLM\SYSTEM\CurrentControlSet\Control\FileSystem\LongPathsEnabled = 1` by hand; backups work without it.
- [ ] Service `AamBackup` runs as LocalSystem, automatic (delayed); task `\AAM\Watchdog` present.
- [ ] **Failure path (wizard fails after writing `config.toml`):** running the setup exe again only upgrades, shows no pages and refuses `/ANSWERS`. Then copy the answers file from the pen drive and run `aam.exe install --answers <file> --quiet --report <file>` directly from a PowerShell window run as administrator (from 2.1 it merges the answers into `config.toml` and replaces the secrets the answers give, P197, P267: settings it does not name keep their values, including dashboard edits; send only the keys to change, because a key given empty clears `cloud_prefix`, `healthcheck_url`, `public_url`, `proxy`, the `nas_*` text keys and the NAS shutdown flag). If no `config.toml` was written, `AAMBackupSetup-<version>.exe /VERYSILENT /SUPPRESSMSGBOXES /ANSWERS=<file>` also works. File format: `RUNBOOK.md` section 6, "Answers file".
- [ ] Answers file gone (also the fallback copy); key file deleted from the server (`C:\aam_stage\gcs-key.json`); no other copy of secrets.
- [ ] Long paths (P245): the installer sets `LongPathsEnabled=1` machine-wide; uninstall does not undo it; a GPO set to Disabled would turn it off. The client is told.

**Hold, abort, remove** (the program never changes source data, except creating next year's folder and the P245 registry value):

- **Hold the nights** (installed, not ready to run): dashboard Settings, set both schedules to `manual`. Read live; no restart needed.
- **Abort** (stop everything now): `Disable-ScheduledTask -TaskPath '\AAM\' -TaskName Watchdog; Stop-Service AamBackup; Set-Service AamBackup -StartupType Disabled`.
- **Remove:** `& "C:\Program Files\AAM Backup\aam.exe" uninstall --keep-data`.
- **Abort points:** after B; after E before the first night. After the first copies have started, hold the nights instead and call the owner.

## F. Doctor

- [ ] `aam doctor` as the service account (SYSTEM one-shot task: run `tools/client/doctor_as_system.ps1` from the install pack; output in `%ProgramData%\AAM\doctor_system_<time>.txt`; the task removes itself): **0 fail.** Expected warnings: no database backup yet; network address if DHCP. Row `long_paths` PASS; row `nas_connect` names the NAS login as used (`NASNAME\user`).

## G. Mail test (`RUNBOOK.md` section 4)

- [ ] **Send test email** (`aam mail-test`; the button of that name is on the dashboard under Settings, section "Check the connections", and on the installer page "Email recipients"): arrives on both lists, not in spam. Alert, resolved and report emails through Gmail: *not yet shown*.
- [ ] **Subject tag:** every email subject starts with one of `[AAM Backup CRITICAL]`, `[AAM Backup ACTION]`, `[AAM Backup WARNING]`, `[AAM Backup INFO]`, `[AAM Backup RESOLVED]` or `[AAM Backup REPORT]`, then the firm name (P277: the program is "AAM Backup" in user text; bare "AAM" is only in fault codes and names). Check the tag on the first mail received.

## H. Dashboard login from another PC

- [ ] From a staff PC: `https://<server>:8443`, accept the certificate warning once, log in as admin. Status page readable.

## I. First backups (the program's own first copies, P250)

- [ ] Start with `aam run backup --target nas`, then `--target cloud`, or wait for 23:00. At this size the first runs may not finish in one night; the dashboard shows "Not yet: the first upload is still running" with bytes done; those nights raise no incident and send no mail or morning "backup overdue" mail (test `TestPilot_FirstUploadNightsQuietThenSuccess`); real failures still alert. `aam doctor` row `first_upload` is PASS when the copy is done.
- [ ] After the first night (read again in step L): no new empty FY folder at the source root (the program must not have made a second folder for a year); `aam status` names the client's folder (not a folder of ours); the NAS file count equals the source's.
- [ ] A changed file backed up twice: the old copy appears as an older version in the bucket ("Show deleted data").

## J. Proof 5: NAS wake and shutdown (P228b, P235: last, just before go-live)

- [ ] **Wake-on-LAN proof on the client's NAS (the first real NAS).** On that NAS: Wake-on-LAN from full shutdown, login as the program's service account (no error 1312), backup, then remote shutdown after the backup. NAS off again afterwards. Fallback (BIOS wake timer, scheduled shutdown) set. *Not yet shown on any real hardware; this install is its first real NAS.* If it fails, go live with the NAS left on and the shutdown setting off, and tell the owner.
- [ ] **Switch on after the proof:** Settings: NAS MAC, broadcast and shutdown after backup on; then Settings, Restart (they take effect after a restart, P227); one run; the NAS is off afterwards.

## K. Go-live and first night

- [ ] Server stays on and is not restarted between 22:30 and 06:00. NAS reachable or wakeable at 23:00.
- [ ] Pen drive (step N) done. Defender scan of the install folder (proof 18, *not yet shown*).

## L. The morning check (`CLIENT_PREREQUISITES.md`, "The next morning")

- [ ] `AamBackup` Running; heartbeat under 2 minutes old; watchdog last result 0.
- [ ] Dashboard Status: all current. Runs page: NAS and cloud runs from about 23:00, both done before 06:00. Both destinations (NAS and cloud) show SUCCESS.
- [ ] No alert email, no open problem.
- [ ] A file changed yesterday is on the NAS and in the bucket; a deleted one is under `_versions\<year>\<run time>` on the NAS.
- [ ] NAS off again, if the program wakes and shuts it down.
- [ ] `aam doctor` as SYSTEM: no FAIL. `aam status` shows each destination's last run.
- [ ] After the first weekend: the weekly check ran (NAS Saturday, cloud Sunday). After the first Monday: the weekly report arrived.
- [ ] Dashboard button **Verify now** runs a check at any time in the daytime (P86); show the client where it is.

## M. Handover (`CLIENT_PREREQUISITES.md` section 3)

- [ ] Staff told: save everything inside the year folders; never rename, move or delete a year folder, never make a second one; names must not end in a dot or space; close Tally at night; leave the server on at night; do not touch the NAS or the bucket.
- [ ] **Client told: keep the main server's clock right.** An old server's clock battery (CMOS) can fail, and the clock can then jump backwards. The owner recommends a newer server; the old server is still possible. Check the clock (step B).
- [ ] **Client told: turning off the main server for maintenance is fine.** Missed nights are caught up when the server starts again, and shown on the dashboard. **Check on install day** that the dashboard shows the caught-up nights.
- [ ] **Client told: only the admin login can change settings.** Personal user accounts come in 2.1.1 (P276).
- [ ] **Client told in plain words that the first cloud copy may take days** (the nights during it show "Not yet: the first upload is still running" with bytes done, and send no alert or mail for that; real failures still alert), and that the old archive was uploaded by hand and is not changed by the program (P250).
- [ ] Client told what the emails mean (no email = a good night), whom to call (us, for every critical email, every restore, and before moving anything large), and that Server 2016 support ends 13 January 2027.
- [ ] Tell the client in writing that program data outside the year folders (Tally, Access, SQL) is not backed up (P242).
- [ ] Tell the client in writing: the live Tally company must always be inside the current year's folder. At the year split, put the new company in the new FY folder. Tally data in last year's folder is not backed up after 1 April (P253, P275).
- [ ] We know what we watch: alert emails, weekly report, missed nights, NAS free space, bucket billing and settings, email app password.

## N. Keys (`RUNBOOK.md` section 5)

- [ ] Cloud key, NAS login, email app password and admin login on a pen drive kept off the server. The saved copies cannot be read on another machine.

Result: first night SUCCESS on both destinations, signed by the owner. Anything that fails goes to the owner the same day; do not try to repair it on the client's server.
