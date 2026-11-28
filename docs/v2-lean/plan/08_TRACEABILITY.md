# 08 - Traceability (must-haves, owner decisions, H-events, guards -> plan, spec, tests, milestone)

Status: rev 1, 2026-11-28. Derived from `..\DESIGN_DECISIONS.md` (s1 must-haves, s2 removals), `..\GO_ARCHITECTURE_V3.md` (s5 H table, s7 guards, s17 traceability, s18 owner decisions), `04_FLOWS.md` (s25 H-event map, s26 v1 gate parity, s27 E2E ranges), `02_MODULE_SPECS\*`, `06_MILESTONES\*`, `05_*`, `07_*`. Nothing here defines a name or rule; it only points at the file that does.

Notation: spec `NN` = `02_MODULE_SPECS\NN_*.md`. `04/sN` = section of `04_FLOWS.md`. Test prefixes: CFG STO STA FLT FY SCD RUN TCK GRD RCL CLD NAS VER NTF MAIL RPT WEB WDG DOC SET WIN CLI RST SUP LOG APP CLK PTH TSU INS (`INT-` = Windows integration), E2E (04 s27), LIVE/SOAK/CHAOS (07), SPK (03 s17). "E2E milestone" is DERIVED: 05 s5 says "the milestone of each E2E row is the milestone that completes the last module the flow needs; `06_MILESTONES/` fixes it", and the table in 05 s5 now lists them (GAP-1 RESOLVED).

Status keys: OK = has plan section, spec, test range and milestone. GAP = something missing (listed in s5). SUPERSEDED = DESIGN_DECISIONS item replaced by the Go V3 architecture, with the replacement traced. N/A = removed or dropped by decision, no build needed.

---

## 1. Human events H1-H19, guards G1-G5 (GO_ARCHITECTURE_V3 s5, s7; flow map 04/s25)

