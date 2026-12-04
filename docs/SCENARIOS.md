# AAM Backup: real-life scenarios (draft 2, 2026-12-03)

Situations a CA firm can really meet that could break the design. Each one says what should happen, what is likely today, and how to prove it. Requirement IDs are from `PRD.md`, decision IDs (P*, C*) from `DECISIONS.md`. Ransomware is out of scope (P9). `archive/REAL_LIFE_SCENARIOS.md` was used as source material only.

## How to read

**Likely today** has two parts, because they often differ:

- **Code**: the program in `v2/` as it is now (no VSS, limited service account, deletions held for approval).
- **Design**: what the decisions say should happen once built.

Evidence tags:

- **[code]** checked by reading the code (file and line given);
- **[exp]** shown by experiment on the trial box (`experiments/2026-12-03_locks_vss.md`, finished 2026-12-03; section given);
- **[inf]** inferred, not run;
- **[unk]** unknown.

**Test** kinds:

- **Unit**: pure-package or component test with fakes.
- **Local rclone**: real rclone 1.76.0 on local or loopback folders, product flags.
- **Trial box**: the Windows Server 2016 trial box (VSS, service as Local System, `aam_lab` folders only, never `C:\AAMBackup`).
- **Hardware**: needs two real machines, a real NAS server, a real bucket or the client's network.

**Priority**: **Must** (must pass before release), **Should**, **Later**.

**OWNER** marks a point that needs an owner decision.

## Summary

| ID | Scenario | Priority | Today (short) | Owner |
|---|---|---|---|---|
| **A. Normal nights and open files** |||||
| SC-01 | Ordinary day's changes | Must | Works with real rclone [exp] | |
| SC-02 | Office file open overnight; `~$` lock files | Must | Copied; `~$` files not excluded [code] | |
| SC-03 | Tally open at midnight | Must | Without VSS: old copy leaves main, all deletions skipped [exp] | |
| SC-04 | One file denies read to the service | Must | All deletions skipped every night, even with VSS [exp] | |
| SC-05 | A client folder cannot be listed | Must | Copies kept, all deletions skipped [exp]; dry run may fail [code] | |
| SC-06 | File written during the run, no snapshot | Should | Error, or a possibly torn copy [exp] | |
| SC-07 | Change that alters neither size nor date | Later | Never copied [exp] | |
| SC-08 | Snapshot cannot be made | Must | No VSS in code [code] | |
| SC-09 | Snapshot lost during the run | Must | Unproven | |
| SC-10 | Snapshot left behind after a crash | Must | Persistent snapshots stay [exp] | |
| SC-50 | Filing-deadline week: staff work past 23:00 | Must | Without VSS: locked files and skipped deletions [exp] | |
| **B. What staff do with files and folders** |||||
| SC-11 | Client folder renamed inside a year | Should | Both targets use `--track-renames`: a rename is a server-side copy, not counted as a deletion (P174) [code] | |
| SC-12 | Client folders moved from old to new year | Should | Mass-deletion mail likely [inf] | OWNER |
| SC-13 | Folder zipped, original deleted | Should | Held for approval [code] | |
| SC-14 | Deletion noticed after 90 days | Must | Lost by design [inf] | OWNER |
| SC-15 | Large accidental deletion noticed next day | Must | Held for approval, not applied [code] | |
| SC-16 | Year folder renamed, moved or deleted | Must | Not implemented [inf] | OWNER |
| SC-17 | Next year's folder made early or with an odd name | Should | Exact `FYyy-yy` only [code] | OWNER |
| SC-18 | Files saved outside year folders | Should | Ignored silently [inf] | OWNER |
| SC-19 | 50-100 GB copied in one day | Must | Budgets 18 h vs a 7 h window [code] | |
| SC-20 | Staff edit or save files on the NAS copy | Should | Edits overwritten; open file blocks deletions [exp] | OWNER |
| **C. Financial-year edges** |||||
| SC-21 | 31 December night and 1 January (server on, off, or offline); the next year activates on 1 January (P181) | Must | Largely built; the default is now `01-01`; untested on real dates [code] | |
| SC-22 | 1 April night: NAS starts before midnight | Must | Pre-midnight run does not count [code] | |
| SC-23 | Old year's final backup keeps failing | Must | Copy-only can retire the year [code] | OWNER |
| SC-24 | 30 April to 1 May midnight | Must | Undefined [unk] | OWNER |
| SC-25 | Staff keep working in last year's folder after April | Must | Not backed up after retirement, by design | OWNER |
| SC-26 | Installed in April, or in January to March | Should | Previous year never backed up if installed in April [code] | |
| SC-27 | One destination behind over a year end | Should | Only the previous year is modelled [code] | OWNER |
| SC-28 | Two folders match one year | Should | Second folder not recognised [code] | |
| **D. Machine, power and Windows** |||||
| SC-29 | Power cut during a run | Must | Abandoned; files may be missing from main until next run [exp] | |
| SC-30 | Server off at night or for a holiday week | Must | Catch-up starts at any hour [code] | OWNER |
| SC-31 | Windows Update restarts inside the window | Should | Unknown on client | |
| SC-32 | Service stops or hangs | Must | Watchdog does not work [code] | |
| **E. NAS** |||||
| SC-33 | NAS does not wake | Must | Unproven on hardware | OWNER |
| SC-34 | NAS account password expires or changes | Must | Fault mapped; expiry not prevented [inf] | |
| SC-35 | NAS does not shut down | Should | Mail after 3 nights [code] | |
| SC-36 | NAS login as Local System (errors 1219, 1312) | Must | Unproven | |
| SC-37 | NAS disk fills | Must | Full disk not tested [exp partial] | |
| **F. Internet, cloud and mail** |||||
| SC-38 | Internet down for several days | Must | Backups still run on an unverified clock [code] | |
| SC-39 | Internet drops during an upload; slow line | Should | rclone retries [code] | |
| SC-40 | Cloud key, billing or bucket rule changed | Should | Bucket rules not readable [code] | |
| SC-41 | Mail password revoked or mail server down | Must | Partly built; one-off mails not retried [code] | |
| SC-42 | US-season bulk uploads, January to April | Should | Depends on upload speed [unk] | |
| SC-43 | Big file changed every day (PST, Tally) | Should | Full re-upload and versions each night [inf] | OWNER |
| **G. Clock** |||||
| SC-44 | Clock years off after a power cut | Must | Pauses, but alert mail likely cannot go [inf] | OWNER |
| SC-45 | Clock jumps forward, then is corrected | Must | Scheduler stops; NAS versions may be purged [code] | |
| SC-46 | Server not in Indian time | Later | Everything in IST [code] | OWNER |
| **H. Other software** |||||
| SC-47 | Another backup tool or "Previous Versions" on the same drive | Should | Untested | |
| SC-48 | Antivirus blocks rclone or holds NAS files | Should | Open NAS file blocks deletions [exp] | |
| **I. Being told in time** |||||
| SC-49 | Backups silently stop | Must | Overdue after about 30 h, not 24 h [code] | |
| **J. Added from the tool review (draft 2)** |||||
| SC-51 | Service crashes again and again | Must | Restarted every 15 min for ever [code] | |
| SC-52 | Upgrade while the service runs | Must | Installer copies over the running binary [code] | |
| SC-53 | Same-size change saved within 2 s of the last copy | Must | May never be copied [exp B4, inf] | |
| SC-54 | Cloud object changed but same size | Must | Daily cloud check compares sizes only [code] | |
| SC-55 | Server replaced or rebuilt | Should | Saved secrets cannot be decrypted on the new machine [inf] | |
| SC-56 | Long rclone run while the watchdog checks | Must | Unknown whether the heartbeat stays fresh [code read] | |

