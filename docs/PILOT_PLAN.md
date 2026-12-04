# Pilot plan: install at the client on Mon 2026-12-07 (P249)

Written Fri 2026-12-04 19:40 IST by the planner (Fable), from head `4e477fc`. Plan only; no code was changed.
The pilot build is the head of `aam-rclone-go` after the batch merge of Saturday. Final v1 follows the 14 nights
(about 2026-12-18) as an upgrade. Rules in force: feature freeze (P217), core first, duplicate mails are fine,
root cause and not patches.

**Revised Fri 2026-12-04 evening for the owner's answers (P250):** the old archive is uploaded by hand and the
current FY folder(s) by the program; the trial box is upgraded to the pilot build on Sat 12-05, 10:00-12:30; the client install
uses the wizard; the fresh wizard install is rehearsed only after the pilot (P251), on the trial server after the owner formats it, and the Saturday upgrade of the trial box runs the wizard's upgrade path; the scale cloud steps run now, in parallel. **Combined-review
rule:** all pilot code fixes (T1 to T4) go through the one combined Fable review. Documents only (this plan, T5,
T8, `WIZARD_REHEARSAL.md`) need no Fable review.

## 1. Who does what

| Model | Work |
|---|---|
| Opus | Core product code: A1 mail wording, P248 account fix |
| Sonnet | Harness and test work: L20b expectation and mail-label fixes, whole-folder tests and lane, box run scripts, checklist content |
| Haiku | Small mechanical work: doc edits, tracker and status updates, lookups, read-only morning checks |
| Fable | This plan, and **one combined review** of all pilot fixes before the batch merge. A second short review only if the first finds issues or the lanes force a code change |
| Main session (coordinator) | Merges, pushes, box launches, go/no-go, everything on the real install |

Each agent works on its own branch in its own worktree, runs its package tests, and does not merge. Docs agents in
the main checkout commit only.

## 2. Findings of this read (they change the task list)

| # | Finding | Proof | Result |
|---|---|---|---|
| F1 | **A1 wording, cause.** `notify.raiseForRun` passes only `target`, `fy`, `job` as mail variables. The catalogue texts of AAM-CHK-01, AAM-AUD-01, AAM-RUN-02 and AAM-SRC-03 need `count` (and `source`), so the fallback "an unknown number of" is printed. The count is on the run row | `v2/internal/notify/notify.go:448-452`; fallback `core/faults/faults.go:74`; texts `core/faults/catalog.go:29, 260, 351, 398`; counts in `detail.verify.Failing`, `detail.full_check.remaining`, `detail.audit.differences`, `runs.errors`, `runs.dest_files` | Product fix T1 |
| F2 | **The client server is a domain controller** (survey table, item 2). On it the P211 delete of `AamBackupSvc` would delete a domain account; P248 removes that delete (account left in place, only reported) | `setup/legacy.go:154`, `setup/uninstall.go:70`; `CLIENT_FOLLOWUP_SURVEY.md` | P248 fix T2 is a hard gate for the pilot |
| F3 | **L20b "one day behind" is not an off-by-one.** `day = N+1` in the scenario means "the morning of day N+1", which judges the row of lab day N. That mapping is by design and right | `cmd/aamsim/run_windows.go:1110`; `results/day-06.json` (`expected` = note of day 7, mails expected `AAM-DEL-01` x2, the right ones) | No change to the mapping |
| F4 | L20b day 6 status DIFF: the kit's scenario (`85870eb`) had no `statuses = { nas = 'ABANDONED' }` for that row. Head has it since `72fb50a`. The product did what the note says (cut run ABANDONED, rerun SUCCESS) | `git show 85870eb:...L20b_two_year_remote.toml`; day table row 6 | Harness, already fixed at head |
| F5 | L20b day 6 mail DIFF: `timeline.MailLabel` looks the mail title up in the catalogue, but AAM-DEL-01 has `TitleDest` (P212), so its subject ends in " (NAS)" or " (cloud)" and the lookup fails | `internal/sim/timeline/verdict.go:40-43`; `core/faults/faults.go:280`; `catalog.go:238` | Harness fix H1 |
| F6 | L20b days 7 and 9 mail DIFF: AAM-SYS-03 (morning check) was sent at 07:00:30, before the 07:30 judgment, so it is in the row of the failed night. The calendar puts `~AAM-SYS-03` one row later, and `~` only allows "this row or the next" | `results/observed.jsonl` line 33; `tools/harness/l20_calendar.py:78-79` | Harness fix H2 (calendar). Product is right: a failed night is named by the next 07:00 morning check, one mail (P49, P201; P225 covers only nights the server was off) |
| F7 | L20b day 8 DAY DIFF with every cell "match": the kit's judge needed the mail verdict to be exactly `match`; "match (expected in the next row)" failed it. Head changed this in `5d4028f` (not in the kit) | `git show 85870eb:v2/cmd/aamsim/dayverdict_windows.go:139` | Harness, already fixed at head |
| F8 | Days 1 to 5: known (A1, extra RESOLVED mails under the old judge, clock seam; all fixed at head). Day 10: DAY OK | status file | Nothing new |
| F9 | **Evidence copy Win32 1219** (15:45, 16:15): raised by `aamsim evidence` at its own share logon, in the launcher's logon session. The product did not run that call. The real service and the lab service both run as Local System and both use the same user string for the share (`HOST\user`), so they cannot clash with each other. Which other connection held the host under another name in those 30 minutes is **not proven** | `cmd/aamsim/oversee_windows.go:219-222`; box `config.toml` (user line) and lab service accounts read 19:25 | Harness only. No evidence lost (the next copies caught up). Fix H3, low priority |
| F10 | Status page faults seen on the trial box at install ("Whole drive ... Protected" in year mode; "retired, backup kept" for a year never copied) are fixed at head | `internal/web/view.go:134-143, 225-233` | The trial box still shows them until the Saturday 2026-12-05 upgrade, 10:00-12:30 (P250); the pilot build does not |
| F11 | **L20b verdict: no new product fault in days 1 to 10.** Day 1 was the known product fault A1 (open-grown file), fixed at head (`32f3050`); every other difference is the harness or an old expectation. Days 11 to 14 are still running | above | Triage note T6 confirms on the files after DONE |
| F12 | The restore trial's real-bucket prefix is `aam_lab_trial_restore...`, which breaks the rule "tests use only `aam-v2-test*` prefixes" | `tools/trial/trial_restore.ps1:31` | Script fix H4 |
| F13 | No scenario uses `mode = "whole"`; the simulator and the judge both support it | `internal/sim/scenario/validate.go:109`, `sim/judge/judge.go:391`, `sim/labinstall/labinstall.go:131-137` | Lane W1 |

