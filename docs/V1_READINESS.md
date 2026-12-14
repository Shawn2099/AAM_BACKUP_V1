# AAM Backup v1: readiness audit (2026-12-04)

Goal (owner): version 1 can be delivered reliably to any client on Windows Server 2016.

Audited: branch `aam-rclone-go` at `826fbac`. Sources: `DECISIONS.md` (P1 to P202; P203 and P204 were added the same day and are in section 6a), `PRD.md`, `ACCEPTANCE.md`, `ARCHITECTURE.md`, `STATUS.md`, `PROGRESS.md`, `RUNBOOK.md`, `HARNESS.md`, `SIMULATION.md`, `docs/experiments/`, `git log`, and the code in `v2/internal`.

## Update, 2026-12-04 (end of day)

The audit below was made at `826fbac`, before the first install. Since then (current state: `STATUS.md`, top section):

| Then | Now | Evidence |
|---|---|---|
| The installer was never run | The **silent install** ran on the trial box (Server 2016), exit 0. The wizard, upgrade, rollback and uninstall are still not run. The box was not a clean machine: the old service registration was still there and was rewritten | `experiments/2026-12-04_trial_14night_deploy.md` |
| The real bucket was never used by the product | Install probe, first backup (278 objects) and `rclone check` with 0 differences against the real bucket, prefix `v2trial/`. Deletions, renames, the full check and repair on the bucket: not yet | same |
| The dashboard was never opened on the box | Reachable from the development PC over HTTPS; admin login and the pages open. The actions (settings save, Run now, decisions, report download) are not checked | same |
| The watchdog never ran on the box | The release build's task ran with result 0. Its behaviour (restart, kill, mail; proof 15) is not shown | same |
| No real mail by the product | Gmail app password set; two test mails sent (reported by the main session after the deploy doc). No alert, resolved or report mail yet | `STATUS.md` |
| `aam doctor` never run on the box | Run as SYSTEM: 28 pass, 3 warn, 1 fail at install; 31 pass, 0 fail after the mail password was set (reported) | deploy doc; `STATUS.md` |
| G4 not started | The 14 real nights started; the first scheduled night is 2026-12-04 23:00 | deploy doc |
| L00e "claimed" | L00e passed its three days and is written up; merged (`1f3b241`). `deny_file` not exercised (P70 still not shown) | `experiments/2026-12-04_l00c_trialbox.md` |
| The old install blocks the installer (section 7, item 18) | The old install was moved aside (`*_pre_v1_20261204` folders); P211 (in fix) removes stale AAM Backup services at install | `STATUS.md` |
| Gaps 4, 19, 20, 23, 29 awaited rulings | P206 (no versioning gate), P207, P213 (default year mode, in fix), P215 (budget from the actual start, in fix), P208 | `DECISIONS.md` |
| Findings list (section 3, gap 21) | Four code reviews added 56 findings (8 HIGH). All findings, old and new, are tracked in `reviews/FINDINGS_TRACKER.md` | tracker |
| `govulncheck` never ran | G7 partly done: `govulncheck` 0 called vulnerabilities, release binary clean, licences listed, untagged vet and tests pass | tracker section 4 |

**Update: release gates G7 and G8 are met; G1 to G6 are open. No `ACCEPTANCE.md` row is `shown`.** Pilot install Mon 2026-12-07: see `PILOT_PLAN.md` and DECISIONS P249-P250. The ordered remaining work is `PLAN.md` section 0. Rows below carry an "Update" note only where today's evidence changes them.

## 0. Summary

| Question | Answer |
|---|---|
| Is v1 releasable today? | **No.** Release gates G7 and G8 are met; G1 to G6 are open. Pilot install Mon 2026-12-07: see `PILOT_PLAN.md` and DECISIONS P249-P250. |
| What is strong | The nightly core in year mode. It ran as the real composed service on Server 2016, with real rclone, real snapshots and a real SMB share, in two short cuts: L00c for 1 lab day (stand-in NAS) and L00d for 3 lab days (real share). |
| What is weakest | Everything a new client meets first: the installer, upgrade and uninstall were never run on a machine. The real bucket was never used by the product. The dashboard was never opened on the box. The watchdog never ran on the box. **Update 2026-12-04, end of day:** the silent install has now run and the real bucket, the dashboard and the watchdog task have been used once (see the update table above). The wizard, upgrade and uninstall, and the watchdog's behaviour, are still not run. |
| Largest size ever run | The write-ups record 21 to 67 judged files per destination. The plan allows up to about 2 GB (P200). The first client has about 434,000 files on 2 cores (P167). **Update 2026-12-04, end of day:** 278 files, about 350 MB, per destination in the 14-night install. |
| Accepted rows in `ACCEPTANCE.md` | 0 `shown`. See the rule below. |

## 1. How evidence is labelled

`ACCEPTANCE.md` says a row is `shown` only when it passed at every listed level and the main session reran it. No row meets that yet. This audit uses these labels:

| Label | Meaning |
|---|---|
| built | Code is on `aam-rclone-go` and a named test passes. Fakes may be used. |
| seen | Observed once on the trial box in a short cut (L00c, 1 lab day; L00d, 3 lab days). Not an accepted `shown`: the cuts are not 14 days, and each had judge failures on some day. |
| claimed | Reported for L00e (running now). No write-up exists yet. Not counted. |
| gap | Not built, or built and never run where it matters. |

Evidence names used below:

| Name | What |
|---|---|
| EXP-VSS | `experiments/2026-12-03_pipeline_real_vss_trialbox.md`: run pipeline with real snapshots on the trial box, local destinations (commit `ce4e501`). |
| EXP-L00c | `experiments/2026-12-04_l00c_trialbox.md`: L00c day 1, stand-in NAS, and the NAS connect probe. |
| EXP-L00d | The L00d write-up, 3 lab days on the real NAS share. **It is only on branch `l00e-rerun` (`02880c5`), not merged.** |
| EXP-PART | `experiments/2026-12-04_partial_leftovers.md` (P202). |
| EXP-GCS | `experiments/2026-12-03_track_renames_gcs.md` and `2026-12-04_gcs_rename_log_real.md`: plain rclone against the real bucket, not the product. |
| EXP-LOCK | `experiments/2026-12-03_locks_vss.md`, `2026-12-03_rclone_flags_trialbox.md`. |

Suite run for this audit (2026-12-04, development PC, `v2/`): see section 4, gate G7.

## 2. Requirement rows (ACCEPTANCE section 3)

### Core

