# M6 exit review (read-only audit of branch v3-go at 6f429f9)

Reviewer note: `go test ./...` in `v2/` is fully green (all packages ok). Skips seen in the M6 packages: INT-VER-001, INT-RST-001 (env-gated, need real rclone/GCS), symlink subtests (no privilege), INT-APP-002. No data-risk or R3 violation (write into source/live data) was found in the code read. Not read in depth: `report/model.go` Build, `core/audit/audit.go` beyond the prepare/NAS points, `core/verify/retiredwatch.go`, `support/bundle.go` internals.

## 1. Verdict
Code-complete for the unit/component/E2E-with-fakes scope. M6 cannot be signed off yet because: no mutation-check run (gate 1), no trial-box run (gate 2, DEFERRED), no Opus review/evidence note (gate 3), the Start-menu shortcut is not built, and the elevated restore window closes with the result unread (see B1..B4).

## 2. Blockers (must fix or consciously waive before sign-off)
- B1 (blocker for gate 2, restore step) `winsys/elevate_windows.go:22-47` + `restore/restore.go:246-258`. A standard user runs `aam restore`, self-elevates with ShellExecute `runas`, which opens a NEW console. When the elevated restore ends, that console closes at once, so "Done. N files restored", "Some files were not restored" and every refusal message vanish. Spec 23 is silent. Fix: after the elevated run's last output (and on every exit path of `restore.Run`), print "Press Enter to close" and wait, only when the process was started by self-elevation (e.g. pass a hidden flag `--elevated-child` in `RunElevated(exe, []string{"restore","--elevated-child"})`, or wait whenever stdin is a console and the parent is not a shell). Add a test with a fake stdin.
- B2 (scope gap) M6.md C18 lists "Start-menu shortcut (`setup/*`)" and goal line 6 promises it. No shortcut code exists (`grep -i shortcut|.lnk` finds nothing); no `installer/` dir. Spec 23 s7 assigns it to `installer/aam.iss` (M7, INT-RST-002 is M7). Fix: owner records "shortcut moves to M7 installer" in DECISIONS_LOG and edits M6.md C18/goal, otherwise build it. Until then gate 2 item "Start-menu restore" cannot be tested.
- B3 (process, gate 1) Mutation checks on `DecideAudit`, retired watch, report period boundaries were never run (D-212 item 4 still open; no evidence file; `grep mutation` in the log gives only M0/M3 rows). Fix: run the three mutation sets (e.g. flip `Pending == Differences`, `>` vs `>=` in `auditAfterRef`, `Known && T > retiredAt`, Tuesday offset 5 vs 4/6, `End` inclusive) and record killed/survived in an evidence note.
- B4 (process, gates 2 and 3) Trial-box run (seeded mismatch, clean, held-deletes, weekly+monthly mails with CSV, 7-night locked ACTION, restore to new folder, support bundle with no secrets) DEFERRED: needs VM/NAS. No Opus review or evidence note exists yet. Also not exercised on real hardware: INT-VER-001 '!' case (SPK-06, exclusive lock), INT-RST-001, UAC flow (SPK-27 / INT-RST-002).

No code-level blocker (data loss, overwrite, write into source) found.

## 3. Scope items (M6.md section 3) with tests
All 19 chunks are present in git (C01..C19 plus C20a-d wiring, C15b/c, C16b, C18b). Gaps:
| Item | Status |
|---|---|
| C18 shortcut | MISSING (B2) |
| C12 RPT-019, RPT-020 (golden monthly / empty) | covered by goldens `report/testdata/golden_{weekly,monthly,weekly_empty}.html` but no test carries those IDs (D-207); traceability only |
| C03 INT-VER-001 | exists, env-gated, not run |
| C17 INT-RST-001 | exists, env-gated, not run |
| C02 VER-100..105 | moved to C03 (D-196), tests present |
| RUN-123 (locked_paths cap) | test is `d237_locked_evidence_test.go`, no RUN-123 name; spec says cap 200, code 20 (D-237, owner decision open) |
| Spec 16 s3 `Render` helper | not built (D-226); web calls Build/RenderHTML/RenderCSV itself; harmless duplication |
Test-ID presence by name was checked for WEB-219/425/522/605/805-809, STA-029/031/032, STO-038/039, RUN-012/275-277/280, VER-060..075/080/100..117, RCL-021..023, RPT-007..018, MAIL-013, NTF-041..045/048/052, CLI-034/039, SUP-001..011/012..015, RST-001..023: all found.