| ID | Item | Plan section | Spec file(s) | Tests (unit/component -> E2E -> live) | Milestone | Status |
|---|---|---|---|---|---|---|
| H1 | First-time setup (wizard, install, doctor) | 04/s17 F-SETUP; 04/s25 | 20 setup, 30 installer, 19 doctor, 22 cli | SET-*, INS-*, DOC-*; E2E-175..183; LIVE-20, LIVE-21 | M1 (aam install, M1-C26/C29), M2 (doctor), M7 (Inno wizard M7-C13) | OK |
| H2 | "Start now or tonight" | 04/s25 (removed) | - (first upload always starts: 04/s17 step 8) | none needed | - | N/A (removed) |
| H3 | G1 source empty, backup has files; retire folder | 04/s5 F-G1; 04/s25 | 09 guard (s13.2), 17 web (decision button), 22 cli (`decide retire_folder`), 02 store (decisions) | GRD-001..013 (G1 rows), GRD-007; E2E-060..065; LIVE-34 | M2 (M2-C01, C04), M4 (retire_folder kind, M4-C17/C18), M5 (button M5-C10) | OK |
| H4 | G3 deletions over limit; Allow cleanup (+run now) | 04/s7 F-G3; 04/s25 | 09 guard (s13.3, s13.4), 07 runner (COPY_ONLY), 17 web, 22 cli | GRD-060..080, GRD-120..126, RUN-084..105; E2E-080..093; LIVE-32, LIVE-63; CHAOS-14 | M2 (M2-C03, C04, C12, C13, C23), M5 (button M5-C10) | OK |
| H5 | Target not recognised: marker missing / different id | 04/s6 F-TARGET-GUARD; 04/s25 | 09 guard (s13.1 target guard), 12 nas, 11 cloud, 17 web, 22 cli (`decide adopt_target`) | GRD-040..046 (GRD-002); E2E-070..078; LIVE-30 | M2 (cloud, M2-C02), M3 (NAS marker), M5 (button) | OK |
| H6 | Target not recognised: new empty destination after config change | 04/s6; 04/s25 | same as H5 | GRD-040..046; E2E-070..078; LIVE-31 | M2, M3, M5 | OK |
| H7 | First-ever empty target, marker adopted automatically (R3: only when setup flagged the target `first_run`; otherwise BLOCKED `AAM-DST-09`, E2E-070b) | 04/s6 step 4 | 09 guard, 12 nas | GRD-007; E2E-070 (E2E-070 on NAS needs M3); LIVE-40 | M2 (cloud), M3 (NAS) | OK |
| H8 | Resume interrupted first upload (automatic) | GO V3 s6.1; 04/s17 S7, 04/s10 F-CRASH | 07 runner (first-upload state), 12 nas, 02 store | RUN-040..061 (sweep), NAS first-upload rows; E2E-115..124, E2E-180, E2E-182; LIVE-41 | M3 (first-upload state), M1 (sweep M1-C20) | OK |
| H9 | Failure that cannot heal itself: mail after follow-up fails, fault code + steps | 04/s2 Part I; 04/s12 N3-N5 | 14 notify, 04 faults, 15 mail, 07 runner | NTF-001..029, FLT-001..019; E2E-135..145; LIVE-24 | M1 (plain ACTION M1-C15), M2 (incidents, deferral, repeats M2-C16/C17) | OK |
| H10 | RESOLVED mail (automatic, only for mailed incidents) | 04/s12 N1 | 14 notify (resolved template) | NTF-035, NTF-036, NTF-038; E2E-135..145 | M2 (M2-C18) | OK |
| H11 | FY activation and retirement (automatic, silent) | 04/s4 Y3-Y5; 04/s15 F-MAINT 4 | 05 fy, 07 runner (maint), 08 sched | FY-201..224, FY-301..310, FY-401..409; E2E-040..059; LIVE-50, LIVE-51 | M4 | OK |
| H12 | Restore (NAS Explorer paths, cloud `aam restore`, runbook) | 04/s16 F-RESTORE | 23 restore, 17 web (Restore page), 22 cli, 11 cloud | RST-001..019, INT-RST-001/002, INT-CLD-005; E2E-170..172; LIVE-37 | M2 (GCS noncurrent runbook M2-C25), M5 (Restore page M5-C13), M6 (`aam restore` M6-C17/C18), M7 (VM test M7-C12, runbook) | OK |
| H13 | Browser certificate warning (self-signed) | 04/s18 F-START 8; 04/s17 | 17 web (tls, s13.4), 20 setup | WEB-301..313, INT-WEB-001; SPK-15; LIVE-61 (owner, manual only) | M5 (M5-C04) | OK (live-only for the browser click) |
| H14 | Gmail app password revoked (535): banner, Event Log 2100, set new password | 04/s12 N4; 04/s20 F-SETTINGS | 15 mail (retry/535), 14 notify (banner), 17 web (settings secret), 22 cli (`set-secret`) | MAIL-014..018, NTF-032..034, WEB-801..804; E2E-135..145, E2E-200..205 | M1 (mail, banner, set-secret), M5 (settings page M5-C12) | OK |
| H15 | Upgrade while a backup runs ([Wait]/[Install now]) | 04/s19 F-UPGRADE | 20 setup (upgrade), 30 installer, 07 runner (stop at upgrade, RUN-267), 26 app | SET-* (upgrade rows), INS-*, RUN-267; E2E-195..199 | M7 (M7-C04, C10, C13) | OK |
| H16 | NAS cannot shut down remotely: probe turns setting off, one WARNING after 3 nights | 04/s17 F-SETUP 6; 04/s3 N9 | 12 nas (shutdown), 20 setup (probe), 14 notify | NAS-* (shutdown rows), SET-*; E2E-021..037, E2E-175..183; LIVE-45 | M3 (shutdown), M1 (setup probes, M7-C08 for MAC) | OK |
| H17 | Clock wrong: ACTION `AAM-CLK-03`, FY actions stop | 04/s21 F-CLOCK | 27 clockcheck, 05 fy (clock gate), 14 notify | CLK-001..020, INT-CLK-001; E2E-210..214, E2E-219..220; LIVE-35 | M2 (M2-C19), M4 (calendar edge CLK-020, M4-C16) | OK |
| H18 | Retired FY folder changed: WARNING, "Back up this FY for 7 more days" (`extend_final`) | 04/s13 F-AUDIT 8; 04/s4 Y8 | 13 verify (retired watch), 05 fy, 17 web, 22 cli | VER-080, VER-100..105; FY-220; WEB-522; CLI-024; E2E-150..157; E2E-040..059 | M6 (watch M6-C02), M4 (`extend_final` kind M4-C17/C18), M5 (button) | OK |
| H19 | Previous FY final backup never succeeded by deadline: ONE CRITICAL, extend or accept-and-retire | 04/s4 Y6, Y7, Y9 | 05 fy (OnDeadline, OnExtend, OnRetire), 07 runner (maint), 02 store (decisions), 17 web, 22 cli | FY-306..310, FY-404..408, RUN-308..318, CLI-024; E2E-040..059 | M4 (M4-C04, C07, C12, C17, C18), M5 (button) | OK |
| G1 | Source has a real file | GO V3 s7.2; 04/s5; 04/s26 CL2 | 09 guard (g1.go), 09 source (walk.go) | GRD-001..013, GRD-201..209, INT-GRD-201..204; E2E-060..065 | M2 (M2-C01, C06) | OK |
| G2 | Source shrink | GO V3 s17 ("drop"); 04/s26 CL11 | - | none (dropped: covered by G1 + G3) | - | N/A (dropped) |
| G3 | Mass delete: allowance, COPY_ONLY, backstop, rename-aware, one-click allow_deletes | GO V3 s7.2; 04/s7; 04/s26 CL12 | 09 guard (g3.go, decisions.go), 07 runner, 10 rclone (dry-run plan) | GRD-060..080, GRD-120..126, GRD-150..160, RCL-006, RCL-019, RUN-070..105; E2E-080..093 | M2 (M2-C03/C04/C05/C09/C12/C13) | OK |
| G4 | Destination identity (merged with G5 into target guard) | GO V3 s17 ("merge"); 04/s6 | 09 guard (targetguard.go), 12 nas, 11 cloud | GRD-040..046; E2E-070..078 | M2 (cloud), M3 (NAS) | OK |
| G5 | Canary/marker on populated target (merged into target guard) | same | same | same | M2, M3 | OK |

