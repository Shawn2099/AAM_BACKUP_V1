# 2.1 trial-box test plan (near-schedule method)

Evidence snapshots: run `tools\evidence\snapshot.ps1 -Src <source> -Nas <nas folder> [-Cloud <folder>] -Out <test evidence folder>efore` before and `...fter` after each trial test. It writes file lists (path, size, time, sha256), counts and a plain diff. Read-only, no verdicts.

Written 2026-12-05, rewritten the same day for the near-schedule method (branch `trial21-near-schedule`). **The 2.1 tests here have not run.** The scripts in `tools/trial21/` were checked with the PowerShell parser, and the pure helpers (the delete guards, the quiet-window test) were run on the development PC. Everything that touches the service, the NAS, the bucket or the clock is unproven until the first run on the box. Evidence map: `aam_ste_audit\common_failures_2.1.md` (rows 2, 3, 7, 9, 13, 15, 16, 17).

Start only after 2.1 is built, its installer SHA-256 and `dist\aam.exe` SHA-256 are recorded, and the owner says go.

## Method: daytime tests with the schedule moved 5 to 10 minutes ahead

Owner rule 2026-12-05: "change the schedule to a preferable time, very close by, about 5 or 10 minutes... fix it and go for a real run once all the issues are fixed." So no test waits for a real night. Real nights are the final confirmation only (see "Final confirmation").

### How to move the schedule (proven on the trial box, rc1, 2026-12-05)

1. Check that nothing runs (`aam status`: no RUNNING or QUEUED row).
2. Back up `C:\ProgramData\AAM\config.toml` to `config.toml.orig`. Save its sha256.
3. Change only the two schedule lines: `[nas] schedule` and `[cloud] schedule`, to `daily HH:MM` = now + 5 min (NAS) and now + 10 min (cloud). Use IST box time.
4. Restart the service with nothing running. This is required: the service reads config.toml only at start (v2/internal/app/lifecycle.go).
5. Run the test. Collect evidence.
6. Copy `config.toml.orig` back. Verify the sha256. Restart the service.
7. Run `aam status`. The next due times must be the normal ones: cloud 21:45, NAS 21:46 on the trial box.

Helper: `tools\trial21\t21_schedule.ps1 -Action Set -NasMinutes 5 -CloudMinutes 10 -Confirm`, then `-Action Restore -Confirm`. It does steps 2, 3 and 6 (and 7 as `aam status` output). It refuses a second Set while `config.toml.orig` exists. It never restarts the service: do steps 4 and 6 (restart) yourself, only when nothing runs. A test script that restarts the service by itself (t02, t03, t04 Repoint) needs the schedule set before it, and Restore after the test's own Restore.

### Facts proven on the trial box (2026-12-05, rc1)

- **Window stays as it is.** `config validate` accepts `window.start` only 18:00 to 23:30 and `window.end` only 03:00 to 07:00. The window cannot move to daytime. A run that starts outside the window is only a warning (`outside_window`). Its deadline is start + `max_hours`. **Do not change the window.**
- **A scheduled NAS run fires by itself.** Run 46, 12:45 slot: it started on its own.
- **Missed-run catch-up works.** The service was stopped over the cloud slot and started after it. The occurrence was **not** MISSED. It was queued after the 3-minute startup grace (`core/sched/tick.go` `StartupGrace`) and ended SUCCESS (run 47). Evidence on the box: `C:\aam_trial_evidence\sched_test_20261205_123648`.
- **Not tested yet: the watchdog restart.** The service was restarted by hand before the `\AAM\Watchdog` task ran. Test T10 below keeps this test.

### Observation for 2.1.1 (wording, not a 2.1 fix)

Right after a restart, before the 3-minute grace ends, `aam status` shows "next due <tomorrow, same time>" for the catch-up that is still pending. This misleads. Do not read "next due" in that window. Use the run rows (QUEUED) instead. Collect it as a 2.1.1 wording item.

### Timing rules

- Set the schedule only when the slot is at least 5 minutes away and the grace (3 min) is over.
- NAS +5 and cloud +10 gives two runs that do not overlap on the box (a cloud run on a small data set ends in minutes). For a test that needs the cloud run long (T5, T8), set cloud first and leave NAS out of the way: set NAS to a time after the test (`-NasMinutes 240`).
- Quiet window 22:30 to 03:00 stays: no test starts then.
- After every test: Restore, restart, `aam status` shows 21:45 and 21:46.

## Everything runs DETACHED (owner rule)

