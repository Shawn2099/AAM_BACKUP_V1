# User-scenario tests on the real trial install (build 2.0.2)

Date: 2026-12-04, 22:55 to 23:46 IST. Box: `innoviztawinserver2016` (Server 2016, service AamBackup, home `C:\ProgramData\AAM`).
Source `E:\v2trial_source\FY26-27` (about 283 files), NAS `\\DESKTOP-N7II2M6\aam_nas\v2trial` (share path on the dev PC: `C:\AAM_NAS\v2trial`), cloud bucket prefix `v2trial`.
Only the product CLI (`aam run ...`, `aam status`, `aam doctor`) and normal file actions on the source were used. No code was fixed.

Evidence folder on the box: `C:\aam_trial_evidence\user_scenarios_20261204_2255\` (run-log copies `run_logs\*`, `weird_manifest.json`, `ver_nas.txt`, `crash_recovery.txt`, `status_out.txt`, `lg_out.txt`, `moved_list.txt`).
Run ids below are rows of `runs` in `aam.db`; run folders are `C:\ProgramData\AAM\run_logs\2026-12-04\<hhmm>_<job>_<target>_<fy>_<id>`.

## Verdict table

| # | Scenario | Verdict |
|---|----------|---------|
| 1 | Weekly and monthly report | PASS, with one wrong expectation (PDF is a mail attachment, not a file on disk) |
| 2 | Path over 260 characters | PASS (NAS and cloud) |
| 3 | Name ending in dot or space | PASS (P184 behaviour exactly as specified) |
| 4 | Exclusively locked, modified file | PASS (copied from the VSS snapshot, byte-equal) |
| 5 | Large deletion (35 of 283 files) | PASS on behaviour; ISSUE: the two AAM-DEL-01 incidents never close after the files return |
| 6 | Crash recovery | PASS on restart (301 s, event 7031 "2 time(s)"); startup sweep could not be exercised (no run was active) |
| 6b | Weird names (owner's added scenario) | ISSUE: 2 silent or mis-labelled outcomes, 2 name classes not backed up (see below) |
| 7 | Final state | PASS: no RUNNING or QUEUED rows, no ERROR or panic lines; doctor 31 PASS, 3 WARN, 0 FAIL |

## Issues, ranked

1. **NFC and NFD twins: one of the two files is silently not backed up (data-loss class, no mail, no skip record).**
   `café.txt` (U+00E9) and `café.txt` (e + U+0301) are two files on NTFS. Both targets copied only the NFD one (`Copied (new) 'WeirdNames/cafe\u0301.txt'`, both transfer logs) and the NFC one is on neither destination. Run ended SUCCESS or the same PARTIAL as the other errors, with nothing that names the missing file. Likely cause: rclone's default Unicode normalisation of names makes the two names collide, and the argv sets no `--no-unicode-normalization` (`v2/internal/rclone/argv.go:141-176`, `:310-320`). The check and audit compare through the same rclone listing, so the audit may not catch it either (not tested).
2. **Names with unpaired UTF-16 surrogates cannot be backed up and are reported as "locked".**
   Two files whose names contain a lone surrogate failed on both targets with `Failed to copy: failed to open source object: CreateFile ...` (rclone converts the name to UTF-8, the surrogate becomes U+FFFD, the open fails). The runner recorded them under `locked_count`/`locked_paths` (run 36 detail: `locked_count 1`, the other was counted as an error) instead of the P184 bad-name path, so no AAM-NAM-01 and no mail, the run is PARTIAL (AAM-RUN-02, WARNING incident, `sends 0`) and rclone then refused all deletions for the run (`not deleting files as there were IO errors`). Likely: `v2/internal/rclone/skiperrors.go:108-125` (`msgCopyOpenSource` is treated as a locked file) and `v2/internal/rclone/transport.go:93`. Realistic impact is low (such names are rare), but the classification is wrong and a persistent such file keeps every run PARTIAL and blocks deletions on that destination.
3. **Reserved device name `NUL` (via `\\?\`) fails on the NAS only.**
   NAS run 36: `partial file rename failed: CreateFile \\?\UNC\...\WeirdNames\NUL: Access is denied` (error 3 of 3). The cloud copied `WeirdNames/NUL`, so the destinations diverge and the NAS run is PARTIAL (AAM-RUN-02, no mail). `CON.txt`, `aux.doc`, `COM1.log` copied fine to both. Not an AAM-NAM-01 case today. Likely `v2/internal/core/runner/p159_oddnames*` / name classifier does not list device names.
4. **AAM-DEL-01 incidents stay open after the files are put back.**
   Scenario 5: after the 35 files returned and clean runs 34 (NAS) and 35 (cloud) copied them back, `incidents` `deletion:nas:FY26-27:AAM-DEL-01:2026-12-04` and the cloud one still have `closed_at NULL` (still open at 23:46, `aam status` shows "open incidents: 1" per destination). No RESOLVED mail was sent. P164 says "one mail when a fault starts, one when it is resolved". There is no deletion rule in `v2/internal/core/status/closes.go` (`good_run` is used for the RUN incidents). Needs a decision: either deletion incidents close after a clean following night, or P164 is intentionally not applied to DEL-01.
5. **Report PDFs are not stored on disk.** The brief expected files under `C:\ProgramData\AAM\reports`; that folder does not exist. `RenderPDF` output is only attached to the mail (`v2/internal/report/run.go:100-106`, `v2/internal/notify/report_mail.go:34-50`); the run folders for reports are empty. The attachment size and page count could therefore not be checked from the box. Probably intended; the runbook or a later archive step should say so. Also: the two report subjects both say "ATTENTION" on a fresh install (the periods Nov 2026 and 24-30 Nov have history from earlier tests), so I could not judge whether the content is right.
6. **ADS not backed up (informational).** A file with an alternate data stream copied its main stream only (expected for rclone); undocumented.
7. **Minor, informational.** `aam run` does not list `doctor` in `aam help`, but `aam doctor` works and is useful. `aam help` itself returns `Unknown command "help"`. `weekly_audit` after the weird-name runs ended `PENDING_BACKUP` (runs 38, 39), correct because the last backup was PARTIAL.

## Scenario 1: reports

Expected: `aam run weekly_report` and `aam run monthly_report` create run rows, a PDF, and a SENT report mail.
Observed: run 16 weekly_report SUCCESS 22:56:21-22:56:26, run 17 monthly_report SUCCESS 22:57:12-22:57:18. Notifications 18 `[AAM REPORT] AAM Trial - ATTENTION: Weekly backup report 2026-11-24..2026-11-30` SENT (audience reports), 20 `[AAM REPORT] AAM Trial - ATTENTION: Monthly backup report Nov 2026` SENT; app log `mail send ... SENT smtp_code 0 attempts 1`.
PDF: no file on disk (see issue 5), so size and pages were not read. Verdict: PASS for rows and mails; PDF check not possible; expectation corrected.
Evidence: notifications 18-21 in `aam.db`; run folders `2256_weekly_report_16`, `2257_monthly_report_17` (empty).

## Scenario 2: long path

Expected: a file whose full path exceeds 260 characters is copied to both destinations.
Observed: created (via `CreateFileW` with `\\?\`, .NET 4 in PowerShell 5.1 refuses `\\?\`) `...\FY26-27\LongPathTest\segment_long_folder_name_01..07_abcdefghij\long_path_file_scenario2.txt`, full path 340 characters. NAS run 22 (23:01:56, SUCCESS, 1 file) and cloud run 23 (23:03:04, SUCCESS, 1 file). Both `transfer.rclone.jsonl` contain `Copied (new)` with the full relative name; both `copied.txt` list it; the file is on the NAS (`\\?\C:\AAM_NAS\v2trial\FY26-27\LongPathTest\...\long_path_file_scenario2.txt`, 34 bytes). No mail. Windows long paths are enabled on this box (doctor `long_paths PASS`); the client server has them disabled (P167) and this scenario was not repeated in that state.
Verdict: PASS. Evidence: `run_logs\2301_backup_nas_FY26-27_22`, `run_logs\2303_backup_cloud_FY26-27_23`.

## Scenario 3: bad name

Expected: SKIPPED_FILES and one AAM-NAM-01 mail per year folder; after removal, resolved.
Observed: created `BadNameTest\badname_trailing_dot.` and `BadNameTest\badname_trailing_space ` (two files, same folder). NAS run 24 SKIPPED_FILES (23:05:17), notification 29 `[AAM ACTION] ... Some file or folder names cannot be backed up` SENT. Cloud run 25 SKIPPED_FILES, notification 31 same subject SUPPRESSED (one mail for the year folder, as P184). Incident `names:-:FY26-27:AAM-NAM-01` opened 23:05:30 with detail `count 2` and both paths. I moved both files to `C:\aam_scratch_moved\badname\moved_bad_1.txt`, `moved_bad_2.txt` (via `MoveFileW`, nothing deleted), ran NAS (run 26) and cloud (run 27): SUCCESS, notification 33 `[AAM RESOLVED] ... Some file or folder names cannot be backed up` SENT, incident closed 23:07:03 with `close_note renamed`.
Verdict: PASS.

## Scenario 4: locked file

Expected: a file held exclusively is copied from the VSS snapshot (SUCCESS, on destination).
Observed: `Daily Work\Client Notes.docx` was modified (line appended), then held with `File.Open(..., 'ReadWrite', 'None')` by a process started with `Win32_Process.Create` (a first attempt started from the ssh session was killed at logoff; its backup run 28/29 are therefore not a valid lock test, but harmless). Lock verified from outside: `ReadAllBytes` threw a sharing violation before and after the runs. NAS run 30 (23:10:48) and cloud run 31 (23:11:57): SUCCESS, 1 file transferred each, snapshot made and released (log `snapshot made ... AAMSNAP_...`). The NAS copy SHA-256 `D7D34371...EDF4` equals the hash taken before the lock. No mail. Lock released automatically 23:17:33.
Verdict: PASS. Evidence: `hold_state.txt`, `locked_hash.txt`, runs 30, 31.

## Scenario 5: large deletion

Expected: deletions applied, AAM-DEL-01 mail per destination, files in `_versions\<stamp>_FY26-27\`, healed after move-back.
Observed: 35 files moved to `C:\aam_scratch_moved\20261204_2312\` (283 total, 12.4 percent, limit 28). NAS run 32 (23:13:10) SUCCESS, `files_deleted 35`; notification 40 `[AAM CRITICAL] AAM Trial - Many files were deleted from the backup (NAS)` SENT 23:13:21. Cloud run 33 SUCCESS, `files_deleted 35`; notification 42 `... (cloud)` SENT 23:14:39. NAS `_versions\2026-12-04_2313_FY26-27` holds exactly 35 files. After moving the files back: NAS run 34 and cloud run 35 SUCCESS, `files_transferred 35`, no mail, no RESOLVED. Incidents `deletion:nas:...` and `deletion:cloud:...` remain open (issue 4). Mails in order: 2 CRITICAL (one per destination), nothing else.
Verdict: PASS for behaviour, ISSUE 4 for closure.

## Scenario 6: crash recovery

Expected: Windows recovery restarts after about 5 minutes; interrupted runs ABANDONED.
Observed (`crash_recovery.txt`): pid 2684 killed 23:39:45; SCM event 7031 "terminated unexpectedly. It has done this 2 time(s). ... Restart the service" in 300000 ms; `sc queryex` STOPPED at +5 s, RUNNING with pid 6396 at 23:44:45 (301 s). Log `startup step 1`, `service started version 2.0.2` at 23:44:45; `aam status` and doctor fine; no run row stuck (no RUNNING/QUEUED). The startup sweep itself was not exercised: no run was active at the kill (the brief required none), so there was nothing to mark ABANDONED. Run `aam doctor` right after: 31 PASS, 3 WARN (config overlap of cloud and nas windows, no database backup younger than 3 days, DHCP address), 0 FAIL.
Verdict: PASS (restart timing); sweep behaviour NOT TESTED.

## Scenario 6b: weird names (WeirdNames folder)

Setup: `WeirdNames\` created with `CreateFileW` and `\\?\` paths. A script bug (PowerShell variable `$b` shadowing `$B`) put the six "random junk" files next to the folder as `FY26-27\WeirdNames<bytes>...bin` instead of inside it; they were still backed up and moved away afterwards. Two junk names (`junk_2`, `junk_4`) were rejected by Windows (error 123) and never existed.
Runs: NAS 36 (23:19:12-23:19:34) PARTIAL AAM-RUN-02, 26 copied, 3 errors; cloud 37 (23:20:36-23:20:58) PARTIAL AAM-RUN-02, 27 copied, 2 errors. Audits 38, 39 PENDING_BACKUP. Mails: none (RUN-02 is a WARNING incident, `sends 0`; P201: caught by the morning check). No crash, no stuck run.
NAS byte equality was computed with a manifest of expected SHA-256 (`ver_nas.txt`); cloud results come from the run's transfer log (`Copied (new)` lines). Zero-byte file: shown MISSING by my script (PowerShell turns an empty array into null), but the log shows `Copied (new) WeirdNames/zero.bin` on both, so it is copied.

| Category | NAS | Cloud |
|----------|-----|-------|
| Arabic (2 names) | copied, byte-equal | copied |
| Hebrew plain | copied, byte-equal | copied |
| Hebrew with RLO and LRM | copied, byte-equal | copied |
| Malayalam, Hindi, Chinese, Japanese | copied, byte-equal | copied |
| Emoji (surrogate pair) | copied, byte-equal | copied |
| NFD name (e + U+0301) | copied, byte-equal | copied |
| NFC twin (U+00E9) | NOT copied, no report (issue 1) | NOT copied, no report |
| `% $ # & ' ; , ( ) [ ] { } ~ backtick ! @ ^ + =` | copied, byte-equal | copied |
| Leading space, double spaces | copied, byte-equal | copied |
| Name of 240 characters | copied, byte-equal | copied |
| Deep nesting (about 250 characters) | copied, byte-equal | copied |
| Zero-byte file | copied | copied |
| 50 MB random file | copied, byte-equal | copied |
| Alternate data stream | main stream copied, byte-equal; stream not (issue 6) | main stream copied |
| Read-only, hidden, system | copied, byte-equal | copied |
| Junction, directory symlink, file symlink pointing outside | not followed, nothing copied (`--skip-links`, `argv.go:142`) | not followed |
| Case twins in different subfolders (`TwinA\ReadMe.TXT`, `twinb\readme.txt`) | both copied, byte-equal | both copied |
| `CON.txt`, `aux.doc`, `COM1.log` | copied, byte-equal | copied |
| `NUL` | ERROR: access denied on partial rename (issue 3) | copied |
| Random junk names (4 valid ones, stored with BMP characters, spaces, digits) | copied, sha matches | copied |
| Names with unpaired surrogates (2) | ERROR as "locked" (issue 2) | ERROR as "locked" |