### 1.1 Owner decisions OD1-OD5 (GO_ARCHITECTURE_V3 s18)

| ID | Decision | Plan section | Spec file(s) | Tests | Milestone | Status |
|---|---|---|---|---|---|---|
| OD1 | Previous FY stays active until one good run on/after April 1 00:00 IST; deadline `old_year_deadline` -> ONE CRITICAL, H19 | 04/s4 Y3, Y6, Y9 (six branches normative) | 05 fy (s13.3, s13.5), 07 runner, 08 sched | FY-301..310, FY-404..408 (six branches a-f); E2E-045..054 | M4 (M4-C03, C04, C07) | OK |
| OD2 | Dedicated service account `.\AamBackupSvc`, created by installer; backup-semantics spike mandatory | 04/s17 F-SETUP; M3 spike | 20 setup (account, rights), 21 winsys, 12 nas, 30 installer | SET-*, INT-SET-007, INT-NAS-009, SPK-11; E2E-175..183; LIVE-44 | M1 (M1-C26), M3 (spike), M7 (installer) | OK |
| OD3 | NAS login: NAS-only user if needed, else service account | 04/s3, 04/s17 | 12 nas (WNet), 20 setup (probe), 30 installer, 17 web (settings) | NAS-*, SET-*; E2E-177; LIVE-40 | M3 | OK |
| OD4 | Watchdog auto-kill: heartbeat stale > 30 min, any lock state, then WARNING | 04/s11 F-WATCHDOG rule 2 | 18 watchdog, 08 sched (heartbeat) | WDG-019 (+WDG-*); E2E-125..133; LIVE-25 | M1 (M1-C27) | OK |
| OD5 | `healthcheck_url` on by default for managed clients | 04/s2 Part J; 04/s17 | 14 notify (healthcheck), 20 setup (wizard default), 01 config, 18 watchdog | NTF-039, NTF-040, NTF-047, CFG-0xx (healthcheck key), SET-*; E2E-001..020 | M1 (M1-C10, C16) | OK |

