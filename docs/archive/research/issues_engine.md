# Known problems in the chosen tools: rclone 1.76.0 and VSS

Date: 2026-12-03. Scope: problems reported in the rclone forum and issue tracker, Microsoft Learn and Microsoft support articles, and Google Cloud docs that could affect the AAM engine (VSS snapshot, rclone to SMB NAS with `--backup-dir`, rclone to GCS). Local evidence is in `docs/experiments/2026-12-03_locks_vss.md` (cited as "lab"). Code references are to `v2/internal/rclone/argv.go`.

Rules used: each item has a URL. "Not verified" means the source did not settle it. No project or personal details were sent to any site; searches used generic terms. Most forum threads are old and were read through search snippets or a page fetch; the GitHub issue tracker was not searched directly (the search tool returned forum pages).

Likelihood for us: high / medium / low, judged from the lab results and `docs/ARCHITECTURE.md`.

---

## 1. `--modify-window 2s` can hide a change (missed changes)

- **Source:** rclone flags: `--modify-window` "Max time diff to be considered the same (default 1ns)" (https://rclone.org/flags/). Forum threads show that a same-size file inside the window is treated as unchanged (https://forum.rclone.org/t/rclone-union-keeps-uploading-unchanges-files/48982, https://forum.rclone.org/t/sync-to-b2-modification-time-issue-replacing-existing-identical-files/6295).
- **Product use:** `argv.go:120` appends `--modify-window 2s` (with `--skip-links`); `check_combined_test.go` and `argv_nas_test.go` expect it too. Which builder reaches the NAS sync was not traced.
- **Symptom:** a file changed again with the same size within the window is not copied. Exit code 0; no error.
- **Versions:** all rclone versions; the window is a user flag.
- **Likelihood for us:** medium. It needs two same-size saves within 2 s, with the first one in the snapshot. The lab hit it (3 of 9 incremental cycles, B4) with changes written 1 to 2 s apart. Cause inferred, not proven.
- **How to test:** lab B4 again (same-size changes 1 to 2 s apart) with the window removed, and with `--checksum` if the destination supports it. Compare destination and source after each run.
- **Mitigation:** remove `--modify-window 2s` unless a test shows a need. Note: the post-run check (VER-1) hashes only files just copied, so it cannot see a file that was never copied. Only the weekly full `rclone check` can, and only if it compares content (lab B4 used `--size-only`; the product check flags were not read). Not verified: whether SMB precision makes the default safe.

## 2. VSS storage cap drops the snapshot mid-run (oldest copies deleted)

- **Source:** Microsoft KB 977521: when the storage maximum is too small, "VSS automatically deletes the oldest shadow copies first" (https://learn.microsoft.com/en-us/troubleshoot/windows-server/backup-and-storage/shadow-copies-deleted-run-file-classification-infrastructure). `vssadmin resize shadowstorage`: "Resizing the storage association may cause shadow copies to disappear"; with no `/maxsize` there is no limit (https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/vssadmin-resize-shadowstorage).
- **Symptom:** snapshot gone during the run; rclone exit 3; volsnap event 36.
- **Versions:** Server 2008 R2 onward per the KB; the lab reproduced it on Server 2016.
- **Likelihood for us:** high. Lab B5: a 320 MB cap with a 480 MB overwrite dropped the snapshot; the default association sat on C: with no limit (B-lifetime).
- **How to test:** lab B3/B5 already cover the mechanism. Product test: cap below the overwrite size, expect FAILED and no rerun (architecture Proof 11).
- **Mitigation:** set an explicit association and maximum on the source volume; report it at setup; treat event 36 or rv 6 as FAILED. Do not run `resize` on a shared volume without warning.

## 3. rclone "corrupted on transfer: sizes differ" from a VSS snapshot to SMB

- **Source:** forum thread, rclone v1.64.0, Windows 11 source read from a VSS snapshot, Samba share on TrueNAS. The same files (app data) fail with sizes that differ. Cause not confirmed; the maintainer suspected a Go file-size read problem on VSS snapshots and asked for a test program. No resolution in the thread (https://forum.rclone.org/t/consistently-getting-corrupted-on-transfer-sizes-differ-syncing-to-an-smb-share/42218).
- **Symptom:** a per-file error; the file is not copied; the run is not clean.
- **Versions:** v1.64.0 reported. Not verified for 1.76.0.
- **Likelihood for us:** medium, not verified. Lab B2 saw no size mismatch (Malayalam names, 3 GB), but Tally and Office files were not tested. Also: the lab's skip builder keys on `Failed to copy` and `Failed to calculate src hash` (A10); whether a "corrupted on transfer" line would be captured was not checked.
- **How to test:** hold an Office or Tally file open with a writer, snapshot, sync to the NAS; repeat with 1 GB and 10 GB files; record the exact log line.
- **Mitigation:** treat "sizes differ" as a failed file, not a success; name it on the dashboard; add its message to the skip-list builder if the test shows it. Do not rely on `--local-no-preallocate` (the thread says it did not help).

## 4. Win32_ShadowCopy has no client support; Previous Versions is not on local client drives

- **Source:** Win32_ShadowCopy requirements: "Minimum supported client: None supported" (https://learn.microsoft.com/en-us/previous-versions/windows/desktop/vsswmi/win32-shadowcopy). Previous Versions UI for local volumes removed in Windows 8, but "users can still use the Previous Versions tab when accessing file shares on a Windows server" (https://learn.microsoft.com/en-us/windows/win32/w8cookbook/volume-shadow-copy-service-ui-removed). Q&A reports of blank Previous Versions on Windows 11 22H2 (https://learn.microsoft.com/en-us/answers/questions/935493/windows-11-all-22h2-builds-explorer-exe-previous-v), user reports only.
- **Symptom:** `Create` may fail on a Windows 10 or 11 client, or need Administrator. Not verified.
- **Versions:** Windows 10 and 11 clients. Server 2016 worked in the lab (B1).
- **Likelihood for us:** low on the client's server (Server 2016 is the stated target), medium for the Windows 11 dev machine. Architecture Proofs 1 and 2 depend on this.
- **How to test:** on Windows 11, run lab B1 (Create, read, delete) as Administrator and as the service account; check Previous Versions on a share, not a local drive.
- **Mitigation:** until Proof 1 passes on a client, client Windows uses the live-drive fallback (P70) and the dashboard says so. Do not describe Previous Versions as a restore route for local drives.

## 5. GCS: huge single directories exhaust memory; noncurrent versions and soft delete add cost

- **Memory:** forum thread, rclone v1.70.3, millions of objects in one GCS directory: memory climbs to about 90% and the process is killed after 30 min to 2 h. Maintainer: GCS has no ListP primitive yet, so `--list-cutoff` does not help; GitHub issue #8763 opened (https://forum.rclone.org/t/memory-usage-when-sycing-large-amount-of-files-in-gcs-bucket/52286).
- **Cost:** Google: "Each noncurrent version of an object is [charged] at the same rate it was when it was live" (https://docs.cloud.google.com/storage/docs/object-versioning). Google's soft-delete page (seen in search results, not fetched) says soft delete is on by default with a 7-day retention, and that deleting a noncurrent version moves it to soft-deleted state (https://docs.cloud.google.com/storage/docs/soft-delete). Retention is billed; a Google blog formula is retention × deleted bytes × price. Not verified: current pricing for the client's bucket.
- **Likelihood for us:** memory low to medium (file count per FY folder unknown; measure). Cost medium: each overwrite keeps an old version for 90 days, so cost grows with churn (about 10 GB a day in the brief). Soft delete on the bucket could add to that.
- **How to test:** count files per directory on the client's source (`dir /s`); in a test bucket, measure noncurrent and soft-deleted bytes after a 10 GB replace, with the lifecycle rule and soft delete settings the product will use.
- **Mitigation:** set the noncurrent lifecycle rule and check the soft-delete setting at setup; a monthly bucket cost check; watch rclone memory during a full check.

## 6. Our snapshots can push out the firm's Previous Versions copies

- **Source:** Microsoft: "VSS automatically deletes the oldest shadow copies first" (KB 977521, see item 2). For shared folders, "an upper limit of 64 copies per volume" applies by default; the VSS software ceiling is 512 per volume (search summaries of https://learn.microsoft.com/en-us/archive/blogs/adioltean/how-many-shadow-copies-you-can-create-in-windows and https://learn.microsoft.com/en-us/troubleshoot/windows-server/backup-and-storage/usability-limit-volume-shadow-copy-service; not fetched; not verified for our case).
- **Symptom:** a night run that writes many changed bytes evicts the oldest share copies, so the firm loses older Previous Versions history on that volume, without any error for them.
- **Versions:** Server 2016 and later (lab B4 shows the eviction; the per-volume numbers are from the search results only).
- **Likelihood for us:** unknown. Depends on whether the client uses Previous Versions on the share and how close it is to the limit. Lab B4/B5 show the cost per overwritten GB.
- **How to test:** on the trial box with Previous Versions enabled on a share, count existing shadow copies; run a product night and check whether the oldest share copies disappear; compare the count before and after.
- **Mitigation:** setup reports the number of existing snapshots and the storage maximum; document that the product's snapshot can evict them when the cap is small; keep the snapshot cap explicit (item 2).

---

## Other findings (lower priority)

- **`--track-renames` re-copies instead of renaming.** Forum, rclone v1.65.0, local to local: after delete plus rename, rclone logs "Copied (replaced existing)" and "Deleted". Maintainer: rename tracking runs after the normal sync, so a matched file is already copied; no fix recorded (https://forum.rclone.org/t/flag-track-renames-doesnt-compare-files-properly/43311). `modtime` strategy reported broken (https://forum.rclone.org/t/track-renames-strategy-modtime-doesnt-work/16992). Product uses `--track-renames` at `argv.go:307` (cloud) and the NAS sync. Likelihood low to medium; lab A12 saw server-side rename with the product flags. Test: rename a 1 GB file and check the log for `Moved (server-side)` or `Copied`.
- **`--check-first` and `--max-duration`.** The product's SOFT sync uses both (`argv.go:300`). No forum report found of queued changed files left out of main at cutoff; lab A11/A12 observed that with and without `--check-first` (report only; lab-observed, no external report found).
- **`--exclude-from` special characters.** Forum threads show "bad glob pattern" on `[`, `(` and similar characters (https://forum.rclone.org/t/which-special-characters-do-i-need-to-escape-why-cant-rclone-handle-it/3471). Lab A10 tested backslash escaping of `\ * ? [ ] { }` and it passed. Re-test on the exact 1.76.0 binary.
- **`--backup-dir` repeatedly moves an untouched file.** Report with rclone v1.61.1 to OneDrive: a name with invisible Unicode characters was moved every run (https://forum.rclone.org/t/sync-backup-dir-repeatedly-backs-up-one-file-even-if-that-file-is-not-touched/35802). Not SMB. Likelihood low; Malayalam names a possible trigger, not verified.
- **Unicode normalisation.** rclone normalises names when deciding whether files exist; `--no-unicode-normalization` turns it off (https://forum.rclone.org/t/how-to-disable-unicode-normalization-in-config/52964). NFD (Mac) and NFC (Windows) names can differ (https://forum.rclone.org/t/support-for-korean-jaso-conversion/19435). Relevant only if another client writes the same source. Not verified for Malayalam.
- **Long paths.** rclone converts to `\\?\` paths by default; `--local-nounc` disables that (https://rclone.org/flags/). Lab B2 copied a 373-character path. Each element is still limited to 255 characters (https://forum.rclone.org/t/handling-of-long-paths-on-windows-260-characters/20913).
- **SMB modtime.** A docs error said the SMB backend has no modtime; a docs PR corrected it (https://forum.rclone.org/t/what-does-setmodtime-do/46413). Not verified for the current release.
- **rclone 1.76.0 on Windows Server 2016: observed.** The lab ran this exact binary (SHA256 in the experiment report, section 0) on Windows Server 2016 Standard 10.0.14393, and the product's argv ran. Still open: other Server 2016 builds and the client Windows targets. rclone's download page names Windows 10 or Server 2016 as the floor for 1.74.4 (https://rclone.org/downloads/, seen in search results only). The 1.76.0 release page raises the Go minimum to go1.26 and states no OS floor (https://forum.rclone.org/t/rclone-release-v1-76-0/54456).
- **Shadow storage default on another volume.** Lab B-lifetime: the default association can sit on C: with no limit. Setting an association changes the state for every VSS user on that volume. A design rule, not an external report.
- **mxk/go-vss.** README says the v1 API is "stable and production-ready"; MPL-2.0 (https://github.com/mxk/go-vss). Server 2016 support, exposed contexts and error codes were not stated on the page; open-issue content not read. No reported defect found; not verified.
- **Antivirus or other backup tools.** No source found on Defender or third-party AV blocking VSS. Closest: event 12292 (provider COM class) with causes such as disabled VSS services and 32-bit requesters (https://docs.microsoft.com/en-us/troubleshoot/windows-server/backup-and-storage/backup-fails-event-12292-11). The lab kept Defender on. Two requesters can collide: "another shadow copy operation in progress" (rv 9; lab B5).

---

## Top 6 summary

1. `--modify-window 2s` misses same-size changes (1).
2. VSS storage cap drops snapshots, oldest first (2).
3. "Sizes differ" from VSS to SMB (3).
4. Win32_ShadowCopy and Previous Versions on client Windows (4).
5. GCS memory per directory, noncurrent and soft-delete cost (5).
6. Our snapshots evict the firm's Previous Versions copies (6).

## Not verified (no source found, or only search snippets)

- rclone 1.76.0 bugs on Windows (no known-issues list found; GitHub tracker not searched directly).
- `--backup-dir` over SMB specifically (no matching report).
- Windows 10/11 client `Create` behaviour (only documentation).
- go-vss behaviour on Server 2016.
- Defender or third-party AV interference with snapshots.
- Current GCS pricing and the per-volume snapshot limits (search snippets only).
