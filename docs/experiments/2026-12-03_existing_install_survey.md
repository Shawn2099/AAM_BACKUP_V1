# Existing install survey, 2026-12-03

Read-only survey of the trial box (innovizta-server, `ssh innoviztawinserver2016`) and this PC (DESKTOP-N7II2M6). No secret value was read into this document. Marks: [obs] observed, [nf] not found / not checked.

## Summary table

| Item | Value | Mark |
|---|---|---|
| Service | `AamBackup`, Auto, Running, PID 6456, runs as `.\AamBackupSvc` | obs |
| Program | `C:\Program Files\AAM Backup\aam.exe`, version 2.0.0 (the Go v2 build, not the old Python v1) | obs |
| Data folder | `C:\ProgramData\AAM` (config.toml, aam.db, secrets.dpapi, logs, run_logs, tls) | obs |
| Source | `E:\`, mode `fy`, folder `E:\FY26-27` | obs |
| Bucket | `aam-backup-demo-innovizta`, prefix empty (FY folders at bucket root), rclone remote `aam_gcs` | obs |
| Cloud schedule | daily 18:00; seed speed limit `08:00,2M 20:00,off`; max 6 h | obs |
| NAS | `\\10.10.151.53\aam_nas`, user `DESKTOP-N7II2M6\aambackup`, host is THIS PC | obs |
| NAS schedule | default `daily 01:00`, max 4 h, versions retention 90 days (not set in config.toml, so defaults) | obs |
| NAS wake / shutdown | wake not configured in v2 (log says `up_already`); `shutdown_after_backup = false` | obs |
| Mail | smtp.gmail.com:587, user and sender `client.test.innovizta@gmail.com`, password stored | obs |
| Dashboard | `0.0.0.0:8443` (HTTPS), owned by PID 6456 | obs |
| Secrets | one file `C:\ProgramData\AAM\secrets.dpapi`, machine-scope DPAPI, holds SMTP password, GCS key JSON, NAS password, session key | obs |
| Credential Manager | trial box: `cmdkey /list` is empty for my session; this PC: no aambackup / NAS entry | obs |
| Old key file (v1) | `C:\AAMBackup\deploy\keys\aam-gcs-key.json`, plain file | obs |
| rclone | `C:\Program Files\AAM Backup\rclone.exe` v1.76.0; no `rclone.conf` seen | partly obs |
| Bucket marker | `.AAM_TARGET_MOUNTED` present (written 2026-12-02 16:57 by aam 2.0.0) | obs |
| Dev PC share | `aam_nas` = `C:\AAM_NAS`, 725 files, 97 MB; only 3.0 GB free on C: | obs |
| Dev PC sleep | AC sleep = never, hibernate = never | obs |

## Trial box

### Service and install [obs]
- Service `AamBackup` ("AAM Backup Service"), image `C:\Program Files\AAM Backup\aam.exe`, account `.\AamBackupSvc`, start Auto, state Running, PID 6456 (heartbeat 2026-12-03 17:58).
- Install folder `C:\Program Files\AAM Backup`: aam.exe (26 MB), rclone.exe, THIRD_PARTY_LICENSES.txt.
- Version 2.0.0 from the service log (`service_start`). File properties have no version resource. I did not run any aam verb.
- Older tree `C:\AAMBackup` is the v1 Python install (config.yaml, flow.py, .venv, deploy\keys). Services AamBackupAgent, AamChaosAgent, AamChaosServer, AamF4Rig, AamPrefectServer, AamWatchdog are all Stopped and Disabled.
- Scheduled tasks on the box (SYSTEM): `AAM Seed Test Files` (daily from 12:00, runs `C:\AAMBackup\tools\seed_daily.py --dest E:\FY26-27 --add 5 --replace 3 --delete 2`) and `aam_lab_e1prep` (running now, `C:\aam_lab\scripts\e1_prep.ps1`). Someone else's lab work is active on the box.
- `C:\ProgramData\AAM` ACL: AamBackupSvc, Administrators, SYSTEM full control.

### Settings, `C:\ProgramData\AAM\config.toml` (secrets masked) [obs]
```
firm_name = 'Abic and Mani'
[source]  mode='fy'  path='E:\'
[fy]      overlap_activate_on='12-31'  old_year_deadline='04-30'
[cloud]   bucket='aam-backup-demo-innovizta'  prefix=''  schedule='daily 18:00'
          max_hours=6  bwlimit=''  seed_bwlimit='08:00,2M 20:00,off'
