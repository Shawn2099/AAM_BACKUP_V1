# rclone flags: review for AAM Backup (research, 2026-12-03)

Scope: flags used by `v2/internal/rclone/argv.go` at git HEAD, checked against the official rclone documentation and the rclone source at tag v1.76.0. Nothing was run. No code was changed.

## How to read this

- **CONFIRMED** = read on an official page or in the official source at tag v1.76.0 (URL given). All pages were fetched on **2026-12-03**.
- **WEAK SOURCE** = rclone forum or a third-party page.
- **UNVERIFIED** = from memory or inference, not read on any page. Treat as a question, not a fact.
- Caveat on method: the web tool returns a model-made summary of each page, not the raw page, and long pages were cut (`rclone.org/docs/`, `/flags/` and `/changelog/` were read only in part). Where a quote is shown it came out of that summary. Anything that matters for a build decision should be re-read on the page.
- rclone version: the changelog page (rclone.org/changelog/, fetched 2026-12-03) lists **v1.76.0 (2026-11-06) as the newest release**. Nothing newer exists. The page was cut inside v1.72.0, so entries for v1.70.x to v1.72.0 were not read.
- Short names for sources:
  - [sync] https://rclone.org/commands/rclone_sync/
  - [check] https://rclone.org/commands/rclone_check/
  - [local] https://rclone.org/local/
  - [gcs] https://rclone.org/googlecloudstorage/
  - [filt] https://rclone.org/filtering/
  - [docs] https://rclone.org/docs/ and the same text in https://raw.githubusercontent.com/rclone/rclone/v1.76.0/docs/content/docs.md
  - [flags] https://rclone.org/flags/
  - [over] https://rclone.org/overview/
  - [faq] https://rclone.org/faq/
  - [chg] https://rclone.org/changelog/
  - [src:sync] https://raw.githubusercontent.com/rclone/rclone/v1.76.0/fs/sync/sync.go
  - [src:copy] .../v1.76.0/fs/operations/copy.go
  - [src:check] .../v1.76.0/fs/operations/check.go
  - [src:local] .../v1.76.0/backend/local/local.go
  - [src:gcs] .../v1.76.0/backend/googlecloudstorage/googlecloudstorage.go
  - [gsd] https://docs.cloud.google.com/storage/docs/soft-delete

## 1. Five findings that change the picture

1. **The old copy is moved to the backup dir by the checker, before the file is queued for transfer** [src:sync], function `pairChecker`: `MoveBackupDir(...)` runs, then the pair goes to the upload queue. `--check-first` sets the backlog to infinite ([docs]: "effectively sets `--max-backlog` to infinite"; [src:sync]: `backlog = -1`). So with `--check-first`, **every** changed file is moved out of main before the first byte is transferred. Without `--check-first`, the number of files moved ahead of the transfers is bounded by `--max-backlog` (default 10000). Our experiments A11/A12 (small file sets, far below 10000) could not show any difference. A small `--max-backlog` without `--check-first` is the only lever that this source supports. `--suffix` does not help: it uses the same backup mechanism ([src:sync]: set up when `BackupDir` or `Suffix` is set). CONFIRMED (source), effect UNVERIFIED until the experiment E1 below.
2. **GCS in v1.76.0 has no `--gcs-versions`, no `--gcs-chunk-size`, no `--gcs-upload-cutoff`, and no `rclone backend` commands** ([flags] list of all `--gcs-*` flags; [src:gcs]: no `versions`/`chunk_size` options, no `Command` method). Delete is `Objects.Delete(bucket, name)` with no generation, overwrite is `Objects.Insert` with no precondition. With bucket versioning on, a delete or overwrite makes the live object noncurrent; rclone never lists or deletes noncurrent versions. CONFIRMED (source). The "does a noncurrent version get created" part is a Google feature and was not fetched: UNVERIFIED here (Proof 7 covers it).
3. **A check cannot verify an object that has no hash, and it still reports `=`** ([src:check]): `if ht == hash.None { return false, true, nil }` and the log line `"%d hashes could not be checked"`. With `--size-only`, no hash is compared at all. So VERIFIED must also require that this count is 0, otherwise a GCS object without MD5 (a composite object has only CRC32C, per Google, WEAK SOURCE: search result summary of cloud.google.com/storage/docs/composite-objects) would pass on size alone. rclone's own upload path uses a single `Objects.Insert` with `Media(...)` ([src:gcs]), not composite upload, so objects written by rclone should have MD5. A search-result claim that rclone "typically uses parallel composite uploads" is not supported by the source and is rejected.
4. **`--track-renames` forces delete-after** ([src:sync]: `newSyncCopyMove` sets `deleteMode = DeleteModeAfter` when track-renames is on, and `--delete-before` is rejected with it). So `--delete-after` next to `--track-renames` is redundant. The default strategy is `hash` ([flags], [sync]). Local reports ALL hashes ([over]) and computes them by reading the file ([src:local], `Hash()` streams the whole file, cached by modtime and size). So rename matching on local to local reads the candidate files on both sides, over SMB for the destination. The cost has not been measured. Test E3.
5. **Defaults make several of our flags redundant** ([flags] table): `--checkers 8`, `--transfers 4`, `--low-level-retries 10`, `--timeout 5m0s`, `--contimeout 1m0s`, `--retries 3`, `--retries-sleep 0s` (ours is 30s), `--stats-log-level INFO` (ours is NOTICE, a deliberate difference), `--buffer-size 16Mi`, `--multi-thread-cutoff 256Mi`, `--multi-thread-streams 4`, `--partial-suffix .partial`. CONFIRMED [flags].

