# Experiment: `--track-renames` with `--backup-dir` against the real GCS bucket

Date: 2026-12-03. Trial box `innoviztawinserver2016`, rclone v1.76.0. Decisions: P146, P150, P163, P174.

## Question

Does `rclone sync --backup-dir --track-renames` (default hash strategy) to GCS rename by server-side copy, without re-upload? Does `_versions` stay free of renamed files? Is a rename a move or a copy plus delete? What does a no-change night cost?

## Setup

- Lab prefix `aam_lab_renames_202612032256/` in the existing bucket (asia-south1, bucket policy only). Key from the existing Python install, passed by path through env-var remote `LAB`. The key was not printed or copied.
- 300 random files, 10 to 100 KB, 10 folders `d01`..`d10`. Total 15.6 MB.
- Change set: move `d01`..`d04` and `d05` (150 files) into `FY2026-27\`. Rename folder `d10` to `d10_renamed` (30 files). Move `d06\f01.bin` into `FY2026-27\d06\` and append 2000 bytes to it (moved and edited).

## Commands

`<key>` is the service-account file path. `$RB` is `LAB:<bucket>/<prefix>`.

```
set RCLONE_CONFIG_LAB_TYPE=google cloud storage
set RCLONE_CONFIG_LAB_SERVICE_ACCOUNT_FILE=<key>
set RCLONE_CONFIG_LAB_BUCKET_POLICY_ONLY=true
rclone sync SRC $RB/main --backup-dir $RB/_versions/r1 --log-file L -v --stats 0
rclone check SRC $RB/main --one-way
rclone sync SRC $RB/main --track-renames --backup-dir $RB/_versions/r2 --log-file L -v --stats 0
rclone check SRC $RB/main --one-way
rclone check SRC $RB/main
rclone lsf $RB/_versions -R
# no-change runs r3..r6, alternating:
rclone sync SRC $RB/main --track-renames --backup-dir $RB/_versions/rN -v   (r3, r5)
rclone sync SRC $RB/main              --backup-dir $RB/_versions/rN -v   (r4, r6)
rclone purge $RB ; rclone lsf $RB -R
```

## Results

| Run | Exit | Seconds | What the log shows |
|---|---|---|---|
| r1 initial, 300 files | 0 | 9.7 | 300 new uploads, 15.6 MB |
| check after r1 | 0 | 0.8 | no differences |
| r2 with `--track-renames` | 0 | 7.6 | 180 renames, 1 new upload (14,352 bytes), 1 backup-dir move |
| check after r2 (one-way and two-way) | 0 | 0.9, 1.0 | no differences |
| r3 no change, track-renames | 0 | 1.2 | "nothing to transfer", plus "Making map for --track-renames" lines |
| r4 no change, plain | 0 | 1.3 | "nothing to transfer" |
| r5 no change, track-renames | 0 | 1.4 | same as r3 |
| r6 no change, plain | 0 | 1.5 | same as r4 |

r2 detail:

- 180 renames (150 file moves plus 30 folder rename). Each logs `Copied (server-side copy) to: <new>`, then `Deleted`, then `<new>: Renamed from "<old>"`.
- No upload for any renamed file. Only the new bytes of the moved-and-edited file were sent (14,352 bytes).
- Main holds 300 files after r2. Prefix holds 301 objects in total (300 plus the one backup).
- `_versions` after r2: only `r2/d06/f01.bin`. No renamed file is in it. `r1`, `r3`..`r6` are empty.
- Backup-dir move of a changed file is a server-side copy into `_versions`, then delete from main (`Copied (server-side copy)`, `Deleted`, `Moved into backup dir`).
- Rename is copy plus delete on GCS (no native move). It is a server-side copy, so no data leaves the box.

Moved and edited file (`d06/f01.bin`): hash differs, so it is not a rename. The new path is uploaded as a new file. The old path is moved into `_versions/r2/d06/f01.bin`. So the old version is kept, which is the wanted outcome.

No-change cost: time difference 0.1 to 0.2 s on 300 files, within noise. The extra work is one listing pass to build the hash map, which is a listing of main that sync does anyway. API listing counts were not measured.

## Proven and not proven

Proven on this run:

- Renames and moves use server-side copy plus delete. No re-upload.
- Renamed files do not enter `_versions`.
- A moved-and-edited file is uploaded new, and the old copy goes to `_versions`.
- `rclone check` is clean after the run. Exit code 0 everywhere.
- A no-change run with `--track-renames` costs about the same as without, at 300 files.

Not proven:

- Scale: 300 files only. The map step grows with object count, so test time at 100,000+ objects (see P174 for the 1,200-rename local test).
- Number of API calls and cost. Not measured.
- Behaviour when two files have identical content (the hash map may match the wrong one). Not tested.
- Behaviour on a run cut off in the middle of renames.
- Billing of the copy and delete for Archive or Coldline classes (P177). Bucket here is STANDARD.

## Cleanup

`rclone purge` on the prefix, then `rclone lsf -R` returned 0 objects. `E:\aam_lab\renames_gcs` and the script were removed. The key was only referenced by path. The AamBackup service was not touched.