| ID | Built | Seen on the trial box | Gap |
|---|---|---|---|
| CORE-1 | Yes. `source.path` is a setting; the dashboard save swaps the live config (`web/h_settings.go` `SetConfig`). | Source was a sub-folder on `E:` (EXP-L00c, EXP-L00d). | Switching the source on a running install was never run. L15 is not written. |
| CORE-2 | Yes. Drive root is read through a DOS device name (`876190a`, `winsys/snapshot_alias*.go`). | EXP-VSS cases 1, 2, 7, 8. Whole-drive pipeline case 6c was never re-run. | Whole mode never ran as the installed service. Later (P161). |
| CORE-3 | Yes (`fy.PlanPass`, `core/runner/p182_names_test.go`). | Only year folders were copied (EXP-L00c, EXP-L00d). | 14 days not run. |
| CORE-4 | Yes (marker write, adopt: `core/runner/decision_test.go`, `cli/cmd_decide_test.go`). | First run wrote the marker on both destinations (EXP-L00d day 1). | `adopt_target` after a hand upload never ran on the box. |
| CORE-5 | Yes. | Judge pass both destinations day 1; cloud pass day 3 (EXP-L00d). NAS failed days 2 and 3: P202 (fixed since) and a full NAS disk (environment). | No clean 3-day run yet after the P202 fix. |
| CORE-6 | NAS: yes (`nas/versions_test.go`, `core/runner/realrclone_windows_test.go`). | claimed (L00e: deleted files in `_versions` on real SMB). | 90-day purge never run on the box. Cloud: bucket versions never checked (proof 7). |
| CORE-7 | Yes (`core/fy/retired_fyrules_test.go`, `71ca708`). | No. | L07 and L20 are not shown yet (L20 is written and being run: `PROGRESS.md`). |
| CORE-8 | Yes (`core/sched/tick_p193_test.go`, `core/runner/budget_test.go`). | NAS refused (AAM-DST-11), cloud still good the same night (EXP-L00d day 3). | The budget counts from the scheduled time, not the actual start (section 7, item 9). No run ever hit its budget on the box. |
| CORE-9 | Yes (`core/sched/tick_test.go`). | Kill mid run: abandoned run swept at restart, rerun the same night (EXP-L00d day 2). | Catch-up after days off (L02) has a scenario file but never ran. |
| CORE-10 | Yes. R4: `core/verify/audit_test.go` `TestR4_AuditNothingCompared`, `bf2e652`. | Statuses matched the judge where the judge passed. | "Honest status" over 14 days not run. |
| CORE-11 | Yes (`8440189`, `7defc34` live retry, `core/runner/pipeline_snaplost_test.go`). | Snapshot made, read and deleted (EXP-L00c, EXP-L00d); file held open copied from the snapshot (EXP-VSS case 2); leftover snapshot removed at restart (EXP-L00d, EXP-VSS case 8). | Live retry after a lost snapshot (P175) never ran on the box. Locked or denied file skipped and named: claimed (L00e). |
| CORE-12 | Yes (`core/fy` tests, `core/runner/baseline_start_test.go`). | No. | L06 is not written. |

### Financial years

| ID | Built | Seen on the trial box | Gap |
|---|---|---|---|
| FY-1 | Yes (`aa55409`, `core/fy/calendar_test.go`, `date_boundary_test.go`). | One year on 31 December, two from 1 January (EXP-L00d). | — |
| FY-2 | Yes (`aa55409`, `core/fy/names_style_test.go`). | `FY27-28` created on 1 January in the current style (EXP-L00d day 3). | A spaced style (`FY 26-27`) and a folder made early by staff: unit tests only. |
| FY-3 | Yes (`3390820`, `core/fy/resolve_test.go`, `core/runner/p182_names_test.go`). | No. | L09 is not written. |
| FY-4 | Yes (P192, `3390820`, `e3fc3d4`). | No. | L09 is not written. |
| FY-5, FY-6, FY-7 | Yes (`4bb0682`, `core/fy/final_test.go`, `core/runner/final_fullcheck_test.go`, `yearrules_fyrules_test.go` `TestYearRules_R5_NonSuccessNeverRetires`). | No. | April never ran on the box. P189: prove before 1 April 2027. |
| FY-8, FY-12 | Yes (`a15da79`, `3ca1c1b`, `core/fy/final_deadline_test.go`, `finalcheck_test.go`, `cli/decide_fy_test.go`). | No. | Same as above. |
| FY-9 | Yes (`core/fy` rule tests). | No. | — |
| FY-10 | Yes (`core/sched/tick_fy_test.go`). | No. | Server off over 1 January never run. |
| FY-11 | Yes (`4832856`, `core/runner/multipass_test.go`, `pipeline_phasec_test.go`). | Two passes per destination on the night of 1 January (EXP-L00d day 3). | Time sharing under a tight budget never run. |

### Time

| ID | Built | Seen on the trial box | Gap |
|---|---|---|---|
| TIME-1 | Yes (P188, `c9b15bf`, `core/clockwatch/watch_test.go`, `app/clock_wiring_test.go`). | Jump detected within about a minute (EXP-L00d day 3). | — |
| TIME-2 | Yes (one read-only rule, P188). | Clock +30 days: one CRITICAL AAM-CLK-03, one RESOLVED, no resync (EXP-L00d). | "Behind the last good time" (dead battery) never run. |
| TIME-3 | Yes (`core/sched/tick_clock_test.go`). | The queued cloud run waited and then ran (EXP-L00d day 3). | — |
| TIME-4 | Yes. | Internet time wrong during a cloud run was handled (EXP-L00d). | Offline with nothing wrong (NAS runs, cloud fails with a named cause) never run. L05 is not written. |
| TIME-6 | Same rule on every server (P188). | No. The trial box is not a domain controller. | The first client is a production domain controller (P168). Nothing was run on one. |
| TIME-5 | Partly. The scheduler queues nothing while the clock is judged wrong (P160). The clock-ahead rules (`901602f`) are **not wired** (`docs/wip/`). | Schedules resumed after the jump was corrected (EXP-L00d). | Rows written before the wrong clock is detected (R3) have no test that fails on the old code. |

### Safety

| ID | Built | Seen on the trial box | Gap |
|---|---|---|---|
| SAFE-1 | Yes (`core/guard/guard_test.go`, `app/guards_wiring_test.go`). | No. | Empty or missing source never played on the box. |
| SAFE-2 | Yes (marker and decision tests). | No. | Wrong or foreign destination never played on the box. |
| SAFE-3 | Yes (`rclone/deletions_test.go`, `core/runner/realrclone_windows_test.go`). | Not cleanly: the day-3 NAS deletions were blocked by the full disk (EXP-L00d). | claimed (L00e). |
| SAFE-4 | Yes (`ed203bf`, `12094fa`, `core/guard/large_deletion_test.go`). | No: the L00d mass delete came before the first backup. | claimed (L00e: large-deletion mail with the mail server down). |
| SAFE-5 | Yes (`notify/deferral_test.go`, `claim_test.go`). | A held mail was retried and sent after the mail server came back (AAM-RUN-04, EXP-L00d day 2). | For the large-deletion mail itself: claimed (L00e). |
| SAFE-6 | Yes (`--backup-dir`; P202 cleanup `3fdbabf`, `core/runner/realrclone_partials_windows_test.go`). | P202 found on the real share and fixed. | Re-run after the fix: claimed (L00e). Full NAS disk (proof 6) not run. |
| SAFE-7 | Yes (`rclone/rerun_test.go`, `app/e2e_locked_test.go`). | EXP-LOCK (plain rclone and the old code). | In the product on the box: claimed (L00e). A denied folder never run. |