## 3. Tasks

### T1. A1 mail wording (Opus, branch `pilot-a1-count`)

- **Fix.** In `v2/internal/notify`, fill the variables from the run row in `raiseForRun`, one small helper beside
  `yearFolderVars`: `source` from the config; `count` for AAM-CHK-01 from `detail.verify.Failing` when the quick
  check failed, else `detail.full_check.remaining`; AAM-AUD-01 from `detail.audit.differences`; AAM-RUN-02 from
  `runs.errors`; AAM-SRC-03 from `runs.dest_files`. A count that is not on the row stays unset (the fallback text
  stays, it is honest). No catalogue text change, no new feature. First confirm the JSON key names on a real row.
- **Files.** `notify/notify.go` (or a new `notify/runvars.go`), tests in `notify` and
  `core/runner/pipeline_notify_test.go`.
- **Accept.** A test through the real runner-to-notify path: a CHECK_FAILED pass with 2 failing files gives a mail
  body with "found 2 files", and no "unknown number". A table test: for the four codes, a realistic row renders
  with no missing variable. `go test ./internal/notify/ ./internal/core/runner/ ./internal/core/faults/` pass.

### T2. P248: never delete an account (Opus, branch `pilot-p248-account`)

- **Fix.** `setup/legacy.go`: remove the `DeleteLocalUser` branch. Replace `legacyInUse` by "seen": when any
  service configuration read in this step (stale services, or the main service before it was reconfigured) names the
  legacy account, add one line `legacy_service_account`, state "kept", text "left in place; accounts are never
  deleted (P248)". Otherwise print nothing (no new Windows query). `setup/uninstall.go`: remove the delete from the purge. Then remove
  `DeleteLocalUser` from the `Win` interface, `RealWin`, the fakes and `winsys` (`user_windows.go`,
  `fakes_other.go`) if nothing else calls it, so no path can delete an account.
