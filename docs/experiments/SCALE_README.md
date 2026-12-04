# Scale test (P210): how to find, read, stop and resume it

The scale test measures the product at the client's file count (about 434,000 files) on the trial box
(`innoviztawinserver2016`, Server 2016), with the NAS and the cloud both as local stand-ins on the box. Results and
the write-up: `2026-12-05_scale_test.md`. Tools: `tools/scale/`. Branch `scale-test`.

This file lets a session pick the test up cold. Read "State" first.

## State

| When (box time) | What |
|---|---|
| 2026-12-04 10:37 to 10:53 | Smoke run `SCALESMK` (400 files) proved the launcher and every verb. Found: a bare local user name for the NAS login fails with Win32 1312 over the loopback SMB, `HOST\user` works (setup now writes `nas_username` as `<computer>\<user>`); a failed NAS run leaves a QUEUED retry row that blocks later foreground runs. |
| 2026-12-04 10:53 | Main run `SCALE` launched as SYSTEM (`scale_start.ps1`). Setup and config check OK (NAS and cloud both local). 434,000 files, 25.1 GB generated in 13.4 min. `nas_first` started 11:07. |
| 2026-12-04 12:55 | The first night's quick check hashes every file at about 37 files/s (one spindle, disk 100% busy, CPU 2%), so it ends about 16:00. Steps reordered (no-change and churn nights first, each audit straight after its backup, a disk calibration step), failed backups now stop the launcher. `stop.request` stops the old launcher after `nas_first`; `scale_chain.ps1` (pid 11208) then starts the new one as SYSTEM, and registered `AamLab_SCALE_launcher_am` to resume at 2026-12-05 08:00. |
| 2026-12-04 15:45 | `nas_first` still in its quick check (about 85% read; ends about 16:10). The agent stopped watching here to save tokens; the box carries on by itself (see "What runs next"). |
| 2026-12-04 19:50 | Cloud steps started early by owner (P250): runs through the night at BelowNormal; the 21:50 hard stop, the per-step latest starts and the sampler's 22:05 stop are lifted for this run only (`scale_launcher.ps1 -NoLimits -Priority BelowNormal`, chained by `scale_p250_chain.ps1` after `audit_nas` ends; old files kept as `*.bak_p250` on the box). `AamLab_SCALE_launcher_am` (08:00) disabled. Order: `cloud_first`, `cloud_nochange`, `churn2`, `cloud_churn`, `audit_cloud`, `listing`, `collect`. Stop: write `E:am_scale\stop.request`. |

Update this table at each launch, stop and finish.

## What runs next (no one needs to watch)

1. Today: when `nas_first` ends (about 16:10), the old launcher (pid 2836) sees `stop.request` and stops. The chain
   waiter (`scale_chain.ps1`, pid 11208, started 12:53) then moves `stop.request` aside (`stop.request.handled_*`) and
   starts the new launcher as SYSTEM (task `AamLab_SCALE_launcher`). It runs `nas_nochange`, `churn` (seed 211),
   `nas_churn` and `calib`, then `audit_nas` only if it can start by 17:15 (a full hash pass takes about 3.3 h here).
   Each step has a latest start. A step that cannot start in time is `DEFERRED`, and the launcher stops.
2. Hard stop at 21:50: an `aam run` still running then is killed by its process id (recorded; the step is not marked
   done). No step starts after its latest start (the last one is 21:40, for `collect`), so the box is quiet for the
   real 23:00 night and for the L20 hold from 22:30.
3. Tomorrow, 2026-12-05 at 08:00, the one-shot task `AamLab_SCALE_launcher_am` (SYSTEM) starts the launcher again. It
   resumes after the last `steps\*.done`: `audit_nas` if it is not done, then `cloud_first`, `cloud_nochange`,
   `churn2` (seed 212), `cloud_churn`, `audit_cloud` (latest start 17:15, so it may be deferred to another day),
   `listing` and `collect`. Nothing is scheduled after that day; a later resume is by hand (`scale_start.ps1`).
4. To stop cleanly at any time, write `E:\aam_scale\stop.request` (any text). It is read between steps; an `aam run`
   that is already running is not interrupted. To also cancel tomorrow's start, run
   `Disable-ScheduledTask AamLab_SCALE_launcher_am`.
