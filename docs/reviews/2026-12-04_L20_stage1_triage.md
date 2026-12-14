# L20 stage 1 triage (lab days 1–14), 2026-12-04

The run was read only. The kit was product `lab-750f94f`, built 08:54 and missing today's merges. The judge was missing c069ec2 (renames) and 3223764 (P158). The evidence was copied from the box: the lab DB (runs 17–36, incidents, notifications 23–56, `clock_state`), the product logs (`aam-2026-12-15/17.jsonl`, `aam-2027-01-13.jsonl`, `watchdog-*.jsonl`), the run log `2026-12-09/2300_backup_nas_FY26-27_17`, and `aam_sim_L20_evidence\results\aamsim.log`.

**Verdict.** Stage 1 days 6–14 are not valid evidence for the product. Three harness causes explain almost every diff after day 5. Two product bugs remain in current code, and both appear only under a forward-jumped clock.

**Correction.** Days 11–14 are **not R2-1**. No run row is dated in the future, so c774ad9 would not have resumed them.

## Harness root causes

- **H1. The time-lapse skips product retries.**
  - `points()` (`cmd/aamsim/run_windows.go:656-672`) gives real-speed windows only to schedule times and scenario events.
  - `observe()` (`:676-712`) never reads QUEUED rows.
  - Retries queued for about 23:31 (rows 19, 23, 27, 31) were never started. Each was closed `MISSED/budget` at the next tick, the next day.
  - This produced the extra RUN-04 and RUN-03 mails, NAS-01 one row late, and "skip budget" on days 7–10.
- **H2. Lab monotonic time is real time while wall time follows the lab offset.**
  - `app.go:187` has `Mono = time.Since(monoStart)`.
  - Every skip looks like a clock jump (`clock doubted drift_s 46519`).
  - An open clock episode rechecks only after `guard.ClockRecheck` = 5 real minutes, which is more than a lab day.
  - Days 11–14: the +30d jump opened CLK-03 correctly. The 13:00 fix was not seen before the next nights. The later rechecks fell inside the nettime-wrong event and the 08:00:00.9 vs 08:00:03 restore race. The lane ended with the episode still open.
- **H3. The watchdog morning check runs at random lab times.**
  - The lab watchdog task fires every 10 real minutes, so the first pass of a lab date fell at about 23:00, not 07:00.
  - It then counted tonight's queued run as progress, which explains the missing SYS-03 on days 8–9.
  - The same gap affects maintenance (05:00) and reports (08:00, weekly and monthly).
- **H4. The judge judges a target whose run transferred nothing.**
  - NAS "unreachable" is a firewall rule (`run_windows.go:788`). The product failed correctly with `AAM-NAS-01 port 445 closed`.
  - The judge still compared NAS main with the current source (`:1088-1093`), which gave main_copy 9/27/48 on days 7–9.
- **H5. The power cut at a trace step is polled.**
  - The 0.2 s transfer finished before the kill, so the P202 partial-file path was never exercised on night 6.
- **H6. `labfile/plan.go` `PurgeRoots` omits the cloud stand-in root (F:) for remote-NAS lanes.**
  - `internet_down` on day 13 failed with "outside the lane's lab folders". It will hit stage 2 too.
- **H7. Event ordering.** An event's state change must be applied before the program clock reaches that instant.

## Product bugs still in current code

- **PB1. The watchdog morning check mails "Backup overdue" (AAM-SYS-03) while a clock episode is open** (`watchdog/watchdog.go:409`, `morningCheck` at `:437`).
  - This gives two mails for one fault, against P188 (pause with one mail), P164 and P160 (nothing written under a wrong clock).
  - The incident is also stored with dates in 2027.
- **PB2. Incidents stamped under a forward-jumped clock suppress real mails until that future date.**
  - `NextRepeatAt` (`notify/notify.go:169-174`) is lastSent + 7 days, plus the suppression path around `:660-690`.
  - In the lab, a genuine miss on 12-16 was SUPPRESSED as "already reported 2027-01-13". In real life that means about 5 weeks of silence, including the P226a critical reminder.
- **Not proven:** whether current code labels a retry missed because the server was off overnight as RUN-03. In stage 1 that happened only through H1.

## Classified as fixed or accepted

- **Days 2–6, deletions and nothing_lost:** renames (journal seq 868, 1007, 1046, 1127). Their hashes are in NAS main under the new names (P174). Fixed in the judge by c069ec2.
- **Day 6, Tally `*.900` main_copy on NAS and cloud:** open across the run (P158). Fixed in the judge by 3223764.

## Open after the H1/H3 rerun

- Whether `~AAM-SYS-03` belongs in row 7 (the `day=8` expectation) rather than row 8. Do not edit expectations before the rerun.
- Maintenance rows started after their `deadline_at` (time-lapse; not classified).

## F6: `deny_file` had no effect on day 4 (root cause, proven 2026-12-04)

The lab service runs as LocalSystem. `aam.exe` enables `SeBackupPrivilege` (`app/lifecycle.go:131`), and the `rclone.exe` it starts inherits that token and reads with backup semantics. So an ACL deny, even for Everyone, does not stop the read.

**Proof on the box:** same file, same `icacls /deny *S-1-1-0:(R)`. `rclone cat` is denied with the privilege off and reads with it on. Run 11's logs show the real `sync` from the snapshot copied the denied file (size and hash match the journal save).

**Classification:**
- Correct product behaviour: a file a user denies is still backed up.
- Harness bug: `deny_file` and `deny_folder` do not model an unreadable file for this product. The cloud stand-in's "unreachable" and "read-only" modes use the same deny and probably fail for reads in the same way.

**P70 is still reachable:**
- through a lock with no snapshot (`vss_disabled`, or the live-drive retry after a lost snapshot);
- through a damaged file;
- through an EFS-encrypted file (not probed).

A real-rclone end-to-end proof that such a run ends SKIPPED_FILES is still open (`locked_proof_windows_test.go` predates the skip rerun).

**Fix, before stage 2:**
1. Replace L20's `deny_file` rows with `vss_disabled` plus an exclusive or byte-range lock across the run.
2. Keep `deny_file` only as a regression guard: expect SUCCESS and the file copied.
3. Add an event-effect probe that reads with the privilege on.
4. Add a judge rule for skipped files.
5. Revisit the LCK-01 and held-year rows.
