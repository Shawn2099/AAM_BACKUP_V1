# 04 - End-to-end flows (normative step lists + E2E tests)

Status: build plan rev 1, 2026-11-27. Written by the Opus flow writer.
Binding inputs: `00_README_START_HERE.md`, `01_REPO_LAYOUT.md`, `03_DATA_AND_FORMATS.md` (s18 is the normative core).
Background: `GO_ARCHITECTURE_V3.md` rev 3 (the only architecture authority; errata folded in; F01-F44 finding ids
and H/R ids are defined there and in 08), `GO_SPIKE_RESULTS.md`, `M0_SPIKE_RESULTS.md`, v1 `docs/ARCHITECTURE.md` s3, s5, s10 (R3).

This file owns the `E2E-NNN` numbering (00 s4). It never defines a status, fault code, config key, constant,
settings key, step name, route or verb: every name is from 03. Where a name or a rule is missing, the text says
**PROPOSED-ADD** (listed again in s30). Where 03 is unsafe, the step says **CONFLICT:** (listed in s29).

---

## s0. How to read this file

### s0.1 Step notation

| Mark | Meaning |
|---|---|
| `N.` | a numbered step; steps run in order |
| `D:` | a decision point; every branch is listed, the first matching branch wins |
| `W:` | what the step writes (table/column, settings key, file, incident, mail, Event Log) |
| `->` | "go to" (another step of the same flow, or another flow) |
| `Ref:` | the module spec section that implements the step (`02/NN_<name> sN`, template sections s1-s15 of the brief) and the 03 rule |

Module spec numbers (02 folder, file names `NN_<name>.md`): 01 config, 02 store, 03 status, 04 faults, 05 fy,
06 schedule, 07 runner, 08 sched (tick), 09 guard, 10 rclone, 11 cloud, 12 nas, 13 verify, 14 notify, 15 mail,
16 report, 17 web, 18 watchdog, 19 doctor, 20 setup, 21 winsys, 22 cli, 23 restore, 24 support, 25 runlog
(+ applog), 26 app, 27 clockcheck, 28 paths (+ buildinfo), 29 testsupport, 30 installer.
References use the template section only, for example "02/07_runner s6" (algorithms) or "02/14_notify s10"
(failure behaviour), because the specs are written in parallel.

### s0.2 Words used in every flow

- **pass row** = one `runs` row of a backup (or audit) occurrence (03 s3.2, s18.1).
- **occurrence end** = the moment when no row of the occurrence (same `job`, `target`, `scheduled_for`) is
  `QUEUED` or `RUNNING` any more (includes retry rows; 03 s18.14 "a pending transport retry row postpones Finish").
- **terminal write** = the one writer transaction that sets a terminal status (03 s4.2) on a row
  (Ref: 02/07_runner s6 terminal).
- **raise / close / hold** = incident operations of F-NOTIFY (03 s3.4, s7, s18.10).
- **good** = `status.IsGood` (03 s4.1): SUCCESS, COPY_ONLY, LOCKED_FILES, job `backup` only.

### s0.3 Test fakes used in E2E rows

| Abbrev | Fake | Defined in |
|---|---|---|
| FR | fakerclone script (03 s16), selected with `AAM_TOOL_RCLONE` (testseams) | 02/29_testsupport |
| RR | the real `rclone.exe` v1.76.0 local -> local (normal `go test`) | 05 |
| FC | fakeclock (`AAM_FAKE_NOW` / controllable `Now()`) | 02/29_testsupport |
| SS | smtpsink (in-process SMTP server capturing mails) | 02/29_testsupport |
| FW | fakewin (scriptable SCM, WNet, port 445 dialer, ARP, `shutdown.exe`, Event Log, disk free) | 02/29_testsupport |
| TE | tempenv (temp Root, config, DB, secrets) - used by every E2E row, not repeated | 02/29_testsupport |
| VM | Windows Server 2016 VM, `-tags integration` (only where marked) | 07 |

E2E rows run the real composition graph (`app.New` or the CLI graph, 01 s6) in a testseams build with the fakes
above. An E2E row lists: id, scenario, fakes, steps, expected rows/statuses/mails, milestone (M0..M7).
"0 mails" means the smtpsink received nothing for the `alerts` audience.

---

## s1. Flow index

| ID | Flow | Main trigger | Section |
|---|---|---|---|
| F-NIGHTLY-CLOUD | scheduled/manual cloud backup occurrence, all phases | tick, Run now, `aam run` | s2 |
| F-NIGHTLY-NAS | NAS backup occurrence (differences to s2) | tick, Run now, `aam run` | s3 |
| F-FY | FY passes, budget, activation, April 1, previous-FY final-run rule (OD1), H18/H19 | tick, maintenance, decisions | s4 |
| F-G1 | source-has-a-real-file guard | guards phase | s5 |
| F-TARGET-GUARD | marker guard (G4+G5), H7 auto-adopt, `adopt_target` | guards phase, decision | s6 |
| F-G3 | mass-delete guard, COPY_ONLY, `allow_deletes`, backstop | plan + transfer phases, decision | s7 |
| F-RETRY | transport retry row | terminal write | s8 |
| F-CATCHUP | server off at the scheduled time, MISSED gap, budget gone | tick after start | s9 |
| F-CRASH | power loss / crash in every phase, sweep, crash loop, upgrade reason | startup | s10 |
| F-WATCHDOG | watchdog rules 0-4 | Scheduled Task every 10 min | s11 |
| F-NOTIFY | incident lifecycle per class | run end, tick, watchdog, maintenance, audit | s12 |
| F-AUDIT | weekly audit + retired-FY watch | tick, Run now | s13 |
| F-REPORTS | weekly / monthly report | tick | s14 |
| F-MAINT | daily maintenance job | tick | s15 |
| F-RESTORE | NAS Explorer restore, `aam restore`, GCS noncurrent runbook | person | s16 |
| F-SETUP | wizard -> `aam install` -> doctor -> first upload -> RUN-07 | installer | s17 |
| F-START / F-STOP | service start and stop | SCM | s18 |
| F-UPGRADE / F-ROLLBACK | `aam install --upgrade`, `aam rollback` | installer / admin | s19 |
| F-SETTINGS | config save, risky keys, schedule floor, secrets, passwords | dashboard, CLI | s20 |
| F-CLOCK | clock check and H17 | prepare, maintenance | s21 |
| F-DB-RESTORE | DB auto-restore at startup | startup | s22 |
| - | H-event map H1-H19 | - | s25 |
| - | v1 gate parity | - | s26 |
| - | E2E id ranges | - | s27 |
| - | Spikes the flows depend on (UNVERIFIED) | - | s28 |
| - | Errata candidates and CONFLICTs | - | s29 |
| - | Catalogue gaps (PROPOSED-ADD) | - | s30 |

---

## s2. F-NIGHTLY-CLOUD

**Purpose.** One `backup` occurrence of target `cloud`: enqueue, then for each pass row the phases
`prepare -> guards -> plan -> transfer -> verify -> post` (03 s4.4), terminal write, notify, Event Log,
healthcheck, and the occurrence end. F-NIGHTLY-NAS (s3) reuses every step and lists only its differences.

**Triggers.**
- `scheduled`: the tick (part A).
- `manual`: POST `/trigger/backup` with form `target=cloud` (admin, fresh; 03 s14), or `aam run backup --target cloud`
  (03 s15). "Allow cleanup and run now" (F-G3) also creates a manual occurrence.
- `retry`: the startup sweep (F-CRASH, reason `after_crash`/`upgrade`), a transport retry (F-RETRY, reason
  `transport`), a first-upload continuation (F-SETUP, reason `first_upload`).

### Part A - Enqueue by the tick (Ref: 02/08_sched s6; 03 s18.2)

1. Every `TickInterval` the tick writes `run\heartbeat` (03 s10.3). W: heartbeat file. Event `tick`.
2. D: service uptime < `StartupGrace` -> stop this tick (heartbeat only).
   D: `run\maintenance.flag` exists and `created_at` (else mtime) is younger than `MaintenanceFlagMaxAge` -> stop.
   D: the flag exists but is older -> log `startup_step`-style warning "stale maintenance.flag ignored", continue.
3. Expire decisions: every `allow_deletes` with `state=OPEN` and `expires_at <= now` -> `EXPIRED`.
   W: `decisions.state`. Event `decision`. Then ask notify to release due holds and send due repeats
   (F-NOTIFY N6, N7; runs on the light worker so the tick never waits). Ref: 02/14_notify s6.
4. For the job-table row `(backup, cloud)` (Ref: 02/08_sched s6 jobs): `due = schedule.Latest(cloud.schedule, now)`;
   `floor = max(installed_at, schedule_changed_at:backup:cloud)` (missing key = zero time).
   D: `due <= floor` -> next job row (F04 install day, F35 schedule change).
5. D: any `runs` row with (`backup`, `cloud`, `scheduled_for = due`) exists -> next job row (recovery of an existing
   occurrence belongs to the sweep and to retries, never to the tick).
6. Gap: `last` = newest `scheduled_for` of a row with (`backup`, `cloud`, `trigger=scheduled`), else `floor`.
   `n` = number of occurrences of the spec strictly between `max(last, floor)` and `due` that have no row.
   D: `n > 0` -> prepare ONE row `job=backup, target=cloud, fy='', pass_order=0, trigger=scheduled,
   scheduled_for=<oldest of the n>, status=MISSED, status_reason=gap, phase='', ended_at=now,
   detail.missed_count=n`. Event `missed`.
7. Supersede: every `QUEUED` row of (`backup`, `cloud`) with `trigger=scheduled` and `scheduled_for < due`
   -> `MISSED`, `status_reason=superseded`, `ended_at=now`, `detail.superseded_by=<id of the first new row>`.
   Every `QUEUED` row of (`backup`, `cloud`) with `trigger=retry` is deleted (never ran; the new occurrence does
   the same work). Event `superseded`. See s29 E-21 for a held incident that points at a deleted retry row.
8. Passes: `fy.ExpectedPasses(source.mode, now, states, cfg)` (03 s18.7, F-FY). The pass set is fixed now (F02).
   `deadline_at = due + cloud.max_hours`, or `due + FirstUploadSessionHours` when the target is in first-upload
   state now (03 s18.4, s3.7 `baseline_since`).
   D: empty pass set -> write nothing for this occurrence (log `enqueue` with `passes=0`); steps 6-7 are still
   committed.
   W (ONE writer transaction with steps 6 and 7): one `QUEUED` row per pass: `job=backup, target=cloud, fy,
   pass_order (0 current, 1 previous, 2 next), trigger=scheduled, reason=NULL, scheduled_for=due,
   enqueued_at=now, not_before=NULL, deadline_at, phase='', app_version`. Event `enqueue`.
9. After commit: notify raises WARNING `AAM-RUN-06` for the gap row (step 6) and for each superseded row (step 7),
   held with the follow-up = the new occurrence's first row (03 s18.10; F-NOTIFY N3). Then wake the heavy worker.

**Manual enqueue (web / CLI).** Ref: 02/17_web s6, 02/22_cli s6, 02/07_runner s6 occurrence.
- M1. Admin freshness checked (03 s10.9). D: a row of (`backup`, `cloud`) is `QUEUED` or `RUNNING` -> 409
  (no row written). Else write one `QUEUED` row per expected pass: `trigger=manual`, `scheduled_for=now`,
  `deadline_at = now + cloud.max_hours` (or `+ FirstUploadSessionHours` in first-upload state),
  `detail.actor` = `web:admin` or `cli:<DOMAIN\user>`. No MISSED or supersede logic.
- M2. `aam run backup --target cloud` while the service runs: same insert, exit 0. While the service is stopped:
  take `backup.lock` (D: held by another process -> exit 4), run the occurrence in the foreground through the same
  runner (parts B-J), exit 0 when every pass row is good, else 1.

### Part B - Pick the next row (heavy worker; Ref: 02/07_runner s6 queue, budget; 03 s18.4)

1. Next runnable row = the lowest `id` among `QUEUED` rows of heavy jobs (`backup`, `weekly_audit`) with
   `not_before IS NULL OR not_before <= now`. Rows whose `not_before` is in the future are skipped, not blocking.
2. D: `deadline_at - now <= 60 s` -> terminal write `MISSED`, `status_reason=budget`, `phase=''`,
   `fault_code=AAM-RUN-03`, `ended_at=now`; raise WARNING `AAM-RUN-03` (not deferred); Event Log 2002; -> Part J.
   No phase runs.
