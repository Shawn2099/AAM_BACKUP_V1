# Production-readiness review 3: platform and persistence

Date 2026-12-04. Branch aam-rclone-go at 1c90943. Read-only review; no code changed.
Scope: `v2/internal/{store,winsys,secrets,config,paths,applog,runlog,mail,clockcheck}` plus the callers needed to trace them
(`app/lifecycle.go`, `core/maint/housekeeping.go`, `core/snap`, `flowtrace`, `notify/lastgood.go`).
Method: read every file in scope and traced real callers. No throwaway tests were run: every finding is CONFIRMED by reading the
code path or PLAUSIBLE (needs a fault the review could not inject). Findings that are design decisions already in
DECISIONS.md are not listed as defects.

Overall: the store, secrets, config save and VSS code are carefully written (parameterised SQL everywhere, immediate
transactions, `synchronous=FULL`, WAL, fsync plus rename for config and secrets, VSS deletes by ledger ID only). No CRITICAL
finding. The real gaps are one destructive recovery path, three unbounded-growth spots and a few durability details.

## Ranked findings

### HIGH

**R3-1  A transient error in `quick_check` is treated as corruption and moves the live database aside**
- File: `v2/internal/store/db.go:151` (call), `:251-260` (`quickCheck`), `store/backup.go:115-137` (`autoRestore`).
- Wrong: `quickCheck` returns an error for any failure of `PRAGMA quick_check` (SQLITE_BUSY, I/O error, CANTOPEN from an antivirus
  or backup-agent lock, context cancel), not only for "result is not ok" / SQLITE_CORRUPT / SQLITE_NOTADB. In `ModeService`,
  any such error runs `autoRestore(exists=true)`: it renames `aam.db` to `aam.db.corrupt-<ts>`, moves `-wal` and `-shm`, and
  restores the newest usable daily backup.
- Scenario: the box loses power. On reboot the service, the watchdog task (`store.Open` in `ModeTool`, `watchdog.go:100`) and a
  CLI all open the database at once. WAL recovery needs a lock and the 10 s busy timeout runs out, or an antivirus scan of
  the 100+ MB file returns an I/O error. The service decides the database is corrupt, restores the backup, and up to 24 h of
  `runs`, `incidents`, `notifications` and the `snapshots` ledger vanish. Lost ledger rows mean leaked VSS snapshots that are
  never deleted. The rename fails while another process holds the file open on Windows, which limits the damage, but it
  succeeds when the lock is only an exclusive WAL-recovery lock that has since ended.
  Also, in `ModeTool` the same error is reported as `ErrCorruptNoBackup` ("damaged"), which misleads the operator.
- Status: PLAUSIBLE (code path confirmed by reading; the transient fault was not injected).
- Minimal fix: in `quickCheck`, distinguish. Return a typed `errCorrupt` only when the pragma answered with a non-"ok" row or
  the error text/code is SQLITE_CORRUPT (11) or SQLITE_NOTADB (26). For every other error, retry once after a short wait, then
  return the plain error and do not call `autoRestore`.
- Test: store test that opens a database whose file is locked exclusively by a second connection (or a fake pool returning
  `database is locked`), and asserts that no `aam.db.corrupt-*` file appears and the original file is untouched.

### MEDIUM

**R3-2  The flow trace folder is never purged (unbounded growth over years)**
- File: `v2/internal/flowtrace/flowtrace.go:122` (writes `Root\trace\YYYY-MM-DD.jsonl`), `core/maint/housekeeping.go:46-78`
  (`purgeOld` covers only `RunLogsDir()` and `LogsDir()`).
- Wrong: `grep TraceDir` shows only the writer in `app/app.go:233`; nothing removes old trace files. It is always on in production
  (not gated), and each record opens, writes, fsyncs and closes the file.
- Scenario: a start and an end record per step of every run, three passes a night, two targets, 365 nights, several years. The
  data folder grows without bound and every record costs an fsync. With P217 freeze this stays as shipped.