5. Where to check:
   - progress: `Get-Content E:\aam_scale\launcher\status.txt -Tail 20`;
   - per-step output: `E:\aam_scale\launcher\<step>.out` and `<step>.out.err`;
   - product records: `E:\aam_scale\aam_lab\home\{trace,run_logs}`;
   - resource samples: `E:\aam_scale\evidence\samples_SCALE.csv`;
   - after `collect`: `E:\aam_scale\evidence\collect\timings.md`, with S-step durations, every rclone call and
     resource use for each step.

## Measured so far (main instance: 434,000 files, 25.1 GB, one year folder)

| Step | Time | Notes |
|---|---|---|
| Generate the tree (`scalegen.py gen`) | 13.4 min | About 540 files/s on the HDD |
| NAS first copy: S4 snapshot | 25.8 s | Made right after 25 GB were written (VSS flush) |
| NAS first copy: S6 guards | 46.5 s | Source walk of 434,000 files from the snapshot: about 40 s, cold. Destination `size`: 0.1 s (folder missing, exit 3). Test writes: 3.4 s |
| NAS first copy: partial-file scan (P202) | 5.1 s | Folder missing: exit 3 plus one 5 s retry sleep. The real figure needs a populated folder; it comes from `nas_nochange` |
| NAS first copy: S7a sync | 89.7 min (5,381 s) | 434,000 files, 25.1 GB over loopback SMB on the same HDD: about 81 files/s, 4.7 MB/s. rclone ran about 210,000 checks before the first transfer (`--track-renames` waits for the checks) |
| NAS first copy: S7d quick check | about 3 h (12:38 to about 16:10) | Every copied file hashed on both sides at about 35 to 40 files/s. Disk 100% busy, machine CPU 2 to 30%, rclone working set 110 MB. On this box the weekly full check does the same work |
| Memory | aam.exe about 45 MB working set (115 MB private); rclone about 110 to 170 MB working set during sync and check | From `samples_SCALE.csv` |

One HDD serves the snapshot source and both stand-ins, so the copy and hash rates here are limited by disk seeks.
They are a lower bound for the client, whose source and NAS are on separate machines. The `calib` step compares the
hash rate of one reader alone with two readers on the same disk, to separate disk effects from product effects. The
L20 lane, and from this afternoon L20b, used the same box and disk.

## Where everything is (box)

