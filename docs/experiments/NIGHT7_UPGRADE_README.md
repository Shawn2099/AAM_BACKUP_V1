# Night-7 upgrade of the 14-night install: plan, rehearsal, go/no-go, rollback

Written 2026-12-04 on branch `upgrade-night7`, rebased on `aam-rclone-go` `64ce32d` (after the I4 merge and P244). Scripts and documents only: nothing has run on the trial box yet. The scripts were checked with the PowerShell parser and `Get-Command -Syntax`. Their helpers (the database copy query, argument quoting, the doctor parser) were run on the dev PC. The dry run of the real script was run on the dev PC, where it says NO-GO because there is no install. Nothing has run end to end; the rehearsal is the first real run. Decision P216: the 14-night install is upgraded once, around night 7, to the build with P211 to P215. This is also the first upgrade over a running service on Server 2016 (gate G6, `V1_READINESS.md` gap 2). The nights before and after the upgrade both count toward G4.

**Revision P250 (2026-12-04, owner): the real upgrade moves to Sun 2026-12-06.** The trial box is upgraded to the exact pilot build on Sunday, so it runs at least one real night on that build before the Monday 2026-12-07 client install (`PILOT_PLAN.md`). Read "night 7" in this document as "the Sunday upgrade", and "night 7 runs on build B" as "night 3 (Sun 2026-12-06 23:00) runs on the pilot build". Dates change like this: rehearsal Sun 07:30 to 09:00; night-2 morning check Sun 07:00 (`-MorningCheckDone`; nights 1 and 2 must be SUCCESS, GO item 4); dry run 10:30; `-Confirm` 10:35 to 12:30; post-checks; rollback decision by 13:00; the morning check of section 7 is Mon 2026-12-07 (before leaving for the client). Build B is the pilot build (installer version `2.0.1`). The GO conditions and the rollback are unchanged. Thu 2026-12-10 is a re-check plus the T8 actions (section 9). The 14-night count (G4) is not changed by the move.

| File | What it is |
|---|---|
| `tools/trial/upgrade_rehearsal.ps1` | Rehearsal on a lab instance (`AamLab_UPG7`). Runs detached, with `status.txt`, `results.tsv` and `stop.request`. Never touches `AamBackup`. |
| `tools/trial/upgrade_real_night7.ps1` | The real upgrade of `AamBackup`. Without `-Confirm` it prints the plan and runs the read-only pre-checks; with `-Confirm` it acts. `-Rollback` rolls back. |
| `tools/trial/upgrade_common.ps1` | Helpers shared by both scripts (dot-sourced). |
| `tools/trial/upgrade_db_query.py` | Read-only queries on a **copy** of `aam.db`: runs, RUNNING/QUEUED rows, open incidents. |
| `v2/internal/setup/upgrade_prev_after_failure_test.go` | Test for finding UPG-1 (section 8); passes since the fix on this branch. |

## 1. Facts that shape the plan (read from the code)

1. **Build A performs the night-7 upgrade, not build B.** The installer (`v2/installer/aam.iss`, `RunAamInstall`) runs the *installed* `{app}\aam.exe install --upgrade --quiet --new-bin <staging>`. The installed build is A = `45bbd4d` (deploy doc, installer SHA-256 `9D76A553...4528`). A predates `fix-upgrade-path` (`9012a22`), so fixes R4-1, R4-2 and R4-5 do **not** protect this upgrade. In A's `setup.Upgrade`:
   - A failure after the binaries are swapped (ACLs, event source, firewall, service, task, start) leaves the service stopped, B's files in place and `maintenance.flag` present. The scheduler then skips its ticks and the watchdog stays quiet for up to 2 hours (`MaintenanceFlagMaxAge`).
   - A failure while stopping the service (5 min 30 s timeout) leaves the flag behind, while the service may still be running.
   - A failure during the copy puts A back and starts it, but leaves the flag.
   - A failure at `backup_bin` or `backup_config` (renaming the old files to `.prev`, copying `config.toml.bak`) puts A back but does not start it, and leaves the flag. The script's post-checks and rollback handle this state.
   - Every run of A's upgrade replaces `aam.exe.prev` (R4-5). **Never re-run the installer after a partial failure while A is installed: roll back first.**
   - The rollback afterwards is done by whichever `aam.exe` is installed. If that is B, it has the fixes: an already stopped service is fine, and `.prev` is swapped back.