- **Tests.** `setup_test.go`: `TestUninstallPurgeRemovesLegacyAccount` becomes `TestUninstallPurgeKeepsAccounts`
  (no delete call, no such step); fix the comment at line 161. `legacy_test.go` lines 141-145 and 190: expect no
  delete and no "removed" state.
- **Accept.** `go test ./internal/setup/ ./internal/winsys/ ./internal/paths/` pass; `grep DeleteLocalUser v2`
  finds nothing.
- **Docs (Haiku, T7).** `CLIENT_PREREQUISITES.md` lines 83 and 87, `RUNBOOK.md` line 66, `ARCHITECTURE.md` lines 53
  and 540, `NIGHT7_UPGRADE_README.md` fact 5.

### T3. Whole-folder mode: tests and lane W1 (Sonnet, branch `pilot-whole-folder`)

- **What exists (this read).** `whole_drive` is covered by unit tests in `config`, `core/fy` (one pass, FY ""),
  `core/guard`, `nas` (versions path beside the share folder), `rclone` (drive excludes), `restore`, `web`, `setup`
  (answers), and by component tests in `core/runner` (`multipass_test.go` RUN-001, `nas_pass_test.go`,
  `budget_test.go`) and `core/audit`.
- **Gaps (the agent confirms first, one short table in its report).** No end-to-end run of the composed app in
  whole mode; no whole-mode case for the large-deletion mail through runner to notify; no restart (sweep and rerun)
  case; no check that `_versions` lands beside `nas.path` on a real share; nothing on a real service.
- **Tests to add (small).** One `core/runner` test: whole mode, deletions over the limit raise AAM-DEL-01 with FY
  "". One `app` test: whole mode restart after a cut run (copy the shape of `p219_restart_test.go`).
- **Lane W1** `v2/internal/sim/scenarios/LW1_whole_folder_remote.toml`, modelled on `L00e_demo_cut_remote.toml`:
  `mode = "whole"`, 4 lab days starting on a Friday (so the Saturday NAS check, the Sunday cloud check and the
  Monday weekly report fall inside), about 90 small files, real NAS share folder `aam_sim_LW1`, the local bucket
  stand-in, an unused lab index.
  - Day 1 (Fri): first copy to both; `mass_delete` is planned for Saturday afternoon, after night 1.
  - Day 2 (Sat, a workday): staff changes; `mass_delete` over the limit (AAM-DEL-01 once per destination; deleted
    files in `_versions` on the NAS); `power_cut` at that night's NAS transfer start (ABANDONED, rerun good,
    partials cleaned); the NAS full check follows the rerun or is caught up (P224).
  - Day 3 (Sun): no staff; cloud full check.
  - Day 4 (Mon): a normal day; weekly report.
  - First step: `aamsim validate`, then a local dry run on the dev PC. `mass_delete` and the data seed take a
    `year` today; if whole mode needs a harness change there, it is a harness change only.
- **Accept.** All four days DAY OK (or each difference explained as a harness expectation), judge `match` on both
  destinations in mode `whole`, one run row per destination per night with FY "".
- **Scope.** A whole-mode-only fault does **not** block the pilot (the client starts in FY mode, P249). It is
  recorded as a finding and whole-folder mode is not offered at the client until it is fixed.

### T4. Harness fixes (Sonnet, branch `pilot-harness`)

| # | Fix | Files | Accept |
|---|---|---|---|
| H1 | Mail labels know the `TitleDest` titles: build the title map with the destination forms (" (NAS)", " (cloud)", " (NAS and cloud)") of every `TitleDest` fault | `cmd/aamsim/dayverdict_windows.go` (`faultTitles`), `internal/sim/timeline/verdict_test.go` | Test: "[AAM CRITICAL] x - Many files were deleted from the backup (NAS)" gives `AAM-DEL-01` |
| H2 | Calendar: a morning-check AAM-SYS-03 belongs to the row of the failed night (07:00 is before the 07:30 judgment). Move it for 2026-12-11 and review the other `~AAM-SYS-03` rows (calendar lines 154, 203, 208, 256, 271) by the same rule. Edit `l20_calendar.py`, regenerate the TOML, never edit the TOML | `tools/harness/l20_calendar.py`, regenerated `L20_two_year_remote.toml`; new `L20c_two_year_remote.toml` | Generated file validates; rows 7 to 9 match the L20b evidence |
| H3 | `aamsim evidence`: on Win32 1219 use the connection that already exists and try the copy, as `tools/trial/trial_lib.ps1:325` does. The cause of the two failures stays "not proven" in the triage note | `cmd/aamsim/oversee_windows.go` | Unit test of the error branch; may slip to after the pilot |
| H4 | Restore trial: real-bucket prefix `aam-v2-test-restore<suffix>` | `tools/trial/trial_restore.ps1`, `TRIAL_RESTORE_ADOPT_README.md` | `trial_selftest.ps1` passes |

