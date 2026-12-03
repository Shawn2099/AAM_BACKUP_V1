# AAM Backup: core architecture (draft 4, 2026-12-03)

Replaces draft 3 (stale from P69). Covers the core: backup, years, time, safety, checks, and the alerts they depend on. IDs: requirements from `PRD.md`, decisions (P*, C*) from `DECISIONS.md`, scenarios (SC-*) from `SCENARIOS.md`, experiments (A*, B*) from `experiments/2026-12-03_locks_vss.md`. Code paths are under `v2/internal/`.

**How to read.** **Code:** says kept, changed or new. **[exp]** shown on the trial box; **[inf]** inferred, not run. **UNPROVEN** items refer to section 18. Rule (P64, P77, P81): use rclone and Windows features, keep sound code, add nothing unasked, assume nothing about one machine.

## 1. Shape

```text
Windows server (source drive, also a file share)
 Service aam.exe, Local System
   scheduler       every minute: is the night window open, what is due?
   backup worker   one job at a time: snapshot -> rclone -> NAS share or GCS bucket
   light worker    reports, housekeeping
   dashboard
 Watchdog task     every 10 minutes: service alive? backups overdue?
 Database          runs, open years, incidents, unsent mail, audit trail
```

**Code:** kept: one service, no scheduler library, rclone 1.76.0 as a child process, pure decision packages (`core/guard`, `core/fy`, `core/schedule`), import layers (`paths/imports_test.go`).

## 2. Service and account (P52, P82)

- Runs as **Local System**: SYSTEM can make snapshots, Local Service cannot [exp B1].
- Reaches the NAS with a saved NAS user name and password (P82).
- Windows service recovery restarts a crash (1, 5, 15 minutes).

**Code:** changed: setup creates `.\AamBackupSvc` (`setup/account.go`); install as LocalSystem instead. Kept: recovery (`setup/service.go:23`).

## 3. Scheduling and the night window (P53, P57, P62, P68, P73, P80, CORE-8)

- Jobs run only 23:00 to 06:00: NAS at 23:00, cloud queued behind it, weekly full check Saturday night.
- One job at a time. A failed destination ends its own run; the queue moves on (P42).
- Run limit = the smaller of its budget (counted from the **actual start**; defaults set during the build) and the time left to 06:00.
- **Gentle stop:** rclone `--max-duration` with `--cutoff-mode SOFT` starts no new file and lets transfers in progress finish [exp A11]. A hard kill later stays as backstop.
- Nothing runs in the daytime. Each run is a full mirror, so the next window covers a missed night (P73).
- With two open years, each pass gets the remaining time divided by passes left, so neither is always last (FY-11) [inf].
- Settings are read when a run starts.

**Code:** changed: defaults cloud 18:00, NAS 01:00, check Sunday 06:00 (`config/defaults.go:11`, `:41`, `:24`); catch-up at any hour and budget from scheduled time (`core/sched/tick.go:228`, `:291`); targets built once (`app/app.go:129`, R7). Kept: SOFT cutoff (`rclone/argv.go:300`), hard kill (`core/runner/runner.go:667`). New: window gate, time sharing (pure).

## 4. One backup run

A run is one destination on one night, one pass per open year (or one for whole mode). A failed pass does not stop the next.

```text
1 clock      internet time confirms the clock, else no run (section 11)
2 snapshot   of the source volume; else the drive itself (section 5)
3 prepare    rclone version, local disk; NAS: wake, connect; free space
4 guards     right destination (marker); source present and not empty
5 transfer   rclone sync per pass; one rerun skipping unreadable paths (section 6)
6 verify     quick check from the same snapshot (section 12)
7 record     status per pass, counts, incidents
8 finish     delete snapshot; NAS: purge old versions, shut down
```

- **The dry run goes.** It planned deletions for the approval hold, which P43 removed. Without it one unlistable folder no longer stops all copying (R6) [inf].
- Excluded: `~$*`, `~WRL*.tmp`, `Thumbs.db`, `desktop.ini` (CORE-11), with `--ignore-case` so `$Recycle.Bin` in any case is caught (B3).
- Never `--ignore-errors`: it moved every file under an unlistable folder out of main [exp A10].

