# Trial box deploy for the 14-night test (2026-12-04): first real install, gates G4 and G6

Box `innoviztawinserver2016` (host name `innovizta-server`, Windows Server 2016, build 14393, not a domain controller). Branch `trial-14night` from `aam-rclone-go` `45bbd4d`. Install time 07:40 IST. No secret is written in this file.

**Owner rule (2026-12-04): never delete logs or evidence on the trial box** (install reports, setup logs, program and run logs, the change-script log, anything made for the test). Scratch items are copied, not deleted, to `C:\aam_trial_evidence`. The only deletion is the answers file, which `aam` deletes itself.

## Result in one table

| Item | Result |
|---|---|
| Installer | `AAMBackupSetup-2.0.0.exe`, SHA-256 `9D76A5531561B90DEA78287FE3957AD6FFCFBAB8C120725FE9ABB6DFD23E4528` (dev PC and box equal). Release build (no `testseams`). |
| Silent install | Exit code 0. Report: cloud probe ok, 0 warnings. Answers file deleted by `aam.exe`. |
| Service | `AamBackup`: LocalSystem, Automatic (delayed), running; recovery restart 60 s, 300 s, 900 s, reset 86400 s. |
| Watchdog | Task `\AAM\Watchdog` as SYSTEM, ran at 07:50:20, result 0, `watchdog_state.json` written. |
| Doctor (as SYSTEM) | 28 pass, 3 warn, 1 fail (`secrets`: smtp_password missing, expected), 2 skipped. |
| Dashboard | https://10.10.153.208:8443 (and `https://innovizta-server:8443`) works from the dev PC; login with the admin password. |
| Bucket versioning | **On** (report only). |
| First backup | NAS run 1 and cloud run 2: both `SUCCESS`, 278 files, 367,605,760 bytes each; `rclone check` 0 differences. |

## Steps, commands, outputs

All helper scripts are in `tools/trial/` (kept; copies are in `C:\aam_trial_evidence\deploy_files` on the box). Scripts reached the box with `scp` and ran as `powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File <script>` over ssh; `tools/harness/box_ps.sh` is fine for short scripts only.

