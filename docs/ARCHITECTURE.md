# AAM Backup: core architecture (draft 3, 2026-12-03)

Covers the core: backup, financial years, time, safety, verification, and the alerting that these depend on. Dashboard, logins, reports and installer come later. Requirement IDs are from `PRD.md`. Paths are under `v2/internal/`. Rules marked **UNPROVEN** rest on rclone or Windows behaviour not yet tested.

**VSS is provisional** (P66): every part of this design that mentions a snapshot, and running as Local System, depends on the experiment results.

Nothing may assume a particular drive, size or machine (P64). The picture shows the first client.

## 1. Shape

```text
Windows Server 2016 (E: is the source, and a file share)
 Service aam.exe
   scheduler          asks every minute: what is due, for which destination?
   backup worker      one job at a time: NAS, cloud, checks
                        VSS snapshot of E: -> rclone -> NAS server or GCS
   light worker       reports, housekeeping
   dashboard
 Watchdog task        separate process: is the service alive, are backups overdue?
 Database             runs, open years, incidents, unsent mail, audit trail
```

The service runs as Local System (P52). Kept from today: one service, no scheduler library, rclone as a child process, decisions in pure packages (`core/guard`, `core/fy`, `core/schedule`), and the import layers.

## 2. One queue, separate destinations (CORE-8)

- One worker runs one job at a time.
- Each destination has its own schedule, open years, status, retries and incidents.
- A failed, absent or broken destination ends its own run and the queue moves on.
- A long run delays the next one, by at most its time budget. A budget counts from the actual start.

**Changes:** today's single worker stays. The budget is counted from the scheduled time today, so waiting can turn a run into MISSED.

## 3. Settings (CFG-1, CFG-3)

- Default window 23:00 to 06:00 for every job, every day (P57, P62).
- NAS: wake, back up, check, shut down; both steps can be turned off (P59, P64).
- Schedules, run-time budgets, speed limits (including none), verification and limits are read **when a run starts**, so a saved change applies to the next run.

**Changes:** destination objects are built once at startup (`app/app.go:129`).

## 4. One backup run

A run is one destination and one schedule time. It covers every open year (FY mode) or the whole source, as separate passes; a failed pass does not stop the next.

```text
1 clock     verified wrong -> pause (section 6)
  snapshot  taken after prepare, removed at the end
2 prepare   rclone version, local disk; NAS: wake and connect; destination free space
3 guards    destination is the right one; source present and not empty
4 plan      dry run: what would be copied, moved, deleted
5 transfer  mirror
6 verify    quick check against the same snapshot (section 8)
7 record    status, counts, incidents
```

### Source snapshot (CORE-11). UNPROVEN

- Take a VSS snapshot of the source drive, reach it through a temporary folder link, and run guards, plan, transfer and verification from it. Remove both afterwards.
- Open and locked files are then readable, and nothing changes during the run.
- Remove only snapshots this program created, including leftovers after a crash. Windows "Previous Versions" snapshots are never touched.
- A snapshot lost during a run fails the run. It must never look like deleted files.
- What a snapshot does not give: edits not yet saved on staff PCs, and a guarantee that a database such as Tally was between entries when copied.

**If no snapshot can be made** (P54): retry shortly, then run from the drive itself.

- Copy new and changed files only. Apply no deletions.
- Locked files are listed; the run is never SUCCESS when any were skipped, and never counts as a final year backup.
- A critical mail if it happens on several runs in a row.
- On the NAS, a locked changed file must keep its main-folder copy (SAFE-6). **UNPROVEN**: today's `--backup-dir` flags moved it aside.
- Never use `--ignore-errors` or `--delete-excluded`.

**Changes:** no snapshot today. The service runs as a limited account. `$Recycle.Bin` casing is missed (`rclone/argv.go:45`).

### Deletions (CORE-5, CORE-6, SAFE-3 to SAFE-6)

- Applied in the same run. NAS: rclone moves the old file to `_versions` (`--backup-dir`). Cloud: GCS keeps a non-current version.
- NAS: if `_versions` cannot be written, run copy-only and alert.
- Cloud: today's key cannot read bucket settings (`doctor/checks_cloud.go:161`). The owner confirms versioning and the 90-day rule at setup; the confirmation is recorded and asked again periodically. Without it, copy-only and alert. An automatic check would need an extra bucket permission and new code, neither tried.
- Over the limit (default: 10% of files, at most 500, at least 20): still applied, plus the critical mail (section 9).

**Changes:** over the limit now means copy-only plus an approval (`core/guard/`, `allow_deletes` decisions). The approval, its cap and `--max-delete` as a limit go.

### Guards that remain (SAFE-1, SAFE-2)

- Source missing, empty or unlistable: nothing is deleted.
- A destination without this install's marker is not written to until a user accepts it.
- A measurement that cannot be taken, including a database read, fails the pass.

Because deletions are no longer held, **the empty-source guard is the main protection against a drive fault.** It only catches a completely empty source; a half-empty drive passes it, and is covered by the mail and 90 days of versions.

**Changes:** database errors read as "fine" (`core/runner/measure.go:452`, `:123`, `:146`); unreadable subfolders can give "nothing to back up" (`measure.go:664`).

## 5. Statuses (CORE-10, FY-6)

