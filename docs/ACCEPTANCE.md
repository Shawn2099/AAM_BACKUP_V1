# AAM Backup: test and acceptance matrix (draft 1, 2026-12-03)

What must be shown before version 1 is released, where it is shown, and its state. Requirement IDs are from `PRD.md`, scenarios (SC) from `SCENARIOS.md`, proofs from `ARCHITECTURE.md` section 18, findings (R, I, B, A) from `STATUS.md`, lanes (L) from `HARNESS.md`, phases from `PLAN.md`.

## 1. How to read

**Levels of test**

| Level | Meaning |
|---|---|
| U | Table test of a pure rule (no files, no clock) |
| C | Component test: the composed program with the real rclone on local folders |
| T | Trial box (Windows Server 2016): real service, real snapshots, `aam_lab` only |
| L | Harness lane on the trial box (`HARNESS.md`); L00 is the small demo |
| H | Needs something from the owner: real NAS, real bucket, Gmail, Windows 10/11, Tally |

**State:** `—` not started; `built` code written and its own tests pass; `shown` passed at every level listed; `failed`; `waived` accepted by the owner (decision named).

A row is accepted only when it is `shown` at **every** level in its "Levels" column. Where a "Shown by" cell names a lane from L03 to L18 or a variant L20-A to L20-E, read it through the map in section 6a (P204): the row is shown at level L by the proof the map names for that lane. A lane the map marks "later" is not needed for v1; the row's other levels still are. Nothing is marked `shown` from an agent's report alone: the main session reruns it.

**State cells were updated on 2026-12-04** from the readiness audit (`V1_READINESS.md`), at commit `826fbac`. What `built` means in those cells: the code is on `aam-rclone-go` and the full suite passed on a fresh checkout (42 packages; the real-rclone and `integration` tests were skipped). For most rows the audit names the test files; for CORE-5, TIME-2, TIME-4, FY-9, MAIL-1, MAIL-2 and CFG-1 it names the commit or package only. Cells changed: `—` to `built` in sections 3 and 4; "(rule only)" dropped from FY-11 and CFG-3; proofs 8, 9, 11 and 13. No row is `shown`: the trial-box runs so far are short cuts (L00c 1 lab day, L00d 3 lab days), and what they showed is listed in `V1_READINESS.md` section 2 as "seen". The clock rows and proofs 9 and 11 were reworded to follow P188 and P175.

**Update, 2026-12-04 (end of day).** No row is `shown` and no gate is met. Changed cells carry "2026-12-04" notes: CFG-5, MAIL-1, UI-1 and OPS-1 (first silent install on the trial box, `experiments/2026-12-04_trial_14night_deploy.md`) and section 4 (I1 to I4). Gate states: `V1_READINESS.md` section 4. Every open finding, old and new (56 from the four reviews of 2026-12-04), is tracked in `reviews/FINDINGS_TRACKER.md`; section 4 below keeps the older list.

## 2. Release gates

Version 1 is deliverable software for **Windows Server 2016 only** (P134, P140). It is released when all of these hold. Accepted by the owner (P138).

| Gate | Condition |
|---|---|
| G1 | Every Must row in sections 3 to 5 is `shown` or `waived` |
| G2 | L00 (14 lab days, real NAS share), L01 (14 lab days) and L02 (10 lab days) pass on the trial box, by the pass rule of section 6a. If L20 does not carry the L11 events, a short L11 cut passes too (P204) |
| G3 | The combined two-year lane L20 (731 lab days from 1 December, year mode, real NAS share, bucket stand-in) passes by the same rule, and its write-up shows every "must" line of section 6a played and judged (P204) |
| G4 | L19: 14 real nights unattended, destinations match every morning, no unexpected mail |
| G5 | Proofs 5, 6, 7, 14 pass on the real NAS and bucket; proof 9 on a lab clock |
| G6 | Installer: clean install, uninstall, and an upgrade from one version 1 build to the next over a running service, on Server 2016. Upgrading from builds before version 1 is not required (P148) |
| G7 | A release build ignores every lab setting; `go vet`, tests and `govulncheck` clean; licences file regenerated |
| G8 | `STATUS.md` lists no open finding rated most serious (R) or install (I) |

## 3. Requirements

Priority: all rows are Must unless marked.

### Core

