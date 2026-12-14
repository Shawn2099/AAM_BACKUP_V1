# Final tests before hand-over, 2026-12-14

Box: innoviztawinserver2016 (Server 2016, build 14393, PowerShell 5.1). Build under test: 2.1.1, commit 53ac7b74. No product code was changed and the box got no new build. Run as is; failures are recorded, not fixed.
Evidence on the box: `C:\aam_trial_evidence\final_tests_20261214_1300\` (not committed). Tools: `tools/trial/final_tests/`.
Config hash `8CB01C78...8633` at start and at end (equal). Defender exclusions at the end equal the start (`rclone.exe`, `robocopy.exe`).

## Gate impact and lasting changes (read first)

- Night 1 of P293 is tonight. The box goes into it with 3 open problems (a critical DEL-01 on each target, and AAM-AUD-01 on the NAS) and three mails that the tests caused (2 CRITICAL, 1 ACTION). DEL-01 cannot close before the 15 Dec night run (tonight's run has the same night key). So night 1 will not read clean by status. The coordinator decides how to count it.
- `C:\v2trial\random_churn.ps1` on the box is my edited copy (`-LiteralPath` to `-Path`; backup `C:\v2trial\random_churn.ps1.before_newitem_fix`). `AAMTrialChurn` is enabled again and runs it, so the nightly churn no longer crashes about 1 run in 4. This is a lasting change to the test environment. Coordinator to keep or revert.

## Result table

| # | Test | Result |
|---|------|--------|
| 1 | Restore (NAS, cloud, guard) | PASS, with 2 notes (N1, N2) |
| 2 | Defender real-time | PASS |
| 3a | Scale add (20,120 files, 1.03 GB, deep paths, Malayalam and Hindi names) | PASS |
| 3b | Scale delete (large-deletion guard DEL-01) | Behaves as designed (a notice, not a block). Differs from the brief (O1) |
| 4 | End state | NOT green: 3 open problems, each named below |

## 1 Restore

- Guard (answers typed on stdin, `YES` never sent). Four destinations inside the live source (`E:\v2trial_source\FY26-27\restore_here`, `E:\v2trial_source`, `E:\v2trial_source\FY26-27`, `E:\v2trial_source\..\v2trial_source\FY26-27\x`) were refused: "Do not restore into the live data folder. Live files can be lost." A network path got "Type a folder on the main server ... Do not use a network path." After 5 wrong answers: "Too many wrong answers. AAM Backup restored nothing." (exit 1). `q` gives "Cancelled." (exit 0).
- Whole FY26-27 from NAS: exit 0, 8.9 s, 293 files, 0.08 GB. Compare with the source by SHA256: 291 same, 2 different, 1 missing, 0 extra.
- Whole FY26-27 from cloud: exit 0, 19.8 s, 293 files. 293 same, 0 different, 1 missing, 0 extra.
- Missing in both: `Varghese Hardware\Audit\~$Final Accounts 2026-27.xlsx`. It is an Office lock file, excluded by design.
- Single file (by hand with rclone, P214): NAS 0.2 s, cloud 0.8 s, hash equal. Subfolder `Joseph Bakers` (29 files): NAS 0.8 s, cloud 2.8 s, 29 of 29 equal.
- Source, NAS and cloud were not changed by the restore. Restore folder `E:\restore_test_1245` was left in place (scratch).

N1 (NAS lag on same-size-same-time edits). The 2 NAS differences are churn edits that keep size and modtime (`Sreeja Boutique\...\05_Bank_Statements_2026-27.xlsx`, `Nair Textiles (P) Ltd\...\03_Income_Tax_2026-27.csv`). Normal transfer compares size and modtime, so the NAS run (id 2) missed them. The cloud run (id 1) was a check night (Monday counted), did a full check and `repair.txt` lists exactly these two files. By design: weekly full check, NAS on Saturday night. Proof: a "Verify Now" (weekly_audit) of the NAS at 13:44 found 1 difference, the Sreeja file (NAS hash FE3FF6C7..., source A4419A27...). The Nair file no longer exists in the source (later churn removed it, and the NAS followed). Cloud Verify Now: VERIFIED, 0 differences. The brief said "restore one file or folder": the product restores a whole FY only (P214), so those two were done by hand.

N2. Verify Now only reports (AUDIT_FAILED, AAM-AUD-01, mail "The weekly check found differences", SENT). It does not repair. The repair belongs to the next full check of a backup (NAS: Saturday).

## 2 Defender

State: real-time ON, engine 4.10.14393.4651, signatures 13-12-2026, no threat detections. Exclusions: processes `rclone.exe`, `robocopy.exe`; no exclusion for the source path or for aam.exe.
Each batch: 3 `random_churn.ps1` seeds plus 50 generated files (docx, xlsx, pdf, zip, exe and dll look-alikes with an MZ header and harmless content).

| Batch | Files made | NAS run | Cloud run |
|---|---|---|---|
| A2, `rclone.exe` exclusion on | 50, 11.5 MB, 5.4 s | row 5: 9 s, 81 files, 19.7 MB | row 6: 15 s, 116 files, 29 MB |
| B2, client-like (exclusion removed, restored after) | 50, 12.4 MB, 6.0 s | row 7: 9 s, 73 files, 19.5 MB | row 8: 14 s, 96 files, 24.9 MB |

All SUCCESS. Defender Operational events since each batch start: 0. Hits naming aam.exe or rclone.exe: 0. Threat detections: 0. Removing the exclusion did not slow the runs. rclone peak WS 49 MB (NAS) and 207 MB (cloud). The exclusion was restored in try/finally and verified. Rows 3 and 4 (first, invalid attempt where `aam run` only queued) are kept as an extra point: NAS 14 s, cloud 19 s, SUCCESS.

## 3 Scale

Source added: `FY26-27\ScaleTest`, 20,120 files, 1033.5 MB (20 x 50 MB, 20,000 small files in 200 folders, 5 deep chains of 8 long-named levels; longest folder path 472 characters; names in ASCII, Malayalam and Hindi). Generation 211 s.

| | NAS (row 9) | Cloud (row 10) |
|---|---|---|
| Result | SUCCESS | SUCCESS |
| Run time (DB started to ended) | 309 s | 775 s (transfer 9 m 27 s at about 75 KiB/s) |
| Files, bytes | 20,120, 1,083,680,590 | 20,120, 1,083,680,590 |
| Errors, deletions | 0, 0 | 0, 0 |
| aam peak WS | 120 MB (private 147 MB) | 49 MB |
| rclone peak WS | 199 MB | 499 MB (private 518 MB) |
| MsMpEng CPU during run | about 17.6 s | about 54.3 s |

Dashboard probe during both runs (234 iterations of 3 GETs, all HTTP 200, 0 errors): login 0.59 s; `/health` avg 11 ms, p95 24 ms; `/status` avg 16 ms, p95 31 ms, max 45 ms; `/runs` avg 9 ms, p95 22 ms. Independent check with rclone: NAS `check --download` 20,120 equal, 0 differ (97 s); cloud MD5 20,120 equal, 0 differ (5 s). This includes the deep paths over 260 characters and the Unicode names. NAS side grew about 1.1 GB (dev PC C: 16.5 to 15.4 GB). Cloud cost is cents (versioned, noncurrent copies deleted after 92 days).

### Deletion (DEL-01)

At 13:35 `ScaleTest` and the four `DefenderTest_*` folders were deleted from the source (20,649 to 332 files). Then Run Backup Now, NAS then cloud.

- NAS row 11: status SUCCESS in 38 s. Log: WARN "large deletion", files 20,317, limit 500. 20,317 files were removed from the NAS copy in that same run (they went to `_versions`: `C:\AAM_NAS\v2trial\_versions` now holds 20,524 files, 1435.8 MB, which includes older versions from earlier churn). Nothing was blocked and nothing asked.
- Incident `deletion:nas:FY26-27:AAM-DEL-01:2026-12-14`, critical, opened 13:36:36. Mail `[AAM Backup CRITICAL] AAM Trial - Many files were deleted from the backup (NAS)` SENT 13:36:41, 1 send.
- Cloud row 12: SUCCESS, 215 s, same warning (20,317), same incident type, mail for cloud SENT 13:40:21.
- Dashboard `/status`: headline "AAM Backup does not copy your new files", card "Many files were deleted from the backup (NAS)" with count, limit, top folders (ScaleTest 20,120 and the four Defender folders), "Is your data at risk? No, not yet", the 90-day (NAS) and 92-day (cloud) retention text, steps, Fault Code AAM-DEL-01, and a Close button. `aam status`: "Am I protected? No. You must do something."
- Product path to finish: the Close button (`POST /actions/close`) for both items. Close only hides. After rows 13 and 14 I read `/status` again (`dash\after_runs_status.txt`): both DEL-01 cards were back ("Needs Your Action (3)": NAS DEL-01, cloud DEL-01, NAS weekly check), as the page text says they would be. I ran a backup of each (rows 13 and 14, both SUCCESS, `no_changes`); the incidents stayed open (`closed_at` empty) and `aam status` still shows them. There is no approve step and no decision for this fault.
- By code (`closeDeletionNotices`, P255(3)) the notice closes, with one RESOLVED mail, only on a later night's run. That is the night of 15 Dec, so the RESOLVED mail was not seen in this session.

O1. The brief expected DEL-01 to "block or ask". The product (ARCHITECTURE section 9, P43/P45/P164/P286) applies deletions in the same run and sends a notice. This is not a bug against the documents. If the owner wants a block, that is a new decision. Recorded as it happened.

## 4 End state (13:46)

- Source 341 files, 93.3 MB (back to normal size; it also holds churn changes made during the tests). No rclone or probe process is left running; the service is Running.
- NAS and cloud match the source except one file on the NAS (the same-size edit, N1). Cloud Verify Now VERIFIED.
- `aam status`: next backups 21:45 (cloud) and 21:46 (NAS). Schedule was never changed. Open problems left: cloud 1 (DEL-01), NAS 2 (DEL-01 and AAM-AUD-01 of N1). Why: DEL-01 closes only by a later night's run (above). AAM-AUD-01 stays until the NAS full check repairs the file (Saturday night), or until the next Verify Now is clean. I did not close, repair or change anything to hide them (owner rule).
- Task `AAMTrialChurn`: I disabled it myself at 12:44:44 (my log `churn_task.txt`: before Ready, after Disabled). The Task Scheduler history log is off, so there is no event. Its last run was 10:45:15, result 0. It was Ready at the start; enabled again 13:45:59 (next run 16:31). `AAMTrialManifest` and `AAMTrialDoctor` are Ready.
- All tests ended before 14:00. No run is active before 21:45.

## Problems and root causes

1. Test tool bug (not product): `tools/trial/random_churn.ps1` used `New-Item -LiteralPath`, which Windows PowerShell 5.1 does not have. About 1 run in 4 crashed (seed 101) when it picked a new folder. Changed to `-Path` (backup on the box: `C:\v2trial\random_churn.ps1.before_newitem_fix`). This is in the tool only; the coordinator may revert it.
2. Test scripts: PowerShell alias `lp`, read-only `$Home` and a variable clash cost time. All were only in my scripts. `ft_scale_run.ps1` hung once after its last log line (cause unproven, in the script's JSON step; removed).
3. `aam run backup` only queues a row (picked up in 36 to 60 s). Timing must come from DB rows. Normal behaviour.
4. REPORTED BUG (not fixed): after DEL-01 the dashboard headline is wrong. `/status` says "AAM Backup does not copy your new files" and `aam status` says "Am I protected? No. You must do something." Rows 11 to 14 are all SUCCESS, the deletions were applied, new files are copied, and the card's own Step 1 says "If they did, do nothing." Mechanism (`v2/internal/web/dashboard.go`): the open incident makes the current FY row red (`ByIncident`), so `GetsNew` is false and `anyCurrentRed` is true, and the headline switch picks `headNoCopy` (about line 208). Evidence: `dash\after_del_status.txt`, `dash\after_runs_status.txt`, `scale\after_close_aam_status.txt`, runs 11 to 14, incidents `deletion:nas|cloud:FY26-27:AAM-DEL-01:2026-12-14`. A DEL-01 notice that needs no action therefore reads as a failure to copy.
5. Observations, no defect proven: N1, N2, O1. There is no approve step for a large deletion; Close hides the item only and it returns after the next backup.
