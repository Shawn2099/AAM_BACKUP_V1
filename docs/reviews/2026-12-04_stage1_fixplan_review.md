# Review of the L20 stage 1 fix plan, 2026-12-04

Input: `2026-12-04_L20_stage1_triage.md` (H1–H7, PB1, PB2), branch `sim-skip-inert-windows`, owner decisions P230 and P231. Read only; no code was changed.

How each claim below was checked:

- **[evidence]**: the copied lab DB, product and watchdog logs, and `aamsim.log`. The kit was the old build `lab-750f94f`.
- **[code]**: read in the code at head `20121b8`.
- **[not checked]**: reasoned, not run. No test was run for this review.

## 1. Verdict

- The harness causes H1, H2, H3, H6 and H7 are proven. Stage 1 days 6–14 are not evidence about the product. Fix the harness first.
- PB1 is proven and real. It is a duplicate mail, which P230 accepts, and the fix is small.
- PB2 is a real class of fault, but the triage's mechanism is not what the evidence shows (section 4). The fix must be chosen from the code paths, not from notification 56.
- **New, and the most valuable product finding: with a dead CMOS battery the pause can be silent.** The clock mail cannot be sent while the date is years back, Windows does not correct such a clock by itself, and the morning check reports nothing. Section 5. This needs an owner decision.
- Do not merge `sim-skip-inert-windows` now. Rerun stage 1 from day 1 on a fresh lane root.

Ranking by real-world value:

| Rank | Item | Why |
|---|---|---|
| 1 | H1, H2, H3 (with H7, H6) | They decide whether the two-year lane proves anything. |
| 2 | Backward clock: the silent pause (B1 in section 5) | Expected on the client (P219, P231). Backups can stop for days with no mail. |
| 3 | H4 | Without it a real loss can hide behind "not judged", or a correct failure reads as loss. |
| 4 | PB2 | Rare (large forward jump), but it can silence mail for weeks. |
| 5 | PB1 | One extra mail. Cheap, and PB2's watchdog part needs the same fact. |
| 6 | H5, inert windows | Coverage and about 30 minutes of run time. |

## 2. Harness items

### H1. The time-lapse skips product retries: proven

- **[evidence]** Rows 19, 23, 27, 31 are retries with `not_before` about 23:31–23:33. None started. Each ended `MISSED/budget` at the next real-speed window (19:58, 09:48, 22:58, 14:58 the next day).
- **[code]** `points()` holds only backup schedule times and scenario items; `observe()` never reads the database.
- The plan (QUEUED `not_before` and RUNNING rows as points or "working") is right but not complete. The product acts on its own at these times, and each must be a point or a "working" signal:

