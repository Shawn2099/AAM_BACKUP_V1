# Experiment: real rclone JSON log of `--track-renames` on GCS

Date: 2026-12-04. Trial box `innoviztawinserver2016`, rclone v1.76.0 (`C:\Program Files\AAM Backup\rclone.exe`). Follows `2026-12-03_track_renames_gcs.md`, which had no raw JSON.

## Setup

- Lab prefix `aam_lab_renamelog_202612040035/main` in the existing bucket, remote through `RCLONE_CONFIG_LAB_*` env vars, key passed by path (the v1 key file, read only by rclone; not printed, copied or changed). Nothing in `C:\AAMBackup` was written, the service was not touched, no restart.
- Flags as `BuildTransfer` for GCS: `sync SRC $RB/main --max-duration 3600s --cutoff-mode SOFT --transfers 4 --gcs-no-check-bucket --gcs-storage-class STANDARD --buffer-size 64M --track-renames --use-json-log --log-level INFO --stats 1m --stats-log-level NOTICE --retries 1 ... --skip-links --ignore-case --fast-list --checkers 8`.
- 34 random-content files (10 to 50 KB): 20 in `ren/`, 5 in `del/`, 3 in `mv/`, 3 pairs in `dup/` (`pNa.bin` and `pNb.bin` byte-identical).
- Seed run, then one change run: rename `ren/rNN.bin` to `nNN.bin` (20); delete `del/x1..x5` (5); move `mv/m1..3` to `mv2/` and append 2000+ bytes (3); rename `dup/pNb.bin` to `pNb_renamed.bin` (3 pairs). Then a no-change run and `rclone check --one-way`.
- Exit codes: seed 0, change 0, no-change 0, check 0 ("0 differences found", 29 matching files).

## What the log shows (change run, 85 lines)

| Case | Lines (msg / object) |
|---|---|
| Plain rename | `Copied (server-side copy) to: <NEW>` with `object` = OLD name, `size`, `objectType *googlecloudstorage.Object` (operations/copy.go); then `Deleted`, `object` = OLD (operations.go); then `Renamed from "<OLD>"`, `object` = NEW, `objectType *local.Object` (sync/sync.go:782) |
| True delete | `Deleted`, `object` = path, nothing else |
| Moved and edited | `Copied (new)` `object` = new path (full upload, `size` 13,774 to 40,455); old path logs only `Deleted`. No `Renamed from`, no server-side copy |
| Duplicate pair, one copy renamed | Same three lines as a plain rename, `object` = `dup/pNb.bin` -> `dup/pNb_renamed.bin`. The untouched twin `pNa.bin` is not touched. All three pairs correct |

Other lines: `Making map for --track-renames`, `Finished making map for --track-renames`, `Transfer session SOFT deadline`.

Counts: 23 `Copied (server-side copy)`, 3 `Copied (new)`, 31 `Deleted`, 23 `Renamed from`.

Final stats object: `deletes 31`, `renames 23`, `serverSideCopies 23`, `serverSideMoves 0`, `transfers 26`, `errors 0`. So rclone's `deletes` = true deletes (5) + moved-and-edited old paths (3) + the delete half of every rename (23). The human text says `Deleted: 31 (files)`, `Renamed: 23`.

## Parser result

`CountDeletions(KindGCS)` is right on the real lines, with no change to non-test code:

- `Files = 8` (5 `del/` and 3 `mv/`), `RenamesExcluded = 23`, `Consistent = true` (stats deletes 31 = 8 + 23).
- Duplicate-content case: all 3 renamed duplicates are tracked renames and are excluded. The twin files were not deleted. Not a miscount. (Only 3 pairs; rclone may still pick a different twin when several candidates match, which shows as a rename of the same content either way; no data is lost.)
- Test: `v2/internal/rclone/deletions_gcs_real_test.go`, fixture `v2/internal/rclone/testdata/real/gcs_track_renames.jsonl`. `go test ./internal/rclone/ -run Deletion -v` passes.
- The synthetic helper in `deletions_rename_test.go` matches the real shape (Copied `object` = old name).

## Cleanup

`rclone purge` of the lab prefix; a later listing showed no objects and the prefix absent from the bucket top level (other top-level folders untouched). `E:\aam_lab\rlog` (sources, logs, scripts) removed. No scheduled tasks created. `lsf` right after purge printed an error from my script (stderr as error), so the empty result was confirmed by a second listing.
