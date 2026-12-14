# Configurability and portability audit for version 2.1

Audited at `origin/fix-batch-203`, commit `f5c161a` (read-only, no code changed). Date 2026-12-05.
Owner requirement for 2.1: "make sure the app has almost all things editable and configurable easily, and can be installed on any system".
Read first: `CLAUDE.md`, `docs/PRD.md`, `docs/DECISIONS.md` (newest wins), `docs/RUNBOOK.md`, plus `INSTALL_DAY_CHECKLIST.md`, `CLIENT_PREREQUISITES.md` and the findings tracker for context. No client data was read into this file.

Conventions
- Paths are relative to `v2/internal/` unless they start with `docs/` or `installer/` (`v2/installer/`). Line numbers are those of the audited commit.
- Row IDs: `A-nn` settings table, `H-nn` hard-coded values, `B-nn` install-anywhere findings, `C-nn` install steps. Counts are at the end.
- Labels for hard-coded values, verbatim from the task: **MUST** (must be configurable for v1/2.1), **NICE** (nice to have), **FIXED** (should stay fixed, with the reason).
- **(to verify)** marks a claim about Windows, Inno Setup, antivirus or other external behaviour that the repository cannot prove. **(from reading)** marks a code-path conclusion that no test or run has shown.
- "Live" means the running service reads it from the in-memory config on the next use. "Restart" means it is read once at service start.

## Summary

1. The settings that exist are well built: strict TOML, one validator (`config/validate.go`) shared by install, dashboard and CLI, a 422 on a bad save, risky keys refused while a backup runs (`config/diff.go:146`), a change record in the database. About 33 keys are editable from the dashboard.
2. The gaps are not in the editor. They are (a) a few product assumptions that are baked in as constants (Indian time zone, the 23:00 to 06:00 window, Gmail-shaped mail, GCS-only cloud, UNC-only NAS), (b) the re-run of the installer, which throws away dashboard edits, and (c) English-only parsing of Windows tool output.
3. The most important single finding: `aam install --answers` rebuilds `config.toml` from `config.Default()` plus the answers (`setup/answers.go:226-227`, `setup/install.go:193-232`). Every key the answers file cannot carry is reset, and every key the answers file leaves out is reset to the default, including schedules edited on the dashboard. Adding or removing the NAS is only possible through this re-run (`web/h_settings.go:30`). See A-47, B-01, C-12.

## Part A. Configurability

### A1. Settings table

Columns: where it lives; default; editable from the dashboard (Dash); takes effect without restart (Live); validation. "Wizard" means the Inno Setup wizard page; "answers" means a key of the answers file (`docs/RUNBOOK.md` section 6). Dashboard live/restart is from `web/h_settings.go:343-348` and `config/diff.go:152-155`; mail is built from the live config on every send (`notify/notify.go:100`, `:788`), so mail keys are live (from reading).

