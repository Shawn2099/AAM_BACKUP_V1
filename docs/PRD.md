# AAM Backup: product requirements (draft 7, 2026-12-03)

Items marked **OPEN** are undecided; see section 9. "(proposed)" marks a detail suggested but not yet confirmed. Decision numbers (P*, C*) are in `DECISIONS.md`.

## 1. Purpose

A Windows program that automatically backs up an office's source folder to a NAS and to Google Cloud Storage (GCS) using rclone, runs by itself, and involves a person only when needed.

- One firm now; built to be general (P3).
- Windows Server 2016, normally on all day, sometimes off (P5). Install must also work on Windows 10 and 11 (C6).
- About 200 GB per year (P25).
- The source is a local disk (`E:`) on that server. The NAS is a second Windows server on the same local network (P36).
- `E:` is also a file share: staff work on it all day from their own PCs, so open files are normal (P50).
- The client owns the GCS bucket and the sending email account (P40). We support through remote desktop (P39).
- Firm staff receive the mails and call us for a restore or a breakage (P4, P28).

## 2. Priorities

1. **Core:** correct, automatic backup, including the year rollover. It must work every time.
2. **Add-ons:** mail, reports, dashboard. A failing add-on must never stop or falsify a backup (proposed).

## 3. Core: what is backed up

| ID | Requirement |
|---|---|
| CORE-1 | One source folder or drive, chosen by the user. |
| CORE-2 | **Whole mode:** everything under the source. |
| CORE-3 | **FY mode:** only financial-year folders (1 April to 31 March). Everything else is ignored (P16). |
| CORE-4 | Two destinations, NAS and GCS, both through rclone, each starting as a new, clean location (P21). |
| CORE-5 | Each destination mirrors the source (P24). |
| CORE-6 | Files deleted or changed at the source stay recoverable for 90 days: on the NAS in `_versions`, in GCS through bucket versioning and lifecycle (P24, P34). The owner confirms the bucket settings at setup, because today's cloud key cannot read them. |
| CORE-7 | Year copies, retired or not, are never removed (P30). Only files changed or deleted at the source leave the current copy. |
| CORE-8 | NAS and cloud back up the same files and years, but are configured, scheduled and tracked separately (P19, P42). Jobs run one at a time. A failed or unavailable destination never stops the other; a long run makes the other wait, at most for its time budget. A budget counts from when the run starts (P53). |
| CORE-9 | Scheduled runs happen without a user. Runs missed while the machine or destination was away are caught up. |
| CORE-10 | A backup is never reported as successful unless it was. |
| CORE-11 | Open and locked files are backed up from a VSS snapshot of the source drive (P51). If a snapshot cannot be made, back up from the drive itself (P54): copy new and changed files, apply no deletions, and such a run never counts as a final year backup (proposed). Office lock and temporary files (`~$*`, `~WRL*.tmp`, `Thumbs.db`, `desktop.ini`) are never backed up (proposed). |
| CORE-12 | The program records and judges only what it has backed up itself (P23). |

## 4. Core: financial years

Each destination keeps its own list of **open years**; every backup covers all of them. The date opens a year. Only a successful final backup, or the user, closes it.

| ID | Requirement |
|---|---|
| FY-1 | At install, open the current year; from 31 December to 31 March also the next year. |
| FY-2 | On 31 December, use the next year's folder if it exists, else create it (P17). |
| FY-3 | Recognise folder names despite differences in case, spacing and similar, for example `FY26-27`, `fy 26-27` (P17). The copy keeps the source folder's name. |
| FY-4 | If two folders match one year, back up both and warn. If a folder looks like a year but does not match, show it to the user. |
| FY-5 | From 1 April, take a final backup of the old year, retrying daily until 30 April (P11, P15). The new year is backed up regardless. |
| FY-6 | A final backup counts only if it started on or after 1 April, skipped or locked no file, and passed verification (P14). |
| FY-7 | On success the old year retires: no more backups of it (P13). NAS and cloud retire separately. |
| FY-8 | After 30 April without success, backups of the old year stop. The dashboard offers **7 more days** (resume retrying) or **accept and retire** (P15). |
| FY-9 | Installed in April, only the current year is opened. A final backup is taken only of a year the program was already backing up (P23, P33). |
| FY-10 | After downtime over 31 December or 1 April, the missed steps happen on return. |

