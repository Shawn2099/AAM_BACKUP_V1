# AAM Backup v2-lean - Product Requirements Document

> Draft assembled from the plan docs (`GO_ARCHITECTURE_V3.md`, `plan/`). Source files are cited per item. Items marked UNVERIFIED or NOT SPECIFIED need an owner or spec answer.

# Part A - Overview and scope

Status: draft section of the PRD. Source files are under `docs/v2-lean/` (short names in parentheses). Where sources disagree, the rule in GO_ARCHITECTURE_V3.md (header) applies: rev 3 is the authority. Facts not confirmed in the read sources are marked UNVERIFIED.

---

## 1. Purpose and problem statement

**Product.** AAM Backup v2-lean is a Go single-binary backup appliance for Windows Server 2016 and newer, used by an accounting firm. It runs nightly and mirrors one source folder (`source.path`) to two targets (GO_ARCHITECTURE_V3.md §2, §6.2; 00_README_START_HERE.md §1):

- **cloud leg**: one Google Cloud Storage bucket;
- **nas leg**: one Windows SMB share on the LAN (a NAS).

Both legs use `rclone.exe` v1.76.0, pinned and shipped in the installer (GO_ARCHITECTURE_V3.md D4). The product also has safety guards, a scheduler, email alerts through Gmail SMTP, a small HTTPS dashboard, reports and an installer (00_README_START_HERE.md §1; GO_ARCHITECTURE_V3.md D1, D10, D13).

**Why v2.** The current product is v1, a Python and Prefect 3 system run as three NSSM services (REF_V1_FEATURE_INVENTORY.md §1 and the module list; MARKET_COMPETITION_AND_RISKS.md §2 for the v1 gaps). v2 replaces it with one service (GO_ARCHITECTURE_V3.md D1). The v1 reference is in REF_V1_FEATURE_INVENTORY.md. v2 does not change v1 code or the v1 schedule (00_README_START_HERE.md §5.6).

**Problems the product must solve.** The research in UX_AND_FLOW_IMPROVEMENTS.md §1 lists seven user complaints about backup tools. The ones that shape v2 are:

1. **Silent failures.** Jobs stop and nothing alerts, so months of backups go missing unnoticed (UX §1, pain 1). v2 answers this with a scheduler that compares due times with the runs table, MISSED rows and a watchdog (GO_ARCHITECTURE_V3.md D2, §6.3, §7.6).
2. **Initial upload.** The first full backup chokes office internet for days (UX §1, pain 2). v2 handles it as a "first upload" state with a session cap and an optional rclone bandwidth limit taken from config (GO_ARCHITECTURE_V3.md §6.1; owner decision 3, 2026-11-28: no timetable UI).
3. **Untested restores.** Users panic during an incident and browse raw version folders (UX §1, pain 3). v2 has a restore path for the NAS (plain folders, shown as UNC paths) and a cloud restore command (GO_ARCHITECTURE_V3.md H12).
4. **Alert fatigue.** Routine success mails train people to ignore backup mail (UX §1, pain 4). v2 sends mail only when self-healing has failed, plus RESOLVED mails for incidents that were mailed (GO_ARCHITECTURE_V3.md H9, H10, §7.5).
5. **Cryptic errors.** Users cannot tell what broke or what to do (UX §1, pain 5). v2 uses fault codes with plain-language steps (GO_ARCHITECTURE_V3.md H9; 03_DATA_AND_FORMATS.md section 6, referenced by 00_README_START_HERE.md §4).
6. **Database corruption.** Proprietary chunk formats and fragile local state break after power loss (UX §1, pain 6). v2 keeps 1:1 readable copies on both legs (`rclone` native files) and a SQLite database with WAL and backups (GO_ARCHITECTURE_V3.md D5, §6.4).

**Context for accounting firms.** MARKET_COMPETITION_AND_RISKS.md §2 describes the target market as small businesses and CA (chartered accountant) firms. It cites Indian statutory retention periods and a daily end-of-day backup rule (Rule 46(8)) that must be met on servers in India. These are the analysis's claims and are UNVERIFIED in this section. The same section notes that financial-year (FY) folders matter: the Indian FY runs April 1 to March 31 and folders are named `FYyy-yy` (00_README_START_HERE.md §3, glossary).

**Problem statement (one sentence).** A small accounting office needs its client files backed up every night to a cloud bucket and to a LAN NAS, with FY folder handling, safety checks that stop a mistake or an attack from deleting backups, and clear alerts that tell a person only what they must decide (GO_ARCHITECTURE_V3.md §3; MARKET_COMPETITION_AND_RISKS.md §1).

---

## 2. Users and personas

The sources do not define personas by name. The dashboard roles they do define are `admin` and `viewer` (17_web.md s5.1, s6.5). The personas below use those roles and the operator duties of GO_ARCHITECTURE_V3.md §3, D7, H1, H12 and 00_README_START_HERE.md §5. The labels "office staff" and "support" are inferred, and each statement the sources do not make is marked.

### 2.1 Owner / admin (decides)

- Answers the human-required events H1-H19 (GO_ARCHITECTURE_V3.md §3). Examples: a G1 block (source looks empty), a G3 block (deletions over the limit, with the choice "Allow cleanup"), a target not recognised (H5/H6, "Use this as the backup target"), a failure that cannot heal itself (H9), a final backup of the previous FY that never succeeded (H19, "Try 7 more days" or "Accept and retire").
- Every decision needs an **admin dashboard session**. One email reply is not an approval (GO_ARCHITECTURE_V3.md §3, closing note).
- Holds the admin password, which gives an `admin` session (17_web.md s6.5). The two dashboard roles, `admin` and `viewer`, are carried in the signed session cookie (17_web.md s5.1; 03 s10.9). An admin session is fresh for `AdminFreshness` (30 min, 03 s9), and admin actions need a fresh session.
- The CLI verb `aam decide` is the admin CLI alternative to the dashboard buttons (22_cli.md s1). Every verb except `version` needs an elevated session and exits 3 otherwise (22_cli.md s3, CLI-004).
- Setup needs them to supply credentials: source folder, GCS key file and bucket, NAS address, share, user and password, Gmail address and app password, recipients, and **one** dashboard password (H1).

### 2.2 Viewer role (read-only dashboard, restores files; "office staff" is inferred)

- A viewer session (the viewer password, which is optional per OWN-1PW) reads `/status`, `/runs`, `/runs/{id}`, `/decisions`, `/reports` and `/restore`. Admin routes return 403 "This needs the admin password" (17_web.md s5.1, s6.5). The status page and the run pages are the pages that refresh (D6).
- Restores files when asked: NAS restore by copying from the UNC paths shown on the dashboard Restore page; cloud restore through the Start-menu shortcut "Restore from cloud", which asks numbered questions and never overwrites (H12).
- The sources do not define a staff role, a staff count or staff logins. The architecture uses "1-3 users" and a "3-user LAN" as design context (GO_ARCHITECTURE_V3.md D7, D14). Inferred: the viewer role is the one office staff would use.
- Logs in with the viewer password. The login checks the admin password first; a correct admin password gives an admin session instead (17_web.md s6.5, steps 3-4).

### 2.3 Operator / support (installs, runs CLI verbs, support bundle; "support" is an inferred label)

- Runs the installer `AAMBackupSetup` (Inno Setup 6.x; D13, H1). The wizard only collects answers and calls `aam.exe install --answers <file>`; all setup logic is in the binary (20_setup.md s1; FR-70). Setup ends by calling `doctor` and enqueues the first upload only for each target that passes (20_setup.md s1). Re-running install is idempotent (20_setup.md s1).
- Reads the Windows Event Log (IDs such as 1900, 1901, 2100 are named in GO_ARCHITECTURE_V3.md §6.4 and §3 H14) and the structured JSON logs `logs\aam-YYYY-MM-DD.jsonl` (D8).
- Produces `aam support-bundle`, a zip with secrets removed, "for the owner or support only" (24_support.md s1; FR-64). Its contents are the config with secrets redacted, the last 7 days of logs, the last 10 run folders, doctor output and versions (GO_ARCHITECTURE_V3.md §11). It is never attached to alert mails.
- Handles the upgrade path: "Install now" or "Wait" when a backup is running (H15). Field upgrades without RDP are a stated goal (MARKET_COMPETITION_AND_RISKS.md §3.4, §4).

---

## 3. Goals and success metrics

### 3.1 Goals

| # | Goal | Source |
|---|---|---|
| G-1 | Every night, put a readable copy of the source on both the cloud bucket and the NAS. | GO_ARCHITECTURE_V3.md §6.1, §6.2 |
| G-2 | Never let a data-safety mistake or an attack remove backups silently. Guards G1, target guard and G3 stop a pass before it changes anything. | GO_ARCHITECTURE_V3.md §3 H3-H5, §6.2 "plan" phase |
| G-3 | Tell a person only what they must decide, with one click to decide it. | GO_ARCHITECTURE_V3.md §3 (H-events), §1 "A person is asked only for the events in §3" |
| G-4 | Keep backups "current" by RPO, not by "job ran". Show data age against a 24 h target. | UX_AND_FLOW_IMPROVEMENTS.md §2.2 item 1 |
| G-5 | Make restores possible in an incident without manual browsing of version folders. | UX_AND_FLOW_IMPROVEMENTS.md §2.2 item 2; GO_ARCHITECTURE_V3.md H12 |
| G-6 | Survive reboots, crashes and service stops without a silent loss of a run. | GO_ARCHITECTURE_V3.md §6.3 (reboot, crash loop) |
| G-7 | Deliver one small, single-purpose appliance with no bloat and no per-server licence fee. | MARKET_COMPETITION_AND_RISKS.md §1, §1 "Key takeaway" |
| G-8 | Prove that the copies are intact on a schedule. Weekly audit, integrity check. | UX_AND_FLOW_IMPROVEMENTS.md §2.4; GO_ARCHITECTURE_V3.md §6.2 (`weekly_audit`) |

### 3.2 Success metrics

The sources give these measurable targets or gates. Anything not listed is MISSING and must be defined before release.

| Metric | Target or gate | Source |
|---|---|---|
| Data age (RPO) | Target 24 h shown to the user. Stale grace default 2 h is a v1 config key; v2 value UNVERIFIED. | UX §2.2 item 1; REF_V1 §3 (`dashboard.stale_grace_hours`) |
| Mail volume | No routine success mail. Mail only for an incident that self-healing could not fix, plus RESOLVED for mailed incidents. | GO_ARCHITECTURE_V3.md H9, H10; UX §1 pain 4 |
| Deletions on a G1 block | Zero. "A G1 block never leads to deletions." | GO_ARCHITECTURE_V3.md H3 |
| First-upload behaviour | Session cap 10 h (`FirstUploadSessionHours`); first good run sends INFO "Initial backup complete". | GO_ARCHITECTURE_V3.md §6.1 |
| Restore route | A cloud restore uses current objects; an older version uses the Google Cloud Console runbook (proven at M2). | GO_ARCHITECTURE_V3.md H12 |
| Release gate | Go/no-go checklist green, including a **2-week soak**. Live-box tests LIVE-nn, SOAK-nn, CHAOS-nn. | 00_README_START_HERE.md §7; §4 ID table |
| Build gate | `go test ./...`, Windows integration tests, mutation kills per milestone. | 00_README_START_HERE.md §7 |
| Audit | Weekly full checksum-level check against source (MD5). | UX §2.4 (page 1, "Integrity Proof"); GO_ARCHITECTURE_V3.md `weekly_audit` |

