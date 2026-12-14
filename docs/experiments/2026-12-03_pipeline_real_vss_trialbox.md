# Run pipeline with real VSS snapshots on the trial box (2026-12-03)

Goal: show that the new run pipeline (`core/runner` pipeline*.go, `core/snap`, `winsys` VSS) works with real shadow copies on Windows Server 2016, with no path mapping: the guard walk, `Mtimes`, `source.ProbeReadable` and rclone 1.76.0 all read `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\...`.

How: new test file `v2/internal/core/runner/pipeline_vss_integration_test.go` (build tag `integration`, gates `AAM_TEST_VSS=1`, `AAM_TEST_RCLONE`, `AAM_TEST_VSS_BASE`). It uses the real `snap.Manager{VSS: winsys.VSS{}}`, the real store ledger, real rclone, local folders as the two destinations. Built on the dev PC (windows/amd64, CGO off), run on the box as SYSTEM through temporary scheduled tasks, everything under the lab folder `pipe_vss` on E:. Production folder, service and other lab folders were not touched.

## Results

| # | Case | Result | Evidence |
|---|------|--------|----------|
| 1 | Clean run, year mode | PASS | Row SUCCESS, rclone exit 0, 4 files copied, quick check Pass, one snapshot made and `released` in the ledger, gone from Windows. Read path `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy60\...\src`. S6 guards PASS (TARGET, G1), source serial read. |
| 2 | File held open exclusively by another process (a separate PowerShell, share mode none) | PASS | Live read of the file fails ("used by another process"); the destination holds the full content (read from the snapshot). Row SUCCESS, no rerun, no skipped files, quick check Pass. |
| 3 | File changed and a new file created on the live drive after the snapshot | PASS | Destination has the snapshot's `v1`, no `late_new.txt`, quick check Pass, row SUCCESS. The next night copies the live version. |
| 4 | Check night: full check and repair on the same snapshot, one destination file damaged first (same size and time) | PASS | `full_check` ran: compared 2, different 1, result `repaired`, repaired_paths 1; `check`, `copy --ignore-times --backup-dir` and recheck all read the snapshot path; destination file restored; row SUCCESS; both nights' snapshots deleted. (First attempt failed only because my test reused one boot id for two runners in one trace folder; fixed in the test.) |
| 5 | Path over 260 characters (source and destination) and a Malayalam file name | PASS | Both copied byte-exact, quick check Pass, row SUCCESS. |
| 6a | Source in a deep folder (`d1\d2\d3\d4\Accounts Data`) | PASS | Row SUCCESS, files copied, snapshot gone. |
| 6b | Source reached through a junction | PASS | Row SUCCESS, files copied, snapshot gone (the lease resolves the junction to the real folder). |
| 6c | Source at the volume root (trailing backslash read path) | PARTIAL, FINDING | Not run through the pipeline: it would sync the whole drive, including other people's folders. Parts tested on the real snapshot root `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\`: Acquire keeps the trailing backslash; `FirstRegularFile` OK; `ProbeReadable` OK (a file made after the snapshot reports `not_found`); `Mtimes` OK; **rclone `lsf` of the root fails: exit 3, "directory not found"**, with the exact read path, without the backslash and with `\.`. The same rclone lists a child folder of the root fine (`...\aam_lab`). See finding 1. |
| 7 | Snapshot deleted (by its ID) while rclone was running (4 x 1 MiB at `--bwlimit 100k`, deleted 6 s after the sync started) | RECORDED | rclone sync exited 1 after copying one file (1032192 bytes). S7b: rerun not allowed, condition `snapshot_gone` (`snapshot_in_use=true still_exists=false`), all other conditions OK. Pass reason `snapshot_lost`. Final row **FAILED**, reason `fault`, fault code `AAM-SRC-01`. No rerun, no quick check. Ledger row `released`, nothing of ours left in Windows. Run took 19 s. |
| 8 | Start-up cleanup: killed run leaves a recorded snapshot; a hand-made unrecorded snapshot | PASS | The test process (child, running a slow sync) was killed mid-run; its snapshot persisted and its ledger row was open. `StartupSnapshotCleanup` (trace S3, occ `startup`) deleted it by its recorded ID. A snapshot made by hand with no record, plus an old intent covering its time, was reported in the trace as `unrecorded_suspects_not_deleted`, was still listed in Windows afterwards, and was then deleted by the test by its ID. (The suspect report needs an old unfinished intent for the volume and time; the manager's stale limit was set to 2 s in the test instead of the 10 min default.) |

## Findings

1. rclone 1.76.0 cannot read the root of a VSS device path (`\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\`): "directory not found", exit 3, in every spelling tried. Any folder below the root works. Effect on the product: a source configured as a whole drive root (`E:\`, `whole_drive` mode) would give an rclone failure in the sync, although Acquire, the guards and the measure walk work. FY mode with the folder `E:\FY26-27` is a child path and is fine (the pipeline passes `ReadPath` + folder). Not run through the pipeline here (see 6c). Code that builds the sync source: `v2/internal/core/runner/pipeline_pass.go` (`readSrc`, `rclone.TransferArgs.Src`, about line 392); the trailing-backslash rule is in `v2/internal/core/runner/snapshot.go` (`ReadPath` comment) and `v2/internal/core/snap/snap.go` (`ReadPath` field comment, line 188). A possible way out, not tried: reading the root through a directory link to the shadow device, or listing the root children separately. To be decided by the owner.
2. No other product bug found. The Go readers (guard walk, `Mtimes`, `ProbeReadable`, `Lstat`/`filepath.Dir` in the measure walk) and rclone `sync`, `check`, `copy` all work on snapshot paths, including paths over 260 characters and Malayalam names.
3. Case 7 outcome for the owner: a lost snapshot gives a FAILED pass (AAM-SRC-01), not a rerun and not a read from the live drive.

## Follow-up: reading a whole-drive root from a snapshot (finding 1)

Done the same day under `E:\aam_lab\pipe_root`, as SYSTEM, on a small lab volume made for it: a 1 GB expandable VHD (diskpart), NTFS, given a free letter (Q:), snapshotted with `Win32_ShadowCopy.Create` (ClientAccessible), then detached and deleted. No real drive was synced. Content: plain files, a Malayalam name, a path of 328 characters ending in a Malayalam name, a file held open with no sharing by another process, and a directory symlink and a junction inside the volume.

Each spelling of the snapshot root (device `HarddiskVolumeShadowCopy81`) was tried with `rclone lsf -R --skip-links`, `rclone sync --skip-links --create-empty-src-dirs --ignore-case` (System Volume Information and $RECYCLE.BIN excluded) and `rclone check --one-way --files-from-raw`:

| Candidate | Path given to rclone | lsf / sync / check |
|---|---|---|
| A, device root (today's product) | `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy81\` | exit 3 / 3 / 3, "directory not found" |
| B1 | `\\.\GLOBALROOT\Device\HarddiskVolumeShadowCopy81\` (rclone turns it into `\\?\UNC\.\...`) | 3 / 3 / 3 |
| B2 | `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy81\.\` | 3 / 3 / 3 |
| B3, DOS device name | `DefineDosDevice(DDD_RAW_TARGET_PATH, "AAMSNAPTEST1", "\Device\HarddiskVolumeShadowCopy81")`, read as `\\?\AAMSNAPTEST1\` | 0 / 0 / 0 |
| B4 | the same name as `\\.\AAMSNAPTEST1\` (rclone turns it into `\\?\UNC\.\...`) | 3 / 3 / 3 |
| C, directory symlink | `mklink /d E:\aam_lab\pipe_root\links\snap1 \\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy81\`, read as `...\snap1` and `...\snap1\` | 0 / 0 / 0 |

With B3 and C the sync copied the snapshot's version of a file changed on the live drive after the snapshot, the held file's full content, the Malayalam name and the 328-character path (351 characters at the destination). Neither the inner symlink nor the inner junction was listed or copied. A second run compared `rclone lsf -R` of a folder through the device path and through the DOS device name, with `--skip-links` and with `--links`: the output was identical, so the name does not change how rclone treats links inside the snapshot. The `--files-from-raw` check of a list written without a BOM (a.txt, a sub-folder file, the Malayalam name) gave "3 matching files, 0 differences". The first run's list was written by PowerShell with a BOM and matched only 3 of 4 lines, so that run is not evidence. Removing the name (`DDD_REMOVE_DEFINITION | DDD_EXACT_MATCH_ON_REMOVE`, with the exact target) worked. Removing it again failed with error 2 (ERROR_FILE_NOT_FOUND). An exact-match removal with a different target also failed with error 2 and left the name in place. The snapshot stayed readable through its device path after the name was gone. Removing the symlink with `rmdir` (the link itself) also left the snapshot readable. The live-drive checks in both scripts were void: a PowerShell variable clash (`$r`/`$R` are one variable) replaced the drive root. The live drive is checked in the Go test below.

**Chosen: B3, a DOS device name per snapshot.**
- It leaves nothing in the file system, so removing it cannot delete through anything.
- It needs no folder under the data root, no `paths` change, no app wiring and no ledger migration. The name `AAMSNAP_<GUID>` is derived from the recorded snapshot ID, and the exact-match target `\Device\HarddiskVolumeShadowCopyN` comes from the recorded device path (P151: only what the program recorded is removed).
- The service runs as LocalSystem, so the name is in the global namespace. It survives a killed process until it is removed or the machine restarts. After a restart, removing it again is harmless (not defined counts as success).

The symlink (C) worked as well, but it would need a program-owned folder, an app wiring change, and a guarded removal of a file-system reparse point.

Product change: `winsys.Snapshots` gained `AliasSnapshot` and `UnaliasSnapshot` (`v2/internal/winsys/snapshot_alias.go`, `dosdevice_windows.go`). `snap.Manager` names the snapshot right after its ID is recorded. `Lease.ReadPath` is now `\\?\AAMSNAP_<GUID>\` for a whole-drive root and `\\?\AAMSNAP_<GUID>\<folder>` for a folder. On every delete path (Release, start-up cleanup, unusable or wrong-volume snapshot) the order is: remove the name, delete the snapshot, then mark the row. If the name cannot be made, the attempt fails: the snapshot is deleted, one retry follows, then the run reads from the drive. If the name cannot be removed, the snapshot and its row stay for the next cleanup. Runner and audit needed no change: they read `ReadPath`.

Re-run on the box: see the results table below.

## Box end state

Our folder and our scheduled tasks removed; `vssadmin list shadows` (run as SYSTEM) listed no shadow copies at all and none of the 20 snapshot IDs this work recorded; all our rows were `deleted`. Service `AamBackup` was Running before and after. Other lab folders were left as they were.