3. Set `RUNNING`: `started_at=now`, `boot_id`, `pid`, `app_version`; create the run folder
   `run_logs\<date>\<HHmm>_backup_cloud[_<fy>]_<id>\` (03 s11.1); `runs.run_dir`. Event `run_start`.
   D: the run folder or the row cannot be written (runtime disk full, DB busy past `busy_timeout`) -> the row is not
   started (stays `QUEUED`), log ERROR, retry at the next wake; no rclone runs (03 architecture s9 "a run whose row
   cannot be written never starts").
4. D: this is the first row of the occurrence to start -> healthcheck GET `<healthcheck_url>/start` (03 s18.13;
   F-NOTIFY N12).

### Part C - prepare (W: `runs.phase=prepare` before acting; Ref: 02/07_runner s6 pass; 03 s4.4)

1. Clock: `clockcheck.Check` (F-CLOCK). W: `detail.clock`, settings `clock_last`.
   D: `SKEWED` -> FAILED `AAM-CLK-03` -> Part I. D: offline and behind (`now < max(started_at) - ClockBehindSlack`)
   -> FAILED `AAM-CLK-03` -> Part I. D: offline, not behind -> `UNVERIFIED` (`Plausible` recorded in `detail.clock`; it only decides the deadline action in maintenance, 27 s6.2), `AAM-CLK-02` in `detail.clock` only
   (no mail), continue. D: `OK` -> close class `clock` (`clock_ok`), continue. (Before going offline the second HTTPS Date source `ClockCheckURLFallback` is tried, 27 s6.1 step 3.)
2. rclone version: argv 03 s13 row 1 (limit 30 s). D: spawn error -> FAILED `AAM-TOOL-03`. D: first line is not
   `rclone v1.76.0` -> FAILED `AAM-TOOL-01`. W: `runs.rclone_version`, `commands.jsonl`.
3. Runtime disk: free bytes of the `Root` volume (winsys disk free). D: `< MinFreeRuntimeBytes` -> FAILED
   `AAM-SYS-05`.
4. Secrets: `secrets.dpapi` (03 s10.5). D: unreadable or undecryptable -> FAILED `AAM-SYS-14`. D: `gcs_key_json`
   empty or not a service-account JSON (`type=service_account`, `client_email`, `private_key`) -> FAILED
   `AAM-CLD-04`.
5. `Target.Prepare` (cloud): build the env of 03 s13.3 (no network call; reachability is proven by the probe in
   Part D). Ref: 02/11_cloud s6.
6. Every FAILED in Part C: retry decision by the 03 s6 `Retry` column (all Part C faults above are `no`) -> Part I.

### Part D - guards (W: `runs.phase=guards`; Ref: 02/07_runner s6 measure, 02/09_guard s6; 03 s18.5, s18.6 step 1)

Order is fixed: 1 probe, 2 marker, 3 target guard, 4 size, 5 G1. The first BLOCK or FAIL ends the pass.
Every guard outcome appends one entry to `detail.verdicts` (03 s3.6).

1. Probe: argv row 2 on `<root>` (limit `StepLimitProbe`).
   D: exit 0 -> parse the array: `MarkerPresent` = an entry named `MarkerName`; `RootEmpty` = no other entry.
   D: exit 3 -> root missing: `MarkerPresent=false`, `RootEmpty=true`.
   D: other -> transport classifier over the step's final-attempt errors (Ref: 02/10_rclone s6 transport):
   retryable -> FAILED with that fault (e.g. `AAM-CLD-01`, `AAM-CLD-02`) and a retry row (F-RETRY);
   a fatal class (`AAM-CLD-03/05/06/07`, `AAM-NAS-03`) -> FAILED with its OWN code, no retry; otherwise FAILED `AAM-DST-12`
   (03 s18.5 step 1; R3: s29 E-22 applied).
2. Marker read (only if `MarkerPresent`): argv row 3 (limit `StepLimitMarker`).
   D: exit 0 and valid 03 s10.2 JSON with a UUID v4 `marker_id` -> `MarkerID`.
   D: exit 0 and invalid JSON or no valid id -> FAILED `AAM-DST-13` (fail closed).
   D: exit 3 or "object not found" -> treat as `MarkerPresent=false` (marker vanished since the probe).
   D: other -> as step 1 "other".
3. Target guard (pure) -> F-TARGET-GUARD s6 steps 1-8. Outcomes: PASS, ADOPTED (marker written or read and
   adopted), BLOCKED `AAM-DST-07/08/09/10` (-> Part I), FAILED (`AAM-DST-12`, `AAM-DST-13`, transport, or the fatal class's own code).
4. Size: argv row 4 on `<remote(p)>` + CLOUDX (limit `StepLimitSize`). D: exit 0 -> `DestFiles = count`.
   D: exit 3 and the target-guard verdict is PASS or ADOPTED -> `DestFiles = 0` (F17; SPK-07).
   D: other -> as step 1 "other". W: `runs.dest_files`.
5. G1 -> F-G1 s5 (includes FY folder creation first). Outcomes: PASS -> Part E; BLOCKED `AAM-SRC-03` -> Part I;
   FAILED `AAM-SRC-01/02/04` -> Part I; `nothing_to_do` -> SUCCESS reason `nothing_to_do`,
   `detail.nothing_to_do=true`, skip Parts E-G -> Part H.

### Part E - plan and G3 (W: `runs.phase=plan`; Ref: 02/07_runner s6, 02/09_guard s6; 03 s18.6 steps 2-9)

-> F-G3 s7 steps 1-7. Result: `mode` (`SYNC` or `COPY_ONLY`) and `--max-delete N` (SYNC only).
W: `runs.mode`, `runs.planned_deletes`, `runs.decision_id` (when a decision is used), `detail.plan`,
`detail.verdicts` (G3: PASS or COPY_ONLY). D: measurement failure -> FAILED `AAM-DEL-02` (retry row only if
the transport classifier says retryable) -> Part I.
(Free-space check is NAS only: s3.)

### Part F - transfer (Ref: 02/07_runner s6, 02/10_rclone s6/s7; 03 s13 rows 6/7, s5)

1. One write: `runs.phase=transfer`, `runs.sync_started_at=now` (AF-12 boundary).
2. `remaining = deadline_at - now` in whole seconds.
   **PROPOSED-ADD (s30 G-03):** D: `remaining <= 60 s` -> terminal `MISSED/budget` (`AAM-RUN-03`) without starting
   rclone, because `--max-duration 0` would mean "no limit" in rclone (UNVERIFIED for v1.76.0, SPK-23).
3. Run argv row 6 (SYNC: `--max-delete N --max-duration <remaining>s`) or row 7 (COPY_ONLY: `copy`, no
   `--max-delete`), with `[--bwlimit cloud.bwlimit]` when not empty. Wall limit `deadline_at + HardKillGrace`
   (`Killed=deadline`). Stall detector: `StallLines` consecutive stats lines without change of the progress tuple
   (03 s13.4) -> Job Object kill, `Killed=stall` (SPK-24). (R3) Second trip, time-based: no line at all in the rclone
   `--log-file`, stdout or stderr for `rclone.no_output_minutes` (03 s8.1, default 45, bounds 10..240) -> same kill,
   `Killed=stall`; this catches an rclone that hangs before or without ever writing a stats line. Service stop -> `Killed=stop` (F-STOP).
   W: `detail.progress` at most once per 60 s; `commands.jsonl`; `transfer.rclone.jsonl`, `transfer.stdout/.stderr`.
4. Parse the log (pure; 03 s13.5): `copied.txt` (copied lines), `locked.txt` (all locked-file lines' objects),
   `detail.locked_paths` (max `LockedPathsCap`), `detail.locked_count`; final stats -> `files_transferred`,
   `bytes_transferred`, `files_deleted`, `errors`; `detail.exit_code`, `detail.killed`, `detail.transport`.
5. Classify with 03 s5 (first matching row wins; `FirstUpload` = first-upload state of the target) -> transfer
   status, reason, fault, retry flag.
   - Row 4 (`MaxDeleteHit`) -> BLOCKED `backstop` `AAM-DEL-03` -> F-G3 s7 step 10.
   - **PROPOSED-ADD (s30 G-06), mode COPY_ONLY precedence:** when `mode=COPY_ONLY` and the classifier gives
     SUCCESS or LOCKED_FILES, the transfer status is `COPY_ONLY` (reason `g3`); locked paths are still recorded and
     s18.12 is still evaluated on the row. Any other classifier result (PARTIAL, FAILED, ABANDONED) stands as is.
   - **PROPOSED-ADD (s30 G-07):** when `mode=SYNC` and row 4 did not match, append verdict
     `{"guard":"BACKSTOP","verdict":"PASS"}` so a `blocked` BACKSTOP incident can close (03 s7.3 "same guard PASS").
6. D: transfer status is SUCCESS, LOCKED_FILES or COPY_ONLY -> Part G. Otherwise `detail.verify.skipped` =
   `transfer_<status>` -> Part H.

### Part G - verify (daily check; W: `runs.phase=verify`; Ref: 02/13_verify s6; 03 s18.9, s13 row 10)

1. Run argv row 10 (`check --one-way --size-only --combined diff.txt`), limit `StepLimitCheck` (remaining budget;
   see s29 E-16 for a near-zero budget).
2. D: exit 0 -> pass. D: exit 1 and `diff.txt` parsable -> `verify.DecideDaily`: entries `*` or `+` whose source
   mtime `>= sync_started_at` are excused (AF-12, `detail.verify.excused_af12`); entries whose path is in
   `locked.txt` are excused (`excused_locked`); any other entry -> CHECK_FAILED `differences` `AAM-CHK-01`.
   D: any other exit, or unparsable diff -> CHECK_FAILED `could_not_check` `AAM-CHK-02` (never retried).
3. W: `detail.verify = {diff_total, excused_af12, excused_locked, failing, skipped:''}`; on CHECK_FAILED also
   `detail.verify.transfer_status` = the transfer status, and the row's status becomes CHECK_FAILED.

### Part H - post (W: `runs.phase=post`; Ref: 02/07_runner s6; 03 s3.6, s4.4)

Runs for rows that reached Part F, Part G or the G1 `nothing_to_do` branch. Post failures are logged as warnings
and never change the status.
1. `detail.deletes_held = true` when status is COPY_ONLY, LOCKED_FILES, PARTIAL, or final stats `errors > 0`.
2. NAS only: `_versions` purge (s3 step N8).
3. D: status is good and `mode=SYNC` and `decision_id` set -> decision `state=USED`, `used_run_id=<id>`
   (F-G3 s7 step 9).

### Part I - terminal write and run-end notifications (Ref: 02/07_runner s6 terminal, 02/14_notify s6; 03 s7.4)

1. One writer transaction: `status`, `status_reason`, `fault_code`, `ended_at`, stats columns, `detail_json`;
   **and**, in the same transaction, the follow-up row if one is due:
   - FAILED with a retryable fault -> transport retry row (F-RETRY s8 steps 1-3).
   - PARTIAL `first_upload` -> first-upload continuation (F-SETUP s17 step S7).
2. Event Log by status (03 s4.1, s12): 2000 SUCCESS; 2001 COPY_ONLY/LOCKED_FILES/PARTIAL; 2002 FAILED/CHECK_FAILED/
   MISSED/ABANDONED; 2003 BLOCKED. W: Event Log; event `eventlog`.
3. `notify.OnRunEnd(row)` -> F-NOTIFY N1-N5: closes (03 s7.3, `status.ClosesIncident`), raises (03 s7.4), holds
   (03 s18.10). Good rows also: locked escalation (03 s18.12) when the row has locked paths or an open `locked`
   incident exists; first good backup of a target in first-upload state -> INFO `AAM-RUN-07` (F-SETUP S9).
4. Previous-FY retirement (F-FY s4 step Y3): a good row of a previous-FY pass with `started_at >= fy_active_since`
   -> settings `fy_state=retired`, `fy_retired_at=now`; closes class `final` (RESOLVED only if mailed).
5. W: `run.jsonl` event `run_end` (fields `run_id, job, target, fy, phase, code`). Wake the worker -> Part B.

### Part J - occurrence end (Ref: 02/07_runner s6 finish, 02/14_notify s6 healthcheck; 03 s18.13, s18.14)

1. D: any row of the occurrence is still `QUEUED` or `RUNNING` (including a retry row whose `not_before` is in the
   future) -> do nothing now; Part J runs again when that row ends.
2. Healthcheck (only if `notifications.healthcheck_url` is set): D: the occurrence is good (03 s18.1: the NEWEST row
   per (occurrence, fy) is good, so a FAILED or ABANDONED row healed by a later good retry counts as good) -> GET
   `<url>`; else GET `<url>/fail`. Timeout `HealthcheckTimeout`; failures logged (`healthcheck`) only. (R3: s29 E-04/G-21 applied.)
3. Cloud has no Finish action (`Target.Finish` is a no-op). NAS: s3 step N9.

### F-NIGHTLY-CLOUD E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-001 | Happy path, whole_drive, scheduled | FR, FC, SS | FC at `daily 18:00` + 1 tick after `StartupGrace`; FR: probe exit 0 with marker, marker_read valid id = adopted id, size `{count:10}`, dryrun no deletes, transfer exit 0 stats transfers 3, check exit 0 | one row: phases written in order prepare..post, SUCCESS reason '', mode SYNC, `--max-delete` present on transfer argv; Event Log 2000; healthcheck `/start` then `<url>`; 0 mails | M2 |
| E2E-002 | No changes | FR, FC | as 001, transfer stats all 0 | SUCCESS `no_changes`; label "No changes" | M0 |
| E2E-003 | Locked file (M0 spike 3) | FR, FC, SS | transfer exit 1, one error line "being used by another process" with object `a.xlsx`, stats errors 1; check exit 1 with `* a.xlsx` | LOCKED_FILES; `detail.locked_paths=["a.xlsx"]`, `deletes_held=true`; verify excused_locked=1; Event Log 2001; 0 mails | M2 |
| E2E-004 | Exit 0 with error lines | FR, FC, SS | transfer exit 0 + one `error` line in final attempt | FAILED `unproven` `AAM-TOOL-04`; no retry row; 1 ACTION mail at once | M2 |
| E2E-005 | Exit 7 fatal auth (no max-delete text) | FR, FC, SS | transfer exit 7, error "403 ... permission" | FAILED `AAM-CLD-05` (fatal class), no retry row, 1 ACTION | M2 |
| E2E-006 | rclone version mismatch | FR | version prints `rclone v1.75.0` | FAILED `AAM-TOOL-01` in phase prepare; nothing else called (FR call log has only `version`) | M0 |
| E2E-007 | rclone missing | FR (tool path to a missing file) | run | FAILED `AAM-TOOL-03` | M0 |
| E2E-008 | Runtime disk low | FR, FW (disk free < `MinFreeRuntimeBytes`) | run | FAILED `AAM-SYS-05`, phase prepare | M1 |
| E2E-009 | Secrets unreadable / GCS key invalid | FR | corrupt `secrets.dpapi`; then valid file with `gcs_key_json="{}"` | FAILED `AAM-SYS-14`; then FAILED `AAM-CLD-04` | M1 |
| E2E-010 | Daily check differences, AF-12 boundary | FR, FC | check exit 1, `diff.txt` `* a` (mtime = sync_started_at - 1 s) and `+ b` (mtime = sync_started_at) | CHECK_FAILED `differences` `AAM-CHK-01`, `failing=1`, `excused_af12=1`; `detail.verify.transfer_status=SUCCESS`; no retry; 1 ACTION | M2 |
| E2E-011 | Check could not run | FR | check exit 2 | CHECK_FAILED `could_not_check` `AAM-CHK-02` | M2 |
| E2E-012 | Stall | FR (`hang` + stats lines with constant tuple), FC | 30 identical stats lines | killed `stall`, FAILED `AAM-TOOL-02`, retry row `reason=transport` | M0 |
| E2E-012b | Stall, silent (R3) | FR (`hang`, no output at all), FC | FC advances `rclone.no_output_minutes` (set to 10 in the test config) | killed `stall` at the limit, FAILED `AAM-TOOL-02`, retry row; with output every minute it is NOT killed | M0 |
| E2E-013 | Time limit | FR | transfer exit 10 (target not in first-upload state) | PARTIAL `time_limit` `AAM-RUN-01`; verify skipped `transfer_PARTIAL`; 1 WARNING incident raised and recorded (R3: M0 has no mail path, so the M0 assertion is the `incidents` row plus the `notify` decision; the mail itself is asserted from M1, see 07 X-01) | M0 |
| E2E-014 | Some files failed | FR | exit 1, stats errors 2, non-locked non-transport errors | PARTIAL `errors` `AAM-RUN-02`; 1 WARNING | M2 |
| E2E-015 | Hard kill at deadline | FR (`hang`, progressing stats), FC | jump FC past `deadline_at + HardKillGrace` | killed `deadline`, FAILED `AAM-TOOL-02`; retry row written but ends `MISSED/budget` at head (or not written, see G-02) | M1 |
| E2E-016 | New FY prefix (F17) | FR | size exit 3, marker PASS | `dest_files=0`, run continues to SUCCESS | M0 |
| E2E-017 | Healthcheck fail | FR, FC | transfer exit 7 fatal | GET `<url>/start` then `<url>/fail` | M1 |
| E2E-018 | Run now 409 | FR, FC | POST `/trigger/backup` twice while the first row is QUEUED | second returns 409, one occurrence only | M5 |
| E2E-019 | `aam run` foreground with service stopped | FR | `aam run backup --target cloud`; then same with lock held by another process | exit 0 and rows written; second exit 4 | M1 |
| E2E-020 | Row cannot be started (DB busy) | FR, FC | hold a writer lock > `busy_timeout` at pick time | row stays QUEUED, no rclone call; runs after release | M1 |

---

## s3. F-NIGHTLY-NAS

Same parts A-J as s2 with target `nas`, job-table row `(backup, nas)`, `nas.schedule`, `nas.max_hours`,
`nas.bwlimit`, argv rows 8/9 (transfer), 11 (check), NASX instead of CLOUDX. Only the differences are listed.
Ref: 02/12_nas s6/s7, 02/07_runner s6.

**N1. prepare, `Target.Prepare` (replaces s2 C5).** Ref: 02/12_nas s6 wake/connect; 03 s9 nas constants.
1. Dial TCP 445 on the NAS host (`Port445DialTimeout`).
2. D: 445 open -> leave `nas_woken_by_us` unchanged (F14: a flag set by an earlier occurrence stays) -> step 5.
3. D: 445 closed -> clear `nas_woken_by_us` (the NAS is seen down before a wake; 03 s3.7).
   D: `nas.wol.enabled=false` -> retry connectivity (`ConnectRetries` x `ConnectRetryWait`, re-dial 445);
   still closed -> FAILED `AAM-NAS-01` (retryable -> F-RETRY).
4. D: `nas.wol.enabled=true` -> send the magic packet to `nas.wol.mac` via `nas.wol.broadcast`; poll 445 every
   `WakePoll` up to `WakeTimeout`. D: 445 never opens -> FAILED `AAM-NAS-02` (retryable). D: opens -> W: settings
   `nas_woken_by_us=now`, event `nas_wake`; wait `StabilityWait`, then re-dial 445; closed again -> continue polling
   within the same `WakeTimeout` (Ref: 02/12_nas s6).
5. WNet: `WNetAddConnection2W` to the share of `nas.path`, user `nas.username` with `nas_password`, or no explicit
   credentials when `nas.username=""` (service identity, OD3). Event `nas_connect`.
   D: error 1219 -> `WNetCancelConnection2W` on that remote, retry once; 1219 again -> FAILED `AAM-NAS-04`.
   D: logon failure / access denied -> FAILED `AAM-NAS-03` (not retried).
   D: network-class error -> retry (`ConnectRetries` x `ConnectRetryWait`) -> FAILED `AAM-NAS-07` (retryable).
   The rclone child inherits the session (SPK-26 UNVERIFIED).
6. D: `nas_password` needed (username set) but missing from `secrets.dpapi` -> FAILED `AAM-SYS-14`.

**N2. guards.** Target guard step 1 (F-TARGET-GUARD s6 step 1) checks "destination resolves to this machine" for
the NAS host (name, FQDN, any local IPv4, 127.0.0.0/8, ::1) -> BLOCKED `AAM-DST-07`. Probe/marker/size use the UNC
root; size passes NASX (`--ignore-case-sync`, R3: `--ignore-case` is a filter flag).

**N3. plan.** dry-run argv row 5 with NASX (`--ignore-case-sync`, R3). `expected = real` (NAS sync tracks renames; 03
s18.6 step 6). After the mode decision: free space (03 s18.6 step 8): `FreeBytes` of the UNC path (winsys disk free).
D: unmeasurable -> FAILED `AAM-NAS-05` (retryable). D: `free < planned_bytes + MinFreeNASBytes` -> FAILED
`AAM-DST-11` with both numbers in `detail.plan` (not retried).

**N4. transfer.** Row 8 (SYNC: `--track-renames --delete-after --create-empty-src-dirs --backup-dir <versions>`)
or row 9 (COPY_ONLY: `copy`, no `--track-renames`, no `--max-delete`). `<versions>` = 03 s13.1:
fy mode `<nas.path>\_versions\<YYYY-MM-DD_HHmm>_<fy>`, whole_drive `<parent of nas.path>\_versions\<YYYY-MM-DD_HHmm>`,
stamp = `sync_started_at` IST (F12). `--ignore-case-sync` always (F03; R3: the sync/check flag, not the `--ignore-case` filter flag; M0 confirms with `rclone help flags`, SPK-03/SPK-32). A network drop mid-transfer gives exit 1 with
transport errors -> 03 s5 row 11 -> FAILED `AAM-NAS-07` + retry row (E-11).

**N5. verify.** Row 11: `check --one-way --files-from-raw copied.txt --combined diff.txt` + NASX.
D: `copied.txt` empty and stats transfers == 0 -> skipped, `detail.verify.skipped=nothing_copied`, status kept.
D: `copied.txt` empty and transfers > 0 -> CHECK_FAILED `could_not_check` `AAM-CHK-02`.
Else as s2 Part G step 2 (AF-12, locked excused). Paths in `copied.txt` are relative to `<src(p)>` (SPK-17).

**N6. post `_versions` purge (s2 H2).** Ref: 02/12_nas s6 versions. List the children of the `_versions` folder
only (`os.Root`); delete each child folder whose stamp (parsed from the name, IST) is older than
`now - nas.versions_retention_days`. Unparsable names are left alone and logged. Any error -> warning only.
Runs after any row that reached Part F (the NAS is connected); never for rows that ended before Part F.

**N7. pass order inside one occurrence.** Each pass runs Part C again; the wake in N1 is idempotent (445 already
open -> no packet, flag unchanged).

**N8. (reserved)**

**N9. Finish (Part J step 3).** Ref: 02/07_runner s6 finish, 02/12_nas s6 shutdown; 03 s18.14.
1. D: `nas.shutdown_after_backup=false` -> nothing. D: `nas_woken_by_us` empty -> nothing (only-if-woken).
2. D: the occurrence is not good (03 s18.1: newest row per (occurrence, fy), RETIRED excluded; a blip healed by its
   retry is good) -> nothing (the flag stays set; a later good occurrence shuts it down, F14). D: `nas_woken_by_us` older
   than `NasWokenMaxAge` -> treated as empty, nothing (R3: a NAS a person switched on later is not ours to shut down).
3. Run `shutdown /m \\<host> /s /t <ShutdownDelay> /f /c "AAM Backup finished"` (winsys RunSystemTool;
   SPK-18). Poll 445 until closed or `ShutdownVerifyTimeout`. Event `nas_shutdown`.
4. D: verified (445 closed) -> clear `nas_woken_by_us`, `nas_shutdown_fail_nights=0`, close class `shutdown`
   (`shutdown_ok`, no RESOLVED). W: `detail.shutdown={attempted:true,verified:true}` on the last pass row.
5. D: not verified (command error or 445 still open) -> `nas_shutdown_fail_nights += 1`;
   W: `detail.shutdown={attempted:true,verified:false,error}`. D: counter reaches
   `ShutdownFailNightsBeforeMail` -> raise WARNING `AAM-NAS-06` (class `shutdown`, never repeats). Below that:
   log only (F42).

### F-NIGHTLY-NAS E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-021 | Happy path with WoL, whole_drive | FR, FC, FW (445 closed, opens 20 s after the packet; shutdown ok; 445 closes 30 s later) | tick at `daily 01:00`; FR as E2E-001 with `copied.txt` lines | packet sent once; `nas_woken_by_us` set then cleared; `StabilityWait` observed; transfer argv has `--ignore-case-sync --track-renames --delete-after --backup-dir \\..\_versions\<stamp>`; check argv has `--files-from-raw`; SUCCESS; `detail.shutdown.verified=true`; 0 mails | M3 |
| E2E-022 | NAS already on | FR, FW (445 open) | run | no packet; flag unchanged (empty); no shutdown | M3 |
| E2E-023 | NAS does not wake | FR, FW (445 never opens), FC | run | FAILED `AAM-NAS-02` after `WakeTimeout`; retry row +`RetryAfter`; no shutdown; incident held, 0 mails | M3 |
| E2E-024 | WoL disabled and NAS off | FW | run | `ConnectRetries` dials; FAILED `AAM-NAS-01`; retry row | M3 |
| E2E-025 | Error 1219 once / twice | FW (WNet returns 1219 then ok; then 1219, 1219) | two runs | first: cancel + retry, SUCCESS; second: FAILED `AAM-NAS-04`, no retry row | M3 |
| E2E-026 | NAS login refused | FW (logon failure) | run | FAILED `AAM-NAS-03`, no retry, 1 ACTION at once | M3 |
| E2E-027 | NAS full, boundary | FR (dryrun planned bytes B), FW (free = B + `MinFreeNASBytes` - 1, then exactly B + `MinFreeNASBytes`) | two runs | first FAILED `AAM-DST-11`; second passes to transfer | M3 |
| E2E-028 | Free space unmeasurable | FW (disk free error) | run | FAILED `AAM-NAS-05`, retry row | M3 |
| E2E-029 | copied.txt empty cases | FR | (a) transfers 0, no copied lines; (b) transfers 2, no copied lines | (a) SUCCESS, `verify.skipped=nothing_copied`; (b) CHECK_FAILED `AAM-CHK-02` | M3 |
| E2E-030 | Shutdown fails 3 nights | FR, FC, FW (shutdown ok but 445 stays open) | 4 nightly occurrences, each woken by us | counter 1,2,3,4; exactly 1 WARNING `AAM-NAS-06` (night 3); night 5 verified -> counter 0, incident closed, no RESOLVED | M3 |
| E2E-031 | Retry postpones Finish | FR (transfer exit 1 + "connection reset" first, then exit 0), FC, FW | run | no shutdown after the FAILED row; after the retry row ends SUCCESS: Finish runs; literal 03: not all rows good -> no shutdown, flag stays (E-04) | M3 |
| E2E-032 | F14 flag survives a night | FR, FC, FW | night 1: woken, transport FAILED twice; night 2: 445 open, all good | night 2 shuts down (flag still set from night 1) and clears it | M3 |
| E2E-033 | `_versions` purge boundary | FW/temp share | folders stamped retention-1 d, retention d, retention+1 d, and `junk` | only retention+1 d deleted; `junk` kept and logged | M3 |
| E2E-034 | Versions dir per FY | FR, FC | fy mode, two passes starting in the same minute | two distinct `--backup-dir` values `..._<fy>` | M4 |
| E2E-035 | NAS host is this machine | FW (host resolves to a local IPv4) | run | BLOCKED `AAM-DST-07`; probe and marker_read called (03 s18.5 order), no size/dryrun/transfer call; 1 ACTION | M3 |
| E2E-036 | SMB flap mid-transfer | FR (exit 1 + transport phrase, stats errors > 0) | run | FAILED `AAM-NAS-07` (row 11 before row 12), retry row | M3 |
| E2E-037 | Case-only rename keeps the file (F03, SPK-03) | RR local->local; VM share; trial-box NAS share | source `Report.xlsx` renamed to `report.xlsx`, sync row 8 | mirror keeps the file, no `_versions` copy of it | M3 (acceptance) |

---

## s4. F-FY (passes, budget, activation, April 1, previous-FY rule OD1, H18, H19)

Ref: 02/05_fy s6 (passes, final), 02/07_runner s6 (budget, retirement write), 02/14_notify s6,
02/16_report (none), 02/17_web s6 decisions, 02/22_cli s6 decide, F-MAINT s15. 03 s18.4, s18.7, s18.8, s3.3, s3.7.

### Y1. Expected passes at enqueue time (tick step A8, manual M1, audit enqueue)

1. D: `source.mode=whole_drive` -> one pass, `fy=''`, `pass_order=0`.
2. `current = fy.Of(now IST)` -> pass `pass_order=0` always.
3. `previous = Prev(current)`: effective state (03 s18.7):
   D: settings `fy_state:<t>:<previous>` present -> that value.
   D: absent and `installed_at >= April 1 00:00 IST of current FY start year` -> `retired` (install floor); W (first use, R3):
   `fy_state=retired`, `fy_retired_at=installed_at` (still no pass row).
   D: absent otherwise -> `active`; W (first use): `fy_state=active`, `fy_active_since=<current FY start> 00:00 IST`,
   `final_deadline=<current FY start year>-<fy.old_year_deadline>`.
   D: effective state `active` -> pass `pass_order=1`. `held` or `retired` -> no row.
4. `next = Next(current)`: D: `now >= <overlap_activate_on> of the current FY` and `now <= 03-31 23:59:59` of the
   current FY -> pass `pass_order=2`. "Of the current FY": an `MM-DD` in 10-01..12-31 is in the FY start year,
   in 01-01..03-31 in the FY end year.
5. Order of rows = current, previous, next (F11). Rows are written in that order, so FIFO by id runs the live FY first.

Note on clock: the init writes of step 3 depend only on the FY names, so a write made under a wrong clock stores
the same values a correct clock would later store (no harm). Transfers under a wrong clock are stopped in prepare
(F-CLOCK).

### Y2. Shared budget (03 s18.4)

All pass rows of an occurrence share `deadline_at`. Each transfer gets `--max-duration = deadline_at - now`.
A pass that reaches the head with `<= 60 s` left ends `MISSED/budget` (`AAM-RUN-03`, WARNING, not deferred).
A failed pass never stops the next pass (each row is picked independently by s2 Part B).

### Y3. Previous-FY retirement on a good run (03 s18.7, OD1)

At the terminal write of a row with `pass_order=1` (previous FY at enqueue time):
D: row is good (SUCCESS incl. `nothing_to_do`, COPY_ONLY, LOCKED_FILES) and `started_at >= fy_active_since:<t>:<fy>`
-> W: `fy_state=retired`, `fy_retired_at=now`; close class `final` (`good_run`; RESOLVED only if mailed).
No mail otherwise. A good row with `started_at < fy_active_since` changes nothing.
(See s29 E-06: a catch-up row of the same FY with `pass_order=0` started after April 1 is not counted.)

### Y4. Activation day (next FY)

1. Maintenance on the activation day (and every later day of the window) creates the next-FY source folder and
   `README_FY.txt` when missing (F-MAINT s15 step 4). Failure -> WARNING `AAM-FY-03` (class `system`).
2. From that day the next FY is an expected pass (Y1 step 4). A missing next folder at backup time is created in the
   guards phase (s5 F-G1 step 2; 03 s18.6 step 1) when `source.path` exists (R3: cross-ref made explicit).

### Y5. April 1 rollover (derived; no rollover job)

1. An occurrence enqueued on March 31 (IST) has current = FY X (+ next X+1 if active).
2. The first occurrence enqueued on or after April 1 00:00 IST has current = X+1 (folder created in guards if
   missing), previous = X (state initialised `active`, `fy_active_since` = April 1 00:00, `final_deadline` =
   April 1 year + `old_year_deadline`), no next pass.
3. The FY of a pass is fixed at enqueue time, not at `scheduled_for`: a catch-up of the March 31 18:00 cloud
   occurrence enqueued on April 1 10:00 uses the April pass set.

### Y6. Deadline (maintenance; 03 s18.7)

Runs inside F-MAINT step 5, only when `AllowsDeadlineAction()` of that maintenance run's clock result is true (clock `OK`, or UNVERIFIED with `Plausible` and not forward-suspect; EC-CLK-1 DECIDED 2026-11-28).
For each target and each FY with `fy_state=active` that is `Prev(current)`:
D: `today (IST date) > final_deadline` and no good row of (target, fy) with `started_at >= fy_active_since`
-> W: `fy_state=held`; raise ACTION critical `AAM-FY-01` (class `final`, key `final:<t>:<fy>:AAM-FY-01`, never
repeats). A `held` FY gives no pass row (Y1 step 3), so no automatic retries happen and it is not retired.
**PROPOSED-ADD (s30 G-16):** at the same moment close open `run_failed` incidents of that (target, fy) with
`close_note=superseded_by_final` (no RESOLVED), so the 12-hourly repeats of the old failure stop while the
CRITICAL waits for the decision.

### Y7. H19 decisions (03 s3.3; Ref: 02/17_web s6, 02/22_cli s6, 02/02_store s6 decisions)

- "Try 7 more days" -> `extend_final` (admin, fresh): one transaction: `final_deadline = max(old_deadline, today) +
  ExtendFinalDays`, `fy_state=active`, `fy_active_since=now`; decision `state=USED`; close classes `final` and
  `retired_changed` of (target, fy) with `close_note=decision`, no RESOLVED [E-07]. The next occurrences include the
  pass again. A second expiry -> Y6 again -> one new CRITICAL (fresh incident lifecycle, 03 s3.4).
- "Accept and retire" -> `retire_folder` `why=final_deadline`: one transaction: RETIRED row (03 s18.8,
  `status_reason=accepted`), `fy_state=retired`, `fy_retired_at=now`, decision `USED`; close `final` and
  `retired_changed` (`decision`, no RESOLVED). **PROPOSED-ADD (s30 G-16):** also close every other open incident of
  (target, fy) with `close_note=decision`.
- **CONFLICT (s29 E-10):** 03 s3.3 accepts `extend_final`/`retire_folder` for any FY, but 03 s18.7 only ever makes
  `Prev(current)` a pass. An `extend_final` for an older FY (for example after an H18 warning about FY24-25 while
  the current FY is FY26-27) would show "backed up for 7 more days" while no pass is ever written. Flow rule
  (PROPOSED-ADD s30 G-14): web and CLI refuse `extend_final` unless `fy == Prev(fy.Of(now))` and refuse
  `retire_folder` unless `fy == Prev(fy.Of(now))` (message: "only last year's folder can be reopened; older years
  are kept in the backup and can be restored").

### Y8. H18 retired-FY watch -> F-AUDIT s13 step A8.

### Y9. Six OD1 branches (normative test oracle)

| Branch | Story | Expected end state |
|---|---|---|
| (a) | first April occurrence, previous pass good | `retired`, 0 mails, no previous row from the next occurrence |
| (b) | previous pass fails transport on nights 1-3 (retries fail or heal), good on night 4 | `retired`; mails only per deferral rules; RESOLVED for `run_failed` only if it was mailed; class `final` never raised |
| (c) | never good until `final_deadline` | maintenance on deadline+1 day: `held`, exactly one CRITICAL `AAM-FY-01`; no previous rows afterwards; not retired; maintenance on following days sends nothing |
| (d) | (c) then "Try 7 more days" | `active`, deadline = max(old, today)+7; previous rows return; a good run retires it with no RESOLVED for `final` (closed by the decision); if it fails again until the new deadline: one new CRITICAL |
| (e) | (c) then "Accept and retire" | RETIRED row `accepted`; `retired`; no previous rows; no RESOLVED |
| (f) | reboot during the previous-FY retry row | ABANDONED + `after_crash` row (F-CRASH); the tick does not re-fire the occurrence (row exists for `due`, A5); the good after_crash row retires the FY (it keeps `pass_order=1`) |
| install floor | `installed_at` after April 1 of the current FY | previous FY effective `retired`, no row; `fy_state=retired` and `fy_retired_at=installed_at` written on first use (R3) |
| missing previous source | `source.path\<prev>` missing / empty with destination files | FAILED `AAM-SRC-01` / BLOCKED `AAM-SRC-03` (never created, never auto-retired, R13 rejected); then the deadline rule (c) |

### F-FY E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-040 | Pass order and one transaction | FR, FC | fy mode, FC = Jan 5 with `overlap_activate_on=12-31`, previous retired | 2 rows (current order 0, next order 2) in one tx (a forced failure between inserts leaves 0 rows) | M4 |
| E2E-041 | Activation boundary | FR, FC | FC = 12-30 23:59 and 12-31 00:00 (IST), maintenance at 06:00 on 12-31 | 12-30: 1 pass; 12-31: next pass + folder + `README_FY.txt` created by maintenance | M4 |
| E2E-042 | Shared budget MISSED | FR (current pass transfer sleeps until 30 s before deadline), FC | 3 passes | current SUCCESS/PARTIAL; previous and next `MISSED/budget`, 2 WARNING `AAM-RUN-03` | M4 |
| E2E-043 | Failed pass does not stop the next | FR (current FY probe exit 1 non-transport) | 2 passes | current FAILED `AAM-DST-12`; next pass runs to SUCCESS | M4 |
| E2E-044 | April 1 switch and catch-up | FR, FC | FC Mar 31 18:00 tick; then server off until Apr 1 10:00 for the NAS 01:00 | Mar 31 rows: FY X (+X+1); Apr 1 rows: current X+1, previous X with `fy_active_since=Apr 1 00:00`, `final_deadline=<yr>-04-30` | M4 |
| E2E-045 | OD1 (a) | FR, FC, SS | first April occurrence good | `fy_state=retired`, 0 mails, next occurrence has 1 row | M4 |
| E2E-046 | OD1 (b) | FR, FC, SS | nights 1-3 previous pass transport FAILED + retry FAILED; night 4 good | ACTION mails per deferral (one per night after the retry failed, repeats 12 h); night 4: retired + RESOLVED for `run_failed:<t>:<X>:...` | M4 |
| E2E-047 | OD1 (c) + boundary | FR, FC, SS | previous never good; maintenance on 04-30 and 05-01 and 05-02 | 04-30 nothing; 05-01 `held` + exactly 1 CRITICAL `[AAM CRITICAL]`; 05-02 nothing; next occurrences have no previous row | M4 |
| E2E-048 | OD1 (d) | FR, FC, SS | after (c): `aam decide extend_final --target nas --fy X --yes` on 05-03; good on 05-04 | deadline 05-10, `active`, row returns; good -> retired; `final` closed by decision, no RESOLVED; variant: fails until 05-11 -> 1 new CRITICAL | M4 |
| E2E-049 | OD1 (e) | FR, FC, SS | after (c): `retire_folder` | RETIRED row `accepted`; no further previous rows; no RESOLVED | M4 |
| E2E-050 | OD1 (f) | FR, FC | kill the process during the previous-FY transport retry row; restart; after_crash row ends good | ABANDONED + after_crash row; no new tick occurrence; good row retires FY | M4 |
| E2E-051 | Install floor | FC | `installed_at` = Apr 3; tick Apr 4 | no previous row, `fy_state=retired` + `fy_retired_at=Apr 3` written (R3); install on Mar 20 -> previous row on Apr 1 | M4 |
| E2E-052 | Missing / empty previous source | FR, FC | previous folder missing; then empty with destination files | FAILED `AAM-SRC-01`, never created; BLOCKED `AAM-SRC-03`; deadline -> held | M4 |
| E2E-053 | Retirement boundary | FR, FC | previous pass good with `started_at` Mar 31 23:59:59 vs Apr 1 00:00:00 | first does not retire, second does | M4 |
| E2E-054 | COPY_ONLY and LOCKED_FILES retire (OD1) | FR, FC | previous pass ends COPY_ONLY; other target ends LOCKED_FILES | both `retired` | M4 |
| E2E-055 | Per-FY incidents | FR, FC, SS | FY X pass FAILED (mailed), FY X+1 pass good | `run_failed:<t>:X:..` stays open | M4 |
| E2E-056 | 3-year calendar, both targets, random reboots and clock jumps | FR, FC | property run (seeded) | every occurrence and every pass ends in exactly one terminal non-ABANDONED row or MISSED, never twice (F01, F02); no early fire on install day (F04) | M4 |
| E2E-057 | Deadline check skipped on bad clock | FC, clock SKEWED | maintenance on deadline+1 | no state change, no FY-01; `clock` incident raised | M4 |
| E2E-059 | Retirement is silent (H11) | FR, FC, SS | previous pass good on Apr 1 18:00 (retires); then maintenance runs on Apr 2 and 05-01 | `fy_state=retired`; `notifications` table has 0 rows of any kind for the retirement (no ACTION, WARNING, INFO or RESOLVED); `0` SMTP messages in SS | M4 |
| E2E-058 | Refuse extend for older FY (CONFLICT fix) | FC | `extend_final` for `Prev(Prev(current))` via web and CLI | refused, no decision row (PROPOSED G-14) | M4 |

---

## s5. F-G1 (source has a real file)

Runs as step 5 of the guards phase (s2 Part D). Ref: 02/09_guard s6 (pure rule), 02/07_runner s6 measure,
`source` walk/fyfolders (owned by spec 09 I/O half); 03 s18.5 step 5, s18.6 step 1 [E-13].

1. D: `source.path` missing -> FAILED `AAM-SRC-01`.
2. Folder creation (fy mode only): D: the pass is current (order 0) or next (order 2), `<src(p)>` is missing and
   `source.path` exists -> `source.CreateFYFolder(source.path, fy)` + `README_FY.txt`. Failure -> FAILED `AAM-SRC-04`.
   D: the pass is previous (order 1) and `<src(p)>` missing -> FAILED `AAM-SRC-01` (never created).
3. Walk `<src(p)>` with `source.FirstRegularFile` (junctions skipped, `G1IgnoreNames` ignored, case-insensitive).
   D: not listable -> FAILED `AAM-SRC-02`.
4. D: a regular file found -> verdict G1 PASS -> plan.
5. D: no file and `DestFiles > 0` -> BLOCKED `g1` `AAM-SRC-03`; verdict G1 BLOCK; ACTION (class `blocked`, guard
   `G1`, key `blocked:<t>:<fy or ->:AAM-SRC-03`; reminders `DecisionReminders`).
6. D: no file and `DestFiles == 0` -> SUCCESS `nothing_to_do`, `detail.nothing_to_do=true`; no transfer, no verify.
7. Resolution (H3):
   - Fix the drive: the next run of that (target, fy) gets G1 PASS -> closes the incident (`guard_passed`),
     RESOLVED if mailed.
   - "Retire this folder (keep the backup)" -> decision `retire_folder` `why=g1` (03 s3.3): RETIRED row
     `folder_retired`, `fy_state=retired`, `fy_retired_at=now`; closes the G1 incident (`decision`). Never deletes.
   - **CONFLICT (s29 E-10):** `fy_state` is read only for the previous FY (03 s18.7). Retiring the current FY, the
     next FY or the whole_drive pass (fy '') would change nothing: the next night blocks again. Flow rule
     (PROPOSED-ADD s30 G-14): the button is shown and accepted only for a previous-FY pass; for other passes the
     page and mail say only "fix the source drive, nothing will be deleted meanwhile".

### F-G1 E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-060 | Source empty, destination has files | FR (size count 120), FC, SS | empty source folder | BLOCKED `g1` `AAM-SRC-03`, no dryrun/transfer calls; 1 ACTION; reminders at +1 d, +3 d, +7 d, +14 d; file restored -> next run PASS, RESOLVED | M2 |
| E2E-061 | Nothing to do | FR (size count 0) | empty source | SUCCESS `nothing_to_do`, no dryrun, no transfer, no check | M2 |
| E2E-062 | Only ignored names / junction | FR | source with `desktop.ini`, `Thumbs.db`, `README_FY.txt`, a junction to a full folder | treated as empty (060/061 outcome) | M2 |
| E2E-063 | Source missing / unreadable | - | delete `source.path`; then deny list on it | FAILED `AAM-SRC-01`; FAILED `AAM-SRC-02` | M2 |
| E2E-064 | Current FY folder created | FR, FC | fy mode, `source.path\<current>` missing, destination empty; then destination with files | folder + README created; SUCCESS `nothing_to_do`; then BLOCKED `AAM-SRC-03` | M4 |
| E2E-065 | Retire previous FY after G1 | FR, FC, SS | previous FY empty -> BLOCKED; `aam decide retire_folder --fy <prev>` | RETIRED `folder_retired`; incident closed `decision`; no further previous rows | M4 |

---

## s6. F-TARGET-GUARD (G4 + G5 merged)

Runs as step 3 of the guards phase. Ref: 02/09_guard s6 targetguard, 02/07_runner s6 measure (adopt execution),
02/17_web s6 decisions; 03 s18.5 step 3, s3.3 `adopt_target`, s3.7 `adopted_marker_id`, `baseline_since`, s10.2.

Inputs: `DestIsLocal` (NAS host resolution; cloud always false), `MarkerPresent`, `RootEmpty`, `MarkerID`,
`adopted = adopted_marker_id:<target>` (may be empty), `open = OPEN adopt_target decision for the target` (or none).
First matching row wins:

1. D: `DestIsLocal` -> BLOCKED `target` `AAM-DST-07`.
2. D: `open` exists and action `write` and marker missing -> execute write (step 9) -> ADOPTED.
3. D: `open` exists and action `read` and `MarkerID != adopted` -> execute read (step 10) -> ADOPTED or BLOCKED.
4. D: marker missing, `RootEmpty` (or probe exit 3: root missing), `adopted` empty AND `first_run:<target>` set by setup ->
   H7 automatic: execute write (step 9), set `baseline_since`, clear `first_run` -> ADOPTED (no mail).
   (R3) D: the same without `first_run:<target>` (the folder name came from config, the target never had a baseline:
   typo, renamed share or bucket prefix) -> BLOCKED `AAM-DST-09`; the person approves `adopt_target write`; never silent.
5. D: marker missing, `RootEmpty`, `adopted` set -> BLOCKED `AAM-DST-09` (new empty target after a config change).
6. D: marker missing, root populated -> BLOCKED `AAM-DST-10`.
7. D: marker present, `adopted` empty -> adopt `MarkerID` automatically (ADOPTED `read`; DB restored or reinstall).
8. D: `MarkerID != adopted` -> BLOCKED `AAM-DST-08`. D: equal -> PASS.
9. Write: create a new UUID v4; write `marker.json` (03 s10.2, `target`, `created=now`, `app_version`) in the run
   folder; argv row 14 (`copyto`); re-read with row 3 and compare ids. D: copyto fails -> FAILED `AAM-DST-12` (or
   the transport fault, retryable per classifier). D: re-read id differs -> FAILED `AAM-DST-12`.
   W: `adopted_marker_id:<target>=<id>`; `baseline_since:<target>=now` only when the root was empty; decision (if
   any) `USED`, `used_run_id`. Verdict `{"guard":"TARGET","verdict":"ADOPTED"}`.
10. Read: re-read the marker (row 3). D: id equals `seen_marker_id` of the decision -> W: `adopted_marker_id=<id>`,
    decision `USED` -> ADOPTED. D: differs -> **PROPOSED-ADD (s30 G-08):** decision `CANCELLED`, BLOCKED
    `AAM-DST-08` with the new id in `detail.verdicts.metrics` (the person must look again).
11. Incidents: TARGET incidents are target-wide (fy ignored, 03 s7.3): any pass of the target with verdict PASS or
    ADOPTED closes them (`guard_passed`), RESOLVED if mailed. Reminders `DecisionReminders`.
12. Adopt decision creation (H5/H6), button "Use this as the backup target": POST `/decisions` `kind=adopt_target`,
    `target`, `from_run_id` (admin, fresh) or `aam decide adopt_target --target <t> --from-run <id>`.
    Action: `write` when the BLOCKED row had `AAM-DST-09` or `AAM-DST-10`; `read` with `seen_marker_id` = the id
    recorded on that row when it had `AAM-DST-08`. The decision is executed by the next pass of that target
    (scheduled or "run now"); it never runs from the web request itself.
13. Safety layering: after an adopt on a populated target (DST-10 case), G1 and G3 still run in the same pass. A
    wrong share with unrelated files makes the dry-run plan many deletes -> COPY_ONLY (F-G3), never a mass delete.

### F-TARGET-GUARD E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-070 | H7 first empty target (flagged) | FR (probe exit 3), FC | setup set `first_run:<t>`; first run, no adopted id | `marker_write` called, re-read ok; `adopted_marker_id` and `baseline_since` set; verdict ADOPTED; run continues; 0 mails | M2 |
| E2E-071 | DST-09 new empty bucket | FR, SS | adopted id set; probe exit 3 | BLOCKED `AAM-DST-09`; 1 ACTION; adopt (write) via CLI; next run ADOPTED; incident closed, RESOLVED | M2 |
| E2E-072 | DST-10 populated without marker -> adopt -> G3 | FR (probe lists 5 entries, no marker; dryrun 3000 deletes), SS | run; adopt write; run | BLOCKED `AAM-DST-10`; then ADOPTED + COPY_ONLY + `AAM-DEL-01`; `baseline_since` not changed | M2 |
| E2E-073 | DST-08 different marker | FR, SS | marker id B, adopted A; adopt read (seen B); run | BLOCKED `AAM-DST-08`; then ADOPTED, `adopted_marker_id=B` | M2 |
| E2E-074 | Read adopt, marker changed again | FR | seen B, marker now C | decision CANCELLED, BLOCKED `AAM-DST-08` with C (PROPOSED G-08) | M2 |
| E2E-075 | No adopted id, marker present | FR | settings key absent (after DB restore) | ADOPTED `read`, no mail | M2 |
| E2E-076 | Marker unreadable | FR (cat returns `not json`) | run | FAILED `AAM-DST-13` | M2 |
| E2E-077 | TARGET incident is target-wide | FR, SS | fy mode; FY X pass BLOCKED DST-10 mailed; adopt; next occurrence PASS on FY X+1 first | incident closed by the first PASS of any FY | M4 |
| E2E-070b | Unflagged missing root (R3) | FR (probe exit 3), FC | no `first_run`, no adopted id, no baseline row | BLOCKED `AAM-DST-09`, no `marker_write`; after `adopt_target write` the next run adopts | M2 |
| E2E-078 | Probe fails | FR (probe exit 1, "no such host") ; (exit 1 unknown text) | two runs | FAILED `AAM-CLD-01` + retry; FAILED `AAM-DST-12`, no retry | M2 |

---

## s7. F-G3 (mass delete, COPY_ONLY, decisions, backstop)

Runs as the plan phase (s2 Part E) and inside the transfer classifier. Ref: 02/09_guard s6 (g3, decide, decisions),
02/07_runner s6 (measure, pass), 02/10_rclone s6 (lines), 02/17_web s6 decisions; 03 s18.6, s3.3, s13 rows 5-9.

1. Dry-run: argv row 5 (`sync --dry-run --track-renames` + CLOUDX or NASX), limit `StepLimitDryRun`.
   D: exit != 0, or any final-attempt error, or stats `errors > 0`, or (stats carries `deletes` and the count of
   planned-delete lines != stats `deletes`) -> FAILED `AAM-DEL-02`; retry row only if the transport classifier says
   retryable (SPK-09 for line/stat shapes).
2. Numbers (pure): `raw` = planned-delete lines; `moves` = planned-move lines; `real = CountRealDeletes(...) = raw`
   [E-12]; `uploads`, `bytes` = planned-copy lines and their `size`.
3. `already` = sum of `files_deleted` of earlier rows of the same (occurrence, fy) (retry rows included; NULL counts
   0; see PROPOSED-ADD s30 G-05 for ABANDONED rows).
4. `allowance = min(max_delete_files, max(min_delete_floor_files, floor((DestFiles + already) * max_delete_percent
   / 100))) - already`, floored at 0 (percent exact in hundredths, 03 s8.1).
5. `expected` = cloud: `real + moves` (cloud transfer does not track renames); NAS: `real`.
   `N = allowance + moves` (cloud) / `allowance` (NAS) [ER-01, decided 2026-11-28 (final value after T-ER01); R3: the old wording `N = expected + allowance` is superseded: the real command can never delete more real files than G3 allowed].
6. Mode (first match):
   D: `real <= allowance` -> SYNC, `--max-delete N`, verdict G3 PASS.
   D: an OPEN `allow_deletes` decision of (target, fy) with `now < expires_at` and
   `remaining_cap = cap - sum(files_deleted of rows with decision_id = it) >= real` -> SYNC with
   `--max-delete = remaining_cap + (moves if cloud)` [ER-01, R3: s29 E-02 resolved],
   `runs.decision_id`, `detail.plan.decision_cap`, verdict G3 PASS.
   D: otherwise -> COPY_ONLY, verdict G3 COPY_ONLY, `fault_code=AAM-DEL-01` at the end.
   W: `runs.mode`, `planned_deletes=real`, `detail.plan` (`planned_deletes_raw, planned_moves, planned_real,
   planned_uploads, planned_bytes, allowance, already_deleted, max_delete, decision_cap, top_folders` (max
   `DiffTopFolders`, grouped by first path segment)).
7. COPY_ONLY end (status COPY_ONLY, reason `g3`, good): raise ACTION `AAM-DEL-01` (class `copy_only`, key
   `copy_only:<t>:<fy or ->:AAM-DEL-01`, not deferred) with count, bytes and top folders; reminders
   `DecisionReminders` (1, 3, 7 days, then every 7 days). Ignoring it is safe: copy continues nightly.
   A COPY_ONLY good row closes `run_failed` incidents but never the `copy_only` incident (F06).
8. Decision creation (H4): "Allow cleanup" / "Allow cleanup and run now" -> POST `/decisions` `kind=allow_deletes,
   target, fy, from_run_id, run_now` (admin, fresh) or `aam decide allow_deletes --target --fy --from-run --yes`.
   `N0` = `planned_real` of the newest COPY_ONLY row of (target, fy); `cap = N0 + max(DecisionToleranceFloor,
   ceil(N0 * DecisionTolerancePercent / 100))`; `expires_at = now + DecisionTTL`; `state=OPEN`; params per 03 s3.3.
   D: `run_now=true` -> also a manual occurrence for the target (s2 M1; 409 rule applies, the decision is still
   created).
9. Decision lifecycle: USED by the first SYNC row that used it and ended good (s2 Part H step 3). A row that used it
   and ended non-good (for example transport FAILED) leaves it OPEN; the retry row may use it with the reduced
   `remaining_cap`. EXPIRED by the tick after `expires_at` (s2 A3). CANCELLED on a backstop hit (step 10).
10. Backstop: transfer classifier row 4 (`MaxDeleteHit`, exit 7 with `MaxDeleteText`, M0 spike 5a) -> BLOCKED
    `backstop` `AAM-DEL-03`, verdict BACKSTOP BLOCK; decision (if `decision_id`) -> CANCELLED; no retry row; ACTION
    (class `blocked`, guard `BACKSTOP`). rclone may already have deleted up to N files (spike 5a: 1). Closes when a
    later SYNC row of (target, fy) records BACKSTOP PASS (PROPOSED G-07).
11. `copy_only` incident closes on a good row of (target, fy) with `mode=SYNC` (`sync_good`), RESOLVED if mailed.

### F-G3 E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-080 | Under the limit | FR (size 1000; 30 delete lines; defaults 500/10 %/20) | run | allowance = min(500, max(20, 100)) = 100; SYNC; cloud `--max-delete 130` | M2 |
| E2E-081 | Boundary real = allowance and +1 | FR | 100 then 101 delete lines | SYNC; then COPY_ONLY + 1 ACTION `AAM-DEL-01` with top folders; transfer argv `copy`, no `--max-delete` | M2 |
| E2E-082 | Renames on cloud | FR (dryrun: 0 delete lines, 2000 move lines) | run | real 0 -> SYNC, `--max-delete = 2000 + allowance` | M2 |
| E2E-083 | Dry-run cannot be trusted | FR | (a) exit 1 transport phrase; (b) stats deletes 5 but 4 lines; (c) error line, exit 0 | (a) FAILED `AAM-DEL-02` + retry; (b),(c) FAILED `AAM-DEL-02`, no retry | M2 |
| E2E-084 | Cumulative across retries | FR (first transfer deletes 60 then transport fail; retry dryrun 50 deletes), FC | run | retry: already=60, allowance = 100 - 60 = 40 (DestFiles+already basis) -> COPY_ONLY | M2 |
| E2E-085 | Decision, then SYNC, USED, RESOLVED | FR, FC, SS | COPY_ONLY with real 312; decide; next run real 330 | cap = 312 + max(20, 63) = 375; SYNC with decision_id, `--max-delete 375 (+moves)`; good -> USED; `copy_only` RESOLVED | M2 |
| E2E-086 | Decision too small | FR | cap 375, next real 380 | COPY_ONLY again, decision stays OPEN | M2 |
| E2E-087 | Decision expires | FC | create; advance `DecisionTTL` + 1 min; tick | EXPIRED; next run COPY_ONLY | M2 |
| E2E-088 | Backstop | FR (transfer exit 7 with `--max-delete threshold reached` lines) , SS | run with decision | BLOCKED `AAM-DEL-03`; decision CANCELLED; no retry row; 1 ACTION | M2 |
| E2E-089 | Allow cleanup and run now | FR, FC | POST `/decisions` `run_now=true` | decision + manual QUEUED rows; run uses it | M5 |
| E2E-090 | Decision survives a transport failure | FR (first SYNC row deletes 100 then transport fail; retry) | run | decision OPEN after row 1; retry remaining_cap = cap - 100; good -> USED | M2 |
| E2E-091 | COPY_ONLY reminders and no false RESOLVED | FC, SS | COPY_ONLY nightly for 15 days | mails at day 0, +1, +3, +7, +14 only; nightly COPY_ONLY rows never close the incident | M2 |
| E2E-092 | percent 0 uses the floor | FR | `max_delete_percent=0`, 20 then 21 deletes | SYNC then COPY_ONLY | M2 |
| E2E-093 | COPY_ONLY with a locked file (PROPOSED G-06) | FR | COPY_ONLY mode, transfer exit 1 locked line | status COPY_ONLY, `locked_paths` set, `AAM-DEL-01` raised | M2 |

---

## s8. F-RETRY (transport retry row)

Ref: 02/07_runner s6 retry, 02/14_notify s6 deferral; 03 s5 rows 3 and 11, s6 `Retry` column, s18.10, s18.4.

1. Trigger: a terminal write FAILED whose fault is retryable: classifier row 3 (`stall|wall|deadline`), row 11, a
   measurement step failure classified retryable (probe, marker, size, dry-run `AAM-DEL-02` "if transport", marker
   write), or a prepare/plan fault with `Retry=yes` in 03 s6 (`AAM-NAS-01/02/05/07`, `AAM-CLD-01/02`, `AAM-TOOL-02`).
2. D: a row with `trigger=retry, reason=transport` already exists for this (occurrence, fy) -> no new row
   (one transport retry per (occurrence, fy), architecture s6.2; **PROPOSED-ADD s30 G-01** names this rule).
3. **PROPOSED-ADD (s30 G-02):** D: `ended_at + RetryAfter > deadline_at - 60 s` -> no retry row (v1 CS4 "a delay that
   fits the budget"); the FAILED incident is not deferred. Else W (same transaction as the terminal write):
   `QUEUED` row with the same `job, target, fy, pass_order, scheduled_for, deadline_at`, `trigger=retry`,
   `reason=transport`, `enqueued_at=now`, `not_before = ended_at + RetryAfter`.
4. Notify: the FAILED incident is held: `held_until = not_before + FollowupGrace`, `followup_run_id = <retry id>`;
   W: `notifications` row outcome `HELD`; no mail (F-NOTIFY N3).
5. The retry row runs every phase again (all guards re-measured; G3 `already` includes the earlier row's deletes).
   Finish and healthcheck wait for it (occurrence end, s2 Part J).
6. Release (03 s18.10): (a) retry good -> the held incident closes (never mailed, no RESOLVED);
   (b) retry non-good -> mail now; if the retry raised the same key, one mail only (the held one is closed
   `superseded_by_followup`); (c) tick sees `now > held_until` and the retry has not started -> mail now;
   (d) crash-loop guard -> mail now.
7. A held incident whose retry row was deleted by the tick (s2 A7) falls back to (c) (s29 E-21).

### F-RETRY E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-095 | Blip heals | FR (transfer exit 1 "connection reset by peer" then exit 0), FC, SS | run; advance 30 min | FAILED + retry row `not_before=+30m`; incident held (`HELD` row); retry SUCCESS; incident closed; 0 mails; healthcheck success only after retry (literal: `/fail`, E-04) | M3 |
| E2E-096 | Retry fails too | FR (both transport), FC, SS | run | 1 ACTION mail at the retry's end (one key -> one mail) | M3 |
| E2E-097 | Retry never starts | FR (another heavy job hangs past `held_until`), FC, SS | run | tick releases hold -> 1 ACTION | M3 |
| E2E-098 | Only one retry | FR (three transport failures) | run | 2 rows only (original + 1 retry) | M3 |
| E2E-099 | Non-retryable | FR (exit 7 auth) , SS | run | no retry row; 1 ACTION at once | M2 |
| E2E-100 | No room in the budget (G-02) | FR, FC | failure 20 min before `deadline_at` | no retry row; ACTION at once | M3 |

---

## s9. F-CATCHUP (server off at the scheduled time)

Ref: 02/08_sched s6, 02/26_app s6 lifecycle, 02/14_notify s6; 03 s18.2, s18.4, s18.10.

1. Server off across one or more scheduled times. On boot: F-START (sweep), then `StartupGrace` (no enqueue).
2. First tick after the grace: s2 A4-A8. `due` = the newest occurrence <= now. D: no row for `due` -> enqueue.
   Older occurrences without rows -> ONE MISSED `gap` row (`missed_count=n`, `fy=''`) -> WARNING `AAM-RUN-06`
   held with the follow-up = the first new row (03 s7.4).
3. The occurrence's `deadline_at = due + max_hours` (budget counts from `scheduled_for`, not from the boot).
   D: `deadline_at - now <= 60 s` at pick time ("budget gone") -> every pass `MISSED/budget`, WARNING
   `AAM-RUN-03` each, not deferred. The next scheduled time runs normally (v1 parity, s5.6 of v1 ARCHITECTURE).
4. D: budget left -> the catch-up runs (a row is a catch-up when `started_at - scheduled_for > CatchupThreshold`,
   label only). Outcome good -> the held `AAM-RUN-06` closes silently (03 s18.10 a).
   **CONFLICT (s29 E-08):** the gap row has `fy=''`; in fy mode no good row has `fy=''`, so by 03 s7.3 the incident
   never closes, stays held forever (its follow-up has started, so release (c) never fires), and keeps the target's
   overdue alert suppressed (R3: only ACTION incidents with a repeat cadence suppress; `AAM-RUN-06` is a WARNING and never does). Flow rule (s30 G-15):
   an incident with `fy=''` of class `run_failed` closes on any good backup row of the target; and a held incident
   whose follow-up has ended is never left held: closed if the follow-up closes it, otherwise mailed now.
   The same applies to `MISSED/superseded` rows of a previous/next FY whose follow-up (the new occurrence's first row)
   is a different FY: the follow-up is the new occurrence's row of the same fy when one exists, else no deferral.
5. Other jobs: for `weekly_report`, `monthly_report` and `maintenance` older occurrences give no MISSED row
   (MISSED is only for `backup` and `weekly_audit`, 03 s4.1; s29 E-07); only the newest due occurrence runs.

### F-CATCHUP E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-105 | Two nights off, boot inside the budget | FR, FC, SS | cloud 18:00, max 6 h; off from day 1 17:00 to day 3 19:00 | due = day 3 18:00; ONE MISSED gap row `scheduled_for=day 1 18:00`, `missed_count=2` (day 1 and day 2); catch-up QUEUED for day 3 18:00; good -> gap incident closed, 0 mails | M1 |
| E2E-106 | Boot after the budget | FR, FC, SS | off 17:00 to 01:00 next day (deadline 00:00) | QUEUED then MISSED `budget` per pass; WARNING `AAM-RUN-03`; next 18:00 runs | M1 |
| E2E-107 | Startup grace | FC | start service at 18:00:30 | no enqueue before 18:03:00; enqueue at the first tick after | M1 |
| E2E-108 | Install day (F04) | FC | install at 10:00 with all schedules in the past today | nothing enqueued until each job's next due after `installed_at` | M1 |
| E2E-109 | Schedule change (F35) | FC | at 17:30 change `cloud.schedule` 18:00 -> 17:00 | no run today; next run tomorrow 17:00 | M1 |
| E2E-110 | Superseded while waiting | FR (NAS job hangs 30 h), FC | cloud occurrence QUEUED behind it; next day's due | old cloud rows MISSED `superseded` with `superseded_by`; queued retry rows of cloud deleted | M1 |
| E2E-111 | Clock jumps | FC | +3 days forward jump; then back | forward: one MISSED gap row + one occurrence; backward: nothing fires twice (row exists for due) | M1 |
| E2E-112 | Gap incident in fy mode closes (CONFLICT fix G-15) | FR, FC, SS | fy mode; gap row + good catch-up | incident closed, 0 mails; watchdog overdue not suppressed later | M4 |
| E2E-113 | Reports have no MISSED rows | FC | server off two Mondays | one weekly report for the newest Monday's period; no MISSED rows for `weekly_report` | M6 |

---

## s10. F-CRASH (power loss or crash in every phase; sweep; crash loop; upgrade reason)

Ref: 02/07_runner s6 sweep/retry/lock, 02/26_app s6, 02/02_store s10; 03 s18.3, s4.4, s5 row 2, s7.4.

### C1. What a crash leaves, per phase

| Phase at the crash | Row status after sweep | Target changed? | Follow-up |
|---|---|---|---|
| `''` (QUEUED, not started) | stays `QUEUED` (never ABANDONED, F18d) | no | runs in id order after restart |
| `prepare`, `guards`, `plan` | ABANDONED `crash`, phase kept | no (03 s4.4); exception: a marker written in guards (adopt) is complete or absent (single object) | after_crash row |
| `transfer` | ABANDONED `crash` | yes, partly (GCS uploads atomic; NAS partial temp files are extras removed by the next sync into `_versions`) | after_crash row; re-measured guards |
| `verify`, `post` | ABANDONED `crash` | transfer done | after_crash row (re-run is cheap, no changes) |
| between passes | finished rows terminal; next passes `QUEUED` | - | remaining passes run (F02) |
| NAS Finish (shutdown sent) | rows terminal | NAS may power off | next occurrence: 445 closed -> flag cleared, then woken again |
| tick transaction | all or nothing (one tx) | - | next tick re-evaluates |
| maintenance `VACUUM INTO` | maintenance row ABANDONED | partial `aam.db.bak-<date>` may exist | auto-restore skips backups failing `quick_check` (F-DB-RESTORE) |
| config save | `.tmp` + rename atomic | - | old or new file, never half |

### C2. Startup sweep (after `backup.lock` is acquired; F-START step 6)

1. Read `maintenance.flag` purpose (before startup step 7 deletes it).
2. Every `RUNNING` row -> ABANDONED, `status_reason=upgrade` if purpose is `upgrade` or `rollback` (R3), else `crash`; `ended_at=now`;
   phase kept. (Rows already set to ABANDONED `stop`/`upgrade` by F-STOP are not RUNNING any more.)
3. For every ABANDONED row with no later row of the same (occurrence, fy):
   - `k` = ABANDONED rows of that (occurrence, fy) with `status_reason = crash` (R3: only unexpected exits count; `upgrade` and `stop` do not).
   - D: `k >= CrashLoopAbandons` -> no new row; raise ACTION critical `AAM-RUN-05` (class `crash_loop`); release every
     held incident of that (occurrence, fy) at once (03 s18.10 d).
   - D: `deadline_at` in the future (R3: report and maintenance rows have `scheduled_for + LightJobWindow`; they are retried once too) -> QUEUED retry row, `reason=upgrade` if the ABANDONED reason is `upgrade`, else
     `after_crash`; same `scheduled_for, deadline_at, fy, pass_order`; `not_before=NULL`. Raise ACTION `AAM-RUN-04`
     held with this follow-up.
   - D: `deadline_at` NULL or past (budget gone, or a report/maintenance row) -> no row; ACTION `AAM-RUN-04` for
     backup rows, not deferred (see s29 E-18 for reports).
4. `QUEUED` rows stay `QUEUED`.
5. **PROPOSED-ADD (s30 G-05):** the runner stores the latest stats `deletes` in `detail.progress.deletes`; the sweep
   copies it into `files_deleted` of the ABANDONED row so the cumulative G3 `already` (v1 XR-1) sees deletes made
   before the crash.
6. `gofrs/flock` lock of a crashed process is released by the OS (SPK-21).

### F-CRASH E2E tests (process kill = `TerminateProcess` of the test service process; FR child dies with the Job Object)

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-115 | Crash while QUEUED | FR, FC | kill with 2 QUEUED rows; restart | no ABANDONED; both run; 0 mails | M1 |
| E2E-116 | Crash in prepare / guards / plan | FR (sleep inside each step), FC, SS | kill in each phase; restart | ABANDONED `crash` with the phase; after_crash row; FR call log: no transfer before the kill; good -> 0 mails | M1 |
| E2E-117 | Crash in transfer | FR (`hang` during transfer), FC, SS | kill; restart | ABANDONED phase `transfer`; after_crash row re-runs probe..dryrun; good -> 0 mails | M1 |
| E2E-118 | Crash in verify / post | FR, FC | kill during check | ABANDONED phase `verify`; retry SUCCESS | M2 |
| E2E-119 | Crash between passes | FR, FC | fy mode; kill after pass 1 terminal | pass 2/3 QUEUED run after restart; occurrence not re-fired | M4 |
| E2E-120 | Crash loop | FR (`hang`), FC, SS | kill; restart; kill during the after_crash row; restart | second ABANDONED -> no third row; 1 CRITICAL `AAM-RUN-05`; held `AAM-RUN-04` released | M1 |
| E2E-121 | Upgrade stop not counted | FR, FC | maintenance.flag `upgrade`; stop; start; kill (crash) during the upgrade retry; restart | reasons upgrade then crash; after the crash: k = 1 -> after_crash row (no crash loop) | M7 |
| E2E-122 | Crash after the budget | FR, FC, SS | kill; restart after `deadline_at` | ABANDONED, no retry row, 1 ACTION `AAM-RUN-04` at once | M1 |
| E2E-123 | Deletes before a crash counted (G-05) | FR (transfer deletes 80 then hang), FC | kill; restart | ABANDONED `files_deleted=80`; retry `already=80` | M2 |
| E2E-124 | Lock released after a crash (SPK-21) | VM | kill -9 holder; start a second process | second acquires the lock | M1 |

---

## s11. F-WATCHDOG (`aam.exe watchdog`, SYSTEM, every `WatchdogEvery`, and at boot + `WatchdogBootDelay`)

Ref: 02/18_watchdog s6, 02/21_winsys s6, 02/14_notify s6; 03 s9 watchdog constants, s10.3, s10.6, s10.7, s12 3000.
The watchdog never starts a backup and never runs rclone (01 s5). It must exit within `WatchdogMaxRuntime`.

Execution order (rule numbers as in the architecture s7.6):

1. **Rule 0.** D: `run\maintenance.flag` younger than `MaintenanceFlagMaxAge` -> exit 0 at once (F16). An older flag is
   logged and ignored.
2. Load `run\watchdog_state.json` (missing = empty; unparsable = empty + log). W: `last_run`.
3. **Rule 1 (SCM).** Query service `AamBackup`.
   D: `STOPPED` and start type automatic -> D: `len(starts within the last hour) >= ServiceStartsPerHour` -> raise
   ACTION critical `AAM-SVC-03` (once per `FailureRepeat`), do not start. Else start it; append to `starts`;
   Event Log 3000. D: the start call fails -> ACTION critical `AAM-SVC-01`.
   D: `STOP_PENDING` for more than `StopPendingKill` (pending since = first watchdog run that saw it, kept in state)
   -> terminate the service process (the Job Object takes rclone with it); append to `kills`; WARNING `AAM-SVC-02`;
   Event Log 3000.
4. **Rule 2 (heartbeat).** Only when the service is `RUNNING`: age = now - `heartbeat.at` (mtime if unparsable).
   D: age > `HeartbeatStaleKill` (OD4) -> terminate the process whatever the lock state; WARNING `AAM-SVC-04`; Event
   Log 3000. SCM recovery (1/5/15 min) or rule 1 on the next run restarts it. The killed run is swept as
   ABANDONED `crash` (F-CRASH).
   D: age fresh and an open `service` incident exists -> close it (`service_ok`, RESOLVED if mailed).
5. **Rule 4 (fallback) gate.** Try to load `config.toml` (strict) and open `aam.db` read-only.
   D: config invalid -> fallback mail `AAM-SYS-12` (critical) through `last_good_alerts.json` (SMTP settings +
   DPAPI-decrypted password) unless `fallback_sent["AAM-SYS-12"]` is younger than `FailureRepeat`; W: state; Event
   Log 3000; skip rule 3; exit.
   D: DB does not open / `quick_check` fails / reader version refused -> fallback mail `AAM-SYS-11` (critical), same
   cooldown; skip rule 3; exit.
   D: `last_good_alerts.json` missing or unreadable -> Event Log 3000 only (no mail possible).
   All other watchdog mails in this run go through the normal notify path (incidents in the DB) when config and DB
   are fine; when not, through the fallback with the same cooldown per code.
6. **Rule 3 (overdue).** For each enabled target: `last_good` = newest good backup row `started_at`.
   `period` = the schedule's period (1 d daily, 7 d weekly, month length for monthly).
   D: target in first-upload state -> skip (dashboard shows "first upload in progress, N GB left").
   D: an open ACTION incident of the target with a repeat cadence exists (03 s7.3 overdue suppression) -> skip; WARNING
      and never-repeating incidents do not suppress (R3: s29 E-12 applied; F28 narrowed).
   D: `now > last_good + period + max_hours + OverdueGrace` (no good row: `installed_at` as `last_good`) -> raise
   ACTION `AAM-SYS-03` (class `stale`, key `stale:<t>:-:AAM-SYS-03`, repeats `FailureRepeat`). Closes on any good
   backup row of the target (runner side), RESOLVED if mailed.
7. Write state atomically (`starts` trimmed to the last hour). Exit 0 always (03 s15).

### F-WATCHDOG E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-125 | Fresh flag; stale flag | FW, FC | flag 1 h old; flag 3 h old | first: no SCM call; second: logged, rules run | M1 |
| E2E-126 | STOPPED -> start; 4th in an hour | FW (SCM STOPPED), FC, SS | 4 watchdog runs within 50 min | 3 starts, Event Log 3000 x3; 4th: no start, 1 CRITICAL `AAM-SVC-03` | M1 |
| E2E-127 | Start fails | FW (start error) , SS | run | 1 CRITICAL `AAM-SVC-01` | M1 |
| E2E-128 | STOP_PENDING too long | FW, FC, SS | STOP_PENDING seen at t0, still at t0+11 min | process terminated; WARNING `AAM-SVC-02` | M1 |
| E2E-129 | Heartbeat stale | FW, FC, SS | heartbeat 31 min old, RUNNING | kill; WARNING `AAM-SVC-04`; next run with fresh heartbeat closes incident (`service_ok`) with RESOLVED | M1 |
| E2E-130 | Overdue | FC, SS | cloud daily, last good 31 h ago + max 6 h + grace 2 h exceeded | 1 ACTION `AAM-SYS-03`; repeats at +12 h; good run -> RESOLVED; first-upload target and target with open incident skipped | M1 |
| E2E-131 | Config invalid fallback | FW, FC, SS | write an unknown key into config.toml; run twice in 12 h; once after 12 h | 1 CRITICAL `AAM-SYS-12` via `last_good_alerts.json`, second suppressed, third sent | M1 |
| E2E-132 | DB unrecoverable fallback | FW, SS | corrupt DB and all backups | 1 CRITICAL `AAM-SYS-11` | M1 |
| E2E-133 | Runtime bound | FW (SCM call hangs) | run | exits within `WatchdogMaxRuntime`, logs timeout | M1 |

---

## s12. F-NOTIFY (incident lifecycle)

Ref: 02/14_notify s6 (incidents, deferral, repeats, locked, compose, banner, healthcheck, eventlog, lastgood),
02/15_mail s6/s7, 02/03_status s6 (ClosesIncident); 03 s3.4, s3.5, s7, s18.10, s18.12, s18.13.

**N1. Close (every terminal row first).** For each open incident of the row's target: D: `status.ClosesIncident`
(run-based classes `run_failed`, `blocked`, `copy_only`, `crash_loop`, `stale`, `audit`) says the row closes it
(same fy, except TARGET-guard incidents and the PROPOSED fy-'' rule G-15) -> `closed_at=now`, `close_note`;
D: `first_mailed_at` set and the class sends RESOLVED (03 s7.3) -> send RESOLVED (`In-Reply-To`/`References` =
`root_message_id`). Never-mailed incidents close silently.

**N2. Raise.** Key per 03 s7.2. D: no row -> insert (`opened_at=now`, `sends=0`). D: closed row -> reopen as a fresh
lifecycle (`closed_at=NULL, opened_at=now, sends=0, first_mailed_at=NULL, held_until=NULL`). D: open row ->
update `last_run_id`, `detail_json`; D: severity rises WARNING -> ACTION -> update `kind` and send at once
(escalation). W: `incidents`, event `incident`.

**N3. Hold (03 s18.10).** D: a follow-up row exists (transport retry, after_crash/upgrade row, newer occurrence's
first row for MISSED gap/superseded) and the incident is not BLOCKED/COPY_ONLY/CHECK_FAILED/critical/non-retryable
-> `held_until`, `followup_run_id`; W: `notifications` outcome `HELD`; no mail. Else -> N4.

**N4. Send.** Compose (fault 4-part text + dashboard link `<public_url>/runs/<id>`), subject per 03 s7.1 (critical
codes `[AAM CRITICAL]`), recipients `alerts` (fallback `reports`). `mail.Send` (go-mail, `SMTPTimeout`, up to
`MailAttempts` with `MailBackoff` on 4xx/network; 5xx permanent; 535 = `AAM-MAIL-01`).
W: `notifications` row (`SENT` / `FAILED_TEMP` / `FAILED_PERM` / `NO_RECIPIENTS`), `smtp_code`, `message_id`;
incident `first_mailed_at` (first time), `root_message_id` (first time), `last_sent_at`, `sends += 1`.
D: send failed -> settings `mail_banner={"code":"AAM-MAIL-01|02","since":now}`, Event Log 2100. D: SENT -> clear
`mail_banner`. Every ACTION is also visible in the Event Log through the run end (2002/2003) or watchdog (3000).

**N5. Release (on each follow-up terminal row and in the tick).** (a) follow-up good -> N1 closes; (b) follow-up
non-good -> N4 now (same key raised by the follow-up -> one mail; the held one closed `superseded_by_followup`);
(c) `now > held_until` and the follow-up has not started -> N4; (d) crash-loop -> N4.
PROPOSED-ADD G-15: a held incident whose follow-up has ended and that N1 did not close -> N4 now.

**N6. Repeats (light worker after each tick).** For open, mailed incidents:
| Class | Next send |
|---|---|
| `run_failed`, `crash_loop`, `stale`, `clock`, `audit` (ACTION), `service` (ACTION) | `last_sent_at + FailureRepeat` |
| `blocked`, `copy_only`, `locked` | `first_mailed_at` + 1 d, + 3 d, + 7 d, then every 7 d (`DecisionReminders`) |
| WARNING kinds, `final`, `retired_changed`, `shutdown`, `system`, `mail` | never |

**N7. Other closers (owner module).** `locked` (runner, s18.12 `file_copied`), `clock` (`clock_ok`), `final`
(F-FY), `retired_changed` (decisions), `shutdown` (Finish `shutdown_ok`), `service` (watchdog `service_ok`),
`system` (`condition_gone` at the next check by its owner: maintenance for `AAM-FY-03`, startup for `SYS-11/12`),
`mail` (next SENT).

**N8. Locked-files escalation (03 s18.12; pure `notify/locked.go`).** On each terminal backup row of (target, fy)
(not MISSED/RETIRED): for each path P (case-insensitive) in the recent rows' `locked_paths` (beyond the cap from
`locked.txt`): D: P in each of the newest `LockedEscalationRuns` rows, or P in every row since `baseline_since` with
at least 2 such rows -> raise ACTION `AAM-LCK-01` key `locked:<t>:<fy>:AAM-LCK-01:<12 hex>` (text "P has not been
backed up for N days..."). D: a good row where P is absent from `locked_paths` (or P no longer exists in the source)
-> close `file_copied`.

**N9. INFO and REPORT.** INFO (`AAM-RUN-07`) and REPORT mails go to `reports` (fallback `alerts`), no incident,
`notifications.incident_key=NULL`.

**N10. Event Log.** Run end (s2 I2); mail failure 2100; watchdog 3000.

**N11. `last_good_alerts.json`.** Rewritten atomically after every successful config load by the service (F-START
step 2, F-SETTINGS).

**N12. Healthcheck.** s2 Part B step 4 and Part J step 2.

### F-NOTIFY E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-135 | ACTION, repeat, RESOLVED threading | FR, FC, SS | non-retryable FAILED; +12 h; good run | mail 1 at once, mail 2 at +12 h (same key), RESOLVED with `In-Reply-To = root_message_id`; `sends=2` | M2 |
| E2E-136 | WARNING never repeats; escalation | FR, FC, SS | PARTIAL time_limit 3 nights (same key `run_failed:<t>:<fy>:AAM-RUN-01`); then a WARNING incident whose next raise is ACTION (test seam on the same key) | WARNING once; escalation sends at once | M2 |
| E2E-137 | Never mailed -> no RESOLVED | FR, FC, SS | held incident healed | 0 mails, closed | M2 |
| E2E-138 | Reopen after close | FR, FC, SS | fail, heal (RESOLVED), fail again | fresh lifecycle, new `root_message_id` | M2 |
| E2E-139 | Recipients fallback | SS | `alerts=[]`, `reports=[x]` | ACTION goes to x | M1 |
| E2E-140 | Gmail 535 | SS (535 5.7.8) | ACTION | `FAILED_PERM`, `mail_banner` MAIL-01, Event Log 2100; next SENT clears the banner | M1 |
| E2E-141 | 4xx retried | SS (421 twice then 250) | ACTION | 3 attempts, SENT, one notifications row SENT | M1 |
| E2E-142 | Critical subject | SS | crash loop | subject starts `[AAM CRITICAL]` | M1 |
| E2E-143 | Close rules per class (table-driven) | FR, FC, SS | one case per 03 s7.3 row, incl. COPY_ONLY row not closing `copy_only`, BLOCKED G1 closed only by G1 PASS, other-FY good row not closing | each row per 03 s7.3 | M2 |
| E2E-144 | Locked escalation (a) and (b) | FR, FC, SS | (a) same path locked 7 nights; (b) a path locked in both of the first 2 rows since `baseline_since` | 1 ACTION `AAM-LCK-01` each; path copied next night -> closed `file_copied`, RESOLVED | M6 |
| E2E-145 | Event Log on every run end | FR, FW | one row per status | IDs per 03 s4.1 | M2 |

---

## s13. F-AUDIT (weekly audit + retired-FY watch)

Ref: 02/13_verify s6 (audit, retiredwatch), `core/audit` (spec 13 component), 02/07_runner s6, 02/12_nas s6;
03 s18.11, s13 rows 12/13, s4.4 audit phases.

Triggers: tick for (`weekly_audit`, `<target>`) with `jobs.weekly_audit` (**PROPOSED-ADD s30 G-12:** the job table has
one `weekly_audit` row per enabled target, cloud before nas, same spec; budget `jobs.audit_max_hours` each);
POST `/trigger/weekly_audit` (admin, fresh); `aam run weekly_audit --target <t>`.

1. Enqueue as s2 Part A with `job=weekly_audit`: passes = the backup pass set of that target at enqueue time
   (03 s18.7); `deadline_at = scheduled_for + jobs.audit_max_hours`. MISSED gap/superseded/budget apply.
2. Heavy worker picks rows FIFO (s2 Part B).
3. `prepare`: clock check, version, runtime disk, secrets, `Target.Prepare` (NAS: one wake for all passes; the second
   pass finds 445 open).
4. `check`: argv row 12 (cloud) or 13 (nas). (R3, 03 s18.11, E-05 accepted) Two-way ONLY when the newest backup row of
   (target, fy) is good, `mode=SYNC` and `deletes_held=false`; otherwise `--one-way`. Limit = remaining audit budget.
5. Verdict (pure `verify.DecideAudit`): exit 0 -> VERIFIED; exit 1, parsable diff, every difference's source mtime >
   `started_at` of the newest good backup row of (target, fy) -> PENDING_BACKUP; transport fault or unparsable output
   -> AUDIT_INCOMPLETE `AAM-AUD-02`; else AUDIT_FAILED `AAM-AUD-01`. W: `detail.audit` (`verdict, differences,
   pending, one_way`). (`-` and `!` symbols: SPK-06.)
6. `post`: nothing on the target.
7. Occurrence end: **PROPOSED-ADD (s30 G-10):** incidents are evaluated once for the occurrence: any AUDIT_FAILED ->
   raise ACTION `AAM-AUD-01` (`audit:<t>:-:AAM-AUD-01`); else any AUDIT_INCOMPLETE -> raise WARNING `AAM-AUD-02`;
   else (all VERIFIED / PENDING_BACKUP) -> close class `audit` (`audit_ok`), RESOLVED if mailed. Event Log per row.
   NAS Finish: **PROPOSED-ADD (s30 G-11):** shutdown if `nas.shutdown_after_backup` and `nas_woken_by_us`, whatever
   the verdicts (read-only job), with the s3 N9 steps 3-5 verification.
8. Retired-FY watch (H18), after the passes: for each (target, fy) with `fy_state=retired`: newest mtime under
   `source.path\<fy>` (`source` mtimes; listing only, no hashing). D: > `fy_retired_at` -> raise WARNING `AAM-FY-02`
   (class `retired_changed`, key `retired_changed:<t>:<fy>:AAM-FY-02`, never repeats; an open one is not re-mailed);
   W: `detail.audit.retired_changed` on the last row. The mail offers "Back up this FY for 7 more days"
   (`extend_final`, only for `Prev(current)`, G-14). Closes on `extend_final` or `retire_folder` (`decision`).
9. Audit statuses never change data age (`IsGood` is backup only).

### F-AUDIT E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-150 | VERIFIED closes audit incident | FR, FC, SS | open `audit` incident (mailed); check exit 0 | VERIFIED; RESOLVED | M6 |
| E2E-151 | PENDING_BACKUP | FR, FC | diff `* a` with source mtime after the newest good backup start | PENDING_BACKUP, no mail | M6 |
| E2E-152 | AUDIT_FAILED | FR, SS | diff `* a` with old mtime | AUDIT_FAILED, 1 ACTION `AAM-AUD-01` | M6 |
| E2E-153 | AUDIT_INCOMPLETE | FR, SS | check exit 1 with "no such host" | AUDIT_INCOMPLETE, 1 WARNING `AAM-AUD-02` | M6 |
| E2E-154 | One-way unless last run was a clean SYNC | FR | newest backup row `deletes_held=true`; again with newest row FAILED; again with newest row SUCCESS/SYNC/`deletes_held=false` | argv has `--one-way` in the first two, no `--one-way` in the third (R3) | M6 |
| E2E-155 | One NAS wake, one shutdown | FR, FW, FC | fy mode 2 passes | 1 magic packet; shutdown once after the last pass | M6 |
| E2E-156 | Retired-FY watch | FR, FC, SS | FY retired at T; touch a file in it at T+1 d; audit; audit again | 1 WARNING `AAM-FY-02` only; `extend_final` closes it, no RESOLVED | M6 |
| E2E-157 | Audit budget | FR (pass 1 check sleeps to the deadline) | 2 passes | pass 2 `MISSED/budget` | M6 |

---

## s14. F-REPORTS (weekly / monthly)

Ref: 02/16_report s6 (period, model, html, csv, pdf), 02/07_runner s6 light worker, 02/14_notify s6 compose;
03 s7.1 REPORT, s9 `WeeklyReportSchedule`, `MonthlyReportSchedule`, s6 `AAM-RPT-01`.

1. Tick for (`weekly_report`, `''`) with `WeeklyReportSchedule` when `jobs.weekly_report=true`; (`monthly_report`, `''`)
   with `MonthlyReportSchedule` when `jobs.monthly_report=true`. No MISSED rows (s9 step 5). One QUEUED row,
   `deadline_at=NULL`.
2. Light worker: RUNNING, `phase=run`. Period (R3) = the half-open IST interval ending at the report's OWN `scheduled_for`
   (weekly: `[scheduled_for - 7 d, scheduled_for)`; monthly: `[scheduled_for - 1 calendar month, scheduled_for)`), not `now`, so a late report covers the right period
   and the Monday 01:00 NAS night (before Monday 08:00) is inside the week it belongs to. A backup row belongs to a period
   by its occurrence `scheduled_for`. A report with `ABANDONED` status is retried once (03 s18.3, R3).
3. Model (pure) from runs, incidents, decisions, latest audit per target (R3: a period with 0 runs is `AAM-RPT-01`; recipients per 03 s3.5 `NO_RECIPIENTS`): per target and FY totals, last good copy,
   problems with "resolved" checked against full history, open decisions (incl. COPY_ONLY reminders), mail health.
   D: no backup rows in the period -> line `AAM-RPT-01`, badge not PROTECTED -> subject word `ATTENTION:`.
4. Render HTML body + CSV attachment (PDF from M7). Send REPORT to `reports` (fallback `alerts`).
   W: `notifications` (kind REPORT, `incident_key=NULL`); row SUCCESS when SENT, else FAILED (mail banner per N4).
   Event Log 2000/2002.
5. Dashboard downloads `/reports/{kind}/{period}.{html|csv|pdf}` render the same model on demand (no mail).

### F-REPORTS E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-160 | Weekly report | FC, SS | runs over 8 days; Monday 08:00 tick | REPORT subject `Weekly backup report <from>..<to>`; CSV attached; period excludes day 8 | M6 |
| E2E-161 | Empty period | FC, SS | no runs | `ATTENTION:` subject, `AAM-RPT-01` line | M6 |
| E2E-162 | Disabled | FC, SS | `jobs.weekly_report=false` | no row, no mail | M6 |
| E2E-163 | Late report | FC, SS | server off Mon 07:00-11:00 | report at ~11:03 covers the previous week | M6 |
| E2E-164 | Monthly + PDF | FC, SS | 1st 08:30 | monthly subject `Monthly backup report <Mon YYYY>`; PDF attached at M7 | M6/M7 |

---

## s15. F-MAINT (daily maintenance)

Ref: `core/maint` (spec 07 owns RUN-3xx), 02/05_fy s6 folders/final, 02/02_store s6 retention/backup,
02/25_runlog s6 purge, 02/27_clockcheck s6; 03 s9 `MaintenanceSchedule`, `RetentionDays`, `DBBackupsKept`.

1. Tick (`maintenance`, `''`) at `MaintenanceSchedule`. Light worker, `phase=run`.
2. Clock check (F-CLOCK): W: `clock_last`. Result decides step 4-5.
3. Decisions: expire OPEN `allow_deletes` past `expires_at` (same rule as the tick; idempotent; s29 E-03).
4. FY folders (fy mode; D: `AllowsFYActions()`: clock OK, or UNVERIFIED and not forward-suspect, 27 s3):
   `fy.FoldersToCreate(now, cfg)` -> `source.CreateFYFolder` + `README_FY.txt`. D: failure -> WARNING `AAM-FY-03`
   (class `system`). D: folder now exists and a `system` FY-03 incident is open -> close (`condition_gone`).
5. Previous-FY deadline (F-FY Y6) - D: `AllowsDeadlineAction()`: clock `OK`, or UNVERIFIED with `Plausible` and not forward-suspect (EC-CLK-1 DECIDED 2026-11-28, OWNER_DECISIONS_2026-11-28.md decision 2; 03 s18.7). UNVERIFIED without the plausibility check gives no deadline action.
6. Retention: `store.PurgeRuns` (runs older than `RetentionDays`, never the newest good row per (target, fy)),
   notifications older than `RetentionDays`, `runlog.PurgeOlderThan(logs, RetentionDays)` and `run_logs`.
   Event `retention`.
7. DB backup: `VACUUM INTO aam.db.bak-<YYYY-MM-DD>`; keep the newest `DBBackupsKept`.
8. Terminal: SUCCESS, or FAILED with the first failing step's fault (`AAM-SYS-13` for an unexpected error) - a failed
   step does not stop later steps. Event Log 2000/2002.

### F-MAINT E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-165 | Retention keeps newest good row | FC | rows 91-100 days old incl. the only good row of (nas, FY X) | that row kept, others purged; logs/run_logs day folders > 90 d removed | M1 |
| E2E-166 | DB backups keep 7 | FC | 9 days of maintenance | 7 `aam.db.bak-*` files | M1 |
| E2E-167 | FY actions skipped on skew | FC, clock SKEWED | activation day | no folder, no deadline action; clock incident | M4 |
| E2E-168 | Folder creation failure | FC, deny create on the parent | activation day | WARNING `AAM-FY-03`; fixed next day -> closed `condition_gone` | M4 |

---

## s16. F-RESTORE (H12)

Ref: 02/23_restore s6, 02/17_web s6 restore page, `docs/runbooks/nas-restore.md`, `gcs-noncurrent-restore.md`
(SPK-13); 03 s13 row 15, s9 `RestoreRoot`.

**NAS (no tool).** 1. Dashboard GET `/restore` (viewer) shows the UNC paths of the mirror (`nas.path`) and of the
`_versions` folder (`<nas.path>\_versions` in fy mode, `<parent of nas.path>\_versions` in whole_drive) and the
folder naming `<YYYY-MM-DD_HHmm>[_<fy>]`. 2. The person opens them in Explorer with their own share rights and
copies files out. Nothing is written by AAM.

**Cloud (current versions).** 1. Start-menu shortcut "Restore from cloud" runs `aam restore` (interactive).
2. Numbered prompts: FY (fy mode; list of FY prefixes from the bucket via `lsjson`), folder (optional), destination
   (default `RestoreRoot\<YYYYMMDD-HHmmss>`). 3. argv row 15 (`copy ... --ignore-existing`) into a new stamp folder; never
   into the source, never overwriting. 4. Exit 0 -> "done, N files in <path>"; else print the rclone error, exit 1.
5. It does not take `backup.lock` (read-only on the target) and may run while a backup runs.
Note (s29 E-13, R3 resolved by ER-02): `secrets.dpapi` is readable only by SYSTEM, Administrators (elevated) and the service identity, so the
shortcut runs elevated (G-20 accepted); 03 s15 now says `restore` needs elevation (exit 3 when not elevated).

**Cloud noncurrent (older) versions.** rclone cannot list GCS noncurrent versions (GO spike); the restore page links
the runbook `gcs-noncurrent-restore.md` (Cloud Console), proven at M2 (SPK-13).

### F-RESTORE E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-170 | `aam restore` never overwrites | FR (copy writes files) | scripted stdin answers; destination already has `a.txt` | argv has `--ignore-existing`, new stamp folder, exit 0 | M6 |
| E2E-171 | Restore page | - | GET `/restore` as viewer in both modes | correct UNC paths and runbook link | M5 |
| E2E-172 | Noncurrent restore proof | trial box, real GCS test prefix | runbook steps | old version recovered (LIVE, SPK-13) | M2 |

---

## s17. F-SETUP (wizard -> install -> doctor -> first upload -> RUN-07)

Ref: 02/30_installer s6, 02/20_setup s6 (install, account, acl, firewall, service, task, answers, probes),
02/19_doctor s6, 02/21_winsys s6, 02/07_runner s6 firstupload; 03 s10.8, s3.7, s9 setup constants, H1, H7, H8, H16.

1. **Wizard (Inno, M7).** Pages collect only: firm name, source mode + folder, GCS key file + bucket (+ prefix), NAS on/off,
   NAS UNC path, NAS user/password (R3: entered explicitly whenever the NAS is not in a shared domain, which is the normal case:
   the hidden random `.\AamBackupSvc` password does not exist on the NAS, so the probe in step 6 uses the configured NAS credential), Gmail address +
   app password, alert and report recipients, ONE admin password, healthcheck URL (prefilled for managed clients, OD5).
   SMTP host/port, sender (= Gmail address), `public_url`, MAC (ARP) and broadcast (NIC mask) are filled
   automatically. The wizard writes the answers file (03 s10.8) and runs `aam install --answers <file>` elevated.
2. **Answers.** `aam install` reads the file, overwrites it with zeros and deletes it before anything else.
   D: not elevated -> exit 3. (R3) D: the service `AamBackup` already exists (re-run or reconfigure) -> write `maintenance.flag`
   (purpose `upgrade`), stop the service and wait for it to stop BEFORE any file, ACL, config or account change; start it again at step 8.
3. **Account (OD2).** D: `service_account=""` -> create or update `.\AamBackupSvc` (random 32-char password,
   PasswordNeverExpires); else use the given account and password. Grant `SeServiceLogonRight` and
   `SeBackupPrivilege` (LSA). (R3) The right alone does not enable the privilege in the token: the service calls
   `winsys.EnablePrivilege("SeBackupPrivilege")` before it spawns rclone (SPK-11 must pass as `.\AamBackupSvc`, not as an administrator).
4. **Files and ACLs.** `Root` folders (`run`, `logs`, `run_logs`, `tls`); ACLs per 03 s10.1 (Root inheritance removed,
   Full SYSTEM + Administrators, Modify service identity); source parent: create-folder for the service identity,
   this folder only (F34).
5. **Config and secrets.** Write `config.toml` (strict schema 1, validated; D: invalid -> exit 1 with the problem);
   `secrets.dpapi` with `smtp_password` (spaces stripped), `gcs_key_json` (validated), `nas_password`, a new
   `session_key`. DB created + migrated. Settings: `admin_hash`; `installed_at=now` (first install only);
   `baseline_since:<target>=now` for each enabled target; `first_run:<target>=1` only for a target the owner confirmed in the wizard as new and empty (R3, 03 s3.7).
6. **Probes.** NAS: WNet + list with the configured NAS credential (R3: the service identity is tried only when `nas.username` is empty,
   i.e. a domain or same-account NAS); D: access denied -> the wizard asks again for a NAS user (OD3). ARP MAC (SPK-20). Shutdown probe (R3: run by the installing administrator, so it proves only that the NAS accepts a remote shutdown request from an administrator, NOT that the service identity may; the service identity is proven by the first real shutdown, SPK-18, and doctor shows "not yet verified" until then): D: the NAS is not Windows or the probe is refused ->
   `nas.shutdown_after_backup=false` and the wizard says so (H16).
7. **Windows objects.** Event Log source `AamBackup`; firewall rule `FirewallRule` (`remoteip=localsubnet`); service
   `AamBackup` (Automatic Delayed Start, recovery 1/5/15 min, account from step 3); Scheduled Task `\AAM\Watchdog`
   (SYSTEM, every `WatchdogEvery`, at boot + `WatchdogBootDelay`). Each step idempotent (a re-run changes nothing
   that is already right).
8. **Start and doctor.** Start the service (F-START; TLS cert created on first start). Run `doctor`. For each target
   whose doctor checks pass, enqueue the first upload: `aam run backup --target <t>` (manual occurrence; the target is
   in first-upload state, so `deadline_at = now + FirstUploadSessionHours`). D: doctor fails for a target -> show the
   failing checks; no enqueue for that target (the nightly schedule still runs it); install exit code (R3, one rule): 1 when the GCS probe or config validation fails (everything installed stays in place; re-running `aam install` is idempotent), 0 with warnings when only a NAS or mail probe fails (that target is not enqueued; `aam doctor` explains). The last page: dashboard URL + "Your browser will warn once. Click Advanced, then Continue."
   (H13) + "If you do not get Monday's weekly report, call us."
9. **First-upload sessions (S-steps; H8 automatic).**
   - S1 First pass: guards -> target empty, no adopted id, `first_run` set -> H7 auto-adopt (F-TARGET-GUARD step 4), `baseline_since`
     re-set, `first_run` cleared; G1 PASS; G3: dry-run on an empty destination plans 0 deletes -> SYNC.
   - S2 Transfer with `--max-duration` = remaining of the 10 h session; `bwlimit` timetable applies.
   - S3 D: exit 10 -> PARTIAL `first_upload` (classifier row 5 with `FirstUpload=true`): no mail, no fault; verify
     skipped.
   - S7 Continuation (in the terminal transaction): **PROPOSED-ADD (s30 G-09):** D: no `QUEUED` row of (`backup`,
     target) exists -> one `QUEUED` row per pass of this occurrence that ended PARTIAL `first_upload`:
     `trigger=retry, reason=first_upload, scheduled_for=now` (03 s18.1), `deadline_at = now + FirstUploadSessionHours`,
     appended at the back of the FIFO (other targets and the audit interleave). A crash during a session follows
     F-CRASH (its deadline is its own session cap). A scheduled occurrence that arrives first deletes the queued
     continuation (s2 A7) and does the same work with a 10 h cap (first-upload state at its enqueue).
   - S8 While in first-upload state: watchdog overdue skipped; dashboard hero "first upload in progress, N GB left"
     (`detail.first_upload`).
   - S9 First good backup row of the target with `started_at >= baseline_since` -> INFO `AAM-RUN-07` "Initial backup
     complete: nightly protection active" (once; the state ends because a good row now exists).

### F-SETUP E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-175 | Install from answers | FW, FR, SS | `aam install --answers a.json` | answers file zeroed and gone; account + rights calls; ACL argv; config, secrets, DB, settings `installed_at`, `baseline_since`; service + task + firewall created; doctor run; manual QUEUED rows per target | M1 (CLI) / M7 (wizard) |
| E2E-176 | Idempotent re-run | FW | install twice | second run changes nothing, exit 0, `installed_at` unchanged | M1 |
| E2E-177 | NAS needs its own user (OD3) | FW (WNet access denied for the service identity, ok for user) | install | `nas.username` written, `nas_password` in secrets | M3 |
| E2E-178 | Non-Windows NAS | FW (shutdown probe refused) | install | `nas.shutdown_after_backup=false` | M3 |
| E2E-179 | Not elevated | FW | install | exit 3, nothing written | M1 |
| E2E-180 | First-upload sessions | FR (transfer exit 10 twice, then exit 0), FC, SS | install, run sessions | session 1, 2 PARTIAL `first_upload`, 0 mails; continuation rows at the back; the other target's nightly runs between; session 3 SUCCESS -> 1 INFO `AAM-RUN-07` | M3 |
| E2E-181 | Crash during a session | FR (`hang`), FC | kill; restart | ABANDONED + after_crash row with the session's deadline | M3 |
| E2E-182 | Nightly continues the upload | FR (exit 10), FC | scheduled 01:00 arrives while a continuation is queued | continuation deleted; scheduled rows with `deadline = 01:00 + 10 h` | M3 |
| E2E-183 | Backup semantics as `.\AamBackupSvc` (SPK-11) | VM / trial box | DENY ACE folder | file copied (else owner decision before M3 close) | M3 |

---

## s18. F-START / F-STOP (service lifecycle)

Ref: 02/26_app s6 (lifecycle), 02/01_config s6, 02/02_store s6/s10, 02/07_runner s6 (lock, sweep), 02/17_web s6 (tls),
02/21_winsys s6 (service); 03 s3.8, s10.4, s12.

### F-START

1. chdir to the exe folder. Open the app log.
2. Load `config.toml` (strict). D: a secret key name present -> error "a secret must not be in config.toml; use aam
   set-secret", Event Log 190, exit 5. D: invalid -> Event Log 190 (first problem), exit 5 (SCM recovery restarts it;
   the watchdog sends the fallback `AAM-SYS-12`). D: valid -> rewrite `last_good_alerts.json` (N11).
3. Open the DB with `quick_check` -> F-DB-RESTORE on failure.
4. D: `min_reader_version` > newest embedded migration -> Event Log 191, exit 6 (R3, ER-03).
5. Migrate: D: migrations to apply on an existing DB -> `VACUUM INTO aam.pre-<NNN>.db` first; apply each in one
   transaction; event `migration`. A rolled-back binary whose newest migration < `user_version` applies nothing.
6. Take `backup.lock` and run the sweep (F-CRASH C2). **PROPOSED-ADD (s30 G-13):** D: the lock is held by a foreground
   `aam run` -> report Running, start the tick and web, and keep the heavy worker and the sweep waiting for the lock
   (retry every `TickInterval`, log `startup_step` waiting).
7. Delete `run\maintenance.flag` (after the sweep read its purpose).
8. Report Running to the SCM. Start tick (no enqueue for `StartupGrace`), heavy and light workers, HTTPS (create the
   self-signed cert when missing, unreadable or expired; never on an IP change). Event Log 100 (R3 id), event `service_start`.
   Secrets are read fresh on every use (01 s3.3): a CLI `set-secret` takes effect at once, no restart. An unreadable
   file fails the use with `AAM-SYS-14`; it does not stop the service.

### F-STOP

1. SCM stop (or system shutdown): stop the tick enqueuing; cancel the job contexts.
2. A running rclone gets `StopGrace`, then the Job Object is closed (`Killed=stop`).
3. The RUNNING row -> terminal ABANDONED, `status_reason=upgrade` if `maintenance.flag` purpose is `upgrade`, else `stop`;
   phase kept; `detail.killed=stop`. Light-worker rows the same. No retry row now (the next startup's sweep writes it).
4. Close HTTP server, DB, Event Log 101 (R3 id), event `service_stop`. Report Stopped.

### F-START / F-STOP E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-185 | Clean start | FW, FC | start | Event Log 100; flag deleted; heartbeat written; no enqueue in 3 min | M1 |
| E2E-186 | Config invalid / secret in config | FW | unknown key; then `smtp_password = "x"` | exit 5 + 190 with the key and line; second: the specific secret error | M1 |
| E2E-187 | Reader version refused | - | DB `min_reader_version=99` | exit 6, 191 (R3, ER-03) | M1 |
| E2E-188 | Migration copy | - | DB at version 1, binary with migration 002 | `aam.pre-002.db` exists, `user_version=2` | M1 |
| E2E-189 | Stop during transfer | FR (`hang`), FW | SCM stop | rclone killed after `StopGrace`; ABANDONED `stop` phase `transfer`; 1001; restart -> after_crash row | M1 |
| E2E-190 | Lock held by foreground run (G-13) | FR | `aam run` foreground, then start the service | service Running, heavy worker waits; after the run ends, sweep + pick | M1 |

---

## s19. F-UPGRADE / F-ROLLBACK

Ref: 02/20_setup s6 (upgrade, rollback), 02/22_cli s6 (`status --busy`), 02/30_installer s6; 03 s3.8, s10.1 `.prev`,
s10.4, H15; `docs/runbooks/upgrade-rollback.md`.

### F-UPGRADE (`aam install --upgrade`, from the installer)

1. Write `run\maintenance.flag` `{"purpose":"upgrade","created_at":now,"by":<user>}` (tick and watchdog stand still).
2. `aam status --busy`. D: exit 10 -> installer page "A backup is running until about HH:MM. [Wait] [Install now]".
   Wait -> poll until idle. **PROPOSED-ADD (s30 G-18):** rewrite the flag (fresh `created_at`) right before step 3,
   so a wait longer than `MaintenanceFlagMaxAge` does not let the watchdog start the service mid-swap.
3. Stop the service (F-STOP; the running row becomes ABANDONED `upgrade`).
4. Rename `aam.exe` -> `aam.exe.prev`, `rclone.exe` -> `rclone.exe.prev`; copy `config.toml` -> `config.toml.bak`.
5. Copy the new files; re-apply service, task, ACL, firewall settings (idempotent).
6. Start the service (F-START: migrate with `aam.pre-<NNN>.db`; sweep reads purpose `upgrade` -> retry rows
   `reason=upgrade`, not counted by the crash-loop guard; flag deleted at step 7). Show `aam doctor --quick`.
   No automatic rollback.
7. A flag left behind (failed start) is ignored after `MaintenanceFlagMaxAge`.

### F-ROLLBACK (`aam rollback`, elevated)

1. Flag `purpose=rollback`; stop the service (the running row ends ABANDONED `upgrade` (R3: purpose `rollback` is treated
   like `upgrade`), which does NOT count toward the crash-loop guard; s29 E-19/G-19 applied).
2. Restore `*.prev` over the current binaries; restore `config.toml.bak` when the upgrade changed the config schema.
3. Start the service. The old binary starts when `min_reader_version` <= its newest migration (additive migrations keep
   it); otherwise it exits 6 + Event Log 191 (R3, ER-03: reader-version refusal is exit 6; exit 5 is config invalid), and `aam rollback` reports failure and points to the runbook
   (`aam.pre-<NNN>.db` is the manual way back).

### F-UPGRADE / F-ROLLBACK E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-195 | Upgrade while idle | FW | upgrade | flag, stop, `.prev`, `.bak`, new files, start, migration copy, flag deleted, doctor quick output | M7 |
| E2E-196 | Install now during a backup | FR (`hang`), FW, FC, SS | upgrade with "Install now" | ABANDONED `upgrade`; retry `reason=upgrade` after start; held `AAM-RUN-04`; retry good -> 0 mails | M7 |
| E2E-197 | Watchdog idle during upgrade | FW, FC | watchdog run between stop and start | no SCM start call | M7 |
| E2E-198 | Rollback on an additive schema | - | migrate N -> N+1; rollback to binary N | starts, applies nothing | M7 |
| E2E-199 | Rollback refused | - | `min_reader_version` raised by N+1 | exit 6, 191, rollback exit 1 (R3, ER-03) | M7 |

---

## s20. F-SETTINGS (config save, risky keys, schedule floor, secrets, passwords)

Ref: 02/17_web s6 (h_settings), 02/01_config s6 (validate, save), 02/22_cli s6 (`set-secret`, `set-password`),
02/14_notify s6 (lastgood, banner); 03 s8.1 (Hot/Risky columns), s8.4, s3.5 `config_changes`, s10.5, s10.9, s3.7.

1. GET/POST `/settings` (admin, fresh). Parse the form into a full config, `config.Validate`.
   D: errors -> page with the problems, nothing saved. Warnings (schedule overlap etc.) shown, saving allowed.
2. D: a changed key is marked Risky (03 s8.1: `source.*`, `cloud.bucket`, `cloud.prefix`, `[nas]` table, `nas.path`,
   `nas.username`, `guards.*`) and a heavy row is RUNNING -> 409 "a backup is running; save again later", nothing saved.
3. Save atomically (03 s8.4): `.tmp`, fsync, copy old -> `config.toml.bak`, rename; one `config_changes` row (`diff_json`,
   no secrets); `actor` = `web:admin` / `cli:<user>`. D: a schedule key changed -> `schedule_changed_at:<job>:<target>=now`
   (no immediate run, F35). Clear `db_restored_from`. Event `config_saved`.
4. Apply: the service reloads the config in memory and rewrites `last_good_alerts.json`. Keys apply per the "Hot or
   restart" column: next job / next mail / tick; `dashboard.listen` and the `[nas]` table need a restart (Settings shows
   POST `/settings/restart`, which restarts via SCM). (Hand edits of the file take effect at the next service start.)
5. Effects of risky changes on the next run: a new `cloud.bucket`/`prefix`/`nas.path` that is empty -> BLOCKED
   `AAM-DST-09` (an adopted id exists) -> H5 "Use this as the backup target"; populated without marker -> `AAM-DST-10`.
6. Secrets: POST `/settings/secret` (`smtp_password` spaces stripped; `nas_password`; `gcs_key_json` upload validated:
   `type=service_account`, `client_email`, `private_key`) or `aam set-secret <name>` (elevated). Atomic rewrite of
   `secrets.dpapi`; `last_good_alerts.json` rewritten (new SMTP password blob). The mail banner clears at the next SENT (H14).
7. Passwords: POST `/settings/password` or `aam set-password admin|viewer [--clear]`: Argon2id hash into `admin_hash` /
   `viewer_hash`; the fingerprint changes, so every session cookie is invalid at once (03 s10.9).

### F-SETTINGS E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-200 | Save a hot key | - | change `cloud.max_hours` 6 -> 7 | `.bak` = old file; `config_changes` diff `[{"key":"cloud.max_hours","old":"6","new":"7"}]`; next occurrence deadline +7 h | M5 |
| E2E-201 | Risky key while running | FR (`hang`) | change `guards.max_delete_files` | 409, file unchanged | M5 |
| E2E-202 | Schedule change floor | FC | change `nas.schedule` at 00:30 from 01:00 to 00:15 | `schedule_changed_at:backup:nas` set; no run at 00:31 | M5 |
| E2E-203 | Secret save | SS | Gmail password with spaces; invalid GCS JSON | stored without spaces, banner cleared after next SENT; GCS JSON refused | M5 |
| E2E-204 | Password change ends sessions | - | two sessions; change admin password | both cookies rejected (303 `/login`) | M5 |
| E2E-205 | Bucket change -> DST-09 -> adopt | FR, SS | change `cloud.bucket` to an empty bucket; run; adopt; run | BLOCKED `AAM-DST-09`; then ADOPTED | M5 |

---

## s21. F-CLOCK (H17)

Ref: 02/27_clockcheck s6, 02/07_runner s6 prepare, `core/maint`; 03 s9 clock constants, s6 `AAM-CLK-02/03`, s7.3 `clock`.

1. `clockcheck.Check(ctx, now)`: HEAD `ClockCheckURL`, timeout `ClockCheckTimeout`, read the `Date` header (SPK-19).
   D: `|now - Date| > ClockSkewLimit` -> `SKEWED` (`skew_s`). D: within -> `OK`. D: no answer -> the second HTTPS Date
   source `ClockCheckURLFallback` (same rules); D: still no answer -> offline fallback:
   `max_started` = newest `started_at` of any row; D: `now < max_started - ClockBehindSlack` -> treated as SKEWED (behind);
   D: (FY actions only) `now > max_started + ClockForwardOfflineLimit` -> suspect (FY actions skipped);
   else `UNVERIFIED` (`AAM-CLK-02` in `detail.clock`, no mail) with `Plausible` = the rule of 27 s6.1 step 6 (FY of `now` equals the FY of `max_started` or its next FY, and not past `ClockForwardOfflineLimit`). `Plausible` only decides the deadline action (F-MAINT 5).
2. In prepare (every pass, s2 C1): SKEWED -> FAILED `AAM-CLK-03` (not retried, not deferred), class `clock`, key
   `clock:-:-:AAM-CLK-03` (one incident for all targets), repeats `FailureRepeat`. No transfer, no wrong-FY action.
3. In maintenance: SKEWED -> raise the same incident; skip FY folder creation and the deadline check (F-MAINT 4-5). UNVERIFIED without `Plausible` (or forward-suspect): folder creation as `AllowsFYActions()` says, deadline check skipped.
4. Any check with result `OK` -> close class `clock` (`clock_ok`), RESOLVED if mailed. W: `clock_last` every time.
5. The tick does not consult the clock check: under a wrong clock it may write MISSED gap rows or an occurrence for the
   wrong time; their passes fail in prepare. After the fix, the tick finds no row for the real `due` and enqueues it
   (a backward correction fires the real due once; a row with that `scheduled_for` blocks a second fire).

### F-CLOCK E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-210 | Skewed | FC, clock fake (Date = now + 11 min), SS | run | FAILED `AAM-CLK-03`, no retry, 1 ACTION; next run OK -> RESOLVED | M2 |
| E2E-211 | Skew boundary | clock fake | +10 min exactly; +10 min 1 s | OK; SKEWED | M2 |
| E2E-212 | Offline behind / not behind | FC | no network; now = max_started - 6 min; then +1 min | FAILED `AAM-CLK-03`; UNVERIFIED and the run continues, no mail | M2 |
| E2E-213 | Forward offline FY actions | FC | offline, now = max_started + 9 d, activation day | maintenance skips folder creation | M4 |
| E2E-214 | Wrong clock then fixed | FC | jump +1 year, ticks, jump back | wrong-time rows FAIL in prepare; real due enqueued once after the fix | M2 |
| E2E-219 | Plausible offline: deadline hold | FC (no Google, no fallback answer), SS | newest `started_at` 2 days before now, same FY; maintenance on deadline+1 with no good run for the previous FY | `Plausible` true, `AllowsDeadlineAction()` true: previous FY `held`, `AAM-FY-01` raised once | M4 |
| E2E-220 | Implausible offline: no deadline action | FC (no Google, no fallback answer), SS | newest `started_at` 9 days before now (over `ClockForwardOfflineLimit`), maintenance on deadline+1 with no good run | `Plausible` false, `AllowsDeadlineAction()` false: no state change, no `AAM-FY-01`; no folder creation (`AllowsFYActions()` false); no mail | M4 |

---

## s22. F-DB-RESTORE (startup)

Ref: 02/02_store s6 (backup, AutoRestore), 02/26_app s6; 03 s10.1 file names, s3.7 `db_restored_from`, s6 `AAM-SYS-10/11`.

1. F-START step 3: open `aam.db`, `PRAGMA quick_check`. D: ok -> continue.
2. D: fails -> move `aam.db` (+`-wal`, `-shm`) to `aam.db.corrupt-<YYYYMMDD-HHmmss>`; for each `aam.db.bak-*` newest first:
   copy to `aam.db`, `quick_check`; first that passes wins. W: settings `db_restored_from=<file name>`; raise WARNING
   `AAM-SYS-10` (mail); event `db_restore`; continue startup (migrations, sweep).
3. D: none passes -> Event Log 192, exit 7 (R3: database unrecoverable has its own code, 03 s15); the watchdog sends CRITICAL `AAM-SYS-11` via `last_good_alerts.json`.
4. Effects of an older DB (all safe, by design): rows since the backup are lost (the tick may re-run today's due
   occurrence; rclone is idempotent); `adopted_marker_id` older or missing -> missing: auto-adopt of the present marker
   (F-TARGET-GUARD step 7), different: `AAM-DST-08` -> H5; `fy_state` older -> a retired previous FY may run once more and
   retire again; an `allow_deletes` created after the backup is lost -> COPY_ONLY again; first-upload state may be seen
   again for a target whose first good run is lost -> 10 h cap and possibly a second `AAM-RUN-07`.
5. The dashboard shows "database restored from <file>" until the next config save clears `db_restored_from`.

### F-DB-RESTORE E2E tests

| ID | Scenario | Fakes | Steps | Expected | M |
|---|---|---|---|---|---|
| E2E-215 | Corrupt DB restored | SS | corrupt `aam.db`, 3 good backups | newest backup used, `.corrupt-` file kept, `db_restored_from` set, 1 WARNING `AAM-SYS-10` | M1 |
| E2E-216 | Newest backup bad too | - | newest backup corrupt | next older used | M1 |
| E2E-217 | Nothing usable | SS, FW | all corrupt | exit 7 + 192 (R3); watchdog sends `AAM-SYS-11` | M1 |
| E2E-218 | Marker after restore | FR | restored DB without `adopted_marker_id` | ADOPTED `read`, no mail | M2 |

---

## s25. H-event map (H1-H19)

| H | Event | Raised at (flow step) | What the person sees | Resolves it (button / verb / route) |
|---|---|---|---|---|
| H1 | First-time setup | F-SETUP 1-8 | Inno wizard pages; last page with URL and browser hint | wizard -> `aam install --answers`; ends with `doctor` |
| H2 | "Start now or tonight" | removed | - | first upload always starts (F-SETUP 8) |
| H3 | G1 source empty, backup has files | F-G1 step 5 | ACTION `AAM-SRC-03` mail + dashboard decision card | fix the drive (closes on the next G1 PASS); "Retire this folder (keep the backup)" = POST `/decisions kind=retire_folder` / `aam decide retire_folder` (previous FY only, G-14) |
| H4 | G3 over the limit | F-G3 steps 6-7 | ACTION `AAM-DEL-01` with count, GB, top 10 folders; reminders 1/3/7 d then weekly | "Allow cleanup" / "Allow cleanup and run now" = POST `/decisions kind=allow_deletes [run_now]` / `aam decide allow_deletes`; ignoring is safe |
| H5/H6 | Target not recognised | F-TARGET-GUARD steps 5, 6, 8 | ACTION `AAM-DST-08/09/10` | "Use this as the backup target" = POST `/decisions kind=adopt_target` / `aam decide adopt_target` |
| H7 | First empty target | F-TARGET-GUARD step 4 | nothing (automatic) | - |
| H8 | Interrupted first upload | F-SETUP S7, F-CRASH | dashboard progress only | automatic |
| H9 | Failure that cannot heal | s2 Part I + F-NOTIFY N3-N5 (after the follow-up failed) | ACTION with fault code and 1-2 steps | fix the cause, then "Run now" = POST `/trigger/backup` / `aam run backup --target <t>`, or wait for the next night; RESOLVED automatic |
| H10 | RESOLVED | F-NOTIFY N1 | `[AAM RESOLVED]` reply in the same thread | automatic |
| H11 | FY activation / retirement | F-FY Y3-Y5, F-MAINT 4 | nothing (retirement silent; tested by FY-409, E2E-059) | automatic |
| H12 | Restore | F-RESTORE | `/restore` page; Start-menu shortcut | Explorer copy; `aam restore`; GCS runbook |
| H13 | Browser certificate warning | F-START 8 (cert), F-SETUP 8 | browser warning | click Advanced, Continue (SPK-15) |
| H14 | Gmail app password revoked | F-NOTIFY N4 (535) | dashboard banner, Event Log 2100, healthcheck still pings | new app password on Settings (POST `/settings/secret`) or `aam set-secret smtp_password` |
| H15 | Upgrade while a backup runs | F-UPGRADE 2 | installer [Wait] [Install now] | either; "Install now" re-runs by itself (reason `upgrade`) |
| H16 | NAS cannot be shut down remotely | F-SETUP 6; F-NIGHTLY-NAS N9 step 5 | wizard note; one WARNING `AAM-NAS-06` after 3 nights | Settings `nas.shutdown_after_backup=false`, or fix shutdown rights; closes on a verified shutdown |
| H17 | Clock wrong | F-CLOCK 2-3 | ACTION `AAM-CLK-03` (repeats 12 h) | fix the server clock; closes on the next OK check |
| H18 | Retired FY folder changed | F-AUDIT 8 | WARNING `AAM-FY-02` once | "Back up this FY for 7 more days" = POST `/decisions kind=extend_final` / `aam decide extend_final` (previous FY only, G-14), or ignore |
| H19 | Previous FY final backup never succeeded | F-FY Y6 | ONE `[AAM CRITICAL]` `AAM-FY-01`; dashboard card | "Try 7 more days" (`extend_final`) or "Accept and retire" (`retire_folder` `why=final_deadline`) |

Non-H attention mails that still need a person (all through H9 handling): `AAM-LCK-01` (close the program or ask about
VSS), `AAM-DST-11` (free NAS space), `AAM-SYS-12` (fix config.toml; watchdog fallback), `AAM-SYS-11` (DB lost),
`AAM-SVC-01/03` (service), `AAM-RUN-05` (crash loop), `AAM-SYS-03` (overdue).

---

## s26. v1 gate parity (v1 `docs/ARCHITECTURE.md` s10 -> v2 step)

| v1 gate | v1 safety | v2 enforcement (flow step) or "dropped: reason" |
|---|---|---|
| C1 | config loads and validates | F-START 2 (strict, unknown key fails), 02/01_config s6; watchdog fallback F-WATCHDOG 5 |
| C2 | requested leg enabled | job table has rows only for configured targets; `aam run --target nas` without `[nas]` = usage error (02/22_cli s6) |
| C3 | backup slot within a wait limit | dropped: one heavy FIFO worker (architecture D1/D12); waiting rows are bounded by the occurrence budget -> `MISSED/budget` (s2 B2) |
| C4 | `backup.lock` not held by a live process | flock (D12): F-START 6, `aam run` exit 4 (s2 M2), SPK-21 |
| C5 | abandoned-run sweep + one mail | F-CRASH C2 (lock-based, razor 1.5/R11), deferred via the after_crash row |
| C6 | watchdog overdue, skipped while a mail about the owed run was sent | F-WATCHDOG rule 3 (skip on open incident, F28; s29 E-12) |
| CL1 | source path exists | F-G1 step 1 `AAM-SRC-01`; classifier row 9 |
| CL2 | source has a real file (ignored names) | F-G1 steps 3-6 (`G1IgnoreNames` = v1 list + placeholder) |
| CL3 | source readable: root listable + first byte | listable: F-G1 step 3 `AAM-SRC-02`. First-byte probe dropped: unreadable files surface as rclone errors (locked -> LOCKED_FILES, others -> PARTIAL `errors` / FAILED); no changelog row (s29 E-20) |
| CL4 | free space on the source drive (warn) | dropped: a read-only source needs no space; v2 checks the runtime disk (`MinFreeRuntimeBytes`, `AAM-SYS-05`, s2 C3); no changelog row (s29 E-20) |
| CL5 | rclone binary found | s2 C2 (`AAM-TOOL-03` spawn, `AAM-TOOL-01` version) |
| CL6 | GCS key present | s2 C4 `AAM-CLD-04` (key now in `secrets.dpapi`) |
| CL7 | clock vs Google | F-CLOCK (both directions + offline fallback) |
| CL8 | probe A: source listable | F-G1 step 3 |
| CL9 | probe B: `lsjson` on the bucket (auth, net, TLS) | s2 D1 probe (row 2) + transport classifier |
| CL10 | command builder re-checks the source | dropped as a separate check: G1 runs in the same pass just before; a vanished source gives exit 3 -> `AAM-SRC-01` and rclone deletes nothing (M0 spike 5b) |
| CL11 | G2 source shrink | dropped: baseline (architecture s7.2 "G2 is dropped"; s17 G2 row) |
| CL12 | G3 planned deletes, cumulative across retries, `--max-delete`, backstop BLOCKED never retried | F-G3 steps 1-10 (`already`, backstop `AAM-DEL-03`, no retry) |
| CL12a | G4 bucket/prefix unchanged | F-TARGET-GUARD (marker id in `settings`; DST-08/09) |
| CL13 | cloud write probe | dropped: rclone errors classified (architecture s17 "cloud write probe (CL13), LAN write probe (LA7): drop") |
| - | any guard block: BLOCKED + approval + one mail | F-NOTIFY N2/N4 class `blocked`; decisions s6/s7 |
| CS1 | exit 0 COMPLETE; NO_CHANGES only from stats | 03 s5 row 7 (no exit 9: `--error-on-no-transfer` never passed, razor R12) |
| CS2 | no final-attempt errors, stats errors 0; else SUSPECT | 03 s5 rows 7-8 (`unproven` `AAM-TOOL-04`), s13.5 final attempt |
| CS3 | 4/5 PARTIAL; 10 PARTIAL + verify skipped; rest FAILED | 03 s5 rows 5, 12, 13; s2 F6 (verify skipped) |
| CS4 | retries only when retryable, deletions known, budget fits, guards re-measured | F-RETRY (one retry row, all phases again, `already`; budget fit = PROPOSED G-02); rclone `--retries 3` inside |
| CS5 | size check passes | s2 Part G (row 10) |
| CS6 | post-sync diff: 0 missing, 0 size-changed | same check (`--combined diff.txt`), AF-12/locked excused |
| CS7 | bucket listing + size query succeeded | dropped: no manifest (architecture s10.1 "file_entries dropped"; s17 cloud_verify/reporter "one rclone check") |
| CS8 | final status in the success set | s2 Part I + `status.IsGood` |
| LA1 | source health + G1 | as CL1-CL3, F-G1 |
| LA2 | robocopy found | n/a: robocopy replaced by rclone (D4); s2 C2 |
| LA3 | NAS awake via WoL, stability wait | s3 N1 steps 1-4 (`WakeTimeout`, `WakePoll`, `StabilityWait`) |
| LA4 | TCP 445 answers | s3 N1 step 1-3 (`Port445DialTimeout`, `ConnectRetries`) |
| LA5 | mount canary at the root | F-TARGET-GUARD (marker) |
| LA6 | dry run exits ok within a limit | F-G3 step 1 (`StepLimitDryRun`) |
| LA7 | LAN write probe | dropped (architecture s17, as CL13) |
| LA8 | `SeBackupPrivilege` held | moved: setup grants it (F-SETUP 3), doctor checks it (02/19_doctor s6); not checked per run - a lost right shows as rclone access errors -> PARTIAL `errors` (SPK-11) |
| LA9 | NAS free space >= planned bytes + floor | s3 N3 (`MinFreeNASBytes`, `AAM-DST-11`) |
| LA10 | G2/G3/G4 + not this machine | F-G3; F-TARGET-GUARD step 1 (`AAM-DST-07`); G2 dropped |
| - | pre-sync destination count must succeed | s2 D4 size (failure `AAM-DST-12`) |
| LS1 | tool ran to completion (summary present) | 03 s5 row 7 requires final `Stats != nil`; killed runs -> rows 2-3 |
| LS2 | robocopy bit 16/8 | n/a (rclone); equivalent: 03 s5 rows 10-13 |
| LS3 | complete only with 0 failed | 03 s5 row 7 |
| LS4 | exit code is a real integer | rclone exec never returns sentinel codes: `SpawnErr` / `Killed` fields (03 s5 rows 1-3) |
| LS5 | LAN retries with re-measured guards | F-RETRY |
| LS6 | final status LAN_COMPLETE | s2 Part I |
| - | post-sync snapshot failure does not fail the run | s2 Part H (post warnings only) |
| - | NAS shutdown only after complete + config + WoL, verified | s3 N9 (`nas_woken_by_us`, every pass row good, 445 verify) |
| V1 | daily cloud size check | s2 Part G, row 10 |
| V2 | weekly cloud hash audit; network errors -> could not run | F-AUDIT (row 12; AUDIT_INCOMPLETE) |
| V3 | weekly LAN hash audit | F-AUDIT (row 13, one wake, shutdown) |
| V3a | nightly LAN transfer hash check on copied paths | s3 N5 (row 11 with `copied.txt`) |
| V4 | audit result stored | `runs` rows `job=weekly_audit` (03 s3.2) |
| R1 | source path must end in an FY folder | changed: fy mode uses the parent; FY derived from the IST date (architecture s7.1; s17 fy_rollover dropped) |
| R2 | rollover only on a proven clock | F-FY Y5 (date-derived) + F-CLOCK in prepare and maintenance |
| R3 | final backup of the closing FY must succeed on every leg | F-FY Y3/Y6/Y7 (OD1 per target; deadline + H19 instead of blocking a switch) |
| R4 | archive the old FY in GCS | dropped: bucket lifecycle (architecture s17 "gcloud archive drop") |
| R5 | new source/NAS folders + config switch | source folder: F-G1 step 2, F-MAINT 4; NAS/GCS FY folders created by rclone; no config switch (FY not in config) |
| R6 | rollover journal | dropped: no rollover saga (architecture s17 `rollover_journal` drop) |
| R7 | early new-FY folder + "unprotected" alarm | new FY is backed up from its activation day as the next pass (F-FY Y4), so the alarm is not needed |
| R8 | settings never change the FY | n/a: no FY in config |
| R9 | activation on `overlap_activate_on`, proven clock, link refused | F-FY Y1 step 4 + F-MAINT 4 (clock gate). Link/junction refusal for the created folder: 02/09_guard s6 (`source/fyfolders.go`) must refuse an existing reparse point - stated here as a requirement for that spec |
| R10 | every overlap pass passes all gates within a shared budget | s2 per-pass phases; F-FY Y2 |
| R11 | final-copy rule (statuses, started_at >= Apr 1) | F-FY Y3 (IsGood incl. COPY_ONLY, LOCKED_FILES per OD1; v1 counted COMPLETE only) |
| R12 | manual-only legs | dropped: every target has a schedule (03 s8.1 defaults); no changelog row (s29 E-20) |
| A | approval validity (scope, expiry, used, numbers) | decisions (03 s3.3): `allow_deletes` cap/TTL/USED/CANCELLED (F-G3 8-10); `adopt_target` one use (F-TARGET-GUARD 9-10) |

---

## s27. E2E id ranges

| Range | Flow |
|---|---|
| E2E-001..020 | F-NIGHTLY-CLOUD |
| E2E-021..037 | F-NIGHTLY-NAS |
| E2E-040..059 | F-FY |
| E2E-060..065 | F-G1 |
| E2E-070..078 | F-TARGET-GUARD |
| E2E-080..093 | F-G3 |
| E2E-095..100 | F-RETRY |
| E2E-105..113 | F-CATCHUP |
| E2E-115..124 | F-CRASH |
| E2E-125..133 | F-WATCHDOG |
| E2E-135..145 | F-NOTIFY |
| E2E-150..157 | F-AUDIT |
| E2E-160..164 | F-REPORTS |
| E2E-165..168 | F-MAINT |
| E2E-170..172 | F-RESTORE |
| E2E-175..183 | F-SETUP |
| E2E-185..190 | F-START / F-STOP |
| E2E-195..199 | F-UPGRADE / F-ROLLBACK |
| E2E-200..205 | F-SETTINGS |
| E2E-210..214, E2E-219..220 | F-CLOCK |
| E2E-215..218 | F-DB-RESTORE |

Unused numbers inside a range are free for later rows of that flow; numbers are never reused (00 s4).
E2E-037, E2E-124, E2E-172 and E2E-183 need the VM or the trial box (marked in their rows).
Clarification for three rows written above: E2E-035 expects probe and marker_read calls before the BLOCK (03 s18.5
order) and no size/dryrun/transfer call; E2E-050 crashes during the previous-FY transport retry row; E2E-105 expects
`missed_count` = number of occurrences strictly between the last scheduled row and `due` (one row only).

---

## s28. UNVERIFIED (spikes the flows depend on)

| Flow step | Fact | SPK |
|---|---|---|
| s2 D4, F-G3 1 | `size`/`lsjson` on a missing GCS prefix returns exit 3 | SPK-07, SPK-25 |
| s2 C5 | named-remote env without a config file | SPK-08 |
| F-G3 1-2 | dry-run line shapes for delete/move/copy; stats `deletes` in a dry-run | SPK-09 |
| s3 N4 | `--track-renames` + `--backup-dir` + `--delete-after`; moves vs `--max-delete` | SPK-10 |
| s2 F3 | stall: stats lines keep coming when nothing moves | SPK-24 |
| s2 F2-F5 | `--max-duration` + `--cutoff-mode SOFT` -> exit 10 + final stats; `--max-duration 0` meaning | SPK-23 |
| s2 F4 | final stats line on kill | SPK-05 |
| s2 G2, F-AUDIT 5 | `check --combined` symbols `-` and `!` | SPK-06 |
| s3 N5 | `--files-from-raw` + `--ignore-case-sync` on UNC, relative paths | SPK-17 |
| s3 N9 | `shutdown /m` as the service identity; 445 closes in time | SPK-18 |
| s3 N1 | WNet session inherited by the rclone child | SPK-26 |
| E2E-037 | case-only rename on a real SMB share | SPK-03 |
| F-SETUP 3, E2E-183 | backup semantics as `.\AamBackupSvc` | SPK-11 |
| F-CLOCK 1 | `Date` header through a TLS-inspecting firewall | SPK-19 |
| F-SETUP 6 | `SendARP` MAC | SPK-20 |
| F-CRASH C2.6 | flock released after a crash | SPK-21 |
| s2 F4 | locked-file text for Win32 33 | SPK-02 |
| F-RESTORE | GCS noncurrent restore path | SPK-13 |
| F-NOTIFY N4 | Gmail 535 text, app-password rules | SPK-16 |

---

## s29. Errata candidates and CONFLICTs (03 / architecture vs flows)

Rule used: where 03 is safe, the flow keeps 03 and the item is an errata candidate; where 03 is unsafe, the flow says
CONFLICT and applies the PROPOSED-ADD fix of s30.

| ID | Where | What | Which wins in this file |
|---|---|---|---|
| E-01 | 03 s18.6 step 6 | `--max-delete N = expected + allowance` lets the real command delete up to `real + allowance` real files (up to 2 x allowance); v1 CL12 gave "what is left of the allowance". A brake, bounded, deleted files are in `_versions` / noncurrent versions | R3 decided: ER-01 `N = allowance + moves (cloud) / allowance (NAS)` (DECIDED 2026-11-28 (OWNER_DECISIONS #1; final value after T-ER01), plan follows it) |
| E-02 | 03 s18.6 step 7 | `N_with_cap` is undefined | R3 decided: `remaining_cap + (moves if cloud)` (ER-01) |
| E-03 | 03 s3.3 vs s18.2 | `allow_deletes` EXPIRED "by maintenance" vs "by the tick" | both (idempotent); tick normative |
| E-04 | 03 s18.13, s18.14 | "every pass row of the occurrence is good" counts a FAILED/ABANDONED original row healed by its retry as not good: healthcheck `/fail` and no NAS shutdown after a healed blip | R3 decided: "the newest row per (occurrence, fy) is good" (03 s18.1, s18.13, s18.14) |
| E-05 | 03 s18.11 | `--one-way` only when the newest backup row has `deletes_held`; FAILED/ABANDONED/BLOCKED newest rows never reach post, so a two-way audit can report AUDIT_FAILED for source deletions the failed run did not apply (dest-only files have no source mtime, so never PENDING) | R3 decided: `--one-way` unless the newest backup row of (target, fy) is good with `mode=SYNC` and `deletes_held=false` (03 s18.11) |
| E-06 | 03 s18.7 | retirement counts only "a previous-FY pass" (`pass_order=1`); a catch-up row of the same FY enqueued before April 1 (order 0) that starts after April 1 does not count (v1 R11 counted any row of that FY) | 03 kept (safe: retires the next night) |
| E-07 | 03 s18.2 step 5 vs s4.1 | the gap rule writes MISSED for every job; MISSED is defined only for `backup`, `weekly_audit` | flow restricts to those two jobs |
| E-08 | 03 s18.2 step 5 + s7.3 + s18.10 | **CONFLICT:** gap rows have `fy=''`; in fy mode no good row has `fy=''`, so the `AAM-RUN-06` incident never closes, stays held forever (follow-up started, release (c) never fires) and suppresses watchdog overdue for the target | flow applies G-15 |
| E-09 | 03 s18.10 | **CONFLICT:** for MISSED `superseded` rows of a previous/next FY the follow-up "newer occurrence's first row" is another FY; same stuck-held result as E-08 | flow applies G-15 |
| E-10 | 03 s3.3 + s18.7 | **CONFLICT:** `extend_final` / `retire_folder` accepted for FYs whose state is never read (current, next, whole_drive, FYs older than `Prev(current)`): a button reports "backed up for 7 more days" / "retired" with no effect | flow applies G-14 |
| E-11 | 03 s7.3 | `run_failed` incidents of a FY that is retired by a decision or held never close and repeat every 12 h | flow applies G-16 |
| E-12 | architecture s7.6 rule 3 (F28) | overdue skipped while **any** incident of the target is open, including never-repeating WARNINGs (`AAM-RUN-06`, `AAM-NAS-06`, `AAM-FY-02`): a stale WARNING can silence overdue for months | R3 decided: skip only while an open ACTION incident of the target with a repeat cadence exists (03 s7.3) |
| E-13 | 03 s15 `restore` "needs elevation: no" vs s10.1 Root ACL | non-elevated admin token cannot read `secrets.dpapi` (Administrators only via elevation) | G-20: the shortcut runs elevated |
| E-14 | 03 s18.9 / s9 `StepLimitCheck` | limit = remaining budget can be ~0 after a transfer that ended near the deadline -> instant kill -> CHECK_FAILED `could_not_check` (false red) | propose G-04 floor |
| E-15 | 03 s18.4 | no check that time is left when the transfer starts; `--max-duration 0` may mean unlimited | G-03 |
| E-17 | architecture s6.5 vs 03 s5 | classifier rows differ (exit 1 transport retry, locked row first) | 03 wins (already [E-11]) |
| E-18 | 03 s18.3 step 3 | an ABANDONED report/maintenance row (`deadline_at` NULL) is never retried: a crash at Monday 08:00 loses that week's report | R3 decided: light-job ABANDONED rows get one retry row (`deadline_at = scheduled_for + LightJobWindow`, 03 s18.3) |
| E-19 | 03 s18.3 step 2 / s5 row 2 | a stop by `aam rollback` (purpose `rollback`) gives reason `stop`/`crash` and counts toward the crash-loop guard | R3 decided: purpose `rollback` is treated like `upgrade`; only `crash` rows count (03 s18.3) |
| E-20 | architecture s17 | v1 CL3 first-byte read probe, CL4 source free space and R12 manual-only legs are dropped without a changelog row | R3: rows added to the dropped-features table of GO_ARCHITECTURE_V3 rev 3 (CL3, CL4, R12) |
| E-21 | 03 s18.2 step 6 + s3.4 `followup_run_id` | a queued retry row can be deleted while an incident holds on it | harmless in practice (the hold expires earlier); flow states fallback (c) |
| E-22 | 03 s18.5 step 1 | a probe failing with a fatal class (`AAM-CLD-03/05/06/07`, `AAM-NAS-03`) is reported as `AAM-DST-12` ("could not be checked") instead of the precise cause | R3 decided: the named fault is reported; retry only if retryable (03 s18.5 step 1) |
| E-23 | 03 s18.14 | Finish is defined for backup occurrences only; the weekly audit wakes the NAS too | G-11 |
| E-24 | 03 s1/s3.2 vs job table | `weekly_audit` per target or one job for all targets is not stated (architecture s6.1 "all targets, one NAS wake") | G-12 (per target) |

---

## s30. Catalogue gaps (PROPOSED-ADD)

| ID | Proposal | Needed by |
|---|---|---|
| G-01 | Rule (and optional constant, e.g. `TransportRetriesPerFY = 1`): at most one `reason=transport` retry row per (occurrence, fy) | F-RETRY 2 |
| G-02 | Retry row only when `ended_at + RetryAfter <= deadline_at - 60 s`; otherwise no row and no deferral | F-RETRY 3 |
| G-03 | Transfer-start budget check: `deadline_at - now <= 60 s` -> `MISSED/budget` before rclone starts | s2 F2 |
| G-04 | `StepLimitCheck` floor (e.g. constant `StepLimitCheckMin`, bounded by `deadline_at + HardKillGrace`) | s2 G1 |
| G-05 | `detail.progress.deletes` + sweep copies it into `files_deleted` of the ABANDONED row | F-CRASH C2.5, F-G3 3 |
| G-06 | Status precedence for `mode=COPY_ONLY`: classifier SUCCESS/LOCKED_FILES -> COPY_ONLY (locked paths kept) | s2 F5 |
| G-07 | Verdict `BACKSTOP PASS` on every SYNC transfer without `MaxDeleteHit` | s2 F5, F-G3 10 |
| G-08 | `adopt_target` `read` whose re-read id differs -> decision `CANCELLED`, BLOCKED `AAM-DST-08` with the new id | F-TARGET-GUARD 10 |
| G-09 | First-upload continuation shape: only passes that ended PARTIAL `first_upload`; not written when a QUEUED row of (`backup`, target) exists | F-SETUP S7 |
| G-10 | Audit incidents evaluated once per audit occurrence (FAILED > INCOMPLETE > close) | F-AUDIT 7 |
| G-11 | Audit Finish: NAS shutdown if `shutdown_after_backup` and `nas_woken_by_us`, independent of verdicts | F-AUDIT 7 |
| G-12 | Job table: one `weekly_audit` row per enabled target (cloud, then nas) | F-AUDIT |
| G-13 | Startup when `backup.lock` is held by a foreground run: Running, heavy worker and sweep wait | F-START 6 |
| G-14 | `extend_final` and `retire_folder` accepted only for `fy == Prev(fy.Of(now))` (web 4xx, CLI exit 1); G1 retire button only on previous-FY passes | F-FY Y7, F-G1 7 |
| G-15 | (a) `run_failed` incidents with `fy=''` close on any good backup row of the target; (b) a held incident whose follow-up ended and was not closed is mailed now (new `close_note`-free release path); (c) superseded-row follow-up = the new occurrence's row of the same fy, else no deferral | F-CATCHUP 4, F-NOTIFY N5 |
| G-16 | New `close_note` values `superseded_by_final` (held FY) and use of `decision` for all incidents of a retired (target, fy) | F-FY Y6/Y7 |
| G-18 | `aam install --upgrade` refreshes `maintenance.flag` right before stopping the service | F-UPGRADE 2 |
| G-19 | Rollback stop reason treated like `upgrade` (E-19) - ACCEPTED (R3) | F-ROLLBACK 1 |
| G-20 | `aam restore` (and its Start-menu shortcut) requires elevation | F-RESTORE |
| G-21 | Healthcheck/Finish "good" = newest row per (occurrence, fy) (E-04) - ACCEPTED (R3) | s2 J2, s3 N9 |