Nothing on the trial box runs in the ssh session itself. Every acting script (every call with `-Confirm`, and `t00`, `t01c`, `t09 -Action Verify`) relaunches itself through WMI (`Win32_Process Create`), so it survives the end of the ssh session, writes to a log file and can be read later. A call without `-Confirm` prints its plan in the foreground and changes nothing. The only exception is `t02 -Action Restore -Retype`, which prompts for the password: run it with `-Foreground` in a console session.

```powershell
# start (returns at once, prints the log path)
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\v2trial\trial21\t05_kill_mid_backup.ps1" -Action Kill -Mode Process -RateSeconds 300 -Confirm
# check: newest run, is it running, DONE ok or FAILED, last 40 lines
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\v2trial\trial21\t21_status.ps1"
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\v2trial\trial21\t21_status.ps1" -List
# read the log (live)
Get-Content "C:\aam_trial_evidence\t21_detached_<script>_<time>.log" -Wait -Tail 30
```

The log's first line is `T21-START <time> pid <pid> ...`; the last line is `T21-DONE ok` or `T21-DONE FAILED: <error>`. No `DONE` line and no process means it was killed or the box restarted (expected after `t07b Set`). Wait for `DONE` before starting the next step. `t21_detached.ps1 -Script <name> -ScriptArgs "<args>"` starts any script detached by hand. `-Foreground` forces a foreground run.

## Rules for every script

