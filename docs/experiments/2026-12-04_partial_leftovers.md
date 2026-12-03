# NAS partial leftovers after a killed sync (2026-12-04)

Development PC, local folders only, rclone v1.76.0 (`v2\third_party\rclone\v1.76.0\rclone.exe`). The trial box was not touched.

## The bug (trial box, lane L00d)

Night 2 (lab date 2026-12-31): a simulated power cut killed aam.exe and rclone during the NAS transfer (S7a). rclone left `<name>.<8hex>.partial` files in NAS main. The restarted service ran the NAS pass again, and it ended PARTIAL (AAM-RUN-02, rclone exit 1) with these errors:

- `Couldn't move into backup dir: rename ...\main\FY26-27\...\Ledger Nov.pdf.e460d254.partial ...\_versions\2026-12-31_2325_FY26-27\...: The system cannot find the file specified.`, and the same for `LinkMgr.900.1cb17fce.partial`;
- `not deleting directories as there were IO errors`, `failed to delete 2 files`.

SIMULATION.md row 80 says a power cut must leave the next night good.

## Cause (confirmed)

1. **rclone v1.76 names partial files `<name>.<8 hex><suffix>`**, with the suffix `.partial` by default. `--partial-suffix` exists ("Add partial-suffix to temporary file name when --inplace is not used", default `.partial`).
2. **The 8 hex digits are deterministic per file.** Killing the same copy twice gave the same name (`a.bin.896cbb0e.partial` both times; on the second try the file was overwritten in place). After the source file's modification time changed, the name changed (`a.bin.8eec6884.partial`). Renaming the source root did not change it. So the fingerprint comes from the file (name, size, time), not from the run (`raw/partial_leftovers_partial_names.txt`, script `scripts/partial_names.ps1`).
3. **The rerun.** The NAS sync lists the destination at the start, and the stale partial is an extra file there. The sync then copies the same source file through the same partial name and renames that into place, so the stale file is gone. With `--delete-after`, the delete phase still tries to move the listed stale partial into `--backup-dir`, the rename fails with "cannot find the file", and rclone reports `failed to delete N files` and exit 1 (`raw/partial_leftovers_pl1.txt`):

   ```
   info  Ledger Nov.pdf Copied (new)
   error Ledger Nov.pdf.4e592267.partial Couldn't move into backup dir: rename ...\main\Ledger Nov.pdf.4e592267.partial ...\_versions\n2\Ledger Nov.pdf.4e592267.partial: The system cannot find the file specified.
   error not deleting directories as there were IO errors
   error Attempt 1/1 failed with 5 errors and: failed to delete 4 files
   ```

   The errors and the exit code are the same as on the trial box. The owner's theory is confirmed.
4. **The cloud is not affected.** An upload to GCS makes no partial objects, and the L00d cloud run was fine.

## Runs (`scripts/partial_leftovers.ps1`)

Each run builds a source with four 40 MB files (`Ledger Nov.pdf`, `Tally\Data\10000\LinkMgr.900`, `big3.bin`, `big4.bin`), a client file `real.partial` and `small.txt`. It starts the product's NAS sync argv (as `BuildTransfer`, KindSMB) with `--bwlimit 20M`, kills rclone once partial files exist, changes `small.txt`, and reruns the sync.

| Run | Partial suffix | Before the rerun | Rerun exit | Errors | `_versions` after the rerun | Raw |
|---|---|---|---|---|---|---|
| pl1 | default `.partial` | nothing | 1 | 8 move errors, `failed to delete 4 files` | `small.txt` | `raw/partial_leftovers_pl1.txt` |
| pl2 | `.aampartial` | nothing | 1 | same errors: the suffix alone does not fix it | `small.txt` | `raw/partial_leftovers_pl2.txt` |
| plB | `.aampartial` | `rclone delete main --include "*.{{[0-9a-f]{8}}}.aampartial"` (4 deleted) | **0** | none | `small.txt` only | `raw/partial_leftovers_plB.txt` |
| plC | `.partial` for the killed run, `.aampartial` for the rerun | nothing | **0** | none | `small.txt` and the 4 old `.partial` files | `raw/partial_leftovers_plC.txt` |

In all runs `real.partial` was backed up and stayed in main.

## Filter check