## 5. Core: correct time

| ID | Requirement |
|---|---|
| TIME-1 | Check the clock against internet time (P22). |
| TIME-2 | If the clock is verified wrong, **pause backups** and send a critical mail (P29). Show it on the dashboard. |
| TIME-3 | Resume by itself once the clock is right again, and catch up what was missed. |
| TIME-4 | If internet time cannot be reached, **no backup runs** and no old data is deleted; retry, resume when it is confirmed, and alert (P55). The next year folder is still created (P56). |
| TIME-5 | Dates recorded while the clock was wrong must never stop later backups silently. |

## 6. Safety

| ID | Requirement |
|---|---|
| SAFE-1 | A missing or empty source never empties a destination. |
| SAFE-2 | A destination that is not the one set up for this install is not written to until the user accepts it. |
| SAFE-3 | Deletions at the source are applied in the same run, not held. The files stay recoverable for 90 days (CORE-6, P43). |
| SAFE-4 | Unusually many deletions are a **critical** event: mail with the count and folders, once a day for 3 days, and show it on the dashboard. The limit is configurable (P45). |
| SAFE-5 | That mail is retried until it is actually sent (P45). |
| SAFE-6 | On the NAS, a file leaves the main copy **only after its old version is in `_versions`**. If that cannot be done, the file stays and an alert is raised (P46). In the cloud, GCS versioning does this; the program only needs it confirmed as switched on. |
| SAFE-7 | An unreadable file or folder does not stop other files being copied or other deletions being applied. The backup copy of an unreadable file, and everything under a folder that cannot be listed, is left untouched (P47). |
| SAFE-8 | A changed file that cannot be read or copied keeps its older copy in the main folder. |

## 7. Verification

| ID | Requirement |
|---|---|
| VER-1 | Verification is selectable in settings, per destination (P18, P19). |
| VER-2 | Default: quick check after each backup, full comparison weekly (P18). |
| VER-3 | Verification can be run by hand. |

## 8. Add-ons

| ID | Requirement |
|---|---|
| CFG-1 | Schedules, frequencies and times are configurable, separately for NAS and cloud (P19). Anything from daily to monthly (P31), plus manual only and off (proposed). |
| CFG-3 | Default timings stay as today: NAS daily 01:00, cloud daily 18:00, weekly check Sunday 06:00. Run-time budgets and speed limits, including no limit, are adjustable (P37). |
| CFG-4 | A large first upload continues over several nights (proposed). |
| CAP-1 | Warn when the NAS is 80% full. Never delete to make room (proposed). |
| AUD-1 | Each person has their own login (P44). Any logged-in user may approve. Every approval, settings change and manual run is recorded with who, when and what (P38). An admin adds and removes logins. |
| CFG-2 | A manual-only destination still reminds the user when its copy is old and before the April deadline (C3). |
| NAS-1 | Optional Wake-on-LAN before, and shutdown after, a NAS backup. |
| MAIL-1 | Two recipient lists: alerts and reports (P28). |
| MAIL-2 | Mail only critical and urgent matters; no spam. Everything else stays on the dashboard (P35, C1). Scheduled reports are mailed. |
| MAIL-3 | Backups that have stopped are noticed within 24 hours where the machine is on (P8). A powered-off machine is not covered until the heartbeat service is added (P27). |
| REP-1 | Weekly and monthly reports by mail, with configurable timing. The weekly report shows backed up or not per destination and year, deletions, uncopied files and space left (P41). |
| UI-1 | Dashboard: status, settings, run now, verify now, and the decisions the program asks for. |
| OPS-1 | Install by EXE, with upgrade and rollback. Updates are run by hand (P41). |

## Out of scope for now

Restore features (P20), bulk backup of old years (P23), watching retired years for changes (P13), external heartbeat (P27), ransomware protection (P9), UI redesign (C5).

## 9. Open items

None.

Critical mail (approved, P49): backups failing or stopped, wrong clock, unusually many deletions, old year not finished, destination full or unrecognised, files uncopied for several days.
