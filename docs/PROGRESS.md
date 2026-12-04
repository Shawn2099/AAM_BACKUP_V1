# Build progress and hand-over (updated 2026-12-03, late)

> **Superseded.** This file is no longer the resume point. The current state is the top section of `docs/STATUS.md` and section 0 of `docs/PLAN.md`. The content below is kept as history.

This file is the place to resume from if the session ends. Branch `aam-rclone-go`, all commits pushed. Target: Windows Server 2016 only for version 1. Decisions are in `DECISIONS.md` (through P157), the design in `ARCHITECTURE.md` (draft 7 marks), the plan in `PLAN.md`, the simulation in `SIMULATION.md` and `HARNESS.md`, UI work deferred to `UI.md` (rows 1 to 42).

## Latest state (2026-12-03, second session). This section overrides the older sections below

Pushed on `aam-rclone-go` (verified: build, vet, livebox vet, full `go test -timeout 8m ./...`, 41 packages):

| Piece | Where |
|---|---|
| One mail per fault, resolve mail, 7-day reminder for critical only; large deletion one mail per night it happens (P164) | `notify` |
| AAM-CHK-01 closes only on a later clean full check | `core/status/closes.go`, `notify.go` passes the fault code |
| Destination off / manual-only, weekly report: off since, 14 days unchecked, open faults (P165). Values `manual`/`off` provisional (P180) | `core/schedule/mode.go`, `config/destmode.go`, `sched`, `runner`, `report`, `watchdog` |
| Clock verdict for version 1 (P188: one read-only rule on every server; never changes the time). Wired on branch `clock-wiring` (not merged): `core/clockwatch` shared by `sched`, `runner`, `maint`; offline runs; pause and one critical mail (AAM-CLK-03) only when behind the last known good time or more than 1 h off internet time; 5 to 59 min off runs with no mail; certificate-date error = clock far off; 10-minute rule replaced | `core/schedule/clock.go`, `core/clockwatch`, `clockcheck/check.go` |
| Doctor checks: time source, shadow storage placement and free space, AD database and SYSVOL not inside the source | `doctor/checks_host.go`, `winsys/adpaths*.go`, `winsys/disk*.go` |
| rclone: `--check-first` removed; `--track-renames` on GCS too (P174) | `rclone/argv.go` |
| Research and experiments: domain controller, VSS writers (ClientAccessible = "No writers"), track-renames local and GCS | `research/2026-12-03_domain_controller.md`, `experiments/2026-12-03_*` |
| Read-only follow-up survey for the client (P172) | `tools/survey/aam_survey2.ps1` |

Decisions this session: P171 to P180.

Running or next, in order:

1. Harness install hook (agent on a worktree branch) then the 3-day cut of L00 on the trial box with the real lab build.
2. Flag tuning on the trial box, NAS side running (`experiments/2026-12-03_flags_tuning_nas.md`); GCS side next (fast-list memory, transfers, buffer size, `--gcs-bucket-policy-only`). Candidates from research: NAS `--transfers 2`, `--multi-thread-streams 0`; GCS `--transfers 3`, `--buffer-size 16M`. Keep the `hash` rename strategy.
3. Wire the clock verdict into `sched`/`runner`: built on branch `clock-wiring` to P188, to review and merge. Build-lead choices there: a pause ends only on internet time agreeing (or, for "behind last good", the clock no longer behind); purge, self-repair and year steps keep needing a confirmed clock. Still open: queued rows of a paused run end MISSED at their budget deadline (due + max hours), not at 06:00 (ARCHITECTURE s3 d6); the 06:00 window end and "budget from actual start" are not built yet.
4. P175: retry a pass once from the live drive when the snapshot is lost.
5. P159: names ending in a dot or space are skipped and listed in one mail.
6. P165 leftovers, decided as P183: built on branch `dest-off-leftovers` (not merged). At switch-off one mail AAM-DST-14 lists the destination's open faults (`sched/destoff.go`, `notify/destoff.go`; retried every 30 minutes until sent; no first mail or 7-day reminder for an off destination's faults); dashboard prompt P8 and decision `close_off_faults` (web and `aam decide`, word CLOSE) close them with note `dest_off_approved`, no RESOLVED mail; a QUEUED backup or Verify now of an off destination ends MISSED `dest_off` without running or mailing (`runner/destoff.go`), and such rows are left out of the hero colours, the 30-night strip and the report's nights and exceptions (`status.EndedDestOff`); the dashboard shows the off destination grey, "Off since <date>", outside the overall answer; the monthly report already shared the weekly lines (test added). Names `dest_off`, `close_off_faults`, AAM-DST-14 are provisional (P180).
7. Wording and settings standardisation discussion with the owner (P180).
8. Once, `go test ./...` hung in `internal/rclone` (process idle 9 minutes, passed alone in 2 s and in the next full run). Watch for a flaky test; always run with `-timeout`.