Metrics that exist only as examples in the UX document, such as "7 / 7 nights succeeded (100%)" and "312 files (4.8 GB)", are illustrations, not targets (UX §2.3, §2.4).

---

## 4. Non-goals and accepted risks

### 4.1 Non-goals

- **Bare-metal OS recovery (BMR) and OS imaging.** The product is positioned as data and business continuity backup, not OS imaging (MARKET §1 "Key takeaway"; §2 item 7).
- **Block-level deduplication and chunked formats.** The product keeps 1:1 readable mirrors on both legs, by design (GO_ARCHITECTURE_V3.md §1 D4 and the pain-point table, UX §1 pain 6; MARKET §1).
- **Volume Shadow Copy (VSS) and open-file handling in v2 core.** Locked files are reported as LOCKED_FILES and excluded from verify; they are not captured (GO_ARCHITECTURE_V3.md §6.2 "verify", §6.5 row 5; MARKET §3.5). VSS is a P2 item (MARKET §4).
- **Client-side encryption (`rclone crypt`).** Listed as P2 (MARKET §2 item 3, §4). Not in the v2 core scope in GO_ARCHITECTURE_V3.md §20.1 (not read for this section; UNVERIFIED).
- **GCS Object Lock (Bucket Lock).** Listed as P2 (MARKET §4). Incompatible with object versioning as the sources state it (MARKET §2 item 2).
- **Microsoft 365 SMTP and Graph or XOAUTH2 mail.** Mail goes through Gmail SMTP with an app password (GO_ARCHITECTURE_V3.md D10, owner decision 2026-11-27). MARKET §5.1 described Microsoft 365 SMTP deprecation; that item is superseded for v2.
- **Email-reply approvals.** Rejected, because it would need IMAP and a forwarded mail could approve (GO_ARCHITECTURE_V3.md §3).
- **No v1 migration, no backward compatibility.** Fresh install always: no import of v1 data, no v1 watchdog interplay, no side-by-side run with v1 (owner decisions 11 and 12, 2026-11-28).
- **Multi-server or MSP central console.** No central webhook or RMM integration exists in the sources (MARKET §2 item 4 names it as a gap, but no v2 design covers it).
- **Restore of noncurrent cloud versions inside the app.** Point-in-time restore inside the app would need a second Google library and is rejected (OQ-2 answered no, 2026-11-28; GO_ARCHITECTURE_V3.md H12).

### 4.2 Accepted risks and known gaps

| Risk | Stated position | Source |
|---|---|---|
| Ransomware or an attacker with NAS/SMB access encrypts the live NAS mirror. | Known gap in v1 and v2 design. Mitigated by G3 (deletion cap) and copy-only mode. Immutable NAS snapshots are recommended but not required. | MARKET §2 item 2, §3.2; GO_ARCHITECTURE_V3.md §6.2 (G3) |
| Object versioning can be disabled by a compromised cloud key. | Known gap. Bucket Lock is P2. | MARKET §2 item 2 |
| The GCS `objectAdmin` service-account role can delete noncurrent versions and cannot read bucket settings. | Accepted risk (owner decision 5, 2026-11-28); the role is not changed; doctor reports INFO. | plan/OWNER_DECISIONS_2026-11-28.md #5; SPK-14 |
| Accepted-risk register from v1 (for example ransomware, GCS lifecycle version count). | UNVERIFIED for v2: the v1 CLAUDE.md lists them; v2 sources do not restate them. | 00_README_START_HERE.md §5.6 not explicit |
| GCS `ARCHIVE` storage class early-delete cost (365-day minimum). | Restrict ARCHIVE to closed FYs. v2 position UNVERIFIED (not in the sources read). | MARKET §2 item 6 |
| SmartScreen and Defender flags on `aam.exe` and `rclone.exe`. | Mitigation: Authenticode signing, WDSI submission, EDR allowlist. Owner decision on signing not recorded. | MARKET §3.1 |
| Windows Server 2016 SMB, WoL, NAS shutdown failures. | Readiness gate, 445 poll, WoL retries. NAS OS that cannot be shut down remotely turns `shutdown_after_backup` off (H16). | GO_ARCHITECTURE_V3.md H16; MARKET §3.3 |
| NAS shutdown and WoL tests on a development PC could power it off. | Not run on the development PC; real NAS tests only on a VM share or with the owner present. | 00_README_START_HERE.md §5.6 |

---

## 5. Product scope

### 5.1 In scope (v2 must-haves and rules, as the architecture states them)

**Backup and transfer**

- Two legs, `cloud` (GCS) and `nas` (SMB) (GO_ARCHITECTURE_V3.md §2, §5).
- Jobs: `backup` (per target), `weekly_audit` (per target), `weekly_report`, `monthly_report`, `maintenance` (GO_ARCHITECTURE_V3.md §6.1).
- Source modes `fy` (one pass per active FY folder) and `whole_drive` (00_README_START_HERE.md glossary).
- Pass order: current FY first, then previous, then next (GO_ARCHITECTURE_V3.md §7.1).
- Transfer: `rclone sync` (mirror, deletes capped) or `rclone copy` (copy-only) (00_README_START_HERE.md glossary; §6.2 "transfer").
- Transport retry for network, SMB, TLS and DNS faults, once (§6.2).
- First-upload state with a 10 h session cap (`FirstUploadSessionHours`) and a `cloud.seed_bwlimit` value passed to rclone from config, with no timetable UI (GO_ARCHITECTURE_V3.md §6.1; owner decision 3, 2026-11-28). Suppressing the overdue alert while seeding is not built now: the existing watchdog rule 3 behaviour stays, and a dedicated bulk-upload section is backlog B-1 (owner decision 4).
- Daily check: one `rclone check` per target (cloud `--one-way --size-only --combined`; NAS MD5 on the copied files) (GO_ARCHITECTURE_V3.md §7.4; plan/08 DD-1.5.4, DD-1.5.5).
- Weekly audit with four verdicts, one-way on held deletes (plan/08 DD-1.5.6; GO_ARCHITECTURE_V3.md §16 M6).
- Versioning: cloud = native GCS Object Versioning with lifecycle (`ARCHIVE` only at 365 days or more; no `--backup-dir`); NAS = `_versions/<stamp>_<FY>` with a 90-day purge (GO_ARCHITECTURE_V3.md §20.1 item 6, §7.3).

**Safety**

- G1: source looks empty while backup has files (H3). G3: deletions over the limit give copy-only until a one-click "Allow cleanup" (H4). Target guard (G4/G5 identity; marker `.AAM_TARGET_MOUNTED`; one-click "Use this as the backup target", H5/H6) (GO_ARCHITECTURE_V3.md §7.2).
- Clock check before FY actions (H17, `clockcheck` spec 27).
- Fail closed: a measurement that cannot be taken is FAILED, never a pass (GO_ARCHITECTURE_V3.md §7.2).
- Secrets: no plain-text SMTP password; all secrets DPAPI-protected in `secrets.dpapi`; the GCS key is held in memory or env only, for rclone (GO_ARCHITECTURE_V3.md §20.1 item 2; D10, D11).
- Crash-loop guard: one retry after a crash, then ACTION `AAM-RUN-05` (§6.3).

**Schedule and recovery**

- One 60 s tick, no relative timers, catch-up and MISSED rows (D2, §6.3).
- Plain-English schedules such as `daily 01:00`, `weekly sun 06:00`, `monthly 1 08:30`. No cron strings shown to users (D3, UX §2.1 item 3).
- Reboot and crash recovery: RUNNING rows become ABANDONED (§6.3).

**FY handling**

- FY activation on April 1 and automatic retirement of the previous FY on its first good run started on or after April 1 00:00 IST, with no mail (H11; OD1).
- Previous-FY final backup: if no good run by `old_year_deadline` (default 04-30), one CRITICAL mail, no automatic retries, and the FY is held, not retired; the dashboard offers "Try 7 more days" or "Accept and retire" (H19; OD1).
- Retired FY folder that changes produces one WARNING and an optional "Back up this FY for 7 more days" (H18).

**Alerts, reports, dashboard**

- One mail path through Gmail SMTP (D10). Alerts only after self-heal fails (H9); RESOLVED for mailed incidents (H10).
- Two recipient lists (`alerts` and `reports`, each falling back to the other if empty), a cooldown, and `last_good_alerts.json` for the watchdog's fallback mail (GO_ARCHITECTURE_V3.md §7.5; §20.1 item 8).
- Weekly and monthly reports, PDF through `maroto/v2` at milestone M7 (D10; GO_ARCHITECTURE_V3.md §16 M7).
- Dashboard on `net/http`, `html/template`, one CSS file, no JavaScript, HTTPS on port 8443 by default with a self-signed certificate (D6, §2, H13).
- Sessions as stateless HMAC cookies; Argon2id password hashing; login delay of 1 s after a failure (D7, D14).

**Operations**

- Install by Inno Setup 6.x calling `aam install` (D13).
- Install-time service account `.\AamBackupSvc` (OD2), created by the installer with its rights, ACLs, firewall and live probes (source read, NAS write and marker, GCS auth, shutdown right), all run before the first scheduled backup (GO_ARCHITECTURE_V3.md §20.1 item 3; §18 OD2).
- Dead-man's switch: `healthcheck_url` on by default for managed clients (OD5, recommended default): GET `<url>/start` at job start, and `<url>` or `<url>/fail` at the end of each backup job (GO_ARCHITECTURE_V3.md §7.5).
- One Windows service `AamBackup` (Automatic Delayed Start, SCM recovery restarts at 1, 5 and 15 min) and one watchdog scheduled task `\AAM\Watchdog` every 10 min (D1).
- Restore: NAS by plain copy; cloud by `aam restore` (H12).
- Config in `config.toml` with about 27 operator keys (GO_ARCHITECTURE_V3.md §8 header, §20.1 item 10; D9 says about 25); every other tunable is a named constant (§8.1).
- Logs as `log/slog` JSON, 90-day purge (D8).

### 5.2 Deferred (named in the sources, not in v2 core)

| Item | Status | Source |
|---|---|---|
| VSS wrapper for locked files (Tally, SQL, QuickBooks, PST) | P2, post-launch | MARKET §3.5, §4 |
| GCS Object Retention Lock | P2 | MARKET §4 |
| Client-side encryption (`rclone crypt`) | P2 | MARKET §2 item 3, §4 |
| In-app point-in-time cloud restore | Not in v2: OQ-2 answered no; Cloud Console runbook (no `cloud.google.com/go/storage` dependency) | GO_ARCHITECTURE_V3.md §18.1 OQ-2; H12 |
| Pre-backup database exports (sqlcmd, Tally export) | Listed as a mitigation option | MARKET §3.5 item 1 |
| Automated restore drill (sample-file restore check) | Recommended in MARKET §2 item 7; not in the architecture as read | UNVERIFIED |
| Signed installer and WDSI pre-submission | Listed as mitigation for AV blocks | MARKET §3.1 |

### 5.3 Dropped features (explicit in the sources)

These v1 or proposed features are removed in v2 by a stated decision:

