# 07 - Acceptance, live-box script, soak, chaos, go/no-go, rollback

Status: build plan rev 1, 2026-11-27. Written by the Opus acceptance writer.
Binding inputs: `00_README_START_HERE.md` (s7 definition of done), `01_REPO_LAYOUT.md`, `03_DATA_AND_FORMATS.md`
(every name used here), `04_FLOWS.md` (E2E ids), `ERRATA.md` (incl. the R3 resolutions), `GO_ARCHITECTURE_V3.md` rev 3 s9/s10.3/s16,
`M0_SPIKE_RESULTS.md` (how the trial box is reached), root `CLAUDE.md` (trial-box rules).

This file owns the ids `LIVE-nn`, `SOAK-nn` and `CHAOS-nn` (00 s4). It never defines a product status, fault code,
config key, constant, settings key, step name, route or verb: those come from 03. Names that belong only to the
test harness (harness scripts, harness task names, evidence file names, data-set names D1-D8, query names Q1-Q14)
are defined here and are never used by product code. Where a product name or rule is missing, the text says
**PROPOSED-ADD** (collected in s9.1). Facts not yet proven are **UNVERIFIED** and tied to an SPK id (s9.3).

Contents: s0 how to use - s1 acceptance per milestone - s2 trial-box environment and isolation - s3 live-box
script per milestone (LIVE) - s4 two-week soak (SOAK) - s5 chaos (CHAOS) - s6 go/no-go for release - s7 rollback
plan - s8 evidence formats - s9 gaps, errata candidates, UNVERIFIED.

---

## s0. How to use this file

1. A milestone is done only when 00 s7 items 1-6 are true. Item 4 ("live-box acceptance steps pass") means: every
   `LIVE-nn` listed for that milestone in s3 has a PASS line in that milestone's evidence note (s8.1), and every
   `CHAOS-nn` scheduled for that milestone in s5 has a PASS line too.
2. CI proves behaviour with fakes (`E2E-nnn` rows of 04, run in a `testseams` build). The trial box proves the same
   behaviour with the real `rclone.exe` v1.76.0, real GCS (test prefix only), a real SMB test share, the real SCM,
   Event Log, DPAPI and Gmail. A LIVE step never replaces an E2E row; it confirms it on real systems.
3. Each LIVE step has: preconditions, commands, expected output, evidence. "Expected" uses only 03 names.
   If the observed result differs from "expected", the step is FAIL. Do not "fix" the expectation. Record the
   observation, stop that milestone's live run, and escalate to Opus (00 s5.4). A wrong expectation is corrected
   only by Opus, in this file, with the reason.
4. Operators: an agent (Sonnet or Opus; Haiku only for read-only evidence collection) drives the box over ssh.
   The owner performs every step marked **OWNER** (secrets entry, Gmail account changes, GCS IAM changes, NAS share
   changes, anything that needs physical presence).
5. Never improvise outside the isolation rules of s2.3. When a step would break one of them, skip it, mark it
   BLOCKED-BY-RULE in the evidence note, and ask the owner.

---

## s1. System-level acceptance criteria per milestone

Format: each criterion is "Given / When / Then", followed by the 04 E2E rows it rests on (run in CI), the SPK ids
of 03 s17 scheduled in that milestone, the LIVE/CHAOS ids that confirm it on the box, and the evidence recorded.
Criterion labels (`M0.1`, `M0.2`, ...) are local to this section.

Evidence common to every milestone (E-common):
- `go build ./...`, `go vet ./...`, `go test ./...` and `go test -tags testseams ./...` output summary (pass counts,
  duration, commit hash), run through `tools/ci.ps1` on Windows; pure packages also on Linux.
- `go test -tags integration ./...` summary from the Windows Server 2016 box for that milestone's `INT-*` tests.
- `govulncheck ./...` output (must be "No vulnerabilities found", or only unreachable findings listed and
  accepted by Opus) - 09 s1 item 3.
- The mutation-check report of `05_TEST_STRATEGY_AND_MATRIX.md` s6 for that milestone (every target killed).
- The milestone evidence note (s8.1) with every LIVE/CHAOS line, and the SPK result table (s8.4).
- Opus verdict line in the session doc (00 s7 item 5), with the SHA256 of the deployed `aam.exe`.

### M0 - manual CLI cloud backup

Ships as: `aam.exe` and `rclone.exe` on the box, foreground `aam run backup --target cloud` (no service).
E2E (CI): E2E-002, E2E-006, E2E-007, E2E-012, E2E-013, E2E-016.
SPK: SPK-01, SPK-02, SPK-04, SPK-05, SPK-06, SPK-07, SPK-08, SPK-09, SPK-10 (local part), SPK-23, SPK-24, SPK-25.

- **M0.1** Given a release-profile build (no `testseams` tag) copied to `C:\Program Files\AAM\` with
  `rclone.exe` whose SHA256 equals `third_party/rclone/v1.76.0/SHA256`, When `aam version` runs, Then it prints
  exactly two lines ("aam <Version> (commit <Commit>, built <BuildDate>)" and "rclone v1.76.0 (pinned)") and exits 0.
  Box: LIVE-01, LIVE-12.
- **M0.2** Given `config.toml` with `source.mode = "whole_drive"`, `source.path` = data set D1, `cloud.prefix` =
  `aam-v2-test/m0` and a valid `gcs_key_json` secret, When `aam run backup --target cloud` runs in the foreground,
  Then exit 0, one `runs` row with `status = SUCCESS`, `status_reason = ''`, `app_version` and `rclone_version =
  v1.76.0` filled, a run folder per 03 s11.1 with `run.jsonl`, `commands.jsonl` (env names only, no secret value),
  `transfer.rclone.jsonl`. Box: LIVE-14.
- **M0.3** Given M0.2 done, When the same command runs again with no source change, Then `SUCCESS` with
  `status_reason = no_changes` (E2E-002). Box: LIVE-15.
- **M0.4** Given `cloud.max_hours = 1` and a transfer that cannot finish in one hour (data set D3 with
  `cloud.bwlimit = "1M"`), When the run ends, Then `PARTIAL` with `status_reason = time_limit` and `fault_code =
  AAM-RUN-01`, exit code 10 recorded in `detail_json.exit_code` and a final stats line present (E2E-013, SPK-23).
  Box: LIVE-16.
- **M0.5** Given `Bin\rclone.exe` renamed away, When a run starts, Then `FAILED` `AAM-TOOL-03` (E2E-007). Box: LIVE-17.
- **M0.6** Every M0 SPK has a recorded result (s8.4). A result that differs from 03 has been applied by Opus to
  03/02 before M1 starts (00 s7 item 6). The golden logs under `testdata/rclone/v1.76.0/` were recorded on the box
  with `tools/record-goldens.ps1`. Box: LIVE-13.

### M1 - unattended nightly cloud backup

Ships as: service `AamBackup` installed by `aam install --answers` (CLI, no wizard yet), tick, catch-up, plain
ACTION mail via Gmail, watchdog task, `last_good_alerts.json`, `notifications.healthcheck_url`, `maintenance.flag`.
E2E (CI): E2E-008, -009, -015, -017, -019, -020, -105, -106, -107, -108, -109, -110, -111, -115, -116, -117, -120,
-122, -124, -125, -126, -127, -128, -129, -130, -131, -132, -133, -139, -140, -141, -142, -165, -166, -175 (CLI
part), -176, -179, -185, -186, -187, -188, -189, -190, -215, -216, -217.
SPK: SPK-16, SPK-21.

- **M1.1** Given a box with no v2 objects (LIVE-00 recon clean), When the owner runs `aam install --answers <file>`
  elevated, Then exit 0; the answers file is zeroed and deleted; local user `AamBackupSvc` exists with
  `SeServiceLogonRight` and `SeBackupPrivilege`; `C:\ProgramData\AAM` ACL is exactly 03 s10.1; service `AamBackup`
  is Automatic (Delayed Start), runs as `.\AamBackupSvc`, recovery 1/5/15 min; task `\AAM\Watchdog` runs as SYSTEM
  every `WatchdogEvery` and at boot + `WatchdogBootDelay`; firewall rule `AAM Dashboard (TCP 8443)` with
  `remoteip=localsubnet`; Event Log source `AamBackup`; settings `installed_at` and `baseline_since:cloud` set;
  Event Log 1000 after start; a manual QUEUED row for cloud (E2E-175 CLI part). Box: LIVE-20.
- **M1.2** Given the service running with `cloud.schedule` set to a test time, When three
  scheduled times pass, Then exactly one `trigger = scheduled` occurrence per day, each good, no MISSED row, 0 alert
  mails, heartbeat age always < 120 s, and the healthcheck URL got `/start` then success per occurrence (E2E-017,
  s18.13). Box: LIVE-22.
- **M1.3** Given the service stopped across one scheduled time and started inside the budget, When the tick runs
  after `StartupGrace`, Then the due occurrence runs once as a catch-up (started_at - scheduled_for >
  `CatchupThreshold`) and no MISSED row is written; and given the service stopped past the budget, Then rows end
  `MISSED` `budget` and one WARNING `AAM-RUN-03` is sent (E2E-105, E2E-106, E2E-107). Box: LIVE-23.
- **M1.4** Given a forced non-healing failure (source folder renamed, exit 3), When the run ends, Then `FAILED`
  `AAM-SRC-01`, one `[AAM ACTION]` mail SENT to the alerts list, a `notifications` row `outcome = SENT` with a
  `message_id`. Box: LIVE-24.
- **M1.5** Given the service stopped by an admin, When the watchdog task runs, Then it starts the service and writes
  Event Log 3000; given a fresh `maintenance.flag`, Then it does nothing (E2E-125, E2E-126). Box: LIVE-25.
- **M1.6** Given a revoked Gmail app password, When a mail is due, Then `FAILED_PERM` with `smtp_code = 535`,
  `mail_banner` = `AAM-MAIL-01`, Event Log 2100, backups unaffected; after `aam set-secret smtp_password` the next SENT
  clears the banner (E2E-140, SPK-16). Box: CHAOS-18.
- **M1.7** Crash safety: a service process kill in `prepare`, `guards`/`plan` (as far as M1 has them) and
  `transfer` gives ABANDONED `crash` + an `after_crash` row that ends good with 0 mails; a second kill of the same
  (occurrence, fy) gives one CRITICAL `AAM-RUN-05` (E2E-116, -117, -120, -124, SPK-21). Box: CHAOS-01..04, CHAOS-07.
- **M1.8** Config and DB faults: an invalid `config.toml` stops the service with exit 5 + Event Log 1900 and the
  watchdog sends CRITICAL `AAM-SYS-12` through `last_good_alerts.json` at most once per `FailureRepeat`; a corrupt
  `aam.db` is auto-restored from the newest good `aam.db.bak-*` with WARNING `AAM-SYS-10` (E2E-131, -186, -215, -217).
  Box: CHAOS-16, CHAOS-17.
- **M1.9** Maintenance: after 8 days, exactly `DBBackupsKept` (7) `aam.db.bak-YYYY-MM-DD` files exist and each
  passes `PRAGMA quick_check` (E2E-166). Box: LIVE-26 (read at the next milestone deploy if the 8 days are not over).

### M2 - safe cloud leg

Ships as: G1, target guard, G3 + decisions (`aam decide`), COPY_ONLY, daily check + AF-12, incidents / deferral /
repeats / RESOLVED, Event Log on run end, clock check, `aam doctor`, GCS noncurrent restore runbook.
E2E (CI): E2E-001, -003, -004, -005, -010, -011, -014, -060, -061, -062, -063, -070, -071, -072, -073, -074, -075,
-076, -078, -080, -081, -082, -083, -084, -085, -086, -087, -088, -090, -091, -092, -093, -099, -118, -123, -135,
-136, -137, -138, -143, -145, -172, -210, -211, -212, -214, -218.
SPK: SPK-12, SPK-13, SPK-14, SPK-19.

- **M2.1** Given the M1 prefix `aam-v2-test/m1` populated without a marker, When the first M2 run happens, Then
  `BLOCKED` `target` `AAM-DST-10` with 1 ACTION; When `aam decide adopt_target --target cloud` is confirmed with
  `ADOPT` and the next run happens, Then the verdict is `ADOPTED`, a marker exists at the prefix root, settings
  `adopted_marker_id:cloud` equals its `marker_id`, the incident closes with `guard_passed` and one RESOLVED threaded
  with `In-Reply-To` (E2E-072, E2E-135). Box: LIVE-30.
- **M2.2** Given `cloud.prefix` changed to an empty `aam-v2-test/m2b` while an adopted id exists, When a run happens,
  Then `BLOCKED` `AAM-DST-09`; after `adopt_target` (write) the next run is `ADOPTED` (E2E-071). Box: LIVE-31.
- **M2.3** G3 boundary on real data: Given `DestFiles` = D and allowance A = min(`guards.max_delete_files`,
  max(`guards.min_delete_floor_files`, floor(D * `guards.max_delete_percent` / 100))), When exactly A source files
  are deleted, Then `SYNC` and the GCS object count drops by A; When A + 1 are deleted, Then `COPY_ONLY` `g3`,
  `AAM-DEL-01` ACTION with the top folders, `detail.deletes_held = true`, nothing deleted on GCS; When the admin
  records `allow_deletes` and the next run happens, Then `SYNC` with `decision_id` set, the decision `USED`, the
  `copy_only` incident RESOLVED (E2E-080, -081, -085). Box: LIVE-32.
- **M2.4** Given a source file held open with FileShare.None during the run, Then `LOCKED_FILES`,
  `detail.locked_paths` contains it, verify excused it (`excused_locked = 1`), Event Log 2001, 0 mails (E2E-003,
  SPK-02). Box: LIVE-33.
- **M2.5** Given a G1 situation (source emptied of real files while GCS has files), Then `BLOCKED` `g1`
  `AAM-SRC-03` and nothing deleted on GCS (E2E-060). Box: LIVE-34.
- **M2.6** Clock: the prepare-phase clock check on the box returns `OK` through the firm's firewall (SPK-19), stored
  in `clock_last`; a seams foreground run with `AAM_FAKE_NOW` = now + 11 min gives `FAILED` `AAM-CLK-03` (E2E-210).
  Box: LIVE-35, CHAOS-15 (box variant).
- **M2.7** `aam doctor` on the box: every check PASS or WARN, exit 0; versioning/soft-delete readable or reported as
  WARN per SPK-14; `--gcs-no-check-bucket` need recorded (SPK-12). Box: LIVE-36.
- **M2.8** Noncurrent restore: the owner restores an older version of a test object through the Cloud Console using
  `docs/runbooks/gcs-noncurrent-restore.md` and the restored bytes match the old version's SHA256 (E2E-172, SPK-13).
  Box: LIVE-37.
- **M2.9** Event Log: every run end of the M2 live run has exactly one 2000/2001/2002/2003 entry with the status of
  03 s4.1 (E2E-145). Box: checked inside LIVE-30..34 (step "Event Log").

### M3 - both legs, whole_drive

Ships as: SMB target (WoL, WNet, free space, `--ignore-case-sync` (R3), `_versions` + purge, delta check on `copied.txt`,
shutdown + `nas_woken_by_us`), transport retry, first-upload state, backup-semantics spike.
E2E (CI): E2E-021..033, E2E-035, E2E-036, E2E-037 (acceptance, real share), E2E-095, -096, -097, -098, -100,
-177, -178, -180, -181, -182, -183.
SPK: SPK-03, SPK-10 (SMB part), SPK-11, SPK-17, SPK-18 (owner present, never this PC), SPK-26.

- **M3.1** Given `[nas]` with `nas.path` = the test share folder (s2.3 rule I-8) and `nas.shutdown_after_backup =
  false`, When the first NAS run happens on an empty folder, Then H7 auto-adopt, then `PARTIAL` `first_upload` per
  session with 0 mails until the last session ends `SUCCESS` and one INFO `AAM-RUN-07` is sent (E2E-070, E2E-180).
  Box: LIVE-40, LIVE-41.
- **M3.2** Given the mirror in place, When a source file is replaced and another deleted, Then the old copies appear
  under `<parent of nas.path>\_versions\<YYYY-MM-DD_HHmm>\` (whole_drive) and the daily check used
  `--files-from-raw copied.txt` (E2E-021, SPK-17). Box: LIVE-42.
- **M3.3** Case-only rename on the real SMB share keeps the file and creates no `_versions` copy of it (E2E-037,
  SPK-03). Box: LIVE-43.
- **M3.4** Backup semantics: running as `.\AamBackupSvc`, a source folder with a DENY ACE for that account is still
  copied (E2E-183, SPK-11). If not, the result is recorded and ACL-denied files become an accepted limitation (owner decision 7, 2026-11-28; listed in the release notes, G-17); M3 still closes. Box: LIVE-44.
- **M3.5** The WNet session is visible to the rclone child (SPK-26): the NAS run succeeds as `.\AamBackupSvc` without a
  drive letter. Box: LIVE-40.
- **M3.6** SMB flap: disabling the test share during the transfer gives `FAILED` `AAM-NAS-07` + one transport retry row
  `not_before = end + RetryAfter`; re-enabled in time, the retry ends good and 0 mails are sent; left disabled, one
  ACTION at the retry's end (E2E-036, -095, -096). Box: CHAOS-12.
- **M3.7** Cloud network cut by a program-scoped firewall rule gives a retryable transport fault and the same retry
  behaviour (E2E-095 analogue). Box: CHAOS-11.
- **M3.8** Remote NAS shutdown (SPK-18) is proven once, only with the owner present (s2.3 rule I-9), on the test NAS share (I-8)
  first, then optionally on the trial NAS. Box: LIVE-45 (OWNER).

### M4 - FY mode

Ships as: pass order, shared budget, activation, previous-FY final-run rule + deadline + H19, folder creation,
per-FY incidents, calendar tests.
E2E (CI): E2E-034, E2E-040..058, E2E-064, E2E-065, E2E-077, E2E-112, E2E-119, E2E-167, E2E-168, E2E-213, E2E-219, E2E-220.
SPK: none new.

- **M4.1** Given `source.mode = "fy"` with data set D4 (`FY25-26`, `FY26-27`) and an install after 2026-04-01, When a
  run happens, Then only the current FY pass runs (`pass_order = 0`), because the previous FY is `retired` at install
  (03 s18.7, E2E-051). Box: LIVE-50.
- **M4.2** Given `fy.overlap_activate_on` set to tomorrow's date (allowed window 10-01..12-31 or 01-01..03-31), When
  maintenance and the next occurrence run after that date, Then folder `FY27-28` + `README_FY.txt` exist in the test
  source, the occurrence has two pass rows in order 0 then 2 written in one transaction, they share one
  `deadline_at`, and a failed pass does not stop the next (E2E-040, -041, -043, -064). Box: LIVE-51.
- **M4.3** The previous-FY final-run rule, April 1 switch, deadline + one CRITICAL `AAM-FY-01` (H19), extend and
  accept-and-retire run on the **box only** with its clock set to the test dates (the clock is changed only in named steps,
  rule I-6): E2E-044..050, E2E-053..058 replayed with the real binary and real rclone local -> local.
  Box-release: none; the calendar variant of CHAOS-15 (s5) is the named clock step on the box.
- **M4.4** Per-FY NAS `_versions` folders `<nas.path>\_versions\<stamp>_<fy>` (E2E-034). Box: LIVE-52.

### M5 - dashboard

Ships as: self-signed TLS, cookie auth, hero, strip, run detail, decision buttons, run now, Settings incl. secrets,
restore page.
E2E (CI): E2E-018, E2E-089, E2E-171, E2E-200..205.
SPK: SPK-15.

- **M5.1** Given the service, When `GET https://localhost:8443/health` runs on the box, Then HTTP 200 and JSON
  `{"service":"ok","heartbeat_age_s":N,"db":"ok"}` with N < 300; from a LAN browser the first visit shows the
  certificate warning once (H13), "Advanced > Continue" works, and the remembered exception per browser is recorded
  (SPK-15). Box: LIVE-60, LIVE-61.