## 2. Summary table

Columns: topic | today | recommendation | why | source | confidence.

### 2a. Flags we use today

| Flag or topic | Today | Recommendation | Why (one line) | Source | Confidence |
|---|---|---|---|---|---|
| `--max-delete N` | sync only | **remove** (already decided) | Default is -1 (no limit); the guard is our own mail | [flags] | CONFIRMED |
| `--dry-run` step | planning | **remove** (already decided) | Not needed without the hold | project | n/a |
| `--modify-window 2s` | all commands | **remove** (already decided) | Default is "1ns unless overridden by a remote"; the local backend probes the real precision of each filesystem, so no fixed value is needed | [docs] (`1ns` text), [src:local] (`Precision()` probe, default 1s on failure), exp 13 | CONFIRMED |
| `--check-first` | NAS and cloud | **change**: remove; for NAS add `--max-backlog` small (test E1) | It makes the backlog infinite, so all old copies leave main before the first transfer | [docs], [src:sync] | CONFIRMED (mechanism), UNVERIFIED (benefit) |
| `--delete-after` (NAS) | with `--track-renames` | **remove** | `--track-renames` already forces delete-after, and delete-after is the default | [sync], [src:sync] | CONFIRMED |
| `--track-renames` (NAS) | on | **test first** (E3): keep only if rename saving is worth the hash reads; else remove | Default strategy `hash` reads files on both sides | [flags], [src:sync], [src:local] | CONFIRMED (mechanism), UNVERIFIED (cost) |
| `--track-renames-strategy` | not set (hash) | keep default, do not use `modtime` or `leaf` | `hash` is the only strategy that cannot match two different files by accident; `leaf` and `modtime` guess. Meaning of each is from the flag text only | [flags] (`hash\|modtime\|leaf`, default hash) | CONFIRMED (names), UNVERIFIED (behaviour) |
| `--ignore-case-sync` (NAS) | on | **test first** (E7), else keep | Local backend on Windows already reports itself as case insensitive, so it may be redundant. v1.76.0 fixed case-only renames deleting the file, so the pin matters | [local], [chg] | CONFIRMED (default), UNVERIFIED (need) |
| `--create-empty-src-dirs` (NAS) | on | keep | Empty folders are copied; harmless | [sync] | CONFIRMED |
| `--fast-list` (cloud) | on | **keep, test memory** (E8) | Fewer GCS calls but the whole listing is held in memory; one rclone object costs 0.5k to 1k | [docs] ("fewer transactions at the cost of more memory"), [faq] (0.5k-1k per object) | CONFIRMED |
| `--checkers 8` (cloud) | explicit | **remove** (default is 8) | Same as default | [flags] | CONFIRMED |
| `--checkers 4` (NAS) | explicit | keep (below default, saves SMB load) | Deliberate | [flags] | CONFIRMED |
| `--transfers 4` | explicit | **remove** from both (default is 4); keep a constant only if we want protection from a changed default | Same as default | [flags] | CONFIRMED |
| `--buffer-size 64M` (cloud) | on | **remove** or test; no source says it helps GCS | Default 16Mi per transfer; 64M x 4 uses 256 MB for no shown gain | [flags] | CONFIRMED (default), UNVERIFIED (gain) |
| `--gcs-no-check-bucket` | on | **keep** | The key cannot read bucket settings; it avoids a bucket check and create | [gcs] | CONFIRMED |
| `--gcs-storage-class STANDARD` | on | keep only if we want to force Standard; default is blank = bucket default | It overrides the bucket's default class (e.g. Autoclass) | [gcs], [flags] | CONFIRMED (default blank) |
| `--gcs-bucket-policy-only` | env `..._BUCKET_POLICY_ONLY=true` | keep | Uses bucket IAM instead of ACLs, correct for uniform access | [gcs] | CONFIRMED |
| `--timeout 5m` | on | **remove** (default 5m0s) | Same as default | [flags] | CONFIRMED |
| `--contimeout 60s` | on | **remove** (default 1m0s) | Same as default | [flags], [docs] | CONFIRMED |
| `--low-level-retries 10` | on | **remove** (default 10) | Same as default. Note: matters for multi-GB uploads, see 3.3 | [flags] | CONFIRMED |
| `--retries 3` | on | **change to 1** (already decided) | Whole sync is repeated; locked file costs retries x sleep | [docs]: "Retry the entire sync" | CONFIRMED |
| `--retries-sleep 30s` | on | **change to a few seconds** (e.g. 5s) | Default is 0s; ours is set by us. The sleep after the last attempt was measured (30.2 s) | [docs] (default 0), exp 5 | CONFIRMED (default) |
| `--stats 1m --stats-log-level NOTICE` | on | keep | Stats default level is INFO; NOTICE keeps stats lines when log level is raised to NOTICE later | [flags] | CONFIRMED |
| `--use-json-log --log-level INFO` | on | keep | Needed for parsing; INFO gives the per-file `Copied`/`Moved`/`Deleted` lines we count | [flags], exp | CONFIRMED |
| `--skip-links` | on | keep | Only stops the warning; symlinks and junctions are ignored by default. Content behind a junction is NOT backed up | [local] | CONFIRMED |
| `--no-mimetype` (lsjson) | on | keep | Skips an unneeded field. The flag was not on a page I read | project | UNVERIFIED |
| `--max-duration` + `--cutoff-mode SOFT` | on | **keep** (already decided) | SOFT "stops starting new transfers"; in-flight ones finish; exit 10 | [docs], [src:sync] (SOFT uses a deadline on the input context, in-flight work is not cancelled) | CONFIRMED |
| `--exclude /marker` | on | keep | Excluded dest files are untouched unless `--delete-excluded` | [filt] | CONFIRMED |
| `--exclude` with `--files-from-raw` | check (NAS) avoids it | keep the rule | `--files-from` family "over-ride and cannot be combined with other filter options" | [filt] | CONFIRMED |
| `--bwlimit` | first upload only | keep as is | Timetable format `WEEKDAY-HH:MM,BANDWIDTH ...` exists | [docs] | CONFIRMED |
| `--one-way` on the daily check | on | keep | Extra files at the destination are ignored; source-only files are still reported | [check], [src:check] | CONFIRMED |
| `--size-only` on cloud check | on | **remove** (already decided) | With it no hash is compared | [src:check] | CONFIRMED |
| `--combined` | on | keep | Gives `=`, `-`, `+`, `*`, `!` per path | [check] | CONFIRMED |
| `--files-from-raw` | NAS check | keep; also for cloud check and repair | No line processing: leading and trailing spaces kept, `#` and `;` not comments | [filt] | CONFIRMED |
| `--ignore-existing` (restore) | on | keep | Restore never overwrites | project | UNVERIFIED (not read) |
| `--ignore-times` (repair) | planned | keep | "unconditionally upload all files regardless of the state of files on the destination" | [docs] | CONFIRMED |
| `--exclude-from` (rerun) | planned | keep | Glob escapes: `* ? \ [ { }` need a backslash; leading `/` anchors | [filt] | CONFIRMED |
| `--ignore-case` (filters) | architecture says use it; **not in argv at HEAD** | **add** for the `$RECYCLE.BIN` style excludes | Filters are case-sensitive by default | [filt] | CONFIRMED |