| Dropped | Replacement or reason | Source |
|---|---|---|
| "Start now or tonight" choice at setup | Removed. The first upload always starts at once. | GO_ARCHITECTURE_V3.md H2 |
| Resume button for a first upload | None. A crash re-runs the session. | GO_ARCHITECTURE_V3.md §6.1 |
| Separate seed job | The first upload is a normal `backup` with a session cap. | GO_ARCHITECTURE_V3.md §6.1 |
| Cron strings shown to users | Plain-English schedules (D3). | UX §2.1 item 3; GO_ARCHITECTURE_V3.md D3 |
| Email-reply approval | Dashboard session only. | GO_ARCHITECTURE_V3.md §3 |
| Scheduler library (gocron) | Own tick loop. | GO_ARCHITECTURE_V3.md D2 |
| Task Scheduler per backup job | One watchdog task only. | GO_ARCHITECTURE_V3.md D2 |
| Caddy reverse proxy and its port planning (8443/9443) | Go serves TLS itself. | GO_ARCHITECTURE_V3.md D6; MARKET §5.2 superseded |
| HTMX, Tailwind, SSE, JavaScript pages | Plain HTML, meta-refresh on two pages. | GO_ARCHITECTURE_V3.md D6 |
| HSTS header | Not sent, so the browser keeps the certificate "Continue" option. | GO_ARCHITECTURE_V3.md D6 |
| Two or three services (v1 Python process isolation) and Prefect 3 orchestration | One service plus one scheduled task. | GO_ARCHITECTURE_V3.md D1, D2; REF_V1_FEATURE_INVENTORY.md §1 (`flow`, `serve`, `launch`) |
| sqlc, golang-migrate, goose or an ORM | Hand-written queries on a concrete `store.DB`. | GO_ARCHITECTURE_V3.md D5 |
| `fpdf2` PDF library (LGPL concern in MARKET §5.4) | `maroto/v2` (MIT), per D10. | GO_ARCHITECTURE_V3.md D10; MARKET §5.4 superseded |
| Microsoft 365 SMTP | Gmail SMTP. | GO_ARCHITECTURE_V3.md D10; MARKET §5.1 superseded |
| Robocopy for the NAS leg | rclone for both legs (D4 notes v1 had already moved the LAN leg to rclone). | GO_ARCHITECTURE_V3.md D4 |
| `lumberjack` log rotation, `scs` sessions, `gcs` SDK for restore | Replaced by `slog`, HMAC cookie, rclone. | GO_ARCHITECTURE_V3.md D7, D8, H12 |
| Storage capacity runway, pause backups (pause button), quiet hours and morning digest | Not in the must-have list; `maintenance.flag` covers planned maintenance by the installer only. | GO_ARCHITECTURE_V3.md §20.2 (row "Quiet hours, pause button, storage runway (E-36)") |
| G2 source-shrink guard | Redundant with G1 and G3; false alarms on intentional clean-ups. | GO_ARCHITECTURE_V3.md §20.2; §7.2 |
| G6 approval, rollover journal, config switch, gcloud archive transition | FY is date-derived and the config holds parent folders; the bucket lifecycle archives old objects. The `approvals` table and typed phrase become `decisions` with one click. | GO_ARCHITECTURE_V3.md §20.2 |
| Cloud and LAN write probes; CL3 first-byte readability probe; CL4 free space on the source drive; CL10 source re-check | rclone errors are classified instead; only "root listable" is kept; the runtime disk (`AAM-SYS-05`) and NAS free space are checked. | GO_ARCHITECTURE_V3.md §20.2 |
| CS7 bucket listing and `file_entries` manifest | One `rclone check` is the proof. | GO_ARCHITECTURE_V3.md §20.2; §10.1 |
| R12 manual-only legs | Every target has a schedule (defaults in §8). | GO_ARCHITECTURE_V3.md §20.2 |
| Per-IP login limiter, login-lockout mail, own CA, GPO | Global 1 s login delay, one self-signed certificate, click-through. | GO_ARCHITECTURE_V3.md §20.2; D14 |
| `--partial-suffix` sweep, `--error-on-no-transfer` | Rclone leftovers are extras removed by the next sync; exit 9 never occurs. | GO_ARCHITECTURE_V3.md §20.2; §7.3 |
| Old DB migrations, `gcloud` scripts, Python/`.venv` | Fresh install; no `gcloud` on the server. | GO_ARCHITECTURE_V3.md §20.2 |

Note on completeness: GO_ARCHITECTURE_V3.md §20.2 and plan/08_TRACEABILITY.md sections 2-3 were checked against this table. The per-gate v1 table (plan/04_FLOWS.md s26) was not read for this section.

### 5.4 Owner decisions and open questions (status)

| ID | Question | Status | Source |
|---|---|---|---|
| OD1 | Previous FY: retirement and a final run that never succeeds | Decided 2026-11-27: stays active until one good run started on or after April 1 00:00 IST, then retires with no mail. If `old_year_deadline` (04-30) passes, one CRITICAL mail and the FY is held (H19). | GO_ARCHITECTURE_V3.md §18 OD1 |
| OD2 | Service identity | Decided: dedicated local account `.\AamBackupSvc`, created by the installer; not LocalSystem. The M3 backup-semantics spike is mandatory. | §18 OD2; §12 |
| OD3 | NAS login | Decided: a NAS-only user if the NAS cannot accept the service account, otherwise the service account. The wizard asks for the NAS credential and probes with it. | §18 OD3 |
| OD4 | Watchdog auto-kill | Recommended default, recorded in the DECIDED table: heartbeat older than 30 min, any lock state, then kill and WARNING. | §18 OD4; §7.6 |
| OD5 | `healthcheck_url` | Recommended default, recorded in the DECIDED table: on for managed clients (healthchecks.io free tier, owner as recipient). | §18 OD5; §7.5 |
| OQ-1 (E-01) | Retire the previous FY on a LOCKED_FILES run? | Yes, per OD1; the locked paths are listed in the weekly report. | §18.1 |
| OQ-2 (E-02) | In-app point-in-time cloud restore? | No. Cloud Console runbook; no new dependency. | §18.1; H12 |

---

## 6. Market and competitive position (short)

Source: MARKET_COMPETITION_AND_RISKS.md §1-§2 unless noted.

**Competitors.** MSP360 (CloudBerry), Comet Backup, Uranium Backup, Restic/Backrest, Kopia and Duplicacy, SyncBackPro and GoodSync, Veeam Agent (Windows), and Acronis Cyber Protect. Their common complaints in the analysis: per-server or per-device licence fees, slow bare-metal restores, complex or costly retention, heavy security bundles, and chunked formats that are hard to recover.

**Where v2-lean is positioned to win (per MARKET §1 "Key takeaway").**

- No per-server or per-workload licence fee.
- 1:1 readable copies on both legs, not chunked or proprietary formats.
- Indian FY-aware handling.
- Guards G1, G3 and the copy-only fallback against deletion.
- Executive PDF reports.

**Where competitors lead.** VSS and open-file handling, cloud immutability (Object Lock), client-side encryption, and bare-metal recovery. v2 does not match these in the initial scope; MARKET §1 recommends stating that AAM is data and business-continuity backup, not OS imaging.

---

## 7. Key product principles

1. **Reliability over speed.** Stated as a rule in the build plan: no guesses; if an action could cause a wrong result or data loss, the code fails closed (FAILED or BLOCKED), records why, and asks a person only for the H-events (00_README_START_HERE.md §5.6). Partial and failed outcomes must not show as success (the v1 status vocabulary, REF_V1_FEATURE_INVENTORY.md §2, marks only the success statuses as success).
2. **Fail closed.** A measurement that cannot be taken is a failure, not a pass (GO_ARCHITECTURE_V3.md §5 `Measurement`: "nil = could not measure -> fail closed"). A G1 block never leads to deletions (H3). The clock check gates FY actions (H17). Unknown config keys are refused (D9, `DisallowUnknownFields`).
3. **Human in the loop, only where a person must decide.** A person is asked only for the H-events (GO_ARCHITECTURE_V3.md §3). Every decision needs an admin dashboard session, not an email reply (§3). Ignoring a G3 mail is safe: copy-only continues (H4).
4. **Automatic recovery first.** Retries, WoL, catch-up, re-runs after a crash, continuing the first upload, NAS shutdown, FY folder creation and retirement, RESOLVED mails and retention all run unattended (GO_ARCHITECTURE_V3.md §3, first paragraph).
5. **No secrets in plain text.** Secrets (the Gmail app password, the GCS key, the session key) are stored with Windows DPAPI in `secrets.dpapi`; passwords are Argon2id hashes; secrets are loaded once at service start (GO_ARCHITECTURE_V3.md D7, D10, D14, §6.4). The repository is public: no secrets, keys, passwords or client data in commits, logs, goldens or fixtures (00_README_START_HERE.md §5.6).
6. **One source of truth per concept.** One mail path (`send`), one secrets API, one status catalogue, one tool wrapper for rclone (GO_ARCHITECTURE_V3.md D10, §4 "Cross-spec API rule"; 00_README_START_HERE.md §2 "Catalogue rule").
7. **Readable copies, no proprietary format.** Mirrors are plain files on both legs, so a restore does not need the product (GO_ARCHITECTURE_V3.md H12; UX §1 pain 6).
8. **Every tunable is a config key or a named constant, never a literal** (00_README_START_HERE.md §5.6; GO_ARCHITECTURE_V3.md D9).

---

## Open items for the PRD owner

- The restore drill (sample-file restore check) and pre-backup database exports are still UNVERIFIED in section 5.2; neither appears in GO_ARCHITECTURE_V3.md §20.1 or §20.2.

# Part B - Functional requirements

Source paths are relative to `docs/v2-lean/plan/`. "03" is `03_DATA_AND_FORMATS.md`, "04" is `04_FLOWS.md`, and "02/NN_x.md" is `02_MODULE_SPECS/NN_x.md`.

## B.1 Scheduling and jobs

