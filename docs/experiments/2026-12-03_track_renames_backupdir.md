# Experiment: rclone sync --backup-dir with and without --track-renames

Date: 2026-12-03. Box: innoviztawinserver2016 (Windows Server 2016). Local-to-local, so the destination stands in for the NAS path.

## Tool
- rclone: `C:\AAMGo\v2\third_party\rclone\v1.76.0\rclone.exe`
- `rclone version` reports `rclone v1.76.0` (windows/amd64 build on Server 2016 1607).
- Other copies of rclone exist on the box (`C:\Program Files\AAM Backup\rclone.exe`, `C:\AAMBackup\deploy\bin\rclone.exe`); I did not use them.

## Setup
- Source: 2,000 random files, 1-50 KB, in 20 folders `d00`..`d19` (100 each).
- Initial sync to `dst\main`, then `dst` was copied to `dstA` and `dstB`.
- Changes in source: moved `d00`..`d09` (1,000 files) into new top-level `FY2026-27\`; renamed folders `d10` to `r10` and `d11` to `r11` (200 files). Total 1,200 files at a new path, content unchanged.

## Commands
```
rclone sync SRC DST\main --backup-dir DST\_versions\RUN -v --stats 1h --log-file LOG            # run A
rclone sync SRC DST\main --backup-dir DST\_versions\RUN -v --stats 1h --log-file LOG --track-renames   # run B
rclone check SRC DST\main
```
`--track-renames-strategy` was left at the default (hash). No config file was used (rclone defaults).

## Results
| Run | Exit | Bytes transferred | Files copied | Renamed (server-side) | Deleted | Files in `_versions` | Bytes in `_versions` | Time | `check` vs source |
|---|---|---|---|---|---|---|---|---|---|
| A: plain | 0 | 30.06 MiB | 1,200 | 0 | 0 (1,200 old paths moved to backup-dir) | 1,200 | 31,517,284 | 1.18 s | 0 differences, 2000 match |
| B: track-renames | 0 | 0 B | 0 | 1,200 | 0 | 0 | 0 | 1.11 s | 0 differences, 2000 match |

No-change runs (3 repeats each, same data, after the change run):

| Run | Time |
|---|---|
| Plain, no change | 0.09 s (x2) |
| track-renames, no change | 0.09 s (x3) |

## Log notes
- Local backend supports track-renames natively. Log: `Making map for --track-renames` then `Finished making map for --track-renames`. No fallback warning.
- Renames are logged per file as `Renamed from "d08/f094.bin"`; stats show `Server Side Moves: 1200`.
- In run A, "Renamed: 1200" in the stats is the move of old files into backup-dir, not a rename tracking.
- The 12 now-empty source-side directories were removed in both runs.

## What is proven
- On a local destination, plain `--backup-dir` re-copies every moved file (full bytes) and keeps a full old copy of each in `_versions`. A move of 1,000 files costs the data twice (copy plus a versions copy).
- With `--track-renames` (hash), the same change cost 0 bytes, 1,200 server-side moves, and left nothing in `_versions`. Final tree matched the source in both runs.
- The old path is not preserved in `_versions` under track-renames. The file only exists at its new path.
- The per-night cost of track-renames is not measurable at this size (0.09 s both).

## What is not proven
- Behaviour on a real SMB share (the NAS). Server-side Move on SMB should work, but it was not tested.
- Cost at production scale (hundreds of thousands of files, large files, hash cost on a remote that has no stored hashes). The 2,000-file no-change test only shows the map-building overhead is small here.
- Cloud (GCS): rename becomes a server-side copy plus delete there; not tested.
- Behaviour when moved files have identical content (duplicates), or when a file is moved and edited at the same time (that case would fall back to copy and backup).
- Timings are on a fast local disk and are not a prediction for the NAS.

## Cleanup
`E:\aam_lab` (including `renames`) and the helper script `E:\aam_lab_lab.ps1` were removed. `Test-Path` returned False for both. The AamBackup service was not touched.
