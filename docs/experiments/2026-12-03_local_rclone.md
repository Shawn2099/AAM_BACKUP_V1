# Local rclone experiments: skip rerun, deletion counting, modify-window (2026-12-03)

Real rclone v1.76.0 (`v2/third_party/rclone/v1.76.0/rclone.exe`) on a Windows 11 Home laptop (build 26300), PowerShell 5.1, local NTFS folders only. The "NAS" is a plain local folder; the "bucket" is a second local folder. No SMB, no GCS, no VSS, no admin rights. No program code was changed.

Flags are the product's `BuildTransfer` (SYNC) argv from `v2/internal/rclone/argv.go`, minus `--max-delete`, with `--retries` set per test (default 1 here). Scripts build them in `scripts/local/lib.ps1` (`Build-Args`). The NAS set has `--backup-dir <dest_root>\_versions\<stamp>`, `--track-renames`, `--delete-after`, `--create-empty-src-dirs`, `--ignore-case-sync`, `--checkers 4`, `--modify-window 2s`. The cloud set has `--gcs-no-check-bucket --gcs-storage-class STANDARD --buffer-size 64M --fast-list --checkers 8` and no backup dir.

## Summary

| # | Finding | Basis |
|---|---|---|
| 1 | The first run with locked/denied source files exits 1, applies no deletions, and logs one `Failed to copy: ...` (file) or `failed to open directory ...` (folder) error line per source problem. Fields are `level`, `msg`, `object`, `objectType`, `source`, `time`. `object` is the path relative to the sync root with `/`. | observed |
| 2 | **A source-read error cannot be told from a destination error by the message alone.** A destination file held open gives the identical line `Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.` (same `objectType` and `source`). A destination that refuses file creation gives `Failed to copy: The system cannot find the file specified.` with no marker at all. Only some lines carry a path, and it is not always the source path. | observed |
| 3 | Companion lines for the same `object` mark destination trouble: `Not deleting source as copy failed`, `Couldn't move: mkdir ...`, `Couldn't delete: remove <dest path>`. Reading the error's `object` at the source (open with full sharing, read 1 byte) separated every case: 4 of 4 real source errors unreadable, 5 of 5 destination-case objects readable. | observed (small sample) |
| 4 | Rerun with `--exclude-from` built from the first log (escaped, UTF-8 without BOM, Malayalam name included): exit 0 in 0.3 s, the 2 pending deletions applied, nothing in the exclude list touched. Locked changed files stay absent from main (old copy in `_versions\s1`); the unlistable folder's old content, including a file deleted at the source inside it, stays in main. Next night, released: exit 0, main equals source. | observed |
| 5 | **`--retries 1` still waits `--retries-sleep` (30 s) after the failed attempt before exiting.** Retries 1: 30.2 s; retries 3: 90.4 s; with `--retries-sleep 1s` and retries 1: 1.2 s. Retries 3 repeats the same error lines three times (21 error lines against 7) and reaches the same final state. | observed |
| 6 | Not rerun-worthy cases: (a) dest file held: exit 1; (b) `_versions` unwritable: exit 1; (c) source root missing: exit 3, `error reading source root directory: directory not found`; (d) main refuses creation: exit 1. In (a), (b) and (d) a changed file can be absent from main with its old copy only in `_versions`. | observed |
| 7 | **NAS deletion rule: a line with `msg == "Moved into backup dir"` is a deletion.** Distinct `object` values equal the true deleted set exactly in 3 of 3 NAS runs (5, 300 and 10 files), including the cut-off night. `stats.deletes` equals D in all three. | observed |
| 8 | A changed file's old copy is logged only as `Moved (server-side)` (no `to:`, no `Moved into backup dir`), then `Copied (new)`. A deleted file gets `Moved (server-side)` and then `Moved into backup dir`. A rename gets `Moved (server-side) to: <new>` plus `Renamed from "<old>"`. | observed |
| 9 | Counting every plain `Moved (server-side)` over-counts by C (D+C: 22 for D=10), and on the cut-off night subtracting changed files that have a `Copied` line still over-counts by the queued files (18 for D=10, 8 queued). Counting `Moved into backup dir` does not. No source listing is needed. | observed |
| 10 | Cloud flag set (no backup dir, no `--track-renames`): `msg == "Deleted"` lines equal `stats.deletes`. A rename is a delete of the old name plus an upload, so the count is D+R (7 for 5/2, 320 for 300/20, 12 for 10/2). Changed files are `Copied (replaced existing)`; queued ones on the cut-off night are not logged at all. The `--gcs-*` flags and `--fast-list` were accepted for a local path. | observed |
| 11 | `stats.renames` and `stats.serverSideMoves` count every move into the backup dir plus real renames (D + C + R in a full NAS run). Do not use them for deletions. | observed |
| 12 | `--modify-window 2s`: a same-size rewrite was copied only when the source mtime was more than 2.0 s after the destination mtime. 12 of 20 cycles copied; the 8 misses had deltas of 0.94 to 2.0 s and left different content at the destination. | observed |
| 13 | Without the flag: 20 of 20 copied, content hashes equal every time. No false re-copy: in 40 syncs with 20 unchanged files, no unchanged file was touched, and all 20 idle re-runs transferred 0. (NTFS to NTFS only.) | observed |
| 14 | `Failed to calculate src hash` and `error reading source directory` never appeared locally. The earlier report saw them on SMB; they are kept in the rule as unconfirmed here. | observed (absence) |

