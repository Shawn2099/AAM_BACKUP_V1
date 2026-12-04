# Review of `fix-clock-pb` (PB1, PB2, backward clock) before merge

Date: 2026-12-04. Reviewed: `fix-clock-pb` at afc638a, based on 1289d2e, against `origin/aam-rclone-go` at 8d15e2b.
Input: `2026-12-04_stage1_fixplan_review.md` (PB1, PB2, section 5), decisions P160, P164, P166, P188, P219, P223 to P232, and the owner's note of the same day: version 1, do not over-build, prefer accepting a rare case to adding code.
Read only: no code was changed.

Marks: **[run]** = tested here; **[code]** = read in the code, not run.

## 1. Verdict

**Merge after two small changes (C1, C3). One more change (C2) must be in before the L20 rerun.**

- The branch is sound and small. Nothing in it should be removed, and nothing more needs to be built for v1 except C1 and C3.
- **Limit that this branch does not change (P232):** with the date years back, the mail server's certificate fails, so no clock mail can be sent. "Backups never pause silently" is then met only by the dashboard and the Event Log, not by mail.
- C1: the clock mail's own 7-day reminder must still go out during its episode. Without it, a pause of days sends one mail and then nothing, because PB1 also quiets the watchdog's morning check.
- C3: one mail burst is left in the new RESOLVED rule: about 60 RESOLVED mails, one a minute, in the hour before a future `closed_at` is reached. Proven by a test here; the fix is to delete one condition.
- C2: the builder's open point 3 (uptime from the wall clock) is **not a fault in the release program**. It is a fault in the lab build and in fake-clock tests. It must be fixed before L20 plays its backward-clock day, or that day shows a silent pause the real program does not have.
- Open point 2 (`baseline_since`): accept for v1 and write it down as a known limit.

## 2. What was run

A trial merge of `fix-clock-pb` into `origin/aam-rclone-go` in a scratch worktree (since removed): **[run]**

- No text conflicts.
- `go build ./...`, `go vet ./...`, `go vet -tags livebox ./internal/livebox/ ./internal/app/`: clean.
- `go test ./...`: all pass, including `internal/paths` (the layer rule) and `internal/app` (the composed tests).
- `go test -tags livebox ./internal/livebox/`: pass.
- `go vet` and `go test` with `-tags sim` on `./internal/sim/...` and `./cmd/aamsim/`: pass.

A probe test on a scratch copy of the branch (since removed), for C3: **[run]**

- As `TestPB2ResolvedAfterForwardJumpSentOnce`, then the clock is moved to 2 hours before `closed_at` and flushed each minute for 4 hours: **63 mails, not 2.**
- With the C3 change: 2 mails, and the `notify`, `app` and `watchdog` tests all pass.

Note on the brief: audit-stop (dbad99f) and the clock-ahead net (c774ad9) are already in the base 1289d2e, not new on the target branch.

## 3. (a) Is each change the root-cause fix, correct and minimal?

