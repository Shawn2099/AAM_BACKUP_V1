# Go Rewrite Research & Reference Repo Analysis (`v2-lean`)

> **SUPERSEDED / HISTORY ONLY.** The authority is `GO_ARCHITECTURE_V3.md` (rev 3) plus `plan/` (`03_DATA_AND_FORMATS.md` for data and flags, `plan/02_MODULE_SPECS` for functions). Ports, timeouts, names, libraries and flags in this file may be wrong; do not build from it.

> Hands-on research record evaluating Go vs. Rust vs. Python+Nuitka, cloned open-source Go backup/rclone orchestrator repositories, Windows Server 2016+ compatibility, and Python `tools/livebox` harness reuse.
> Companion to [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md) and [GO_FINAL_ARCHITECTURE.md](GO_FINAL_ARCHITECTURE.md).

---

## 1. Language & Runtime Verdict (Windows Server 2016+)

| Criterion | Go (`>=1.24`, `CGO_ENABLED=0`) | Rust (`x86_64-pc-windows-msvc`) | Python 3.14 + Nuitka (`v2-lean` baseline) |
|---|---|---|---|
| **Windows Server 2016 Support** | **Full** (Go 1.21+ baseline is Win10 / Server 2016; Go 1.24–1.27 supported). | **Full** (Rust 1.78+ baseline is Win10 / Server 2016; requires VS 2017+ MSVC). | **Full**, though Server 2016 extended support ends Jan 2027 and Python 3.15+ may drop it. |
| **5–10 Year Maintenance** | **Best.** Static single binary, backward-compatible `go.mod` builds years later. | **Good**, but async Tokio + blocking `rusqlite` + `typst` API churn adds friction. | **Fragile.** Nuitka + Python + MSVC + C-extension hidden imports drift over time. |
| **Windows Primitives** | Native `golang.org/x/sys/windows` (SCM `svc`, DPAPI, Job Objects). | `windows-service` + Win32 bindings (more boilerplate with Tokio shutdown). | Requires external **Servy v11.0** + `ctypes` DPAPI + `psutil`. |
| **`rclone` Integration** | Keep `rclone.exe` via `os/exec` inside a Windows Job Object. | Keep `rclone.exe` via `std::process::Command`. | Keep `rclone.exe` via `subprocess`. |

**Critical `rclone` Rule:** Do **not** import Rclone's internal Go packages (`fs`, `sync`)—Rclone maintainers explicitly do not guarantee Go API stability. Also avoid `librclone` in-process so an `rclone` crash/OOM/panic cannot bring down the scheduler or web UI. Calling `rclone.exe` via `os/exec` with `--use-json-log` gives complete crash isolation and rock-solid CLI flag stability.

---

## 2. Cloned Reference Repositories (Hands-On Inspection)

Four production Go repositories were shallow-cloned and inspected at source level:

### 2.1 `gnasdev/gn-drive` (Lean Go + Rclone + SQLite + Chi)
* **Observed `go.mod`:** Go 1.27, `modernc.org/sqlite v1.61.0`, `github.com/go-chi/chi/v5 v5.5.0`, `github.com/robfig/cron/v3 v3.0.1`, `github.com/gofrs/flock v0.13.1`, `github.com/alexedwards/argon2id v1.0.0`, `github.com/coder/websocket v1.8.15`.
* **What to adopt:**
  * `internal/rclone/client.go` & `sync.go`: Shells out to `rclone` via `exec.CommandContext`, reads `StdoutPipe`/`StderrPipe` concurrently with `bufio.NewScanner` (1 MB buffer), parses `--use-json-log` structured JSON (`stats`, `transferring`, `object`, `msg`, `level`) from **stderr** with fallback to `--stats-one-line`, and bounds per-file transfer tracking while preserving failed entries.
  * `internal/store/core.go`: Pure-Go `modernc.org/sqlite` with `SetMaxOpenConns(1)` and a clean, zero-dependency ~40-line `PRAGMA user_version` forward-migration loop.
  * `internal/api/server.go` & `webui/webui.go`: `chi/v5` + `//go:embed all:dist` + `middleware.Compress` explicitly skipping `text/event-stream` so SSE progress frames are never buffered.
* **Gaps / What to skip:**
  * `internal/service/scm_windows.go` wraps `sc.exe` but never calls `svc.Run(...)` (will fail with Windows SCM Error 1053).
  * No missed-run catch-up or clock-jump detection.
  * Skip its `flowengine` DAG/canvas, `go-keyring`, and macOS Swift targets.

### 2.2 `garethgeorge/backrest` (Battle-Tested Single-Machine Backup Orchestrator)
* **Observed `go.mod`:** Go 1.26, `github.com/ncruces/go-sqlite3 v0.35.1` (WASM), `github.com/hashicorp/cronexpr v1.1.3`, `github.com/gofrs/flock v0.13.0`, `github.com/golang-jwt/jwt/v5 v5.3.1`, `gopkg.in/natefinch/lumberjack.v2 v2.2.1`.
* **What to adopt:**
  * `internal/orchestrator/orchestrator.go` & `tasks/taskbackup.go`:
    * Startup scrub of `oplog` marking any `INPROGRESS` runs as `ERROR` / `ABANDONED` after a crash/power cut.
    * `lastRan`-based missed-run catch-up (`ResolveSchedule`) so downtime never silently skips a backup.
    * `watchForClockJumps` (5-min ticker detecting >30s drift) to recover from VM sleep/hibernation or NTP jumps.
  * `internal/platformutil/cmdopts_windows.go`: Sets `cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}` so `rclone.exe` never flashes console windows.
  * `internal/oplog/sqlitestore/sqlitestore.go`: `gofrs/flock` lock + `VACUUM INTO` for safe live SQLite backups.
