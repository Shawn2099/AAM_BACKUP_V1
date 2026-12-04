# Restore trial (A) and hand-upload-then-adopt trial (B)

Status: scripts WRITTEN and checked locally (parse, pure logic, `-DryRun` of both flows, lab file accepted by a real lab build). **Not run end to end on any machine.** They run on the trial box on the afternoon of 2026-12-05, after the L20b lane and the scale test have finished. Branch `trial-restore-adopt`. Decisions behind them: P194, P196 (hand upload and adopt, wrong folder name), P214 (restore a whole year), P205 (bucket versions), P217 (no new features: this is testing only).

All scripts are in `tools\trial\`: `trial_lib.ps1` (shared), `trial_restore.ps1` (A), `trial_adopt.ps1` (B), `trial_ctl.ps1` (start, status, stop, resume), `trial_cleanup.ps1`, `trial_selftest.ps1`. PowerShell 5.1, ASCII only.

## What each trial proves

**A, restore (P214).** A lab install with a NAS destination (a lab folder on the dev PC share) and the cloud stand-in (a local folder behind the remote `aam_gcs:`). Seeds one year folder (`FY26-27`, 33 files, about 9 MB, with spaces, one accented name and one empty file), backs up to both, edits two files, deletes one, adds one, backs up again. Then:

1. `aam restore` from the NAS, SHA-256 of every file against the live source. Exit evidence: 0 differences.
2. `aam restore` from the cloud stand-in, same comparison.
3. By hand, the old copies of three files from NAS `_versions` (rclone `copyto`), each compared with the hash recorded before the change.
4. Optional `-RealCloud`: a second, cloud-only lab install on the real bucket under the prefix `aam-v2-test-restore<suffix>/` (tests use only `aam-v2-test*` prefixes): backup, change, backup, `aam restore`, hash compare, and an older object generation fetched through the GCS JSON API and compared with the original hash. Without `-RealCloud` this last step is **SKIPPED**, never reported as a pass (the stand-in folder keeps no old versions, and rclone 1.76 cannot list noncurrent versions).

**B, hand first upload, then adopt (P194, P196).** Seeds a lab source, uploads `FY26-27` by hand with rclone (the RUNBOOK section 6 commands) to a lab NAS folder and a lab cloud folder, checks both copies with `rclone check`, installs the lab instance, then:

1. First run on each destination must stop at the marker check (`AAM-DST-10`, "decision needed"), copy 0 files, write no marker.
2. `aam decide adopt_target --target nas|cloud --yes` ("Saved (decision N).").
3. Next run on each: 0 files, 0 bytes, no `Copied` line in the transfer log, `copied.txt` absent or empty (both are accepted; which one happens is recorded), marker now present, destination hashes equal to the source.
4. One file edited: the next run copies exactly that file.
5. Wrong-name case (second lab instance): source folder `FY 26-27`, hand copy `FY26-27`. The run after adopting is **recorded, not asserted**: P196(2) expects the year copied again under `FY 26-27`; the status file lists the folder names found at both destinations.

## Before you start (once)

1. Build the lab kit on the dev PC and copy it to a NEW folder on the box (never over the lane kit `C:\aam_labkit`): `.\tools\harness\build_labkit.ps1 -Out <folder>`, then copy `aam.exe` (the `testseams` lab build) and `rclone.exe` (v1.76.0) into `C:\aam_labkit_TRIAL`. A release `aam.exe` refuses `--lab-file`, so a wrong file fails at the first lab build check instead of touching anything. Copy `tools\trial\trial_*.ps1` to the box, for example `C:\aam_trial_scripts`.
2. Check by hand that nothing else is running: the L20b lane and the scale test are done, no `AamLab_*` service is running (`Get-Service AamLab_*`), drives `E:` and `F:` have a few GB free (the scripts check: 2 GB and 1 GB), the dev PC share `\\DESKTOP-N7II2M6\aam_nas` is reachable.
3. `C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi` must exist (read only; holds the NAS password and, for `-RealCloud`, the real GCS key). The scripts never print them and never write them to a file.
4. Run `.\trial_selftest.ps1 -LabAam C:\aam_labkit_TRIAL\aam.exe -Rclone C:\aam_labkit_TRIAL\rclone.exe` on the box once (about 1 minute, touches only a temp folder). It parses the scripts, checks the logic, dry-runs both trials, has the lab build validate the lab files, and runs the real hand rclone copy and check commands (`FY 26-27`, `~$*` excludes) between temp folders. It must end with `all checks passed` (run on the dev PC on 2026-12-04: all passed).

## Start, watch, stop, resume

Run from an elevated PowerShell in the scripts folder. Both trials may run one after the other (not at the same time: each needs the share and its own ports; B first is fine).

```powershell
.\trial_ctl.ps1 -Trial adopt   -Action start                     # trial B, detached (Win32_Process Create)
.\trial_ctl.ps1 -Trial restore -Action start                     # trial A
.\trial_ctl.ps1 -Trial restore -Action start -ScriptArgs '-RealCloud -RealBucket <bucket name>'   # A with the real bucket
.\trial_ctl.ps1 -Trial adopt   -Action status                    # running or not, last 25 status lines, finished steps
Get-Content C:\aam_lab\aam_lab_trial_adopt\launcher\adopt_status.txt -Wait -Tail 20     # watch
.\trial_ctl.ps1 -Trial adopt   -Action stop -Reason 'why'        # writes stop.request; stops BEFORE the next step
.\trial_ctl.ps1 -Trial adopt   -Action resume                    # removes stop.request, starts again; finished steps are skipped
```

- A command that is running is never killed by `stop` (a backup killed half way proves nothing); the script ends after it.
- A failed step stops the script with a `STEP ... FAIL: <reason>` line in the status file. Nothing is undone. Fix the cause, run `-Action resume`: the failed step runs again, finished steps are skipped (`state.txt`).
- Quiet window: the box is quiet 22:30 to 03:00. No step starts inside it; the script waits (status line `HOLD`) and `stop` still works. Typical runs end well before 22:30 when started by 16:00.
- A second start for the same trial is refused while one is running (pid file).
- **Fresh start needs a fresh name.** The preflight refuses a lab NAS folder or cloud stand-in folder that already exists. To run a trial again, give `-Suffix _b` (`.\trial_ctl.ps1 -Trial adopt -Action start -Suffix _b`); it becomes a new set of lab folders. Nothing is ever reused or cleaned.

## Expected duration on the box

Estimates from the product's earlier trial timings (small data), not measured:

- Trial A: about 30 to 45 minutes (installs about 2 minutes each, 4 foreground backups of seconds to a minute, 2 restores with hashing over SMB). With `-RealCloud` add 20 to 30 minutes (internet upload of about 9 MB twice, token and API calls).
- Trial B: about 25 to 40 minutes (two instances, six backup runs, hand uploads, wrong-name case).

## Where the evidence is

Per trial `<T>` in `restore` or `adopt` (plus suffix), the folder is `C:\aam_lab\aam_lab_trial_<T><suffix>\`:

| Path | What |
|---|---|
| `launcher\<T>_status.txt` | The status file: one timestamped line per step, command and result. Read this first. |
| `launcher\<T>_trial.log` | Same plus command lines (no stdin, no secrets) and debug detail. |
| `launcher\state.txt`, `facts.txt` | Finished steps; recorded facts (start and end fingerprint of the real install, hashes). |
| `launcher\steps\NN_<tag>.out` | Exact output (stdout and stderr) of every command, `aam run`, `aam restore`, `aam decide`, rclone. Hand rclone logs and `rclone check` results are here too. |
| `evidence\hash_*.txt` | The SHA-256 comparison reports (SAME / DIFF / MISSING / EXTRA, with counts and "DIFFERENCES n"). `manifest_*`, `changes_recorded.txt` hold the original hashes. |
| `<instance>\home\` | The lab instance's own folder: `logs`, `run_logs\<date>\<hhmm>_backup_<target>_...` (with `copied.txt`, `commands.jsonl`, `run.jsonl`), database. Instances: `std` and `real` (A); `main` and `wrong` (B). |
| `<instance>\lab.toml` | The lab settings file of that instance (no secrets). |
| `E:\aam_lab\aam_lab_trial_<T><suffix>\<instance>\source`, `...\restored` | The lab source and the restored copies. |
| `F:\aam_lab\aam_lab_trial_<T><suffix>\<instance>\cloud` | The cloud stand-in. |
| `C:\Restored\<time>.restore-log` and `<restore dest>.restore-log` | `aam restore` writes these itself (it always writes under `C:\Restored`). |
| `\\DESKTOP-N7II2M6\aam_nas\aam_lab_trial_<T><suffix>_evidence\` | A copy of the launcher and evidence folders and of each instance's logs, made at the end (best effort, retried at the end of a later run). |

The status file of a finished run ends `DONE trial ...: every step OK. Nothing was deleted.` Exit evidence to quote: for A, the three `hash_restore_*.txt` reports and the `_versions` lines with "equals original" (`DIFFERENCES 0`); for B, the step lines `first_run_*_must_stop`, `adopt_*`, `run2_*_copies_nothing` and `hash_after_adopt`, and the `OBSERVED` lines of the wrong-name case.

## Names and safety

Everything lab-named. Service `AamLab_TRIAL_<TRIAL><suffix>` (and `...W` for the wrong-name instance, `...REAL`), watchdog task `<service>_wd`, dashboard ports 18990 to 18993, folders `aam_lab_trial_*`. Never touched: `C:\Program Files\AAM Backup`, `C:\ProgramData\AAM`, service `AamBackup`, NAS folder `v2trial`, bucket prefix `v2trial/`. The status file records a read-only fingerprint of the real install at start and end and the last step fails if they differ. The real-bucket prefix must match `aam_lab_trial_[a-z0-9_]+` and can never start with `v2trial` or be empty.

One deviation from the plain `aam_lab_trial_*` rule: a lab build only accepts a `home` and `cloud_root` that contain a path segment exactly `aam_lab` (or `aam_sim`). So the folders are `C:\aam_lab\aam_lab_trial_...`, `E:\aam_lab\aam_lab_trial_...`, `F:\aam_lab\aam_lab_trial_...`. The NAS folder is `aam_lab_trial_<T><suffix>` directly on the share (the NAS path has no such rule).

Secrets: the NAS password and the GCS key come from the old install's DPAPI file into script memory and go to the lab program by standard input (`aam set-secret`) or to the share session (`WNetAddConnection2`), never onto a command line, into a file or into the status file. The answers file (only a random throw-away dashboard password; mail goes to `127.0.0.1:1` and `.invalid` addresses, so a lab never mails anyone) sits in an Administrators-only folder and `aam install` zeroes and deletes it.

How each instance runs: `aam install` registers the lab service and task and starts the service. The script then stops the service and disables the lab task, so every run is a foreground `aam run backup --target <t>` with an exit code and a printed row (if the service were running, `aam run` would only queue). Both schedules are `manual`: nothing starts by itself.

## Cleanup (never deletes evidence)

`.\trial_cleanup.ps1 -Trial adopt` shows what it would do; add `-Go` to do it. It runs `aam --lab-file <lab.toml> uninstall` for each lab instance (keep-data: removes only the lab service and lab watchdog task) and refuses any service not named `AamLab_*`. It never uses `--purge` and never deletes home folders, sources, destinations, restored copies, `C:\Restored` logs, lab NAS folders or evidence. Disk space is freed later, by hand, by the owner, after the evidence has been read.

## What can go wrong (known unknowns)

- WMI-launched processes: a process started by `Win32_Process Create` runs elevated only if the starting shell is elevated and the box grants it (the lanes rely on this; the preflight checks and fails fast).
- `aam restore` side effect: it writes `C:\Restored\<time>.restore-log` and a private folder beside each destination; both are kept as evidence.
- `copied.txt` after a run that copied nothing: not known whether it exists. Trial B accepts absent or empty and records which.
- Real bucket step needs `gcloud`-free access only (the script uses the JSON API with the program's key). The key's role may not allow `storage.objects.list` of noncurrent versions; then the step records `FINDING: no noncurrent generation was listed` or fails on the API call, and a person must do the RUNBOOK section 8 step in the console.
- Wrong-name case P196(2): recorded, not asserted. If the program does not copy the year again, that is a finding to write into DECISIONS, not a script bug.