| What | Where |
|---|---|
| Kit | `C:\aam_labkit_SCALE`: `aam.exe` (LAB build, `-tags testseams`, version `lab-c1dc96f`, product code of `origin/aam-rclone-go` c1dc96f, unchanged), `rclone.exe` 1.76.0, `aamsim-nasoff.exe` (shutdown stand-in, never used: shutdown is off), `scalegen.py`, `scale_launcher.ps1`, `scale_sampler.ps1`, `scale_collect.py`. Each instance runs from its own copy `bin_<Name>` |
| Main instance `SCALE` | source `E:\aam_scale\source\FY26-27`; lab home (database, trace, run_logs) `E:\aam_scale\aam_lab\home`; lab file `E:\aam_scale\aam_lab\lab.toml`; launcher folder `E:\aam_scale\launcher`; evidence `E:\aam_scale\evidence`; secrets folder `E:\aam_scale\secrets` (admins only: fake bucket key only, passwords never kept) |
| NAS stand-in | share `AamLab_SCALE_nas` on `F:\aam_scale\aam_lab\nas`, reached as `\\192.0.2.90\AamLab_SCALE_nas\main` (192.0.2.90 is added to the loopback interface, active store only, so it is gone after a reboot; the launcher adds it again). Local user `AamLabSCALEnas` |
| Cloud stand-in | `F:\aam_scale\aam_lab\cloud` (lab key `cloud_root`: rclone's local backend behind the GCS target code) |
| Smoke instance `SCALESMK` | same layout under `E:\aam_scale\smoke` and `F:\aam_scale\smoke`, address 192.0.2.91, share `AamLab_SCALESMK_nas`, user `AamLabSCALESMKnas` |
| Windows objects | service `AamLab_<Name>` and task `AamLabWatchdog_<Name>` (both DISABLED right after install; every run is a foreground `aam run`), firewall rule `AAM Lab Dashboard AamLab_<Name>`, event source `AamLab_<Name>`, share and local user above |

Destinations are on F: (not E:) on purpose: the source volume E: is snapshotted during every run, and writing
24 GB of copies to the snapshotted volume would grow the snapshot and distort the timing. F: is another partition
of the same single HDD.

Nothing goes to the development PC's share or to the real bucket: the lab file has `cloud_root` set and the NAS
path is the loopback stand-in. The launcher's `setup` step writes a `CONFIG CHECK` line for each into the
status file and refuses to go on if either is not local.

## How to read it

- `E:\aam_scale\launcher\status.txt`: one line per step start and end (exit code, real minutes), the config
  check, deferrals, stops, `DONE`.
- `steps.jsonl`: the same steps, machine-readable (start, end, minutes, exit).
- `<step>.out` / `<step>.out.err`: output of each `aam run` (the row lines) and of the generator.
- `E:\aam_scale\evidence\samples_SCALE.csv`: every 15 s, CPU seconds, memory and I/O of the lab `aam.exe` and
  `rclone.exe` (matched by path) and of the generator, plus machine CPU % and disk busy %.
- `E:\aam_scale\evidence\collect\timings.md`: per step, the product's own S-step durations (flow trace) and
  every rclone call with its duration (`commands.jsonl`), and the run rows. Made by the `collect` step;
  run again by hand with `python -I C:\aam_labkit_SCALE\scale_collect.py E:\aam_scale\aam_lab\home E:\aam_scale\launcher E:\aam_scale\evidence\collect`.
- Evidence copies of `trace`, `run_logs`, `logs`, the database and the launcher files: `E:\aam_scale\evidence`.

## Steps

`setup`, `generate`, `nas_first`, `nas_nochange`, `churn` (seed 211), `nas_churn`, `calib` (disk hash calibration),
`audit_nas`, `cloud_first`, `cloud_nochange`, `churn2` (seed 212), `cloud_churn`, `audit_cloud`, `listing`, `collect`.
A backup step that does not finish good stops the launcher (no `.done`), so a fault does not burn the later steps. A finished step leaves
`launcher\steps\<step>.done`; a new launch skips those. Each step has a latest start time (in the launcher);
a step that cannot start in time is `DEFERRED` and the launcher stops. At 21:50 a still running `aam run` is
killed by its process id (last resort, recorded, that step is not marked done). Nothing heavy runs after 22:00:
the real backup starts at 23:00 and L20 holds from 22:30.

## Stop, resume

- **Stop cleanly:** create `E:\aam_scale\stop.request` with a reason. The launcher stops before the next step
  (the generator also stops within about 2,000 files). A running `aam run` is not interrupted.
- **Resume:** remove `stop.request`, then start the launcher as SYSTEM through its one-shot task (detached, survives
  ssh; SYSTEM is the production service's identity, and the ssh key logon has no stored credentials for SMB):

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_SCALE\scale_start.ps1 -Name SCALE
```

  To start it after a running launcher stops, and to schedule a morning resume, start `scale_chain.ps1` detached:
  `Invoke-CimMethod Win32_Process Create` with `powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_SCALE\scale_chain.ps1 -WaitPid <launcher pid> -MorningAt "yyyy-MM-dd 08:00"`.
  Scheduled tasks used: `AamLab_SCALE_launcher`, `AamLab_SCALE_launcher_am` (one-shot each), `AamLab_SCALESMK_launcher`.

  Only one launcher runs at a time (`launcher.pid`). Check: `Get-CimInstance Win32_Process -Filter "Name='powershell.exe'" | ? CommandLine -like '*scale_launcher*'`.
- **Repeat from scratch** (another day): use a new `-Root`/`-DestRoot`/`-Name`, or move the old launcher folder's
  `steps\*.done` aside. Never delete evidence.
- After the test: the lab service and task stay disabled. Removing them (`aam --lab-file <lab file> uninstall`),
  the share, the user and the loopback address is a separate, recorded step. Generated DATA (source, NAS and
  cloud folders) may be deleted only if a drive needs the space; evidence is never deleted.

## Never

Touch the real install (`AamBackup`, `C:\Program Files\AAM Backup`, `C:\ProgramData\AAM`, `C:\AAMBackup*`,
`*_pre_v1_20261204`, `E:\v2trial_source`, `C:\v2trial`, `C:\aam_trial_evidence`) or the L20 lane
(`C:\aam_sim\L20`, `C:\aam_labkit_L20`, `E:\aam_sim\L20`, `F:\aam_sim\L20`, `AamLab_L20*`, aamsim and its
launcher); restart the box; change its clock; run heavy work after 22:00.

## Findings for triage (from the smoke run `SCALESMK`, 2026-12-04)

### F1. WNet 1312 with a bare local user name for the NAS login

- Set-up: lab NAS stand-in share `AamLab_SCALESMK_nas` on this box at `\\192.0.2.91` (loopback), local user
  `AamLabSCALESMKnas`, `nas_username = 'AamLabSCALESMKnas'` (no host part) in `config.toml`.
- Smoke DB (`E:\aam_scale\smoke\aam_lab\home\aam.db`, copy in `E:\aam_scale\smoke\evidence\dbcopy_agent`): runs 3 and 5
  (backup nas, 10:41 and 10:42) connected and ended SUCCESS. From 10:42:29 every NAS connect failed: run 7 (weekly_audit
  nas, AUDIT_INCOMPLETE, AAM-AUD-02), run 9 (backup nas, FAILED, AAM-NAS-07), run 12 (weekly_audit nas,
  AUDIT_INCOMPLETE). The product log line each time (launcher `*.out.err`):
  `{"level":"ERROR","msg":"nas_connect","result":"fault","win32":1312,"code":"AAM-NAS-07"}`, retried 3 times 30 s apart
  (`prepare_retry`), then the run ends. It happened both with the launcher under the ssh administrator logon and as SYSTEM.
- Manual test (10:49, as the ssh administrator, password reset to a fresh value first):
  `net use \\192.0.2.91\AamLab_SCALESMK_nas /user:AamLabSCALESMKnas <pw>` -> `System error 1312 has occurred. A specified
  logon session does not exist.`; `/user:.\AamLabSCALESMKnas` -> `System error 87` (parameter incorrect);
  `/user:INNOVIZTA-SERVE\AamLabSCALESMKnas` -> `The command completed successfully.`
- After `nas.username` was changed to `INNOVIZTA-SERVE\AamLabSCALESMKnas` the NAS connects again (smoke run 14 connected;
  it ended AUDIT_FAILED only because the churn had not been backed up to the NAS). The main instance is set up with
  `<computer>\<user>` from the start.
- Reading: a bare account name makes Windows resolve the account against the client's own logon context; over loopback
  (and plausibly against a real NAS with a local account) that can give 1312. The documented example `nas-server\aambackup`
  (`docs/answers.sample.json`) already has the host part. Unproven: whether this is the cause of the 1312 seen earlier on
  the real NAS (CONTEXT, "To be checked"). Suggested: install/doctor could warn when `nas_username` has no `HOST\` or
  `DOMAIN\` part (owner decision; P217 freeze).

### F2. A failed NAS run leaves a QUEUED retry row that blocks the next foreground `aam run`

- Smoke run 9 (backup nas, manual, 10:45:39, FAILED AAM-NAS-07 after 3 connect retries) wrote run 10:
  `{'id': 10, 'job': 'backup', 'target': 'nas', 'fy': 'FY26-27', 'trigger': 'retry', 'reason': 'transport',
  'scheduled_for': '2026-12-04T10:45:39+05:30', 'status': 'QUEUED'}`.
- The service was stopped and disabled (as in this test), so nothing picked it up. The next foreground run,
  `aam --lab-file E:\aam_scale\smoke\aam_lab\lab.toml run backup --target nas` at 10:49:57, exited 1 at once with
  `Run failed: runner: an occurrence of this (job, target) is QUEUED or RUNNING` (`E:\aam_scale\smoke\launcher\nas_churn.out.err`).
- Reading: with the service running the retry would run within a minute, so in production this mostly matters when a
  person runs `aam run` by hand while the service is stopped (support by remote desktop, P218-style manual runs). The
  message does not say that the queued row is a retry or how to clear it. Not triaged: whether `run` in foreground
  should take over a queued retry of the same (job, target). The row is still in the smoke DB for inspection.