2. **The product neither waits for a running backup nor refuses one.** The owner waived the wait for v1 (P244, on finding I4). The service is stopped mid-run. At the next start, the startup sweep closes the row ABANDONED with reason `upgrade` and queues a retry 5 seconds later (`core/runner/sweep.go`), if the night's time limit has not passed. The other half of I4, merged in `abd8384`, makes the upgrade run the quick doctor after the new service starts (in its report; no rollback, exit code unchanged). That is B's code, and the night-7 upgrade runs A's code, so **the night-7 upgrade has neither**. P244 says upgrades are done in the daytime. So **the scripts refuse to upgrade while any run is RUNNING or QUEUED, or while an `rclone.exe` from the install folder is running.** The post-checks run doctor as SYSTEM themselves.
3. **A's `aam status` prints only `DB schema version: 5`** (deploy doc, problem 3). The run state is therefore read from a copy of the database through `upgrade_db_query.py`. The box has Python at `C:\Program Files\Python312\python.exe`, as `snapshot_evidence.ps1` uses. If the copy cannot be read, the answer is NO-GO.
4. **No database migration between A and the current head.** Both have migrations 001 to 005 (`store/migrations`), so build A reads the database build B leaves behind. A rollback needs no `aam.pre-NNN.db`. `config.toml` is not rewritten by the upgrade. P213 only makes `source.mode` optional, and the installed file has it. Do not save settings on the dashboard between the upgrade and a possible rollback.
5. **The upgrade does not run the P211 stale-service removal.** That step is part of `install`, and `Upgrade` does not call it. The six old disabled services stay after the upgrade. The account `AamBackupSvc` is left in place and only reported if a service used it (P248). This is expected; do not list it as a result.
6. **The version text.** `tools/build.ps1` stamps only `Version`, so commit and date read "unknown". Build B's installer with `-Version 2.0.1`. Its runs then carry `runs.app_version = 2.0.1`, which tells the nights before and after apart. The scripts compare SHA-256 hashes, not version text.

## 2. Timeline

Night numbering: install 2026-12-04 07:40; night 1 = 2026-12-04 23:00; night 6 = 2026-12-09 23:00; night 7 = 2026-12-10 23:00.

| When (box time) | Step | Who |
|---|---|---|
| Mon 12-07 or Tue 12-08, daytime (no Go builds 21:45 to 00:30) | Pick commit B (head of `aam-rclone-go` with the fixes wanted, CI green). Build kit A, kit B and release installer B on the dev PC (section 3). Copy them to the box. | Agent, main session approves B |
| Tue 12-08 or Wed 12-09, 10:00 to 18:00 | Rehearsal on the box (section 4): about 45 min, with 90 min allowed. Review `results.tsv`. Main session decides GO for the real upgrade. | Agent; main session |
| Thu 12-10, about 07:00 | Night-6 morning check (deploy doc checklist) and evidence snapshot. | Agent |
| Thu 12-10 10:00 | Dry run: `upgrade_real_night7.ps1 ... -MorningCheckDone` (no `-Confirm`). It must say GO. | Main session |
| Thu 12-10 10:05 to 12:30 (latest start) | `... -Confirm`: the upgrade takes about 2 min, the post-checks about 5 min (about 10 with `-PostRun`). | Main session |
| By 13:00 | If any post-check FAILs: `-Rollback -Confirm` (section 6). | Main session |
| Thu 12-10 23:00 | Night 7 runs on build B. Quiet window 22:30 to 06:00 (the cloud run can last until 06:00, P238): no work on the box. | none |
| Fri 12-11 morning | Night-7 check (section 7). | Agent |

## 3. Builds (dev PC only; build nothing on the box)