| ID | Setting | Where it lives | Default | Dash | Live | Validation |
|---|---|---|---|---|---|---|
| A-01 | Firm name | `firm_name`; wizard; answers `firm_name` | none (required) | yes (`h_settings.go:215`) | yes | 1 to 80 characters, no control characters (`validate.go:46-51`) |
| A-02 | Schema version | `schema_version` | 1 | no (ignored if posted, `h_settings.go:33`) | n/a | must be 1 (`validate.go:41`) |
| A-03 | Source mode (year folders or whole drive) | `source.mode`; wizard page; answers `source_mode` | `fy` (`defaults.go:6`) | no (fixed after install, P251) | n/a | `fy` or `whole_drive` (`validate.go:54`) |
| A-04 | Source folder | `source.path`; wizard; answers `source_path` | none (required) | yes (`h_settings.go:220`) | yes, applies to the next run; refused while a backup runs (risky key) | absolute `X:\` path only, no UNC, no `/`, no `..`, no trailing `\` (`validate.go:284-297`); the dashboard also refuses a folder that does not exist or is a file (`h_settings.go:546-558`) |
| A-05 | FY overlap start (next year becomes active) | `fy.overlap_activate_on` | 01-01 (`defaults.go:8`, P181) | yes, fy mode only (`h_settings.go:225`) | yes | month 10 to 12 or 1 to 3 (`validate.go:64`, `:299`) |
| A-06 | Old-year deadline | `fy.old_year_deadline` | 04-30 (`defaults.go:9`) | yes, fy mode only | yes | 04-02 to 06-30 (`validate.go:67`, `:303`) |
| A-07 | Cloud bucket | `cloud.bucket`; wizard; answers `cloud_bucket` | none (required, cloud cannot be turned off) | yes | **restart** (`h_settings.go:344`; targets built once, `app/app.go:150-170`) | GCS name rules, 3 to 63 (`validate.go:72`, `:310`) |
| A-08 | Cloud prefix (folder in bucket) | `cloud.prefix`; wizard; answers `cloud_prefix` | empty | yes | **restart** | at most 200 characters, no leading or trailing `/`, no `\`, no `..` (`validate.go:77`, `:317`) |
| A-09 | Cloud schedule | `cloud.schedule`; answers `cloud_schedule` (not in wizard) | `daily 23:00` (`defaults.go:15`) | yes | yes | `daily HH:MM`, `weekly <day> HH:MM`, `monthly 1..28 HH:MM`, `manual`, `off` (`validate.go:82`, `:332-349`) |
| A-10 | Cloud run budget (hours) | `cloud.max_hours`; answers `cloud_max_hours` | 7 (`defaults.go:16`) | yes | yes | whole number 1 to 23 (`validate.go:85`) |
| A-11 | Cloud bandwidth limit | `cloud.bwlimit` (no answers key, no wizard) | empty | yes | yes | rclone rate or timetable (`validate.go:90`, `config/bwlimit.go:13`) |
| A-12 | NAS present at all | `[nas]` table; wizard NAS page; answers `nas_path` | absent | **no** ("run the installer again", `h_settings.go:30`) | n/a | all `nas_*` answers must be empty when `nas_path` is empty |
| A-13 | NAS path | `nas.path` | none | yes, only if `[nas]` exists | **restart** | `\\host\share[\folder]`, host not this machine, no `..` (`validate.go:96`, `:204-209`, `:351`) |
| A-14 | NAS user | `nas.username`; wizard; answers `nas_username` | empty | yes | **restart** | empty, `user`, `DOMAIN\user` or `HOST\user`, at most 104 characters (`validate.go:99`, `:363`); a bare name is qualified with the NAS host at run time (tracker F-7) |
| A-15 | NAS password | secrets store `nas_password` (DPAPI machine scope, `secrets.dpapi`); wizard; answers `nas_password`; `aam set-secret` | none | yes, `POST /settings/secret` (`web/h_secrets.go`) | not traced | non-empty, no NUL, at most 256 characters (`secrets/secrets.go:355`) |
| A-16 | NAS schedule | `nas.schedule`; answers `nas_schedule` | `daily 23:00` (`defaults.go:47`) | yes | yes | same grammar as A-09 (`validate.go:102`) |
| A-17 | NAS run budget (hours) | `nas.max_hours`; answers `nas_max_hours` | 3 (`defaults.go:48`, P120) | yes | yes | 1 to 23 (`validate.go:105`) |
| A-18 | NAS bandwidth limit | `nas.bwlimit` | empty | yes | yes | as A-11 |
| A-19 | NAS `_versions` keep days | `nas.versions_retention_days`; answers `nas_retention_days` | 90 (`defaults.go:49`) | yes | **restart** (`h_settings.go:347`) | 7 to 3650 (`validate.go:111`) |
| A-20 | NAS wake-on-LAN on | `nas.wol.enabled` (answers: on when `nas_wake_mac` is set) | off | yes | **restart** | needs a valid MAC and an IPv4 broadcast (`validate.go:114-122`) |
| A-21 | NAS MAC address | `nas.wol.mac`; wizard; answers `nas_wake_mac` | empty | yes | **restart** | colon or dash MAC, not all zero, not broadcast (`validate.go:373`) |
| A-22 | NAS broadcast address | `nas.wol.broadcast`; wizard; answers `nas_wake_broadcast` | empty | yes | **restart** | IPv4 (`validate.go:118`) |
| A-23 | Shut the NAS down after backup | `nas.shutdown_after_backup`; wizard check box; answers | false | yes | **restart** | warning when wake-on-LAN is off (`validate.go:233`) |
| A-24 | Max files to delete | `guards.max_delete_files` | 500 (`defaults.go:19`) | yes | yes | 0 to 100000000 (`validate.go:126`). **Not used**: the page itself says so (`h_settings.go:283`) |
| A-25 | Max percent to delete | `guards.max_delete_percent` | 10 | yes | yes | 0 to 100 (`validate.go:129`). Not used (same note) |
| A-26 | Minimum delete floor | `guards.min_delete_floor_files` | 20 | yes | yes | 0 to 100000 (`validate.go:132`). Not used |
| A-27 | rclone no-output stall limit (minutes) | `rclone.no_output_minutes` | 45 (`defaults.go:24`) | **no** | not traced | 10 to 240 (`validate.go:137`) |
| A-28 | Weekly audit schedule | `jobs.weekly_audit` | empty | yes, but **ignored** (`h_settings.go:294`, `defaults.go:27`) | n/a | any value loads; a set value is a warning (`validate.go:143`) |
| A-29 | Verify-now budget (hours) | `jobs.audit_max_hours` | 8 (`defaults.go:28`) | yes | yes | 1 to 23 (`validate.go:146`) |
| A-30 | Weekly report on | `jobs.weekly_report` | true | yes | yes | boolean |
| A-31 | Monthly report on | `jobs.monthly_report` | true | yes | yes | boolean |
| A-32 | SMTP host | `notifications.smtp_host`; answers `smtp_host` (no wizard field) | `smtp.gmail.com` (`defaults.go:33`) | yes | yes | hostname or IP (`validate.go:151`) |
| A-33 | SMTP port | `notifications.smtp_port`; answers `smtp_port` (no wizard field) | 587 | yes | yes | 1 to 65535, not 465 (`validate.go:154`; `mail/send.go:227`) |
| A-34 | SMTP user | `notifications.smtp_username`; wizard; answers | none | yes | yes | plain e-mail address (`validate.go:157`) |
| A-35 | Sender address | `notifications.sender`; wizard; answers `sender` | the SMTP user | yes | yes | plain address and **must equal the SMTP user** (`validate.go:196-199`) |
| A-36 | SMTP password | secrets store `smtp_password`; wizard; answers; `aam set-secret` | none | yes, `POST /settings/secret` | not traced (read at each send, `notify.go:1021`) | normalised, spaces removed (`secrets/secrets.go:266`) |
| A-37 | Alert recipients | `notifications.alerts`; wizard; answers | none | yes | yes | valid, no duplicates, at most 20 (`validate.go:163-181`); alerts and reports may not both be empty (`:201`) |
| A-38 | Report recipients | `notifications.reports`; wizard; answers | none | yes | yes | as A-37 |
| A-39 | Support recipients (watchdog copy) | `notifications.support` (P156) | empty | **no** (deferred, UI.md row 29) | yes | as A-37 |
| A-40 | Healthcheck URL | `notifications.healthcheck_url`; answers | empty | yes | yes | empty or `https://` without userinfo or fragment (`validate.go:183`) |
| A-41 | Dashboard listen address | `dashboard.listen`; answers `dashboard_listen` (no wizard field) | `0.0.0.0:8443` (`defaults.go:37`) | yes | **restart**; the firewall rule follows at start (`app/lifecycle.go:268-272`) | `host:port` (`validate.go:188`, `:429`) |
| A-42 | Dashboard public URL | `dashboard.public_url`; answers `public_url` | empty | yes | yes | empty or `https://host[:port]` with no path (`validate.go:191`) |
| A-43 | GCS service-account key | secrets store `gcs_key_json`; wizard file page; answers `gcs_key_file` or `gcs_key_json`; `aam set-secret` | none | yes, file upload | not traced | validated by `secrets.ValidateGCSKey` |
| A-44 | Admin dashboard password | settings table (hash); wizard; answers `admin_password`; `aam set-password` | none (required on first install, P198) | yes, `POST /settings/password` | yes | at least 10 characters (`installer/aam.iss` `MinPasswordLength`) |
| A-45 | Viewer dashboard password | as A-44; answers `viewer_password` | none | yes | yes | must differ from the admin password (`setup/answers.go` validateSecrets) |
| A-46 | Per-person logins | not built in v1 (P44 open, RUNBOOK section 6) | n/a | no | n/a | n/a |
| A-47 | Re-run of install with an answers file | `aam install --answers <file>` | n/a | n/a | n/a | rewrites all of `config.toml` from `Default()` plus the answers; see B-01 |
| A-48 | Source volume change acknowledgement, other decisions | `aam decide`, dashboard `/decisions` | n/a | yes | yes | out of scope for this table |

Counts for A1: 48 rows; editable on the dashboard (rows A-01, A-04 to A-11, A-13 to A-26, A-28 to A-38, A-40 to A-45): 40 of the 48 rows, of which 10 are restart-only (A-07, A-08, A-13, A-14, A-19, A-20, A-21, A-22, A-23, A-41; A-15 and A-43 not traced). Not editable on the dashboard: A-02, A-03, A-12, A-27, A-39, A-46, A-47 (and A-48 is a different page).