- **M5.2** Login as admin and viewer; viewer cannot POST `/decisions`, `/trigger/backup`, `/settings`; admin actions
  older than `AdminFreshness` ask for the password again; changing the admin password ends both sessions (E2E-204).
  Box: LIVE-62.
- **M5.3** "Run now" twice while the first row is QUEUED gives one occurrence and a 409 (E2E-018); "Allow cleanup and
  run now" after a COPY_ONLY runs SYNC (E2E-089). Box: LIVE-63.
- **M5.4** Settings: a hot key save writes `config.toml.bak`, one `config_changes` row without secrets, and takes
  effect at the next job (E2E-200); a risky key during a RUNNING heavy row is refused with 409 (E2E-201); a new
  Gmail app password with spaces is stored without spaces and the banner clears at the next SENT (E2E-203).
  Box: LIVE-64.
- **M5.5** `/restore` shows the NAS mirror and `_versions` UNC paths and the runbook link (E2E-171). Box: LIVE-65.

### M6 - feature-complete minus PDF

Ships as: weekly audit, retired-FY watch, weekly/monthly HTML + CSV, locked-files escalation, `aam restore` +
Start-menu shortcut, support bundle.
E2E (CI): E2E-113, E2E-144, E2E-150..157, E2E-160..163, E2E-164 (HTML/CSV part), E2E-170.
SPK: none new.

- **M6.1** Weekly audit of both targets ends `VERIFIED`; a file modified after the newest good backup gives
  `PENDING_BACKUP` and no mail; a destination-only object added by hand on the test prefix gives `AUDIT_FAILED`
  `AAM-AUD-01` (E2E-150..152). Box: LIVE-70.
- **M6.2** Retired-FY watch: a file touched in the retired `FY25-26` test folder gives one WARNING `AAM-FY-02` at the
  next audit and none at the audit after (E2E-156; see s9.2 errata candidate X-05). Box: LIVE-71.
- **M6.3** Weekly report (Monday `WeeklyReportSchedule`) and monthly report (`MonthlyReportSchedule`) arrive in the
  reports inbox with the CSV attached, subject per 03 s7.1 (E2E-160, -164). Box: LIVE-72.