---

## A. Normal nights and open files

### SC-01 Ordinary day's changes
- **Happens:** Staff add, edit, rename and delete files all day on `E:` from their PCs. Nobody works at night.
- **Expected:** By morning both destinations mirror the open years. Changed and deleted files are in `_versions` (NAS) or old versions (GCS) for 90 days. No mail. (CORE-5, CORE-6, CFG-3)
- **Likely today:** Code: works with real rclone; the next run after a fault is consistent [exp A1 RUN3]. Design: same, from a snapshot.
- **Test:** Local rclone, then a 14-night run on the trial box.
- **Pass:** `rclone check` shows no difference on either destination; status SUCCESS; old copies present in `_versions`; no mail.
- **Priority:** Must.

### SC-02 Office file open overnight
- **Happens:** Someone leaves an Excel workbook open on a staff PC. Office keeps the file open with read sharing and creates `~$Book.xlsx`.
- **Expected:** The workbook as last saved is copied. `~$*`, `~WRL*.tmp`, `Thumbs.db` and `desktop.ini` are never copied (CORE-11). SUCCESS.
- **Likely today:** Code: files shared for reading copy normally [exp A1, A3]. The Office lock and temporary patterns are **not** excluded from rclone; only the marker and whole-drive system paths are [code `rclone/argv.go:44`, `:125`]. Design: snapshot copy; patterns excluded.
- **Test:** Local rclone with a real Office-style handle and a `~$` file; trial box with Excel over SMB if available.
- **Pass:** Workbook copied; no `~$` or `~WRL` file at either destination; SUCCESS; the weekly check does not report the excluded files.
- **Priority:** Must.

### SC-03 Tally open at midnight
- **Happens:** An accountant leaves Tally running on a company overnight (rare at this client, normal elsewhere). Tally holds its data files locked.
- **Expected:** Copied from the snapshot (P69). Crash-consistent only; whether Tally opens it cleanly is ARCHITECTURE Proof 3.
- **Likely today:** Code: exclusive and byte-range locked changed files exit 1; the old copy is moved to `_versions` **before** the read fails, so main has no copy; **all deletions are skipped** [exp A1]. Design with VSS: locked files are copied [exp B2]. Tally consistency [unk].
- **Test:** Trial box for the lock (done in B2). Tally itself needs a Tally install: restore a snapshot copy taken while a company is open and open it in Tally.
- **Pass:** Run SUCCESS; restored company opens without repair.
- **Priority:** Must (snapshot path); Should (Tally open check).

### SC-04 One file denies read to the service
- **Happens:** A partner restricts one folder's or file's permissions, or a file comes from an encrypted (EFS) profile. The service cannot read it, snapshot or not.
- **Expected:** That file is skipped and named. Everything else, **deletions included**, proceeds (P70, SAFE-7). The year cannot get a final backup while it stays unreadable (FY-6).
- **Likely today:** Code and design as flagged: rclone prints `not deleting files as there were IO errors` and applies **no deletions at all** [exp A1]. The ACL is kept in the snapshot, so this also happens with VSS [exp B2]. The product never passes `--ignore-errors` [code `rclone/argv.go`; a test forbids it on the cloud command, `rclone_pure_test.go:124`], and ARCHITECTURE section 4 says never use it. The service enables `SeBackupPrivilege` [code `app/lifecycle.go:103`], but rclone opens files without backup semantics; as SYSTEM it failed where `robocopy /B` worked [exp A9]. So one denied file stops every deletion every night, and the copy drifts from the source.
- **Test:** Local rclone, product flags plus `--ignore-errors`, with three cases: (a) a denied file; (b) a folder that cannot be listed; (c) the source folder disappearing mid-run (a stand-in for a lost snapshot). Repeat (a) and (b) on the trial box through a snapshot.
- **Pass:** (a) other deletions applied, file named, status not SUCCESS. (b) everything under the unlistable folder untouched at the destination. (c) nothing deleted. If (b) or (c) deletes anything, use the other route shown in [exp A5]: exclude the paths that failed last night and name them.
- **Priority:** Must.

### SC-05 A client folder cannot be listed
- **Happens:** Folder permissions on one client folder are changed by mistake.
- **Expected:** Its backup copy is left untouched. Other folders are copied and their deletions applied (SAFE-7, P70).
- **Likely today:** Code: rclone exits 1, the folder's copy stays, **all** deletions are skipped [exp A6]. The dry run may fail outright so nothing is copied (R6, `core/runner/measure.go:715`, reported). Unreadable subfolders can give a successful "nothing to back up" (B5, reported).
- **Test:** Local rclone (part of SC-04 b); unit test of the runner measure path.
- **Pass:** As SC-04 (b); status not SUCCESS; the folder is named on the dashboard.
- **Priority:** Must.