## 4. Exit gate item by item
1. "Tests green": PASS (`go test ./...` all ok). "Mutation checks killed": FAIL/NOT RUN (B3).
2. Trial box: DEFERRED (needs VM/NAS), except what E2E-with-fakes proves:
   - Audit verdicts: PASS with fakes: `app/e2e_audit_test.go` TestE2E_150..153 (VERIFIED closes incident, PENDING_BACKUP, AUDIT_FAILED one ACTION AAM-AUD-01, AUDIT_INCOMPLETE WARNING AAM-AUD-02); TestE2E_154 held-deletes one-way; TestE2E_155 (nas) one wake one shutdown; 156 retired watch; 157 budget.
   - Weekly/monthly mail with CSV: PASS with fake SMTP: `app/e2e_report_test.go` TestE2E_Row160..164, `report/run_test.go` RPT022Run..RPT029Run. Real Gmail send DEFERRED.
   - 7-night locked ACTION: PASS with fakes: `app/e2e_locked_test.go` TestE2E_144a/144b; `notify/locked_test.go` NTF-048/052. Real 7 nights DEFERRED.
   - `aam restore` new folder, no overwrite: PASS with fake rclone `restore/e2e_restore_test.go` TestE2E170; argv has `--ignore-existing` (`rclone/argv.go:369`). Real rclone INT-RST-001 DEFERRED.
   - Support bundle no secrets: PASS in unit (`support` SUP-001..015, scrubber by value + key words, `support/bundle.go:56-59,757`); real box DEFERRED.
3. Opus review and evidence note: FAIL (this file is the first review; no evidence note).
E2E rows tagged M6 (113, 144, 150-157, 160-164, 170): all have tests. E2E-164 PDF half is M7.