## E1: fixtures for the skip rerun (`scripts/local/e1_skip.ps1`, `e1b_probe.ps1`)

Source: 13 small files plus a folder `shut` (3 files) and a folder with Malayalam names. First sync, then the day's changes, then the holds. Changes: `plain.txt` edited, `new.txt` created, `deleted.txt` and `shut\will_be_deleted.txt` and `dst\del.txt` removed, six files edited. Holds (held by .NET handles in the script, as in A10): exclusive handle on `work\locked excl.txt` and on the Malayalam file; byte-range lock on `work\range.dat`; `icacls` deny read on `work\denied.txt`; deny list on `shut`. Also `work\a[1] {x,y}.txt` (edited, not held) to check glob characters.

### The error lines, first run (`--retries 1`, exit 1, `raw/local/logs/e1_first_run_retries1.jsonl`)

All have `level: "error"`. Path text shortened to `<src>` (it is the full `\\?\C:\...\src\...` path in the log).

| `object` | `objectType` | `source` | `msg` |
|---|---|---|---|
| `shut` | `string` | `local/local.go:698` | `failed to open directory "shut": open <src>\shut: Access is denied.` |
| `work/locked excl.txt` | `*local.Object` | `operations/copy.go:354` | `Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.` |
| Malayalam file in a Malayalam folder (exclusive) | `*local.Object` | `operations/copy.go:354` | same text as the line above |
| `work/denied.txt` | `*local.Object` | `operations/copy.go:354` | `Failed to copy: failed to open source object: Access is denied.` |
| `work/range.dat` | `*local.Object` | `operations/copy.go:354` | `Failed to copy: read <src>\work\range.dat: The process cannot access the file because another process has locked a portion of the file.` |
| `Local file system at //?/<dest>/FY26-27` | `*local.Fs` | `sync/sync.go:851` | `not deleting files as there were IO errors` |
| same | `*local.Fs` | `sync/sync.go:865` | `not deleting directories as there were IO errors` |
| `""` | `""` | `cmd/cmd.go:283` | `Attempt 1/1 failed with 5 errors and: <the last error text>` |

- The `source` field is the Go source location inside rclone v1.76.0 (file:line). It is not a "source side" marker, and it changes with rclone versions.
- The closing notice line is `level: "notice"`: `Failed to sync with 5 errors: last error was: ...`.
- Final stats object: `errors 5`, `deletes 0`, `renames 7` (these are the moves into `_versions`), `transfers 4`.
- After the run: the 4 locked/denied changed files are absent from main and present in `_versions\s1`; the deletions did not happen; `shut\*` stays as it was.