### SC-06 File written during the run, no snapshot
- **Happens:** VSS failed (SC-08) and someone saves a large file while rclone reads it.
- **Expected:** Not SUCCESS; copied next night; no half file accepted as good (CORE-10).
- **Likely today:** Code: an appending writer gives exit 6 `source file is being updated`, and the old copy is only in `_versions` [exp A4]. An in-place writer that keeps the size gives exit 0 with a possibly torn copy [exp A4]. Design with VSS: cannot happen.
- **Test:** Local rclone (done in A4); repeat with the after-run check to see if it catches the torn copy.
- **Pass:** Run not SUCCESS, or the check reports the file; the next run copies a good version.
- **Priority:** Should (only on the fallback path).

### SC-07 Change that alters neither size nor date
- **Happens:** A program writes through a memory-mapped view; size and modified time do not change.
- **Expected:** At worst the weekly full check finds the difference and the file is copied again.
- **Likely today:** Never copied, then or later [exp A9]. The weekly hash check should report it, but the nightly sync (size and time) will not fix it, so it may be reported every week [inf]. Which real programs do this [unk].
- **Test:** Local rclone with the A9 writer, then the weekly check.
- **Pass:** Weekly check reports the file; a repair path (for example a `--checksum` pass on reported files) fixes it.
- **Priority:** Later.

### SC-08 Snapshot cannot be made
- **Happens:** The VSS service is disabled, another program is creating a snapshot at the same moment, or shadow storage is full.
- **Expected:** Retry shortly, then back up from the drive itself (P54, P69). Per P70 deletions still proceed. Unreadable files named. Critical mail if it happens several nights in a row (ARCHITECTURE section 5).
- **Likely today:** Code: no VSS at all; the service runs as a limited account [code, STATUS]. Design: WMI and `vssadmin` work as SYSTEM, fail as LOCAL SERVICE [exp B1]. `vssadmin create shadow` and `diskshadow` are Server-only tools, so on Windows 10/11 (C6) only WMI or the VSS API remain [inf].
- **Test:** Trial box: stop the VSS service; run a second snapshot creation in parallel. Windows 10/11 machine for the WMI path.
- **Pass:** Run goes on from the drive, says "no snapshot" on the dashboard, names any locked file, and does not claim SUCCESS if anything was skipped.
- **Priority:** Must.

### SC-09 Snapshot lost during the run
- **Happens:** Someone copies many GB at night, or a database writes heavily, so shadow storage overflows and Windows drops the snapshot mid-run.
- **Expected:** The run FAILS; nothing is deleted at the destination; it must never look like deleted files (ARCHITECTURE Proof 11).
- **Likely today:** Unproven [unk]. If rclone sees the source vanish while listing, the behaviour depends on SC-04 (c).
- **Test:** Trial box: set shadow storage to its minimum (`vssadmin resize shadowstorage`), start a run, write more than that during it.
- **Pass:** No destination file deleted or moved to `_versions` by the failed run; status FAILED; snapshot gone afterwards.
- **Priority:** Must.

### SC-10 Snapshot left behind after a crash
- **Happens:** The service or server dies during a run.
- **Expected:** At the next start, the program removes only snapshots it made (P67). Windows "Previous Versions" snapshots are never touched.
- **Likely today:** WMI snapshots are persistent and stay until deleted [exp B1]. `diskshadow` volatile snapshots disappear by themselves, but only after some minutes [exp B-lifetime]. Recording our snapshot IDs and cleaning up at start is not built [code].
- **Test:** Trial box: kill the service mid-run with one "Previous Versions" snapshot also present; restart.
- **Pass:** Our snapshot gone within one start; the other snapshot still there.
- **Priority:** Must.

### SC-50 Filing-deadline week: staff work past 23:00
- **Happens:** In the nights before 15 April, 31 July, 30 September and 31 October, several staff work until 01:00. Excel, PDFs and Tally are open and being saved during the run.
- **Expected:** The run works from the snapshot: open files are copied as last saved before the snapshot (P69). Saves after the snapshot are copied the next night. Edits not yet saved on staff PCs are never captured (ARCHITECTURE section 5). The backup should not make the shared server noticeably slow for them; NAS and cloud speed limits are settings (P37), and the defaults [unk].
- **Likely today:** Code (no VSS): open-for-write files fail, their old NAS copy moves to `_versions`, and **all deletions are skipped** that night [exp A1]; files written during the copy can fail or be torn [exp A4]. Design: snapshot copy [exp B2].
- **Test:** Trial box: a script that keeps opening, locking and saving files across a run, from a second process over SMB.
- **Pass:** Run completes without torn files; files saved after the snapshot match the source after the next night; staff-side file opens not delayed noticeably (time a scripted open/save during the run).
- **Priority:** Must.

## B. What staff do with files and folders

### SC-11 Client folder renamed inside a year
- **Happens:** "ABC Pvt Ltd" (3,000 files, 4 GB) is renamed "ABC Private Limited".
- **Expected:** Destinations follow the rename. No large-deletion mail for a rename.
- **Likely today:** Both targets use `--track-renames` (default hash strategy) since P174. NAS: renamed server-side [exp A2b]. Cloud: a rename is a server-side copy; the old name's `Deleted` line is dropped from the deletion count (`CountDeletions`, `renames_excluded`), so a rename is not a deletion and does not count towards the large-deletion limit. Evidence: `experiments/2026-12-03_track_renames_backupdir.md` (1,200 renames, nothing copied, `_versions` empty) and `experiments/2026-12-03_track_renames_gcs.md` (small test against the real bucket passed); a full-scale test is still to be done. `--check-first` is not used (P174).
- **Test:** Real rclone against a test bucket with the lab key (done at small scale); full scale later.
- **Pass:** No critical mail for a pure rename; a small upload only.
- **Priority:** Should.

### SC-12 Client folders moved from the old year to the new year
- **Happens:** In April, staff move ongoing client folders from `FY25-26` to `FY26-27` before the old year's final backup. Owner, P205: staff do not move folders between years at rollover; this scenario stays only as a generic large-change case.
- **Expected:** Each year is a separate pass, so this is a large deletion in the old year and an upload in the new one. Deletions applied; critical mail if over the limit (SAFE-4). The old year's final copy no longer contains the moved folders; they are in the new year's copy.
- **Likely today:** `--track-renames` cannot see moves across passes [inf]. Code holds the deletions for approval instead [code `core/guard/g3.go`].
- **Test:** Local rclone with two year folders.
- **Pass:** Moved files present in the new year at both destinations; old copies in versions; one mail naming the folders.
- **OWNER:** Is a critical mail for this normal April habit acceptable, or should cross-year moves be recognised?
- **Priority:** Should.