| Piece | Does v1 need it? | Finding |
|---|---|---|
| PB1: `MorningGated` in the watchdog | Yes (P231 names it) | Correct. Gated only when the state was read, an episode is open and the service is healthy. An unreadable state never gates. It depends on C1: with the morning check quiet, the clock mail is the only voice. |
| `schedule.ClockState`, `ParseClockState`, `store.ClockState` | Yes | One shape for the three readers. `clockwatch` keeps its own load, which resets a corrupt value; the readers treat a corrupt value as "not known". Both are right. |
| `ToleratesFutureStamps`, `IgnoreFutureStamp` | Yes | Pure and table-tested. Tolerance is off while an episode is open and while the clock is behind the saved last good time. |
| Flush: first-mail resend | Yes | Without it a real alert is not mailed for as long as the jump. One condition. |
| Flush: reminder and `reminderCoolingDown` | Yes | Without it the reminder of a critical alert waits for the length of the jump. The second condition in `reminderCoolingDown` is needed: without it a failed reminder would be tried every minute. |
| `held_until`: `store.HeldAfter`, `HeldFutureLimit` | Yes | The scheduler's clock-ahead net ends the follow-up row without telling notify **[code]** `sched.endClockAhead`, so nothing else releases this hold. Without the piece a real failure mail waits for the length of the jump. |
| `flushResolved`: future `closed_at` | Yes, **with C3** | At the base the RESOLVED mail waits until the future date (a failed attempt dated then keeps cooling). The branch sends it at once and then treats "the newest attempt is a sent RESOLVED" as done, but only while `closed_at` is more than 1 hour ahead. In the last hour before `closed_at` that rule is off, the query `ClosedWithoutResolved` still cannot see the sent mail (it is dated before `closed_at`), and the mail is sent on every flush until `closed_at` is reached **[run]**. `TestPB2ResolvedAfterForwardJumpSentOnce` stops after 3 hours and does not reach it. |
| Flush: no RESOLVED retries during an episode | Yes | Closes the other loop of the fix plan (true `closed_at`, clock back, a failing RESOLVED mail tried every minute for the whole pause). |
| Flush: no reminders during an episode | **Too broad: see C1** | It also stops the clock mail's own reminder. |
| Dest-off report (`sched/destoff.go`) | Small; keep | One condition. It is reached only after the clock check passed, so the fixed `true` is right. |
| Watchdog `DropFutureMissed` | Yes | Without it AAM-SYS-03 never resolves and later real missed nights are suppressed. |
| No-last-good floor (`clockwatch.floor`) | Yes | It closes a truly silent pause: no stored last good time, no internet, clock back. See section 4 for its one side effect. |
| CLK-03 wording | Yes | Text only. |
| Tests | Yes | They cover each site, the loops, and the composed boot. |

Paths looked at for a mail that loops, is lost, or a hold released early:

- **Hold released early: none under a right clock** **[code]**. The longest true hold is 2 h 30 min from now (`HeldUntil`: retry `not_before` at most now + 30 min, plus 2 h). The limit is now + 3 h 30 min. Tested (`TestPB2FreshHoldNotReleasedEarly`).
- **Loop: one, in `flushResolved` (C3).** None in the reminder path: during an episode tolerance is off, so a reminder is tried only when `now` is at or after `last_sent_at` + 7 days. Its failed attempt is then dated after `last_sent_at` and cools for 30 minutes. This holds for C1 as well.
- **Lost mail, accepted:** the RESOLVED mail of another alert whose first attempt failed, if a clock episode then lasts longer than 7 days (the retry window counts from `closed_at`). A RESOLVED mail only; accept.
- **First mails during a backward episode:** an alert opened before the episode and not yet mailed is not retried until the clock is right (its last attempt looks future). Delayed, not lost. Accept.

Small gaps, all accepted for v1 (duplicate or late mail only, P230):

1. No last good time stored and the clock back at boot: for the few minutes before the first clock check, tolerance is on. Effect: at most a few extra attempts, or one early reminder for each open critical alert. `ToleratesFutureStamps` could return false for a zero last good time, but this is not needed.
2. The server was off for days and comes up with a clock that is behind true time but ahead of the saved last good time. No rule sees this until a run starts with internet. Tolerance is on, so a true stamp written by the watchdog while the service was off can look future. Not the dead-battery pattern (that is years back, always behind last good).
3. The floor uses `MaxStartedAt`, which includes rows the clock-ahead net has marked. With no last good time, no internet and a run start dated in the future, the program pauses with AAM-CLK-03 until internet time is reachable or true time reaches that stamp. This is mailed, not silent, and needs two rare faults together.

## 4. (b) Hidden breakage

