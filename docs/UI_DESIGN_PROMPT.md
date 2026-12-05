# Prompt: AAM Backup 2.1.1 UI and UX design (for a new agent session)

Copy this whole file into a new session as its first message, or tell the session: "Read `docs/UI_DESIGN_PROMPT.md` and do what it says."

---

## 1. Your one job

You design the **user interface and user experience** of AAM Backup 2.1.1: the dashboard, its pages, the emails and the weekly and monthly reports.

The aim: **anyone who looks at any screen understands it at once.** In 5 seconds a person must know:
1. Are my files safe? (yes / no / needs attention)
2. If not, what must I do, and which button do I press?

You make designs only, in **Google Stitch through the Stitch MCP tools**. You do **not** write or change Go code, templates or tests. A later session builds your approved designs.

## 2. The product, in short

- **AAM Backup** is a Windows backup program (one Windows service, `aam.exe`) made by Innovizta Technologies for the client firm **Abic & Mani** (AAM = Abic & Mani). Always write the full name **"AAM Backup"** for the program, never bare "AAM".
- Every night it copies the files of **the main server** to two places:
  - **the NAS**: a second Windows server in the office. It is normally turned off; AAM Backup turns it on, copies, and turns it off again.
  - **the cloud**: a Google Cloud Storage bucket (off-site copy).
- **Financial-year folders.** The files on the main server live in year folders named like `FY26-27` (Indian financial year, 1 April to 31 March). Only files inside year folders are copied. From 1 January the next year's folder (for example `FY27-28`) is also copied, so from January to March **two** year folders are copied. On 1 April the old year gets its last full backup and is then **closed** (kept forever, never copied again). If that last backup does not succeed by 30 April, the year is held and the admin chooses on the dashboard: **"Try for 7 more days"** or **"Accept and stop backing up this folder"**. There is also a **whole-folder mode** without year folders.
- **Checks.** Every backup compares sizes and dates. Once a week (NAS Saturday night, cloud Sunday night) a **weekly check** compares every file and repairs differences. The button for an extra check now is **"Verify now"**.
- **Problems** have a fault code (for example `AAM-NAS-02`) and plain words. Email is sent when a problem starts and when it is solved ("one email per problem"; only critical problems repeat every 7 days, P164/P278).
- **The readers are non-technical office staff.** They know only three things: **the main server, the NAS, the cloud.** The client's server is often turned off (about twice a month), the internet is mostly fine, the NAS may be off for days, and staff may not read emails or the dashboard for weeks. The design must still make the state obvious.

## 3. Read these first (in this repo, branch `ui`)

| File | Why |
|---|---|
| `docs/GLOSSARY.md` | **The wording rules. Every word on every screen follows it.** (the NAS / the cloud / the main server, "Verify now", "problem" not "incident", "email", "log in", STE sentence rules) |
| `docs/UI.md` | The full list of UI needs collected during the build (items 1 to 48 and the 2.1 wave 2 table). Every item there must have a place in your design or a written reason why not |
| `docs/CLIENT_SCENARIOS.md` | The client's real situations S1 to S12 (server off, NAS off long, cloud only, clock wrong, nobody reads email, accounts and audit trail) |
| `docs/CLIENT_YEAR_FOLDERS_GUIDE.md` | The year-folder logic in plain words |
| `docs/PROGRESS.md`, section "Release 2.1.1 (planned)" | The 2.1.1 scope: design first, then emails, dashboard, reports, accounts and audit trail; items 9 to 15 from the 2026-12-05 scenario review |
| `docs/DECISIONS.md` P164, P253, P275, P276, P277, P278, P279 | Owner decisions that the design must follow |
| `v2/internal/web/server.go` (route table) and `v2/internal/web/templates/` | What the dashboard has today (pages, forms, buttons) |
| `v2/internal/web/prompts.go` | The decision buttons (year held, destination off, etc.) |
| `v2/internal/core/faults/catalog.go` | Every problem: code, title, plain text, steps |
| `v2/internal/notify/templates/*.tmpl` | Today's emails (action, warning, resolved, info) |
| `v2/internal/report/` | Today's weekly and monthly reports |