**Code:** kept: runner flow (`core/runner/runner.go:414`), marker guard and adopt (`core/runner/measure.go:468`), empty-source walk (`source/walk.go`). Changed: dry run removed (`rclone/argv.go:251`, `core/runner/measure.go:683`); excludes (`rclone/argv.go:44`); a failed database read fails the pass (B6). New: snapshot step.

## 5. Source snapshot and fallback (P54, P67, P69, CORE-11)

- Snapshot the volume holding the source (found from the path, P64) with the built-in WMI class `Win32_ShadowCopy`, through PowerShell. `vssadmin create` and `diskshadow` exist only on Server.
- rclone reads `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\<path>` directly; no link needed [exp B2].
- Record the snapshot ID before use; delete it after verification. At service start and before each snapshot, delete recorded leftovers only; never other snapshots (P67). WMI snapshots survive a crash until deleted [exp B1].
- Locked files are read from the snapshot; a file denying the service stays denied (section 6) [exp B2].
- **No snapshot:** retry once, then run from the drive with the same rules (P54, P70). Dashboard says so; several nights in a row is critical.
- **Snapshot lost mid-run:** rclone exits 3, deletes nothing, loses nothing [exp B3]. FAILED, no skip rerun; next night repeats.

UNPROVEN: Windows 10/11 (Proof 1), change-storage location (Proof 2), Tally consistency (Proof 3), lost snapshot through the product (Proof 11).

**Code:** new: create, delete, list in `winsys` (owner of system tools); IDs in `store`. No new library. Recheck B4, junction source (`source/walk.go:46`).

## 6. Skip unreadable files, still apply deletions (P70, SAFE-7)

Any read error makes rclone skip **all** deletions [exp A1, A6]. The tested way round [exp A10]:

1. Run the sync.
2. If it failed only on source reads, build an exclude list from the JSON log: `Failed to copy` and `Failed to calculate src hash` give a file; `failed to open directory` and `error reading source directory` give a folder and all below it. Escape special characters.
3. Rerun once with `--exclude-from`. Deletions are applied; an unlistable folder's copy stays untouched.
4. Name skipped paths on the dashboard and in the run.

- No rerun if the snapshot is gone or the source root failed: it would exclude healthy files [exp B3, inf].
- No third attempt; a failed rerun is PARTIAL [inf].
- Only source errors count. A file held open on the NAS still blocks deletions [exp A7]; Open point 4.
- A skipped changed file is missing from NAS main (old copy in `_versions`) until readable; P70 accepts this [exp A10].
- `--retries 3` repeats the whole sync for one denied file [exp B2]; with the rerun, `--retries 1` should do [inf] (Proof 4).

**Code:** new: exclude-list builder (pure, beside `rclone/jsonlog.go`), rerun in the runner. Kept: locked-path evidence (`core/runner/locked.go`). Changed: one mail per locked file (A6).

## 7. NAS (P24, P46, P59, NAS-1, CAP-1)

- **Wake:** Wake-on-LAN, wait for port 445. **Connect:** `WNetAddConnection2` with the saved account; a 1219 clash is cancelled and retried. **Shut down:** `shutdown /m \\host /s`, checked; mail after 3 failed nights. Wake and shutdown can be turned off for an always-on NAS.
- rclone writes to the UNC path with `--backup-dir`: a changed or deleted file is **moved** to `_versions\<year>\<run time>` first (P46). In every test a file left main only into `_versions` [exp A1, A7, A8].
- `_versions` older than 90 days is purged, only on a confirmed clock.
- Warn on the dashboard at 80% full; never delete to make room.

UNPROVEN: wake, connect, shutdown on real servers as Local System (1312 seen before) (Proof 5); full disk (Proof 6).

**Code:** kept: `nas/wake.go`, `nas/connect.go:41`, `nas/shutdown.go`, `nas/versions.go`. Changed: purge runs unless the clock is verified wrong (`nas/versions.go:136`); version stamp assumes `FYyy-yy` (`:56`).