### Errors that must not trigger a rerun (`raw/local/logs/e1_neg_*.jsonl`)

| Case | Exit | Error lines (`object`; `msg`; `source`) |
|---|---|---|
| (a1) destination `over.txt` and `del.txt` held exclusively | 1 | `dst/over.txt`: `Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.` (`operations/copy.go:354`). Then `dst/over.txt`: `Not deleting source as copy failed: failed to open source object: ...` (`operations/operations.go:525`). Then the two `not deleting ...` lines and `Attempt 1/1 failed ...`. |
| (a2) same, handles with share Read | 1 | `dst/over.txt`: `Couldn't delete: remove <dest>\dst\over.txt: The process cannot access the file because it is being used by another process.` (`operations/operations.go:587`), then the generic lines. |
| (b) `_versions` denies creating folders | 1 | 9 lines, one per changed file: `Couldn't move: mkdir <dest>\_versions\s1: Access is denied.` (`operations/operations.go:511`), then the generic lines. Nothing was moved; changed files stay in main with old content. |
| (c) source root missing | 3 | `Local file system at //?/<src path>` (`*local.Fs`): `error reading source root directory: directory not found` (`march/march.go:568`), then the `not deleting ...` lines and `Attempt 1/1 failed with 1 errors and: directory not found`. |
| (d) main folder denies creating files (top level) | 1 | `toplevel.txt` and `newtop.txt`: `Failed to copy: The system cannot find the file specified.` (`operations/copy.go:354`), then the generic lines. `toplevel.txt` is absent from main, old copy in `_versions\s1`. |

### Can the log line alone tell source errors from destination errors?

No, not by message prefix, and only partly by path.

- Prefix `Failed to copy` is shared by source errors, by (a1) and by (d). A rule "any `Failed to copy` gives a file to exclude" would exclude the healthy source files `dst/over.txt`, `toplevel.txt` and `newtop.txt` in the negative cases.
- Prefix `Failed to copy: failed to open source object:` appears for a real source file and, word for word, for a destination file that rclone tried to move into `_versions` and then copy (a1). The word "source" there means the source of the move. Same `objectType`, same `source` field. The text carries no path.
- Path inside the message: only `read <path>` (byte-range lock) carries the source path; the destination errors `Couldn't move`, `Couldn't delete` carry destination paths; `failed to open source object` and `The system cannot find the file specified` carry none. So the path test settles 3 of the 8 lines.
- What does separate the cases:
  1. Companion lines for the same `object`: `Not deleting source as copy failed`, `Couldn't move`, `Couldn't delete` mean the destination (observed in a1, a2, b; not present in d).
  2. A direct test of the source: open the `object` path under the source root (full sharing, read one byte; list for folders). Results (`raw/local/e1b_console.txt`): 4 of 4 real source errors unreadable (`shut` list failed, `locked excl.txt`, `denied.txt`, `range.dat`), and readable at the source for all of (a1) 2 lines, (a2) 1 line, (d) 2 lines. The probe depends on the lock still being held; a lock released between the run and the probe makes a real source error look healthy. A mismatch of timing was not tested.
  3. Exit code and `*local.Fs` objects: exit 3, or an error whose `objectType` is `*local.Fs` other than the two `not deleting` lines, means a root-level problem.
- Unknown error text: the architecture rule (any unknown error makes the pass ineligible) is the right default. Lines that are always present and harmless: `not deleting files/directories as there were IO errors`, `Attempt n/n failed ...`, and the notice `Failed to sync`.

### Rerun with `--exclude-from` (`e1_rerun_exclude.jsonl`)

Exclude file built from the first log, with `\ * ? [ ] { }` escaped, UTF-8 without BOM, CRLF lines (`raw/local/e1_excludes.txt`):

```
/shut/**
/<Malayalam folder>/<Malayalam name> \[2\].txt
/work/denied.txt
/work/locked excl.txt
/work/range.dat
```