Read, do not change, the code.

## 4. The Stitch project: build on it, do not start again

- Project: **AAM Backup Dashboard**, id `1613888672443770506`, link: https://stitch.google.com/projects/1613888672443770506
- **Use the Stitch agent in "Agent" mode, not "Balanced".** Through the MCP tools, pass `modelId: "GEMINI_3_8_FLASH"` on every `generate_screen_from_text` and `edit_screens` call. Never use Flash-Lite.
- Existing screens (use `list_screens`; read HTML with `download_file` on the `htmlCode.name`):

| Screen | Id | Use |
|---|---|---|
| AAM Backup Dashboard — Visual Map | `node_983580380072987746` | **The base design. The owner likes it.** |
| AAM Backup Settings | `node_d08238d29a454b9186e325db08819d60` | Starting point for Settings |
| Dashboard: All 9 Scenarios (Interactive) | `node_10951263158638218494` | Ideas for states |
| Scenario: Hybrid (Auto + Manual) | `node_5568378542645640717` | Manual-only destination state |
| Scenario: Cloud Only (Office Off) | `node_6611747810281946831` | NAS off state |
| Scenario: Failures & Approval | `node_6952091999418361668` | Problems and decision buttons |
| Runs List & Run Details | `node_11155342095200696191` | Backup history |