### SC-13 Folder zipped, original deleted
- **Happens:** A finished engagement folder is zipped and the folder deleted.
- **Expected:** Zip copied, deletions applied, mail if over the limit (SAFE-3, SAFE-4).
- **Likely today:** Code holds the deletions for approval [code, STATUS gap P43].
- **Test:** Local rclone.
- **Pass:** Zip at both destinations; folder gone from main, present in versions.
- **Priority:** Should.

### SC-14 Deletion noticed after 90 days
- **Happens:** A folder deleted in May is wanted in September for a tax audit.
- **Expected by design:** Gone from NAS `_versions` and GCS old versions after 90 days (P24, P74). Recoverable only if its year retired before the deletion, because retired copies are never changed (P13, CORE-7).
- **Likely today:** As designed [inf]; NAS purge by run-folder date [code `nas/versions.go:134`].
- **Test:** Unit (purge age); local rclone.
- **Pass:** The file is present until day 90 and gone after, as documented.
- **OWNER:** Is 90 days enough for a CA practice? Filing and audit work often looks back further.
- **Priority:** Must (that the behaviour is the agreed one).

### SC-15 Large accidental deletion noticed the next day
- **Happens:** Someone deletes `FY26-27\Clients\M-P` (8,000 files) by mistake.
- **Expected:** Deletions applied; **one** critical mail with count and folders, retried until sent (P43, P164, SAFE-4, SAFE-5); for a critical fault only, a reminder every 7 days while it stays open (P164). P45 asked for once a day for 3 days; P164 replaced that. Files recoverable from versions.
- **Likely today:** Code holds the deletions and waits for approval, and caps them with `--max-delete` [code `argv.go:297`, `core/runner/runner.go:554`].
- **Test:** Local rclone plus unit test of the mail rule.
- **Pass:** Main copy matches the source; all 8,000 in versions; one mail, sent even if the first attempts fail; restore of one file works.
- **Priority:** Must.

### SC-16 Year folder renamed, moved or deleted
- **Happens:** Staff rename `FY26-27` to `FY 26-27`, move it to an archive drive, or delete the empty `FY27-28` folder the program created in January.
- **Expected:** A year folder already backed up is never recreated; stop that year and send a critical mail (P78). Its copies stay.
- **Likely today:** Not built as stated [inf]; exact name match only [code `core/fy/fy.go:17`].
- **Test:** Unit for the rule; local rclone to confirm nothing is deleted.
- **Pass:** No destination change for that year; one critical mail; other year unaffected.
- **OWNER:** (1) Does a rename that only changes case or spacing count as "renamed", given P17 tolerates such names? (2) How does the user point the program at the renamed folder? (3) Is deleting the empty auto-created next-year folder worth a critical mail?
- **Priority:** Must.

### SC-17 Next year's folder made early or with an odd name
- **Happens:** In November someone creates `FY 2027-28` and starts saving work in it.
- **Expected:** Not backed up until 1 January (P11, P181). On 1 January it is recognised despite the different spelling (FY-3) and used, not duplicated (FY-2, P182). A year-like folder that does not match is shown to the user (FY-4).
- **Likely today:** Exact `FYyy-yy` only [code `core/fy/fy.go:17`]; the NAS versions stamp also assumes that form [code `nas/versions.go:56`].
- **Test:** Unit (matching table); local rclone on 1 January via a test clock.
- **Pass:** One year folder, the staff one, used on both destinations; no `FY27-28` created beside it.
- **OWNER:** Should the dashboard say that files in an early next-year folder are not protected until 1 January? (Settled by P136: only if the warning is reliable and accurate.)
- **Priority:** Should.

### SC-18 Files saved outside year folders
- **Happens:** In FY mode, staff keep `E:\Scans`, `E:\Tally Data`, `E:\Templates` or loose files at the root.
- **Expected by design:** Not backed up (P16).
- **Likely today:** Ignored with no notice [inf].
- **Test:** Unit.
- **Pass:** The weekly report shows what is outside year folders and its size.
- **OWNER:** Should the report list unprotected top-level folders? Tally data in particular is often outside year folders, or on `C:`.
- **Priority:** Should.

### SC-19 50-100 GB copied in one day
- **Happens:** In April staff copy last year's client structure as templates, or scan a season's paper.
- **Expected:** Copy what fits; at 06:00 start no new file and finish those in progress (P80); continue next night (P79). Both open years make progress (FY-11). The cloud is not starved by the NAS night after night (CORE-8).
- **Likely today:** Default budgets: NAS 4 h, cloud 6 h, weekly check 8 h, 18 h in a 7 h window [code `config/defaults.go:12`, `:25`, `:42`]. A budget counts from the scheduled time, so waiting turns runs into MISSED [code `core/sched/tick.go:291`]. The gentle stop exists in rclone already: `--max-duration` with `--cutoff-mode SOFT` [code `argv.go:300`].
- **Test:** Local rclone with `--bwlimit` to stretch the run; unit for budgets and pass order.
- **Pass:** Nothing runs after about 06:10; next night continues; after N nights both destinations and both years match.
- **Priority:** Must.

### SC-20 Staff edit or save files on the NAS copy
- **Happens:** While the NAS is on, someone opens a file on it, edits it, saves new files there, or leaves one open.
- **Expected:** The next run puts back the source version; the edited one goes to `_versions` (P46). Files that exist only on the NAS are moved to `_versions` and count as deletions.
- **Likely today:** As expected for edits [inf]. A file held open on the NAS makes the run exit 1 and skip **all** deletions [exp A7].
- **Test:** Local rclone (A7 done).
- **Pass:** Main equals source; the staff edit recoverable from versions.
- **OWNER:** Recommend at setup that staff get read-only access to the NAS share (a Windows share permission)?
- **Priority:** Should.

## C. Financial-year edges

