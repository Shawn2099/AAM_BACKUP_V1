# Random churn and NAS compare (trial box)

## What runs where and when
| Where | Task | When (IST) | Script |
|---|---|---|---|
| Trial box (SYSTEM) | AAMTrialChurn | 10:30, 13:30, 16:30, 19:30 daily, each with random delay up to 30 min | C:\v2trial\random_churn.ps1 |
| Trial box (SYSTEM) | AAMTrialManifest | 21:40 daily (after last churn, before the 21:45/21:46 backups) | C:\v2trial\source_manifest.ps1 |
| Dev PC (current user) | AAMTrialCompare | 07:30 daily | tools\trial\compare_nas.ps1 |

Backups: cloud 21:45, NAS 21:46. Nothing is done on the box 21:30-23:30.

## What the churn does
Only in the ACTIVE financial-year folder (Indian FY, April-March; FY26-27 = 1 Apr 2026 - 31 Mar 2027). Closed FY folders are never touched.
Each run: add 3-15 files (some in a new office-style subfolder), replace 1-6, append to 1-4, rename 0-3, move 0-2,
delete 0-5, rarely delete a small folder (1 in 10) or rename a folder (1 in 7). Odd names (spaces, dots, long, Malayalam/Hindi) are included.
About 1 run in 12 does a "same-size-same-time edit" (content changes, size and LastWriteTime kept). AAM may miss it by design; it is logged as `SAME-SIZE-SAME-TIME-EDIT`.

Bounds:
- **Total size of the active FY folder: 100 MB cap.** Above ~85 MB a run adds only 3 small files and prefers deleting churn-created files.
- File sizes mostly 1-500 KB, rare files up to 5 MB; one day's adds stay under 12 MB; appends up to 100 KB.
- File count never below 200; above 900 the run prefers deletes.
- Under 15 deletions per day in total (the large-deletion alert limit is max(20, 10%), capped at 500).
- If the folder is already above the cap, the churn does not grow it, but it cannot shrink it much with 14 deletes a day.

## Logs
- Box: C:\v2trial\random_churn.log (one line per action: time, seed, action, path, bytes; one SUMMARY line per run; ERROR lines on failure, exit code 1)
- Box: C:\v2trial\random_churn_state.json (today's delete count, files created today)
- Box: C:\v2trial\manifests\source_<date>.csv and manifest.log
- Dev PC: C:\aam_trial_evidence\nas_compare\compare_<date>.txt

## Replay a seed
The seed is in every log line (`seed=123`). Replay on a copy of the starting tree:
`powershell -File C:\v2trial\random_churn.ps1 -Seed 123`. Same decisions are made if the tree and clock-dependent names are the same.

## Read a compare
The last line is PASS or FAIL. The file lists counts (source, NAS, identical), files only in source (S), only on NAS (N),
different hash (D), and explained same-size-same-time edits (E, not a FAIL). The manifest is taken at 21:40; files added later
are not in it. The default compare date is yesterday. Manual: `.\compare_nas.ps1 -Date 2026-12-13 -Suffix _manual`.

## Stop
On the box: `Disable-ScheduledTask AAMTrialChurn; Disable-ScheduledTask AAMTrialManifest`.
Dev PC: `Disable-ScheduledTask AAMTrialCompare`.

## Back to the old fixed churn
On the box: `Unregister-ScheduledTask AAMTrialManifest -Confirm:$false`, then run register_churn_task.ps1 (it re-points AAMTrialChurn at
C:\v2trial\daily_change.ps1, 11:00 and 16:00). daily_change.ps1 stays in the repo.

## Deploy
Copy random_churn.ps1 and source_manifest.ps1 to C:\v2trial, run register_random_churn.ps1 elevated on the box.

## 2026-12-14 trim
Owner approved. The FY26-27 source folder was 356.2 MB / 289 files, above the 100 MB cap. At 00:23 box time (outside the backup window) 5 files of 22-48 MB (3 zip, 2 pdf; 176 MB) were deleted and 89 jpg/pdf files were cut to 300 KB (jpg) or 500 KB (pdf), same names. After: 76.6 MB (80,310,924 bytes) / 284 files. Only 5 deletions (guard limit is max(20, 10% of about 289) = 28, cap 500), so no large-deletion alert is expected. Done in one day, no plan over several days needed. Shrunk jpg/pdf files are truncated, so they are no longer valid images/documents (fine for backup tests). Log on the box: C:\v2trial\trim_2026-12-14.log. NAS copy not touched.