```powershell
# Kit A: lab build of the installed release's commit
git worktree add C:\tmp\upg7A 45bbd4d
cd C:\tmp\upg7A\v2
$env:CGO_ENABLED='0'; $env:GOOS='windows'; $env:GOARCH='amd64'
go build -trimpath -tags testseams -ldflags "-s -w -X aam/internal/buildinfo.Version=lab-45bbd4d" -o C:\tmp\upg7_kits\A\aam.exe ./cmd/aam
Copy-Item <main checkout>\v2\third_party\rclone\v1.76.0\rclone.exe C:\tmp\upg7_kits\A\
# Kit B: lab build of commit B (same commands in a worktree of B, Version=lab-<B short sha>, output C:\tmp\upg7_kits\B)
# Release B (in the worktree of B, repo root):
.\tools\build.ps1 -Installer -Version 2.0.1
Get-FileHash dist\AAMBackupSetup-2.0.1.exe, dist\aam.exe     # record both: -InstallerSha256 and -NewAamSha256
```

Copy to the box with `scp`, then check the hashes with `Get-FileHash`. Put the installer in `C:\v2trial_stage\`, the kits in `C:\aam_upg7_kits\A` and `...\B`, and the four `tools/trial/upgrade_*` files together in one folder, for example `C:\v2trial\upg7\`. Run the scripts from a `.ps1` over ssh, not inline (deploy doc, note 8).

## 4. Rehearsal (lab instance)

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File C:\v2trial\upg7\upgrade_rehearsal.ps1          # plan and input check
powershell -NoProfile -ExecutionPolicy Bypass -File C:\v2trial\upg7\upgrade_rehearsal.ps1 -Start   # detached
Get-Content C:\aam_lab\upg7\status.txt; Get-Content C:\aam_lab\upg7\results.tsv
New-Item C:\aam_lab\upg7\stop.request                                                              # stop at the next stage
```

The lab instance:
- Lab file `C:\aam_lab\upg7\lab.toml`.
- Service `AamLab_UPG7`, task `AamLabWatchdog_UPG7`, dashboard port 18490.
- Home `C:\aam_lab\upg7\home`, cloud stand-in `C:\aam_lab\upg7\cloud`.
- Source `E:\aam_lab\upg7_source\FY26-27`.
- Cloud schedule `manual`, so it never runs by itself.
- No NAS.

Every product command runs as `aam.exe --lab-file <file> <verb>` with `AAM_LAB_FILE` set. Before anything is installed, both kits must pass the lab-build check.

The script never runs `AAMBackupSetup-*.exe`. It would find `C:\ProgramData\AAM\config.toml` and upgrade the **real** install. The Inno Setup layer (staging to `{tmp}\aam-newbin`, the upgrade command line, the `upgrade-report` copy) is therefore first exercised by the real upgrade. What runs inside it is the same `aam.exe install --upgrade --quiet --new-bin <dir>` the rehearsal runs.

A fingerprint of the real install is compared after every stage: hashes of `aam.exe`, `rclone.exe` and `config.toml`, whether `.prev` and the flag exist, and the service state and PID. Any difference stops the run.

At the end, the lab service is uninstalled with `--keep-data`, and the evidence is copied to `C:\aam_trial_evidence\upg7_rehearsal_<time>`. The script refuses to start at or after 20:00 and stops itself at 21:30.

| Stage | What | Expected |
|---|---|---|
| S1 | Install A as the lab service, then set `cloud.bwlimit = '1M'` and restart it (config is read only at start) | exit 0; service running |
| S2 | One backup on A | SUCCESS; the cloud copy matches the source; baselines taken (doctor FAIL list, `config.toml` and `secrets.dpapi` hashes) |
| S3 | Upgrade A to B, idle, run by the installed A (**the night-7 case**) | exit 0; `aam.exe` = B; `aam.exe.prev` = A; `rclone.exe.prev` present; service running; heartbeat fresh; flag gone; config and secrets unchanged; no doctor FAIL beyond the baseline; next backup SUCCESS with `app_version` B |
| S4 | `aam rollback` B to A (**the night-7 fallback**) | exit 0; `aam.exe` = A; service healthy; config and secrets unchanged; backup SUCCESS with `app_version` A |
| S5 | Upgrade A to B over a RUNNING backup (120 MB of new files at 1 MB/s). The row is read again right before the upgrade; if it is no longer RUNNING, the case is inconclusive (FAIL on that check) | NOTE records what happened. Expected with A: it does not wait, the row ends ABANDONED with reason `upgrade` (I4). The cut row must not stay RUNNING; the follow-up run (product retry, or a manual run) must be SUCCESS; the cloud copy must match the source. A failure in S5 is recorded and S6 still runs (B is put on first if needed) |
| S6 | Failed upgrade B to a broken B (a file that is not a program) | exit not 0; "previous version is back"; `aam.exe` = B; service healthy; backup SUCCESS. "aam.exe.prev still holds build A" PASS when B has the UPG-1 fix (an older B fails it) |
| S7 | `aam rollback` | If `.prev` exists, back to A (expected with the UPG-1 fix). Without the fix it is gone, so the rollback refuses with "nothing to roll back to" (NOTE) and B keeps running |
| S8 | Uninstall the lab service, data kept; copy the evidence | service gone; real install untouched |

