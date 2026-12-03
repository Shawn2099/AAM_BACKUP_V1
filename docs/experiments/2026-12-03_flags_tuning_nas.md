# NAS flag tuning experiment, 2026-12-03

Trial box `innoviztawinserver2016`: Windows Server 2016, Intel Core i7-7700 (4 cores, 8 threads), 30.9 GB RAM. Source `E:`, destination `F:` (stands in for the NAS), plus one UNC run. rclone v1.76.0. All test data and temp files were removed afterwards. AamBackup was not touched.

## Setup

- Source: 100,000 files of 1 to 8 KB in 8,000 folders, plus 20 files of 300 to 800 MB (about 11 GB total). Unique random content.
- Base flags (the product flags): `sync SRC DST --max-duration 3600s --cutoff-mode SOFT --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir DST_versions\<label> --use-json-log --log-file L --log-level INFO --stats 1m --stats-log-level NOTICE --retries 1 --retries-sleep 5s --low-level-retries 10 --timeout 5m --contimeout 60s --skip-links --ignore-case --ignore-case-sync --checkers 4`
- Peak RAM is the peak working set of rclone.exe, polled from the parent script (1 s for runs 2 to 5b, 100 ms for the re-run no-change rows). CPU is rclone CPU seconds divided by wall time.
- Correctness: `rclone check SRC DST --checkers 8 --one-way` (full hash compare).
- Exact commands per run: the base flags above, plus the extra flags in the table. Check command: `rclone.exe check E:\aam_lab\flags\src F:\aam_lab\flags\dst --checkers 8 --one-way`.

## Results

| Test | Extra flags | Exit | Time | Peak RAM | CPU | Check |
|---|---|---|---|---|---|---|
| 2 initial sync (100k small + 20 big, 11 GB) | none | 0 | 174 s | 250 MB | 130 s CPU (75% of one core) | 0 diffs, 100,020 files |
| 3a no change (1 s poll) | none | 0 | 2 s | 74 MB | 5.6 s CPU | n/a |
| 3b no change (1 s poll) | `--transfers 2 --checkers 4` | 0 | 1 s | 1 MB (poll missed it) | 5.0 s CPU | n/a |
| 3c no change (1 s poll) | `--checkers 8` | 0 | 2 s | 71 MB | 5.2 s CPU | n/a |
| 3a2 no change (100 ms poll) | none | 0 | 1.0 s | 72 MB | 5.0 s CPU | n/a |
| 3b2 no change (100 ms poll) | `--transfers 2 --checkers 4` | 0 | 1.8 s | 74 MB | 5.1 s CPU | n/a |
| 3c2 no change (100 ms poll) | `--checkers 8` | 0 | 1.7 s | 72 MB | 4.9 s CPU | n/a |
| 4 rename 30,000 files into 300 new folders | none (track-renames in base) | 0 | 188 s | 123 MB | 20.7 s CPU | 0 diffs |
| 5a 20 big files changed (default multi-thread) | none | 0 | 252 s | 165 MB | 89 s CPU (36% of one core) | n/a |
| 5b 20 big files changed again | `--multi-thread-streams 0` | 0 | 380 s | 137 MB | 108 s CPU (28% of one core) | 0 diffs after 5b (full check took 905 s) |
| 6 5,000 changed files, 20 s cutoff | `--order-by modtime,descending --max-duration 20s --transfers 1 --bwlimit 100k` | 10 | 20.5 s | 71 MB | 8 s CPU | see below |
| 7a long path, to F: | none | 0 | 0.2 s | 40 MB | n/a | 0 diffs, 2 files |
| 7b long path, to `\localhost\E$\aam_lab\flags_unc\dst3` | none | 0 | 0.2 s | 40 MB | n/a | 0 diffs, 2 files |

## Findings

1. Flag names. All exist in v1.76: `--skip-links` (only silences the symlink warning), `--ignore-case`, `--ignore-case-sync`, `--order-by`, `--max-backlog` (default 10000), `--multi-thread-streams` (default 4), `--multi-thread-cutoff` (default 256Mi), `--check-first`, `--track-renames`, `--track-renames-strategy` (hash, modtime, leaf; default hash).
2. No-change nightly run. About 100,000 files are compared in 1 to 2 s and about 72 to 74 MB for all three variants. `--transfers` and `--checkers` make no measurable difference here. The no-change run reads only names, sizes and mtimes.
3. Rename tracking. 30,000 moved files were renamed with 0 bytes uploaded (`Renamed: 30000`, `Server Side Moves: 30000`, `Transferred: 0 B`), and the check passed. Peak RAM was 123 MB, about 50 MB above the no-change peak. It was slow on this disk: about 160 renames per second, 188 s in total. The number of files hashed is not logged at INFO level, so it was not counted. Checks listed in the stats were 130,622.
4. Large files. Default multi-thread (252 s) beat `--multi-thread-streams 0` (380 s). The two runs used different random data and were run once each, so treat the gap as indicative. RAM and CPU differences are small.
5. `--order-by modtime,descending` is accepted. After a 20 s cutoff, 1,007 of 5,006 changed files were copied, and 1,001 of them were within the newest 1,007 by mtime. The newest were copied first. The 6 outliers are most likely in-flight items. A soft cutoff run exits with code 10, which the product must treat as "cutoff reached", not as failure.
6. Long path. A file with a 347-character path synced and checked correctly to a local drive and to `\localhost\E$\...`. No error. rclone showed the UNC path as `//?/UNC/localhost/E$/...`.

## RAM extrapolation to 434,000 files

These are linear estimates from the 100,000-file runs, not measured.

- Listing and comparison: about 0.72 KB per file, so about 310 MB for a no-change run.
- Rename tracking adds about 1.7 KB per renamed file. With 30,000 renames: about 360 MB total. If every file were renamed: about 1.1 GB.
- Initial copy of a big tree peaked at 250 MB for 100,000 files plus 11 GB, so about 1 GB if it scaled linearly. It probably does not scale fully, since part of it is transfer buffers.
- The box has 30.9 GB RAM. The client server must be checked separately.

## Proven and not proven

Proven on this box: all points above, at the stated sizes, on local NTFS drives and one loopback UNC path.

Not proven: a real NAS (SMB latency, SMB hashing support, case rules), the real 434,000-file tree, `--ignore-case-sync` effects (the test tree had no case-only differences), `--max-backlog` changes, `--check-first` (not run, the product already dropped it per P174), the exact count of hashed files, and repeated runs for the 5a/5b timing difference. The `--bwlimit 100k` was used only to slow test 6 and is not a product flag.

## Recommended NAS flag set

Keep the current flag set, with one addition:

- Add `--order-by modtime,descending`. Reason: when `--max-duration` cuts a long run, the newest changes are already copied and the older backlog waits for the next night.
- Keep `--transfers 4 --checkers 4`. Reason: 2 and 8 gave no gain on a no-change run, so there is no case for change.
- Keep the default multi-thread (do not add `--multi-thread-streams 0`). Reason: it was slower in the one comparison.
- Keep `--track-renames`. Reason: 30,000 renames cost no upload and only about 50 MB extra RAM at 100,000 files.
- Keep `--skip-links` (it only removes the symlink warning) and the long-path handling (no flag needed).
- Handle exit code 10 as a normal cutoff in the runner.
