# rclone 1.76.0 flag experiments on the Windows Server 2016 trial box (2026-12-03)

Real `rclone.exe` v1.76.0 (SHA256 ACD80683E23151E93BBE0D6FFA74D26E542EC510332F630BEECB9944F8D1A623), copied to `C:\aam_lab\bin`. Windows Server 2016 (10.0.14393), PowerShell 5.1, Defender real-time protection on. All scripts ran as SYSTEM through temporary scheduled tasks `aam_lab_*`. The "NAS" is the loopback share `\\localhost\aam_lab$` (= `F:\aam_lab`), sources are under `E:\aam_lab`. **Loopback, not a second machine**, so network cost is not represented. No program code was changed. Questions come from `docs/archive/research/rclone_flags.md` section 5 (E1 to E15) plus E16 and E17 added by the coordinator.

Flags: the product NAS argv from git HEAD `BuildTransfer` (SYNC) with the decided changes: no `--max-delete`, no `--modify-window`, `--retries 1 --retries-sleep 5s`; scripts in `docs/experiments/scripts/flags/` (`flags_lib.ps1` builds the argv), raw outputs in `docs/experiments/raw/flags/`.

**Run was cut short on request.** Only part of the planned work ran. Section "Not run" lists the rest.

**Validity of timings.** My own jobs ran one after the other (the extra `master2`..`master4` tasks only waited in a sleep loop for the previous job; they started no experiment). A job of another party (`E:\aam_lab\pipe_root\run_cases.ps1`) was seen running from 20:27; I do not know whether it ran earlier. Treat every run time as indicative, not exact. Counts, exit codes and file states do not depend on timing. Two early runs were wrong because of my own script mistakes and were repeated (listed under each experiment).

## Summary