## Working rules (owner)

- The main session plans, orchestrates and verifies. Opus and Sonnet agents build; Sonnet and Haiku agents run experiments. Tasks are split small (15 to 45 minutes), four or five agents at a time, at most two on the trial box.
- Each piece is verified by the main session (`go build ./...`, `go vet ./...`, tests of the touched packages, real-rclone suite where relevant), then committed by file name and pushed.
- Trial box `innoviztawinserver2016`: full freedom, but never restart or shut down it or the development PC. Old `AamBackup` service may be stopped if needed.
- Never send wake or shutdown to the development PC. Small uploads only to the bucket.
- The SMTP password and the GCS key never go into the repo, documents or chat (P150). `docs/experiments/2026-12-03_existing_install_survey.md` stays uncommitted.
- Only snapshots the program recorded are ever deleted (P151).

## Done and pushed (newest first)

| Commit | Piece |
|---|---|
| `017eb64` | Harness H2: the product honours the lab settings file in `testseams` builds only (`internal/lab`); release build proven to ignore it |
| `a387c7b` | Clock pause mail texts; "Verify now" does not run on an unconfirmed clock; reports and incident closing count the in-run full check; livebox expects no scheduled audit rows |
| `ce4e501` | Run pipeline proven with real VSS on the trial box (report in `experiments/2026-12-03_pipeline_real_vss_trialbox.md`) |
| `4832856` | Phase C: time share between years, alternating year order, clock pause (rows stay queued, retried every 5 minutes), retry of an unfinished full check (P120) |
| `23cdf7a` | Weekly audit job no longer scheduled; "Verify now" reads its own snapshot; `verify.FullCheckDue` |
| `42385be` | Harness H3: actors, time and mail stand-ins, NAS actor, controller, cleanup ledger; dry 3-day cut ran on the trial box |
| `ed203bf` | Mail for large deletion (AAM-DEL-01), changed source drive (AAM-SRC-05), no snapshot for 3 nights (AAM-SNP-01), skipped files for 3 nights (AAM-LCK-01, one mail per run) |
| `8440189` | Phase B part 2: new run pipeline in `core/runner`, flow trace (`flowtrace`), skipped-paths record (migration 005) |
| `ec4f7f4` | Documents: P152 to P157, architecture, status table |
| `a4f4dce` | Snapshot layer (`winsys` VSS, `core/snap`, migration 003); watchdog review fixes A to L and N (migration 004) |
| `1747a21` | Phase B part 1: rclone log evidence, rerun rule, exclude list, deletion counts |
| `04d6328` | Fix-ups: line endings, livebox build, doctor heartbeat, watchdog mail texts |

All four agents below were told to wrap up at 20:45 on 2026-12-03 because the session limit was near: leave the tree building, clean the trial box, report. Check the trial box for leftovers before new work (`aam_lab_*` and `aam_piperoot_exp` tasks, `E:am_lab`, `C:am_lab`, `aam_sim` folders, shadow copies).

## In progress when this was written (work is uncommitted in the tree)