### 2b. Flags we do not use

| Flag or topic | Recommendation | Why | Source | Confidence |
|---|---|---|---|---|
| `--checksum` on sync | **do not add** | Would read every source and destination file each night (measured about 50 s per GB in exp B2) | [docs] ("check the file hash and size"), exp | CONFIRMED (meaning), exp for cost |
| `--size-only` on sync | **do not add** | Hides a same-size change | [docs] | CONFIRMED |
| `--ignore-checksum` | **do not add** | It turns off the post-transfer hash check. But see 3.4: the post-transfer check may not re-read the disk | [docs] | CONFIRMED |
| `--immutable` | **do not add** | Existing files are never updated: every edited office file would fail | [docs] | CONFIRMED |
| `--no-check-dest` | **do not add** | Copy regardless; wrong for a mirror | [docs] | CONFIRMED |
| `--delete-excluded` | **never use** | Deletes destination files that match excludes. It would delete the `.AAM_TARGET_MOUNTED` marker and any excluded file; docs call it "dangerous to your data" | [filt] | CONFIRMED |
| `--ignore-errors` | **never use** (already decided) | Overrides the "no deletes after errors" gate | [sync], [src:sync] | CONFIRMED |
| `--local-no-check-updated` | **do not add** | The check is what gives exit 6 "source file is being updated" instead of a torn copy. On a snapshot it never fires; on the drive fallback it protects. A forum user needed it only for odd VSS size reports, no fix confirmed | [local], [src:local], forum 42218 (WEAK SOURCE) | CONFIRMED (meaning), WEAK SOURCE (forum) |
| `--local-no-preallocate` | **test first only if** an SMB or VSS size error appears | Forum suggestion for "sizes differ"; it did not fix it for the poster. Docs: for virtual filesystems that misreport size | [local], forum 42218 (WEAK SOURCE) | CONFIRMED (meaning) |
| `--local-no-sparse` | not needed | Applies to multi-thread downloads on Windows (restore), not to our backup | [local] | CONFIRMED |
| `--local-nounc` | **do not add** | rclone converts paths to `\\?\` and `\\?\UNC\server\share` by itself; the flag disables it | [local] | CONFIRMED |
| `--local-case-sensitive` / `--local-case-insensitive` | **do not add** | Windows default is insensitive. Forcing would change rclone's duplicate handling | [local] | CONFIRMED |
| `--local-zero-size-links` | not needed | Deprecated | [local], [flags] | CONFIRMED |
| `--local-unicode-normalization` | **do not add** | It would fold names that are different on NTFS; default keeps bytes as they are | [local] | CONFIRMED (meaning) |
| `--local-encoding` | **do not change** (default `Slash,Dot`) | On Windows, control characters and `" * : < > ? \ \|` become full-width look-alikes, and a trailing space or dot is replaced. The name at the NAS is the encoded one, and a restore decodes it | [local] | CONFIRMED |
| `--links` / `-L` | **do not add** | Default ignores symlinks and junctions; `--links` stores `.rclonelink` text files; v1.74.4 and v1.75.2 fixed escapes with `--links` | [local], [chg] | CONFIRMED |
| `--inplace` | **do not add** | Default writes a temp file and renames; in place a kill leaves a truncated main copy | [docs], [src:copy] | CONFIRMED |
| `--partial-suffix` | keep default `.partial` | Limit 16 chars. A hard kill (job object) leaves a `*.partial` file at the destination (the cleanup is an `atexit` handler); what the next sync does with it is untested. Test E5 | [docs], [src:copy] | CONFIRMED (mechanism), UNVERIFIED (next run) |
| `--metadata` | **do not add** | Windows sets system metadata only; user metadata not supported on Windows; ACLs are not copied (not read on a page) | [local] | CONFIRMED (user metadata), UNVERIFIED (ACLs) |
| `--no-traverse` | **test first** for repair copy only (E6) | `--files-from` does not imply it; combined, each listed file is addressed directly instead of listing 200 GB | [filt] | CONFIRMED (text), UNVERIFIED (works with backup-dir and check) |
| `--no-update-modtime` | **do not add** | A file whose modtime differs from the source would be re-examined every night | [docs] | UNVERIFIED (effect) |
| `--use-server-modtime` | **do not add** | It is documented only for use with `--update`; our change detection depends on stored mtime | [docs] | CONFIRMED (mention only) |
| `--max-backlog` | **add to NAS sync, small, with `--check-first` removed** (test E1) | Bounds how many old copies leave main ahead of transfer | [docs], [src:sync] | CONFIRMED (mechanism), UNVERIFIED (value) |
| `--order-by` | **do not add** | Needs backlog; with a small backlog ordering is weak; `size,mixed,50` only reorders what is in the backlog | [docs] | CONFIRMED (text) |
| `--suffix` instead of `--backup-dir` | **do not use** | Same move step; also puts old copies inside main | [src:sync], [docs] | CONFIRMED |
| `--delete-before` | **do not use** | Deletes before copy; also rejected with track-renames | [sync], [src:sync] | CONFIRMED |
| `--delete-during` | **do not use** | Deletes while the listing runs; no gain | [src:sync] | CONFIRMED |
| `--multi-thread-streams` / `--multi-thread-cutoff` | keep defaults (4 / 256Mi); **test** large files over SMB (E9) | Files above 256Mi are written with several streams into one destination file; behaviour on SMB after a kill unknown | [flags], [local] (MultithreadUpload) | CONFIRMED (defaults), UNVERIFIED (SMB) |
| `--bwlimit` timetable for nights | not needed | The window is the limit | [docs] | CONFIRMED |
| `--tpslimit` | **do not add** | Not needed with 4 transfers | [flags] | UNVERIFIED (need) |
| `--gcs-chunk-size`, `--gcs-upload-cutoff` | **do not exist in v1.76.0** | Not in the `--gcs-*` list or in the code. Uploads use the Google client default chunking (value not read: UNVERIFIED) | [flags], [src:gcs] | CONFIRMED (absence) |
| `--gcs-versions`, `--gcs-version-at` | **do not exist in v1.76.0** | Cannot list or delete noncurrent versions with rclone | [flags], [src:gcs] | CONFIRMED (absence) |
| `rclone backend` for GCS | **none** | No `Command` method in the backend | [src:gcs] | CONFIRMED |
| `--gcs-decompress` | **do not add** | Size and hash cannot be checked in that mode | [gcs] | CONFIRMED |
| `--gcs-directory-markers` | **do not add** | Creates `dir/` objects; we do not need empty-folder markers in the bucket (and `--create-empty-src-dirs` is NAS only) | [gcs] | CONFIRMED |
| `--gcs-env-auth` | **do not use** | Only applies when service account file and credentials are blank; ours are in env | [gcs] | CONFIRMED |
| `--gcs-service-account-file` vs credentials in env | keep what we do (`RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS`) | Key stays off the command line. Env-only config is documented | [docs] ("Rclone can be configured entirely using environment variables"), HEAD `cloud/env.go` | CONFIRMED |
| `--config NUL` (or `""`) | **add, test first** (E10) | Docs: empty string, a path named `notfound`, or `NUL` on Windows keeps the config in memory only, so no stray `rclone.conf` under the SYSTEM profile is read. HEAD has no `--config` in product argv (only in an integration test) | [docs] | CONFIRMED (text), UNVERIFIED (named remotes from env still resolve) |
| `--cache-dir`, `--temp-dir` | **set `--cache-dir` to our own folder; `--temp-dir` not needed** | `--cache-dir` default is under the user profile (SYSTEM profile). `--temp-dir` text not found on a page; local backend writes `.partial` next to the target, not in temp | [docs], [flags] | CONFIRMED (cache-dir), UNVERIFIED (temp-dir use) |
| `--disable-http2` | **do not add** | v1.75.0 made HTTP/2 GOAWAY retriable; no reason to disable | [chg] | CONFIRMED |
| `--use-mmap` | **do not add** | Only returns buffer memory to the OS sooner | [docs] | CONFIRMED (text) |
| `--error-on-no-transfer` | **do not add** | Makes exit 9 on a quiet night, which looks like a failure | [docs] | CONFIRMED |
| `--human-readable` | not needed | Matters only for list commands; JSON log carries numbers | [docs] | CONFIRMED |
| `--log-format` | not needed with `--use-json-log` | Default `date,time` | [flags] | CONFIRMED (default) |
| `--stats-one-line` | not needed | Only changes the text stats line | [docs] | CONFIRMED |
| `--rc` | **do not add** | Opens a network port for progress; the JSON stats lines already give progress | project | UNVERIFIED (not read) |
| `--download` on `check` | **do not use** for local to local or local to GCS | Both sides have a common hash; it is for remotes without hashes. It would read and compare content directly | [check], [src:check] | CONFIRMED |
| `--checkfile`, `rclone cryptcheck` | irrelevant | No crypt remote, no SUM files | [check] | CONFIRMED (checkfile), UNVERIFIED (cryptcheck page not read) |
| `--missing-on-dst`, `--differ`, `--error`, `--match` | not needed; `--combined` has them all | Each one is a subset of `--combined`; `--combined` writes `=` lines too (large for a full check) | [check] | CONFIRMED |