### Verification

| ID | Built | Seen on the trial box | Gap |
|---|---|---|---|
| VER-1 | **No.** `config` has no verification setting; check nights are fixed (NAS Saturday, cloud Sunday). | — | waived (P208) |
| VER-2 | Yes (`23cdf7a`, `8440189`, `core/audit/*_test.go`, `rclone/checkrepair_test.go`). | Full check and repair on the snapshot, local destination (EXP-VSS case 4). | No check night fell inside a 3-day cut. Never run over the real NAS or the real bucket (proofs 14, 17). |
| VER-3 | Yes (`bf2e652`, `core/runner/audit_dispatch_test.go`). | No. | "Verify now" never run on the box. |

### Add-ons

| ID | Built | Seen on the trial box | Gap |
|---|---|---|---|
| CFG-1 | Yes (`core/schedule` tests, `da4bcda` manual and off). | Default schedule only. | Should. |
| CFG-6 | Yes (`0d36e31`, `a07fb89`, `core/sched/destoff_test.go`, `web/destoff_test.go`). | No. | Kept, not extended (P189). |
| CFG-7 | Yes (`9fa8960`, `fb6fbfe`, `fbb748c`, `core/runner/p159_oddnames_test.go`). | No. | Never run on the box. |
| CFG-3 | Partly. Defaults NAS 23:00 for 3 h and cloud 23:00 for 7 h (`4ad1041`); gentle stop by rclone `--max-duration` with `--cutoff-mode SOFT`. `schedule.WindowEnd` is not used by the runner. | Runs started at night only. | No run reached its budget on the box. A changed schedule can cross 06:00 (the config test only checks the defaults). |
| CFG-5 | Yes (`eadd7fe`, `9b94def`, `65ace9c`, `3daeff9`, `setup/answers_test.go`, `installer_keys_test.go`). | The lab install from an answers file ran: `aam install`, `set-secret`, `set-password` exit 0 (EXP-L00c). | **The wizard, the silent install, the upgrade and the uninstall never ran on a machine** (RUNBOOK section 6 says so). **Update 2026-12-04, end of day:** the silent install with `/ANSWERS` ran on the box. Wizard, upgrade and uninstall: not run. |
| CAP-1 | **No 80% warning found in code.** Only a fixed minimum of 5 GiB (`MinFreeNASBytes`, AAM-DST-11). | AAM-DST-11 fired correctly below 5 GiB (EXP-L00d day 3). | waived (P207) |
| AUD-1 | No. Shared `admin` and `viewer` passwords only. | — | Should; UI round. Contradicts RUNBOOK (section 7, item 11). |
| CFG-2 | No. | — | Should; later. |
| NAS-1 | Yes (`nas/wake_test.go`, `shutdown_test.go`, `connect_test.go`). | Connect and write as Local System to the real share (EXP-L00c probe, EXP-L00d). Wake packet sent to a stand-in. | Wake and shutdown of a real NAS never run (P146 forbids it on the dev PC). Needs a second machine (P162). |
| MAIL-1 | Yes (`notify` tests). | Lab mail sink only. | No mail was sent by the product through real Gmail. **Update 2026-12-04, end of day:** two test mails sent through Gmail (reported). No product alert or report mail yet. |
| MAIL-2 | Yes (`12094fa`, `16f614b`, `d825194`). | Seven mails in 3 days, none spam; AAM-RUN-07 not mailed (EXP-L00d). | Exact mail set over 14 days not run. |
| MAIL-3 | Yes (`94dcdf4`, `a4f4dce`, `watchdog/*_test.go`, `peryear_p201_test.go`). | No. | The watchdog and the morning check never ran on the box (proof 15). |
| REP-1 | Yes (`report/*_test.go`, `app/e2e_report_test.go`). | Monthly report mailed on 1 January (EXP-L00d). | Content not judged. No weekly report seen. R8 has no named test. |
| UI-1 | Yes (`web/*_test.go`). | No. | The dashboard was never opened on the box, and never from another PC. **Update 2026-12-04, end of day:** opened from the development PC; login and pages only. |
| OPS-1 | Partly (`setup/m7_lifecycle_test.go` `TestUpgradeAndRollback`, `TestUninstallTaskBeforeServiceAndKeepData`, with fakes). | No. | Never run on a machine. **Update 2026-12-04, end of day:** fresh silent install run on the box; upgrade and rollback not run (R4-1, R4-2, R4-5 in fix). |

## 3. Review findings and proofs

### Findings (ACCEPTANCE section 4)

A finding is closed only by a test that fails on the old code. "Code" below means the fix was read in the code, without such a test found.

| ID | State now | Evidence |
|---|---|---|
| R1, R2 | built; not shown | `cli/cmd_watchdog.go` wires the Windows interface and the secrets; `watchdog.Run` refuses without them. Never run on the box. |
| R3 | Partly | See TIME-5. |
| R4 | built | `TestR4_AuditNothingCompared`, `bf2e652`. |
| R5 | built | `TestYearRules_R5_NonSuccessNeverRetires`. |
| R6 | Code | The dry run is gone from `core/runner` and `rclone`. No lane (L10). |
| R7 | Code | The settings save swaps the live config. Not checked that a changed bucket or share reaches the next run. No named test. |
| R8 | Not evidenced | No named test found. |
| I1 | Code | Script fixed (`3daeff9`). Not run. |
| I2, I3, I4 | Not evidenced | `setup/upgrade.go` has a busy check and a restore of the `.prev` files; only fake-based tests. |
| I5, I6 | built | As in `ACCEPTANCE.md`. |
| B1 | waived | P20. But see section 7, item 8. |
| B3 | Code | `rclone/argv.go` excludes `$RECYCLE.BIN` with `--ignore-case`. |
| B12 | built (test file found by search, not read) | `winsys/systool_windows_test.go`; `winsys/parse.go` `systemToolPath` (tools by full system path). |
| B2, B4 to B11 | Not evidenced | No test found by name. B4: a junction source passed in EXP-VSS case 6b. |
| A1, A2 | built | `core/runner/sweep_a1_test.go`, `notify/c1_test.go` `TestA2_FailedCriticalReminderCooldown`. A1 also seen (EXP-L00d). |
| A3 | built (test file found by search, not read) | `store/incident_claim_test.go` (claim before send, P155). |
| A6 | built | One mail per run (`ed203bf`, `notify/runfacts_test.go`). |
| A8 | built | `04d6328`. |
| A4, A5, A7, A10, A11 | Not evidenced | A4 can wait for v1.1 (`research/2026-12-04_remaining_work.md`). |
| A9, A12 | deferred | P129. |

