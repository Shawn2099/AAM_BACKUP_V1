# AAM Backup v2 (Go): Base Architecture V3 (definitive, rev 3)

> **rev 3 supersedes every other document. `plan/ERRATA.md` and `plan/ERRATA_RESOLUTIONS.md` are merged into this text** (their IDs E-nn / ER-nn are cited inline as evidence only). `plan/` holds specs, flows, data formats and tests; it implements this document and may not override it. **Order of authority:** this document (architecture, behaviour, decisions) > `plan/03_DATA_AND_FORMATS.md` (data formats, SQL, config keys, constants) > the owning module spec in `plan/02_MODULE_SPECS/` (function and API names) > flows (`plan/04`) and tests. Where this document and `03` say different things about a **name or a number**, `03` wins; where they differ about **behaviour**, this document wins and `03` is corrected. Passages changed in rev 3 carry an `(R3: ...)` tag. Items only the owner can decide carry **OWNER-CONFIRM** and keep the safe default (list in §18.1).
> The retired documents `GO_FINAL_ARCHITECTURE.md`, `GO_PATTERNS_AND_RECIPES.md` and `DESIGN_DECISIONS.md` are deleted; every fact still needed from them is in §19 and §20. `GO_SPIKE_RESULTS.md` stays as the evidence record for the spikes (see §19.3).

Status: proposal for owner approval. rev 1 was written 2026-11-27. rev 2 (same day) merges `REVIEW_RAZOR.md` and `REVIEW_FLOW_LOGIC.md`; see `V3_CHANGELOG.md`. rev 3 (2026-11-28) folds in the errata, the spec-writing flags and the six-reviewer defect list (changelog at the end of this file).

**Scope baseline:** the must-have list in §20.1 (from the retired `DESIGN_DECISIONS.md`). Anything beyond it is tagged **[+rule X]**, where X is the v1 safety rule (`REF_V1_FEATURE_INVENTORY.md`) that requires it.

**Owner decisions applied (2026-11-27):**
- Mail is sent through Gmail SMTP via go-mail.
- The dashboard uses one self-generated, self-signed certificate. Users click through the browser warning once. There is no CA, no GPO and no renewal.
- Only one dashboard password is required at setup.
- A person is asked only for the events in §3.

**Owner decisions OD1-OD5** (2026-11-27) are recorded as DECIDED in §18.

Anything not verified against a source is marked UNVERIFIED. Library health comes from `REF_LIB_HEALTH.md` (2026-11-27).

---

## 1. Decisions