- **FY activation, rollover, `final_deadline`:** the diff does not touch `runner`, `fy`, `guard`, `audit` or `maint` product code. One behaviour change reaches them: with no last good time stored, a clock behind the newest run start now pauses with AAM-CLK-03. Before, it ran the backup and only refused the year step. That is the safer direction and is the changed expectation in `maint/yearfolders_fyrules_test.go`. The change is right.
- **Retries and the startup sweep:** not touched. The sweep under a past clock is pinned by `TestStartupSweepUnderPastClockIsCosmetic`.
- **P224, P225 off-nights:** the composed test ends with one AAM-SYS-03 list after three paused nights. While gated the watchdog writes neither `LastMorningCheck` nor `MissedDue`, so the first pass after the episode runs the normal check.
- **Clock-ahead net (c774ad9) and audit-stop (dbad99f):** both are in the base 1289d2e, so the branch was built and tested on top of them. No clock-ahead marks appear after a backward episode (asserted).
- **Merges since the base:** the target branch changed only `app.go`, `lifecycle.go`, `maint_wiring.go`, `service.go`, `lab` and one rclone test in product folders. The branch touches none of these. No semantic conflict; see section 2.
- **Upgrade of the 14-night install:** safe **[code]**. `ClockState` is an alias of the old stored shape with the same JSON names. A missing or empty setting is the zero state: no gate, tolerance on, as with a right clock. A corrupt value: the watcher resets it as before; notify and the watchdog behave as before the fix until the next save.
- **Lab harness (H1, `sim/labdb`):** `notify.NextRepeatAt`, `MailResendAfter` and the store queries keep their signatures, and the harness packages pass on the merged tree **[run]**. Two meanings moved; neither can hang a lane **[code]**:
  - During an episode `labdb` still lists a due RESOLVED retry (and, without C1, due reminders) that the program will not send. Each such item holds real speed for `runnableMax` (10 minutes) once, then is logged and dropped.
  - `labdb` does not know the future-stamp tolerance, so after a forward jump it expects a mail later than the program sends it. The lane then does not wait for that mail at real speed. Mirror both rules in `labdb` when L20 gets its forward-jump day; not needed for this merge.

## 5. (c) The three open points

### Point 1: the clock mail's reminder during its episode. Decision: send it (C1)

- The fix plan justified PB1 with it: "the owner is told by AAM-CLK-03, which is critical, so it repeats every 7 days". The branch removes that reminder and also gates the morning check. An episode can stay open for a long time (clock days back; or opened by internet time and then the internet drops). The result is one mail, then silence.
- It is safe **[code]**: the clock alert's stamps are written by the episode's own clock, so the 7 days and the 30-minute cooling are measured on one clock. If the clock steps further back, the reminder is simply not due.
- Other alerts keep waiting during an episode, as built. That avoids two duplicate reminders for each open critical alert in a forward episode.
- Limit, already accepted (P232): with the date years back the mail server's certificate fails, so no clock mail can be sent at all, first or reminder. With a dead battery and a daily shutdown the clock also restarts from the same date at each boot and never reaches 7 days. The dashboard and the Event Log are the only signs in that case. This branch does not change that.

### Point 3: uptime from the wall clock. Decision: not a release fault; fix for the lab (C2)

- Release build **[code, and the Go `time` package rule]**: `nowFn` is `time.Now` and `a.startTime` is its direct result, so both values carry Go's monotonic reading. `Time.Sub` then uses only the monotonic readings. A change of the Windows date does not move `Uptime`. The startup grace is 3 minutes of running time, and a real reboot starts a new process at zero. **The silent pause described by the builder cannot happen in the release program.** Do not record it as a product defect.
- Lab build: `lab.Settings.Now` returns `rt.Add(prog)`. `Add` shifts the monotonic reading too, so `Uptime` moves with the program offset. A scenario "clock back" event makes it negative, and every tick returns at `startup_grace` before the clock check. Fake-clock tests behave the same way. L20's backward day (day 168, back 2 days while the service runs) would therefore show no episode and no mail.
- Fix: when the running-time seam is set (`seams.mono`, lab only), compute `Uptime` from it. Otherwise leave the expression as it is. Do not switch to `mono` without that condition: with no seam `mono` is real process time, and every fake-clock test that advances 4 minutes to pass the grace would stay in the grace.
- Safe in both builds: in release the seam is nil and nothing changes. In the lab `MonoFunc` follows the true lab offset (H2), so a time-lapse skip still passes the grace, as now, and the harness's own "startup grace to service start + 3 min" window stays true. A scenario clock event no longer moves it.
- `seams.mono` exists only on the target branch (H2), so apply C2 after merging, or on the branch after merging `origin/aam-rclone-go` into it.