| | First run | Rerun (same backup dir `s1`) | Next night, released (`s2`) |
|---|---|---|---|
| exit | 1 (30.2 s) | **0** (0.3 s) | 0 |
| error lines | 8 | 0 | 0 |
| stats | errors 5, deletes 0 | errors 0, **deletes 2**, renames 2 | |
| `deleted.txt`, `dst\del.txt` | still in main | moved to `_versions\s1`, gone from main | |
| 5 excluded files | absent from main, old copy in `s1` | unchanged (absent from main) | copied, main has the new content |
| `shut\*` (excluded folder) | old content in main | old content in main, **including `will_be_deleted.txt`** | updated; `will_be_deleted.txt` deleted, old copies in `s2` |
| `a[1] {x,y}.txt` | copied | | |

No file was lost between main and `_versions`. The escaped glob names worked (the `a[1] {x,y}.txt` file was not excluded and was copied; the escaped Malayalam name with `[2]` was excluded).

### `--retries 1` against `--retries 3` (same fixture twice, `e1_retries1.jsonl`, `e1_retries3.jsonl`)

| | retries 1 | retries 3 |
|---|---|---|
| exit | 1 | 1 |
| run time | 30.2 s | 90.4 s |
| error/warning lines | 7 | 21 |
| distinct error lines | the same 7 | the same 7, each repeated in attempts 1, 2, 3 |
| files moved/copied in later attempts | | none (the `Moved` and `Copied` lines occur only in attempt 1) |
| final stats | errors 4 | errors 4 |
| main and `_versions` after | identical | identical |

So the final log differs in length and attempt count only. The time cost of a failed pass is `retries x retries-sleep`: with 3 retries, a locked file costs 90 s. `--retries 1` costs 30 s because rclone sleeps after the last failed attempt as well. That sleep can be cut with `--retries-sleep` (the e1b runs with `--retries-sleep 1s` took 1.2 s). Changing it affects real network retries too, which was not tested.

## E2: counting deletions from the log (`scripts/local/e2_run.ps1`, `e2_rules.ps1`, `e2_dirs.ps1`)

Sources are built with unique contents per file. Truth is stored as path sets (`raw/local/logs/e2_*.truth.json`) and compared as sets, not only as counts. Changed files get a different size (normal runs) or the same size with mtime +60 s (cut-off runs); renames are moves into another folder with the same content, so `--track-renames` finds them. Unchanged files: 20 (small), 200 (large), 10 (cut-off).

### Results

| Case | D / C / N / R | `Moved into backup dir` lines | `stats.deletes` | `stats.renames` | plain `Moved (server-side)` | set equal to D |
|---|---|---|---|---|---|---|
| NAS small | 5 / 5 / 5 / 2 | 5 | 5 | 12 | 10 | yes |
| NAS large | 300 / 200 / 100 / 20 | 300 | 300 | 520 | 500 | yes |
| NAS cut-off | 10 / 12 / 3 / 2 | 10 | 10 | 24 | 22 | yes |

| Case | D / C / N / R | `Deleted` lines | `stats.deletes` | D + R |
|---|---|---|---|---|
| Cloud small | 5 / 5 / 5 / 2 | 7 | 7 | 7 |
| Cloud large | 300 / 200 / 100 / 20 | 320 | 320 | 320 |
| Cloud cut-off | 10 / 12 / 3 / 2 | 12 | 12 | 12 |

Exit codes: 0 for all full runs, 10 for both cut-off runs. In every case `Deleted`/`Moved into backup dir` lines were for distinct objects.

### Sample lines (NAS, `level: info`, `objectType: *local.Object`)

```
{"msg":"Moved into backup dir","object":"g2/d_2.txt","source":"operations/operations.go:590"}
{"msg":"Moved (server-side)","object":"g2/c_2.txt","source":"operations/operations.go:501"}
{"msg":"Moved (server-side) to: renamed/r_0_new.txt","object":"g0/r_0.txt","source":"operations/operations.go:499"}
{"msg":"Renamed from \"g0/r_0.txt\"","object":"renamed/r_0_new.txt","source":"sync/sync.go:782"}
{"msg":"Copied (new)","object":"g2/n_2.txt","source":"operations/copy.go:387"}
```

