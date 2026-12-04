# Client data shape, from the local client report (figures only)

Source: the client's D: drive listing and discovery report kept locally under `docs/client server evidance/`
(owner P236: read locally, no file or folder names copied here, figures only). Script: a small Python script run
with `python -I` from the session scratchpad; it prints counts only.

## What the report can and cannot give

The D: listing has one row per folder: folder path, number of files directly in it, and a breakdown of file
extensions. It has **no file sizes and no file names**. So these are known: file and folder counts, depth, folder
path length, extension mix. These are not known from the listing: the file size distribution (percentiles, largest
file) and the full path length of a file (folder path plus file name). Size is estimated only from the drive
totals in the discovery report.

## Figures (D: drive)

| Measure | Client D: | Note |
|---|---|---|
| Files | 433,719 | The listing sums exactly to this; the scale test's 434,000 came from it |
| Folders (with at least one file) | 40,853 | Every listed folder holds files; empty folders are not listed, so this is a floor |
| Top-level folders | 13 (plus 5 loose files in the drive root) | Top 3 hold 75.6% of the files; largest 109,505, median 8,988 |
| Files per folder | p50 3, p90 14, p99 137, max 6,700 | |
| Depth (folders below the drive root) | p50 6, p90 8, p99 11, max 14 | |
| Folder path length | p50 90, p90 116, p99 149, max 202 characters | 3 folders over 200; none over 240; none at 260 or more |
| Files in folders whose path is over 200 characters | 16 | The file name adds to this; names are unknown |
| Year-style folders | 0 of the 13 top-level folders; 384 folder paths with an FY-style name and 6,437 with a 20xx-style name, mostly at the second level | About 343,500 of the 433,719 files (79%) sit under a path with a year-style component |
| Extension mix | 258 distinct; .pdf 260,114 (60%), .xlsx 29,060, .jpg 19,078, .tax 14,816, .jpeg 10,474 | |
| Drive size | D: 418.4 GB total, 52.2 GB free, so about 366 GB used | Used space may include more than the listed files (system and hidden data, other overhead); treat as an upper bound |
| Implied average file size | up to about 0.84 MB | 366.2 GB / 433,719 |

## Scale test shape (branch `origin/scale-test`, `docs/experiments/SCALE_README.md`, `tools/scale/scalegen.py`)

434,000 files, 25.1 GB, all in one folder `FY26-27` at the source root (one active year folder, so one pass per
destination). About 2,200 client folders under `FY26-27\Clients`, each with up to 12 work-type and 8 month
subfolders, fixed depth (year, Clients, client, work type, month, file: five folders deep). File sizes: 70%
1-24 KB, 25% 24-150 KB, 4.7% 150-600 KB, 0.3% 1-4 MB, plus one 300 MB mail-store file. Average about 58 KB.
10 extensions. Names carry spaces, brackets, `#`, `&` and some Malayalam. The generator opens files with a
`\?\` long-path prefix, but its paths are short; it does not aim for names over 260 characters.

## Comparison

| Aspect | Scale test | Client | Match? |
|---|---|---|---|
| File count | 434,000 | 433,719 | Yes |
| Total size | 25.1 GB | about 366 GB used (up to 0.84 MB per file) | **No: about 14.6 times smaller** |
| Average file size | about 58 KB (largest 300 MB) | up to about 840 KB; largest unknown | **No** (see below) |
| Year folders | one `FY26-27` folder at the root, one pass | 0 top-level year folders; year-style names are inside the 13 top-level folders, at depth 2 and below; 79% of files under one | **No: structure differs** |
| Depth | 5 folders, fixed | median 6, max 14 | Partly: the median is close, the tail is not |
| Folder path length | short (client folder names are about 20 to 40 characters; paths well under 150) | p99 149, max 202; none at 260 | Close for folders; file-level over-260 cannot be shown either way |
| Files per folder | about 2 to 3 per leaf folder on average (200 files per client over up to 96 subfolders) | p50 3, p90 14, max 6,700 | Median alike; the client has a long tail (folders of thousands) |
| Folder count | not counted here; of the order of 100,000 at most | at least 40,853 | Not compared; the test is probably higher |
| Extensions | 10 | 258, 60% .pdf | No, minor |
| Top-level spread | one folder holds everything | 13 folders; the top 3 hold 76% | No |

## What differs that matters

1. **Bytes, not files.** The client moves about 15 times the data per file: a first full copy of about 366 GB
   (the listing cannot split this between D: files and other use) against 25.1 GB. Hash and copy time, the quick
   check, the weekly full check, cloud upload time against the night window, and snapshot (VSS) size all scale with
   bytes. The scale test proves the file-count behaviour (listing, memory, database), not the byte-driven timing.
   Its disk figures (about 35 to 40 files/s hash rate) are per-file seek costs of small files and will not carry
   over: large files hash at disk throughput instead.
2. **Year folders are not a single root folder.** The client has no top-level year folders; year-style names sit
   inside 13 folders at the second level and deeper, many per tree (6,821 such paths). The scale test's single
   `FY26-27` root folder exercises one pass. How the product's FY folder handling treats a source with this layout
   (does it find an active year folder, how many passes, or none) is not tested by the scale test and should be
   checked against the real layout, using synthetic names only.
3. **Path length and depth tail.** The client's folders reach 202 characters and 14 levels; adding a file name
   to the longest paths could pass 260 (unknown from the listing). The scale test stays short and shallow. The
   product's behaviour near 260 (rclone, SMB, the snapshot path, the Windows long-path setting) is not exercised by
   the scale data and needs its own small synthetic test, not a bigger one.

Smaller differences: a few folders with thousands of files (max 6,700) against a flat 2-to-3 average in the test,
a wider extension mix, and files spread over 13 top-level folders instead of one.

## To close the gaps

The listing cannot give file sizes. A size histogram (percentiles, largest file) needs one more local report on
the client box: file count and bytes per size band, and the longest 20 full path lengths, without names.