## 3. Detail by question

### 3.1 What check compares

- Check compares sizes, then hashes (MD5 or SHA1) [check]. A size mismatch is reported as different first [src:check].
- **Local to SMB (both local backend, both NTFS):** local supports all hash types ([over]), computed by streaming the whole file; cached by modtime and size ([src:local]). So a check hashes both files and reads both fully, the destination over SMB. No stored hashes are needed. Sure at source level; time per GB over SMB not measured by us beyond exp B2 (about 50 s/GB).
- **Local to GCS:** MD5 is the only GCS hash ([over], [src:gcs]), so the source file is read fully and MD5 compared with the object's stored MD5. Objects with no MD5 count as matches with the line `N hashes could not be checked` ([src:check]).
- **`--one-way`:** ignores destination-only files ("extra files in the destination ... will not be detected") [check], [src:check]. Source-only files are still reported as `+`.
- **Combined symbols:** `=` match, `-` only on destination, `+` only on source, `*` differs, `!` error [check].
- **Errors vs differences:** a hash mismatch is a difference (`*`), a read error is an error (`!`), counted as an error [src:check]. At the end the run returns an error `N differences found`; the exit code for that was not read (expect 1, UNVERIFIED).
- **Recommendation:** parse `!` as "not verified", and treat any "hashes could not be checked" line as not VERIFIED. Both on top of the rule "at least one compared file".

