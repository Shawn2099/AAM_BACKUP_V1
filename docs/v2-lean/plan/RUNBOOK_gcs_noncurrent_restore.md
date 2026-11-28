# RUNBOOK: restore a noncurrent (older or deleted) GCS object version

Status: DRAFT written from `02_MODULE_SPECS/23_restore.md` s1/RST-018 and `GO_SPIKE_RESULTS.md` "Verified answers" 2. Every step marked
**[UNVERIFIED]** must be proven on the trial box under SPK-13 / INT-CLD-005 / E2E-172 (milestone M2, task M2-C25) and then edited in place.
When proven, this file is copied to the shipped `docs/runbooks/gcs-noncurrent-restore.md` (01_REPO_LAYOUT s4). Owner drill: LIVE-37, gate G-9(c).

## 0. Why this runbook exists

- `aam restore` and rclone's `googlecloudstorage` backend list and copy **current (live)** objects only. They cannot see noncurrent
  generations (verified in the GO spike; unlike S3 there is no `--s3-versions` equivalent). v2 has no in-app path
  (`cloud.google.com/go/storage` rejected, 09 s6, ERRATA E-02).
- The bucket keeps older versions through GCS Object Versioning plus the lifecycle rule (about 2 noncurrent versions). A file that was
  overwritten or deleted on the source can therefore be recovered only here, while its noncurrent version still exists.
- Never overwrite the live object in place unless the owner explicitly wants that. Restore into a **new folder** first and compare.

## 1. What you need

1. A person who can sign in to the Google Cloud Console with access to the project and bucket (Storage Object Viewer or higher; to restore by
   copy in the Console, Storage Object User/Admin) **[UNVERIFIED which role is the minimum]**.
2. The bucket name (`cloud.bucket`) and prefix (`cloud.prefix`) from the dashboard Settings page; the FY folder (for example `FY26-27`) and the
   relative path of the file.
3. The approximate date the wanted version was current.
4. Nothing on the backup server is stopped or changed by this runbook. No `gcloud` CLI is needed or installed.

## 2. Steps in the Cloud Console

1. Open `https://console.cloud.google.com/storage/browser` and select the project that owns the bucket.
2. Click the bucket, then browse `<prefix>/<FY folder>/...` to the folder that holds (or held) the file.
3. Make noncurrent versions visible. In the object list use the filter / "Show deleted data" (older UI wording) or the **Live objects /
   Live and noncurrent objects** switch **[UNVERIFIED exact label in the current Console]**. Noncurrent versions then appear in the list with
   a generation number and a "Noncurrent since" / deletion time column.
4. Click the object name, open the **Version history** tab **[UNVERIFIED tab name]**. Each row is one generation: generation number, size,
   created time, and (for noncurrent) the time it became noncurrent. Pick the row whose created time is the last one **before** the unwanted
   change or deletion.
5. Choose one of the two recovery routes:
   - **Route A, download (safest, always the first choice):** use the row's download action to save the old version to the PC, then copy the
     file into a new folder (for example `RestoreRoot\<stamp>\...`, the same place `aam restore` writes). Leave the live object alone.
     **[UNVERIFIED that the Console offers download for a noncurrent row]**
   - **Route B, restore in the bucket:** use the row's **Restore / Copy to live** action (makes that generation the live object again) or the
     Console copy action to a **different object name** (for example `<name>.restored-<date>`) **[UNVERIFIED: whether the Console offers
     this for a noncurrent row, and whether it creates a new live generation that the next backup run would then overwrite or delete]**.
     If the file still exists on the source, the next nightly run will overwrite the restored live object with the source copy; if it was
     deleted from the source, the next `sync` will delete the restored live object again (it is not in the source). Prefer Route A.
6. Verify the bytes: on the restored file run `Get-FileHash -Algorithm SHA256 <file>` and compare with the owner's known copy or the
   expected content (LIVE-37 uses a file with a recorded SHA256). Do not trust the size alone.
7. Tell the client where the recovered file is. If it was Route B, say that it will disappear on the next run unless the source is also fixed.

## 3. Alternative: rclone cannot do this (do not try)

`rclone lsf --gcs-...` and `rclone copy aam_gcs:...` act on live objects only. Do not run rclone against the bucket to "fix" a version;
`rclone sync` can delete live objects. The bundled `rclone.exe` is for the backup flow and `aam restore` only.

## 4. If the version is gone

- Noncurrent versions beyond the lifecycle rule are deleted by GCS and are not recoverable by us. Check the bucket's soft-delete setting
  **[UNVERIFIED whether the bucket has soft delete on; GO spike mentions `SoftDeleted().Restore` as an in-app option]**; with soft delete the
  Console may offer **Restore** for recently deleted objects.
- Otherwise the NAS mirror and its `_versions\<YYYY-MM-DD_HHmm>\` folders (90 days default, `nas.versions_retention_days`) may still hold the
  file: restore from there with Explorer (G-9(a)).
- If neither has it, forward the support bundle (`aam support`) to support; do not retry destructive actions.

## 5. Proof tasks (to turn the UNVERIFIED marks into facts)

| ID | What | Where |
|---|---|---|
| SPK-13 | on the test prefix upload object, overwrite it, delete it; use Route A and Route B in the Console; record exact labels, screenshots and the minimum role | 03 s17, M2-C25 |
| INT-CLD-005 | acceptance: restored content equals the older version | 11_cloud |
| E2E-172 | same as above end to end on the trial box | 04_FLOWS F-RESTORE |
| LIVE-37 | owner drill with SHA256 H1 | 07_ACCEPTANCE |
| RST-018 | `aam restore` prints the pointer to this runbook for cloud | 23_restore |