Cloud: `{"msg":"Deleted","object":"g0/d_0.txt","source":"operations/operations.go:590"}` and `{"msg":"Copied (replaced existing)","object":"g1/c_1.txt"}`.

### What each kind looks like on the NAS

| Event | Lines for that `object` |
|---|---|
| Deleted at source | `Moved (server-side)` then `Moved into backup dir` |
| Changed at source, copied | `Moved (server-side)` then `Copied (new)` (the old copy has already left main, so the copy is "new") |
| Changed, queued, not copied (cut-off) | `Moved (server-side)` only. No `Moved into backup dir`, no copy line. |
| New | `Copied (new)` |
| Renamed (`--track-renames`) | old name: `Moved (server-side) to: <new>`; new name: `Renamed from "<old>"`; no `Moved into backup dir` |
| Deleted folder | one `Removing directory` line per folder (`objectType: string`), counted in `stats.deletedDirs`; its files each get the deletion pair (`e2_dirs`: 3 files + 1 empty subfolder + 1 file elsewhere gave `deletes 4`, `deletedDirs 2`) |

`Moved into backup dir` and `Deleted` come from the same code line (`operations/operations.go:590`), the one that removes a destination file that is not in the source. The move of a changed file comes from a different place (`operations.go:501`).

### Rule and the cut-off night

- **Rule (NAS):** count the distinct `object` values of `level == "info"` lines whose `msg` is exactly `Moved into backup dir`. **Rule (cloud flag set):** same with `msg` exactly `Deleted`, which also counts renamed-away old names, so on the cloud D+R.
- **Cut-off night:** the rule stays exact (10 of 10). 8 of 12 changed big files were queued and never copied; all 8 have `Moved (server-side)` and no copy line, but none has `Moved into backup dir`. The over-counts are the two "obvious" rules: all plain moves (22) and moves without a `Copied` line (18).
- **Extra information needed:** none. The check "a path moved to the backup dir that still exists at the source is a change" would also work (it gave 10 here) but requires a source listing; the log rule does not.
- `stats.deletes` agrees, but it only exists in the periodic and final stats objects. Lines are available when the process dies, the final stats object is not.
- What this relies on: rclone v1.76.0 (the message texts and the two code paths), the `local` backend, INFO log level. The product's NAS target also goes through the `local` backend (UNC path), so the same code runs, but SMB was not used here.

## E3: `--modify-window` (`scripts/local/e3_window.ps1`)

20 cycles per mode. Each cycle: wait the gap after the previous sync (0.5, 1, 1.5 or 2.5 s, in a fixed mixed order), rewrite `f.txt` (1000 bytes, new random hex, same size), run the product NAS sync, compare SHA-256 of source and destination, then run an idle sync with no changes. The tree also holds 20 unchanged files. The "delta" is source mtime minus destination mtime just before the sync: that is the number rclone compares with the window. It exceeds the gap by about 0.5 s because each cycle also does hashing and the idle sync.

| Cycle | Gap s | Delta s (`2s` / none) | `--modify-window 2s`: copied | No flag: copied |
|---|---|---|---|---|
| 1 | 0.5 | 1.54 / 1.67 | no | yes |
| 2 | 1 | 3.11 / 1.48 | yes | yes |
| 3 | 1.5 | 1.98 / 1.98 | no | yes |
| 4 | 2.5 | 4.94 / 3.01 | yes | yes |
| 5 | 1 | 1.48 / 1.55 | no | yes |
| 6 | 0.5 | 2.48 / 1.06 | yes | yes |
| 7 | 2.5 | 3.03 / 2.98 | yes | yes |
| 8 | 1.5 | 2.00 / 2.00 | no | yes |
| 9 | 1.5 | 3.99 / 2.01 | yes | yes |
| 10 | 0.5 | 1.02 / 0.99 | no | yes |
| 11 | 1 | 2.49 / 1.47 | yes | yes |
| 12 | 2.5 | 2.97 / 3.04 | yes | yes |
| 13 | 2.5 | 3.01 / 3.13 | yes | yes |
| 14 | 1 | 1.50 / 1.51 | no | yes |
| 15 | 1.5 | 3.50 / 2.00 | yes | yes |
| 16 | 0.5 | 1.02 / 0.99 | no | yes |
| 17 | 1 | 2.52 / 1.52 | yes | yes |
| 18 | 2.5 | 2.96 / 3.12 | yes | yes |
| 19 | 0.5 | 0.94 / 1.04 | no | yes |
| 20 | 1.5 | 2.97 / 2.01 | yes | yes |