### 3.2 GCS versioning, deletes, soft delete

- Delete and overwrite: see finding 2. rclone has no way to touch noncurrent versions, so it never deletes them. CONFIRMED (source).
- Soft delete (Google, [gsd], fetched 2026-12-03): new buckets get a 7-day soft-delete retention by default (settable 7 to 90 days or off). With versioning on, deleting a live object makes it noncurrent (not soft-deleted); deleting a noncurrent version then soft-deletes it; soft-deleted objects are billed until retention ends. This agrees with ARCHITECTURE section 8 (V32). CONFIRMED.
- Lifecycle rule for 90 days of noncurrent versions is bucket-side, not rclone.

### 3.3 Reliability points for large and small files

- Upload of one object is a single `Insert` with default Google chunking and a no-retry pacer call ([src:gcs]: `CallNoRetry`). A failure of a multi-GB upload is retried by rclone at file level through `--low-level-retries` (value 10 is the default). Whether the Google client resumes an interrupted chunk internally was not read: UNVERIFIED. Keep `--low-level-retries` at its default and do not lower it.
- Local destination: data goes to `<name>.<crc32>.partial` then is renamed ([src:copy]); on a graceful exit the partial is removed. A hard kill leaves it. See E5.
- Files that are in use: exp A4 showed exit 6 for an appended file; the log text is `can't copy - source file is being updated (size changed ...)` [local], [src:local]. A modtime change gives a "mod time changed" error [src:local]. In-place overwrite with the same size and mtime is not caught (exp A4/A9).

### 3.4 Post-transfer verification

[docs] say rclone checks that checksums of transferred files match. In the local backend, `Open` with a hash option hashes bytes as they are read and caches the sums ([src:local]). It may therefore verify the bytes it wrote, not re-read what is on disk. Not proven either way. Reason to keep the separate `check`: it reads the destination fresh, later, in another process. UNVERIFIED (inference from source excerpt).