**Keep from the Visual Map (the owner's choice):**
- The overall theme: light canvas `#f6f7f9`, white cards, navy `#1b314b` for the primary card and buttons, green `#0d6e45` / `#e5f6ee` for "safe", red `#b91c1c` / `#fee2e2` for "failed", Inter font, rounded-2xl cards, soft borders `#dfe5ed`.
- **The source folder card with the folder name, and the wires (SVG connectors) from it to each destination card** (the NAS card and the cloud card), with the schedule time as a label on each wire. Keep this "map" as the heart of the dashboard.
- The big plain headline ("Your files are safe in 2 places").
- The weekly scoreboard (Mon to Sun, pass / fail per destination).
- Short "Recent backups" list in plain words, and the Reports box.

**Change in the Visual Map (it is a mock-up with wrong names and missing parts):**
- Names must follow the glossary: **"the NAS"** and **"the cloud"** (not "Office Copy" / "Online Copy"); "the main server" (not "Your Office Files / Main drive"). You may keep a short plain subtitle, for example "the NAS (in the office)".
- The source card shows the **year folders** with their names, for example `FY26-27`. From January to March it shows **two** year folders, each with its own wire to both destinations. A closed year is shown greyed ("closed, kept safe"), with no wire. In whole-folder mode it shows the one folder.
- Each wire shows its state: green = last backup good; amber = needs attention; red = failed; grey dashed = off or not yet run. Colour is never the only sign: add an icon and a word.
- Real times in IST and the real schedule (example: cloud 21:45, NAS 21:46), "last good backup" and "next backup" on each destination card.
- The weekly check result and the next check night on each destination card.
- A clear **"Needs your action"** area at the top when anything is open (see section 6), above the map.
- No bare "AAM". No "audit", "incident", "sync", "replica", "LAN", "AES" or other jargon in staff text.
- The real dashboard uses **no JavaScript** (strict content security policy: every control is a plain HTML form or link; `<details>` is fine). Do not design anything that needs JavaScript to work (no toasts, no client-side tabs, no live counters). Mark mock-up-only behaviour clearly.

Do not delete existing screens. Edit them with `edit_screens`, or make a new version next to the old one, named clearly (for example "v2.1.1 Dashboard — all good").

## 5. Screens to design

Make each screen at desktop width (1280) and check that it also works on a phone (one column, 16 px side margins, no side scroll).

1. **Dashboard (status page).** The map, the "Needs your action" area, the weekly scoreboard, recent backups, year folders, reports box. Design these **states** (one screen each, or one screen with clear variants):
   - all good (one year folder); all good January to March (two year folders);
   - the NAS did not turn on / cannot be reached (problem open for 4 nights);
   - the cloud failed (one night, then solved);
   - the main server was off last night (missed backup, caught up next night);
   - backups paused because the server clock is wrong (banner: since when, next check);
   - 1 April: last backup of the old year running; old year held after 30 April with the two buttons;
   - a backup running now (which year folder, started at, which destination);
   - first upload in progress (progress, not failure wording);
   - a destination turned off ("Off since <date>", greyed) and a manual-only destination;
   - whole-folder mode;
   - some files skipped because they were open (list per year folder);
   - file names that cannot be backed up (name ends in a dot or a space);
   - email is not sending (watchdog and email health).
2. **Problem detail / decisions page.** One card per open problem: plain title, what happened, what AAM Backup did, what you must do (numbered steps), the buttons, since when, and the fault code small at the bottom.
3. **Backup history** (list) and **backup detail** (one backup): status in words, which year folder, which destination, started, ended, files copied, files skipped and why, check result, repair result, "backed up without a snapshot" and why.
4. **Settings** (guided form; today's sections are the starting point): source folder and mode, year folders (next-year start date), destinations (NAS, cloud; on, manual only, off), schedule, time limit, weekly check nights, old versions period, email (recipients, support list, test email), passwords (NAS, email app password, cloud key upload), dashboard logins, safety limits, restart. Show a plain hint under every field and an error in plain words under a wrong field.
5. **Restore** page (how to get files back from the NAS or the cloud, step by step).
6. **Reports** page and the **weekly and monthly report** layout (HTML and PDF): one-line verdict at the top, per destination and year folder: last good backup, nights good / failed, last check and its result, **number of files the NAS backup had to copy or fix, with their folders** (P279 item 13), open problems, closed problems, who changed what (audit trail).
7. **Emails**: one layout for all kinds (problem, warning, solved, information, report). Subject `[AAM Backup CRITICAL] …`, `[AAM Backup ACTION] …`, `[AAM Backup RESOLVED] …`, `[AAM Backup REPORT] …`. Body: one-line summary, what happened, what to do (steps), button "Open the AAM Backup dashboard", fault code small. **One email per problem per destination**, listing both year folders when two are affected (P279). The NAS IP address may be shown (owner: fine).
8. **Log in** page and the **"AAM Backup is restarting"** page.
9. **New in 2.1.1: user accounts and audit trail.** Admin page: list of users, add user, remove user, reset password, role (admin / viewer). Audit trail page: who did what and when (settings changed, button pressed, password changed, decision made), with a filter by person and date. Today there are only two shared logins (admin and viewer).
10. **First run / empty states:** before the first backup, no problems, no history yet.

## 6. Buttons and features that must have a place

Quote button texts exactly. Keep today's texts unless you propose a better plain text; list every rename in your plan so the build can change code and tests together.

**Every day**
- `Run backup now` (per destination; while paused by the clock it says the backup waits for the clock)
- `Verify now` (per destination: the full file check)
- Download weekly report / monthly report; **`Send report now`** (new, UI.md item 19)
- Backup history and backup detail
- Restore (step-by-step page)
- `Log in`, `Log out`

**Decisions (from `prompts.go`)**
- `Try for 7 more days` and `Accept and stop backing up this folder` (old year held)
- `Back up this FY folder for 7 more days` and `Stop backing up this folder (keep the backup)`
- `Close these problems` (destination turned off; P165, P183)
- `Use this destination` (new empty NAS folder or cloud prefix after a layout block)
- Acknowledge a changed source drive (UI.md items 6, 33, 34)
- Confirm cloud bucket versioning (UI.md item 7)

**Settings (admin)**
- `Save settings`, `Check now` (tests the NAS, cloud and email connections), `Send test email`
- `Upload key` (cloud key), `Save NAS password`, `Save app password` (email)
- `Use this folder` (folder picker for the source)
- `Change password`, `Clear the viewer password`
- `Restart AAM Backup`, `Restart AAM Backup now`
- **New:** users (add, remove, reset password, role), audit trail view

**Information that must be visible (see `docs/UI.md` for details)**
- Per destination and year folder: state, last good backup, next backup, last weekly check and its result, next check night.
- Open problems, each with what to do. Dashboard-only problems without a destination (UI.md item 48).
- Files skipped because they were open; names that cannot be backed up.
- NAS free space and space used by old versions; 80% full warning.
- Clock banner (paused because the clock is wrong; since when; next check; "backups started again at").
- Watchdog and email health ("email is not sending", unsent emails waiting).
- Number of files the NAS backup copied or fixed (weekly report, P279).
- Year folder states: open, last backup due, held, closed; next year's folder starts on 1 January (setting).
- Files saved outside year folders are not backed up (only if the warning is exact, UI.md item 23).

## 7. Design rules

- Wording: `docs/GLOSSARY.md`, always. Short sentences, active voice, steps as commands ("Turn on the NAS."). Never "tonight": say "in the next backup".
- One main message per screen. The most important thing is the biggest thing.
- Status = colour + icon + word ("Safe", "Needs attention", "Failed", "Off"). Never colour alone.
- Every problem says what to do and which button to press. No dead ends.
- Show times as "Last night, 21:46" or "5 Dec, 21:46", IST, 24-hour clock.
- Numbers with thousands separators; sizes in GB/MB.
- Accessible: contrast at least 4.5:1 for text, visible keyboard focus, real buttons and links, labels on every field.
- Works without JavaScript (see section 4).
- Consistent names everywhere (dashboard, emails, reports, settings): one name for one thing.

## 8. How to work

1. Read section 3. Download the HTML of every existing screen. Write `docs/ui/DESIGN_PLAN.md`: the screen list, the states, every UI.md item mapped to a screen (or "not in 2.1.1: why"), and any button rename you propose.
2. Show the plan to the owner and wait for "yes" before designing many screens.
3. Start with the Dashboard "all good" state by **editing the Visual Map** (keep theme, folder card and wires). Then the other states, then the other screens.
4. After each screen, record its Stitch screen id, title and state in `docs/ui/SCREENS.md`, and show it to the owner (a screenshot via `download_file` of `screenshot.name`, or the Stitch link).
5. Change what the owner asks. The owner approves each screen.
6. At the end write `docs/ui/HANDOFF.md` for the build session: per screen the layout, the data each part needs and where it comes from today (file and function), every button with its route (`server.go`), the empty and error states, and the wording.

**Git:** work on a branch from `ui` (for example `ui-2.1.1-design`), commit only the `docs/ui/` files and doc changes, commit as the configured git identity (Shawn A Chirappuram; never override the author), push, open a pull request into `ui`. Do not merge into `aam-rclone-go`, `2.1` or `2.1-w2`. Do not change code.

**Cost:** use Sonnet subagents for reading and mapping the code, Haiku for small lookups. Do not run builds, tests or the simulator. Do not touch the trial box or `C:\AAMBackup`.

## 9. Done means

- Every screen in section 5, with its states, is in Stitch, approved by the owner.
- Every button in section 6 and every item of `docs/UI.md` has a place (or a written reason).
- `docs/ui/DESIGN_PLAN.md`, `docs/ui/SCREENS.md` and `docs/ui/HANDOFF.md` are in a pull request into `ui`.
- A person who has never seen AAM Backup can look at the dashboard and say in 5 seconds whether the files are safe and what to do.