Several rows in `STATUS.md` section 2 are fixed in code and stale: Local System and VSS, cloud size-only check, `--modify-window`, service recovery, large deletions held, warnings mailed, clock pause.

### Proofs (ACCEPTANCE section 5)

| # | State now |
|---|---|
| 2 | Not run (Previous Versions kept). |
| 4 | Done on local folders. In the product on the box: claimed (L00e). |
| 5, 5b | Connect as Local System works (EXP-L00c probe). Wake and shutdown: not run; needs hardware. |
| 6 | Not run. A real "NAS full" refusal was seen by accident (EXP-L00d). |
| 7 | Not run. |
| 8 | Local: done. Real bucket log: done (EXP-GCS, `rclone/deletions_gcs_real_test.go`). SMB: not run. |
| 9 | Partly seen: +30 days and internet time +1 day (EXP-L00d). Behind-last-good and a domain controller: not run. |
| 10 | Not run. |
| 11 | Old result (FAILED) is in EXP-VSS case 7. The rule changed (P175: live retry). Not re-run. |
| 12 | Accepted (P97). |
| 13 | Done locally; flag removed. SMB to a real NAS: not rechecked. |
| 14 | Not run. |
| 15 | Not run. |
| 16 | Not run. |
| 17 | Seen with a local destination (EXP-VSS case 4). |
| 18 | Not run. |
| 1, 3 | Out of v1 (P140); Tally data awaited (P158). |

## 4. Release gates

| Gate | Status | Why |
|---|---|---|
| G1 | **Not met** | 0 Must rows `shown`. |
| G2 | **Not met** | Now L00, L01 and L02 (P204). Only 3-day cuts ran (L00c, L00d, L00e). None of the three ran at full length. Their scenario files exist. **Update 2026-12-04, end of day:** L00d and L00e (3 days each) passed and are merged; no lane has run at full length. |
| G3 | **Not met** | Now one combined lane L20, 731 lab days on the real NAS share (P204). Not run to the end. **Update 2026-12-04, afternoon:** stage 1 ran (14 lab days) and was not valid; the rerun L20b is running on the trial box (older kit); stage 2 will be lane L20c with a new kit (`PROGRESS.md`). **Earlier, 2026-12-04, end of day:** harness work is on branch `l20-two-year`; the plan is a 14-day stage, then 731 days. No result recorded. |
| G4 | **Not met** | Not started. Setup agreed (P199, P200). **Update 2026-12-04, end of day:** **started.** Release build installed 2026-12-04 07:40; first scheduled night 23:00 the same day; nights to about 2026-12-18; one upgrade around night 7 (P216). |
| G5 | **Not met** | Proofs 5, 6, 7, 14 not run. Proof 9 partly seen. |
| G6 | **Not met** | The installer was never run on any machine. **Update 2026-12-04, end of day:** the silent install ran on the trial box (not a clean machine). Wizard, uninstall and the upgrade over a running service: not run. Upgrade findings R4-1, R4-2, R4-5 are in fix. |
| G7 | **Not met** | See the run below. `govulncheck` is not installed on the development PC, so it never ran. Release build ignoring lab settings: built (`lab/lab_release_test.go`, `017eb64`). **Update 2026-12-04, end of day:** **partly done.** `govulncheck` now run: 0 vulnerabilities in called code. Release binary has no lab or test code: pass. Licences: pass. Untagged vet and tests: pass. Open: `x/crypto` bump, licence file regenerated after it, tagged vet (`reviews/FINDINGS_TRACKER.md` section 4). |
| G8 | **Not met** | `STATUS.md` still lists R1 to R8 and I1 to I6. Most are fixed in code but none is closed by the rule in section 3. **Update 2026-12-04, end of day:** the open findings and their fix branches are in `reviews/FINDINGS_TRACKER.md`. |

Suite run for this audit, 2026-12-04, development PC, fresh worktree at `826fbac`, Go 1.27.4. Rows in section 2 that cite `realrclone_*` tests (CORE-6, SAFE-3, SAFE-6) rest on tests that were **skipped** in this run:

| Step | Result |
|---|---|
| `go build ./...` | pass |
| `go vet ./...` | pass |
| `go vet -tags livebox ./internal/livebox/ ./internal/app/` | pass |
| `go test -timeout 12m ./...` | pass, 42 packages |
| Real-rclone tests (`AAM_TEST_RCLONE`, 11 test files) | **skipped**: `rclone.exe` is not in git and was not in this worktree |
| `integration` tests (9 files: GCS, NAS, VSS) | not compiled (build tag) |
| `govulncheck` | **not run**: not installed |
| Race detector | not run (CGO off) |
| Licences file regenerated | not checked |

## 5. Delivery to a new client on Server 2016

"Run" means run with the real product on a Server 2016 machine.