| Status | Meaning | Counts as backed up | Counts as final backup |
|---|---|---|---|
| SUCCESS | Everything copied and checked | yes | **yes** |
| LOCKED_FILES | Completed except named files (only without a snapshot, or for denied files) | yes, with the files shown | **no** |
| COPY_ONLY | Copied, deletions not applied (recovery not available) | no | no |
| PARTIAL | Time ran out or other errors | no | no |
| CHECK_FAILED | Verification found a difference | no | no |
| FAILED, BLOCKED, MISSED, ABANDONED | Did not complete | no | no |

A file left uncopied for several runs becomes a critical incident, whatever the status. Rule: **only SUCCESS, with its check run and passed, retires a year.**

**Changes:** LOCKED_FILES and COPY_ONLY count as good and can retire a year (`core/runner/runner.go:723`, `fystate.go:42`). With rclone's real log, a locked file gives PARTIAL, never LOCKED_FILES.

## 6. Time (TIME-1 to TIME-5)

| Clock verdict | Backups | Open a year | Close a year |
|---|---|---|---|
| Right | run | yes | yes |
| **Verified wrong** | **paused**, critical mail | no | no |
| Cannot be checked | **paused**, alert (P55) | folder created, not backed up | no |

- Checked before every run, in both modes. While paused, check again every few minutes, try a Windows time resync (**UNPROVEN** that the service account may), resume and catch up.
- Old versions are deleted only when the clock is confirmed.
- A badly wrong date can make the secure time check fail; it then reads "cannot be checked", which also pauses.
- A mail needs the internet, so an outage alert is delivered when the connection returns.
- The scheduler ignores run records dated in the future, and says so.

**Changes:** checked only in FY mode, and a wrong clock fails the run instead of pausing (`core/runner/runner.go:486`); an unchecked clock may still allow year actions (`clockcheck/check.go:55`); future-dated records stop scheduling (`core/sched/tick.go:264`); old NAS versions are purged unless the clock is confirmed wrong (`nas/versions.go:136`).

## 7. Financial years (FY-1 to FY-11)

State per destination and year:

```text
(date opens) --> OPEN --1 April--> FINAL DUE --SUCCESS--> RETIRED
                                       |
                                  after 30 April
                                       v
                                     HELD --"7 more days"--> FINAL DUE
                                          --"accept and retire"--> RETIRED
```

- Opening: current year always; next year from 31 December.
- While two years are open, each run backs up both, records a status for each, and succeeds only if both do. Time running out on one must not leave the other always last.
- FINAL DUE: retried daily; the new year is backed up regardless. HELD: no backups of the old year.
- An install in April or later does not open the previous year.
- **Folder matching:** top-level folders matching `FY`, optional space, `-` or `_`, then two or four digit years one apart, any case. The folder's own name is used at the destination and remembered.
- Two matches for one year: back up both and warn. Near matches are listed on the dashboard. No match: create it in the style of the previous year's name.
- Whole mode has none of this: one pass over everything.

**Changes:** only exact `FYyy-yy` matches (`core/fy/fy.go:17`). The state machine and April deadline largely exist (`core/fy/final.go:124`, `:250`, `:259`). The retired-year watch is removed.

## 8. Verification (VER-1 to VER-3)

- Selectable per destination. Default: after each run, checksum the files just copied (both destinations); weekly, compare everything.
- Excluded and unreadable paths are left out of the comparison and listed.
- A check that did not compare says so; it is never VERIFIED.

**Changes:** the cloud daily check compares sizes only; the audit can report VERIFIED without comparing (`core/audit/audit.go:263`).

## 9. Alerts and watchdog (SAFE-4, SAFE-5, MAIL-1 to MAIL-3)

Part of the core, because the safety rules depend on mail arriving.

- One path to mail. Every critical mail is stored first and retried until sent.
- Large deletions: one a day for 3 days. The days count sent mails, not elapsed days.
- Watchdog: restarts a dead or hung service, mails on its own, reports overdue backups.
- Everything not critical stays on the dashboard. Scheduled reports are mailed.
- A powered-off server tells nobody until the outside heartbeat is built in v2; the core leaves a place for it (P61).

**Changes:** the watchdog is wired without the Windows interface and without mail secrets (`cli/cmd_watchdog.go:25`, `watchdog/watchdog.go:216`); one-off mails are not retried; warnings are mailed.

## 10. To prove before relying on it

1. Local System can create, link and delete a snapshot on the real server.
2. rclone 1.76.0 syncs and verifies through the link, including long and non-English names.
3. A snapshot lost mid-run fails the run and deletes nothing.
4. A large first upload keeps its snapshot for the whole run, with enough shadow storage.
5. A Tally company restored from a snapshot, taken while in use, opens cleanly.
6. Fallback runs: what happens to a locked file's NAS copy.
7. NAS wake, shutdown and connection on the real servers (an unresolved connection error 1312 was seen before).
8. Cloud versioning keeps overwritten and deleted objects for 90 days on the client's bucket.

## 11. Order of work

1. Prove items 1 to 5; change section 4 if they fail.
2. Watchdog and mail delivery.
3. Clock rules and statuses.
4. Snapshot, fallback and deletions.
5. Time budgets and live settings.
6. Year folders and verification.

Each step has a test through the real wiring, not hand-fed inputs.