1. **Build.** `.\tools\build.ps1 -Installer` in the worktree (pinned `rclone.exe` v1.76.0 copied from the main checkout, SHA-256 `ACD80683...A623`). Copied to `C:\v2trial_stage` with `scp`; `Get-FileHash` matched; `Unblock-File` (it had no Zone.Identifier stream).
2. **Test source** (`tools/trial/make_source.ps1`): `E:\v2trial_source\FY26-27` (275 files) and `FY25-26` (9 files), 284 files, 358 MB (the 300 MB aim was overshot by the extra files). Twelve client folders with six sub-folders each, mixed sizes (5 files of 22 to 48 MB), Malayalam folder and file names, a 250-character name, `&`, `#`, `%`, `(`, `)`, an accented name, leading and double spaces, and a hidden Office lock file `~$Final Accounts 2026-27.xlsx` (165 bytes). Daily churn: `tools/trial/daily_change.ps1` (copied to `C:\v2trial`), task `\AAMTrialChurn` at 11:00 and 16:00 as SYSTEM (`register_churn_task.ps1`), about 3 MB per run: adds 2 files, appends to 2 workbooks, renames one, deletes the oldest beyond 8, all in `FY26-27\Daily Work`. It logs each action to `C:\v2trial\churn.log`. It ran once by hand at 07:38.
3. **Answers file** (`tools/trial/make_answers_on_box.ps1`, no secrets in the script): the admin password was piped over ssh stdin; the rest came from the old install read-only (non-secret settings from `config.toml`, the GCS key and NAS password decrypted in memory from `secrets.dpapi`). The file was written to `C:\v2trial_secure` (ACL: Administrators and SYSTEM only) and never to the dev PC. Keys: `firm_name`, `source_mode=fy`, `source_path`, `cloud_bucket`, `cloud_prefix=v2trial`, `smtp_username`, `sender`, `alerts`, `reports`, `gcs_key_json`, `admin_password`, `nas_path=\\DESKTOP-N7II2M6\aam_nas\v2trial`, `nas_username`, `nas_password`, `nas_shutdown_after_backup=false`. No `smtp_password`: **install does not refuse without it** (only `doctor` reports FAIL on `secrets`). The NAS folder `C:\AAM_NAS\v2trial` was created on the dev PC first.
4. **Install** (`tools/trial/run_install.ps1`): `Start-Process C:\v2trial_stage\AAMBackupSetup-2.0.0.exe -Wait -PassThru -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/ANSWERS=C:\v2trial_secure\answers.json','/LOG=C:\v2trial\setup.log'`. Setup log: `aam.exe install exit code: 0`; report `C:\ProgramData\AAM\install-report-20261204-074010.txt` (steps elevation, answers, account, acl, secrets, probes, config_db, dashboard_password, windows_objects, start_service all `done`; NAS accepted the login; a wake-on-LAN MAC of the NAS was detected and printed, not stored). Checks: `tools/trial/verify_install.ps1`, `verify_install2.ps1`, `doctor_as_system.ps1`.
   - `config.toml` holds no secret (searched for `private_key`, `BEGIN `, `password`, the admin password). Defaults applied: cloud `daily 23:00` for 7 h, NAS `daily 23:00` for 3 h, `weekly_audit = ''`.
   - `C:\ProgramData\AAM` ACL: Administrators and SYSTEM full, nothing else. Install folder `C:\Program Files\AAM Backup` has `aam.exe`, `rclone.exe`, licences, `unins000.*`. Port 8443 listens on `::`.
   - **The old service registration.** `AamBackup` was Disabled, account `.\AamBackupSvc`, no recovery. After install: **LocalSystem, Automatic (delayed start), binary path rewritten (quoted) to the new `aam.exe`, recovery restart/restart/restart (60 s, 300 s, 900 s), reset 86400 s, running.** So a Disabled leftover is silently enabled and started, and its old login is dropped (the local user `AamBackupSvc` itself stays). The old `\AAM\Watchdog` task (Disabled) was replaced by the new one (Ready, SYSTEM, runs `aam.exe watchdog`). `\AAM Seed Test Files` stayed Disabled. The other six old services stayed Disabled. The three old firewall rules remain; doctor finds the 8443 rule. The `*_pre_v1_20261204` folders were only read.
