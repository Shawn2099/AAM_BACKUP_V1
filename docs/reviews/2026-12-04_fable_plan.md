# Plan to the v1 release, from the evidence (Fable review, 2026-12-04, 14:30)

Read only: no code, commit, branch or box change was made. Head read: `32ed1bc` on `aam-rclone-go`. The box was read with direct ssh one-line commands (`Get-Content`, `Select-String`, `Get-Service`, `Get-PSDrive`); no script was copied to it and nothing was written there.

Inputs from the main session during the review (taken as given, not rechecked): owner answers P234 to P236 (being written into DECISIONS.md), and the read-only verifier's result (no blocker; all 52 merges of today rechecked; its should-fix items are in section 3.5).

How each claim was checked:

- **[run]**: a test I ran today at head (`go test` in `v2/`; list in section 1.4).
- **[commit]**: the commit is an ancestor of head and touches the right files (`git merge-base --is-ancestor`, `git show --stat`).
- **[box]**: read on the trial box over ssh, read only (status files, logs, journal of L20b).
- **[evidence]**: read in `C:\AAM_NAS\aam_sim_L20_evidence` (stage 1) on the dev PC.
- **[doc]**: stated in a document only; not rechecked.

---

## 0. Act now

| # | What | Evidence | Do |
|---|---|---|---|
| A1 | **New product finding in L20b, night 1: a file that an application holds open and has grown in place gives AAM-CHK-01 on both destinations.** Day 1 is DAY DIFF: both runs `CHECK_FAILED AAM-CHK-01 differences`, 2 mails `[AAM ACTION] Daily check found differences after the copy`, then AAM-SYS-03 at the 07:00 check. Stage 1 day 1 had no mail. | [box] Journal: `Tally/Data/10000/Company.900` seed 99,488 bytes; exclusive lock `h1` at lab 10:06; in-place write at 17:25 to 124,064 bytes; the handle was still open after the run (next line). `transfer.rclone.jsonl`: `Copied (new) size 124064`. `check.rclone.jsonl`: `sizes differ` for `Company.900` and `LinkMgr.900`, `2 differences found`. The NAS copy of `Company.900` has sha256 `58d43d3d…`, equal to the journal's hash of the 124,064-byte write, so **the copy is right and the alarm is false**. Source folder listing while the handle was open: still 99,488 bytes and the seed time. The handle `h1` was released at lab 09:45 the next day. The judge did not evaluate `main_copy` that night ("run did not end well"). | **Do not stop L20b**; let it reach day 14 (it still proves the harness fixes). Start a root-cause task now (Opus, then Fable review, P230). Section 2.4 has the mechanism and the proof test to write. It can repeat on any L20b night on which a grown file is still held open; night 2 ended SUCCESS on both destinations after the handle was closed (section 2.2). The 07:00 mail was `[AAM CRITICAL] Backup overdue` after this single night. |
| A2 | The same fault will show in the real 14-night install only if a source file is held open and grown; the trial source has no such file. Night 1 is not at risk from A1. The build installed there (`45bbd4d`) has the same rule (the excuse rule is older than today's merges), so the upgrade does not depend on the A1 fix. | [commit] `core/verify/daily.go` history: the `*` rule predates `724bfe9` | The night-7 build takes the A1 fix if it is reviewed and gated by Wed 12-09; otherwise the upgrade goes ahead without it (P216) and the fix goes into the final build. |
| A3 | **Dev PC disk.** `C:` has 16.9 GiB free. It is the NAS of tonight's real night and of L20b. The product refuses below 5 GiB (AAM-DST-11); stage 1 was paused twice by this. 66 agent worktrees sit on that disk; 63 are merged and clean. | [run] `Get-PSDrive C`; `git worktree list`; per-worktree `git status` and ahead count | No Go builds or test runs on the dev PC from 22:00 until the real night ends. Main session: decide on removing the merged, clean worktrees (branches stay, so nothing is lost; not `scale-test`, `sim-skip-inert-windows`, `l20-stage2-prep`, nor any locked one in use). |
| A4 | **L20b days will show expectation faults, not only product faults.** Since F4 the default status `ok` means every row SUCCESS. Rows whose note names another outcome but have no `statuses` can then read DIFF. Predictions to test, not rulings: row 7 (night 6: does the ABANDONED row of the power cut count in the night's statuses?), row 12 (night 11, note says SKIPPED_FILES), rows 12 to 13 (clock pause). | [commit] `timeline/verdict.go` `CompareStatus`; generated `L20b_two_year_remote.toml` rows 5, 7, 12 | Do not edit expectations during the run (review rule). At triage, rule each such DIFF in writing as "scenario", then fix the calendar in `l20-stage2-prep`. |
| A5 | **The scale test keeps the box's single HDD near 100% busy until 21:50**, and its cloud steps start 08:00 tomorrow. L20b runs beside it. | [box] scale status; scale README (disk 100% busy, 37 files/s) | Read any L20b `DAY INVALID (harness timing)` with this as the first suspect. Do not launch stage 2 while a scale step is running (section 4). |
| A6 | **Stale or wrong documents** (none changes behaviour; list in section 6). The two that can mislead a new session: `archive/HANDOFF_2026-12-04.md` (says `fix-clock-pb` and `sim-honesty-f1-f8` are in flight, and gives the smoke path for the scale status) and the tracker's G8 line (says every HIGH is closed, but old R6, R8 and I4 are still "open", which is what G8's own wording counts). | [doc] against [commit] | A Haiku doc pass is running (main session). Section 6 lists what this review found; the plan depends on that pass being done. |
| A7 | Night 1 of the real test is tonight, 23:00. Service `AamBackup` is Running, heartbeat fresh at 14:18. Scale stops itself at 21:50; L20b holds from 22:30. | [box] | Morning check tomorrow by the deploy doc's list. Nothing else to do. |

Small product note from A1's mail: the text says "an unknown number of files" although the check counted 2. Wording only; fix with A1.

---

## 1. What is done (verified)

### 1.1 Product fixes on `aam-rclone-go`

| Item | Merge | Proof at head | Shown on a machine? |
|---|---|---|---|
| R1-1 to R1-9 (pipeline) | `01e2b12` [commit] | tests named in the tracker [doc]; not rerun by me | No. A1 is in this area (`verify/daily.go`) |
| R2-1, R2-2, R2-3, R2-6, R2-11 (clock) | `c774ad9` [commit] | `core/schedule`, `core/clockwatch` pass [run] | Forward jump: L20b day 11 |
| R2-5 (06:00 stop), R2-9, P211 to P215 | `4e8d92d` [commit] | `TestTickManualRunOverlapping2300DoesNotMissScheduledNAS` exists [commit] | No. Night-window **start** rule still not enforced (see 3.2) |
| R3-1 to R3-9 (store) | `c9c0988` [commit] | [doc] | No |
| R3-6, R3-10, R3-11 | `08936d0` [commit] | [doc] | No |
| R4-1, R4-2, R4-5 (upgrade) | `9012a22` [commit] | unit tests [doc] | **No**: first live upgrade is night 7 |
| R4-4, R4-6, R4-7, R4-9, R4-11, R4-13 | `70ece5e` [commit] | `notify` pass [run] | No |
| R4-14, P219-1, cut cap P226 d | `472337e` [commit] | [doc] | No: the lab has no boot identity seam, so no lane plays a reboot |
| P224, P225, P226 a and c | `675a988` [commit] | `TestP73BootAt0900AfterOffNightRunsNothingInTheDaytime` exists [commit]; `watchdog` pass [run] | No: off nights are in the stage-2 calendar additions |
| P227 restart notice | `9014dba` [commit] | [doc] | No (dashboard checklist) |
| F-1 audit stop | `dbad99f` / `1f485e4` [commit] | `TestF1_StopBeforeRcloneAbandons`, `core/audit` pass [run] | No |
| PB1 morning check deferred in a clock episode | `7753dfa` in `3623446` [commit] | `TestPB1MorningCheckDeferredWhileEpisodeOpen`, `TestPB1RealNotifierOneMailForwardJump`, `TestMorningGated` [run] | L20b day 11 |
| PB2 future stamps never block | `77968e1`, `ca7f443` [commit] | `TestPB2*` (9 tests), `TestToleratesFutureStamps`, `TestIgnoreFutureStamp`, `TestDropFutureMissed`, `TestForwardJumpThenFixMailNotHeldBack` [run] | **Unit tests only.** Not shown by stage 1 or L20b (needs an offline forward jump) |
| No-last-good clock floor | `356aa09` [commit] | `TestNoLastGoodFloorIsNewestRunStart` [run] | Unit tests only |
| CLK-03 wording | `6ee1594` [commit] | `TestCLK03HandStepFirstForLargeSkew` [run] | — |
| C1 clock reminder, C3 RESOLVED once | `c60759c` [commit] | `TestPB2ClockReminderDuringEpisode`, `TestPB2ResolvedAfterForwardJumpSentOnce` [run] | Unit tests only |
| C2 uptime follows the running-time seam | `9c6826a` [commit] | `TestClockStepBackWhileRunningIsNotStartupGrace` [run] | Lab day 168 (stage 2) |
| Backward clock (P231) | `dbe2635`, `afc638a`, `06b3f6a` [commit] | `TestBackwardClockBootYearsBack`, `TestStartupSweepUnderPastClockIsCosmetic` [run] | No lane has a boot with a wrong clock yet (stage-2 prep) |
| P70 with real rclone | `7a04da0` in `64af425` [commit] | `TestProofSkippedUnreadableSourceFiles` exists; **not run by me** (it needs `AAM_TEST_RCLONE` and the live drive; I did not load the dev PC) [doc] | In a lane: no (F6) |
| G7-1, G7-3 (`x/crypto`, licences) | `40cb0e0` [commit] | [doc] | — |

### 1.2 Harness fixes on `aam-rclone-go`

| Item | Commit | Test at head [run: `go test -tags sim ./internal/sim/...` all pass] | First L20b line |
|---|---|---|---|
| Judge: renames (P174) | `e0dabac` in `c069ec2` | `TestRenamesAreKept`, `TestRenamedTo` | **day 2: nas=pass** [box] |
| Judge: P158 stale open file | `3223764` in `2a72b62` | `TestHeldOpenStaleP158` | pending |
| H4 failed run judged as nothing lost, gap counter | `ba9b5f0` in `1e60534` | `TestFailedRunVanishedVersionFails`, `TestGapCounter` | **day 1 already uses it**: "unexpected run outcome: the day's expectation does not name it" [box] |
| H6 purge roots, dry play | `caced7f` | `TestPurgeRootsRemoteIncludesCloudLane`, `TestDryPlayWouldHaveCaughtH6`, `TestDryPlayL20Events` | pending (day 13) |
| H2 lab running time | `e7f1d45` in `07b52e3` | `TestH2OffsetsWriterAndReader`, `internal/lab` [run] | day 1: clock check `OK, skew 0` after a 16-hour skip, no `clock doubted` [box] |
| H1 product timers as points | `de65108`, `9038ef4`, `70f5521` in `8d15e2b` | `TestRetryAt30MinRunsAtRealSpeed`, `TestJobPoints`, `TestObservedWindow` | day 1: maintenance enqueued at lab 05:00:28 (stage 1: 18 hours late) [box] |
| H3 watchdog at lab cadence | same | `TestPassCadence` | day 1: "watchdog task: real-time trigger off"; passes at lab 07:00:15, 23:00:27 and 07:00 [box] |
| H7 early state changes, timer lint | `4f2e313` | `TestTimerLint`, `TestL20TimerLint` | pending (day 12) |
| F2 harness-timing check | `de32d39`, `2cac1df` | `TestLate`, `TestLateClockEpisode` | pending (no INVALID on day 1) |
| F1, F3, F4, F5, F7, F8 honest verdict | `2de9713`, `a0239df` in `d2112b3` | `TestDayVerdict`, `TestClockSeam`, `TestCompareStatusRunRows`, `TestNoRunNightMustNotChange`, `TestBelowFloor`, `TestLedgerUnreadableIsError`, `TestSummary` | **F4 shown on day 1**: status read from the run row (`CHECK_FAILED AAM-CHK-01`), which the old trace words could not say [box] |

### 1.3 Runs and installs

| Item | State | Evidence |
|---|---|---|
| Real install for the 14 nights | Installed 07:40, release build of `45bbd4d`, first backup SUCCESS on NAS and bucket (278 files). Service Running at 14:18 | deploy doc [doc]; service and heartbeat [box] |
| L20 stage 1 (old kit `lab-750f94f`) | Ended 11:27. 1 OK, 13 DIFF. Not product evidence for days 6 to 14 | [evidence] day table |
| L20b (kit `lab-85870eb`) | Launched 14:15, day 1 judged 14:27 (11.3 real minutes), running | [box] |
| Scale test, NAS first copy | 434,000 files, 25.1 GB, 89.7 min; quick check about 40 files/s | [doc] STATUS; status file silent since 12:53 (inside the long check) [box] |
| L00d, L00e 3-day cuts | Passed, merged | [doc] |
| Silent install on Server 2016, doctor 31 pass, dashboard reachable, two test mails | Done | [doc] |

### 1.4 Tests I ran at head (all pass)

`go test ./internal/watchdog/ ./internal/notify/ ./internal/core/clockwatch/ ./internal/core/schedule/ ./internal/core/audit/ ./internal/core/faults/ ./internal/lab/`; `go test ./internal/app/ -run 'Clock|Backward|StartupSweep|Uptime|P73'`; `go test -tags sim ./internal/sim/...`; `go vet -tags sim ./cmd/aamsim/`. The full `tools/ci.ps1` at head is the verifier agent's job; STATUS says it passed at `d2112b3` and `85870eb` is not covered [doc].

---

## 2. Stage 1 problems against fixes

### 2.1 Per problem

"L20b line" is the exact evidence that confirms the fix in the rerun. "Unit only" means the rerun cannot show it.

| Stage 1 problem | Root cause (review) | Fix at head | Test | Proven by | L20b line that confirms it |
|---|---|---|---|---|---|
| Days 2 to 5 (and 6 to 10): NAS `deletions`, `nothing_lost` on renamed files | Judge did not follow renames (README, triage) | `e0dabac` | `TestRenamesAreKept` | unit + L20b | Days 2 to 5: NAS `judge pass` (no `deletions`, `nothing_lost`). Not shown on a night that ends CHECK_FAILED (A1): such a night is judged by the failed-run rule, not the full match |
| Day 6: Tally `*.900` `main_copy (4)` on both | P158: file open across the run (triage) | `3223764` | `TestHeldOpenStaleP158` | unit + L20b | A note `stale_open_p158: N files`, no `main_copy` fail for `*.900` |
| Day 6: "no run" on NAS after the power cut; P202 path not played | H5: the cut fires before rclone writes (fix-plan review) | **Not fixed** (no partial-file trigger in `internal/sim`) | — | — | Not shown. Row 7 will also DIFF on status (A4). P202 keeps its L00d evidence |
| Days 7 to 10: `skip budget`, extra AAM-RUN-04 and AAM-RUN-03, AAM-NAS-01 one row late | H1: retries at 23:31 never started | `de65108`, `9038ef4`, `70f5521` | `TestRetryAt30MinRunsAtRealSpeed` | unit + L20b | Rows 8 to 10: NAS status `FAILED AAM-NAS-01` and no `MISSED ... budget` row; mails: `AAM-NAS-01` in row 8, no RUN-03, no RUN-04; no `invalid: timing` |
| Days 8 to 9: AAM-SYS-03 missing | H3: morning check at lab 23:00 | `9038ef4` | `TestPassCadence` | unit + L20b | `aamsim.log`: "watchdog pass (after morning check 07:00)" each lab day (seen on day 1); AAM-SYS-03 in row 9 or 10 |
| Days 7 to 9: NAS `main_copy` 9, 27, 48 with the NAS switched off | H4: failed run compared with today's source | `ba9b5f0`, F5 in `2de9713` | `TestFailedRunNothingLostPasses`, `TestGapCounter` | unit + L20b | Rows 8 to 10 NAS: judged "nothing lost", status matches `AAM-NAS-01`; row 11: full match after catch-up, gap counter back to 0 |
| Day 10: extra RESOLVED:AAM-RUN-03, RESOLVED:AAM-RUN-04 | follows H1 | as H1 | — | L20b | Row 11 mails exactly `RESOLVED:AAM-NAS-01` (+ `~RESOLVED:AAM-SYS-03`) |
| Days 11 to 14: "no run seen", episode never closed | H2: lab running time was real time; H7 race at 08:00 | `e7f1d45`; `4f2e313`; `9c6826a` (C2) | `TestH2OffsetsWriterAndReader`, `TestL20TimerLint`, `TestClockStepBackWhileRunningIsNotStartupGrace` | unit + L20b | Days 1 to 10: no `clock doubted` in the product log (day 1 confirmed). Rows 12 to 15: run rows exist every night; `RESOLVED:AAM-CLK-03` within the row of its fix |
| Day 11: AAM-CLK-03 and AAM-SYS-03 for one fault (PB1) | Watchdog did not read the clock state | `7753dfa` | `TestPB1RealNotifierOneMailForwardJump` | unit + L20b | Row 12 mails: one `AAM-CLK-03`, **no** `AAM-SYS-03`; watchdog log has no morning check while the episode is open |
| Day 13 to 14: a real miss SUPPRESSED "already reported 2027-01-13" (PB2) | Future stamps; the review shows stage 1 did not prove PB2 itself | `77968e1`, `ca7f443`, `c60759c` | `TestPB2*`, `TestForwardJumpThenFixMailNotHeldBack` | **unit only** | None. L20b's jump is online and one hour long. Watch only that row 15 has `AAM-SYS-03` not suppressed. Also: `labdb` does not mirror the tolerance (review, "not needed for this merge"), so a mail-timing DIFF on rows 12 to 13 is first a harness suspect |
| Day 13: `internet_down` refused by the ledger, Health "ok" | H6 purge roots; F1 | `caced7f`; `2de9713` | `TestDryPlayWouldHaveCaughtH6` | unit + L20b | Day 13 events: no "outside the lane's lab folders"; row 14 cloud status `AAM-CLD-01`. If the cloud deny has no effect (same cause as F6: backup privilege), the row is DIFF or INVALID, never OK |
| Day 4: `deny_file` had no effect, row said "match" | F6: the service reads with the backup privilege | **Not fixed in L20b** (the event is still in its calendar; row 5 has no status) | — | — | **Vacuous.** Night 4 will read SUCCESS and "match". It is not a pass of P70. Fix is in `l20-stage2-prep` |
| Maintenance and reports up to 18 hours late | H1, H3 | `de65108` | `TestJobPoints` | unit + L20b | Day 1: maintenance at lab 05:00:28 [box]. Monday rows: `report:weekly` sent at lab 08:00 |
| Watchdog timing | H3 | as above | — | L20b | as above |
| Missing or extra mails per day | H1, H3, PB1 | as above | — | L20b | Each row's mail verdict `match`, apart from A1's CHK-01 and SYS-03 and the A4 rows |
| "Clock doubted" on calm days | H2 | `e7f1d45`, F3 check `2de9713` | `TestClockSeam` | unit + L20b | No `invalid: clock seam` on days without a clock event |
| Honest verdict F1 to F8 | audit | `de32d39`, `2de9713`, `a0239df` | section 1.2 | unit + L20b | Status file prints `SUMMARY at chunk end: days 14: OK a, DIFF b, INVALID c` |
| C1, C3 | fix-clock-pb review | `c60759c` | section 1.1 | **unit only** | None (needs a 7-day episode; a future `closed_at`) |
| C2 | same | `9c6826a` | section 1.1 | unit; lane on day 168 | Stage 2: day 168 shows an episode and one AAM-CLK-03 |
| Open after the rerun: `~AAM-SYS-03` in row 8 or 9 | triage | — | — | L20b | Settle from L20b rows 8 to 10, then fix the calendar |

Not fixed and not in the rerun: H5; F6 (prep branch); the boot identity seam (every lab "power cut" is a crash to the product, so P219 and P226 d are unit only); PB2, C1, C3 and the no-last-good floor in a lane.

### 2.2 L20b so far against stage 1

| Day | Stage 1 | L20b | Reading |
|---|---|---|---|
| 1 | DAY OK, no mail, 6.0 min | DAY DIFF: both `CHECK_FAILED AAM-CHK-01`; mails AAM-CHK-01 ×2, AAM-SYS-03; health ok; 11.3 min | Product finding A1. Stage 1 missed it because its office actor opened, wrote and closed the Tally files within one lab minute at 07:01; L20b holds them open from 10:06 through the night |
| 2 | DAY DIFF: NAS `deletions (1)`, `nothing_lost (1)` (renamed file); no mail; 3.8 min | DAY DIFF on mail only: **nas=pass, cloud=pass**; mails RESOLVED:AAM-CHK-01 ×1, RESOLVED:AAM-SYS-03 ×2; health ok; 8.0 min | **The rename fix is confirmed** (first full NAS match on a rename day). Both runs SUCCESS, so the check passed once the handle had been closed (unlock at lab 09:45). The extra mails follow from A1. To look at in triage: two CHK-01 were sent but one RESOLVED:AAM-CHK-01 so far, and one SYS-03 gave two RESOLVED mails |

Harness facts already confirmed on day 1 [box]: the real-time trigger is off; watchdog passes at lab 07:00 and after 23:00; maintenance on time at 05:00; clock `OK` after skips; statuses from run rows; a failed run is not compared with the source.

Real minutes: 11.3 for day 1 (install included), 8.0 for day 2. Stage 1 averaged 5.6. Use 8 to 11 minutes per lab day until L20b gives the figure.

### 2.3 What L20b stage 1 cannot give

A clean 14 days. A1 marks day 1 DIFF and may mark more, and the A4 rows are DIFF by expectation. So L20b's use is: confirm each harness fix by the lines above, measure minutes per day, and list the expectation corrections. Stage 2 then starts from day 1 on a new lane with the A1 fix (section 4).

### 2.4 A1: mechanism and the proof to write

**The mechanism below is a hypothesis until the test at the end fails at head.** The facts in A1 are measured; the NTFS explanation is reasoned.

- NTFS updates a file's size and time in the folder listing when the handle closes. A file kept open and grown in place keeps its old listed size, in the live folder and in a snapshot of it.
- rclone copies the true length (it reads the open file's own size): `Copied (new) 124064`.
- `rclone check` compares the listed source size (99,488) with the destination (124,064): `sizes differ`.
- `verify.DecideDaily` excuses a `*` line only when the path is in the locked list or the source time lies inside the run. Neither holds: the file was read (from the snapshot), and its listed time is old. So `CHECK_FAILED`, a mail per destination, and AAM-SYS-03 the next morning.
- In real life: Tally (or any program) left open overnight after data was added. The copy is right; the alarm is false. It repeats every night until the program is closed. In April it could also keep the old year's final backup from ending clean (to be checked: does `CHECK_FAILED` count as "not clean" for the final backup? P230 says the rollover must be perfect).
- Counter-case to explain in the same task: on stage 1 night 6 the Tally files were open across the run, the cloud status was ok and no CHK-01 was sent. So "open and grown" may not be the whole trigger. Night 1 differs in that the file was copied that night (first backup) and its length had changed since it was opened. The test must cover: open and grown and copied; open and grown, not copied; open, same length, content changed.
- Proof first: one real-rclone test (the `locked_proof_windows_test.go` rig): open a file with share-read, append, keep the handle, snapshot or live read, sync, check. It must fail on today's code.
- Fix: the builder and the Fable review choose it. It must compare content for such a file, not excuse it blindly (R1-5 and R1-13 closed exactly that kind of hole). It must stay inside P158 and P217 (no new behaviour).
- This is not caused by today's merges; the installed trial build has the same rule.

---

## 3. Every pending item

"When": **now** (today or tomorrow), **S2** (before stage 2 is launched), **N7** (in the night-7 build), **CI** (before the client install), **waive** (owner ruling needed), **after** (after v1).

### 3.1 From the harness reviews

| Item | When | Reason | Gate |
|---|---|---|---|
| A1 open grown file gives CHK-01 | now, N7 | Product fault in the core nightly path | G3, G4 |
| A4 expectation rows without statuses (7, 12, others) | S2 | Otherwise stage 2 repeats known DIFFs | G3 |
| F9 year-state oracle | S2 (in `l20-stage2-prep`) | Rollover is the owner's second priority and has no oracle | G3 |
| F6 `deny_file` → `vss_disabled` + lock; keep `deny_file` as a "still copied" guard; cloud "unreachable" by deny: check it stops the service at all | S2 (in prep) | P70 is vacuous in the lane | G3 (L10 line) |
| F10 judge rule for skipped files | S2 | Needed as soon as F6 makes a real skip, or every such night is a false DIFF | G3 |
| F13 subset: weekend off, CMOS boot, late old-year file, larger file | S2 (in prep) | P223, P231 | G3 |
| F13 rest: one night off 18:00 to 09:00; Saturday off then catch-up check (P224); deleted file at each destination; damage two nights before the check | S2 if small, else resume point | P224, P225 and P230 are not played anywhere | G3 |
| F11 bound the P158 excuse | S2 | Without it A1's fix cannot be judged: a Tally file could stay months old and pass | G3 |
| F12 `_versions` with `FY 27-28` style names | S2 | First hit is 1 January 2027 (lab day 29); a false NAS failure from then on | G3 |
| F14 remove `?` on return-from-off rows | after the first stage-2 pass of those days | Needs the real mails first | G3 |
| F15 boot identity seam | after v1 (no owner question needed; reboots stay shown by the unit tests of `472337e`) | A test seam in the product; freeze says no; reboots are proven by unit tests only | — |
| F16 L00 and L02 expectations in the current words | before the short lanes | G2 must be the harness's verdict | G2 |
| H5 cut inside a transfer | after v1 (P202 has L00d evidence) | Coverage, not a blocker (review) | — |
| `labdb` mirror of the PB2 tolerance | S2 only if L20b rows 12 to 13 show a mail-timing DIFF | Review: not needed unless seen | G3 |
| `IsCheckNight` per destination | S2 (check: no `func IsCheckNight` in `internal/sim` now; confirm what replaced it) | A NAS failure on a Sunday may be flagged wrongly | G3 |
| F17 short lane on a real bucket | CI | Half the destinations; proofs 7 and 14 cover the core of it | G5 |
| F18 restore day in a lane | after (the restore trial by hand covers v1) | P214 narrows restore | — |
| F19 leftovers, window, reports against the judge, 90-day expiry | CI for leftovers and expiry (cheap ports from livebox); rest after | 6a "all long-lane subjects" names them as must | G3 write-up |
| F20 overseer: unmeasured NAS share is a warning | S2 | Stage 1 ran blind from 10:01 | — |
| F21 README "not covered" list | now (Haiku) | Honest record | — |
| Triage "not proven": does current code label a retry missed because the server was off overnight as AAM-RUN-03? | S2 (the weekend-off row of F13 answers it) | Stage 1 saw it only through H1 | G3 |
| Off-nights review: the livebox calendar must plan full checks through `verify.FullCheckDue`, and needs one off night, a weekend and a check night inside an off period | CI | Otherwise every livebox day after a missed check night fails; livebox is not a v1 gate | — |
| Off-nights review: a server-off span across 1 April in L20 | S2 if the calendar has room, else after | The year step on return is played at New Year only | G3 (L07) |
| `sim-skip-inert-windows` | drop for v1; keep the branch | Saves 20 to 40 minutes, conflicts with H1/H3 | — |

### 3.2 From the tracker (gate G8)

| Item | State in tracker | When | What |
|---|---|---|---|
| Old R6 (unlistable folder stops copying) | open | N7 | Test, or "no longer applies: the dry run is gone, R1-7 covers it" with the test name. G8 counts it |
| Old R8 (report PROTECTED with missed nights) | open | N7 | A named test; P225 changed this area |
| Old I4 (upgrade does not wait for a running backup) | open | **before the night-7 upgrade** | Read the code; the upgrade is done in the daytime, so the risk is low, but G8 counts it and proof 16 needs it |
| R2-5 rest: night-window start not enforced | "fixed for the 06:00 stop" | **waive** (owner, by name, P220) | MEDIUM. With the fixed 23:00 schedules nothing starts outside the window |
| B1 NAS restore hang on a bare share | waived under P20, void since P214 | CI | Try it in the restore trial; fix only if it hangs |
| F-6 QUEUED retry blocks a foreground `aam run` | open | CI | Triage (Opus, read only). It matters for support and for the hand-first-upload trial |
| F-7 WNet 1312 with a bare user name | open | now (docs), CI | RUNBOOK, answers sample and prerequisites: always `HOST\user`. A doctor warning is a new feature (P217): after v1 unless the owner asks |
| F-2 to F-5 | open | now (Haiku) | Already accepted by P229: mark "waived (P229)" |
| R1-13, R1-14, R1-15, R2-10, R2-12, R4-15 (LOW, open) | open | after | LOW may stay (P220) |
| B2, B4, B7, B9, B11, A4, A7, A10, A11 (old, open) | open | CI | One line each: test, or "note, LOW" (they are not R or I, so G8's wording does not count them; P220 does if any is MEDIUM) |
| Note rows R1-10, R1-11, R1-12, R2-8, R2-13, R3-12, R4-12, G7-2a | note | after | LOW, recorded only (P220). R1-12 (year uploaded twice if the name write fails) is the one to look at again after v1 |
| A5 | open, but R4-9 is merged `70ece5e` | now (Haiku) | Mark merged |
| R3-1 to R3-9 "pushed", F-1 "see branch", P219 rows "fixed" | stale | now (Haiku) | Mark merged `c9c0988`, `dbad99f`, `472337e` |
| G7-4 tagged tests, real-rclone suite | partly | CI (release checks) | Run on the box or on the dev PC when it is not the NAS of a running lane |

### 3.3 From PLAN section 0, V1_READINESS and the handoff

| Item | When | Gate |
|---|---|---|
| Morning check of the real install, every day 12-05 to 12-18 (nights 1 to 14), with an evidence snapshot | daily 07:30 | G4 |
| P234: the source drive is chosen at install (the client report lists D: and E:); no document or script may assume E:; shadow-storage placement (P175) is decided on install day | CI: grep RUNBOOK, prerequisites, answers sample and `tools/` for a fixed `E:` | — |
| P236: read the client report locally (never commit it; only counts, sizes and path lengths go into docs, never file names): pre-fill `CLIENT_FOLLOWUP_SURVEY.md`, and check the scale-test shape (file count, folder count, depth, path lengths over 260, largest files) against the real listing | 2026-12-05 to 06, with the scale write-up | gap 6 |
| Night-7 upgrade (P216) | 2026-12-10 | G4, G6 |
| L20 two years | from 2026-12-06 | G3 |
| Scale write-up; the two speed-ups decided | 2026-12-05 to 06 | gap 6, proof 10 |
| Restore trial (year folder from NAS and bucket; one file and one old version by hand) | 2026-12-08 | gap 14 |
| Hand first upload and adopt; exact rclone commands in RUNBOOK | 2026-12-08 to 09 | gap 5 |
| Short lanes L01, L02, L00 | L01 before stage 2; L02, L00 after L20 | G2 |
| L11 snapshot-trouble cut (if L20 cannot carry it) | with the short lanes | G2 |
| Proof 15 watchdog on a lab service | 2026-12-07 to 08 | G1 (MAIL-3) |
| Proof 16 upgrade over a running backup, lab service | 2026-12-09 (rehearsal for night 7) | G6 |
| Dashboard checklist (gap 7) on a lab service | 2026-12-09 | UI-1 |
| Real mail: alert, resolved, weekly report, wrong password (gap 9) | weekly report: Monday 12-07 08:00 from the real install; the rest on a lab install with Gmail | G1 |
| Weekly full check on the real NAS and bucket (gap 10) | real install: Saturday 12-05 night (NAS), Sunday 12-06 night (bucket) | VER-2 |
| Proofs 7 and 14 on the real bucket, lab prefix | 2026-12-08 | G5 |
| Proof 6 full NAS | rule from the L00d refusal (AAM-DST-11 seen, nothing lost) or play once | G5 |
| Proof 9 lab clock | L20 clock days + composed tests | G5 |
| Proof 5, 5b NAS wake and shutdown (P228 b) | **last, just before the client install (P235; P63, P162)** | G5, client install |
| Wizard install, uninstall, rollback, clean machine (gaps 1, 2); proof 18 Defender | after night 14 on the trial box, or on a clean machine (Q1) | G6 |
| Long paths disabled; locked-down server code read (gaps 25, 28) | CI | — |
| G1 row audit of ACCEPTANCE sections 3 to 5 | 2026-12-17 | G1 |
| Release checks on the final build | after L20 and night 14 | G7 |
| Domain-controller test (P209) | after night 14 and L20; needs a restart (Q2) | gap 18 |
| Client prerequisites and survey | client | — |
| Client install | all gates | — |
| `ui` branch front-end work | parallel; never blocks | — |

### 3.4 Branches and worktrees

| Thing | State | Do |
|---|---|---|
| `scale-test` (4 commits ahead; tools and docs) | running | Merge after the write-up and a Fable read (no product code expected) |
| `sim-skip-inert-windows` (2 ahead) | parked (P232) | Leave unmerged; keep |
| `l20-stage2-prep` (0 ahead yet) | being built | Fable review before merge; then the calendar corrections of A4 on top |
| 63 merged, clean worktrees | on the dev PC's small disk | Main session removes the checkouts (not the branches) if it wants the space (A3) |
| `ui`, `v3-go` | not ahead of head | Nothing |
| `origin/fy-overlap`, `origin/mvp-hardening`, `origin/production-release` (Python era, 213+ commits, 20 to 23 November) | unmerged, and must stay so: this branch has no Python tree | Leave them on origin as the archive of the old program (keep-all rule). Never merge. One line in the handoff says so. Deleting them is not needed for v1 |
| Worktrees of `scale-test` and `sim-skip-inert-windows` have their upstream set to `origin/aam-rclone-go` (verifier) | push hazard | Main session: set each upstream to its own branch before any push from them |

### 3.5 From the verifier (read-only Opus, today)

| Item | When | What |
|---|---|---|
| P201 row in `DECISIONS.md`: merge `f673b88` dropped clauses (one AAM-SYS-03 per morning naming destinations and years; a destination set to manual or off stays skipped; a running or queued backup with a fresh heartbeat is no alarm; RUN-03 shares the 3-night count with RUN-01), and the two versions disagree on "owner" or "derived" | now | Haiku reads `watchdog/decide.go`, `watchdog.go` and `notify` for each clause and reports clause by clause; Fable confirms; the row is restored to what the code does, marked "derived" unless the owner's words are on record. A clause the code does not do becomes a tracker row, not a silent edit |
| `tools/ci.ps1` runs no `-tags sim` vet or tests; the import-layer test does not cover the 20 `sim` packages or livebox | S2 | Add the two tagged steps to `ci.ps1` (a tool change, not a feature). The layer table for `sim` packages: after v1 |
| `app.go:187` comment "in release the seam is nil" is false (`service.go:19` always passes `lab.MonoFunc()`); behaviour is right | N7 | Correct the comment in the next product commit |
| F1 resume state (`run_windows.go:61-80`) has no controller-level test | S2 | One test: a resumed chunk still sees the fired events and event errors of the day in play. Stage 2 runs in chunks, so this is on its path |
| L20b shares `lab.index` 60 with L20 (ports 18460 and up, 192.0.2.70) | S2 | Give `L20c` index 61. Only one lane runs at a time anyway |

---

## 4. The plan

Box time limits, every day: nothing heavy on the box 22:00 to 03:00; L20 holds itself 22:30 to at most 03:00; no dev PC builds or tests 22:00 to about 00:30 (it is the NAS); never restart either machine; never delete evidence.

Agents: **Haiku** = lookups, morning checks by script, doc updates. **Sonnet** = box experiments and trials by a written script. **Opus** = building and root-cause work. **Fable** = review before each merge and each launch (P230).

| # | Date | Step | Who | Inputs | Exit (evidence) | Depends on |
|---|---|---|---|---|---|---|
| 1 | Fri 12-04, now | A1 root cause: write the failing real-rclone proof; trace `DecideDaily` and the final-backup rule; propose the smallest fix | Opus (worktree) | section 2.4; L20b run 1 logs | A test that fails at head; a fix; a note on FY effect | — |
| 2 | Fri 12-04 | Doc pass (running, main session) plus section 6's extra rows; P201 row settled from the code (section 3.5); P234 to P236 recorded | Haiku; Fable confirms P201 | this plan | Tracker, handoff, CONTEXT, README, DECISIONS corrected | — |
| 3 | Fri 12-04, about 16:30 to 17:30 | L20b reaches day 14; copy the evidence | (running) | — | `DONE` and a `SUMMARY` line in the status file | — |
| 4 | Fri 12-04 evening | L20b triage: each row against section 2.1; list of expectation corrections; minutes per day | Fable (read only) | L20b evidence | `docs/experiments/2026-12-04_L20b_stage1.md` with the day table and a ruling per DIFF or INVALID day | 3 |
| 5 | Fri 12-04, 21:50 to 23:00 | Scale stops; holds; real night 1 | — | — | — | — |
| 6 | Sat 12-05, 07:30 | Morning check, night 1; evidence snapshot | Haiku with `tools/trial/*` | deploy doc list | Two SUCCESS rows, no incident, `check_cloud` 0 differences; folder in `C:\aam_trial_evidence` | 5 |
| 7 | Sat 12-05 | Review and merge the A1 fix | Fable, then main session | step 1 | `tools/ci.ps1` and the tagged tests pass on the merge | 1 |
| 8 | Sat 12-05 | Finish `l20-stage2-prep` (F9, F6, F13 subset) and add: A4 rows, F10, F11, F12, F20, `IsCheckNight` check, F16, the F1 resume test, `ci.ps1` sim steps, lab index 61 | Opus (prep agent), Sonnet for F16 | step 4 list | Branch pushed; every calendar change has its reason in a comment | 4 |
| 9 | Sat 12-05 | Review and merge the prep branch | Fable | step 8 | Gates pass; `TestL20TimerLint` and the dry play pass on the new calendar | 8 |
| 10 | Sat 12-05, from 08:00 | Scale cloud steps; then the write-up `2026-12-05_scale_test.md` | scale agent | — | `DONE` in `E:\aam_scale\launcher\status.txt`; timings per step; nightly no-change time and full-check time against the 7-hour window. Each audit hashes 434,000 files at about 40 files/s (about 3 hours), so it may not be DONE by Saturday 21:50. **If it is not, the scale test yields on Sunday**: it is stopped cleanly (`stop.request`) before step 13 and resumed in the nights' daytime gaps after L20c ends; L20c is the long pole | — |
| 11 | Sat 12-05 night | Real night 2: first weekly full check on the real NAS share | — | — | Sunday morning: a NAS check record, VERIFIED, no mail | — |
| 12 | Sun 12-06 morning | Morning check, night 2. Build the stage-2 kit from the gated head (`aam.exe` lab + `aamsim` together) | Haiku; Sonnet for the kit | step 9 head | Kit commit written in the lane manifest and README | 7, 9 |
| 13 | Sun 12-06, about 09:00 | **L01** (14 lab days, stand-in NAS) as a canary of the kit | Sonnet launches; Fable reads | kit | 14 of 14 DAY OK, 0 INVALID. About 2 hours | 12; scale idle |
| 14 | Sun 12-06, about 12:00 | **Stage 2 = a new lane `L20c` from day 1** (the calendar changed on days ≤ 14, and the product changed: 6a rule 4). First `-ToDay 14`, windows Near 65 s, Quiet 30 s | Sonnet launches; Fable reads | kit; fresh lane root and NAS folder `aam_sim_L20c`; L20 and L20b kept as evidence | Days 1 to 14: every day OK, or ruled in writing; no INVALID; mail days equal to L20b's after its rulings (the owner's speed check) | 13 |
| 15 | Sun 12-06, about 15:00 | Extend `L20c` to day 731 (`-ToDay 731`), detached | Sonnet; go-ahead by the main session | step 14 clean | Launcher line in the status file | 14 |
| 16 | Sun 12-06 | Fable read of the scale write-up, with the shape check against the client report (P236: counts, sizes, path lengths only); decide the two speed-ups; merge `scale-test` | Haiku for the report figures; Fable | step 10; client report (local) | Decision written in DECISIONS (a speed-up is built only if a nightly run or the weekly check does not fit the window; that would be a new owner question) | 10 |
| 17 | Sun 12-06 night | Real night 3: first full check on the real bucket | — | — | Monday morning: a cloud check record, VERIFIED | — |
| 18 | Mon 12-07, 08:00 | First weekly report mail from the real install (Gmail) | Haiku checks | — | One `report:weekly` SENT row; the owner's mailbox has it | — |
| 19 | Mon 12-07 to Tue 12-08 | Proof 15 (watchdog: crash loop to "then none", stop by a person, hang, long rclone not killed, missed-night mail) on its own lab service | Sonnet, script kept in `tools/` | lab build; ACCEPTANCE proof 15 | Write-up with the watchdog log lines and one mail each | light box load only |
| 20 | Tue 12-08 | Real bucket proofs 7 and 14 (lab prefix, `integration` tests); read one noncurrent version from `v2trial/` (read only) | Sonnet | `AAM_INT_*` variables | Test output; the object version listed and downloaded | — |
| 21 | Tue 12-08 to Wed 12-09 | Restore trial (P214) and hand-first-upload + adopt trial (P194, P196), lab names, small data; B1 and F-6 looked at here | Sonnet; Opus if a fault appears | RUNBOOK sections 3 and 8 | Restored tree equals the source by hash; adopt: the next run copies nothing; RUNBOOK has the exact commands | — |
| 22 | Wed 12-09 | Close old R6, R8, I4 (tests or reasoned lines); F-6 triage | Opus; Fable review | tracker | Tracker rows closed; G8 line true | — |
| 23 | Wed 12-09 | Cut the night-7 build from the gated head. Release checks on that commit. Proof 16 and the dashboard checklist on a lab service: upgrade build A to B over a running backup, failed upgrade restores `.prev`, rollback | Sonnet builds and rehearses; Fable signs | the gated head of Wed 12-09 (a cut-off, not a gate: the A1 fix and the G8 closures go in if reviewed by then; L20c's state is recorded, not required) | Installer hash recorded; `ci.ps1`, tagged vet, `govulncheck` clean; rehearsal write-up | 7, 22 |
| 24 | Thu 12-10, 10:00 to 13:00 | **Night-7 upgrade** of the real install (after the morning check of night 6, long before 22:30) | Sonnet by script; main session watches | step 23 build | Service Running on the new version, `.prev` kept, doctor 0 fail, no mail; night 7 both SUCCESS (checked Fri 12-11) | 23 |
| 25 | about Thu 12-10 to Sat 12-12 | `L20c` reaches day 731 (8 to 11 real minutes a lab day, about 21 usable hours a day: 5 to 6.5 real days) | (running); Haiku reads the `SUMMARY` line twice a day; Fable rules each DIFF or INVALID | — | `DONE`; every day OK or ruled and rerun | 15 |
| 26 | when 25 ends | L20 write-up with the 6a map table (each "must" line, its day, the judge's result) | Opus drafts; Fable checks against raw results | L20c evidence | `docs/experiments/<date>_L20c.md`; HARNESS section 10 row | 25 |
| 27 | after 25 | **L02** (10 days), **L00** (14 days, real share), L11 cut if needed | Sonnet; Fable reads | F16 expectations | Each lane: all days OK or ruled; write-ups | 25 (one lane at a time on the box) |
| 28 | budget | **One L20 restart from day 1** if a product fault appears (6a rule 4): 5 to 6.5 more real days, so to about 12-18 | — | — | — | — |
| 29 | Thu 12-17 | G1 audit: every Must row of ACCEPTANCE sections 3 to 5 as shown, waived or open | Opus (read only); Fable | all write-ups | Updated `V1_READINESS.md` | — |
| 30 | Fri 12-18 | Morning check of night 14; G4 verdict | Fable | 14 evidence folders | 14 nights (6 before, 8 after the upgrade): destinations match each morning, no unexpected mail | 24 |
| 31 | Fri 12-18 to Sat 12-19 | On the trial box, after G4: uninstall keeping data, wizard install, uninstall with purge, Defender scan (unless Q1 gives a clean machine) | Sonnet | final build | G6 rows; proof 18 | 30 |
| 32 | after 30 and 25 | Domain-controller test (P209). Last, because it cannot be undone easily and needs a restart | Sonnet; owner present | Q2 | Install and a few nights on the DC; clock rule; snapshots with the NTDS writer. The client's server is a DC (client report), so this is not optional | 30, 25, 31, Q2 |
| 33 | then | Final build, release checks (G7), tracker and readiness final; client prerequisites and survey (pre-filled from the client report, P236) | Fable signs each gate | all | G1 to G8 met or waived by name, except proof 5 | all |
| 34 | last, just before the install (P235) | Proof 5, 5b on the client's real NAS: wake, connect as Local System with `HOST\user` (F-7), backup, shutdown | Sonnet by script; owner present | client access | NAS woken and shut down by the program; logs kept; G5 closed | 33 |
| 35 | install day | Client install by RUNBOOK: source drive chosen in the wizard (P234), shadow storage placed that day (P175), bucket versioning and lifecycle set by us (P206) | owner and main session | 34 | Install report, doctor 0 fail, first night SUCCESS | 34 |

Rules for the plan:

- One lane at a time on the box. A lane and a light real-time proof (steps 19 to 23) may share it; a lane and the scale test may not.
- A product fix found after step 24 goes into the final build. Default (owner may overrule, Q3): the 14 nights are not restarted; a second upgrade of the real install is done only for a fix in the nightly path, and then at least 3 clean nights must follow it.
- A DIFF day is never closed by editing an expectation without a written ruling in the lane's write-up.

---

## 5. Questions only the owner can answer

| # | Question | Why it cannot be decided here | Recommendation |
|---|---|---|---|
| Q1 | G6 says "clean install" and proof 18 needs a clean Server 2016. The trial box is not clean. | No clean machine | Accept the trial box after night 14 (step 31), or give a Server 2016 VM |
| Q2 | The domain-controller test (P209) needs a restart of the trial box, which P143 forbids, and it changes the box for good. | Two decisions conflict | Allow the restart for this step only, after steps 30 and 31 |
| Q3 | If a product fix lands after the night-7 upgrade: do the 14 nights restart? | G4 and P216 do not say | The default written in section 4 |
| Q4 | R2-5's rest (the night-window start is not enforced) is MEDIUM and needs "fixed or waived by name" (P220). | P220 | Waive: the schedules are fixed at 23:00 |

Not asked, because decided or routine: proof 5 (P235: last, before the client install); the F15 boot seam (after v1, freeze); `sim-skip-inert-windows` (parked, P232); F-2 to F-5 (P229); the A1 fix (a bug fix under P230; it goes through the Fable review).

---

## 6. Document corrections (Haiku, one commit)

| File | Wrong or stale | Correct |
|---|---|---|
| `docs/archive/HANDOFF_2026-12-04.md` | Head `8d15e2b`; `fix-clock-pb` and `sim-honesty-f1-f8` "in flight"; scale status at `E:\aam_scale\smoke\launcher\status.txt` | Add a dated note on top: both merged (`3623446`, `d2112b3`); L20b running; scale status is `E:\aam_scale\launcher\status.txt`; point to this plan |
| `docs/reviews/FINDINGS_TRACKER.md` | G8 line "every HIGH is fixed or waived" reads as met; R6, R8, I4 open; R3-1 to R3-9 "pushed"; F-1 "see commit on that branch"; R4-14 and P219-1 "fixed, 472337e"; totals say "merge not yet recorded"; A5 "open"; F-2 to F-5 "open" | G8 not met until R6, R8, I4 are closed and R2-5's rest is waived; merged `c9c0988`, `dbad99f`, `472337e`; A5 merged with R4-9 (`70ece5e`); F-2 to F-5 waived (P229); add row **F-8: open grown file gives AAM-CHK-01 (A1)**, HIGH until triaged |
| `docs/CONTEXT.md` | "`L20_README.md` ... not written yet" | It exists |
| `docs/ACCEPTANCE.md` G3, `DECISIONS.md` P204 | "731 lab days from 1 December" | ACCEPTANCE G3: from 4 December 2026. P204: add a dated note under it, do not rewrite the decision text |
| `docs/experiments/L20_README.md` | "Before stage 2, rebuild `aamsim.exe` into `C:\aam_labkit_L20`" | Stage 2 is a new lane with a new kit; add the L20b day-1 finding to the State table; extend "Not covered" (audit 4.6) |
| `tools/harness/l20_calendar.py` rows 5, 7, 12 (through the prep branch, not by hand in the TOML) | Notes name SKIPPED_FILES or an abandoned run, but no `statuses` | Step 8 |
| `docs/STATUS.md` top | No word on A1 | One line under L20b: day 1 DIFF, AAM-CHK-01, see this plan |
| `docs/HARNESS.md` section 10 | "Not yet run" | Rows for L20 stage 1 (not valid, triage) and L20b when written up |
| `docs/V1_READINESS.md` section 4 | G7 and G8 lines predate the merges | Refresh at step 29 |

---

## 7. Counts

- Done and verified at head: 20 product fix groups (section 1.1), 10 harness fix groups (1.2), 6 runs or installs (1.3). Of the product groups, 4 are proven by unit tests only and cannot be shown by L20b (PB2, C1 and C3, the clock floor, the reboot rules); P70 is commit and document only (not rerun here).
- Stage 1 problems (section 2.1): 20 rows. 14 have a fix at head that L20b can confirm (H1, H2, H3, H4 and F4 show on day 1, the rename fix on day 2). 3 are unit only or wait for stage 2 (PB2; C1 and C3; C2 on day 168). 2 are not fixed (H5, F6). 1 is an open expectation question (`~AAM-SYS-03`).
- New from L20b: 1 product finding (A1, AAM-CHK-01 on an open grown file).
- Pending rows: harness 24 (3.1), tracker 14 (3.2), plan and readiness 25 (3.3), branches and worktrees 7 (3.4), verifier 5 (3.5): 75 rows.
- Owner questions: 4 (Q1 clean machine, Q2 restart for the DC test, Q3 fix after the upgrade, Q4 waive the rest of R2-5).
- Gates today: none met. G4 running. G8 needs 3 closures (old R6, R8, I4) and 1 waiver. G3 needs a new lane from day 1 (`L20c`).
