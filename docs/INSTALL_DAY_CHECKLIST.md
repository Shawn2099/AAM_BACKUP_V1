# Install day checklist (one page)

For the owner and the staff doing the install by remote desktop. Do the steps in order and tick each one. Detail is in `RUNBOOK.md` (linked, not repeated); what the client must provide is in `CLIENT_PREREQUISITES.md`. **Version 1 is not released until the gates say so (`V1_READINESS.md`). Do not start before.** Items marked *not yet shown* have not run on a real machine.

## A. Before the day

- [ ] **Access.** Administrator login by remote desktop; an elevated PowerShell opens. The server is on and stays on for the night (P228). Long copies and installs: **disconnect the remote desktop session, never sign out** (signing out ends the copy), or run the copy as a one-shot SYSTEM scheduled task.
- [ ] **Survey answered**, all 12 items (`CLIENT_FOLLOWUP_SURVEY.md`, with its "pre-filled from the client report" table). Nothing open that blocks install: time source (item 1), shadow storage (4, 6, 7), antivirus (9).
- [ ] **Year folders done** (`CLIENT_YEAR_FOLDERS_GUIDE.md`; survey item 11 shows the top-level list). Year folders sit in the drive root, one per year, one naming style. Old years in one `Archive` folder. If not done, stop: year folders required (P241).
- [ ] **Old AAM install moved aside:** `%ProgramData%\AAM` and `C:\Program Files\AAM Backup` renamed `*_pre_v1_<date>` if they exist (`CLIENT_PREREQUISITES.md`, "An older AAM Backup install").
- [ ] **Proof 5 not yet needed;** it is step J (P235).
- [ ] **Install pack on the server** (all in a folder only Administrators and SYSTEM can open, for example `C:\aam_stage\`): the setup exe and its SHA-256 (matches the build's; unblocked, `RUNBOOK.md` section 6); the standalone pinned `rclone.exe` v1.76.0 (SHA-256 `ACD80683E23151E93BBE0D6FFA74D26E542EC510332F630BEECB9944F8D1A623`); `gcs_lifecycle.json` (from `docs/`); the answers file, or the wizard values on paper; the doctor script `tools/client/doctor_as_system.ps1`; this checklist.
- [ ] **Release record:** the setup exe's SHA-256 and the commit are written down; after install `aam version` shows that commit (the build stamps it).
- [ ] Pen drive, ready for the secrets (step N). **Name who brings the pen drive, and how the key file reaches the server** (pen drive or another way), before the day. The key goes to `C:\aam_stage\gcs-key.json` (Administrators and SYSTEM only), never to the data drive, and is deleted afterwards.

## B. Free space and shadow storage (`RUNBOOK.md` section 1)

- [ ] Free space now on every drive. The data drive had about 52 GB free in June: enough for the program (it reads a snapshot) but tight for anything else.
- [ ] Record `vssadmin list shadowstorage` and `vssadmin list shadows` **first**. Lose no existing shadow copy.
- [ ] Place shadow storage for the data drive on **another drive**, with a size cap (P175): `vssadmin add shadowstorage /for=D: /on=E: /maxsize=<N>GB` (data drive and target drive as the client's report shows; replace `<N>`). **If `vssadmin list shadowstorage` already shows an association for `D:`, stop and ask the owner; never delete or shrink it.** The cap figure is the owner's call. Confirm `E:` does not hold the AD database (survey item 6). The cap: about 1 GB per GB overwritten during a run, at least 300 MB. Record the cap chosen.
- [ ] VSS service not Disabled; time zone India; update restarts not between 23:00 and 06:00 (P60).

## C. Bucket (`RUNBOOK.md` section 3; P205, P206)

- [ ] Client's Google project: billing on, budget alert, our Google account granted Storage Admin for today (P228d).
- [ ] New empty bucket for this backup only. Public access prevention on, uniform access on, class Standard.
- [ ] `gcloud` runs from **our PC or Cloud Shell**, never on the client's server. `gcloud storage buckets update gs://<bucket> --versioning --lifecycle-file=docs/gcs_lifecycle.json`, then soft delete **off**: `gcloud storage buckets update gs://<bucket> --clear-soft-delete`.
- [ ] `describe` shows versioning on, the lifecycle, soft delete off. **Nothing in the program checks this (P206).** Do not go on without it.
- [ ] Service account with object access to this bucket only; key file made.

## D. Hand first upload, before the install (P194, P196, `RUNBOOK.md` section 6 "The first full upload")

About 366 GB on the whole drive; the first upload is the current year folder's share, the `Archive` is separate. Needed because the client's data is large; for small data skip to E.

- [ ] Commands: `RUNBOOK.md` section 6, "Exact hand-upload commands". Written, not yet run at size.
- [ ] Time: speed test at the server done (survey item 12); estimate from the table in `RUNBOOK.md` (366 GB is about 81 h at 10 Mbit/s, 16 h at 50, 8 h at 100; cloud check about 50 s per GB). Office hours: `--bwlimit`.
- [ ] Stage `C:\aam_stage\` (Administrators and SYSTEM only): copy the pinned `rclone.exe` v1.76.0 into it for the upload and check its SHA-256 against the build's. Key file at `C:\aam_stage\gcs-key.json`.
- [ ] Copy **each year folder** to the NAS folder and the bucket, in one continuous run, from the data drive root (`<SRC>:\<Y>`, the client's is `D:`), under **exactly the source folder's name** (same capitals and spaces; `FY26-27` is not `FY 26-27`). Another name makes the first night copy the year again. NAS user written `NASHOST\user`, never a bare name.
- [ ] **Check each copy** with `rclone check` (the two full lines are in `RUNBOOK.md`). Pass: no `+` or `*` line in `C:\aam_stage\check_nas.txt` and `check_cloud.txt`, except files staff changed or held open since the copy; list them (the first nightly sync copies them).
- [ ] After the NAS copy: `net use \\host\share /delete`. After the cloud copy: delete `C:\aam_stage\gcs-key.json`.
- [ ] The `Archive` folder is uploaded once by hand, outside the program (P178), to its **own NAS folder and bucket prefix, outside `nas_path` and `cloud_prefix`**, with the same copy and check lines.
- [ ] **Do not install until both copies passed their check.** Never install with an empty destination unless the program is meant to do the first upload: install sets `first_run` and the empty-root guard adopts an empty destination silently.
- [ ] After the install (step E), for each destination in turn (`nas`, then `cloud`), with the full path, because `aam` is not on PATH: (1) `& "C:\Program Files\AAM Backup\aam.exe" run backup --target nas`: it ends BLOCKED `AAM-DST-10`, and that sends **one critical mail**; warn the client first. (2) `& "C:\Program Files\AAM Backup\aam.exe" decide adopt_target --target nas`: type `ADOPT`. (3) Run (1) again: SUCCESS. Repeat with `--target cloud`.

## E. Install with the wizard (`RUNBOOK.md` section 6, "Wizard"; *not yet shown*, the silent install is)

Answers, in page order: firm name; bucket and folder in the bucket (empty folder = bucket root); **source = the drive root that holds the FY folders (client: `D:\`), never a year folder; never choose "whole folder or drive" in the wizard (P241)**; source layout **year folders** (the default, P213); key file; mail account, app password, sender; alert list (**with our support address**) and report list; dashboard admin password (10 or more characters) and optional viewer; NAS path, user (**`NASHOST\user`, never a bare name**: Win32 1312), password, "shut down after backup" (off unless proof 5 passed); NAS wake MAC and broadcast (both or neither; leave both empty until proof 5 has passed, step J). Schedules are not asked: 23:00 is the default (P193).

- [ ] NAS user entered as `NASNAME\user` (the NAS computer name, for example `nas-server\aambackup`), never a bare `aambackup` (Windows error 1312, F-7). A bare name is qualified with the NAS computer name; with an IP in the NAS path a bare name is sent unchanged, so give `NASNAME\user`.
- [ ] Install report read, every `!!! WARNING` block explained (`%ProgramData%\AAM\install-report-<time>.txt`). A failed check does not stop the install (P197).
- [ ] Report line `long_paths: done` or `unchanged` (P245: Windows long paths enabled). `warning` means the registry write failed: set `HKLM\SYSTEM\CurrentControlSet\Control\FileSystem\LongPathsEnabled = 1` by hand; backups work without it.
- [ ] Service `AamBackup` runs as LocalSystem, automatic (delayed); task `\AAM\Watchdog` present.
- [ ] Answers file gone; key file deleted from the server (`C:\aam_stage\gcs-key.json`); no other copy of secrets.
- [ ] Long paths (P245, built on branch `fix-install-hygiene`): the installer sets `LongPathsEnabled=1` machine-wide; uninstall does not undo it; a GPO set to Disabled would turn it off. The client is told.

**Hold, abort, remove** (the program never changes source data, except creating next year's folder and the P245 registry value):

- **Hold the nights** (installed, not ready to run): dashboard Settings, set both schedules to `manual`. Read live; no restart needed.
- **Abort** (stop everything now): `Disable-ScheduledTask -TaskPath '\AAM\' -TaskName Watchdog; Stop-Service AamBackup; Set-Service AamBackup -StartupType Disabled`.
- **Remove:** `& "C:\Program Files\AAM Backup\aam.exe" uninstall --keep-data`.
- **Abort points:** after B; after D; after E before the adopt step. After adopt, hold the nights instead and call the owner.

## F. Doctor

- [ ] `aam doctor` as the service account (SYSTEM one-shot task: run `tools/client/doctor_as_system.ps1` from the install pack; output in `%ProgramData%\AAM\doctor_system_<time>.txt`; the task removes itself): **0 fail.** Expected warnings: no database backup yet; network address if DHCP. Row `long_paths` PASS; row `nas_connect` names the NAS login as used (`NASNAME\user`).

## G. Mail test (`RUNBOOK.md` section 4)

- [ ] `aam mail-test`: arrives on both lists, not in spam. Alert, resolved and report mails through Gmail: *not yet shown*.

## H. Dashboard login from another PC

- [ ] From a staff PC: `https://<server>:8443`, accept the certificate warning once, log in as admin. Status page readable.

## I. First backups (small data only; large data: step D)

- [ ] `aam run backup --target nas`, then `--target cloud`; both end SUCCESS. (After a hand upload: the adopt step of D.) `aam doctor` row `first_upload` is PASS.
- [ ] After the first night (read again in step L): no new empty FY folder at the source root (the program must not have made a second folder for a year); `aam status` names the client's folder (not a folder of ours); the NAS file count equals the source's.
- [ ] A changed file backed up twice: the old copy appears as an older version in the bucket ("Show deleted data").

## J. Proof 5: NAS wake and shutdown (P228b, P235: last, just before go-live)

- [ ] On the real NAS: Wake-on-LAN from full shutdown, login as the program's service account (no error 1312), backup, then remote shutdown after the backup. NAS off again afterwards. Fallback (BIOS wake timer, scheduled shutdown) set. *Not yet shown on any real hardware.* If it fails, go live with the NAS left on and the shutdown setting off, and tell the owner.
- [ ] **Switch on after the proof:** Settings: NAS MAC, broadcast and shutdown after backup on; then Settings, Restart (they take effect after a restart, P227); one run; the NAS is off afterwards.

## K. Go-live and first night

- [ ] Server stays on and is not restarted between 22:30 and 06:00. NAS reachable or wakeable at 23:00.
- [ ] Pen drive (step N) done. Defender scan of the install folder (proof 18, *not yet shown*).

## L. The morning check (`CLIENT_PREREQUISITES.md`, "The next morning")

- [ ] `AamBackup` Running; heartbeat under 2 minutes old; watchdog last result 0.
- [ ] Dashboard Status: all current. Runs page: NAS and cloud runs from about 23:00, both done before 06:00. Both destinations SUCCESS.
- [ ] No alert mail, no open problem.
- [ ] A file changed yesterday is on the NAS and in the bucket; a deleted one is under `_versions\<year>\<run time>` on the NAS.
- [ ] NAS off again, if the program wakes and shuts it down.
- [ ] `aam doctor` as SYSTEM: no FAIL. `aam status` shows each destination's last run.
- [ ] After the first weekend: the weekly check ran (NAS Saturday, cloud Sunday). After the first Monday: the weekly report arrived.

## M. Handover (`CLIENT_PREREQUISITES.md` section 3)

- [ ] Staff told: save everything inside the year folders; never rename, move or delete a year folder, never make a second one; names must not end in a dot or space; close Tally at night; leave the server on at night; do not touch the NAS or the bucket.
- [ ] Client told what the mails mean (no mail = a good night), whom to call (us, for every critical mail, every restore, and before moving anything large), and that Server 2016 support ends 13 January 2027.
- [ ] Tell the client in writing that program data outside the year folders (Tally, Access, SQL) is not backed up (P242).
- [ ] We know what we watch: alert mails, weekly report, missed nights, NAS free space, bucket billing and settings, mail app password.

## N. Keys (`RUNBOOK.md` section 5)

- [ ] Cloud key, NAS login, mail app password and admin login on a pen drive kept off the server. The saved copies cannot be read on another machine.

Result: first night SUCCESS on both destinations, signed by the owner. Anything that fails goes to the owner the same day; do not try to repair it on the client's server.