- **M6.4** `aam restore` from the cloud test prefix writes into a new `C:\Restored\<YYYYMMDD-HHmmss>\` folder, never
  overwrites, and the restored files' SHA256 equal the source (E2E-170); the Start-menu shortcut starts it elevated
  (PROPOSED G-20 of 04 s30). Box: LIVE-73.
- **M6.5** `aam support-bundle` writes a zip with config (secrets redacted), the last `SupportBundleDays` days of logs,
  the last `SupportBundleRunFolders` run folders, doctor output and versions; a byte search of the zip for the Gmail
  app password, the NAS password and the `private_key` value finds nothing. Box: LIVE-74.
- **M6.6** Locked-files escalation (7 runs) is proven live in the soak (SOAK-05 injection A), because it needs seven
  nights. M6 closes on E2E-144 in CI plus the first 3 nights of a held lock on the box (LIVE-75).

### M7 - client release

Ships as: PDF report, Inno wizard, signing, upgrade + rollback, 2-week soak.
E2E (CI): E2E-121, E2E-164 (PDF), E2E-175 (wizard part), E2E-195..199.
SPK: SPK-20, SPK-22.

- **M7.1** A clean install through the signed Inno wizard ends with a running service, doctor PASS/WARN only, and
  the first upload enqueued (E2E-175 wizard part, SPK-20 ARP MAC). Box: LIVE-80.
- **M7.2** Every shipped `.exe` (setup, `aam.exe`) has a valid Authenticode SHA-256 signature with an RFC 3161
  timestamp (see s9.2 X-06 for `rclone.exe`). Box: LIVE-81.
- **M7.3** Upgrade from the M6 trial build to the release candidate through `aam install --upgrade` while idle:
  flag, stop, `.prev`, `.bak`, new files, start, migration copy if any, flag deleted, `aam doctor --quick` shown
  (E2E-195); "Install now" during a backup gives ABANDONED `upgrade` + a `reason = upgrade` retry that ends good with
  0 mails (E2E-196). Box: LIVE-82, CHAOS-20.
- **M7.4** `aam rollback` restores the previous binaries and the old binary starts on the additive schema
  (E2E-198); a refused rollback (raised `min_reader_version`) exits 5 + Event Log 1901 and `aam rollback` exits 1
  (E2E-199, box only). Box: CHAOS-21.
- **M7.5** The weekly and monthly PDF render with the expected page count (E2E-164, SPK-22). Box: LIVE-83.
- **M7.6** The two-week soak passes every SOAK criterion of s4.4 on the release candidate. Box: SOAK-01..SOAK-30.
- **M7.7** The go/no-go checklist of s6 is all green.

---

## s2. Trial-box environment and isolation

**Test machine (owner decision 13, 2026-11-28).** The trial box, the VM named in older text and the Windows Server 2016 test server reached by `ssh innoviztawinserver2016` are one machine. This file calls it "the box". Wherever older text said VM, it means this machine. v1 is removed from it (owner decision 12), so every v2 install there is a fresh install. Reboots and clock changes are allowed only in the named steps below; the NAS is never powered off by a test without the owner present (rule I-9).

### s2.1 Box facts (from M0_SPIKE_RESULTS step 0; re-checked by LIVE-00 at every session)

| Item | Value |
|---|---|
| Reach | `ssh innoviztawinserver2016` (no scp) |
| Host name | `INNOVIZTA-SERVE` |
| OS | Windows Server 2016 Standard, build 14393; PowerShell 5.1.14393 |
| Disks | C: about 1334 GB free, E: about 199 GB free, F: about 199 GB free |
| Spike work area | `C:\aam-v2-spike` (keeps `bin\rclone.exe` v1.76.0 and spike logs) |
| v2 harness area | `C:\aam-v2-trial\` (created by LIVE-00 on first use): `inbox\`, `tools\`, `evidence\<Mn>\`, `secrets-in\` (admin-only ACL, empty except while the owner places a key file) |
| v2 synthetic data area | `E:\aam-v2-test\` (or F:, if E: is not usable) |

### s2.2 Install profiles

Two ways v2 runs on the box. Both never share a file, folder, service, task, port, bucket prefix or NAS folder with each other.

| Profile | Build | Paths | Service | Used for |
|---|---|---|---|---|
| **trial-release** | release profile (no `testseams` tag), the same binary that would ship for that milestone | `Bin` = `C:\Program Files\AAM`, `Root` = `C:\ProgramData\AAM` (03 s10.1 defaults) | `AamBackup` (`ServiceName`), task `\AAM\Watchdog`, account `.\AamBackupSvc`, Event source `AamBackup`, firewall rule `AAM Dashboard (TCP 8443)` | every LIVE step, the soak, every CHAOS step marked "box-release" |
| **trial-seams** | `-tags testseams` build | `Bin` = `C:\aam-v2-trial\seams\bin`, `Root` = `C:\aam-v2-trial\seams\home` through the testseams `AAM_HOME` override (01 s4 `paths/seams_testseams.go`) | **none**: never installed as a service; only foreground `aam run ...`, `aam watchdog` in a console | CHAOS steps that need `AAM_FAKE_NOW`, fakerclone (`AAM_TOOL_RCLONE`) or a small runtime disk, marked "box-seams" |

Why the release profile keeps the real names: M7 ships these names, so using them also tests the real install path.

Why the seams profile needs one more seam: `aam run` chooses "enqueue" or "foreground" from
`ServiceState(ServiceName)` (02/22_cli s5). A seams CLI with its own `AAM_HOME` would see the release service
`AamBackup` as `running` and enqueue rows into its own (seams) DB, where nothing ever runs them.
**PROPOSED-ADD (s9.1 P-01):** a testseams-only environment override `AAM_SERVICE_NAME` (default `ServiceName`)
read by `internal/cli` and `internal/watchdog` for every SCM call. The seams profile sets it to
`AamBackupSeams` (a name that is never installed), so its CLI always runs in the foreground and its watchdog
never touches the release service. Until P-01 exists, a seams run on the box is allowed only while the release
service is stopped, and stopping it is announced to the owner first (rule I-14).

Forbidden in both profiles on the trial box: the testseams loopback-NAS allowance (it would let
`shutdown /m \\<this box>` power the box off), `nas.shutdown_after_backup = true` (except LIVE-45 with the owner
present), and any `nas.path` whose host is the box itself.

### s2.3 Isolation rules (binding for every LIVE, SOAK and CHAOS step)

| Rule | Text |
|---|---|
| I-4 | Reboots of the box are allowed only inside a named step (CHAOS-08 and the other named reboot steps), announced per I-14. Never shut down, hibernate or log off the box outside a named step; never run `shutdown.exe` against the box except in a named step; never install Windows updates or drivers. |
| I-5 | Never power off any PC through a loopback NAS path (the dev PC or the box). The seams loopback-NAS allowance is never enabled on the box or the dev PC. |
| I-6 | Never change the time zone, W32Time configuration or NTP source. The box clock may change only in a named step (CHAOS-15, and T-CLK in OWNER_DECISIONS decision 2); the step records the real time before, restores it afterwards and records the restore. Outside those steps, a skewed clock is simulated only with `AAM_FAKE_NOW` in a seams foreground run (it changes nothing outside the v2 process). |
| I-7 | GCS: only under the prefix `aam-v2-test/<tag>` (tags in s2.4), with a dedicated test service-account key supplied by the owner (OWNER). Never run any rclone `delete`, `purge`, `sync` or `copy` by hand except against a path that starts with `aam_gcs:<bucket>/aam-v2-test/`; the operator reads the path back before pressing Enter. |
| I-8 | NAS: only a dedicated test share (proposed name `aam-v2-test`) on the NAS, pointing at a dedicated test folder; `nas.path` = `\\<nas host>\aam-v2-test\trial` (whole_drive needs one folder below the share for `_versions`, 03 s8.1). Share creation, quota and enable/disable are OWNER steps. |
| I-9 | Never run a real NAS shutdown unless the owner is present at the NAS and says "go" in the session. `nas.shutdown_after_backup = false` at all other times. WoL is allowed (waking is harmless), but only to the NAS MAC the owner gives. |
| I-10 | Never kill a process by image name (`rclone.exe`, `python.exe`, `aam.exe`). Kill only by PID, and only a PID proven to be v2: the `AamBackup` service PID from `Win32_Service.ProcessId`, or an `rclone.exe` whose `ExecutablePath` is `C:\Program Files\AAM\rclone.exe` or under `C:\aam-v2-trial\`. |
| I-11 | Never edit the hosts file, DNS settings, proxy settings, firewall profiles or any system-wide network setting. The only allowed network fault is a program-scoped outbound block rule named `AAM-TRIAL-BLOCK-<what>` for `C:\Program Files\AAM\rclone.exe` or `aam.exe`, removed at the end of the step (CHAOS-11). DNS cuts (CHAOS-27) run only as a named step on the box, announced per I-14. |
| I-13 | Test data lives only in `E:\aam-v2-test\` (or F:). v2 `source.path` never points at client data before the soak, and at the soak only with the owner's written go (s4.1). |
| I-14 | Announce to the owner before: the first `aam install` (it creates a local user, LSA rights, a service, a task, a firewall rule and an Event Log source), stopping the v2 service while a v2 backup runs, any OWNER step, any CHAOS step that disables a NAS share. CLAUDE.md "tell the owner before anything that stops a backup or touches backup data" applies to v2's own backups too. |
| I-16 | Secrets: the owner enters every secret (Gmail app password, admin password, NAS password, GCS key file) on the box, either into the answers file template or at the hidden `aam set-secret` prompt. An agent never types, prints, logs or passes a secret in a command line, and never copies a key file through its own context. Answers files and key files are deleted (answers: by `aam install`; key: `Remove-Item` after `aam set-secret --from-file`) and their deletion is evidence. |
| I-17 | The repo is public: evidence committed to the repo never contains passwords, keys, e-mail addresses, the bucket name, the NAS host name, client file names or the firm name. Raw evidence (DB snapshots, logs, run folders) stays on the box under `C:\aam-v2-trial\evidence\`. |
| I-18 | Mail: `notifications.alerts` and `notifications.reports` contain only the owner's test inbox; the sender is a dedicated test Gmail account (SPK-16); `firm_name` = `AAM TRIAL`. |
| I-20 | No new software on the box except v2 itself and the harness scripts under `C:\aam-v2-trial\tools\`. A harness tool that needs a download (for example `sqlite3.exe`) needs the owner's approval first. |

### s2.4 Tags, prefixes and folders per milestone

| Milestone | `cloud.prefix` | `nas.path` folder | Source data |
|---|---|---|---|
| M0 | `aam-v2-test/m0` | - | D1, D3 |
| M1 | `aam-v2-test/m1` | - | D1 |
| M2 | `aam-v2-test/m1` (DST-10 test), then `aam-v2-test/m2b` (DST-09 test) | - | D1, D5, D6 |
| M3 | `aam-v2-test/m3` | `\\<nas>\aam-v2-test\trial` | D1, D2 (NAS first upload), D5 |
| M4 | `aam-v2-test/m4` | `\\<nas>\aam-v2-test\trial-fy` | D4 |
| M5, M6 | `aam-v2-test/m4` (kept) | `\\<nas>\aam-v2-test\trial-fy` | D4 + churn |
| M7 soak | `aam-v2-test/soak` | `\\<nas>\aam-v2-test\soak` | D8 (or the owner-approved source, s4.1) |

A risky-key change (03 s8.1 "Risky" column) of `cloud.prefix` or `nas.path` is made only while no heavy row is
RUNNING; the next run then BLOCKs or auto-adopts by design (F-TARGET-GUARD).

### s2.5 Access method and standard checks

**Remote execution.** Run PowerShell on the box with the M0 method: write the script in UTF-8, convert to UTF-16LE,
base64-encode, and call `ssh innoviztawinserver2016 "powershell -NoProfile -EncodedCommand <b64>"` (piping a
multi-line script on stdin silently ran nothing in M0). Put `[Console]::OutputEncoding=[Text.Encoding]::UTF8` and
`[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12` at the top of every script.
Python on the box (harness scripts `query.py` and `phasekill.py` only; the product needs no Python; WHERE a Python interpreter comes from on the box is UNRESOLVED, owner question Q-4 in s9.4, and I-20 applies): `cat <script.py> | ssh innoviztawinserver2016 "<path to python.exe, Q-4> -I -"`
(`-I` isolated mode). The ssh account must be a local Administrator; the
OpenSSH session token is elevated (UNVERIFIED-H1, checked in LIVE-00 with `([Security.Principal.WindowsPrincipal]
[Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole('Administrators')` = True). Verbs that read `Root`
(`status`, `doctor`, `mail-test`, `support-bundle`, `restore`) are run from this elevated session (02/22_cli s15
errata note).

**File transfer (no scp).** Sender: base64 text of the file piped into ssh. Receiver: a PowerShell command sent with
`-EncodedCommand` that reads stdin to the end, base64-decodes it and writes the bytes to `C:\aam-v2-trial\inbox\<name>`.
Files over 8 MiB are sent in 8 MiB parts and joined on the box (UNVERIFIED-H2: stdin size limits of the PowerShell
receiver; LIVE-01 proves it). After every transfer, `Get-FileHash -Algorithm SHA256` on the box must equal the hash
on the dev PC; a mismatch deletes the file and repeats the transfer.

**Harness scripts (PROPOSED-ADD s9.1 P-02):** folder `v2/tools/livebox/` (not yet in 01 s4) with `deploy.ps1`
(transfer + hash + DEPLOY-SWAP), `query.py` (named read-only queries Q1-Q14 below), `gen-data.ps1` (data sets D1-D8),
`churn.ps1` (soak churn), `sample.ps1` (soak sampler), `phasekill.py` (poll phase, kill by PID), `suspend.ps1`
(suspend a PID through `NtSuspendProcess`, harness-only), `evidence.ps1` (collect and snapshot). They are copied to
`C:\aam-v2-trial\tools\`. Until P-02 is approved, the same steps are typed as described here.

**Standard checks (used by many LIVE steps).**

| Check | Command (on the box, elevated) | Expected |
|---|---|---|
| C-VER | `& 'C:\Program Files\AAM\aam.exe' version` | 2 lines: `aam <Version> (commit <Commit>, built <BuildDate>)`, `rclone v1.76.0 (pinned)`; exit 0 |
| C-RCL | `& 'C:\Program Files\AAM\rclone.exe' version` | first line exactly `rclone v1.76.0` (03 s13 row 1) |
| C-HASH | `Get-FileHash 'C:\Program Files\AAM\aam.exe','C:\Program Files\AAM\rclone.exe' -Algorithm SHA256` | equals the build record; rclone equals `third_party/rclone/v1.76.0/SHA256` (exe line) |
| C-SVC | `Get-CimInstance Win32_Service -Filter "Name='AamBackup'" \| Select Name,State,StartMode,StartName,ProcessId,PathName` | `State=Running`, `StartMode=Auto`, `StartName=.\AamBackupSvc` (or `<HOST>\AamBackupSvc`), `PathName` = `"C:\Program Files\AAM\aam.exe"` |
| C-DELAY | `(Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Services\AamBackup').DelayedAutostart` | `1` |
| C-RECOV | `sc.exe qfailure AamBackup` (read-only query; the product does not use sc.exe, the harness may read with it) | three RESTART actions with delays 60000, 300000, 900000 ms |
| C-TASK | `Get-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog' \| Select -Expand Principal; (Get-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog').Triggers` | `UserId = SYSTEM`; a repetition `PT10M` (`WatchdogEvery`) and a boot trigger with delay `PT5M` (`WatchdogBootDelay`) |
| C-FW | `Get-NetFirewallRule -DisplayName 'AAM Dashboard (TCP 8443)' \| Get-NetFirewallAddressFilter` | `RemoteAddress = LocalSubnet` |
| C-USER | `Get-LocalUser AamBackupSvc \| Select Name,Enabled,PasswordExpires` | `Enabled = True`, `PasswordExpires` empty (never expires) |
| C-RIGHTS | `secedit /export /areas USER_RIGHTS /cfg C:\aam-v2-trial\evidence\<Mn>\rights.inf` (export only; the product uses LSA, the harness may read with secedit) then search the file | `SeServiceLogonRight` and `SeBackupPrivilege` lines contain the SID of `AamBackupSvc` (`(Get-LocalUser AamBackupSvc).SID`); `SeRestorePrivilege` does **not** (E-31) |
| C-ACL | `icacls C:\ProgramData\AAM` | `NT AUTHORITY\SYSTEM:(OI)(CI)(F)`, `BUILTIN\Administrators:(OI)(CI)(F)`, `<HOST>\AamBackupSvc:(OI)(CI)(M)`; no `(I)` entries; no `Users` or `Everyone` |
| C-HB | `Get-Content C:\ProgramData\AAM\run\heartbeat` | one JSON line `{"at":..,"pid":..,"version":..,"boot_id":..}`; `at` within the last 120 s; `pid` = C-SVC `ProcessId` |
| C-FLAG | `Test-Path C:\ProgramData\AAM\run\maintenance.flag` | `False` after a successful start |
| C-EVT | `Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='AamBackup';StartTime=<session start>} \| Select TimeCreated,Id,LevelDisplayName,Message` | the IDs the step expects (03 s12), nothing else |
| C-STATUS | `& 'C:\Program Files\AAM\aam.exe' status --json` | keys exactly as 02/22_cli s6.3; `service = running` |
| C-BUSY | `& 'C:\Program Files\AAM\aam.exe' status --busy` | `idle` exit 0, or `busy until about HH:MM` exit 10 |
| C-DOC | `& 'C:\Program Files\AAM\aam.exe' doctor` (from M2) | one line per check `PASS|WARN|FAIL|SKIPPED  <name>  <detail>`; exit 0; no FAIL |
| C-HEALTH | (from M5) PowerShell: set Tls12, set `ServerCertificateValidationCallback` to accept for this process only, `Invoke-WebRequest https://localhost:8443/health -UseBasicParsing` | status 200; body `{"service":"ok","heartbeat_age_s":N,"db":"ok"}`, N < 300 |
| C-RCPROC | `Get-CimInstance Win32_Process -Filter "Name='rclone.exe'" \| Select ProcessId,ParentProcessId,ExecutablePath` | v2 rclone (path `C:\Program Files\AAM\rclone.exe`) only while a v2 step runs; never an orphan after a v2 kill (Job Object, 01 s4 `jobobject_windows.go`) |

**Read-only DB queries (Q1-Q14).** Run by `query.py` (P-02) with Python `sqlite3.connect('file:C:/ProgramData/AAM/aam.db?mode=ro', uri=True)`,
one short query per connection (a long open reader stops WAL checkpoints). Never print `admin_hash`,
`viewer_hash` or any secret. String order on timestamps is valid (03 s1: all values share `+05:30`).

| Q | SQL (parameters in `:name`) | Used for |
|---|---|---|
| Q1 | `SELECT id,job,target,fy,pass_order,trigger,reason,scheduled_for,status,status_reason,phase,mode,fault_code,files_transferred,bytes_transferred,files_deleted,planned_deletes,dest_files,errors,decision_id,started_at,ended_at FROM runs WHERE id >= :since ORDER BY id` | rows of a step |
| Q2 | `SELECT id,job,target,fy,status,phase,not_before,deadline_at FROM runs WHERE status IN ('QUEUED','RUNNING') ORDER BY id` | non-terminal rows |
| Q3 | `SELECT key,class,kind,critical,fault_code,target,fy,guard,sends,first_mailed_at,held_until,followup_run_id,closed_at,close_note FROM incidents WHERE opened_at >= :ts OR closed_at IS NULL` | incidents |
| Q4 | `SELECT id,incident_key,kind,audience,subject,outcome,smtp_code,run_id,created_at FROM notifications WHERE created_at >= :ts ORDER BY id` | mails |
| Q5 | `SELECT key,value FROM settings WHERE key NOT IN ('admin_hash','viewer_hash') ORDER BY key` | settings |
| Q6 | `PRAGMA quick_check; PRAGMA user_version; SELECT value FROM settings WHERE key='min_reader_version'` | integrity, schema |
| Q7 | `SELECT target,fy,MAX(started_at) FROM runs WHERE job='backup' AND status IN ('SUCCESS','COPY_ONLY','LOCKED_FILES') GROUP BY target,fy` | newest good per (target, fy) (03 s4.1 `IsGood`) |
| Q8 | `SELECT id,kind,target,fy,state,created_by,expires_at,used_run_id,params_json FROM decisions ORDER BY id DESC LIMIT 20` | decisions |
| Q9 | `SELECT run_dir,detail_json FROM runs WHERE id = :id` | one row's detail |
| Q10 | `SELECT job,target,scheduled_for,COUNT(*),GROUP_CONCAT(fy||':'||status||':'||IFNULL(status_reason,''),' ') FROM runs WHERE scheduled_for >= :from GROUP BY job,target,scheduled_for ORDER BY scheduled_for` | occurrence accounting |
| Q11 | `SELECT id,at,actor,diff_json FROM config_changes WHERE at >= :ts ORDER BY id` | config saves |
| Q12 | `PRAGMA page_count; PRAGMA page_size; SELECT COUNT(*) FROM runs; SELECT COUNT(*) FROM notifications` | DB growth |
| Q13 | `SELECT phase,pid FROM runs WHERE status='RUNNING' AND job=:job AND target=:target` | phase poll for kills |
| Q14 | `VACUUM INTO :snapshot_path` (on the read-only connection; UNVERIFIED-H3 that `mode=ro` allows it; fallback: copy `aam.db` + `-wal` while the service is stopped) | evidence snapshot |

### s2.6 Synthetic data sets (harness, `gen-data.ps1`)

All under `E:\aam-v2-test\` (rule I-13). File content is random bytes (not zeros), so MD5/size checks are meaningful.
Each set writes a `MANIFEST.csv` (relative path, size, SHA256) next to it (outside the source folder) for later
comparison.

| Set | Folder | Content |
|---|---|---|
| D1 small | `src\d1\` | 2,000 files, about 1 GiB, 3 folder levels; sizes 1 KiB..50 MiB; 50 zero-byte files; names with spaces, an Indian-script name (Malayalam and Devanagari), a name with `#` and `&`; one path longer than 260 characters; 10 files with the read-only attribute; `desktop.ini` and `Thumbs.db` in two folders (G1 ignore list) |
| D2 big | `src\d2\` | 200 files of 200 MiB (about 40 GiB) for the NAS first-upload sessions (LIVE-41) |
| D3 slow | `src\d3\` | 25 files of 200 MiB (5 GiB) for the time-limit run (LIVE-16) |
| D4 FY | `fysrc\` | `FY25-26\` (copy of 500 D1 files) and `FY26-27\` (copy of D1); the parent `fysrc\` is `source.path` in fy mode |
| D5 special | `src\d1\special\` (inside D1 when used) | `locked\held.xlsx` (held by a background job with FileShare.None), `deny\secret.txt` (DENY read ACE for `AamBackupSvc` only, SPK-11), `case\Report.xlsx` (renamed to `report.xlsx` by LIVE-43), `junction\` (a junction to `src\d1\a\`, G1 must skip it) |
| D6 deletes | (an action, not a set) | deletes exactly N files chosen from D1 by `MANIFEST.csv`, N computed from Q1 `dest_files` of the newest row (LIVE-32) |
| D7 many | `src\d7\` | 50,000 files of 1-4 KiB (about 150 MiB) so that `size`, `dryrun` and `check` take minutes (phase-kill CHAOS) |
| D8 soak | `soaksrc\` | FY layout like D4, about 20 GiB, 30,000 files; daily churn by `churn.ps1` (s4.2) |

Data generation is heavy disk I/O and runs on its own, not during a backup.

### s2.7 Cleanup (per milestone, and at the end of the trial)

Per milestone (LIVE-05): keep the install (it is upgraded by DEPLOY-SWAP), keep GCS test prefixes that a later
milestone uses (s2.4), delete synthetic sets no later milestone uses, delete `C:\Restored\<stamp>\` folders created
by tests, remove every `AAM-TRIAL-*` firewall rule, empty `C:\aam-v2-trial\inbox\` and `secrets-in\`.

End of the trial (LIVE-99, after the release decision; OWNER confirms each line):
1. `aam uninstall --purge` (elevated). Expected: exit 0; service, task, firewall rule and Event Log source removed;
   `C:\ProgramData\AAM` removed. Whether the local user `AamBackupSvc` and its LSA rights are removed follows
   02/20_setup s6; if they remain, the owner decides whether to remove them (`Remove-LocalUser AamBackupSvc`).
2. Delete `C:\Program Files\AAM\` if anything remains.
3. GCS: delete the objects under `aam-v2-test/` only, with the test key, using `rclone delete aam_gcs:<bucket>/aam-v2-test/<tag>`
   per tag after reading the path back (rule I-7); noncurrent versions age out by the bucket lifecycle (accepted).
   The owner then revokes the test key in IAM.
4. NAS: the owner deletes the `aam-v2-test` share and its folder.
5. Delete `E:\aam-v2-test\`, `C:\Restored\` (only if LIVE-00 showed it did not exist before), `C:\aam-v2-trial\`
   (after copying the evidence the owner wants to keep).

---

## s3. Live-box script per milestone (LIVE-nn)

Id blocks: LIVE-00..09 common, LIVE-10..19 M0, LIVE-20..29 M1, LIVE-30..39 M2, LIVE-40..49 M3, LIVE-50..59 M4,
LIVE-60..69 M5, LIVE-70..79 M6, LIVE-80..89 M7, LIVE-99 end of trial. Unused numbers are free for later rows of
that block; numbers are never reused.

### Common steps

**LIVE-00 Preflight recon (read-only, start of every session).**
- Commands: host name, OS build, `$PSVersionTable`, free space per drive, `Get-Service Aam*`, elevated-session
  test (s2.5), `Test-NetConnection storage.googleapis.com -Port 443`, `w32tm /query /status` (read-only),
  `Get-Service AamBackup -ErrorAction SilentlyContinue`, `Test-Path` of `C:\ProgramData\AAM`, `C:\Program Files\AAM`,
  `C:\Restored`; `Get-ScheduledTask -TaskPath '\AAM\'`; `Get-LocalUser AamBackupSvc`; `Get-NetTCPConnection
  -LocalPort 8443 -State Listen`; `[Diagnostics.EventLog]::SourceExists('AamBackup')`; C-RCPROC.
- First session only (before M1 install): v1 is removed (owner decision 12), so no `Aam*` service, `\AAM\` task, folder or user may exist; every v2 object above must be absent (no service, no folders, no task,
  no user, port 8443 free, source not registered). Otherwise stop and ask Opus.
- Later sessions: v2 objects match the last evidence note.
- OWNER: confirms the test NAS share and test bucket (Q-3). Written into the evidence note.
- Expected: elevated = True; GCS port reachable. Evidence: the full output.

**LIVE-01 Build and transfer.**
- Dev PC: `tools/ci.ps1` green on the commit; `tools/build.ps1` release profile; record SHA256 of `aam.exe`.
- Transfer `aam.exe` to `C:\aam-v2-trial\inbox\` (s2.5); `rclone.exe` is copied on the box from
  `C:\aam-v2-spike\bin\rclone.exe` after its SHA256 equals the pinned exe hash.
- Expected: both hashes match. Evidence: hashes, byte sizes, transfer method used (proves UNVERIFIED-H2).

**LIVE-02 DEPLOY-SWAP (M2..M6 builds onto an installed M1+ service; M7 uses `aam install --upgrade` instead).**
This is the manual equivalent of F-UPGRADE steps 1-6, because `install --upgrade` arrives only in M7.
1. C-BUSY must be `idle` (exit 0); if busy, wait (never swap during a backup).
2. Write `C:\ProgramData\AAM\run\maintenance.flag` with `{"purpose":"upgrade","created_at":"<now IST RFC 3339>","by":"<DOMAIN\user>"}` (03 s10.4).
3. `Stop-Service AamBackup`; wait for `Stopped` (at most 60 s; if `StopPending` > 60 s, collect evidence and ask Opus).
4. Copy `aam.exe` to `aam.exe.prev` in `C:\Program Files\AAM\` (overwrite the older `.prev`); copy
   `C:\ProgramData\AAM\config.toml` to `config.toml.bak`.
5. Copy the new `aam.exe` from the inbox; C-HASH.
6. `Start-Service AamBackup`. Expected within 60 s: C-SVC Running; C-FLAG False; C-EVT shows 1000 with the new
   version in the message; C-HB fresh with the new `version`; if the build has a new migration: file
   `C:\ProgramData\AAM\aam.pre-<NNN>.db` exists and Q6 `user_version` = NNN; Q2 shows no RUNNING row older than the start.
7. From M2: C-DOC with no FAIL.
- Failure at step 6 (service does not stay Running): read C-EVT (1900/1901), copy `aam.exe.prev` back over
  `aam.exe`, start, and escalate (this is the s7 rollback in manual form).

**LIVE-03 Post-deploy health.** C-VER, C-RCL, C-HASH, C-SVC, C-DELAY, C-RECOV, C-TASK, C-FW, C-USER, C-ACL, C-HB,
C-FLAG, C-STATUS, (M2+) C-DOC, (M5+) C-HEALTH. Expected: as in s2.5.

**LIVE-04 Evidence snapshot.** Q14 into `C:\aam-v2-trial\evidence\<Mn>\aam-<stamp>.db`; copy the day's
`logs\aam-*.jsonl` and `logs\watchdog-*.jsonl`, the run folders of the step's rows (Q9 `run_dir`) and the C-EVT output
into the same folder. Never copy `secrets.dpapi` or `last_good_alerts.json`.

**LIVE-05 Milestone cleanup.** s2.7 per-milestone list. Expected: no `AAM-TRIAL-*` firewall rule;
C-RCPROC shows no v2 rclone.

### M0 (LIVE-10..19)

Preconditions: LIVE-00 (first session), LIVE-01. No service is installed in M0. The owner has supplied a test GCS
service-account key with `roles/storage.objectAdmin` on the test bucket (or on the bucket with an IAM condition
limited to the `aam-v2-test/` prefix) and has placed it in `C:\aam-v2-trial\secrets-in\` (rule I-16).

**LIVE-10 Root layout and manual ACL.** M0 has no `aam install`, so `Root` would inherit the default
`C:\ProgramData` ACL (Users can read). Before any secret exists:
`New-Item -ItemType Directory C:\ProgramData\AAM` then
`icacls C:\ProgramData\AAM /inheritance:r /grant:r "SYSTEM:(OI)(CI)F" "Administrators:(OI)(CI)F"`.
Copy `aam.exe` and `rclone.exe` into `C:\Program Files\AAM\`. Expected: C-ACL shows only SYSTEM and
Administrators (no service identity yet). Evidence: icacls output.

**LIVE-11 Config and secret.** Write `C:\ProgramData\AAM\config.toml` (schema_version 1; `firm_name = "AAM TRIAL"`;
`source.mode = "whole_drive"`; `source.path = "E:\aam-v2-test\src\d1"`; `cloud.bucket` = test bucket;
`cloud.prefix = "aam-v2-test/m0"`; `notifications.smtp_username`, `sender` and `alerts` = test accounts (rule I-18)).
OWNER: `aam set-secret gcs_key_json --from-file C:\aam-v2-trial\secrets-in\<key>.json`, then
`Remove-Item` of the key file. **Gap:** 02/22_cli schedules `set-secret` (CLI-028/029) in M1; M0 needs the
`gcs_key_json` path (s9.1 P-03). Expected: "Saved gcs_key_json for <client_email>"; `secrets.dpapi` exists; the key
file is gone. Evidence: command output with the e-mail redacted; `Test-Path` of the key file = False.

**LIVE-12 Version checks.** C-VER, C-RCL, C-HASH. Expected: s2.5. Evidence: output.

**LIVE-13 Spikes and goldens on the box.** Run the M0 SPK procedures of 03 s17 that need the box (others run on the
dev PC or box): SPK-07 and SPK-25 (`size --json` and `lsjson --max-depth 1` on a missing prefix
`aam-v2-test/m0-missing`: exit 3 or exit 0 + empty), SPK-08 (env-only named remote, no config file: the rclone log
says the config file was not found and the command still works), SPK-09 (dry-run lines for delete, move with
`--track-renames`, copy, against `aam-v2-test/m0-spk09`), SPK-02 (byte-range lock with `LockFileEx`), SPK-05 (kill
during a transfer: is a final stats line written), SPK-23 (`--max-duration` + `--cutoff-mode SOFT` gives exit 10 and a
final stats line), SPK-24 (`--bwlimit 1` stall: stats lines keep coming), SPK-06 (`check --combined` symbols `-` and
`!`), SPK-01 (published `SHA256SUMS` line for the zip), SPK-04 (rclone docs exit table), SPK-10 local part. For
raw rclone commands the key is given through the env names of 03 s13.3 from a file in `secrets-in\` that the owner
places for this step only and removes after it (rule I-16). Then `tools/record-goldens.ps1` writes
`testdata/rclone/v1.76.0/` logs (copied back to the dev PC for commit after a secret scan).
Expected: one result per SPK in s8.4 format; any difference from 03 goes to Opus before M1.

**LIVE-14 First manual cloud run.** `& 'C:\Program Files\AAM\aam.exe' run backup --target cloud` (service not
installed -> foreground with `backup.lock`, 02/22_cli s5). Expected: one line per phase and a final line
"whole drive: Completed (<n> files, <bytes>)"; exit 0; Q1 one row `job=backup, target=cloud, fy='', trigger=manual,
status=SUCCESS, status_reason=''`, `files_transferred` = 2,000 (D1 count minus the zero files rclone still counts as
transfers: record the actual; it must equal the `Copied (new)` lines in `transfer.rclone.jsonl`), `errors = 0`;
the run folder holds the files of 03 s11.1 for the steps M0 runs; `commands.jsonl` `env` lists names only and no
argv element contains key material (search for `private_key`: 0 hits). Evidence: LIVE-04 snapshot.

**LIVE-15 No-change run.** Same command again. Expected: SUCCESS `no_changes`; label "No changes" in the CLI line;
`files_transferred = 0`, `bytes_transferred = 0` (E2E-002).

**LIVE-16 Time-limit run.** Set `cloud.max_hours = 1` and `cloud.bwlimit = "1M"`; `source.path = E:\aam-v2-test\src\d3`;
`cloud.prefix = "aam-v2-test/m0-d3"`. Run. Expected after about 1 h: PARTIAL `time_limit`, `fault_code =
AAM-RUN-01`, `detail.exit_code = 10`; the transfer log ends with a stats line (SPK-23); exit 1 (not good). Restore
`cloud.max_hours = 6`, `cloud.bwlimit = ""`, `source.path` = D1, `cloud.prefix = aam-v2-test/m0`.

**LIVE-17 Missing rclone.** Rename `C:\Program Files\AAM\rclone.exe` to `rclone.exe.away`; run; rename back; C-RCL.
Expected: FAILED `AAM-TOOL-03`; exit 1; no rclone process started (C-RCPROC empty for v2) (E2E-007).

**LIVE-18 M0 close-out.** LIVE-04. Archive `C:\ProgramData\AAM` to `C:\aam-v2-trial\evidence\M0\root-archive\`
(without `secrets.dpapi`), then delete `C:\ProgramData\AAM` so that M1 is a first install (`installed_at` = M1 install
time). Keep the `aam-v2-test/m0` objects (no later use; delete in LIVE-05 of M1). LIVE-05.

### M1 (LIVE-20..29)

Preconditions: M0 done; LIVE-00 shows no v2 objects except `C:\Program Files\AAM\` binaries; owner told (rule I-14);
the test Gmail account has 2-step verification and an app password (SPK-16, OWNER); an optional healthcheck URL
(OWNER; if none, the healthcheck parts are skipped and marked SKIPPED-NO-URL).

**LIVE-20 Install from answers (CLI).** The agent writes an answers template (03 s10.8 fields) at
`C:\aam-v2-trial\inbox\answers.json` with every non-secret field filled: `firm_name = "AAM TRIAL"`, `source_mode =
"whole_drive"`, `source_path = "E:\\aam-v2-test\\src\\d1"`, `bucket`, `prefix = "aam-v2-test/m1"`, `nas_enabled = false`,
`alerts`/`reports` = test inbox, `service_account = ""`, `cloud_schedule` = a test time,
`healthcheck_url`. OWNER fills `gcs_key_path`, `gmail_address`, `gmail_app_password`, `admin_password`.
OWNER runs `& 'C:\Program Files\AAM\aam.exe' install --answers C:\aam-v2-trial\inbox\answers.json` elevated.
Expected: exit 0 "Done."; `Test-Path` of the answers file = False; LIVE-03 checks all as s2.5; Q5 has
`installed_at`, `baseline_since:cloud`, `min_reader_version = 1`; Q6 `user_version = 1`; C-EVT 1000; Q2 shows one
manual QUEUED (then RUNNING) cloud row; `C:\ProgramData\AAM\last_good_alerts.json` exists (not read). The first
upload ends SUCCESS (D1 is small, so one session). Evidence: LIVE-04.

**LIVE-21 Idempotent re-run.** OWNER re-runs install with a new answers file holding the same values. Expected:
exit 0; Q5 `installed_at` unchanged; C-SVC/C-TASK/C-FW/C-ACL unchanged; no second firewall rule (E2E-176).

**LIVE-22 Three unattended nights.** Do nothing for three scheduled times. Expected per night: Q10 one occurrence
with one row, `trigger=scheduled`, good; started within `TickInterval` after `scheduled_for` (no `StartupGrace`
effect); Q4 0 alert mails; C-HB fresh at every check; healthcheck receives `<url>/start` and `<url>` (owner checks the
healthcheck dashboard); `logs\aam-<date>.jsonl` has `tick`, `enqueue`, `run_start`, `run_end` events. Daily
`maintenance` row SUCCESS at `MaintenanceSchedule`; one `aam.db.bak-<date>` per day.

**LIVE-23 Catch-up and budget.** (a) Announce (rule I-14). `Stop-Service AamBackup` 10 min before the cloud
`scheduled_for`; `Start-Service` 20 min after it. Expected: no enqueue before `StartupGrace` ends; then one row with
that `scheduled_for`, `trigger=scheduled`, good; `started_at - scheduled_for > CatchupThreshold` (catch-up); no
MISSED row; 0 mails. (b) Next day with `cloud.max_hours = 1` (edited before the stop; hand edits apply at start): stop
10 min before, start 75 min after `scheduled_for`. Expected: the row ends `MISSED` `budget` without any phase; one
WARNING `AAM-RUN-03`; the next day runs normally (E2E-106). Restore `cloud.max_hours`.
The watchdog may restart the stopped service within `WatchdogEvery`; to keep the stop, create a fresh
`maintenance.flag` with purpose `upgrade` before stopping (the service deletes it at start). Record which method was used.

**LIVE-24 Plain ACTION mail.** Rename `E:\aam-v2-test\src\d1` to `d1.away`; `aam run backup --target cloud` (service
running -> enqueue). Expected: "Queued backup cloud (1 pass(es), first row <id>)..." exit 0; the row ends FAILED with
`fault_code = AAM-SRC-01` (exit 3 -> 03 s5 row 9; at M2 the G1 walk gives the same code); Q4 one ACTION SENT with
`message_id`; the test inbox shows `[AAM ACTION] AAM TRIAL - Source folder not found` (OWNER confirms); healthcheck
`/fail`. Rename back; next run good. (At M2 this also gives RESOLVED; at M1 RESOLVED is not yet required.)

**LIVE-25 Watchdog basics.** (a) Fresh flag: create `maintenance.flag` (purpose `upgrade`), `Stop-Service AamBackup`,
`Start-ScheduledTask -TaskPath '\AAM\' -TaskName Watchdog`; expected: service stays Stopped; `logs\watchdog-<date>.jsonl`
shows the flag rule. (b) Delete the flag; start the task again; expected: service Running within 60 s, C-EVT 3000,
`run\watchdog_state.json` `starts` has one entry (E2E-125, E2E-126 first part).

**LIVE-26 DB backups.** At the M2 deploy (at least 8 days after LIVE-20): `Get-ChildItem C:\ProgramData\AAM\aam.db.bak-*`
shows exactly 7 files; Q6 `quick_check` on a copy of the oldest returns `ok` (E2E-166).

**LIVE-27 Foreground run while the service is stopped, and lock held (E2E-019, SPK-21).** With the flag method of
LIVE-23, stop the service; run `aam run backup --target cloud` (foreground) and, while it runs, run the same in a
second session. Expected: first exit 0; second exit 4 "Another AAM process holds the backup lock..."; then kill the
first foreground process by PID during its transfer (rule I-10), run again: it gets the lock (OS released it), its
sweep marks the killed row ABANDONED `crash`, and the after_crash row runs. Start the service; delete the flag if left.

M1 CHAOS on the box: CHAOS-01, -02, -03 (as far as M1 has those phases), -04, -07, -09, -16, -17, -18, -19 (s5).

### M2 (LIVE-30..39)

Preconditions: LIVE-02 DEPLOY-SWAP to the M2 build; LIVE-03 green; LIVE-26 recorded.

**LIVE-30 DST-10 and adopt (E2E-072, -135).** Wait for (or trigger with `aam run backup --target cloud`) the first M2
run on `aam-v2-test/m1`. Expected: BLOCKED `target` `AAM-DST-10`; `detail.verdicts` has `TARGET BLOCK AAM-DST-10`;
no `size`/`dryrun`/`transfer` step in `commands.jsonl`; 1 ACTION; C-EVT 2003. Then `aam decide adopt_target
--target cloud` and type `ADOPT`. Expected: "Saved (decision <id>)."; Q8 OPEN `adopt_target` with `action":"write"`.
Next run: verdict `ADOPTED`; marker at `aam-v2-test/m1/.AAM_TARGET_MOUNTED` (seen in `marker_read` after re-read);
Q5 `adopted_marker_id:cloud` = that id; decision USED; then G3: the dry-run plans 0 deletes -> SYNC; SUCCESS; the
`blocked` incident closes `guard_passed`; one RESOLVED whose `In-Reply-To` is the ACTION's `Message-ID` (OWNER checks
the thread in the inbox). C-EVT 2000.

**LIVE-31 DST-09 (E2E-071).** Set `cloud.prefix = "aam-v2-test/m2b"` (empty) while idle (risky key). Run. Expected:
BLOCKED `AAM-DST-09` (an adopted id exists, root empty); 1 ACTION. `aam decide adopt_target --target cloud` + `ADOPT`.
Next run ADOPTED (write), `baseline_since:cloud` re-set (E-09), SUCCESS (a first upload of D1), RESOLVED. Then set
`cloud.prefix` back to `aam-v2-test/m1`: expected BLOCKED `AAM-DST-08` (marker id differs from the adopted id) ->
adopt `read` -> ADOPTED (E2E-073). Note: each prefix switch is a human event by design.

**LIVE-32 G3 boundary on real GCS (E2E-080, -081, -085).** Read Q1 `dest_files` D of the newest row. Compute
A = min(500, max(20, floor(D * 10 / 100))) with the defaults (record the formula with the real numbers).
(a) Delete exactly A files from D1 (D6). Run. Expected: `detail.plan.planned_real = A`, `allowance = A`, mode SYNC,
the transfer argv has `--max-delete N` with N = allowance + moves (cloud) per 03 s18.6 step 6 and ER-01 (R3: the old "expected + allowance" wording is superseded; formula decided 2026-11-28, final value after the T-ER01 experiments) (record N),
`files_deleted = A`, SUCCESS; GCS count (next `size`) = D - A. (b) Copy the deleted files back from the
`src\d1-backup` copy made before (a), run (uploads), then delete A' + 1 files where A' is the new allowance. Expected:
COPY_ONLY `g3`, `AAM-DEL-01` ACTION with `planned_real` and up to `DiffTopFolders` folders; transfer argv `copy`
without `--max-delete`; `detail.deletes_held = true`; no GCS deletion (count unchanged). (c) `aam decide allow_deletes
--target cloud` + `ALLOW`; expected Q8 `cap = N + max(DecisionToleranceFloor, ceil(N * DecisionTolerancePercent / 100))`
with N = `planned_real`, `expires_at = created_at + DecisionTTL`. Next run: SYNC, `decision_id` set, deletes applied,
decision USED, `copy_only` RESOLVED. Evidence: numbers table A, A', N, cap, max-delete argv values.

**LIVE-33 Locked file (E2E-003, SPK-02).** Start a background PowerShell job that opens D5 `locked\held.xlsx` with
FileShare.None for 2 h; run. Expected: LOCKED_FILES; `detail.locked_paths` = the relative path; `locked.txt` in the
run folder; verify `excused_locked >= 1` (or 0 if the file never existed on GCS: record which); `deletes_held = true`;
C-EVT 2001; 0 mails. Stop the job; next run SUCCESS and the file is on GCS.

**LIVE-34 G1 (E2E-060, -062).** Point `source.path` at an empty folder `E:\aam-v2-test\src\empty` that contains only
`desktop.ini`, `Thumbs.db` and a junction to D1 (risky key, while idle). Run. Expected: BLOCKED `g1` `AAM-SRC-03`
(destination has files); no dry-run, no transfer; GCS count unchanged; 1 ACTION. Set `source.path` back; next run
closes the incident (`guard_passed`) with RESOLVED.

**LIVE-35 Clock check (SPK-19).** After any M2 run: Q9 `detail.clock.result = OK`, `source = google`,
`skew_s` within `ClockSkewLimit`; Q5 `clock_last` matches. If the result is UNVERIFIED (TLS-inspecting firewall),
record the error text and escalate (SPK-19).

**LIVE-36 Doctor (SPK-12, SPK-14).** C-DOC. Expected: no FAIL; record each check line; versioning / soft-delete either
read (PASS/WARN with the values) or reported as not readable with an objectAdmin key (SPK-14 result). SPK-12: run once
with `--gcs-no-check-bucket` removed in a seams foreground run against the test prefix and record whether rclone
needs `storage.buckets.get` (result to Opus).

**LIVE-37 Noncurrent restore drill (E2E-172, SPK-13, OWNER).** Pick a D1 file F with SHA256 H1. Modify F (new
SHA256 H2), run a backup (GCS now holds H2 current and H1 noncurrent). OWNER follows
`docs/runbooks/gcs-noncurrent-restore.md` in the Cloud Console to download or restore the noncurrent version of
`aam-v2-test/m1/<F>`. Expected: the downloaded bytes have SHA256 H1. The runbook is corrected if any step differs.

M2 CHAOS on the box: CHAOS-05, CHAOS-06, CHAOS-15 (box-seams variant), CHAOS-22, CHAOS-26.

### M3 (LIVE-40..49)

Preconditions: DEPLOY-SWAP to M3; OWNER created the share `aam-v2-test` on the NAS with Change rights for
`<HOST>\AamBackupSvc` or the NAS user (OD3), folder `trial` empty; OWNER gives the NAS MAC and the broadcast address
if WoL is used; `nas.shutdown_after_backup = false`; the `[nas]` table is added while idle and the service restarted
(`[nas]` is restart-only, 03 s8.1).

**LIVE-40 NAS H7 and WNet (E2E-070, SPK-26).** Config `[nas]`: `nas.path = "\\<nas>\aam-v2-test\trial"`,
`nas.schedule` at a test time, `nas.max_hours = 4`. Source D1. First run (manual). Expected: if WoL enabled and
the NAS is off: magic packet, port 445 opens, `StabilityWait`, `nas_woken_by_us` set; WNet connection made by the
service (no drive letter); probe exit 3 or empty -> ADOPTED write; marker `\\<nas>\aam-v2-test\trial\.AAM_TARGET_MOUNTED`;
`baseline_since:nas` set; SYNC; transfer argv has `--ignore-case-sync --track-renames --delete-after --create-empty-src-dirs
--backup-dir \\<nas>\aam-v2-test\_versions\<YYYY-MM-DD_HHmm>` (whole_drive: parent of `nas.path`); check argv
`--files-from-raw <run_dir>\copied.txt`; SUCCESS; one INFO `AAM-RUN-07` (first good run in first-upload state);
no shutdown (`detail.shutdown.attempted = false`).

**LIVE-41 First-upload sessions (E2E-180, -182).** Plan this over a weekend (about 2-3 days of heavy NAS traffic; OWNER agrees). Set
`nas.path = "\\<nas>\aam-v2-test\trial-big"` (empty, adopt write as LIVE-31), `source.path` = D2 (40 GiB),
`nas.bwlimit = "1M"` (about 3.5 GiB per hour, so one 10 h session moves about 35 GiB). Run.
Expected: session 1 ends PARTIAL `first_upload` after `FirstUploadSessionHours`, 0 mails, no `AAM-RUN-01`; a
continuation row `trigger=retry, reason=first_upload` is queued at the back; if the nightly `nas.schedule` comes
first, the continuation is deleted and the scheduled rows carry `deadline_at = scheduled_for + FirstUploadSessionHours`
(E2E-182); the last session ends SUCCESS and one INFO `AAM-RUN-07`. The watchdog raises no `AAM-SYS-03` meanwhile.
Afterwards set `nas.bwlimit = ""`, `source.path` = D1, `nas.path` back to `trial` (BLOCKED `AAM-DST-08` + adopt read).

**LIVE-42 Versions and daily check (E2E-021, SPK-17, SPK-10 SMB).** Replace 3 D1 files, delete 2, rename one folder.
Run. Expected: `_versions\<stamp>\` holds the 3 old versions and the 2 deleted files (the rename is a move with
`--track-renames`, not a delete: SPK-10 records whether moves count toward `--max-delete`); `copied.txt` lists the 3
new files (relative to `source.path`, SPK-17); the check (row 11) passes; SUCCESS.

**LIVE-43 Case-only rename on SMB (E2E-037, SPK-03).** Rename D5 `case\Report.xlsx` to `report.xlsx`. Run. Expected:
the mirror still holds exactly one copy of the file (either name; record which); `_versions` gets no copy of it;
`files_deleted = 0` for it; SUCCESS. Repeat with the reverse rename.

**LIVE-44 Backup semantics as `.\AamBackupSvc` (E2E-183, SPK-11).** Add D5 `deny\secret.txt` with a DENY read ACE for
`AamBackupSvc` only (the operator keeps Full). Run. Expected: the file is on the NAS mirror and its SHA256 equals the
source. (R3: SeBackupPrivilege is NOT proven: the service must call `winsys.EnablePrivilege("SeBackupPrivilege")` before spawning rclone, and this step must pass as `.\AamBackupSvc`, not as an administrator.) If not copied: record the result; ACL-denied files become an accepted limitation (owner decision 7, 2026-11-28; release notes G-17), M3 still closes; any ACL rewrite on client data still needs the owner's explicit go (architecture s12). Remove the DENY ACE afterwards.

**LIVE-45 Remote shutdown (SPK-18) - OWNER present, optional on the trial NAS.** Run first on the test NAS share (I-8) (box rows of
05). On the trial NAS only if rule I-9 holds: set `nas.wol.enabled = true` and `nas.shutdown_after_backup = true`,
NAS off, run once. Expected: woken by us, backup good, `shutdown /m \\<nas> /s /t 60 /f /c "AAM Backup finished"`
in `commands.jsonl`-equivalent log, port 445 closed within `ShutdownVerifyTimeout`, `detail.shutdown.verified = true`,
`nas_woken_by_us` cleared. Then set `nas.shutdown_after_backup = false` again; OWNER powers the NAS back on if needed.

M3 CHAOS: CHAOS-08 (box), CHAOS-10, CHAOS-11, CHAOS-12, CHAOS-14 (OWNER), CHAOS-13 (box, or box-seams).

### M4 (LIVE-50..59)

Preconditions: DEPLOY-SWAP to M4; data set D4.

**LIVE-50 FY mode, previous FY retired at install (E2E-051).** While idle set `source.mode = "fy"`,
`source.path = "E:\aam-v2-test\fysrc"`, `cloud.prefix = "aam-v2-test/m4"` (empty -> DST-09 -> adopt write),
`nas.path = "\\<nas>\aam-v2-test\trial-fy"` (same). Run both targets. Expected: Q1 rows only with `fy = FY26-27`,
`pass_order = 0`; no `FY25-26` row; Q5 shows no `fy_state` key or `fy_state:<t>:FY25-26 = retired` (record which; 03
s18.7 "effective state"); objects under `aam-v2-test/m4/FY26-27/`; NAS `_versions` folder names end `_FY26-27` (E2E-034).

**LIVE-51 Activation of the next FY (E2E-040, -041, -043, -064).** Set `fy.overlap_activate_on` to tomorrow's MM-DD
(must be inside 10-01..12-31 or 01-01..03-31; on 2026-11-27 that is `11-28`). After the next `maintenance` and the next
scheduled occurrence: folder `fysrc\FY27-28\` with `README_FY.txt` exists (owned by the service identity's
create-folder right on the parent, F34); the occurrence has two rows per target, `pass_order` 0 then 2, same
`scheduled_for` and `deadline_at`, written in one transaction (their `enqueued_at` equal); the `FY27-28` pass gives
SUCCESS `nothing_to_do` (empty folder, empty destination). Then hold a file locked in `FY26-27` only: the FY26-27
pass is LOCKED_FILES and the FY27-28 pass still runs (E2E-043 analogue). Afterwards set `fy.overlap_activate_on`
back to `12-31` (the FY27-28 pass then stops appearing until Dec 31).

**LIVE-52 Per-FY versions.** With the two passes active, replace one file in each FY. Expected: two `_versions`
folders `<stamp>_FY26-27` and `<stamp>_FY27-28` (E2E-034).

M4 calendar work (box, named clock step under rule I-6): CHAOS-15 calendar variant (s5).

### M5 (LIVE-60..69)

Preconditions: DEPLOY-SWAP to M5; the owner's PC is on the same subnet.

**LIVE-60 Health and TLS.** C-HEALTH. Expected: 200 and the JSON of 03 s14. `Get-ChildItem C:\ProgramData\AAM\tls`
shows `server.crt` and `server.key`; `icacls server.key` allows only SYSTEM, Administrators and the service identity.
Stop the service (flag method) and call C-HEALTH: connection refused (no listener). Start again.

**LIVE-61 Browser (SPK-15, H13, OWNER).** OWNER opens `https://INNOVIZTA-SERVE:8443/` (and by IP) in Chrome, Edge and
Firefox: one warning, "Advanced > Continue", the login page. Close and reopen the browser the next day: record whether
the warning returns (SPK-15). No HSTS header in the response (`Invoke-WebRequest` headers list on the box).

**LIVE-62 Auth (E2E-204).** OWNER: login admin; set a viewer password; login viewer in a second browser. Viewer sees
`/status`, `/runs`, `/decisions`, `/restore`; a viewer POST to `/trigger/backup` is refused. Admin changes the admin
password: both sessions return to `/login`. Wrong password: about 1 s delay (`LoginFailDelay`).

**LIVE-63 Run now and cleanup buttons (E2E-018, -089).** OWNER clicks "Run now" for cloud twice within 10 s. Expected:
Q2 one manual occurrence; the second click shows 409. Create a COPY_ONLY as LIVE-32 (b), then "Allow cleanup and run
now". Expected: decision with `run_now = true`, a manual occurrence, SYNC, USED, RESOLVED.

**LIVE-64 Settings (E2E-200, -201, -203).** Change `cloud.max_hours` 6 -> 7 on Settings. Expected: `config.toml.bak` =
the previous file; Q11 one row `[{"key":"cloud.max_hours","old":"6","new":"7"}]`; the next occurrence's
`deadline_at` = `scheduled_for` + 7 h. During a RUNNING cloud row change `guards.max_delete_files`: 409, file
unchanged. Gmail app password: OWNER enters a new app password with spaces on Settings; `aam mail-test`: SENT. Set
`cloud.max_hours` back to 6.

**LIVE-65 Restore page (E2E-171).** `/restore` as viewer: the UNC path of `nas.path`, the `_versions` path
(`<nas.path>\_versions` in fy mode), the folder naming, and the link to the noncurrent runbook.

M5 CHAOS: none new (re-run CHAOS-04 once to see the dashboard progress and the ABANDONED label).

### M6 (LIVE-70..79)

Preconditions: DEPLOY-SWAP to M6.

**LIVE-70 Weekly audit (E2E-150, -151, -152, -154, -155).** `aam run weekly_audit --target cloud` and `--target nas`
(enqueued). Expected: VERIFIED per pass. Then modify one source file after the newest good
backup and run the audit: PENDING_BACKUP, no mail. Then OWNER uploads one extra object by hand into
`aam-v2-test/m4/FY26-27/extra.txt` (Cloud Console): the audit ends AUDIT_FAILED `AAM-AUD-01`, 1 ACTION; delete the
object, run again: VERIFIED and RESOLVED. NAS audit with WoL: one wake for all NAS passes.

**LIVE-71 Retired-FY watch (E2E-156).** Touch one file in `fysrc\FY25-26\` (retired at install). Run the audit twice.
Expected: one WARNING `AAM-FY-02` after the first audit, none after the second. See X-05 (no `fy_retired_at` for an FY
that was retired implicitly at install): if no WARNING appears, record it as a finding for Opus, not as PASS.

**LIVE-72 Reports (E2E-160, -164 HTML/CSV).** Wait for Monday `WeeklyReportSchedule` and the 1st `MonthlyReportSchedule`
(or `aam run weekly_report` / `monthly_report`). Expected: `[AAM REPORT] AAM TRIAL - Weekly backup report <from>..<to>`
with a CSV in the reports inbox (OWNER); Q1 the report row SUCCESS; the HTML shows the period's rows and no MISSED
noise for retired passes (E2E-113).

**LIVE-73 Restore from cloud (E2E-170).** Elevated: `& 'C:\Program Files\AAM\aam.exe' restore`; answer: FY `FY26-27`,
folder `a`, default destination. Expected: "done, N files in C:\Restored\<YYYYMMDD-HHmmss>\a"; exit 0; every restored
file's SHA256 equals the D4 `MANIFEST.csv`; a second restore into the same stamp is impossible (new stamp each time);
nothing in `fysrc\` changed. The Start-menu shortcut "Restore from cloud" exists and asks for elevation (G-20).
Delete `C:\Restored\<stamp>` after the check.

**LIVE-74 Support bundle.** `aam support-bundle`. Expected: "Support bundle written: C:\ProgramData\AAM\support\aam-support-<stamp>.zip";
OWNER runs a byte search of the zip for the Gmail app password, the NAS password and a 20-character piece of the GCS
`private_key`: 0 hits (the agent never sees the values: the owner runs the search with the values typed at a hidden
prompt into a one-off PowerShell function). The zip holds config with secrets redacted, `SupportBundleDays` days of
logs, `SupportBundleRunFolders` run folders, doctor output, versions.

**LIVE-75 Locked file, first nights.** Hold D4 `FY26-27\locked\held.xlsx` open (FileShare.None) by a background job
started before the cloud window and renewed daily for 3 nights. Expected: LOCKED_FILES each night, 0 mails (the 7-run
escalation completes in the soak, SOAK-05 A).

### M7 (LIVE-80..89)

**LIVE-80 Wizard install on a clean box (E2E-175, SPK-20).** Signed setup on a Server 2016 box with the test NAS share (I-8) as the target.
Expected: the wizard pages of 02/30_installer; MAC filled from ARP (SPK-20); the last page text (H13); LIVE-03 checks
on the box; first upload enqueued per target whose doctor checks pass.

**LIVE-81 Signatures.** `Get-AuthenticodeSignature` on the setup exe and `C:\Program Files\AAM\aam.exe`: `Status = Valid`,
`SignerCertificate` = the owner's code-signing certificate, `TimeStamperCertificate` not empty. `rclone.exe`: see X-06.

**LIVE-82 Upgrade on the box (E2E-195).** Box at the M6 build, idle. OWNER runs the release-candidate setup (or
`aam install --upgrade` from the new files). Expected: `maintenance.flag` created then deleted; service stopped and
started; `aam.exe.prev` and `rclone.exe.prev` exist; `config.toml.bak` equals the old config; if a migration exists,
`aam.pre-<NNN>.db`; doctor quick output shown; C-EVT 1001 then 1000 with the new version; Q2 no stuck row.

**LIVE-83 PDF reports (E2E-164, SPK-22).** Weekly and monthly reports carry a PDF; it opens; page count as the golden.

**LIVE-84 Soak start.** s4.

### LIVE-99 End of trial
s2.7 "End of the trial" list, after the go/no-go decision of s6.

---

## s4. Two-week soak (SOAK-nn, milestone M7)

### s4.1 Setup

- **SOAK-01 Build and install.** The release candidate (signed, the exact files the client would get), installed on the
  box by the wizard over the existing install (upgrade path, LIVE-82) or fresh after `aam uninstall --purge`
  (Opus chooses and records). No binary, `rclone.exe` or risky-key change during the soak (s4.5 restart rule).
- **SOAK-02 Configuration.** `source.mode = "fy"`, `source.path` = D8 `E:\aam-v2-test\soaksrc` (default), both legs:
  `cloud.prefix = "aam-v2-test/soak"`, `nas.path = "\\<nas>\aam-v2-test\soak"`; schedules at test times; `jobs.weekly_audit` default `weekly sun 06:00`; `jobs.weekly_report = true`,
  `jobs.monthly_report = true`; `nas.wol.enabled` as the owner decides; `nas.shutdown_after_backup = false`; guards
  defaults; healthcheck URL set (OWNER). The window must include a Sunday audit twice, a Monday report twice and,
  if possible, the 1st of a month (monthly report). If the soak runs across the `fy.overlap_activate_on` date, the
  next-FY pass activation is part of the soak (expected, not an injection).
  **Soak source (s9.4 Q-1, ANSWERED 2026-11-28: synthetic D8):** soak on the firm's real source (read-only for v2 except FY folder creation in the
  source parent) or on D8. Default D8. Real data only with the owner's written go, and then the v2 targets are still
  the test prefix/share.
- **SOAK-03 Sampler.** Harness task `\AAMTrial\SoakSample` (not under `\AAM\`, so the product never sees it; runs as
  SYSTEM every 5 min) runs `sample.ps1`, appending one line to `C:\aam-v2-trial\evidence\soak\samples-<YYYY-MM-DD>.jsonl`
  (format s8.2). It reads only: process counters of the `AamBackup` PID, `run\heartbeat`, `/health`, file sizes under
  `Root`, free space, v2 rclone PIDs.
- **SOAK-04 Churn.** Harness task `\AAMTrial\SoakChurn` daily at a fixed time outside every v2 heavy window runs
  `churn.ps1` on D8 current FY: +60 new files (about 300 MiB), 40 modified, 10 deleted, 1 folder of 5 files renamed,
  every action logged to `evidence\soak\churn-<date>.csv`. Deletes stay below the allowance (10 + 5 moves; cloud
  backstop counts moves, 03 s18.6 step 6).

### s4.2 Daily check (SOAK-06, once per day at a fixed time, e.g. 10:00 IST)

1. C-SVC, C-HB, C-HEALTH, C-RCPROC, C-STATUS.
2. Q10 from the soak start: compare with the expected occurrence list computed from the schedules (every `daily`,
   `weekly`, `monthly` time of every enabled (job, target) plus `WeeklyReportSchedule`, `MonthlyReportSchedule`,
   `MaintenanceSchedule`, from soak start + `StartupGrace` to now).
3. Q2: no row RUNNING longer than `deadline_at + HardKillGrace`; no QUEUED row older than its `deadline_at`.
4. Q3 + Q4 since the last check: every mail and every opened incident is matched to an entry of the injection log
   (s4.3) or to an expected report/INFO mail; anything else is "unexplained".
5. Q7: data age per target.
6. C-EVT of the last 24 h: one run-end event per terminal row (03 s12 mapping), no 1900/1901, 3000 only for planned
   injections.
7. Sizes: `aam.db`, `aam.db-wal`, `logs\`, `run_logs\`, count of `aam.db.bak-*`; Q6 on a copy of the newest `.bak`.
8. Write `evidence\soak\day-<nn>.json` (s8.3) with verdict PASS/FAIL and the reasons.

### s4.3 Planned injections (registered before the soak starts; each with its expected mails)

| Injection | Day | Action | Expected (03/04) |
|---|---|---|---|
| A locked file | 2 to 10 | hold `soaksrc\FY26-27\locked\held.xlsx` open (FileShare.None) across both backup windows every night | LOCKED_FILES every night per target (amber, 0 mails); on the 7th consecutive run per target (`LockedEscalationRuns`) one ACTION `AAM-LCK-01` per target with key `locked:<t>:FY26-27:AAM-LCK-01:<hash>` (E2E-144); release on day 10 -> the next good run closes it `file_copied` -> one RESOLVED per target |
| B mass delete | 6 | `churn.ps1 -MassDelete` deletes allowance + 1 files in FY26-27 (allowance computed from Q1 `dest_files`) | COPY_ONLY `g3` + one ACTION `AAM-DEL-01` per target; day 7 morning the admin clicks "Allow cleanup" on the dashboard for both targets; next nights SYNC, decisions USED, one RESOLVED per target (E2E-085) |
| C crash | 9 | kill the `AamBackup` PID once during the NAS transfer (rule I-10) | ABANDONED `crash` phase `transfer`; SCM recovery restart; `after_crash` row ends good; 0 mails (E2E-117); the NAS `.partial` leftovers end in `_versions` (04 s10 C1) |

Expected mails over the soak: weekly reports (2), monthly report (0 or 1), A: 2 ACTION + 2 RESOLVED, B: 2 ACTION +
2 RESOLVED, nothing else. Anything else is a FAIL of SOAK-10.

### s4.4 Pass criteria (each must hold over the whole 14 days)

| ID | Criterion | How measured |
|---|---|---|
| SOAK-10 | Zero unexplained mails | every Q4 row with `audience = alerts` and `outcome = SENT` matches s4.3; every REPORT/INFO row is an expected report or `AAM-RUN-07`; the owner's inbox count equals the SENT count (no mail outside the DB except none expected from the watchdog fallback) |
| SOAK-11 | Zero missed occurrences | no row with `status = MISSED` (any reason); every expected occurrence of s4.2 step 2 has at least one row with that `scheduled_for` |
| SOAK-12 | Every occurrence and pass accounted for | per backup occurrence: the set of `fy` values equals the expected passes of 03 s18.7 at its enqueue time; per (occurrence, fy) the newest row is good, or is explained by s4.3; every `weekly_audit` row VERIFIED or PENDING_BACKUP; every `weekly_report`, `monthly_report`, `maintenance` row SUCCESS; no row RUNNING or QUEUED past its deadline |
| SOAK-13 | Data age within target | at every 5-min sample after the first good run: now - newest good `started_at` per target <= 24 h + `max_hours` of that target (cloud 30 h, nas 28 h with defaults); zero `AAM-SYS-03` |
| SOAK-14 | DB growth bounded | `aam.db` + `aam.db-wal` <= 64 MiB at day 14; `aam.db-wal` <= 32 MiB at every sample; daily growth of `aam.db` <= 2 MiB; Q6 `quick_check = ok` daily on a `.bak` copy |
| SOAK-15 | Log growth bounded | `logs\` grows <= 20 MiB per day; each `run_logs\<day>` folder <= 2 x the median day folder of the soak; runtime drive free space never below 10 GiB (well above `MinFreeRuntimeBytes`) |
| SOAK-16 | Memory stable | `PrivateMemorySize64` of the `AamBackup` process: baseline = median of day 2 samples; every sample of days 8-14 <= max(1.5 x baseline, baseline + 64 MiB); median of day 14 <= median of day 7 + 10 % (excluding the restart after injection C, which starts a new baseline for the new PID) |
| SOAK-17 | Handles and threads stable | `HandleCount`: median of day 14 <= 1.2 x median of day 2 + 50; thread count median day 14 <= median day 2 + 20 |
| SOAK-18 | Service availability | heartbeat age <= 120 s in >= 99.9 % of samples, the exceptions only inside injection C; C-HEALTH 200 in the same samples; zero watchdog actions (Event Log 3000) except for injection C's restart if the watchdog was the one that restarted it |
| SOAK-19 | No orphan rclone | no v2 `rclone.exe` alive when no v2 row is RUNNING (C-RCPROC in every sample) |
| SOAK-20 | Event Log consistent | per terminal row exactly one run-end event of 03 s12; no 1900/1901/2100 |
| SOAK-21 | Maintenance and retention | `maintenance` SUCCESS daily; from day 8 exactly 7 `aam.db.bak-*`; no run folder or log file older than `RetentionDays` (trivially true in 14 days: the purge call is seen in `logs` as event `retention`) |
| SOAK-22 | Weekly audit and reports | 2 audits per target VERIFIED or PENDING_BACKUP; 2 weekly reports (and the monthly if in window) received with CSV + PDF |
| SOAK-23 | Restore drill inside the soak | on day 12: NAS Explorer restore of one file from the mirror and one from `_versions` (OWNER), `aam restore` of one folder from cloud with SHA256 match, and the noncurrent runbook once more (OWNER) |
| SOAK-25 | Data correct at the end | day 14: `aam run weekly_audit` on both targets VERIFIED; plus a harness comparison of D8 `MANIFEST` (regenerated) against `rclone lsjson --hash` of the NAS mirror (read-only, test path only) |

### s4.5 Restart rule and verdict

- Any change to `aam.exe` or `rclone.exe`, any risky-key change, any un-planned service restart, or a FAIL of SOAK-10..25
  ends the soak. Opus classifies the cause: a product defect -> fix through the normal chunk process, new release
  candidate, soak restarts at day 1. A harness or environment cause (for example the owner's NAS was off for
  maintenance) -> Opus may extend the soak by the lost days instead, with the reason recorded.
- A hot config change is allowed only if it was planned in s4.3 before the start.
- Verdict: `docs/v2-lean/evidence/SOAK_<start date>_REPORT.md` (s8.3) with one line per SOAK-10..25 and Opus's
  signature line. All PASS = M7.6 done.

---

## s5. Chaos (CHAOS-nn)

Where: **box-release** = trial-release profile on the box; **box-seams** = trial-seams profile (foreground) on the
box; the box is the only place for real power cuts, clock jumps (named steps only), DNS cuts and full disks of the
system drive). Every CHAOS step starts with LIVE-00 and C-BUSY idle (unless the step needs a running row), and ends
with LIVE-04 and the expected-vs-observed table of s8.1.

**Phase-kill method (box-release).** `phasekill.py` polls Q13 every 200 ms on one read-only connection. When
`phase` equals the target phase, it reads the `AamBackup` PID from C-SVC and runs `Stop-Process -Id <pid> -Force`
(TerminateProcess = crash; rule I-10). The Job Object closes and kills the v2 rclone child (C-RCPROC must show none
within 5 s). SCM recovery restarts the service after 60 s. Phases that are too short to catch: use D7 as the source
so that `guards` (`size`) and `plan` (`dryrun`) take minutes; `prepare` and `post` may stay too short on the box:
after 5 failed attempts the step is marked COVERED-BY-CI (E2E-116/118) plus the box power-cut variant, not FAIL.

| ID | M | Where | Scenario and method | Expected (rows, statuses, mails) | Ref |
|---|---|---|---|---|---|
| CHAOS-01 | M1 | box-release | kill in `prepare` (phase-kill) | after restart: row ABANDONED `crash`, phase `prepare`, `ended_at` set; QUEUED `retry` row `reason=after_crash`, same `scheduled_for`, `deadline_at`, `fy`, `pass_order`, `not_before` NULL; `AAM-RUN-04` incident held (`held_until`, `followup_run_id`); retry ends good -> incident closed, 0 mails; `commands.jsonl` of the dead row has no `transfer` step | E2E-116, 04 s10 C2 |
| CHAOS-02 | M2 | box-release | kill in `guards` (D7, during `size`) | as CHAOS-01 with phase `guards`; nothing changed on the target; the retry re-runs probe..size | E2E-116 |
| CHAOS-03 | M2 | box-release | kill in `plan` (D7, during `dryrun`) | as CHAOS-01 with phase `plan`; no transfer happened | E2E-116 |
| CHAOS-04 | M1 | box-release (cloud) and M3 (nas) | kill in `transfer` (D3 cloud; D2 subset NAS) | ABANDONED `crash` phase `transfer`; no orphan v2 rclone; cloud: no partial objects (uploads atomic); NAS: up to `TransfersNAS` `.partial` files left; the after_crash row re-runs guards and plan (its dry-run plans those partials as deletes, below allowance) and ends good; partials end in `_versions`; 0 mails | E2E-117, 04 s10 C1 |
| CHAOS-05 | M2 | box-release | kill in `verify` (D7 cloud, during `check`) | ABANDONED phase `verify`; retry good (transfer has nothing to do, `no_changes`); 0 mails | E2E-118 |
| CHAOS-06 | M2 | box-release | kill in `post` | ABANDONED phase `post` (if caught); retry good; 0 mails. Usually COVERED-BY-CI | E2E-118 |
| CHAOS-07 | M1 | box-release | crash loop: kill in `transfer`, then kill the after_crash row in `transfer` too | second ABANDONED of the same (occurrence, fy): no third row; one CRITICAL `[AAM CRITICAL] ... Backup was interrupted twice and was stopped` (`AAM-RUN-05`, class `crash_loop`); the held `AAM-RUN-04` is released (mailed now); next scheduled occurrence runs normally and its good run closes both with RESOLVED | E2E-120 |
| CHAOS-08 | M3 | box | real power cut: hard reset of the box during each of `prepare`, `guards`, `plan`, `transfer`, `verify`, `post` (box run with fakerclone `sleep_ms` per step to hit each phase) | after boot: DB opens, `quick_check` ok (WAL + `synchronous=FULL`); the RUNNING row becomes ABANDONED `crash` with the phase; after_crash row; `backup.lock` acquired (SPK-21); for `transfer`: as CHAOS-04 | E2E-115..118, E2E-124 |
| CHAOS-09 | M1 | box-release | SCM stop during transfer: `Stop-Service AamBackup` (announced, rule I-14) | rclone killed after `StopGrace`; row ABANDONED `stop`, `detail.killed = stop`; Event Log 1001; at the next start the sweep writes an `after_crash` row (03 s18.3); it runs good; 0 mails | E2E-189 |
| CHAOS-10 | M3 | box-seams (a), box-release (b) | rclone hang. (a) fakerclone `hang` with constant stats tuple, `stats.every_ms = 1000`: 30 identical lines. (b) suspend the v2 `rclone.exe` PID (`suspend.ps1`, rule I-10) during a cloud transfer with `cloud.max_hours = 1` | (a) killed `stall`, FAILED `AAM-TOOL-02`, one transport retry row (E2E-012). (b) R3: the process is silent, so the time-based trip fires after `rclone.no_output_minutes` (set it to 10 for the test): `killed = stall`, FAILED `AAM-TOOL-02`, one transport retry row (E2E-012b); restore `cloud.max_hours` and `rclone.no_output_minutes` | E2E-012, E2E-015 |
| CHAOS-11 | M3 | box-release | GCS network cut: `New-NetFirewallRule -DisplayName AAM-TRIAL-BLOCK-RCLONE -Direction Outbound -Program 'C:\Program Files\AAM\rclone.exe' -Action Block` 2 min into a cloud transfer (rule I-11). Variant 1: remove the rule after 10 min. Variant 2: keep it until the retry has failed. Variant 3: block also `aam.exe` (clock check offline) | the transfer ends exit 1 (or `stall`) with a transport phrase -> FAILED with a retryable cloud transport fault (`AAM-CLD-01` or `AAM-CLD-02`, 03 s5 row 11) and one `reason=transport` row with `not_before = ended_at + RetryAfter`; incident held. V1: retry good, 0 mails. V2: one ACTION at the retry's end, one key. V3: `detail.clock.result = UNVERIFIED` (offline fallback, `AAM-CLK-02` in detail only, no mail) and the same transport result. Rule removed at the end (`Get-NetFirewallRule -DisplayName AAM-TRIAL-*` empty) | E2E-095, -096, F-CLOCK 1 |
| CHAOS-12 | M3 | box-release + OWNER | SMB flap: OWNER disables the test share (`Remove-SmbShare aam-v2-test` on the NAS, folder kept; or revokes share access) 2 min into a NAS transfer. V1: re-enable after 10 min. V2: keep disabled for 40 min | FAILED `AAM-NAS-07` (row 11), retry row +`RetryAfter`; V1: retry good (guards re-measured, marker re-read), 0 mails; V2: retry FAILED (`AAM-NAS-01` or `-07`), one ACTION. | E2E-036, -095, -096 |
| CHAOS-13 | M3 | box (preferred) or box-seams | runtime disk full. Box-release: fill the system drive until free < `MinFreeRuntimeBytes`. Box-seams: `AAM_HOME` on a 3 GiB VHDX mounted to a folder (no drive letter; created with `diskpart` `create vdisk` and removed after; announced, rule I-14), filled to < 1 GiB free. Variant: free = 0 bytes | FAILED `AAM-SYS-05` in `prepare`, no rclone `transfer` call, 1 ACTION. Variant 0 bytes: the row cannot be written; it stays QUEUED, no rclone call, and runs after space is freed (arch s9 "a run whose row cannot be written never starts"; E2E-020 analogue) | E2E-008 |
| CHAOS-14 | M3 | box-release + OWNER | NAS test quota: OWNER sets an FSRM hard quota on `aam-v2-test\trial` = used + 2 GiB; add 3 GiB of new files to the source | expected: FAILED `AAM-DST-11` with planned bytes and free bytes in the detail, before the transfer (03 s18.6 step 8). UNVERIFIED-H4: whether `GetDiskFreeSpaceExW` on the UNC path returns the quota-limited free space; if it returns the volume free space, the transfer starts and fails on "not enough space": record the observed status (expected per 03 s5 row 12: PARTIAL `errors` `AAM-RUN-02`) and escalate to Opus | E2E-027 |
| CHAOS-15 | M2 (box-seams), M4 (box calendar), M2 (box jumps) | box-seams: `AAM_FAKE_NOW` = now + 11 min in a foreground run (box clock untouched, rule I-6). Box (named clock step, I-6): host time sync off; jump +1 year with the service running, ticks, jump back; jump -2 h; calendar: set the box clock to 2027-03-31 23:50, 2027-04-01 00:10, 2027-04-30 23:50, 2027-05-01 06:00 and run E2E-044..050/053..058 with real rclone local -> local | box-seams: FAILED `AAM-CLK-03`, no transfer, 1 ACTION (`clock:-:-:AAM-CLK-03`); a normal run after it: `OK` -> RESOLVED. Box jumps: rows for the wrong time FAIL in prepare; after the fix the real due is enqueued once (F-CLOCK 5). Box calendar: each E2E row's expected rows and mails (one CRITICAL `AAM-FY-01` on 05-01, none on 04-30) | E2E-210..214, E2E-044..058 |
| CHAOS-16 | M1 | box-release | DB corruption. Stop the service (flag method). Move `aam.db`, `-wal`, `-shm` to `evidence\<Mn>\db-real\`. Copy a corrupted copy in: a copy of the real `aam.db` whose bytes 100..4195 are overwritten with zeros (harness). Start. Variant: also move all `aam.db.bak-*` aside and put corrupted copies in their place | expected: `aam.db.corrupt-<YYYYMMDD-HHmmss>` created; newest good `.bak` restored; Q5 `db_restored_from` = its file name; one WARNING `AAM-SYS-10`; service Running; rows since that backup are missing (expected, 04 s22 step 4). Variant: exit 5, Event Log 1901, service not running; the next watchdog run sends one CRITICAL `AAM-SYS-11` via `last_good_alerts.json`. Restore: stop, put the real files back, start, Q6 ok | E2E-215..217 |
| CHAOS-17 | M1 | box-release | config corruption. (a) add `unknown_key = 1` to `config.toml` and restart the service. (b) add `smtp_password = "x"` (a fake value, not the real one). (c) truncate the file to half its bytes. Run the watchdog task twice within 12 h, once after | (a) service exits 5, Event Log 1900 with the key and line; SCM recovery tries again (same result); watchdog: one CRITICAL `AAM-SYS-12` via `last_good_alerts.json`; second run suppressed (`fallback_sent`); after `FailureRepeat` sent again. (b) the specific message "a secret must not be in config.toml; use aam set-secret". (c) same as (a) with the parse error. Restore by copying `config.toml.bak` (or the evidence copy) back; start; the backups resume; no `AAM-SYS-12` RESOLVED (class `system` has none) | E2E-131, E2E-186 |
| CHAOS-18 | M1 | box-release + OWNER | Gmail 535: OWNER revokes the test account's app password; trigger an ACTION (LIVE-24 method) | Q4 `FAILED_PERM`, `smtp_code = 535`; Q5 `mail_banner` `{"code":"AAM-MAIL-01",...}`; Event Log 2100; the backup itself unaffected; healthcheck still pinged; SPK-16 reply text recorded. OWNER creates a new app password, `aam set-secret smtp_password`; `aam mail-test` SENT; banner cleared | E2E-140 |
| CHAOS-19 | M1 | box-release | watchdog kill rule: `suspend.ps1` suspends the `AamBackup` PID (during a cloud transfer, D3 + bwlimit) | within about 40 min (`HeartbeatStaleKill` 30 min + up to `WatchdogEvery`): watchdog terminates the process, Event Log 3000, one WARNING `AAM-SVC-04`; the v2 rclone child dies with the Job Object; SCM recovery (or rule 1) restarts the service; sweep: ABANDONED `crash` + after_crash row that ends good; the next watchdog run with a fresh heartbeat closes the `service` incident (`service_ok`) with RESOLVED. Variant (idle): stop the service 4 times within 50 min, run the watchdog task after each stop: 3 starts, the 4th gives one CRITICAL `AAM-SVC-03` | E2E-129, E2E-126 |
| CHAOS-20 | M7 | box-release | upgrade mid-run: during a cloud transfer run the RC setup and choose "Install now" | ABANDONED `upgrade` (phase kept); after start a `reason=upgrade` retry row; held `AAM-RUN-04`; retry good -> 0 mails; the crash-loop count excludes the upgrade row (03 s18.3) | E2E-196, E2E-121 |
| CHAOS-21 | M7 | box-release (a), box (b) | rollback. (a) after LIVE-82, idle: `aam rollback`. (b) box: a test build N+1 whose migration raises `min_reader_version`, then `aam rollback` to N | (a) previous binaries restored, service starts on the additive schema, applies nothing, Q6 `user_version` stays at N+1's number; doctor PASS; the stop during rollback is ABANDONED `stop` only if a row was running (do it idle: see X-04/E-19). (b) old binary exits 5 + Event Log 1901; `aam rollback` exits 1 and points to the runbook; manual recovery from `aam.pre-<NNN>.db` per s7.4 works | E2E-198, E2E-199 |
| CHAOS-22 | M2 | box-release | kill during maintenance `VACUUM INTO` (phase-kill on job `maintenance`, phase `run`) | maintenance row ABANDONED; a partial `aam.db.bak-<date>` may exist; then CHAOS-16 (main DB corrupted): auto-restore skips the partial backup (fails `quick_check`) and uses the next older | 04 s10 C1, E2E-216 |
| CHAOS-23 | M1 | box-release | secrets corruption: stop, copy `secrets.dpapi` to evidence, overwrite it with 100 random bytes, start, run | service Running (secrets are read per job); the run FAILED `AAM-SYS-14`, 1 ACTION if mail can still be sent (it cannot: SMTP password unreadable -> notification FAILED, banner `AAM-MAIL-02`; record the observed path); restore the file; next run good | E2E-009 |
| CHAOS-24 | M1 | box-release | foreground lock: run `aam run backup --target cloud` foreground with the service stopped, start the service during it | service Running, heavy worker waits; after the foreground run ends, sweep + pick (PROPOSED G-13 of 04) | E2E-190 |
| CHAOS-25 | M3 | box-release | marker removed: OWNER renames `.AAM_TARGET_MOUNTED` on the NAS test folder | BLOCKED `AAM-DST-10` (root populated, no marker), 1 ACTION; rename back: next run PASS, `guard_passed`, RESOLVED (or adopt `write` if the owner prefers; record) | E2E-072, E2E-077 |
| CHAOS-26 | M2 | box-release + OWNER | GCS permission removed: OWNER removes the test key's role on the bucket for one run; then restores it | FAILED with a fatal class (`AAM-CLD-05`, or `AAM-CLD-03` if the key is disabled), exit 7 without max-delete text (row 10) or probe failure (`AAM-DST-12`, see 04 s29 E-22), no retry row, 1 ACTION; restored: next run good, RESOLVED | E2E-005, E2E-099 |
| CHAOS-27 | M3 | box | DNS cut for GCS: point the box's DNS at an unreachable server during a cloud transfer | transport fault (`AAM-CLD-01`) retryable, retry row; clock check UNVERIFIED offline; as CHAOS-11 | E2E-095 |

Clock rule repeated: no CHAOS step ever changes the trial-box clock (rule I-6).

---

## s6. Go/no-go checklist for release (all must be green)

| # | Item | How verified | Owner of the tick |
|---|---|---|---|
| G-1 | M0..M7 each done per 00 s7 (chunks, `go test ./...`, box integration, mutation targets killed, LIVE and CHAOS of s3/s5 PASS, Opus verdict, SPK results applied) | evidence notes `LIVE_M0..M7` (s8.1) and the session-doc verdict lines | Opus |
| G-2 | Every SPK-01..26 resolved (result recorded and applied to 03/02) or explicitly accepted by the owner with the residual risk written down | SPK table s8.4, one row per SPK | Opus + owner for accepted ones |
| G-3 | Every PROPOSED-ADD of 04 s30 and of this file (s9.1) either added to 03/01 by Opus or rejected with a reason; every errata candidate (04 s29, s9.2 here) decided in `ERRATA.md` | ERRATA s4 entries | Opus |
| G-4 | `govulncheck ./...` clean on the release commit (no reachable vulnerability) | `tools/ci.ps1` output | Opus |
| G-5 | `THIRD_PARTY_LICENSES.txt` generated by `tools/gen-licenses.ps1` from the release commit, shipped in `Bin`, only allowed licences (09 s1 item 4); SPK-22 (gofpdf fork licence) resolved | file diff + licence list | Opus |
| G-6 | Signing: setup and `aam.exe` Authenticode SHA-256 + RFC 3161 timestamp valid (LIVE-81); `rclone.exe` is NOT signed, its pinned hash is verified (X-06, R3); WDSI submission done; Defender exclusions opt-in only | `Get-AuthenticodeSignature`; WDSI receipt | owner (certificate) + Opus |
| G-7 | `rclone.exe` SHA256 equals the pinned exe hash in `third_party/rclone/v1.76.0/SHA256` and the zip hash matches the published `SHA256SUMS` (SPK-01) | C-HASH on the installed file | Opus |
| G-8 | Two-week soak passed (s4.4 all PASS, s4.5 report signed) | `SOAK_<date>_REPORT.md` | Opus + owner |
| G-9 | Restore drill proven by the owner: (a) NAS Explorer restore from the mirror and from `_versions`; (b) cloud current-version restore with `aam restore` (SHA256 match); (c) noncurrent version restore with `plan/RUNBOOK_gcs_noncurrent_restore.md` (shipped as `docs/runbooks/gcs-noncurrent-restore.md`) in the Cloud Console | SOAK-23, LIVE-37, LIVE-73 | owner |
| G-10 | Owner answers OQ-1 (retire the previous FY on a LOCKED_FILES run?) and OQ-2 (in-app point-in-time cloud restore?): ANSWERED 2026-11-28 (OQ-1 yes, OQ-2 no; `plan/OWNER_DECISIONS_2026-11-28.md` #8, #9); `ERRATA.md` s3 to be marked | OWNER_DECISIONS file | owner |
| G-11 | Owner question Q-1 (soak source) answered and recorded: ANSWERED 2026-11-28 (synthetic D8, `OWNER_DECISIONS` #10) | s4.1 | owner |
| G-12 | Runbooks present and walked once: `docs/runbooks/nas-restore.md`, `gcs-noncurrent-restore.md`, `upgrade-rollback.md` (s7) | evidence | Opus |
| G-13 | No secret, key, password, e-mail address, client data or bucket/NAS host name in the repo (public): secret scan of the release commit and of every committed golden and evidence note | scan output | Opus |
| G-14 | Upgrade and rollback proven on the box (LIVE-82, CHAOS-20, CHAOS-21a) and refused-rollback on the box (CHAOS-21b) | evidence | Opus |
| G-15 | Wizard install on a clean box proven (LIVE-80); uninstall `--keep-data` and `--purge` proven on the box | evidence | Opus |
| G-17 | Release notes written (version, rclone version, known limits: locked files without VSS, browser certificate warning, noncurrent restore via console, ACL-denied files if SPK-11 fails) | file | Opus |
| G-18 | Owner sign-off line: "release <Version> approved" with date, in the session doc | session doc | owner |

A single red item is a no-go. Moving the firm to v2 (first upload to production targets) is a separate owner decision after release and is not part of this checklist.

---

## s7. Rollback plan

### s7.1 Binary rollback (`aam rollback`, elevated; F-ROLLBACK)

When: a release or milestone build misbehaves after an upgrade (crash loop, wrong statuses, mail storm, data-risk
finding) and the previous build was good.
1. Check C-BUSY: idle preferred. If busy, wait or accept that the running row ends ABANDONED (with purpose
   `rollback` it is counted toward the crash-loop guard today: 04 s29 E-19 / G-19; so roll back while idle).
2. Run `aam rollback`. It writes `maintenance.flag` (purpose `rollback`), stops the service, restores
   `aam.exe.prev` and `rclone.exe.prev` over the current files, restores `config.toml.bak` when the upgrade changed the
   config schema, starts the service.
3. Expected: exit 0; C-VER shows the previous version; C-SVC Running; C-FLAG False; C-EVT 1001 then 1000; Q6
   `quick_check = ok`; C-DOC no FAIL; the next scheduled occurrence runs good.
4. Before M7 (no `aam rollback` yet): the manual form is LIVE-02 step "Failure at step 6" (copy `aam.exe.prev` back).

### s7.2 Config rollback

`config.toml.bak` is the previous file (one copy, 03 s8.4), written by every save and by the upgrade. To roll back
a bad config: stop the service (flag method), copy `config.toml.bak` over `config.toml`, start. A hand-made copy
must be validated first: `aam doctor` reports config problems; `aam status` exits 5 on an invalid file. Remember
that a schedule key restored by hand does not write `schedule_changed_at` (only Save does), so the floor rule of 03
s18.2 step 3 does not apply to a hand restore: the tick may fire the latest due occurrence once if no row exists
for it (by design, rclone is idempotent).

### s7.3 Schema rule (`min_reader_version`, 03 s3.8, E-10)

- Every migration file sets `min_reader_version` = the lowest migration number whose binary can still read the
  schema. Additive migrations keep it; only a non-additive migration raises it.
- An older binary starts on a newer schema when `min_reader_version` <= its newest embedded migration number, and
  applies nothing. Otherwise it refuses: exit 5, Event Log 1901.
- Release rule: within major version 2 every migration is additive (architecture s10.1). A non-additive migration
  needs Opus approval, a release note "rollback to <version> is not possible without the manual DB step", and
  CHAOS-21b re-run for that release.

### s7.4 If the DB migrated and rollback is refused

1. Stop the service (flag method). Keep everything: move `aam.db`, `-wal`, `-shm` to
   `C:\ProgramData\AAM\rollback-<stamp>\` (never delete).
2. Copy `aam.pre-<NNN>.db` (written before migration NNN was applied, 03 s3.8) to `aam.db`.
3. Put the old binaries back (`*.prev`), start. The old binary sees its own schema.
4. Effects (all safe by design, same as 04 s22 step 4): rows written since the upgrade are gone (the tick may re-run
   today's due occurrence); `adopted_marker_id` is the one from before the upgrade (a marker written after it gives
   `AAM-DST-08` -> adopt `read`); an `allow_deletes` decision made after the upgrade is lost (COPY_ONLY again);
   `fy_state` may be older (a retired FY may run once more and retire again).
5. Record the step in the session doc and tell the owner (rows lost).

### s7.5 Uninstall fallback

If the product cannot be rolled back at all: `aam uninstall --keep-data` (default) removes the service, task and
firewall rule and keeps `C:\ProgramData\AAM` (DB, logs, config) for later analysis. The backups on GCS and the NAS
stay untouched (plain mirrors, browsable; restore with Explorer or the Cloud Console).


---

## s8. Evidence formats

### s8.1 Milestone evidence note

Repo file (PROPOSED-ADD s9.1 P-04): `docs/v2-lean/evidence/LIVE_M<n>_<YYYY-MM-DD>.md`, linked from the session doc.
Raw artefacts stay on the box in `C:\aam-v2-trial\evidence\M<n>\` (rule I-17).

Header: milestone; date range; operator(s); build Version, Commit, SHA256 of `aam.exe` and `rclone.exe`.

One table row per step:

| Column | Content |
|---|---|
| Id | `LIVE-nn` or `CHAOS-nn` (+ variant) |
| Time (IST) | start - end |
| Precondition check | PASS / FAIL |
| Commands | as run (secrets never shown) |
| Expected | copied from this file |
| Observed | row ids, statuses, reasons, fault codes, mails (Q4 ids), Event Log ids, numbers |
| Verdict | PASS, FAIL, BLOCKED-BY-RULE, COVERED-BY-CI, SKIPPED-NO-URL |
| Artefacts | box paths (snapshot db, run folders, logs) |
| Notes | anything unexpected (FAIL must say what was escalated and to whom) |

### s8.2 Soak sample line (`samples-<date>.jsonl`, one JSON object per line)

`{"at":"<ts>","pid":n,"private_bytes":n,"ws_bytes":n,"handles":n,"threads":n,"heartbeat_age_s":n,"health_http":200,
"health_db":"ok","db_bytes":n,"wal_bytes":n,"logs_bytes":n,"run_logs_bytes":n,"bak_count":n,"root_free_bytes":n,
"rclone_v2_pids":[n],"running_rows":[{"id":n,"job":"..","target":"..","phase":".."}]}`

### s8.3 Soak daily file (`day-<nn>.json`) and report

`{"day":n,"date":"YYYY-MM-DD","build":{"version":"..","commit":"..","sha256":".."},
"occurrences_expected":n,"occurrences_found":n,"missing":[{"job":"..","target":"..","scheduled_for":".."}],
"missed_rows":[id],"non_good_rows":[{"id":n,"status":"..","reason":"..","fault":"..","explained_by":"A|B|C|''"}],
"mails":[{"id":n,"kind":"..","incident_key":"..","outcome":"..","explained_by":"A|B|C|report|info|''"}],
"data_age_max_s":{"cloud":n,"nas":n},"event_log":{"1000":n,"1001":n,"2000":n,"2001":n,"2002":n,"2003":n,"2100":n,"3000":n},
"sizes":{"db":n,"wal_max":n,"logs":n,"run_logs_day":n,"bak_count":n},
"mem":{"private_median":n,"handles_median":n,"threads_median":n},
"verdict":"PASS|FAIL","reasons":[".."]}`

Report `docs/v2-lean/evidence/SOAK_<start>_REPORT.md`: build, dates, config summary (no secrets, no names), the
injection log with observed results, one line per SOAK-10..25 with the measured value and PASS/FAIL, charts or
tables of memory/handles per day, the restart history (s4.5), Opus's signature line and the owner's line.

### s8.4 SPK result row (session doc and LIVE note)

| SPK | Date | Where (dev PC / box) | Method | Result (facts, exit codes, log lines) | Matches 03? | Change applied (03/02 section) by Opus |

---

## s9. Gaps, errata candidates, UNVERIFIED, owner questions

### s9.1 Catalogue gaps (PROPOSED-ADD)

| ID | Proposal | Needed by |
|---|---|---|
| P-01 | testseams-only env override `AAM_SERVICE_NAME` (default `ServiceName`), read by `internal/cli` (service-state check of `run`, `status`) and `internal/watchdog` (every SCM call); never in a release build | s2.2 trial-seams profile next to the running release service |
| P-02 | 01 s4: folder `v2/tools/livebox/` with `deploy.ps1`, `query.py`, `gen-data.ps1`, `churn.ps1`, `sample.ps1`, `phasekill.py`, `suspend.ps1`, `evidence.ps1` (harness only; never shipped; `query.py` is Python because the box has no Go toolchain and no sqlite3.exe) | s2.5, s4, s5 |
| P-03 | `aam set-secret gcs_key_json --from-file` (and the M0 part of `internal/secrets`) must be in M0, not M1 (02/22_cli CLI-028/029 are M1), because the M0 live run needs the GCS key; alternatively an M0-only documented way to create `secrets.dpapi` | LIVE-11 |
| P-04 | Evidence folder `docs/v2-lean/evidence/` with file names `LIVE_M<n>_<date>.md`, `SOAK_<start>_REPORT.md` | s8 |
| P-05 | New spike SPK-31 (R3: renumbered from SPK-27, see 03 s17): `GetDiskFreeSpaceExW` on a UNC path under an FSRM hard quota returns the quota-limited free bytes for the calling user (else `AAM-DST-11` cannot fire before the transfer on quota-limited NAS folders) | CHAOS-14, 03 s18.6 step 8 |

### s9.2 Errata candidates (doc conflicts found while writing this file)

| ID | Where | What | Which wins / proposal |
|---|---|---|---|
| X-01 | 04 E2E-013 (milestone M0) vs brief/arch s16 (mail arrives in M1) | E2E-013 expects "1 WARNING" mail, but M0 has no mail path | R3 RESOLVED: 04 E2E-013 now asserts the incident row and notify decision at M0; the mail itself is asserted from M1 |
| X-02 | 03 s15 `status`, `doctor`, `restore`, `mail-test`, `support-bundle` "needs elevation: no" vs 03 s10.1 Root ACL | already raised in 02/22_cli s15 and 04 s29 E-13; this file runs them elevated | R3 RESOLVED (ER-02): 03 s15 marks them elevated (exit 3) |
| X-03 | 03 s9 `StallLines` + s5 row 3 | the stall detector counts stats lines; a suspended or blocked rclone that writes no stats lines is never detected as a stall and runs until `deadline_at + HardKillGrace` (up to `max_hours` + 30 min of nothing) | R3 RESOLVED: a time-based trip exists: config key `rclone.no_output_minutes` (03 s8.1/s9 `NoOutputStall`, default 45, bounds 10..240); CHAOS-10 b now expects `killed = stall` at that limit |
| X-04 | 04 s29 E-19 / G-19 | rollback stop counts toward the crash-loop guard | R3 RESOLVED: G-19 accepted, a rollback stop does not count toward the crash-loop guard (03 s18.3) |
| X-05 | 03 s18.7 (implicit `retired` when `installed_at >= April 1`) vs s18.11 retired-FY watch (needs `fy_retired_at`) | for an FY retired implicitly at install no `fy_retired_at:<t>:<fy>` is written, so the watch has no boundary (H18 can never fire for that FY, or fires on every old file, depending on the implementation) | R3 RESOLVED: 03 s18.7 writes `fy_state=retired` and `fy_retired_at=installed_at` at first use; LIVE-71 verifies it |
| X-06 | arch s12 "Signing ... on `aam.exe`, `rclone.exe` and setup" vs 01 s4 `third_party/rclone/v1.76.0/SHA256` (pinned exe hash) and SPK-01 | Authenticode-signing `rclone.exe` changes its bytes, so its SHA256 no longer equals the pinned upstream hash that G-7 and C-HASH check | R3 RESOLVED: do NOT Authenticode-sign `rclone.exe`; ship the upstream bytes and verify them by the pinned SHA256 (G-7, C-HASH); the architecture "sign rclone.exe" wording is superseded (setup and `aam.exe` are signed) |
| X-07 | 02/22_cli s6.2 step 3 and 03 s15 | `aam run` returns exit 1 for "already queued", which 03 s15 does not list | R3 RESOLVED: 03 s15 lists `aam run` exit 1 "already queued" |

### s9.3 UNVERIFIED (harness facts; product facts stay under their SPK ids)

| ID | Fact | Proven by |
|---|---|---|
| UNVERIFIED-H1 | the OpenSSH session of an Administrator on the box has an elevated token | LIVE-00 |
| UNVERIFIED-H2 | the base64-over-stdin receiver handles multi-MiB files (else 8 MiB parts) | LIVE-01 |
| UNVERIFIED-H3 | Python `sqlite3` `mode=ro` on a WAL database allows `VACUUM INTO` and does not block the service writer beyond `busy_timeout` | LIVE-04 first use |
| UNVERIFIED-H4 | FSRM quota visible to `GetDiskFreeSpaceExW` over SMB (P-05 / SPK-31) | CHAOS-14 |
| UNVERIFIED-H5 | `NtSuspendProcess` through PowerShell `Add-Type` works on Server 2016 for a service process when run as Administrator | CHAOS-10 b, CHAOS-19 |
| UNVERIFIED-H6 | a 3 GiB VHDX can be created and mounted to a folder with `diskpart` on the box without a reboot | CHAOS-13 box-seams variant (else the box variant of CHAOS-13) |
| Product | SPK-03, -11, -12, -13, -14, -15, -16, -17, -18, -19, -20, -21, -22, -23, -24, -25, -26 are proven by the LIVE/CHAOS steps named in s1; SPK-01, -02, -04..-10 by LIVE-13 and the dev PC/box | s8.4 |

### s9.4 Owner questions raised by this file

| ID | Question | Default until answered |
|---|---|---|
| Q-1 | Soak source: the firm's real source folder (read-only for v2, but fy mode creates `FYyy-yy` folders + `README_FY.txt` in its parent) or synthetic D8? | D8 |
| Q-3 | Which test GCS bucket (separate test bucket preferred) and which NAS test share name; WoL allowed on the trial NAS? | separate test bucket; share `aam-v2-test`; WoL off until the owner says yes |
| Q-4 | Where does a Python interpreter for the harness scripts (`query.py`, `phasekill.py`) come from on the box, given I-20 (no new software)? Alternative: rewrite them in PowerShell or run them from the dev PC over ssh. | none: the harness steps that need them stay BLOCKED-BY-RULE |

Numbering note (2026-11-28): the ids I-1..I-3, I-12, I-15, I-19 (s2.3), G-16 (s6), SOAK-24 (s4.4) and Q-2 (s9.4) are intentionally unused (removed with the v1 coexistence wording); ids are never reused or renumbered.