### SC-21 31 December night and 1 January
- **Happens:** The run starting 31 December 23:00 and the first night after midnight. The next year becomes active on 1 January, 00:00 IST, not on 31 December (P181). Variants: the server is off over New Year; there is no internet that night.
- **Expected:** On 31 December night nothing new happens: one year folder is still open. On 1 January the next year's folder is used or created (FY-2, P56, P182) and it is backed up from the first run started on or after that moment, on both destinations; an empty folder raises no alarm. (A run that starts at 23:00 on 31 December starts before the activation, as with SC-22; that reading is derived from P181, not stated by the owner.) If the server is off, done on return (FY-10). With no internet and nothing else wrong the backup runs (P166); the folder is created unless the date is plainly wrong (P56, P68).
- **Likely today:** Largely built [code `core/fy`, `core/maint/fyactions.go`]; only exact names. A real date edge has never been run (STATUS section 4).
- **Test:** Unit tests with an injected time, plus a live-box simulator lane (`TestLiveboxLane`, `-lb.days`) on the trial box across 31 December and 1 January. The real clock cannot be moved on a production box (P168); the harness moves the lab date (P131).
- **Pass:** Nothing new on 31 December night; next-year folder at both destinations by the morning of 1 January; no mail.
- **Priority:** Must.

### SC-22 1 April night
- **Happens:** The NAS run starts at 23:00 on 31 March; the cloud run starts after midnight.
- **Expected:** Only a run that **started** on or after 1 April counts as the old year's final backup (FY-6). The NAS gets its final backup the next night; the cloud may finish first. NAS and cloud retire separately (FY-7).
- **Likely today:** The final window starts 1 April 00:00 IST [code `core/fy/final.go:197`, `:251`].
- **Test:** Unit tests with an injected time; a live-box lane across 1 April.
- **Pass:** NAS run of 31 March 23:00 does not retire; cloud run after midnight does, if SUCCESS.
- **Priority:** Must.

### SC-23 Old year's final backup keeps failing
- **Happens:** All April, one file in the old year is unreadable (SC-04), or the old year's pass never finishes inside the window.
- **Expected:** Retried daily to 30 April; then held, and the dashboard offers "7 more days" or "accept and retire" (P15, FY-8). Only SUCCESS with its check passed retires (P14). If the final full comparison cannot finish one night (window or budget ran out, or it could not check), that night stays SUCCESS with no failure mail and the comparison runs again the next night; with no clean comparison by 06:00 on 1 May the year is held (P84, P186). An old year whose folder is empty at its final backup is held with a mail, not retired automatically (P185).
- **Likely today:** Copy-only and locked-file runs can retire the year (R5) [code `core/runner/runner.go:723`, STATUS]. Hold, extend and retire exist [code `core/fy/final.go:259`, `:278`, `:306`].
- **Test:** Unit; local rclone for the unreadable file.
- **Pass:** No retirement with any skipped file; one critical mail on 1 May; "7 more days" resumes retries.
- **OWNER:** "Passed verification" for the final backup: is the quick check of the files just copied enough? In April it may have copied nothing, so it proves nothing. Suggest one full compare of the old year for the final backup.
- **Priority:** Must.

### SC-24 30 April to 1 May midnight
- **Happens:** The NAS final run starts 30 April 23:00 and runs past midnight; the cloud run waits behind it and starts at 00:40 on 1 May.
- **Expected:** Undefined. P15 says "until 30 April" but the window crosses midnight.
- **Likely today:** The year is held once the date is after the deadline [code `core/fy/final.go:263`]. What happens to a pass already running at 00:00, and whether the waiting cloud run still includes the old year [unk].
- **Test:** Unit tests with an injected time across 00:00; a live-box lane across 30 April.
- **Pass:** Matches the owner's rule, and the same for NAS and cloud.
- **OWNER:** Is the last chance "a run starting before 06:00 on 1 May" (the whole night of 30 April)? Recommended.
- **Priority:** Must.

### SC-25 Staff keep working in last year's folder after April
- **Happens:** Income-tax returns, tax audits and their revisions for the year just ended are prepared from April to October. US returns are due mid-April and extended returns mid-October. If staff save that work in the **old** year folder, it is edited for months after it retires.
- **Expected by decisions:** After retirement, no backup of later edits (P13, P71). The work done after the final backup is not protected anywhere.
- **Likely today:** As decided [code: retired years are skipped; the retired-year watch is to be removed, ARCHITECTURE section 10].
- **Test:** None until the rule is confirmed; then unit.
- **Pass:** The owner has confirmed with the firm which folder post-April work goes into.
- **OWNER:** Confirm with the firm. A successful final backup on 1 April retires the year at once (P11, P14; code `OnGoodRun`, `core/fy/final.go:250`), so moving the 30 April retry deadline does not help; the existing `fy.old_year_deadline` setting is only that deadline (bounded 2 April to 30 June, `final.go:114`). If old-year folders stay busy until October, the setting that matters is **the date from which a final backup may count** (for example 1 November instead of 1 April), with the old year backed up nightly until then.
- **Priority:** Must (decision before release).

### SC-26 Installed in April, or in January to March
- **Happens:** Installed on 5 April while staff still finish last year; or installed in February.
- **Expected:** April: only the current year; the previous year is never backed up by the program (FY-9, P33). February: both years (FY-1).
- **Likely today:** As expected [code `core/fy/final.go:181`].
- **Test:** Unit.
- **Pass:** The dashboard says plainly that the previous year needs the separate bulk backup, which is manual and outside the program (P23, P178).
- **Priority:** Should.

### SC-27 One destination behind over a year end
- **Happens:** The NAS is away for repair from March to June, or misses a whole year end.
- **Expected:** NAS old year held for the NAS only; cloud retires normally (FY-7). When the NAS returns, the user decides. No year is silently never copied to the NAS.
- **Likely today:** Only the previous year has a state; a year two behind cannot be extended or retired [code `core/fy/final.go:280`, `ErrNotPreviousFY`].
- **Test:** Unit.
- **Pass:** The dashboard lists every year not finished on the NAS.
- **OWNER:** What should happen to a year two behind: offer "back up now" or only "accept"?
- **Priority:** Should.

### SC-28 Two folders match one year
- **Happens:** `FY26-27` and `FY 26-27 (new)` both exist.
- **Expected:** That year stops on both destinations with one mail naming the folders; it resumes once only one is left (P192, replaces "both backed up" of FY-4 for v1).
- **Today:** built (AAM-FY-06, `fy.PlanPass`, `core/runner/p182_names_test.go`).
- **Test:** Unit; local rclone.
- **Pass:** Both folders at both destinations under their own names; one dashboard warning.
- **Priority:** Should.