- Status: CONFIRMED (no purge call exists).
- Minimal fix: call `runlog.PurgeOlderThan` on `Paths.TraceDir()` in `purgeOld`. Its filename regex must also accept bare
  `YYYY-MM-DD.jsonl` (today it matches only `aam-` / `watchdog-` prefixes and day folders), so add that pattern.
- Test: housekeeping test with trace files dated 100 days old and 1 day old; assert only the old one is removed.

**R3-3  Application log has no per-day size cap**
- File: `v2/internal/applog/applog.go:98-136`.
- Wrong: one file per IST day, removed after 90 days, but nothing limits a single day. A tight error loop (for example a failing
  tick, a mail retry loop or the dashboard logging each request) writes without limit inside one day, filling the volume that
  also holds `aam.db`. Disk-full then breaks the database (SQLITE_FULL on commit, failed backup copy, failed migration).
- Status: PLAUSIBLE (no loop was reproduced; every log site was not audited).
- Minimal fix: in `dailySink.writeLine`, stop writing to the day file after a fixed byte budget (for example 200 MB) and count the
  rest as `dropped`, which the sink already reports on the next open.
- Test: applog test that writes more than the cap and asserts the file size stays under cap plus one line, and a "dropped"
  line appears on the next day.

**R3-4  `VACUUM INTO` backup is renamed into place without an fsync of the produced file**
- File: `v2/internal/store/backup.go:88-112`.
- Wrong: the temporary file is written by SQLite's `VACUUM INTO`, checked with a read-only `quick_check` (which reads from the OS
  cache), and renamed to `aam.db.bak-YYYY-MM-DD`. SQLite does not promise that the `VACUUM INTO` output is synced to disk. The
  program never opens and fsyncs the file before the rename.
- Scenario: power cut a few seconds after the nightly backup. NTFS journals the rename but may not have flushed the data, so
  the newest `aam.db.bak-*` is zero-length or partly written. A same-day re-run replaced the previous good copy of that date.
  `backupUsable` rejects the bad file at restore time and falls back to the day before, so the loss is one extra day, but
  this happens exactly when a restore is needed.
- Status: PLAUSIBLE.
- Minimal fix: after the `quick_check` and before the rename, open `tmp` with `os.OpenFile(..., os.O_RDWR)` and call `Sync()`;
  the same for the pre-migration copy (`migrate.go:85-89`), which is also unverified.
- Test: unit test with an injected "sync" seam that fails on the backup file and asserts the backup is not renamed into place.

**R3-5  A stale `-wal` or `-shm` file is applied to a restored or newly created database**
- File: `v2/internal/store/db.go:113-122`, `store/backup.go:115-174`.
- Wrong: when `aam.db` is missing (deleted by hand, by antivirus quarantine, or by a failed earlier restore) `autoRestore(exists=false)`
  copies a backup over `aam.db` but leaves any `aam.db-wal` / `aam.db-shm` beside it. SQLite validates a WAL by its own header
  salt and checksums, not against the main file, so frames from the old database can be replayed onto the restored file. The
  `ModeCreate` path in `setup/install.go:219` has the same gap.
- Status: PLAUSIBLE (needs a missing `aam.db` with leftover WAL).
- Minimal fix: when `aam.db` does not exist, remove `aam.db-wal` and `aam.db-shm` before restore or create (in the `exists==false`
  branch of `autoRestore` and in the `ModeCreate` path).
- Test: create a database in WAL mode with unflushed frames, copy only `-wal` aside, delete `aam.db`, restore, and assert
  `quick_check` is ok and the restored row set equals the backup.

