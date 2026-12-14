# LW1 (lane W1): whole-folder mode on the real NAS, 4 lab days

Written 2026-12-04 for the Saturday run with the pilot kit (docs/PILOT_PLAN.md T3, P248, P249). Not launched yet.
The client starts in FY mode; this lane proves the other supported mode (`source.mode = "whole_drive"`).

## What it plays

Scenario `v2/internal/sim/scenarios/LW1_whole_folder_remote.toml`. The lane name is `L53W1_whole_folder_remote`
(the harness wants `L` and two digits; lab index 53, unused by L00c to L00e, L20, L20b). Four lab days from Friday
2026-12-11, program mode `whole`, NAS 21:30 then cloud 23:30, check days Saturday and Sunday (NAS on Saturday, cloud
on Sunday, P208), real NAS share folder `aam_sim_LW1`, local bucket stand-in, 90 files of 0.5 to 2 MB plus 3 root
files, 2 staff.

| Lab day | What happens | Expected (row judged the next morning) |
|---|---|---|
| 1 Fri | 11:00 three files saved at the root of the source (outside any year folder) | Night 1: first copy to both, ONE run row per destination with FY empty, root files copied, no mail |
| 2 Sat | 16:40 mistake deletes whole client folders (at least 34 files, over the limit of 20); 21:00 power cut at the NAS transfer start | Night 2 (NAS full-check night): NAS ABANDONED then rerun good, partials cleaned (P202), deletions kept in `_versions`, one AAM-DEL-01 per destination, check caught up on the rerun (P224) |
| 3 Sun | no staff | Night 3: both unchanged and good; cloud full check |
| 4 Mon | normal day | Night 4 (judged after the last day): weekly report at 08:00 |

What is different from the year lanes (this is what the lane is for):
- one pass per destination, FY "" on every run row, `pass_order` 0;
- the NAS `_versions` folder is the PARENT of `nas.path`: the harness sets `nas.path` to `aam_sim_LW1\main`, so
  `aam_sim_LW1\_versions` is written beside it and nothing else on the share is touched;
- files outside year folders are backed up (the judge runs in mode `whole`, no closed years).

The harness needed no change for whole mode: scenario validation, the data seed, `mass_delete`,
`labinstall` (`whole_drive`), `labfile.VersionsFor` and the judge already handle it.

## Run it on the box

Same as L00e (`docs/experiments/2026-12-04_l00c_trialbox.md`): kit folder with `aamsim.exe`, the pilot `aam.exe`
(lab build), rclone v1.76.0 and the scenario, then detached and elevated on the box:

```powershell
$cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_LW1\box_lane_days.ps1 -Kit C:\aam_labkit_LW1 -Scenario LW1_whole_folder_remote.toml -FromDay 1 -ToDay 4 -NoStopOnDiff -NasSecretDpapi C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi'
Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit_LW1' }
```

Before it: `validate` on the box (`aamsim validate LW1_whole_folder_remote.toml`), then `nasprobe -qualify -subdir aam_sim_LW1`
as SYSTEM (connect, mkdir, write, delete, cancel all 0). Check the dev PC `C:` has more than 6 GiB free (the share is
its disk). Never run it beside another lane that uses lab index 53.

Where things are (read `LW` for `L53W1` in the lane paths): lane folder `C:\aam_sim\L53W1` (status file in
`launcher\`, day rows `results\day-NN.json`, `results\daytable.md`, `home\logs\`), source `E:\aam_sim\L53W1\source`,
bucket stand-in `F:\aam_sim\L53W1`, NAS `\\DESKTOP-N7II2M6\aam_nas\aam_sim_LW1` (`main\`, `_versions\`). Pause, stop
and "never" rules: `docs/experiments/L20_README.md`.

## How to judge it (acceptance)

All four days `DAY OK`, or each difference explained as a harness expectation; judge `match` on both destinations in
mode `whole`; on the box read:
- `runs` rows: exactly one backup row per destination per night, FY empty, `pass_order` 0;
- night 2: NAS row ABANDONED (reason from the sweep), rerun SUCCESS, two AAM-DEL-01 mails (one per destination), no
  other mail;
- `\\...\aam_sim_LW1\_versions` holds the deleted files (not `aam_sim_LW1\main\_versions`);
- Saturday NAS full-check record exists after the rerun, Sunday cloud check record exists.

A whole-mode fault does NOT block the pilot (the client starts in FY mode). It is recorded as a finding, and
whole-folder mode is not offered at the client until it is fixed (PILOT_PLAN T3 scope). Expectation uncertainty to
check first on a DIFF: the mail list of day 3 assumes the cut leaves no mail except the two deletion notices
(as L20b day 7 and L00e), and the Monday weekly report is added by the calendar for the row of lab day 4.

## Tests that go with it (no box needed)

- `core/runner`: `TestPipeNotify_WholeModeLargeDeletionRaisesDEL01` (whole mode, deletions over the limit: AAM-DEL-01
  with FY "", one mail).
- `app`: `TestP219_WholeModeRestartAfterCutRun` (whole-mode run cut by a restart: swept ABANDONED "reboot", one retry
  with FY "", then run to SUCCESS by the composed runner).
