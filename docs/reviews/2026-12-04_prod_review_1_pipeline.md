# Production review 1: the backup run pipeline (2026-12-04)

Branch `aam-rclone-go` at `1c90943`. Read-only review of the backup run pipeline against `DECISIONS.md` (P1 to P217), `PRD.md` and `ARCHITECTURE.md`.

Read in full: `core/guard`, `core/target`, `core/snap`, `internal/cloud`, `internal/source` (except `times*.go`), `internal/rclone` (except `version.go`), `core/runner` pipeline files (`pipeline*.go`, `measure.go`, `runner.go`, `budget.go`, `snapshot.go`, `terminal.go`, `finish.go`, `sweep.go`, `yearfolder.go`, `retry.go`, `lock.go`, `locked.go`, `queue.go`, `reasons.go`, `firstupload.go`), `core/verify` (`daily.go`, `fullcheck.go`, `finalclean.go`, `checkdue.go`), `nas` (`smb.go`, `connect.go`, `versions.go`, `purge_target.go`, `prepare.go`, `finish_occurrence.go`). Read in part: `core/runner/fystate.go` (the retire step), `decision.go` (adopt), `occurrence.go` (budgets), `nas/shutdown.go` (the shutdown rule), `core/status`, `core/faults` (`Retryable` only). The files not read are listed under "Not covered".

Method: every finding was traced from the real caller (`runner.executeBackupRun`). Where it says CONFIRMED, it was run: with the pinned `rclone.exe` v1.76.0 on local folders, or with a throwaway Go test in a scratch copy of the module. Nothing in the repository was changed. The probe tests are in `C:\Users\malliath\AppData\Local\Temp\claude\s\930964564994\scratchpad\review1\v2\internal\reviewprobe\probe_test.go` and `C:\Users\malliath\AppData\Local\Temp\claude\s\930964564994\scratchpad\review1\v2\internal\core\runner\zz_review_spin_test.go` (scratch, may be cleared).

## Verdict

The pipeline is carefully built and mostly fails closed: exit codes, missing stats, unknown error lines, a lost snapshot, a missing marker and an unreadable ledger all end FAILED or BLOCKED, not SUCCESS. I found no way for a normal night to lose data or report a false SUCCESS.

It is **not yet ready for the client's server** because of four faults that a plausible situation triggers:

1. The empty-source guard (SAFE-1) can be passed by a source that holds only files rclone ignores (R1-1).
2. The stall watchdog kills a healthy rclone that is hashing one very large file, every night (R1-2).
3. When the database cannot be written (disk full), the backup worker spins at full speed for ever (R1-3).
4. A repair on the NAS overwrites the old version that the same night's sync had just saved (R1-4).

No CRITICAL finding (nothing breaks in normal use). 3 HIGH, 6 MEDIUM, 6 LOW.

## Findings

### HIGH

#### R1-1 The empty-source guard passes when the source holds only excluded files; the sync then empties the destination