---

## 2. DESIGN_DECISIONS.md s1 must-haves (DD-n, numbered by bullet order)

Note: DESIGN_DECISIONS describes the earlier Python/Huey design. The Go V3 architecture replaced the stack; stack-specific items are marked SUPERSEDED with their replacement and traced to that.

| DD | Must-have | Plan section | Spec file(s) | Tests | Milestone | Status |
|---|---|---|---|---|---|---|
| DD-1.1a | Python 3.14 + Nuitka single exe | 09_DEPENDENCIES; 01_REPO_LAYOUT (Go) | 28 paths_buildinfo, 26 app | PTH-*, APP-* | M0, M7 (build/sign M7-C14) | SUPERSEDED (Go single `aam.exe`) |
| DD-1.1b | 3 peer services via Servy; watchdog separate | 04/s11, 04/s18 | 18 watchdog, 21 winsys (service adapter), 26 app, 20 setup | WDG-*, WIN-*, APP-*; E2E-125..133, E2E-185..190 | M1 | SUPERSEDED (one SCM service `AamBackup` + SYSTEM watchdog task) |
| DD-1.1c | Huey orchestration, filelock, boot catch-up | 04/s9 F-CATCHUP; 04/s10 | 07 runner, 08 sched_tick, 06 schedule | RUN-*, TCK-*, SCD-*; E2E-105..113 | M1 | SUPERSEDED (own tick + queue, flock, catch-up/MISSED) |
| DD-1.1d | Fresh install, Peewee models, no legacy migration | 03 s3 (schema) | 02 store | STO-*, INT-STO-001 | M1 | SUPERSEDED (SQLite via store, fresh schema) |
| DD-1.1e | Dead-man's switch inactive provision `healthcheck_url` | OD5 | 14 notify | NTF-039/040/047 | M1 | OK (now default on, OD5) |
| DD-1.2.1 | `paths.mode = whole_drive | fy` | 04/s2, 04/s4 | 05 fy, 01 config, 07 runner | FY-201..224, CFG-013..015 | M0 (config), M3 (whole_drive both legs), M4 (fy) | OK |
| DD-1.2.2 | No plain-text SMTP password (DPAPI) | 03 s10; 04/s20 | 01 config (secrets), 21 winsys (DPAPI), 15 mail, 17 web | WIN-*, CFG secrets rows, MAIL-*, WEB-801..804 | M1 (M1-C11) | OK |
| DD-1.2.3 | Install-time account, rights, ACLs, firewall, live probes (NAS write, GCS auth, shutdown rights) | 04/s17 F-SETUP | 20 setup, 19 doctor, 21 winsys, 30 installer | SET-*, DOC-*, INS-*; E2E-175..183; LIVE-20, LIVE-36, LIVE-44, LIVE-45 | M1 (account/ACL/firewall M1-C26), M2 (doctor M2-C24), M3 (NAS probes), M7 (wizard) | OK |
| DD-1.2.4 | Initial seed: resumable, optional daytime `--bwlimit`, suppress overdue while seeding, baseline set, completion mail | GO V3 s6.1; 04/s17 S7 | 07 runner (first-upload state), 12 nas, 10 rclone (bwlimit), 18 watchdog (overdue), 14 notify | RUN-*, NAS first-upload rows; E2E-180, E2E-182; LIVE-41 | M3 (first-upload state) | GAP (partial): "daytime" bwlimit window and "suppress overdue during seed" not found in any spec by keyword; verify 18 watchdog rule 3 and 10 rclone timetable syntax (CFG bwlimit.go) cover it (GAP-4) |
| DD-1.3 | Date-derived FY passes: current, next from `overlap_activate_on`, previous until `old_year_until` with DB check | 04/s4 Y1-Y9 | 05 fy, 07 runner, 08 sched, 06 schedule | FY-101..112, FY-201..224, FY-301..310; E2E-040..059 | M4 | OK (cut-off key is now `old_year_deadline` per OD1) |
| DD-1.4.1 | G1 hard block | see G1 | 09 | GRD-001..013 | M2 | OK |
| DD-1.4.2 | G4 destination identity / not localhost | see G4 | 09, 12 | GRD-040..046 | M2/M3 | OK |
| DD-1.4.3 | G5 canary (LAN) | see G5 | 09, 12 | GRD-040..046 | M3 | OK |
| DD-1.4.4 | G3 unmeasurable fails closed `*_FAILED` | 04/s7 | 09 guard, 07 runner | GRD-150..160, RUN-070..083 | M2 | OK |
| DD-1.4.5 | G3 over limit -> copy-only, alert with count + GB, no baseline overwrite | 04/s7 | 09, 07, 14 | GRD-060..080, RUN-084..105 | M2 | OK |
| DD-1.4.6 | One-click "Allow cleanup on next run" (`allow_deletes` flag, 1-shot) | 04/s7 steps 8-10 | 09 decisions, 17 web, 22 cli | GRD-120..126, WEB-*, CLI-021..023; LIVE-63 | M2, M5 | OK |
| DD-1.4.7 | Keep pendulum + tzdata | - | - | - | - | SUPERSEDED (Go stdlib + tzdata, GO V3 s17 `time_utils` row) |
| DD-1.5.1 | Cloud: 1:1 mirror, GCS Object Versioning + lifecycle, no `_versions/` in GCS | GO V3 s7.3; 04/s2 | 11 cloud (versioning read, key role), 10 rclone | INT-CLD-003..005; LIVE-36, LIVE-37 | M2 (M2-C21, C25) | OK |
| DD-1.5.2 | LAN: 1:1 mirror + `--backup-dir _versions/<stamp>_<FY>` + 90-day purge | 04/s3 | 12 nas, 10 rclone, 02 store (retention) | NAS-*, RCL-*; E2E-021..037; LIVE-42 | M3 | OK |
| DD-1.5.3 | `--track-renames` off on GCS, never on `copy` (AF-2, AF-3) | 03 s13 argv | 10 rclone (argv) | RCL-* (argv rows) | M2 (M2-C09), M0 | OK |
| DD-1.5.4 | Cloud daily check: one `rclone check --one-way --size-only --combined`, F-08 summary, AF-12 | 04/s2 Part G | 13 verify (DecideDaily), 10 rclone | VER-001..018, 020; RUN-122..125; E2E-001..020 | M2 (M2-C14, C15) | OK |
| DD-1.5.5 | LAN nightly delta MD5 check (`copied.txt`) | 04/s3 N5 | 12 nas, 13 verify, 10 rclone | VER-*, NAS-*; E2E-021..037; LIVE-42 | M3 | OK |
| DD-1.5.6 | Weekly audit with 4 verdicts (VERIFIED, PENDING_BACKUP, AUDIT_INCOMPLETE/AUDIT_FAILED, VERIFICATION_FAILED) | 04/s13 | 13 verify (DecideAudit), 07 runner (audit enqueue) | VER-060..075, VER-106..117, INT-VER-001; E2E-150..157; LIVE-70..79 | M6 (M6-C01, C03) | OK |
| DD-1.6.1 | SMTP password machine-scope DPAPI; UI/CLI edit | 04/s20 | 21 winsys, 15 mail, 17 web, 22 cli (`set-secret`) | WIN-*, WEB-801..804; E2E-200..205 | M1, M5 | OK |
| DD-1.6.2 | GCS key encrypted (DPAPI), passed in memory via env; replace via UI/CLI with `lsjson` test | 03 s10; 04/s20 | 01 config (secrets), 11 cloud, 17 web (settings secret), 22 cli | CFG secrets rows, INT-CLD-001, WEB-801..804; E2E-200..205 | M1 (secrets), M5 (UI) | OK |
| DD-1.6.3 | Two-tier passwords with Argon2id; resettable; HMAC/SessionMiddleware; rate limiter | 04/s20; GO V3 s17 | 17 web (auth), 22 cli (`set-password`) | WEB-001..013, WEB-101..123, CLI-030; E2E-204; LIVE-62 | M5 (M5-C01..C03, C16) | OK (two tiers: admin + viewer, per LIVE-62) |
| DD-1.6.4 | Caddy `tls internal` reverse proxy | 09_DEPENDENCIES; GO V3 s5 D6 | 17 web (tls) | WEB-301..313, INT-WEB-001 | M5 (M5-C04) | SUPERSEDED (Go serves self-signed TLS itself) |
| DD-1.6.5 | Installer creates `.\AamBackupSvc` or uses existing account; rights; ACLs; firewall; probes as the service account | OD2 | 20 setup, 30 installer, 21 winsys | SET-*, INS-*, INT-SET-007 | M1, M7 | OK |
| DD-1.6.6 | Everything editable later via UI Settings or CLI (`set-smtp-password`, `set-gcs-key`, `reset-passwords`, `doctor`) | 04/s20 | 22 cli (`set-secret`, `set-password`, `doctor`), 17 web, 19 doctor | CLI-*, DOC-*, WEB-8xx | M1, M2, M5 | OK (verbs renamed) |
| DD-1.7.1 | One `alerts` module, single alert path, 4xx/5xx classifier, two recipient lists, cooldown, `notifications` table | 04/s12 F-NOTIFY | 14 notify, 15 mail, 01 config | NTF-001..052, MAIL-001..018; E2E-135..145 | M1, M2, M6 | OK |
| DD-1.7.2 | One `reports` module: HTML + PDF primary + CSV + support bundle | 04/s14 F-REPORTS | 16 report, 24 support, 14 notify (attach) | RPT-001..024, SUP-001..011; E2E-160..164 | M6 (HTML+CSV, bundle), M7 (PDF M7-C02) | OK |
| DD-1.7.3 | Watchdog ~70% smaller: heartbeat stale -> restart, `last_good_alerts.json`, overdue self-heal, disk/DPAPI/GCS-key checks | 04/s11 F-WATCHDOG | 18 watchdog, 14 notify (lastgood) | WDG-*, NTF-033; E2E-125..133 | M1 (M1-C16, C27) | OK |
| DD-1.7.4 | Lean config (~40 keys), internal knobs as code defaults | 03 s8 | 01 config | CFG-* | M0, M1..M5 (keys per milestone) | OK |
| DD-1.7.5 | Naming contract: `cloud` = "Cloud Backup", `nas` = "Office NAS Backup", `daily_check`, `weekly_audit` = "Weekly Safety Audit" in DB, code, UI, email | 03 s7.0 (naming contract); 03 s4 labels; 04 faults templates | 03_status, 04_faults, 14 notify, 17 web | STA-*, FLT-* (golden templates) | M0 (status/faults), M1+ | OK (GAP-5 RESOLVED: table in 03 s7.0) |