### 3.5 Windows

- **Long paths and UNC:** automatic conversion to `\\?\` and `\\?\UNC\server\share` [local]. CONFIRMED.
- **`\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\...` as source:** not mentioned in the official docs. Old local docs (1.60) said GUID volume paths `\\?\Volume{...}` are not supported (WEAK SOURCE: sources.debian.org copy of local.md, seen in search results only, not opened). Our own proof (exp B2) shows it works with v1.76.0. Keep the proof as the only authority; run it again on each rclone upgrade. Forum threads use a junction (`mklink /D`) to the snapshot as a workaround (WEAK SOURCE: https://forum.rclone.org/t/rclone-with-vss-shadowcopy/35490, search summary only).
- **Names ending in space or dot, and reserved characters:** encoded with full-width look-alikes by the default encoding [local]. Source files with such names can only exist if made through `\\?\` APIs. Test E4.
- **Timestamps:** [local] "Typically ... 10 ns on Windows". The code probes precision per filesystem ([src:local]). So NTFS to NTFS needs no window. UNVERIFIED over a real SMB share (Proof 13 phase H).
- **Files locked or changing:** see 3.3; lock behaviour was proven in exp A and B, not from docs.

### 3.6 Exit codes (rclone v1.76.0, [docs] raw docs.md, fetched 2026-12-03)

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Error not otherwise categorised |
| 2 | Syntax or usage error |
| 3 | Directory not found |
| 4 | File not found |
| 5 | Temporary error (more retries might fix) |
| 6 | Less serious errors (NoRetry errors) |
| 7 | Fatal error (more retries will not fix) |
| 8 | Transfer exceeded (`--max-transfer`) |
| 9 | Success, but no files transferred (only with `--error-on-no-transfer`) |
| 10 | Duration exceeded (`--max-duration`) |

CONFIRMED. Seen in our experiments: 1 for read errors and for check differences (UNVERIFIED for check), 3 for missing root or lost snapshot, 6 for a source being updated, 10 for the cut-off night.

**Log messages:** the `msg` texts are not documented as stable. The JSON fields we saw are `level`, `msg`, `object`, `objectType`, `source`, `time` (exp). `source` is the Go file and line inside rclone and "changes with rclone versions" (exp). Rule: parse `msg` only for the pinned version, with golden tests on a real log; exit code first. Messages we rely on, from experiments only (not documented): `Moved into backup dir`, `Moved (server-side)`, `Deleted`, `Copied (new)`, `Failed to copy: ...`, `not deleting files as there were IO errors`. In [src:sync] the "not deleting" gate is the error value `fs.ErrorNotDeleting`. [src:check] confirms the texts `"%d hashes could not be checked"`, `sizes differ`, `contents differ`, `%d differences found`.

## 4. Recommended flag lists per command

`+` = added, `-` = removed, `~` = changed, `?` = adopt only after the experiment named.

### 4.1 NAS sync (transfer, local to UNC)

```
sync <snapshot-src> <UNC-dest>
  --max-duration <N>s --cutoff-mode SOFT
  --backup-dir <root>\_versions\<stamp>
  --transfers 4                       (default; may be omitted)
  --checkers 4
  --track-renames                     ? E3 (keep, change strategy, or remove)
  --create-empty-src-dirs
  --max-backlog 100                   + ? E1 (replaces --check-first)
  --ignore-case-sync                  ? E7
  --skip-links
  --retries 1 --retries-sleep 5s      ~ (was 3 and 30s)
  --use-json-log --log-file <f> --log-level INFO
  --stats 1m --stats-log-level NOTICE
  --exclude /.AAM_TARGET_MOUNTED  [+ whole-drive excludes]  + --ignore-case
  --config NUL --cache-dir <aam dir>  + ? E10
  [--bwlimit <x>]                     (first upload only)
  rerun: add --exclude-from <file>
removed: --max-delete, --check-first, --delete-after, --modify-window 2s,
         --low-level-retries 10, --timeout 5m, --contimeout 60s (all defaults or decided)
```

### 4.2 Cloud sync (local to GCS)

```
sync <snapshot-src> aam_gcs:<bucket>/<year>
  --max-duration <N>s --cutoff-mode SOFT
  --gcs-no-check-bucket
  --gcs-storage-class STANDARD        keep only if forced Standard is wanted
  --fast-list                         keep ? E8 (memory)
  --skip-links
  --retries 1 --retries-sleep 5s      ~
  --use-json-log --log-file <f> --log-level INFO
  --stats 1m --stats-log-level NOTICE
  --exclude ... + --ignore-case
  --config NUL --cache-dir <aam dir>  + ? E10
  [--bwlimit <x>]
  env (unchanged): RCLONE_CONFIG_AAM_GCS_TYPE, ..._SERVICE_ACCOUNT_CREDENTIALS, ..._BUCKET_POLICY_ONLY=true
removed: --max-delete, --check-first, --modify-window 2s, --checkers 8, --transfers 4,
         --buffer-size 64M, --low-level-retries, --timeout, --contimeout
