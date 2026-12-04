# Scale test at the client's file count (P210), 2026-12-04/05

DRAFT, filled in as the steps finish. How to run, read, stop and resume it: `SCALE_README.md`.

## Set-up

| Item | Value |
|---|---|
| Machine | trial box, Server 2016, i7-7700 (4 cores, 8 threads), 32 GB RAM, one 2 TB HDD (C:, E:, F: are partitions of it), 100 Mbps NIC (not used: everything is local) |
| Product | LAB build of `origin/aam-rclone-go` c1dc96f (`-tags testseams`; product code unchanged, P217), rclone 1.76.0 |
| How it ran | `aam --lab-file ... run backup|weekly_audit --target nas|cloud` in the foreground, the same runner as the service (`app.New`, guards on, VSS snapshot, flow trace, run logs), started by `tools/scale/scale_launcher.ps1` as SYSTEM (the production service's identity) from a one-shot scheduled task. The lab service and its watchdog task were installed by `aam install` and then disabled, so nothing ran on a schedule |
| CPU | `aam.exe` pinned to logical CPUs 0 and 2 (two physical cores), and its rclone children inherit it: the client has 2 cores |
| Source | `E:\aam_scale\source\FY26-27`: all 434,000 files in the one open year (Dec: one pass per destination, the worst case for one night). Small-file mix, see section 1 |
| NAS stand-in | SMB share on `F:` reached as `\\192.0.2.90\AamLab_SCALE_nas\main` (address on the loopback interface, `nas_local_ok`), login as the share's local user |
| Cloud stand-in | `F:\aam_scale\aam_lab\cloud` (lab `cloud_root`: the GCS target's code with rclone's local backend) |
| Mail | none listening (SMTP port of the lab file closed); no mail goes out. A run that needs to send mail spends about 2.5 min on 3 failed attempts (seen in the smoke run), so only failed runs carry that cost |
| Other load | the L20 lane ran on the same box and disk all day (time-lapse lab nights); the real 14-night install idle in the daytime |

## Status

Unfinished: the measurements are still running on the box. Numbers so far and how to pick the test up are in `SCALE_README.md`. The full write-up (one table of step, time and notes per night type, the bottlenecks, the two speed-ups, and whether a night fits the window) is written once `collect` has run.

