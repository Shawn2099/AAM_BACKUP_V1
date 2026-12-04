# Scale test (P210): how to find, read, stop and resume it

The scale test measures the product at the client's file count (about 434,000 files) on the trial box
(`innoviztawinserver2016`, Server 2016), with the NAS and the cloud both as local stand-ins on the box. Results and
the write-up: `2026-12-05_scale_test.md`. Tools: `tools/scale/`. Branch `scale-test`.

This file lets a session pick the test up cold. Read "State" first.

## State

| When (box time) | What |
|---|---|
| 2026-12-04 10:37 | Smoke run `SCALESMK` (400 files) launched to prove the launcher and every verb. |

Update this table at each launch, stop and finish.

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

`setup`, `generate`, `nas_first`, `cloud_first`, `nas_nochange`, `cloud_nochange`, `churn`, `nas_churn`,
`cloud_churn`, `listing`, `audit_nas`, `audit_cloud`, `collect`. A finished step leaves
`launcher\steps\<step>.done`; a new launch skips those. Each step has a latest start time (in the launcher);
a step that cannot start in time is `DEFERRED` and the launcher stops. At 21:50 a still running `aam run` is
killed by its process id (last resort, recorded, that step is not marked done). Nothing heavy runs after 22:00:
the real backup starts at 23:00 and L20 holds from 22:30.

## Stop, resume

- **Stop cleanly:** create `E:\aam_scale\stop.request` with a reason. The launcher stops before the next step
  (the generator also stops within about 2,000 files). A running `aam run` is not interrupted.
- **Resume:** remove `stop.request`, then start the launcher detached (never Start-Process inside ssh):

```powershell
$cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_SCALE\scale_launcher.ps1'
Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit_SCALE' }
```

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
