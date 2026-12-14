# A1: a file held open and grown in place fails the quick check (2026-12-04)

Finding A1 of `docs/reviews/2026-12-04_fable_plan.md` (sections 0 and 2.4). Branch `fix-a1-open-grown`.

## Result

- **Mechanism proven.** Inside a VSS snapshot, the folder entry of a file that a program holds open and has grown
  in place keeps the old size. The file itself, read through the same snapshot, has the new length. The sync
  copies the full new length and is right. The quick check (`rclone check --one-way --files-from-raw`) took the
  source size from the folder listing, so it saw the old size against the right copy, reported "sizes differ",
  and the pass ended `CHECK_FAILED AAM-CHK-01`.
- **Fix:** `--no-traverse` on the list check (`rclone.BuildCheckList`, `v2/internal/rclone/checkrepair.go`). rclone
  then looks up each listed file by itself and gets the size the copy saw. The hash comparison is unchanged, so a
  damaged copy still fails (`md5 differ`, AAM-CHK-01). No new behaviour (P217): the check compares the same
  files, only the source of the size changes. The same argv serves the repair's second check.
- **Test:** `TestProofOpenGrownFileQuickCheck` in `v2/internal/rclone/open_grown_proof_windows_test.go`
  (gated by `AAM_TEST_RCLONE`; snapshot mode also needs `AAM_TEST_VSS=1`, `AAM_TEST_VSS_BASE` and an elevated
  run). It fails at head and passes with the fix.

## Evidence from L20b night 1 (trial box, read only)

`C:\aam_sim\L20b\home\run_logs\2026-12-04\2300_backup_{nas_FY26-27_1,cloud_FY26-27_2}`:

- Source on `E:\aam_sim\L20b\source`. Transfer and check both read the same snapshot path, for example
  `\\?\AAMSNAP_270F5EB3-...\aam_sim\L20b\source\FY26-27` (NAS run). So the cause is not snapshot against live drive.
- Journal: `Company.900` seed 99,488 at lab 07:00:09; exclusive lock `h1` at 10:06; in-place write to 124,064 at
  17:25 (sha256 `58d43d3d…`); unlock at lab 09:45 the next day. `LinkMgr.900`: seed 111,809, grown to 148,673 at
  16:25, written in place again at 17:41.
- `transfer.rclone.jsonl`: `Copied (new)` size 124064 (`Company.900`) and 148673 (`LinkMgr.900`); stats
  `bytes` = `totalBytes` = 18,935,172, 139 transfers, 0 errors.
- `check.rclone.jsonl`: `sizes differ` for both files, `2 differences found`, `137 matching files`; `diff.txt`
  `* Tally/Data/10000/Company.900`, `* Tally/Data/10000/LinkMgr.900`. Same on the cloud stand-in (`F:`).
- The NAS copy `Company.900` (dev PC `C:\AAM_NAS\aam_sim_L20b\main\FY26-27\...`) is still 124,064 bytes. Night 2
  did not copy it again (no `_versions\2026-12-05_2300_FY26-27\...\Company.900`), so it is night 1's copy, and it is
  right.

## The proof (trial box, `C:\aam_lab_a1`, removed afterwards)