| ID | Requirement (short) | Shown by | Levels | Phase | State |
|---|---|---|---|---|---|
| CORE-1 | One source, any drive or folder, switchable | Suites on two drives and a sub-folder; L15 | C, T, L | B, G | built |
| CORE-2 | Whole mode backs up everything | L20-E; excludes test (system folders, any case, B3) | C, L | B | built in parts (never run as the service; later, P161) |
| CORE-3 | Year mode backs up only year folders | L00, L01; files outside year folders never at a destination | C, L | B, D | built |
| CORE-4 | Two destinations, clean start, marker | Marker write and adopt tests; first run in L00 | C, L | B | built |
| CORE-5 | Each destination mirrors the source | Judge "main copy" every morning, all lanes; proof 13 | C, L | B | built |
| CORE-6 | Changed and deleted files recoverable 90 days | NAS: judge "nothing lost", purge on day 90 in L20. Cloud: proof 7 | C, L, H | B, H | built (NAS); cloud — |
| CORE-7 | Year copies never removed | L07, L20: retired year's copy unchanged to the end | L | D | built |
| CORE-8 | Destinations independent; one at a time; budget from start | L03 (NAS off, cloud good); L04 (budgets); scheduler tests | U, C, L | C | built |
| CORE-9 | Runs without a user; catch-up after absence | L02; scheduler tests | U, L | C | built |
| CORE-10 | Never reported good unless it was | Judge "honest status", all lanes; R4, B5, B9 tests | C, L | B, E | built |
| CORE-11 | Snapshot, fallback to drive, skip unreadable, lock and temp files excluded | Proofs 4, 11; L00, L10, L11 | C, T, L | B | built |
| CORE-12 | Judges only what it backed up | L06 (install dates), SC-26 tests | U, L | D | built |

### Financial years

| ID | Requirement (short) | Shown by | Levels | Phase | State |
|---|---|---|---|---|---|
| FY-1 | Open current year; next year from 1 January (P181) | Rule tests; L06 | U, L | D | built |
| FY-2 | Use or create next-year folder on 1 January, in the current folder's style (P182); nothing new on 31 December (P181) | L06 variants (31 December night and 1 January) | L | D | built |
| FY-3 | Names tolerant of case and spacing; first destination name kept (P117) | Name tests; runner tests (fake rclone); L09 | U, L | D | built |
| FY-4 | Two folders for one year: the year stops with one mail, resumes when one is left (P192); look-alikes not shown (P136) | Name tests; runner tests (fake rclone); L09 | U, L | D | built |
| FY-5 | Final backup from 1 April, retried daily to 30 April | L07 | U, L | D | built |
| FY-6 | Final counts only if started on or after 1 April, nothing skipped, check passed | Rule tests; L07; R5 test | U, L | A, D | built |
| FY-7 | Retire on success, per destination | L07 | L | D | built |
| FY-8 | After 30 April: held; "7 more days" or "accept"; an empty old year at its final backup is held with a mail, not retired (P185) | L07 with the operator; sim rows 187, 188 | U, L | D | built |
| FY-12 | Final full compare that cannot finish one night: that night SUCCESS, no failure mail, compare again next night; no clean compare by 06:00 on 1 May: held (P84, P186) | L07; sim row 187 | U, L | D | built |
| FY-9 | Installed in April: current year only | Rule tests | U | D | built |
| FY-10 | Missed year steps (1 January, 1 April) happen on return | L06 (off over New Year), L20-B | L | D | built |
| FY-11 | Both open years every run; neither starved | Time-sharing tests (written); L04 | U, L | C | built |

### Time

| ID | Requirement (short) | Shown by | Levels | Phase | State |
|---|---|---|---|---|---|
| TIME-1 | Windows clock trusted; saved last known good time; running-time jump check; comparison with internet time when reachable (P166, P188) | Clock tests; every lane | C, L | C | built |
| TIME-2 | Every server alike (P188): the program never changes the time (no Windows Time start, no `w32tm /resync`). Behind the last good time, or more than 1 hour off internet time: pause, one critical mail. No separate 5-minute mail | L12; certificate-date case | C, L | C | built |
| TIME-3 | Resumes by itself; catches up | L12 | L | C | built |
| TIME-4 | Offline with nothing wrong: the backup runs (P166); the scheduler queues nothing while the clock is judged wrong (P160); folder still created | L05, L06 (no internet on 1 January) | C, L | C | built |
| TIME-6 | Domain controller: the same rule as TIME-2 (P188 replaces the 5-minute mail of P171); detection kept for reporting | L12 with a lab domain-controller role; sim rows 185, 186 | C, L | C | built |
| TIME-5 | Records from a wrong clock never stop later backups | R3 test; L12; L20-D | U, L | C | built in part (clock-ahead rules not wired) |