### T5. Install-day and client documents (Sonnet writes the content; Haiku the mechanical edits)

`INSTALL_DAY_CHECKLIST.md`:
- Head note: this is the pilot (P249); the pilot build's commit and SHA-256 are recorded.
- A, new first item: **the top-level FY folders exist at the source root**, in one naming style, and the current
  year's folder holds the live work (the client moved the data, P249). If not: stop, no install.
- A: **client NAS probe**: `aam doctor` row `nas_connect` after install is the probe of the client's NAS (login
  named as `NASNAME\user`); before install, `Test-NetConnection <nas> -Port 445` and a `net use` with the service
  login from an elevated prompt, then `net use /delete`.
- A: the wizard values sheet filled in on paper **and** a filled silent-install answers file on the pen drive only (the fallback, step E). The fresh wizard rehearsal is not a pilot gate (P251): the client install is the wizard's first fresh run.
- D (P250): **the old archive by hand, the current year by the program.** Only the `Archive` folder is uploaded by
  hand, outside the program (P178), to its own NAS folder and bucket prefix outside `nas_path` and `cloud_prefix`.
  The current FY folder(s) are not hand-uploaded and not adopted: the program makes the year marker and does the
  first copy to the NAS and the cloud on its first nights. The hand-upload-and-adopt steps (the adopt block and
  "do not install until both copies passed") are removed from the pilot path; they stay in `RUNBOOK.md` section 6
  for later use.
- E: rewrite as the wizard screen by screen (the list in `WIZARD_REHEARSAL.md`, section 2, goes into the checklist
  as a values table: FY mode; NAS path and `NASNAME\user`; bucket and key; mail; dashboard). Replace "never
  choose whole folder or drive (P241)" with "the client starts in year-folder mode (P249); the whole-folder
  option stays in the wizard (P248)". Remove "built on branch `fix-install-hygiene`".
- E and F: keep the `long_paths` lines (report line and doctor row).
- I: first runs are the program's own first copies, not a hand adopt; the first night may not finish.
- M: **tell the client the first cloud copy may take days**; the nights during it are shown as "Not yet: the first
  upload is still running." on the dashboard (`web/view.go`, `overallFirstUpload`) and send no alert for that
  (confirm the words on the pilot build).

`CLIENT_FOLLOWUP_SURVEY.md`: item 13, client-NAS probe (model, SMB version, login as `NASNAME\user`, is it on at
23:00, wake); item 11 extended with the FY move date, who did it, and that Tally was opened after the move.

`CLIENT_YEAR_FOLDERS_GUIDE.md` line 54 and `PROGRESS.md` next-step "a": whole-folder mode stays (P248).
The guide also says: the archive is uploaded by hand, the current year by the program (P250).

### T6. L20b triage note (Sonnet, after DONE tonight; read-only on the evidence)

`docs/reviews/2026-12-04_L20b_triage.md`: one row per lab day 1 to 14 with the cause (section 2 above for days 1
to 10; days 11 to 14 judged on files and statuses first). Tracker rows updated. Evidence stays where it is;
nothing is deleted.

### T7. Stale documents (Haiku)

- `V1_READINESS.md`: the "Still true: no release gate is met" line and section 0: G7 and G8 are met; add P249.
- `archive/HANDOFF_2026-12-04.md`: one head line "history; the pick-up page is `PROGRESS.md`".
- `PROGRESS.md`: "Where to look" says P1 to P245 (now P249); next step "a" (see T5); link this plan.
- The P248 lines of T2.

### T8. 14-night test additions (approved; Sonnet writes them into the documents)