## D. Machine, power and Windows

### SC-29 Power cut during a run
- **Happens:** The UPS runs out at 02:00 and the server goes down.
- **Expected:** Run marked abandoned, no torn file in main, our snapshot removed at start (SC-10), next window catches up, no repeated crash mails.
- **Likely today:** rclone writes to a temporary name and renames, so no torn file in main [inf]. Files whose old copy was moved to `_versions` just before may be missing from main until the next run [exp A1 mechanism]. Old crash alerts are mailed again after each restart (A1, reported). Stopping during early phases is recorded as a crash (B7, reported).
- **Test:** Trial box: hard-reset a VM or kill the process tree mid-transfer.
- **Pass:** Next night's run SUCCESS; destination equals source; one mail at most.
- **Priority:** Must.

### SC-30 Server off at night, or for a holiday week
- **Happens:** Staff switch the server off at night, or the office closes for a week.
- **Expected:** No daytime runs; missed nights caught up in the next window (P73). Nobody is told while the server is off (P27, MAIL-3).
- **Likely today:** The scheduler queues the latest missed run as soon as the service starts, at any hour; no window rule was found [code `core/sched/tick.go:228`, `:291`]. Its deadline is the scheduled time plus the budget, so it probably ends as MISSED rather than running [inf].
- **Test:** Unit for the scheduler; trial box start at 09:00.
- **Pass:** Nothing runs before 23:00; one catch-up that night.
- **OWNER:** May a person still press "Run now" or "Verify now" in the daytime (UI-1, VER-3)? P73 does not say.
- **Priority:** Must.

### SC-31 Windows Update restarts inside the window
- **Happens:** Automatic updates install and restart at 03:00, the usual Windows default [inf].
- **Expected:** Like SC-29; setup or `aam doctor` warns when the update time falls inside the window (P60).
- **Likely today:** No such check found [inf]. The client's update settings [unk].
- **Test:** Trial box: schedule a restart at 03:00 during a run.
- **Pass:** Retried next night; a warning on the dashboard about the update time.
- **Priority:** Should.

### SC-32 Service stops or hangs
- **Happens:** The service crashes, hangs, or is stopped by someone.
- **Expected:** Watchdog restarts it and sends mail on its own (ARCHITECTURE section 14).
- **Likely today:** The watchdog cannot restart the service and its mails have no secrets (R1, R2) [code `cli/cmd_watchdog.go:25`, `watchdog/watchdog.go:216`].
- **Test:** Trial box: stop and suspend the service.
- **Pass:** Restarted within minutes; one mail.
- **Priority:** Must.

## E. NAS

### SC-33 NAS does not wake
- **Happens:** After a power cut the NAS server stays off and wake-on-LAN does not work from that state; or a BIOS power-saving setting blocks it.
- **Expected:** NAS run fails clearly; cloud unaffected (P42, P53); critical mail if it persists (P35).
- **Likely today:** Wake and shutdown unproven on real servers (P63).
- **Test:** Hardware.
- **Pass:** Cloud SUCCESS the same night; NAS fault on the dashboard; one mail after the agreed number of nights.
- **OWNER:** A simpler option to consider: the NAS's own BIOS wake timer before 23:00 and a Windows scheduled shutdown on the NAS after 06:00. No wake or remote-shutdown credentials needed.
- **Priority:** Must.

### SC-34 NAS account password expires or changes
- **Happens:** The NAS login is a local Windows account; local account passwords expire after 42 days by default [inf], so backups stop about six weeks after install. Or someone changes the password.
- **Expected:** Clear NAS fault, cloud continues, critical mail, recovery once the new password is saved.
- **Likely today:** WNet errors are mapped to faults [code `nas/connect.go:100`]; nothing checks or prevents expiry [inf].
- **Test:** Hardware or two VMs: expire the account.
- **Pass:** Fault names the cause; setup sets or checks "password never expires".
- **Priority:** Must.

### SC-35 NAS does not shut down
- **Happens:** Remote shutdown is blocked, someone is logged on to the NAS, or it is installing updates.
- **Expected:** Backup still good; told once after repeated nights.
- **Likely today:** Mail after 3 failed nights [code `nas/shutdown.go:22`]. Unproven on hardware.
- **Test:** Hardware.
- **Pass:** Backup SUCCESS; one mail after 3 nights.
- **Priority:** Should.

### SC-36 NAS login as Local System
- **Happens:** With P52 the service runs as Local System. Its network connections live in a logon session shared with every other SYSTEM service, so a connection to the NAS made by another program with different credentials can clash (error 1219) [inf]. Error 1312 was already seen.
- **Expected:** NAS connects every night.
- **Likely today:** Unproven [unk]; connects through `WNetAddConnection2` [code `nas/connect.go:65`].
- **Test:** Hardware or two VMs, service as Local System, plus a second mapping to the NAS under another user.
- **Pass:** 14 nights without a connection fault.
- **Note:** rclone's own `smb` backend logs in by itself and would avoid Windows logon sessions. Whether it supports the server-side moves `--backup-dir` needs is not checked.
- **Priority:** Must.

### SC-37 NAS disk fills
- **Happens:** `_versions` grows with daily-changing big files (SC-43), or a big copy (SC-19).
- **Expected:** Warn at 80% (CAP-1); never delete to make room; when full, the run fails and no main copy is lost.
- **Likely today:** A real full disk was not tested. With file creation denied, the old copy was moved to `_versions` and the new one not written, so main lost the file until repaired [exp A8].
- **Test:** Trial box: a small virtual disk shared as the NAS folder.
- **Pass:** 80% warning; at 100% FAILED, every file present either in main or in versions, and main repaired after space is freed.
- **Priority:** Must.

## F. Internet, cloud and mail

### SC-38 Internet down for several days
- **Happens:** The ISP line is down from Friday to Monday.
- **Expected (P166, replaces P55 and P72):** Offline with nothing wrong the clock is trusted, so the NAS backup runs; the cloud cannot and fails with a named cause. With a clock that is also wrong, the clock rules of section 11 apply (pause; no old versions deleted). One summary mail when the line returns; catch-up the next window. Nobody can be mailed meanwhile; dashboard only.
- **Likely today:** An unverified clock continues with a warning, so backups run [code `core/runner/clockgate.go:76`]. The clock gate is applied only in FY mode (ARCHITECTURE section 11). NAS versions are purged unless the clock is verified wrong [code `nas/versions.go:136`].
- **Test:** Unit; trial box with the outbound connection blocked.
- **Pass:** NAS run as normal, cloud failure named, dashboard banner, one alert when online (P164).
- **Priority:** Must.

