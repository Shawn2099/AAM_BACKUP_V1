# AAM Backup: product requirements (draft 12, 2026-12-03)

Items marked **OPEN** are undecided; see section 9. Decision numbers (P*, C*) are in `DECISIONS.md`.

## 1. Purpose

A Windows program that automatically backs up an office's source folder to a NAS and to Google Cloud Storage (GCS) using rclone, runs by itself, and involves a person only when needed.

- First client: a CA firm with Indian and US clients; all work is saved in April–March FY folders (P65). Background is in `CONTEXT.md`.
- Must work on any supported server: nothing depends on one client's drive letters, sizes or hardware (P64). The lines below describe the first client.
- Windows Server 2016, normally on all day, sometimes off (P5). Install must also work on Windows 10 and 11 (C6).
- About 200 GB per year (P25).
- The source is a local disk (`E:`) on that server. The NAS is a second Windows server on the same local network (P36).
- `E:` is also a file share: staff work on it all day from their own PCs, so open files are normal (P50).
- The client owns the GCS bucket and the sending email account (P40). We support through remote desktop (P39).
- Firm staff receive the mails and call us for a restore or a breakage (P4, P28).

## 2. Priorities

1. **Core:** correct, automatic backup, including the year rollover. It must work every time.
2. **Add-ons:** mail, reports, dashboard. A failing add-on must never stop or falsify a backup.

## 3. Core: what is backed up

| ID | Requirement |
|---|---|
| CORE-1 | One source folder or drive, chosen by the user. |
| CORE-2 | **Whole mode:** everything under the source. |
| CORE-3 | **FY mode:** only financial-year folders (1 April to 31 March). Everything else is ignored (P16). |
| CORE-4 | Two destinations, NAS and GCS, both through rclone, each starting as a new, clean location (P21). |
| CORE-5 | Each destination mirrors the source (P24). |
| CORE-6 | Files deleted or changed at the source stay recoverable for 90 days: on the NAS in `_versions`, in GCS through bucket versioning and lifecycle (P24, P34). The NAS period is editable in settings; the cloud period is set in the bucket's lifecycle rule (P112). The owner confirms the bucket settings at setup, because today's cloud key cannot read them. |
| CORE-7 | Year copies, retired or not, are never removed (P30). Only files changed or deleted at the source leave the current copy. |
| CORE-8 | NAS and cloud back up the same files and years, but are configured, scheduled and tracked separately (P19, P42). Jobs run one at a time. A failed or unavailable destination never stops the other; a long run makes the other wait, at most for its time budget. A budget counts from when the run starts (P53). |
| CORE-9 | Scheduled runs happen without a user. Runs missed while the machine or destination was away are caught up. |
| CORE-10 | A backup is never reported as successful unless it was. |
| CORE-11 | Back up from a VSS snapshot of the source drive that exists only during the run (P67, P69). If none can be made, back up from the drive itself. Files that still cannot be read are skipped and named; everything else, deletions included, proceeds (P70). Office lock and temporary files (`~$*`, `~WRL*.tmp`, `Thumbs.db`, `desktop.ini`) are never backed up. |
| CORE-12 | The program records and judges only what it has backed up itself (P23). |

## 4. Core: financial years

Each destination keeps its own list of **open years**; every backup covers all of them. The date opens a year. Only a successful final backup, or the user, closes it.