- **Where:** `core/runner/measure.go:39-45` (`G1IgnoreNames`), `:595`; `rclone/argv.go:42-53` and `:145-157` (the sync's excludes); `core/guard/g1.go:47-53`.
- **What is wrong:** G1 passes as soon as the walk finds one regular file. Its ignore list is `thumbs.db, desktop.ini, system volume information, readme_fy.txt, .aam_target_mounted`. The sync also excludes `~$*`, `~WRL*.tmp` and, in whole-drive mode, `/$RECYCLE.BIN/**`, `/pagefile.sys`, `/hiberfil.sys`, `/swapfile.sys`, `/DumpStack.log.tmp`. A file the guard counts as "real" but rclone excludes makes the guard pass on a source that is empty for rclone.
- **Failure scenario (year mode):** the contents of `FY 26-27` are deleted or moved by mistake while one Office lock file (`~$ledger.xlsx`) stays behind. G1 passes on that file. `rclone sync` sees an empty source and exits 0. Every file of the year leaves NAS main (into `_versions`) and is deleted in the bucket. The pass ends SUCCESS. Without the lock file the same night is BLOCKED (AAM-SRC-03).
- **Year closing (traced, not run):** in April the same thing on the old year's final backup ends SUCCESS, the full comparison finds nothing at either end (`nothing_to_compare`, which `FullCheckRecord.Clean` accepts, `core/verify/checkdue.go:22-31`), and `retirePrevFYInTx` retires the year (`core/runner/fystate.go:92-93`). P185 says an old year that is empty at its final backup is held, not retired. A retired year is never backed up again.
- **Failure scenario (whole-drive mode, traced, not run; this mode is after v1, P161):** someone deletes the data on the drive in Explorer. The files go to `$RECYCLE.BIN` on the same volume, the guard finds them there (the folder sorts first), rclone excludes them, and the destination is emptied. This is exactly the case SAFE-1 names.
- **Status: CONFIRMED for the year-mode case.** Probe test: `FirstRegularFile` with `runner.G1IgnoreNames` returns `~$ledger.xlsx`, `guard.Decide` gives `proceed` with 5,000 destination files. Real rclone with the product's flags: source with only `~$ledger.xlsx`, destination with 3 files: exit 0, all 3 files moved to `_versions`.
- **What limits the damage:** the large-deletion mail (critical), 90 days in `_versions`, bucket versioning (P205: only 2 older versions, 92 days).
- **Minimal fix:** give the G1 walk the same names as the sync: add `~$*` and `~WRL*.tmp` (prefix and pattern match, any case) and, in whole-drive mode, the whole-drive excludes at the root. Best: one shared list in an L0 package used by both `appendTree` and the walk, so they cannot drift again.
- **Test:** table test over every entry of `rclone.OfficeTempExcludes` and `rclone.WholeDriveExcludes`: a source holding only that name and `destFiles > 0` must give `block` AAM-SRC-03. Add one real-rclone test (`AAM_TEST_RCLONE`) that asserts the destination is untouched.

#### R1-2 The stall watchdog kills rclone while it hashes one very large file

- **Where:** `rclone/stats.go:57-91` (`StallDetector`), `rclone/argv.go:30` (`StallLines = 30`, stats every minute), `rclone/exec.go:390-396` and `:313-317`; used by the sync (`core/runner/pipeline_pass.go:68`), the quick check (`pipeline_check.go:113`), the full check and second check (`:237`) and the repair (`:270`).
- **What is wrong:** the detector kills rclone after 30 stats lines with the same `(bytes, checks, transfers, deletes, renames, listed)`. While rclone computes a hash, none of these moves: they change only when a file is finished. Seen in two places (run): the `--track-renames` step and `rclone check`. Expected in two more (not run): the source MD5 before a GCS upload and the comparison after a NAS copy.
- **Failure scenario:** the source holds one file that takes more than 30 minutes to hash while nothing else is in progress. At the speed measured on the trial box (about 50 s per GB, ARCHITECTURE s12) that is a file of about 36 GB or more (a large PST, a SQL or disk image backup; P137 says such files are backed up as they are). The sync is killed as `stall`, the pass ends FAILED AAM-TOOL-02, the retry is killed the same way, and the same happens every night. If the NAS comparison after a copy behaves the same way (expected, not run), the file is fully copied, killed during the comparison, and the next night's cleanup deletes the partial file, so it is copied again and killed again. For the checks, the weekly full check never finishes, so the year is never VERIFIED and the old year's final comparison never comes out clean.
- **Status:** mechanism CONFIRMED with real rclone at `--stats 200ms`: (a) `rclone check` of one 700 MB file: all six counters flat on every stats line until the file was done; (b) sync of a renamed folder of 300 MB and 600 MB files: flat through the whole hashing, `checks` and `renames` rose only when a file was done. The size at which it bites is PLAUSIBLE: it depends on the server's read speed.
- **Minimal fix:** (1) turn `StallWatch` off for the check, second check and repair steps; each already has a wall limit. (2) For the sync, do not count a stats line as "no progress" while its `checking` list is not empty. In the runs above `checking` held one entry during `rclone check` and during the rename map, but it was empty while rclone hashed the source side of a rename, so (2) alone is not enough: also raise `StallLines` for the sync (the hard deadline and the 45-minute no-output limit stay as the backstop for a real hang).
- **Test:** `StallDetector` test with 60 identical stats lines that carry one entry in `checking`: no stall. Runner test: the check steps are started without `StallWatch`.

#### R1-3 A backup row whose state cannot be written is retried in a tight loop, for ever

- **Where:** `core/runner/runner.go:212-230` (`workerLoop`), `core/runner/pipeline.go:263-272` (`startRow`), `:634-653` (`recordPass` ignores a failed terminal write).
- **What is wrong:** when `MarkRunning` fails, the row is "finished" FAILED, but that write fails too, so the row stays QUEUED. `recordPass` sets `p.done` whatever the write said, the run ends, and `workerLoop` picks the same row again at once. There is no wait and no attempt limit. The audit path does wait `TickInterval` on a store error (`finish.go:204`, `:218`); the backup path does not.
- **Failure scenario:** the program's disk fills up (SQLite then reads but cannot write), or the database file is damaged or locked for writing. The heavy worker uses a full core until someone notices, on a 2-core production domain controller (P167, P168: nothing may destabilise it). Each turn also goes through the clock step; once the stored "confirmed" result is older than 10 minutes that is a new clock check per turn (traced in `clockStep`; `core/clockwatch` was not read and the probe had no clock wired).
- **Second effect, same cause (traced, not run):** a terminal write that fails once after the row was started leaves the row RUNNING until the next service start. ARCHITECTURE s14 says the morning check reads a RUNNING row with a fresh heartbeat as progress (P95), so that night would raise no alarm (the watchdog code is another reviewer's).
- **Status: CONFIRMED.** Probe test: a database trigger makes every `UPDATE runs` fail; in 3 seconds the worker went through the run about 2,600 times and the row was still QUEUED.
- **Minimal fix:** in `executeBackupRun` (or `workerLoop`), when a row's state write failed, wait `TickInterval` before looking at the queue again, as the audit path does. For the second effect: `recordPass` tries the terminal write again a few times before it gives up.
- **Test:** the probe test above, asserting at most a handful of attempts in the period.

### MEDIUM

#### R1-4 A NAS repair overwrites the old version that the same night's sync saved

- **Where:** `core/runner/pipeline_check.go:256-260` (repair gets the pass's `backupDir`), `core/runner/pipeline_pass.go:433-438` ("one `_versions` folder per night"), `rclone/checkrepair.go:67`.
- **What is wrong:** rclone overwrites a file that is already in the `--backup-dir` folder. The sync moves yesterday's good copy of a changed file to `_versions\<night>\file`. If the full check then finds tonight's new copy damaged, the repair moves the damaged copy to the same path. Yesterday's good copy is gone. The live-drive retry (P175) shares the folder too: a file copied from the snapshot and changed again before the retry would overwrite the saved old version the same way (traced, not run).
- **Failure scenario:** a check night; `ledger.dat` changed today; its new copy on the NAS is damaged (bad write, bad sector). After the repair, main holds the right new file, but `_versions` holds the damaged copy and not yesterday's version. CORE-6 and P46 promise that the old version stays recoverable for 90 days.
- **Status: CONFIRMED** with real rclone: after sync, `_versions/N2/ledger.dat` = "v1 good old version"; after the repair copy with the same `--backup-dir`, it is the corrupted content.
- **Minimal fix:** give the repair (and the live-drive retry) its own stamp folder: the stamp of its own start time, moved on one minute if it equals the sync's. The name still matches the purge pattern, so nothing else changes. ARCHITECTURE s6 [d6] ("one night has one folder") needs one line saying a repair has its own.
- **Test:** real-rclone test of the scenario above: after the repair, a file with yesterday's content must still exist under `_versions`.

#### R1-5 The quick check passes when it compared nothing

- **Where:** `core/verify/daily.go:100-105` (`DecideDaily`: exit 0 and no differing entry is a pass, also when `diff.txt` could not be read), called at `core/runner/pipeline_check.go:144`.
- **What is wrong:** `rclone check --one-way --files-from-raw copied.txt` skips, without an error, every listed file that it does not find at the source. If none is found it exits 0 with an empty `--combined` file. `DecideDaily` reads that as a pass. Nothing ties the number of compared files to the number of copied files. ARCHITECTURE s12 says a check that compared nothing is never a pass; the full check keeps that rule (`FullNothingToCompare`), the quick check does not.
- **Failure scenario:** the run reads the drive (no snapshot) and files copied a few minutes ago are moved or renamed before the check; or any future fault that makes the list not match the source (path form, encoding). The pass is SUCCESS with "verified" files that were never compared.
- **Status: CONFIRMED** with real rclone (two listed files missing at the source, present at the destination: exit 0, empty diff) and with the probe test (`DecideDaily` exit 0, no entries: `Pass=true`; exit 0, diff unreadable: `Pass=true`).
- **Minimal fix:** pass the number of listed files to `DecideDaily`; with exit 0 require a parsed diff file whose `=` entries equal that number, else `could_not_check` (AAM-CHK-02). An unreadable diff file is never a pass.
- **Test:** `DecideDaily` table rows: exit 0 with 0 of 2 entries; exit 0 with `DiffParsed=false`. Both must be `could_not_check`.

#### R1-6 Old versions are purged on a destination that the marker guard refused

- **Where:** `core/runner/pipeline.go:837-855` (`purge`), called at `:772`.
- **What is wrong:** the purge runs when the destination was reached (`prepared`), the run was not stopped and the clock is confirmed. It does not ask whether the marker guard passed. When every pass ended BLOCKED (AAM-DST-08 marker of another install, AAM-DST-09, AAM-DST-10, AAM-DST-07), the purge still deletes stamp folders older than the retention under `<root>\_versions` on that share.
- **Failure scenario:** the NAS path now points at another install's backup (a swapped disk, a wrong share). The run is correctly BLOCKED, then deletes that destination's version folders older than this install's retention. SAFE-2: a destination that is not ours is not written to until a user accepts it.
- **Status: CONFIRMED by trace** (`b.markerOK` is read only by the repair rule).
- **Minimal fix:** remember per run whether the TARGET guard gave PASS or ADOPTED on any pass (from the guard verdicts, also when the pass then ended `nothing_to_do` or was blocked by the source), and skip the purge with `why: marker_not_confirmed` when it never did. Do not gate on `b.markerOK` as it is: it is set only when a pass goes on to the transfer, so a night of `nothing_to_do` passes would stop purging.
- **Test:** pipeline rig test: target guard blocks, a 100-day-old stamp folder exists; it must still exist after the run.

#### R1-7 A source folder whose subfolders cannot be listed reads as "empty"

- **Where:** `core/runner/measure.go:596-600` (a walk with `SkippedDirs > 0` only logs a warning), `source/walk.go:105-113`.
- **What is wrong:** when the walk finds no file but had to skip folders it could not list, it has not measured the source. The result is still treated as "no files": SUCCESS `nothing_to_do` when the destination is empty, or BLOCKED AAM-SRC-03 ("source is empty") when it is not. The project rule is that a missing guard measurement is FAILED.
- **Failure scenario:** a new year folder whose content sits under folders the service cannot list (broken permissions, or a folder name ending in a dot, P159). Every night is SUCCESS "nothing to do" while nothing is backed up. With an existing backup the mail says the source is empty, which is wrong.
- **Status: CONFIRMED** by the probe test (year folder holding only `Client A.` with a file in it: `FirstFile=""`, `SkippedDirs=1`, `Decide` gives `nothing_to_do`).
- **Minimal fix:** in `measureWalk`, no file found and `SkippedDirs > 0` gives `Walk{Unlistable: true}` (FAILED AAM-SRC-02). A file found with skipped folders stays a pass, as today (P70).
- **Test:** `measureWalk` test with a fake `SourceFS` returning `SkippedDirs: 1` and no file.

#### R1-8 The marker guard reads its stored facts without checking for errors

- **Where:** `core/runner/measure.go:384-386`.
- **What is wrong:** `adoptedID, _, _ := GetSetting(...)` and the same for `first_run`. A failed read gives an empty adopted ID. With a marker present, `TargetGuard` rule T8 then adopts whatever marker is there and stores it as this install's.
- **Failure scenario:** a database read fails once on the night the destination is not ours (swapped NAS, wrong share). Instead of BLOCKED AAM-DST-08 the run adopts the foreign destination and mirrors into it. Two faults at once, so unlikely, but it is the destination-identity guard.
- **Status: CONFIRMED by reading** (not executed).
- **Minimal fix:** on a read error return AAM-SYS-13 (pass FAILED), as `planYearFolder` already does for its settings.
- **Test:** guard-step test with a store whose `GetSetting` fails: the pass is FAILED and no adopt is written.

#### R1-9 The quick check has a fixed 30-minute limit whatever was copied

- **Where:** `core/runner/measure.go:35` (`StepLimitCheck`), `core/runner/pipeline_check.go:108-113`.
- **What is wrong:** the quick check hashes every copied file at both ends. At about 50 s per GB, 30 minutes covers about 36 GB. A night that copied more is killed at the limit and the pass ends CHECK_FAILED `could_not_check`, although the copy is complete. The next night finds nothing to copy and ends SUCCESS; those files are first compared at the weekly full check.
- **Failure scenario:** the first night after a long outage, or a day on which staff add a large batch of files.
- **Status: PLAUSIBLE** (limit and flow read from the code; speed from ARCHITECTURE s12).
- **Minimal fix:** use what is left of the pass's time (`checkLimit`, as the full check does) instead of a fixed 30 minutes.
- **Test:** pipeline rig test: the check step is given the share's remaining time, not 30 minutes.

### LOW

#### R1-10 Transport faults are matched against message text that contains file paths

- **Where:** `rclone/transport.go:44-56`, `:88-101`. Known as B2 in ARCHITECTURE s8; still present.
- **What is wrong:** patterns such as `billing`, `forbidden`, `timed out`, `internal error` are searched in the whole message, and source-read messages contain the path. A cloud pass with an unreadable folder under `...\Billing\...` that cannot take the rerun (for example more than 200 paths) ends FAILED AAM-CLD-07 ("billing or quota") and not PARTIAL AAM-RUN-02. The status is still "not good"; the cause in the mail is wrong.
- **Status: CONFIRMED by reading.** **Fix:** skip lines that `sourceReadKind` recognises, or remove the object's path from the message before matching. **Test:** `TransportFault` with `error reading source directory: ...\Billing\x: Access is denied.` returns no cloud code.

#### R1-11 The rerun probe reads one byte, so a file locked further in is "readable"

- **Where:** `source/probe.go:44-52`.
- **What is wrong:** a file with a byte-range lock away from its start (rclone: "another process has locked a portion of the file") opens and gives its first byte. The probe says readable, the rerun is refused, the pass ends PARTIAL and that night's deletions are not applied (P70 says they are). Only when the run reads the drive, not a snapshot.
- **Status: PLAUSIBLE.** **Fix:** for a candidate whose message is one of `rclone.LockedTexts`, accept it as unreadable when the open or the first read fails or the message is the "locked a portion" text. **Test:** `DecideRerun` case with such a candidate.

#### R1-12 A failed write of the year's destination name is only logged

- **Where:** `core/runner/yearfolder.go:77-86`, called at `pipeline_pass.go:427`.
- **What is wrong:** if the write fails and the copy goes on, a year whose folder is not in the standard spelling (`FY 26-27`) is copied under that name, but the next night falls back to the standard name (`FY26-27`, the "copied before P117" rule) and uploads the whole year a second time beside the first.
- **Status: PLAUSIBLE** (needs a failed write at that moment). **Fix:** a failed write ends the pass FAILED AAM-SYS-13 before the copy starts. **Test:** store fault at that write; no transfer starts.

#### R1-13 A differing copy is excused when the source file's time is in the future

- **Where:** `core/verify/daily.go:122`.
- **What is wrong:** a `*` or `+` entry is excused as "changed during the run" when the source time is not before the sync start. A file saved from a PC with a wrong clock has a future time for ever, so a damaged copy of it is never reported by the quick check. The weekly full check still catches it.
- **Status: CONFIRMED by reading.** **Fix:** excuse only times between the sync start and now. **Test:** `DecideDaily` row with a source time one year ahead: failing.

#### R1-14 The marker write can leave a `.partial` file that blocks the next run

- **Where:** `rclone/argv.go:251-265` (`BuildMarkerWrite` has no partial suffix and no cleanup).
- **What is wrong:** a power cut during the one-second marker write on the NAS leaves `.AAM_TARGET_MOUNTED.<hex>.partial` in the root. The next probe sees a root that is not empty and has no marker: BLOCKED AAM-DST-10 until someone runs `aam decide adopt_target`.
- **Status: PLAUSIBLE** (very small window). **Fix:** add `--inplace` to the marker `copyto`, or let `ParseLsjsonRoot` not count a partial file of the marker's own name. **Test:** `ParseLsjsonRoot` with that one entry gives `Others == 0`.

#### R1-15 Branch in flight (P213, P214, P215): noted only

- The budget still counts from the scheduled time (`core/runner/occurrence.go:89-101`, `:209-229`); P215 changes it. While reviewing that branch, check that `passLimit`, `stepBudget.limit` and `HardKillGrace` (the checks may run to 30 minutes past the deadline, `budget.go:66-78`) all read the same new deadline.
- A manual cloud run in whole-drive mode gets no deadline at all (`fyBudget` runs only for derived year passes); it is bounded only by `--max-duration` and the stall watch.

## Checked and fine

- **Exit codes and SUCCESS:** SUCCESS needs exit 0, a stats object, `errors == 0`, no fatal flag and no error line of any group (`rclone/pass.go` `cleanRun`). A log that cannot be read gives empty evidence and FAILED "unproven". Exit 10 is always PARTIAL. Exit 3 and a source-root error are FAILED with no rerun.
- **`--max-duration` with `--cutoff-mode SOFT`:** ends exit 10, never SUCCESS (run here: 30 files, `--bwlimit 1M`, 3 s limit: 5 files copied, exit 10, no partial file left, and the one destination-only file was moved to `_versions`, so deletions are applied on a cut-off night as the documents say); a zero or sub-second limit is refused before rclone starts (`BuildTransfer`, `transferPass`).
- **Deletions with unreadable files:** rclone skips all deletions on any read error; the rerun excludes only paths that failed in the log, have no destination-side line, and that the program itself could not open; one unknown error line, a stats gap, more than 200 paths, a missing probe result or a snapshot not confirmed still listed refuses it (`DecideRerun`). An excluded folder keeps its backup copy (SAFE-7).
- **Exclude list:** rules are anchored, glob characters escaped, a final space written `[ ]`, control characters, `..` and backslashes refused; a list that cannot be built means no rerun.
- **Missing or wrong source:** missing root is AAM-SRC-01; unlistable root AAM-SRC-02; empty source with a non-empty destination BLOCKED AAM-SRC-03; a backed-up year folder that is gone AAM-FY-05 and never recreated; two folders for one year AAM-FY-06; an unlistable source root or unreadable year settings fail the pass.
- **Wrong destination:** local destination, missing marker, foreign marker and populated root without marker all block before anything is written; the test write comes after the marker guard. Rule T8 (marker present, nothing adopted yet) adopts without asking; this is the documented reinstall flow (SC-55). An adopt decision can be made only from the newest BLOCKED target row, by a person (`applyAdoptTarget`).
- **Year closing:** only a SUCCESS pass of the previous year, started on or after 1 April, with a stored full comparison that ran to the end (`verified`, `repaired`, `nothing_to_compare`) retires a year; `incomplete` and `could_not_check` do not; a `nothing_to_do` pass holds it (P185). The one hole is the one in R1-1.
- **NAS shutdown:** only when shutdown is on, the NAS was woken by this program, every pass was good, and the host is not this machine; a failed host check skips it.
- **Snapshot:** no snapshot without a ledger row; a ledger error fails the run; any other create failure reads the drive and says so; only recorded IDs are deleted; a lost snapshot is told apart from "listing failed" (`DecideSnapshotLost`); the retry from the drive runs the guards again; release runs on every exit path, panic included.
- **Child process:** rclone runs in a kill-on-close job; stop, wall limit, hard deadline and stall all close the job and wait for the exit; the log tail and wait goroutines end on every path; stdout and stderr are capped. No unbounded wait found in `Tool.Run`.
- **Panics:** `backupRun.run` recovers, ends every open row FAILED AAM-SYS-13 and still releases the snapshot. No nil dereference found on the paths traced (nil target, nil config, no rows, nil plan in whole-drive mode, nil quick-check verdict).
- **Power cut:** a row not yet started stays QUEUED; a RUNNING row is ABANDONED at the next start with one `after_crash` retry inside its deadline and a crash-loop stop; NAS partial files are removed by a filter that was checked against its own result (`ReadPartialCleanup`); snapshot leftovers are cleaned from the ledger at start.
- **Large files:** rclone 1.76.0 logs `Copied (new)` for a 300 MB NAS copy as for a small one (tested), so large files do reach `copied.txt`.
- **Full check:** never VERIFIED without at least one compared file; killed is "incomplete"; `!` entries are "could not check"; `-` entries are never repaired and still fail the check; no repair over 1% (at least 50), without a confirmed clock, marker or readable source.
- **NAS `_versions`:** outside every sync root in both modes; the purge deletes only stamp-named real folders (no links), only on a confirmed clock, through `os.Root`; whole-drive mode requires a folder below the share (`config/validate.go:210-213`).
- **Deletion count:** distinct `Moved into backup dir` (NAS) or `Deleted` minus rename old names (cloud); the large-deletion notice never blocks (P43).
- **Secrets:** the NAS password goes only to `WNetAddConnection2`; the GCS key goes to rclone by environment, and command logs record variable names only.
- **Statuses:** `IsGood` is SUCCESS or SKIPPED_FILES only; only SUCCESS may retire a year; CHECK_FAILED, PARTIAL, BLOCKED, MISSED and ABANDONED never count as backed up.

## Not covered

- Scheduling, time and year rollover rules, the store, notify and mail, install, web and watchdog (other reviewers).
- In-scope files not read: `core/faults` (catalog, codes, mail policy; only `Retryable` was read), `core/status/closes.go` and most of `status.go`, `core/verify/audit.go` and `manualcheck.go`, `source/times*.go`, `rclone/version.go`, `nas/wake.go` and the rest of `nas/shutdown.go` (only their time limits were looked at), `core/runner/destoff.go`, `maintrow.go`, `clockgate.go` beyond `checkClock`, `trace.go`, and the parts of `decision.go`, `fystate.go` and `occurrence.go` outside the adopt, retire and budget functions.
- Real SMB, real GCS and real VSS behaviour was not exercised: the rclone runs here were local folder to local folder on the development PC.