### SC-39 Internet drops during an upload; slow line
- **Happens:** The line drops for minutes at a time; or the upload is slow.
- **Expected:** rclone retries; PARTIAL, not SUCCESS; continues next night; mail only if it persists.
- **Likely today:** 3 retries 30 s apart, 10 low-level retries [code `argv.go:116`].
- **Test:** Real rclone with a test bucket and the network cut briefly.
- **Pass:** Not SUCCESS; next night completes; no mail for one bad night.
- **Priority:** Should.

### SC-40 Cloud key, billing or bucket rule changed
- **Happens:** The client's Google admin deletes the key, billing lapses, versioning is turned off, or a lifecycle rule is set by age instead of "days since noncurrent", which deletes current files.
- **Expected:** Clear fault without endless retries; versioning re-confirmed periodically (CORE-6, ARCHITECTURE section 8).
- **Likely today:** The key cannot read bucket settings [code `doctor/checks_cloud.go:161`]; folder names can be mistaken for a billing fault (B2, reported).
- **Test:** Real test bucket.
- **Pass:** Each case gives its own message; no retry storm.
- **Note:** With one extra read permission, the Go storage library can read the versioning and lifecycle settings directly instead of asking the owner.
- **Priority:** Should.

### SC-41 Mail password revoked or mail server down
- **Happens:** The sending Gmail account's password is changed, which revokes its app password; or the mail server is unreachable.
- **Expected:** Backups continue; dashboard banner; critical mails stored and sent later (SAFE-5).
- **Likely today:** One-off mails are not retried; the fallback uses the old password after a change (A4, A5, reported).
- **Test:** Unit with a fake mail server; real Gmail once.
- **Pass:** Every critical mail arrives after the fix; none lost; none sent twice.
- **Priority:** Must.

### SC-42 US-season bulk uploads, January to April
- **Happens:** Scanned documents and workpapers pour in while both years are open and the April final backup is due.
- **Expected:** Backups keep up, or the user is told the line cannot keep up.
- **Likely today:** Depends on the office's upload speed [unk, CONTEXT].
- **Test:** Measure the client's upload speed; local rclone with a matching `--bwlimit`.
- **Pass:** Nightly backlog does not grow for more than a few nights without a notice.
- **Priority:** Should.

### SC-43 Big file changed every day
- **Happens:** An Outlook PST (10-30 GB) or a Tally data folder sits inside a year folder and changes daily.
- **Expected:** Copied each night from the snapshot.
- **Likely today:** rclone copies whole files, so the full size is uploaded nightly, and 90 days of old versions are kept at both destinations [inf]. This can fill the window (SC-19) and the NAS (SC-37), and raise cloud costs.
- **Test:** Local rclone with a large file changed daily; estimate storage.
- **Pass:** The weekly report shows space used by old versions.
- **OWNER:** Acceptable, or should such files be excluded or handled by their own program's backup?
- **Priority:** Should.

## G. Clock