no --backup-dir, no --track-renames (GCS has no Move; Copy only: [over])
```

### 4.3 Quick check (just-copied files, both targets)

```
check <snapshot-src> <dest> --one-way
  --files-from-raw <runDir>\copied.txt
  --combined <runDir>\diff.txt
  --skip-links
  --use-json-log --log-file ... --log-level INFO --stats 1m --stats-log-level NOTICE
  --retries 1 --retries-sleep 5s      ~
  [NAS] --ignore-case-sync --checkers 4   [cloud] --fast-list ? E6
  no --size-only (cloud)              ~ (decided)
  no --exclude of any kind            (files-from-raw)
  no --download, no --modify-window
```
Result rules: a file with `*`, `+` or `!` is not good; any "hashes could not be checked" line means not VERIFIED; zero compared files means not VERIFIED.

### 4.4 Weekly full check

```
check <snapshot-src> <dest> --combined <runDir>\diff.txt
  [--one-way for the cloud; two-way for NAS if dest-only leftovers (.partial, strays) should be seen]  ? product choice
  --skip-links  + the same excludes + --ignore-case
  --use-json-log ... (as above)  --retries 1 --retries-sleep 5s
  [NAS] --ignore-case-sync --checkers 4   [cloud] --fast-list
  no --download, no --size-only, no --modify-window
```
Time: about 50 s per GB (exp B2); 200 GB per year is about 2.8 h per side or more, and the cloud side reads the local file only. `--max-duration` is documented for transfers; whether check honours it is not read: E11. The runner's hard kill remains the backstop.

### 4.5 Repair copy

```
copy <snapshot-src> <dest> --files-from-raw <runDir>\repair.txt --ignore-times
  [NAS] --backup-dir <root>\_versions\<stamp>
  --no-traverse                       + ? E6
  --retries 1 --retries-sleep 5s
  --use-json-log ... (as above)