`rclone lsf -R --include "*.{{[0-9a-f]{8}}}.aampartial"` (rclone's `{{regexp}}` inside a glob) selected only `a.bin.896cbb0e.aampartial`, `sub/Ledger Nov.pdf.1e051f76.aampartial` and `.896cbb0e.aampartial`. It did not select `x.aampartial`, 7 or 9 hex digits, upper-case hex, a non-hex digit, `q.896cbb0e.aampartial.txt`, `v.896cbb0e.partial` or `real.partial`. `rclone delete` on a missing folder exits 3 ("directory not found").

## Fix

- `--partial-suffix .aampartial` on every NAS command that writes into a year folder: the sync (`BuildTransfer`) and the repair copy (`BuildRepair`). It is distinctive, so the cleanup cannot match a client's ordinary files. The cloud argv is unchanged.
- **Before each NAS sync**, after the guards pass (the marker proved the share is ours), the runner runs `rclone delete <year folder> --include "*.{{[0-9a-f]{8}}}.aampartial"` (`rclone.BuildPartialCleanup`, request step and log `partials`).
  - It is case-sensitive (no `--ignore-case`), deletes no folders and never touches `_versions`, which is outside the year folder in both modes.
  - Exit 3 means the folder does not exist yet: nothing to clean.
  - Any other failure is recorded, and the sync goes ahead and reports its own errors.
  - The result is in the S7a start data and in the row detail as `partial_cleanup` (`folder`, `exit`, `deleted`, up to 20 `paths`, `no_folder`, `error`), and in the service log ("removed partial files left by an interrupted run").
  - No new trace step: the harness's step list is fixed (S7a to S7f).
- **Why this design:** it uses rclone's own delete and filter (P81), it is one extra command, and it is provably limited to rclone's partial names. Hiding the partials with `--exclude` would leave stale files in main for ever, would hide client files of that name from the backup, and would need the same exclude on every check and restore.
- **Old `.partial` leftovers** from before the change are not deleted. As run plC shows, the next sync moves them into `_versions` once without error, and the `_versions` retention removes them later.
- **Cost:** one listing of the year folder on the NAS per pass, with a time limit of up to 60 minutes taken from the pass budget, like the size measurement.
- **Residual risk:** a client file literally named `<x>.<8 lowercase hex>.aampartial` would be deleted from the NAS and copied again every night, and once deleted at the source it would not reach `_versions`. Such a name is not expected.
- **Not covered by a scripted run:** a stale partial whose fingerprint no longer matches (the file changed after the kill) with no cleanup. From plC it would be moved into `_versions` without error (inferred). With the cleanup it is deleted, which the gated Go test covers (`big3.bin` gets a new time between the kill and the next night).
- **No cleanup before the rerun (S7c).** The rerun follows only an rclone that exited by itself (`Killed == ""`). When a transfer fails in the middle and rclone exits by itself, rclone removes its own partial file. This is proven with a byte-range lock at 20 MB of a 40 MB file: `NOTICE: big.bin.724ff0a7.aampartial: Removing partially written file on error`, exit 1, destination empty (`scripts/partial_midfail.ps1`, `raw/partial_leftovers_midfail.txt`).
- **The live-drive retry is cleaned again.** It goes through S6 and S7 again, and its cleanup has its own step and log, `live_retry_partials`, because rclone appends to an existing log file and would count the first cleanup's deletions twice.
- **A stop during the cleanup** ends the row ABANDONED with no sync, the same as a stop at the test write.

## Tests

- `internal/rclone/partials_test.go`: the pattern, the cleanup argv (no `--ignore-case`, `--rmdirs` or `--backup-dir`; NAS only), the suffix on the NAS sync and repair only, and reading the result (a deleted name outside the pattern is an error).
- `internal/core/runner/partials_test.go` (fake rclone, through the real runner):
  - on the NAS, the order is marker read, cleanup, transfer, and the cleanup uses the transfer's destination;
  - the cloud has no cleanup;
  - exit 3 is "no folder" and the pass is SUCCESS;
  - a failed cleanup still lets the sync run;
  - a stop during the cleanup gives ABANDONED with no transfer and a closed trace (also a case in `TestPipe_StopAtEachStep`);
  - the live-drive retry cleans again before its own sync, with its own log.
- `internal/core/runner/realrclone_partials_windows_test.go`, `TestRealRclone_KilledNASSyncNextNightClean`, gated on `AAM_TEST_RCLONE`, with the real rclone:
  - night 1 is a clean backup that includes `real.partial` and `Notes/x.deadbeef.partial`;
  - the product's NAS sync argv is killed with 4 partial files left, and the test asserts they exist;
  - `small.txt` changes and `big3.bin` gets a new time;
  - night 3 through the real runner is **SUCCESS**, with rclone exit 0, the cleanup deleting all 4 files, the quick check passing, no partial files anywhere, all files in main, and `_versions` holding only `small.txt`.
  - **With the cleanup disabled, the same test fails with PARTIAL/errors/AAM-RUN-02**, which is the trial-box failure, so the test is not vacuous.

Run: `AAM_TEST_RCLONE=...\rclone.exe go test ./internal/core/runner/ -run TestRealRclone -v`. All 7 TestRealRclone tests pass, the new one in 14 s.