| # | Finding | Basis |
|---|---|---|
| E16 | A holder with an exclusive handle (or a byte-range lock with share ReadWrite) that writes in place and grows the file leaves the directory entry (size and time) stale. rclone reads the directory entry. **A VSS snapshot taken while the handle is open does not fix this for rclone**: the snapshot holds the new bytes (reading the file in the snapshot gives all bytes written, flushed or not), but rclone lists the old size and time from the snapshot too, sees "unchanged", copies nothing, exit 0, no log line. Destination keeps the old content. Exception: when the holder called `Flush(true)` (flush to disk) the directory entry was updated. Then the live drive fails (exit 1, "being used by another process") and the snapshot copy succeeds with the full new content. | observed (one run per variant, repeated once) |
| E17 | As SYSTEM, rclone cannot read files whose ACL denies read (deny Everyone, deny SYSTEM, ACL granting only another user, folder with deny-list): all four fail with "Access is denied", exit 1, deletions blocked. With SeBackupPrivilege **enabled** in the launching process (rclone inherits it), **all of them are copied with equal content**, from the live drive and from a VSS snapshot. A destination folder whose ACL denies write to SYSTEM was written without error with the privileges enabled (not tested without). Copied files get the destination folder's inherited ACL; the source ACL is not carried over, so a restricted source file becomes readable by the destination's readers. | observed |
| E1 | Variant (a), today's flags with `--check-first`, cut by `--max-duration 180s` SOFT: **12,106 old copies were moved to `_versions` before the first file was copied**. After the cut run, **12,002 of 12,006 changed files were absent from main** (12,000 small and 2 of 6 big) and only in `_versions`. Exit 10. Deletions (300) and renames (100) were applied. One normal rerun (exit 0, 220 s) made main equal to the source. Variants (b), (c), (d) (`--max-backlog`) were **not run**, so the benefit of removing `--check-first` is still unmeasured. | observed (a only) |
| E1 side finding | In a first attempt the big changed files had the same size and a new mtime. With `--check-first` the check phase had to hash-compare them (source and destination, 2 GB each) and stayed on those four files for the whole 60 s: 200 of 29,806 checks done at the cut, **no file copied at all**, four big old copies moved to `_versions`, exit 10. Same-size changed big files can eat the whole window in the check phase. | observed |
| E3 | `--track-renames` (hash) on 200 renamed 20 MB files (4,000 MB): 120 s, process read 8,000 MB (both sides), wrote 0, `_versions` empty, check equal. No `--track-renames`: 100 s, read 4,000 MB, wrote 4,000 MB, 200 files (4,000 MB) in `_versions`. `modtime`: 0.3 s, no reads, check equal, **but the planned false-match test was not run (script error)**. `modtime,leaf` is accepted but matched nothing here (leaf names differed), behaved like no flag. | observed (timing indicative) |
| E4 | Over the share: 273-character and 979-character relative paths, Malayalam names, `aux.txt` are copied. **Files and folders whose name ends in a space or a dot are not copied**; the run exits 1 with `failed to open source object: GetFileAttributesEx ...: The system cannot find the file specified` and `error reading source directory: directory not found`, and **deletions are blocked every night** (`not deleting files as there were IO errors`). **A precomposed name and its decomposed twin (`caf` + U+00E9 vs `cafe` + U+0301) collapse into one destination file; the precomposed one was silently missing from the destination, no error line**. Same with and without `--ignore-case-sync`. | observed |
| E7 | A case-only rename of a file, and a precomposed to decomposed rename of a file, were **not propagated**: sync exit 0 in 0.1 s, destination keeps the old names, nothing lost, full check `0 differences`. Same with and without `--ignore-case-sync`. Folder case rename not tested (script error). | observed (limited) |
| E5 | Kill of rclone during a 5 GB copy to the share: main holds `<name>.<8 hex>.partial` (about 190 to 260 MB written when killed) and **no file under the final name**. A changed file's old copy is then only in `_versions` (absent from main). The next sync **exits 1 with 6 error lines** (`Couldn't move ... .partial -> _versions\run2\...`), removes the partials, copies the files again from byte 0 (about 6 min for 2 x 5 GB), and ends correct: size check exit 0, full hash check exit 0. | observed |
| E9 | Default multi-thread and `--multi-thread-streams 1` behaved the same when killed (partial of similar size, same next-sync result, same final hash). Complete-run timing not measured (run stopped). | observed (kill only) |
| E14, E6, E10, E11, E13, E2, deletion rule on the share (full set), same-size 20 cycles | not run | see "Not run" |

Deletion-count rule on the share: in the cut-off run of E1 (a), `Moved into backup dir` lines = 300 = the true number of deleted source files. One run, supports the earlier local finding.

## E16: exclusive in-place writer, live drive and VSS snapshot

Question: does a file that a program holds open and grows in place get copied from a snapshot (the "Tally left open at midnight" case)?

Script `scripts/flags/e16.ps1`, raw `raw/flags/e16b.txt` (the first run, `raw/flags/e16.txt`, is invalid for the snapshot half: a script variable `$share` overwrote `$Share`, so rclone wrote to a wrong path, and two snapshot creations failed with return values 9 and 10; the first run's live-drive observations agree with the second). Per variant: file of 96,256 bytes created on `E:\aam_lab\e16\<variant>`, backed up (product NAS flags) to two destinations (one for the live read, one for the snapshot read), then the holder opens it with `FileShare.None` (variant `range`: `FileShare.ReadWrite` plus `Lock(0, 2000000)`), writes 154,624 bytes from position 0 (new first 10 KB, file grows), calls `Flush()` (variant `flush`), `Flush(true)` (`flushdisk`), or nothing (`noflush`; `range` also calls `Flush()`), then writes another 8 KB at offset 20,000 that is never flushed, and keeps the handle open. Then: `dir` and .NET size and time, `rclone lsf`, `rclone sync` of the live drive, a WMI shadow copy of `E:\` (ClientAccessible, ID recorded, deleted by ID afterwards, 0 shadow copies left by me), `rclone sync` from `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\aam_lab\e16\<variant>`, and a sync of the live drive again after the handle is closed. "Stage 1" = bytes up to the flush point, "stage 2" = everything written (stage 1 plus the 8 KB).

| Variant | `dir` / rclone listing while open (live) | Live sync | Snapshot listing (rclone) | Snapshot sync | Content in snapshot (read directly) | Live sync after close |
|---|---|---|---|---|---|---|
| `noflush` | `dir`: 96,256, old time. `Get-Item`: 154,624, new time. rclone: 96,256, old time | exit 0, nothing copied, dest = old content | 96,256, old time | **exit 0, nothing copied, dest = old content** | all bytes written (stage 2 hash) | copied, dest = stage 2 |
| `flush` | same as `noflush` | same | same | **same: nothing copied** | stage 2 | copied, stage 2 |
| `flushdisk` (`Flush(true)`) | `dir`: 154,624, new time. rclone: 154,624 | **exit 1**, `failed to open source object: The process cannot access the file because it is being used by another process`, deletions blocked, old copy moved to `_versions` | 154,624, new time | **exit 0, copied**, dest = stage 2 | stage 2 | nothing more to copy, dest = stage 2 |
| `range` (byte-range lock, share ReadWrite, `Flush()`) | same as `noflush` | exit 0, nothing copied | 96,256, old time | **exit 0, nothing copied, dest = old content** | stage 2 | copied, stage 2 |

Plainly, for each variant: `noflush`, `flush`, `range`: live drive = silent miss, snapshot = silent miss, no content problem because nothing was copied (the destination holds the old complete version). `flushdisk`: live drive = error exit 1, snapshot = copied, content equal to all bytes written (stage 2, including the 8 KB that was never flushed by the holder; the snapshot contains what the file system has at snapshot time). `check` of the snapshot against the destination after the silent-miss variants reported 1 difference (exit 1); that is the only thing that exposes the miss before the file is closed.

Conclusion: "Tally left open at midnight is copied from the snapshot" holds **only if the program has updated its directory entry** (flush to disk, or close). A program that writes in place through an exclusive or locked handle without that stays stale in the snapshot too, because rclone trusts the directory listing (size and time). Nothing in this test shows a torn copy: either the old version stays or the full new bytes arrive. Not tested: a real Tally, a holder that appends instead of overwriting, `--checksum` (would read every file; not recommended), snapshots on a volume with other writers.

## E17: SeBackupPrivilege

Script `scripts/flags/e17.ps1`, raw `raw/flags/e17.txt`. Lab tree `E:\aam_lab\e17\src` with: `ordinary.txt`; `denyEveryone.txt` (deny read Everyone); `denySystem.txt` (deny read SYSTEM); `onlyUser.txt` (inheritance removed, ACL only for one local lab user, no SYSTEM or Administrators entry); folder `denylist` (deny list for Everyone) with `inner1.txt` and `inner2.txt`. The lab user was created for the test and deleted afterwards. Privilege enabled with a P/Invoke `AdjustTokenPrivileges` snippet in the PowerShell process that then starts rclone as a child; `whoami /priv` in the same process confirmed `SeBackupPrivilege` and `SeRestorePrivilege` change from Disabled to Enabled.

| File kind | (a) baseline, privilege Disabled, live drive | (b) privilege Enabled, live drive | (c) privilege Enabled, VSS snapshot |
|---|---|---|---|
| ordinary | copied, content equal | copied, equal | copied, equal |
| deny read Everyone | **not copied** (`failed to open source object: Access is denied`) | copied, equal | copied, equal |
| deny read SYSTEM | **not copied** | copied, equal | copied, equal |
| only a named other user | **not copied** | copied, equal | copied, equal |
| folder with deny-list | **not copied** (`failed to open directory "denylist": ... Access is denied`), its two files not copied | both copied, equal | both copied, equal |
| run result | exit 1, 4 errors, `not deleting files as there were IO errors` | exit 0 | exit 0 |

- (b) was run to the share and to a local destination folder: same result.
- Not tested: (c) without the privilege (the privilege cannot be switched off again in the same process; the baseline (a) is on the live drive only, so "is the privilege needed when reading from a snapshot" is **not answered**: it is only shown that it is sufficient). Snapshot ACLs are the same as the live ones, so a denied file is expected to stay denied without the privilege, but this was not run.
- Destination ACLs: every copied file, including the restricted ones, has the destination folder's inherited ACL (Administrators and SYSTEM full control, Users read and execute); the source ACL was not carried over. A file that was readable only by one user at the source is readable by all users who can read the destination.
- (d) Destination folder ACL with an explicit deny for SYSTEM (write data, append, delete child, write attributes), SeBackup and SeRestore enabled: `ordinary.txt` was written (exit 0), both over the share and on the local path. Without the privileges this was not tested.

## E1 and E2: cut-off with `--check-first`, `--max-backlog`, `--suffix`

Fixture (`scripts/flags/e1_prep.ps1`, `e1_prep2.ps1`): 30,000 small files (2 to 30 KB, 300 folders) and six 2 GB files in `a_big`, first full backup to the share with the product flags: exit 0, 904 s, 30,006 copied. Day 2: 12,000 small files rewritten (new size), 300 deleted, 100 renamed, six big files each 1 MiB longer. Restore point for every variant: `robocopy /MIR` of the day-1 destination.

Variant (a), `scripts/flags/e1_run.ps1`, raw `raw/flags/e1.txt`, log `e1_a_cut.jsonl`:

```
rclone sync E:\aam_lab\e1\src \\localhost\aam_lab$\e1\w\FY26-27 --max-duration 180s --cutoff-mode SOFT --check-first --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir \\localhost\aam_lab$\e1\w\_versions\run1 --bwlimit 20M --use-json-log --log-file ... --log-level INFO --stats 1m --stats-log-level NOTICE --retries 1 --retries-sleep 5s --low-level-retries 10 --timeout 5m --contimeout 60s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4
```

(`--bwlimit 20M` only makes the big files slow enough for the cut to happen during transfers.)

| Measure | Result (a) |
|---|---|
| exit code, run time | 10, 458.7 s (the 180 s window plus in-flight transfers finishing) |
| `Moved (server-side)` lines | 12,406 (12,000 small + 6 big + 300 deleted + 100 renamed) |
| `Moved (server-side)` lines before the first `Copied` line | 12,106 |
| `Copied` lines | 4 (the four big files that were in flight) |
| changed files absent from main after the run (present only in `_versions`) | **12,002** (12,000 small, 2 big) |
| files in `_versions` | 12,306 |
| deletions applied / `Moved into backup dir` lines | 300 of 300 applied; 300 lines = true deletions |
| renames applied | 100 of 100 |
| one normal rerun | exit 0, 219.7 s, 12,002 copied; main equals source by name, size and time (0 missing, 0 different, 0 extra); `rclone check` of the six big files: 0 differences |

Attempt 1 (invalid for the cut test, kept as a finding): same fixture but the big files kept their size (changed bytes, new mtime), `--max-duration 60s --bwlimit 60M`. Result: exit 10, 309.7 s, `Checks: 200 / 29806` at the cut, four checkers stuck for the whole time on `a_big/big1..4.bin` (hash comparison of 2 GB on each side), 404 moves (300 deleted, 100 renamed, 4 big old copies), **0 files copied**, 4 big files absent from main. Raw `e1_attempt1.txt`, `e1_attempt1_a_samesize.jsonl`.

Not measured: (b), (c), (d), the uncut runs for (a) and (d) (cost), E2 (`--suffix`). **So there is no result yet for whether removing `--check-first` and adding `--max-backlog` helps.** The mechanism in the research note (all old copies are moved before the first transfer) is confirmed for (a): 12,106 moves before the first copy.

E1 (d) (`--check-first` removed, `--max-backlog 100`): not finished: the run was stopped for the session limit before it completed, no result.

## E3: `--track-renames`

Script `scripts/flags/e3.ps1`, raw `raw/flags/e3.txt`. Source: 1,000 files of 100 KB plus 200 files of 20 MB (4,000 MB). Day 2: 150 files renamed in place, 50 moved to another folder. Each variant starts from a `robocopy` copy of the day-1 destination. Process read and write bytes are the Windows process I/O counters of rclone (file reads and writes of both sides, loopback SMB included).

| Variant | exit | run time | read MB | write MB | `Moved (server-side)` | `Renamed` | `Copied` | files in `_versions` | full `rclone check` |
|---|---|---|---|---|---|---|---|---|---|
| `--track-renames` (hash, default) | 0 | 119.7 s | 8,000 | 0 | 200 | 200 | 0 | 0 | 0 differences |
| `--track-renames-strategy modtime` | 0 | 0.3 s | 0 | 0 | 200 | 200 | 0 | 0 | 0 differences |
| `--track-renames-strategy modtime,leaf` | 0 | 124.9 s | 4,000 | 4,000 | 200 | 0 | 200 | 200 (4,000 MB) | 0 differences |
| no `--track-renames` | 0 | 100.4 s | 4,000 | 4,000 | 200 | 0 | 200 | 200 (4,000 MB) | 0 differences |

The planned decoy test (a deleted file and a new file with the same size and modification time but different content, to see whether `modtime` matches them wrongly) **did not run**: the script did not create the decoy folder. The fixture was therefore without decoys, and the safety of `modtime` is unmeasured. Without the flag, deletion lines were `Moved into backup dir` = 200 (the old names) and the renamed files were uploaded again as new files.

## E4 and E7: odd names

Script `scripts/flags/e4.ps1`, raw `raw/flags/e4.txt`. Files created through `\\?\` paths on `E:`, synced with the product flags to the share, with and without `--ignore-case-sync`, then a full `rclone check`, an idempotent rerun, and a restore copy to a local folder. 11 files in the source.

| Name kind | Copied to the share | Error |
|---|---|---|
| plain, `aux.txt`, Malayalam file and Malayalam folder (4 files) | yes, names intact | none |
| path of 273 characters (9 folders of 28 characters) | yes | none |
| path of 979 characters (6 folders of 160 characters) | yes | none |
| file `trailing dot.` | **no** | `Failed to copy: failed to open source object: GetFileAttributesEx \\?\E:\...\trailing dot.: The system cannot find the file specified.` |
| file `trailing space .txt ` (space after the extension) | **no** | same message with that name |
| folders `dir with trailing space ` and `dir with trailing dot.` and their files | **no** | `error reading source directory: directory not found` (twice) |
| `caf` + U+00E9 (precomposed) and `cafe` + U+0301 (decomposed), two different source files | **one destination file** (the decomposed name, the decomposed content); the precomposed file is missing | no error line |

Run result: exit 1, 7 error lines, `not deleting files as there were IO errors` and `not deleting directories as there were IO errors`; the idempotent rerun again exit 1. Full check: exit 3, `2 files missing`, `4 errors while checking`, combined output `+ trailing dot.`, `+ trailing space .txt `. Restore copies 7 files and does not equal the source name list. Identical results with `--ignore-case-sync` and without it. Names differing only in case cannot exist in one folder on this NTFS (Windows Server 2016), so that case was not testable except as a rename (E7).

E7 (same script, second part; the folder-rename step failed in PowerShell and is not valid): `Report.bin` renamed to `report.bin` and the precomposed file renamed to the decomposed name, then sync twice: exit 0, 0.1 s, no log lines for these files, destination keeps `Report.bin` and the precomposed name, nothing lost, full check `0 differences found`, same bytes (MD5 equal). Same with and without `--ignore-case-sync`.

The isolating follow-up script `scripts/flags/e4b.ps1` (single-name tests, `DEBUG` log, proper folder and file case renames) was written but **not run**.

## E5 and E9: hard kill during a 5 GB copy

Script `scripts/flags/e5.ps1`, raw `raw/flags/e5.txt`. Source: `big.bin`, `other.bin` (5 GiB each, distinct random content) and a 1-byte file. Destination main already holds an older, different `big.bin` (5 GiB) in the "old" cases. rclone started with the product flags (plus `--multi-thread-streams 1` for the second case) and killed with `Stop-Process -Force` 8 s after the first `*.partial` file appeared. Then the next sync (product flags), a `rclone check --size-only`, and a full two-way `rclone check`.

| Case | After the kill (main) | After the kill (`_versions`) | Next sync | Final |
|---|---|---|---|---|
| default multi-thread, old `big.bin` in main | `big.bin.03f54266.partial` 256,897,024 bytes, `other.bin.fcc8bc25.partial` 256,897,024 bytes, `small.txt`; **no `big.bin`** | `run1\big.bin` (the old copy, 5 GiB) | exit 1, 356.5 s, 6 error lines (`Couldn't move: rename ...\FY26-27\big.bin.03f54266.partial ...\_versions\run2\big.bin.03f54266.partial: The syste...`, `Couldn't move into backup dir`, `not deleting directories as there were IO errors`, `failed to delete 2 files`), 2 files copied | main has `big.bin`, `other.bin`, `small.txt`, no `.partial`; size check exit 0; full hash check exit 0 |
| `--multi-thread-streams 1`, old `big.bin` in main | partials of 236,974,080 bytes each, no `big.bin` | `run1\big.bin` | exit 1, 373.5 s, the same 6 error lines, 2 files copied | same as above, full check exit 0 |
| default, new files only (no old copy) | partials of 197,128,192 and 245,362,688 bytes, no final names | none | not run | - |

Notes: the partial name is `<name>.<8 hex>.partial` and the hex part was the same in every run for the same file name. The partial is not resumed: the next run copies from byte 0. The old copy of a changed file leaves main as soon as the checker handles it and stays absent until the next full run. The error lines on the next sync mean a night after a kill ends with exit 1 even though the result is correct; whether the leftover `.partial` counts as a user deletion in the large-deletion rule was not measured (no `Moved into backup dir` line appeared; the move failed). The 273 s and 305 s before the partial appeared in the "old" cases are the hash comparison of two same-size 5 GiB files. Not run: the next-sync step for the two "new file" cases, the complete uncut runs and timing for E9.

## Recommendations for the product flags (from what was observed)

| Item | Recommendation | Basis |
|---|---|---|
| `--check-first` / `--max-backlog` (E1) | **No decision possible.** Variant (a) leaves 12,002 of 12,006 changed files absent from main at a cut-off; (b) to (d) not run. Keep the research note's E1 as open. Whatever is chosen, reports and restore must look in `_versions` for the night after a cut-off. | E1 (a) |
| Same-size changed large files | Expect the check phase to hash both sides; with `--check-first` this can use the whole window with nothing copied. | E1 attempt 1 |
| `--track-renames` (E3) | **No difference in total time**; keep the default `hash` if `_versions` size matters (0 MB against 4,000 MB for 4,000 MB of renamed files), remove it if the destination read over the network is the limit (it reads as many bytes as a copy would write). **Do not adopt `modtime`** until the decoy test is run. `leaf`: no effect here. | E3 |
| `--ignore-case-sync` (E7) | **No difference** observed in E4 and E7 (same results with and without). Not enough tests to remove it (folder case rename not valid). | E4, E7 |
| Names ending in space or dot, precomposed vs decomposed names | **Known gap, not fixable by a flag tested here.** The sync exits 1 every night and never applies deletions while such a file exists. The product needs a rule (detect before the run and treat as known exclusions, or tell the user). | E4 |
| `.partial` after a kill (E5) | Do not change `--partial-suffix` or `--inplace`. Expect exit 1 with the `Couldn't move ... .partial` lines on the next sync; the result is correct. The log parser must not treat these lines as a user deletion. | E5 |
| `--multi-thread-streams 1` (E9) | **No difference** when killed. Keep the default. | E9 |
| `--local-no-check-updated`, `--checksum` | Not tested. For a file held open and grown in place (E16) neither a snapshot nor the live drive reveals the change; only closing or flushing to disk does. | E16 |
| Backup privilege (E17) | **SeBackupPrivilege enabled in the process that starts rclone lets rclone read files whose ACL denies read.** Decide deliberately: it removes the nightly failures for denied files, and copied files then carry the destination's inherited ACL. If the privilege is not enabled, denied files fail with exit 1 and block deletions. | E17 |

