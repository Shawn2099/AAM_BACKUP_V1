# AAM Backup Automation (`v2-lean`) — Proven Final Go Architecture

> **SUPERSEDED / HISTORY ONLY.** The authority is `GO_ARCHITECTURE_V3.md` (rev 3) plus `plan/` (`03_DATA_AND_FORMATS.md` for data and flags, `plan/02_MODULE_SPECS` for functions). Ports, timeouts, names, libraries and flags in this file may be wrong; do not build from it.

> **Definitive, zero-bloat blueprint** for a single-binary Windows Server 2016+ backup appliance (1 LAN Windows PC/NAS + GCS) built on battle-tested Go libraries and `rclone.exe`.
> Synthesized from [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md), [PRODUCTION_REVIEW_NOTES.md](PRODUCTION_REVIEW_NOTES.md), [UX_AND_FLOW_IMPROVEMENTS.md](UX_AND_FLOW_IMPROVEMENTS.md), [MARKET_COMPETITION_AND_RISKS.md](MARKET_COMPETITION_AND_RISKS.md), and [GO_RESEARCH_AND_REFERENCES.md](GO_RESEARCH_AND_REFERENCES.md).

---

## 1. Final Stack & Topology (Single Binary + `rclone.exe`)

| Layer | Proven Choice | Replaces (`v2-lean` Python) | Why Proven / Zero-Bloat |
|---|---|---|---|
| **Language & Build** | Go `>=1.24`, `CGO_ENABLED=0`, `_ "time/tzdata"`, `go-winres` | Python 3.14 + Nuitka | Native Win10/Server 2016+ support, static `.exe`, zero dependency rot. |
| **Windows Service & OS** | `golang.org/x/sys/windows` + `windows/svc` + `svc/eventlog` | Servy v11.0 + `ctypes` + `psutil` | Native SCM lifecycle, DPAPI (`CRYPTPROTECT_LOCAL_MACHINE`), Job Objects (`KILL_ON_JOB_CLOSE`), Event Log. |
| **SQLite & Queries** | `modernc.org/sqlite` + `sqlc` + `PRAGMA user_version` | `sqlite3` + `peewee` + `pwmigrate` | Pure Go (no CGo), compile-time SQL checks, 40-line migration loop (from `gn-drive`). |
| **Scheduler & Catch-Up** | `go-co-op/gocron/v2` + startup `lastRan` catch-up + clock-jump watcher | `huey` + `cronsim` + `cron-descriptor` | `Asia/Kolkata`, `WithSingletonMode(LimitModeReschedule)`, `INPROGRESS` scrub (from `backrest`). |
| **Single-Run Lock** | `github.com/gofrs/flock` | `filelock` | OS `LockFileEx` on Windows; auto-released on crash/reboot. |
| **Web UI & Auth** | `chi/v5` + `templ` + `HTMX` + Tailwind CLI / DaisyUI + `embed.FS` + `scs/v2` + `argon2` + `time/rate` | `fastapi` + `uvicorn` + `jinja2` + `pwdlib` + `itsdangerous` + `pyrate-limiter` | Zero Node.js/npm, single embedded `app.css`, SQLite-backed sessions, SSE live logs. |
| **PDF & Email** | `johnfercher/maroto/v2` (`v2.4.4+`) + `wneessen/go-mail` + `avast/retry-go/v4` | `fpdf2` + `smtplib` + `tenacity` | Auto-paginating PDF tables (`embed.FS` fonts), modern SMTP with `%w` `4xx` vs `5xx` retries. |
| **Config & Logging** | `BurntSushi/toml` (or `go-toml/v2`) + `log/slog` + `lumberjack.v2` | `tomllib` + `tomlkit` + `loguru` | Clean TOML struct decode + rotating structured logs. |
| **Installer** | **Inno Setup (`AAMBackupSetup.exe`)** + Authenticode SHA-256 + WDSI | Same | Creates `.\AamBackupSvc`, grants privileges safely, sets `icacls`, firewall, Defender exclusion. |