### Safety

| ID | Requirement (short) | Shown by | Levels | Phase | State |
|---|---|---|---|---|---|
| SAFE-1 | Missing or empty source never empties a destination | Guard tests on the real walk; L15; wrong volume (P119) | C, L | B | built |
| SAFE-2 | Unknown destination not written until accepted | Marker tests; L15 | C, L | B | built |
| SAFE-3 | Deletions applied in the same run | L00 day 4; L09 | C, L | A, B | built |
| SAFE-4 | Large deletion: one critical mail, retried until sent; no daily repeat (P164); a reminder every 7 days only while a critical fault stays open | L09; proof 8 | C, L | B | built |
| SAFE-5 | That mail retried until sent | L05 (mail down), A2–A4 tests | C, L | F | built |
| SAFE-6 | NAS file leaves main only into `_versions` | Judge "nothing lost", all lanes; proof 6 | C, L, H | B | built |
| SAFE-7 | Unreadable file or folder stops nothing else | Proof 4; L10 | C, L | B | built |

### Verification

| ID | Requirement (short) | Shown by | Levels | Phase | State |
|---|---|---|---|---|---|
| VER-1 | Selectable per destination | Settings tests | C | E | — (no such setting; waived, P208) |
| VER-2 | Check after each backup; full check weekly, a missed check night caught up on the next night (P224); self-repair | L18; proofs 14, 17; R4 test; `verify/checkdue_p224_test.go`, `runner/p224_check_catchup_test.go` | C, L, H | B, E | built |
| VER-3 | Verify by hand | Operator in L18; "changed since backup" listed apart | L | E | built |

### Add-ons