### SC-44 Clock years off after a power cut
- **Happens:** A dead CMOS battery makes the server start in 2019.
- **Expected (P166, P171):** On a server that is not a domain controller: when in doubt trigger a Windows sync; if the clock is then right carry on with no mail; if it is behind the last known good time or still disagrees with internet time after the sync, pause and send a critical mail (TIME-2); resume once fixed (TIME-3); no year actions (P68). On a domain controller (the client's server): never change the time and never resync; one mail when more than 5 minutes off internet time; pause only when behind the last known good time (a 2019 clock is) or more than 1 hour off.
- **Likely today:** The HTTPS clock check fails certificate checks, so it reads "cannot be checked" and pauses (ARCHITECTURE section 11, which describes the P166/P171 design; the new verdict is not wired yet). The SMTP connection also uses TLS and will likely fail the same way, so **the critical mail cannot be sent** [inf]. Windows Time may refuse a correction this large [inf].
- **Test:** Trial box: set the clock back years (lab only, with the production service considered).
- **Pass:** Paused; no year created; dashboard message; mail sent once the clock is fixed.
- **Settled:** The program never sets the clock itself (P87). It asks Windows to sync only on servers that are not domain controllers (P166); on a domain controller it does not even do that (P171).
- **Priority:** Must.

### SC-45 Clock jumps forward, then is corrected
- **Happens:** The clock is a month ahead for a day, then put right.
- **Expected:** No old versions deleted on the wrong date; schedules resume at once (TIME-5).
- **Likely today:** Scheduling stops silently until real time catches up (R3) [code `core/sched/tick.go:264`]. NAS purge would delete versions if the clock reads unverified [code `nas/versions.go:136`].
- **Test:** Unit tests with an injected time; a live-box lane with a clock jump.
- **Pass:** Next scheduled run happens normally; `_versions` untouched.
- **Priority:** Must.

### SC-46 Server not in Indian time
- **Happens:** Another client's server is set to another time zone (P64), or someone changes it.
- **Expected:** Undefined.
- **Likely today:** Financial years, schedules and the window are all in IST [code `buildinfo/buildinfo.go:18`, `core/sched/tick.go:115`], so "23:00" means 23:00 IST.
- **Test:** Unit.
- **Pass:** Matches the owner's rule.
- **OWNER:** Is the product for Indian time only? If not, the window should follow the server's local time while the FY stays IST.
- **Priority:** Later.

## H. Other software

### SC-47 Another backup tool, or "Previous Versions", on the same drive
- **Happens:** The server also runs Windows Server Backup or another vendor's agent, or "Previous Versions" snapshots are turned on for `E:`.
- **Expected:** Ours never deletes their snapshots; a clash at creation falls back as in SC-08; our snapshot does not push theirs out or fill `C:`.
- **Likely today:** With no shadow storage set, a snapshot of `E:` stored its changes on `C:` with no size limit [exp B-lifetime]. Windows deletes the oldest snapshots when storage is short [inf], which could remove the client's own.
- **Test:** Trial box: "Previous Versions" enabled on E:, then our snapshot runs.
- **Pass:** Their snapshots still present; `C:` free space unchanged beyond a known limit.
- **Priority:** Should.

### SC-48 Antivirus blocks rclone or holds NAS files
- **Happens:** Antivirus quarantines `rclone.exe`, or scans each new file on the NAS and holds it for a moment.
- **Expected:** Clear fault, mail; no silent nightly failure.
- **Likely today:** A destination file held without delete sharing makes the run exit 1 and skip deletions [exp A7]. Missing `rclone.exe` gives a fault [inf].
- **Test:** Trial box: rename `rclone.exe`; hold a destination file during a run.
- **Pass:** Named fault; recovery the next night.
- **Priority:** Should.

## I. Being told in time

### SC-49 Backups silently stop
- **Happens:** The service is disabled, its rights are removed, or every run fails before starting.
- **Expected:** Someone knows within 24 hours (P8, MAIL-3), while the server is on.
- **Likely today:** Overdue is the schedule period plus the run's maximum hours plus a grace time after the last good run [code `watchdog/overdue.go:32`], so about 30 hours or more for daily defaults. The watchdog does not work (SC-32).
- **Test:** Unit; trial box with the service disabled.
- **Pass:** Mail by about 07:00 the morning after the first missed night.
- **Priority:** Must.

## J. Added from the tool review

### SC-51 Service crashes again and again
- **Happens:** A fault makes the service exit soon after every start.
- **Expected:** 3 restarts, then no more, and one alert mail (P94). The watchdog makes at most one more start per 24 hours (ARCHITECTURE section 14, not yet accepted).
- **Likely today:** Windows repeats the last recovery action for ever, so the service restarts every 15 minutes (`setup/service.go:23`; Microsoft `SERVICE_FAILURE_ACTIONS`). The watchdog allows 3 starts per rolling hour (`watchdog/watchdog.go:61`).
- **Test:** Trial box, lab copy: a test build that exits at once; check `sc qfailure` and the System log over 24 hours.
- **Pass:** Exactly 3 recovery restarts and at most one watchdog start in 24 hours; one mail.
- **Priority:** Must.

### SC-52 Upgrade while the service runs
- **Happens:** We run the new installer on the server by remote desktop, possibly while a backup runs.
- **Expected:** The installer stops the service (after the running backup stops gently), replaces the files, starts the service again; rollback on failure.
- **Likely today:** `installer/aam.iss` copies `aam.exe` before anything stops the service; I1–I6 in STATUS [code].
- **Test:** Server 2016, service running, silent install with a log (ARCHITECTURE Proof 16).
- **Pass:** No "file in use"; new version running; backup resumes next window.
- **Priority:** Must.

### SC-53 Same-size change saved within 2 seconds of the last copy
- **Happens:** A program saves a file twice in quick succession with the same size, and the snapshot holds the first save.
- **Expected:** The next night copies the second save.
- **Likely today:** `--modify-window 2s` (`rclone/argv.go:120`) treats the file as unchanged; in 3 of 9 lab cycles a change was not copied [exp B4]. The cause is inferred.
- **Test:** Rerun B4 with and without the flag, checking contents (Proof 13).
- **Pass:** Every change copied without the flag; then the flag is removed.
- **Priority:** Must.

### SC-54 Cloud object differs but has the same size
- **Happens:** An upload is damaged, or a file changes without changing size (SC-07).
- **Expected:** The check reports it and self-repair copies it again (P99).
- **Likely today:** The daily cloud check uses `--size-only` (`rclone/argv.go:333`), so it cannot see this [code].
- **Test:** Test bucket: replace one object's bytes, same size; run the check (Proof 14), then repair (Proof 17).
- **Pass:** Reported, recopied, then matching.
- **Priority:** Must.

### SC-55 Server replaced or rebuilt
- **Happens:** The server fails and the program is installed on a new one.
- **Expected:** The new install adopts the destinations through the marker (SAFE-2); keys and passwords come from the pen drive (P75).
- **Likely today:** Secrets are DPAPI machine-scope and cannot be decrypted elsewhere (Microsoft `CryptProtectData`) [inf].
- **Test:** Encrypt on the trial box, try to decrypt on another machine; then a fresh install using the pen drive.
- **Pass:** Setup asks for the secrets again and the destinations are adopted without re-uploading.
- **Priority:** Should.

### SC-56 Long rclone run while the watchdog checks
- **Happens:** The first upload or a weekly check runs for hours.
- **Expected:** The watchdog does not kill it (P95, P98).
- **Likely today:** The heartbeat is written by the scheduler tick (`core/sched/tick.go:119`), not by the worker, so it should stay fresh [code read]. Whether the tick can wait on the worker is not checked.
- **Test:** Part of Proof 15: a run longer than an hour with `--bwlimit`.
- **Pass:** Heartbeat fresh throughout; no kill.
- **Priority:** Must.

## Owner decisions needed

Settled on 2026-12-03:

- SC-23, SC-24: full compare and last chance 06:00 on 1 May (P84);
- SC-30: daytime Run now and Verify now allowed (P86);
- SC-44: never set the clock (P87); sync when in doubt on a non-domain-controller server (P166); on a domain controller no change and no resync (P171);
- SC-46: Indian time only (P89);
- SC-33: keep the program's wake and shutdown, with the NAS timers as fallback (P90);
- SC-20: staff read-only (P92);
- SC-16 (1): a case or spacing difference is the same folder (P85);
- SC-25: the old year folder is not used after 1 April (P111);
- SC-14: the NAS period is editable, the cloud period is the lifecycle rule (P112);
- SC-16 (2, 3): no repointing, staff restore the name; a deleted empty next-year folder is created again (P115, P116).

Still open:

1. **SC-27:** a suggestion is with the owner (`ACCEPTANCE.md` section 8, item 6).

Also settled on 2026-12-03: SC-12 (P135), SC-17 and SC-18 (P136), SC-43 (P137). SC-15: one mail, retried until sent (P164). SC-11: `--track-renames` on both targets (P174). SC-21: the next year activates on 1 January (P181). SC-23: P185, P186. A destination switched off: P165, P183. Odd names ending in a dot or space: P159, P184.

Tool and mechanism questions were settled (`ARCHITECTURE.md` section 23).
