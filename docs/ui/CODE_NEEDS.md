# What the code needs for the 2.1.1 design

Standing list. Update it after every screen. "Today" paths are under `v2/internal/`, read at commit `8c48a17a` (read only, not run).
State: **missing** (not there), **partly** (data or logic exists, not shown or not complete), **bug** (seen while reading, not tested).

## Features

| # | Need | Screens | Today | State |
|---|---|---|---|---|
| C1 | Choose any combination of weekdays for each destination | S1, wire labels, scoreboard | `core/schedule/spec.go`: daily, one weekday, or one day of the month | missing |
| C1a | Weekly check when its night is not a chosen day | S1, destination cards | `core/verify/fullcheck.go` `IsCheckNight`: fixed NAS Saturday, cloud Sunday | missing. Rule decided: run with the next ticked day's backup |
| C1b | "Next backup", missed-backup and overdue alarm (AAM-SYS-03) follow the chosen days | D screens, E1 | `core/schedule/due.go`, watchdog | check each |
| C1c | Setup wizard, `aam` command line, old settings files and rollback accept the new schedule text | none | `config`, `setup` | missing |
| C2 | Personal accounts (name, password, role) replace the two shared logins | L1, U1 | `web/auth.go` roles `admin` and `viewer` | done (P281) |
| C2a | First admin at install; the last admin cannot be removed; move from the two old passwords on upgrade | U1 | `cli` `set-password` | missing |
| C2b | New words for "Log in with the admin password" and "The admin password"; "Clear the viewer password" goes | L1, S1, U1 | `web/gate.go`, `web/h_password.go` | missing |
| C3 | "Who did what" page and report section, with the real name; keep the records long enough | U2, RP2 | `store/configchanges.go` records `web:admin`; `core/maint/housekeeping.go` deletes old rows | done (P281, P282) |
| C4 | Email is down: banner **and** the list of emails that wait | D14 | `web/banners.go` banner only; table `notifications` | partly |
| C5 | "Send report now" | D1, RP1 | only `aam run weekly_report` / `monthly_report`; `web/h_trigger.go` refuses | done (P282) |
| C6 | Count of files the NAS backup copied or fixed, with folders | RP2 | not stored by folder | missing |
| C7 | Button "I changed the drive" | P1 | `store.SetSourceVolumeSerial` | partly |
| C8 | Button "I turned on bucket versioning" | S1, P1 | setting only | partly |
| C9 | Week scoreboard (worst result of the FY folders per day) | D screens | 30-night strip in `web` | partly |
| C10 | "Needs your action" also lists problems with no destination | D screens, P1 | `web/view.go` | partly |
| C11 | Emails: one layout, numbered steps, button, fault code, one email for both FY folders | E1 to E3 | `notify/templates`, `notify/compose.go` | partly |
| C12 | Reports: one-line verdict, human sizes, last good backup in the PDF, PDF link on the page | RP1 to RP3 | `report/`, `web/h_reports.go` | partly |
| C13 | Large-deletion email thresholds in Settings | S1 | fields removed in wave 2 | done (P286) |
| C14 | Settings shows source mode and weekly check nights | S1 | not on the page | done |
| C15 | Files in the last backup per FY folder on the source card | D screens | stored per backup, not on the status page | partly |
| C16 | PROGRESS 2.1.1 items 8 ("off" for early next-year folder), 9, 10, 11 | S1, H2, D5, E1 | see `docs/PROGRESS.md` | missing |
| C17 | Fault texts that say "run details" and "latest runs" must say "Backup history" | cards, E1 | `core/faults/catalog.go` AUD-01, SYS-03 | missing |
| C21 | DST-15 says "year folders"; the glossary says "FY folders" | D18, E1 | `core/faults/catalog.go` DST-15 | missing |
| C18 | First backup progress as size copied of total | D10 | not checked | check |
| C19 | Dashboard states with their own headline (source, destination, FY folder, overdue, stopped) | D17 to D26 | one status page; not checked per state | check |
| C20 | Confirm step ("Press this button?") before each decision | P1, D8 | buttons post at once (`decisions.html`) | done (P282) |

## Look and page technology

| # | Need | Today | State |
|---|---|---|---|
| T1 | New stylesheet, built from the approved screens and served by AAM Backup itself | `web/static/app.css` | missing |
| T2 | Inter font and icons stored in the program (needs `font-src 'self'`) | `web/server.go:55` allows styles and images from itself only | missing |
| T3 | Dark theme: keep it or drop it | `app.css` has light and dark | **owner to decide later** |

## Seen while reading

| # | Finding | Where |
|---|---|---|
| B1 (fixed) | The "files not backed up for 3 nights" prompt reads `path` and a number `days`; the writer passes `paths` and a text | `web/prompts.go`, `notify/runfacts_io.go` |
| B2 (fixed, P283) | "Use this destination" shows on the no-marker problem whose steps say not to press it | `web/prompts.go`, `core/faults/catalog.go` DST-10 |
| B3 (fixed) | "Folders with the most deletions" reads `plan.top_folders`; no writer found | `web/h_runs.go` |
| B4 | The "Firm name" hint says it shows at the top of pages; the page header is fixed text | `web` `layout.html` |
| B5 | Some password errors show internal text ("password: too short") | `web/h_password.go`, `h_secrets.go` |
| B6 | Email steps run together in HTML | `notify/templates` |
