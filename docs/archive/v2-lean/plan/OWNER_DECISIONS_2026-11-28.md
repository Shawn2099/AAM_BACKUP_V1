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
| 12 | v1 on the test server | v1 is removed from the Windows Server 2016 test server. v2 is a fresh install there. No migration and no backward compatibility with v1 anywhere. | PRD s4.1, s13; backlog B-2 |
| 13 | VM and test machine | The VM, the trial box and the test server are one machine. See "Test machine" below. | 07 s2; PRD s13 |

## Test machine (decision 13)

- Name: the Windows Server 2016 test server, reached by SSH (`ssh innoviztawinserver2016`, host INNOVIZTA-SERVE). The VM and the trial box named in older text are this same machine. v1 is not on it (decision 12).
- Service account for product tests: `.\AamBackupSvc`.
- Paths: the harness area `C:\aam-v2-trial\` and the synthetic data `E:\aam-v2-test\` (07 s2.1); product paths as the specs define them (`C:\Program Files\AAM`, `C:\ProgramData\AAM`, 03 s10.1).
- Reboots are allowed on the test server. The clock may be changed for a named test (T-CLK) and must be restored afterwards. The NAS is never powered off by a test without the owner present.

## Clock plausibility check (decision 2)
Used only when no internet time source answered (`Kind == UNVERIFIED`):
1. `now` is not behind the newest `runs.started_at` by more than `ClockBehindSlack` (existing rule), and not forward-suspect (existing `ClockForwardOfflineLimit` rule).
2. FY consistency: `fy.Of(now)` equals `fy.Of(newest started_at)` or is its immediate next FY, and the number of days between the newest `started_at` and `now` is at most `ClockForwardOfflineLimit`. A clock that jumped across April 1 without matching run history fails.
3. If all pass: `Result.Plausible = true`, `AllowsDeadlineAction()` is true. Otherwise false (fail closed). The result is logged as `AAM-CLK-02` with `plausible` in `detail.clock`.
Experiment (with T-ER01): on the test server set the clock forward and back around April 1 and 30 April and confirm hold/retire only happen on plausible clocks.

## Test tasks (after development, before production)
- T-ER01: experiments for the `--max-delete` formula (decision 1).
- T-CLK: clock plausibility experiments (decision 2). The test server clock may be changed for this run and must be restored afterwards (decision 13). Known gap, to run and record: a forward clock jump across April 1 that stays within `ClockForwardOfflineLimit` (8 days) of the last run's `started_at` passes the plausibility check by design (the next FY is allowed). The experiment must record what the system does (folders created, deadline action); the owner decides after the experiment whether to tighten the check.
- T-SPK11: ACL-denied file read as `.\AamBackupSvc` (decision 7).

## Backlog
- B-1: dedicated bulk-upload section (seeding progress, daytime limits, overdue suppression) - decision 4.
- B-2: strip v1 migration/coexistence wording (decision 11).

## Open, to answer

Owner answers needed; the specs stay as written until answered.

Answered 2026-11-28 and removed from this list: item 1 (the test server is the VM; its clock may change for T-CLK, decision 13) and item 3 (v1 is removed from the test server, decision 12).

2. Python for harness scripts on the box (Q-4). Recommended: rewrite them in PowerShell.
4. Watchdog rule 3 skips first-upload targets while seeding (GAP-4, decision 4). Confirm it stays until backlog B-1.
5. SPK gate G-2 covers SPK-01..32. Recommended: yes.
6. Second time source `www.googleapis.com` (27 s6.1, `ClockCheckURLFallback` in 03 s9). Confirm.