| ID | Requirement (short) | Shown by | Levels | Phase | State |
|---|---|---|---|---|---|
| CFG-1 | Schedules per destination, daily to monthly; manual only and off (Should) | Schedule tests; manual-only test | U, C | C, later | built |
| CFG-6 | Destination switched off: no backups, checks or missed mails; one last mail listing open problems, closed only by approval; greyed "Off since <date>"; report lines (P165, P183) | Settings test; L03; sim row 189 | C, L | UI round | built |
| CFG-7 | Names ending in a dot or space: skipped, one mail per year folder for both destinations, one resolved mail; weekly check skips them; no retirement (P159, P184) | Rule tests; L09; sim row 190 | U, L | B | built |
| CFG-3 | Night window; gentle stop; nothing in the daytime | Window tests (written); L02, L04; proof 12 | U, L | C | built (defaults and gentle stop; window end enforced for every schedule: the runner deadline follows `window.end`, P261) |
| CFG-5 | Installer asks, does all setup; editable later | Proof 16; L15; R7 test | T, L | G | built (2026-12-04: silent install with `/ANSWERS` run on the trial box; wizard, upgrade and uninstall not run on a machine) |
| CAP-1 | Warn at 80%; never delete to make room | L13 | L | B | — (waived, P207; fixed 5 GiB minimum only) |
| AUD-1 | Own logins; audit trail (Should for version 1: UI round) | Audit-trail test for every operator action; logins in `UI.md` | C | UI round | — |
| CFG-2 | Manual-only destination still reminds (Should) | Rule test | U | later | — |
| NAS-1 | Wake, back up, check, shut down; optional | L00, L03, L16 (stand-in); proof 5 | L, H | B, H | built |
| MAIL-1 | Two lists | Mail tests; judge "mail" | C, L | F | built (2026-12-04: two test mails sent through Gmail on the trial box, reported; no alert or report mail yet) |
| MAIL-2 | Only critical matters mailed; one fault, one mail, one when resolved, 7-day reminder for a critical fault only (P164) | Judge "mail" exact set, all lanes; L20-A sends reports only | L | F | built |
| MAIL-3 | Stopped backups noticed within 24 hours; one night off sends no mail, 2 or more nights send one mail listing them (P225, P226) | L14; proof 15; morning-check tests; `watchdog/offnights_p225*_test.go` | U, T, L | F | built |
| REP-1 | Weekly and monthly reports, correct content | L20 (128 reports against the judge's record); R8 test | C, L | F | built |
| UI-1 | Status, settings, run now, verify now, decisions | Operator actor through the dashboard or the command line | L | UI round | built (2026-12-04: opened from another PC, login and pages only) |
| OPS-1 | EXE install, upgrade, rollback | Proofs 16, 18; I1–I6 tests | T | G | built (2026-12-04: fresh silent install run on the trial box; upgrade and rollback not run; R4-1, R4-2, R4-5 in fix) |

## 4. Review findings

Each is closed only by a test that fails on the old code and passes on the new. Current state of each row, and the 2026-12-04 review findings: `reviews/FINDINGS_TRACKER.md`.

| ID | Finding (short) | Fixed in | Shown by | State |
|---|---|---|---|---|
| R1 | Watchdog cannot restart or kill | F | Proof 15; L14 | built |
| R2 | Watchdog cannot mail | F | Proof 15; L14 | built |
| R3 | Schedules stop after a clock that was ahead | C | U; L12 | — |
| R4 | False VERIFIED | E | C; L18 | built |
| R5 | Year retired with locked files | A, D | U; L07 | built |
| R6 | One unlistable folder stops all copying | A (dry run removed), B | C; L10 | — |
| R7 | Settings need a restart | B, G | C; L15 | — |
| R8 | Report shows PROTECTED for a week with missed nights | F | C; L20 | — |
| I1–I4 | Upgrade arguments, no restore on failure, stopped service, running backup | G | Proof 16 | I1 fixed in the script (2026-12-04: the fresh-install half run on the trial box; the upgrade half not run); I2, I3 in fix as R4-1, R4-2 (`fix-upgrade-path`); I4 — |
| I5 | Upgrade overwrites the account | A | U (written); proof 16 | built |
| I6 | Unquoted service path; inherited permission | A | U (written); T | built |
| B1 | NAS restore hang on a bare share | later (program restore covers a whole year folder only, P214; single files are restored by hand) | — | waived for version 1 |
| B2 | File names read as cloud fault codes | B | C | — |
| B3 | Recycle bin not excluded in other case | B | C | — |
| B4 | Junction source reported unreadable | B | C, T | — |
| B5 | Unreadable subfolders give "nothing to back up" | B | C | — |
| B6 | Failed database read treated as fine | B | C | — |
| B7 | Stop during early phases recorded as a crash | B | C | — |
| B8 | Worker retries with no delay | B | C | — |
| B9 | Failed `copied.txt` still SUCCESS | B | C | — |
| B10 | Failed final write leaves RUNNING | B | C | — |
| B11 | Running run reported as superseded | C | C | — |
| B12 | System tools started by bare name; stray `rclone.conf` | B | C, T | built |
| A1–A4 | Crash alerts repeated; reminders every minute; duplicate mail; lost one-off mail | F | C; L05, L14 | A1, A2, A3 built; A4 — |
| A5 | Fallback mail uses the old password | F | C | — |
| A6 | One mail per locked file | B, F | C; L10 | built |
| A7 | Last-good alert file not restricted | F | C | — |
| A8 | Doctor cannot read the heartbeat | F | C | built |
| A9, A12 | Status page wording; report styling | UI round (`UI.md` 21, 22) | — | deferred (P129) |
| A10 | Support bundle leaks file names | G | C | — |
| A11 | Unauthenticated requests can tie up memory | G | C | — |

## 5. Proofs

| # | What | Where | Needs | Phase | State |
|---|---|---|---|---|---|
| 1 | Snapshot on Windows 10/11 | H | — | after version 1 | out of version 1 (P140) |
| 2 | Shadow storage; Previous Versions kept | T; L11 | Trial box | 0, B | — |
| 3 | Tally opens a snapshot copy (Should) | H | Tally install | H | — |
| 4 | Skip rerun in the product; `--retries 1` | C (local run in progress), T | — | 0, B | — |
| 5, 5b | NAS wake, connect, shutdown as Local System | H | Real NAS, two servers | H | — |
| 6 | Full NAS disk | L13 (virtual disk), H | Real NAS | B, H | — |
| 7 | Bucket versions 90 days | H | Real bucket | H | — |
| 8 | Deletion count from the log, with a cut-off night | C (local run in progress) | — | 0 | built (local folders, and a real bucket log: `rclone/deletions_gcs_real_test.go`); SMB — |
| 9 | Clock rules (P188: one read-only rule on every server, no sync) | L12 (lab date), H | A machine whose clock may be moved | C, H | — (clock ahead and internet time wrong seen in the L00d cut; behind-last-good and a domain controller not run) |
| 10 | Weekly check time at full size | T | 200 GB of lab data | E | — |
| 11 | Lost snapshot through the product (P175: one retry from the live drive) | T; L11 | Trial box | B | built (`core/runner/pipeline_snaplost_test.go`); not run on the trial box since P175 |
| 12 | Gentle stop | Done as experiment A12; L04 | — | C | accepted (P97) |
| 13 | Same-size change within 2 s | C (local run in progress); L18 | — | 0 | built (local; `--modify-window` removed); L18 — |
| 14 | Cloud check compares contents | L18 (stand-in), H | Real bucket | E, H | — |
| 15 | Watchdog and recovery | T; L14 | Trial box, lab service | F | — |
| 16 | Upgrade over a running install | T | Trial box, lab service | G | — |
| 17 | Self-repair | C; L18 | — | E | — |
| 18 | Defender on the unsigned build | T | Clean Server 2016 (Windows 11 is out of version 1, P140) | G | — |

## 6. Scenarios to lanes

Every Must scenario has a lane. Scenarios that only hardware can show are marked H.

| Lane | Scenarios |
|---|---|
| L00 demo, L01 | SC-01, 02, 03, 11, 13, 21 (demo crosses New Year: nothing new on 31 December, the next year on 1 January) |
| L02 | SC-10, 29, 30, 31 |
| L03 | SC-27, 33 |
| L04 | SC-19, 42, 43, 56 |
| L05 | SC-38, 39, 41 |
| L06 | SC-17, 21, 26 |
| L07 | SC-12, 22, 23, 24, 25 |
| L08 | SC-06, 50 |
| L09 | SC-14, 15, 16, 18, 28 |
| L10 | SC-04, 05, 20, 48 |
| L11 | SC-08, 09, 47 |
| L12 | SC-44, 45 |
| L13 | SC-37 |
| L14 | SC-32, 49, 51, 52 |
| L15 | SC-55 (new install adopts destinations), P119, P123 |
| L16 | SC-34, 35, 36 |
| L18 | SC-07, 53, 54 |
| H only | SC-33 and SC-36 on real hardware, SC-40 (bucket settings), SC-46 is waived (P89) |

## 6a. The v1 lane set (P204)

Decided on 2026-12-04 (P204). Sections 6 and 7 still say which scenarios and phases belong to which lane number; this section says where each lane is shown for v1.

**Lanes that are run**

| Lane | Scenario file (`v2/internal/sim/scenarios/`) | Lab days | NAS | Gate |
|---|---|---|---|---|
| L00 demo | `L00_demo.toml`, with the real share | 14 | real share (P146, P200) | G2 |
| L01 | `L01_ordinary_fortnight.toml` | 14 | stand-in or real share | G2 |
| L02 | `L02_three_day_outage.toml` | 10 | stand-in (wake and shutdown are played) | G2 |
| L11 cut | a new `L11_*.toml`, only if L20 does not carry the L11 events | up to 6 | stand-in allowed | G2 |
| L20 | `L20_two_year_remote.toml` (generated by `tools/harness/l20_calendar.py`) | 731, from 4 December 2026 (owner, 2026-12-04) | real share | G3 |
| L19 | the installed release build, real nights | 14 real nights | real share | G4 |

The short cuts L00c, L00d and L00e are kept as tools for reproducing a fault. They are not gates.

**Pass rule (G2 and G3)**

1. The scenario file is committed, and the lane is run by the harness on the trial box with a lab build of a named commit.
2. Every lab day has a judge result.
3. Each day passes, or its failure is ruled in writing in the lane's write-up as a harness, scenario or environment fault; the cause is corrected and that day is run again and passes.
4. A product fault is never ruled away. It is fixed and the lane is run again from day 1. For L20 the main session may accept a resume from the last clean day, if it records why the days already judged cannot be affected by the fix. A fix to year, clock or keeping-period rules always means day 1.
5. The result is written up in `docs/experiments/<date>_<lane>.md` with the daily table, and entered in `HARNESS.md` section 10. The main session reads the raw results before a gate is marked met (section 1).
6. For L20 the write-up has a table: each line of the map below, the lab day or days where it was played, and the judge's result. Every "must" line is played and judged. A "where playable" line that was not played is listed with the reason, and its fallback then applies.

**The map**

"Must" is required inside L20. "Where playable" depends on what the harness can do on the real share and without a settings driver (`sim/scenario/events.go` marks several events "not available").

| Lane | v1 ruling | What must be seen, and where |
|---|---|---|
| L01 Ordinary fortnight | Run (G2) | Also the calm stretches of L20, and L19 |
| L02 Three-day outage | Run (G2) | L20 must also have several power cuts during a run, one 3-day and one 9-day outage, and update restarts inside the window |
| L03 NAS off for a long time | In L20, must | NAS unreachable 10 nights in a row: cloud good every night, one NAS mail, catch-up. Once across 31 March: the old year is held for the NAS only |
| L04 Slow server | Split | L20, must: one night stopped by its budget; it continues the next night and both open years progress. Two cores and client size: the scale run (`V1_READINESS.md` gap 6), not a lane |
| L05 Internet down | In L20, must | Internet down for a weekend (NAS backs up, cloud fails with a named cause, one mail, catch-up); mail server down two days with a critical mail held and then sent once; mail login refused once |
| L06 Year end | In L20, must | Two New Years. One with the server on: nothing new on 31 December, next-year folder used or created once on 1 January. One with the server off over 31 December and 1 January: the step happens on return (FY-10). Where playable: no internet on 1 January; a next-year folder made early by staff in another style (P182) |
| L07 April | In L20, must | Two Aprils. One where a destination is clean: final backup from 1 April, full compare, retired. One with an unreadable file all April on one destination: held on 1 May, then "7 more days" and "accept and retire" by the operator. No retired year is backed up or recreated afterwards. This is also the proof P189 asks for before 1 April 2027. The P185 and P186 variants: their tests for v1; in L20 where playable. (2026-12-04: L20 no longer plays the held-on-both April, because VSS-off is machine-wide on the trial box. Accept-and-retire is shown by `TestFY405_AcceptAndRetire` and `TestCLI024M4_RetireFolderHeldRealRunner`.) |
| L08 Deadline week | In L20, must | One deadline week: staff until 01:00, open and locked files, saves during the run; no torn file; late saves arrive the next night. Later: the "staff not slowed" measurement |
| L09 Mistakes | In L20, must | A deletion above the large-deletion limit: applied, recoverable from `_versions`, one mail per destination; two folders for one year (P192); a year folder renamed for real (P78 stop, resumes when put back); names ending in a dot or space (P159); files outside year folders. Where playable: the small rename; the empty next-year folder deleted |
| L10 Unreadable things | In L20, must | A denied file; a denied folder; the same file denied 4 nights (critical on the third); recovery when access returns. Where playable: a file held open on the NAS share. (2026-12-04: L20 no longer plays the 4-night denied file and AAM-LCK-01, because VSS-off is machine-wide on the trial box. P70 is shown by `internal/rclone/locked_proof_windows_test.go`.) |
| L11 Snapshot trouble | In L20 where playable, else its own cut (G2) | VSS disabled one night (runs from the drive and says so); another tool's snapshot survives; snapshot lost mid-run (one retry from the live drive, P175). Needs the source on a lab virtual disk |
| L12 Clock | In L20, must | Date a month ahead for a day, then corrected; clock behind the last good time; internet time wrong and down, at least once on a 1 January or a 1 April. Nothing purged and no year step while paused; one mail; schedules resume. The domain-controller part is not a lane (P188); `V1_READINESS.md` gap 18 stays open |
| L13 Disks | L20 where playable; proof 6 | NAS below its minimum free space (AAM-DST-11): the run fails, nothing is lost, it recovers when space is freed. Fallback: proof 6 (G5). The 80% warning is waived (P207). Later: program-data volume low, source volume nearly full |
| L14 Service trouble | Not a lane (real time) | Proof 15 (crash loop, hang, stop by a person, missed-night mail) and proof 16 (upgrade over a running backup) on the trial box. L20 still has service crashes and power cuts |
| L15 Source switched | Later | The harness cannot drive the settings (`switch_source`, `accept_volume`). SAFE-1 (missing or empty source): L20 where playable, else one manual night on the trial box, kept as a script in `tools/`. SAFE-2 and SC-55: the hand first upload and adopt check (`V1_READINESS.md` gap 5). R7 (settings reach the next run): the dashboard checklist (gap 7) |
| L16 NAS account and power | Later, with the real NAS (P162; proofs 5, 5b) | Shutdown refused, login clash, always-on NAS. NAS password change: L20 where playable |
| L17 First upload | Removed | The first upload is by hand (P194, P177). Shown by the hand first upload and adopt check (gap 5) |
| L18 Damage | In L20, must | Every weekly check judged (about 104 for each destination): none falsely VERIFIED, none silently missed. Same-size damage planted at least twice on each destination: found and recopied. "Verify now" by the operator at least once. Real bucket: proof 14 (G5) |
| L19 Soak | G4 | — |
| L20-A Calm | In L20, must | At least two calm stretches of 30 lab days or more; the only mail in them is reports |
| L20-B Real life | It is the combined lane | The lines above |
| L20-C Slow server | Later as a lane | See L04 |
| L20-D Bad clock | In L20 | See L12 |
| L20-E Whole-drive mode | Later (P161) | — |
| All long-lane subjects (`HARNESS.md` section 7a) | In L20, must | Years twice, per destination; a file deleted or changed on day N is in `_versions` until day N+90 and gone after, on the real share; about 104 weekly and 24 monthly reports, each sent once and agreeing with the judge's record; the two years' mail is exactly the expected set; database, logs and run folders within their limits; no leftover snapshot, process or connection after any night; recovery after every fault without a person unless the scenario says so; the restore drill (P138) at least once, from NAS main, `_versions` and the bucket stand-in |

Not in any lane: bucket versioning not confirmed (`SIMULATION.md` row 136) was to be shown by the P203 tests (not built, replaced by P206); the real bucket by proofs 7 and 14 (G5).

### Catalogue coverage

`SIMULATION.md` section 7 lists every situation played, common and rare. Release needs each row run on the trial box with its expectation met, or marked for phase H. A row that belongs only to a lane marked "later" in section 6a is marked "later (P204)"; the others are filled from the L00, L01, L02 and L20 write-ups.

| Rows planned | Run | Passed | For phase H |
|---|---|---|---|
| 134 | 0 | 0 | 1 |

## 7. Order of acceptance

| After phase | Run |
|---|---|
| A | Full unit suite here and on the trial box; lab service installs as Local System beside production and is removed cleanly |
| B | Component suite with real rclone here and on the trial box; proofs 2, 4, 11; demo L00; L01, L10, L11, L13 |
| C | L02, L04, L05, L12; demo again |
| D | L06, L07, L09; demo again |
| E | L18; proofs 10, 17 |
| F | L03, L14, L16; proof 15 |
| G | L15; proofs 16, 18 |
| H | L08, L17, L19, L20 A to E; hardware proofs 1, 3, 5, 6, 7, 9, 14 |

For v1 the lanes named in this table from L03 to L18 and L20 A to E are run as section 6a says (P204), not one by one.

The demo (L00) is rerun after every phase; its expected-against-actual report is kept each time, so the differences can be seen to shrink.

## 8. Owner's answers

Items 1 to 9 were accepted on 2026-12-03 (P132–P140). Item 10 awaits confirmation.

| # | Question | Recommendation |
|---|---|---|
| 1 | Changes to the trial box for the lab | **Answered (P132):** full freedom. The old `AamBackup` service and `C:\AAMBackup` are still left alone unless the owner says otherwise |
| 2 | Commits | **Answered (P133):** commit and push regularly |
| 3 | Release gates | **Answered (P134):** version 1 is deliverable software; Server 2016 first |
| 4 | Restore drill in the harness | **Answered (P138):** added |
| 5 | SC-12 | **Answered (P135):** the mail is acceptable; it names the folders |
| 6 | SC-27 | **Answered (P139):** an unfinished year stays held; "7 more days" backs it up nightly again; "accept and retire" closes it |
| 7 | SC-43 | **Answered (P137):** backed up as they are |
| 8 | SC-17, SC-18 | **Answered (P136):** only if reliable and accurate; in the UI round |
| 10 | A small test write to NAS main, NAS `_versions` and the bucket before every run, as the old version's preflight did (2026-12-03) | **Confirmed by the owner (P149).** Cost: a few seconds per run and one tiny object written and deleted in the bucket each night |
| 9 | Windows 10/11 | **Answered (P140):** version 1 is Server 2016 only |