**The rehearsal passes** when every check is PASS (a B built before the UPG-1 fix fails the `.prev` check in S6 and gives the NOTE in S7). The things that must hold are: S3 and S4 all PASS, S5 with no stuck row and a successful follow-up run, S6 back on B and healthy, and the real install unchanged. Limits: it is a lab build (testseams), it uses the cloud stand-in, it has no NAS, and its doctor runs as administrator, not as SYSTEM.

## 5. Real upgrade: go/no-go and commands

```powershell
$s = 'C:\v2trial\upg7\upgrade_real_night7.ps1'
$a = @('-Installer','C:\v2trial_stage\AAMBackupSetup-2.0.1.exe','-InstallerSha256','<hex>','-NewAamSha256','<hex>','-MorningCheckDone')
powershell -NoProfile -ExecutionPolicy Bypass -File $s @a              # dry run: plan and pre-checks, changes nothing
powershell -NoProfile -ExecutionPolicy Bypass -File $s @a -Confirm     # act (detached worker; this window follows status.txt)
```

**GO only when all of these hold.** Items 1, 10 and 11 are human checks. The script checks the rest, and any FAIL is NO-GO.
1. The rehearsal passed, as in section 4, and the main session said GO.
2. Box time is 10:00 to 12:30 (the latest start, which leaves 30 minutes for a rollback before 13:00). The script refuses 22:30 to 06:00 in any case (P238: the cloud run can last until 06:00).
3. The night-6 morning check is ticked in the deploy doc (`-MorningCheckDone`).
4. Last night's `scheduled` backup rows for nas and cloud are SUCCESS. A night that needed a retry shows as NO-GO: judge it by hand.
5. No RUNNING or QUEUED row of any job. This includes a QUEUED retry row (scale finding F2). No `rclone.exe` is running from `C:\Program Files\AAM Backup`. The database copy is readable.
6. No open incident, unless the main session judged it and passes `-AcceptOpenIncidents`.
7. `AamBackup` is Running, its heartbeat is under 2 minutes old, and there is no `maintenance.flag`.
8. The installer's SHA-256 matches. The installed `aam.exe` is not already B, and there is no `aam.exe.prev` yet.
9. At least 2 GB is free on C:, and Python is present.
10. Nobody else is working on the box at that time: no lane or scale test using E:, and no other agent on the box.
11. At commit B, the upgrade command line in `v2/installer/aam.iss` (`install --upgrade --quiet --new-bin <dir> --report <file>`) uses only flags that build A's `install` accepts. A has `--answers`, `--quiet`, `--report`, `--upgrade` and `--new-bin` (`git show 45bbd4d:v2/internal/cli/cmd_install.go`), and the line at `6a5a435` fits. Check this again if a later merge changes `aam.iss` (for example the P245 long-paths change). A flag A does not know makes A exit 2 (usage) before anything is changed, but the upgrade is then not done. If B's installer carries P245, check whether its registry step also runs in upgrade mode, and record the value before and after.

Then the worker:
1. Takes the evidence snapshot to `C:\aam_trial_evidence\night7_upgrade_<time>\pre`. It holds:
   - a copy of the database, `config.toml`, logs, trace, run logs and reports;
   - `sc qc` and `sc qfailure` output, and the watchdog task XML;
   - **build A's `aam.exe` and `rclone.exe`**, for a rollback by hand;
   - `hashes.txt`;
   - a doctor run as SYSTEM.
