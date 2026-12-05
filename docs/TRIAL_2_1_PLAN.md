# 2.1 trial-box test plan (prepared, not run)

Written 2026-12-05 on branch `trial-2-1-plan` (from `origin/2.1-w2`). **Nothing here has run.** The scripts in `tools/trial21/` were checked with the PowerShell parser, and the pure helpers (the delete guards, the quiet-window test) were run on the development PC. Everything that touches the service, the NAS, the bucket or the clock is unproven until the first run on the box. Evidence map: `aam_ste_audit\common_failures_2.1.md` (rows 2, 3, 7, 9, 13, 15, 16, 17).

Start only after 2.1 is built, its installer SHA-256 and `dist\aam.exe` SHA-256 are recorded, and the owner says go.

## Rules for every script

- Run **on the box, elevated**, from a folder with `tools\trial21\` copied in. Over ssh, run from a `.ps1` file (quoting breaks paths). Long steps: `t21_detached.ps1` starts any `tNN` script detached, with a log.
- Every script prints its plan and **changes nothing without `-Confirm`**. Owner-approval tests (t07a, t07b, t09) also need `-OwnerApproved` / `-OwnerOk`.
- `C:\AAMBackup*` is never read or written (`Assert-T21NotProd`). The real trial install (`C:\Program Files\AAM Backup`, `C:\ProgramData\AAM`, service `AamBackup`) is only read, except the named steps below that copy `config.toml` or `secrets.dpapi` aside and back (t02, t04).
- Deletes happen only below a folder named `_T21_*` or under `E:\aam_t21` (`Remove-T21Item` refuses anything else). Test data uses few big files, so a deletion stays under the deletion-guard floor (20 files) and raises no AAM-DEL-01.
- No step starts in 22:30 to 03:00 (`Assert-T21NotQuiet`), except the off-night (t07a Stop starts at 17:00 to 22:00 and then the night is the test).
- Passwords are never written to a file or log. The SMTP test uses a dummy string to break and the saved encrypted store to restore (or you type the password at a prompt; it is held in memory and goes to `aam set-secret` on standard input).
- Evidence: `C:\aam_trial_evidence\t21_<test>_<time>\` (`steps.log`, one `snap_*` folder per snapshot with `aam_status.txt`, `eventlog.txt`, `dashboard.txt`, `disks.txt`, database copy and dump, `doctor.txt`). Never deleted. Do not copy the `trial21_backup` folder off the box (it holds the encrypted secret store).
- Quick reads at any time: `& "C:\Program Files\AAM Backup\aam.exe" status`, `Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='AamBackup'} -MaxEvents 30`, and the dashboard on the dashboard port.

## Gates

- **Day gate (every morning):** `t00_preflight.ps1 -Tag morning_dN`. The previous night must be SUCCESS on NAS and cloud (SKIPPED_FILES is acceptable only if the same names as the nights before). If not, stop the plan and find the cause (rule: root cause, not patches).
- **Evening gate (17:30, every day except D3):** `t00_preflight.ps1 -Tag evening_dN`: service Running, no test leftovers (firewall rule, listener, repointed NAS, wrong clock), mail works (`aam mail-test`), free space fine. Only then leave the box for the night.
- **Stop rule:** a FAIL in t01 (upgrade) stops everything until rollback and cause. Other tests: record, restore the box to normal, continue with the next test unless the restore itself failed.

## Order and day-by-day schedule (box time)

Install timing: nightly NAS 23:00, cloud after, both stop 06:00. The box is quiet 22:30 to 03:00. D1 is the day 2.1 is installed.

| When | Test | Scripts |
|---|---|---|
| **D1** 07:00 | Morning check of the last 2.0.3 night | t00 |
| D1 10:00 | **T1 upgrade 2.0.3 to 2.1** (window 10:00 to 12:30 start), post-checks | t00, t01, t01c |
| D1 11:00 | **T1b rollback to 2.0.3** (issue #27), post-checks on the 2.0.3 hash | t01b, t01c |
| D1 12:15 | Upgrade again to 2.1 (`-ReplacePrev`), post-checks. 2.1 is now installed for the nights | t01, t01c |
| D1 13:30 to 16:00 | **T2 wrong Gmail app password**: Break, Observe at +10 and +30 min, Restore, wait 10 min | t02 |
| D1 17:30 | Evening gate (mail must work again). Night 1 runs on 2.1 untouched | t00 |
| **D2** 07:00 | Day gate: **night 1 on 2.1 must be SUCCESS both**. This is the baseline night | t00 |
| D2 10:00 | **T3 dashboard port busy**: Block, Observe at +1 and +10 min, Release | t03 |
| D2 11:15 | **T6 NAS files deleted, moved, changed**: Prepare, Damage, Observe, Cleanup | t06 |
| D2 13:00 | **T8 cloud timing**: Generate `set2` (5 GB), timed Run | t08 |
| D2 14:30 | **T5 kill mid backup** (Process mode) on `set1` (6 GB): Kill, Observe at +5, +35, +60 min | t08 Generate, t05 |
| D2 16:00 | **T8b cloud blocked mid-run** on `set3` (2 GB), Unblock, recovery run | t08, t08b |
| D2 17:00 | Cleanup of all test data and Propagate (nas, cloud) before 18:00. Evening gate. Night 2 runs on 2.1 | t08, t00 |
| **D3** 07:00 | Day gate: night 2 SUCCESS both (it carried the cleanup deletions and the earlier faults) | t00 |
| D3 10:00 | **T7b wrong clock at boot** (owner OK): Set (reboot), Observe, Fix by 10:30 | t07b, t00 |
| D3 11:00 | **T4 small full disk**: Create, Repoint, Run, Fill, Run, Free, Run, Restore, Destroy (done by 15:30) | t04 |
| D3 15:30 | If D2 overran: T5 Service mode on `set4`, or the T7b skew mode (`-Mode Skew -Minutes 20`) | t05, t07b |
| D3 17:30 | **T7a off night** (owner OK): Stop between 17:00 and 22:00. Box left alone, service and watchdog down | t07a |
| **D4** 07:00 | T7a Start; Observe at +10 and +60 min. No backup may start in daytime, no mail for one night | t07a |
| D4 night | Night 4: catch-up proof (backups run again normally) | none |
| **D5** 07:00 | Day gate: night 4 SUCCESS both; weekly check caught up if due. Evidence archive | t00 |
| After D5, only with the owner's OK | **T9 uninstall (LAST)** (issue #26) | t09 |

Why this order: the upgrade comes first (everything else tests the 2.1 build). Rollback is tested while no 2.1-only setting has been changed (the rollback refuses otherwise, P268), then 2.1 goes back on before the first night. Mail is broken and repaired on D1 so the later tests can rely on mail. Night 1 and night 2 are untouched or fully repaired, so two nights are real 2.1 baselines. The disruptive tests (clock reboot, disk repoint, off-night) come last, and the off-night is the final test before uninstall because it costs one night. Uninstall ends the trial. If D2 overruns, move T8b and T5 to D3 afternoon; never move anything into the evening.

## Test cards

Each card: purpose, preconditions, steps, observe, PASS, undo, window, evidence. Script header comments hold the same text.

### T1. Upgrade 2.0.3 to 2.1

- **Purpose:** the real upgrade path on the trial box (the installed 2.0.3 code does the upgrade, #58/#59), settings and data kept, service back up.
- **Preconditions:** 2.1 installer and `dist\aam.exe` hashes recorded; copy `tools\trial\upgrade_real_night7.ps1`, `upgrade_common.ps1`, `upgrade_db_query.py` **from `aam-rclone-go` commit `1a5258bc` or later** (it has `-AllowNightWindow` and `-ReplacePrev`; `2.1-w2` carries the older copy) into one folder, e.g. `C:\v2trial\upg21`; morning check done; no RUNNING row.
- **Steps:** `t00_preflight.ps1`; `t01_upgrade_to_21.ps1 -UpgradeDir C:\v2trial\upg21 -Installer <exe> -InstallerSha256 <hex> -NewAamSha256 <hex>` (dry run, must say GO), same with `-Confirm`; then `t01c_post_checks.ps1 -ExpectSha256 <aam.exe hash>`. Open the dashboard by hand (login, status, settings page: guided settings are new).
- **Observe:** dashboard, Event Log (service stop/start, no Error), upgrade report `C:\ProgramData\AAM\upgrade-report-*.txt`, `aam status` (2.1 prints more than the schema version), `aam doctor` (no new FAIL), `maintenance.flag` gone, `aam.exe.prev` present.
- **PASS:** every line of t01c PASS; next due times listed; the first scheduled night SUCCESS.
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
- **Steps:** `t02_smtp_wrong_password.ps1 -Action Break -Confirm` (saves the store, sets a dummy, runs mail-test: must fail); `-Action Observe -Confirm` at +10 and +30 min; `-Action Restore -Confirm -RestartIfStuck` (file copy needs a service restart; to test the real "no restart" self-heal use `-Retype` and type the app password once at the prompt).
- **Observe:** dashboard banner words; Event Log id/message for AAM-MAIL-01/02; the doctor mail row; whether queued mails leave after the restore; whether a resolved mail arrives.
- **PASS:** broken state is visible to an admin (banner or incident) without reading a log; after restore `mail-test` succeeds, the outbox empties, the incident closes. Record whether a restart was needed.
- **Undo:** the Restore action (saved store in `C:\ProgramData\AAM\trial21_backup`). **Evidence:** `t21_smtp_*`, `mail_test_broken.txt`, `mail_test_restored.txt`.

### T3. Dashboard port already in use

- **Purpose:** row 17: AAM-WEB-01 after 3 failed listens (Event Log id 103, once), backups unaffected, recovery when the port is freed.
- **Preconditions:** 2.1 installed; no RUNNING row; 10:00 to 16:00, not within 2 h of 23:00.
- **Steps:** `t03_port_in_use.ps1 -Action Block -Confirm` (stops the service, starts a listener on the configured dashboard port, starts the service); `-Action Observe` at +1 and +10 min; `-Action Release -Confirm`.
- **Observe:** Event Log id 103 and AAM-WEB-01 (once, not repeated); the probe in `dashboard.txt` shows the listener, not the dashboard; `aam status` still works; service stays Running; a manual NAS run still starts; after Release the dashboard returns by itself within 5 min (or the script restarts the service and records it as a finding).
- **PASS:** incident raised once with a clear message, backups unaffected, dashboard recovers, incident closes.
- **Undo:** Release kills only the listener it started (pid in `C:\aam_trial_evidence\t21_port_state.txt`). **Evidence:** `t21_port_*`.

### T4. Small full disk

- **Purpose:** the real full-destination guard (AAM-DST-11 under 5 GiB free) and recovery, without touching `C:` or the real NAS. A full source or program-data volume stays UNIT-only (it would need the system or data drive).
- **Preconditions:** non-system host drive with 14 GB free (default `E:\aam_t21\disk`); last night clean; no RUNNING row; 11:00 to 15:30; the owner knows the NAS destination is repointed to a local test share meanwhile.
- **Steps:** `t04_small_disk.ps1` actions in order, each `-Confirm`: `Create` (8 GB expandable VHDX as `V:`, local user `t21nas`, share `t21_small`); `Repoint` (saves `config.toml` and `secrets.dpapi`, changes `[nas]` path and username only, sets the NAS password by standard input, restarts the service); `Run` (expect SUCCESS); `Fill` (leaves about 3 GB free); `Run` (expect AAM-DST-11); `Free`; `Run` (expect SUCCESS); `Restore`; `Destroy`.
- **Observe:** the fault code, the one mail, that the cloud pass the same night is unaffected, that nothing was deleted, that the third run recovers without any other action. If the first run is BLOCKED by a target-identity code (new destination, old marker record), note it and use `aam decide adopt_target --target nas`.
- **PASS:** refusal under the floor, recovery after space returns, original NAS and config restored (hash compare in the log), one final manual run to the original NAS is SUCCESS.
- **Undo:** `Restore` then `Destroy`. **Known risk:** SMB to the same machine under a local account may be refused by Windows loopback rules; if `Repoint` runs end in a login fault, restore at once and use the dev PC share with a second small VHDX instead (record it). **Evidence:** `t21_disk_*`.

### T5. Stop AAM Backup during a running backup (issue #28)

- **Purpose:** crash and stop with a real transfer in flight: the row ends ABANDONED, partial files are handled, the occurrence is re-run and ends SUCCESS.
- **Preconditions:** test data present (T8 `Generate -Set set1`, 6 files of 1 GB); 10:00 to 16:00; no other kill in the last 24 h for Process mode (SCM recovery allows 3 restarts a day).
- **Steps:** `t05_kill_mid_backup.ps1 -Action Kill -Mode Process -Confirm` (starts a cloud run, waits for `rclone.exe`, 90 s, kills the service process); `-Action Observe` at +5, +35, +60 min. Later, once, `-Mode Service` (Stop-Service) on `set4`.
- **Observe:** SCM recovery restarts the service in about 60 s (Event Log 7031); the killed row is ABANDONED (reason crash or stop), not left RUNNING; a new row for the same occurrence is queued (restart retry about 30 min, P219) and ends SUCCESS; no `.partial` leftovers at the destination; at most one mail.
- **PASS:** as above, and the cloud copy matches (`rclone check` or the next audit).
- **Undo:** none needed (if the service does not return in 20 min the script starts it and logs a FINDING). **Evidence:** `t21_kill_*`.

### T6. Files deleted, moved or changed on the NAS

- **Purpose:** S5: the next backup copies back what the NAS lost or moved; a changed NAS copy is replaced and the old copy goes to `_versions`.
- **Preconditions:** NAS reachable from the session (if not: `net use \\host\share /user:HOST\user *`, you type the password, nothing is stored); NAS SUCCESS last night; 10:00 to 16:00.
- **Steps:** `t06_nas_changes.ps1` `Prepare` (5 files plus a sub folder in `...\Daily Work\_T21_nas_test`, manual NAS run, hash compare); `Damage` (delete A, move B, append to C, leave D, delete the sub folder, on the NAS copy only); `Observe` (manual NAS run, hash compare, search `_versions`); `Cleanup`.
- **PASS:** A, B (original place), C (source content), E back; D untouched; the changed C copy is under `_versions`; run SUCCESS; no deletion incident. The weekly check (Sunday night) is the second repair path and is not tested here.
- **Undo:** `Cleanup` (removes the source test folder, runs NAS once). The `_versions` copies stay by design. **Evidence:** hash files in `t21_nas_*`.

### T7a. One planned off night (owner OK)

- **Purpose:** row 2: MISSED recorded, nothing runs in daytime after the restart, one off night sends no mail, the next night catches up.
- **Preconditions:** `-OwnerApproved`; last night SUCCESS; no RUNNING row; Stop between 17:00 and 22:00; Start next day 06:30 to 08:00.
- **Steps:** `t07a_off_night.ps1 -Action Stop -Confirm -OwnerApproved` (snapshot, watchdog task disabled so it does not restart the service, SYSTEM safety task at 08:30 that re-enables the watchdog and starts the service, `Stop-Service`); leave the box alone; `-Action Start -Confirm` at about 07:00; `-Action Observe` at +10 and +60 min and after the next night.
- **Observe:** MISSED rows for both targets; no backup starting in daytime; no mail (2+ nights would give one AAM-SYS-03 mail); the next night SUCCESS.
- **Undo:** the Start action (the safety task covers a forgotten one). **Evidence:** `t21_offnight_*`.

### T7b. Daytime boot with a wrong clock (owner OK)

- **Purpose:** row 13: no backup, check or FY step under a wrong date, nothing stamped, a critical mail if mail still works (TLS may fail under a wrong date: record it), resume when the clock is right. `-Mode Skew -Minutes 20` tests the 2.1 fixes (#39/#41) without a reboot.
- **Preconditions:** `-OwnerApproved`; the box is not a domain controller and Windows Time will not step an error over 15 h (check `w32tm /query /status`); no RUNNING row; 10:00 to 14:00; you can reach the box console in case the network does not come back.
- **Steps:** `t07b_wrong_clock.ps1 -Action Set -Confirm -OwnerApproved` (reads true UTC from NTP over UDP 123, saves it, stops the service and Windows Time, sets 2021-03-10 10:30, reboots); after the boot `-Action Observe -Confirm` within 10 min; `-Action Fix -Confirm` (NTP time, or `-ManualTime 'yyyy-MM-dd HH:mm'` from your phone, local time).
- **How to restore the clock safely:** `Fix` sets the time from NTP (no certificate needed), turns Windows Time back on to Automatic, runs `w32tm /resync /force`, checks the offset under 2 s and scans the database dump for old-year rows. By hand: Settings, Date and time, set from the phone, then run `Fix`. A scheduled safety task is useless (it runs on the wrong clock too): do not leave the box wrong when you go home. Keep the wrong-clock period under 30 min.
- **PASS:** during the wrong clock: no run starts, doctor clock row FAIL, banner; after Fix: offset under 2 s, service Running, doctor PASS, next night normal, no run row dated in the wrong period. Also record that the service started by itself after the reboot.
- **Evidence:** `t21_clock_*`.

### T8. Cloud upload timing (5 to 10 GB)

- **Purpose:** the first real GCS timing (row 12), to size a budget-stop night. Bucket and prefix are the trial's own (from `config.toml`), never the client's.
- **Preconditions:** free space on the source drive (size + 2 GB) and on the NAS destination (size + 10 GB); cloud SUCCESS last night; 09:00 to 16:00.
- **Steps:** `t08_cloud_timing.ps1 -Action Generate -Set set2 -Files 5 -FileMB 1024 -Confirm`; `-Action Run -Set set2 -Confirm` (use `t21_detached.ps1`); read the log line GB per hour. If the uplink is slow (over 2 h), generate a smaller set.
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
- **Preconditions:** all other tests done, evidence copied off the box, last night SUCCESS, no RUNNING row, 10:00 to 14:00, **the owner's written OK**. It ends the trial (nightly backups stop until 2.1 is installed again). No purge variant is offered.
- **Steps:** `t09_uninstall.ps1 -OwnerOk UNINSTALL-TRIAL-INSTALL -Confirm` (inventory before, `aam uninstall --keep-data`, inventory after and diff; `-ViaInno` runs the Inno uninstaller instead); later `-Action Verify`.
- **PASS:** service, watchdog task, dashboard firewall rule, program folder gone; every other inventory line unchanged; `AamBackupSvc` (if present), `C:\ProgramData\AAM`, the source folder, the evidence folder and the lab services still there.
- **Undo:** reinstall with the installer (data folder kept). **Evidence:** `t21_uninstall_*`, `t21_inventory_before_uninstall.txt`.

## What to collect at the end

Copy `C:\aam_trial_evidence\t21_*` (not `trial21_backup`) to the development PC. For each test write the outcome (PASS, FAIL, finding) in `docs/PROGRESS.md` and the doc's evidence column; tests that FAIL open an issue with the evidence path.

## Known gaps and assumptions to check at the first run

- Test run state is read from `aam status` text containing `RUNNING` or from `run\backup.lock`; if the 2.1 status text differs, fix `Test-T21RunActive` in `t21_lib.ps1`.
- The SMTP restore by file copy needs a service restart, so "self-heals without restart" is only tested with `-Retype`.
- The SMB loopback of T4 is unproven (see T4 risk). NAS wake-on-LAN and shutdown are not covered here (proof 5, install day, real NAS).
- The server-disk-full and program-data-volume-low cases are not played (they would need `C:` or the data drive).
- The upgrade script must come from `aam-rclone-go` (`1a5258bc` or later); `t01` refuses the older copy.
- The clock test changes the real clock. Windows Time on a non-domain machine will not step an error over 15 hours by itself; the script sets the time by hand.