- FR-01: The system shall evaluate every enabled (job, target) pair once per `TickInterval` and turn due occurrences into QUEUED run rows, without relying on elapsed time between ticks. (source: 02/08_sched_tick.md s1, s6.2, s6.3)
- FR-02: The system shall recognise exactly five job names (`backup`, `weekly_audit`, `weekly_report`, `monthly_report`, `maintenance`) and the target names `cloud` and `nas`, with non-target jobs using an empty target. (source: 03 s1)
- FR-03: The system shall accept schedules only in the plain-English grammar of 03 s8.2 (no cron) and compute all due times in IST (`Asia/Kolkata`, embedded tzdata). (source: 02/06_schedule.md s1; 03 s1; 03 s8.2)
- FR-04: The system shall identify an occurrence by (job, target, scheduled_for), and every pass row of one occurrence shall share `scheduled_for` and `deadline_at`. (source: 03 s18.1)
- FR-05: The system shall write one MISSED row with reason `gap` and the count of skipped occurrences when occurrences passed without a row, and shall mark waiting scheduled rows of the same (job, target) as MISSED `superseded` when a newer occurrence arrives. (source: 03 s18.2 steps 5-6; 02/08_sched_tick.md s1)
- FR-06: The system shall not enqueue any occurrence during the `StartupGrace` period measured on the monotonic uptime, or while a fresh `maintenance.flag` exists. (source: 02/08_sched_tick.md s6.3 steps 2-3)
- FR-07: The system shall run at most one heavy job (`backup`, `weekly_audit`) at a time, FIFO by `runs.id`, and run report and maintenance jobs on a separate light worker. (source: 02/07_runner.md s1)
- FR-08: The system shall enforce a per-occurrence budget (`deadline_at` = `scheduled_for` + the target's `max_hours`) and end a pass that reaches the head of the queue with less than 60 seconds left as MISSED `budget` without running any phase. (source: 03 s18.4)

## B.2 Cloud backup leg

- FR-09: The system shall back up the cloud target by running `rclone sync` of the source folder to one Google Cloud Storage bucket (with optional prefix) through rclone's named remote `aam_gcs`, configured only through environment variables. (source: 02/11_cloud.md s1, s6.2; 03 s4.5)
- FR-10: The system shall load the GCS service-account key from `secrets.dpapi` before a cloud pass and shall fail with `AAM-CLD-04` when the key is missing or invalid, with no network call during preparation. (source: 02/11_cloud.md s1, s6.3)
- FR-11: The system shall pass `--gcs-no-check-bucket` on cloud transfers, because the service key holds object-level rights on the bucket only. (source: 02/11_cloud.md s1)
- FR-12: The system shall never read or change bucket settings (versioning, soft-delete, lifecycle), and shall show those settings to the owner as a manual Cloud Console check. (source: 02/11_cloud.md s1; 02/19_doctor.md s6.2)
- FR-13: The system shall not restore noncurrent GCS object versions through rclone, and shall direct the owner to the Cloud Console runbook for them. (source: 02/11_cloud.md s1; 02/23_restore.md s1)
- FR-14: The system shall keep the cloud leg's transfers case-sensitive (no `--ignore-case-sync` on cloud commands). (source: 02/11_cloud.md s1)

## B.3 NAS backup leg (Wake-on-LAN, shutdown)

- FR-15: The system shall connect to the NAS as one Windows SMB share (`nas.path` as a UNC path) and mirror each financial-year folder into it, with a destination that is never this machine. (source: 02/12_nas.md s1; 03 s8.1)
- FR-16: The system shall, when the NAS port 445 is closed and `nas.wol.enabled` is true, send a Wake-on-LAN magic packet, poll port 445 until `WakeTimeout`, and then connect with `nas.username` (or the service identity when it is empty). (source: 02/12_nas.md s1, s6.3; 03 s8.1)
- FR-17: The system shall power the NAS off after a backup only when `nas.shutdown_after_backup` is true and this run was the one that woke it, and shall verify that port 445 is closed after the shutdown command. (source: 03 s8.1; 02/12_nas.md s1, s6.9)
- FR-18: The system shall detect a NAS that cannot be shut down by the tool (setup probe) and set `nas.shutdown_after_backup` to false, and shall mail the owner once after `ShutdownFailNightsBeforeMail` failed nights, then show the state only on the dashboard. (source: 02/12_nas.md s1)
- FR-19: The system shall purge NAS `_versions` children older than `nas.versions_retention_days`, confined to the versions folder. (source: 02/12_nas.md s1, s6.8)
- FR-20: The system shall fail a NAS pass before transfer when the free space is below the bytes to copy plus `MinFreeNASBytes`. (source: 03 s18.6 step 8)

## B.4 Financial-year handling (overlap, previous-FY retirement)

- FR-21: The system shall use the Indian financial year (April 1 00:00 IST to March 31 23:59:59 IST), named `FYyy-yy` (for example FY26-27), for folder names and for pass selection. (source: 03 s1; 02/05_fy.md s1)
- FR-22: The system shall back up the current FY (pass order 0) on every run, the previous FY (order 1) only while it is in state `active`, and the next FY (order 2) from `fy.overlap_activate_on` until 31 March of the current FY. (source: 03 s18.7)
- FR-23: The system shall keep each previous FY in state `active`, `held` or `retired`, and shall mark it `retired` on every good backup run of that FY that starts on or after `fy_active_since`, without sending mail. (source: 03 s18.7; 02/05_fy.md s5)
- FR-24: The system shall, on a trusted clock only, move an active previous FY to `held` and raise critical `AAM-FY-01` once when today is past `final_deadline` with no qualifying good run. (source: 03 s18.7; 02/05_fy.md s6.7)
- FR-25: The system shall never auto-retire a previous-FY folder that is missing, empty, or blocked by the source guard, and shall leave the decision to the owner (`extend_final` or `retire_folder`). (source: 03 s18.7; 02/05_fy.md s1)
- FR-26: The system shall create the current and next FY source folders with a `README_FY.txt` when the parent source folder exists, and shall never create previous-FY folders. (source: 03 s18.6 step 1; 02/05_fy.md s1)
- FR-27: The system shall, after a previous FY is retired, watch its source folder for newer files and raise a one-time warning `AAM-FY-02`. (source: 03 s18.11; 02/13_verify.md s1)

## B.5 Safety guards (source missing, mass delete, target identity, clock)

- FR-28: The system shall fail closed when a guard measurement cannot be made (probe, marker read, size, dry run, check), and shall not run a transfer after an unmeasured guard. (source: 02/09_guard.md s1; 03 s18.5)
- FR-29: The system shall block a backup (status BLOCKED, reason `g1`) when the source has no real regular file but the destination already has files (`AAM-SRC-03`), and shall fail (`AAM-SRC-01`) when the source folder is missing. (source: 03 s18.5 step 5; 02/09_guard.md s6.1)
- FR-30: The system shall count planned real deletes with a dry run and allow them only up to the `guards.max_delete_files` or `guards.max_delete_percent` allowance of the destination count (with `guards.min_delete_floor_files` as the floor); when more would be deleted, it shall run as COPY_ONLY (no deletes) and raise an incident. (source: 03 s18.6 steps 2-7; 03 s8.1; 02/09_guard.md s1)
- FR-31: The system shall allow a held delete set only through an owner decision (`allow_deletes`) that has a cap, an expiry, and a remaining-cap count that is consumed by each run that uses it. (source: 03 s18.6 steps 7, 9; 02/17_web.md s1 table H4)
- FR-32: The system shall identify each backup target with a marker file `.AAM_TARGET_MOUNTED` holding a UUID, and shall block (`AAM-DST-07` to `AAM-DST-10`) when the destination resolves to this machine, when the marker is missing from a populated folder, or when the marker id differs from the adopted id. (source: 03 s18.5 step 3; 03 s10.2; 02/09_guard.md s1)
- FR-33: The system shall auto-adopt an empty target only when setup marked it as a first run; in every other case of a missing marker it shall block (`AAM-DST-09`) until the owner approves `adopt_target` on the dashboard or with the CLI. (source: 03 s18.5 step 3; 02/09_guard.md s1)
- FR-34: The system shall check the server clock against the Google `Date` header in both directions with a skew limit, and shall try a second HTTPS `Date` source and then fall back to the run history when Google cannot be reached, reporting `OK`, `SKEWED` or `UNVERIFIED` (with a plausibility flag for `UNVERIFIED`, owner decision 2). (source: 02/27_clockcheck.md s1)
- FR-35: The system shall perform no clock-dependent financial-year deadline action unless the clock check returns `OK`, or returns `UNVERIFIED` and the plausibility check against the FY calculation and run history passes (owner decision 2, 2026-11-28; an implausible clock fails closed), and shall refuse financial-year decisions on the dashboard while the clock is wrong. (source: 03 s18.7; 02/17_web.md s1 table H17)

## B.6 Retry and failure handling

- FR-36: The system shall classify every rclone transfer result with the first-match table of 03 s5 (exit code, stats, final-attempt errors, transport class), and shall map each to one status with a reason and fault code. (source: 03 s5; 02/10_rclone.md s1)
- FR-37: The system shall treat a locked-file exit (exit 1 with only locked-file lines) as LOCKED_FILES, a category that counts as good for backup and does not count as a failure. (source: 03 s5 row 6; 03 s4.1)
- FR-38: The system shall write a QUEUED retry row for a retryable transport fault, starting no earlier than `RetryAfter`, and shall never retry a fatal class (`AAM-CLD-03`, `-05`, `-06`, `-07`, `AAM-NAS-03`). (source: 03 s5 rows 11, 11a; 02/07_runner.md s1)
- FR-39: The system shall, after a crash or service stop, mark every RUNNING row ABANDONED (reason `crash`, `stop` or `upgrade`), queue one retry when the deadline is still ahead, and raise critical `AAM-RUN-05` when `CrashLoopAbandons` crashes have happened for the same occurrence. (source: 03 s18.3; 03 s4.3)
- FR-40: The system shall defer the mail for a failure that has a follow-up row for `RetryAfter` plus `FollowupGrace`, and shall send it at once for BLOCKED, COPY_ONLY, CHECK_FAILED, critical faults and non-retryable FAILED. (source: 03 s18.10)
- FR-41: The system shall show each failure with a stable fault code and the plain-English text, "what happened", "is my data at risk", and one or two "what to do" steps, from one catalogue. (source: 02/04_faults.md s1; 03 s6)

## B.7 Verification and weekly audit

- FR-42: The system shall run the daily check after a transfer that ends SUCCESS, LOCKED_FILES or COPY_ONLY, and shall skip it for PARTIAL, BLOCKED and FAILED runs, recording the skip in `detail.verify.skipped`. (source: 03 s18.9)
- FR-43: The system shall mark a daily check CHECK_FAILED (`differences` or `could_not_check`) when the destination differs from the source, excusing only files changed during the run (source time at or after the sync start) and files listed as locked. (source: 03 s18.9; 02/13_verify.md s1)
- FR-44: The system shall skip the NAS daily check with reason `nothing_copied` when nothing was copied, and shall report CHECK_FAILED `could_not_check` when the copied list is empty but transfers were made. (source: 03 s18.9)
- FR-45: The system shall run a weekly audit per target (one job per enabled target, on `jobs.weekly_audit`), comparing source and destination in two ways only when the last backup really applied deletes, and shall report `VERIFIED`, `PENDING_BACKUP`, `AUDIT_INCOMPLETE` or `AUDIT_FAILED`. (source: 03 s18.11; 02/13_verify.md s1)
- FR-46: The system shall raise an action incident `AAM-LCK-01` for a locked file that has not been copied for the last `LockedEscalationRuns` runs (or has never been copied since the baseline), and shall close it when a later good run copies the file or the file leaves the source. (source: 03 s18.12; 03 s7.3)

## B.8 Notifications and email

- FR-47: The system shall send every alert through one path that decides whether a mail goes out now, later or never, records each outcome in the `notifications` table, and keeps an incident row per (class, target, fy, code). (source: 02/14_notify.md s1; 03 s7.2)
- FR-48: The system shall send ACTION, WARNING and RESOLVED mails to `notifications.alerts`, and REPORT and INFO mails to `notifications.reports`, falling back to the other list when one is empty, with the subject prefixes of 03 s7.1. (source: 03 s7.1)
- FR-49: The system shall send a RESOLVED mail only for an incident that was mailed before, referencing the incident's root message, and shall close each incident class by the rule of 03 s7.3. (source: 03 s7.1, s7.3; 02/14_notify.md s1)
- FR-50: The system shall send mail only through one SMTP function that requires STARTTLS, uses a fixed Message-ID across retries, retries 4xx and network errors, and treats 5xx and 535 as permanent. (source: 02/15_mail.md s1)
- FR-51: The system shall show a mail-failure banner on the dashboard after a permanent SMTP failure. (source: 02/14_notify.md s1; 03 s3.7)
- FR-52: The system shall send a weekly report (previous Monday to Sunday) and a monthly report (previous calendar month) built from the database, as an HTML mail body with a CSV attachment, and shall still produce a report for an empty period, marked with the line `AAM-RPT-01`. (source: 02/16_report.md s1)
- FR-53: The system shall use the display names of 03 s7.0 (for example "Cloud Backup", "Office NAS Backup", "Weekly Safety Audit") in every mail, dashboard, report and CLI surface. (source: 03 s7.0)
- FR-54: The system shall ping the optional `notifications.healthcheck_url` at the start and end of each backup occurrence, with `/fail` when the occurrence is not good, and shall log but not fail on ping errors. (source: 03 s18.13; 02/14_notify.md s1)

## B.9 Web dashboard

- FR-55: The system shall serve the dashboard over HTTPS on `dashboard.listen` (default `0.0.0.0:8443`) with one self-signed certificate created on first start and regenerated only when it is missing, unreadable or expired. (source: 02/17_web.md s1 table F23)
- FR-56: The system shall show an "Am I protected?" answer on the status page and list every open decision with buttons named by what the user wants (for example "Allow cleanup", "Use this as the backup target", "Retire this folder"). (source: 02/17_web.md s1 table, s6.7)
- FR-57: The system shall let an admin start a backup, weekly audit, report or maintenance job with "Run now" (POST `/trigger/{job}`), and shall refuse a manual run when the same job for the same target is already queued or running. (source: 03 s15 `run`; 02/17_web.md s1 table H9)
- FR-58: The system shall show the restore instructions with UNC paths and the "Restore from cloud" shortcut text on a restore page. (source: 02/17_web.md s1 table H12)
- FR-59: The system shall protect dashboard access with a login, an admin password (and an optional viewer password), both hashed with Argon2id, a signed session cookie, and a global login delay. (source: 02/17_web.md s1 table D7, D14, OWN-1PW; 02/17_web.md s6.1)
- FR-60: The system shall refuse risky settings (for example `source.path`, `cloud.bucket`, `nas.path`, `guards.*`) while a heavy job runs, and shall show a restart button for `dashboard.listen` changes. (source: 03 s8.1; 02/01_config.md s1)

## B.10 CLI verbs

- FR-61: The system shall provide the verbs `install`, `uninstall`, `watchdog`, `run`, `doctor`, `status`, `restore`, `rollback`, `set-secret`, `set-password`, `decide`, `support-bundle`, `mail-test` and `version`, with the flags and exit codes of 03 s15. (source: 03 s15; 02/22_cli.md s1)
- FR-62: The system shall queue a `run <job>` request when the service is running, and shall run it in the foreground under `backup.lock` when the service is stopped, returning exit code 4 when the lock is busy. (source: 03 s15; 02/22_cli.md s1)
- FR-63: The system shall return exit code 3 for every verb except `version` when the caller is not elevated, exit code 5 for an invalid config, and exit code 6 for a database newer than the binary. (source: 03 s15)
- FR-64: The system shall write the support bundle `aam-support-YYYYMMDD-HHmmss.zip` with secrets removed, for the owner or support only, and shall never attach it to alert mails. (source: 02/24_support.md s1)
- FR-65: The system shall read hidden secrets (`set-secret`, `set-password`) from the console without echo, and shall take `gcs_key_json` from a file path through `--from-file`. (source: 03 s15; 02/22_cli.md s1)

## B.11 Restore

- FR-66: The system shall restore through the `aam restore` verb by copying a backup into a new empty folder (default `RestoreRoot\<stamp>`), with numbered prompts for target, financial year, folder and point in time, and shall never overwrite existing files. (source: 02/23_restore.md s1)
- FR-67: The system shall restore only the current version of each cloud object through rclone, and shall state that older versions need the Cloud Console runbook (`docs/runbooks/gcs-noncurrent-restore.md`). (source: 02/23_restore.md s1; 02/11_cloud.md s1)
- FR-68: The system shall provide a Start-menu shortcut "Restore from cloud" that runs the restore verb. (source: 02/23_restore.md s1)
- FR-69: The system shall support NAS restore by Windows Explorer copy and by the dashboard Restore page, with the restore verb as a further option. (source: 02/23_restore.md s1; 02/17_web.md s1)

## B.12 Setup, installer and upgrade

- FR-70: The system shall install through one Inno Setup wizard that only collects answers, copies files to `C:\Program Files\AAM`, writes an answers file and calls `aam.exe install --answers <file>`, while all setup logic lives in the Go binary. (source: 02/30_installer.md s1; 02/20_setup.md s1)
- FR-71: The system shall make `install` idempotent: a re-run exits 0, keeps `installed_at` and the existing secrets, and changes only what is not already right. (source: 02/20_setup.md s1)
- FR-72: The system shall run `doctor` at the end of setup and enqueue the first upload only for each target that passes the doctor checks. (source: 02/20_setup.md s1; 02/19_doctor.md s1)
- FR-73: The system shall upgrade in place with `install --upgrade`, stop running work as ABANDONED `upgrade`, and provide `rollback` to the previous binary, with no automatic rollback. (source: 02/20_setup.md s1, s6.7, s6.11; 03 s18.3)
- FR-74: The system shall uninstall with `uninstall`, which removes the service, the Scheduled Task and the firewall rule, and keeps data by default. (source: 02/20_setup.md s1; 03 s15)
- FR-75: The system shall create or update the service account and its rights, and shall use a given `DOMAIN\user` account without creating domain accounts. (source: 02/20_setup.md s1; 02/21_winsys.md s6.12)

## B.13 Watchdog and doctor

- FR-76: The system shall run a watchdog every `WatchdogEvery` (10 minutes) and at boot plus `WatchdogBootDelay`, as SYSTEM, and the watchdog shall never start a backup, never run rclone and never open a web port. (source: 02/18_watchdog.md s1)
- FR-77: The system shall have the watchdog restart a stopped automatic service (limited to `ServiceStartsPerHour` per hour), terminate a service process whose heartbeat is older than `HeartbeatStaleKill`, and raise `AAM-SYS-03` when an enabled target's newest good run is older than its period plus `max_hours` plus `OverdueGrace`. (source: 02/18_watchdog.md s1 table)
- FR-78: The system shall send a critical mail through `last_good_alerts.json` when the config or database is unusable, rate-limited per code, and shall exit with code 0 on every watchdog run. (source: 02/18_watchdog.md s1; 03 s15)
- FR-79: The system shall provide `doctor` (quick and full modes) that runs a fixed list of checks, each returning PASS, WARN, FAIL or SKIPPED, changes nothing except the probe object `.aam-install-probe`, and exits 1 only when a check fails. (source: 02/19_doctor.md s1)

## B.14 Configuration and secrets

- FR-80: The system shall read operator settings from one `config.toml` with strict decoding that rejects unknown keys and names the key and line of each error, and shall exit with code 5 on an invalid config. (source: 02/01_config.md s1; 03 s8; 03 s15)
- FR-81: The system shall refuse a config file that contains a secret (`password`, `smtp_password`, `nas_password`, `gcs_key`, `gcs_key_json`, `session_key`), and shall tell the owner to use `aam set-secret`. (source: 03 s8)
- FR-82: The system shall keep every secret (Gmail app password, GCS key JSON, NAS password, session key) in `secrets.dpapi`, protected by machine-scope DPAPI, and shall fail closed with `AAM-SYS-14` when the file cannot be read. (source: 02/01_config.md s1; 02/21_winsys.md s1; 03 s10.5)
- FR-83: The system shall save config changes atomically (temporary file, fsync, `.bak` copy and a `config_changes` row) and shall record `schedule_changed_at` for each changed schedule so the tick floor moves forward. (source: 02/01_config.md s1; 03 s18.2)
- FR-84: The system shall validate every config value against the bounds in 03 s8.1 and shall show schedule overlaps and a missing source folder as warnings, not refusals. (source: 03 s8.1 validation warnings; 02/06_schedule.md s1)

# Part C - Non-functional requirements, delivery, risks

Scope of this part: non-functional requirements, technical constraints, delivery plan, acceptance and release, risks, open owner decisions, glossary. Every statement is taken from the plan files named in parentheses. Where the files do not say something, the text says NOT SPECIFIED. Status of the plan: rev 1, 2026-11-28 (`plan/06_MILESTONES/*.md`).

Source key: M0..M7 = `plan/06_MILESTONES/M0.md` .. `M7.md`; 05 = `plan/05_TEST_STRATEGY_AND_MATRIX.md`; 07 = `plan/07_ACCEPTANCE_AND_RELEASE.md`; 08 = `plan/08_TRACEABILITY.md`; 09 = `plan/09_DEPENDENCIES.md`; ER = `plan/ERRATA_RESOLUTIONS.md`; ERR = `plan/ERRATA.md`; PRN = `PRODUCTION_REVIEW_NOTES.md`.

---

## 8. Non-functional requirements

### 8.1 Reliability

- A backup run is recorded exactly once: one `runs` row per run, written in a terminal transition, plus a run folder and a JSON app log (M0 goal; M0 section 1).
- A non-success terminal status must never look like success. The DB "last success" logic, reports and dashboard all classify through one status module (07 s1 M0 criteria; 05 s6 MUT-07, MUT-08).
- Every external tool runs through one wrapper that kills the whole process tree on timeout; a killed process leaves no orphan rclone (M0 exit item 2; 03 via M0-C20 "Job Object, stdout file, wall limit").
- Only one backup runs at a time; the lock is an OS-released file lock (`gofrs/flock`) and the OS releases it when a process dies (SPK-21; 09 section 3 row 3; M1 section 4).
- Crash survival: on startup, orphaned runs are swept to a recorded status, a crash-loop guard stops restart storms, and missed schedule slots are caught up or recorded as MISSED (M1 goal and exit item 2; 05 s6 MUT-17, MUT-18, MUT-25).
- Config saves are safe: the `config_changes` row is written first, then an atomic rename; a failed rename appends a `rename_failed` row (ER-06).
- The state DB is checked at open (`quick_check`), migrated by an embedded `user_version` migration, and a reader-version refusal is a distinct exit (M0-C08, M0-C09; ER-03).
- Watchdog: a scheduled-task watchdog plus the `healthcheck_url` ping cover the case where the service stops (M1 goal, exit item 2).
- Transport drops on the NAS leg are retried once; an interrupted first upload resumes automatically (M3 section 5 item 2; 08 H8).

### 8.2 Data safety (highest priority; "data safety wins, no new features", ER preamble)

- Fail closed. No automatic proceed on a risky action; the system records a BLOCKED status, raises an ACTION mail, and waits for an approval (CLAUDE project rule as quoted in the brief; 08 H3-H7).
- Guards before every cloud or NAS pass: G1 (source must contain real files), target guard (destination marker must match; an empty destination is adopted only when setup flagged it `first_run`), G3 (cap on mass deletions) (M2 goal; 08 H3-H7; 05 s6 MUT-01..MUT-05).
- Mass deletion: G3 moves the leg into COPY_ONLY (no deletes) until a human runs `aam decide allow_deletes` (M2 exit item 2).
- `--max-delete` formula: `allowance + moves` on cloud, `allowance` on NAS; with a decision `remaining_cap + moves` (cloud) and `remaining_cap` (NAS). Status: decided 2026-11-28 (go as planned; experiments T-ER01 on the test server before production).
- `extend_final` and `retire_folder` decisions are accepted only for the previous FY; otherwise they are refused with no row written (ER-13).
- Audit verdicts are one-way on `deletes_held` (ER-12; M6 section 1).
- Restore never overwrites: restores go to a new folder (M6 exit item 2; 05 s6 MUT-20).
- Retention: open incidents and open decisions are never purged; closed ones are purged after `RetentionDays` (ER-10).
- Clock: FY deadline actions run only when the clock check is OK, or UNVERIFIED with the plausibility check passed and no forward suspicion; SKEWED, and UNVERIFIED that fails the check, give no deadline action (EC-CLK-1 decided 2026-11-28, ER-11; see section 13).
- Recovery copies: upgrade backs up the DB first and rollback restores the previous binary and DB copy (07 s7; M7 section 3, chunks M7-C04/C05).
- Accepted and out of scope: locked files are not captured without VSS (deferred, owner-accepted; 09 section 6); ransomware against the LAN mirror is not addressed by v2 (NOT SPECIFIED in the files read; see section 12).

### 8.3 Security

- Secrets (SMTP app password, GCS service key) are stored in a DPAPI-protected file, set through `aam set-secret` and the dashboard Settings page; the config file holds no secrets (M1-C11; M5-C12; MUT-15 "a secret in config is rejected", 05 s6).
- Machine-scope DPAPI lets any local user decrypt the protected files. The review asked for strict NTFS ACLs on the config and the key file (SYSTEM, Administrators and the service account only) and for a DPAPI-protected session secret (PRN 3.1). The plan's ACL rules are in setup chunks (M1-C26 `acl.go`, 08 H1); the exact v2 ACL list is NOT SPECIFIED in the files read beyond the root ACL, which is Administrators and SYSTEM (ER-02).
- Least privilege: the service runs as `.\AamBackupSvc` (M1 goal; M3 section 2). The service must enable `SeBackupPrivilege` before spawning rclone; this is UNPROVEN (SPK-11, M3 section 4).
- Every CLI verb except `version` requires elevation; not elevated = exit 3 (ER-02).
- Dashboard: HTTPS on port 8443 with a self-signed certificate; argon2id password hashing (`x/crypto`); HMAC session cookie with roles and admin freshness; login throttling; CSRF protection through `http.CrossOriginProtection` (M5 goal; 09 section 3 row 7; 09 section 2; 05 s6 MUT-16). Browser certificate warnings are a manual check only (08 H13, SPK-15).
- Mail: Gmail SMTP over STARTTLS 587 with an app password; M365 is deferred (M7 section 6; 09 section 6). Revoked app password (SMTP 535) raises a banner and Event Log entry 2100 (08 H14).
- Repository is public: no secret, key, password, e-mail address, client data or bucket/NAS host name may appear in the repo, golden files or evidence notes (07 s6 G-13).
- Service account key role: an `objectAdmin` key cannot read bucket settings; doctor reports this as INFO (M2 section 4, SPK-14). `--gcs-no-check-bucket` is used for marker writes (ER-05, SPK-12).
- Signing: setup and `aam.exe` are Authenticode-signed with SHA-256 and an RFC 3161 timestamp; `rclone.exe` is NOT signed and is verified by its pinned SHA256 (09 section 5; ERR X-06; 07 s6 G-6, G-7).

### 8.4 Performance and time budgets

- Total duration is specified per occurrence. `cloud.max_hours` (default 6), `nas.max_hours` (default 4) and `jobs.audit_max_hours` (default 8) are each bounded 1..23 (03 s8.1; GO_ARCHITECTURE_V3.md §8). `deadline_at` = `scheduled_for` + `max_hours`; each pass gets `--max-duration` = the time left at its start; a pass that reaches the head of the queue with 60 s or less left ends MISSED `budget` without running (03 s18.4). First-upload sessions are capped at `FirstUploadSessionHours` = 10 h (03 s9).
- NOT SPECIFIED: throughput and file-count targets do not appear in the files read.
- Stall and hang limits that exist: `rclone.no_output_minutes` (default 45, bounds 10..240) trips a stall when rclone writes nothing (ERR X-03; 05 s6 MUT-23); a hard wall limit `max_hours` plus `HardKillGrace` (ER-12, M0 section 3 C20); the step check limit is `max(remaining, 10 min)`, capped at `deadline_at + HardKillGrace` (ER-12). Constants (03 s9): `HardKillGrace` = 30 min, probe and marker steps 5 min, size and dry-run steps 60 min.
- Seeding (first upload) can be rate-limited with `cloud.seed_bwlimit` (M3-C22; CFG-214, RUN-207..209). The default value is `08:00,2M 20:00,off` (03 s8.1; GO_ARCHITECTURE_V3.md §6.1) and is passed to rclone as is; no timetable UI is built (owner decision 3, section 13). Overdue suppression while seeding is backlog B-1 (owner decision 4).
- Soak target: the release needs a 14-day soak on the trial box with no unexplained failure (07 s4, s6 G-8; M7 section 5).

### 8.5 Observability

- Per-run folder `run_logs/<day>/...` and a JSON app log per run (M0 goal; 25 runlog/applog spec; M1-C17 for retention and log rows).
- Windows Event Log entries for incidents and terminal failures (M2-C18 `eventlog.go`; ER-03 exit codes 1901/1902; 08 H14 Event 2100).
- `healthcheck_url` pinged on each terminal run (M1-C16, M1 exit item 2).
- Dashboard hero, status strip and run detail; a health endpoint (M5 goal; M5-C13).

### 8.6 Supportability

- `aam doctor` checks local, cloud, mail and service (M2-C24, spec 19 DOC-*).
- `aam support-bundle` (zip) must contain no secrets (M6 exit item 2; spec 24 SUP-001..011).
- `aam restore` restores to a new folder (M6-C17/C18; spec 23 RST-*).
- Runbooks: NAS restore, GCS noncurrent-version restore (Cloud Console procedure), upgrade and rollback; each walked once before release (M2-C25; 07 s6 G-12).

### 8.7 Compatibility

- Target OS: Windows Server 2016 (Build 14393) and later. A go1.27.4 binary ran on the trial box (GO spike 9, cited in 09 section 2). Go 1.21+ supports Server 2016 (09 section 2, cited from GO_SPIKE_RESULTS, not read here).
- Go toolchain: `go 1.25` minimum in `go.mod` because `http.CrossOriginProtection` and `os.Root` need 1.25 (09 section 2).
- Server 2016 extended support ends 12 January 2027 (PRN 3.2). This date is a lifecycle risk for the appliance (see section 12).
- Build flags: `CGO_ENABLED=0`, `GOOS=windows`, `GOARCH=amd64`, `-trimpath`; `time/tzdata` embedded (09 section 2).
- Scheduled time zone: IST (M0-C01 `tz.go`; MUT-09).

### 8.8 Paths, MAX_PATH and UNC

- Source and destination paths are built from one Root; the path layer is tested on Windows and checked for forbidden imports (M0-C02, M0-C03 `PTH-005`; 28 spec).
- Long paths: the D1 test set includes one path longer than 260 characters, plus Indian-script names, `#` and `&` (07 s2.6 D1). GO_ARCHITECTURE_V3.md §9 (row "Very long paths") gives the mechanism: rclone handles long local and UNC paths itself, the Go walks for G1 and folder creation must use extended-length `\\?\` paths, and an unreadable path surfaces as an rclone error, never a silent skip. Whether long-path support is enabled or required on the server is NOT SPECIFIED in the files read.
- UNC: NAS paths are UNC over SMB. Free space on a UNC path under an FSRM quota is unproven (SPK-31, UNVERIFIED-H4); `--files-from-raw` with UNC is SPK-17; case-only renames on SMB are SPK-03 (M3 section 4).
- Whole-drive mode always excludes `$RECYCLE.BIN/**`, `System Volume Information/**`, `pagefile.sys`, `hiberfil.sys`, `swapfile.sys` and `DumpStack.log.tmp` (03 s9 `WholeDriveExcludes`; GO_ARCHITECTURE_V3.md §7.1). `_versions` is not in that list: the NAS versions folder is a sibling of the mirror folder (03 s8.1 `nas.path`).

---

## 9. Technical constraints and dependencies

Locked from `plan/09_DEPENDENCIES.md`. Exact pins; no `latest`, no ranges, no `replace` except the vendored gofpdf fork if SPK-22 requires it (09 section 1 item 1). A new dependency needs owner approval (09 header).

| Item | Pin | Purpose | Notes |
|---|---|---|---|
| Go toolchain | `go 1.25` min; toolchain chosen at M0-C01 | build | `CGO_ENABLED=0` |
| `modernc.org/sqlite` | v1.63.0 (BSD-3) | state DB | pure Go; `modernc.org/libc`, `mathutil`, `memory` must match the versions sqlite v1.63.0 requires, never bumped alone |
| `github.com/pelletier/go-toml/v2` | v2.4.3 (MIT) | strict config decode and encode | `DisallowUnknownFields` |
| `github.com/gofrs/flock` | v0.13.2 (BSD-3) | `backup.lock` | SPK-21 |
| `github.com/wneessen/go-mail` | v0.8.2 (MIT) | Gmail SMTP | STARTTLS 587 |
| `github.com/johnfercher/maroto/v2` | v2.4.4 (MIT), from M7 | PDF reports | gofpdf fork vendored; licence UNVERIFIED (SPK-22) |
| `golang.org/x/sys` | v0.50.0 (BSD-3) | Windows SCM, DPAPI, Job Objects, WNet, SendARP, disk free | |
| `golang.org/x/crypto` | newest tag at M0, pinned exactly | argon2id | |
| Standard library | - | HTTP, templates, TLS, HMAC, slog, os/exec, os.Root, archive/zip, encoding/csv | 09 section 4, one owner package each |

Rules that bind the build:

- Each library is imported by exactly one wrapper package; a second importer is a review failure (09 header). Wrappers: `internal/store/db.go`, `internal/config/load.go`, `internal/core/runner/lock.go`, `internal/mail/send.go`, `internal/report/pdf.go`, `internal/winsys/*_windows.go`, `internal/password/argon2id.go` (09 section 3).
- Upgrades are their own chunk and must pass `go test ./...`, the wrapper's integration suite and `govulncheck ./...` (09 section 1 item 2).
- `govulncheck` runs in `tools/ci.ps1` on every milestone close and before every release; a reachable vulnerability blocks the release (09 section 1 item 3).
- Licences: MIT, BSD-2/3, Apache-2.0, ISC, Zlib, public domain and the Inno Setup licence are allowed; anything else needs the owner. `THIRD_PARTY_LICENSES.txt` is generated by `tools/gen-licenses.ps1` and shipped (09 section 1 item 4; 07 G-5).
- Transitive dependencies are reviewed at each bump using a `go mod graph` diff in the commit body (09 section 1 item 5).
- External tools: `rclone.exe` v1.76.0, zip SHA256 `8B4FD2737ADE4E70C057EF4A49DEB7CFFE94B0FB9D7587C189D149823F21A1DC`; the pinned hash is checked at install (09 section 5). Changing rclone needs a new `RcloneVersion` constant, a re-check of every flag, re-recorded goldens and a re-run of the rclone spikes (09 section 1 item 6). No self-update.
- Built-in Windows tools used: `shutdown.exe` (NAS shutdown), `icacls.exe`, `netsh.exe advfirewall`, `schtasks.exe`; signing uses `signtool.exe` with `/fd sha256 /td sha256` (09 section 5).
- Rejected, not to be added: 09 section 6 lists the candidates (for example `gocron`, `sqlc`, `chi`, `scs`, Microsoft Graph, `cloud.google.com/go/storage`).
- Test-only: no external dependencies; test fakes are in-house (09 section 7). Test rig needs: SMB share, a second subnet machine for Wake-on-LAN (INT-NAS-006), a Windows Server 2016 VM for `-tags integration` (M3 section 2).

---

## 10. Delivery plan

Build order is strictly sequential; each milestone must close before the next starts (M0-M7 section 2). Every chunk is a test-writer commit (`-T`) followed by a code-writer commit (`-C`) by a different agent (05 s2).

| Milestone | Goal (from the milestone file) | Exit gate (from the milestone file, section 5) |
|---|---|---|
| M0 - Foundation: manual CLI cloud backup | `aam run backup --target cloud` mirrors whole_drive to a GCS test prefix with rclone 1.76.0, writes one `runs` row, a run folder and a JSON log, classifies with the verified classifier. Manual only. | `go build`, `go vet`, `go test ./...` green on Windows and Linux; `-tags integration` green on the box; trial-box run SUCCESS; locked file gives the ERRATA E-11 classification; no orphan rclone after a kill; classifier mutants killed; every M0 spike (SPK-01, 02, 04-10, 23-25, 27, 32) has a recorded result. |
| M1 - Unattended nightly cloud backup | One service `aam.exe` as `.\AamBackupSvc` runs the cloud backup nightly; survives crash and reboot; sends plain ACTION mails through Gmail; watched by a scheduled-task watchdog and `healthcheck_url`. | `aam install` creates service, task and account; 3 consecutive unattended nights SUCCESS; a server-off-at-schedule run is caught up or MISSED; killing the service gives ABANDONED then a recovery row; stopping the service raises a watchdog mail; healthcheck pinged; SPK-16 and SPK-21 recorded. |
| M2 - Safe cloud leg | The cloud leg refuses to do harm: G1, target guard, G3 with COPY_ONLY and `aam decide`, daily check, incidents, Event Log, clock check, `aam doctor`; GCS noncurrent restore proven and documented. | Empty source gives G1 BLOCKED; wrong marker gives target-guard BLOCKED; mass delete gives COPY_ONLY and `aam decide allow_deletes` unblocks; skewed clock detected; incident mailed once, repeated per schedule, RESOLVED on heal; SPK-12, 13, 14, 19 recorded; runbook written. |
| M3 - NAS leg, both legs, whole_drive | SMB target end to end: Wake-on-LAN, WNet connect, free-space plan, `_versions/<stamp>_<FY>` with purge, delta MD5 check, shutdown only when we woke the NAS, transport retry, first-upload state. | M3 tests and INT-NAS-001..009 green on the VM; trial NAS night SUCCESS; a NAS that was asleep is woken and shut down again only if we woke it; a transport drop is retried once; a first-upload run does not mail PARTIAL; OD2 settled by SPK-11 before M4. |
| M4 - FY mode, v1 parity on the owner's FY layout | Per-FY passes in order (live FY first), shared occurrence budget, April 1 rollover, previous-FY final run with deadline and H19 decisions, calendar tests. | FY-* tests and the F-FY end-to-end flow green; mutants on ExpectedPasses, OnDeadline and previous-FY Effective killed; on a test copy of the owner's FY folders, previous FY gets its final run after April 1 and then retires; deadline raises H19; `extend_final` and `retire_folder` take effect. |
| M5 - Dashboard (human events on the web) | HTTPS dashboard on port 8443: login, hero and strip, run detail, decision buttons (H3-H14, H19), Run now, Settings, Restore page (read-only guidance), health endpoint. | All M5 WEB tests green; route x role x freshness table complete; auth, freshness and decision-validity mutants killed; on the trial box: login, a G3 block resolved by button (decision recorded with actor), Run now, a setting change (config_changes row), certificate exception holds per SPK-15. |
| M6 - Audit, reports, restore, support bundle (feature-complete minus PDF) | Weekly integrity audit with 4 verdicts and retired-FY watch; weekly and monthly HTML and CSV reports; 7-night locked-files ACTION; `aam restore`; `aam support-bundle`. | Audit verdicts seen on the trial box for a seeded mismatch, a clean run and a held-deletes case; weekly and monthly report mails with CSV; a locked file for 7 nights raises ACTION; `aam restore` restores to a new folder without overwrite; support bundle contains no secrets; Opus review and evidence note. |
| M7 - Client release: PDF, installer, signing, upgrade/rollback, soak | PDF reports (maroto), Inno Setup wizard, Authenticode signing, `aam install --upgrade` and `aam rollback`, then a 2-week soak on the trial box. | All tests green; INS-* on a clean VM; signed binaries verify; upgrade then rollback leaves data intact; LIVE-nn and CHAOS-nn pass; 14-day SOAK-nn with no unexplained failure; all 17 go/no-go items in 07 s6 (G-1..G-15, G-17, G-18; G-16 dropped) green, including owner sign-off line. |

Notes on the delivery plan:

- Each milestone closes with `go test ./...`, VM integration, mutation checks, an Opus diff review and an evidence note (M0-M7 section 5; 07 s8.1). E2E rows close per milestone per 05 s5.
- Moving the firm onto v2 (a fresh install, no migration from v1) is a separate owner decision after release (07 s6).

---

## 11. Acceptance and release criteria

### 11.1 Test strategy

Five layers (05 s1):

| Layer | Name | Where it runs | What it covers |
|---|---|---|---|
| L-A | unit, property, fuzz, golden | `go test ./...` on Windows and Linux | pure logic: status, faults, FY, schedule, guard, verify, rclone parsers |
| L-B | component | `go test ./...` | one package with real collaborators (real SQLite in temp dir, real SMTP test server, fakerclone, fake clock, fake NAS directory) |
| L-C | integration | `-tags integration` on the Windows Server 2016 VM or the trial box | real Windows APIs, real rclone, real SMB share, DPAPI, SCM, ACLs, real GCS under the test prefix |
| L-D | E2E-nnn | `-tags testseams` | whole flows through the app with fakes; 4 rows need the VM or box (E2E-037, 124, 172, 183) |
| L-E | LIVE-nn, SOAK-nn, CHAOS-nn | trial box, defined in 07 | release evidence; not part of `go test` |

Rules of the test strategy (05 s2, s4, s7):

- Test writer and code writer are different agents; tests are frozen once they fail on the old code. No test may be skipped, weakened or deleted; IDs are never reused.
- Fakes: `fakerclone` replays scripted argv and output and fails on argv mismatch; golden logs are captured from real rclone on the box or VM.
- No real NAS shutdown or Wake-on-LAN on the development PC (loopback would power it off). Real GCS only on the trial box under the test prefix.
- Determinism: no wall-clock sleeps for logic; fake clock; fixed seeds for property and fuzz tests.
- Test IDs are indexed per module in 05 s5 (ID ranges and row counts per spec). Per 05 s5 and 08, a prefix with no rows yet in its spec cannot be claimed as covered.

### 11.2 Mutation checks

26 mutation targets (MUT-01..MUT-26) cover G1, G3, the target guard, verdict order, COPY_ONLY, classifier, status taxonomy, terminal status, schedule due math, FY boundary, previous-FY state, verify decision, incident deferral, config bounds, secret rejection, web auth, catch-up, crash sweep, retention, restore overwrite, occurrence goodness, adopt rule, stall trip, audit one-way, crash-loop counting and watchdog rule 3 (05 s6). A milestone closes only when every MUT id at or before it is killed.

### 11.3 Release gates

Milestone gate (07 s1 E-common and 05 s7 item 10): each of M0..M7 is done only when `go test` is green, VM integration is green for that milestone, its mutants are killed, LIVE and CHAOS steps assigned to it PASS, and Opus records a verdict.

Release go/no-go (07 s6; all must be green, a single red item is a no-go):

| # | Item (short form) |
|---|---|
| G-1 | M0..M7 each done per the milestone gate |
| G-2 | Every SPK-01..26 resolved, or accepted by the owner with the residual risk written down |
| G-3 | Every PROPOSED-ADD and errata candidate decided in ERRATA |
| G-4 | `govulncheck` clean on the release commit |
| G-5 | `THIRD_PARTY_LICENSES.txt` generated, only allowed licences; SPK-22 resolved |
| G-6 | Signing valid for setup and `aam.exe`; `rclone.exe` not signed; WDSI submission done |
| G-7 | `rclone.exe` hash equals the pinned value and the published SHA256SUMS (SPK-01) |
| G-8 | Two-week soak passed with the report signed |
| G-9 | Owner-proven restore drill: NAS Explorer restore, cloud current-version restore with `aam restore`, and noncurrent restore via the Cloud Console runbook |
| G-10 | Owner answers OQ-1 (retire previous FY on a LOCKED_FILES run?) and OQ-2 (in-app point-in-time cloud restore?): answered 2026-11-28 (yes; no) |
| G-11 | Soak source question Q-1 answered: answered 2026-11-28 (synthetic D8) |
| G-12 | Runbooks present and walked once |
| G-13 | Secret and host-name scan of the release commit and all evidence |
| G-14 | Upgrade and rollback proven on the box; refused rollback proven on the VM |
| G-15 | Wizard install on a clean VM; uninstall `--keep-data` and `--purge` proven |
| G-16 | (dropped 2026-11-28: fresh install only, no v1 coexistence) |
| G-17 | Release notes with known limits (locked files without VSS, browser certificate warning, noncurrent restore via console; ACL-denied files if SPK-11 fails) |
| G-18 | Owner sign-off line "release <Version> approved" with date |

### 11.4 Trial-box rules

- Trial box: full control for deploy, restart and tests; the owner is told before any step that stops a backup or touches backup data (CLAUDE project rule). Isolation rules apply to every LIVE, SOAK and CHAOS step (07 s2.3); steps marked OWNER are performed by the owner (07 s0 items 4-5).

---

## 12. Risks and mitigations

| # | Risk | Source | Mitigation in the plan | Residual / status |
|---|---|---|---|---|
| R-1 | Locked files (exclusive Windows locks, no VSS) are not captured | 09 section 6; PRN 2.4; G-17 | Locked-file classifier row (E-11); 7-night locked-files ACTION (M6-C15) | Accepted by owner; VSS deferred |
| R-2 | Mass deletion at the source propagates to the destination | M2 exit; ER-01 | G1, G3 cap, COPY_ONLY, `aam decide`; deletes_held one-way audit | ER-01 formula decided 2026-11-28 (go as planned); T-ER01 experiments before production |
| R-3 | Destination folder wrongly treated as the target after a config change | 08 H5, H6 | Marker check with `first_run` flag for adoption; BLOCKED otherwise | Covered by GRD and E2E-070..078 |
| R-4 | Service or PC stops; backups silently stop | M1 exit | Watchdog task plus healthcheck ping; ABANDONED and recovery rows | Depends on healthcheck provider and the watchdog task |
| R-5 | rclone hangs or leaves orphan processes | M0 exit item 2; 07 X-03 | Job Object tree kill; wall limit; no-output stall trip (`rclone.no_output_minutes`) | Suspending a process (UNVERIFIED-H5) is only a CHAOS-10 test method |
| R-6 | rclone version or flag drift breaks behaviour | 09 section 1 item 6 | Pinned hash; flag re-check per version; goldens | Only changes with installer |
| R-7 | Backup-privilege behaviour as a non-admin service account is unknown | SPK-11, M3 section 2 | SPK-11 result recorded before M4; `EnablePrivilege` called before spawn | UNPROVEN; if it fails, ACL-denied files become an accepted limitation (owner decision 7, T-SPK11) |
| R-8 | Free-space and quota reporting on UNC over FSRM quotas may be wrong, so a run could fail mid-transfer | SPK-31; UNVERIFIED-H4; 07 s9.1 P-05 | CHAOS-14 test; planned pre-transfer check (03 s18.6 step 8, cited in 07) | UNPROVEN |
| R-9 | Machine-scope DPAPI lets any local user decrypt the secrets file | PRN 3.1 | Strict NTFS ACLs on config and key file; setup ACL chunk | ACL list for v2 not fully specified in files read |
| R-10 | Gmail app password revoked; alerts stop | 08 H14 | Banner, Event Log 2100, set-secret, settings page | Depends on owner action |
| R-11 | Browser shows certificate warning for self-signed dashboard certificate | 08 H13, GAP-6 | Manual check (SPK-15) | Accepted, manual only |
| R-12 | `objectAdmin` key cannot read bucket settings, so some checks are INFO only | SPK-14; M2 section 4 | Doctor reports INFO with Console instruction | Accepted |
| R-13 | Restore of a noncurrent (older) cloud version is manual, via the Cloud Console | ER E-02 reference; 09 section 6; G-9 | Runbook; owner drill | Not in-app; owner may revisit with a new dependency |
| R-14 | Windows Server 2016 extended support ends 12 January 2027 | PRN 3.2 | Target is Server 2016; Go 1.25 and supported build tested (09 section 2) | Lifecycle risk after 2027 |
| R-15 | (dropped 2026-11-28: no v1 coexistence) | - | - |
| R-16 | Seeding (first upload) may fire overdue alerts or consume bandwidth during business hours | GAP-4 (08); OWNER_DECISIONS #3, #4 | `cloud.seed_bwlimit` passed to rclone from config; watchdog rule 3 skips a first-upload target | Owner decisions 3 and 4 (2026-11-28): no timetable UI; overdue suppression later (backlog B-1) |
| R-17 | Clock skew makes FY deadline actions fire on the wrong date | EC-CLK-1; ER-11 | Clock check with extra HTTPS time sources; FY deadline actions only when clock OK, or UNVERIFIED and plausible | Decided 2026-11-28 (owner decision 2); T-CLK experiments |
| R-18 | Long paths (over 260 characters) and UNC path handling | 07 s2.6 D1; section 8.8 | D1 test dataset includes one such path | Mechanism NOT SPECIFIED in files read |
| R-19 | Test rig (WS2016 VM, NAS test share, second subnet machine) not yet provisioned | ERR V row; M3 section 2 | Owner decision 6 (2026-11-28): the Windows Server 2016 test server reached by SSH is the test machine | Decided; see 07 for the open VM-versus-box rule conflict |
| R-20 | Dependency and toolchain supply chain (maroto's gofpdf fork licence, transitive changes) | 09 section 3 row 5a; SPK-22 | Vendoring; licence check; `govulncheck`; licence generator | Licence UNVERIFIED until SPK-22 |

---

## 13. Owner decisions (2026-11-28, binding; full text in `plan/OWNER_DECISIONS_2026-11-28.md`)

| # | Item | Decision |
|---|---|---|
| 1 | ER-01 `--max-delete` formula | Go as planned. Run experiments after development on the test server and finalize before production (T-ER01). |
| 2 | Unverified clock (EC-CLK-1) | Try several internet time sources first. If none answers, use the Windows clock but allow the previous-FY deadline action only when it passes a plausibility check against the FY calculation and run history; otherwise fail closed (T-CLK). |
| 3 | Daytime bandwidth limit (GAP-2) | Not built. Pass the rclone bandwidth flag from config only. |
| 4 | Suppress overdue while seeding (GAP-4) | Later, in a dedicated bulk-upload section (backlog B-1). |
| 5 | objectAdmin role risk | Documented accepted risk. |
| 6 | VM and NAS test rig | The Windows Server 2016 test server reached by SSH is the test machine. |
| 7 | SPK-11 SeBackupPrivilege / ACL-denied files | Tested during development as `.\AamBackupSvc` (T-SPK11); a failure becomes an accepted limitation. |
| 8 | OQ-1 LOCKED_FILES retires the previous FY | Yes. |
| 9 | OQ-2 in-app point-in-time cloud restore | No. Cloud Console runbook only. |
| 10 | Q-1 soak source | Synthetic D8 data set. |
| 11 | v1 coexistence / migration | Fresh install always. No migration, no backward compatibility, no v1 watchdog interplay. |
| 12 | v1 on the test server | v1 is removed from the Windows Server 2016 test server. v2 is a fresh install there. No migration and no backward compatibility with v1 anywhere. |
| 13 | VM and test machine | The VM, the trial box and the test server are one machine (`ssh innoviztawinserver2016`). Reboots are allowed there in named steps; the clock may change for T-CLK and is restored afterwards; the NAS is never powered off by a test without the owner present. |

Post-development test tasks: T-ER01, T-CLK, T-SPK11. Backlog: B-1 bulk-upload section, B-2 strip v1 migration and coexistence wording.

---

## 14. Glossary

| Term | Meaning in this PRD | Where defined |
|---|---|---|
| Backup run | One execution of a backup for one target and one pass; writes one `runs` row in a terminal transition, a run folder and a JSON app log. | M0 section 1; M0-C25 |
| Occurrence | The identity (job, target, scheduled_for) of one scheduled or manual slot; all its run rows share `scheduled_for` and `deadline_at`. Retry rows keep the original `scheduled_for`, and a manual occurrence uses its enqueue time. | 03 s18.1 |
| Pass | One expected run row for one FY folder (`pass_order` 0 = current, 1 = previous, 2 = next) or for the whole drive (order 0, fy `''`), written when the occurrence is enqueued. The passes of one occurrence share its budget, and a failed pass does not stop the next. | 03 s3.2, s18.2 step 7, s18.4, s18.7 |
| FY | The Indian financial year, named `FYyy-yy` (for example FY26-27), running from 1 April 00:00 IST to 31 March 23:59:59 IST. The previous FY keeps an order-1 pass while its state is `active` and retires on its first good run that starts on or after `fy_active_since`. | 03 s1, s18.7; 05_fy.md s6.1 |
| Guard | A check in the guards and plan phases that runs before any transfer and stops the pass when it fails: G1 (source has a real file, else BLOCKED `AAM-SRC-03`), the target guard (marker identity, BLOCKED `AAM-DST-07` to `AAM-DST-10`), and G3 (planned real deletes within the cap, else COPY_ONLY). A guard whose measurement cannot be made is FAILED, not passed. | 03 s18.5, s18.6; GO_ARCHITECTURE_V3.md §7.2 |
| G3 / COPY_ONLY | G3 is the mass-delete cap. When it trips, the leg runs in COPY_ONLY (no deletes) until a human decides. | M2 exit; ER-01 |
| Decision | One row in the `decisions` table: a human approval created by an admin dashboard session (`web:admin`) or the CLI (`cli:<DOMAIN\user>`). Its kind is `allow_deletes`, `adopt_target`, `retire_folder` or `extend_final`, and one function applies its effect for both the web and the CLI. | 03 s3.3; ER-09, ER-13 |
| Incident | One row in the `incidents` table for a failure or block, keyed by class, target, FY and code (03 s7.2). A run opens it, its class sets the repeat cadence, and its class rule closes it; a RESOLVED mail is sent only if an earlier mail for it was sent (`first_mailed_at`). | 03 s3.4, s7.2, s7.3 |
| Target | A backup destination: cloud (GCS) or NAS (SMB). | M0 section 1; M3 goal |
| Marker | A file at the destination that proves the folder is the expected target; a missing or different marker blocks the run. | M2 goal; ER-05 (`MarkerPath`) |
| first_run | Setup flag that allows a first-ever empty target to be adopted automatically. | 08 H7 |
| First-upload state | A target with no good backup run since its `baseline_since:<target>` setting. Each run in this state is a normal backup capped at `FirstUploadSessionHours` (10 h) with the seed bandwidth limit from config; a session that ends at the cap with files left is PARTIAL `first_upload` and sends no mail. | 03 s3.7 (E-09), s7.4, s9; GO_ARCHITECTURE_V3.md §6.1 |
| whole_drive | The `source.mode` value that backs up the whole `source.path` folder as one pass with an empty FY name (order 0). | 03 s8.1, s18.7; GO_ARCHITECTURE_V3.md §7.1 |
| overlap (`fy.overlap_activate_on`) | The MM-DD date (default `12-31`; allowed 10-01..12-31 or 01-01..03-31) from which the next FY (pass order 2) is also backed up, until 31 March of the current FY. | 03 s8.1, s18.7 |
| deletes_held | A flag on a backup row meaning deletes were held back; true for everything except a SYNC, SUCCESS run with zero errors. Audits are one-way when it is set. | ER-12; M6-C09 |
| Classifier | The pure function that maps a rclone result (exit code and log lines) to a run status. | M0-C18; 05 s6 MUT-06 |
| Terminal status | The final recorded status of a run; a non-success terminal status must raise, so Prefect or the service never shows success. | M0 section 1; 05 s6 MUT-08 |
| Fail closed | When unsure, do not act; record BLOCKED, send an ACTION mail, and wait for a human. | Project rule (brief); EC-CLK-1 |
| ACTION mail | A plain mail that tells the owner what to do; the single alert path. | M1-C15; 14 notify |
| Healthcheck | An HTTP ping to `healthcheck_url` on terminal runs, showing the service is alive and the run result. | M1-C16 |
| Watchdog | Scheduled task `\AAM\Watchdog` that checks the service and overdue runs and mails on failure. | M1-C27; 09 section 5 |
| Crash-loop guard | Limit on restarts after crashes; only `crash` rows count (rollback and upgrade stops do not). | ER (X-04, G-19); 05 s6 MUT-25 |
| ABANDONED | Terminal status of a run left open by a killed service, written by the startup sweep. | M1 exit item 2; M1-C20 |
| SPK | A spike: a dated experiment whose result is recorded and applied to the spec. | 07 s8.4; M-section 4 of each milestone |
| UNVERIFIED | A fact not yet proven; tied to an SPK id or a harness step. | 07 s9.3 |
| PROPOSED-ADD | A catalogue name or rule missing from the specs, proposed for addition. | 07 s9.1 |
| ER / ERR | ERRATA_RESOLUTIONS and ERRATA: decisions on spec flags (ER-nn resolved or OWNER-CONFIRM; ERR entries with IDs such as E-11 and EC-CLK-1). | plan/ERRATA_RESOLUTIONS.md; plan/ERRATA.md |
| LIVE / SOAK / CHAOS | Trial-box evidence steps: LIVE-nn (per-milestone script), SOAK-nn (14-day run), CHAOS-nn (fault injection). | 07 s3..s5 |
| E2E-nnn | End-to-end test rows in the testseams build that prove whole flows with fakes. | 04_FLOWS.md; 05 s5 |
| Trial box | The Windows Server 2016 machine used for real-system tests and the soak (host name kept out of this public document). | 07 s2; CLAUDE project rule |
| Test prefix | The GCS path `aam-v2-test/` used for all real-cloud tests. | M0 section 2 |
| Soak | The two-week unattended run on the trial box before release. | M7 section 5; 07 s4 |
| Mutation check (MUT) | A deliberate wrong change to a key condition; the test set must fail ("killed"). | 05 s6 |
| IST | Indian Standard Time, the zone for all schedule and FY rules. | M0-C01 `tz.go`; 05 s6 MUT-09 |
| Root | The single base folder from which all v2 paths are derived; its ACL is Administrators and SYSTEM only. | M0-C02; ER-02 |