2. Checks again that no run is RUNNING or QUEUED.
3. Runs `AAMBackupSetup-2.0.1.exe /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG=<evidence>\setup_upgrade.log`.
4. Runs the post-checks.

**Post-checks** (any FAIL means roll back):
1. The installer exits 0, and the setup log says `aam.exe install exit code: 0`.
2. `aam.exe` = B's hash. `aam.exe.prev` and `rclone.exe.prev` = the hashes of A.
3. The service is Running. The heartbeat was written after the upgrade. `maintenance.flag` is gone (the new service deletes it at start).
4. The service account, start type (delayed start included), the `\AAM\Watchdog` program and arguments, and the 8443 listener are the same as just before the upgrade. They are compared with the values recorded in `pre\hashes.txt`, not with expected text.
5. `config.toml` and `secrets.dpapi` are unchanged.
6. Doctor as SYSTEM shows no FAIL that was not already in the pre-upgrade list (at deploy that list was only `secrets`).
7. No new open incident.
8. **Only with `-PostRun` (off by default; the owner runs the post-upgrade manual backups himself, so leave it off):** one manual backup each to nas and to cloud ends SUCCESS with `app_version` 2.0.1. This proves B before night 7 and leaves time to roll back the same morning. But it is an extra daytime run inside the G4 soak, and if it fails it opens an incident and sends mail. Without `-PostRun`, night 7 is the first run on B.

