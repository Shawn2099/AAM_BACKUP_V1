# Real-bucket proofs of the core cloud path (INT-CLD-006), 2026-12-04

Test: `TestINT_CLD_006_RealBucketCorePath` in `v2/internal/cloud/gcs_proof_integration_test.go` (build tag
`integration`). It covers proofs 14 (the cloud check compares contents) and 17 (self-repair) of `ACCEPTANCE.md`
against the real bucket, plus the P174 rename behaviour and the A1 quick-check flag. It does not cover proof 7
(bucket versions kept 90 days); that stays a manual check (P206, RUNBOOK section 3).

## How to run

| Variable | Value |
|---|---|
| `AAM_TEST_GCS_KEY_FILE` | A service-account key file kept **outside the repository**. It comes from the owner, or from the trial box's old install (P145, P163). Never committed, printed, logged or pasted into chat. |
| `AAM_TEST_GCS_BUCKET` | `aam-backup-demo-innovizta` |
| `AAM_TEST_GCS_PREFIX` | Must start with `aam-v2-test` (the test refuses anything else), e.g. `aam-v2-test-proof-20261204`. |
| `AAM_TEST_RCLONE` | The pinned `v2\third_party\rclone\v1.76.0\rclone.exe` |

```powershell
cd v2
go test -tags integration -run TestINT_CLD ./internal/cloud/ -v -count=1   # INT-CLD-003, 004 and 006
```

Without the variables every test skips. Each run writes only under `<prefix>/proof-<UTC stamp>/`, purges that
sub-prefix at the end (also when a step fails, `t.Cleanup`) and checks that it is empty. The 14-night test's
`v2trial/` prefix is never touched. Upload per run is about 23 KB (7 files of 1.5 to 3 KB, plus the marker, one
tampered object and two repaired objects). Not after 21:45 on the dev PC (no Go builds or tests then).

## What it does

The steps use the product's own pieces in the runner's order (`core/runner` S7a, S7d, S7e), not hand-written
rclone commands: the target env from `cloud.GCS.Prepare`; `BuildMarkerWrite`/`BuildMarkerRead`;
`BuildTransfer` + `Tool.Run` + `ParseRunEvidence` + `ClassifyPass`; `CountDeletions`; `BuildCheckList`
(with `--no-traverse`, A1) + `ParseCombined` + `verify.DecideDaily`; `BuildFullCheck` + `verify.DecideRepair` +
`BuildRepair` + the second `BuildCheckList` + `verify.DecideFullCheck`. Only the out-of-band damage and the
object listings (`lsjson --hash`) call rclone directly, as an outside party would. The source is the live
folder (no snapshot). The FY folder `FY2025-26` holds 7 files with Malayalam, Japanese and accented names at two
levels.

1. Marker written and read back at the sub-prefix root; first sync copies every file; each object present with
   its size and an MD5; the quick check over the copied list passes.
2. One source file deleted, one renamed (to a Malayalam name); sync: SUCCESS, nothing uploaded, one `Renamed
   from` line, `CountDeletions` = 1 file and 1 rename excluded; the deleted object gone, the old name gone, the
   new name with the same MD5 and size, every other object unchanged.
3. Quick check over the copied list of the current files: passes on the good copy; after one object's bytes are
   replaced out of band with same-size different content: AAM-CHK-01, that path `*`, failing 1; after another
   object is deleted out of band: AAM-CHK-01, `+` and `*`, failing 2.
4. Full check: `*` and `+` found, repair allowed, repair copies both, second check clean, verdict `repaired`;
   a second full check is `verified` over all 6 files; both objects have their original MD5 again.
5. Cleanup: purge of the sub-prefix only, then an empty listing.

## Results (dev PC, 2026-12-04 16:13 to 16:15 IST, rclone v1.76.0)

Run with the owner-authorised key (a key file outside the repo), bucket `aam-backup-demo-innovizta`, prefix
`aam-v2-test-proof-20261204`.

| Step | Run 1 (16:13) | Run 2 (16:14) |
|---|---|---|
| 1 marker | PASS | PASS |
| 1 first sync + quick check | PASS (7 copied, SUCCESS, check pass) | PASS |
| 2 delete and rename | PASS (0 uploaded, 1 rename, 1 deletion) | PASS |
| 3 quick check: good / changed / deleted | PASS (pass / CHK-01 / CHK-01) | PASS |
| 4 full check, repair, second check | PASS (repaired; then verified) | PASS |
| 5 cleanup | Purge exit 0; the emptiness check failed on a test bug: the listing included rclone's "config file not found" NOTICE line. Fixed with `lsf -q`. The sub-prefix was empty. | PASS (empty) |
| INT-CLD-003 | not run | PASS |
| INT-CLD-004 (bucket404, badkey) | not run | PASS |

After run 2 the whole `aam-v2-test-proof-20261204` prefix lists as "directory not found" (empty). No product
change was needed: every product step behaved as `ARCHITECTURE.md` sections 8 and 12 say. The run logs were
searched for key material (none).
