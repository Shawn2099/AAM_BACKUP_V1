# Status

As of 2026-12-03, branch `aam-rclone-go`. The code was reviewed at commit `6c73bca`; later commits changed documents only. `go test ./...` passes in `v2/`. The tests mostly use fake rclone, NAS, cloud and mail, so a pass does not prove behaviour on real hardware. Paths below are under `v2/`.

**Confidence** in the review findings:

- **Checked**: the key code was read a second time.
- **Reported**: found by one review agent (by code trace or a small repro), not rechecked.

Nothing was tested against a real NAS, cloud bucket or installed service. The simulator and test helpers were not reviewed. The race detector could not run.

## Update, 2026-12-04 15:55 (newest; wins over everything below)

Live state and next steps: `docs/PROGRESS.md`. Branch `aam-rclone-go` at `600998f`, CI green there. Merged and pushed after the handoff, each with a Fable review:

- `a8d26bb` l20-stage2-prep: year-state oracle (F9), lateness judged across time-lapse skips, explicit statuses, only a MISSING alert mail makes a day DIFF (extra, duplicate or late mails are notes; owner rule "keep it simple, duplicate mails are fine, core backup first"), sim checks in CI, no `vss_disabled` in L20 (the event refuses where `AamBackup` exists). Accept-and-retire is not played in L20; `TestFY405_AcceptAndRetire` and `TestCLI024M4_RetireFolderHeldRealRunner` cover it.
- `32f3050` fix-a1-open-grown: the quick check uses `--no-traverse`; a file held open and grown in a VSS snapshot no longer fails AAM-CHK-01 (a year's final backup could otherwise have been held). `experiments/2026-12-04_a1_open_grown_file.md`.
- `f36138a` and `600998f` clock-seam-fix: the time-lapse no longer skips inside the 05:00 tick (false AAM-CLK-03 on L20b day 4).

**L20b** (stage-1 rerun, kit `lab-85870eb`, so before these three fixes) runs detached on the box from 14:15 to day 14 (about 19:30 box time), hold 22:30 to 03:00. Days 1 to 5 as read at 15:50: day 1 DAY DIFF (A1); days 2 and 3 DAY DIFF only on extra RESOLVED mails; day 4 DAY INVALID (clock seam); night 5 has mail down for 12 h, so it is slow by design. Status file: `C:\aam_sim\L20b\launcher\L20b_two_year_remote_status.txt`. Stage 2 will be a new lane L20c, from day 1, with a new kit.

**Scale test (P210):** branch `scale-test` (`bea6a42`, pushed, not merged). First NAS copy of 434,000 files / 25.1 GB took 89.7 min; the quick check about 3 h (one HDD). Hard stop 21:50; resumes 2026-12-05 08:00 by task `AamLab_SCALE_launcher_am`. Findings F1 (Win32 1312 with a bare user name; `HOST\user` works) and F2 (a QUEUED retry blocks a foreground run). The write-up `2026-12-05_scale_test.md` is a skeleton.

Running on the development PC until 21:45 at the latest: branch `g8-r6-r8-i4` (R6, R8, I4, the flaky `TestH2OffsetsWriterAndReader`), the stage-2 kit for L20c and `experiments/2026-12-04_client_shape.md`.

## Update, 2026-12-04 afternoon (earlier; the section above is newer)

Branch `aam-rclone-go` is at `85870eb` (`git rev-parse --short HEAD`). All gates pass at `d2112b3`: `tools/ci.ps1` (vet, livebox vet, 43 packages, govulncheck 0), `go test -tags sim ./internal/sim/... ./cmd/aamsim/...` and `go test -tags livebox ./internal/livebox/`. Commit `85870eb` came after `d2112b3` and is not covered by that gate run.

Fix and harness branches merged today, newest first (a selection: 52 merges (42 on the first-parent line) are dated 2026-12-04; `git log --merges --since='2026-12-04 00:00'` lists them all):

- `d2112b3` sim-honesty-f1-f8
- `3623446` fix-clock-pb
- `8d15e2b` sim-h1-h3-points
- `64af425` proof-p70-skipped
- `07b52e3` sim-h2-mono
- `1e60534` sim-h4-h6
- `2a72b62` fix-judge-openfiles
- `dbad99f` fix-audit-stop-running
- `c069ec2` fix-judge-renames
- `675a988` p224-p225-offnights
- `9014dba` p227-restart-notice
- `472337e` fix-restart-p219
- `91a08dd` l20-two-year
- `01e2b12` fix-pipeline-r1
- `70ece5e` fix-service-r4
- `08936d0` fix-platform-r3low
- `c774ad9` fix-clock-r2
- `40cb0e0` g7-crypto-bump
- `c9c0988` fix-store-growth
- `4e8d92d` p211-p212-fixes
- `9012a22` fix-upgrade-path

Every branch that the sections below call "not merged" is merged, except `scale-test` (running, P210) and `sim-skip-inert-windows` (parked).

**L20 stage 1** (lab days 1 to 14) ended at 11:27 box time. DONE. It ran before the harness fixes, so it is being rerun from day 1 as lane L20b (fresh folders, NAS folder `aam_sim_L20b`), commit `85870eb`. The stage 1 evidence is kept in `C:\aam_sim\L20` and `\\DESKTOP-N7II2M6\aam_nas\aam_sim_L20` (and `_evidence`).

**Scale test (P210)** runs on the box with local stand-ins only. The first NAS copy of 434,000 files (25.1 GB) took 89.7 min (about 95 files/s). Its quick check hashes at about 40 files/s on one HDD. Cloud steps start on 2026-12-05 from 08:00. Status: `E:\aam_scale\launcher\status.txt` (the smoke run's is `E:\aam_scale\smoke\launcher\status.txt`). Guide: `docs/experiments/SCALE_README.md` (branch `scale-test`).

**14-night real test:** night 1 is 2026-12-04 23:00. Morning check on 2026-12-05.

**Next:** see "Next steps" in `docs/archive/HANDOFF_2026-12-04.md`.

## Update, 2026-12-04 (P224, P225, P226 built; branch `p224-p225-offnights`, not merged)

P224: a missed or record-less weekly check night is caught up on the next night the backup runs (`verify.FullCheckDue`, new `FirstRow` input; `FullCheckRecord` history from the runner; a read error skips the catch-up). P225, P226 a and c: the morning check counts nights not attempted from due times and rows (`watchdog.OffNights`); one off night with the server really off sends no mail, 2 or more send one AAM-SYS-03 listing them, now critical (7-day reminder); notify no longer counts a late-queued MISSED budget row as a limited night. P73 proved by `TestP73BootAt0900AfterOffNightRunsNothingInTheDaytime` (no code change). The L20 calendar (unmerged branch) needs the rows listed in `reviews/2026-12-04_offnights_design_review.md`.

## Update, 2026-12-04 (fix-service-r4)

R4-4, R4-6, R4-7, R4-9, R4-11, R4-13 fixed on branch `fix-service-r4` (not merged); R4-10 no code change, documented in RUNBOOK; R4-15 not fixed (no small cross-process lock fits).

## Update, 2026-12-04 (end of day)

This section is the newest and wins over everything below. Branch `aam-rclone-go` at `3fc1b95`. Open findings are tracked in `reviews/FINDINGS_TRACKER.md`, the remaining work in `PLAN.md` section 0, decisions P199 to P217 in `DECISIONS.md`.

**Version 1 is not releasable yet. No release gate is met.** Feature freeze is in force (P217): only fixes and proofs from now on.

- 2026-12-04, branch `p227-restart-notice` (not merged): P227 built. The dashboard settings save says "takes effect after a restart" for the keys the service reads only at start (bucket, prefix, NAS path/user/wake/shutdown/retention) and links to Settings → Restart; a re-run installer that leaves the service running and changed `config.toml` says to restart from the dashboard. Message and report changes only.
- 2026-12-04, branch `fix-clock-r2` (not merged): R2-1 clock-ahead safety net wired into the scheduler tick, R2-2 no last-good save after an unconfirmed jump, R2-3 and R2-11 retention purge and DB-backup pruning gated on a clock confirmed by internet time, R2-6 corrupt `clock_state` resets to the zero state. R1-15 checked: a manual whole-drive cloud run still gets no deadline.
- 2026-12-04, branch `fix-restart-p219` (not merged): P219 restarts are normal. R4-14: the service accepts pre-shutdown and ends a running backup with the clean stop (rows ABANDONED `stop`, 30 s budget inside the 180 s Windows default). A run still RUNNING from an earlier boot (boot_id more than 120 s from the current one) is closed ABANDONED `reboot`, which the crash-loop count (AAM-RUN-05) ignores, and the normal retry is queued; two real crashes of one boot still raise AAM-RUN-05, and so do 4 crash and reboot cuts of one night together, which end its retries (P226 d). A boot_id that cannot be read counts as a crash.

### Running now

| What | State | Where to read |
|---|---|---|
| Real 14-night test (gate G4) on the trial box | Installed 07:40 with the release installer in silent mode. First backup SUCCESS to the NAS share and the bucket, 278 files each. First scheduled night: 2026-12-04 23:00. Nights run to about 2026-12-18. One upgrade around night 7 (P216) | `experiments/2026-12-04_trial_14night_deploy.md` (also the morning check and where the logs are) |
| Release checks (gate G7) | **Partly done.** `govulncheck`: 0 vulnerabilities in called code (GO-2026-5932 is in `golang.org/x/crypto` v0.58.0, symbol not called). Release binary has no lab or test code and ignores the lab settings: pass. Licences: all 27 release modules listed: pass. `go vet` and `go test`: pass, 42 packages, untagged only. Bump of `x/crypto` done in `40cb0e0` (since done; was "bump after the fix branches merge"). Open: regenerate the licences file after it, run the tagged vet | `reviews/FINDINGS_TRACKER.md` section 4 |

Details of the 14-night install:

| Item | Fact |
|---|---|
| Installer | `AAMBackupSetup-2.0.0.exe`, SHA-256 `9D76A5531561B90DEA78287FE3957AD6FFCFBAB8C120725FE9ABB6DFD23E4528`. First run of the real installer on any machine |
| Old install | Moved aside before the install: `C:\ProgramData\AAM_pre_v1_20261204`, `C:\Program Files\AAM Backup_pre_v1_20261204`. The NAS share root was cleared on the owner's request. The old `AamBackup` service registration was still there (Disabled) and the installer rewrote it, so this was not a clean-machine install |
| Doctor | At install: 28 pass, 3 warn, 1 fail (SMTP password not yet set), 2 skipped (deploy doc). Later the same day, after the Gmail app password was set: 31 pass, 0 fail (reported by the main session, after the deploy doc was written) |
| Mail | Gmail set; two test mails sent (reported by the main session). No alert or report mail has been due yet |
| Dashboard | Reachable from the development PC over HTTPS; admin login works |
| Bucket | Versioning on; lifecycle is `docs/gcs_lifecycle.json` (P205). Set up by us at install time, no program gate (P206) |
| Owner rule | Never delete logs or evidence on the trial box. Copies go to `C:\aam_trial_evidence` |

### Passed today

| What | Result | Evidence |
|---|---|---|
| L00d, 3 lab days, real NAS share | Ran all three days; recorded as passed. Night 2 NAS ended PARTIAL after the power cut: rclone partial leftovers, fixed as P202. Night 3 NAS was refused with AAM-DST-11 because the development PC's disk was below 5 GiB (correct behaviour) | `experiments/2026-12-04_l00c_trialbox.md`; merged `1f3b241` |
| L00e, 3 lab days, real NAS share, every event | All three days pass. `deny_file` was not exercised (the denied file had not changed), so P70 is still not shown in a lane. Harness fixed (`e821d38`) | same write-up |
| First silent install on Server 2016 | Exit 0; service, watchdog task, firewall rule, ACLs as expected | deploy doc; merged `ee583d4` |
| Run-time analysis | The long real time per lab day is the harness (real-speed windows around each event), not the product | `experiments/2026-12-04_run_time_analysis.md` |
| Code reviews 1 to 4 | No CRITICAL. 8 HIGH, 22 MEDIUM, 26 LOW | `reviews/2026-12-04_prod_review_*.md`, `reviews/FINDINGS_TRACKER.md` |

Lesson: the L00e raw results were purged before they were copied, so no per-step times exist for it. Copy evidence first. The owner's rule now covers it.

### HIGH findings of the reviews

| ID | Finding | State |
|---|---|---|
| R1-1 | A source holding only excluded files (an Office lock file) passes the empty-source guard; the sync empties the destination | merged `01e2b12` (`fix-pipeline-r1`) |
| R1-2 | The stall watchdog kills rclone while it hashes one very large file | merged `01e2b12` (`fix-pipeline-r1`) |
| R1-3 | The worker spins for ever when the database cannot be written | merged `01e2b12` (`fix-pipeline-r1`) |
| R3-1 | A busy database is treated as corrupt and moved aside | merged `c9c0988` (`fix-store-growth`) |
| R4-1, R4-2 (and R4-5, MEDIUM) | Upgrade path: a failed upgrade leaves the service stopped; upgrade and rollback refuse a stopped service; a second upgrade destroys the good `.prev` | merged `9012a22` (`fix-upgrade-path`) |
| R2-1 | The clock-ahead safety net is not wired (old R3) | merged `c774ad9` (`fix-clock-r2`) |
| R4-3 | Destination settings need a restart to take effect (old R7) | waived (P227) |

### In flight (branches; the state column is the latest)

| Branch | Work | State |
|---|---|---|
| `l20-two-year` | The combined two-year lane L20 (P204, gate G3). Plan: a 14-day stage first, then extend to 731 lab days. Runs detached with an overseer. It holds at 22:30 until the real 23:00 runs end, so it never competes with the 14-night test. Evidence is copied to `\\DESKTOP-N7II2M6\aam_nas\aam_sim_L20_evidence` and never cleaned up. Its notes are in `experiments/L20_README.md` (written, since done) | merged `91a08dd`; stage-1 rerun as lane L20b running on the box, see `L20_README.md` |
| `p211-p212-fixes` | P211 to P215: stale AAM Backup services removed at install, small mail and status fixes, default year mode, whole-year restore, budget from the actual start | merged into `aam-rclone-go` 2026-12-04 |
| `fix-pipeline-r1` | R1-1 to R1-9 | merged `01e2b12` (since done: was "opened, no commit yet") |
| `fix-upgrade-path` | R4-1, R4-2, R4-5 | merged `9012a22` |
| `fix-store-growth` | R3-1 to R3-9 | merged `c9c0988` (since done: was "opened, no commit yet") |
| `fix-clock-r2` | R2-1 to R2-5, clock and year fixes | merged `c774ad9` (since done: was "held until P215 merges") |

### Next

The ordered list is `PLAN.md` section 0. In short: merge the review fixes; upgrade the 14-night install around night 7 with the build that has P211 to P215 (first upgrade over a running service, G6); run L20 (14-day stage, then two years); scale test (P210); restore and hand-first-upload trials; lanes L00, L01, L02 at full length; release checks; domain-controller test (P209); client prerequisites; client install. Front-end work runs in parallel on the `ui` branch.

### Still not shown

Wizard install, upgrade, rollback and uninstall on a machine. Watchdog behaviour (proof 15). Any restore. The hand first upload and adopt. Scale (the largest run is 278 files). A denied file in a lane (P70). Weekly full check and repair on the real destinations. NAS wake and shutdown. A domain controller. A restart of the server (P143 forbids it on the trial box).

## Update, 2026-12-04 (P211 to P215 built)

Branch `p211-p212-fixes` (not merged): P211 stale-service removal with the "proven AAM Backup" rule; P212 mail subject names the destination (DEL-01), no "tonight" in mail text, no whole-drive line in year mode, unbacked-up old years not shown as "backup kept", `aam status` per destination; P213 `source_mode` defaults to `fy`; P214 restore is a whole year folder only; P215 the run deadline is counted from the actual start (never past 06:00), set by the runner. Gates run on this branch only; nothing was tried on the trial box.

## Update, 2026-12-04 (later): readiness audit at `826fbac`

**Superseded in part by the end-of-day section above.** Stale lines here: the L00d and L00e work is merged (`1f3b241`) and L00e passed; the silent installer has run on the trial box; the product has used the real bucket (prefix `v2trial/`); the old install was moved aside; the versioning gate is replaced by P206; CAP-1 and VER-1 are waived (P207, P208); the `source_mode` default and the restore scope are decided (P213, P214; in fix). The open-findings line is replaced by `reviews/FINDINGS_TRACKER.md`.

When written, this section was newer than everything below, including the other 2026-12-04 update. The full audit, the release gates and the ordered gap list are in `V1_READINESS.md`.

**Suite.** On a fresh worktree at `826fbac` (development PC, Go 1.27.4): `go build ./...`, `go vet ./...`, `go vet -tags livebox ./internal/livebox/ ./internal/app/` and `go test -timeout 12m ./...` all pass (42 packages). The real-rclone tests were skipped there (`rclone.exe` is not in git, `AAM_TEST_RCLONE` not set). `govulncheck` is not installed, so it did not run. The line-end failure of `TestRPT017_WeeklyHTMLGolden` described in section 0 did not occur on this checkout.

**Now true, against the older text below:**

| Older statement | State now | Evidence |
|---|---|---|
| "Nothing was tested against a real NAS ... or installed service" | The real composed service (lab build) ran on the trial box with real rclone and real snapshots: L00c (stand-in NAS, 1 day) and L00d (real SMB share `aam_nas`, 3 lab days, 21 to 39 judged files). The cloud was a local stand-in folder. | `experiments/2026-12-04_l00c_trialbox.md`; the L00d write-up is on branch `l00e-rerun` (`02880c5`), not merged |
| Clock verdict "not wired" | Wired: one read-only rule on every server (P188) | `cf88be1`, `c9b15bf`; seen in L00d (AAM-CLK-03 and RESOLVED) |
| "Whether P185 and P186 are in the code is not recorded" | Both built | `3ca1c1b`, `core/fy/finalcheck_test.go`, `core/runner/final_fullcheck_test.go` |
| Section 0: year handling, weekly check and repair, mail and reports "not started" | Built and merged; not proven on the trial box | `V1_READINESS.md` section 2 |
| Section 0: demo lane L00 "not started" | Only 3-day cuts ran (L00c, L00d; L00e running). L00 at 14 days has not run | as above |
| Section 0: installer "built, not run" | Still true. Merged (`0b51b83`). Never run on a machine | `RUNBOOK.md` section 6 |
| Section 1: watchdog "built but not working" (R1, R2) | Rewritten and wired to the Windows interface and the secrets. Never run on the trial box | `94dcdf4`, `a4f4dce`, `cli/cmd_watchdog.go` |
| Section 1: "manual-only or off per target: missing" | Built (values provisional, P180) | `da4bcda`, `0d36e31` |
| Section 2: no VSS; limited service account | Snapshots used; service runs as Local System | `a4f4dce`, `8488aff` |
| Section 2: service recovery repeats for ever | Fourth action is "none" | `setup/service.go` |
| Section 2: warnings mailed (C1) | Merged | `80ed7aa` |
| Section 2: large deletions held | Applied and mailed (P43, P164) | `ed203bf`, `12094fa` |
| Section 2: cloud daily check sizes only; `--modify-window 2s` | Both gone: the copied files are compared by hash; no `--modify-window` | `rclone/argv.go` |
| Section 2: fixes "on branch" (`mail-c1`, `fy-resolution`, `installer-wizard`) | All merged | `80ed7aa`, `71c1a12`, `0b51b83` |
| R4, R5, A1, A2, A8 | Fixed, each with a named test | `V1_READINESS.md` section 3 |
| Section 4: "NAS backup end to end against a real remote NAS" not proven; error 1312 | Connect and backup as Local System to a real remote share worked; 1312 not seen. Wake and shutdown still unproven | L00c probe, L00d |

**Found on the trial box and fixed:** rclone partial files left on the NAS after a kill broke the next sync (P202, `3fdbabf`, `experiments/2026-12-04_partial_leftovers.md`); `set-secret` with a byte-order mark (`f12c1ce`); flags after positional arguments (`b2c24dc`); harness-only: a fresh loopback address refuses SMB logins until warmed (`8cdc24d`).

**Still open findings (G8).** R3 (clock-ahead rules not wired; only the "queue nothing while wrong" rule protects), R6, R7, R8, I2 to I4, B2, B4 to B11, A4, A5, A7, A10, A11 have no closing test on record. Several are probably fixed by the rewrites; none is closed by the rule "a test that fails on the old code". See gap 21 in `V1_READINESS.md`.

**New gaps found by this audit (not in the tables below):**

- No release gate (G1 to G8) is met.
- The product has never used the real bucket. Nothing blocks a cloud run when bucket versioning is off, although P121 says so.
- No 80% NAS warning (CAP-1) and no verification setting (VER-1) exist in the code.
- An answers file without `source_mode` installs whole-drive mode (`setup/answers.go`), the unproven mode.
- The uninstaller keeps `%ProgramData%\AAM`; the installer ships a Restore shortcut although restore is out of scope (P20, B1).
- Scenario files exist only for L00, L00c, L00d, L01 and L02.
- Largest data ever run: tens of files per destination in the write-ups (the plan allows about 2 GB, P200). The trial box has long paths enabled; the first client has them disabled.
- The old install on the trial box has the same service name, task and `C:\ProgramData\AAM\config.toml` as a v2 release build, so the v2 installer would treat the box as an upgrade (`V1_READINESS.md` section 7, item 18).

## Update, 2026-12-04: decisions P164 to P186 and how they reach the documents

Sections 0 to 4 below were written on 2026-12-03 and describe the code as reviewed then. Where a later decision changes the wanted behaviour, the decision wins (`DECISIONS.md`); the current build state is in `PROGRESS.md` and `git log`. Points that matter when reading the tables below:

- **Clock (P166, P171):** the wanted design is trust the Windows clock, saved last known good time, jump check, 5 minute internet tolerance, a Windows sync when in doubt on a server that is not a domain controller, pause and mail only when still wrong; on a domain controller never change or resync the time, mail over 5 minutes off, pause only behind the last good time or over 1 hour off. Offline with nothing wrong the backup runs. The pure verdict and the read-only time reader exist (`core/schedule/clock.go`, `winsys/timesvc.go`) but are **not wired** into the scheduler and runner; the older pause (commit 4832856) is still what runs. `ARCHITECTURE.md` section 11 describes the design.
- **Years (P181, P182, P84, P184, P185, P186):** the next year activates on 1 January (default `01-01`; a config saved earlier with `12-31` keeps it). The old year's last chance ends 06:00 on the morning after the deadline. An unfinished final full comparison leaves the year open without a failure mail (P186); an empty old year is held with a mail (P185). Whether P185 and P186 are in the code is not recorded here: check `core/fy` and `core/runner` before relying on it.
- **Mail (P164):** one mail per fault, one when resolved, a 7-day reminder for critical faults only. `PROGRESS.md` records the large-deletion mail as "one mail per night it happens"; P164 text says one mail, retried until sent (the two differ; not settled by the decisions).
- **rclone (P174):** `--check-first` removed; `--track-renames` on the cloud as on the NAS.
- **Snapshot lost (P175):** the pass is retried once from the live drive (built). The shadow-storage placement at install is a manual administrator step (`RUNBOOK.md`).
- **Odd names (P159, P184):** skipped and mailed once per year folder; the weekly check skips them (built).
- **Destination off (P165, P183):** built in part (`PROGRESS.md` item 6); the rest, and the dashboard side, are in `UI.md` rows 18 and 45.

## 0. Build progress (`archive/PLAN_2026-12-03_draft.md`)

The build started on 2026-12-03 (P122). Baseline before any change: `go build`, `go vet` and `go test ./...` passed in `v2/`. Finished pieces are committed and pushed as they are verified. Sections 1 to 4 describe the code as reviewed and are updated as each phase is checked.

| Phase | Part | State on 2026-12-03 (night) |
|---|---|---|
| Done | Fix-ups: fresh-checkout line endings, old simulator compiles again, doctor reads the heartbeat (A8), watchdog mail texts | Pushed, `04d6328` |
| Done | rclone rules, phase B part 1: log evidence, rerun rule, exclude list, deletion counts | Pushed, `1747a21` |
| Done | Review report of phase A and the watchdog (`reviews/2026-12-03_phaseA_watchdog_review.md`) | Pushed, `5b86ae3` |
| Done | Snapshot layer; watchdog review fixes A to L and N (M skipped under P148) | Pushed, `a4f4dce` |
| In progress | Run pipeline, phase B part 2: `core/runner`, flow trace, skipped-paths record | Running |
| In progress | Harness H3: actors, time server, controller | Running |
| In progress | Trial-box rclone flag experiments | Running |
| Not started | Trial-box validation of the pipeline | |
| Not started | Lab settings in the product (H2) | |
| Not started | Demo lane L00 | |
| Not started | Year handling | |
| Not started | Weekly check and repair | |
| Not started | Mail and reports | |
| Built, not run | Installer | 2026-12-04, branch `installer-wizard`: wizard writes the answers file and runs `aam install`; upgrades stage the new files; `build.ps1 -Installer` (RUNBOOK s6). Compiles; not yet run on a machine. |
| Not started | `aam survey` | |
| Not started | Lanes, soak, release gates | |

Earlier work (committed before today's pushes): phase A removals and SKIPPED_FILES (`8f7cf73`), Local System service (`8488aff`), watchdog rewrite (`94dcdf4`), pure rules for the night window and year folder names (`19a0623`), harness H1 (`4514be6`). Proofs 4, 8, 13 are done on local folders; Proofs 2 and 11 on the trial box are not started.

**Known follow-ups:**

- A third heartbeat reader in `web/h_health.go` (it should follow the same freshness rule as the watchdog, P152).
- `min_reader_version` is not raised for migration 004.
- The AAM-SVC-01 text only roughly fits a stuck start.

**The tree is between designs until phase B is wired in:** deletions are applied with no large-deletion mail; a run with locked files still skips all its deletions; first upload has no speed limit. It is a base to build on, not an installable product.

Committed so far: pure rules (`19a0623`), Local System service (`8488aff`). Both were checked alone on a clean checkout: build, vet and the full suite.

**Found by the harness (to settle on the trial box):** a Tally-style program that writes in place through an exclusive handle left the folder listing showing the old size, so rclone saw nothing to copy and logged nothing; the destination kept the old content. Cause not established. Open question: does a VSS snapshot show the new content? Until tested, "Tally open at midnight is copied from the snapshot" (SC-03) is not established.

**The development PC's `C:` drive is 99% full (2.5 GB free on 2026-12-03).** The full demo size cannot run here, and one agent filled the disk for about a minute at 17:56, which may have failed other agents' builds at that moment. Lab data goes to the trial box's `E:` and `F:`. This also limits using this PC as the NAS destination (P146) until space is freed.

**Found while checking (new, not from the review):** on a fresh Windows checkout with `core.autocrlf=true`, `TestRPT017_WeeklyHTMLGolden` in `internal/report` fails, because the report text is produced with CRLF line ends while the golden file has LF. It passes in the long-lived working tree. It is not caused by the build work. To fix in phase A's review round: pin the report templates and golden files to LF in `.gitattributes`, and make the test independent of the checkout's line ends. Until then a fresh clone does not pass the suite.

## 1. What exists

| Area | State |
|---|---|
| NAS and cloud backup with rclone 1.76.0, scheduled and manual runs, catch-up, retry, crash recovery | Built |
| After-backup check (cloud: sizes only; NAS: checksums of copied files) and weekly full audit | Built, see R4 |
| Weekly and monthly reports, mailed and downloadable | Built, see R8 |
| Financial-year folders, overlap, retirement, April deadline | Built, see R5 |
| Dashboard, settings, decisions | Built, see R7 and A9 |
| Restore (NAS by copy, cloud by `aam restore`, current versions only) | Built, see A10 |
| Safety guards: mass deletion, empty source, unknown destination | Built |
| Watchdog | Built but not working, see R1 and R2 |
| Installer, upgrade, rollback | Not usable, see I1 to I6 |
| Manual-only or off per target | Missing |
| "Send report now" | Missing |

## 2. Gaps against decisions

| Gap | Decision |
|---|---|
| Older cloud copies depend on bucket versioning and lifecycle settings made by hand; the program does not enforce them. | P24 |
| `healthcheck_url` is empty by default and the watchdog does not work, so a stopped or powered-off server may tell nobody. | P8, P27 |
| The overdue alert fires only after 24 hours plus the maximum run hours plus 2 hours without a good run, about 30 hours or more. The period is fixed at 24 hours whatever the schedule (`internal/watchdog/overdue.go:32`, `watchdog.go:252`; checked). | P8 |
| Windows service recovery restarts the service every 15 minutes for ever after the third failure. Microsoft documents that the last action repeats (`internal/setup/service.go:23`; checked). The watchdog also allows 3 starts per rolling hour (`internal/watchdog/watchdog.go:61`). | P94 |
| Warnings are still mailed. Fixed on branch `mail-c1` (not merged): per-code policy `faults.Mailed` (`core/faults/mailpolicy.go`); warnings are recorded and shown, not mailed. | C1 |
| No VSS snapshot; the service runs as a limited account, not Local System. | P51, P52 |
| On the NAS, a changed file that is locked or denied leaves the main folder (moved to `_versions`) before the new copy can be read. Confirmed on the trial box (`experiments/2026-12-03_locks_vss.md`, A1). | P46 |
| Same test: while any file is unreadable, no deletions are applied, so the copy stops matching the source. | P30, P43 |
| A run's time budget counts from its scheduled time, so waiting in the queue can turn it into MISSED. | P53 |
| Large deletions are held for approval instead of applied and reported. | P43 |
| Only shared admin and viewer passwords; no per-person login. | P44 |
| A wrong clock does not pause backups. (Superseded in design by P166 and P171; the new verdict is not wired yet.) | P29, P166, P171 |
| No manual-only setting. | C3 |
| Old NAS versions are purged when the clock cannot be checked, so a forward date jump could delete all of them (code read, `internal/nas/versions.go:136`; not run). | P55, P166 |
| Locked files give a PARTIAL run and the older NAS copy leaves the live folder into `_versions`, where the 90-day purge applies. | P26 |
| Fixed 2026-12-04 (branch `fy-resolution`): year folders are resolved by name in any small variation (`fy.PlanPass`); the destination name is fixed at the first copy (P117); a backed-up year whose folder is gone stops with AAM-FY-05 and is never recreated (P78, P191); two folders for one year stop with AAM-FY-06 (P192). Tests: `core/runner/p182_names_test.go` (2 January, `Archive`, `FY 26-27`, `FY 27-28`, NAS and cloud). Not run on the trial box yet. | P17, P78, P115, P116, P117, P182, P191, P192 |
| Fixed 2026-12-04 (branch `installer-wizard`): the installer script's file paths are corrected and it compiles (`build.ps1 -Installer`). Not run yet. | C6 |
| Fixed 2026-12-04 (branch `installer-wizard`): on an upgrade the installer stages the new files in its temporary folder and the installed `aam.exe install --upgrade` stops the service before swapping them. Not run yet. | C6 |
| The daily cloud check compares sizes only (`internal/rclone/argv.go:333`; checked). | P18 |
| All rclone commands use `--modify-window 2s` (`internal/rclone/argv.go:120`), which can hide a same-size change made within 2 seconds. | CORE-5 |
| `go.mod` marks direct imports (`x/sys`, `go-mail`, `go-toml`, `maroto`, `sqlite`) as `// indirect` (checked). | — |

## 3. Review findings

### Most serious

| ID | Finding | Where | Confidence |
|---|---|---|---|
| R1 | `aam watchdog` is started without the Windows interface, so it never restarts or kills a dead or hung service. | `internal/cli/cmd_watchdog.go:25`, `internal/watchdog/watchdog.go:133` | Checked |
| R2 | The watchdog's notifier has no secrets, so its alerts are never mailed. A failed service start raises nothing. | `internal/watchdog/watchdog.go:216`, `:150` | Checked |
| R3 | After the clock has been ahead and is corrected, scheduled jobs stop silently until real time catches up. | `internal/core/sched/tick.go:264` | Checked |
| R4 | The weekly audit reports VERIFIED without comparing when the last *good* backup had nothing to copy, even if later backups failed. | `internal/core/audit/audit.go:263` | Checked |
| R5 | A copy-only run with locked files can retire the old financial year. | `internal/core/runner/runner.go:723`, `fystate.go:34` | Checked |
| R6 | One source folder that cannot be listed fails the dry run, so nothing is copied. | `internal/core/runner/measure.go:715` | Reported |
| R7 | Changed bucket, share and other destination settings do not reach the running service until a restart, although the page says saved. | `internal/app/app.go:129`, `internal/web/h_settings.go:549` | Checked |
| R8 | A report can show PROTECTED for a week with missed nights, because a gap is dated at its first night. | `internal/core/runner/occurrence.go:309`, `internal/report/run.go` | Reported |

### Install and upgrade

| ID | Finding | Where | Confidence |
|---|---|---|---|
| I1 | The installer passes the install folder as the new-binaries folder, so every upgrade fails after stopping the service. The fresh-install step passes no answers file. | `installer/aam.iss:37`, `internal/setup/upgrade.go:209` | Fixed in the script 2026-12-04 (branch `installer-wizard`: staging folder as `--new-bin`, wizard answers file); not run yet |
| I2 | A failed upgrade does not restart the service or restore the old binary. | `internal/setup/upgrade.go:264` | Reported |
| I3 | Rollback and upgrade abort when the service is already stopped. | `internal/winsys/service_windows.go:234` | Reported |
| I4 | Upgrade does not wait for a running backup or run the follow-up check. | `internal/cli/cmd_install.go:28` | Reported |
| I5 | Upgrade overwrites a custom service account. | `internal/setup/upgrade.go:264` | Reported |
| I6 | The service path may be written unquoted; a source-parent permission is inherited by subfolders. | `internal/winsys`, `internal/setup` | Reported |

### Backup behaviour

| ID | Finding | Where | Confidence |
|---|---|---|---|
| B1 | NAS restore is likely to hang when `nas.path` is a bare share (`\\host\share`). | `internal/rclone/argv.go:402` | Code checked; hang not reproduced |
| B2 | File and folder names in error text select the cloud fault code (a folder named `Billing` reads as a billing fault). | `internal/rclone/transport.go:44` | Reported |
| B3 | `$Recycle.Bin` is not excluded when its letter case differs. The recycle bin names are also missing from the empty-source ignore list. | `internal/rclone/argv.go:45`, `internal/core/runner/measure.go:37` | Reported |
| B4 | A source or year folder that is a junction is reported unreadable. | `internal/source/walk.go:46` | Reported |
| B5 | Unreadable subfolders can produce a successful "nothing to back up". | `internal/core/runner/measure.go:664` | Reported |
| B6 | Guard inputs read as "fine" when a database read fails. | `internal/core/runner/measure.go:452`, `:123`, `:146` | Reported |
| B7 | Stopping the service during early phases records a crash. | `internal/core/runner/runner.go:565` | Reported |
| B8 | The worker retries with no delay when a run cannot be started. | `internal/core/runner/runner.go:190` | Reported |
| B9 | A failed `copied.txt` write still allows SUCCESS. | `internal/core/runner/runner.go:683` | Reported |
| B10 | A failed final write leaves a run RUNNING until restart. | `internal/core/runner/terminal.go:35` | Reported, plausible |
| B11 | A running run can be reported as superseded. | `internal/core/runner/occurrence.go:327` | Reported, plausible |
| B12 | System tools are started by bare name; a stray `rclone.conf` would be read. | `internal/winsys/systool_windows.go:25`, `internal/rclone/exec.go` | Reported, plausible |

### Alerts, dashboard, diagnostics

| ID | Finding | Where | Confidence |
|---|---|---|---|
| A1 | Old crash alerts are mailed again after every restart. Confirmed by test, fixed on branch `mail-c1`: the sweep raises an older abandoned row only when its run end is not on record. | `internal/core/runner/sweep.go:48` | Fixed (branch) |
| A2 | Failed reminders are retried about every minute. Fixed on branch `mail-c1`: 30-minute cooldown after a failed attempt. | `internal/notify/notify.go:1043` | Fixed (branch) |
| A3 | The same alert can be mailed twice. | `internal/notify/notify.go:341`, `:862` | Reported |
| A4 | A lost report or one-off warning is never retried. | `internal/core/runner/maintrow.go:77` | Reported |
| A5 | After an SMTP password change the fallback mail still uses the old one. | `internal/web/h_secrets.go:113` | Reported |
| A6 | Locked files send one mail per file with no limit. | `internal/notify/locked_io.go:136` | Reported |
| A7 | `last_good_alerts.json` is not access-restricted. | `internal/notify/lastgood.go:93` | Reported |
| A8 | `aam doctor` cannot read the real heartbeat file, so it never flags a hung service. | `internal/doctor/checks_service.go:126` | Reported, reproduced |
| A9 | In whole-drive mode the status page always says "Action needed"; in year mode an extra whole-drive row appears. | `internal/web/view.go:106` | Checked |
| A10 | `support-bundle --no-filenames` still includes client file names. | `internal/support/bundle.go:207`, `:702` | Reported |
| A11 | Unauthenticated requests can probably tie up memory and block login. | `internal/web/server.go`, `login.go:81` | Reported, plausible |
| A12 | HTML reports lose their styling in the dashboard. | `internal/web/h_report_download.go:66` | Reported |

## 4. Not proven in real conditions

No record found that these passed:

- NAS backup end to end against a real remote NAS (an unresolved Windows error 1312 was seen on the test server).
- Wake-on-LAN and NAS shutdown on real hardware.
- Reading files the service account is denied. On the trial box rclone as SYSTEM failed on a deny-read file where `robocopy /B` worked (experiment A9). In that test the backup privilege was disabled in the starting process, so whether an enabled privilege lets rclone read such files is **not settled**; trial-box experiment E17 tests it.
- Installer on a clean machine; upgrade then rollback.
- Code signing.
- Real Gmail delivery of reports.
- Cloud restore with real rclone and a real bucket.
- A two-week unattended run.
- A real April rollover (simulated only).

`internal/rclone/locked_proof_windows_test.go` passes when `AAM_TEST_RCLONE` is set (it passes since `64af425`; see `archive/LOCKED_FILES_PROOF.md`).