* **What to skip:** Protobuf/ConnectRPC/gRPC codegen, Prometheus metrics, `fyne.io/systray`/`zenity` GUI dialogs, and `ncruces/go-sqlite3` WASM (`modernc.org/sqlite` is simpler).

### 2.3 `arkeep-io/arkeep` (Multi-Node Restic + Rclone Platform)
* **Observed `go.mod`:** Go 1.27 workspace, `modernc.org/sqlite v1.63.0`, `gorm.io/gorm v1.31.2`, `github.com/golang-migrate/migrate/v4 v4.20.1`, `github.com/go-chi/chi/v5 v5.5.0`, `github.com/go-co-op/gocron/v2 v2.23.2`.
* **What to adopt:**
  * `server/internal/db/db.go` (`withSQLitePragmas`): Passes `?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)` in the **DSN** so `database/sql` applies pragmas to every connection opened in the pool, plus `SetMaxOpenConns(1)`.
  * `gocron/v2` singleton scheduling pattern.
* **What to skip:** Multi-node gRPC + mTLS auto-PKI, GORM + Postgres, OIDC/TOTP 2FA, Linux-only `systemd` units.

### 2.4 `pocketbase/pocketbase` (Evaluated as Embedded Go Framework)
* **Observed `go.mod` & source (`7f2773e`):** Go 1.27, `modernc.org/sqlite v1.60.1`, `dbx`, `goja` JS VM, `cobra`, `mailyak/v3`, `~10.4 MiB` embedded Svelte admin UI (`/_/`).
* **Why rejected for `v2-lean`:**
  1. `app.Cron()` (`tools/cron/cron.go`) is a basic 1-minute `FireAndForget` ticker with **no** singleton/overlap protection and **no** misfire/catch-up policy.
  2. `PocketBase.Start()` owns `cobra` CLI parsing and OS signals, making native `golang.org/x/sys/windows/svc` integration awkward.
  3. Pulls ~10.4 MiB of unused Svelte Admin UI + `goja` JS VM + 12 `/api/*` routes, and encrypts settings with `--encryptionEnv` rather than Windows DPAPI.

---

## 3. Windows Server 2016+ Gotchas & Mitigations

1. **`modernc.org/sqlite` on Windows:**
   * Windows uses mandatory `LockFileEx` locking on `-shm`/`-wal` files. Always set DSN pragmas (`busy_timeout(10000)`, `journal_mode(WAL)`, `synchronous(NORMAL)`, `foreign_keys(ON)`) and `db.SetMaxOpenConns(1)` for writes.
   * **Never** store `manifest.db` on an SMB/NAS share (WAL `-shm` mmap breaks over SMB).
   * Exclude `.db`, `.db-wal`, `.db-shm` from Windows Defender real-time scanning during install.
   * Pin `modernc.org/libc` strictly to the version required by `modernc.org/sqlite` (it does not follow semver).
2. **Process-Tree Termination on Windows:**
   * None of the 3 cloned repos handle child process-tree kills properly on Windows (`os.Interrupt` is unreliable for non-console processes).
   * **Fix:** Assign `rclone.exe` to a **Windows Job Object** (`windows.CreateJobObject` + `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) via `golang.org/x/sys/windows` so timeout, cancel, or crash kills `rclone.exe` and any grandchildren immediately.
3. **`System32` Working Directory Trap:**
   * Windows SCM launches services with `C:\Windows\System32` as CWD. Always resolve paths relative to `os.Executable()` or explicit `--config` path.
4. **Windows Defender / SmartScreen:**
   * Unsigned Go binaries trigger Defender Cloud ML (`Wacatac`) just like Nuitka `.exe`s. Embed PE resources with **`go-winres`**, sign `aam.exe`, `rclone.exe`, and `AAMBackupSetup.exe` with Authenticode SHA-256 + RFC 3161 timestamp, and submit release hashes to Microsoft WDSI 24–48h before rollout.
5. **In-Field Self-Update (`creativeprojects/go-selfupdate`):**
   * Windows locks running service `.exe` files (`ERROR_ACCESS_DENIED`). Use `go-selfupdate` for release check + SHA-256/ECDSA verification, download to temp, and spawn a detached updater script/helper (`sc stop` -> wait for exit -> swap `.exe` -> `sc start`) while `backup.lock` is free.

---

## 4. Python Test & Harness Reuse Strategy

An audit of `tests/` (`264` files), `audit_lab/` (`28` files), and `tools/livebox/` (`34` files) shows:
* **Not directly reusable:** Python unit/lab tests that `import core.*`, `import flow`, `Prefect`, `time_machine`, or `fastapi.testclient.TestClient(ui.app)`. Unit tests for guards, FY date math, status classification, and rclone log parsing should be ported to Go table-driven tests (`testing`) fed by the existing language-agnostic golden logs in `test_support/rclone_logs/`.
* **Directly reusable as a black-box acceptance suite:**
  * `test_support/smtp_server.py` (loopback SMTP sink + `.eml` / `mail_index.csv`).
  * `tools/livebox/churn.py`, `oracles.py` (read-only SQLite + HTTP `/status` + tree hashes), `evidence.py`, and `make_report.py`.
  * By exposing a clean CLI (`aam backup`, `aam rollover`, `aam audit`, `aam report`, `aam watchdog-check`), test-only env seams (`AAM_FAKE_NOW`, `AAM_SCHEDULED_AT`, `AAM_TEST_RCLONE_CONF`, `AAM_TEST_SEAMS`, `AAM_SPY_LOG`), and HTTP endpoints (`/login`, `/status`, `/approvals`, `/trigger/{leg}`), the Go binary can be driven end-to-end by `tools/livebox` without Python product imports.
