# L53W1 (LW1, whole-folder lane) day 2 DIFF: root cause

Date 2026-12-04. Read-only investigation. Evidence copied from the trial box to
`C:\Users\malliath\AppData\Local\Temp\claude\s\812965006230\scratchpad\l53w1` (from `C:\aam_sim\L53W1`).

## Verdict

Judge expectation/logic artefact. Not a product bug, and not a blocked deletion. Does not block the Monday pilot
(the client starts in FY mode, and whole mode is not offered anyway until findings are closed; this finding is the
judge's, not whole mode's).

## What the status file said

`day 2 2026-12-12: DAY DIFF; nas=fail: gap: the weekly check night did not end in a full match with the destination
up (1 runs since the last full match: night 1), cloud=pass; mails AAM-DEL-01 AAM-DEL-01 (match)`.
Mail verdict and per-target status verdicts were both `match` (`results/day-02.json`). The only difference is the
gap judge.

## Evidence the product behaved correctly

- Not a deletion block: night 2 NAS flow trace (`results/night-02.md`) ends `S7f ... {"deletions":29,"over_limit":true,
  "row":"P-success","status":"SUCCESS"}` and the mail was AAM-DEL-01 (a notice after the fact, mass delete applied
  and kept in `_versions`; `judge-day02-nas.json` has 35 version files). Cloud did the same and passed.
- Sequence on the NAS: 21:31:07 S7a start, 21:31:08 scenario power cut; 21:32:11 startup sweep abandons the cut
  run; 22:02 rerun: S7a partial cleanup, S7d copied 9, S7e `full_check`, `repair` (3 paths), `second_check`, then
  S7f SUCCESS. So the weekly NAS check did run and healed the destination after the rerun, which is what P224
  expects. `judge-day02-nas.json` `dest_files` 84 = cloud's 84.
- The night's NAS run rows are two: `- ABANDONED - crash` and `- SUCCESS - -` (`day-02.json` targets[0].statuses).

## Mechanism (harness)

1. `v2/cmd/aamsim/run_windows.go:1178` builds `t.Statuses` with `labdb.NightStatuses` (lateness.go:187): every
   backup row due that night, here ABANDONED then SUCCESS.
2. `v2/internal/sim/judge/failed.go:27` `ClassifyRun` returns RunBad if ANY status is not ok/SUCCESS. The
   ABANDONED row alone makes the whole night RunBad even though the final row is SUCCESS with a check.
3. `v2/cmd/aamsim/judge_night_windows.go:80` `failed := ClassifyRun(...) != RunGood` is true, so the night is judged
   with `JudgeFailedRun` (main_copy and deletions `not_evaluated`, "run did not end well"), never against the
   source.
4. `judge_night_windows.go:122` passes `FullMatch: !failed && res.Pass` = false to `Gap.Observe`. Night 2 is a
   check night (`check_days = sat, sun`, 2026-12-12 is a Saturday) and the destination was up, so
   `gap.go:73` (`case in.CheckNight`) returns the exact message seen. Counter file confirms: night 1 matched
   (LastMatch 1), night 2 became 1.

Why cloud passed: no cut, one SUCCESS row, full judgment, FullMatch true.

## Why L01/L20/L00e never showed it

The gap judge's check-night rule needs a not-fully-matched night to land on a check night. Every power cut in
L00e/L20/L20b/L20c falls on a non-check day: L20 day 6 Wed, 68 Tue, 130 Mon, 307 Wed, 463 Fri, 687 Fri
(check days Sat/Sun); L00e starts 2026-12-30 (Wed), cut on day 2 (Thu), check Sun. LW1 is the first scenario to
cut on a check night (day 2 Saturday), which is the combination the rule was written to police
(`gap_test.go` "the check night must heal a destination that is up"). In year mode the same input would give the
same DIFF; it is not a whole-mode behaviour. The ABANDONED-plus-good-rerun shape itself is exercised in L20b day 7
and judged "pass (run did not end well ...)" only because that night is not a check night.

## Is the judge expectation wrong?

Yes, in two senses. (a) A night whose last run row is SUCCESS after an ABANDONED row, with the check done, is a
healed night; the judge counts it as "no full match". (b) Side effect: night 2 NAS is never compared with the
source, so deletions and main_copy are unverified for the mass-delete night in this lane; the pass is only
"nothing lost".

## Proposed fix (not applied)

In `v2/internal/sim/judge/failed.go` add a classifier for the final state per occurrence, for example
`ClassifyNight(statuses)` that ignores earlier ABANDONED rows when a later row for the same pass is SUCCESS
(statuses are in id order; rows have FY text to key on; in whole mode FY is empty so key on position: ABANDONED
followed by a SUCCESS). In `judge_night_windows.go:80` use it so that `failed` is false for ABANDONED then SUCCESS;
the full `judge.Judge` then runs (main copy, deletions against source, floor F7) and `Gap.Observe` gets
FullMatch true. Keep `ExpectationNamesOutcome` fed with the full status list, so the day's expectation must
still name ABANDONED (LW1 day 3 already does: `nas = 'ABANDONED'`). Add a table case to `failed_test.go` and a
`gap`-level case: ABANDONED then SUCCESS on a check night is a pass.

Fallback if the judge is not to change before the pilot: move the LW1 power cut to a non-check day (lab day 1
or 4 shifted by start date, for example start on a Monday so day 2 is Tuesday) and give check days to a later
day. That avoids the DIFF but leaves the weakness in (a) and (b).

Before relying on the full judgment after the fix, rerun the lane (or `aamsim` judge on the saved evidence) and
confirm Judge passes deletions in whole mode for night 2; I did not run it.