## 5. Correctness review of high-risk code (ranked)
Major
- M1 `cli/main.go:134-140` + `cmd_set_password.go:114`, `cmd_support_bundle.go:51`, `doctor_live.go:75`, `runops_live.go:57`, `cmd_watchdog.go:18`: Run opens the "aam" app log for every verb, and five verbs open it AGAIN (same daily file, two handles, Console output printed twice for support-bundle and run). `watchdog` opens "aam" (unused, created as SYSTEM) plus "watchdog". This is D-231's own open follow-up. Fix: delete those `applog.Open` calls and read `env.Log` (nil -> `applog.Discard()`); skip the "aam" open for watchdog.
- M2 `cli/main.go:134`: `restore` is exempt from the elevation gate but `openVerbLog` still runs before elevation; a standard user cannot write `Root\logs`, so a "WARN applog: ... Access is denied" line prints before "Restore needs administrator rights" (cosmetic but visible to a non-technical operator). Fix: in `Run`, skip `openVerbLog` for `restore` when `!IsElevated()`.
- M3 `restore/restore.go:635`: NAS containment uses `within(dest, NAS.Path, false)` (no resolve). A drive letter mapped to the NAS share (e.g. `Z:\`) is not detected as "inside the backup", so restore could write into the NAS backup tree. Fix: use `resolveFS=true` (ResolveFinalPath returns `\\server\share\...` for mapped drives) and fail closed on error, same as the source check at line 626.
- M4 `notify/locked_io.go:71-123` (spec 14 s6.8): "7 nights" counts backup ROWS from `BackupRowsNewestFirst` (`store/runs.go:898`), which includes transport-retry rows, manual "Run backup now" rows (new in D-230) and FAILED rows. A path locked on 4 nights with 3 retry rows or manual runs reaches 7 rows and escalates early; `Days` in the mail text then says "7 days". Fix: collapse rows to one per `scheduled_for` night (keep the newest row per occurrence) before `LockedEscalations`; add a test with a retry row. Spec 14 s6.8 should say "nights".
Minor
- m1 `restore/restore.go:218-222,880-889`: console-close callback runs `cancel(); s.cleanup()` on another goroutine; it reads `s.nasT/nasConnected` unsynchronised with `useNAS` (data race; if it fires between Prepare and the assignment at line 405 the share stays connected) and it disconnects while rclone may still be writing. Fix: guard fields with a mutex, set `nasT` before `Prepare` returns, and have the callback only `cancel()` then wait (bounded 3 s) for the copy goroutine before cleanup.
- m2 `restore/restore.go:639-659` TOCTOU between `checkDest` and `makeFolder`/copy (dest could be swapped for a junction). Low risk (admin console, interactive). Fix if cheap: re-run the Lstat/containment check right before `s.copy`.
- m3 `restore/restore.go:193-196`: elevation prompt treats EOF/"q" as Enter and still launches UAC. Fix: if `readLine()=="q"` return exitFail without elevating.
- m4 `restore/restore.go:911,918`: ACL is applied only to folders the run creates (as spec); with UAC over-the-shoulder (an admin account different from the operator) `CurrentUser()` is the admin account, so the restored files may be unreadable by the operator. Verify on VM (SPK-27).
- m5 `report/period.go` + `run.go:122` (D-189/D-235): period is Tue 00:00..Tue 00:00 while the report mails Monday 08:00. Runs between Mon 08:00 and Tue 00:00 (manual backups, manual audits) belong to the Monday period but were not in the mailed report, and the next report starts Tuesday, so they appear in NO mailed report (only in a later web download). Also `web/h_report_download.go:42` returns 404 for the Monday period until Tuesday 00:00. Document in spec 16 or move the report to Tuesday 00:00+ (owner call).
- m6 Web report download regenerates from current DB (`h_report_download.go:55`): open incidents and "last good" are as of now, so a re-download of an old period differs from the mailed one (rows and notifications are period-bound, so counts match). Mention in spec 16 s6.10.
- m7 `report/run.go:99`: `notify.DashboardURL` with zero `URLEnv` calls `net.LookupHost(hostname)` with no timeout on the report path (`app/app.go:182`); a slow DNS delays the Monday report. Fix: wrap in a 3 s context/timeout or require `dashboard.public_url`.
- m8 `notify/notify.go:258`: an error from `lockedFilesRunEnd` returns before step 7 (FirstUploadDone INFO), so one store error loses the "first upload done" mail. Fix: log and continue.
- m9 `core/runner/terminal.go:40-58`: the ErrBadStatus fallback writes FAILED/AAM-SYS-13 for any job, including a refused backup terminal, which skips the retire-previous-FY and first-upload side effects of the first attempt; acceptable but log it at ERROR with the run id (already done) and surface in doctor.
Checked and OK (no defect found)
- `winsys/realpath_windows.go`: CreateFile without OPEN_REPARSE_POINT + `GetFinalPathNameByHandle`, buffer-resize loop right, `\\?\` and `\\?\UNC\` stripped, any failure fails closed. `restore.normalizePath` walks up to the existing ancestor, resolves it, re-appends the missing tail; compare is element-wise and case-insensitive (Data2 vs Data tested). RST-020/023 tests include a real `mklink /J` junction (`restore_rst020_023_test.go:132,363`).
- ACL before copy: `makeFolder` applies the private ACL to each created folder before the next is created and before rclone runs (`restore.go:910-920`), including the `.restore-log` folders; failure aborts (`errProtect`). RST-021 covers the order.
- Never overwrite: argv `copy ... --ignore-existing` (`argv.go:369`), non-empty destination refused (`restore.go:656`), source/NAS-contained destinations refused, `BuildRestore` rejects absolute/`:`/`..` folders (D-183). No `sync`, `move` or `delete` in restore.
- NAS disconnect once: `sync.Once` in `cleanup` (`restore.go:880`), also `defer`red; wake is off (`NoWake: true`, line 401).
- AAM-SYS-05: `runner.go:136` fails closed on a DiskFree error and below 1 GiB; checked before `Target.Prepare` (no NAS wake on a full disk) at `runner.go:499` and in the run-folder failure path `runner.go:439`; tests `d233_runtime_disk_test.go`.
- Locked evidence: `runner.go:784-791` writes `locked_count/locked_paths` only after a complete transfer (no SpawnErr/Killed), drops both keys when `locked.txt` cannot be written; `locked_io.go:36-68` treats a missing key as unknown and stops the chain (fails safe); closing only on a good row (`locked_io.go:154`).
- Late light rows: `budget.go:28-33` skips the head check for light jobs; terminal fallback guarantees no row stays QUEUED/RUNNING (`terminal.go:46-58`); tests `d238_late_light_test.go`, E2E-164 stale-queue test.
- Report run id: `WithRunID` set by the runner, used at `run.go:92`; `weeklyPeriodFor` (Monday on/before scheduled_for, IST) is consistent with E2E-113/163.
- Run-now handlers: `routes.go:41` admin-fresh gate, `http.NewCrossOriginProtection` in `web/server.go:100`, job whitelist (backup, weekly_audit), target must be enabled and in the job table, busy decided inside the enqueue Write tx (`occurrence.go:423`) -> 409 page; success is 303 so a refresh does not repost. Double-submit is safe because `Store.Write` is serialised.
- `rclone check` argv (`argv.go:331-348`) is read-only; diff file goes to the run folder; `AuditOneWay` fails closed (`D-197`).
- Support bundle: secrets by value and key-word scrub, PEM blocks removed, config/healthcheck redacted.

## 6. Spec / code / test mismatches and ID collisions
- GRD-241/242 are used twice: `guard/deletes_held_m6_test.go` (AuditOneWay) and `source/times_test.go:353,397` (NewestMtime, spec 09 s13.6). Renumber the guard ones (e.g. GRD-245/246) or spec 13 s6.1 d to VER-1xx.
- RPT-021 used for CSV (`csv_test.go:103,142`) and HTML escaping (`html_test.go:334`); RPT-022/023 are CSV rows in M6.md but the Run rows in `run_test.go:258+` reuse the number (`RPT022Run..RPT029Run`; the commit says "RPT-022..037 Run rows"). Spec 16 s13 numbering must be reconciled. RPT-006 was moved from C10 to C11 (D-190). E2E-163 has two tests (`TestE2E163_LateReportCoversPreviousWeek` and `TestE2E_Row163_LateReportCoversPreviousWeek`), same row, two naming schemes (`TestE2E163_`, `TestE2E_144a_`, `TestE2E_Row160_`).
- Schedules (D-223 OPEN): spec 03 s9 and E2E-164 say monthly report `08:30` and maintenance `06:00`; code `sched/jobs.go:10-12` has `08:00` and `05:00`. Owner picks; either way add a test that locks the value. Also spec 08 s6.1 says cloud weekly_audit "always", code also needs `jobs.weekly_audit` non-empty.
- D-237: RUN-123 says `locked_paths` cap 200; code and D-103 use 20 (`runner/locked.go:12`). Owner to confirm and fix the spec row.
- Decision ids: no duplicate `D-nnn` ids (238 rows, `uniq -d` empty). D-236 is logged before D-230..235 (out of order, harmless). D-215 and D-236 are consistent (opened then closed).
- `cli/cmd_support_bundle.go` flag is `--no-filenames` (spec 24); M6.md text says `--no-file-names` (D-221 chose spec). Update M6.md.
- D-207 monthly mail reuses weekly footer "If you do not get Monday's weekly report" (wording, owner).
- Comment drift: D-225 (Weekly(scheduledFor-1ns)) is superseded by D-235 but still in the log; `audit_test.go` header still mentions the removed stub (D-212 item 5).

## 7. OPEN items in DECISIONS_LOG
Blocking exit: none of the M6 OPEN rows alone, but B1-B4 above. Status of the M6 OPEN rows:
- Closed since: D-200 (by D-232), D-210 (RST-020..023 exist), D-212 SourceFS (D-227), D-215 (D-236), D-218 (D-228), D-204 SUP-012..015 (tests exist, `cli` CLI-039).
- Still open and acceptable (decide, then record): D-186 (exit 0 + transport fault = VERIFIED), D-202 (RETIRED clause unreachable, badge names), D-207 (cosmetics), D-223 (schedule values, needs owner), D-237 (cap 20 vs 200), D-238 doubt (overdue report runs late rather than a terminal status; the stale-row skip text in `TestE2E_Row164_StaleWeeklyRowBlocksMonthlyQueue` was to be updated), D-212 items (3) SPK-06 exclusive-lock '!' case and (4) mutation checks.
- Must be closed before sign-off: D-212 (4) mutation checks (B3); D-231 follow-up (M1 above).
- Pre-M6 open, not blocking M6: D-101 (remote address in login log), D-123 (WEB-507 one row per pass).

## 8. Suggested order of work
1. B1 pause-on-exit for the elevated restore window (+ test). 2. M3 NAS containment via resolved path. 3. M1/M2 app-log cleanup. 4. M4 per-night collapse in locked escalation. 5. Run and record mutation checks (B3). 6. Owner decisions: B2 shortcut to M7, D-223 schedule, D-237 cap, GRD/RPT renumbering. 7. Trial-box run (B4), then the Opus review note.