5. **Dashboard** (curl from the dev PC): `/` answers 303 to `/login?next=%2F`; the login form takes only a password field. Certificate: self-signed, `CN=innovizta-server`, SAN `DNS:innovizta-server, IP:10.10.153.208`, valid 2026-12-04 to 2036-12-04, so a browser shows a warning once (use `curl -k`). The name `innovizta-server` resolves from the dev PC. Admin login returned 303 to `/status`. Pages: Status (all current, "Last 30 nights" strip), Runs (the two manual runs, Completed), Decisions, Restore, Reports, Settings.
6. **Bucket versioning (report only, nothing changed).** doctor skips `gcs_bucket_settings` (the key cannot read bucket settings by that call), and rclone 1.76 has no GCS option to list old versions, so `tools/trial/check_versioning.ps1` minted a token in memory and did GET calls only. Result: **`versioning.enabled = true`**; `objects.list?versions=true` under `v2trial/` shows 3 noncurrent copies (the install probe, the doctor probe and an old write test); soft delete `retentionDurationSeconds = 0`; uniform bucket-level access on. **Lifecycle differs from RUNBOOK section 3**: (a) Delete when 2 newer versions exist (`numNewerVersions: 2`; P34 and P74 say no version-count rule); (b) Delete at 92 days since noncurrent (RUNBOOK says 90); (c) SetStorageClass COLDLINE one day after a STANDARD object turns noncurrent; (d) SetStorageClass ARCHIVE for any object at age 365 days (live files go cold; the RUNBOOK says Standard); (e) abort incomplete uploads at 7 days. This is the old demo bucket's setup, not the client's. Decide whether the 14-night test needs it changed (not changed).
7. **First backup** (`tools/trial/first_backup.ps1`; output in `C:\v2trial\first_backup_*.out`, UTF-16 because of PowerShell redirection). `aam run backup --target nas|cloud` only queued rows 1 and 2 ("The service starts it within a minute"). The service ran them: NAS 07:42 to 07:43, cloud 07:43 to 07:44, each with a snapshot of `E:` made and released. The destinations were clean, so **no hand upload and no `adopt_target` was needed**: the first run wrote the marker; doctor then showed `gcs_access: marker present and matches the adopted target` and `first_upload` PASS. Counts: NAS folder `FY26-27` 278 files, 350.6 MB; cloud `v2trial/FY26-27` 278 objects, 350.576 MiB (367,605,760 bytes), equal. The source has 279 files: the one not copied is the Office lock file, by design (`OfficeTempExcludes` `~$*`). `rclone check E:\v2trial_source\FY26-27 -> cloud --one-way --exclude ~$*`: 0 differences, 278 matching. The NAS list matched the source name by name and size (Malayalam and accented names included). `FY25-26` was **not** copied to either destination (see problem 2). Mail: both runs `SUCCESS`, so none was due; the `notifications` table has two `EVENTLOG` rows; no held mail. A failure before the SMTP password is set would be held.
8. **Left running.** Service and tasks only; nothing attached. First scheduled night: 23:00 tonight (NAS, then cloud). Nothing was rebooted.

## Problems and observations

1. **Doc error (fixed):** RUNBOOK said the silent install was not yet run and had no working command; the working command and three new notes are in section 6.
2. **Possible bug, status page.** The Status page lists a "Whole drive (E:\v2trial_source): Protected" line next to "FY26-27 (this year)" although `source_mode` is `fy`, and says "FY25-26: retired on 4 Dec 2026, backup kept" although FY25-26 was never backed up to either destination (destination listings above). A year folder that exists at first install after its deadline is retired without ever being copied, and the page claims otherwise. Needs a decision: is that intended for a first install (P111 says staff do not use the old year after 1 April), and the wording should then not say "backup kept". Not changed.
3. **`aam status` prints only `DB schema version: 5`.** Little to read in the morning; the dashboard and the database copy are used instead.
4. **A Disabled leftover service is re-enabled and started by install** (see step 4). Fine for this box; a client with an old disabled install should be told.
5. **Bucket lifecycle** differs from RUNBOOK (step 6).
6. rclone 1.76 cannot list noncurrent GCS versions; a restore of an older cloud version has to go through the Cloud Console or the JSON API (relevant to the "restore once from the cloud" proof).
7. `aam doctor` warns `database: no database backup younger than 3 days` on a new install (clears with maintenance), `network_address: DHCP` (the box has no fixed IP), and `watchdog_task: never run` right after install (cleared 07:50).
8. Over ssh, inline commands with `\v2...` paths and `&` break (PowerShell is the default shell); scripts by `scp` work. A `Start-Process` with a quoted argument also did not start (no output file), so long jobs were run as a plain foreground ssh call.

Other environment notes: the NAS probe printed the dev PC's MAC `6C:4B:90:25:70:5F` with broadcast `10.255.255.255` (wake-on-LAN stays off, P146). The box clock agreed with Google (skew 0 to 1 s).

## Where to look (no ssh or Claude session is needed for the test to run)