**R3-6  Restoring an old database leaks VSS snapshots whose ledger rows are gone**
- File: `v2/internal/store/db.go:151-169` with `core/snap/snap.go:331`, ledger `store/snapshots.go`.
- Wrong: the snapshot ledger (`snapshots` table) is the only list of snapshots the program may delete. After an auto-restore
  (R3-1 or true corruption) rows written since the last backup are gone, so any shadow copy made in that window is neither
  deleted nor reported as a suspect. Shadow copies are persistent ClientAccessible ones and eat shadow storage on the source
  volume, which can also squeeze the customer's own restore points.
- Status: PLAUSIBLE (follows from the design; not exercised).
- Minimal fix (no new behaviour): after an auto-restore, `app` already knows `rep.RestoredFrom`; have the startup sweep log one
  WARN listing snapshots found by `ListSnapshots` whose device GUID is not in the ledger, using the existing suspects report.
  Deleting stays forbidden.
- Test: snap test with a fake VSS holding an unledgered snapshot after restore; assert it is reported and never deleted.

### LOW

**R3-7  `skipped_paths` and `snapshots` are never purged**
- File: `store/retention.go` (no purge for either table), `store/migrations/003_snapshots.sql`, `005_skipped_paths.sql`.
- Wrong: both tables grow for the life of the install. `snapshots` gets one row per pass (about 1000 a year); `skipped_paths`
  keeps a row per distinct skipped path forever, including paths that were deleted years ago. The `ON DELETE SET NULL` run links
  mean retention of `runs` does not clean them.
- Status: CONFIRMED (no delete statements); impact small unless a source tree has tens of thousands of locked files.
- Minimal fix: purge `snapshots` rows in state `deleted`/`abandoned` with `deleted_at` older than the retention cutoff and
  `skipped_paths` with `last_night` older than the cutoff, inside the existing `purgeOld` transaction.
- Test: retention test with 100-day-old and fresh rows of both tables.

**R3-8  Support bundle zips and `aam.db.corrupt-*` files are never removed**
- File: `paths/paths.go:146-148`, `support/bundle.go:75-113` (each zip up to 25 MB), `store/backup.go:117-120`.
- Wrong: `Root\support\*.zip` and `aam.db.corrupt-*` accumulate. Each is created only by an operator action or a rare fault, so
  growth is slow.
- Status: CONFIRMED (no cleanup); low impact.
- Minimal fix: keep the newest 5 zips and 3 corrupt copies in `purgeOld`.
- Test: housekeeping test with 8 zips; assert 5 remain.

**R3-9  Mail error text is cut at 300 bytes, which can split a UTF-8 character**
- File: `mail/retry.go:104-110` (`sanitizeErr`).
- Wrong: `s[:300]` slices bytes. A multibyte character (a Malayalam name in an address error, or a localised server text) is split
  and the invalid UTF-8 is stored in `notifications.error` and later rendered in HTML and PDF reports. Redaction happens before the
  cut, so no secret leak; the same pattern is in `winsys/timesvc.go:233` and `snapshot_vss.go:269`.
- Status: CONFIRMED by reading; cosmetic.
- Minimal fix: cut at a rune boundary (`strings.ToValidUTF8(s[:300], "")` or back up to `utf8.RuneStart`).
- Test: `sanitizeErr` with a 299-byte prefix plus a 3-byte rune; assert `utf8.ValidString` of the result.