---

## 3. DESIGN_DECISIONS.md s2 removals -> where the replacement is traced

| Removed item | Replacement / plan trace | Spec | Milestone | Status |
|---|---|---|---|---|
| Prefect, `serve.py`, `launch.py`, global slot, Prefect log bridge, NSSM, Prefect/`sc.exe` babysitting | own scheduler/runner + flock + SCM (04/s26 C3, C4) | 07, 08, 18, 21 | M1 | OK (N/A removal) |
| yaml/ruamel, config.yaml round trip | `config.toml` (03 s8), atomic save + `.bak` | 01 | M0, M5 (save M5-C14) | OK |
| v1 manifest DB migrations | fresh schema (03 s3) | 02 | M1 | OK |
| PBKDF2 `admin_auth`, in-memory rate limit/sessions | argon2id + HMAC cookie + login throttle | 17 | M5 | OK |
| Manual HTML email builder | `html/template` templates + goldens | 14, 16 | M1, M6 | OK |
| `rollover_journal`, `config_switch`, G6, `final_copy_state`, gcloud archive, dead rollover helpers | date-derived passes, OD1 rule, bucket lifecycle (04/s26 R1-R12) | 05 | M4 | OK (N/A removal) |
| G2, approvals table, `write_probe_enabled`, redundant `cloud_verify` commands, `--track-renames` | see G2/decisions rows above | 09, 02, 13 | M2 | OK (N/A removal) |