| # | Item | What the product needs | Run? |
|---|---|---|---|
| 1 | Operating system | Windows Server 2016 x64. `aam.exe` is one static Go program (CGO off); SQLite is pure Go. **No .NET install and no VC++ runtime are needed.** | Yes (lab build). |
| 2 | Built-in Windows parts used | Windows PowerShell 5.1 and CIM (`Win32_ShadowCopy`) for snapshots, `vssadmin`, `netsh`, `sc`, Task Scheduler, `w32tm` (read only), `shutdown`. All ship with Server 2016. | Snapshots, service, task, firewall rule: yes (lab names). |
| 3 | Locked-down servers | PowerShell blocked by policy (AppLocker, Constrained Language) or a non-English Windows would hit the snapshot and tool-output paths. | **No.** Unknown. |
| 4 | Root certificates | Go uses the Windows root store for Google and Gmail. An unpatched server can fail TLS; `aam doctor` should name it. | No (RUNBOOK: to verify). |
| 5 | Antivirus | Unsigned `aam.exe` and `rclone.exe` (P108). | No (proof 18). |
| 6 | Installer wizard | `AAMBackupSetup-<version>.exe` (Inno Setup 6, admin, x64). | **No. Never run on a machine.** (`STATUS.md`: the script compiles.) **Update 2026-12-04, end of day:** still not run (the silent mode was used). |
| 7 | Silent install with `/ANSWERS` | Same. | **No.** **Update 2026-12-04, end of day:** **Yes**, on the trial box, exit 0 (deploy doc). |
| 8 | Answers file | `aam install --answers`; the file is zeroed and deleted. | Yes, by the lab installer only (EXP-L00c). |
| 9 | Secrets | DPAPI machine scope; `set-secret`, `set-password`. | Yes (lab). A BOM and flag-order bug were found and fixed (`f12c1ce`, `b2c24dc`). |
| 10 | Service account | Local System; recovery restart, restart, restart, then none. | Service as Local System: yes. Recovery restarted the killed service in about a minute (EXP-L00d). The "then none" step: no. |
| 11 | Watchdog task | `\AAM\Watchdog` as SYSTEM. | Created by the lab install. **Its behaviour: no.** **Update 2026-12-04, end of day:** the release task ran with result 0; behaviour still not shown. |
| 12 | Dashboard HTTPS | Self-signed certificate made at first start (`web/tls.go`); listens on `0.0.0.0:8443`; browsers show a warning. | **No.** Never opened on the box. **Update 2026-12-04, end of day:** **Yes**, opened from the development PC (`curl`, self-signed certificate, admin login). |
| 13 | Firewall | `netsh` inbound rule for the dashboard port. | Rule created and removed by the lab (ledger). Reaching it from another PC: **no.** **Update 2026-12-04, end of day:** reached from another PC: yes (the dashboard above). |
| 14 | NAS credentials | Saved user and password; `WNetAddConnection` as SYSTEM; bare user or `HOST\user`. | **Yes**, real share (EXP-L00c probe, EXP-L00d). |
| 15 | NAS wake and shutdown | Magic packet; `shutdown /m`; non-admin user with the shutdown right. | **No** (no second machine, P162). |
| 16 | GCS key | Service-account key through `gcs_key_file`; install probe writes and deletes one object. | **No.** Lanes use a fake key and a local folder. Lab builds skip the install probe. **Update 2026-12-04, end of day:** **Yes**: the install probe and the first backup used the real key and bucket. |
| 17 | Bucket versioning and lifecycle | Manual step in RUNBOOK. `aam doctor` warns when it can read the settings. **Nothing blocks a cloud run when versioning is off**, although P121 says it should. In production the doctor row is always SKIPPED (the key cannot read the settings), so there is no warning either. Not built, replaced by P206 (no gate). | No. **Update 2026-12-04, end of day:** versioning read as on by `tools/trial/check_versioning.ps1`; the lifecycle is `docs/gcs_lifecycle.json` (P205). |
| 18 | VSS and shadow storage | Snapshot per run; storage placed on another drive by an administrator (P175); `aam doctor` reports it. | Snapshots: yes. Doctor rows: no. Small shadow storage: no. |
| 19 | Time | Read-only rule (P188). | Yes (EXP-L00d). Domain controller: no. |
| 20 | Mail | Gmail SMTP 587 with an app password; two lists; `aam mail-test`. | **No real mail sent by the product.** Lab sink only. **Update 2026-12-04, end of day:** two test mails sent (reported). No alert or report mail yet. |
| 21 | First upload | By hand with rclone, exact folder names, then one run, then `aam decide adopt_target` for each destination (P194, P196). | **No.** The RUNBOOK has no exact rclone command for it. |
| 22 | Adopt | Marker accept flow (SAFE-2). | No. |
| 23 | Doctor | `aam doctor`, including NAS and `first_upload` rows (`54fc7ea`). | No. **Update 2026-12-04, end of day:** **Yes**, run as SYSTEM on the box. |
| 24 | Upgrade | Staged files; `install --upgrade`; `.prev` kept; `aam rollback`. | **No.** |
| 25 | Uninstall | `aam uninstall --keep-data` from the Inno uninstaller: removes task, service, firewall rule. **Leaves** `%ProgramData%\AAM` (config, database, secrets, certificate, logs). No documented way to purge from the Start menu. | **No.** |
| 26 | Restore | Manual (RUNBOOK section 8). The installer adds a "Restore AAM Backup" shortcut. | **No restore of any kind was tried**, by hand or by the program. |
| 27 | Scale | 434,000 files, 41,000 folders, 2 cores, about 52 GB free on the data drive (P167). | **No.** Runs so far: 21 to 67 files per destination. |
| 28 | Long paths | The client has long paths disabled (P167). A path over 260 characters was copied in EXP-VSS case 5, but the trial box has `LongPathsEnabled = 1` (read on 2026-12-04). | **Not with long paths disabled.** **Update 2026-12-04:** `TestRealRclone_LongPaths` (real rclone, real runner, live drive) copied, checked, full-checked and restored paths of 259 to 400 characters with the same bytes, named a locked 261 file (SKIPPED_FILES), also with the test process in Go's Server 2016 mode (`\\?\` prefixing); the dev PC also has the value at 1. Open: Windows 10/11 with the value at 0 (`experiments/2026-12-04_long_paths.md`). |
| 29 | Old AAM on the same machine | A release build uses service `AamBackup`, event source `AamBackup`, firewall rule `AAM Backup Dashboard`, task `\AAM\Watchdog` and data folder `%ProgramData%\AAM`. The old install on the trial box uses the same names and the same folder (`C:\Program Files\AAM Backup`, `C:\ProgramData\AAM`; `experiments/2026-12-04_old_aam_disabled.md`). `C:\ProgramData\AAM\config.toml` exists there (read-only check, 2026-12-04). **The installer would find the old `config.toml` and go into upgrade mode from a build before v1, which is not supported (P148).** | **No.** Only lab builds (lab names, own folder) ran beside it. **Update 2026-12-04, end of day:** the old folders were moved aside before the install. The old Disabled service registration was rewritten and started by the installer (deploy doc, problem 4). P211 (in fix) removes stale AAM Backup services. |
| 30 | Pen drive copy of secrets | Manual (P75). | — |

## 6. The gap list

Ordered by risk to a real client delivery. Size: S under half a day, M about a day, L several days. "Blocks v1" follows the gates and the owner's goal; items marked *waiver?* need an owner ruling.