## 8. Cloud (P24, P74, CORE-6)

- rclone GCS backend, client's service-account key, `--gcs-no-check-bucket`.
- Old versions kept by bucket versioning and a 90-day noncurrent rule, no count limit. The key cannot read bucket settings, so **setup enables the cloud only after the owner confirms them**; no runtime copy-only mode.

UNPROVEN: the client's bucket keeps versions 90 days (Proof 7).

**Code:** kept: `cloud/gcs.go`, `cloud/env.go`, flags (`rclone/argv.go:302`). Changed: B2, fault from file names (`rclone/transport.go:44`).

## 9. Deletions and large-deletion mail (P43, P45, SAFE-1 to SAFE-6)

- Applied in the same run, never held.
- Source missing, empty or root unlistable: no run (SAFE-1). A half-empty drive is covered only by the mail and 90 days of versions.
- Destination without this install's marker: not written until a user accepts (SAFE-2).
- Deletions counted per year from rclone's log. Over the limit (10% of files, at most 500, at least 20): critical mail with count and folders, once a day for 3 sent mails, retried until sent.

UNPROVEN: the log names every NAS deletion done as a move (Proof 8).

**Code:** changed: hold, approval and `--max-delete` removed (`rclone/argv.go:297`, `core/guard/g3.go`, `core/runner/decision.go:107`). Kept: limits (`config/defaults.go:16`), marker guard.

## 10. Financial years (P11–P17, P33, P56, P71, P78, FY-1 to FY-11)

```text
(date opens) --> OPEN --1 April--> FINAL DUE --final good--> RETIRED
                                      | after 30 April
                                      v
                                    HELD --"7 more days"--> FINAL DUE
                                         --"accept and retire"--> RETIRED
```

- Per destination. Current year always; next year from 31 December, its folder created even offline unless the date is plainly wrong (P56, P68).
- **Final backup** counts only if started on or after 1 April, nothing skipped, check passed (P14). A permanently unreadable file means HELD for the user after 30 April (C2).
- Retired years are never backed up again or removed (P13, P30, P71).
- **Names:** `FY`, optional space, `-` or `_`, two- or four-digit years one apart, any case (P17). The source name is used at the destination and remembered.
- A backed-up year folder renamed or missing: stop that year, critical mail, never recreate (P78). Two folders for one year: back up both, warn.
- Installed in April: current year only (P33). Whole mode: none of this.

**Code:** kept: state machine, deadline, extend, retire (`core/fy/final.go`), next-year creation (`core/maint/fyactions.go`). Changed: exact names only (`core/fy/fy.go:17`); R5, locked or copy-only runs retire a year (`core/runner/runner.go:723`, `fystate.go:34`). New: remembered names, P78 stop. Removed: retired-year watch (`core/verify/retiredwatch.go`).

## 11. Time check (P22, P29, P55, P72, TIME-1 to TIME-5)

| Clock | NAS and cloud backups | Open year | Close year | Purge versions |
|---|---|---|---|---|
| Confirmed | run | yes | yes | yes |
| Verified wrong | **paused**, critical mail | no | no | no |
| Cannot check | **paused**, dashboard, mail when back | folder only | no | no |

- Checked before every run, both modes, from a Google HTTPS `Date` header (existing).
- While paused: recheck every few minutes, ask Windows to resync (`w32tm /resync`), resume in the window. UNPROVEN for large errors (Proof 9).
- Run records dated in the future are ignored and reported (TIME-5).

**Code:** kept: `clockcheck/check.go`. Changed: gate only in FY mode, wrong clock fails, unverified proceeds (`core/runner/runner.go:486`); R3 (`core/sched/tick.go:264`).

## 12. Verification (P18, VER-1 to VER-3)

