# Install day checklist (one page)

For the owner and the staff doing the install by remote desktop. Do the steps in order and tick each one. Detail is in `RUNBOOK.md` (linked, not repeated); what the client must provide is in `CLIENT_PREREQUISITES.md`. **Version 1 is not released until the gates say so (`V1_READINESS.md`). Do not start before.** Items marked *not yet shown* have not run on a real machine.

## A. Before the day

- [ ] **Access.** Administrator login by remote desktop; an elevated PowerShell opens. The server is on and stays on for the night (P228).
- [ ] **Survey answered**, all 11 items (`CLIENT_FOLLOWUP_SURVEY.md`, with its "pre-filled from the client report" table). Nothing open that blocks install: time source (item 1), shadow storage (4, 6, 7), antivirus (9).
- [ ] **Year folders done** (`CLIENT_YEAR_FOLDERS_GUIDE.md`; survey item 11 shows the top-level list). Year folders sit in the drive root, one per year, one naming style. Old years in one `Archive` folder. If not done, stop: year folders required (P241).
- [ ] **Old AAM install moved aside:** `%ProgramData%\AAM` and `C:\Program Files\AAM Backup` renamed `*_pre_v1_<date>` if they exist (`CLIENT_PREREQUISITES.md`, "An older AAM Backup install").
- [ ] **Proof 5 not yet needed;** it is step J (P235).
- [ ] Installer copied to the server; its SHA-256 matches the build's; unblocked (`RUNBOOK.md` section 6).
- [ ] Pen drive, ready for the secrets (step N).

## B. Free space and shadow storage (`RUNBOOK.md` section 1)

- [ ] Free space now on every drive. The data drive had about 52 GB free in June: enough for the program (it reads a snapshot) but tight for anything else.
- [ ] Record `vssadmin list shadowstorage` and `vssadmin list shadows` **first**. Lose no existing shadow copy.
- [ ] Place shadow storage for the data drive on **another drive**, with a size cap (P175). The report's other drive has the room; confirm which drive holds the AD database (survey item 6) and keep away from it. The cap: about 1 GB per GB overwritten during a run, at least 300 MB. Record the cap chosen.
- [ ] VSS service not Disabled; time zone India; update restarts not between 23:00 and 06:00 (P60).

## C. Bucket (`RUNBOOK.md` section 3; P205, P206)

- [ ] Client's Google project: billing on, budget alert, our Google account granted Storage Admin for today (P228d).
- [ ] New empty bucket for this backup only. Public access prevention on, uniform access on, class Standard.
- [ ] `gcloud storage buckets update gs://<bucket> --versioning --lifecycle-file=docs/gcs_lifecycle.json`. Soft delete **off**.
- [ ] `describe` shows versioning on, the lifecycle, soft delete off. **Nothing in the program checks this (P206).** Do not go on without it.
- [ ] Service account with object access to this bucket only; key file made.

## D. Hand first upload (P194, P196, `RUNBOOK.md` section 6 last items)

About 366 GB. Needed because the client's data is large; for small data skip to E.

- [ ] Copy **each year folder** to the NAS folder and the bucket, in one continuous run, with rclone, under **exactly the source folder's name** (same capitals and spaces; `FY26-27` is not `FY 26-27`). Another name makes the first night copy the year again.
- [ ] **Not written yet:** the docs have no exact rclone command and no time estimate; the office upload speed is not measured. Write and try the command first (a small folder, lab bucket). *Not yet shown.*
- [ ] The `Archive` folder is uploaded once by hand, outside the program (P178).
- [ ] After the install (step E), run one backup per destination; it stops at the destination check. Accept: `aam decide adopt_target --target nas`, then `--target cloud`.

## E. Install with the wizard (`RUNBOOK.md` section 6, "Wizard"; *not yet shown*, the silent install is)

Answers, in page order: firm name; bucket and folder in the bucket (empty folder = bucket root); **source folder: the data drive chosen here (P234), for example the one the client confirmed**; source layout **year folders** (the default, P213); key file; mail account, app password, sender; alert list (**with our support address**) and report list; dashboard admin password (10 or more characters) and optional viewer; NAS path, user, password, "shut down after backup" (off unless proof 5 passed); NAS wake MAC and broadcast (both or neither). Schedules are not asked: 23:00 is the default (P193).

- [ ] NAS user entered as `NASNAME\user` (the NAS computer name, for example `nas-server\aambackup`), never a bare `aambackup` (Windows error 1312, F-7). With a bare name the program uses `<host of the NAS path>\user`; with an IP address in the NAS path that form is not yet shown to work.
- [ ] Install report read, every `!!! WARNING` block explained (`%ProgramData%\AAM\install-report-<time>.txt`). A failed check does not stop the install (P197).
- [ ] Report line `long_paths: done` or `unchanged` (P245: Windows long paths enabled). `warning` means the registry write failed: set `HKLM\SYSTEM\CurrentControlSet\Control\FileSystem\LongPathsEnabled = 1` by hand; backups work without it.
- [ ] Service `AamBackup` runs as LocalSystem, automatic (delayed); task `\AAM\Watchdog` present.
- [ ] Answers file gone; key file deleted from the server; no other copy of secrets.

## F. Doctor

- [ ] `aam doctor` as the service account (SYSTEM task, `tools/trial/doctor_as_system.ps1`): **0 fail.** Expected warnings: no database backup yet; network address if DHCP. Row `long_paths` PASS; row `nas_connect` names the NAS login as used (`NASNAME\user`).

## G. Mail test (`RUNBOOK.md` section 4)

- [ ] `aam mail-test`: arrives on both lists, not in spam. Alert, resolved and report mails through Gmail: *not yet shown*.

## H. Dashboard login from another PC

- [ ] From a staff PC: `https://<server>:8443`, accept the certificate warning once, log in as admin. Status page readable.

## I. First backups (small data only; large data: step D)

- [ ] `aam run backup --target nas`, then `--target cloud`; both end SUCCESS. (After a hand upload: the adopt step of D.) `aam doctor` row `first_upload` is PASS.
- [ ] A changed file backed up twice: the old copy appears as an older version in the bucket ("Show deleted data").

## J. Proof 5: NAS wake and shutdown (P228b, P235: last, just before go-live)

- [ ] On the real NAS: Wake-on-LAN from full shutdown, login as the program's service account (no error 1312), backup, then remote shutdown after the backup. NAS off again afterwards. Fallback (BIOS wake timer, scheduled shutdown) set. *Not yet shown on any real hardware.* If it fails, go live with the NAS left on and the shutdown setting off, and tell the owner.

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