| # | Gap | What to do | How | Size | Blocks v1 |
|---|---|---|---|---|---|
| 1 | Installer never run | Build `AAMBackupSetup` and run on the trial box: wizard first install, silent install with `/ANSWERS`, a failed cloud check (P197), re-run with new answers. Check service, recovery, task, firewall rule, ACLs, install report. **First** settle the old install on the box: it has the same service name and the same `%ProgramData%\AAM`, so setup would treat it as an upgrade (section 5, item 29; section 7, item 18). Copy its folder aside (it holds the test secrets, P145), then uninstall or move it. G6 says "clean install": the trial box is not a clean machine and cannot be restarted (P143), so a clean Server 2016 VM is the better place for this item if one can be had. **Update 2026-12-04, end of day:** silent install done on the trial box. Left: wizard, failed cloud check, re-run with new answers (see R4-8), a clean machine. | Manual on the box, release build, in `aam_lab` paths where possible; write the steps as a script kept in `tools/` | M | **Yes** (G6) |
| 2 | Upgrade, rollback and uninstall never run | Upgrade build A to build B over a running service and over a running backup; failed upgrade restores `.prev`; `aam rollback`; uninstall with keep-data, then reinstall over kept data; uninstall with purge. Close I1 to I4 with tests that fail on the old code. **Update 2026-12-04, end of day:** the first upgrade is planned around night 7 of the 14-night test (P216). R4-1, R4-2 and R4-5 are in fix on `fix-upgrade-path`. | Manual on the box + component tests in `setup` | M | **Yes** (G6, proof 16) |
| 3 | Real bucket never used by the product | One small lane or component run with the real key and a lab prefix (P145, P163): install probe, test write, sync, deletions, renames, quick check, full check with one object's bytes changed (proof 14), self-repair (proof 17), `aam doctor` cloud rows. Then check in the console that a deleted and a changed file have noncurrent versions, and download one (proof 7, less the 90-day wait). **Update 2026-12-04, end of day:** used for the probe, the first backup and a check. Left: deletions, renames, full check, repair, an old version read back. | `integration` tests (`cloud/gcs_integration_test.go`) + one aamsim cut with a real-bucket option, small data | M | **Yes** (G5) |
| 4 | Bucket versioning is not enforced (P121) | With versioning off, a cloud sync deletes for good. **Replaced by P206: not built, no gate** (P203 spec in section 6a is superseded). | — | — | No (replaced by P206) |
| 5 | Hand first upload and adopt never run | Write the exact rclone commands in RUNBOOK (NAS and bucket, exact folder names, P196). On the box: upload by hand, install, first run stops at the marker check, `aam decide adopt_target`, next run copies nothing. Also the wrong-name case (year copied again). | Manual on the box + one aamsim cut that starts from pre-filled destinations | M | **Yes** |
| 6 | Scale never tried | One run at client shape: about 400,000 small files in 40,000 folders, 2 cores (affinity), long paths disabled as at the client, with some paths over 260 characters, real SMB if the NAS disk allows, else local. Measure: snapshot time, guard walk, rclone listing memory, nightly no-change run time, full-check time (proof 10), database and log growth. | aamsim lane with a generated tree, or a plain component run on the box | L | **Yes** |
| 7 | Dashboard never used on the box | From another PC over HTTPS: certificate warning, login, status, settings save reaching the next run (R7), Run now, Verify now, each decision, report download, restart. Lockout and memory under bad logins (A11). | Manual with a checklist + the operator actor of the harness | M | **Yes** (UI-1) |
| 8 | Watchdog and morning check never run on the box | Proof 15 with the lab service: crash 4 times (three restarts then none), stop by a person, hang (two stale readings, one kill), long rclone run not killed, missed night mail after 07:00, one mail each. | L14 (needs writing) or manual on the box | M | **Yes** (MAIL-3, P8) |
| 9 | Real mail never sent by the product | `aam mail-test`, one alert, one resolved, one weekly report through Gmail with the test app password (P199). Check both lists and the spam folder. Wrong password gives "mail not sending" on the dashboard. **Update 2026-12-04, end of day:** two test mails sent (reported). Left: an alert, a resolved mail, a weekly report, the wrong-password case. | Manual on the box | S | **Yes** |
| 10 | Weekly full check and repair never run on the real NAS | A cut whose days include a Saturday and a Sunday: planted same-size damage on the NAS and in the cloud stand-in, found, repaired, never a false VERIFIED. Then "Verify now". | aamsim cut on the real share (L18 shape, 4 days) | M | **Yes** (VER-2) |
| 11 | 14 real nights (G4) | Start as soon as items 1, 3, 7, 8, 9 pass, with a release build installed by the installer (not the lab installer). Real clock, real Gmail, real share, real bucket prefix, small data (P200). **Update 2026-12-04, end of day:** started 2026-12-04. | L19 | 14 nights | **Yes** (G4) |
| 12 | No clean cut after the P202 fix | Finish L00e, write it up, merge `l00e-rerun` (it holds the L00d write-up and fix `2b28dc3`). Then run L00 for 14 lab days on the real share until every day judges clean. **Update 2026-12-04, end of day:** L00e finished, written up and merged; all three days pass. Left: L00 at 14 lab days. | aamsim | M | **Yes** (G2) |
| 13 | Lanes L03 to L18 and L20 are not written | **Ruled (P204):** L00, L01, L02 and one combined L20; see section 6a. L20 is written; stage 1 ran, the rerun L20b is running (`PROGRESS.md`). | aamsim | L | **Yes** (G3) |
| 14 | Restore never tried | Once by hand from NAS main, NAS `_versions` and the bucket (an older version), as RUNBOOK section 8; correct those steps. Rule on the installer's Restore shortcut and `aam restore` (section 7, item 8). | Manual on the box + the harness restore drill (P138) | S | **Yes** (a backup nobody restored is not proven) |
| 15 | Offline, mail-down and NAS-off nights | L05 and L03 shapes: internet down (NAS runs, cloud fails with a named cause, one mail), NAS off for several nights (one mail, catch-up). | aamsim cuts | M | **Yes** |
| 16 | Unreadable things in the product | Finish the L00e evidence; add a denied folder and the same file denied for 4 nights (critical on night 3, P70). **Update 2026-12-04, end of day:** L00e did not exercise the deny (the file had not changed); harness fixed. Still to show. | aamsim cut (L10 shape) | S | **Yes** |
| 17 | Snapshot trouble | VSS disabled one night (runs from the drive and says so); shadow storage too small so the snapshot is lost (live retry, P175); another tool's snapshot survives (proof 2). `aam doctor` shadow-storage rows on the box. | aamsim cut (L11 shape) + manual | M | **Yes** (the client has 52 GB free) |
| 18 | Domain controller never tried | The first client is a production DC (P168). At least: install and run a few nights on a lab DC (a VM is enough), check snapshots with the NTDS writer present, `aam doctor` AD rows, the clock rule. If no DC can be had, the owner accepts the risk in writing. | Manual; needs a VM | M | **Yes** for that client; *waiver?* for "any client" |
| 19 | CAP-1: no 80% warning | Waived (P207). | — | — | waived (P207) |
| 20 | Answers default mode | `setup/answers.go` defaults `source_mode` to `whole_drive` when the key is absent. Year mode is the proven mode (P161). Make the key required, or default to `fy`. **Update 2026-12-04, end of day:** decided: default is year mode (P213); in fix on `p211-p212-fixes`. | Unit | S | **Yes** (small, cheap) |
| 21 | Findings without a closing test | R3, R6, R7, R8, I2 to I4, B2, B4 to B11, A5, A7, A10, A11: for each, either a test that fails on the old code, or a line "not reproduced / no longer applies" with the reason. Then rewrite `STATUS.md` sections 2 and 3. **Update 2026-12-04, end of day:** tracked per finding in `reviews/FINDINGS_TRACKER.md`, with the 56 findings of the four reviews. | Unit and component | M | **Yes** (G8) |
| 22 | G7 hygiene | Install `govulncheck` and run it. Run the suite with `AAM_TEST_RCLONE` set (not on the development PC while it is the NAS of a running lane). `rclone/locked_proof_windows_test.go` fails on purpose with that variable set, so retire or gate that test first, or the real-rclone suite cannot be green. Fix `go.mod` (direct imports marked indirect). Fresh-clone line-end failure if it still occurs. Regenerate the licences file. **Update 2026-12-04, end of day:** `govulncheck` run (0 called vulnerabilities). Left: `x/crypto` bump, licence file regenerated, tagged vet, the real-rclone suite (tracker section 4). **Update 2026-12-04, G7 run at 2f5baf5:** done: `tools/ci.ps1` passes (incl. govulncheck v1.10.0, no vulnerabilities), release build clean of lab/test strings, `go test -tags testseams ./...` passes. Left: the `AAM_TEST_RCLONE` real-rclone suite and `integration` tests (not on the dev PC while it is the NAS). | Local | S | **Yes** (G7) |
| 23 | Budget and window | With changed schedules or hours a run can cross 06:00; the budget counts from the scheduled time (CORE-8 says actual start). Either clamp to the window end or state the current rule in the PRD. One box run that hits the budget (gentle stop, next night continues). **Update 2026-12-04, end of day:** decided: the budget counts from the actual start, never past 06:00 (P215); in fix. The window end for changed schedules is R2-5 (held). | Decision + unit + one aamsim night | S | **Yes** (decision); the run is in item 6 |
| 24 | Antivirus on the unsigned build | Defender scan after install on a clean Server 2016 (proof 18). | Manual, with item 1 | S | **Yes** |
| 25 | Locked-down or non-English server | Check that snapshot and tool calls do not depend on English output or an open PowerShell policy. Add a doctor row "PowerShell usable as SYSTEM". | Code read + unit; manual if a language pack is at hand | S | No; do the code read before v1 |
| 26 | NAS wake and shutdown on real hardware | Proofs 5, 5b with a second machine. | Hardware | M | No for a NAS that stays on; **Yes** before a client uses wake/shutdown (P162: last step) |
| 27 | April rollover on the box | L07 shape: final backup, full compare, retire, held, "7 more days", accept. | aamsim | L | No (P189: before 1 April 2027) |
| 28 | Year mistakes | L09 shape: two folders for one year, renamed year folder, odd names, 8,000 deletions. | aamsim | M | No, but before the first client (cheap once item 12 works) |
| 29 | VER-1 selectable verification | Not built. | — | — | waived (P208) |
| 30 | Whole-drive mode | Proven only in parts. | — | — | Later (P161) |
| 31 | Per-person logins (AUD-1), manual-only reminders (CFG-2), report retry (A4), `aam survey`; lanes L15, L16, L20-C and L20-E (P204) | — | — | — | Later |