```text
Windows Server 2016+
 [Windows Service] AamBackupSvc (aam.exe, running as .\AamBackupSvc, CWD fixed to os.Executable() dir)
   |-- Goroutine: HTTPS Dashboard (:8443 TLS, chi/v5 + templ + HTMX + scs/v2)
   |-- Goroutine: Dedicated Heartbeat Writer (every 5 min -> worker.heartbeat; never queued as a job)
   |-- Goroutine: Clock-Jump Watcher (every 5 min, .Round(0) wall-clock drift >30s -> reschedule)
   |-- Goroutine: gocron/v2 (tz Asia/Kolkata, singleton per job)
   |     |-- Startup (runs ONCE before s.Start()): scrub INPROGRESS->ABANDONED; catch-up via lastRan
   |     |-- Serial Backup Worker (gofrs/flock on backup.lock, never os.Remove on unlock):
   |     |     |-- Cloud Backup + Daily Check (rclone.exe in Windows Job Object)
   |     |     |-- Office NAS Backup (WoL -> TCP 445 -> net use -> rclone -> delta MD5 -> _versions purge -> shutdown)
   |     |     '-- Weekly Safety Audit (full MD5 rclone check; --one-way if leg is COPY_ONLY)
   |     '-- Light Jobs: Weekly/Monthly maroto/v2 PDF reports, 09:00 AM digest flush, Healthchecks ping
   '-- Subprocess: rclone.exe (HideWindow: true + CREATE_NO_WINDOW + Job Object KILL_ON_JOB_CLOSE)
         '-- stderr --use-json-log parsed in-flight -> SQLite + SSE live UI + run_logs\
 [Scheduled Task (SYSTEM)] aam.exe watchdog-check (every 10-15 min)
   '-- Checks service state + worker.heartbeat age + overdue legs; falls back to last_good_alerts.json
```

---

## 2. Canonical Backup Flow & Core Logic (Per-Leg, Per-Pass)

### 2.1 Pass Resolution (`paths.mode`)
- **`whole_drive`:** Single pass targeting `paths.source` → `<dest_root>`. Always passes Windows root exclusions:
  `--exclude "$RECYCLE.BIN/**" --exclude "System Volume Information/**" --exclude "pagefile.sys" --exclude "hiberfil.sys" --exclude "DumpStack.log.tmp"`.
- **`fy` (Date-Derived, IST):** `config.toml` stores parent folders (`E:\Data`, `\\nas\backup\Data`). Active passes:
  1. **Current FY** (`get_fy_prefix()`, Apr 1 – Mar 31 IST): always active.
  2. **Next FY** (`next_fy()`): active when `MM-DD >= overlap_activate_on` (e.g. `12-31`) through `03-31` IST (auto-creates source folder + placeholder and NAS folder + `.AAM_TARGET_MOUNTED` canary).
  3. **Previous FY** (`prev_fy()`): active until `old_year_until` **AND** until at least one `SUCCESS` row exists in `run_history` with `fy == prev_fy` and `started_at >= (old_year_until + 1 day) 00:00 IST`.

### 2.2 State Machine (Per Pass)
1. **PREFLIGHT:**
   - **NAS:** WoL magic packet (if enabled) → poll TCP `445` every `3s` up to `180s` → SMB check (on Error 1219, run `net use \\<nas>\<share> /delete /y` and retry) → sweep stale `*.partial` files on NAS destination.
   - **Cloud:** Decrypt `gcs_key.json.dpapi` in RAM via DPAPI → inject `RCLONE_CONFIG_AAM_GCS_*` env vars to `rclone.exe` (never write JSON to disk) → `rclone lsjson <dest> --max-depth 1`.
2. **HARD SAFETY GUARDS (`G1 -> G4 -> G5`):**
   - `G1_SOURCE_HAS_FILES`: Source has ≥1 real non-excluded file (excl. placeholder/canary) → else `BLOCKED_G1`.
   - `G4_DESTINATION_IDENTITY`: Dest is not `127.0.0.1`/`localhost` and matches `guard_baseline` (if present) → else `BLOCKED_G4`.
   - `G5_CANARY` (NAS only): If dest is non-empty, `.AAM_TARGET_MOUNTED` must exist → else `BLOCKED_G5`.
3. **G3 DRY-RUN & MODE SELECTION:**
   - Run `rclone sync <src> <dest> --dry-run --use-json-log` + `rclone size --json <dest>`.
   - If `planned_deletes` or `destination_files` is unmeasurable → fail closed (`*_FAILED`, never blind-block).
   - Check `allow_deletes_<leg>` in `db_meta`: `{expected_deletes: int, expires_at: iso8601}` (24h TTL).
   - If within G3 limit → `MODE = SYNC` (`--max-delete <limit>`).
   - If over limit AND `now < expires_at` AND `planned_deletes <= expected_deletes` → `MODE = SYNC` (`--max-delete <expected_deletes>`); clear `allow_deletes_<leg>` **only after** `SYNC` succeeds.
   - Otherwise → `MODE = COPY_ONLY` (`rclone copy`, 0 deletions; do **not** update `guard_baseline`).
