# Production review, 2026-12-04: all findings

This review checked the 2.0.3 candidate before the pilot (Mon 2026-12-07) and the v1 final (about 2026-12-18).
- Code snapshot: `80e56ae` (`fix-batch-203`). Later commits `573e1d7..f5c161a` fixed UI-M1, L1, L2, L3 and L6.
- Brief given to every reviewer: [BRIEF.md](BRIEF.md).

## Reports

| Report | Reviewer | Scope |
|---|---|---|
| [core.md](core.md) | Opus | `internal/core/*` |
| [io.md](io.md) | Opus | rclone, cloud, nas, source, winsys, paths |
| [data.md](data.md) | Opus | store, notify, report, mail, runlog, applog, config, secrets, clockcheck |
| [surface.md](surface.md) | Opus | web, cli, app, watchdog, doctor, cmd/aam |
| [lifecycle.md](lifecycle.md) | Sonnet | setup, restore, support, buildinfo, password, build scripts |
| [fable_e2e.md](fable_e2e.md) | Fable (lead) | End-to-end flows, and verification of every HIGH/MEDIUM above |
| [user_scenarios.md](user_scenarios.md) | Sonnet | Real-user tests on the real trial install (2.0.2), including weird file names |
| [l53w1_day2_diff.md](l53w1_day2_diff.md) | Sonnet | Lane L53W1 day-2 DIFF root cause |

No reviewer found a BLOCKER. The Fable lead CONFIRMED every HIGH and MEDIUM from the area reviews. The fix batch will update the statuses below.

## Fable verdict

**GO for the Monday pilot in FY mode**, on three conditions:
1. Fix U1, or make it fail closed.
2. Run the E2E-01 install-night control.
3. Run the install-day checks.

**NO-GO for offering whole-folder mode** to any client until SURF-01, E2E-02 and E2E-04 are fixed.

### Before the pilot
1. **U1 (NFC/NFD twins).** Add `--no-unicode-normalization` to the sync commands AND the check commands, then prove it on the trial box against the NAS and the real bucket.
   - Reproduced with rclone v1.76.0: the sync exits 0 with one NOTICE "Duplicate object found in source - ignoring", and `rclone check` reports everything equal.
   - Fallback: treat that NOTICE as an error line.
2. **E2E-01 install-night control (no code).**
   - Files copied, or files at the destination, are above zero for the current year on both destinations.
   - The destination folder is the client's own year folder.
   - `source.path` is the folder that holds the year folders.
3. **Install-day checks (no code).**
   - The clock is within 5 minutes of internet time (CORE-2/E2E-05).
   - `C:\ProgramData\AAM` is owned by SYSTEM or Administrators (IO-3).
   - After the upgrade, the service stays RUNNING and `aam doctor` is clean (LIFE-001).
   - The client is told in writing what is not backed up: alternate data streams, junctions and links, names ending in a dot or space, look-alike year folders.

