# Real rclone v1.76.0 logs (golden fixtures)

Copied unchanged from `docs/experiments/raw/local/logs/` (local experiments of 2026-12-03,
`docs/experiments/2026-12-03_local_rclone.md`). Nothing is trimmed. The paths inside are the lab folders of
that day (`...\rclone_lab\...`); they carry no customer data. The `*.truth.json` files start with a UTF-8 BOM,
as written by the experiment scripts.

| File | What it is |
|---|---|
| `e1_first_run_retries1.jsonl` | first run, 4 locked/denied files plus an unlistable folder, `--retries 1`, exit 1, errors 5 |
| `e1_retries1.jsonl`, `e1_retries3.jsonl` | the same fixture with `--retries 1` and `--retries 3` (3 attempts, repeated lines) |
| `e1_excludes.txt` | exclude list the experiment built (CRLF; Malayalam name with `[2]`) |
| `e1_rerun_exclude.jsonl` | the rerun with `--exclude-from`: exit 0, deletes 2 |
| `e1_next_night.jsonl` | next night after the locks were released: exit 0 |
| `e1_neg_a_dst_held_excl.jsonl` | destination file held (a1): same `failed to open source object` text plus `Not deleting source as copy failed` |
| `e1_neg_a_dst_held_shareR.jsonl` | destination file held with share Read (a2): `Couldn't delete` |
| `e1_neg_b_versions_denied.jsonl` | `_versions` unwritable: `Couldn't move: mkdir` per file |
| `e1_neg_c_source_missing.jsonl` | source root missing: exit 3, `error reading source root directory` |
| `e1_neg_d_main_denied.jsonl` | destination refuses file creation: `Failed to copy: The system cannot find the file specified.` |
| `e2_nas_small`, `e2_cloud_small`, `e2_nas_cut`, `e2_cloud_cut` (`.jsonl` and `.truth.json`) | deletion counting runs (5 and 10 deleted, renames, the cut-off night with 8 queued files) |
| `e2_dirs.jsonl` | folder deletions: deletes 4, deletedDirs 2 |
| `p159_odd_names.jsonl` | P159 (not from the local experiments; a local run of 2026-12-03, user folder replaced by `E:\aam_lab\p159`): files `trailing dot.`, `trailing space.txt ` and folders `dir dot.`, `dir space ` beside `plain.txt`, exit 1, errors 4, deletions withheld. The rerun with the exclude list (`/trailing dot.`, `/trailing space.txt[ ]`, `/dir dot./**`, `/dir space /**`) exits 0 and applies the deletion. |
| `l1_bad_names_nas.jsonl` | #61, #62 (2.1; not from the local experiments; a run of 2026-12-05 on the dev PC, NAS flag set, destination a Windows share reached by UNC; source shown as `E:\aam_lab\l1\src`, share as `\\nas\aam_nas\l1\dst`): a file `a<lone surrogate>b.txt` and a folder `d<lone surrogate>r` fail at the source (rclone logs each surrogate as three U+FFFD), the share refuses the final rename of `NUL` (`partial file rename failed`, object `NUL.<8 hex>.aampartial`); `plain.txt` and `CON.txt` copy. Exit 1, errors 3. The rerun with `/NUL`, `/a<3 U+FFFD>b.txt` and `/d<3 U+FFFD>r/**` exits 0. |

Not copied (size): `e2_nas_large.jsonl` (211 KB) and `e2_cloud_large.jsonl` (118 KB), the 300-deletion runs.
Exit codes are not stored in the files; the tests use the codes from the experiment report (1, 3, 0, 10).

`gcs_track_renames.jsonl` (2026-12-04, trial box, real GCS bucket, product sync flags with `--track-renames`): 20 plain renames, 5 true deletes, 3 moved-and-edited files, 3 identical-content duplicate pairs with one copy renamed; exit 0. Bucket and lab prefix are replaced by `<bucket>` and `<lab-prefix>`. See `docs/experiments/2026-12-04_gcs_rename_log_real.md`.