## 6. Rollback

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File $s -Rollback -NewAamSha256 <hex> -Confirm   # finds the latest night7_upgrade_* evidence
```

The worker takes a new evidence snapshot first. Then:
- **If `aam.exe` is B and `aam.exe.prev` exists:** `"C:\Program Files\AAM Backup\aam.exe" rollback`. This is B's code: it stops the service (already stopped is fine), swaps `.prev` back, and starts the service. Build A then deletes the flag at start.
- **Otherwise, or if that fails, by hand:**
  1. `Stop-Service AamBackup` (wait up to 6 minutes).
  2. Copy `aam.exe.prev` over `aam.exe`, or `pre\aam.exe` if `.prev` is missing or wrong. Do the same for `rclone.exe`. Every copy is checked against the hash of A.
  3. **Move** (never delete) a leftover `maintenance.flag` into the evidence folder.
  4. `Start-Service AamBackup`.

After either path, the same post-checks run, expecting A's hash, and the two manual backups run only with `-PostRun`. If the script itself cannot run, the same steps by hand are printed in `upgrade.log` after a failed post-check.

When to roll back:
- Any post-check FAIL.
- The service not staying up.
- A failed night 7 caused by the upgrade. Decide in the morning, after the night-7 check, not in the night window.

A rollback keeps the 14-night count (G4 counts the nights before and after, and P239 restarts the count only for a nightly-path fix), but G6's upgrade proof is then not met. Plan a second attempt with a fixed B.

## 7. Night-7 morning check (Fri 2026-12-11)

Run the deploy doc's morning check (`experiments/2026-12-04_trial_14night_deploy.md`), plus:
1. In `runs`, the two `scheduled` backup rows for 2026-12-10 23:00 (nas and cloud) are `SUCCESS` with `app_version` 2.0.1, both ended before 06:00. There are no ABANDONED rows with reason `upgrade`.
2. No new incident. `notifications` shows nothing unexpected.
3. Heartbeat is fresh. `\AAM\Watchdog` last result is 0, and `watchdog_state.json` is recent. There is no `maintenance.flag`.
4. `aam.exe` still has B's hash, and `aam.exe.prev` still has A's (the rollback target is kept).
5. Doctor as SYSTEM (`doctor_as_system.ps1`) shows the same FAIL list as before the upgrade.
6. The churn files of 12-10 are on both destinations, and `check_cloud.ps1` shows 0 differences.
7. Take the evidence snapshot. Write the result into the deploy doc and `PROGRESS.md`.

## 8. What counts, and findings

**G4 (14 real nights).** Nights 1 to 6 on A and nights 7 to 14 on B all count (P216). Each counts when its morning check is clean. Daytime manual runs (`-PostRun`) are not nights. If the upgrade makes night 7 MISSED or FAILED, that night is a failure, judged like any other.

**G6 (installer).** This upgrade is the evidence for "upgrade from one v1 build to the next over a running service on Server 2016" when all three hold:
- the installer exits 0 and every post-check is PASS;
- night 7 is SUCCESS on both destinations on B;
- the rehearsal shows the rollback (S4) and the restore after a failed upgrade (S6).

The "over a running backup" part is shown only in the lab (S5). The real upgrade refuses a running backup by design. G6 also needs the clean install and the uninstall (P237, after night 14); they are not part of this plan.

**Findings from reading the code:**
- **UPG-1 (MEDIUM, fixed on this branch).** A failed upgrade lost the rollback target. After A to B, a failed B to C (the new service does not start) deleted `aam.exe.prev` (A), renamed B to `.prev`, and on abort renamed it back: B ran, `.prev` was gone, and `aam rollback` answered "nothing to roll back to", breaking the RUNBOOK section 6 promise. Fix: `setup.Upgrade` now sets the earlier `.prev` aside as `.prev.keep` (same for `rclone.exe.prev`), puts it back when the upgrade aborts, and deletes it once the new service has started. Test: `TestUpgradeFailureKeepsEarlierPrev` (`v2/internal/setup/upgrade_prev_after_failure_test.go`). It never affected the night-7 upgrade itself (that runs A's code, and the hand rollback keeps A's binaries in `pre\`); with B installed, every later upgrade has the fix. Remaining risk: a crash or power loss in the middle of the swap can leave `aam.exe.prev.keep` beside `.prev`; the RUNBOOK hand rollback (copy `.prev` over `aam.exe`) still works, and the next successful upgrade deletes it.
- **Night-7 risk (deployment fact, not a code bug at head).** A's upgrade code runs, so R4-1, R4-2 and R4-5 do not apply (section 1). The mitigation is the pre-checks, the evidence copy of A's binaries, never re-running the installer after a partial failure, and the rollback in section 6.
- **I4.** The wait was waived (P244). The quick doctor after the upgrade (merged `abd8384`) first runs at the B-to-C upgrade, not at this one.
- A valid program that crashes after start passes the product's `StartService` (it does not wait for Running), so the product does not roll it back. The post-checks (service Running, heartbeat after the upgrade) catch it. This is part of I4's missing "follow-up check".

## 9. Thursday 2026-12-10: re-check and T8 (P250; approved additions)

These are the only planned actions on the real trial install after the Sunday upgrade. By the main session, 11:00 to 12:30 box time, never in the 22:30 to 06:00 window, never during a run.

**Re-check first** (any failure: stop, no T8 actions, judge by hand):
1. `AamBackup` Running, heartbeat under 2 minutes old, no `maintenance.flag`, `\AAM\Watchdog` last result 0.
2. In `runs`, every scheduled night since the Sunday upgrade is `SUCCESS` on both destinations with `app_version` 2.0.1, none ABANDONED with reason `upgrade`.
3. Doctor as SYSTEM: the same FAIL list as before the upgrade. No new open incident.
4. `aam.exe` is B's hash and `aam.exe.prev` still holds A's.

**T8 actions** (in this order, each written into the deploy doc with the time and the result):
1. **Watchdog proof 15.** End the service process by hand (`Stop-Process` on the `aam.exe` of the service, not `Stop-Service`). The watchdog task restarts it and sends a mail; after the restart a RESOLVED mail follows. Record the times, both mails (alert and resolved arrive on the real list), the heartbeat after the restart, and that no run row stayed RUNNING.
2. **Real alert and resolved mails:** produced by action 1; confirm both arrived and read their text.
3. **Dashboard actions:** Run now (one backup; record it so that night's count stays clean and it is not a night), a settings save that changes nothing (the config hash is unchanged), a report download, the Decisions page opens.
4. Take the evidence snapshot.

Mon 2026-12-07 08:00 (before leaving for the client) the weekly report mail is checked on both lists: that line is in the deploy doc's morning check.