Other facts about the settings
- Settings live in `%ProgramData%\AAM\config.toml`, written atomically with one `.bak` kept (`config/save.go`, `paths/paths.go:65-71`). Hand edits are decoded strictly (`config/load.go:132`, unknown keys refused), so a typo stops the service from loading its config rather than being ignored.
- There is no `aam config get/set` CLI verb. The verbs are status, run, doctor, restore, mail-test, support-bundle, watchdog, set-secret, set-password, install, uninstall, rollback, decide, version (`cli/main.go:283-296`). Editing without the dashboard means hand-editing TOML or re-running install with an answers file.
- Restart is accepted by the owner for destination keys (P227), but it is the opposite of "easily configurable": the cloud and NAS targets are built once in `app/app.go:150-170` and never rebuilt.
- The dashboard shows two dead controls: `guards.*` ("Not in use yet", `h_settings.go:283`) and `jobs.weekly_audit` (ignored, `h_settings.go:294`). Both look editable and do nothing.

### A2. Hard-coded values a real site may need to change

Classification: MUST, NICE, FIXED (reason).

| ID | Value | Where | Label | Reason or note |
|---|---|---|---|---|
| H-01 | Time zone is Asia/Kolkata for every schedule, FY date, report and log stamp; the machine zone is ignored | `buildinfo/buildinfo.go:18` (`Zone`); `buildinfo.IST()` used in 49 non-test files, for example `core/schedule/window.go:56`, `paths/paths.go:81`, `core/fy/fy.go:28,49` | **MUST** | P89 says "first version uses Indian time only", so FIXED for the first client; but "install anywhere" needs a `timezone` key (IANA name) read once. Large change: 49 files, all through one function |
| H-02 | Night window 23:00 to 06:00, including the 06:00 hard stop | `core/schedule/window.go:23-26` (`DefaultWindow`), callers `core/runner/pipeline.go:283`, `:348`, `notify/runfacts_io.go:206`, `watchdog/decide.go:639` | **MUST** | P57, P73, P80 fix it as policy, not as a safety rule (nothing is lost by a later stop). Schedule start and budget are already configurable; the stop is not. A site with night staff or a different office day needs it. Proposal: `window.start`, `window.end` keys feeding `DefaultWindow` |
| H-03 | A schedule outside the window (for example `daily 09:00`) still runs; it is cut at the next 06:00 or its budget | `core/runner/pipeline.go:259-283`; P240 waived "start of window not enforced" | NICE | Behaviour not proven by test (to verify). Document, or validate against H-02 once configurable |
| H-04 | Daily maintenance 05:00, weekly report Monday 08:00, monthly report day 1 at 08:00 | `core/sched/jobs.go:10-12` | **MUST** (reports), NICE (maintenance) | A report time that follows the site's working week is the most likely request. Maintenance at 05:00 is inside the window by design (P218 reads the deadline at that time), so FIXED unless H-02 moves |
| H-05 | Weekly full-check nights: NAS Saturday, cloud Sunday | `core/verify/fullcheck.go:28`, `:30` | NICE | P88, P208 (checks fixed for v1). A site closed at weekends may want other nights; P224 already catches up a missed night |
| H-06 | Watchdog morning check at or after 07:00 IST (`MorningHour`); due-time logic reuses the default window | `watchdog/decide.go:52` (morning hour), `:639` (window) | NICE | Must follow H-02 if that becomes configurable |
| H-07 | Financial year is April to March; folder name pattern `FYxx-yy` with small variations | `core/fy/fy.go:28`, `:49`; `core/fy/names.go:25` | FIXED | P65, P113, P243: owner decision, the product is built on the Indian FY. A January to December site is out of scope for 2.1 unless the owner reverses P113 |
| H-08 | FY overlap and deadline dates | `config/defaults.go:7-10` | already configurable (A-05, A-06) | listed to show the dashboard covers it |
| H-09 | Log, run-folder and record retention 90 days; 7 database backups kept | `core/maint/housekeeping.go:21`, `:22` | NICE | P222 touches it; disk-limited sites may want shorter. Safe to expose with a floor |
| H-10 | NAS free-space refusal below 5 GiB | `core/runner/measure.go:33` | FIXED | P207: the only NAS space rule, owner waived the 80 percent warning. A percentage or GiB key would be NICE |
| H-11 | Runtime free-space floor 1 GiB (fail), doctor warns 2 and 4 GiB (placeholder) | `core/runner/runner.go:113-115`; doctor `runtime_disk` (CLIENT_PREREQUISITES section 1) | FIXED | Safety: a full system drive corrupts the database |
| H-12 | Shadow storage warning: below 20 percent or 50 GiB free on the source drive | `doctor/checks_host.go:29-30` | NICE | Advice only (P105); small servers will see a permanent warning |
| H-13 | Time-limit nights before a mail: 3 | `notify/runfacts.go:25` (`TimeLimitMailNights`) | **MUST** (contradiction) | P190 says "the number is adjustable" but it is a constant. Either add `notifications.time_limit_nights` or amend P190 |
| H-14 | rclone transfers 4 and checkers 8 (cloud), 4 and 4 (NAS) | `rclone/argv.go:23-26` | NICE | Slow links and 2-core servers need fewer; fast sites more. Expose as one `rclone.transfers` pair, with bounds |
| H-15 | rclone retries, timeouts: `--retries 3`, `--low-level-retries 10`, `--timeout 5m`, `--contimeout 60s` | `rclone/argv.go:128`, `:135` | NICE | A slow or proxied link may need longer timeouts |
| H-16 | `--buffer-size 64M`, `--gcs-storage-class STANDARD`, `--track-renames`, `--ignore-case`, `--skip-links`, `--delete-after` (NAS), partial suffix | `rclone/argv.go:142`, `:161`, `:314-320` | FIXED | P174, P187, P202 are decided and tested. Storage class is pinned to match the P205 lifecycle |
| H-17 | Excluded names: Office lock and temp files, Thumbs.db, desktop.ini; whole-drive system exclusions | `rclone/argv.go:47-58` | NICE | CORE-11. A site with its own temp patterns would want an extra exclude list; keep the built-in ones fixed |
| H-18 | rclone stall limit 180 identical stats lines (3 hours) | `rclone/argv.go:35` | FIXED | Measured against the pinned rclone (review R1-2) |
| H-19 | Internet time source: `https://storage.googleapis.com`, fallback `https://www.googleapis.com`; skew limit 5 minutes; offline forward limit 8 days | `clockcheck/check.go:50-54`; `core/schedule/clock.go:31` | **MUST** (source), FIXED (limits) | A site that blocks Google but allows other hosts, or that needs a proxy, has no way to change the source (see B-14). P188 and P166 fix the rule; the URL is not part of the rule. Add `clock.url` |
| H-20 | Mail: AUTH PLAIN only, STARTTLS mandatory, port 465 refused, sender must equal user, 60 s timeout | `mail/send.go:227`, `:280-290`; `config/validate.go:154`, `:196-199`; `mail/mail.go:11` | **MUST** | The documented path is Gmail only. Office 365, an internal relay, or a provider with implicit TLS cannot be used. Needs: allow 465, optional no-auth, optional different sender. Keep TLS 1.2 minimum |
| H-21 | Wizard has no page for SMTP host and port, dashboard port or address, any schedule, or NAS schedule and hours | `installer/aam.iss` (pages in `InitializeWizard`, `BuildAnswersJson`) | **MUST** | Only the answers file or the dashboard can set them; see C-section |
| H-22 | Dashboard session lifetime 12 hours; admin freshness 30 minutes; login throttle | `web/auth.go:28`, `:30` | NICE | Security tuning; leave fixed unless a customer asks |
| H-23 | Dashboard TLS: self-signed ECDSA P-256 certificate valid 10 years, written to `tls\`; names fixed when made | `web/tls.go:126-128`, `:148`; SANs not re-checked (`tls.go:107-109`) | **MUST** | A site with its own certificate must be able to supply it (see B-17) |
| H-24 | Firewall rule name `AAM Backup Dashboard`, `remoteip=localsubnet`, TCP only | `winsys/winsys.go:27`; `winsys/acl.go:90-99` | NICE | A dashboard reached over VPN or from another subnet is blocked. Add `dashboard.allowed_remote` (default `LocalSubnet`) |
| H-25 | Restore target root `C:\Restored` | `restore/restore.go:47`; `web/h_restore.go:22` | **MUST** | A server with a small or different system drive. `aam restore` already asks for the destination, so only the default log root is affected; make it follow `%ProgramData%` or a key |
| H-26 | Install folder `Program Files\AAM Backup` (via `{autopf}`) | `installer/aam.iss:36` | already chooseable (`DisableDirPage=auto`) | the data folder is `%ProgramData%\AAM` from the environment (`paths/root_windows.go:19-26`), good. A different data drive is not possible (see B-06) |
| H-27 | Service name `AamBackup`, task `\AAM\Watchdog`, event source `AamBackup`, recovery 1, 5, 15 minutes then none, reset 24 hours | `winsys/winsys.go:24-27`; `setup/service.go:96-106` | FIXED | P94, P102, P252: the watchdog logic depends on these numbers |
| H-28 | Watchdog every 10 minutes, boot delay 5 minutes, time limit 5 minutes | `setup/task.go:11-13` | FIXED | P102, P152, P153 are written around these |
| H-29 | Watchdog thresholds (stale 30 minutes, 16 minutes stopped grace, one kill per 24 hours, and so on) | `watchdog/decide.go:21-61` | FIXED | P152, P153, P154 |
| H-30 | Service account Local System | `winsys` `ServiceAccount`; `setup/install.go:178` | FIXED | P52, P82. A site that forbids SYSTEM sharing credentials would need a service-account option; out of scope |
| H-31 | Guard limits: skip rerun at most 200 paths, no self-repair above 1 percent of files differing, VERIFIED needs one compared file | P121, P195 (constants in `core/guard`, `core/runner`) | FIXED | P121 safety rules |
| H-32 | Large-deletion mail rule: not configurable, deletions are applied and reported | P43, P164 (the `guards.*` keys are decoys, A-24 to A-26) | FIXED | P43. Remove the three dashboard fields or make them real; a dead field is worse than none |
| H-33 | `_versions` folder name, marker file `.AAM_TARGET_MOUNTED` | `core/target/target.go:12` | FIXED | SAFE-2 marker flow, P149 |
| H-34 | VSS: one persistent ClientAccessible snapshot per run, created through PowerShell 5.1 CIM; create limit 3 minutes; one retry after 10 seconds | `winsys/snapshot_vss.go:18-19,103`; `core/snap/snap.go:30-32` | FIXED | P69, P157. A "VSS off" switch for sites where it cannot work is NICE (the fallback to live read already exists, P54) |
| H-35 | NAS wake: 900 s wait, 5 s poll; shutdown verify 10 minutes; woken-flag age 36 hours | `nas/wake.go:23-26`; `nas/shutdown.go:19-24` | NICE | A slow NAS (disk spin-up, RAID check) may need a longer wake wait |
| H-36 | Cloud provider: Google Cloud Storage with a service-account key only | `cloud/env.go:44-46` | NICE (owner call) | P10, P40. Other providers are a product decision, not a bug |
| H-37 | Cloud is mandatory (bucket required); NAS optional | `config/validate.go:72`; `config/config.go:29` | **MUST** (owner call) | A NAS-only site (no internet) cannot exist today (P72, P166). If 2.1 must install anywhere, allow `cloud.schedule = off` with an empty bucket, or document it as unsupported |
| H-38 | NAS must be a UNC path and not this machine; a local second disk or USB drive is refused | `config/validate.go:96`, `:204-209`, `:351` | **MUST** (owner call) | The simplest backup for a small office is a USB disk. The lab already uses local folders for tests (`cloud/local.go`) |
| H-39 | Source must be a local drive letter path; UNC and mapped drives are refused at config time although the runtime handles a network source (`winsys/volume_windows.go:19-31`) | `config/validate.go:285` | NICE | A mapped drive is not visible to Local System anyway; a UNC source is possible but loses VSS. Allow with a warning |
| H-40 | NAS credentials: one username, one password per NAS, DPAPI machine scope; bare names are qualified with the NAS host; an IP in the path needs a qualified name | `secrets/secrets.go`; tracker F-7; `setup/probes.go:187` | FIXED | Works for workgroup and domain accounts. Document that a mapped connection under another account fails with 1219 (RUNBOOK section 2) |
| H-41 | Source root permission grant for SYSTEM to create next year's folder: applied only at first install or answers re-run, not after a source change | `setup/acl.go:15-23`; RUNBOOK section 6 (changing the source) | **MUST** | The dashboard lets an admin change the source folder (P251) but the grant that makes next year's folder possible is not applied; give it from the settings save, or say so on the page |
| H-42 | Long-paths registry value set machine-wide at install | `setup/longpaths.go` (P245) | FIXED | Owner decision; a group policy can undo it, the report says so |
| H-43 | Rclone version pinned to v1.76.0, one `rclone.exe` next to `aam.exe` | `rclone/argv.go:22`; `paths/paths.go:46-52` | FIXED | Tested flags depend on it |
| H-44 | Report period: Tuesday to Monday weeks | `report/period.go:23`, `report/run.go:131-139` | NICE | Follows H-04 |
| H-45 | Language: all mails, dashboard and reports are English; the Windows output parsers read English labels | many; see B-10 to B-13 | NICE | Localisation is a larger project; the parsing part is B-severity |

Counts for A2: 45 rows. MUST: H-01, H-02, H-04 (reports), H-13, H-19, H-20, H-21, H-23, H-25, H-37, H-38, H-41 = 12. NICE: H-03, H-05, H-06, H-09, H-12, H-14, H-15, H-17, H-22, H-24, H-35, H-36, H-39, H-44, H-45 = 15. FIXED: H-07, H-10, H-11, H-16, H-18, H-27 to H-34, H-40, H-42, H-43 = 16. Already configurable (listed for completeness): H-08, H-26 = 2. (H-04 counts once, under MUST; its maintenance half is FIXED.)

Areas the task named, and where they landed
- Paths: data folder and exe folder follow the environment (good); restore root H-25; destination folder names H-33.
- Ports: dashboard A-41 (restart); firewall scope H-24; SMTP port A-33.
- Times: H-02, H-04, H-05, H-06.
- Budgets: A-10, A-17, A-29 exist; the 06:00 cap H-02 limits them.
- Retention days: NAS A-19 (restart); cloud only through the bucket lifecycle (P112); logs H-09.
- Mail server and port: A-32, A-33 editable; policy limits H-20.
- rclone flags: H-14 to H-18.
- Thresholds: H-10 to H-13.
- FY dates: A-05, A-06; the FY itself H-07.
- Report times: H-04.
- NAS credentials handling: H-40.
- Bucket: A-07, A-08; no bucket-side checks (P206).
- Proxy: no key at all, see B-14.
- Timezone assumptions: H-01.

## Part B. Install anywhere

Severity: HIGH (breaks an install or a night), MEDIUM (breaks a feature or gives a wrong verdict), LOW (annoyance). One-line fix at the end of each row.

| ID | Assumption | file:line | What breaks | Sev | Fix |
|---|---|---|---|---|---|
| B-01 | A re-run of `install --answers` is the only way to add or remove the NAS or fix a wrong bucket, and it rebuilds the whole config from defaults | `setup/answers.go:226-227`; `setup/install.go:193-232`; `web/h_settings.go:30`; P197 | Every dashboard edit not carried in the answers file is reset (guards, FY dates, bandwidth limits, `notifications.support`, `rclone.no_output_minutes`, schedules not in the file, NAS bandwidth). Nobody is warned; the report says only "settings changed" | HIGH | Load the old config first and apply only the keys present in the answers; or let the dashboard add and remove the NAS |
| B-02 | Uninstall with `--keep-data` leaves `config.toml`, and the wizard decides upgrade versus first install by that file alone | `installer/aam.iss:261` (`UpgradeMode := FileExists(...config.toml)`), `:54-56` (new files staged only for upgrade), `:36`; `setup/uninstall.go:65-70`; `[UninstallRun]` runs `uninstall --keep-data` | After an uninstall and a fresh run of the setup exe, the wizard takes the upgrade path and calls `{app}\aam.exe install --upgrade`; the Inno uninstaller has removed that file. Result: "aam.exe could not be started", program not installed (from reading; to verify on a machine) | HIGH | Treat "config.toml present but `{app}\aam.exe` missing" as a first install that reuses the data, and copy the files straight into `{app}` |
| B-03 | Windows version: Go 1.26 toolchain, Server 2016 only for v1, Windows 10 and 11 "out of v1" and snapshots on them untested | `go.mod:3-5`; P140, P106; `winsys/snapshot_vss.go:265` (Windows 11 snapshot failure seen) | Server 2012 R2 and older cannot run the binary at all (Go minimum, to verify). Windows 10 and 11, Server 2019 and 2022 are untested; the doctor reports the version but does not warn | MEDIUM | Add a supported-versions check to install and doctor; run the lane on 2019, 2022 and 11; state the floor in the docs |
| B-04 | Fresh install from a stale wizard run leaves program files but no config when the answers fail | `installer/aam.iss` (`RunAamInstall`); INSTALL_DAY_CHECKLIST section E "Failure path" | Running the setup exe again only upgrades, shows no pages and refuses `/ANSWERS`; the installer must then run `aam install --answers` by hand | MEDIUM | Same fix as B-02: a missing config means first install |
| B-05 | System drive other than C: | `restore/restore.go:47`, `web/h_restore.go:22` (`C:\Restored`); docs (`C:\aam_stage`, `C:\Program Files`) | Restore log root is created on C: even when C: is full or absent; docs show C: paths. `ProgramData` and `Program Files` themselves come from the environment and the Inno constant, so they are fine | MEDIUM | Derive the restore log root from `%ProgramData%\AAM` or a config key |
| B-06 | Program data lives only under `%ProgramData%\AAM` | `paths/root_windows.go:19-26`; `paths/paths.go:15-20` | A server with a small system drive cannot put the database, logs and run logs on another drive; a run folder and the database grow there. `runtime_disk` fails under 2 GiB | MEDIUM | Allow `AAM_DATA_DIR` (or an installer page) with a link from `%ProgramData%\AAM` |
| B-07 | Non-English Windows: the firewall rule is read from the text of `netsh advfirewall firewall show rule` by English labels | `winsys/parse.go:97-115` (`ParseFirewallRule`); `winsys/task_windows.go:68-77`; `doctor/checks_service.go:255-270` | On a localised Windows the labels `Enabled`, `Protocol`, `LocalPort`, `RemoteIP` do not match (to verify): `EnsureFirewall` deletes and re-creates the rule at every install and every service start, and doctor reports the rule disabled or on the wrong port | MEDIUM | Query the rule with the firewall COM API or `Get-NetFirewallRule -DisplayName` through PowerShell JSON, or compare by the `show rule ... verbose` field positions |
| B-08 | Non-English Windows: `w32tm /query /status /verbose` is parsed by English labels | `winsys/timesvc.go:151-190`; `:206`; comment at `:148` says "English" | The clock source, leap indicator and last-sync lines come back unknown (never assumed fine, `timesvc.go:109`); the domain-controller doctor rows and clock context degrade to "unknown" rather than a verdict. The core clock rule (P188) does not use it | LOW | Use `Win32_ComputerSystem` and the registry for the time provider, or ask for the numeric leap value only |
| B-09 | Localised group and account names | `winsys/acl.go:10-16` uses SIDs (`*S-1-5-18`, `*S-1-5-32-544`); `doctor/checks_service.go:185` accepts `SYSTEM`, `S-1-5-18`, `NT AUTHORITY\SYSTEM` | ACLs are safe on any language. The task-user doctor check compares text; a localised "SYSTEM" name (to verify; usually not translated) would give a false failure | LOW | Resolve the user to a SID before comparing |
| B-10 | Event log source and `eventcreate` | `winsys/eventlog_windows.go:11-29`; `winsys/parse.go:49` | Source registration is by registry, language-neutral. Works. Event text is English | LOW (positive) | none |
| B-11 | Date formats | `winsys/timesvc.go:117` (last sync kept as text, locale-aware by design); all program stamps are RFC3339 in IST | No parsing of localised dates found. Good | LOW (positive) | none |
| B-12 | Domain controller and domain versus workgroup | P167, P168, P171, P188; `doctor/checks_host.go` (`dc_paths`); `setup/legacy.go` (never deletes an account, P248) | Handled: the program never touches the clock, never creates an account. Install checks run as the admin who runs install, not as SYSTEM, so a DC-only difference shows up only in `aam doctor` run as SYSTEM (P198) | LOW | Make the SYSTEM doctor run part of install day (already in the checklist, section F) |
| B-13 | NAS login identity: bare name qualified with the NAS host; an IP in the path needs an explicit qualified name | tracker F-7; `setup/probes.go:187-210`; `installer/aam.iss` (NAS page asks for `server\aambackup`) | A bare name fails with Windows error 1312 from Local System. A domain NAS with a domain account works only if entered as `DOMAIN\user`. A NAS path given by IP with a bare name: the install cannot qualify it | MEDIUM | Validate at the wizard: refuse a bare name when the path host is an IP |
| B-14 | Proxy: no configuration key; rclone and the clock check inherit only machine-wide `HTTPS_PROXY` variables | `rclone/exec.go:121-233` (`ChildEnv` passes the parent environment minus `RCLONE_*`); `clockcheck/check.go:106` (the lab client sets `Proxy = nil`, the production client uses the default transport); `doctor/checks_cloud.go:115` message mentions proxy | Behind an authenticating or explicit proxy: cloud runs, clock check and healthcheck fail; mail does not use a proxy at all (SMTP is direct). Nothing in the docs tells an installer to set machine variables (to verify that Local System sees them) | HIGH | Add `network.proxy` (and `no_proxy`) applied to rclone, the clock check and the healthcheck; document the machine-variable route meanwhile |
| B-15 | No internet or restricted outbound | P55, P72, P166, P188; `clockcheck/check.go:50-51` | The clock check needs `storage.googleapis.com` (443). A site that allows only the bucket host passes; a site that blocks Google but is NAS-only cannot configure cloud off (H-37) | MEDIUM | Allow cloud off (see H-37) and a configurable clock URL |
| B-16 | Port 8443 already in use | `web/server.go:169`; `app/web_wiring.go:90-99` | The service keeps running; `Serve` is retried on an interval and only logged. The dashboard is silently down; `aam doctor` does not name the occupant | MEDIUM | Raise an incident (dashboard not listening) after a few retries, and let the installer pick a free port |
| B-17 | Existing certificate | `web/tls.go:107-138`, `:126-128`, `:148` | A site certificate dropped into `tls\` is used only if the key is ECDSA P-256 in PKCS8 form; any RSA key is replaced by a new self-signed one at start (`wrong_key_type`). The SAN list is fixed when made; a renamed server or new IP is not detected (`NeedsNewCert` does not check SANs), so browsers show a mismatch until the files are deleted | MEDIUM | Accept RSA and ECDSA keys; regenerate when the SANs no longer match the host |
| B-18 | Firewall: inbound rule limited to the local subnet | `winsys/acl.go:90-99`; `setup/firewall.go:54-75` | Dashboard unreachable from another subnet, VPN or a remote management network. Third-party firewalls or a stopped Windows Firewall service make `netsh` fail: `install` stops with exit 1 (`setup/install.go:274-276`) although P197 says a failed check never stops an install | MEDIUM | Make a firewall failure a warning step, as P197 does for checks; add the allowed-remote key (H-24) |
| B-19 | Long paths | `setup/longpaths.go`; P245 | Handled: set at install, doctor warns, the product works without it. A group policy that disables it overrides the setting | LOW (positive) | none |
| B-20 | PowerShell version and availability | `winsys/systool_windows.go:27-33`; `winsys/parse.go:51` (fixed path `WindowsPowerShell\v1.0\powershell.exe`); `winsys/snapshot.go:302-305` | Used for VSS and the domain-role query. A server with PowerShell removed or blocked by policy: snapshot creation fails and the run falls back to the live drive (P54); doctor shows it. Constrained Language Mode is not detected (to verify) | MEDIUM | Detect and report "no PowerShell" at install; use the WMI/VSS API directly in Go if it must not depend on it |
| B-21 | VSS availability | RUNBOOK section 1; `winsys/snapshot_vss.go`; P54, P157 | VSS service Disabled, source on ReFS or FAT, or a removable or network drive: no snapshot, the pass reads live files and is marked "without a snapshot" (`winsys/volume_windows.go:19-31`). On Windows 10 and 11, snapshots were not proven (P106, `snapshot_vss.go:265`) | LOW | None needed; surface "without snapshot" in the weekly report (3 nights in a row is already tracked, `notify/runfacts.go:135`) |
| B-22 | Antivirus quarantining `aam.exe` or `rclone.exe` | RUNBOOK section 1; P108 (unsigned); `tools/sign.ps1` exists | Quarantine at install or on the first night, no backups, no mail. Proof 18 (Defender scan) not yet shown (to verify) | MEDIUM | Sign the binaries (P108 defers it to v2) and publish the hashes; have doctor check that both files exist and run |
| B-23 | SMB version and credentials | `nas/smb.go`; `winsys/wnet_windows.go`; RUNBOOK section 2 | SMB1-only NAS or guest access is not supported (SMB signing on, no guest, V29). A NAS that is not a Windows machine (a Linux or consumer NAS) is untested; the shutdown path uses `shutdown /m` and so needs a Windows NAS (P104) | MEDIUM | State "SMB2 or later, authenticated, shutdown only for Windows NAS" in the install docs; switch shutdown off by default for non-Windows (already off by default) |
| B-24 | Source on another drive | P123, P234; `setup/acl.go:15-23`; `winsys/volume_windows.go` | Works. The permission grant on the source's parent (so SYSTEM can create next year's folder) is applied only at install time (H-41); a source at the drive root (`D:\`) uses the root as parent (the code skips when the parent equals the path, `setup/acl.go:19-21`), so next year's folder at the root may not be creatable (to verify) | MEDIUM | Apply the grant to the drive root explicitly when the source is a root |
| B-25 | Source on a UNC share | `config/validate.go:285` (refuses it) while `winsys/volume_windows.go:19-31` and `source` handle a network path | Config refuses what the runtime was written to survive | LOW | Allow with a warning (H-39) |
| B-26 | Low disk | `core/runner/runner.go:113-115` (1 GiB floor); `core/runner/measure.go:33` (NAS 5 GiB); doctor rows `runtime_disk`, `shadow_storage` | Handled with explicit rules; the shadow-storage warning is permanent on small servers (H-12) | LOW | Make the thresholds keys or scale them |
| B-27 | Time zone other than India | H-01; `core/schedule/window.go:56` | Every schedule, report, FY boundary and night is computed in India time. A server in another zone runs at the wrong local hour and cuts the night at the wrong local time; `doctor`/docs only say "set the zone to India" (RUNBOOK section 1) | HIGH for non-India sites | Add the `timezone` key (H-01) or at least refuse to install when the machine zone differs, with a clear message |
| B-28 | Installer: x64 only, admin only | `installer/aam.iss:40-41` | `ArchitecturesAllowed=x64compatible`: refuses 32-bit and ARM-native installs (ARM64 runs it under emulation, to verify). Correct for the product | LOW | none |
| B-29 | Installer: no check of the Windows version, free disk, or whether PowerShell, VSS and Task Scheduler are usable | `installer/aam.iss` (no `MinVersion`, no prerequisite page) | An unsupported or damaged host is found only after install, by `aam doctor` | MEDIUM | Add a pre-install page that runs the same checks as doctor `--quick` |
| B-30 | Upgrade stops the service at once, even while a backup runs | P244; `setup/upgrade.go` | Accepted (waived). Documented: do upgrades in the daytime | LOW | none |
| B-31 | Old AAM installs: a fixed list of service names, and install folders `C:\AAMBackup`, `C:\AAMBackup_v113`, `C:\Program Files\AAM Backup*` | `setup/legacy.go:16`, `:134`, `:180-187`; RUNBOOK section 6 | Only tied to the first client's history; a site with none sees nothing. A system drive other than C: with an older install in the same folder name is not recognised | LOW | Compare folder names without the drive letter |
| B-32 | Dashboard binds `0.0.0.0` by default | `config/defaults.go:37` | Reachable on every adapter (limited by the local-subnet firewall rule). A multi-homed server exposes it on both networks | LOW | Default to the first private address or ask at install |
| B-33 | Long output of `schtasks` and task XML | `winsys/task_windows.go:14-60` | Uses `/XML`, which is language-neutral. Works | LOW (positive) | none |

Counts for B: 33 rows. HIGH: B-01, B-02, B-14, B-27 (4). MEDIUM: B-03, B-04, B-05, B-06, B-07, B-13, B-15, B-16, B-17, B-18, B-20, B-22, B-23, B-24, B-29 (15). LOW: B-08, B-09, B-10, B-11, B-12, B-19, B-21, B-25, B-26, B-28, B-30, B-31, B-32, B-33 (14). Of these, 5 are marked "positive" (nothing to fix): B-10, B-11, B-19, B-28, B-33; B-09 is half positive.

Things the code already gets right (keep)
- ACLs by well-known SID, never by localised name (`winsys/acl.go:10-16`).
- System tools started by full System32 path from an allow-list (`winsys/parse.go:44-62`).
- Data root from `%ProgramData%`, binaries from the exe folder (`paths/root_windows.go:19-26`).
- No account is created or deleted (P248); service is Local System.
- A failed destination check never stops an install (P197).
- Clock logic never changes the machine time (P188), so a domain controller is safe.

## Part C. First-run and install experience

### C1. What an installer types or edits by hand today, step by step

The wizard path (INSTALL_DAY_CHECKLIST sections A to E; `docs/RUNBOOK.md` section 6). Steps marked "outside" happen before the wizard and are not in the product.

| ID | Step | Where | Hand work | Could move into the product |
|---|---|---|---|---|
| C-01 | Prepare the server: updates, time zone India, VSS not Disabled, power plan | outside | check each | a pre-install page running the doctor checks (B-29) |
| C-02 | Move data into top-level year folders | outside | client does it | an install-time folder check that names what is missing |
| C-03 | Shadow storage: record `vssadmin list shadowstorage` and `list shadows`, then `vssadmin add shadowstorage /for= /on= /maxsize=` | outside, elevated shell | typed by hand (checklist section B) | a guided doctor action that proposes the command and shows the result; P105 says setup only reports, so this needs an owner decision |
| C-04 | Create the bucket, versioning, lifecycle file, soft-delete off, service account and key | outside, `gcloud` from the installer's own PC | typed commands (checklist section C) | not in the product (P206: done by us); a "bucket check" button that reads versioning needs `storage.buckets.get` (P206 declined) |
| C-05 | Make `C:\aam_stage`, close its ACL with `icacls`, copy the key file and the setup exe there | outside, elevated shell | typed `New-Item` and `icacls` (RUNBOOK section 6 stage folder) | the wizard could read the key file from any folder and shred nothing; the stage folder is only for safety |
| C-06 | Check the NAS: `Test-NetConnection -Port 445`, `net use \\nas\share /user:NAS\user`, `net use ... /delete` | outside | typed | a "Test NAS" button on the wizard page (install already runs advisory probes afterwards, P197) |
| C-07 | Run `AAMBackupSetup-<version>.exe` as administrator: 9 pages (firm and bucket, source, layout, key file, mail account, recipients, dashboard logins, NAS, NAS wake) | wizard | typed | add pages for SMTP host and port, schedule (start time, budget), dashboard port, time zone; validate each page with the same rules as `config/validate.go` |
| C-08 | NAS user as `NASNAME\user` | wizard NAS page | typed, easy to get wrong (error 1312) | validate on the page; offer the detected NAS host name |
| C-09 | NAS MAC and broadcast: left empty until the wake proof passes (Proof 5) | wizard | typed; install prints a detected MAC but does not save it (P198) | offer the detected MAC as a one-click default on the dashboard |
| C-10 | Read the install report; clear every `!!! WARNING` block | wizard last page | read | show the same warnings as dashboard banners (already done for the cloud check, P197) |
| C-11 | Silent or fallback install: write an answers JSON by hand from `docs/answers.sample.json` (Windows paths with `\\`) | file edit | edited by hand, deleted by `aam.exe` after read (copy kept on a pen drive) | a "save answers" option at the end of the wizard, or a `aam install --export-answers` |
| C-12 | Change anything later that is a restart or NAS key: dashboard Settings, then Settings, Restart (one of three recovery restarts, P221, P252); add or remove NAS: re-run `aam install --answers` (this resets other settings, B-01) | dashboard, elevated shell | typed answers file | live reload of bucket, prefix and NAS (A-07, A-13), and a dashboard "Add NAS" form |
| C-13 | Give SYSTEM the permission on a new source folder's parent after a dashboard source change: `icacls "<parent>" /grant "*S-1-5-18:(AD)"` | elevated shell | typed (RUNBOOK section 6, changing the source) | apply it from the settings save (H-41) |
| C-14 | First upload of old years: stage folder, pinned `rclone.exe`, copy commands for NAS and cloud, check commands, then `aam run backup --target nas`, `aam decide adopt_target` for each destination | elevated shell | long typed commands, `ADOPT` typed (RUNBOOK section 6, first upload). P250 says only the old archive is hand-uploaded; the current year is taken by the program | an "import existing data" wizard action for the archive; the adopt step as a dashboard decision button (the dashboard already has decisions) |
| C-15 | `aam doctor` as SYSTEM: a one-shot scheduled task from `tools/client/doctor_as_system.ps1` | elevated shell | script run by hand | a "Check as the service" button on the dashboard (the service can run doctor on itself) |
| C-16 | `aam mail-test`; accept the self-signed certificate warning in each browser | CLI, browsers | typed; click through a warning | dashboard "Send test mail" button; offer the certificate to import (B-17) |
| C-17 | Write down the SHA-256 of the setup exe and the commit; unblock the downloaded exe | outside | copied by hand | publish the hash next to the exe; sign it (B-22) |
| C-18 | Copy the secrets to a pen drive; delete `C:\aam_stage\gcs-key.json` | outside | by hand (P75) | a "Download recovery sheet" action (no key material beyond what the admin already holds) |
| C-19 | Hold, abort, remove: set both schedules to `manual`; `Disable-ScheduledTask`, `Stop-Service`, `Set-Service ... Disabled`; `aam uninstall --keep-data` | dashboard or elevated shell | typed PowerShell | a "Pause backups" switch on the dashboard (the `manual` value already does it for the nights) |
| C-20 | Staff handover: Tally closed at night, no renames, server on, what mails mean | outside | spoken | a one-page handover printed from the dashboard |
| C-21 | Upgrade: run the new setup exe (no pages); `aam install --upgrade` stops the service, keeps `.prev` files, starts the service | wizard | none, but see B-02 | none |
| C-22 | Uninstall: Add or Remove Programs runs `aam uninstall --keep-data`; data stays in `%ProgramData%\AAM` | Windows | none, but see B-02 for the reinstall | none |

Counts for C: 22 steps. By hand today (typed commands or edited files): C-03, C-04, C-05, C-06, C-11, C-12, C-13, C-14, C-15, C-19 = 10. Moveable into the dashboard or a guided setup: C-03, C-06, C-07, C-08, C-09, C-12, C-13, C-14, C-15, C-16, C-19 = 11, 7 of which are also in the by-hand list (this is the shortlist for 2.1).

### C2. A guided first run (proposal, no code)

1. Wizard keeps its pages and adds one page "Advanced (optional)": SMTP host and port, backup start time and budget, time zone, dashboard port, proxy. Defaults shown; each field validated by `config.Validate` through a small `aam validate-answers` call.
2. On "Finish", the wizard saves a copy of the answers (without passwords) next to the install report, so a re-run can start from it (fixes C-11 and the B-01 data loss together).
3. The dashboard opens a first-run page ("Setup checklist") built from `aam doctor` rows: server checks, NAS reachable, bucket reachable (the probe already writes and deletes one object), mail test, source folders found, shadow storage, long paths, certificate. Each row has a button: "Test", "Fix" (where safe) or "Open instructions".
4. NAS add and remove, the source mode's read-only display, and the restart-only keys move to the same page so nothing needs `aam install --answers` after the first install.
5. One "Pause all backups" switch and one "Restart service" button (exists).

## Top 10 by importance

1. **B-01 / A-47**: `aam install --answers` rebuilds config from defaults and silently resets dashboard edits; it is also the only way to add or remove the NAS.
2. **B-02**: uninstall with `--keep-data` then a fresh setup run takes the upgrade path and the program is never copied (from reading).
3. **H-01 / B-27**: the Indian time zone is baked into 49 files; any site outside India runs at the wrong hour.
4. **H-02**: the 23:00 to 06:00 window and its 06:00 hard stop cannot be configured (budgets and start times can).
5. **H-20**: mail is Gmail-shaped (sender must equal user, AUTH PLAIN, STARTTLS, no 465, no host or port page in the wizard).
6. **H-37 / H-38**: cloud is mandatory and GCS-only; the NAS must be a remote UNC path (no USB disk, no NAS-only or cloud-only site).
7. **B-14**: no proxy setting anywhere (rclone, clock check, healthcheck); only machine variables can help (unproven for Local System).
8. **A-07, A-13, A-19 to A-23 / C-12**: bucket, prefix and all NAS keys need a service restart; a "live reload" would match "easily configurable".
9. **B-07 / B-08**: firewall and w32tm output are read by English labels; a localised Windows gives false doctor failures and a firewall rule rebuilt at every start (to verify).
10. **H-23 / B-17**: dashboard TLS is self-signed only; a supplied certificate must be ECDSA P-256 or it is replaced; SANs are never re-checked.

Next in line: H-13 (a constant the owner called adjustable, P190), H-21 (wizard lacks pages), H-25 and B-05 (`C:\Restored`), B-16 (port in use is silent), B-18 (firewall failure stops install).

## Counts

| Part | Rows | Notes |
|---|---|---|
| A1 settings table | 48 | 40 editable on the dashboard, 10 of those need a restart, 7 not editable, 1 other page |
| A2 hard-coded values | 45 | MUST 12, NICE 15, FIXED 16, already configurable 2 (H-04 counted once under MUST) |
| B install anywhere | 33 | HIGH 4, MEDIUM 15, LOW 14 (5 of the LOW are positive findings) |
| C install steps | 22 | 10 by hand today, 11 moveable (7 steps are in both lists) |

## Owner questions this audit raises (policy, not decided here)

1. P89 and P113 fix India time and the April FY. Is 2.1 meant to lift P89 (time zone key) while keeping P113 (April FY)?
2. P57 and P73 fix the night window. Should the window become a setting, with 23:00 to 06:00 as the default?
3. P10 and P40 make the cloud mandatory. May 2.1 allow NAS-only and USB-disk destinations (H-37, H-38)?
4. P227 accepted "restart to apply". Should 2.1 reverse it (live reload of destination keys)?
5. P217 (feature freeze) applies to v1; this audit assumes 2.1 is a new scope.
