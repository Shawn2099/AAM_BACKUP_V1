# Guide: moving to top-level financial-year folders

For the owner, for the client's IT contact and for whoever installs. Plain and short. Basis: P113, P161, P167, P173, P178, P65, P111, P179, P196, P241 to P243; naming rules from `v2/internal/core/fy/names.go` and `PRD.md` FY-3.

## Why

AAM Backup version 1 backs up **year folders** (P161). It looks only at the folders directly in the root of the data drive and picks the ones named like a financial year. Everything else on the drive is ignored, silently (P16). The client's report (June 2026) shows no such folders on the data drive: the work is arranged by department and client, with year folders far inside. Install waits until the move is done (P173), so the move itself is never copied to the NAS or the bucket and the first upload is a clean one.

## The folder names the program recognises

A year folder sits **directly in the root of the data drive**, for example `D:\FY26-27`. Rules from the code:

- Starts with `FY`. Capitals do not matter (`fy` and `Fy` are fine).
- Then the two years, one apart, April to March. `FY26-27`, `FY 26-27`, `FY_26_27`, `FY-26-27`, `FY2026-27`, `FY2026-2027` and `FY 26 - 27` are all read as the same year.
- The second year must be the first plus one. `FY26-28` does not match.
- Anything extra does not match: `FY26-27 old`, `FY26-27 (copy)`, `FY 26-27 final`, `FY2026`, `2026-27`. Such a folder is **not backed up and no warning is shown** (PRD FY-4: v1 does not warn about look-alikes).
- Recommended: one style for all years, `FY26-27`, `FY27-28`. The program keeps the name you give (P117). **Ask the client to create the current year's folder themselves, in one style, and to send us the exact name** (P196: the hand upload must use that exact name at the destinations). On 1 January the program creates next year's folder in the style of the current one if none exists (P182).
- Two folders for the same year (say `FY26-27` and `FY 26-27`) stop that year's backup, with a critical mail, until only one is left (P192, P196). Never make a second one.

## What the program backs up, by date

- At install: the current year, April to March. Today that is `FY26-27`.
- From 1 January: the next year as well (`FY27-28`) (P181, FY-1).
- From 1 April: the old year gets a final backup, then it is closed. Later changes to it are not backed up (P111, P179).
- Older year folders left at the drive root (`FY25-26` and before) are **not opened** by a fresh install (FY-9). The program does not back them up. Treat them as old years (below).

## How to move, safely

Do it outside office hours, with nobody working, and with Tally, Winman, Access and other programs closed. Tell staff first. Nothing is removed until the check says the copy is complete.

1. **Make the plan on paper first.** For each client folder: which part is current-year work (it goes into `FY26-27`) and which is older. The docs do **not** say how the folders inside a year folder must be arranged. The scale test used year, then `Clients`, then client, then work type, then month, but that is only the test's shape. Choose a simple layout with the client and use it for every year.
2. **Prefer a move on the same drive.** A move inside one drive only changes where the folder is listed. Nothing is copied, nothing can end half-done, permissions stay, and no free space is needed. This is the safest way (general Windows behaviour, not tested for this client).
3. **If data must go to another drive, copy, verify, then remove.** Copy the folder to the new place. Compare copy and original: same number of files, same total size, and a spot check of some files. Only when they match, and the client has agreed, remove the original. Keep the original for a week if space allows. The data drive had about 52 GB free in June, so a second full copy on the same drive is **not possible**; a move on the same drive, or a copy to the large other drive, is.
4. **Take a copy of the whole data drive first** if there is any doubt (an external disk or the other drive). Keep it until the new layout has been in daily use for some days.
5. **After the move, check the top level.** The drive root shows the year folder(s), the archive folder and whatever the client wants to keep outside the backup. Send the list of top-level folder names (survey item 11).
6. **Programs that point to old paths** (Tally data path, Winman, Access links, shortcuts, mapped drives, shares). The docs do not say how the client's programs are set up. Find out before the move which have a fixed folder path, and fix each one after it. Never move a live accounting database while it is open.

## US calendar-year work

The product does not distinguish US (calendar-year) work from Indian work (P243). It follows only the financial-year concept: work goes in the current FY folder; from 1 January to 31 March both the current and the next FY folder are in use; then the rollover (P84, P181, P218). After 1 April staff do not work in the old year's folder (P111).

## Old years

- Put old year folders into **one archive folder** at the drive root, with any name that does not look like a year (for example `Archive`). The program never touches it (P178).
- We upload the archive folder once by hand, outside the program, if the client wants it on the NAS and in the bucket (P178, CFG-8). Later changes inside it are not backed up.
- A closed year stays at the destinations as it is (P179). Nothing is moved or deleted at the year change, and staff must not move client folders between year folders in April (P205).

## After 31 March (P253)

- On the night of 1 April the program makes a final backup of last year's folder. After that it stops backing up last year's folder.
- Any change to last year's folder after that night is **not backed up**, and there is **no warning**.
- Save new work in the new year's folder.
- If you must change last year's files after 1 April, tell us first.

## Next year's folder

- Do not save work in next year's folder (for example `FY27-28`) before 1 January, or before the date set in the program's Settings.
- Files saved there earlier are **not backed up** until that date.
- The date is set in Settings > Financial year > "Overlap starts" (default 01-01). Setting it to 31 March makes the backup follow one year at a time. Only the nights of 31 March and 1 April then cover two years.

## What year mode does not back up

Everything outside the year folders: the archive folder, loose files in the drive root, other top-level folders. The client's report shows Tally, Winman, Access and SQL Server data on the server (P167). **Program data kept outside the year folders is not backed up in v1** (P242). Examples: Tally, Access or SQL Server data folders (P167). The client is told so in writing at install. Ask the client where that data lives, so the written note is accurate. The live Tally company must always be inside the current financial-year folder; when the books are split for a new year, the new Tally company goes into the new FY folder. Tally data in last year's folder is not backed up after its final backup on 1 April (P275, P253).

## Year folders are required

The client moves its data into top-level financial-year folders before install (P241). The pilot starts in year-folder mode (P249). The whole-folder mode stays a supported choice in the setup wizard (P248) and has its own tests, but it is not the plan for this client. If the move is not done, the install waits.

## First copies (P250)

The old archive is uploaded by hand, outside the program. The current year folder(s) are taken up by the program itself to the NAS and the cloud on its first nights; it makes the year marker. The first cloud copy may take days.
