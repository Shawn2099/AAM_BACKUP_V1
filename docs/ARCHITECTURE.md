# AAM Backup: core architecture (draft 6, 2026-12-03)

Replaces draft 5. Draft 6 adds the edge-case rules found in the code read before the build (P117–P122); they are marked **[d6]**. Small changes after the watchdog review (P151–P157) are marked **[d7]**. The build phases are in `PLAN.md`. Covers the core (backup, years, time, safety, checks), the alerts and watchdog they depend on, and the final stack. Sources:

- requirements from `PRD.md`;
- decisions (P*, C*) from `DECISIONS.md`;
- scenarios (SC-*) from `SCENARIOS.md`;
- trial-box experiments from `experiments/2026-12-03_locks_vss.md`;
- checked research claims (V*) from `research/VERIFIED.md`.

Code paths are under `v2/internal/`.

**How to read.**

- **Code:** says what is kept, changed or new.
- **[exp X]**: shown on the trial box, experiment section X.
- A bare R*, A*, B* or I*: a review finding in `STATUS.md`.
- **[inf]**: inferred, not run.
- **UNPROVEN**: see section 18.

The rule (P64, P77, P81): use Windows and rclone features, keep sound code, add nothing unasked, assume nothing about one machine.

## 1. Shape

```text
Windows server (source drive, also a file share)
 Service aam.exe, Local System
   scheduler       every minute: heartbeat; is the night window open, what is due?
   backup worker   one job at a time: snapshot -> rclone -> NAS share or GCS bucket
   light worker    reports, housekeeping
   dashboard
 Windows recovery  restarts a crashed service 3 times, then stops
 Watchdog task     every 10 minutes: start a stopped service, end a frozen one,
                   once each morning: was any backup missed?
 Database          runs, open years, incidents, unsent mail, audit trail
```

**Code:** kept:

- one service, no scheduler library;
- rclone 1.76.0 as a child process in a kill-on-close job object (`winsys/jobobject_windows.go`);
- pure decision packages (`core/guard`, `core/fy`, `core/schedule`);
- the import layers (`paths/imports_test.go`).

## 2. Service and account (P52, P82)

- Runs as **Local System**: SYSTEM can make snapshots, Local Service cannot [exp B1].
- Reaches the NAS with a saved NAS user name and password (P82).
- **Windows service recovery:** restart after 1, 5 and 15 minutes; any further failure within 24 hours: **no action** (P94). Today the third action repeats for ever (V1).

**Code:** changed:

- install as LocalSystem; the service does not use a `.\AamBackupSvc` account and the installer never deletes any account: an account is left in place and only reported if a service used it (P248) (`setup/account.go`);
- add a fourth recovery entry `{Type: "none"}` (`setup/service.go:23`). `SetRecovery` already maps it to no action (V1a).

## 3. Scheduling and the night window (P53, P57, P62, P73, P80, P86, P88, CORE-8)