**R3-10  One unreadable foreign shadow copy makes every snapshot list call fail**
- File: `winsys/snapshot_vss.go:377-405` (`parseList`).
- Wrong: the list returns an error as soon as any entry (including another program's shadow copy) has an ID or InstallDate that does
  not parse. `SnapshotExists`, the delete fallback check and the leftover sweep then all report `ErrSnapQuery`, so the program's
  own snapshot cleanup stalls and the source runs from the drive. No wrong delete happens (fail closed).
- Status: PLAUSIBLE (unusual third-party provider output).
- Minimal fix: skip entries that do not parse and keep the rest (log once), because only our own recorded IDs are ever acted on.
- Test: `parseList` with one malformed foreign item; assert the other items come back.

**R3-11  `boot_id` is derived from the wall clock and can differ between processes or after a clock step**
- File: `winsys/process_windows.go:29-34`.
- Wrong: boot time is `time.Now() - GetTickCount64()` rounded to the second, computed once per process. Two processes started a
  second apart, or a process restarted after an NTP step, get different IDs for the same boot. It is used in `runs.boot_id` and
  the heartbeat; it matters only where code compares IDs to decide "a reboot happened". I did not find a comparison that takes a
  destructive action on a mismatch, so impact is limited to wrong wording.
- Status: PLAUSIBLE.
- Minimal fix: round to the nearest minute, or document that the value is informational.
- Test: call twice with a fake tick count and a 1.2 s clock difference; assert equal IDs.

**R3-12  Config change is recorded before the file is replaced; a crash between the two leaves them disagreeing**
- File: `config/save.go:128-148`.
- Wrong: `RecordConfigChange` commits, then `config.toml` is renamed. Power cut between them: the audit table says "changed", the
  file is the old one, and `config.toml.tmp` is left behind. The documented design (01 s6.5) accepts this and `rename_failed`
  covers the non-crash case. Only a leftover `.tmp`, never loaded, remains. The next successful save overwrites the `.tmp`.
- Status: CONFIRMED by reading; accepted by design, listed so it is not rediscovered.
- Minimal fix: none required.
- Test: not needed.

## Checked and fine

Store
- All SQL uses `?` parameters. The only string-built SQL is `PurgeRuns` (placeholders joined from the fixed `GoodStatuses()` list), `runSelectCols`
  constants, the run filter `WHERE` assembled from fixed fragments with bound values, and `VACUUM INTO '<path>'` in `migrate.go:84` where the
  path is program-built and quotes are doubled. `LIKE` prefix search escapes `\ % _`.
- Writer pool is one connection with `_txlock=immediate`, `busy_timeout=10000`, `journal_mode=WAL`, `synchronous=FULL`, `foreign_keys=1`; reader pool
  is `query_only` and `mode=ro`. Concurrent service, dashboard, CLI and watchdog work through WAL; readers never block the writer.
- Migrations: each runs in one immediate transaction together with `PRAGMA user_version`, so a failure rolls both back. A verified-enough
  `aam.pre-NNN.db` copy is taken first for existing databases. The numbering is checked for gaps. `min_reader_version` stops an old program from
  opening a newer database. A 0-byte or half-created `aam.db` from a crash in `ModeCreate` migrates cleanly.
- No foreign keys point at `runs` except `snapshots` and `skipped_paths` (both `ON DELETE SET NULL`), so `PurgeRuns` cannot fail on an FK; its exclusions
  (newest good row per target and FY, newest scheduled row, rows of open incidents) use `IS NOT NULL` filters, so `NOT IN` is not defeated by NULLs.
- Timestamps always go through `buildinfo.TS` (IST, `+05:30`, second precision), so string comparison in SQL is chronological. IST is loaded from
  embedded `time/tzdata`, so Windows Server 2016 needs no zone data. No `time.Local` is used.
- Incident claim (`ClaimIncidentSend`) is a single atomic UPDATE; equal tokens cannot both win.
- Every `QueryContext` has its rows closed (`defer` or explicit close after `scanRuns`).
- Daily backup: seven kept, names validated by exact date pattern, prune only deletes names that parse.
- Disk full: `SQLITE_FULL` surfaces as an error from `Write`; the maintenance job maps it to AAM-SYS-05/13; a failed migration pre-copy aborts startup before any change.

Secrets and DPAPI
- DPAPI uses machine scope on purpose (P-level decision, ARCHITECTURE V34): the service runs as LocalSystem and the watchdog task as SYSTEM,
  so a user-scope key would not open for them. Protection of the blob relies on the `Root` ACL (SYSTEM and Administrators only, inheritance removed,
  `winsys/acl.go`), which new files inherit, so the temporary `secrets.dpapi.tmp` is never briefly world-readable.
- `secrets.dpapi` writes use tmp file, fsync, close, rename; failures remove the tmp. Plaintext is zeroed after use. `Set` validates GCS JSON
  shape and size; the SMTP password is whitespace-normalised.
- No code path logs a secret value. `applog` redacts by key name; `runlog.AppendCommand` writes env variable names only and redacts argv; the NAS
  password goes to `WNetAddConnection2W` with the buffer zeroed and a bare errno in the error; `last_good_alerts.json` holds the SMTP password
  only DPAPI-protected. A secret key appearing in `config.toml` is rejected with `secret_in_config`.

Config
- `Save` validates first, writes `config.toml.tmp` with fsync, re-reads and re-diffs it, records the change, keeps one `.bak`, then renames.
  A partial `config.toml` after a crash is not possible; at worst a stale `.tmp` remains. Strict decoding rejects unknown keys; a UTF-16 file is
  refused with a clear message; a UTF-8 BOM is stripped. Range checks run before the `x*100` multiply.

winsys and VSS
- VSS: deletion is by ID taken from the program's own ledger, validated against the GUID regex, passed through an environment variable (never into
  script text), and success is decided from the CIM list, not from `vssadmin`'s exit code. Nothing deletes another program's shadow copy; unknown
  snapshots are only reported. The create path writes the intent row first and deletes again if the ID cannot be recorded.