### Order for the v1 final (~18 Dec)
E2E-05/CORE-2 → E2E-03 + DATA-01 (both before 1 Jan) → E2E-01 code fix → CORE-1 → E2E-06/CORE-3 + SURF-03 → U2, U3, IO-1 → IO-2 → DATA-02, DATA-03, E2E-07, E2E-08 → LIFE-001, LIFE-002, LIFE-004, IO-3 → whole-folder set (SURF-01, E2E-02, E2E-04, E2E-10, #19) → notes and small items (E2E-09, E2E-11..13, CORE-8, SURF-02, SURF-04, U4, U5).

Fable did not review commits `573e1d7..f5c161a`; the 2.0.3 PR review covers them.

## Every finding

Severity is the reviewer's own. Verification: V = verified (traced fully or proven by a test), L = likely.

### Real install (user scenarios, 2.0.2)
| ID | Sev | Finding | Status |
|---|---|---|---|
| U1 | HIGH | NFC/NFD twin names (`café` twice): only the NFD file reached NAS and cloud. The NFC file is silently missing, with no report or mail. | CONFIRMED, reproduced; pre-pilot |
| U2 | MED | Lone-surrogate names are classed as locked files, not bad names. The run is PARTIAL, and rclone refuses all deletions that run. The morning check does mail AAM-SYS-03. | CONFIRMED |
| U3 | LOW-MED | A source file named `NUL` fails on the NAS (access denied) but is copied to the cloud. Reserved names are not in the bad-name classifier. | CONFIRMED |
| U4 | - | AAM-DEL-01 never closes after the files return and clean runs follow; no RESOLVED mail. | REJECTED: `closeDeletionNotices` closes the notice on the first row of a later night, with no mail by design. A RESOLVED mail would be a new owner decision. |
| U5 | - | Weird-name nights ended PARTIAL (AAM-RUN-02) with no mail. | Intended: RUN-02 is dashboard-only; the 07:00 morning check mails SYS-03. Weak point: the mail does not name the files. |
| U6 | DOC | Alternate data streams are not backed up; junctions and symlinks are not followed (`--skip-links`). Undocumented. | open |
| U7 | DOC | The report PDF exists only as a mail attachment; there is no reports folder. RUNBOOK should say so. | open |
| U8 | LOW | `aam help` gave "Unknown command" | fixed in 2.0.3 (#7) |
| U9 | LOW | Source file count 284 vs 283 before the weird-names run is unexplained. | to check |

### End to end (`fable_e2e.md`)
| ID | Sev | Proof | Finding |
|---|---|---|---|
| E2E-01 | HIGH | test | When no folder matches the current year, the program creates an empty one; the pass ends SUCCESS nothing_to_do and every surface shows green "Protected". |
| E2E-02 | HIGH (whole-folder) | reading | AAM-LCK-01 and AAM-NAM-01 can never be raised in whole-folder mode (`run.FY != ""` at `notify/runfacts_io.go:52`, `:126`). |
| E2E-03 | MED | test | The report counts a night as good when one open year ended MISSED budget (`report/model.go:569-577`). |
| E2E-04 | MED | test | A queued or retry row carrying a year, run after a switch to whole-folder mode, syncs the whole source into `<root>\FYxx-yy` (beyond #19). |
| E2E-05 | MED | reading | Same as CORE-2: a clock 5-59 min off breaks next-year activation, retirement and the hold. |
| E2E-06 | MED | reading | Same as CORE-3: maintenance and report rows spin when their state cannot be written. |
| E2E-07 | MED | reading | Incidents with no destination (SRC-05, FY-03, SYS-03) are not shown on the status page. The serial, snapshot and deletion classes do not move the report badge. |
| E2E-08 | MED | reading | The morning check counts any RUNNING row, and last night's QUEUED rows, as progress with no age limit. |
| E2E-09..13 | LOW | reading | A deadline edit is ignored after 1 April; a whole-folder→FY switch opens last year; schedule-change edges; a "could not check" full check leaves no trace; the hidden whole-drive row colours the overall answer. |

Fable CONFIRMED: SURF-01, CORE-1/2/3, IO-1/2/3, DATA-01/02/03, LIFE-001/002/004 and SURF-02/03/04. Notes:
- IO-3 has small exposure on a domain controller.
- LIFE-004 is decided behaviour (P197); the real gap is the missing config_changes row.
- SURF-04 has no effect in v1 (no outside heartbeat).

### Core (`core.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| CORE-1 | MED | V | The deadline is stored before the clock check. A wrong clock at boot (dead CMOS) loses the whole night as MISSED. |
| CORE-2 | MED | V | A clock 5-60 min off ("OFF") still runs backups but turns off next-year folder creation, retirement, the deadline hold and the FY-01 mail. The NAS `_versions` purge never runs under OFF or with no internet time. |
| CORE-3 | MED | L | Tight loop with no pause when store writes keep failing (destoff, maintrow, deferring clock-paused rows). |
| CORE-4 | LOW | L | A Verify now row can stay RUNNING after an error and block later ones. An audit row for a removed target can stay QUEUED and starve the heavy worker. |
| CORE-5 | LOW | L | A year folder created after the snapshot is synced from a path that does not exist; the pass fails that night. |
| CORE-6 | LOW | V | The deadline check looks only at the newest SUCCESS pass, so a year can be held wrongly with an FY-01 mail. |
| CORE-7 | LOW | V | A CHK-01 from the nightly quick check stays open up to 7 days, until the weekly full check. |
| CORE-8 | LOW | V | A manual Run now late at night is cut off at 06:00 (MISSED, RUN-03). Owner policy decision needed. |

### rclone, NAS, cloud, Windows (`io.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| IO-1 | MED | V | The locked-file probe reads only byte 0, so it misses byte-range locks (Tally). When reading the drive without a snapshot the run ends PARTIAL and deletions are not applied, every night. |
| IO-2 | MED | L | The live-drive retry reuses the first attempt's `_versions` folder and can overwrite the previous night's saved version. P175 decides the same folder, so a change needs the owner's decision. |
| IO-3 | MED | L | The owner of `C:\ProgramData\AAM` is never reset. A non-admin who pre-created the folder can read the secrets (machine-scope DPAPI). |
| IO-4 | LOW | V | A partial-file cleanup whose log cannot be read is recorded as clean. |
| IO-5 | LOW | V/L | rclone's config file is not pinned (`--config`). |
| IO-6 | LOW | L | Probe and marker retries outlast the step limit, so a network outage is reported as a tool hang (TOOL-02; see #33). |
| IO-7 | LOW | L | boot_id comes from the wall clock, so a clock step makes a crash count as a reboot. |
| IO-8 | LOW | V | The unused `postVersionsPurge` has no clock gate and accepts 7-day retention. |

### Data, alerts, reports, config (`data.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| DATA-01 | MED | V | The weekly report (Mon 08:00, period Tue to Tue) never covers Monday night's backups. |
| DATA-02 | MED | V | A report that fails to send (MAIL-02) is never retried and raises no incident; that week's report is lost. |
| DATA-03 | MED | L | A finished FAILED/BLOCKED/CHECK_FAILED row whose OnRunEnd failed or was cut by a stop gets no incident or mail. The startup sweep only re-raises ABANDONED rows. |
| DATA-04 | LOW | L | The report's "data protected" count adds changed files again. |
| DATA-05 | LOW | V | The report's mail line counts each 30-minute retry as a failed mail. |
| DATA-06 | LOW | V | The incident send claim can be taken over by a process whose clock reads a few seconds older, sending a duplicate mail. |

### Dashboard, CLI, app, doctor (`surface.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| SURF-01 | HIGH | V | In whole-folder mode the status page always says "No. Action needed." (a phantom FY row). |
| SURF-02 | MED | V | A "manual" destination turns red a few hours after every manual run. |
| SURF-03 | MED | L | Panics in the audit, maintenance, report and notify goroutines are not recovered: exit 2, with no log or Event Log entry. |
| SURF-04 | MED | L | A full `aam doctor` sends HEAD to the healthcheck success URL, which can hide an outage. |
| SURF-10 | MED | V | The doctor's ACL parser misses compound or granular write rights and treats any "*system*" name as SYSTEM. |
| SURF-14 | MED | V | The doctor's `gcs_access` check passes cloud states that the target guard blocks (T6, T7, T9). |
| SURF-15 | MED | V | In FY mode the answer can say "No. Action needed." over an all-green panel. |
| SURF-05 | LOW | V | The restored-DB banner says "save Settings once", but a save with no changes does not clear it. |
| SURF-06 | LOW | V | The rotate-session-key message is wrong (rotation is immediate). |
| SURF-07 | LOW | V | A certificate failure disables the dashboard with only a log line. |
| SURF-08 | LOW | V | Login gate is one global queue; no client IP logged. | 
| SURF-09 | LOW | V | Logout does not revoke the session. |
| SURF-11 | LOW | V | The doctor's `last_good_alerts` check ignores port, user name and sender. |
| SURF-12 | LOW | V | `aam mail-test` stops printing at the first failed mail. |
| SURF-13 | LOW | L | `aam run <light job>` opens the DB in service mode without the lock. |
| SURF-16 | LOW | V | Some startup failures leave no Event Log entry. |

SURF-08 IP logging is fixed (UI-L2), and SURF-09 too (UI-L1), in `29d6bec` and `05c9eaa`.

### Install, upgrade, restore, support (`lifecycle.md`)
| ID | Sev | Finding |
|---|---|---|
| LIFE-001 | MED | Upgrade reports success without checking that the new service runs; no automatic rollback. |
| LIFE-002 | MED | Rollback can leave no `aam.exe` and no recovery message. |
| LIFE-004 | MED | Re-running `install --answers` silently resets dashboard-edited settings (P197); no config_changes row, only one `.bak`. |
| LIFE-003 | LOW | Upgrade moves `rclone.exe` away when the staging folder has none. |
| LIFE-005 | LOW | Inno upgrade mode traps a half-failed first install. |
| LIFE-006 | LOW | The answers file is shredded before parsing; a UTF-8 BOM breaks it. |
| LIFE-007 | LOW | A failed firewall delete is ignored, so an old port can stay open. |
| LIFE-008 | LOW | Install ignores DB errors in the seed step. |
| LIFE-009 | LOW | Uninstall on an absent service reports failure; purge can half-fail without saying why. |
| LIFE-010 | LOW | `build.ps1`: rclone hash not compared, default version 2.0.0, dirty tree builds, signing manual. |
| LIFE-011 | LOW | Restore into an existing empty folder keeps that folder's ACL (by design). |

### Harness
| ID | Sev | Finding |
|---|---|---|
| H-L53W1 | harness | The judge treats ABANDONED-then-SUCCESS as a failed night, so a power cut on a check night gives a false DIFF and skips that night's full comparison. Fix is in `sim/judge/failed.go`, per l53w1_day2_diff.md. |

### Suspect items
Each report lists its SUSPECT items separately. They do not count until verified.

## Decisions needed from the owner
- IO-2: should the live retry use its own `_versions` stamp? Fable: yes. It is a bug fix inside P175, because "recoverable for 90 days" outranks "one folder per night"; it can go in the v1 final.
- CORE-8: should a manual Run now be cut off at 06:00? Fable: a manual run should be limited only by its budget (P86). LOW, after the pilot.
- U4: should a RESOLVED mail be sent when a deletion notice closes? This would be new behaviour.

## GitHub issues

Filed 2026-12-05 in Shawn2099/AAM_BACKUP_V1. HIGH and MEDIUM findings have one issue each (same defects merged); LOW findings are grouped by area as checklists.

| Finding | Issue |
|---|---|
| E2E-01 | #36 |
| E2E-02 | #37 |
| SURF-01 | #38 |
| CORE-2 = E2E-05 | #39 |
| CORE-3 = E2E-06 | #40 |
| CORE-1 | #41 |
| E2E-03 | #42 |
| DATA-01 | #43 |
| E2E-04 | #44 (also noted on #19) |
| E2E-07 | #45 |
| E2E-08 | #46 |
| SURF-02 | #47 |
| SURF-03 | #48 |
| SURF-04 | #49 |
| SURF-10 | #50 |
| SURF-14 | #51 |
| SURF-15 + E2E-13 | #52 |
| IO-1 | #53 |
| IO-2 (needs decision) | #54 |
| IO-3 | #55 |
| DATA-02 | #56 |
| DATA-03 | #57 |
| LIFE-001 | #58 |
| LIFE-002 | #59 |
| LIFE-004 | #60 |
| U2 | #61 |
| U3 | #62 |
| U1 (parked, later) | #63 |
| U4 (needs decision) | #64 |
| U5 (weak point) | #65 |
| CORE-8 (needs decision) | #66 |
| Pilot install-day checks | #67 |
| CORE-4, CORE-5, CORE-6, CORE-7 | #68 |
| IO-4, IO-5, IO-7, IO-8 | #69 |
| DATA-04, DATA-05, DATA-06 | #70 |
| SURF-05, 06, 07, 11, 12, 13, 16 | #71 |
| LIFE-003, LIFE-005 to LIFE-011 | #72 |
| E2E-09, E2E-10, E2E-11, E2E-12 | #73 |
| U6, U7, U9 | #74 |
| IO-6 | existing #33 (comment added) |
| H-L53W1 | existing #30 (comment added) |
| E2E-04, E2E-10, E2E-02, SURF-01 | existing #19 (comment added) |
| SURF-08, SURF-09, U8 | already fixed (UI-L2, UI-L1, #7); no issue |