| # | Decision | Rejected alternative and why |
|---|---|---|
| D1 | **One Windows service** `AamBackup` (scheduler, runner and dashboard in one `aam.exe`). Start type Automatic (Delayed Start). SCM recovery restarts it after 1, 5 and 15 min. **One Scheduled Task** `\AAM\Watchdog` runs `aam.exe watchdog` as SYSTEM every 10 min and at boot + 5 min. | 2-3 services: they were for Python's process isolation. Go recovers handler panics per request, and rclone runs out of process. |
| D2 | **No scheduler library.** A 1-minute wall-clock tick compares each `(job, target)`'s latest due time with the runs table (§6.3). One mechanism covers catch-up, clock jumps and MISSED rows. | `gocron/v2` uses relative timers and has no persisted catch-up, so we would add a catch-up layer and a clock-jump watcher on top. Task Scheduler for backups would store the account password per task and split progress and lock handling across processes. |
| D3 | **Plain-English schedules**: `"daily 01:00"`, `"weekly sun 06:00"`, `"monthly 1 08:30"`. About 40 lines. | Cron + cron-descriptor: users must never see cron (UX doc). |
| D4 | **rclone.exe for both legs**, pinned version (v1.76.0) shipped in the installer, run via `os/exec` inside a Job Object (`KILL_ON_JOB_CLOSE`). | rclone Go packages or librclone: unstable API and no crash isolation. robocopy: v1 had already moved the LAN leg to rclone. |
| D5 | **SQLite with `modernc.org/sqlite`** (v1.63.0, ACTIVE, pure Go). Hand-written queries on a concrete `store.DB`. Forward-only embedded `NNN_*.sql` migrations with `PRAGMA user_version` and `settings.min_reader_version` (§10). **(R3) DSN and pools (spike-verified, 0 `SQLITE_BUSY` under 2 writers + 6 readers):** writer `file:<db>?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(1)&_txlock=immediate` with `SetMaxOpenConns(1)`; reader `...&_pragma=query_only(1)&mode=ro` with `SetMaxOpenConns(4)`. `PRAGMA quick_check(1)` at startup. `aam.db` never lives on SMB. The DB file name is `aam.db`, backups `aam.db.bak-<date>`, pre-migration copies `aam.pre-<N>.db`. Open modes are defined by the store spec (`ModeCreate`, `ModeTool`, read-only); tools that must write incidents (watchdog) use a write-capable mode. | sqlc (SLOW, extra toolchain); golang-migrate or goose; an ORM. |
| D6 | **Dashboard on the stdlib**: `net/http` ServeMux patterns, `html/template` + `embed.FS`, one CSS file, no JavaScript. Only `/status` and a running `/runs/{id}` meta-refresh; form pages never refresh. `http.CrossOriginProtection` (Go 1.25+) + SameSite=Lax. Go serves TLS itself. **No HSTS header** (it would remove the browser's "Continue" option for a self-signed cert). | chi, templ, HTMX/Tailwind, SSE, Caddy. |
| D7 | **Sessions:** a stateless HMAC-SHA256 cookie `role\|issued_at\|admin_at\|pw_fingerprint\|mac`, keyed by `session_key` from `secrets.dpapi`. Changing a password changes the fingerprint, which ends every session. There is no sessions table. | `scs/v2` (STALE, no release since 2025-04). A DB session table needs a purge and a lookup and adds nothing for 1-3 users. |
| D8 | **Logs:** `log/slog` JSON to `logs\aam-YYYY-MM-DD.jsonl`. One `purgeOlderThan(dir, 90d)` function serves logs and run_logs. | `lumberjack.v2` (STALE since 2023). |
| D9 | **Config:** one `config.toml` decoded with `pelletier/go-toml/v2` (ACTIVE, `DisallowUnknownFields`), about 25 operator keys (§8). Everything else is a named code constant (§8.1). Saves are atomic, keep one `config.toml.bak` and add a `config_changes` row. | BurntSushi/toml (SLOW); validator tags; comment-preserving editing (no maintained library). |
| D10 | **Email:** Gmail SMTP (`smtp.gmail.com:587`, STARTTLS, Google app password in `secrets.dpapi`) via `wneessen/go-mail` (v0.8.2, ACTIVE, MIT). One `send(ctx, Mail) error` function is the only place mail leaves the process. Retries: a 15-line loop, 4xx and network errors retried, 5xx permanent (spike-verified: 421 retried to success, 535 fails fast). **(R3)** Mail is never sent from the tick goroutine (callers run it on the light worker or a short goroutine). Port 465 (implicit TLS) is rejected by config validation with the message "use port 587 (STARTTLS)". Gmail needs **2-Step Verification on the sending account to create an app password**, and a Workspace admin can block app passwords: this is a client **onboarding dependency** (checked at setup, SPK-16). The `Sender` may be written `Name <addr>`; the Message-ID domain is taken from the address part. A 5xx quota reply (for example Gmail "daily limit exceeded") is stored FAILED_PERM for that mail only and does not mark the channel broken; the next event tries again. **PDF:** `johnfercher/maroto/v2` (v2.4.4, MIT) at M7, called as one `renderPDF(model)` function. Its transitive `phpdave11/gofpdf` fork is pinned and vendored (maintenance UNVERIFIED). | retry-go (SLOW). M365 Graph / XOAUTH2 (not needed with Gmail). |
| D11 | **Windows APIs from `golang.org/x/sys/windows`** (v0.50.0): `svc`, `svc/mgr` (install, recovery actions, delayed start), `svc/eventlog`, DPAPI, Job Objects, `LsaAddAccountRights`, `AdjustTokenPrivileges` (R3: `winsys.EnablePrivilege`), `WNetAddConnection2W`, `SendARP`. Built-ins `icacls`, `netsh`, `shutdown.exe`, `schtasks`. | kardianos/service, Servy, NSSM, `secedit` file editing. |
| D12 | **Run lock:** `gofrs/flock` (v0.13.2) on `run\backup.lock`. The lock is held by the process running a heavy job (the service, or a foreground `aam run` while the service is stopped). The lock file is never deleted. | PID files (v1's `pid:create_time` checks). |
| D13 | **Installer:** **Inno Setup 6.x** (pin the exact version at M0; 7.x only if verified, R3) copies the files and calls `aam.exe install ...` (Inno cannot capture a child's stdout, so `aam install --report <file>` writes a result file that the wizard reads; long Exec calls run behind a progress page; the answers file is BOM-free UTF-8). All setup logic is Go in `internal/setup`. | PowerShell inside Inno; MSI/WiX. |
| D14 | **Passwords:** Argon2id via `golang.org/x/crypto/argon2` with a PHC encoder (about 30 lines). **Login throttle:** a global 1 s delay after each failed login; the Argon2 cost does the rest. **(R3)** The delay is taken **outside** the mutex (the lock only guards the failure counter), so one wrong password never blocks a correct login. | `alexedwards/argon2id`; a per-IP limiter with `x/time` (a map that needs cleanup, for a 3-user LAN). |

**Toolchain:** pin the newest stable Go patch at M0 (`go`/`toolchain` lines). Go 1.25 or newer is required for `CrossOriginProtection` and `os.Root`. Server 2016 is the floor for Go 1.21+ and for rclone v1.76.0. Build with `CGO_ENABLED=0` and `_ "time/tzdata"`.

**Runtime dependencies (six):**
- modernc.org/sqlite, with its libc pinned exactly to what sqlite requires
- go-toml/v2
- gofrs/flock
- go-mail
- maroto/v2 (from M7)
- x/sys and x/crypto

---

## 2. Topology

```text
Windows Server 2016+
 SCM service "AamBackup"  (aam.exe, account .\AamBackupSvc (OD2), CWD = exe dir, Delayed Start)
   goroutine tick    every 60 s: write run\heartbeat; evaluate schedule (§6.3); never waits on a job
   goroutine heavy   ONE worker, FIFO: backup cloud / backup nas / weekly_audit   (holds backup.lock)
   goroutine light   ONE worker: reports, maintenance, deferred notifications
   goroutine http    HTTPS :8443, self-signed cert (§12), firewall remoteip=localsubnet
   child rclone.exe  in a Job Object: aam.exe crash -> rclone killed by the OS
 Scheduled Task "\AAM\Watchdog" (SYSTEM, every 10 min): aam.exe watchdog (§7.6)
 Files  C:\Program Files\AAM\   aam.exe, rclone.exe, *.prev            (read-only to the service)
        C:\ProgramData\AAM\     config.toml(.bak), secrets.dpapi, aam.db, aam.db.bak-*, run\, logs\,
                                run_logs\, tls\, last_good_alerts.json
```

---

## 3. Human-required events (revised table H1-H19)

Everything not listed here runs unattended: retries, WoL, catch-up, re-runs after a crash, continuing the first upload, NAS shutdown, `_versions` purge, FY folder creation and retirement, RESOLVED mails, reports, retention, DB auto-restore and service restart.

| # | Event | Why a person | What they do |
|---|---|---|---|
| H1 | First-time setup | Credentials and paths cannot be guessed | Wizard fields: source folder, GCS key file + bucket, NAS address/share/user/password, Gmail address + app password, recipients, **one** dashboard password. MAC (ARP), broadcast, SMTP host/port and URL are filled in automatically. Ends with `doctor`; the first upload then starts by itself (§6.1). (R3) The NAS user and password are always **entered explicitly** and the setup probe uses exactly that credential (the hidden random password of `.\AamBackupSvc` cannot exist on a non-domain NAS). Setup stops the service before it reconfigures an existing install. |
| H2 | "Start now or tonight" | – | **Removed.** The first upload always starts at once. |
| H3 | G1: source looks empty, backup has files | Unmounted or damaged drive vs a deliberate move: only a person knows | Email with link. Fix the drive and the next run clears it. Or, if an FY folder was moved on purpose: **one click "Retire this folder (keep the backup)"** (only for the previous FY, ER-13). A G1 block never leads to deletions. |
| H4 | G3: deletions over the limit | Ransomware or a mistake vs a real clean-up | One ACTION mail with count, GB and the top 10 folders. **One click "Allow cleanup"** or **"Allow cleanup and run now"**. Ignoring it is safe: copy-only continues and reminders come at 1, 3 and 7 days, then weekly. |
| H5/H6 | Target not recognised (marker missing on a populated target, different marker id, or a new empty destination after a config change) | A wrong mount, a replaced NAS or a bucket typo vs a deliberate move | **One click "Use this as the backup target"**. |
| H7 | First-ever empty target | – | **Automatic only for a target that setup explicitly flagged `first_run`** (R3, from the folder name the installer itself verified or created): no adopted id plus an empty destination then writes and adopts the marker. A root that has never had a baseline row and whose name came from config, but is not flagged `first_run` and is missing (probe exit 3) or empty, is **BLOCKED and asks** (H5/H6 button), never silently adopted (a typo in a bucket or share name must not become the backup target). |
| H8 | Resume an interrupted first upload | – | **Automatic** (§6.1). |
| H9 | Failure that cannot heal itself | Expired key, wrong password, NAS dead, disk full, rclone mismatch | A mail is sent only after the automatic follow-up has also failed (§7.5). It carries the fault code and 1-2 steps. Then **"Run now"**, or wait. RESOLVED is sent automatically. |
| H10 | RESOLVED | – | Automatic, only for incidents that were mailed. |
| H11 | FY activation and retirement | – | Automatic (§7.1). The previous FY retires on its first good run on or after April 1, with no mail. |
| H12 | Restore | A person chooses what and when | NAS: the mirror and `_versions\<stamp>_<FY>` are plain folders; the dashboard Restore page shows the UNC paths for Explorer copy. Cloud: Start-menu shortcut **"Restore from cloud"** runs `aam restore` (elevated, ER-02) with numbered prompts (FY, folder, destination default `C:\Restored\<stamp>`, never overwrites). (R3, E-02) rclone's GCS backend lists and restores **current** objects only (spike-verified); `aam restore` therefore restores current versions, and an **older (noncurrent) version** is restored through the Google Cloud Console runbook (`plan/RUNBOOK_gcs_noncurrent_restore.md`, proven at M2, SPK-13). An in-app point-in-time path would need `cloud.google.com/go/storage` (rejected; OWNER-CONFIRM OQ-2, default no). |
| H13 | Browser certificate warning | – | Click "Advanced, Continue" once per browser. |
| H14 | Gmail app password revoked (reply 535) | A new password must come from Google | Banner + Event Log 2100 + healthcheck fail. The user pastes a new app password on the Settings page. |
| H15 | Upgrade while a backup runs | – | The installer offers **[Wait] [Install now]**. "Install now" is safe: the run re-runs by itself. |
| H16 | NAS cannot be shut down remotely (non-Windows) | – | The setup probe (run as the service identity where possible; otherwise it proves reachability only and says so) turns `shutdown_after_backup` off automatically. The OS of the NAS cannot be read over SMB2/3, so `doctor` does not guess it. Otherwise one mail after 3 failing nights, then dashboard only. |
| H17 | Clock wrong | Only a person can fix the server clock | One ACTION mail; FY actions stop until the clock is right. (R3, EC-CLK-1, **OWNER-CONFIRM**, safe default applied) FY activation, retirement and deadline actions run **only on verdict OK**; SKEWED and UNVERIFIED (offline) both skip them (fail closed). Backups themselves still run. |
| H18 | A retired FY folder changed | Someone edits closed books | One WARNING from the weekly audit: "FY25-26 changed after it stopped being backed up". Reopen it on the dashboard (**one click "Back up this FY for 7 more days"**, decision `extend_final`). |
| H19 | Final backup of the previous FY never succeeded by `old_year_deadline` | Something has kept that FY's final copy failing for weeks; only a person can decide whether the gap is acceptable | ONE CRITICAL mail "final backup of FY<prev> never succeeded". Dashboard (admin password) with **one click**: **"Try 7 more days"** (`extend_final`) or **"Accept and retire"** (`retire_folder`). Until then the pass is held: no automatic retries, and it is not retired. |

"One email reply" approvals are rejected: they would need IMAP, and a forwarded mail would approve. Every decision needs an admin dashboard session.

---

## 4. Package layout

```text
cmd/aam/main.go     calls cli.Main; svc.IsWindowsService -> service mode (in app)
internal/            (R3: names follow plan/01_REPO_LAYOUT.md; module path `aam`, Go module in v2/)
  L0 pure:   buildinfo (IST(), version), core/status, core/faults, core/fy, core/schedule,
             core/guard (G1, target guard, G3, decisions), core/verify, core/target (interfaces), password
  L1 I/O:    paths, winsys, applog, runlog, config, secrets, store, mail, clockcheck, source
  L2 tools:  rclone (argv, Exec in a Job Object, JSON log parser, classifiers), cloud (gcs), nas (smb: WoL, WNet, free space, shutdown)
  L3:        notify, report, core/audit, core/maint, core/runner (measure.go orchestrates guard measurements), core/sched
  L4:        doctor, setup, restore, support, web, watchdog, app (service loop), cli
  testsupport/  fakerclone, smtp sink, fake winsys (available on every OS), temp targets
```

Pure packages (status, faults, fy, schedule, guard, verify, report model) have no I/O and are table-tested on any OS. **Windows calls live only in `winsys`**; its pure logic (ACL builders, task XML, status mapping, OEM decode) sits in untagged files so it is unit-tested on every OS, and the fake is available everywhere. One wrapper package per third-party library (plan/01 s3). Imports go downward only (layers L0 to L5), checked by test PTH-005. **Internal Go packages and interfaces are not frozen**; compatibility is promised only for the formats in §13.

**Cross-spec API rule (R3):** the owning module spec defines each function name (store = 02_store, fy = 05, guard = 09, rclone = 10, nas = 12, notify = 14, mail = 15, winsys = 21, buildinfo/paths = 28); callers adapt to the owner. There is one secrets API (`secrets.Store`), one password API, one doctor check type, one set of store open modes.

---

## 5. Core types (internal; may change freely)

```go
type Target interface {                       // two real kinds: "gcs", "smb"; code switches on Kind()
    Name() string                             // fixed: "cloud" | "nas"
    Kind() string
    Prepare(ctx context.Context, r *Run) error              // NAS: wake, WNet; GCS: key -> env; idempotent
    Root() string                             // rclone root, e.g. "aam_gcs:bucket/prefix" or `\\nas\b\Data`
    Remote(p Pass) string                     // root + "/FY26-27" (fy mode) or root (whole_drive)
    Env() []string                            // RCLONE_CONFIG_AAM_GCS_* (named remote; M0 spike confirms, F31)
    FreeBytes(ctx context.Context) (int64, error)           // -1 = unknown (GCS)
    DestIsLocal(root string) bool             // (R3, ER-14) NAS: destination resolves to this machine
    Finish(ctx context.Context, o *Occurrence) (FinishResult, error) // NAS shutdown if nas_woken_by_us; an error means "not verified", never fatal
}
type Tool interface {                          // one line to swap for fakerclone
    Run(ctx context.Context, step string, args, env []string, rd RunDir, limit time.Duration) (Result, error)
}
type Result struct{ Exit int; SpawnErr error; Killed string /* stall|wall|deadline|stop|"" */; Stats *Stats; Errors []LogLine; Locked []string; MaxDeleteHit bool } // R3: matches 03 s5 inputs; never a sentinel exit code
type Measurement struct {                      // nil = could not measure -> fail closed
    SourceHasFile, DestEmpty, MarkerPresent, DestIsLocal *bool
    MarkerID *string; DestFiles, PlannedDeletes *int64
}
func Decide(m Measurement, adopted string, lim Limits, d *Decision, fyState FYState) (Mode, []Verdict) // pure
// (R3, E-12) The rev 2 "CountRealDeletes: pair a delete with an upload of the same size+modtime" is REPLACED.
// Dry-run lines carry no modtimes, so pairing would need two extra full listings. Renames are counted by rclone
// itself: the dry-run runs with --track-renames, so a rename is a planned MOVE, not a delete (v1 behaviour, least
// custom code). real = planned delete lines; moves = planned move lines (see §7.2 for the --max-delete formula).
```

---

## 6. Runtime behaviour

### 6.1 Jobs and first upload

| Job | Worker | Default schedule | Lock |
|---|---|---|---|
| `backup` target=cloud | heavy | `daily 18:00` (config) | yes |
| `backup` target=nas | heavy | `daily 01:00` (config) | yes |
| `weekly_audit` (one job row per enabled target, cloud then nas, key `weekly_audit:<target>`, ER-07; one NAS wake serves all NAS passes) | heavy | `weekly sun 06:00` (config) | yes |
| `weekly_report` / `monthly_report` | light | constants `weekly mon 08:00` / `monthly 1 08:30`, on/off in config | no |
| `maintenance` (retention, FY folder creation, previous-FY deadline check (§7.1), daily `VACUUM INTO aam.db.bak-<date>` keeping 7) | light | constant `daily 06:00` | no |

**First upload** (no separate seed job, F18 + F22 + razor):
- A target with no good run since `settings.baseline_since:<target>` is in *first-upload* state (R3, E-09: `baseline_since` is set at install and again when a new empty bucket or NAS is adopted after a config change, so a replaced target also gets multi-night first-upload handling instead of repeated PARTIAL warnings). Setup enqueues one manual `backup` per target right after `doctor` passes.
- Every first-upload run is a normal `backup` capped by `FirstUploadSessionHours` = 10 (constant) instead of `max_hours`, and uses the target's `seed_bwlimit` timetable (cloud; default `08:00,2M 20:00,off`, the daytime limit so office internet is not saturated; for the NAS, `bwlimit`). **OWNER-CONFIRM (GAP-4):** the daytime bandwidth limit and the "no overdue alert while seeding" behaviour come from the retired scope baseline; they are built as specified here (key + watchdog skip) but no further feature is added until the owner confirms them. A session that ends at the time limit with files left is PARTIAL (reason `first_upload`). It sends no mail, and the runner enqueues the next session **at the back of the FIFO**, so other targets' backups and the audit interleave.
- A crash re-runs the session (§6.3); there is no Resume button.
- While in first-upload state, the overdue check shows "first upload in progress, N GB left" instead of alerting.
- The first good run sends INFO "Initial backup complete: nightly protection active".
- On an empty destination with no adopted marker, the target guard writes and adopts the marker by itself **only for a target flagged `first_run` by setup** (§7.2, H7).

### 6.2 Occurrences, passes and the run state machine

- An **occurrence** = `(job, target, scheduled_for)`. When it is enqueued, the runner writes **one QUEUED row per expected pass in one transaction** (F02). Continuation rows (retry, first-upload) join the caller's transaction. **"Occurrence good" (R3) uses the NEWEST row per (occurrence, fy):** a FAILED or ABANDONED row healed by a later good retry row is good; an older bad row never overrides a newer good one.
- (R3, E-04, E-05, E-06) `runs` also carries `pass_order`, `enqueued_at`, `not_before` (retry delay), `deadline_at` (budget end), `status_reason` (reason of the status; `reason` is only the retry/trigger reason) and `decision_id` (the `allow_deletes` decision a run used). Exact columns: §10.1 and `03 s3.2`.
- **Pass order is current, previous, next** (F11: the live FY first).
- **Budget:** one deadline per occurrence, `scheduled_for (or start for manual) + max_hours`. Each pass gets `--max-duration <remaining>`. A pass with no time left ends MISSED for its FY [+rule R10]. A failed pass never stops the next one.

```text
QUEUED -> RUNNING[phase] -> terminal status          phases: prepare -> guards -> plan -> transfer -> verify -> post
```

| Phase | Does | Fails to |
|---|---|---|
| `prepare` | `clock.Check()` (§9.1); rclone version equals the pinned one; runtime disk free >= 1 GB; `Target.Prepare` (NAS: if 445 is closed, WoL and set `settings.nas_woken_by_us` = timestamp, poll 445 every 3 s up to 900 s, 90 s stability wait; **if 445 is already open the flag is cleared**: the NAS was not woken by us; `WNetAddConnection2W`, on 1219 cancel and retry once). Connectivity retried 3 × 30 s | FAILED (fault code) |
| `guards` | (R3, E-13) **Step 0, before any guard:** current or next FY source folder missing while `source.path` exists: create it + `README_FY.txt` (F34; failure AAM-SRC-04; previous-FY folders are never created; a missing `source.path` is FAILED AAM-SRC-01). Then, in this order: `rclone lsjson --max-depth 1 <root>` (reachability, marker presence, root empty; 5 min); `rclone cat <root>/.AAM_TARGET_MOUNTED` (id); target guard; `rclone size --json <remote(p)>` (60 min; exit 3 "directory not found" with a verified marker means 0, F17); G1 source walk. The first BLOCK or FAIL ends the pass. **A fatal probe class (CLD-03/05/06/07, NAS-03, DST-11) reports its own fault code, never the generic AAM-DST-12.** | BLOCKED (G1, target guard); RETIRED; FAILED when a measurement cannot be taken |
| `plan` | `rclone sync --dry-run --track-renames --log-level INFO` (60 min): planned deletes, moves, uploads, bytes. A summary that reports deletes but no delete lines, or the reverse, is a measurement failure. G3 numbers per §7.2. NAS: `FreeBytes` >= planned bytes + 5 GB [+rule LA9] (unmeasurable: AAM-NAS-05) | FAILED (AAM-DEL-02, AAM-DST-11) |
| `transfer` | Set `phase=transfer` and `sync_started_at`, then run `rclone sync` (SYNC; `--max-delete` = allowance or decision cap) or `rclone copy` (COPY_ONLY). Flags per §7.3 | → classify (§6.5) |
| `verify` | Only for SUCCESS and LOCKED_FILES (F09). Daily check per §7.4, excluding `Result.Locked` paths, with AF-12. COPY_ONLY: one-way check of copied files only. PARTIAL: skipped | CHECK_FAILED |
| `post` | NAS: purge `_versions/*` older than `versions_retention_days`. Mark the used decision USED if the run is good and in SYNC mode. Close incidents via `status.ClosesIncident`. Record `deletes_held` in `detail_json`: **(R3, ER-12, E-22) true for everything except mode SYNC + SUCCESS + 0 errors** (rclone deletes nothing when any error occurred, so COPY_ONLY, LOCKED_FILES, PARTIAL, FAILED and any run with stats errors > 0 all hold deletes) | warnings only |

`runs.phase` is written **before** the phase acts. An ABANDONED row with phase < `transfer` therefore means "nothing changed".

**After the last pass of the occurrence:** `Target.Finish`, which shuts the NAS down only if `nas_woken_by_us` is set **and was written during this occurrence** (R3, L: a flag older than the occurrence's first start is stale, is cleared and ignored, so a NAS that staff powered on is never shut down) and every pass row of the occurrence (retry rows included, RETIRED excluded) is good (F14). The weekly audit does the same when `shutdown_after_backup` is set (ER-12). It then verifies that 445 closes within 10 min and clears the flag. A shutdown failure is a WARNING once 3 consecutive nights have failed; before that it is only logged (F42). The `Finish` result is "not verified" on error, never fatal (ER-14). A pending transport retry row postpones Finish until after the retry.

**Transport retry:** rclone runs with `--retries 3 --retries-sleep 30s --low-level-retries 10`. A pass that ends FAILED with a transport fault (network, SMB, TLS, DNS) gets **one** retry row for the same occurrence and FY, `RetryAfter` = 30 min later, and goes through every phase again. Auth, quota, BLOCKED and CHECK_FAILED are never retried. (R3, E-18) A retry whose `not_before` falls after the occurrence `deadline_at` is not written (it would end MISSED at once); the failure then mails without deferral. (R3, E-21) Deletions made by earlier attempts of the same (occurrence, fy) count against the G3 allowance (`already`), so a retry after a partial delete can never delete a second allowance.

### 6.3 Scheduler (pure `Due` + tick)

```text
tick every 60 s  (no enqueue during the first 3 min after start, or while a fresh run\maintenance.flag exists)
  write run\heartbeat; expire OPEN allow_deletes decisions past expires_at; release due incident holds
  for each enabled (job, target)  (T = "" for non-target jobs; weekly_audit is one job per target, ER-07):
     due   := LatestOccurrence(spec(J,T), now)                       // IST, no DST
     floor := max(settings.installed_at, settings.schedule_changed_at[J,T])      // F04, F35
     if due <= floor: continue
     // (R3, E-16, ER-11) skip when ANY row exists for (J,T,scheduled_for=due), or due <= the newest scheduled_for
     // of a scheduled row of (J,T). Recovery of an existing occurrence belongs to the startup sweep and the retry
     // rules, so the tick never writes a duplicate of an ABANDONED occurrence.
     last := newest scheduled_for of a scheduled row of (J,T)  (or floor)
     if occurrences without rows exist in (max(last,floor), due) and J is backup or weekly_audit:
          ONE MISSED row (reason gap, scheduled_for = oldest, count in detail)      // light jobs write no MISSED rows
     QUEUED scheduled rows of (J,T) from older occurrences -> MISSED (superseded)    // a missed night stays visible
     QUEUED retry / first-upload continuation rows of (J,T) -> deleted               // (R3, E-17) the new occurrence does the same work
     write QUEUED rows for every expected pass of the new occurrence (one tx); wake the worker
  occurrence good := the NEWEST row per (occurrence, fy) is good (R3)
  occurrence satisfied := every written pass row has a status other than ABANDONED/QUEUED/RUNNING
```

- **Triggers:** `scheduled | manual | retry`. A catch-up is derived (`started_at − scheduled_for > 5 min`). A retry carries a reason: `transport`, `after_crash`, `upgrade` or `first_upload`.
- **Reboot:** at startup the service takes `backup.lock`. Once it has the lock, every RUNNING row is dead and becomes ABANDONED. QUEUED rows simply stay queued and are re-enqueued in order; they never count as abandoned (F18d). **(R3)** ABANDONED rows of light jobs (reports, maintenance) are retried by the same rule (one `retry/after_crash` row while the day's budget allows), so a missed weekly report is not lost.
- **Crash loop:** an ABANDONED pass gets one `retry/after_crash` row. A second ABANDONED for the same (occurrence, fy) gets no third run and raises ACTION `AAM-RUN-05` (critical). **(R3) Only unexpected exits count** (status reason `crash`); a service stop (`stop`), an upgrade (`upgrade`) and a rollback stop never count toward the guard (F37).
- **Clock jumps:** there are no relative timers. A forward jump fires the due occurrence once; a backward jump fires nothing. `scheduled_for` is the identity of an occurrence.
- **Deadline:** each occurrence has its budget (§6.2). The hard kill comes at the deadline + 30 min.
- **Validate** warns if a target's `schedule + max_hours` overlaps another heavy job's window [+rule v1 schedule check].

### 6.4 Startup and shutdown

**Startup:**
1. chdir to the exe directory.
2. Load config. If it is invalid: write Event Log 1900 and exit with code 5. The watchdog is the only fallback mailer [+rule C1].
3. Open the DB with `quick_check`. If that fails: move the file aside, open the newest `aam.db.bak-*` that passes, send WARNING and continue. If no backup opens: exit with its **own code (R3: exit 7, "database unrecoverable"; the number is owned by `03 s15`)** + Event Log 1901, and the watchdog sends ACTION.
4. Refuse to start if `settings.min_reader_version` is greater than this binary's **newest embedded migration number** (F05; R3, E-10: a version string cannot be ordered against a schema number): Event Log 1901, **exit 6** (ER-03; exit 5 stays "config invalid").
5. Migrate, after taking a `VACUUM INTO aam.pre-<N>.db` copy.
6. Take the lock and sweep (§6.3). **(R3)** While waiting for the lock (a foreground `aam run` may hold it) the loop also reads the SCM control channel, so a Stop during startup is honoured.
7. Delete `run\maintenance.flag`.
8. Report Running to the SCM. The tick starts enqueuing after 3 minutes.

**Stop:** stop enqueuing and cancel the context. rclone gets `StopGrace`, then the Job Object is closed. The row ends ABANDONED with its phase recorded. **(R3)** StopGrace + HTTP shutdown + slack must fit inside the SCM's 20 s shutdown allowance (spec 26 sets the numbers, or registers for pre-shutdown notification if more time is needed). **Secrets are loaded once at startup:** a changed secret (`aam set-secret`, Settings page) and a restart-only config key (`03 s8.1`) take effect after a service restart; the Settings page and `aam set-secret` say so and offer the restart. There is no hidden secret-reload path. Other config keys follow the "next job" column of `03 s8.1`.

### 6.5 rclone result classification (first matching row wins; golden-tested)

(R3: this table replaces the rev 2 table; `03 s5` carries the same rows with fault codes. E-11, E-24, ER-04.) Inputs: spawn error, `Killed` (`stop|stall|wall|deadline|''`), exit code, final stats, final-attempt error lines, `MaxDeleteHit`, the transport classifier's verdict (`Fault`, `Retryable`) and whether the run is a first upload.

| # | Evidence | Status |
|---|---|---|
| 1 | Spawn error | FAILED `AAM-TOOL-03` |
| 2 | Killed by service stop | ABANDONED (not FAILED; reason `stop` or `upgrade`) |
| 3 | Killed by stall, step wall limit or deadline | FAILED `AAM-TOOL-02`, one transport retry row |
| 4 | The log contains the max-delete stop (`MaxDeleteHit`; exit 7 per spike) | BLOCKED `AAM-DEL-03` (G3 backstop), never retried |
| 5 | **Exit 10** (`--max-duration`; **tested before the locked-file row**: files are left) | PARTIAL, reason `time_limit` (`first_upload` in first-upload state); verify skipped |
| 6 | Exit not in {0, 7, 10}, final-attempt errors non-empty, **every** error line is a locked-file line (message text "being used by another process" / "another process has locked a portion of the file"; Win32 numbers 32/33 never appear as numbers), no fatal error. **A locked file gives exit 1** (M0 spike 3) | LOCKED_FILES (paths stored, capped at 200) |
| 7 | Exit 0, final stats present and errors = 0, no error lines in the final attempt | SUCCESS (label "No changes" when transfers, deletes and renames are 0 and bytes are 0) |
| 8 | Exit 0 otherwise | FAILED, reason `unproven` `AAM-TOOL-04` (v1 SUSPECT) |
| 9 | Exit 3 (directory not found) | FAILED `AAM-SRC-01` (F26) |
| 10 | Exit 7 without the max-delete line | FAILED, fatal, not retried: the fault from the transport classifier when it names a fatal class (CLD-03, -05, -06, -07, NAS-03), else `AAM-TOOL-04` (F07) |
| 11 | Exit 1, 2, 4, 5, 6, 8 and the transport classifier says retryable (network, SMB, TLS, DNS drop mid-transfer) | FAILED, one retry row (this row sits **before** the PARTIAL row, otherwise an SMB flap would end PARTIAL and never retry) |
| 11a | Exit 1 or 6 and the transport fault is a fatal class (CLD-03..07, NAS-03, DST-11) (ER-04) | FAILED, never PARTIAL, never retried |
| 12 | Exit 4 or 5, or (exit 1/6 with stats errors > 0, not fatal) | PARTIAL, reason `errors` `AAM-RUN-02` |
| 13 | Anything else (exit 2, 8, 1/6 without stats, unknown codes) | FAILED `AAM-TOOL-04` |

There is no exit-9 row: we do not pass `--error-on-no-transfer`.

**Stall detector (R3):** two independent trips, both end in a Job Object kill and FAILED `AAM-TOOL-02` (F10), with a normal transport retry:
- **Progress stall:** bytes, checks, transfers and deletes unchanged across `StallMinutes` = 30 consecutive stats lines (`--stats 1m`).
- **No-output stall:** no log line of any kind for `jobs.no_output_minutes` (config key, default 15, bounds 5..120): a hung rclone that stops even its stats lines is caught by wall clock, not only by line counting (SPK-24).

Each step also has a wall limit (constants): lsjson/cat 5 min, size 60 min, dry-run 60 min, **check = `max(remaining budget, 10 min)` capped at `deadline_at` + 30 min** (ER-12).

---

## 7. Business rules

### 7.1 Passes (`core/fy`, pure)

- **`whole_drive`:** one pass. It always excludes `$RECYCLE.BIN/**`, `System Volume Information/**`, `pagefile.sys`, `hiberfil.sys`, `swapfile.sys` and `DumpStack.log.tmp`.
- **`fy`:** source and targets are parent folders, and the FY comes from the IST date (April 1 boundary). Passes in this order:
  1. **current**, always;
  2. **previous** (OD1, per target): see the final-run rule below;
  3. **next**, from `overlap_activate_on` through 03-31.
- **Previous-FY final-run rule (OD1, DECIDED).** The state lives in `settings.fy_state:<target>:<fy>`: `active`, then `held`, then `retired`.
  - **Active:** from April 1 the previous FY is an expected pass of every backup occurrence (scheduled, catch-up and retry), so failures retry with the normal rules (deferral: no mail for a self-healed blip).
  - **Retirement:** it stays active until it has one good run (`status.IsGood`: SUCCESS, COPY_ONLY or LOCKED_FILES) with `started_at >= fy_active_since` (April 1 00:00 IST, or the moment of `extend_final`, E-07: after a reopen an old good run must not retire the FY again at once). Then the state becomes `retired` (and `fy_retired_at` is written), with no mail and no human action. **OWNER-CONFIRM OQ-1 (E-01):** counting LOCKED_FILES as the final run leaves a file locked on that run unprotected for that FY (the retired-FY watch looks at mtime, so it cannot see it). The plan follows OD1 (it counts); the retirement line in the weekly report lists the locked paths of the retiring run. The alternative is to retire on LOCKED_FILES only if those paths were copied by an earlier run of the same FY.
  - **Effective state on first use (R3):** `fy_state:<t>:<fy>` is read; if absent it is derived once and **written at that moment** (state, `fy_active_since`, `final_deadline`, and for an install floor also `fy_retired_at`), so the implicit retire at install leaves the same trace as an explicit one. If `installed_at` is later than April 1 of the current FY the previous FY is `retired` at once.
  - **Deadline:** `maintenance` (clock check OK) finds `today > old_year_deadline` (or the extended date) and no good final run. It then sets the state to `held`, sends **one** CRITICAL mail (ACTION kind, subject `[AAM CRITICAL]`, incident `final:<target>:<fy>`, no repeats) and opens H19. A held FY is **not** an expected pass, so no automatic retries happen, and it is **not retired**.
  - **H19 resolution:** `extend_final` sets the deadline to max(deadline, today) + 7 days, the state back to `active` and `fy_active_since` to now; a second expiry sends one new CRITICAL. `extend_final` and `retire_folder` are accepted **only for the previous FY** (`Prev(fy.Of(now))`); otherwise they are refused with no row (ER-13). All decision effects are applied by one function, `runner.ApplyDecision`, which the dashboard and the CLI call; the store only inserts rows (ER-09). `retire_folder` writes a RETIRED row (reason `accepted`) and sets the state to `retired`.
  - **G1 consistency (R3):** a previous-FY source that is **missing** gives FAILED `AAM-SRC-01` (previous-FY folders are never created); one that is **empty** while the destination has files gives BLOCKED `AAM-SRC-03` (H3). Neither is retired automatically; the run is not good and the deadline rule applies. "Retire this folder (keep the backup)" (`retire_folder`) is available at any time and never deletes anything.
  - **Install floor:** if `installed_at` is after April 1 of the current FY, the previous FY starts as `retired` (it was never this install's current FY).
  - **F01/F02 consistency:** the expected-pass set of an occurrence is fixed when its QUEUED rows are written (§6.3). A pass that is `held` or `retired` at that moment gets no row. Satisfaction compares against the rows written, so a state change mid-occurrence cannot leave an occurrence unsatisfied or re-fire it.
- **Folder creation (R3, E-13):** `maintenance` creates the next-FY source folder and `README_FY.txt` on the activation day; the **`guards` phase creates a missing current or next folder before G1 runs** (otherwise G1 would fail AAM-SRC-01 on a folder we are allowed to create). It refuses to create through an existing reparse point or junction. This needs create-folder rights on the source **parent** only (F34, §12). FY folders on the target are created by rclone. A just-created folder has no real file, so G1 gives "nothing to do" (empty destination) or BLOCKED (destination has files).
- **Retired-FY watch** (H18): the weekly audit lists each retired FY source folder by mtime only (no hashing) and raises one WARNING if anything changed after its retirement date.
- **Marker:** `.AAM_TARGET_MOUNTED` sits at the target **root** and contains `{"marker_id":"<uuid>","created":"..."}`. (R3, E-15) It is excluded from the **tree commands** (size, dry-run, sync, copy, check) and from G1, **not** from `lsjson`, `cat` or `copyto` (an exclude there would hide or refuse the marker itself). One function, `rclone.MarkerPath(kind, root)`, builds the marker path (`/` separator for GCS, `\` for a NAS path); the marker write passes `--gcs-no-check-bucket` for GCS (ER-05, SPK-12).

### 7.2 Guards (`guard.Decide`, pure; a missing measurement means FAILED)

| Guard | Rule | Result |
|---|---|---|
| G1 source has a real file | Walk until the first regular file (junctions skipped; system names, marker and placeholder ignored). No file **and** the destination has files. | BLOCKED `AAM-SRC-03` (resolution: fix the drive, or `retire_folder`). No file and empty destination: SUCCESS (`nothing_to_do`) with nothing done. Source folder missing: FAILED `AAM-SRC-01`; not listable: FAILED `AAM-SRC-02`. (R3, CL3 dropped part: no first-byte probe, unreadable files surface as rclone errors.) |
| Target guard (G4 + G5 merged) | Destination is this machine or loopback | BLOCKED `AAM-DST-07` |
| | Marker missing, destination empty, **no adopted id** for this target, **and the target is flagged `first_run` by setup** (R3) | write the marker, adopt its id and set `baseline_since` (automatic first use, H7). Without the `first_run` flag (config-typed name, never had a baseline row): BLOCKED `AAM-DST-09`, button "Use this as the backup target". A probe exit 3 (root missing) is treated the same way |
| | Marker present, **no adopted id** yet (fresh DB, restored DB, new install over an existing backup) | adopt the marker id it carries (decision kind `read` semantics), PASS |
| | Marker missing, destination empty, an adopted id exists (for example a new bucket after a config change) | BLOCKED `AAM-DST-09` |
| | Marker missing, destination populated | BLOCKED `AAM-DST-10` |
| | Marker id ≠ `settings.adopted_marker_id[target]` | BLOCKED `AAM-DST-08` |
| G3 mass delete | (R3, E-12, E-21, ER-01) `real` = planned delete lines of the dry-run run with `--track-renames` (a rename is a **move**, not a delete); `moves` = planned move lines. `already` = deletions made by earlier rows of the same (occurrence, fy). `allowance = min(max_delete_files, max(min_delete_floor_files, floor((dest + already) × max_delete_percent / 100))) − already`, floored at 0 (v1 formula, cumulative across retries). `real <= allowance`: SYNC. **`--max-delete N` = `allowance + moves` on cloud** (the real cloud transfer has no `--track-renames`, so a folder rename becomes copy + delete and would otherwise trip the backstop) **and `allowance` on the NAS**, so the real command can never delete more real files than G3 allowed. **OWNER-CONFIRM (ER-01)**: this formula is stricter than rev 2's `expected + allowance`; the plan follows it until the owner answers. | over the limit with a valid `allow_deletes` decision whose `remaining_cap = cap − deletions made under it` is ≥ `real`: SYNC with `--max-delete = remaining_cap + moves` (cloud) / `remaining_cap` (NAS), `runs.decision_id` set. Otherwise **COPY_ONLY** (`rclone copy`, no deletions) + ACTION. Cannot measure: FAILED `AAM-DEL-02` |

G2 (source shrink) is dropped (baseline; see §20.2). The adopted marker id lives in `settings`, not in run rows, so the DB is not a safety dependency and can be auto-restored. (R3, ER-08) Target-guard incident keys use fy `-` (target-wide); G1 and G3 incidents are per FY.

**Decisions**, four kinds, each created by an admin session and scoped to (target, fy):

| Kind | Effect | Lifetime |
|---|---|---|
| `allow_deletes` | Shows the newest planned count N. `cap = N + max(20, ceil(20 % of N))` (constants `DecisionToleranceFloor`, `DecisionTolerancePercent`, v1 `approvals.tolerance_percent`; F20). | Valid for 48 h (constant). Any run in that window may use it, and every run is capped by `--max-delete` = remaining cap (+ moves on cloud, ER-01). Marked USED when a SYNC run that used it ends good; CANCELLED if a run using it hit the backstop; EXPIRED by maintenance. No restore-to-open logic is needed (F27). |
| `adopt_target` | Writes or reads the marker and stores its id. | One use. |
| `retire_folder` | Marks the FY pass RETIRED (H3, H19), backup kept. | Until `extend_final` reopens it. |
| `extend_final` | Reactivates a held or retired previous FY for 7 days (H18, H19). | Until the deadline or a good final run. |

"Allow cleanup and run now" creates the decision and enqueues a manual backup.

### 7.3 rclone flags (constants; v1 parity unless a reason is given; verify every flag with `rclone help flags` on the pinned version at M0)

(R3, defect A) **`--ignore-case` is a FILTER flag** (it makes filter patterns case-insensitive) and does **not** make sync or check treat `A.txt` and `a.txt` as one file. The sync/check flag is **`--ignore-case-sync`**. Every rev 2 use of `--ignore-case` for NAS case-rename handling is replaced. M0 confirms the exact name and which commands (`sync`, `check`) honour it with `rclone help flags`; M3 re-tests the case-only rename on a **real SMB share** (SPK-03; the M0 local-NTFS result is inconclusive for the NAS leg, E-37).

| Flag | Where | Why |
|---|---|---|
| `--use-json-log --log-file <rundir>/<step>.rclone.jsonl --log-level INFO --stats 1m --stats-log-level NOTICE` | all | INFO is needed for the "Copied" lines (`copied.txt`) and the dry-run lines (F08) |
| `--retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s` | all | ride out short blips |
| `--max-duration <remaining> --cutoff-mode SOFT` | sync/copy | keep the occurrence budget without aborting uploads in flight (F21) |
| `--check-first` | sync/copy, both legs | v1 parity (E-14): decide all deletes and transfers before moving data |
| `--modify-window 2s --skip-links` | tree commands | FAT/SMB times; junctions on a whole-drive source |
| `--exclude /.AAM_TARGET_MOUNTED` + whole_drive excludes | tree commands only (size, dry-run, sync, copy, check; **not** lsjson/cat/copyto, E-15) | |
| `--max-delete N` | sync | G3 backstop (§7.2 formula) |
| `--bwlimit <timetable>` | sync/copy | config per target (`seed_bwlimit` in first-upload state) |
| `--transfers 4 --checkers 8 --fast-list --gcs-no-check-bucket --gcs-storage-class STANDARD --buffer-size 64M` | GCS | v1; no bucket creation rights needed |
| `--track-renames` on the **dry-run** (cloud and NAS) | dry-run | so renames are counted as moves, not deletes (E-12); never on a cloud transfer or any `copy` |
| no `--track-renames`, no `--backup-dir` | GCS | Copy+Delete trips `--max-delete`; native Object Versioning + `gcs_lifecycle.json` (ARCHIVE >= 365 d only) |
| `--transfers 4 --checkers 4 --ignore-case-sync --track-renames` (sync only, never copy) `--delete-after --create-empty-src-dirs` | NAS | **`--ignore-case-sync`** (R3, A): on a case-insensitive SMB share, a case-only rename would otherwise copy and then delete the same file (F03). `--create-empty-src-dirs` is v1 parity (E-14). A case-sensitive Linux NAS keeps v1 behaviour (UNVERIFIED; `doctor` notes it). On the NAS `--track-renames` + `--backup-dir` + `--delete-after` interplay and whether moves count toward `--max-delete` is spike SPK-10 |
| `--backup-dir <nas parent>/_versions/<YYYY-MM-DD_HHmm>_<FY>` (whole_drive: `<stamp>`) | NAS sync and copy | sibling of the mirror root; the FY in the name prevents collisions (F12). `--backup-dir` must not overlap the destination, so in `whole_drive` mode `nas.path` needs at least one folder below the share (E-23), and **the service account needs write access to that parent folder** (documented; `doctor` has a row for it) |
| no `--error-on-no-transfer`; no partial sweep (rclone's partial leftovers are extras, which the next sync moves to `_versions`) | all | F21, F30 |

### 7.4 Verification

- **Daily, cloud:** `rclone check <src> <dst> --one-way --size-only --combined diff.txt`.
- **Daily, NAS:** `rclone check --one-way --ignore-case-sync --files-from-raw copied.txt` with MD5 (R3, A; SPK-17 proves `--files-from-raw` on a UNC path and that paths in `copied.txt` are relative to the source folder). Skipped when nothing was copied. An empty `copied.txt` while stats show transfers > 0 is a measurement failure.
- **AF-12 for both:** a difference whose source mtime is `>= sync_started_at` counts as changed during the run. Locked paths are excluded.
- **Weekly audit:** passes are the active current, previous and next FY. One NAS wake serves all passes, with a shutdown afterwards only if `nas_woken_by_us` (and `shutdown_after_backup`). Full `rclone check` with hashes (`--ignore-case-sync` on the NAS). **(R3) The full two-way check runs only when the newest backup row of (target, fy) is good, mode SYNC and not `deletes_held`; every other case (COPY_ONLY, LOCKED_FILES, PARTIAL, FAILED, errors) runs `--one-way`** (F13, ER-12), because destination extras are then expected. An audit incident closes per audit occurrence: FAILED beats INCOMPLETE beats close (ER-12). Verdicts: VERIFIED, PENDING_BACKUP (each difference has a source mtime after the last good run's start), AUDIT_INCOMPLETE (transport classifier), AUDIT_FAILED. Then the retired-FY watch (§7.1).

### 7.5 Notifications (single path)

- **Event kinds:** ACTION, WARNING, RESOLVED, REPORT, INFO (CRITICAL is merged into ACTION; the most severe ACTION mails, such as H19 and the crash loop, carry the subject prefix `[AAM CRITICAL]`). `incident_key = <area>:<target>[:<fy>]:<code>`. Escalation from WARNING to ACTION sends at once.
- **Deferral (F15):** the event is recorded at once. If an automatic follow-up is queued for the same occurrence (transport retry, re-run after crash, catch-up, next first-upload session), the mail is held. It is sent only if the follow-up ends non-good, does not start within `RetryAfter` + 2 h, or the crash-loop guard trips. Self-healed blips send nothing, and no RESOLVED is sent for an incident that never mailed.
- **Repeats (constants):** failures every 12 h. Decision-needed (G1, G3/COPY_ONLY, target guard) at 1, 3 and 7 days, then weekly, and listed in the weekly report (F29 + razor).
- **Closing (F06):** `status.ClosesIncident(kind, status, mode)`. A COPY_ONLY incident closes only on a SYNC-mode good run. A BLOCKED incident closes only when the same guard passes. A FAILED incident closes on any good run. One FY never closes another FY's incident. RESOLVED is threaded with `In-Reply-To`.
- **Locked files:** a path locked on 7 consecutive runs, or never copied at all, raises ACTION `locked:<target>:<path hash>`: "X has not been backed up for N days: close Tally before 18:00 or ask us about VSS". It closes when the file copies. This is computed from the last 7 runs' `detail_json` (pure).
- **Overdue** (watchdog) is skipped while the target has an open **ACTION** incident that has a repeat cadence (failure repeats, decision reminders): the owner is already being reminded (F28). **(R3) A WARNING never suppresses overdue.** Incident records also carry `class`, `target`, `fy`, `guard`, `job`, `critical`, `followup_run_id`, `last_run_id`, `close_note` (E-08, ER-10) so the closing, deferral and watchdog rules never classify by key prefix. Closed incidents, terminal decisions and `config_changes` are purged after 90 days; open ones never (ER-10).
- **Recipients and body:** `alerts` and `reports` lists, each falling back to the other if empty. The body is the 4-part fault template plus a dashboard link (`dashboard.public_url`, defaulting to `https://<MACHINE>:8443`, or the IP if the name does not resolve). **Alert mails have no attachments**; reports attach CSV (and PDF from M7).
- **Gmail:** `sender` must equal `smtp_username` (validated). `set-secret` strips spaces from the app password. Reply 535 is permanent: stored FAILED, dashboard banner "mail is not working: create a new app password", Event Log 2100. The SMTP reply code is stored with each notification so `AAM-MAIL-01` (credentials) and `AAM-MAIL-02` can be told apart. Gmail requires 2-Step Verification for app passwords (client onboarding dependency, §2 D10).
- **Reports (R3):** the weekly period runs from the previous report's run time to this report's run time (so Monday 01:00's night is always inside a period); reports with no recipients record `NO_RECIPIENTS` once per report, not once per recipient list.
- **Event Log:** every ACTION and every run end (IDs in §11). **`last_good_alerts.json`:** SMTP settings and recipients (password still DPAPI-encrypted), rewritten on each valid config load and used only by the watchdog.
- **`healthcheck_url`:** GET `<url>/start` at job start, and `<url>` or `<url>/fail` at the end of each backup job (default per OD5).
- **Onboarding text:** "If you do not get Monday's weekly report, call us."

### 7.6 Watchdog (`aam.exe watchdog`, SYSTEM, exits in < 60 s)

0. If `run\maintenance.flag` exists and is less than 2 h old, do nothing (F16).
1. Service STOPPED with start type auto: start it (at most 3 per hour, then ACTION). STOP_PENDING for more than 10 min: kill the process (the Job Object takes rclone with it).
2. Heartbeat older than **30 min** (OD4), or missing, on `HeartbeatMissingRuns` = 2 consecutive watchdog runs (counter kept in `run\watchdog_state.json`, R3): kill the process whatever the lock state (the tick never waits on jobs, so a stale heartbeat means a wedged process; a kill equals a power cut), then WARNING.
3. Overdue: each enabled target whose last good run is older than its period + `max_hours` + 2 h raises ACTION `stale:<target>`. Skipped while an ACTION incident with a repeat cadence is open for the target (WARNINGs never suppress, R3) or the target is in first-upload state (OWNER-CONFIRM GAP-4).
4. Fallback: if config or DB do not open, send ACTION through `last_good_alerts.json`, with the cooldown kept in `run\watchdog_state.json`. **(R3)** The fallback mail uses `Options{Timeout ≈ 15 s, Attempts 1}` so the whole run stays inside `WatchdogMaxRuntime` = 60 s. The watchdog opens the DB in a write-capable tool mode when it must record incidents (a read-only open could not write them). Watchdog ACTIONs are mailed at once and never deferred (there is no queued follow-up to wait for), and they write Event Log 3000.

---

## 8. Config (`config.toml`, schema_version 1, about 27 keys; the full key table with types, bounds and hot/restart behaviour is `plan/03 s8.1`)

```toml
schema_version = 1
firm_name = "AAM Associates"

[source]
mode = "fy"                          # "fy" | "whole_drive"
path = 'E:\Data'

[fy]
overlap_activate_on = "12-31"        # MM-DD
old_year_deadline = "04-30"          # OD1: MM-DD, 04-02..06-30; final good run of the previous FY must exist by then

[cloud]                              # fixed name; exactly one GCS target
bucket = "aam-backup"
prefix = "Data"
schedule = "daily 18:00"
max_hours = 6
bwlimit = "08:00,4M 20:00,off"       # rclone timetable; "" = unlimited
seed_bwlimit = "08:00,2M 20:00,off"  # R3: used instead of bwlimit while the target is in first-upload state (OWNER-CONFIRM GAP-4)

[nas]                                # optional
path = '\\192.168.1.20\backup\Data'
username = 'NAS\aambackup'           # OD3: "" = service account; set when the NAS needs its own user
schedule = "daily 01:00"
max_hours = 4
bwlimit = ""
versions_retention_days = 90         # 7..3650
wol = { enabled = true, mac = "00:11:22:33:44:55", broadcast = "192.168.1.255" }   # filled by setup
shutdown_after_backup = true         # always only-if-woken

[guards]
max_delete_files = 500               # 0..1e8
max_delete_percent = 10              # 0..100
min_delete_floor_files = 20          # 0..1e5

[jobs]
weekly_audit = "weekly sun 06:00"
audit_max_hours = 8
no_output_minutes = 15               # R3: kill an rclone step that writes no log line for this long (5..120)
weekly_report = true
monthly_report = true

[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587                      # STARTTLS always; 465 (implicit TLS) is rejected with a clear message (R3)
smtp_username = "aam.alerts.firm@gmail.com"
sender = "aam.alerts.firm@gmail.com" # must equal smtp_username
alerts = ["it@firm.in"]
reports = ["partner@firm.in"]
healthcheck_url = "https://hc-ping.com/<uuid>"   # OD5: on for managed clients (set by the wizard)

[dashboard]
listen = "0.0.0.0:8443"
public_url = ""                      # "" = https://<MACHINE>:8443
```

**Secrets** go in `secrets.dpapi`: one DPAPI machine-scope JSON blob holding `smtp_password`, `gcs_key_json`, `nas_password` and `session_key`. They are set by setup, `aam set-secret` or the admin Settings page. A plain password in `config.toml` makes the service refuse to start (exit 5, Event Log 1900). **Config save order (R3, ER-06):** write the `config_changes` DB row first, then the atomic rename (`config.toml.tmp` fsync, copy of the old file to `config.toml.bak`, rename); if the rename fails append a second row `rename_failed`. History may show an unapplied change but never hides an applied one. The secrets file is a **DPAPI machine-scope blob, protected by the ACL on `secrets.dpapi`** (§12): any local account could decrypt the bytes, so the ACL is the control, not the encryption.

**Password hashes** live in DB `settings`: `admin_hash` (required) and `viewer_hash` (optional; when unset, viewing also uses the admin password).

### 8.1 Code constants (former keys)

| Constant | Value |
|---|---|
| Transfers/checkers | 4/8 cloud, 4/4 NAS |
| `MinFreeGB` (NAS) | 5 |
| WakeTimeout / StabilityWait | 900 s / 90 s |
| ShutdownDelay | 60 s |
| `DecisionTTL` | 48 h |
| `DecisionTolerance` | 20 % (floor 20) |
| `RetryAfter` | 30 min |
| `StallMinutes` | 30 |
| `StepLimitCheckMin` / `HardKillGrace` | 10 min / 30 min (R3) |
| `HeartbeatMissingRuns` | 2 (R3) |
| `WatchdogMaxRuntime` | 60 s; fallback mail Timeout ≈ 15 s, 1 attempt (R3) |
| `CrashLoopAbandons` | 2 (reason `crash` only, R3) |
| `ExtendFinalDays` | 7 |
| `FirstUploadSessionHours` | 10 |
| Failure repeat | 12 h |
| Decision reminders | 1/3/7 days, then weekly |
| Report schedules | Mon 08:00, 1st 08:30 |
| Maintenance | daily 06:00 |
| Retention | 90 d (never purges the newest good row per (target, fy); also closed incidents, terminal decisions, `config_changes`; open incidents and OPEN decisions never) |
| Full constant table | `plan/03 s9` (owner of names and values) |
| Overdue grace | 2 h |
| Session / admin freshness | 12 h / 30 min |
| Clock skew limit | 10 min |
| DB backups kept | 7 |

---

## 9. Failure-first behaviour

| Failure | Behaviour | Data risk handling |
|---|---|---|
| Power loss or crash mid-transfer | RUNNING → ABANDONED (phase kept); one `retry/after_crash` row; mail deferred (§7.5) | GCS uploads are atomic; NAS partials are extras removed next sync; DB is WAL with `synchronous=FULL` on the writer |
| Crash loop | Second ABANDONED for the same (occurrence, fy): no third run, ACTION | fail closed |
| Server off at the scheduled time | Catch up once + one MISSED row for the older gaps; mail deferred to the catch-up result | none |
| Crash between passes | The remaining QUEUED pass rows run after restart (F02) | the current FY runs first |
| Clock off in **either** direction: > 10 min vs the `Date` header of `HEAD https://storage.googleapis.com` [+rule CL7/R2]. Offline fallback: now < max(`started_at`) − 5 min, or (for FY activation/retirement only) now > max(`started_at`) + 8 days. (R3, P) A certificate error from Google (not yet valid or expired) is a **SKEWED** verdict (the machine clock is the likely cause), not "offline". Go does not read the WinHTTP/IE proxy, so a proxied site configures the proxy via environment or the doc says so | FAILED `AAM-CLK-03`; `maintenance` also skips FY actions on SKEWED **and UNVERIFIED** (EC-CLK-1, OWNER-CONFIRM, fail closed); ACTION (H17) | no wrong-FY pass, activation or retirement |
| Runtime disk full | FAILED before the transfer; a run whose row cannot be written never starts | no unrecorded transfers |
| NAS full | FAILED `AAM-DST-11` with the numbers | none |
| SMB flap | rclone retries → FAILED (transport) → one retry row after 30 min with every guard re-measured; mail only if it fails again | `--max-delete` / COPY_ONLY still apply |
| NAS does not wake | FAILED `AAM-NAS-02`; no shutdown | none |
| Error 1219 | Cancel the connection, retry once, then FAILED | none |
| rclone hang | progress stall or step limit → kill → FAILED `AAM-TOOL-02` | as for a crash |
| rclone version mismatch | FAILED `AAM-TOOL-01` | parsing is only trusted for the pinned version |
| GCS auth, quota or account fatal (exit 7 without max-delete) | FAILED, not retried, ACTION | none |
| First night of a new FY prefix | `size` exit 3 with a verified marker counts as 0 (F17) | none |
| Source drive missing | FAILED `AAM-SRC-01` | none |
| Source empty | G1 BLOCKED (previous FY: then the deadline rule, H19) | no deletions |
| Previous FY final run keeps failing | normal retries every night until `old_year_deadline`; then one CRITICAL + H19, pass held | never retired silently |
| Ransomware mass delete/rename | renames are counted by rclone as moves, not deletes; real deletes over the limit → COPY_ONLY + ACTION | old versions in `_versions` and GCS noncurrent versions (restore proven at M2; key role `roles/storage.objectAdmin` on the bucket only). **Accepted-risk note (R3):** `objectAdmin` can delete objects **and noncurrent versions**, so a stolen service-account key (or a compromised server) could destroy the cloud history. The role is kept (least privilege that still works without bucket-level rights); the mitigation is key custody (DPAPI + ACL, §12) and the owner's accepted-risk ruling on ransomware. Not changed here. |
| Wrong NAS or bucket | target guard BLOCKED | nothing written |
| Case-only rename on source | NAS `--ignore-case-sync` (F03, R3 A; re-tested on a real SMB share, SPK-03) | no loss |
| Very long paths (> 260 chars) | rclone handles long local and UNC paths itself; our own Go walks (G1, folder creation) must use extended-length (`\\?\`) paths. SMB sessions: the `WNetAddConnection2W` session must be visible to the rclone child (same logon session, SPK-26) | an unreadable path surfaces as an rclone error, never a silent skip |
| `config.toml` corrupt | Service exits, Event Log 1900; the watchdog mails via `last_good_alerts.json` | fail closed |
| `aam.db` corrupt | Auto-restore the newest good daily backup + WARNING; none opens → refuse + ACTION | guard state is in `settings` (restored with the backup; marker ids also re-readable from the targets via `adopt_target`) |
| Gmail 535 | FAILED stored, banner, Event Log 2100, healthcheck still signals | none |
| Service hung | watchdog rule 2 | as for a crash |
| Upgrade mid-run | "Install now" → stop = power cut, retry reason `upgrade` | none |
| Locked files every night | LOCKED_FILES (good, amber); 7 nights → ACTION per path (§7.5); VSS deferred | owner-accepted risk, now visible |

---

## 10. Persistence, versioning, upgrade

### 10.1 Schema (`001_init.sql`)

(R3: this section now matches `plan/03 s3`, which owns the full column list, types, nullability and indexes; any difference is a bug in this summary. Rev 2's shorter schema is replaced.)

```sql
CREATE TABLE runs (
  id INTEGER PRIMARY KEY, job TEXT NOT NULL, target TEXT NOT NULL DEFAULT '', fy TEXT NOT NULL DEFAULT '',
  pass_order INTEGER NOT NULL DEFAULT 0,                              -- E-04: 0 current, 1 previous, 2 next
  trigger TEXT NOT NULL, reason TEXT,                                 -- trigger reason, retry rows only
  scheduled_for TEXT NOT NULL, enqueued_at TEXT NOT NULL, not_before TEXT, deadline_at TEXT,   -- E-04
  status TEXT NOT NULL, status_reason TEXT,                           -- E-05
  phase TEXT NOT NULL DEFAULT '', mode TEXT,
  started_at TEXT, sync_started_at TEXT, ended_at TEXT,
  boot_id TEXT, pid INTEGER, app_version TEXT NOT NULL, rclone_version TEXT,
  files_transferred INTEGER, bytes_transferred INTEGER, files_deleted INTEGER,
  planned_deletes INTEGER, dest_files INTEGER, errors INTEGER,
  fault_code TEXT, decision_id INTEGER,                               -- E-06
  run_dir TEXT, detail_json TEXT NOT NULL DEFAULT '{}'                -- verdicts, plan numbers, locked paths, deletes_held, progress
);
CREATE INDEX runs_occ  ON runs(job, target, scheduled_for);
CREATE INDEX runs_good ON runs(target, fy, status, started_at);
CREATE INDEX runs_open ON runs(status, not_before, id) WHERE status IN ('QUEUED','RUNNING');
CREATE TABLE decisions (id INTEGER PRIMARY KEY, kind TEXT NOT NULL, target TEXT NOT NULL, fy TEXT NOT NULL DEFAULT '',
  params_json TEXT NOT NULL, created_by TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT,
  state TEXT NOT NULL, used_run_id INTEGER);          -- OPEN|USED|EXPIRED|CANCELLED
CREATE TABLE incidents (key TEXT PRIMARY KEY, class TEXT NOT NULL, kind TEXT NOT NULL, critical INTEGER NOT NULL DEFAULT 0,
  fault_code TEXT NOT NULL, target TEXT NOT NULL DEFAULT '', fy TEXT NOT NULL DEFAULT '', job TEXT NOT NULL DEFAULT '',  -- E-08, ER-10
  guard TEXT, opened_at TEXT NOT NULL, last_run_id INTEGER, first_mailed_at TEXT, last_sent_at TEXT,
  sends INTEGER NOT NULL DEFAULT 0, held_until TEXT, followup_run_id INTEGER,
  closed_at TEXT, close_note TEXT, root_message_id TEXT, detail_json TEXT NOT NULL DEFAULT '{}');
CREATE TABLE notifications (id INTEGER PRIMARY KEY, incident_key TEXT, kind TEXT NOT NULL, audience TEXT NOT NULL,
  subject TEXT NOT NULL, outcome TEXT NOT NULL,        -- SENT|HELD|FAILED_TEMP|FAILED_PERM|NO_RECIPIENTS|SUPPRESSED
  error TEXT, smtp_code INTEGER, message_id TEXT, run_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
  -- admin_hash, viewer_hash, installed_at, schedule_changed_at:<job>:<target>, adopted_marker_id:<target>,
  -- baseline_since:<target> (E-09), first_run flag (R3, setup-written; exact key in 03 s3.7),
  -- nas_woken_by_us (timestamp), nas_shutdown_fail_nights, min_reader_version (migration number, E-10),
  -- fy_state:<target>:<fy> (active|held|retired), final_deadline:<target>:<fy>, fy_active_since:<target>:<fy> (E-07),
  -- fy_retired_at:<target>:<fy>, mail_banner, clock_last, db_restored_from
CREATE TABLE config_changes (id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, diff_json TEXT NOT NULL);
```

- **Dropped from v1:** `file_entries` (rclone is the manifest). Audits are `runs` rows with `job=weekly_audit`.
- **Migrations:** forward-only and additive within a major version. Each migration sets `min_reader_version` (a migration number, raised only by a non-additive one), and a binary refuses to start (exit 6) if `min_reader_version` is greater than **its newest embedded migration number** (R3, E-10). The previous binary therefore runs on the new schema, and rollback works (F05).
- **Retention** never deletes the newest good row per (target, fy).

### 10.2 Config versioning

`schema_version` must be 1; anything else is refused. The first migration function is written when version 2 ships. Unknown keys are refused, and the error names the key and its line.

### 10.3 Upgrade and rollback (one design: razor + F05/F16/F37)

- **Upgrade, `aam install --upgrade`** (run by the installer):
  1. Write `run\maintenance.flag`, so the watchdog and the tick stand still.
  2. If `aam status --busy` is true (exit 10 and "busy until about HH:MM"; exit 0 = idle), ask **"A backup is running until about HH:MM. [Wait] [Install now]"**.
  3. Stop the service. (A rollback stop is a planned stop and does not count toward the crash-loop guard.)
  4. Rename the old binaries to `*.prev` and copy `config.toml` to `config.toml.bak`.
  5. Copy the new files and re-apply service, task, ACL and firewall settings (idempotent).
  6. Start the service (it migrates), then show `aam doctor --quick`. There is no automatic rollback: doctor can fail for environmental reasons.
  7. The flag is removed by a successful start, or ignored after 2 h.
- **Rollback, `aam rollback`:** flag, stop, restore the `*.prev` files (and `config.toml.bak` if the upgrade changed config), start.
- **rclone** changes only with our installer, a new pinned constant and re-recorded golden logs. Self-update is deferred.
- **Installer details (R3, Q):** the wizard runs `aam install --report <file>`; passwords are not cleared from the answers file before the NAS-03 re-run; the restricted ACLs are applied by an `aam` subcommand (not by an installer `icacls` call); the uninstaller can veto through `InitializeUninstall` while a heavy job runs; `[UninstallDelete]` removes staging and `.prev`; `SignedUninstaller=yes`. The Start-menu restore shortcut is the one defined by the restore spec (elevated, ER-02).

---

## 11. Observability

- **App log:** `logs\aam-YYYY-MM-DD.jsonl`. Fields: `time level msg event run_id job target fy phase code`.
- **Run folder:** `run_logs\<date>\<HHmm>_<job>_<target>[_<fy>]_<id>\` holding `run.jsonl`, `<step>.rclone.jsonl`, `commands.jsonl` (argv with secrets redacted, exit code, duration), `diff.txt` and `copied.txt`. Retention is 90 days. Files are zipped only inside `support-bundle`.
- **Event Log IDs (frozen at M0 in `plan/03 s12`):** (R3, N) the generic Event Log message file only renders IDs 1-1000, so the numbers below are the **meanings** and the rev 2 values; `plan/03 s12` and the winsys spec own the final numeric IDs, which are renumbered into 1-1000 before M0. Other places in this document that quote 1900, 1901, 2100 or 3000 mean "the Event Log entry for config invalid / DB unrecoverable / mail failed / watchdog action".

| ID | Meaning |
|---|---|
| 1000 / 1001 | service start / stop |
| 1900 | config invalid |
| 1901 | DB unrecoverable or reader version refused (exit 7 / exit 6) |
| 2000 | run good |
| 2001 | attention (COPY_ONLY, LOCKED_FILES, PARTIAL) |
| 2002 | failed |
| 2003 | blocked |
| 2100 | mail failed |
| 3000 | watchdog action |

- **Dashboard:**
  - Hero "Am I protected?" per target and FY: data age vs target, first-upload progress.
  - 30-night strip.
  - Open decisions (buttons: Allow cleanup / Use this as the backup target / Retire this folder).
  - Running phase + progress.
  - Mail-failure banner.
  - Restore page (H12).
  - Report downloads.
- **`GET /health`** (no auth): `{"service":"ok","heartbeat_age_s":N,"db":"ok"}`.
- **`aam support-bundle`:** a zip with config (secrets redacted, including JSON-escaped PEM keys), the last 7 days of logs, the last 10 run folders, doctor output and versions. It opens the DB read-only (never triggers auto-restore). **Client file names appear in logs and diffs and are therefore in the bundle**: the command prints a notice saying so. Bundles are never attached to alert mails.

---

## 12. Security

- **Service identity (OD2, DECIDED):** a dedicated local account `.\AamBackupSvc`, created by `aam install`.
  - Random 32-character password, `PasswordNeverExpires`.
  - Rights via `LsaAddAccountRights`: `SeServiceLogonRight` and `SeBackupPrivilege`.
  - Modify on `C:\ProgramData\AAM`; create-folder on the source parent only.
  - The wizard can use an existing domain account instead.
  - **(R3, B) Backup semantics are NOT proven.** The spike (rclone v1.74.2 copying an ACL-denied file) ran as an **administrator**, so it proves nothing about `.\AamBackupSvc`. rclone does not enable `SeBackupPrivilege` itself; a privilege granted through `LsaAddAccountRights` is only *present* in the token, not *enabled*. The service therefore calls `winsys.EnablePrivilege("SeBackupPrivilege")` (`AdjustTokenPrivileges`) before it spawns rclone, and the child inherits the enabled privilege. **SPK-11 must pass when run as `.\AamBackupSvc`** (M3, mandatory, OD2) before backup semantics is claimed anywhere. Any fallback that would rewrite ACLs on client data needs the owner's explicit go. Even with the privilege, exclusive Win32 file locks (Tally, SQL, PST) are not bypassed: only ACL blocks.
- **ACLs:** `C:\ProgramData\AAM` is Full for SYSTEM and Administrators (+ Modify for the service account if used), inheritance removed; each ACL is built by granting first, then removing inheritance, with accounts resolved to SIDs. `C:\Program Files\AAM` is read-only for the service. The cert private key is readable by the service identity only. **`secrets.dpapi` is readable only by SYSTEM, Administrators and the service account** (a test proves that a non-admin user cannot open it).
- **Secrets (R3, C):** DPAPI **machine scope** (`CRYPTPROTECT_LOCAL_MACHINE`), so the SYSTEM watchdog can decrypt. **A machine-scope blob can be decrypted by ANY local account that can read the file**; DPAPI adds no access control here. **The ACL on `secrets.dpapi` is the only control.** A local administrator can always decrypt; that is accepted. The GCS key goes to rclone only via env (`RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS`), never to disk, and gets **`roles/storage.objectAdmin` on this bucket only**. With that role it cannot change versioning, lifecycle or soft-delete settings, and (R3, G) it also cannot read them (`storage.buckets.get` is not in the role), so `doctor` shows INFO "cannot verify with this key; check in the Cloud Console" and the M2 runbook checks them once by hand. The NAS password goes to `WNetAddConnection2W`, never into an argv.
- **TLS:** on first start the service generates one self-signed ECDSA P-256 cert (SAN = computer name, FQDN, current IPv4 addresses), valid 10 years, in `tls\`. It is regenerated only if missing, unreadable or expired (not on an IP change, which would warn every browser again). There is no CA, no export, no renewal and **no HSTS**. The wizard's last screen says: "Your browser will warn once. Click Advanced, then Continue." `doctor` recommends a fixed IP or DHCP reservation. How long a browser remembers the exception is UNVERIFIED; if it forgets, the user sees the same one click again. **(R3, J, OWNER-CONFIRM)** Apple platforms (Safari, iOS, macOS) reject server certificates valid for more than about 398 days when they are trusted through the system store, and may not persist a click-through exception for them (UNVERIFIED, SPK-15 includes Safari). The owner decision OWN-TLS (10 years, no renewal) is kept as the default; if SPK-15 shows a problem the fallback is a ≤ 397-day certificate that `maintenance` regenerates 30 days before expiry (the service already regenerates a missing, unreadable or expired certificate), which costs one more click per year.
- **Auth:**
  - Admin password (required) and viewer password (optional), Argon2id m=64 MiB, t=3, p=2.
  - HMAC cookie (D7) with `Secure; HttpOnly; SameSite=Lax`.
  - Admin actions (decisions, settings, run now, secrets) need `admin_at` less than 30 min old.
  - CSRF: `CrossOriginProtection` + SameSite. Login: global 1 s delay after a failure, taken outside the mutex (R3).
  - No admin hash means a "not set up" page (fail closed).
  - **(R3, J)** A stale admin session (older than 30 min) on a form POST redirects to the password prompt and **preserves the submitted form** (re-posted after re-authentication, or the loss is shown with a flash message and a redirect back). The Content-Security-Policy forbids inline `style=` attributes, so templates use classes in `app.css` only.
- **Restore and doctor (R3, R, G):** the default restore folder `C:\Restored` is created with a restricted ACL (it must not inherit Users:RX from `C:\`); source and NAS paths are checked for containment case-insensitively, normalised and symlink-aware; a deferred NAS disconnect also runs on Ctrl+C and console close. `doctor` is read-only **except for one explicitly named probe object** (`.aam-install-probe`, the same name setup uses): it never writes anything else. An `objectAdmin` key cannot call `buckets.get`, so the doctor row for bucket versioning and soft-delete is **INFO "cannot verify with this key; check in the Cloud Console"**, not a failure (SPK-14).
- **Test seams** (`AAM_FAKE_NOW`, a tool-path override, a loopback-NAS allowance) exist only with `-tags testseams`.
- **Signing (R3, Q):** Authenticode SHA-256 (`signtool ... /fd sha256 /td sha256` with an RFC 3161 timestamp) on `aam.exe`, the setup program and the uninstaller. **`rclone.exe` is NOT re-signed**: re-signing changes its bytes and breaks the pinned SHA256 (SPK-01); the installer and `doctor` verify the hash and the upstream signature instead. WDSI submission per release; opt-in Defender exclusions. `govulncheck` in CI and a `THIRD_PARTY_LICENSES.txt`. (Resolves the 07 G-7 vs X-06 conflict.)

---

## 13. Frozen vs deferred

**Frozen** (on disk or crossing a process boundary):
- DB tables, columns and `settings` keys (additive changes only)
- config key names (schema 1)
- the marker file name and format
- the run-folder layout
- the status enum (§13.1)
- the Event Log IDs
- the HTTP paths `/health`, `/login`, `/status`, `/runs/{id}`, `/decisions`, `/trigger/{job}`
- the CLI verbs `install`, `uninstall`, `watchdog`, `run`, `doctor`, `status`

Other verbs (`restore`, `rollback`, `set-secret`, `set-password`, `decide`, `support-bundle`, `mail-test`, `version`) may change.

**CLI rules (R3, ER-02, ER-03):** every verb except `version` needs an elevated prompt (the data root's ACL is Administrators and SYSTEM only), so `doctor`, `status`, `restore`, `support-bundle` and `mail-test` also need elevation; not elevated = exit 3. Exit 2 = usage, 5 = config invalid, 6 = database newer than this binary (reader-version refusal), 7 = database unrecoverable. `aam run <job>` while the service runs inserts manual QUEUED rows and returns 0; if the same occurrence is already queued it exits 1 with "already queued"; with the service stopped it takes `backup.lock` and runs in the foreground (exit 4 if the lock is held). `aam status --busy`: exit 10 busy, 0 idle. Full verb table: `plan/03 s15`.

| Deferred | Where it plugs in | Trigger |
|---|---|---|
| S3/B2/Azure | new `Target` kind | a client asks |
| Second NAS or bucket | config v2 with a target list (migration written then) | a 2-site client |
| Guided restore web UI | `web` + `rclone lsjson` + `os.Root` | first real restore request |
| VSS for locked files | snapshot hook in `prepare`/`post` | a locked-files ACTION that the client cannot fix by closing the app |
| rclone crypt | target wraps its root in `:crypt:` | DPDP mandate |
| Bucket Lock / immutability | doctor + target option (conflicts with versioning) | owner revisits ransomware risk |
| M365 Graph mail | a second `send()` implementation | a client cannot use Gmail SMTP. Fact: Microsoft turns Basic-auth SMTP AUTH off by default from the end of December 2026, so M365 SMTP with a password is not an option; Graph/OAuth2 or a transactional relay would be needed |
| MSP multi-client view | healthcheck/webhook per install | 5+ clients |
| Self-update | `.prev` swap exists; add signed download | 10+ installs |
| HTMX/SSE | templates are partials | owner finds refresh too crude |
| Cron expressions | a 4th schedule shape | a schedule 3 shapes cannot express |
| Login lockout mail | – | evidence of brute force |

### 13.1 Status taxonomy (frozen)

| Status | Jobs | Category | Good (resets data age)? | Label |
|---|---|---|---|---|
| QUEUED, RUNNING | all | running | – | Waiting / Running |
| SUCCESS | all | ok | yes | Completed / No changes |
| COPY_ONLY | backup | attention | yes (deletions held) | Protected, cleanup waiting |
| LOCKED_FILES | backup | attention | yes (7-night ACTION per path) | Completed except N open files |
| PARTIAL | backup | attention | no | Partly done (time limit, first upload, errors) |
| BLOCKED | backup | action | no | Safety stop: decision needed |
| FAILED | all | action | no | Failed |
| CHECK_FAILED | backup | action | no | Copied, daily check failed |
| MISSED | backup, weekly_audit (light jobs write none, ER-11) | action | no | Did not run |
| ABANDONED | all | action | no | Interrupted |
| RETIRED | backup | idle | no | FY retired, backup kept |
| VERIFIED, PENDING_BACKUP | audit | ok | – | Verified / Newer files wait |
| AUDIT_INCOMPLETE | audit | attention | – | Audit could not finish |
| AUDIT_FAILED | audit | action | – | Audit found differences |

Status and target are separate columns, and nothing is classified by prefix (v1 D6). Every reader uses `status.IsGood`, `status.Category` and `status.ClosesIncident`.

---

## 14. Cut from the earlier GO docs and rev 1

See `V3_CHANGELOG.md` (one row per rev 1 to rev 2 cut, with its reason), §1 (rejected alternatives) and §20.2 (v1 features dropped, with reasons; R3 moved the list into this document).

---

## 15. Module specs and tests

| Module | Key behaviour | Tests |
|---|---|---|
| `config` | strict load; bounds; cross-field (wol mac, sender = username, schedule parse, path kinds, no plain secret, schedule-overlap warning) | every bound edge; Save/Load round-trip |
| `store` | pools, migrations, `min_reader_version`, auto-restore, retention keeps the newest good row | real SQLite in a temp dir; old-binary-on-new-schema; corrupt-DB restore |
| `status` | enum → category, good, ClosesIncident | exhaustive switch; COPY_ONLY never closes a G3 incident |
| `core/fy` (was `plan`) | passes (order current, prev, next), activation, retirement, implicit retire at install writes state, folder creation | every day of 3 calendar years (Mar 31, Apr 1, overlap day, `old_year_deadline` ± 1). Previous-FY final-run cases, per target: (a) good on the first night of April → retired, 0 mails; (b) good after failed nights and a transport retry → retired, no RESOLVED unless a mail was sent; (c) deadline reached → exactly one CRITICAL, state held, no pass row on the next occurrences, not retired; (d) extend → active, pass rows return, a good run retires it, a second expiry sends one new CRITICAL; (e) accept-and-retire → RETIRED row, no further pass rows; (f) reboot mid-retry → ABANDONED pass row + `after_crash` retry, the occurrence is satisfied only by the F02 rule, and the run still counts toward the final-run rule; plus install after April 1 → retired at install; previous-FY source missing → FAILED `AAM-SRC-01`, empty → G1 BLOCKED, neither retired; (g, R3) a FAILED/ABANDONED row healed by a later good retry counts as good (newest row per occurrence and FY); (h, R3) after `extend_final` an older good run does not retire the FY again |
| `sched` | Due, `(job,target)` keys, occurrence rows, floor, superseding, MISSED | property test with **both targets together** across random reboots and clock jumps: every occurrence and every pass runs or is MISSED exactly once (F01, F02); install day fires nothing early (F04) |
| `guard` | G1, target guard, G3 allowance and `--max-delete` formula (R3: no custom rename pairing), decisions (cap, remaining cap, TTL) | table per §7.2 row; cloud folder rename above the allowance still passes via `moves`; `already` across retries; mutation checks on every comparison |
| `rclone` | argv per §7.3, parser, classifier §6.5, stall | golden logs from `test_support/rclone_logs/` re-recorded on v1.76.0; exit 7 with and without max-delete; stall after 30 unchanged lines; fuzz the JSON line parser; real rclone local→local: `--max-delete`, `--backup-dir`, **case-only rename keeps the file with `--ignore-case-sync`** (F03, R3; the real SMB share test is SPK-03 at M3) |
| `nas` (was `target/smb`) | WoL, WNet/1219, free space, `nas_woken_by_us` with age check, shutdown + verify | fake dialer/WNet; Windows VM share (never this PC's loopback for shutdown) |
| `cloud` (was `target/gcs`) | named-remote env, missing prefix = 0 | fakerclone; real GCS on the trial box, test prefix only; **noncurrent-version restore proof** (M2) |
| `verify` | daily check, audit, AF-12, locked exclusion, `deletes_held` → one-way, retired-FY watch | tables incl. AF-12 boundaries |
| `runner` | phases, budget, retry rows, first-upload sessions, crash sweep | fakerclone scenario per §9 row |
| `notify` | incidents, deferral, repeats, closing, locked 7-night, Gmail 535 | SMTP sink; deferral: blip → 0 mails; crash → re-run good → 0 mails |
| `report` | model → HTML/CSV/PDF; an empty period still reports | golden HTML; PDF page count |
| `web` | routes × role, cookie invalidation, no refresh on forms | `httptest` |
| `watchdog` | flag, SCM, heartbeat, overdue (skip on open incident), fallback | fake SCM; sink |
| `setup`/`doctor` | idempotent steps; ARP MAC; non-Windows NAS → shutdown off; `secrets.dpapi` ACL (a non-admin user cannot read it, R3) | Windows VM (`-tags integration`) |

**Test infrastructure:**
- **Fakerclone:** a tiny Go program built **once per test binary** (`sync.Once`, unique temp path), scripted per test (exit code, JSON lines, sleep, hang, written files; its `times` state file is locked). It exists only in the testseams build. One fake winsys, available on every OS, serves unit tests and the fake-Windows tests (R3, T).
- **Real rclone** (vendored in `third_party/`) local→local runs in the normal `go test`.
- **Windows integration on a Server 2016 VM:** SCM, recovery, DPAPI as the service identity and as SYSTEM, Job Object kill, WNet, LSA, Event Log.
- **Livebox:** drives `aam run`, `aam watchdog`, `/health` and `/status`, and reads `aam.db` read-only.
- **Process (CLAUDE.md, binding):** an Opus test matrix per milestone (`docs/TESTMATRIX_<m>_<date>.md`); tests and code by different agents; mutation checks on guard, classifier, `Due`, `core/fy` and `ClosesIncident` at each review.

---

## 16. Build order (each milestone ships to the trial box)

| M | Delivers | Ships as |
|---|---|---|
| M0 | `cmd/aam`; config (cloud, whole_drive); store + migrations; status; rclone exec + classifier + flag table verified (`rclone help flags`, including `--ignore-case-sync`, `--check-first`, `--create-empty-src-dirs`); spikes: locked-file exit code, `size` on a missing prefix, named-remote env; `aam run backup --target cloud`; run folder; slog | manual CLI cloud backup |
| M1 | SCM service + `aam install` (service account + rights, OD2; recovery, delayed start); sched + tick + heartbeat; occurrences + pass rows; lock + sweep; catch-up/MISSED; plain ACTION mail via Gmail; watchdog task + `last_good_alerts.json`; **`healthcheck_url`**; maintenance.flag | **unattended nightly cloud backup** |
| M2 | G1 + target guard + G3 (rename-aware) + decisions (`aam decide`); COPY_ONLY; daily check + AF-12; incidents, deferral, repeats, RESOLVED; Event Log; clock check; doctor; **GCS noncurrent-version restore proven on a test prefix + runbook + key role check** | safe cloud leg |
| M3 | SMB target: WoL, WNet, free space, `--ignore-case-sync`, `_versions/<stamp>_<FY>` + purge, delta MD5, shutdown + `nas_woken_by_us`, transport retry; **first-upload state**; mandatory spikes: **SPK-11 backup semantics run as `.\AamBackupSvc` with `winsys.EnablePrivilege`** (OD2, R3), SPK-03 case rename on a real SMB share, SPK-26 session inheritance | both legs, whole_drive |
| M4 | FY mode: pass order, shared budget, activation, previous-FY final-run rule + deadline + H19 (`extend_final`, `retire_folder`), folder creation, per-FY incidents, calendar tests | the owner's FY folder layout |
| M5 | Dashboard: self-signed TLS, cookie auth, hero, strip, run detail, decision buttons, run now, Settings (secrets, Gmail password), Restore page | human events H3-H14 on the web |
| M6 | Weekly audit (4 verdicts, one-way on `deletes_held`, retired-FY watch); weekly/monthly HTML + CSV; locked-files 7-night ACTION; `aam restore` + Start-menu shortcut; support bundle | feature-complete minus PDF |
| M7 | PDF (maroto); Inno wizard (one password, ARP MAC, Gmail preset); signing; upgrade + rollback; 2-week livebox soak | client release |

Each milestone ends with: `go test ./...`, the VM integration suite, an Opus diff review with mutation checks, a box deploy, and an evidence note in the session doc.

**Test rig (R3, OWNER-CONFIRM):** who provisions and pays for the Windows Server 2016 VM and the NAS test rig (a Windows share, plus a non-Windows NAS if H16 is to be tested) is not decided. Without it M3, M5 (SPK-15) and M7 cannot pass. Safe default: the trial box and a VM the owner supplies; nothing in the plan assumes a specific provider.

---

## 17. Requirements traceability (v1 → v2)

Source: `REF_V1_FEATURE_INVENTORY.md`.

| v1 feature / module | Verdict | v2 |
|---|---|---|
| Prefect flows, `serve.py`, `launch.py` | drop | sched + runner |
| 3 NSSM services, `services.py` | simplify | 1 service + 1 task; `svc/mgr` |
| `watchdog.py` | simplify | §7.6 + SCM recovery |
| `cloud_sync`, `lan_sync` | keep | `rclone` + `target`, one builder; v1 flags per §7.3 |
| classify exit + log scan, SUSPECT | keep, simplified | §6.5; SUSPECT → FAILED `unproven`; exit 7 by cause |
| `tool_runner` | keep | Tool + Job Object + `commands.jsonl` + step limits + progress stall |
| `run_artefacts` + retention | keep | run folder + `purgeOlderThan` |
| `health` (source, binaries, key, free space) | keep | `prepare` |
| clock vs Google (CL7) | keep, simplified | `Date` header check both directions + offline fallback |
| `cloud_preflight` | simplify | the guards' `lsjson` doubles as the probe |
| cloud write probe (CL13), LAN write probe (LA7) | drop | rclone errors, classified |
| `lan_preflight`, `smb_ready`, `wol`, `wol_target` | keep | `nas` Prepare; MAC by ARP in setup |
| NAS free space (LA9) | keep | `plan` phase (§6.2) |
| `permissions` | keep | doctor + prepare |
| `shutdown` + 445 verify | keep | Finish + `nas_woken_by_us` |
| `lan_versions` | keep | post purge, `_versions/<stamp>_<FY>` |
| `cloud_verify` + `cloud_reporter` | simplify | one `rclone check` |
| arrival hash (V3a) | keep | delta MD5 from `copied.txt` (`--log-level INFO`) |
| `integrity` + `audit_pending` | keep | weekly_audit, 4 verdicts (AUDIT_FAILED rename) |
| G1 | keep | approval replaced by "retire folder (keep backup)" |
| G2 | drop | baseline |
| G3 | change | COPY_ONLY + `allow_deletes` (tolerance as v1 `approvals.tolerance_percent`); renames counted as moves by `--track-renames` on the dry-run (R3, E-12) |
| G4, G5 | merge | target guard, marker id adopted in `settings` |
| `approvals`, reminder_days | simplify | `decisions` (4 kinds); reminders 1/3/7 days, then weekly |
| `fy_rollover`, `rollover_journal`, G6, gcloud archive | drop | date-derived passes + lifecycle (baseline) |
| `fy_overlap` | keep, simplified | `core/fy`; live FY first; shared budget (R10) |
| `budget` | simplify | `max_hours` per occurrence + MISSED |
| `overdue` (C6) | keep | watchdog rule 3 (+ open-incident skip) |
| abandoned sweep (C5) | keep | lock-based sweep + crash-loop guard |
| `backup.lock` PID (C4) | change | flock |
| `manifest` DB | simplify | §10.1, file_entries dropped |
| v1 DB migrations | drop | fresh install |
| `statuses` | keep | §13.1 |
| `faults` | keep | `faults` (guard codes renamed AAM-DST-xx; NAS-07..11 → DST-07..11) |
| `messages`, `config_help` | keep | `faults` + templates + settings help |
| `notify` | keep, simplified | §7.5: deferral, per-kind repeats and closing; no attachments |
| `alert_class` switches | simplify | kinds + constants; ACTION never switchable (v1) |
| `email_compose`, `email_samples`, `preview_emails.py` | keep | templates + `aam mail-test --samples` |
| `support_bundle` | keep | `aam support-bundle` (not attached to alerts) |
| `report`, `report_period` | keep | HTML + CSV, PDF at M7 |
| `night_strip`, `attention` | keep | hero + strip |
| `netinfo` | simplify | `public_url` default `https://<MACHINE>:8443` |
| `admin_auth`, `password_setup` | keep, simplified | argon2id + HMAC cookie; one required password |
| `config_file`, `config_edit`, `config_changes` | keep, simplified | atomic Save, one `.bak`, `config_changes`; risky keys refused while a heavy job runs |
| `app_restart` | simplify | settings apply at the next job; listen change → restart button |
| `source_picker` | keep | wizard + settings |
| `secrets`, `secret_setup`, `gcs_key` | keep/change | `secrets.dpapi`; the GCS key is now encrypted |
| `rclone_config` temp file | drop | env vars |
| `rclone_errors` | keep | `rclone` package |
| `process`, `hashing`, `time_utils`, `logging` | drop/change | flock; rclone hashes; stdlib + tzdata; slog |
| `deploy/01..12`, probes, `set_*`, `lock_gcs_key`, `encrypt_secrets`, `send_test_mail` | simplify | `aam install`, `doctor`, `set-secret`, `set-password`, `mail-test`; Inno wizard |
| `09_restore_from_gcs.bat` | keep | `aam restore` + Start-menu shortcut |
| `10_recreate_canary.bat` | keep | `adopt_target` |
| gcloud scripts | drop | no gcloud on the server |
| `tools/livebox`, smtp sink, golden logs | keep | black-box acceptance |
| Dead-man's switch | keep | `healthcheck_url` (OD5) |
| Whole-drive, initial seed, install probes, no plain SMTP password | add (baseline) | §7.1, §6.1 first upload, doctor, §8 |

---

## 18. Owner decisions (DECIDED 2026-11-27)

| # | Question | Decision | Effect in this doc |
|---|---|---|---|
| OD1 | Previous FY | **After the April 1 rollover the previous FY stays an active pass only until it has one good run (LOCKED_FILES counts) started on or after April 1 00:00 IST. It then retires with no mail.** It retries on every nightly and catch-up run under the normal alert rules. If `old_year_deadline` (MM-DD, default 04-30) passes without one, there is ONE CRITICAL mail, automatic retries stop, and it is not retired: H19 asks for extend 7 days or accept and retire. | §7.1 final-run rule, §3 H19, §8 `old_year_deadline`, §15 plan tests |
| OD2 | Service identity | **A dedicated service account `.\AamBackupSvc`**, created by the installer, which also grants its rights. Not LocalSystem. | §12 identity bullet. The M3 backup-semantics spike is mandatory. |
| OD3 | NAS login | **A dedicated NAS-only user if needed, otherwise the service account.** | A NAS user is **needed** when the NAS cannot accept the service account's own credentials. That is the case for a workgroup or appliance NAS (Synology/QNAP/TrueNAS, or a Windows NAS not in a shared domain), unless someone creates an identical local user with the installer's random password there. It is **not needed** when the server and NAS share a domain and the service account is a domain account the share grants access to. (R3, K) The service account's password is random and known only to the installer, so on a non-domain NAS the wizard cannot "try the service account first": it asks for the NAS credential up front, probes **with that credential**, and stores it (`nas.username`, secret `nas_password`; `""` = service account, only sensible in a shared domain). |
| OD4 | Watchdog auto-kill | **Recommended default:** heartbeat stale > 30 min → kill, whatever the lock state, then WARNING. | §7.6 rule 2 |
| OD5 | `healthcheck_url` | **Recommended default: on** for every managed client (healthchecks.io free tier, owner as recipient). | Set by the wizard; §7.5, built in M1 |

### 18.1 Open OWNER-CONFIRM items (R3; each keeps its safe default until answered)

| ID | Question | Safe default in force |
|---|---|---|
| ER-01 | G3 `--max-delete` formula: `allowance + moves` (cloud) / `allowance` (NAS); with a decision `remaining_cap (+ moves on cloud)` (§7.2). Stricter than rev 2's `expected + allowance`. | the ER-01 formula |
| EC-CLK-1 | FY activation/retirement/deadline actions when the clock verdict is UNVERIFIED (offline): run or skip? | skip (fail closed, `03 s18.7` ER-11 text is corrected to match) |
| OQ-1 (E-01) | Retire the previous FY on a LOCKED_FILES run? | yes (OD1); the locked paths are listed in the weekly report |
| OQ-2 (E-02) | In-app point-in-time cloud restore (new dependency `cloud.google.com/go/storage`)? | no; Cloud Console runbook |
| GAP-4 | Daytime `seed_bwlimit` and "no overdue alert while seeding" (first-upload) | built as in §6.1 / §7.6, no further feature |
| GAP-2 | LIVE test range coverage of the H1 wizard on a clean VM (`07 s3` M7 block) | recorded; to be confirmed with the M7 plan |
| Role risk | `roles/storage.objectAdmin` can delete noncurrent versions (§9 ransomware row) | role unchanged, accepted-risk note |
| TLS | 10-year self-signed certificate versus Apple's ~398-day limit (§12) | 10 years; SPK-15 decides |
| Test rig | Who provisions the Windows Server 2016 VM and the NAS test rig (§16) | owner supplies; nothing assumes a provider |

---

## 19. Facts carried over from the retired documents (R3)

### 19.1 Library and tool choices with versions

| Concern | Choice | Version / note | Rejected |
|---|---|---|---|
| Language | Go, `CGO_ENABLED=0`, `-ldflags="-s -w"`, `_ "time/tzdata"` (Windows has no IANA data; `Asia/Kolkata` needs it) | go.mod `go 1.25` minimum, `toolchain` = newest stable patch at M0 (spikes ran on go1.27.4). Binary about 9.5 MiB. Runs natively on Server 2016 1607 (spike 9). `go-winres` for version resources | Python 3.14 + Nuitka, Huey, pydantic, Peewee |
| SQLite | `modernc.org/sqlite` | v1.63.0 (pure Go) | `mattn/go-sqlite3` (CGo), sqlc |
| Config | `pelletier/go-toml/v2` | `DisallowUnknownFields`; pin at M0 | BurntSushi/toml, tomlkit |
| Run lock | `gofrs/flock` | v0.13.2 | PID files, `filelock` |
| Mail | `wneessen/go-mail` | v0.8.2 | retry-go, `net/smtp`, Graph |
| PDF | `johnfercher/maroto/v2` (embedded Roboto fonts via `embed.FS`, `AddUTF8FontFromBytes`) | v2.4.4; gofpdf fork vendored | fpdf2 |
| OS | `golang.org/x/sys/windows` (+ `svc`, `svc/mgr`, `svc/eventlog`) | v0.50.0 | kardianos/service, Servy, NSSM |
| Passwords | `golang.org/x/crypto/argon2` | PHC encoder, about 30 lines | alexedwards/argon2id, pwdlib |
| Web | stdlib `net/http` ServeMux, `html/template`, `embed.FS` | Go 1.25+ | chi, templ, HTMX, Tailwind, scs/v2, SSE, Caddy |
| Logs | `log/slog` | stdlib | lumberjack, loguru |
| rclone | `rclone.exe`, pinned | **v1.76.0** in the product; spikes were run on v1.74.2/v1.74.3, so **every spike result about rclone is re-verified on v1.76.0 at M0** | librclone, robocopy |
| Installer | Inno Setup 6.x, Authenticode SHA-256 | pin exact at M0 | MSI/WiX, PowerShell in Inno |

### 19.2 Implementation patterns that stay valid (condensed from the retired recipes)

- **Service entry:** `os.Chdir` to the exe directory first (SCM starts services in `C:\Windows\System32`); `svc.IsWindowsService()` selects service mode; the service name is **`AamBackup`** (`AamBackupSvc` is the *account*, E-30). `Execute`: report StartPending with a wait hint, Running accepting Stop and Shutdown, answer Interrogate; on Stop report StopPending, cancel the context, shut the HTTP server down with a short timeout, wait for goroutines with a hard cap, report Stopped. The whole stop path must fit the SCM budget (§6.4).
- **rclone in a Job Object:** `CreateJobObject`, `SetInformationJobObject(JobObjectExtendedLimitInformation)` with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, start the process with `HideWindow` and `CREATE_NO_WINDOW`, `OpenProcess(PROCESS_SET_QUOTA|PROCESS_TERMINATE)`, `AssignProcessToJobObject`, `defer CloseHandle(job)`. Closing the handle (cancel, timeout, panic, crash of aam.exe) kills rclone and its children (spike-verified on a `cmd` + `ping` tree). Child env = service env minus any `RCLONE_*` variable plus ours.
- **DPAPI:** `CryptProtectData` / `CryptUnprotectData` with `CRYPTPROTECT_LOCAL_MACHINE | CRYPTPROTECT_UI_FORBIDDEN`; free output with `LocalFree`; copy out before freeing. Round-trip spike-verified. Access control is the file ACL (§12).
- **SQLite:** DSN and pools as in D5; `PRAGMA quick_check(1)` and migrations at startup; `VACUUM INTO` for daily backups and pre-migration copies; never on SMB. `synchronous=FULL` on the writer (E-03; rev 1 recipes said NORMAL, which the power-loss row cannot rely on).
- **Locking:** `fl.TryLockContext(ctx, 500 ms)`; `defer fl.Unlock()`; **never `os.Remove` the lock file** on Windows (sharing violation for concurrent contenders). A lock held by a crashed process is released by the OS (SPK-21).
- **Clock jumps:** the tick compares wall-clock times only; if a monotonic reading is ever used, strip it with `.Round(0)` so NTP and VM-resume jumps are seen.
- **Error classification:** `errors.As` against `*textproto.Error` (4xx retry, 5xx permanent), SQLite BUSY/LOCKED base codes 5 and 6, `net.Error` timeouts.
- **Restore path safety:** reject `\x00`, a volume name and `!filepath.IsLocal(cleaned)`; open the snapshot directory with `os.OpenRoot` (Go 1.24+). All traversal attempts (`../`, `..\..\`, `C:\`) rejected in the spike.
- **Privileges and firewall:** rights via `LsaAddAccountRights` (never the `secedit` export-append-import round trip); only `SeServiceLogonRight` and `SeBackupPrivilege` (E-31; no `SeRestorePrivilege`, because restore writes into a new folder), and **the privilege must also be enabled at run time** (§12, B). One inbound firewall rule for the dashboard (`remoteip=localsubnet`); no rule for WoL (outbound UDP is allowed by default).
- **Mail:** 4xx is retried and 5xx is permanent (spike: 421 retried to success, 535 failed in one attempt).

### 19.3 Spike-verified answers (full record: `GO_SPIKE_RESULTS.md`, which stays)

1. DPAPI machine scope round trip, and `rclone sync --use-json-log` inside a Job Object: PASS.
2. SQLite dual pool: 0 `SQLITE_BUSY` under 2 writers and 6 readers; `VACUUM INTO` and `flock` mutual exclusion verified.
3. `maroto/v2` PDF generation and `go-mail` delivery with attachment: PASS. (`gocron/v2`, `chi/scs`, `retry-go` were also exercised in the spikes and are **not** used in rev 3.)
4. rclone: `sync --max-delete 1` ends with **exit 7 after having transferred a new file**, which is why the pre-sync G3 dry-run is mandatory; `check --one-way --combined` ends with exit 1 and a `+ b.txt` line; `RCLONE_CONFIG_*` env remotes work; closing the Job Object kills the child tree.
5. `os.OpenRoot` restore guard: PASS. A Go static binary was driven by the Python test support (fake clock, SMTP sink, read-only DB read): PASS.
6. **rclone does not list or restore old GCS object versions** (current objects only). Cloud point-in-time restore is the Cloud Console runbook (E-02, §3 H12).
7. **SeBackupPrivilege:** rclone has read with backup semantics since v1.67, but the live Server 2016 spike ran as an administrator and proves nothing for `.\AamBackupSvc`; it is **UNVERIFIED** until SPK-11 passes as that account (R3, B). Backup semantics never bypass exclusive file locks.

### 19.4 Other facts

- Marker, decision, clock, FY and incident semantics that earlier docs described are now only in this document and `plan/03`.
- M365 SMTP basic auth is switched off by default by Microsoft from the end of December 2026 (see §13, M365 row).
- The initial bulk upload is the first-upload state of §6.1; there is no `seed` command.

---

## 20. Scope baseline and dropped features (R3)

### 20.1 Must-have list (from the retired `DESIGN_DECISIONS.md`)

1. `source.mode` = `fy` or `whole_drive`; FY passes derived from the IST date, config stores parent folders (never a leaf `FY26-27` path).
2. No plain SMTP password anywhere; all secrets DPAPI-protected; GCS key only in memory/env for rclone.
3. Install-time service account, rights, ACLs, firewall and live probes (source read, NAS write + marker, GCS auth, shutdown right), so WoL, SMB and backup do not fail at 01:00.
4. First bulk upload without waiting for the nightly window (daytime bandwidth limit, no false overdue alerts while it runs: GAP-4 OWNER-CONFIRM).
5. Data-safety guards: G1 source has a file; target identity (G4+G5); G3 mass delete = automatic copy-only plus a one-click override that never deletes silently; unmeasurable = fail closed.
6. Versioning: cloud = native GCS Object Versioning + lifecycle (`ARCHIVE` only at 365 days or more; no `--backup-dir`, no `--track-renames` on cloud transfers); NAS = `_versions/<stamp>_<FY>` + 90-day purge.
7. Daily check (one `rclone check`, AF-12) and weekly audit with four truthful verdicts.
8. One alert path with two recipient lists, SMTP 4xx/5xx classification, cooldown, `[AAM RESOLVED]`; `last_good_alerts.json` fallback via the watchdog.
9. One vocabulary everywhere: legs `cloud` and `nas`; checks `daily_check` and `weekly_audit`.
10. A lean config (about 27 operator keys); everything else a code constant.

### 20.2 v1 features dropped, and why (rev 3 home of the former changelog lines)

| Dropped | Reason |
|---|---|
| Prefect 3, `serve.py`, `launch.py`, 3 NSSM services, global slot `aam-backup` | one service + one task; flock replaces the slot (C3 "slot wait" is dropped: one FIFO heavy worker, waits bounded by the occurrence budget) |
| G2 source-shrink guard (CL11) | redundant with G1 + G3, false alarms on intentional clean-ups (baseline decision) |
| G6 approval, rollover journal, config switch, `gcloud` archive transition (R3-R6, R8) | FY is date-derived and config holds parent folders; the bucket lifecycle archives old objects |
| Cloud write probe (CL13) and LAN write probe (LA7) | rclone errors are classified instead |
| **CL3 first-byte readability probe** | unreadable files surface as rclone errors (locked → LOCKED_FILES, others → PARTIAL or FAILED); only "root listable" is kept (`AAM-SRC-02`) |
| **CL4 free space on the source drive** | a read-only source needs no space; v2 checks the runtime disk (1 GiB, `AAM-SYS-05`) and the NAS free space (LA9) |
| CL10 command-builder source re-check | G1 runs just before; a vanished source gives exit 3 → `AAM-SRC-01` and rclone deletes nothing |
| CS7 bucket listing / size query, `file_entries` manifest | one `rclone check` is the proof |
| **R12 manual-only legs** | every target has a schedule (defaults in §8) |
| `approvals` table and typed phrase | `decisions` with four kinds and one click |
| robocopy for the LAN leg | v1 had already moved to rclone; one tool for both legs |
| Sessions table, scs/v2, SSE, HTMX, Caddy, chi, templ | HMAC cookie, stdlib, meta-refresh, Go serves TLS itself |
| "Start now or tonight" (H2) | the first upload always starts at once |
| Quiet hours, pause button, storage runway (E-36) | not in the must-have list; `maintenance.flag` covers planned maintenance by the installer only |
| `--partial-suffix` sweep, `--error-on-no-transfer` | rclone leftovers are extras removed by the next sync; exit 9 never occurs |
| Per-IP login limiter, login-lockout mail, own CA, GPO, HSTS | global 1 s delay, one self-signed certificate, click-through |
| Old DB migrations, `gcloud` scripts, Python/`.venv` | fresh install, no `gcloud` on the server |

---

## 21. rev 3 changelog (2026-11-28)

Inputs: `plan/ERRATA.md` (E-01..E-38), `plan/ERRATA_RESOLUTIONS.md` (ER-01..ER-15), the shared FIXLIST (defects A-V from six reviewers) and the facts in the retired documents. Every changed passage above carries an `(R3 ...)` tag or an E-/ER- reference.

| Area | Change |
|---|---|
| Authority | Banner: rev 3 supersedes every other document; ERRATA merged; order of authority stated; `GO_FINAL_ARCHITECTURE`, `GO_PATTERNS_AND_RECIPES`, `DESIGN_DECISIONS` retired into §19 and §20 |
| A | NAS case handling uses `--ignore-case-sync` (`--ignore-case` is a filter flag); confirm with `rclone help flags` at M0 and re-test on a real SMB share (§7.3, 7.4, 9, 15, 16) |
| B | SeBackupPrivilege is **not proven**; `winsys.EnablePrivilege` before spawning rclone; SPK-11 must pass as `.\AamBackupSvc` (§12, 16, 19.3) |
| C | DPAPI machine blobs are decryptable by any local account; the ACL on `secrets.dpapi` is the only control; non-admin read test (§8, 12, 15) |
| D | Newest-row-per-(occurrence, fy) rule; no-output stall trip (`jobs.no_output_minutes`); implicit FY retire writes state; only ACTION incidents with a cadence suppress overdue; audit one-way rule stated positively; ABANDONED light jobs retried; crash loop counts only `crash`; fatal probe class keeps its own code; exit-3 probe on an unflagged root asks instead of adopting (`first_run`) |
| E (ER-01..15) | G3 `--max-delete` formula (ER-01, OWNER-CONFIRM); elevation for every verb (ER-02); exit 6 reader-version, exit 7 DB unrecoverable (ER-03); classifier row 11a (ER-04); `rclone.MarkerPath` (ER-05); `rename_failed` config row (ER-06); audit per target (ER-07); target-guard fy `-` (ER-08); `runner.ApplyDecision` (ER-09); incident `job` column and purge (ER-10); light jobs no MISSED, clock rule (ER-11); `deletes_held`, audit close, audit Finish, StepLimitCheck (ER-12); extend/retire only for the previous FY (ER-13); Target `DestIsLocal` and `Finish` result (ER-14); superseded-row follow-up (ER-15) |
| E-errata | E-01 (OQ-1) and E-02 (OQ-2) as OWNER-CONFIRM; E-04..E-10 schema fields; E-11 classifier rewrite; E-12 renames via `--track-renames` dry-run (CountRealDeletes pairing removed); E-13 folder creation inside guards before G1; E-14 `--check-first` and `--create-empty-src-dirs`; E-15 marker exclude only on tree commands; E-16/17/18 tick and retry rules; E-21 `already`; E-22 `deletes_held`; E-23 whole_drive `_versions` parent; E-24 "No changes" label |
| F | Package names follow `plan/01`; cross-spec API rule: owner spec wins (§4) |
| G | Doctor: bucket settings row is INFO; one named probe object; NAS OS not guessable over SMB (§12, 3 H16) |
| H | Watchdog: fallback mail timeout and one attempt, write-capable DB mode, `HeartbeatMissingRuns`, never-deferred ACTIONs (§7.6) |
| I | Reports: period boundary, `NO_RECIPIENTS` once per report, SMTP code stored (§7.5) |
| J | Login delay outside the mutex; stale-admin form preserved; CSP no inline style; certificate validity vs Apple (OWNER-CONFIRM) (§2 D14, 12) |
| K | NAS credential entered and probed explicitly; service stopped before reconfigure; shutdown probe scope stated (§3, 18 OD3) |
| L | `nas_woken_by_us` valid only if written during this occurrence; cleared if 445 already open; whole_drive `_versions` parent write access (§6.2, 7.3) |
| M | Port 465 rejected with a message; Sender display name; 5xx quota handling; mail off the tick; Gmail 2-Step onboarding dependency (§2 D10, 7.5) |
| N, O, P | Winsys layout (pure files untagged, fake everywhere); Event Log IDs renumbered into 1-1000 by 03 s12; lock-wait reads SCM control; stop budget 20 s; secrets need a restart; clock cert errors are SKEWED; Go ignores the WinHTTP proxy (§4, 6.4, 9, 11) |
| Q, R, S | Installer: `--report`, Inno 6.x, do not sign `rclone.exe`, `/fd sha256 /td sha256`, restricted ACL by an `aam` subcommand; restore dir ACL and path containment; support bundle read-only DB, PEM scrub, file-name notice (§2 D13, 10.3, 11, 12) |
| T, U | Test support notes (§15); traceability: dropped features (CL3, CL4, R12, G2) moved into §20.2; OWNER-CONFIRM list §18.1 (ER-01, EC-CLK-1, OQ-1, OQ-2, GAP-2, GAP-4, role risk, TLS, test rig) |
| V | §7.2 G3, §10.1 schema (matches `03 s3`), §6.5 classifier order (exit 10 before locked-files), §7.1 missing previous FY = FAILED `AAM-SRC-01` / empty = BLOCKED, §6.2 FY folder creation in guards, §7.3 flags, §8 `cloud.seed_bwlimit`, consistent names (`AamBackup` service, `.\AamBackupSvc` account, `aam.db`, `run\heartbeat`, port 8443), SQLite DSN and pragmas (D5), GCS objectAdmin risk (§9), Gmail onboarding (D10), SMB session inheritance and long paths (§9), test-rig ownership (§16, 18.1) |

Not resolved here (needs the owner or another file): the numeric Event Log IDs after renumbering (owner: `plan/03 s12`); the exact settings key of the `first_run` flag (`03 s3.7`) and the new config key `jobs.no_output_minutes` (`03 s8.1`; `cloud.seed_bwlimit` already exists there); exit code 7 in `03 s15`; SPK-27 and SPK-28 rows in `03 s17`.