## Not run

- E2 (`--suffix`), E1 (b), (c), (d) (the last one may be reported in the E1 section above if it finished in time), the uncut cost runs.
- E3 decoy test (script error), E4 isolating tests and E7 folder case rename (`e4b.ps1` written, not run).
- E5/E9: the next sync after a kill for new files, E9 complete runs.
- E6 (`--files-from-raw` with `--no-traverse`, 50 files in 30,000), E10 (`--config NUL`, decoy config), E11 and E13 (`check` with `--max-duration`, exit codes and `--combined`), E14 (mtime-only change of 1,000 files), the deletion-count rule on the share beyond the one cut-off run, the same-size change test (20 cycles) on the share. Scripts `e6.ps1`, `e10.ps1`, `e11_13.ps1`, `e14.ps1`, `e15x.ps1` exist but were never run.
- Needs the real bucket: E8, E12, E15, the cloud half of E14.
- E17: reading from a snapshot without the privilege; destination with the deny ACL without the privileges.

## Cleanup and end state

Removed (all mine): every `aam_lab_*` scheduled task, the share `aam_lab$`, the lab folders under `E:\aam_lab` and `F:\aam_lab` (ACLs reset first; the parent folders are gone too), `C:\aam_lab` including the rclone copy, the local lab user created for E17, and a stray folder `C:\Windows\System32\None` made by my first E16 run (a variable-name clash). Earlier, 12 GB of the first E1 backup went to `C:\localhost` (script path error); it was deleted. Shadow copies left: 0. Processes named rclone: none. Scheduled tasks named aam_lab*: none. I did not touch `pipe_root`. Remaining shares are pre-existing ones (`aam_test`, `BackupDest`, admin shares, `Q$`). The service `AamBackup` had PID 6456 at the start and 6456 at the end.