| Task | Files it owns | State |
|---|---|---|
| Whole-drive source fix: rclone cannot list the root of a snapshot device path, so a source such as `E:\` fails in the sync. Agent is testing a link or device alias on the trial box and fixing it in the snapshot layer | `winsys/snapshot_alias*.go`, `winsys/dosdevice_*.go`, `winsys/snapshot*.go`, `core/snap/snap.go`, `core/snap/alias_test.go`, `core/runner` read path | Running |
| Harness install hook: `aamsim run` installs and drives the real lab build (was stand-in only); then a 3-day cut of L00 on the trial box with the real product. Told to wrap up before any box work | `cmd/aamsim*`, `internal/sim/*`, small changes in `setup`, `cli` | Wrapping up |
| Flag experiments E1 to E14 subset, E16 (Tally-style write), E17 (backup privilege) on the trial box | `docs/experiments/scripts/flags/*`, report `docs/experiments/2026-12-03_rclone_flags_trialbox.md` | Running |
| Scheduler after a forward clock jump; AAM-CHK-01 must close only on a clean check | `core/sched`, `core/schedule`, `core/status`, `core/faults`, `notify` tests | Running |

To resume after a break: run `git status`, build and test from `v2/`. If the tree builds and tests pass, the uncommitted work of a finished agent can be reviewed and committed by the file groups above. If a group does not build, finish or revert that group only.

## Next, in order

1. Verify and commit the four tasks above.
2. Install hook in the harness for the real lab build (after H2), then the demo lane L00 on the trial box: 500 files of 1 to 5 MB, 14 lab days, 4 staff, expected against actual report.
3. Remaining clock items: a certificate-date error from the time check counts as a wrong clock (`clockcheck/check.go` `fetchDate`); the "clock is back" mail; the runner raises AAM-CLK-03 without its variables; on a clock that cannot be checked the NAS is woken before "Verify now" is refused.
4. Remaining phases, one small task per package: year handling (final pass, retire, year folder problems), mail and reports round, installer and upgrade, `aam survey`.
5. Lanes by group on the trial box (demo, outages, NAS off, clock faults, two-year variants), then the soak and release gates G1 to G8 in `ACCEPTANCE.md`.
6. Decide rclone flags from the experiments (`--check-first`, `--max-backlog`, track-renames) and write them into `ARCHITECTURE.md`.

## Known open points

- Snapshot lost mid-run ends FAILED with reason `snapshot_lost` and no rerun (seen on the trial box).
- `min_reader_version` was not raised for migration 004; an older binary in a rollback would wipe mail claims.
- AAM-SVC-01 text only roughly fits a service stuck while starting.
- Third heartbeat reader in `web/h_health.go`.
- Stopping the runner just after an audit row ends can lose its incident.
- Trace gaps: S0 (scheduler) and W1 to W4 (watchdog) are not written; trace files have no retention.
- Whole-drive mode: a test-write file whose delete failed sits inside the synced tree.
- Harness: login clash on the NAS could not be produced (error 1312); operator actor never run against a real dashboard.
- Build-lead choices the owner may overrule: P152 to P157; 3 nights without a snapshot before a critical mail; 5 minute recheck during a clock pause; "Verify now" refused on an unconfirmed clock; support list as config key `notifications.support`.
- From the client for final acceptance: the real NAS for wake and shutdown, server facts through the survey, a Tally installation or sample data.

## Harness install hook: not built, what it needs (from reading the code, 2026-12-03)

No file was changed and nothing was done on the trial box for this task.

- Product change in `setup`: add the NAS fields to `setup.Answers` (`answers.go`): path, user name, password, schedule, max hours, wake MAC and broadcast, shutdown after backup. Today an answers file cannot set up a NAS.
- Cleanup ledger: accept the lab service, the watchdog task, the dashboard firewall rule and the event source. The ledger guard accepts only names starting with `aam_sim_`; the product names them `AamLab...` and `AAM Lab Dashboard ...`.
- Bucket key: `set-secret` checks the key looks like a service-account key, so the harness must generate a fake one in that shape (never a real key).
- Install: run `aam install`, `set-secret` and `set-password` with `AAM_LAB_FILE` set; pass secrets with `--file`, the admin password on standard input. The watchdog task gets `--lab-file <path> watchdog`.
- `key_removed` event: there is no way to remove a stored secret; add one or mark the event "not available".
- Then the 3-day cut `L00c_demo_cut.toml` on the trial box with the real lab build.

Built 2026-12-03 (branch of the install-hook agent, not yet run on the trial box): answers NAS fields (`setup/answers.go`); ledger kinds for the lab service, task, dashboard rule and event source, exact lab names only (`sim/ledger`); fake bucket key (`sim/fakekey`); install driver (`sim/labinstall`, `cmd/aamsim/install_windows.go`, `aamsim run --aam <lab aam.exe> --rclone <rclone.exe>`); `key_removed`/`key_restored` marked not available. Still needed before the 3-day cut:

- Fixed on branch `harness-unblock` (2026-12-04, not merged): (1) `config.DefaultEnv` drops 192.0.2.x from the local addresses only in a lab build with `nas_local_ok` (`config/config.go`, `dropLabNASAddrs`); a release build still refuses it (test). (2) The judge, the `versions_unwritable` event and the NAS folder setup use `labfile.Plan.VersionsFor(mode)`: inside `nas.path` in year mode, share root in whole mode. (3) Answers keys `cloud_max_hours` and `nas_retention_days` (zero keeps config's defaults; NAS defaults now read from `config.DefaultNAS`); the lab install sets them from the lane's budgets (or window end) and `retention_days`. Config has no window or check-day keys: a run ends at start plus max hours, and check nights are fixed (NAS Saturday, cloud Sunday), so a scenario's `window` and `check_days` are not installed.

## State at the end of the session (2026-12-03, about 21:00). This section overrides "In progress" above

The working tree is clean; everything is committed and pushed. Only `docs/experiments/2026-12-03_existing_install_survey.md` is left uncommitted on purpose.

| Commit | Piece | State |
|---|---|---|
| `876190a` | Whole-drive source at a drive root: the snapshot is read through a DOS device name (`winsys/snapshot_alias.go`, `dosdevice_windows.go`) | Local tests pass. On the trial box cases 1, 2, 7, 8 pass again; the whole-drive pipeline case 6c must be re-run once (a test-only path bug was fixed after its last run) |
| `901602f` | Clock that was ahead: pure rules (`core/schedule/clockahead.go`) and store helpers, status reason `clock_ahead` | NOT wired into the scheduler. The wiring and its tests are kept as text in `docs/wip/`. Open decision: with the wiring, a backward clock jump of 48 hours queues the weekly report, monthly report and maintenance jobs again (existing test `TestTCK010_020`). One new test (two-year jump) has an assertion bug |
| `9ec4dfc` | rclone flag experiments on the trial box: report, scripts, raw output | The agent was stopped early. Read `experiments/2026-12-03_rclone_flags_trialbox.md` to see which results are valid, then decide the flags |

Not started: AAM-CHK-01 must close only on a clean check (`core/faults/catalog.go` near line 248, `core/status/closes.go`); the harness install hook (section above).

First thing next session: check the trial box for leftovers of the flag experiments (`aam_lab_*` scheduled tasks, `E:\aam_lab`, `C:\aam_lab`, rclone processes) and remove them; confirm `AamBackup` is running.

## Flag experiments: final summary from the agent (cut short)

Valid results (timings indicative only, another job ran on the box):

- E16: a file held open exclusively and grown in place is stale in a VSS snapshot too. rclone sees the old size and time, copies nothing and exits 0. Only a flush or a close updates it. A snapshot does not make such files (Tally-style) current. Needs a design answer.
- E17: with SeBackupPrivilege enabled, rclone reads files whose permissions deny access, on the live drive and from a snapshot. A snapshot read without the privilege was not tested.
- E1: with `--check-first`, 12,106 old copies moved to `_versions` before the first copy; after a cut-off 12,002 changed files were missing from main until one normal rerun repaired it. No adopt or reject decision yet.
- E3: `--track-renames` keeps `_versions` empty on renames (0 MB against 4,000 MB), no timing difference. The `modtime` strategy safety test did not run: do not adopt `modtime`.
- E4/E7: files or folders whose names end in a dot or a space are never copied; the run exits 1 and deletions are blocked. Precomposed and decomposed twin names collapse into one file. Needs a product answer (report such names clearly).
- E5/E9: after a kill the next sync exits 1 with `.partial` move errors, but the result ends correct.

Not run: E2, E1 variants b to d (so nothing on removing `--check-first` or on `--max-backlog`), E6, E10, E11/E13, E14, E4b. E8, E12, E15 need the real bucket.

## Owner decisions at the end of the session (P158 to P166): work they create

First tasks next session, before the stopped ones where they overlap:

1. Clock redesign (P166, replaces the pause built in `4832856` and the unwired scheduler work in `docs/wip/`): trust the Windows clock; saved last known good time; jump detection against running time; internet check with 5 minute tolerance; `w32tm /resync` when in doubt; pause and mail only if still wrong; offline with nothing wrong runs; scheduler queues nothing while the clock is judged wrong. Research facts: a standalone Server 2016 syncs weekly from time.windows.com, the time service is stopped at boot on a workgroup machine, `/resync` needs administrator rights, Windows does not auto-correct beyond 15 h (or 48 h, Microsoft tables disagree), no source for resync exit codes (use `/nowait` then query state).
2. Mail policy (P164): one mail per fault at start, one at resolve, open faults in the weekly report, reminder every 7 days for critical faults only. Remove the 3-day large-deletion mails and other repeats in `notify`.
3. Names ending in a dot or space (P159): skip, mail the list, do not fail the run or block deletions.
4. Destination off or manual-only (P165): no checks or missed mails when disabled, weekly report says it is off; manual run does the full check when the last is 7 or more days old; weekly report warns after 14 days unchecked.
5. Tally-style open files (P158): accepted; the report should say the backup holds data as of the last save. Test with real Tally data when the owner provides it.
6. Bucket experiments E8, E12, E15 with the key from the Python deployment, small data (P163). Whole-drive mode waits (P161). Real NAS last (P162).

## Client server survey (P167)

Files in `docs/client server evidance/` are NOT committed (client host name, users, addresses). Year-folder mode stays first: the client will move to top-level FY folders. To plan: D: has only about 52 GB free (snapshot storage); domain controller (time sync care); 434,000 files, 2 cores; Tally, Winman, Access data; the one-time move of old data into year folders (large deletion notice, re-copy or `--track-renames`).

Owner, later the same day (P168 to P170): this server is the real version 1 target, a production domain controller: nothing may destabilise it; web research on domain-controller risks (time sync, snapshots, shadow storage) was started. Old years go to one archive folder, uploaded once in bulk and not part of the nightly backup (needs design). One year folder until 31 December, two from 1 January. Plan for rename tracking and low free space on D:. Install only after the client has moved to the new layout.