---

## 4. v1 gate parity (04/s26 is the full table; summary of owners)

04/s26 maps every v1 gate (C1-C6, CL1-CL13, CS1-CS8, LA1-LA10, LS1-LS6, V1-V4, R1-R12, A) to a v2 flow step or "dropped: reason". All rows have a flow step or a stated drop, with spec and test ranges as in s1-s2 above. Rows labelled "(s29 E-20)" carry no changelog row by design.

---

## 5. GAP list (rows or items with no spec, no test, or no milestone)

| GAP | Item | What is missing | Where to fix |
|---|---|---|---|
| GAP-1 | All E2E ids (E2E-001..220) | RESOLVED: 05 s5 now has the table "E2E id to milestone" (per flow, rows tagged, closing milestone; F-DB-RESTORE 215..217 = M1 via M1-C25, 218 = M2); each `M0..M7.md` ends with a line referencing it | done |
| GAP-2 | LIVE ranges (R3: OWNER-CONFIRM whether H1 wizard and H9/H10 need further LIVE steps beyond LIVE-24 and LIVE-80..89; plan keeps the existing ones) | LIVE-00..05 are generic and LIVE-10..89 are per milestone, but 07 s3 has no LIVE step for H1 wizard on a clean VM beyond LIVE-20/80..89 mapping not verified here; H9/H10 rely on LIVE-24 only | OWNER-CONFIRM (R3); until answered 07 s3 M7 block LIVE-80..89 stands |
| GAP-3 | Spec `29_testsupport` | RESOLVED: chunk rows M0-C28 (testsupport base, before C19), M1-C14a, M3-C02a name spec 29 | done |
| GAP-4 | DD-1.2.4 initial seed details | "Daytime bandwidth limit" and "suppress overdue while seeding" not located in specs 10, 12, 18 by keyword | DECIDED 2026-11-28 (OWNER_DECISIONS #3, #4): the daytime limit is only the `cloud.seed_bwlimit` value passed to rclone from config (03 s8.1), no timetable UI; "suppress overdue while seeding" stays as watchdog rule 3 skipping a first-upload target (04 s11) until the dedicated bulk-upload section (backlog B-1) |
| GAP-5 | DD-1.7.5 naming contract | RESOLVED: single table in `03_DATA_AND_FORMATS.md` s7.0, cited from 17_web and 16_report | done |
| GAP-6 | H13 certificate warning | Only manual evidence (LIVE-61, SPK-15); no automated test possible, acceptable but not a unit/E2E row | accept (document in 05) |
| GAP-7 | M2 prerequisites note | RESOLVED: M2.md (and the same stale note in M0/M1) now say spec 19 exists | done |
| GAP-8 | H11 retirement is silent | RESOLVED: FY-409 (05_fy, M4-C07) and E2E-059 (04 s4, M4) assert no mail on retirement; H11 row in 04 s25 cites them | done |

No H, G, or OD row has a missing spec or milestone. Rows marked partial above (DD-1.2.4, DD-1.7.5) are the only must-haves without a located spec section.

---

## 6. Flow -> E2E range -> spec -> milestone (see 05 s5 table; GAP-1 RESOLVED)

| Flow (04) | E2E ids | Main specs | Milestone (derived) |
|---|---|---|---|
| s2 F-NIGHTLY-CLOUD | 001..020 | 07, 10, 11, 13, 09, 14 | M2 (cloud leg complete incl. verify); basics M1 |
| s3 F-NIGHTLY-NAS | 021..037 | 12, 07, 10, 13 | M3 |
| s4 F-FY | 040..059 | 05, 07, 08, 09 | M4 |
| s5 F-G1 | 060..065 | 09 | M2 |
| s6 F-TARGET-GUARD | 070..078 | 09, 11, 12 | M2 (cloud), M3 (NAS) |
| s7 F-G3 | 080..093 | 09, 07, 10 | M2 |
| s8 F-RETRY | 095..100 | 07 | M1/M2 |
| s9 F-CATCHUP | 105..113 | 07, 08, 06 | M1 |
| s10 F-CRASH | 115..124 | 07, 26 | M1 |
| s11 F-WATCHDOG | 125..133 | 18 | M1 |
| s12 F-NOTIFY | 135..145 | 14, 15 | M2 |
| s13 F-AUDIT | 150..157 | 13 | M6 |
| s14 F-REPORTS | 160..164 | 16 | M6 (PDF M7) |
| s15 F-MAINT | 165..168 | 07 (maint), 05 | M4 |
| s16 F-RESTORE | 170..172 | 23, 11 | M6 (172 cloud drill M2) |
| s17 F-SETUP | 175..183 | 20, 30, 19, 21 | M1 (CLI), M7 (wizard) |
| s18 F-START / F-STOP | 185..190 | 26 | M1 |
| s19 F-UPGRADE / F-ROLLBACK | 195..199 | 20 | M7 |
| s20 F-SETTINGS | 200..205 | 17, 01 | M5 |
| s21 F-CLOCK | 210..214, 219..220 | 27 | M2 (219, 220 = M4) |
| s22 F-DB-RESTORE | 215..218 | 02, 20 | M1 (215..217, owner M1-C25), M2 (218); GAP-1 RESOLVED |

---

## 7. Reverse index: spec file -> milestone(s) (from chunk tables in 06_MILESTONES)

| Spec | Module | Test prefix | Milestones |
|---|---|---|---|
| 01_config | config | CFG | M0, M1, M2, M3, M4, M5 |
| 02_store | store | STO | M0, M1, M2, M4, M5, M6 |
| 03_status | status | STA | M0, M1, M2, M6 |
| 04_faults | faults | FLT | M1, M2 |
| 05_fy | fy | FY | M0, M4 |
| 06_schedule | schedule | SCD | M1 |
| 07_runner | runner, maint | RUN | M0, M1, M2, M3, M4, M6, M7 |
| 08_sched_tick | sched | TCK | M1, M2, M3, M4, M6 |
| 09_guard | guard, source | GRD | M2, M4, M6, M7 (M7 as NAS/restore touch) |
| 10_rclone | rclone | RCL | M0, M2, M3, M6 |
| 11_cloud | cloud | CLD | M0, M2 |
| 12_nas | nas | NAS | M3 |
| 13_verify | verify, audit | VER | M2, M3, M6 |
| 14_notify | notify | NTF | M1, M2, M3, M4, M6, M7 |
| 15_mail | mail | MAIL | M1, M6 |
| 16_report | report | RPT | M6, M7 |
| 17_web | web, password | WEB | M5, M6 |
| 18_watchdog | watchdog | WDG | M1 |
| 19_doctor | doctor | DOC | M2 |
| 20_setup | setup | SET | M1, M3, M7 |
| 21_winsys | winsys | WIN | M0, M1, M3 |
| 22_cli | cli | CLI | M0, M1, M2, M4, M5, M6, M7 |
| 23_restore | restore | RST | M2 (runbook), M6, M7 |
| 24_support | support | SUP | M6 |
| 25_runlog_applog | runlog, applog | LOG | M0, M1 |
| 26_app | app | APP | M1, M3, M5, M7 |
| 27_clockcheck | clockcheck | CLK | M2, M4 |
| 28_paths_buildinfo | paths, buildinfo | PTH | M0, M1 |
| 29_testsupport | testsupport | TSU | M0, M1, M3 (chunk rows M0-C28, M1-C14a, M3-C02a; GAP-3 RESOLVED) |
| 30_installer | installer (Inno) | INS | M7 |

Specs with a single milestone: 06 (M1), 12 (M3), 18 (M1), 19 (M2), 24 (M6), 30 (M7), 04 (M1-M2). No spec file is without a milestone except 29 (text mention only).