| What | Where |
|---|---|
| Program log (JSON lines, one file a day) | `C:\ProgramData\AAM\logs\aam-<yyyy-mm-dd>.jsonl` |
| Flow trace (steps with start/end edges) | `C:\ProgramData\AAM\trace\<yyyy-mm-dd>.jsonl` |
| Run logs (rclone output per pass) | `C:\ProgramData\AAM\run_logs\` |
| Commands the program ran (argv, exit, duration) | `C:\ProgramData\AAM\run\commands.jsonl` |
| Heartbeat | `C:\ProgramData\AAM\run\heartbeat` (rewritten every 30 s or so) |
| Watchdog state | `C:\ProgramData\AAM\run\watchdog_state.json` (task `\AAM\Watchdog`, every 10 minutes) |
| Install report, setup log | `C:\ProgramData\AAM\install-report-20261204-074010.txt`; `C:\v2trial\setup.log` |
| Database | `C:\ProgramData\AAM\aam.db` (with `-wal`, `-shm`): tables `runs`, `incidents`, `notifications` (mail outbox: kind, audience, outcome; how a held mail shows there is not yet seen, read the outcome column), `snapshots`, `skipped_paths`, `decisions`, `config_changes`, `settings` |
| Settings (no secrets) | `C:\ProgramData\AAM\config.toml`; secrets in `secrets.dpapi` (machine scope) |
| Windows event log | source `AamBackup` (Application) |
| Dashboard | `https://innovizta-server:8443` or `https://10.10.153.208:8443`, self-signed certificate (accept the warning); admin password: see owner |
| NAS destination | `\\DESKTOP-N7II2M6\aam_nas\v2trial` = `C:\AAM_NAS\v2trial` on the dev PC (`FY26-27`, `_versions`, marker `.AAM_TARGET_MOUNTED`) |
| Cloud destination | bucket `aam-backup-demo-innovizta`, prefix `v2trial/` (marker `.AAM_TARGET_MOUNTED`) |
| Test source | `E:\v2trial_source` (`FY26-27`, `FY25-26`) |
| Daily change task and log | scheduled task `\AAMTrialChurn` (11:00 and 16:00, SYSTEM); log `C:\v2trial\churn.log` (one line per add, edit, rename, delete, and `done` or `ERROR`) |
| Evidence copies | `C:\aam_trial_evidence\` (never delete): `deploy_files`, doctor output, and one dated folder per `tools/trial/snapshot_evidence.ps1` run (database copy, logs, trace, run logs, churn log, doctor, `db_dump.txt`). Take one each morning. |

Tools to read the evidence: `tools/trial/snapshot_evidence.ps1` (copies and dumps, deletes nothing), `tools/trial/doctor_as_system.ps1` (doctor as the service account; task `\AAMTrialDoctor`), `tools/trial/check_cloud.ps1` (counts and `rclone check` against the bucket), `tools/trial/check_versioning.ps1`.

### Morning check (about five minutes)

A good night: 
1. Service `AamBackup` Running; heartbeat file under 2 minutes old; `\AAM\Watchdog` last result 0 and `last_heartbeat_at` recent.
2. Dashboard Status says "Yes. All backups are current", and tonight's square for both destinations is Completed. In `runs` there are two new `backup` rows with trigger `scheduled`, `scheduled_for` about 23:00, `status SUCCESS`, `mode SYNC`; both end before 06:00 (the first nightly run shows how long they take).
3. No new row in `incidents`; `notifications` has only `EVENTLOG` rows (or mails sent; with no SMTP password mails are held and a mail-not-sending notice shows, expected until the password is set).
4. `churn.log` has two `done` lines for yesterday and no `ERROR`. The NAS folder and the bucket prefix contain yesterday's added and renamed files; deleted files are under `_versions\<year>\<run time>` on the NAS. Counts: `check_cloud.ps1` shows 0 differences.
5. `doctor_as_system.ps1`: the only FAIL may be `secrets` (until the password is set). Take the evidence snapshot.
6. **Mon 2026-12-07, 08:00 (T8, P250):** the weekly report mail arrived on both lists (alert list and report list). Check before leaving for the client.

A bad night: a run with `FAILED`, `MISSED` or `PARTIAL`, an open incident, a heartbeat older than 10 minutes, or the first night having no new rows at all (look in the program log for `clock`, `enqueue`, and `AAM-` codes).