Rig: the product's pass pieces (`proofComposedPass` of `locked_proof_windows_test.go`: BuildTransfer, Tool.Run,
ParseRunEvidence, ClassifyPass) and the runner's S7d quick check (QuickPrecheck, BuildCheckList, Tool.Run,
ParseCombined, source.Mtimes, verify.DecideDaily). The snapshot is made with `winsys.VSS` and read through its
`\\?\AAMSNAP_<GUID>\` name, as `core/snap` does. The holder writes as the simulator's Tally does
(`sim/office` `tallyWrite`): exclusive handle, read the whole file, a 4 KB block in place, a tail appended, no
flush, the handle kept open. The seed is closed one minute before the holder opens it (as in the office, where it
is days old). Both destination flag sets (NAS and cloud) are run against local folders.

Raw outputs: `docs/experiments/raw/a1/`.

**At head** (`proof_snapshot_head.txt`), from the diagnostic file that no pass reads:

```
diag live, before the snapshot: folder listing size 99488 time 14:58:40.997
diag live, after the snapshot: folder listing size 99488 time 14:58:40.997
diag snapshot, listing: folder listing size 99488 time 14:58:40.997
diag snapshot, lookup: size 124064 time 14:59:42.682
diag snapshot, listing after the lookup: folder listing size 99488 time 14:58:40.997
```

| Case | smb / gcs at head | With the fix |
|---|---|---|
| `grown_open_copied` (L20b night 1: first copy of an open grown file) | **FAIL**: copied 124064, check `sizes differ`, CHECK_FAILED AAM-CHK-01 | pass |
| `grown_open_not_copied` (stage 1 night 6: a copy exists) | pass: nothing copied (`no_changes`), destination keeps 99,488 (P158) | same |
| `same_length_open_copied` | pass | pass |
| `grown_open_copy_damaged` (one byte of the copy changed) | CHECK_FAILED AAM-CHK-01 (`sizes differ` at head) | CHECK_FAILED AAM-CHK-01 (`md5 differ`) |
| `grown_open_copy_truncated` (copy cut to 99,488) | (added after the head run) | CHECK_FAILED AAM-CHK-01 |
| `grown_open_copy_deleted` (copy removed) | (added after the head run) | CHECK_FAILED AAM-CHK-01 |

`proof_snapshot_fix.txt` is the final run with the fix on the box (all 12 pass). The snapshot mode now fails at
once ("A1 not reproduced, nothing proven") unless the snapshot shows the stale entry (listing 99,488, lookup
124,064), so a pass with the fix cannot come from a rig that did not reproduce A1.

Live mode on the dev PC (`proof_live_head_devpc.txt` with head's `checkrepair.go`, `proof_live_fix_devpc.txt`
with the fix) gives the same verdicts both ways for all 14 cases, including `source_deleted_after_copy`: a copied
file deleted from the live source before the check still gets no entry (exit 0, `Uncompared` 1), so the runner's
R1-5 coverage rule and its `Vanished` excuse (`pipeline_check.go`) see it exactly as before.

Not tested: a real GCS bucket. Both flag sets ran against local folders. With `--no-traverse` rclone looks up each
listed object on the bucket instead of listing it; correct by rclone's design, but on a first-upload night with
many copied files it is one request per file. Worth one look on the next real-bucket run.

Two observations that bound the claim:

- **Live drive:** a folder listing is stale too, but rclone's own lookup or open of the file refreshes the entry
  (seen on the dev PC: `cmd dir` 1,000, `rclone lsjson <file>` 1,500, `cmd dir` again 1,500). So on the live drive
  the copy itself repairs the entry and the check passes even at head (live mode of the test). A snapshot is
  read-only, so nothing can refresh it there.
- **A file created seconds before the snapshot** was fresh in the snapshot (`proof_snapshot_head_new_seed.txt`,
  first rig: seed written just before the holder opened it, sequential writes; no failure). With a seed closed a
  minute earlier the entry stayed stale. The office case is the second one. The exact NTFS rule is not
  established; the test reproduces the L20b case.

## Why stage 1 night 6 was quiet (the counter-case)

Stage 1 evidence (`C:\AAM_NAS\aam_sim_L20_evidence`): on lab 12-09 Tally held all four files from 10:12 to 09:45
the next day; `Tran.900` grew 280,641 to 366,657, `Master.900` 186,708 to 198,996, `Company.900` and `LinkMgr.900`
kept their length. The judge of day 6 (`judge-day06-nas.json`) found all four destination copies "wrong content
(unchanged during the run)": the copies of the last close were kept. So the stale listing equalled the
destination (old size and time), the sync copied none of them, the quick check had nothing to compare (11 other
files), and nothing was reported. That is P158 (the backup holds the last save while the program keeps the file
open). L20b night 1 differs only in that no copy existed yet (first backup), so the file was copied, and the check
then compared the stale listing with the right copy. It would also happen on a later night when the destination
differs from the stale listing (the file was closed with a new size earlier and grown again before the run).
`grown_open_copied` and `grown_open_not_copied` are these two cases.

## Effect on the April final backup and year retirement

At head, yes, it could block it while the open, grown file is in the previous year's folder:

- A quick check that fails sets the pass to CHECK_FAILED: `v2/internal/core/runner/pipeline_pass.go:613`.
- The final-backup full comparison is only run for a SUCCESS pass: `v2/internal/core/fy/finalcheck.go:12-14`
  (`FinalCompareRequired`, called at `pipeline_pass.go:634`).
- Only SUCCESS retires a year: `v2/internal/core/status/status.go:108-109` (`RetiresYear`), checked in
  `v2/internal/core/runner/fystate.go:55`; with a clean full comparison: `fystate.go:92-93`, `fy/final.go:253-256`.
- At the deadline without a qualifying good run the year is held (AAM-FY-01): `v2/internal/core/maint/fyactions.go:162-164`,
  `fy/final.go:272-287`.

Each night the stale listing differs from the right copy, so the file is copied again and the check fails again
until the program closes the file. A Tally company of the old year left open through April would hold the old
year at the deadline. After 1 April staff do not use the old year's folder (P111), so it is unlikely, but P230
requires the rollover to be perfect.

With the fix the quick check passes, so the pass is SUCCESS and the final full comparison runs. That comparison
(`BuildFullCheck`, a folder listing of the whole year) still sees `*` for such a file; the repair copies it again
from the same snapshot and the second check (`BuildCheckList`, now `--no-traverse`, `pipeline_check.go:337`)
passes, so the comparison ends "repaired then clean", which counts as clean (`fy/final.go:248-252`,
`verify.FinalCompareClean`, `v2/internal/core/verify/checkdue.go:22-31`). This path is reasoned from the code, not
run in the proof. The same holds on a weekly check night: such a file is reported as repaired, not failed.

Residual (not changed here; beyond a bug fix): when the repair is refused (`verify.DecideRepair`,
`v2/internal/core/verify/fullcheck.go:68-82`: clock not confirmed, target marker, source errors, or over the
repair limit), the full check ends with differences left (`fullcheck.go:199-200`, `CheckFails`), the pass ends
CHECK_FAILED (`pipeline_pass.go:647-648`) and the old year is not retired that night. With the clock and marker
normal and one or two such files, the repair is allowed.

## Mail wording

The AAM-CHK-01 mail says "an unknown number of files" because notify does not pass `count` for this fault
(`v2/internal/notify/notify.go:448-452`; the fallback is `v2/internal/core/faults/faults.go:74`). The count is in the
row's `detail.verify.Failing`. The fix needs a few lines in notify (read the detail, set `count`), not one line, so
under the owner's rule of 2026-12-04 (do it only if it is a one-line change) it is left for a later small change.

## Cleanup on the trial box

`C:\aam_lab_a1` (rclone copy, test binaries, outputs) and `C:\Users\Public\ev*.ps1` removed. Each run made one
snapshot of `C:` and deleted it by ID; afterwards the box lists one shadow copy, the `E:` one that existed before
(`{0C71BFBF-...}`, 11:07). Nothing of L20b, the real install or the scale test was written, stopped or deleted.