- Per test: back up `config.toml` first (`t21_schedule.ps1 -Action Set` does it, or the script's own copy for t02 and t04). Restore at the end and compare the hash.
- Run **on the box, elevated**, from a folder with `tools\trial21\` copied in. Over ssh, run from a `.ps1` file (quoting breaks paths). Long steps: `t21_detached.ps1` starts any `tNN` script detached, with a log.
- Every script prints its plan and **changes nothing without `-Confirm`**. Owner-approval tests (t07a, t07b, t09) also need `-OwnerApproved` / `-OwnerOk`.
- `C:\AAMBackup*` is never read or written (`Assert-T21NotProd`). The real trial install (`C:\Program Files\AAM Backup`, `C:\ProgramData\AAM`, service `AamBackup`) is only read, except the named steps below that copy `config.toml` or `secrets.dpapi` aside and back (t02, t04).
- Deletes happen only below a folder named `_T21_*` or under `E:\aam_t21` (`Remove-T21Item` refuses anything else). Test data uses few big files, so a deletion stays under the deletion-guard floor (20 files) and raises no AAM-DEL-01.
- No step starts in 22:30 to 03:00 (`Assert-T21NotQuiet`). The off-night test is now played in the daytime with the near schedule (T7a below); the t07a script (a real night) belongs to the final confirmation.
- Passwords are never written to a file or log. The SMTP test uses a dummy string to break and the saved encrypted store to restore (or you type the password at a prompt; it is held in memory and goes to `aam set-secret` on standard input).
- Evidence: `C:\aam_trial_evidence\t21_<test>_<time>\` (`steps.log`, one `snap_*` folder per snapshot with `aam_status.txt`, `eventlog.txt`, `dashboard.txt`, `disks.txt`, database copy and dump, `doctor.txt`). Never deleted. Do not copy the `trial21_backup` folder off the box (it holds the encrypted secret store).
- Quick reads at any time: `& "C:\Program Files\AAM Backup\aam.exe" status`, `Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='AamBackup'} -MaxEvents 30`, and the dashboard on the dashboard port.

## Gates

- **Day gate (morning):** `t00_preflight.ps1 -Tag morning_dN`. The last scheduled run on NAS and cloud must be SUCCESS (SKIPPED_FILES only with the same names as before). If not, stop and find the cause (root cause, not patches).
- **Between tests:** `aam status` shows no RUNNING or QUEUED row, `config.toml.orig` is gone, next due is 21:45 cloud and 21:46 NAS.
- **Evening gate (17:30):** `t00_preflight.ps1 -Tag evening_dN`: service Running, no test leftovers (firewall rule, listener, repointed NAS, wrong clock, `config.toml.orig`), `aam mail-test` works, free space fine. Only then leave the box.
- **Stop rule:** a FAIL in t01 (upgrade) stops everything until rollback and cause. Other tests: record, restore the box to normal, continue unless the restore itself failed.

## Order: two working days (box time, all in the daytime)

The upgrade and rollback do not need a schedule move. Every other test uses the near schedule. Each slot lists the test, its schedule setting and its length. Where a test already has a manual run ("Run backup now", `aam run backup --target ...`) that is a faster proof, the near schedule is used only for the one run that must show the scheduled path.

| When | Test | Near schedule | Scripts |
|---|---|---|---|
| **D1** 08:00 | Morning check of the last night | none | t00 |
| D1 09:00 | **T1 upgrade 2.0.3 to 2.1**, post-checks (start window 10:00 to 12:30) | none | t00, t01, t01c |
| D1 10:30 | **T1b rollback to 2.0.3** (issue #27), post-checks, then upgrade again (`-ReplacePrev`) | none | t01b, t01, t01c |
| D1 12:00 | **T11 baseline scheduled run**: NAS +5, cloud +10; both SUCCESS on 2.1 by themselves. Restore | NAS +5, cloud +10 | t21_schedule |
| D1 12:45 | **T3 port busy**: Block, Observe +1 and +10 min, Release (30 min) | none (manual NAS run inside) | t03 |
| D1 13:30 | **T2 wrong Gmail password**: Break, set NAS +5 (a scheduled run that ends while the mail is broken), Observe +10, +30, Restore | NAS +5 | t02, t21_schedule |
| D1 14:00 to 15:30 | **T6 NAS delete, move, change**: Prepare, Damage, then NAS run by schedule +5 (self-heal on the next backup); weekly check by "Verify now" | NAS +5 | t06 |
| D1 15:45 | **T10 watchdog restart**: stop the service, wait up to 17 min for `\AAM\Watchdog` | none | by hand |
| D1 16:30 | Evening gate | none | t00 |
| **D2** 08:00 | Morning gate | none | t00 |
| D2 08:15 | **T8 + T5 combined, ONE run**: Generate `set1` (6 GB); cloud +10 (NAS pushed out); timed upload; kill the service mid-upload; restart; the rerun finishes (about 2 h on a slow uplink) | cloud +10, NAS +240 | t08, t05 |
| D2 10:45 | **T8b cloud blocked** on `set3` (2 GB), cloud +10, block before the slot, Unblock, recovery run (about 1 h) | cloud +10 | t08, t08b |
| D2 11:45 | Cleanup of the test data and Propagate (manual runs, 30 min) | none | t08 |
| D2 12:30 | **T7b wrong clock**: Skew (and the reboot variant with owner OK), NTP restore check | none | t07b, t00 |
| D2 13:45 | **T4 small full disk**, all actions; NAS run by schedule +5 at each Run step; done and restored by 17:00 | NAS +5 | t04 |
| D2 17:00 | **T7a off-night and catch-up (daytime form)**: stop the service over the cloud slot, start it after, watch the catch-up queue and finish | cloud +10 | by hand, t21_schedule |
| D2 17:30 | Evening gate, evidence copy | none | t00 |
| later | **T9 uninstall (LAST)**, only with the owner's OK | none | t09 |

If D2 overruns, move T4 and T7a to a third morning. Do not run a test after 17:30.

### What can overlap

- **Overlap allowed:** the T2 waiting time (+10 and +30 min) with T6 manual NAS runs (no restart; a mail failure does not touch the NAS pass).
- **Back to back, no overlap:** T1, T1b, re-upgrade (each stops the service). T3 stops and restarts the service, so do it before T2 Break. T2 Restore restarts the service: do it when no run is active.
- **Never overlap:** T5, T8, T8b (one cloud run at a time); T7b with anything; T4 (repoints the NAS) with T6 or Propagate.
- **Schedule moves never overlap:** one `config.toml.orig` at a time. Restore before the next Set.

## Final confirmation: real nights

Only after all issues found by the tests above are fixed and the fixes are in the build under test:

1. Install the final build. Keep the real schedule (cloud 21:45, NAS 21:46, window 23:00 to 06:00, nothing moved).
2. Run the real nights unchanged. Night 1 is the clean baseline. Add one real off-night (T7a script, owner OK) and the catch-up night after it.
3. Gate each morning with `t00`. Success on both targets on every night is the sign-off.


## Near-schedule notes per test

Each card below keeps its original steps. The near-schedule changes are:

- **T2 (mail):** set NAS +5 after Break. The scheduled NAS run ends while mail is broken: the mail failure must not stop or fail the backup. After Restore, the outbox empties.
- **T3 (port):** a manual NAS run stays as proof. Optional: set NAS +5 before Block to prove the scheduled run is unaffected by the busy port.
- **T4 (disk):** set NAS +5 at each `Run` step instead of a manual run when the timing allows. Restore the schedule only after `t04 Restore`.
- **T5 + T8 (kill and timing):** set cloud +10, NAS +240 (out of the way). The kill is the test; the restart retry (about 30 min, P219) ends it. Restore the schedule at the end.
- **T6 (NAS changes):** self-heal on the next backup is proved by a NAS run at the near slot after `Damage`. The weekly check path: run "Verify now" on the dashboard (or `aam verify --target nas` if that verb is present; check `aam --help` on the box), then compare as in `Observe`. The Sunday-night weekly check is not needed.
- **T7a (off-night):** daytime form is "service stopped over a slot, started after it": set cloud +10, `Stop-Service` before the slot, wait for the slot to pass, `Start-Service`, wait out the 3-minute grace. Expected (proven for the missed cloud slot): the occurrence is queued, not MISSED, and ends SUCCESS. A true MISSED row and the multi-night mail (AAM-SYS-03) need real nights: that part stays in the final confirmation with the `t07a` script.
- **T7b (clock):** `-Mode Skew` and the reboot variant do not need the schedule. After Fix: NTP restore check (`w32tm /query /status`, offset under 2 s), then `aam status` must show the normal next due times.
- **T8b (cloud block):** set cloud +10, Block before the slot, the scheduled run fails with an AAM-CLD code, Unblock, then the next scheduled-style run (or manual) recovers.
- **Restore always:** `t21_schedule.ps1 -Action Restore -Confirm` after every test above, then restart, then `aam status`.

## Test cards

Each card: purpose, preconditions, steps, observe, PASS, undo, window, evidence. Script header comments hold the same text.

### T1. Upgrade 2.0.3 to 2.1

- **Purpose:** the real upgrade path on the trial box (the installed 2.0.3 code does the upgrade, #58/#59), settings and data kept, service back up.
- **Preconditions:** 2.1 installer and `dist\aam.exe` hashes recorded; copy `tools\trial\upgrade_real_night7.ps1`, `upgrade_common.ps1`, `upgrade_db_query.py` **from `aam-rclone-go` commit `1a5258bc` or later** (it has `-AllowNightWindow` and `-ReplacePrev`; `2.1-w2` carries the older copy) into one folder, e.g. `C:\v2trial\upg21`; morning check done; no RUNNING row.
- **Steps:** `t00_preflight.ps1`; `t01_upgrade_to_21.ps1 -UpgradeDir C:\v2trial\upg21 -Installer <exe> -InstallerSha256 <hex> -NewAamSha256 <hex> -MorningCheckDone` (dry run in the foreground, must say GO; `-MorningCheckDone` is your statement that last night was checked and clean), same with `-Confirm` (detached); then `t01c_post_checks.ps1 -ExpectSha256 <aam.exe hash>`. Open the dashboard by hand (login, status, settings page: guided settings are new).
- **Observe:** dashboard, Event Log (service stop/start, no Error), upgrade report `C:\ProgramData\AAM\upgrade-report-*.txt`, `aam status` (2.1 prints more than the schema version), `aam doctor` (no new FAIL), `maintenance.flag` gone, `aam.exe.prev` present.
- **PASS:** every line of t01c PASS; next due times listed; the T11 scheduled run SUCCESS.
- **Undo:** T1b. **Window:** start 10:00 to 12:30. **Evidence:** `t21_upgrade_*`, `t21_postcheck_*`, the 2.0.3 hash file `aam_203_sha256.txt`.

### T1b. Rollback to 2.0.3 (issue #27)

- **Purpose:** `aam rollback` returns the service to the 2.0.3 binary; 2.1 refuses first when `config.toml` holds a setting 2.0.3 would refuse (P268).
- **Preconditions:** T1 PASS; no 2.1-only setting changed (window start/end, time-limit nights, proxy); no RUNNING row.
- **Steps:** `t01b_rollback_to_203.ps1 -Expect203Sha256 <hash from aam_203_sha256.txt>` (plan), then `-Confirm`; `t01c_post_checks.ps1 -ExpectSha256 <2.0.3 hash> -Label after_rollback`. Optional extra: change `network.proxy` on the dashboard, run T1b, expect the **refusal before anything is touched**, then clear the proxy.
- **PASS:** service Running on the 2.0.3 hash; config hash unchanged; no flag; dashboard login works; the refusal case refuses cleanly.
- **Undo:** T1 again with `-ReplacePrev`. **Window:** 10:00 to 17:00. **Evidence:** `t21_rollback_*`.

### T2. Wrong Gmail app password

- **Purpose:** what the admin sees when mail fails, and whether it self-heals (row 9). There is no mail path to tell the client; evidence is the dashboard banner, Event Log, `doctor`, the outbox.
- **Preconditions:** 2.1 installed; mail works now (`aam mail-test`); no RUNNING row; time 13:00 to 16:00.
- **Steps:** `t02_smtp_wrong_password.ps1 -Action Break -Confirm` (saves the store, sets a dummy, runs mail-test: must fail); `-Action Observe -Confirm` at +10 and +30 min; `-Action Restore -Confirm -RestartIfStuck` (file copy needs a service restart; to test the real "no restart" self-heal use `-Retype -Foreground` in a console session and type the app password once at the prompt: it is the one script step that cannot run detached).
- **Observe:** dashboard banner words; Event Log id/message for AAM-MAIL-01/02; the doctor mail row; whether queued mails leave after the restore; whether a resolved mail arrives.
- **PASS:** broken state is visible to an admin (banner or incident) without reading a log; after restore `mail-test` succeeds, the outbox empties, the incident closes. Record whether a restart was needed.
- **Undo:** the Restore action (saved store in `C:\ProgramData\AAM\trial21_backup\<test>`, one folder per test: `smtp`, `disk`). **Evidence:** `t21_smtp_*`, `mail_test_broken.txt`, `mail_test_restored.txt`.

### T3. Dashboard port already in use

- **Purpose:** row 17: AAM-WEB-01 after 3 failed listens (Event Log id 103, once), backups unaffected, recovery when the port is freed.
- **Preconditions:** 2.1 installed; no RUNNING row; 10:00 to 16:00, not within 2 h of 23:00.
- **Steps:** `t03_port_in_use.ps1 -Action Block -Confirm` (stops the service, starts a listener on the configured dashboard port, starts the service); `-Action Observe` at +1 and +10 min; `-Action Release -Confirm`.
- **Observe:** Event Log id 103 and AAM-WEB-01 (once, not repeated); the probe in `dashboard.txt` shows the listener, not the dashboard; `aam status` still works; service stays Running; a manual NAS run still starts; after Release the dashboard returns by itself within 5 min (or the script restarts the service and records it as a finding).
- **PASS:** incident raised once with a clear message, backups unaffected, dashboard recovers, incident closes.
- **Undo:** Release kills only the listener it started (pid in `C:\aam_trial_evidence\t21_port_state.txt`). **Evidence:** `t21_port_*`.

### T4. Small full disk

- **Purpose:** the real full-destination guard (AAM-DST-11 under 5 GiB free) and recovery, without touching `C:` or the real NAS. A full source or program-data volume stays UNIT-only (it would need the system or data drive).
- **Preconditions:** non-system host drive with 14 GB free (default `E:\aam_t21\disk`); last night clean; no RUNNING row; start 13:30, restored by 17:00; the owner knows the NAS destination is repointed to a local test share meanwhile; saved copies live in `trial21_backup\disk`.
- **Steps:** `t04_small_disk.ps1` actions in order, each `-Confirm`: `Create` (8 GB expandable VHDX as `V:`, local user `t21nas`, share `t21_small`); `Repoint` (saves `config.toml` and `secrets.dpapi`, changes `[nas]` path and username only, sets the NAS password by standard input, restarts the service); `Run` (expect SUCCESS); `Fill` (leaves about 3 GB free); `Run` (expect AAM-DST-11); `Free`; `Run` (expect SUCCESS); `Restore`; `Destroy`.
- **Observe:** the fault code, the one mail, that the cloud pass the same night is unaffected, that nothing was deleted, that the third run recovers without any other action. If the first run is BLOCKED by a target-identity code (new destination, old marker record), note it and use `aam decide adopt_target --target nas`.
- **PASS:** refusal under the floor, recovery after space returns, original NAS and config restored (hash compare in the log), one final manual run to the original NAS is SUCCESS.
- **Undo:** `Restore` then `Destroy`. **Known risk:** SMB to the same machine under a local account may be refused by Windows loopback rules; if `Repoint` runs end in a login fault, restore at once and use the dev PC share with a second small VHDX instead (record it). **Evidence:** `t21_disk_*`.

### T5. Stop AAM Backup during a running backup (issue #28)

- **Purpose:** crash and stop with a real transfer in flight: the row ends ABANDONED, partial files are handled, the occurrence is re-run and ends SUCCESS.
- **Combined with T8 (owner, speed):** one cloud upload gives the rate and the kill. `t08_cloud_timing.ps1 -Action Generate -Set set1 -Files 6 -FileMB 1024 -Confirm`, then `t05_kill_mid_backup.ps1 -Action Kill -Mode Process -RateSeconds 300 -Confirm`: it starts the cloud run, waits for `rclone.exe`, measures the uplink rate for 300 s (network adapter bytes sent, logged as MiB/s and GB/h), then kills the service process in the same upload. The rerun after the restart finishes the upload; its end time gives the total.
- **Preconditions:** `set1` present (6 files of 1 GB); 08:00 to 16:00; no other kill in the last 24 h for Process mode (SCM recovery allows 3 restarts a day).
- **Steps:** as above; `-Action Observe` at +5, +35, +60 min. Optional if time allows: `-Mode Service` (Stop-Service) once.
- **Observe:** SCM recovery restarts the service in about 60 s (Event Log 7031); the killed row is ABANDONED (reason crash or stop), not left RUNNING; a new row for the same occurrence is queued (restart retry about 30 min, P219) and ends SUCCESS; no `.partial` leftovers at the destination; at most one mail.
- **PASS:** as above, and the cloud copy matches (`rclone check` or the next audit).
- **Undo:** none needed (if the service does not return in 20 min the script starts it and logs a FINDING). **Evidence:** `t21_kill_*`.

### T6. Files deleted, moved or changed on the NAS

- **Purpose:** S5: the next backup copies back what the NAS lost or moved; a changed NAS copy is replaced and the old copy goes to `_versions`.
- **Preconditions:** NAS reachable from the session (if not: `net use \\host\share /user:HOST\user *`, you type the password, nothing is stored); NAS SUCCESS in the last scheduled run; 10:00 to 16:00; schedule set NAS +5 when you reach `Observe`.
- **Steps:** `t06_nas_changes.ps1` `Prepare` (5 files plus a sub folder in `...\Daily Work\_T21_nas_test`, manual NAS run, hash compare); `Damage` (delete A, move B, append to C, leave D, delete the sub folder, on the NAS copy only); `Observe` (manual NAS run, hash compare, search `_versions`); `Cleanup`.
- **PASS:** A, B (original place), C (source content), E back; D untouched; the changed C copy is under `_versions`; run SUCCESS; no deletion incident. The weekly check is the second repair path: trigger it with "Verify now" (or the schedule) and compare again.
- **Undo:** `Cleanup` (removes the source test folder, runs NAS once). The `_versions` copies stay by design. **Evidence:** hash files in `t21_nas_*`.

### T7a. Off night and catch-up (daytime form first, real night last)

- **Purpose:** row 2: MISSED recorded, nothing runs in daytime after the restart, one off night sends no mail, the next night catches up.
- **Daytime form (near schedule):** see the notes above. The steps below are the real-night form and run only in the final confirmation.
- **Preconditions:** `-OwnerApproved`; last night SUCCESS; no RUNNING row; Stop between 17:00 and 22:00; Start next day 06:30 to 08:00.
- **Steps:** `t07a_off_night.ps1 -Action Stop -Confirm -OwnerApproved` (snapshot, watchdog task disabled so it does not restart the service, SYSTEM safety task at 08:30 that re-enables the watchdog and starts the service, `Stop-Service`); leave the box alone; `-Action Start -Confirm` at about 07:00; `-Action Observe` at +10 and +60 min and after the next night.
- **Observe:** MISSED rows or a queued catch-up (the missed-slot catch-up after a restart is queued, not MISSED: proven 2026-12-05); no backup starting in daytime outside the catch-up; no mail (2+ nights would give one AAM-SYS-03 mail); the next night SUCCESS.
- **Undo:** the Start action (the safety task covers a forgotten one). **Evidence:** `t21_offnight_*`.

### T7b. Daytime boot with a wrong clock (owner OK)

- **Purpose:** row 13: no backup, check or FY step under a wrong date, nothing stamped, a critical mail if mail still works (TLS may fail under a wrong date: record it), resume when the clock is right. `-Mode Skew -Minutes 20` tests the 2.1 fixes (#39/#41) without a reboot.
- **Preconditions:** `-OwnerApproved`; the box is not a domain controller and Windows Time will not step an error over 15 h (check `w32tm /query /status`); no RUNNING row; 10:00 to 14:00; you can reach the box console in case the network does not come back.
- **Steps:** `t07b_wrong_clock.ps1 -Action Set -Confirm -OwnerApproved` (reads true UTC from NTP over UDP 123, saves it, stops the service and Windows Time, sets 2021-03-10 10:30, reboots); after the boot `-Action Observe -Confirm` within 10 min; `-Action Fix -Confirm` (NTP time, or `-ManualTime 'yyyy-MM-dd HH:mm'` from your phone, local time).
- **How to restore the clock safely:** `Fix` (allowed at any time of day, never blocked by the quiet window) sets the time from NTP (no certificate needed; the reply is sanity-checked, year 2024 to 2040, as is `-ManualTime`), restores Windows Time to the start type saved at `Set`, runs `w32tm /resync /force`, checks the offset under 2 s and scans the database dump for old-year rows. By hand: Settings, Date and time, set from the phone, then run `Fix`. A scheduled safety task is useless (it runs on the wrong clock too): do not leave the box wrong when you go home. Keep the wrong-clock period under 30 min.
- **PASS:** during the wrong clock: no run starts, doctor clock row FAIL, banner; after Fix: offset under 2 s, service Running, doctor PASS, next night normal, no run row dated in the wrong period. Also record that the service started by itself after the reboot.
- **Evidence:** `t21_clock_*`.

### T8. Cloud upload timing (5 to 10 GB)

- **Purpose:** the first real GCS timing (row 12), to size a budget-stop night. Bucket and prefix are the trial's own (from `config.toml`), never the client's.
- **Preconditions:** free space on the source drive (size + 2 GB) and on the NAS destination (size + 10 GB); cloud SUCCESS last night; 09:00 to 16:00.
- **Steps (combined with T5, see T5):** the rate comes from the `-RateSeconds` window of `t05 Kill`. The stand-alone `t08 -Action Run -Set <set>` timing stays available. If the uplink is slow, generate a smaller set.
- **PASS:** run SUCCESS; GB per hour recorded; the estimate for a client night is written in the evidence: GB per hour times the cloud budget, and 366 GB divided by that.
- **Undo:** `Cleanup` then `Propagate` the same day before 18:00. **Evidence:** `t21_cloud_*`.

### T8b. Cloud blocked, then unblocked

- **Purpose:** row 7 on real GCS: the cloud pass fails with an AAM-CLD code, the NAS pass is unaffected, one mail goes out, the next run recovers.
- **Preconditions:** cloud SUCCESS last night; no RUNNING row; 10:00 to 15:30; a small set (`Generate -Set set3 -Files 2`).
- **Steps:** `t08b_cloud_blocked.ps1 -Action Block -Confirm` (outbound rule `T21 block GCS` on the addresses of storage and oauth2 googleapis, plus a SYSTEM safety task that removes it after 90 min); `-Action Run -Confirm` (or `-MidRun` to block while rclone is transferring); `-Action Unblock -Confirm` (waits 3 min, runs a manual cloud run).
- **PASS:** blocked run FAILED or PARTIAL with a plain message; NAS unaffected; one mail; after unblock SUCCESS and the incident closes with one resolved mail.
- **Undo:** `Unblock` (only rules named `T21 block GCS*` are removed). **Evidence:** `t21_cloudblock_*`.

### T9. Uninstall (issue #26): LAST, owner OK needed

- **Purpose:** uninstall removes only AAM Backup items and keeps data (`--keep-data`); the service account is kept (P248).
- **Preconditions:** all other tests done, evidence copied off the box, the T7a catch-up run SUCCESS, no RUNNING row, 10:00 to 14:00, **the owner's written OK**. It ends the trial (nightly backups stop until 2.1 is installed again). No purge variant is offered.
- **Steps:** `t09_uninstall.ps1 -OwnerOk UNINSTALL-TRIAL-INSTALL -Confirm` (inventory before, `aam uninstall --keep-data`, inventory after and diff; `-ViaInno` runs the Inno uninstaller instead); later `-Action Verify`.
- **PASS:** service, watchdog task, dashboard firewall rule, program folder gone; every other inventory line unchanged; `AamBackupSvc` (if present), `C:\ProgramData\AAM`, the source folder, the evidence folder and the lab services still there.
- **Undo:** reinstall with the installer (data folder kept). **Evidence:** `t21_uninstall_*`, `t21_inventory_before_uninstall.txt`.


### T10. Watchdog restart

- **Purpose:** `\AAM\Watchdog` restarts a stopped service (every 10 minutes). Not tested yet: on 2026-12-05 the service was restarted by hand before the task ran.
- **Preconditions:** service Running; no RUNNING or QUEUED row; no schedule slot within 20 minutes (check `aam status`); daytime; the watchdog task is Ready (`Get-ScheduledTask \AAM\Watchdog`).
- **Steps:** note the task's last run time and next run time. `Stop-Service AamBackup`. Do **not** start it. Wait up to 17 minutes. The watchdog acts on a STOPPED service only after 16 minutes (`v2/internal/watchdog/decide.go`, `StoppedGrace` 16 min). Poll `Get-Service AamBackup` every 30 s. Copy the Event Log (`AamBackup` provider) and the watchdog log.
- **PASS:** the service is Running again without any manual action within 17 minutes; the Event Log shows the stop and the start; no run row is lost; `aam status` is normal after the 3-minute grace. If it is still stopped after 17 minutes, start it by hand and record a FAIL with the task's last result.
- **Undo:** none (the watchdog is the undo). **Evidence:** a folder `C:\aam_trial_evidence\t21_watchdog_<time>` with the polling log, the task info and the Event Log.

### T11. Baseline scheduled run (2.1)

- **Purpose:** on 2.1, both schedules fire by themselves, in order, and end SUCCESS. Replaces "night 1" for the trial; the real night is the final confirmation.
- **Steps:** `t21_schedule.ps1 -Action Set -NasMinutes 5 -CloudMinutes 10 -Confirm`; restart the service (nothing running); watch `aam status` and `t21_status.ps1`; after both end, `-Action Restore -Confirm`, restart, `aam status`.
- **PASS:** NAS run starts at its slot and ends SUCCESS; the cloud run does the same; no mail beyond the normal ones; after the restore, next due is cloud 21:45 and NAS 21:46. Record the `outside_window` warning as expected.
- **Evidence:** `t21_schedule_set_*`, `t21_schedule_restore_*`, `aam status` before and after.

## What to collect at the end

Copy `C:\aam_trial_evidence\t21_*` (not `trial21_backup`) to the development PC. For each test write the outcome (PASS, FAIL, finding) in `docs/PROGRESS.md` and the doc's evidence column; tests that FAIL open an issue with the evidence path.

## Known gaps and assumptions to check at the first run

- `t21_schedule.ps1` is new and unrun: check `aam config validate` output after the first Set, and that the line `schedule = "daily HH:MM"` is what the 2.1 config writes.
- Cards still mention "night", "D3" or "night 1" in places (t01, t05, t09): read them as the near-schedule run of that test.

- "Run active" is read only from the run rows of `aam status` (`  last run: RUNNING|QUEUED (...)`, `cmd_status.go`); `run\backup.lock` is not used because the service holds it for its whole life. If `aam status` fails the check throws, it never assumes idle. If the 2.1 status text differs, fix `Test-T21RunActive` in `t21_lib.ps1`.
- Native programs (`aam`, `w32tm`, `fsutil`, `diskpart`, `icacls`, `taskkill`) run through `Invoke-T21Native` (stderr is not an error under PowerShell 5.1 with `ErrorActionPreference=Stop`; exit codes are checked and logged).
- Re-run safety: a second `t02 Break` or `t04 Repoint` is refused while an unconsumed saved copy exists; a used copy is renamed `.consumed`; `t04` keeps its test-user password only DPAPI-protected under `E:\aam_t21\disk_state`, not in the evidence folder; service stop/start steps restart the service in `finally`.
- Safety nets (the off-night and cloud-block SYSTEM tasks) are registered BEFORE the change and use StartWhenAvailable.
- T8b test validity: the block covers the addresses `storage.googleapis.com` and `oauth2.googleapis.com` resolve to at that moment. Those are shared Google front-end addresses, so other Google traffic on the box can be hit, and rclone might resolve a different front end. The script's TCP connect test and the failed run are the proof; if the run still succeeds, the block missed it and the test is invalid, not passed.
- The SMTP restore by file copy needs a service restart, so "self-heals without restart" is only tested with `-Retype`.
- The SMB loopback of T4 is unproven (see T4 risk). NAS wake-on-LAN and shutdown are not covered here (proof 5, install day, real NAS).
- The server-disk-full and program-data-volume-low cases are not played (they would need `C:` or the data drive).
- The upgrade script must come from `aam-rclone-go` (`1a5258bc` or later); `t01` refuses the older copy.
- The clock test changes the real clock. Windows Time on a non-domain machine will not step an error over 15 hours by itself; the script sets the time by hand.
- Wording independence: the scripts use exit codes and run-row states, not message text, so they work on 2.0.3, 2.1.0-rc1 and the final 2.1 wording (PR #124). `upgrade_real_night7.ps1` always exits 0, so `t01` takes its verdict from the upgrade `status.txt` (success only with `DONE ... all checks PASS` and no NO-GO, ERROR or FAIL) and the dry run from its GO line.
- Restarts inside tests happen only when needed (t02 `-RestartIfStuck` only if mail still fails after 10 minutes; t03 Release only if the dashboard did not return) and never while a run is active or queued. The undo actions (t02 Restore, t03 Release, t04 Free/Restore/Destroy, t07b Fix) are allowed inside the quiet window; starting a test is not.
- "Transfer in flight" means a RUNNING row in `aam status` plus an `rclone.exe` under the AAM program folder, not any rclone on the box. A t02 and a t04 saved copy cannot exist at the same time (each refuses to start while the other's is unconsumed).