4. **TRANSFER (`SYNC` or `COPY_ONLY`):**
   - Record `sync_started_at` before invoking `rclone.exe` in a Windows Job Object.
   - **NAS:** Place `_versions/<YYYY-MM-DD_HHmm>` as a **sibling** outside the mirror root (or pass `--exclude "/_versions/**"` to every `sync`/`copy`/`check`/`size`).
   - **Cloud:** Never pass `--track-renames` (GCS Copy+Delete trips `--max-delete`) or `--backup-dir` (use native GCS Object Versioning + `gcs_lifecycle.json` with `ARCHIVE` strictly ≥365 days). Never pass `--track-renames` to `rclone copy`.
   - **Exit codes & locked files:** Exit `0` and `9` (nothing transferred) = OK. Exit `7` = fatal (auth / `--max-delete`). Parse JSON log for Win32 Error 32 (`being used by another process`) → classify as `COMPLETED_WITH_LOCKED_FILES` warning listing exact paths.
5. **VERIFY (Daily Check):**
   - **Cloud:** Single `rclone check <src> <dest> --one-way --size-only --combined <diff>`. Apply **AF-12**: if `source.mtime >= sync_started_at`, classify as `CHANGED_DURING_RUN` (not `CLOUD_VERIFY_FAILED`).
   - **NAS:** Delta MD5 `rclone check <src> <dest> --one-way --files-from-raw <tonight_copied_list> --combined <diff>` (+ AF-12 filter).
   - Update `guard_baseline` **only if** `MODE == SYNC` and Verify passed.
6. **VERSIONS PURGE & SHUTDOWN (NAS only):**
   - Prune `_versions/<YYYY-MM-DD_HHmm>` older than `retention_days` (default 90d).
   - Shutdown NAS only if enabled and Windows-compatible (non-fatal warning if Linux/Samba NAS).
7. **NOTIFY & `[AAM RESOLVED]`:**
   - Persist `run_history`. Update `last_alert_state`: send `[AAM RESOLVED]` when transitioning from `CRITICAL` or `COPY_ONLY` to `SUCCESS`. Queue non-critical `WARNING`/`COPY_ONLY` reminders for `09:00 AM` digest; send `CRITICAL` immediately (falling back to `last_good_alerts.json` if `config.toml` or `manifest.db` is broken).

---

## 3. SQLite, Windows, UX & Day-1 Rules (Non-Negotiable)

- **SQLite Pool Discipline:** Separate `writeDB` (`SetMaxOpenConns(1)`, DSN: `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_txlock=immediate`) and `readDB` (`SetMaxOpenConns(4)`, `query_only(1)&mode=ro`). Startup runs `PRAGMA quick_check(1)` and `applyMigrations()`. Never place `manifest.db` on SMB.
- **Pre-Flight Readiness (`aam.exe doctor`):** Tests source read, WoL + TCP 445, SMB write + canary, in-memory DPAPI GCS `lsjson`, SMTP test mail, and non-blocking `shutdown /a /m \\nas` (warns, never blocks non-Windows NAS).
- **Initial Seed (`aam.exe seed`):** Resumable `rclone copy` with daytime `--bwlimit`, suppresses `overdue`/watchdog alerts while `backup.lock` is held, establishes first `guard_baseline`.
- **3-Step Guided Restore:** (1) NAS `_versions/` or live GCS mirror, (2) lazy `rclone lsjson --max-depth 1` browser, (3) safe restore to `C:\Restored\<stamp>\...` or direct `archive/zip` download via Go 1.24+ `os.OpenRoot` (path-traversal-proof).
- **M365 SMTP AUTH (Dec 2026):** Recommend OAuth2 / Graph or transactional relays (SES/Postmark/Brevo/Gmail App Password) as Microsoft disables Basic Auth `SMTP AUTH` by default at end of December 2026.

*Copy-ready Go and Inno Setup implementation recipes live in [GO_PATTERNS_AND_RECIPES.md](GO_PATTERNS_AND_RECIPES.md).*