- After each run, both destinations: hash check of **the files just copied**, from the same snapshot.
- Weekly: full `rclone check` from a fresh snapshot.
- **Self-repair** (P99): copy again the files the check reports as different, then check those files again. Only when the source could be read, the destination marker is right and the clock is confirmed; never delete as part of repair. What still differs is reported. UNPROVEN: that the check compares contents for both NAS and cloud.
- Skipped and excluded paths are listed, not compared. A check that compared nothing is never VERIFIED.
- Hashing took about 50 s per GB [exp B2]: 400 GB is over 5 hours [inf] (Open point 5).

**Code:** kept: NAS check from `copied.txt` (`rclone/argv.go:324`), weekly audit (`core/audit/audit.go`). Changed: cloud checks sizes only (`rclone/argv.go:333`); R4 (`core/audit/audit.go:263`); B9.

## 13. Statuses (CORE-10, FY-6)

| Status | Meaning | Backed up | Final |
|---|---|---|---|
| SUCCESS | All copied, deletions applied, check passed | yes | **yes** |
| SKIPPED_FILES | Same, except named unreadable paths | yes | no |
| PARTIAL | Window ended or errors remained | no | no |
| CHECK_FAILED | Check found a difference | no | no |
| FAILED, BLOCKED, MISSED, ABANDONED | Did not complete | no | no |

A run is good only if every year's pass is (FY-11). A file skipped 3 nights is critical.

**Code:** changed: `core/status/status.go` (LOCKED_FILES renamed, COPY_ONLY removed); a locked file gives PARTIAL today (`rclone/classify.go`).

## 14. Alerts and watchdog (P8, P35, P45, P49, P61, C1)

- `notify` is the only path to mail. Critical mail is stored first, retried until sent, never sent twice.
- Critical mail only for the P49 list, plus repeated skipped files or missing snapshots. All else on the dashboard (C1).
- **Overdue:** after the window, a destination due last night without a good run goes in one combined morning mail (P8) [inf]. Today: about 30 hours (`watchdog/overdue.go:17`).
- **Watchdog** (task every 10 minutes): ends a hung service so Windows restarts it, starts a stopped one, sends overdue mail on its own. After 3 restarts it stops trying and mails (P94). Its mail goes to the firm's alert list and to us (P94).
- Frozen means the service's heartbeat is still stale on two checks in a row (so a clock correction alone does not trigger it); only then does the watchdog kill and restart it (P98). The kill also ends rclone; the next run completes the work.
- The watchdog sends alerts only; reports come from the main program (P96).
- **Missed night:** for each scheduled destination the watchdog works out, from the schedule itself, when it was last due, then looks in the database for a run since then that ended SUCCESS or SKIPPED_FILES. None, and none still progressing, means overdue. A database it cannot read is also an alert. Only the watchdog sends this mail.
- Mail only on trouble, plus scheduled reports; no daily all-clear (P93). A run still making progress at the morning check is not overdue (P95).
- Outside heartbeat provision (P61): the existing `healthcheck_url` ping.

**Code:** kept: `notify/`, `mail/`, `setup/task.go`. Changed: R1, R2 (`cli/cmd_watchdog.go:25`, `watchdog/watchdog.go:216`); A1–A4; warnings mailed (C1); A8.

## 15. First upload, core part (P58, P76)

- No good run yet means **first upload** (existing rule). Nightly runs continue it within the window; the separate task (P58) comes later.
- Meanwhile "not finished" mails stay quiet; FAILED for other causes still mails (P8).
- The 10-hour session and daytime bandwidth schedule go.

**Code:** kept: `core/runner/firstupload.go:25`. Changed: `FirstUploadSessionHours` (`:14`), `SeedBWLimit` (`config/defaults.go:13`).

## 16. State and off-server copies (P75)

- On the server: settings, SQLite database (runs, years, folder names, snapshot IDs, incidents, unsent mail, audit trail), run logs, DPAPI-encrypted secrets (`store/`, `secrets/`).
- Off the server: the backups, each with this install's marker, and a **pen drive** with the cloud key and passwords; setup asks a person to confirm it. A fresh install adopts the destinations through the marker accept flow (SAFE-2); run history is lost [inf].

## 17. Setup checks (P60, P64, P75, C6)

