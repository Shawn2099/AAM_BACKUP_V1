# OWNER_DECISIONS_2026-11-28 - answers to the open owner items

Binding. Where a spec or the PRD says OWNER-CONFIRM for one of these items, this file is the answer.

| # | Item | Decision | Follow-up / where applied |
|---|---|---|---|
| 1 | ER-01 `--max-delete` formula | Go as planned (the stricter formula in 03 s18.6 stands). **Run experiments on it after development, on the test server, and finalize before production** (real renames above the allowance on cloud and NAS, moves vs deletes counts, decision cap behaviour). | PRD s13; test task T-ER01 below |
| 2 | EC-CLK-1 unverified clock | Get a correct clock first. Order: (a) Google `Date` header; (b) further HTTPS `Date` sources (added in spec 27: at least one more, config-free constants); (c) if none reachable, use the Windows clock but accept it for the previous-FY deadline action only when it passes a **plausibility check against the FY calculation** (below). A clock that fails the check = fail closed (no deadline action, as before). | spec 27 s6.1 step 6, `AllowsDeadlineAction`; PRD s13 |
| 3 | GAP-2 daytime bandwidth limit | Not built now. Just pass the rclone flag from config (`cloud.bwlimit`, `cloud.seed_bwlimit`, already in 03 s8.1) and expose it in config. No timetable UI. | no change |
| 4 | GAP-4 suppress overdue while seeding | Later: a dedicated **bulk upload section** (first upload / seeding management) will be designed after the core is built. Until then the watchdog rule 3 behaviour stays. | backlog B-1 below |
| 5 | objectAdmin role risk | Documented as an accepted risk; move on. | PRD s4.2 / s13 |
| 6 | VM and NAS test rig | The Windows Server 2016 test server reachable by SSH (`ssh innoviztawinserver2016`) is the test machine for M1+ and SPK spikes. Service account tests run there as `.\AamBackupSvc`. | PRD s13; M1 plan |
| 7 | SPK-11 SeBackupPrivilege / ACL-denied files | Tested during development on the test server (as `.\AamBackupSvc`), result recorded in `M3`/`GO_SPIKE_RESULTS`. If it fails, ACL-denied files become an accepted limitation. | M3 gate |
| 8 | OQ-1 retire previous FY on LOCKED_FILES | Yes (as OD1; locked paths listed in the weekly report). | no change |
| 9 | OQ-2 in-app point-in-time cloud restore | No. Cloud Console runbook only. | no change |
| 10 | Q-1 soak source | Builder's choice: synthetic D8 data set. | no change |
| 11 | Q-2 v1/v2 coexistence | **Fresh install always. No migration from v1, no backward compatibility, no v1 watchdog interplay.** Remove any v1 import, v1-watchdog deferral or coexistence wording from the specs when touched. | PRD non-goals; backlog B-2 |

## Clock plausibility check (decision 2)
Used only when no internet time source answered (`Kind == UNVERIFIED`):
1. `now` is not behind the newest `runs.started_at` by more than `ClockBehindSlack` (existing rule), and not forward-suspect (existing `ClockForwardOfflineLimit` rule).
2. FY consistency: `fy.Of(now)` equals `fy.Of(newest started_at)` or is its immediate next FY, and the number of days between the newest `started_at` and `now` is at most `ClockForwardOfflineLimit`. A clock that jumped across April 1 without matching run history fails.
3. If all pass: `Result.Plausible = true`, `AllowsDeadlineAction()` is true. Otherwise false (fail closed). The result is logged as `AAM-CLK-02` with `plausible` in `detail.clock`.
Experiment (with T-ER01): on the test server set the clock forward and back around April 1 and 30 April and confirm hold/retire only happen on plausible clocks.

## Test tasks (after development, before production)
- T-ER01: experiments for the `--max-delete` formula (decision 1).
- T-CLK: clock plausibility experiments (decision 2).
- T-SPK11: ACL-denied file read as `.\AamBackupSvc` (decision 7).

## Backlog
- B-1: dedicated bulk-upload section (seeding progress, daytime limits, overdue suppression) - decision 4.
- B-2: strip v1 migration/coexistence wording (decision 11).