- With `2s`: 12 of 20 copied, and in all 12 the hashes matched afterwards; in the 8 skipped cycles the hashes differed. A skipped cycle gets caught up later only when a later rewrite is more than 2 s after the stale destination mtime (cycles 2, 6, 11, 17 show this: the delta is measured against the old destination copy). Copied 12 of 12 when the delta was above 2.0 s; skipped 8 of 8 when it was 2.0 s or less. Per gap: 0.5 s 1 of 5, 1 s 3 of 5, 1.5 s 3 of 5, 2.5 s 5 of 5 (the measured delta decides, not the intended gap).
- Without the flag: 20 of 20 copied and equal. Removing the flag fixed every miss.
- False re-copies without the flag: none. Across 20 syncs the 20 unchanged files were never copied or moved, and all 20 idle re-runs transferred 0 (the `2s` mode also had 0). This is NTFS to NTFS. A destination filesystem with coarser or different timestamp storage was not tested.
- Real exposure: a file saved twice within about 2 s with the same size. Rare for normal edits, but it is what B4 in the earlier report ran into.

## Not tested

- SMB: message text for source or destination errors over the product's UNC path, the `Failed to calculate src hash` and `error reading source directory` lines, and the 30 s sleep over the network. The earlier report has SMB loopback for the same cases.
- A real bucket: the cloud numbers are a local folder with the product's cloud flags. Bucket versioning, the GCS backend's own log lines (`Deleted` is the generic line) and its error text are not covered.
- A snapshot source (the source here is the live folder).
- Destination write errors in the middle of a copy (disk full, quota): the (d) case is a denied folder, not a full disk.
- Timing between the run and the source probe (a lock released in between); two failures in the same file (source unreadable and destination held).
- NAS timestamp precision (ext4, ZFS, Btrfs, FAT shares) for the modify-window question.
- More than D=300 / 20 renames, and any case where deletions are cut off before they start (HARD cut-off, killed rclone): the count can then be lower than D, not higher (A11 saw deletions not applied under HARD).
- `--retries` above 1 with a transient error that clears between attempts.
- Names ending in a space or dot, and over 260-character paths.

## Raw data and scripts

- Scripts: `docs/experiments/scripts/local/` (`lib.ps1`, `e1_skip.ps1`, `e1b_probe.ps1`, `e2_run.ps1`, `e2_rules.ps1`, `e2_dirs.ps1`, `e3_window.ps1`). They run in a lab folder set by `$env:AAM_LAB` and expect the rclone path in `lib.ps1`.
- Console outputs: `docs/experiments/raw/local/*_console.txt`, `e2_rules_output.txt`. Malayalam text shows as `?` in them because of the console redirect; the JSON logs and `e1_excludes.txt` are UTF-8 and correct.
- JSON logs, truth files and exclude list: `docs/experiments/raw/local/logs/`. The largest log is 211 KB; nothing was trimmed. The idle-run logs of E3 and the seed logs are included.
- The first E2 attempt crashed at a missing-file check in the cut-off case; the script was fixed and all E2 cases rerun together, so the logs belong to one set. Earlier E1 runs and one E1b path-escaping slip in the script were repeated from scratch.
- The lab folder was deleted afterwards (ACLs reset first). No rclone process was left.