| Addition | Where it goes | When |
|---|---|---|
| Upgrade of the trial box to the pilot build (P250) | `NIGHT7_UPGRADE_README.md` steps (rehearsal, dry run, `-Confirm`, post-checks, rollback ready); the "night 7" wording in that document becomes "the Saturday 12-05 upgrade" | Sat 12-05, 10:00 to 12:30 (the script's own window), by the main session |
| Real report mail | `experiments/2026-12-04_trial_14night_deploy.md`, morning check: "Mon 2026-12-07 08:00: the weekly report arrived on both lists" | Mon 12-07 morning, before leaving for the client |
| Watchdog proof 15 (service process ended by hand; the watchdog restarts it and mails; a RESOLVED mail follows) | `NIGHT7_UPGRADE_README.md`, new section after the post-checks | Thu 12-10, 11:00 to 12:30, by the main session. The upgrade post-checks passed on Saturday; Thursday starts with a re-check (service, heartbeat, last nights SUCCESS, doctor as SYSTEM, `app_version` of the pilot build on every night since Saturday) |
| Real alert and resolved mails | Same: proof 15 produces both | Thu 12-10 |
| Dashboard actions (Run now, a settings save that changes nothing, report download, Decisions page) | Same section; the Run now run is recorded so that night's count stays clean | Thu 12-10 |

These are the only planned actions on the real trial install besides the Saturday upgrade itself. Nothing else
touches it. The fresh wizard rehearsal (T9) is run on it only after the pilot, once the owner has formatted the trial server (P251).

### T9. Wizard rehearsal (Sonnet writes `docs/WIZARD_REHEARSAL.md`; main session and owner run it after the pilot)

The client install uses the wizard (P250), and the fresh-install pages have run on no machine. The document gives
the facts read from `v2/installer/aam.iss`, the screen-by-screen values, the steps and the pass list. **It is not a
pilot gate (P251):** after everything is tested and final, the owner formats the trial server and the fresh wizard
install is rehearsed there. Before the pilot, the Saturday upgrade of the trial box runs through the setup exe, which
is the wizard's upgrade path. The risk that the client install is the first fresh run is covered by the silent-install
fallback of `INSTALL_DAY_CHECKLIST.md` step E.

**Source folder (P251):** the source folder is chosen on the wizard's "Source folder" page and can be changed later
in dashboard Settings (`source.path`; the mode stays fixed). A folder that does not exist is refused (HTTP 422,
nothing saved); the change is refused while a backup runs; it applies to the next run without a restart. Tested
before the pilot (`pilot-source-change`).

## 4. Schedule

**Status (Fri 2026-12-04 21:00)**

DONE Fri:
- all pilot branches written, merged, and reviewed in one combined Fable review (no BLOCKER); its fix-ups merged; CI green
- build 2.0.1 from `1ec326d`; installer SHA-256 `CB0868BF5F17436C554D4DAA000C73403396BF4F09B98533BC7C1103606D273F`
- lanes L01 and L53W1 launched on the box with the pilot lab build (L53W1 day 1 OK; L01 resumed 20:58 after the harness cap fix `3eb5ebe`)
- first-upload no-mail test added (`30f4457`)
- archive locations in the checklist (`4623816`)
- Saturday upgrade staged on the box

No dev-PC Go builds or tests 21:45 to 00:30. Box quiet 22:30 to 06:00. Every box run is detached (`scp` a `.ps1`,
run with `-File`), with a status file and a stop file.

### Tonight, Fri 12-04 (in this order; the dev PC is the NAS of L20b and of the real night)

One build or test job at a time on the dev PC, and `C:` stays above 6 GiB free: parallel builds pushed the share
under the L20 floor this morning.

(past; see Status above)

| Order | Track | What | Owner |
|---|---|---|---|
| 1, now | Gate | Baseline `tools/ci.ps1` on head `4e477fc` (owed since the `a577d2f` merge), alone | Main session |
| 1, now | T1 to T5, T7 | Agents read and write only (code, tests, scenario, documents). No `go build`, no `go test` while the CI runs | Opus x2, Sonnet x2, Haiku |
| 2 | T1 to T4 | Package tests, one agent at a time, only if they end before 21:45; otherwise Saturday from 08:00 | Opus, Sonnet |
| about 19:45 | Box | Scale weekly NAS audit ends; read `E:\aam_scale\launcher\status.txt` | Haiku, read-only |
| 20:00-21:00 | Box | L20b reaches DONE (day 14; it was at day 10 at 19:19); read the status file | Haiku, read-only |
| after DONE | T6 | L20b triage note (may slip to Saturday morning) | Sonnet |
| now | Box | **Scale cloud steps run now, in parallel with the pilot work (P250):** they are all local on the box (separate drive, local bucket stand-in, local NAS folder, fake mail), so no `Disable-ScheduledTask`. Keep them out of the 22:30 to 06:00 window and out of the same hours as a lane that uses the same drive; the main session fixes the hours | Main session |
| 21:45 | Rule | All dev-PC builds and tests stopped. Check: no `aamsim.exe`, no scale `aam.exe`; `AamLab_*` services stopped or held | Main session |
| 23:00 | Real | Night 1 of the 14 nights. Nobody works on the box | none |

### Sat 12-05

| Time | Track | What | Owner |
|---|---|---|---|
| 07:00 | Real | Night-1 morning check (deploy doc list), evidence snapshot | Haiku reads, main session signs |
| 07:30-09:00 | Gate | Upgrade rehearsal on the lab instance (`upgrade_rehearsal.ps1`, kits A = lab-45bbd4d and B = lab-1ec326d, staged in `C:\aam_upg7_kits`), as `NIGHT7_UPGRADE_README.md` section 4. Must pass before the real upgrade | Sonnet runs, main session judges |
| 08:00-10:00 | Scale | Scale write-up `experiments/2026-12-05_scale_test.md` when the cloud steps end (about 08:00-10:00); timings from `E:\aam_scale\evidence\collect\timings.md` | Agent, main session |
| 10:00-12:30 | Real | **Trial box upgrade to 2.0.1** with `upgrade_real_night7.ps1` (P250; moved from Sunday by the owner). Pilot installer `C:\v2trial_stage\AAMBackupSetup-2.0.1.exe`: dry run must say GO, then `-Confirm`, then post-checks. Pause L01 first if still running. Rollback ready until 13:00 | Main session |
| after 13:00 | Lanes | Judge L01 and L53W1 (both on the pilot lab build) | Main session |
| after 13:00 | Gate | **Quick restore check**: trial A (`tools/trial/trial_restore.ps1`) with the lab build of the pilot commit (a release exe refuses the lab file), `-RealCloud` with prefix `aam-v2-test-restore...` only, key from memory, never printed; `aam restore` of the year folder from the lab NAS folder and from the cloud, hashes compared. No other `AamLab_*` service running | Sonnet runs, main session judges |
| 22:30 | Rule | Box quiet; lanes ended or held by their own hold | Main session |

### Sun 12-06

| Time | Track | What | Owner |
|---|---|---|---|
| 07:00-07:30 | Real | Night-2 morning check: the first real night on 2.0.1 (Sat 23:00); both destinations SUCCESS, `app_version` is the pilot's, post-upgrade checks | Haiku, main session |
| Morning to 14:00 | Buffer | Spare time for any Sat item that slipped | Main session |
| 14:00-16:00 | Docs | Install pack assembled (checklist printed, hashes, `gcs_lifecycle.json`, doctor script, the wizard values sheet); T8 texts in. Needs the owner's client values: firm name; NAS path and `NASNAME\user`; bucket and key file; alert and report emails; SMTP account; dashboard password | Sonnet, Haiku; owner gives the values |
| 17:00 | Go/no-go | Section 5 gates read with the owner | Main session, owner |
| 23:00 | Real | Night 3, on the pilot build | none |

### Mon 12-07, install day

| Time | What | Owner |
|---|---|---|
| 07:00-08:15 | Night-3 morning check, the first real night on the pilot build (`app_version` is the pilot's); the 08:00 weekly report mail arrived (T8) | Main session |
| Client hours | `INSTALL_DAY_CHECKLIST.md` in order, **install with the wizard** (P250). Stop points: no FY folders at the root; NAS probe fails; `doctor` shows a FAIL | Owner and staff |
| At the client | Record: the install report (`long_paths`, the account line of P248), `doctor` as SYSTEM, mail test, dashboard from a staff PC. The first copies are the program's own (the year marker is made on the first night); the first cloud copy may take days | Owner |
| Tue 12-08 morning | Morning check at the client (checklist L); listing times from `commands.jsonl` (P247) | Main session |

After the pilot: **Thu 12-10, T8** on the trial box (re-check, watchdog proof 15, real alert and resolved mails,
dashboard actions); then `aam install` once more on the trial box only if the long-paths value needs it (README
item 11 says how to decide). L20c from Tue 12-08 (section 6). The scale cloud steps are already running (P250).

## 5. Pilot gates, in order

1. Baseline `tools/ci.ps1` green on `4e477fc`. **Done Fri.**
2. T1 and T2 built with their tests (T2 is a hard gate: F2). **Done Fri.**
3. The one combined Fable review passed. **Done Fri** (no BLOCKER).
4. `tools/ci.ps1` green on the merged head; release build clean; installer hash recorded. **Done Fri** (build 2.0.1 from `1ec326d`).
5. W1 run and judged (a whole-mode fault does not block; see T3).
6. L01 passed with the pilot kit.
7. Quick restore check passed (NAS, and the real bucket under `aam-v2-test-restore...`).
8. **The Saturday upgrade of the trial box ran through the setup exe** (the wizard's upgrade path, no pages, settings kept) with the pilot installer. The fresh wizard rehearsal is after the pilot (P251).
9. **Trial box upgraded to the pilot build on Sat 12-05**; post-checks passed; nights 2 (Sat 23:00) and 3 (Sun 23:00) SUCCESS on
   both destinations on the pilot build, or the cause understood. Night 1 (Fri 23:00) SUCCESS before the upgrade.
10. Checklist and survey updated (T5); the client confirmed the FY folders exist.

(Trial B, hand upload then adopt, is not a gate: P250.)

## 6. Risks and deferrals

Real risks, accepted or to be decided:

| Risk | What we do |
|---|---|
| The pilot binary has run only one real night before Monday (nights 2 and 3, after the Saturday upgrade) | L01, W1, the restore check and the upgrade post-checks run on it; the upgrade is by build A's installed code, so the README's rollback stays ready until 13:00 |
| The program's first copy of the current year at the client's size (about 366 GB on the drive; the current year is a share of it) is unproven | The client is told the first cloud copy may take days; no alert during first upload; the archive is by hand, outside the program (P250) |
| The weekly full check at 366 GB may not fit the night (P247) | An unfinished check is retried (P224), data stays safe; watch the first weekend |
| Restore has never run before Saturday | Gate 7; the full restore trial stays last (P248) |
| The client's NAS, wake and shutdown are unproven (proof 5) | NAS left on, shutdown off, wake values empty at the pilot |
| The fresh wizard install has not been shown on any machine; the silent install has | Not a pilot gate (P251). Mitigation: the filled answers file on the pen drive and the fallback of `INSTALL_DAY_CHECKLIST.md` step E (`aam.exe install --answers <file>` if a half-finished wizard already wrote `config.toml`) |
| The upgrade path that will carry final v1 to the client is first proven on 12-05 | Rehearsal and real upgrade on Saturday as planned; Thursday re-checks |

Deferred, not blockers:

- **L20c after the pilot.** Its 14 days end in December and cannot reach the 1 January or 1 April rollover; L01
  with the pilot kit covers the ordinary nights. It needs H1 and H2 first. Start Tue 12-08, 14 days, then extend.
- H3 (evidence copy 1219), if it does not fit Saturday.
- Write-up and merge of `scale-test` (its cloud steps run now, P250).
- LOW findings accepted for v1 (triage section 3); F-6 owner question; ACL-deny locked files (F6).
- Clean install, Defender scan, domain-controller test, full restore trial: last (P248).
- Proof 5 at the client: just before final go-live (P235).

Never, in any step: the real install outside section T8 and the Saturday upgrade; a fresh wizard install on the trial box before the owner formats it (P251); `cleanup --purge`; deleting logs
or evidence; a box restart in the night window or during a run; the GCS key printed or committed; client names,
hosts or addresses in documents; anything from `docs/client server evidance/` committed.

## 7. Questions only the owner can answer

Answered (P250, recorded in `DECISIONS.md`):

- ~~First upload on Monday~~: the archive by hand, the current FY folder(s) by the program (answer 1). Trial B dropped.
- ~~Pilot binary and real nights~~: the trial box is upgraded on Sat 12-05 (answer 2).
- ~~Wizard or silent install~~: the wizard (answer 3); the fresh rehearsal is after the pilot on the formatted trial server (P251).
- ~~Proof 15 and the dashboard actions on Thu 12-10~~: kept as a re-check plus T8 (answer 2).

Open:

1. ~~Which machine for the wizard rehearsal?~~ Answered (P251): the trial server, after the pilot, once the owner has formatted it and everything is final. Before the pilot, the Saturday trial-box upgrade runs through the setup exe (the wizard's upgrade path).
2. **Who confirms, and when, that the client's FY folders are in place** (date of the move, who did it, Tally
   opened after it)? Install does not start without it.