| ID | Requirement |
|---|---|
| FY-1 | At install, open the current year; from 1 January to 31 March also the next year (P181). |
| FY-2 | On 1 January, use the next year's folder if any folder matching that year exists, else create it in the naming style of the current year's folder (P17, P181, P182). |
| FY-3 | Recognise folder names despite differences in case, spacing and similar, for example `FY26-27`, `fy 26-27` (P17). The copy keeps the source folder's name. Only `FYxx-yy` and such small variations are supported; otherwise use whole-drive mode (P113). |
| FY-4 | If two folders match one year, back up both and warn. If a folder looks like a year but does not match, show it to the user. |
| FY-5 | From 1 April, take a final backup of the old year, retrying daily until 30 April (P11, P15). The new year is backed up regardless. |
| FY-6 | A final backup counts only if it started on or after 1 April, skipped or locked no file, and passed verification (P14). |
| FY-7 | On success the old year retires: no more backups of it (P13). NAS and cloud retire separately. |
| FY-8 | After 30 April without success, backups of the old year stop. The dashboard offers **7 more days** (resume retrying) or **accept and retire** (P15). |
| FY-9 | Installed in April, only the current year is opened. A final backup is taken only of a year the program was already backing up (P23, P33). |
| FY-10 | After downtime over 31 December or 1 April, the missed steps happen on return. |
| FY-11 | While two years are open (January to March, and in April until the old year's final backup succeeds), every run backs up and tracks **both**, for each destination. One year failing or running out of time never hides or skips the other, and a run is successful only if every open year is. |

## 5. Core: correct time

| ID | Requirement |
|---|---|
| TIME-1 | Check the clock against internet time (P22). |
| TIME-2 | If the clock is verified wrong, **pause backups** and send a critical mail (P29). Show it on the dashboard. |
| TIME-3 | Resume by itself once the clock is right again, and catch up what was missed. |
| TIME-4 | If internet time cannot be reached, **no backup runs** and no old data is deleted; retry, resume when it is confirmed, and alert (P55). The next year folder is still created (P56), unless the date is plainly wrong (P68). |
| TIME-5 | Dates recorded while the clock was wrong must never stop later backups silently. |

## 6. Safety

| ID | Requirement |
|---|---|
| SAFE-1 | A missing or empty source never empties a destination. |
| SAFE-2 | A destination that is not the one set up for this install is not written to until the user accepts it. |
| SAFE-3 | Deletions at the source are applied in the same run, not held. The files stay recoverable for 90 days (CORE-6, P43). |
| SAFE-4 | Unusually many deletions are a **critical** event: one mail with the count and folders, and show it on the dashboard. The limit is configurable (P45, one mail per P164). |
| SAFE-5 | That mail is retried until it is actually sent (P45). |
| SAFE-6 | On the NAS, a file leaves the main copy only by being moved to `_versions` (P46). A skipped file may be left there with no copy in the main folder, and is purged after 90 days; this is accepted (P70). In the cloud, GCS versioning keeps old versions; the owner confirms it is on, 90 days with no count limit (P74). |
| SAFE-7 | An unreadable file or folder does not stop other files being copied or other deletions being applied (P70). Everything under a folder that cannot be listed is left untouched in the backup. |

## 7. Verification

| ID | Requirement |
|---|---|
| VER-1 | Verification is selectable in settings, per destination (P18, P19). |
| VER-2 | Default: quick check after each backup, full comparison weekly (P18). |
| VER-3 | Verification can be run by hand. |

## 8. Add-ons

| ID | Requirement |
|---|---|
| CFG-1 | Schedules, frequencies and times are configurable, separately for NAS and cloud (P19). Anything from daily to monthly (P31), plus manual only and off. |
| CFG-3 | By default all jobs, including the weekly check, run between 23:00 and 06:00, every day of the week (P57, P62): NAS at 23:00, then cloud; the weekly check on Saturday night for the NAS and Sunday night for the cloud (P88). At the window end no new file is started and files in progress finish (P80); nothing else runs past it or in the daytime; what was missed or cut off is done the next night (P73). Times, run-time budgets and speed limits, including no limit, are adjustable (P37). |
| CFG-4 | The large first upload is a separate task (P58). |
| CFG-5 | The installer asks for the install location, mail settings and other required details and does all setup itself. Everything entered, except the install location, can be edited later in the dashboard (P110). |
| CAP-1 | Warn when the NAS is 80% full. Never delete to make room. |
| AUD-1 | Each person has their own login (P44). Any logged-in user may approve. Every approval, settings change and manual run is recorded with who, when and what (P38). An admin adds and removes logins. |
| CFG-2 | A manual-only destination still reminds the user when its copy is old and before the April deadline (C3). |
| NAS-1 | The NAS is normally off: wake it, back up, check, shut it down (P59). Waking and shutdown are optional settings, for a NAS that stays on (P64). |
| MAIL-1 | Two recipient lists: alerts and reports (P28). |
| MAIL-2 | Mail only critical and urgent matters; no spam. Everything else stays on the dashboard (P35, C1). Scheduled reports are mailed. |
| MAIL-3 | Backups that have stopped are noticed within 24 hours where the machine is on (P8). A powered-off machine is covered only if the optional outside heartbeat is set up (P100). |
| REP-1 | Weekly and monthly reports by mail, with configurable timing. The weekly report shows backed up or not per destination and year, deletions, uncopied files and space left (P41). |
| UI-1 | Dashboard: status, settings, run now, verify now, and the decisions the program asks for. |
| OPS-1 | Install by EXE, with upgrade and rollback. Updates are run by hand (P41). |

## Later rulings

| Topic | Rule |
|---|---|
| Final year backup | May be made without a snapshot if nothing was skipped and the check passed; includes a full comparison; last chance is the night of 30 April, ending 06:00 on 1 May (P83, P84). |
| Year folder names | A difference only in capitals or spaces is the same folder (P85). A backed-up year folder is never recreated (P78). |
| Manual actions | "Run now" and "Verify now" work in the daytime (P86). |
| Wrong clock | Ask Windows to resync and alert; never set the clock (P87). |
| Weekly check | NAS Saturday night, cloud Sunday night (P88). |
| NAS | Staff read-only; only the backup user writes (P92). |
| Mail and watchdog | Mail only on trouble plus reports; watchdog stops after 3 restarts; its mail goes to the firm and us; no alarm for a run still progressing (P93 to P95). |
| Time zone | Indian time only in the first version (P89). |
| Watchdog | Sends alerts only; reports come from the main program (P96). It may kill or restart the service only when it is proven frozen (P98). |
| Accepted delays | Changes made between two backups, or missed at the end of a window, wait for the next backup; nothing extra is built for them (P97). |
| Self-repair | When confident, the program copies again the files a full check found different (P99). |
| Outside heartbeat | Optional: the first version can ping one; nothing requires it (P100). |
| Client server | Stays on Windows Server 2016 (P101), whose extended support ends 13 January 2027 (Microsoft's listed end). |

## Out of scope for now

Restore features (P20), bulk backup of old years (P23), watching retired years for changes (P13), running an outside heartbeat service of our own (the first version can ping one; using it is optional, P100), the large first upload, handled as a separate task (P58), ransomware protection (P9), UI redesign (C5).

## 9. Open items

Requirement questions: `SCENARIOS.md`, "Owner decisions needed". Design and tool questions are settled (`ARCHITECTURE.md` section 23).

Critical mail (approved, P49): backups failing or stopped, wrong clock, unusually many deletions, old year not finished, destination full or unrecognised, files uncopied for several days.
