# UI changes to make in the next round (started 2026-12-03)

The dashboard is not redesigned during the core build: something else is planned for it (P129, C5). This file records every UI change the core build makes necessary, so the next round can take them in one go.

## Rules for the core build

- Change the UI only where the build would otherwise not compile, or where a page would show something false (for example a removed status or a removed button).
- Keep such edits as small as possible and list them under "Done during the core build".
- Everything else goes under "To do in the UI round". The core must still offer the action or the information without the page: through the command line (`aam ...`) or the existing HTTP handlers, and in the run records.
- Anyone adding an entry gives: what the user needs to see or do, where the data or action already exists, and the decision or scenario it comes from.

## Done during the core build

| Date | Change | Why |
|---|---|---|
| — | — | — |

## To do in the UI round

| # | What the user needs | Where the core provides it | Source |
|---|---|---|---|
| 1 | Statuses: SKIPPED_FILES replaces LOCKED_FILES; COPY_ONLY is gone; wording and colours | `core/status` | Arch. 13 |
| 2 | Deletion approval pages and prompts removed; instead a notice of a large deletion with count and folders | incidents | P43, P45 |
| 3 | "Backed up without a snapshot" on a run and on the status page; critical after several nights | run detail | P54, Arch. 5 |
| 4 | List of skipped paths per destination and year, with first and last night | skipped-paths record | P70, Arch. 6 |
| 5 | Clock state banner: paused (wrong clock, or cannot check), with since when | clock gate state | P29, P55 |
| 6 | Accept a new source volume; switch the source drive or folder, with the checks' results | decision + settings | P119, P123 |
| 7 | Confirm bucket versioning (who, when); cloud blocked until confirmed | settings | P121, Arch. 8 |
| 8 | Year states per destination: open, final due, held, retired; "7 more days" and "accept and retire" (exists; check wording) | `core/fy` state | P15, P84 |
| 9 | Year folder problems: renamed or missing (stopped), two folders for one year, a folder that looks like a year but does not match | year-folder record | P78, P115, FY-4 |
| 10 | Settings: night window, budgets (NAS 3 h default), check nights, NAS versions period (minimum 30 days), wake and shutdown on or off | config | P112, P120, P121 |
| 11 | Verify now result: "changed since backup" listed apart from faults; "nothing to compare" | check result | P118 |
| 12 | Self-repair result: recopied files, files still different, repair not attempted because too many differ | check result | P99, P121 |
| 13 | NAS 80% full warning; space used by old versions | measurements | CAP-1 |
| 14 | First upload in progress, with progress, instead of failure wording | run detail | P76 |
| 15 | Watchdog and mail health: last watchdog pass, "mail is not sending", stored unsent mails | watchdog state, outbox | P94, SC-41 |
| 16 | Setup check results after install and on demand (snapshot test, shadow storage, recovery actions, update restart time, NAS password expiry, pen drive) | `doctor` | Arch. 17 |
| 17 | Per-person logins; an admin adds and removes them; audit trail view | to be built | P44, P48, P38 |
| 18 | Manual-only and off per destination; reminders for a manual-only destination | to be built | C3, CFG-1 |
| 19 | "Send report now" | to be built | STATUS section 1 |
| 20 | Settings take effect without a restart; the page must not say "saved" before they do | R7 | R7 |
| 21 | Whole-drive mode always shows "Action needed"; extra whole-drive row in year mode | `web/view.go:106` | A9 |
| 22 | HTML reports lose their styling in the dashboard | `web/h_report_download.go:66` | A12 |
| 23 | Show files saved outside year folders; say that an early next-year folder is not protected until 31 December. Only if the warning is reliable and accurate (P136): exact name rules, no guessing | year-folder record, source listing | SC-17, SC-18 |
