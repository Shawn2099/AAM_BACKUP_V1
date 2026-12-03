# Go Architecture Spike Results (`v2-lean`)

> **Environment:** `go1.27.4 windows/amd64`, `CGO_ENABLED=0`, `rclone v1.74.3`, Windows 11 / Win32 APIs.
> **Spike workspace:** `C:\Users\malliath\.gemini\antigravity\brain\ae23e680-bd5a-46ea-8098-864a2535a72e\scratch\go_spikes\` (kept outside the git repo).

---

## Summary: 8 / 8 Spikes `PASS` (`1.425s` Go suite + Python Black-Box Smoke)

| Spike | What Was Tested | Observed Result |
|---|---|---|
| **Spike 1: DPAPI + `rclone.exe` Job Object** | Machine-scope DPAPI (`CryptProtectData` / `CryptUnprotectData` + `LocalFree`) + `rclone.exe sync --use-json-log` inside `CreateJobObject` + `OpenProcess` + `CREATE_NO_WINDOW` | **PASS (0.16s)** — DPAPI `50 -> 278 bytes` round-trip OK; `rclone.exe` synced file & emitted 3 valid JSON log lines on `stderr`. |
| **Spike 2: `modernc.org/sqlite` Dual-Pool + `VACUUM INTO` + `gofrs/flock`** | `writeDB` (`SetMaxOpenConns(1)`, `_txlock=immediate`, WAL) + `readDB` (`SetMaxOpenConns(4)`, `mode=ro`, `query_only(1)`) under 2 concurrent writers (80 inserts) & 6 concurrent readers (360 queries), `PRAGMA quick_check(1)`, `VACUUM INTO`, and `gofrs/flock` | **PASS (0.05s)** — **0** `SQLITE_BUSY` errors; `VACUUM INTO` snapshot created; `gofrs/flock` mutual exclusion verified. |
| **Spike 3: `gocron/v2` + `maroto/v2` PDF + `go-mail` SMTP** | `time.LoadLocation("Asia/Kolkata")` via `_ "time/tzdata"`, `gocron/v2` scheduler, `maroto/v2` PDF generation, and `wneessen/go-mail` SMTP delivery with PDF attachment | **PASS (0.04s)** — `Asia/Kolkata` loaded cleanly, `maroto/v2` generated `2292`-byte PDF, `go-mail` delivered `weekly_report.pdf` over SMTP. |
| **Spike 4: Job Object Process-Tree Kill + `rclone` Exit Codes & Env Config** | (1) `rclone sync --max-delete 1` exit code `7`; (2) `rclone check --one-way --combined` exit code `1` + `+ b.txt`; (3) in-memory `RCLONE_CONFIG_*` env injection; (4) `CloseHandle(job)` killing `cmd.exe` + child `ping.exe` tree | **PASS (0.60s)** — All exit codes verified; note `rclone sync --max-delete 1` transferred new file `a.txt` before aborting with exit `7` (confirming why pre-sync G3 dry-run is mandatory); Job Object killed child tree immediately. |
| **Spike 5: `chi/v5` + `scs/v2` SQLite Sessions + `argon2id` + `time/rate` + SSE** | `argon2id` hash/verify, `scs/v2` session persistence across simulated server restart (new router + same SQLite DB), `rate.Limiter` `429`, and `middleware.Compress` excluding `text/event-stream` for unbuffered SSE | **PASS (0.22s)** — Session cookie survived server restart; 3rd burst login returned `429`; SSE streamed both events unbuffered. |
| **Spike 6: `os.OpenRoot` + `sanitizeRelPath` ZIP Restore** | Rejecting `../`, `..\..\`, `C:\`, `\x00` traversal; streaming nested directory via Go 1.24+ `os.OpenRoot` into `archive/zip` | **PASS (0.00s)** — All traversal attempts rejected; ZIP archive verified (`sub/ledger.csv`). |
| **Spike 7: `retry-go/v4` `4xx` vs `5xx` Classification** | `errors.As` against `*textproto.Error` (`421` retried 3x to success; `535` failed fast in 1 attempt) | **PASS (0.13s)** — Transient `4xx` retried; permanent `5xx` aborted immediately. |
| **Spike 8: Static `.exe` Build + Python `test_support/smtp_server.py` Smoke** | Built `aam-spike.exe` (`CGO_ENABLED=0 -ldflags="-s -w"`), drove it from `.venv\Scripts\python.exe` with `AAM_FAKE_NOW=2090-12-15T18:00:00+05:30` against `test_support.smtp_server.smtp_server`, and read `manifest.db` in `mode=ro` | **PASS** — Binary size **9,966,592 bytes (~9.5 MiB)**; `smtp_server` captured `[AAM CRITICAL]` mail with `2090-12-15T18:00:00+05:30`; Python `sqlite3` read `('run-20901215', 'cloud', 'CLOUD_OK', '2090-12-15T18:00:00+05:30')`. |
| **Spike 9 (Live Server 2016): `rclone` `SeBackupPrivilege` + Go `1.27.4` Binary** | Ran on `innovizta-server` (`Windows Server 2016 Standard 1607 / 10.0.14393.0` in `$env:TEMP` only): (1) explicit `DENY` ACE on `restricted.txt`, verified normal read denied, then `rclone v1.74.2 copy`; (2) ran `aam-spike.exe` (`modernc.org/sqlite` WAL write) | **PASS** — Normal .NET read failed (`DENIED_AS_EXPECTED`); `rclone` exited `0` and copied `restricted.txt` (`RCLONE_SEBACKUP_READ: SUCCESS`); `aam-spike.exe` ran natively on Server 2016 (`OK now=2090-12-15T18:00:00+05:30`). |

---

## Verified Answers on `SeBackupPrivilege` & GCS Object Versions

1. **Can `rclone` read files using `SeBackupPrivilege`?**
   - **Yes** (supported since `rclone v1.67`, verified live on `innovizta-server` with `rclone v1.74.2` against an explicit `DENY` ACE). Note: `SeBackupPrivilege` still cannot bypass *exclusive Win32 file locks* (`ERROR_SHARING_VIOLATION` from Tally/SQL/PST); only NTFS ACL/permission blocks.
2. **Can `rclone` list or restore old GCS object versions?**
   - **No** — `rclone`'s native `googlecloudstorage` backend only lists/restores **live (current)** objects (unlike S3's `--s3-versions`).
   - **Go Solution (zero `gcloud` CLI):** Use `cloud.google.com/go/storage` with `storage.Query{Versions: true}` to list `attrs.Generation`, `.Generation(gen).NewReader(ctx)` to download/restore to `C:\Restored\...`, and `.SoftDeleted().Restore(ctx, nil)` for soft-deleted objects, authenticating with the same in-memory DPAPI-decrypted `gcs_key.json`.

