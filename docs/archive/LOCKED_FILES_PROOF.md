# Locked and denied source files - what really happens

Tested 2026-12-03 with the real rclone v1.76.0, the program's own transfer flags, log reader and classifier. Destination was a local folder, **not** a real NAS or bucket. "NAS" and "Cloud" below mean the NAS and cloud flag sets.

**Superseded 2026-12-04.** The tables below are the first run, made before the skip rerun (P70). The test was rewritten to drive the real pass (first sync, source probe, rerun with an exclude list, `ClassifyPass`) on the live drive. Exclusively opened and byte-range-locked files now end SKIPPED_FILES with the files named, and other edits, new files and deletions are applied, with the NAS and the cloud flags. ACL deny is no longer tested: the service reads with backup privilege (F6). On the NAS flags the older copy of a skipped file still leaves the live folder for `_versions`; P70 accepts that.

Test: `v2/internal/rclone/locked_proof_windows_test.go` (runs only when `AAM_TEST_RCLONE` is set; the description here is of the first version, which **failed** on purpose). Each case: one good backup, then edit a file, add a file, delete another file, then lock or deny and back up again.

## Results of the first run

The run hit its 9 minute time limit, so three cloud cases are missing.

| Case | Flags | Program says | Older copy of the held file in the live copy | Other edits copied | Ordinary deletion applied |
|---|---|---|---|---|---|
| Open, but shared for reading | NAS | SUCCESS | updated | yes | yes |
| Opened exclusively | NAS | PARTIAL | **gone** | yes | **no** |
| Part of file locked (database style) | NAS | PARTIAL | **gone** | yes | **no** |
| Read permission denied | NAS | PARTIAL | **gone** | yes | **no** |
| Folder cannot be listed | NAS | PARTIAL | kept | yes | **no** |
| Open, but shared for reading | Cloud | SUCCESS | updated | yes | yes |
| Opened exclusively | Cloud | PARTIAL | kept | yes | **no** |
| Part of file locked | Cloud | not finished | | | |
| Read denied, folder denied | Cloud | not reached | | | |

A new file that was locked or denied was never copied.

## Findings

**P1 - NAS: a file that cannot be read drops out of the live copy.**
The NAS flags keep old versions by moving the existing copy aside (`--backup-dir`). The older copy left the live folder and the new one could not be read.
- Likely it was moved to `_versions`. A second run is recording this; **not yet confirmed**.
- If so: `_versions` is purged after 90 days. A file that stays locked that long would then have **no NAS copy at all**.
- The user restoring from the live NAS folder would not find the file.

**P2 - "Completed except open files" never happens in a normal backup.**
When any file fails, rclone also logs "not deleting files as there were IO errors". The classifier counts those lines as non-locked errors, so the result is PARTIAL, not LOCKED_FILES. The saved sample log `test_support/rclone_logs/locked_file_exit1.jsonl` has the same lines. The existing unit test uses a simpler log without them, so it passes.
- One file open every night means that target **never has a good backup**.
- The 7-night "always open" alert depends on the locked list, which is still recorded; whether it fires on PARTIAL runs is not tested.
- The after-backup verification is skipped for PARTIAL runs.

**P3 - While any file is unreadable, no deletions are applied.**
Safe for data, but the copies drift from the source and the weekly audit may report differences.

**P4 - An open file shared for reading is copied and reported SUCCESS.**
Whether such a copy is usable (half-written database) is not tested.

## Correction of earlier statements

On 2026-12-03 it was said, from reading the code, that a run with only open files counts as good and that the old year can retire without those files. The test shows the opposite: such a run is PARTIAL, so the old year would **not** retire.

## Related, from earlier work

A file locked during the weekly audit gives an audit failure (decision log D-240).

## Not tested

Real NAS share, real bucket, the service account with backup privilege (it may read permission-denied files; spike SPK-11), real Tally or database software, the full nightly flow with verification and alerts.

## Expected behaviour (to be built, not built now)

1. The older copy of an unreadable file **stays in the live copy** on both targets.
2. Everything else is copied, and ordinary deletions are still handled where it is safe.
3. The run is shown as "completed except these files", with names.
4. The user is told when a file has been unreadable for several nights.
5. In April the old year is not retired while files are missing (see below).
6. VSS stays out of scope. A file that is never closed is never backed up, and the program must say so plainly.