## 6a. Rulings of 2026-12-04 (P203, P204)

Two items of the gap list were ruled on the owner's delegation after this audit.

### Gap 4: bucket versioning gate (P203), not built, replaced by P206

A cloud backup run is blocked until a person has confirmed bucket versioning for the bucket in the settings. The confirmation is stored; nothing is measured in v1.

| Part | What to build |
|---|---|
| Fault | New `AAM-CLD-08` in `core/faults/codes.go` and `catalog.go`: title "Bucket versioning not confirmed", same kind, status, retry and class as `AAM-DST-09` (action, "BLOCKED target", no, blocked). Text: cloud backups are stopped; nothing was copied or deleted; check in the Cloud Console that object versioning is on and that old versions are deleted 90 days after becoming noncurrent, then run `aam decide confirm_versioning --target cloud`. `mailpolicy.go`: mailed, critical ("P203 cloud blocked until bucket versioning is confirmed"). |
| Stored record | `store/settings.go`: key `cloud_versioning_confirmed`, value JSON `{bucket, by, at}`. In the database, not in config (P198). |
| Rule (pure) | `core/guard`: a new function that takes the configured bucket, the stored record and whether the read worked, and returns PASS, or BLOCK with `AAM-CLD-08` when there is no record or its bucket differs from `cloud.bucket`. Table-tested. |
| Runner | `core/runner` (`runGuardsAndPlan`): for the cloud target only, read the record and apply the rule **before** the marker probe, the test write (P149) and any other rclone call. BLOCK ends the run as a BLOCKED row with `AAM-CLD-08`, once per occurrence, with no rclone started. A failed read of the record never passes: the run ends FAILED with the runner's existing database fault, not `AAM-CLD-08`. Backup runs only; the weekly check and "Verify now" are not gated (deletions happen only in backup runs). |
| Giving the confirmation | (1) `aam decide confirm_versioning --target cloud [--yes]`, confirmation word `CONFIRM`, through `runner.ApplyDecision` so the actor and time are recorded like other decisions; cloud only, no `--fy`, no `--from-run`. (2) Answers key `cloud_versioning_confirmed` (true or false) in `setup/answers.go`: when true, install stores the record for `cloud_bucket` with the installing user. Absent or false: install completes (P197) and the install report says cloud backups are blocked and names the command. The wizard gets one tick box on the cloud page that writes this key. |
| Changed bucket | A re-run of install or a settings save that changes `cloud.bucket` needs no extra code: the stored bucket no longer matches, so the next cloud run is blocked until someone confirms again. |
| Doctor | `doctor/checks_cloud.go` row `gcs_bucket_settings`, when the settings cannot be read: PASS "confirmed by <who> on <date> (not measured: this key cannot read bucket settings)" or FAIL "not confirmed: cloud backups are blocked", with the command. |
| Dashboard | No new button in v1 (UI round, `UI.md` row 7). The blocked run shows the fault text like any other fault. |
| Harness | `sim`: the lab install answers carry `cloud_versioning_confirmed = true`; a new operator action `confirm_versioning` (through the command line) for `SIMULATION.md` row 136. `internal/livebox` installs the same way. |
| Documents | `RUNBOOK.md` section 3 (done with this ruling); `docs/answers.sample.json`; `STATUS.md` line "Nothing blocks a cloud run" removed when merged. |