- Scheduled jobs run only inside the night window, Indian time (P89). The window is a setting, `window.start` and `window.end`: default 23:00 to 06:00, start 18:00 to 23:30, end 03:00 to 07:00, read at the next run (P261; K1 #87, K2 #106 `cfg.Window()`). Maintenance (05:00) and reports (08:00) stay fixed; the morning check is one hour after the window end (`watchdog.MorningMinute`). A schedule outside the window gets the warning `outside_window`.
- Order by default: NAS at 23:00, cloud queued behind it.
- Weekly full check: NAS on Saturday night, cloud on Sunday night (P88).
- "Run now" and "Verify now" may run at any time (P86).
- One job at a time. A failed destination ends its own run and the queue moves on (P42).
- Run limit: the smaller of its budget and the time left to the window end (06:00 by default). The budget counts from the **actual start**; defaults are set during the build.
- **Gentle stop:** rclone `--max-duration` with `--cutoff-mode SOFT` starts no new file and lets transfers in progress finish [exp A11]. A hard kill later stays as the backstop.
- Nothing scheduled runs in the daytime. Each run is a full mirror, so the next window covers a missed night (P73).
- With two open years, each pass gets the remaining time divided by the passes left, and the order of the years alternates each night, so neither is always last (FY-11) [inf].
- **[d6] Default budgets (P120):** NAS 3 hours; the cloud gets the rest of the window. So the NAS cannot use the whole night every night.
- **[d6] Check nights (P120):** both backups run first; the full check gets the time that is left. A check that cannot finish is AUDIT_INCOMPLETE, never VERIFIED, and is tried again the next night.
- **[d6]** A queued run that has not started by 06:00 ends MISSED; a run paused by the clock (section 11) waits in the queue until then.
- **[d6]** Durations inside a run are measured on the monotonic clock, so a Windows time correction during a run does not move its limit.
- Settings are read when a run starts.
- **A destination switched off (P165, P183).** It has no backups, no checks and no missed-run mails. A run already queued for it when it is switched off does not run (derived from P165). Its open problems are mailed one last time in one mail listing them; they stay open until someone approves closing them on the dashboard. It stays on the dashboard, greyed, as "Off since <date>". The weekly and monthly reports carry the same lines: off since, and a warning at 14 days unchecked. A manual-only destination gets its full check with the first manual run when the last full check is 7 or more days old (P165). The values `manual` and `off` are provisional until the settings are standardised (P180).

**Code:** changed:

- **Defaults (P193, done):** NAS `daily 23:00` with 3 hours, cloud `daily 23:00` with 7 hours. Both fall due together; the tick queues the NAS first (`core/sched` `tieRank`) and the one heavy worker starts the cloud straight after it. The run limit counts from the scheduled time, so 23:00 + 7 h ends at 06:00. There is no "after" concept in the scheduler. The window gate and budget-from-actual-start below are still open. The weekly check is no longer a separate job: `Jobs.WeeklyAudit` is ignored and the check runs inside the backup on check nights (P118, P120);
- catch-up of a missed night is queued at the next start but never runs in the daytime: its budget counts from the run's actual start and never past the 06:00 stop after its scheduled time (P215, `schedule.RunDeadline`), so a run that starts after that stop ends MISSED `budget` and starts nothing. "Run now" may run at any hour (P86, P73; test `TestP73BootAt0900AfterOffNightRunsNothingInTheDaytime`);
- targets are built once (`app/app.go:129`, R7).

Kept: SOFT cutoff (`rclone/argv.go:300`), hard kill (`core/runner/runner.go:667`). New: window gate and time sharing (pure).

## 4. One backup run

A run is one destination on one night, with one pass per open year (or one pass in whole mode). A failed pass does not stop the next.

```text
1 clock      clock judged right (section 11, P166, P171); before the NAS is woken
2 snapshot   one for the whole run, of the source volume; else the drive itself (section 5)
3 prepare    rclone version, local disk; NAS: wake, connect; free space
4 guards     source volume serial (report only); right destination (marker); source present and not empty
5 transfer   rclone sync per pass; one rerun skipping unreadable paths (section 6)
6 verify     check of the files just copied, from the same snapshot (section 12)
7 record     status per pass, counts, incidents
8 finish     delete snapshot; NAS: purge old versions, shut down
```

**[d6] Rules added in draft 6.**

- **One snapshot per run.** Every pass, the check and any repair of that run read the same snapshot. The guard walk reads it too, so the guard and rclone see the same files.
- **Source identity (P119, P147).** Setup records the serial number of the source volume. If the volume at the source path has another serial, the run **goes on** and the change is reported: one critical mail, and a notice on the dashboard until a user acknowledges it, which records the new serial. It does not block, because a disk replaced and restored from backup has a new serial and its backups must not stop. What still blocks a wrong disk: an empty or missing source (SAFE-1) and a missing backed-up year folder (P78). What is left uncovered: a different disk that holds folders with the same names but other content is mirrored; the large-deletion mail and 90 days of old versions are the cover, as for any large deletion (P43).
- **Empty folders.** A year folder that has never held a backed-up file may be empty: SUCCESS, nothing to do (SC-21). A folder or source that was backed up with files and is now empty is BLOCKED (SAFE-1). An old year whose folder is empty at its final backup is held, not retired (P185, section 10).
  - "Empty" means no file the sync would copy: the source walk skips every name the sync's filter excludes (Office lock and temp files, `Thumbs.db`, `desktop.ini`, and in whole-drive mode `$RECYCLE.BIN`, `pagefile.sys` and the other system files), matched as rclone matches them (`target.MatchTreeRule`). A folder holding only a lock file is empty (review R1-1).
  - A walk that finds no file but could not list some sub-folders has not measured the source: FAILED AAM-SRC-02, never "nothing to do" or "empty" (review R1-7). A file found with such folders passes (P70).
- **Settings** are read once when the run starts and the destinations are built from them then (R7).
- **Switching the source (P123).** The source may be any local drive or folder and can be changed in the dashboard. A change takes effect at the next run and:
  - runs the setup checks for the new path (readable, volume found, test snapshot);
  - asks a user to accept the new source volume (P119), because the next run will make each destination mirror the new source;
  - in year mode, treats the remembered year folders as missing until folders with proper names exist at the new path (P78, P115): no year is recreated by itself.
  - Nothing in the code may name a drive letter; a code search on 2026-12-03 found none outside tests.
- **Database writes in a run are short.** No transaction stays open while rclone runs (section 14, heartbeat).
- **Checks before every run ("preflight").** The old version ran a preflight before each sync. Steps 1 to 4 above are the same thing here. Compared with the old list:

  | Old preflight check | Here |
  |---|---|
  | Clock against internet time | Step 1, by the P166/P171 rules (section 11); offline with nothing wrong still runs |
  | Source exists and can be listed; has real files | Step 4, on the snapshot |
  | NAS awake, port 445 answers | Step 3 |
  | Destination marker present | Step 4 |
  | Destination unchanged since the last good run | Step 4 (marker ID). New: a changed source volume serial is reported, not blocked (P147) |
  | Bucket reachable with the key | Step 3 (listing of the bucket root) |
  | NAS free space | Step 3: a fixed minimum, and the 80% warning. The old "enough for tonight's copy" check is gone with the dry run: the size of tonight's copy is not known in advance |
  | Planned deletions within limits (dry run) | Removed (P43): deletions are applied and reported |
  | Service holds the backup privilege | **Open, being tested (trial-box experiment E17).** The old check served robocopy's backup mode. The earlier conclusion that the privilege does not help rclone rests on a test where the privilege was disabled in the starting process [exp A9]. The service does enable it (`app/lifecycle.go`), and rclone may then be able to read files whose permissions deny it. Until E17 is done, the plan assumes denied files are skipped (P70) and the doctor keeps its privilege check |
  | **Destination writable** (write, read back, delete a small test file) | **Was only in setup and `aam doctor`. Added to step 3 for every run, for NAS main, NAS `_versions` and the bucket.** Reason: with main or `_versions` not writable, a run moves old copies away and then cannot write the new ones [exp A8]. A failed test write ends the run FAILED with a named cause before anything is moved. *Added by the main session as the safer choice; awaits the owner's confirmation (`ACCEPTANCE.md` section 8, item 10).* |
  | rclone present and the pinned version | Step 3 |
  | Program data disk has space | Step 3 |

- **Flow trace (P142).** The program writes one record at the start and end of every step of a run, of each scheduler decision and of each watchdog pass, with the outcome and the reason (the steps are listed in `SIMULATION.md` section 3). Every "did not run", "skipped", "blocked" and "failed" carries its reason, and every rclone command line is recorded. It is for support as much as for testing: it answers "what happened last night and why" without guessing.

- **The dry run goes.** It planned deletions for the approval hold, which P43 removed. Without it, one unlistable folder no longer stops all copying (R6) [inf].
- Excluded: `~$*`, `~WRL*.tmp`, `Thumbs.db`, `desktop.ini` (CORE-11). Use `--ignore-case` so `$Recycle.Bin` is caught in any case (B3).
- Never `--ignore-errors`: it moved every file under an unlistable folder out of main [exp A10].

**Code:** kept:

- runner flow (`core/runner/runner.go:414`);
- marker guard and adopt (`core/runner/measure.go:468`);
- empty-source walk (`source/walk.go`).

Changed:

- dry run removed (`rclone/argv.go:251`, `core/runner/measure.go:683`);
- excludes (`rclone/argv.go:44`);
- a failed database read fails the pass (B6).

New: the snapshot step.

## 5. Source snapshot and fallback (P54, P67, P69, CORE-11)

- **Create:** snapshot the volume holding the source (found from the path, P64) with the built-in WMI class `Win32_ShadowCopy`, context `ClientAccessible`. Call it through Windows PowerShell 5.1 `Invoke-CimMethod`, by full path (`%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe`, B12).
  - No new Go library: go-vss is untested on Server 2016 (V13).
  - `vssadmin create shadow` is not documented for client Windows (V12), so it is not used.
- **Read:** rclone reads `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\<path>` directly; no link is needed [exp B2].
- **Clean up:**
  - Record the snapshot ID before use; delete it after verification.
  - At service start and before each snapshot, delete recorded leftovers only, never other snapshots (P67).
  - **[d7]** (P151) A snapshot with no record is reported and never deleted.
  - WMI snapshots survive a crash until deleted [exp B1, B5].
  - Delete by ID with CIM, or with `vssadmin delete shadows /shadow={id}` (client and server, V12).
  - **NAS partial files (2026-12-04).** rclone writes each NAS file as `<name>.<8 hex>.aampartial` and renames it when complete (`--partial-suffix .aampartial` on the sync and the repair copy). The 8 hex digits are a fingerprint of the file, so a killed run (power cut, hard kill) leaves partial files that the next sync re-uses and then fails to move into `_versions` (PARTIAL, AAM-RUN-02; trial box L00d). After the guards pass and before each NAS sync (also the live-drive retry), the runner deletes them with `rclone delete <year folder> --include "*.{{[0-9a-f]{8}}}.aampartial"` (`rclone.BuildPartialCleanup`, step and log `partials`; `live_retry_partials` before the retry). No cleanup before the rerun: it follows only an rclone that exited by itself, and rclone removes its own partial file when a transfer fails. It touches nothing else and never `_versions`; a missing year folder (exit 3) is "nothing to clean"; a failure is recorded and the sync goes ahead. The result is in the S7a start data and the row detail (`partial_cleanup`). Old `.partial` leftovers from before the change are not deleted: the next sync moves them into `_versions` once without error, and retention removes them. Residual: a client file named `<x>.<8 lowercase hex>.aampartial` would be deleted from the NAS and copied again each night, and once deleted at the source it would not reach `_versions`. The cloud makes no partial files. Evidence: `experiments/2026-12-04_partial_leftovers.md`.
- Locked files are read from the snapshot. A file that denies the service stays denied (section 6) [exp B2].
- **[d6] Finding the volume:** from the source path with `GetVolumePathName`. A source on a network path, or a volume Windows cannot snapshot, runs from the drive and says so. A source reached through a junction is resolved first (B4).
- **[d6] Snapshot path:** the source path below the volume root is appended to the snapshot device path; a source that is the volume root needs the trailing backslash. Go's own file calls must read this path as well as rclone (the guard walk uses it); proven at phase B.
- **[d7] Retry (P157):** busy, no space, unavailable, other and no-device errors are retried once after 10 seconds. Timeout, unreadable output and cancel are not retried, because Windows may still have made a snapshot.
- **No snapshot:** retry once, then run from the drive with the same rules (P54, P70). The run is marked "backed up without a snapshot" (P157). The dashboard says so; several nights in a row is critical. Errors:
  - rv 6 (no space);
  - rv 9 (another snapshot in progress);
  - an "Initialization failure" exception (VSS disabled) [exp B5].
- **Snapshot lost mid-run:** rclone exits 3, deletes nothing and loses nothing [exp B3, B5]. **(P175)** When a sync attempt fails and Windows confirms the snapshot is no longer listed, the lost snapshot is released and the rest of the run reads the drive. The pass is retried once from the live drive: guards again, then a sync with step and log `live_retry`, the same `_versions` folder, and only what is left of the lost attempt's share. Files still locked are skipped by the usual rerun (P70). The status follows the retry. The row records `snapshot_lost` (reason `snapshot_lost_retry_live_drive`) and `without_snapshot: true`, so the AAM-SNP-01 rule counts the night. No mail of its own. The flow trace shows S7 ending `fail snapshot_lost_retry_live_drive`, then S6 and S7 again. No retry when less than a second of the share is left, or when the listing fails (a missing measurement is never "gone"); the pass is then FAILED, as before. Rule: `guard.DecideSnapshotLost`. Not covered: a loss that ends in a kill (stall), or one noticed only at the guards or in the checks.
- **Windows 10/11:** out of version 1 (P140). Microsoft documents `Win32_ShadowCopy` as "no client supported" (V11); Proof 1 and client support are for a later version.
- **Shadow storage:** the default location may be `C:` with no limit [exp B-lifetime]; a small cap drops the snapshot [exp B5]. Setup reports location, maximum and existing snapshots, and changes nothing (accepted, P102–P107). **(P175)** At install an administrator places the shadow storage for the configured source drive on **another drive** with a size cap, after checking that no existing shadow copies would be lost (`RUNBOOK.md`). The program does not do this itself. The client's data drive is still to be confirmed by the survey (P172).

UNPROVEN: Windows 10/11 (Proof 1), storage and "Previous Versions" (Proof 2), Tally consistency (Proof 3), lost snapshot through the product (Proof 11).

**Code:** new:

- create, delete and list in `winsys`, the owner of system tools; add `powershell` and `vssadmin` to the allow-list (`winsys/parse.go:30`);
- snapshot IDs in `store`.

Recheck B4 (junction source, `source/walk.go:46`).

## 6. Skip unreadable files, still apply deletions (P70, SAFE-7)

Any read error makes rclone skip **all** deletions [exp A1, A6]. The tested way round [exp A10]:

1. Run the sync.
2. If it failed only on source reads, build an exclude list from the JSON log. Escape `\ * ? [ ] { }`.
   - `Failed to copy` and `Failed to calculate src hash` give a file.
   - `failed to open directory` and `error reading source directory` give a folder and everything below it.
3. Rerun once with `--exclude-from`. Deletions are applied; an unlistable folder's copy stays untouched.
4. Name the skipped paths on the dashboard and in the run.

- No rerun if the snapshot is gone or the source root failed: it would exclude healthy files [exp B3, inf]. A lost snapshot instead gets the live-drive retry of section 5 (P175), whose own failed reads may get this rerun.
- No third attempt; a failed rerun is PARTIAL [inf].
- **[d6] When the rerun is allowed (P121).** All of these must hold; otherwise the pass ends PARTIAL or FAILED with no rerun:
  - the exit code is not 3, 7 or 10 and rclone reported no fatal error;
  - every error line is one of the proven source-read messages and names an object. One unknown error text makes the pass ineligible;
  - **the text is not enough** [local exp, finding 2]: a destination file held open logs the same `Failed to copy: failed to open source object: ... being used by another process` as a locked source file. So two more conditions:
    - no `Not deleting source as copy failed`, `Couldn't move` or `Couldn't delete` line exists for the same object;
    - **the program itself tries to open the path at the source** (in the snapshot when one is used; a listing for a folder) and it fails. A path the program can open is never excluded. In the local experiment this separated all 9 cases (4 real source errors, 5 destination cases);
  - no source-root error;
  - Windows still lists the snapshot ID (when a snapshot is in use);
  - the exclude list has at most 200 paths. More than that points to a broken source, not to locked files.
- **[d6]** The rerun uses the same `_versions` run folder as the first attempt, so one night has one folder (the self-repair has its own, section 12).
- **[d6]** Skipped paths are kept per destination and year with the first and last night seen. That record drives "skipped 3 nights is critical" and one mail per run, not per file (A6).
- **Names ending in a dot or a space (P159, P184).** rclone names every such path in the log (`object` is the real name; `Failed to copy: failed to open source object:` for a file, `error reading source directory:` for a folder), so no pre-scan is needed. `core/guard.UnsupportedNameError` (pure: source-read message prefix plus a name segment ending in `.` or space; the Windows error text is not matched because it depends on the language) marks the candidate. It needs no source probe (the probe cannot open it either and reads it as missing); the rerun excludes it (a final space is written `[ ]` because `--exclude-from` trims line ends), deletions are applied and the pass is SKIPPED_FILES. Such paths are not locked files: not in `skipped_paths` or `locked_paths`, so no AAM-LCK-01. The row's `detail.unsupported_names` raises AAM-NAM-01 (ACTION, not critical), one incident per year folder for all destinations (same source names), mailed once (P164) and closed with one RESOLVED mail by the next good row of that year without such names (P184: one mail per year folder for NAS and cloud together). The weekly full check skips the same names, so it does not fail every week because of them (P184, derived from P159). A final pass with such names is still SKIPPED_FILES and does not retire the year (P83). Not covered: precomposed and decomposed twin names (E4) give no log line; such names do not count toward the 200-path rerun cap (`Classification.CappedCount`); the cap stays for locked or unreadable files only.
- Only source errors count. A file held open on the NAS still blocks deletions [exp A7] (open point 2).
- A skipped changed file is missing from NAS main (its old copy is in `_versions`) until it is readable. P70 accepts this [exp A10].
- `--retries 3` repeats the whole sync for one denied file [exp B2]. With the rerun, `--retries 1` is used. rclone still waits `--retries-sleep` after the last attempt (30 s measured), so that is lowered as well [local exp, finding 5]. Shown with real rclone on local folders (`experiments/2026-12-03_local_rclone.md`); still to show in product code, over SMB and from a snapshot (Proof 4).

**Code:** new: exclude-list builder (pure, beside `rclone/jsonlog.go`), rerun in the runner. Kept: locked-path evidence (`core/runner/locked.go`). Changed: one mail per locked file (A6).

## 7. NAS (P24, P46, P59, P90, P92, NAS-1, CAP-1)

- **Wake:** Wake-on-LAN, then wait for port 445.
- **Connect:** `WNetAddConnection2` with the saved account. A 1219 clash is cancelled and retried.
- **Shut down:** `shutdown /m \\host /s` (always a full shutdown; Fast Startup needs `/hybrid`), then checked. Mail after 3 failed nights.
- Wake and shutdown can be turned off for an always-on NAS. The NAS's own timers are the fallback plan (P90).
- **NAS account:** a local **non-admin** user that alone may write to the share (P92). Grant it "Force shutdown from a remote system" directly; as a non-admin its token is not filtered (V27, accepted, P102–P107).
- rclone writes to the UNC path with `--backup-dir`. A changed or deleted file is **moved** to `_versions\<year>\<run time>` first (P46). In every test a file left main only into `_versions` [exp A1, A7, A8].
- `_versions` older than the set period (default 90 days, editable in settings, P112) is purged, only on a confirmed clock, and only when the marker guard passed (or adopted) on at least one pass of the run: a destination that is not ours is never purged (SAFE-2, review R1-6).
  - **[d6]** The period cannot be set below 30 days (P121; the code allows 7 today, `config/validate.go:114`). A typing mistake would otherwise purge everything on the next run.
  - **[d6]** Only folders whose names match the program's own run stamp are purged.
- Warn on the dashboard at 80% full; never delete to make room.
- **If Local System cannot connect (error 1312):** switch the NAS remote to rclone's own SMB backend, which logs in itself without a Windows logon session (Proof 5b). P52 chose Local System; a dedicated account was never tested for snapshots [exp B1], so the fallback is the SMB backend, not a service account.

UNPROVEN: wake, connect and shutdown on real servers as Local System (Proof 5); full disk (Proof 6).

**Code:** kept: `nas/wake.go`, `nas/connect.go:41`, `nas/shutdown.go`, `nas/versions.go`. Changed:

- the purge runs unless the clock is verified wrong (`nas/versions.go:136`); it must run only on a confirmed clock;
- the version stamp assumes `FYyy-yy` (`:56`).

## 8. Cloud (P24, P34, P74, CORE-6)

- rclone GCS backend, the client's service-account key, `--gcs-no-check-bucket`, storage class Standard.
- **Flags (P174):** `--track-renames` (default hash strategy) is on for the cloud transfer and the NAS has it already; a rename is a server-side copy, not a deletion (section 9). `--check-first` is **not used** for either target (it was removed; experiment E1 showed a cut-off run left changed files missing from main).
- Old versions are kept by bucket versioning and a rule deleting noncurrent versions 90 days after they become noncurrent, with no count limit.
- Soft delete (on by default, 7 days) keeps each removed version about 7 more days at cost (V32).
- The key cannot read bucket settings, so **setup enables the cloud only after the owner confirms them**. There is no runtime copy-only mode.
- **[d6]** The confirmation is stored (who, when) and the runner checks it: a cloud run without it is BLOCKED (P121). A deletion in a bucket without versioning cannot be undone.

UNPROVEN: the client's bucket keeps versions 90 days (Proof 7).

**Code:** kept: `cloud/gcs.go`, `cloud/env.go`, flags (`rclone/argv.go:302`). Changed: B2, fault taken from file names (`rclone/transport.go:44`).

## 9. Deletions and large-deletion mail (P43, P45, SAFE-1 to SAFE-6)

- Applied in the same run, never held.
- Source missing, empty or root unlistable: no run (SAFE-1). A half-empty drive is covered only by the mail and 90 days of versions.
- Destination without this install's marker: not written until a user accepts (SAFE-2).
- Deletions are counted per year from rclone's log. Over the limit (10% of files, at most 500, at least 20): one critical mail with the count and folders, retried until sent (P164).

- **[d6] Counting on the NAS.** A changed file and a deleted file both leave main by a move to `_versions`, but the log tells them apart [local exp, findings 7–9]: a deleted file gets a line with the message `Moved into backup dir`; a changed file gets only `Moved (server-side)`. Counting distinct objects with `Moved into backup dir` gave the exact number in 3 of 3 runs, including a night cut off with 8 changed files still queued. It agrees with rclone's `deletes` figure. `renames` and `serverSideMoves` must not be used: they include every move.
- **[d6] Counting in the cloud:** lines with the message `Deleted`. **(P174)** The cloud transfer now uses `--track-renames`: a rename is a server-side copy, a `Deleted` line for the old name, then `Renamed from "<old>"` on the new name. `CountDeletions` drops any `Deleted` object that is the old name of a `Renamed from` line (reported as `renames_excluded`). On the NAS a rename logs only `Renamed from`. There is no pre-run dry-run count, so nothing else to change.
- Shown on local folders with rclone 1.76.0 only. Over SMB and against a real bucket it is still to be shown (Proof 8).
- **[d6]** The limit is measured against the number of files at the destination recorded by the last good run. No extra listing is made for it.

UNPROVEN: the same log lines over SMB and from a real bucket (Proof 8).

- **Mail count (P164).** The large-deletion mail goes **once**, retried until it is sent. It is not repeated daily (P45 asked for once a day for 3 days; P164 replaced that). For a critical fault only, a reminder follows every 7 days while it stays open.

**Code:** changed: hold, approval and `--max-delete` removed (`rclone/argv.go:297`, `core/guard/g3.go`, `core/runner/decision.go:107`). Kept: limits (`config/defaults.go:16`), marker guard.

## 10. Financial years (P11–P17, P33, P56, P71, P78, P83–P85, FY-1 to FY-11)

```text
(date opens) --> OPEN --1 April--> FINAL DUE --final good--> RETIRED
                                      | after the night of 30 April
                                      v
                                    HELD --"7 more days"--> FINAL DUE
                                         --"accept and retire"--> RETIRED
```

- Per destination. The current year always; the next year from 1 January, 00:00 IST (P181; default `fy.overlap_activate_on = 01-01`, was `12-31`). Its folder is created even offline, unless the date is plainly wrong (P56, P68).
  - A config saved with `12-31` keeps it: the whole config is written on save, so the new default does not reach an existing `config.toml`. No production install of the Go build exists; a trial-box config saved before P181 must be changed to `01-01` by hand or on the settings page.
- **Folder creation (P182):** before creating a year's folder the program lists the source's direct subfolders and uses any folder that matches that year (`fy.MatchFolder`); only if none does is one created, named in the style of the previous year's folder (`fy.StyledName`: `FY 26-27` gives `FY 27-28`, `fy26-27` gives `fy27-28`, `FY2026-27` gives `FY2027-28`), or `FYyy-yy` when there is none to copy. Pure rule `fy.PlanFolder`; file work `source.CreateFYFolder`, used by maintenance and by the runner's `create_folder` step. Other folders (`Archive`) are never touched.
- **Final backup** counts only if all of these hold (P14, P83, P84):
  - it started on or after 1 April;
  - nothing was skipped;
  - its check passed, including a full comparison of that year.
  - A run without a snapshot may count.
- The last chance is the night of 30 April, ending 06:00 on 1 May (P84). As built (P218): the deadline is checked at the 05:00 maintenance, so the night of 1 May still runs the old year, and the hold with its mail comes at 05:00 on 2 May. A permanently unreadable file means HELD for the user (C2). "7 more days" moves the deadline the same way: the new last day, ending 06:00 the morning after it (P184, derived from P84).
- **Final full comparison (P84, P186).** The final backup of the old year includes a full comparison of that year. If it cannot finish one night (the window or budget ran out, or it could not check), that night stays SUCCESS with **no failure mail**; the year stays open (FINAL DUE) and the comparison runs again the next night. If no clean comparison is made by 06:00 on 1 May, the year is HELD (P84, P186). A comparison that finishes and finds a difference goes through repair and a second check (below).
- **Empty old year (P185).** An old year whose folder is empty at its final backup is unusual, so it is **not retired automatically**. It is held like a year whose final backup did not succeed, with a mail, and someone decides with the existing buttons ("7 more days" or "accept and retire"). The hold and the mail happen when the empty final pass is seen, not only after 1 May (this timing is the interpretation recorded with P185).
- **Names ending in a dot or space (P159, P184).** Such a pass is SKIPPED_FILES (section 6), so it does not retire the year (P83); the owner is told once per year folder.
- Retired years are never backed up again or removed (P13, P30, P71).
- **Names:** `FY`, optional space, `-` or `_`, two- or four-digit years one apart, any case (P17, P85). The source name is used at the destination and remembered.
  - **[d6] The destination name is fixed at the first backup (P117).** If staff later change only capitals or spacing, the same destination folder is used. Otherwise the whole year would be uploaded again under the new name and the old copy would go stale.
- **[d6] Final backup and repair:** if the full comparison finds differences, repair runs (section 12); if the second check is then clean, the final backup counts.
- **[d6]** The full comparison of the old year runs only after a pass that ended SUCCESS, so April nights with a skipped file do not spend hours comparing.
- A backed-up year folder renamed or missing: stop that year, send a critical mail, never recreate it (P78); backup resumes once staff restore a proper name (P115). An empty next-year folder that was deleted is created again, without a critical mail (P116). Two folders for one year: that year stops on both destinations with one mail naming the folders, and resumes once only one is left (P192).
- Installed in April: current year only (P33). Whole mode: none of this.
- **Old years and the archive (P178).** The program handles only the year folders and leaves every other folder at the source root alone, for example `Archive` next to `FY 26-27` and `FY 27-28`. The archive of old years is uploaded by hand by us, outside the program, once; nothing is moved later. A finished year is never deleted at a destination and later changes to it are not backed up (P179).

**Code:** kept:

- state machine, deadline, extend and retire (`core/fy/final.go`);
- next-year creation (`core/maint/fyactions.go`).

Changed:

- **Year folder resolution (built 2026-12-04):** one pure rule, `fy.PlanPass`, decides each year pass's folder from the listing of the source root the pass reads (the snapshot, or the drive) and the destination name remembered for the year on that destination. Every reader uses it: the runner (`planYearFolder`: source path, size step, transfer, checks, `create_folder`), the audit (`audit.yearFolder`), and maintenance (no folder is made for a year backed up anywhere). Restore offers every folder at the destination that matches a year, as named there.
  - The destination name is stored at the first copy of the year per destination (settings `fy_dest_name:<target>:<FY>`, written when the copy starts, never changed; P117). Its presence means "backed up before". A year copied before this change (a backup row whose copy started, no key) keeps the canonical `FYyy-yy` it was written to, and that name is stored at its next copy.
  - A year backed up to either destination (one source folder for both, so a year copied to the NAS only is "backed up" for the cloud pass too) with no matching folder: FAILED **AAM-FY-05** (critical, class `yearfolder`). Two or more matching folders: FAILED **AAM-FY-06** (critical, class `yearfolder`, P192). Both are decided in `guard.Decide` after the walk, for any pass order, and are one incident per year without a target (one mail for the NAS and the cloud together, P164). The incident closes, with one "resolved" mail, when a backup pass of the year on either destination finds its one folder (G1 ran and did not fail) or ends good; it counts as AT RISK in the reports. The audit stops with the same codes and does not compare.
  - A year never backed up to a destination whose folder is missing may be created (order 0 or 2, P116, P182), as before.
  - `fy.LooksLikeYear` (look-alike names) is not shown: P136 allows only a reliable warning, and `FY` followed by a digit matches too much;
- R5: locked or copy-only runs retire a year (`core/runner/runner.go:723`, `fystate.go:34`).

New: remembered names, the P78 stop, the final full compare. Removed: retired-year watch (`core/verify/retiredwatch.go`).

## 11. Time check (P22, P160, P166, P171, P188, TIME-1 to TIME-5)

**Version 1 (P188), built:** one read-only rule on every server, domain controller or not. The program never changes the time (no Windows Time start, no `w32tm /resync`). Backups pause, with one critical AAM-CLK-03 mail (P49, P164), only when the clock is behind the last known good time or more than 1 hour off internet time (a certificate-date error counts as far off). 5–59 minutes off: backups run with no mail, but no purge, year step or last-good update. No internet time and nothing wrong: backups run. One mail per episode; the episode ends on positive evidence with one resolve mail. Wired through `core/clockwatch` into `sched`, `runner` and `maint`; an unreadable clock state pauses. Not yet: a paused run's rows end MISSED at due plus budget, not at 06:00 (d6, needs the window gate of section 3). The P166/P171 text below is the fuller design; its resync part and the 5-minute mail are deferred to v1.1.

Replaces the older design (pause whenever the clock cannot be checked: P29, P55, P72; ask Windows to resync only: P87).

**Servers that are not domain controllers (P166).**

1. Trust the Windows clock by default.
2. Keep a saved **last known good time**. A clock earlier than it is wrong. This catches a dead battery with no internet.
3. While running, compare the clock with the machine's running time about every minute, to detect a jump.
4. When internet time is reachable, compare with it. Tolerance: 5 minutes.
5. When in doubt (a jump, or a difference over the tolerance): start the Windows Time service if it is not running, trigger a sync (`w32tm /resync`), and check again. If the clock is now right, carry on with **no mail**.
6. **Pause and mail** only when the clock is behind the last known good time, or still disagrees with internet time after the sync. Windows does not correct an error above its own limit by itself (15 hours in one Microsoft table, 48 in another), so a clock years out stays paused until a person fixes it (Proof 9).
7. Offline with nothing wrong: the backup **runs**. This replaces P55 and P72 (no internet, no backup).

The scheduler queues nothing (backups, reports, maintenance) while the clock is judged wrong, so no rows are written under a wrong clock (P160). The clock-ahead rules (commit 901602f, `core/schedule/clockahead.go`) stay as a safety net. The setup check reports when Windows time sync is not configured.

**Domain controllers (P171).** Detected by `Win32_ComputerSystem.DomainRole` 4 or 5. The client's server is one (P167, P168).

- The program **never changes the time**: it does not start the Windows Time service and does not run `w32tm /resync`. It only reads the time status and the event log.
- One mail (P164) when the clock is more than 5 minutes off internet time.
- Backups **pause only** when the clock is behind the last known good time, or more than 1 hour off internet time.
- If the domain's time server has no external source, a person sets one at install (`RUNBOOK.md`); the program never does.
- P171 says "other servers keep P166 unchanged". It does not say which other P166 steps (last known good time, jump detection, scheduler gate) apply on a domain controller; they are assumed to, except the sync in step 5.

| Situation | Not a domain controller | Domain controller |
|---|---|---|
| Clock agrees with internet time, or internet cannot be reached and nothing looks wrong | run | run |
| Off by more than 5 minutes (or a jump seen) | start Windows Time if needed, resync, recheck; right: carry on, no mail | no sync; one mail |
| Still off after the sync | pause, critical mail | not applicable |
| More than 1 hour off internet time | pause, critical mail (after the sync) | pause, critical mail |
| Behind the last known good time | pause, critical mail | pause, critical mail |

- Run records dated in the future are ignored and reported (TIME-5).
- **[d6]** The gate is one state for the whole program, set by the check and read by the scheduler, the runner, the purge, year closing and repair. A confirmed result is reused for 10 minutes.
- **[d6] Clock years out:** the HTTPS check then fails on the certificate's dates. That error is treated as **verified wrong**, not "cannot check", so the critical mail is raised and stored (SC-44, P121).
- **[d6]** Durations inside a run use the monotonic clock (section 3).
- **[d6]** When the internet returns after several paused nights, one summary mail is sent, not one per night (P35, P164).
- The internet check uses a Google HTTPS `Date` header (existing; needs only port 443).
- Planned wiring (`PROGRESS.md`): an unreadable domain role is treated as a domain controller; one mail per episode; the drift reading is reset after a sync; the old 10-minute rule in `clockcheck` goes.

**Code:** kept: `clockcheck/check.go`, `core/schedule/clock.go` (pure verdict), `winsys/timesvc.go`. To change: wire the verdict into the scheduler and runner; the certificate error in `clockcheck` `fetchDate` counts as wrong; `w32tm /resync` is allowed in the tool allow-list for non-domain-controller servers only.

## 12. Verification and self-repair (P18, P99, VER-1 to VER-3)

- **After each run, both destinations:** `rclone check --one-way --files-from-raw copied.txt --combined`, hashing **the files just copied** from the same snapshot. Local and GCS share MD5, so the cloud check compares contents once `--size-only` is dropped (V19, Proof 14).
  - It also uses `--no-traverse`: rclone looks up each listed file instead of listing its folder. In a VSS snapshot a file held open and grown in place keeps its old size in the folder entry, so a listing-based check failed a correct copy (A1, 2026-12-04, `experiments/2026-12-04_a1_open_grown_file.md`). The weekly full check still lists folders, so such a file shows as different there and is repaired (copied again), which counts as clean.
  - `--files-from-raw` cannot be combined with excludes. The list is explicit, so none are needed.
  - rclone skips, without an error, a listed file it cannot find at the source. So the quick check passes only when the `--combined` file was read, at least one file was compared, and every listed file has an entry or, on a pass that read the live drive (no snapshot, or after a lost one), is gone from the source when the check ends (deleted or moved since the copy; changed during the run, excused). Nothing vanishes from a snapshot, so there a missing entry is never excused. Otherwise "could not check" (AAM-CHK-02) (review R1-5). A "changed during the run" excuse needs a source time between the sync start and the check's end (R1-13).
  - Its time limit is 30 minutes, or what is left of the pass's time when that is more (as the full check, P120): it hashes every copied file at both ends (review R1-9).
  - The check steps run without the rclone stall watch: no stats counter moves while rclone hashes one large file. Each has a wall limit. The sync keeps the stall watch at 180 identical stats lines (3 hours) (review R1-2).
- **Weekly:** a full `rclone check --combined`. The old year's final backup includes one (P84).
  - **[d6] Same snapshot as that night's backup (P118).** The weekly check follows that destination's backup and reads the same snapshot, so every difference is a real fault. With a fresh snapshot, files staff changed in between would look the same as damage. If the backup did not end SUCCESS or SKIPPED_FILES, the check waits for the next night.
  - **Catch-up of a missed check night (P224, P226 b; replaces the 14-day rule of review R2-7).** If a destination's check night (NAS Saturday, cloud Sunday) is missed or leaves no check record (server off, MISSED, failed before the check step, clock pause), the full check runs on the next night the backup runs, and stays owed on later nights until a run finishes one. `verify.FullCheckDue` decides it: with no record since the last regular check night it returns `check_missed`, but only when the destination and year had a backup row on or before that night (`FirstRow`; a new install or a new year folder had no check to miss). A finished result ends it, so at most one catch-up per check-night cycle; the catch-up does not cancel the next regular check night (two checks in a row are accepted). An unreadable history skips the catch-up (the regular night still checks). The AUDIT_INCOMPLETE and backup-not-good retries (P120) are unchanged. After a Friday-to-Monday shutdown both checks land on Monday night and share the night's time limit; one may end AUDIT_INCOMPLETE and retry on Tuesday.
  - **[d6] "Verify now"** in the daytime uses a fresh snapshot. Differences in files changed after the last good backup are listed as "changed since backup"; they are not faults and are not repaired.
- **Self-repair (P99):**
  1. Take the paths marked `*` (different) or `+` (missing at the destination) from the check file.
  2. Copy them again **from the same snapshot the check read** (a fresh read could copy a file changed since): `rclone copy --files-from-raw repair.txt --ignore-times`. NAS repairs keep `--backup-dir`, so the bad copy goes to `_versions`, in a run folder of its own (stamped at the repair's start, one minute later when that equals the sync's): rclone overwrites a file already in the backup folder, and the sync's folder holds the night's old good versions (review R1-4).
  3. Check those paths again.
  4. Report what still differs.
  - Without `--ignore-times`, a file with the same size and time is skipped (SC-07).
  - Only when the source could be read, the destination marker is right and the clock is confirmed.
  - Never delete as part of repair: `-` lines are left to the next sync.
  - **[d6]** No repair when more than 1% of the compared files (at least 50) differ: report only. That many points to a wrong destination or snapshot, not to damage (P121).
  - The conditions are accepted (P103); Proof 17 tests them.
- Skipped and excluded paths are listed, not compared. A check that compared nothing is never VERIFIED.
  - **[d6]** VERIFIED needs at least one compared file. An empty year folder gives "nothing to compare", a separate result.
    - Weekly check and "Verify now": the row ends SUCCESS with reason `nothing_to_compare` (the nightly check's word), never VERIFIED. A year whose last good backup had nothing to copy is still checked, without `README_FY.txt` (R4).
- Hashing took about 50 s per GB [exp B2]; 400 GB is over 5 hours [inf] (Proof 10).

**Code:** kept: NAS check from `copied.txt` (`rclone/argv.go:324`), weekly audit (`core/audit/audit.go`). Changed: the cloud check uses sizes only (`rclone/argv.go:333`); R4 (`core/audit/audit.go:263`); B9. New: `copied.txt` for cloud passes (today only the NAS leg writes it, `core/runner/runner.go:646`); the repair step.

## 13. Statuses (CORE-10, FY-6)

| Status | Meaning | Backed up | Final |
|---|---|---|---|
| SUCCESS | All copied, deletions applied, check passed | yes | **yes** |
| SKIPPED_FILES | Same, except named unreadable paths | yes | no |
| PARTIAL | Window ended or errors remained. A night that stops at the time limit (`time_limit`) is on the dashboard only; AAM-RUN-01 is mailed once when it happens `notifications.time_limit_nights` nights in a row (default 3, 1 to 14) for the same destination and year (`cfg.TimeLimitMailNights()`, P190, P201, P262, C1, P164) and closes on a good night | no | no |
| CHECK_FAILED | Check found a difference that repair did not fix | no | no |
| FAILED, BLOCKED, MISSED, ABANDONED | Did not complete | no | no |

A run is good only if every year's pass is (FY-11). A file skipped 3 nights is critical.

**Code:** changed: `core/status/status.go` (LOCKED_FILES renamed, COPY_ONLY removed). Today a locked file gives PARTIAL (`rclone/classify.go`).

## 14. Alerts, watchdog and heartbeat (P8, P35, P45, P49, P93–P98, P100, C1)

**Mail.**

- `notify` is the only path to mail. Critical mail is stored first, retried until sent, and never sent twice.
- Mail only on trouble, plus the scheduled reports (P93). Critical mail only for the P49 list, plus repeated skipped files or missing snapshots. Everything else goes to the dashboard (C1).
- **(C1, built on branch `mail-c1`)** Whether a fault is mailed is decided per code in `core/faults/mailpolicy.go` (`faults.Mailed`, each entry with its document reason), not by its kind. Dashboard-only faults (AAM-NAS-06, AAM-CLK-02, AAM-FY-03, AAM-AUD-02, AAM-RUN-02, AAM-RUN-06, AAM-SYS-10, AAM-RUN-07) are still stored as open incidents but get no first mail, hold, reminder or resolve mail. Every such incident is listed in the weekly and monthly reports (open faults); on the status page only one with a destination and year colours that row amber (AAM-CLK-02 and AAM-FY-03 have no destination, and AAM-NAS-06 has no year, so in year mode they do not show there; AAM-SYS-10 shows as the restored-database banner). Warnings mailed by an explicit decision stay mailed: AAM-RUN-01 (P190) and AAM-RUN-03 (P201), each only after `notifications.time_limit_nights` nights in a row without a full night (default 3; one shared count, `notify.timeLimitNights`, input `RunFactsIn.TimeLimitMailNights`, P262; a MISSED budget night is dashboard-only until then), AAM-DST-14 (P183), AAM-SVC-02 and AAM-SVC-04 (P155 kill mails).
- **(A2)** A failed reminder of a critical incident is tried again only 30 minutes (`MailResendAfter`) after the failed attempt. **(A1)** The start sweep raises an older abandoned row again only when its earlier run end is not on record (no Event Log marker or no incident notification for that run).

**Three layers, Windows first.** The owner accepted 3 restarts then give up (P94), alerts only (P96) and kill only when frozen (P98). The mechanism below is accepted (P102).

1. **Crash** (the process exits): Windows service recovery restarts it 3 times, then takes no action (section 2). No code beyond the setup entry.
2. **Watchdog task** (Task Scheduler, SYSTEM, every 10 minutes and at boot; `aam watchdog`, short-lived):
   - **Stopped** (start type automatic, no fresh maintenance flag): start it, **at most once per 24 hours**. After the 3 Windows restarts this is the fourth and last try. If the service is found stopped again within 24 hours, do not start it; send one alert.
     - Today's code allows 3 starts per rolling hour, up to 72 a day (`watchdog/watchdog.go:61`, `:146`), which breaks P94.
   - **Frozen:** the service is running, but its heartbeat is older than 30 minutes on **two checks in a row**. Two checks, so a clock correction alone does not trigger it. Then kill the process (P98), and treat stop-pending over 10 minutes the same way.
     - Killing the service closes its job object, which ends rclone.
     - Windows counts the kill as a failure and restarts the service within the same 3.
     - The heartbeat is written every minute by the scheduler tick (`core/sched/heartbeat.go`, `core/sched/tick.go:119`), not by the backup worker. So a long rclone run does not make it stale. To confirm at build: the tick never waits on the worker (Proof 15); otherwise P95 breaks.
     - **[d6]** Code read: the tick writes the heartbeat and then makes database calls in the same loop. If one blocks, later heartbeats stop and a healthy service would be killed. So every database call in the tick has a time limit, and the worker never holds a transaction while rclone runs (P121).
     - **[d7]** Kill rules (P152): two stale readings at least 5 minutes apart with the heartbeat value unchanged; a pass over 15 minutes after the previous one only starts a new count; at most one frozen kill per 24 hours, a second freeze raises AAM-SVC-03 and is not killed; STOP_PENDING over 10 minutes is killed as before.
    - **[d7]** A heartbeat dated in the future by up to 30 minutes is fresh. More than 30 minutes ahead and unchanged since the last pass, it is stale (P152; replaces the d6 rule that a future heartbeat is never stale).
   - **Morning check** (first watchdog pass after 07:00, once a day):
     1. For each scheduled destination (not manual or off), work out from the schedule when it was last due.
     2. **Per open year (P201):** the open years are the years of the destination's passes since then (a retired year is not open). A year progressed if it has a run since then that ended SUCCESS or SKIPPED_FILES, a PARTIAL `time_limit` pass or a MISSED budget pass, or if its pass is still running or queued with a fresh service heartbeat (P95).
     3. A destination is fine only if every open year progressed. Otherwise it is missed, with the years that did not progress named. With no pass at all it is missed too. Send one combined mail per morning, naming each missed destination and its years (P8, P164, P201).
     4. **Nights not run (P225, P226).** Before step 2, `watchdog.OffNights` counts back from the last due time (at most 14 nights, stopping at the later of `installed_at` and `schedule_changed_at:backup:<target>`) the nights no backup attempted. A night is attempted if a row started in [due, next due), if a row is RUNNING or QUEUED with the service alive, or if a MISSED `budget` row was queued before its night's stop (`schedule.QueuedInTime`: the night ran out of time, P201). It is not attempted if it has no row, only a gap row, or only a MISSED `budget` row queued after the stop (the service started late: the server was off). The answer is the same whether the watchdog runs before or after the first tick at a 09:00 boot. Two or more such nights in a row (a weekend included) give one AAM-SYS-03 listing them inside `last_good` ("nights not run: Fri 4 Dec, Sat 5 Dec, Sun 6 Dec"); it is critical (P226 a) and repeats every 7 days while open. One such night gives no mail when the watchdog's previous pass (`State.LastRun`) is older than its due time, which means the server was really off (P226 c): the next night catches up. With the server on (a pass after the due time) or an unknown previous pass the mail goes as before (P8). "Server was off" and "service not running" cannot be told apart in the rows and are treated alike. A late-queued MISSED `budget` row is not a "limited" night for notify (`timeLimitNights`), so AAM-RUN-03 does not follow. The dashboard shows every missed night as a MISSED row as before.
     - An unreadable database is also an alert.
     - Only the watchdog sends this mail.
     - This replaces "24 h period + max hours + 2 h grace" (`watchdog/overdue.go:32`), which assumes a daily schedule and fires after about 30 hours.
   - **[d6] Watchdog state** (last start, stale count, last morning check) is one small file. If it cannot be written, the watchdog only alerts and starts nothing, so a bad file cannot cause a restart loop.
    - **[d7]** (P154) A read error: that pass starts nothing, kills nothing, saves nothing, and raises AAM-SYS-15 (watchdog state cannot be written or read). A parse error: a fresh state is written with last start = now.
    - **[d7]** An unreadable maintenance flag counts as present, unless its file time is more than 2 hours old.
  - **[d7] Start timing (P153):** a stopped service is started, or "stopped again" raised, only after it has been seen stopped for 16 minutes, so Windows recovery goes first. START_PENDING over 30 minutes raises AAM-SVC-01 as an alert only; it is never killed.
   - **[d6]** A service set to disabled or manual is never started; the morning check still reports missed backups.
   - **[d6]** The service and the watchdog take mail from the same stored queue; a mail is claimed before sending so it cannot go twice (A3).
    - **[d7]** (P155) The claim is made in the database before each send and lasts 15 minutes. When notify cannot send, the watchdog sends direct mail. A kill mail stays pending and is retried each pass for up to 24 hours. A duplicate is preferred over no mail.
    - **[d7]** (P156) Watchdog mail also goes to `notifications.support` (empty by default).
   - **Sending:** the task runs as SYSTEM, so it decrypts the mail password itself (DPAPI machine scope, V34) and queues through `notify`. If the database cannot open, it sends directly (`watchdog/fallback.go`). This fixes R1 and R2. Its mail goes to the firm's alert list and to us (P94). It sends alerts only; reports come from the service (P96).
3. **Outside heartbeat (optional, P100):** after each run the service pings `notifications.healthcheck_url` (existing, `notify/healthcheck.go`; empty by default). It is the only layer that notices a server that is switched off. Nothing requires it.

**Accepted delays (P97):** these wait until the next good backup, and nothing is built for them:

- files changed between two runs;
- queued files cut off at the window end (open point 1);
- a skipped file's main copy.

**Fault codes (watchdog):** AAM-SVC-01 (stopped again, start failed, stuck starting), AAM-SVC-02 (stop-pending kill), AAM-SVC-03 (frozen again, not killed), AAM-SVC-04 (frozen, killed), AAM-SYS-03 (missed backup), AAM-SYS-11, AAM-SYS-12, and **[d7]** AAM-SYS-15 (watchdog state cannot be written or read; no automatic restarts).

**Code:** kept: `notify/`, `mail/`, `setup/task.go`, the watchdog's kill and stop-pending rules. Changed:

- start limit per 24 h;
- two-check freeze rule;
- morning check instead of `overdue.go`;
- R1, R2 (`cli/cmd_watchdog.go:25`, `watchdog/watchdog.go:216`);
- A1–A4; warnings mailed (C1); A8.

## 15. First upload, core part (P58, P76)

- No good run yet means **first upload** (existing rule). The full first upload (about 400 GB) is **one continuous run, done separately by us** and not by the nightly schedule (P58, P177); the install notes are in `RUNBOOK.md`. The code below still lets nightly runs continue a first upload within the window.
- Meanwhile "not finished" mails stay quiet. FAILED for other causes still mails (P8).
- The 10-hour session and the daytime bandwidth schedule go.

**Code:** kept: `core/runner/firstupload.go:25`. Changed: `FirstUploadSessionHours` (`:14`), `SeedBWLimit` (`config/defaults.go:13`).

## 16. State and off-server copies (P75)

- **On the server:**
  - settings;
  - the SQLite database: runs, years, folder names, snapshot IDs, incidents, unsent mail, users, audit trail;
  - run logs;
  - DPAPI-encrypted secrets (`store/`, `secrets/`).
  - The secrets cannot be decrypted on another machine (V34).
- **Off the server:**
  - the backups, each with this install's marker;
  - a **pen drive** with the cloud key and passwords; setup asks a person to confirm it.
- A fresh install adopts the destinations through the marker accept flow (SAFE-2). Run history is lost [inf].

## 17. Setup checks (P60, P64, P75, C6)

Setup and `aam doctor` check:

- Local System; recovery actions (`sc qfailure`); the watchdog task;
- a test snapshot, its storage location, maximum and existing snapshots;
- the source is readable;
- NAS: wake, connect, marker, `_versions` writable, shutdown, password expiry (SC-34);
- cloud probe and versioning confirmation;
- internet time and time zone;
- test mail;
- Windows Update restart inside the window (P60);
- certificate faults;
- the pen drive.

### Installer (P110)

The Inno Setup wizard asks, then `aam install --answers <file>` does all the work; no setup logic lives in the wizard.

- **Asked:** install location; source folder and mode; NAS address, share, user, password and MAC address; bucket and key file; mail account and app password; alert and report lists; admin login. Schedules and the rest take defaults.
- **Done by setup:** files, folders and permissions, service and recovery, watchdog task, firewall rule, saved secrets, destination markers, then the checks above and a test mail.
- **A failed check does not undo the install** (for example, NAS off): it is named at the end and on the dashboard, and fixed there. This holds for the cloud check too (P197): a bad key, bucket or network is reported prominently, raised as the cloud incident on the dashboard, and the install completes (exit 0). A re-run with an answers file merges it into the existing `config.toml`: only the keys it gives change (P267, I1 #103). `admin_password` is required on a first install (P198). Install checks run as the installing administrator, not the service; `aam doctor` is the check as the service, and detected values are printed, never written to config.
- The answers file holds passwords: readable by administrators only and deleted when setup ends, also on failure.
- **Not done by setup** (RUNBOOK): NAS user, share permissions and wake-up settings; creating the bucket, its versioning and lifecycle; the mail app password; the pen drive.
- **Editable later:** every answer except the install location can be changed in the dashboard (guided settings page, below). A change takes effect at the next run, or after a restart for the restart keys (P227; the page says which). Changing the source or a destination runs the checks again and goes through the marker accept flow.

**Code:** kept: `doctor/`, `setup/probes.go`. New: snapshot, storage, recovery, Update-time and password-expiry checks. Installer faults I1–I6, and the missing service stop (V2), block release.

### 2.1 changes (wave 2; PR numbers are the packages)

- **Install wizard (Z1 #104, Z2 #108, `installer/aam.iss`).** Three modes: first install; upgrade (the `AamBackup` service `ImagePath` points to a file that exists, else `{autopf}\AAM Backup\aam.exe`); reinstall on kept data (`config.toml` exists, program not installed), which skips every settings page, shows one "Earlier settings found" page and runs `aam.exe install --quiet --report` with no answers. New pages: Internet (proxy), Mail server (Gmail, Microsoft 365, other host and port), Dashboard port. Every page checks format, range and folder before Next, mirroring `config/validate.go`. A pre-install check page (group `preinstall`; Next blocked on a FAIL row; with `--upgrade` on upgrade) and skippable test buttons (cloud, trial mail, NAS, wake-up, shutdown) run `aam check --answers <file> --only <group>`; results go to the install report as PASS, WARN, FAILED or NOT TESTED. Not yet run on a machine: only compiled and tested by the key-shape tests.
- **`aam check` (I2 #105, `setup/check.go`, `cli/cmd_check.go`).** Verb `aam check [--answers <file>] [--only g1,g2] [--upgrade] [--i-know-it-shuts-down]`; groups preinstall, mail, nas, wol-send, nas-reach, nas-shutdown, gcs. One line per check, `id<TAB>PASS|WARN|FAIL|NOT_TESTED<TAB>message<TAB>fix`. Writes nothing, needs no admin rights (not elevated is a FAIL line). Exit 0 whenever checks ran, 1 when they could not run, 2 usage. Also in I2: doctor `gcs_access` predicts every state the target guard blocks (#51); doctor rows `network_proxy` and `tls_supplied` (full mode).
- **Accounts and audit trail (P281, P282).** One Admin and named Users (table `users`). The session cookie names the user and the password epoch; the gate loads the user row on every request, so a reset or removal ends sessions at once. Access levels are set per route in `web/routes.go`. What people do is written to `audit_events` (never a secret value, never a typed unknown name), kept 400 days, shown on Audit Trail (Admin) and in "Who Did What" of the reports; the sentences are in `report/people.go`. A report emailed by hand is a normal `weekly_report` or `monthly_report` run with trigger manual. Single-use form tokens, the login address limit and the user change limit are in memory and reset at a restart.
- **Guided settings page (U1 #91).** Field kinds number, select, time, date, schedule, check, lines, text; no JavaScript; a plain hint under each field, the error under the field, nothing half-saved (one bad field: 422, nothing written). `guards.*` and `jobs.weekly_audit` are no longer on the page (posted values ignored, WARN `config_field_ignored`). New fields: night window, `time_limit_nights`, `network.proxy`; `network.proxy` is a restart key and the restart notice carries a Restart button.
- **Folder browser and Check now (U2 #107).** `GET /settings/folder` lists drives, then folders only (admin, fresh login); "Use this folder" only prefills `source.path` (not saved until Save). `POST /settings/check` runs the nas and gcs groups, `POST /settings/testmail` the mail group; one at a time (409), 20 s per group, nothing saved. Wake-up, nas-reach and shutdown groups are not reachable from the web.
- **Dashboard port in use and restore folder (T1 #95).** After 3 failed listens in a row `serveDashboard` raises AAM-WEB-01 once through notify and writes Event Log id 103; the incident closes when the server has run 1 s. The restore default folder is `restore.DefaultRoot()` = `%SystemDrive%\Restored`. The revoked-session set keeps at most 1000 entries (#80 L4). Supplied certificate: P265.
- **Rollback refusal (K2 #106).** `setup/rollback.go` `configFor203` runs before the maintenance flag, the stop and the swap, and refuses with exit 1 when `config.NotFor203` is not empty (P268). The firewall failure on upgrade is a warning (P197).
- **Reports (R1, wave 1 #93).** The weekly period is Monday 00:00 IST to the next Monday 00:00 IST, Monday to Sunday, so the Sunday and Monday nights are in it (`report.Weekly`, #43). A report whose send fails with MAIL-01 or MAIL-02 is tried again 30 minutes later, at most 6 tries in all, then FAILED with a dashboard incident (`report/retry.go`, #56). A report period that ended before the install ends SUCCESS with the reason `not_installed`, shown as "No report: this period ended before AAM was installed" on the run page and by the CLI (#78).
- **Mail and proxy (M1 #94).** Port 465 is implicit TLS; other ports STARTTLS, TLS 1.2 minimum (P263). The proxy reaches rclone (child environment only), the clock check and the healthcheck ping (P264).

## 18. To prove

| # | What | How | Pass |
|---|---|---|---|
| 1 | WMI snapshot on Windows 10/11 | B1, B2 on such a machine, as SYSTEM | Create, read, delete work |
| 2 | Shadow storage; "Previous Versions" kept | Trial box, Previous Versions on E: | Theirs survive; location reported |
| 3 | Tally from a snapshot while open | Tally install | Opens without repair |
| 4 | Skip rerun in product code; `--retries 1` | A10 cases, local rclone | Deletions applied, SKIPPED_FILES. **Groundwork done locally:** log rules and the source-open probe (section 6); product code remains |
| 5 | NAS wake, connect, shutdown as Local System | Two servers, 14 nights, plus another mapping; non-admin NAS user with the shutdown right | No fault |
| 5b | rclone SMB backend as the NAS remote (only if 5 shows 1312) | Same, with `--backup-dir` | Moves to `_versions` server-side; no fault |
| 6 | Full NAS disk | Small virtual disk as share | Each file in main or `_versions` |
| 7 | GCS versions 90 days; soft-delete cost | Test bucket | Noncurrent present, current untouched; bytes measured |
| 8 | Deletion count from log | Known deletions, NAS and bucket | Counts match. **Done locally** (exact, including a cut-off night); SMB and a real bucket remain |
| 9 | Clock rules (P188) | Lab clock off by minutes, then by years; a domain-controller lab case | Every server alike: no sync; minutes off: no pause, no mail; over 1 hour off or behind the last good time: one mail, paused |
| 10 | Weekly check time | 200 GB on trial box | Fits the plan |
| 11 | Lost snapshot in product code | B3 through the runner | FAILED, no rerun, nothing deleted |
| 12 | Gentle stop (`--check-first` is not used, P174; the experiment name is historical) | Rerun A11 (done as A12) | Queued files absent from main (accepted, P97) |
| 13 | Same-size change within 2 s | Rerun B4 with and without `--modify-window 2s`, content check | Every change copied; then drop the flag (V18). **Done locally:** with the flag 8 of 20 changes were never copied; without it 20 of 20, and no false copies (NTFS to NTFS). The flag is removed in phase B; SMB to a real NAS is rechecked in phase H |
| 14 | Cloud check compares contents | Change one object's bytes in a test bucket, same size | Reported as different |
| 15 | Watchdog and recovery | Trial box lab copy: crash 4 times; stop; suspend; long rclone run | Recovery restarts 3 times only; one start per 24 h; frozen killed; long run not killed; one mail each |
| 16 | Upgrade over a running install | Installer on Server 2016 with the service running, silent | Service stopped first, new binary, service back, no "in use" |
| 17 | Self-repair | A9 memory-mapped change, weekly check | File recopied, then matches |
| 18 | Defender and SmartScreen on the unsigned build | Clean Server 2016 and Windows 11, Defender on | No detection or quarantine |

## 19. Stack and tools (final)

Rule: do not reinvent; prefer Windows and rclone features; keep it simple; swap a working library only for a clear gain; EXE install (C6). Support columns:

- "2016": tested on the Server 2016 trial box.
- "10/11": Windows 10 and 11. **Nothing has been run on Windows 10/11.** The Go 1.21+ floor is Windows 10 or Server 2016 (V5).

"Delete" lists candidates. Check their callers at build time.

| Need | Chosen | Custom code that remains | Existing code to delete | 2016 | 10/11 |
|---|---|---|---|---|---|
| Service host | `golang.org/x/sys/windows/svc`, `svc/mgr` | lifecycle in `app` | `.\AamBackupSvc` account: `setup/account.go`, its use in `setup/answers.go`; user creation in `winsys/user_windows.go`. The account is never deleted: left in place, reported only if a service used it (P248) | existing service runs | untested |
| Crash restart | Windows service recovery (3 restarts, then none) | one setup entry | none | documented; Proof 15 | same API |
| Watchdog | Task Scheduler task (`schtasks /XML`) running `aam watchdog` | start, freeze and morning-check rules (`watchdog/`) | `watchdog/overdue.go` period math | Proof 15 | untested |
| Scheduling | own minute tick and `runs` table (no library; Task Scheduler cannot see runs, V6) | `core/sched`, `core/schedule` | catch-up-at-any-hour path in `core/sched/tick.go` | built | untested |
| Copy engine | rclone 1.76.0 child process, kill-on-close job object | argv builder, JSON log reader, exclude-list builder, statuses | dry run (`rclone/argv.go:258`, `core/runner/measure.go`), `--max-delete` and hold (`core/guard/g3.go`, `core/runner/decision.go`), COPY_ONLY mode, retired-year watch (`core/verify/retiredwatch.go`) | rclone 1.76.0 on 2016 [exp] | untested |
| Window stop | rclone `--max-duration --cutoff-mode SOFT` | budget and time sharing (pure) | daytime session and bandwidth schedule (`core/runner/firstupload.go`, `config/defaults.go`) | [exp A11] | untested |
| Source snapshot | Windows VSS, WMI `Win32_ShadowCopy` via PowerShell 5.1 CIM; delete via CIM or `vssadmin delete shadows` | create, delete, list and ID ledger (`winsys`, `store`) | none (new) | [exp B1–B5] | **untested; docs say unsupported** (Proof 1) |
| NAS connection | `WNetAddConnection2` (fallback: rclone SMB backend) | 1219 retry, fault mapping | none | loopback only [exp]; Proof 5 | untested |
| NAS wake | own magic packet (about 20 lines; libraries add nothing) | `nas/wake.go` | none | Proof 5 | untested |
| NAS shutdown | `shutdown.exe /m /s` | result check | none | Proof 5 | untested |
| NAS old versions | rclone `--backup-dir` | 90-day purge (`nas/versions.go`) | none | [exp A1–A8] | untested |
| Cloud | rclone GCS backend; bucket versioning, lifecycle, soft delete | setup confirmation | none | no real bucket yet (Proof 7) | untested |
| Checks and repair | `rclone check --combined`; `rclone copy --files-from-raw --ignore-times` | reading the check file, repair conditions | cloud `--size-only` (`rclone/argv.go:333`) | [exp B2] | untested |
| Clock | HTTPS `Date` header (stdlib); read-only Windows Time status; `w32tm /resync` on non-domain-controller servers only (P166, P171) | verdict and pause gate (`core/schedule/clock.go`) | none | Proof 9 | untested |
| Mail | `wneessen/go-mail`, SMTP 587 STARTTLS | retry (`mail/retry.go`), outbox in `notify` | none | not with real Gmail yet | untested |
| Database | `modernc.org/sqlite` (pure Go, CGO off) | `store` | none | built | untested |
| Settings | `pelletier/go-toml/v2` | `config` | none | built | untested |
| Secrets | DPAPI machine scope via `x/sys/windows` | `secrets` | none | built | untested |
| Logs | own daily file rotation (`applog`); Event Log via `x/sys/windows/svc/eventlog` | as is | none | built | untested |
| Reports | `johnfercher/maroto/v2` (PDF) | `report` | none | built | untested |
| Dashboard and logins | stdlib `net/http` with `CrossOriginProtection`; argon2id (`x/crypto`) | per-person logins in SQLite (P44, P281, P282) | shared role passwords (replaced by per-person logins) | built | untested |
| Outside heartbeat | HTTP ping to a healthchecks-style URL (optional, P100) | `notify/healthcheck.go` | none | — | untested |
| Installer | Inno Setup EXE (C6), service stopped in `PrepareToInstall` | `setup/upgrade.go`, `setup/rollback.go` (I1–I6 to fix) | none | Proof 16 | untested |
| Code signing | none in v1 (P108); see `research/code_signing.md` for v2 | none | none | — | — |
| Build | Go 1.26 module, toolchain 1.27.4, windows/amd64, CGO off; `go mod tidy` (V36) | `tools/build.ps1` | none | smoke test each toolchain | untested |

## 20. Risks from tool choices

| Risk | Settled by |
|---|---|
| WMI snapshot unsupported or failing on Windows 10/11 (V11) | Proof 1 |
| Our snapshot evicts the firm's "Previous Versions" copies, or storage lands on `C:` unbounded (V15) | Proof 2, SC-47 |
| Error 1312 for `WNetAddConnection2` as Local System (V25) | Proof 5, else 5b |
| Wake from full shutdown depends on firmware (V28); remote shutdown refused for a filtered admin token (V27) | Proof 5 |
| `--modify-window 2s` hides a same-size change (V18) | Proof 13 |
| Cloud check compares only sizes today | Proof 14 |
| Recovery loops for ever (V1); watchdog revives a crash loop; freeze rule kills a healthy long run | Proof 15 |
| Installer replaces `aam.exe` while the service runs (V2) | Proof 16 |
| Repair copy is a no-op without `--ignore-times` | Proof 17 |
| Defender flags the Go binary or rclone (V9) | Proof 18 |
| `w32tm` will not fix a clock more than 15 h out (V30); on a domain controller the program never syncs (P171) | Proof 9 |
| Gmail app password revoked by a password change (V31) | SC-41 test |
| Soft delete and versions raise cloud cost (V32) | Proof 7 (measure) |
| A new Go toolchain drops Server 2016 (V5) | build smoke test on the trial box each release |
| Server 2016 out of support from 13 January 2027 (Microsoft's listed end); the client stays (P101) | not a test: TLS and Defender updates are watched by the doctor's certificate check |

## 21. Open points

1. **Window stop on the NAS:** queued changed files stay absent from main until the next run (old copies in `_versions`), whether or not `--check-first` is used (it is not, P174) [exp A11, A12]. **Accepted** (P97); nothing is built.
2. **Files held open on the NAS** can still block that night's deletions, even with read-only staff access [exp A7]. The next night applies them.
3. **Shadow storage location and size:** report only (P105).
4. **A change missed in repeated runs:** 3 of 9 lab cycles [exp B4]. Proof 13 settles it.

## 22. Build order

**[d6]** The build follows the phases in `PLAN.md` (P122), which regroup these steps: steps 5 to 8 and 10 all change the same run pipeline, which is rewritten as one piece. The steps and their pass conditions below still apply.

Each step is tested through the real wiring.

| Step | Work | Pass |
|---|---|---|
| 1 | Proofs 1, 2, 4, 11, 13 | Recorded in `experiments/`; this document updated |
| 2 | Local System; drop the service account; fourth recovery entry | Starts as SYSTEM on the trial box (lab copy); `sc qfailure` shows no action after 3 |
| 3 | Watchdog: start limit, freeze rule, morning check, mail (R1, R2, A1–A4, C1) | Proof 15 |
| 4 | Clock gate (P166, P171), pause, purge gate, R3 | Test clock: no run or purge while the clock is judged wrong; resumes |
| 5 | Window, budgets, time sharing, defaults (NAS Saturday, cloud Sunday checks) | Nothing scheduled outside 23:00–06:00; both years progress |
| 6 | Remove dry run, hold, `--max-delete`; count from log; excludes | Deletions applied; one mail, retried until sent (P164) |
| 7 | Snapshot, leftover cleanup, fallback | Locked file copied; killed run's snapshot removed at start |
| 8 | Skip rerun, statuses, R5 | A10 cases pass; no retirement with a skip |
| 9 | Year names, P78 stop, final full compare | Rename gives one mail, no destination change |
| 10 | Cloud hash check, R4, weekly checks, self-repair | Proofs 14, 17; no false VERIFIED |
| 11 | First-upload quiet | No "not finished" mail during the first upload |
| 12 | Setup checks | Doctor reports each item on the trial box |
| 13 | Installer wizard (P110), service stop, I1–I6, settings without restart (R7), `go mod tidy` | Proofs 16, 18 |
| 14 | Proofs 5, 6, 7, 9, 10; 14-night trial | Destinations match the source |

## 23. Owner decisions on this draft

All proposals of draft 5 were accepted (P102–P107). Code signing (P108) and AI access (P109) are v2. The draft 6 rules were accepted as P117–P122.