Cleanup: I removed only the link objects I had made (`rd` on the junction and the dir symlink, `del` on the file symlink; the target folder `C:\aam_scratch_junc_target` and its file were untouched), then moved the whole tree (30 files) and the 4 loose junk files to `C:\aam_scratch_moved\WeirdNames_<ts>\` (recorded in `weird_moved_dst.txt`). Backups afterwards: NAS run 40 SUCCESS (`files_deleted 26`), cloud run 41 SUCCESS (`files_deleted 27`), incidents `run_failed:*:AAM-RUN-02` closed with `good_run`, no large-deletion mail (below the 28-file limit). The source is clean again (284 files now against 283 before the weird-names run: one file difference not explained, likely the long-path file or the earlier locked-file edit counted differently).

## Scenario 7: final state

`aam status`: DB schema 5, cloud and NAS enabled, last run SUCCESS (manual), next due 2026-12-05 21:45 and 21:46, one open incident each (the DEL-01 ones). Open incidents in the db copy: the two `deletion:*:AAM-DEL-01` rows only. Runs by status: SUCCESS 30, VERIFIED 4, SKIPPED_FILES 2, PARTIAL 2, PENDING_BACKUP 2, AUDIT_FAILED 1 (run 5, an older audit that its incident already closed with `audit_ok`). App log ERROR or panic lines: none for 2026-12-04; WARN lines are the TLS handshakes from 10.10.151.53, the cloud/nas window overlap, two `config_field_ignored` (`source.mode`, `schema_version` from a web save), and the two `large deletion` lines.
Test files left on the box (all outside the source): `C:\aam_scratch_moved\badname\`, `C:\aam_scratch_moved\20261204_2312\`, `C:\aam_scratch_moved\WeirdNames_<ts>\`, `C:\aam_scratch_junc_target\`. In the source, `LongPathTest\...` (1 file) and the modified `Daily Work\Client Notes.docx` remain (an extra line was appended); the `BadNameTest` folder is empty.