Setup and `aam doctor` check: Local System; test snapshot, its storage location and space; source readable; NAS wake, connect, marker, `_versions` writable, shutdown, password expiry (SC-34); cloud probe and versioning confirmation; internet time; time zone; test mail; Windows Update restart inside the window (P60); pen drive.

**Code:** kept: `doctor/`, `setup/probes.go`. New: snapshot, storage, Update-time and password-expiry checks. Installer faults I1–I6 block release.

## 18. To prove

| # | What | How | Pass |
|---|---|---|---|
| 1 | WMI snapshot on Windows 10/11 | B1, B2 on such a machine | Create, read, delete work |
| 2 | Change storage; "Previous Versions" kept | Trial box, Previous Versions on E: | Theirs survive; location reported |
| 3 | Tally from a snapshot while open | Tally install | Opens without repair |
| 4 | Skip rerun in product code; `--retries 1` | A10 cases, local rclone | Deletions applied, SKIPPED_FILES |
| 5 | NAS wake, connect, shutdown as Local System | Two servers, 14 nights, plus another mapping | No fault |
| 6 | Full NAS disk | Small virtual disk as share | Each file in main or `_versions` |
| 7 | GCS versions 90 days | Test bucket | Noncurrent present, current untouched |
| 8 | Deletion count from log | Known deletions, NAS and bucket | Counts match |
| 9 | Clock resync as SYSTEM | Lab clock off by minutes, then years | Minutes fixed; years reported |
| 10 | Weekly check time | 200 GB on trial box | Fits the plan |
| 11 | Lost snapshot in product code | B3 through the runner | FAILED, no rerun, nothing deleted |
| 12 | Gentle stop without `--check-first` | Rerun A11 | Queued files keep main copy |

## 19. Open points

Settled 2026-12-03 (P83 to P95): final backup without a snapshot, full compare and last night of the final backup, clock resync only, daytime Run now, weekly checks on separate nights, Indian time, NAS power, read-only staff access, watchdog behaviour.

Still open:

1. **Window stop on the NAS:** tested without `--check-first`; queued changed files were still absent from the main folder until the next run (old copies in `_versions`). Removing the flag does not help. **Accepted** (P97): nothing is built for this.
4. **A change missed in repeated runs:** 3 of 9 test cycles did not copy that cycle's change. Suspected cause (not proven): changes 1 to 2 s apart with the same size fall inside `--modify-window 2s`. Retest before release.
2. **Files held open on the NAS** can still block deletions that night, even with read-only access [exp A7].
3. **Snapshot change storage** may land on `C:` with no limit [exp B-lifetime]. Proposed: setup reports it and changes no Windows setting.

## 20. Build order

Each step is tested through the real wiring.

| Step | Work | Pass |
|---|---|---|
| 1 | Proofs 1, 2, 4, 11, 12 | Recorded in `experiments/`; this document updated |
| 2 | Local System; drop service account | Starts as SYSTEM on the trial box (lab copy) |
| 3 | Watchdog and mail (R1, R2, A1–A4, C1) | Stopped and hung service recovered; one mail each |
| 4 | Clock gate, pause, purge gate, R3 | Test clock: no run or purge while unverified; resumes |
| 5 | Window, budgets, time sharing, defaults | Nothing starts outside 23:00–06:00; both years progress |
| 6 | Remove dry run, hold, `--max-delete`; count from log; excludes | Deletions applied; mail on 3 days |
| 7 | Snapshot, leftover cleanup, fallback | Locked file copied; killed run's snapshot removed at start |
| 8 | Skip rerun, statuses, R5 | A10 cases pass; no retirement with a skip |
| 9 | Year names, P78 stop | Rename gives one mail, no destination change |
| 10 | Cloud hash check, R4, weekly checks | Changed object reported; no false VERIFIED |
| 11 | First-upload quiet; morning overdue mail | Mail by 07:00 after a missed night |
| 12 | Setup checks | Doctor reports each item on the trial box |
| 13 | Proofs 5, 6, 7; 14-night trial | Destinations match the source |