- `RunSystemTool` / `RunPowerShell`: allow-listed names, absolute system-folder path, timeout and `WaitDelay`, a kill-on-close job object so
  child processes die with the tool, hidden window. The job handle is closed by `defer`. PowerShell scripts are constants.
- Handle hygiene: `CreateFile` in `ResolveFinalPath`, `OpenProcess` in `TerminateProcess`, the SCM `mgr` connections, registry keys and event-log
  handles are all closed by `defer`. `LocalFree` of the DPAPI out-blob is deferred. `LsaEnumerateAccountRights` memory is freed. The
  `GetFinalPathNameByHandle` loop handles the too-small-buffer case; `GetVolumePathName` uses `MAX_LONG_PATH`; `\\?\` and UNC forms are handled, so
  long paths and Unicode names work. `VolumeOf` fails closed for any path it cannot resolve.
- Service control: `StopService` polls with a deadline; recovery actions are set; delete of a missing service is a no-op. The DOS-device alias for a
  snapshot is removed only while its target equals the recorded device path.
- `w32tm` and domain-role queries are read-only, parse by exact label, and any unparseable or missing field is "unknown", never "fine". A non-English
  Windows therefore yields unknown, not a wrong verdict.

Logging and files
- `applog`: IST midnight rotation, lazy reopen after failure with a 60 s back-off and a "records were dropped" line, appends are atomic on Windows,
  the current day file is never a purge candidate (the purge compares the file's date to today and keeps the newest `age` days). `runlog.PurgeOlderThan`
  uses `os.OpenRoot`, so a planted link cannot make it delete outside the folder, and it only matches exact dated names.
- Run folders and flow trace writes are single-call appends; a power cut loses at most the last line.

Mail
- STARTTLS is mandatory with `MinVersion` TLS 1.2 and `ServerName` set; port 465 is refused explicitly; auth rejection (534/535), 5xx and certificate
  errors are permanent, 4xx and network errors are temporary; the same Message-ID is reused across retries; the SMTP password is removed from every error
  text before it leaves the package; the retry total (3 x 60 s plus back-off) is shorter than `IncidentClaimTTL`.

clockcheck
- `HEAD` of Google over HTTPS with a 10 s timeout, redirects refused, a fallback URL, a certificate-date failure reported as evidence of a far-off
  clock (not as "cannot check"); offline fallback rules are pure and table-testable. The caller's `http.Client` is copied, not mutated.
  Known limit: a caching proxy that returns a stale `Date` header would read as skew and pause backups (fails safe).