```
No excludes (files-from-raw). Re-check the same list afterwards with 4.3.

### 4.6 Small commands

- `version` unchanged.
- Probe: `lsjson <root> --max-depth 1 --no-mimetype` + log + `--retries 1 --retries-sleep 5s`. Keep the UNC trailing-backslash workaround (exp). Drop `--timeout`, `--contimeout`, `--low-level-retries` (defaults).
- Marker read: `cat <marker>`; marker write and probe write: `copyto src dst` (+ `--gcs-no-check-bucket` for cloud). Keep.
- Probe delete: `deletefile dst`. v1.76.0 now honours `--backup-dir` for deletefile [chg]; we do not pass it. Keep without it.
- Size: `size --json <remote>` + tree excludes + `--ignore-case-sync` (NAS) or `--fast-list` (cloud).
- Restore: `copy <src> <dst> --ignore-existing` + excludes. Add nothing. Names that were encoded (see 3.5) are decoded on the way back to local.
- All commands: drop `--modify-window 2s`.

## 5. Experiments needed before adopting (not run)

| # | Experiment | Pass |
|---|---|---|
| E1 | NAS sync with 3000 changed files (mix of small files and four 2-GB files), 200 GB tree if possible, cut with `--max-duration 10m --cutoff-mode SOFT`. Three runs: (a) today's flags, (b) `--check-first` removed, default backlog, (c) `--check-first` removed and `--max-backlog 100`. After each run count changed files that are absent from main and present only in `_versions`. Read the log for the first `Copied` line against the count of `Moved (server-side)` lines at that moment | (c) leaves far fewer absent files than (a) and (b) (about backlog + transfers), with no loss between main and `_versions`, no slower overall, and the deletion counter (`Moved into backup dir`) still exact. Also repeat with a first-night cut of a very large tree to see time to first transfer |
| E2 | Same as E1 but with `--suffix .aam` instead of `--backup-dir` | Expected same result as (a); confirms `--suffix` is no help |
| E3 | NAS sync with renamed files (200 renamed, 20 GB total): (a) `--track-renames` default hash, (b) strategy `modtime`, (c) no `--track-renames`. Record time and bytes read from the NAS (perfmon) and bytes sent | Choose (a) only if the extra read time is small compared with the bytes saved; every case must keep deletion count correct and lose nothing |
| E4 | Create files in the source (through `\\?\`) with a trailing space, a trailing dot, 270-character paths, Malayalam names, names differing only by case. Sync to UNC and to a bucket, run quick and full check, then restore to a local folder | Every file arrives, check says `=`, names after restore are readable (or the encoded names are known and documented) |
| E5 | Kill rclone hard (job object) during a 3-GB copy to the UNC dest; look at the destination; run the next sync and the weekly check | No half file with the final name in main. Learn what happens to the `*.partial` file on the next sync (moved to `_versions`, deleted, or left). It must not be counted as a user deletion in the large-deletion rule |
| E6 | Check and repair with `--files-from-raw` listing 50 files in a 200 GB destination, with and without `--no-traverse` (and `--fast-list` on cloud). Run with `-vv` once to count listings | Same result; fewer listed directories and shorter time with the flag. `--no-traverse` with `--backup-dir` moves the old copy correctly |
| E7 | Rename a source file only by case, and another only by Unicode form, then sync to the UNC dest with and without `--ignore-case-sync` (rclone v1.76.0) | The file is never lost; with the flag removed the result is the same. If the same, remove the flag |
| E8 | List a bucket holding the real count of objects (or 1 million small objects) with `--fast-list`; watch peak memory of rclone.exe | Peak below a limit set from the server's free RAM; otherwise remove `--fast-list` |
| E9 | One 5-GB file over SMB to the NAS: default multi-thread vs `--multi-thread-streams 1`, once complete and once with rclone killed midway | Same final hash; killed run leaves no file under the final name; choose the default unless it is slower or unsafe |
| E10 | Run the real product argv with `--config NUL` and the three env variables for the remote; also with a decoy `rclone.conf` in the SYSTEM profile | Named remote works from env, decoy is ignored, no error from the null path, no noise that the log parser mistakes for an error |
| E11 | `rclone check` on a 5 GB source with `--max-duration 1m` | Learn whether check stops (and with which exit code) or ignores the flag. If it ignores it, the weekly check must rely on the runner's kill and AUDIT_INCOMPLETE |
| E12 | Make a GCS object that has no MD5 (compose two objects in the bucket), run the quick check and the weekly check | The log shows `1 hashes could not be checked`, the object is `=`; our parser must refuse VERIFIED |
| E13 | `check` exit code with one differing file, one missing file, one read error | Record the code for each (expected 1; not read on a page) |
| E14 | Change only the mtime of 1000 same-content files, then sync to NAS and to GCS; watch bytes read and written | Learn whether rclone reads both sides to compare hashes and then only sets the mtime (a known rclone habit, UNVERIFIED here). If it does, the nightly time budget must include it |
| E15 | Interrupt the network (disable the NIC for 2 minutes) during a 3-GB upload to GCS, with `--retries 1 --retries-sleep 5s` | The file ends in the bucket correct, the run ends with a clear exit code, the next night repairs the rest |

## 6. Where our documents disagree with, or go beyond, the sources

1. **ARCHITECTURE 21.1 and exp A11/A12** say that removing `--check-first` does not keep queued files in main. The code says `--check-first` makes the backlog infinite, and the backup move happens before the file is queued. The experiments used far fewer than 10000 files, so the default backlog queued all of them anyway. The conclusion "with or without `--check-first`" is not shown for large trees. See E1.
2. **ARCHITECTURE 4** says "Use `--ignore-case` so `$Recycle.Bin` is caught in any case". `argv.go` at HEAD has no `--ignore-case`. Filters are case-sensitive by default [filt].
3. **argv.go** passes `--delete-after` next to `--track-renames`: redundant, the code forces it.
4. **argv.go** passes `--timeout 5m`, `--contimeout 60s`, `--low-level-retries 10`, `--checkers 8`, `--transfers 4`: all are defaults ([flags]). Not wrong, only noise.
5. **ARCHITECTURE 12** treats the cloud check without `--size-only` as a content check (V19). That is true only if the object has an MD5. A missing hash gives a silent `=`. Needs the "hashes could not be checked" rule (finding 3).
6. **ARCHITECTURE 8** says nothing about `--gcs-versions`. There is none in v1.76.0. Do not plan anything that needs rclone to see noncurrent versions (listing, counting, purging).
7. **ARCHITECTURE 6** says `--retries 1` still waits `--retries-sleep`. The docs only say "interval between retries" with default 0 ([docs]). The 30 s comes from our own flag; setting it small is enough.
8. **ARCHITECTURE 3** says SOFT "lets transfers in progress finish". True, and the source adds that listing, checking and queuing also stop [src:sync]. A single very large file can run past 06:00; the hard kill is the only limit then.
9. **ARCHITECTURE 5** reads `\\?\GLOBALROOT\...` directly. No official page mentions it; older docs said volume GUID paths are unsupported (WEAK SOURCE). Our experiment is the only proof; re-run on every rclone upgrade.
10. **ARCHITECTURE 9** counts deletions from log messages. These messages are not part of any documented interface. Keep the golden-file tests tied to the pinned version.
11. **ARCHITECTURE 7** relies on `--backup-dir` moves being "server-side". For the local backend the overview table lists Move as supported ([over]); fine on the same share. Backup dir and destination must be on the same share (they are: `_versions` beside the year folder).

## 7. What could not be read

- The full `rclone.org/docs/` and `/flags/` pages and the changelog were read only in part (cut after about 100 000 characters). Sections for `--modify-window`, `--track-renames`, `--temp-dir`, `--retries` and some other flags were therefore taken from the raw `docs.md` at tag v1.76.0, or marked as not found.
- Not read at all: rclone.org/commands/rclone_copy and rclone_lsjson, `rclone cryptcheck`, rclone `--rc`, the Google client's default chunk size, Google documentation on composite objects (only a search summary), the Microsoft pages on VSS, rclone forum threads other than 42218 (read) and 35490 and 45097 (titles only).
- The `--gcs-versions` question was answered from the source file at tag v1.76.0, not from a doc page, because the GCS doc page has no section on versions.
- Changelog entries v1.70.0 to v1.72.0 were not visible.