Tests (each must fail on today's code):

- guard table: no record; record for another bucket; record for this bucket; read failed;
- runner with the fake rclone: no record gives one BLOCKED row with `AAM-CLD-08` and **no** rclone call; with the record the run proceeds; the bucket changed in config blocks again; a store read error gives FAILED, never a normal run;
- through the real caller: the BLOCKED row reaches `notify` and gives exactly one critical mail, and one "resolved" mail after confirmation and a good run (P164);
- `aam decide confirm_versioning`: writes the record with actor and time; refused for `--target nas`;
- answers: true stores the record; absent or false stores nothing and the install report carries the line;
- doctor row: both wordings;
- the NAS target is never affected.

Order of merging: the lab answers (sim, livebox, the L20 scenario, the 14-night install's answers file) get the key **before or with** the gate. A lane already running on an older build is not affected. A lane or install rebuilt after the merge without the key has every cloud night BLOCKED.

For v1.1: read the bucket's settings with the program (needs `storage.buckets.get` on the key and a direct Google API call; rclone 1.76.0 cannot list object versions), and check again from time to time (`SCENARIOS.md`, bucket settings changed later).

### Gap 13: the v1 lane set (P204)

Decided; the proposal that stood here is replaced. G2 is L00, L01 and L02; G3 is one combined two-year lane L20 on the real NAS share. The map of every lane, the "must" events of L20 and the pass rule are in `ACCEPTANCE.md` section 6a. Effects on the gap list:

- gaps 10 (weekly check and repair), 15 (offline, mail down, NAS off), 16 (unreadable things), 27 (April) and 28 (year mistakes) are shown inside L20, not by cuts of their own;
- gap 17 (snapshot trouble) is inside L20 if the harness can play it there, otherwise it is a short L11 cut under G2;
- gaps 1, 2, 3, 5, 6, 7, 8, 9, 11, 14 and 18 to 26 are unchanged: no lane replaces them;
- later: L15, L16 (real NAS, P162), L20-C as a lane, L20-E (P161), the "staff not slowed" measurement.

## 7. Doc contradictions

Ruling follows the newest decision. No new behaviour is proposed.

| # | Where | Contradiction | Proposed ruling |
|---|---|---|---|
| 1 | `ACCEPTANCE.md` TIME-1, TIME-2, TIME-6, proof 9; `RUNBOOK.md` sections 1 and 7; `HARNESS.md` L20-D | They describe the Windows sync (P166) and the 5-minute mail on a domain controller (P171). | P188 wins: one read-only rule, no sync, no 5-minute mail. ACCEPTANCE cells corrected in this commit. |
| 2 | `ARCHITECTURE.md` proof 11; `HARNESS.md` L11; `PROGRESS.md` "Known open points" | A lost snapshot gives FAILED with no rerun. | P175 wins: one retry from the live drive (built, `7defc34`). |
| 3 | `RUNBOOK.md` section 7; `CONTEXT.md` "Ideas raised" | Two weeks unattended is "proposed, not yet agreed". | G4, P138, P199 win: agreed. |
| 4 | `RUNBOOK.md` answers table | Examples `daily 18:00` and `daily 01:00`. | P193 wins: 23:00 for both. |
| 5 | `RUNBOOK.md` answers table against the wizard and P161 | `source_mode` default is `whole_drive` in the answers file; the wizard defaults to year folders. | P161: year mode first. Gap 20. |
| 6 | `PROGRESS.md` "Latest state" | Large deletion: "one mail per night it happens". | P164 wins: one mail per fault, retried until sent. Check what `notify` does on a second night. |
| 7 | `DECISIONS.md` P121 against the code and `RUNBOOK.md` section 3 | P121: a cloud run is blocked until versioning is confirmed. Nothing blocks. | Settled by P203, then replaced by P206: no program gate. |
| 8 | P20 and B1 (restore out of scope, waived) against the code and the installer | `aam restore`, a dashboard restore handler and a Start-menu "Restore AAM Backup" shortcut ship. B1 says the NAS restore can hang on a bare share. | P20 is the latest word. Until restore is tested, remove the shortcut from the installer or mark it; keep the code (P189: nothing discarded). |
| 9 | `PRD.md` CORE-8 against the code | "A budget counts from when the run starts" (P53). The code counts from the scheduled time (`runner/occurrence.go` `nasBudget`). `PROGRESS.md` says so too. | P53 stands. Build, or the owner accepts the simpler rule (gap 23). |
| 10 | `DECISIONS.md` P121 against `config/validate.go` and `RUNBOOK.md` | NAS versions period "at least 30 days"; the code and RUNBOOK allow 7 to 3650. | P121 is the only decision on it: raise the lower bound to 30, or the owner rules 7 (P200 lab lanes may need a short period: use the lab file). |
| 11 | `RUNBOOK.md` section 6 against the code and `ACCEPTANCE.md` AUD-1 | "Logins created per person (P44)". Only `admin` and `viewer` exist; AUD-1 is Should, UI round. | P129 and ACCEPTANCE win for v1: strike the RUNBOOK line until the UI round. |
| 12 | `PRD.md` CAP-1 against the code | Warn at 80%. Not in the code; a fixed 5 GiB minimum instead. | P68 approved the 80% warning. Gap 19. Waived (P207). |
| 13 | `PRD.md` VER-1 against the code and P180 | Verification selectable per destination. No such setting; P180 asks for fewer settings. | P180 is newer. Waived for v1 (P208). |
| 14 | `STATUS.md` "Update, 2026-12-04" | Says the clock verdict is not wired and P185/P186 are not recorded. | Stale: `cf88be1` (wired), `3ca1c1b` (P185, P186). New dated section added. |
| 15 | `ACCEPTANCE.md` SAFE-1 "wrong volume (P119)", L15 | Implies a changed volume blocks. | P147 wins: reported, not blocked. |
| 16 | `PRD.md` TIME-1 | "5 minute tolerance". | P188: no pause and no mail under 1 hour off (`PROGRESS.md`: 5 to 59 minutes off runs with no mail). Reword TIME-1 so the 5 minutes does not read as a trigger. |
| 17 | `HARNESS.md` section 10 and `ACCEPTANCE.md` catalogue coverage | "Not yet run"; "134 planned, 0 run". | Stale: three cuts ran. Per-row results are still not recorded; fill them from the lane write-ups. |
| 18 | P199 against G4, G6 and the code | P199: the old AAM versions on the trial box are stopped and disabled, **not removed**, until v2 passes its 14 nights. But a v2 release build has the same service name, task and `%ProgramData%\AAM` as the old install, so it cannot be installed while the old one is in place. | Owner ruling. Either the old install is copied aside and removed before the installer test and the 14 nights (P148 allows replacing it), or the 14 nights run on a lab build with lab names, which then does not prove the installer or the release build. The first is recommended. |

## 8. Notes for whoever plans the work

- The trial box cannot be restarted (P143). A real restart, and snapshots across one, stay unproven until a machine that may restart is available. Say so to the client.
- Server 2016 extended support ends 13 January 2027 (RUNBOOK section 1). "Any client on Server 2016" has a short life; keep the Windows-specific parts small.
- The first client's data drive has about 52 GB free and the server is a domain controller. Items 6, 17 and 18 are the ones that protect that machine (P168).
- Keep every lane, probe and script (owner rule). The manual box checks of items 1, 2, 7, 8, 9 should be written as scripts or checklists in `tools/` so they can be repeated for each client.