### Point 2: `baseline_since` dated in the future. Decision: accept for v1

- The stamp is written at install and when an empty destination is adopted, never on an ordinary night **[code]** `setup/install.go`, `runner/measure.go`. A future stamp needs one of those to happen under a forward-jumped clock that nothing caught, which means no internet; so in practice the NAS only.
- Effect **[code]**: unfinished nights are reported as "first upload" (PARTIAL, quiet), and the weekly check ends incomplete with AAM-AUD-02 until true time reaches the stamp. Copying, deletion guards and FY steps are not affected. It is visible, not silent.
- Any fix touches `runner.FirstUploadState` and the audit, which the owner wants left alone. Write it into the known limits. If it ever happens, the remedy is to correct the stored date by hand.

## 6. (d) Exact change list for the builder

**C1 (before merge).** `v2/internal/notify/notify.go`, in `Flush`:

- Change `if inc.LastSentAt != nil && !episodeOpen {` to `if inc.LastSentAt != nil && (!episodeOpen || inc.Class == "clock") {`.
- Correct the comment above `Flush`: during an episode, first mails and the clock alert's own reminder are sent; other reminders and RESOLVED retries wait.
- Add one test in `notify/clock_pb2_test.go`: an open episode with the clock back, AAM-CLK-03 mailed once; advance 7 days: exactly one reminder. Then with failing sends: no more than one attempt per 30 minutes. An open critical alert of another class gets no reminder in the same period.
- Keep `TestPB2BackwardClockNoReminderLoop` unchanged; it must still pass.

**C3 (before merge).** `v2/internal/notify/notify.go`, in `flushResolved`, inside `cooling`:

- Change `if closedFuture && last.Kind == "RESOLVED" && last.Outcome == string(mail.SENT) {` to `if last.Kind == "RESOLVED" && last.Outcome == string(mail.SENT) {`. A sent RESOLVED mail as the newest attempt means there is nothing left to send, whatever `closed_at` says.
- Safe for an alert that opens and closes again **[code]**: `PutIncident` rewrites every column on reopening, and a closed alert is listed only when it was mailed after that, so its newest attempt is then never the old RESOLVED mail.
- Extend `TestPB2ResolvedAfterForwardJumpSentOnce`: after the 3 hours, set the clock to 2 hours before `closed_at` (and the clock state's last good time just before that), flush each minute for 4 hours, and expect still 2 mails.

**C2 (before the L20 rerun; after `origin/aam-rclone-go` is merged in).** `v2/internal/app/app.go`:

- After `mono` is chosen, keep the seam's start value when the seam is set, and build `Uptime` from it:
  - seam set: `Uptime: func() time.Duration { return mono() - monoAtCompose }`;
  - seam nil: the present `nowFn().Sub(a.startTime)`.
- Add a comment that in release the present expression already uses Go's monotonic reading.
- Add one composed test in `app/clock_backward_test.go`, with a running-time seam that the test advances together with the fake clock: the service has run for more than the grace, the clock steps back 2 days, the next tick returns `clock_paused` (not `startup_grace`), and one AAM-CLK-03 is raised.

**Documents (coordinator, same merge).** Known limits to record in `docs/STATUS.md` or `docs/DECISIONS.md`:

- `baseline_since` dated in the future (section 5, point 2).
- The three small gaps of section 3.
- The RESOLVED mail of another alert can be lost if a clock episode lasts more than 7 days.
- Point 3 is a lab and test-rig matter, not a product fault.

**Not to do for v1:** no change to `ToleratesFutureStamps` for a zero last good time, no filter of clock-ahead rows in `MaxStartedAt`, no `baseline_since` fix, no `labdb` mirror rule now.

After C1 and C3: run `tools/ci.ps1`, then the `sim` and `livebox` tagged tests as in section 2.