| Product timer | Where | Needed |
|---|---|---|
| Retry `not_before` (end + 30 min; also the startup sweep's retry) | `runner/terminal.go:109`, `sweep.go:110` | Point at `not_before`. |
| A runnable QUEUED row (no `not_before`, or it has passed) | runner loop | Counts as working. Row 15 started 2.5 min after the NAS pass ended, with a mail retry between; rows 22, 26, 30 waited 2 min behind NAS connect retries. With Quiet 30 s those gaps would be skipped. |
| RUNNING row | | Counts as working (the `RunningRow` field exists and is never set from the DB). |
| Held mail release, `held_until` = `not_before` + 2 h | `notify.HeldUntil`, tick step 4 | Point. |
| Resend of a mail that failed, 30 min after the attempt | `Flush`, `MailResendAfter` | Point while an open incident is unmailed. This is what SAFE-5 needs. |
| Critical reminder, last mail + 7 days | `NextRepeatAt` | Point. |
| Maintenance 05:00, weekly and monthly report 08:00 | `sched.Jobs()` | Points from the job table, not a hand list, so a new job cannot be forgotten. |
| Watchdog morning check 07:00 | H3 | Point plus a pass. |
| The 06:00 stop | | Covered while a run is working; add the point so an idle QUEUED row is closed at the right lab time. |
| Clock recheck every 5 min while an episode is open | H2 | Covered once Mono follows lab time: the first tick of any window rechecks. |
| Startup grace 3 min | `sched.StartupGrace` | In the lab `Uptime` is lab wall time **[code]**, so a skip ends the grace early. After a lab service start, hold real speed until the first tick that is not `startup_grace`. |

- I found no 09:00 rule in the product code. SAFE-5 in the PRD is "retried until sent"; the release time comes from `held_until` and the 30-minute resend.
- Read the product's values through the `store` package opened read-only (`EarliestNotBefore` exists). The harness must not carry its own SQL.
- Hidden breakage: more real-speed time per lab day. Measure it on days 1–14 before stage 2.

### H2. Lab Mono is real time: proven, the seam is right

- **[code]** `app.go:187`. **[evidence]** `clock doubted drift_s 2595510`; the episode opened at real 11:12:22 and the fix came at real 11:13:36. The 5-minute recheck counts from the last full check, so the next one was due at real 11:17:22 or later; it ran at 11:18:22, more than a lab day on, inside the "nettime wrong" event.
- "Lab Mono follows the true lab offset" is the right seam: Mono then means "time the machine has been running", which is what it means in production.
- The product knows only the program offset (true + skew). The true offset must reach it. Put both values in **one** offset file, read in one read and cached together (the existing 100 ms cache). Two files would give a false drift whenever a skip lands between two reads. A file with one number keeps today's meaning.
- Residual: `drift()` takes `now` from the caller and reads Mono later. A skip between the two gives one false "clock doubted". With internet time up it costs one check. With internet time down it sets `jumpUnconfirmed` and no last good time is saved until the next measured check. Accept it and log it; it is rare.
- Release safety: add `lab.MonoFunc()` beside `lab.NowFunc()`; it returns the plain process clock when `lab.Active()` is nil, which is always the case without `testseams`. Add a case to `internal/lab/lab_release_test.go`, and update "The lab settings contract" in `HARNESS.md` section 1.
- Hidden breakage: every clock event in every lane now behaves differently (detection within one tick, close 5 lab minutes after a fix). Day expectations for clock days may shift. Do not edit them before the rerun.

### H3. The watchdog runs at random lab times: proven, the plan is not complete

- **[evidence]** Morning checks ran at 22:59, 23:04, 22:58, 23:00:54, 23:04. On 12-11 and 12-12 "progress" was the night's queued or running row.
- An on-demand pass at 07:00 alone would create new false results **[code]**:
  - **Stale heartbeat.** The heartbeat is stamped in lab time once per real minute. A pass right after a skip sees it older than 30 min, so `serviceAlive` is false and RUNNING or QUEUED rows do not count: a false AAM-SYS-03. Start the pass only after a heartbeat newer than the arrival in the window has been seen.
  - **P226c.** `PrevPass.Before(due)` means "the server was off". If the lab watchdog passes only at 07:00, every single missed night looks like server off and its mail is dropped. Run a pass after each schedule point as well, and none while the scenario has the server off.
  - **Cadence rules.** `StoppedGrace` 16 min, the two stale readings 5 to 25 min apart and `PassGapMax` 15 min assume a 10-minute task. Events that test a stopped or frozen service need passes at lab cadence inside their window.
- Design: in time-lapse lanes disable the task's real-time trigger and let the harness run the pass (through the task, so the same account and command line are used) at each point, and wait for `watchdog_state.last_run` to move before leaving the window.
- Maintenance and reports: covered by the H1 table.

### Launcher windows (Near 65 s, After 60–70 s, Quiet 30 s)

- A fixed After of one tick is fragile: one late tick and the skip happens before the product saw the due time, which recreates H1.
- Use an observed condition, as the harness does elsewhere: leave a point's window when a heartbeat stamped at or after the point exists **and** no row is RUNNING or runnable. The heartbeat is a small file; no database read is needed for it. After and Near then stop mattering much and can be short.

### H4. Judging a target whose run failed: proven; the fix must tighten

- **[code]** `run_windows.go` judges whenever the trace has any record for the target. A NAS run that failed at the port probe is then compared with the current source.
- "Skip judging when the run failed" would hide loss. Judge by outcome instead:
  - **Run SUCCESS (or good):** today's full check, unchanged.
  - **Run FAILED, MISSED, ABANDONED, PARTIAL:** (a) the destination must still hold everything it held after its last good run (nothing lost, nothing deleted); (b) the day's expectation row must name that outcome, otherwise the day fails as "unexpected run outcome"; (c) a counter of nights since the last full match is kept per target.
  - **The first good run after failures** must match in full. The counter must never pass 2 unless the scenario says the destination is down (P230), and a weekly check night must bring it to 0.
- Never write "pass" or "not judged" for a night that has a run row without one of these checks.

### H5. Power cut at a trace step: the cause is proven, the proposed fix is not enough

- **[evidence]** The cut fired on `S7a start` at lab 23:00:48, 8 s after the row started. (Row 17's `ended_at` 23:01:48 is the restart sweep, not the cut.) Whether a partial file existed is not recorded.
- **[code]** `S7a start` is written before `runSync` starts rclone. A synchronous hook there kills before rclone writes anything, so again no partial file.
- Two needs, two tools:
  - Cut exactly at a step (S3, S6, S7 end, S9): a blocking gate in the lab build is fine, behind `lab.Active()`.
  - P202 partial files: trigger on the thing itself. The office writes one large file that day, the harness watches NAS main for `*.aampartial` and cuts when it sees one. The day must assert that a partial file existed at the cut; otherwise the day is "not exercised", never "pass".
- A lab kill of `aam.exe` should also end the lane's `rclone.exe` (check what `POWER CUT` kills today; the log names only `aam.exe`). A real power cut stops both.
- P202 already has real evidence from lane L00d. This item is coverage, not a blocker.

### H6. PurgeRoots: proven

- **[evidence]** `ledger: path "F:\aam_sim\L20\cloud" is outside the lane's lab folders`. **[code]** For a remote NAS the roots are the base, the source parent and the NAS lane folder; the cloud stand-in root is under none.
- Fix: for a remote NAS add the lane's own folder on the destination drive (`<dest>\<short>`), never the drive or `aam_sim` itself.
- `PurgeRoots` is both the ledger's allow-list and the delete list of `cleanup --purge`. After the fix a purge also deletes the cloud stand-in of a remote lane. That is correct, but never purge the stage 1 root (owner rule on evidence).
- `remote_nas_test.go` asserts `PurgeRoots()[2]`: append the new root, do not reorder.
- `internet_down` has never played to the end in a remote lane, so more refusals may follow. Add a test that dry-plays every event kind of the L20 calendar against a remote-NAS plan and fails on any ledger refusal.

### H7. Event ordering: proven, with a limit

- **[evidence]** Product recheck at 08:00:00.9; "internet up" applied at 08:00:03 (the actor took 3 s).
- The real world gives no order to two things at the same second, so no expectation may depend on one. Two rules:
  - The harness applies a state change a few seconds before its nominal time (at least the actor's own run time) and journals both times.
  - A scenario test fails when an event boundary lies within 2 minutes of a product timer point (schedule times, 05:00, 06:00, 07:00, 08:00), unless the event is marked as deliberate.

## 3. PB1: overdue mail while a clock episode is open

- **Proven.** **[evidence]** Notification 54 (AAM-CLK-03) at 12:58:46 and 55 (AAM-SYS-03) at 12:59:47: two mails, one fault. **[code]** `watchdog.go` never reads the clock state.
- Gating the morning check on an open episode is right under P188, P160 and P164: every time the check uses (the date, the last due time, the stamps it writes) comes from a clock known to be wrong.
- What the watchdog should do: **defer, not skip-and-mark.**
  - While gated: no morning check, no resolving of `MissedDue`, and `LastMorningCheck` is not written. Service care (start, kill, service mails, flush of queued mail) is unchanged.
  - The gate is "episode open **and** the service is healthy (running, fresh heartbeat)". Only a live service rechecks the clock; a stale open episode must not silence the watchdog.
  - If `clock_state` cannot be read or parsed, do not gate. A duplicate mail is better than silence.
  - Put the rule in `decide.go` as an `Input` fact with table tests; `watchdog.go` only reads the setting.
- An episode open for days: the owner is told by AAM-CLK-03, which is critical, so it repeats every 7 days (P164). The subject says backups are paused. The service flushes reminders in its light loop, which the clock pause does not stop **[code]**. If the service dies meanwhile, the gate lifts and the service alerts apply. This holds only when the clock mail can be sent: see B1.
- After the episode closes, the next pass runs the normal check **[code, not run]**:
  - One paused night: the tick writes a late `MISSED/budget` row, which counts as progress, so no mail. If the watchdog passes before that tick, it can mail once. This is the same shape as accepted limit P229 (1).
  - Two or more paused nights: one AAM-SYS-03 listing them (P225). True and useful; not "server off" handling.
- Hidden breakage: the gate reads one setting and adds one early return, so the risk is low. Tests to add: `Decide`/gate table (open and healthy, open and stale heartbeat, unreadable state, closed); a composed test with the real notifier: forward jump gives exactly one mail; episode closed gives the check on the next pass.

## 4. PB2: future-dated stamps

### What the evidence shows

- Notification 56 was SUPPRESSED because the incident was open and already mailed. That branch of `raiseWithFollowup` compares no dates. The "miss" itself was a morning check 2 s after the due time with the episode still open: PB1 + H2 + H3. The kit also predates P226a (the incident has `critical = 0`).
- So stage 1 does not prove PB2. Prove each path below with a unit test before fixing it.

### What a future stamp breaks at head [code, not run]

| Stamp | Effect after the clock is corrected | Where |
|---|---|---|
| `notifications.created_at` of a failed attempt | `now.Sub(created) < 30 min` is true for weeks: the first mail, the reminder and the RESOLVED mail are not retried | `Flush`, `reminderCoolingDown`, `flushResolved` |
| `incidents.last_sent_at` | The critical reminder waits until the future date + 7 days | `NextRepeatAt` |
| `incidents.held_until` | A held mail is not released until then | `HeldExpired` |
| `watchdog_state.missed_due` | No run can be "since" a future due time, so AAM-SYS-03 never resolves and later real misses are suppressed | `StillMissed` |
| `dest_mode_since.ReportTriedAt` | The destination-off report is not retried | `sched/destoff.go:33` |

Already safe: run rows and schedule floors (c774ad9), `sending_until` (the claim query ignores a claim dated too far ahead), the watchdog's service times (`StoppedSince`, `LastStaleAt`, `LastStart`, `Alerts`, `PendingMail`), the heartbeat, the maintenance flag, `LastMorningCheck` (a date string that simply differs).

In stage 1 `missed_due` healed only because a later morning check also found a miss and `MergeMissed` keeps the earlier due time.

### The fix

- "Never write under a doubted clock" (P160) cannot be the whole answer. With no internet a forward jump is trusted by decision (P166 (1), (7)): backups run and stamps are written. c774ad9 is the net for run rows only.
- A table repair when the clock is corrected is the wrong tool: it rewrites history, and if it ever ran while the clock was behind it would clamp every true stamp.
- **Recommended: tolerance at the read sites**, the rule the code already uses for floors (`schedule.EffectiveFloor`) and in the watchdog ("a time in the future does not block"). One pure helper next to `schedule.FutureLimit`: a stamp later than now + 1 h cannot be true and never blocks. Apply it at the five sites in the table. In the watchdog, drop a `missed_due` entry dated after now, only while no clock episode is open (the PB1 fact).
- Each site heals itself: the next attempt or mail writes a true stamp.
- TIME-5 in the PRD ("dates recorded while the clock was wrong must never stop later backups silently") and ARCHITECTURE section 11 already require this, so it is a bug fix under P217.

### Hidden breakage

- **The tolerance must not apply while the clock is behind**, when every true stamp looks future. Traced in the code:
  - First mail: safe. A new attempt becomes the newest row (`ORDER BY id`), so the 30-minute cooldown holds.
  - Reminder: **not safe.** A sent reminder rewrites `last_sent_at` (`sendIncident`), so a successful send happens once. A failed one does not: `reminderCoolingDown` ignores an attempt that is not after `last_sent_at`, and an attempt stamped with the old date never is. The result would be one failed attempt per minute for each open critical incident, for the whole pause. With a dead battery every send fails (B1), so this is exactly the case P231 forbids.
  - So: apply the tolerance only while no clock episode is open. `notify` reads `clock_state` from the store, the same fact PB1 gives the watchdog. While an episode is open, `Flush` sends first mails only (the clock mail must go out) and leaves reminders and RESOLVED retries alone.
- **An existing loop of the same kind, at head, without any fix [code, not run]:** `flushResolved` treats an attempt as cooling only when it is not before `closed_at`. If an incident closed with its RESOLVED mail unsent and the clock then goes back, every attempt is stamped before `closed_at`, and the RESOLVED mail is retried every minute while it fails. Narrow, but the "first mails only while an episode is open" rule above closes it too. Add a test.
- The no-last-good hole (section 5) lets the clock be behind with no episode open. Close it in the same change, or the gate has a gap.
- `HeldExpired` with tolerance, clock not behind: a hold dated too far ahead is released. One mail, possibly early. Acceptable.
- Other stamps a wrong clock can leave, checked for this review:

| Stamp | Finding |
|---|---|
| `settings.clock_last` (`at` was in the future in the evidence) | Safe [code]. Two readers use only `result`; the 10-minute reuse (`guard.ReuseConfirmed`) refuses an `at` after now and needs an OK result, which only internet time gives. |
| `last_good_alerts.json` `written_at` | Safe [code]. Only `doctor` reads it, for a warning. |
| `incidents.sending_until` | Safe [code], see above. |
| `snapshots` times, `decisions.expires_at`, `fy_retired_at`, `baseline_since`, `skipped_paths` nights | Not checked. They are written only inside runs or by a person, and runs pause in an episode; an offline forward jump can still stamp them. Check before PB2 is closed. |
| Purges (logs, DB backups, old rows, NAS versions) | Safe [code]: they need a clock confirmed by internet time (R2-3, `guard.PurgeAllowed`). |
- Tests: one table test per site with a stamp 30 days ahead and one 2 days ahead of a backward clock; a composed test "offline +30 d, a mail attempt fails, clock corrected: the mail goes out within one resend period"; the watchdog `missed_due` case.

## 5. The backward clock (dead CMOS battery), P231

Checked against the code at head. Nothing here was run.

### (1) Boot with the clock years back

| Part | Behaviour | Status |
|---|---|---|
| Scheduler | First tick after the 3-minute grace: clock behind last good, full check, pause. Nothing is queued, no MISSED rows. | [code] `clockwatch.Tick`, `sched.Tick` 4b |
| With internet | The time server's certificate is not valid at that date: verdict wrong (certificate date). Pause. | [code] `DecideClock` |
| Without internet | Behind last good: wrong. Pause. | [code] |
| Runner (a QUEUED row, "Backup now", `aam run`) | Checks the clock at run start, pauses, tries again every 5 minutes. | [code] `checkClock`, `PauseRecheckAt` |
| Maintenance, reports | Not queued; maintenance also checks. Purges need a confirmed clock (R2-3). | [code] |
| "Verify now" | Ends FAILED with AAM-CLK-03. | existing test `app/audit_clock_test.go` |
| FY activation, rollover | Happen only inside runs, so they are paused. | [code] |
| `clock_state.last_good` | Not saved while behind. | [code] `NextClockStep` |
| Clock-ahead net | Not reached while paused (step 4c comes after 4b), so true rows are not marked "ahead". | [code] |
| Watchdog | The morning check runs under the old date and finds "installed after the last due time": no mail. Service care goes on. | [code] `EvaluateDest` |

Three things do **not** meet "nothing written with the wrong date" **[code]**:

- **The clock incident itself** and its notification rows carry the old date. Harmless: it closes at the true time.
- **The startup sweep runs before any clock check** (`lifecycle.go:250`). After a power cut during a backup, which is the same event that resets the clock, it ends the RUNNING row with the old date, queues a retry with `not_before` at the old date, and opens AAM-RUN-04 (held) with old stamps. The retry does not run (the runner pauses it). Old stamps expire things instead of blocking them, so this is cosmetic: an `ended_at` before `started_at`, and one "backup was interrupted" mail that is true. Recommendation: accept it, prove it with a test, and say so against P231. Moving the check before the sweep is a larger change than the harm justifies.
- **The watchdog state** (`last_run`, `last_morning_check`) gets the old date. Harmless **[code]**: a `last_run` after now is treated as a long gap, and the date string simply differs after the correction.

**B1. "Exactly one AAM-CLK-03 mail" can be zero mails.**

- `mail/send.go` builds its `tls.Config` without a time, so the mail server's certificate is checked at the system date **[code]**. At a date years back, a current certificate is "not yet valid" and every send fails.
- The watchdog's direct mail uses the same send (`watchdog/fallback.go` calls `mail.SendWith`, also without a time) **[code]**.
- When the clock is corrected the incident closes. An incident that was never mailed sends no RESOLVED mail **[code]** `closeIncident`.
- So with the clock years back, nobody is mailed, the morning check is quiet, and backups stay paused until someone looks at the dashboard or the Event Log.
- For a small backward step (the L20 "back −2d") the mail goes out normally.

A second, smaller gap: **no last good time, no internet, clock back.** With `clock_state` missing or reset (R2-6) the tick does not pause. Dated before the install nothing is due, so nothing runs and nothing is mailed; and the clock-ahead net would mark true rows as "ahead". Small fix: when no last good time is stored, use the newest run start as the floor (the runner's offline check already has this rule, `clockcheck.Offline`).

### (2) The clock is corrected to the true time

- The open episode is rechecked at the first tick at least 5 minutes after the last full check; it closes and backups resume **[code]**. With internet: measured and agreed. Without: a behind-last-good episode ends once the clock is no longer behind; the jump is "unconfirmed", so no last good time is saved until internet time agrees. Correct.
- No false clock-ahead: rows written under the old date are in the past; true rows are not after now **[code]**.
- Mail burst: none expected **[code, not run]**. In the minutes before the recheck, `Flush` can send one AAM-CLK-03 "reminder" (its `last_sent_at` is years old), then RESOLVED follows. That is the one duplicate P231 allows. Other open incidents carry true stamps and are not touched.
- Missed nights: the first tick writes a gap row and the latest occurrence; the same path as after server-off nights (P224, P225). One night: no mail. Two or more: one AAM-SYS-03 list. See section 3 for the pass-before-tick case.
- A person who sets the date too far forward while offline creates the PB2 case. Section 4 covers it.

### (3) How long until Windows corrects it

- **Verified in our own research** (`research/VERIFIED.md` row 30, RUNBOOK): a stand-alone server corrects at most 15 hours by itself; a larger error is rejected and logged. A CMOS reset is years. **So Windows Time will not fix it, on any day.** A domain member would be corrected; the client's domain status is in the client survey, not known here.
- A one-time `w32tm /resync` has the same 15-hour limit as far as our research says **[assumption, not tested on the box]**. So "P188 or a one-time resync" does not decide the CMOS case. Only a person, or the program setting the date itself, fixes it; the second is new behaviour and risky.
- **Is the AAM-CLK-03 mail clear enough for IT?** Yes **[code]** `faults/catalog.go`: the subject is "Backups paused: the server clock is wrong"; it is addressed to IT; the steps say to use "Sync now" and, "if Windows does not correct it, set the date and time by hand", and that backups restart by themselves. One wording gap: for a date years out, "Sync now" will not work, so the hand step should come first when the skew is more than 15 hours. Text only. The mail's weakness is not its wording but that it may never be sent (B1).
- So the real question is not resync but **who is told**. See the owner question in section 9.

### (4) Tests that exist and tests to add

- Exist: pure tables (`schedule/clock_test.go`, `clock_episode_test.go`), the watcher tests, `sched/tick_clock_test.go`, `app/audit_clock_test.go`. L20 has one backward event: day 168, −2 d at 12:00 with the service running, fixed at 13:00, internet up. No boot with a bad clock, no offline case, no "years".
- The lab CA is valid from 2020, and the lab mail is checked against it at the program's date. A lab "cmos 2019" therefore reproduces B1 in the simulator.
- Add:
  1. A composed test (real runner, notifier, watcher, fake clock): start with the clock 7 years back after an interrupted run; assert no run starts, the sweep's rows are as described, one AAM-CLK-03 is attempted; then correct the clock and assert the close, at most one extra mail, the catch-up rows and no clock-ahead marks. Run it with and without internet time.
  2. The same with the mail certificate check failing while the date is wrong: this is B1, and whatever the owner decides must make it pass.
  3. L20 events: `server off` in the evening, `clock cmos` while off, `internet_down`, `server on` at 09:00, fix a day later. Also one case with a power cut during the backup before the off period.
  4. The no-last-good case, if that fix is taken.

## 6. `sim-skip-inert-windows`: do not merge now

- It changes `points()` and `DecideLA`, the same code H1 and H3 rewrite.
- Its safety argument ("a window lets the program tick, and that tick starts light jobs") is the very dependence H1 and H3 remove by making light jobs explicit points. The argument and `TestL20Windows` must be redone afterwards.
- `internet_down`, one of its six kinds, has never played correctly (H6).
- It saves 20–40 minutes in a run of many hours.
- Park it. Rebase after H1–H3 and H6, recompute the test, and try it in the days 1–14 rerun of the next attempt, or drop it.

## 7. Rerun: from day 1, on a fresh root

- P204: after a product fix L20 runs from day 1 unless it is recorded why earlier days cannot be affected. Here they can: the kit was `lab-750f94f`, the judge lacked two fixes, and H1–H3 change the timing of every day.
- Do not purge the stage 1 root or its NAS folder (evidence). Use a new lane root and a new folder on the real share; the old NAS folder carries the old lane's marker.
- Build the kit from the head that holds all fixes and record the commit in the manifest.

## 8. Order of work and tests

1. **Harness, in parallel where files differ:**
   - H2 (lab package, offset file, `app.go`) — independent.
   - H1 + H3 + the observed windows (`run_windows.go`, `timelapse`) — one builder, they share code.
   - H6 + the dry-play test; H7 lint; H4 (judge) — independent of the above.
2. **Product, in parallel with step 1** (different packages):
   - PB1 gate (`watchdog`).
   - PB2 read-side tolerance (`schedule` helper, `notify`, `store.HeldExpired`, `sched/destoff`, watchdog `missed_due`), applied only while no clock episode is open, with "first mails only" in `Flush` during an episode, and the no-last-good floor. After PB1, since it uses the same fact.
   - Backward tests of section 5 (4), items 1 and 2. They may fail on B1; that is the proof.
   - B1 fix after the owner's answer.
3. `tools/ci.ps1`; livebox vet and tests; the existing L00, L01, L02 lanes once (they share the harness).
4. Stage 1 rerun, days 1–14, fresh root. Judge with the day expectations untouched; then settle the open `~AAM-SYS-03` row question.
5. Then stage 2. H5 and the inert branch may follow during stage 2 preparation.

Tests that may shift and must be looked at, not silently updated: `timelapse_test.go`, `remote_nas_test.go`, watchdog decide tables, notify flush and reminder tests, `lab_release_test.go`, every L20 day expectation on a clock day.

The real 14-night install: PB1 and PB2 touch the watchdog and notify. They reach it only with the planned mid-trial upgrade (P216). None of the changes alters behaviour under a correct clock; the tests must show that with a plain night before and after.

## 9. Question for the owner

**The dead-battery case can pause backups with no mail (B1), and Windows will not correct that clock by itself.** Which of these do we do for v1?

- **(a) Check the mail server's certificate at the last known good time while a clock episode is open**, so the one AAM-CLK-03 mail can go out. Small (one field in the mail settings, set only during an episode). It works for both episode reasons (behind last good, and certificate date), because the last good time is stored in either case. It cannot work when no last good time is stored, and it can still fail if the certificate was issued after the last good time (a long power-off). Certificate checking stays on; only the date used for it changes.
- **(b) No product change; cover it at install:** new CMOS battery, RUNBOOK step, and tell the client "if the server's date is wrong after a power cut, backups wait until it is set". Zero risk, but it relies on people.
- **(c) Both.** Recommended.

Not recommended for v1: the program setting the Windows date itself. A resync would not fix a clock that far out anyway.

Nothing else needs the owner. The mail behaviour after a pause (section 3) is within P225, P229 and P230.
