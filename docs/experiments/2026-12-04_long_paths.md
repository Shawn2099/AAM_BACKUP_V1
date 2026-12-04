# Long paths end to end, dev PC (2026-12-04)

Test: `TestRealRclone_LongPaths` in `v2/internal/core/runner/realrclone_longpaths_windows_test.go`, gated by
`AAM_TEST_RCLONE` (real rclone v1.76.0). Branch `proof-long-paths`. Synthetic names only (P236).

Run:

```powershell
cd v2
$env:AAM_TEST_RCLONE = '<repo>\v2\third_party\rclone\v1.76.0\rclone.exe'
go test ./internal/core/runner/ -run TestRealRclone_LongPaths -v -count=1
```

## Read this first: what this PC can and cannot show

- **This dev PC has `LongPathsEnabled = 1`** (`HKLM\SYSTEM\CurrentControlSet\Control\FileSystem`, read
  2026-12-04, not changed). The client has it at 0 (P167). So this is **not** a run with long paths disabled.
- What matters for a Go program is not only the registry. Go's runtime (go1.27.4, `runtime/os_windows.go`
  `initLongPathSupport`) marks the process long-path aware in its PEB on Windows build 15063 or later, and then
  the `os` package stops adding the `\\?\` prefix. Below build 15063 it does neither and `os` adds `\\?\` to every
  long path itself. **Windows Server 2016 is build 14393** (its documented build; the client survey does not record the build), below 15063, so `aam.exe` on the client takes the
  `\\?\` path, whatever the registry says.
- The test therefore runs twice:
  - `as_is`: the test process as Go starts it on this Windows 11 PC (long-path aware, no prefixing).
  - `go_prefix_mode`: the test process's PEB long-path bit is cleared and Go's `CanUseLongPaths` is set to false
    (test-only, restored at the end). That is how a Go program runs on Server 2016. The test first proves the mode
    is real: a plain Win32 open of the 261-character path fails ("The system cannot find the path specified"), the
    259 one works. The product's own Go file code in the process (guard walk G1, the source probe, the copied
    lists, the tree comparison) then works only through Go's `\\?\` prefixing.
- rclone is its own process and is not affected by either mode. Its local backend turns every local path into a
  `\\?\` path itself unless `--local-nounc` is given ("Disable UNC (long path names) conversion on Windows",
  `rclone help flags`). Observed: `rclone lsf -vv C:\...\lpuncprobe` logs `renaming cache item ... to be canonical "//?/C:/Users/.../lpuncprobe"`. The product never passes `--local-nounc` or sets `RCLONE_LOCAL_NOUNC` (no match for `nounc` in `v2/`). So rclone's file
  access does not rest on the registry setting or on the OS build.

## Setup

- Real runner (`runner.New` via the existing `rebuildWith`), guards on (`EnableGuards: true`), no snapshot manager:
  the from-drive lease, so the source is the live drive (no VSS needed; the product reads the drive when it has no
  snapshot). Steps run by the product itself: guards (TARGET marker, G1), the test write, the sync, the skip
  probe and rerun (P70), the quick check, the row, and on night 3 the full check.
- What is not the production wiring: the rig (`rebuildWith`) uses a fake disk-free reading, a fake notifier and stand-in targets, so the real `nas` (SMB connect) and `cloud` (GCS) packages did not run; the restore's size step (`BuildSize`) and prompts were not run.
- Destinations: a NAS stand-in folder (NAS flags, `--backup-dir` into `_versions`) and a bucket stand-in folder
  (cloud flags). Folder names `src`, `nas`, `cld`, restore `rsn`/`rsc`: all three letters, so a file has the same
  full length at the source, the destination and the restore folder.
- Lengths are full Windows paths in UTF-16 units (Malayalam letters count one each). Temp folders from
  `t.TempDir()`; the year folder was 95 to 106 characters, and the tree is padded to the exact targets.

| Label | Full path length | What it is |
|---|---|---|
| short | 131 to 142 | `Clients\Client A (Kochi)\readme.txt` (control) |
| 259 | 259 | Malayalam folder `മലയാളം രേഖകൾ 2026.04`, name with spaces and inner dots |
| 260 | 260 | same folder |
| 261 | 261 | Malayalam file name |
| deep14_230 | 230 | folder 14 levels below the year folder (about 23 below the drive root), the folder itself 200 characters |
| dir250_270 | 270 | in a folder of 250 characters (past the 248 limit for folders) |
| 300 | 300 | same 250 folder |
| dir270_285 | 285 | in a folder of 270 characters (past 260) |
| 400 | 400 | Malayalam folder and file name, folder 330 characters |
| case_Notice / case_NOTICE | 291 each | the harness's case pair (`sim/office/seed.go`): `Notice.pdf` and `NOTICE.pdf` in two client folders |

Names ending in a dot or a space are not in this tree: P159 skips them by design and they are tested elsewhere.

Nights, for each destination:

1. First copy.
2. The 300 file deleted, the 400 file edited, the 261 file edited and then held open with no sharing (Tally style).
3. The 261 file released; a check night (full check).

Then the restore copy of the whole year folder into a new folder: `rclone.BuildRestore` (the argv `aam restore`
uses) run by `rclone.Tool`, judged by `aam restore`'s own success rule (exit 0 and no final errors). The
interactive `aam restore` itself was not run: it needs the real NAS share or GCS credentials. Every restored file
is compared by SHA-256 with the source.

## Results (2026-12-04, all four runs passed, 70 s in all)

| Step | as_is / nas | as_is / cloud | go_prefix_mode / nas | go_prefix_mode / cloud |
|---|---|---|---|---|
| Night 1 | SUCCESS, 11 files copied, quick check Pass (0 differences), guards PASS | same | same | same |
| Night 1 bytes | all 11 equal (SHA-256) | same | same | same |
| Night 2 | SKIPPED_FILES; skipped list = exactly the 261 file (named, full Malayalam path); 1 deletion applied (300); 400 edit copied; quick check Pass | same | same | same |
| Night 2 `_versions` | old 300 at 328 characters, old 400 at 428 | (no versions folder for cloud) | 328 and 428 | (none) |
| Night 3 | SUCCESS; full check `verified`, compared 10, 0 missing / different / extra / errors | same | same | same |
| Restore | 10 files, exit 0, no errors, all equal (SHA-256); longest restored path 400 | same | same | same |

Per path length: 259, 260, 261, 270, 285, 291 (both case variants), 300 and 400, and the 230 path 14 levels deep in
a 200-character folder, were each copied, quick-checked, full-checked and restored with the same bytes, on both
destinations, in both modes. The edited 261 file, held open, was named and skipped (P70), never a silent SUCCESS;
the next night copied it and the full check found nothing left.

No temp folders were left (checked `%TEMP%` after the runs).

## Decisions checked

- P70: the held long-path file was skipped and named; the deletion and the edit in the same pass went on; the pass was SKIPPED_FILES, not SUCCESS.
- P159 / P195: names ending in a dot or space are left out of this tree on purpose (skipped by design, tested elsewhere).
- P217: no product change; test and documents only.
- P230: the core copy to both destinations was correct byte for byte, and the weekly full check found nothing left.

## Verdict

- **No product fix needed.** The product's pipeline, rclone, the quick check, the full check, `_versions` and the
  restore copy handle paths to 400 characters (428 in `_versions`), 14-level folders, Malayalam, spaces, inner dots
  and the case pair. A locked long-path file is named, and the pass ends SKIPPED_FILES.
- **Server 2016 (the client):** the product's own Go file code was shown working in Go's Server 2016 mode
  (`go_prefix_mode`), and rclone converts to `\\?\` itself on every OS. This covers the client's case as far as a
  Windows 11 PC can. It was not run on a Server 2016 box with `LongPathsEnabled = 0`.
- **Open (not shown here):**
  1. Windows 10/11 with `LongPathsEnabled = 0`. There Go marks the process long-path aware and does not prefix.
     If Windows also needs the registry value for that mark to work, the product's own Go calls on paths past 260
     would fail there, while rclone would still copy. The test shows that clearing the mark breaks plain opens, but
     it cannot turn the registry off. Not the first client (Server 2016), but in the PRD's targets. A run on a
     Windows 10/11 machine with the value at 0 (`go test -run TestRealRclone_LongPaths`, `as_is` mode) would settle
     it.
  2. A VSS snapshot as the read path (`\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\...`): already `\\?\` form,
     and EXP-VSS case 5 copied a path past 260 on the trial box; not re-run here.
  3. A real SMB share: the NAS stand-in is a local folder. In production the NAS remote is a UNC path (`\\server\share\...`, `nas/smb.go` `Remote`), which rclone should turn into `\\?\UNC\...`; that form and the SMB server's own path limits were not tested here.
  4. The `go_prefix_mode` switch uses `go:linkname` to `internal/syscall/windows.CanUseLongPaths`. If a later Go release refuses that link, the runner test binary will not link: remove `lpGoPrefixMode` and the `go_prefix_mode` runs (or move them behind a build tag).