[guards]  max_delete_files=500  max_delete_percent=10.0  min_delete_floor_files=20
[rclone]  no_output_minutes=45
[jobs]    weekly_audit='weekly sun 06:00'  audit_max_hours=8  weekly_report=true  monthly_report=true
[notifications] smtp_host='smtp.gmail.com' smtp_port=587
          smtp_username='client.test.innovizta@gmail.com'  sender='client.test.innovizta@gmail.com'
          alerts=['shawnanish007@gmail.com','innoviztatechnologies@gmail.com']
          reports=['innoviztatechnologies@gmail.com','shawnachirappuram@gmail.com']
          healthcheck_url=''
[dashboard] listen='0.0.0.0:8443'  public_url=''
[nas]     username='DESKTOP-N7II2M6\aambackup'  path='\\10.10.151.53\aam_nas'
          shutdown_after_backup=false
```
- No storage class in v2 config (v1 config said STANDARD, region asia-south1). No `[nas.wol]` section, so wake is off and MAC/broadcast are unset. NAS schedule, max hours and retention come from defaults (daily 01:00, 4 h, 90 days).
- No password is in config.toml. `last_good_alerts.json` (same folder, admin-readable) contains a field `smtp_password_dpapi` (an encrypted blob; value not read).

### Where each secret is kept [obs]
| Secret | Place | Kind | Readable by |
|---|---|---|---|
| SMTP password | `C:\ProgramData\AAM\secrets.dpapi` (and a blob in `last_good_alerts.json`) | DPAPI, machine scope (source: `winsys/dpapi_windows.go`, flag LocalMachine) | any process on the trial box; not portable to another machine. File ACL: AamBackupSvc, Administrators, SYSTEM |
| Bucket service-account key | inside `secrets.dpapi` (field `gcs_key_json`) | DPAPI | same |
| NAS password | inside `secrets.dpapi` (field `nas_password`) | DPAPI | same |
| v1 bucket key (separate copy) | `C:\AAMBackup\deploy\keys\aam-gcs-key.json` | plain JSON file, ACL: SYSTEM and Administrators full, `INNOVIZTA-SERVE\aambackup` read | anyone in those groups |
| Dashboard TLS key | `C:\ProgramData\AAM\tls\server.key` | plain file | same ACL as folder |

- The NAS login is NOT in Windows Credential Manager. `cmdkey /list` in my ssh session (innovizta-serve\administrator) shows "NONE". The SYSTEM or AamBackupSvc vaults are separate and I could not see them. The v2 code keeps the NAS password in secrets.dpapi.
- Environment variable secrets: service registry `Environment` value not present in output (nothing listed).

### Bucket key file (v1 copy) [obs]
- Path `C:\AAMBackup\deploy\keys\aam-gcs-key.json`, 2383 bytes, dated 2026-05-26.
- type `service_account`, project_id `aam-demo-gcs`, client_email `rclone-backup-agent@aam-demo-gcs.iam.gserviceaccount.com`, key id `d9427ae2cacc8f4c3a8ae809eb6d43626165d59f`, private_key present.
- Not confirmed that the v2 secrets.dpapi holds this same key (cannot decrypt). The v2 rclone commands use remote `aam_gcs:aam-backup-demo-innovizta/...` with an empty `env` list in the command log, so the credential is supplied some other way (likely a temporary file or in-process).

### rclone [obs / partly nf]
- `C:\Program Files\AAM Backup\rclone.exe`, v1.76.0 (Windows Server 2016 1607, go1.27.3).
- No `rclone.conf` found under the AAM folders. A full-disk search was too slow and was cancelled, so other locations are not checked.

### Bucket contents [obs, from the old service's own run logs, no new rclone call]
- Top level (listing 2026-12-02 18:00): `.AAM_TARGET_MOUNTED` (129 bytes), folders `AAM_PYTEST_FY`, `E2E_ARCHIVE_FY`, `FY24-25`, `FY25-26`, `FY26-27`, `NONEXISTENT_BUCKET`, `docs`.
- `FY26-27`: 720 objects, 97,057,270 bytes. Marker JSON: target cloud, app_version 2.0.0, marker_id `6f90d48f-...`.
- Other folders' sizes: nf. I did not run lsd / size myself, to avoid forming a remote from the secret.

### NAS destination as seen from the trial box [obs]
- Port 445 to 10.10.151.53 reachable from the box now (Test-NetConnection true).
- The service connected fine at every run (`nas_connect ok`, last at 2026-12-03 01:00). I did not list the UNC path myself: my session has no stored login for it and I did not try passwords.
- Top level seen in the run's probe: `.AAM_TARGET_MOUNTED` (127 bytes, nas marker), `FY26-27`, `_versions`. FY26-27 on the share: 720 files, 97,057,270 bytes. Free space as seen from the box: nf (see dev PC section: 3.0 GB).

### Run history (from `C:\ProgramData\AAM\run_logs`; statuses not read, aam.db not opened) [obs]
| Time | Kind |
|---|---|
| 12-02 16:45, 16:53, 16:57, 18:00 | cloud (16:57 and 18:00 reached transfer + check) |
| 12-02 16:53, 17:04, 17:07, 17:15, 17:17, 17:20, 17:22 | NAS (manual and test runs, last full one 17:22) |
| 12-03 01:00 | NAS, scheduled (copied.txt empty: nothing new) |
| 12-03 05:00 | maintenance |
- The cloud run for 12-03 18:00 has not happened yet at survey time (17:58 heartbeat). Statuses: nf (would need a read of aam.db or `aam status`; not run because I was unsure it is read-only).
- Service log notes: a held incident AAM-TOOL-02 and "locked files list unknown" warnings on 12-02; TLS "unknown certificate" warnings from 10.10.151.53 (this PC's browser).

### Schedules that could clash with lab work [obs]
- 18:00 daily: cloud backup (up to 6 h; upload throttle 2M from 08:00, off from 20:00 while seeding).
- 01:00 daily: NAS backup (up to 4 h).
- 05:00: maintenance. Sunday 06:00: weekly audit (up to 8 h). Weekly and monthly reports on.
- Other box tasks: `AAM Seed Test Files` daily at 12:00 changes files on E:\FY26-27 (add 5, replace 3, delete 2).

## This PC (development PC)

- Host name `DESKTOP-N7II2M6`, IPv4 `10.10.151.53` (Ethernet, MAC 6C-4B-90-25-70-5F; the same MAC is the v1 wake-on-LAN target). Network profile Private. [obs]
- Shares: `aam_nas` = `C:\AAM_NAS` (the one the trial box points to), plus default ADMIN$, C$, IPC$. [obs]
- Share permission: `DESKTOP-N7II2M6\aambackup` Change. NTFS on `C:\AAM_NAS`: aambackup Modify, Administrators and SYSTEM Full, Users read, Authenticated Users Modify (inherited). So aambackup and any authenticated user can write. [obs]
- Contents: `.AAM_TARGET_MOUNTED`, `FY26-27`, `_versions`; 725 files, 97,197,814 bytes. [obs]
- Free space: drive C: 238.9 GB total, only 3.0 GB free. A lab test writing more than a few GB here will fill the system drive. [obs]
- Firewall: inbound "File and Printer Sharing (SMB-In)" allowed on Private and Public (plus the Restrictive SMB-In on Private); no source-address restriction seen. [obs]
- Power: AC sleep after = never (0), hibernate = never; DC sleep 600 s. Wake timers enabled. Night tests are safe while on AC power. [obs]
- Local user `aambackup`: active, account never expires, password never expires, password last set 2026-12-02 17:06. [obs]
- `cmdkey /list` on this PC: MicrosoftAccount SSO, gemini:antigravity, GitHub (Shawn2099) x3, WindowsLive, MathWorks, icccserver. No aambackup or NAS entry. [obs]
- Secrets in the repo working tree: no service-account key, no secrets file, no real SMTP password, no `aam-backup-demo-innovizta` bucket name and no `client.test.innovizta` address found anywhere under `C:\Users\malliath\Desktop\aam_rclone_go` (searched file names and contents; only fake test fixtures such as `aam@proj.iam.gserviceaccount.com`). `.gitignore` ignores `*.json` (so `.claude/settings.local.json` is ignored) and nothing under `.claude` is tracked. No tracked secret. [obs]
- Not searched (out of scope): sibling folders `Desktop\aam_backup`, `Desktop\aam_rclone`. The Desktop has `AAM_hand_password_to_Claude.ps1` and `AAM_setup_this_pc_as_NAS.ps1`; I did not open them. [nf]

## What a lab install needs to reuse these destinations

Non-secret settings: bucket `aam-backup-demo-innovizta`; NAS path `\\10.10.151.53\aam_nas`; NAS user `DESKTOP-N7II2M6\aambackup`; SMTP smtp.gmail.com:587, user/sender `client.test.innovizta@gmail.com`; recipients as listed above; service-account email `rclone-backup-agent@aam-demo-gcs.iam.gserviceaccount.com` (project `aam-demo-gcs`).

Use a distinct prefix or folder for the lab: set `[cloud] prefix` (for example `lab/`) and use a separate NAS subfolder or a second share, so the lab never touches `FY26-27` or `_versions` of the old service. Note the NAS path in config is the share root, not a subfolder, so a lab NAS destination needs its own share or path.

Secrets, safest route (none through transcript, document or repo):
- Bucket key: copy the file `C:\AAMBackup\deploy\keys\aam-gcs-key.json` on the trial box into the lab install by file path, on the box, using the lab install's own `set-secret` verb reading from that file (never print or paste it). Both ends are on the same box. Restrict ACL to the lab service account.
- SMTP password: the machine-scope DPAPI blob cannot be decrypted by hand and the plain password is not on disk. Either the owner types it once into the lab install's `set-secret` prompt on the box, or, because DPAPI is machine scope and the lab is on the same box, copy `secrets.dpapi` as a file for the lab to read (needs the owner's go-ahead; it also carries the NAS and GCS secrets).
- NAS password: the owner types it once into the lab `set-secret` prompt on the box; or reset the `aambackup` password on this PC and enter it only at the prompt. Do not use cmdkey with the password on a command line (it lands in history).
- Do not copy `last_good_alerts.json` (contains an encrypted SMTP blob).

## Risks

1. Same destinations as the live trial service. The old service writes the bucket root `FY26-27/` (sync, deletes allowed within guards) and the NAS `FY26-27` and `_versions`. A lab install without its own prefix and NAS folder would sync-delete or overwrite its data.
2. Schedules: cloud 18:00, NAS 01:00, maintenance 05:00, audit Sunday 06:00, seed task 12:00 (modifies E:\FY26-27). Lab runs at those times may fight over `E:\` or the shared rclone; two services on one source also double the mail.
3. Another lab (`aam_lab_e1prep`, `C:\aam_lab`) is running on the box now; coordinate with its owner.
4. NAS shutdown is off in the old settings (`shutdown_after_backup = false`), so no shutdown command is aimed at this PC today. A lab config must not turn it on. The v1 config also has wake-on-LAN enabled aimed at this PC's MAC; v1 is disabled, but re-enabling it would send magic packets here.
5. This PC's C: drive has 3.0 GB free; the share lives on it. Authenticated Users can write to `C:\AAM_NAS`. Do not run large NAS tests.
6. Dashboard listens on 0.0.0.0:8443 on the box with a self-signed certificate; a lab dashboard needs a different port.
7. Credentials: `smtp.gmail.com` login and the GCS key are real (owner authorised). The v1 key sits as a plain file readable by Administrators and `aambackup`. Bucket also holds `FY24-25`, `FY25-26` and test folders (`AAM_PYTEST_FY`, `E2E_ARCHIVE_FY`, `NONEXISTENT_BUCKET`, `docs`) that must not be deleted by a lab.
8. Git: nothing secret tracked in this repository (urgent finding: none).
9. Limits of this survey: aam.db and per-run statuses not read; rclone.conf search incomplete; the NAS share was not listed from the trial box with the stored login.
