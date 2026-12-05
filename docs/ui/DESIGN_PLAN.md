# AAM Backup 2.1.1: UI/UX design plan

Status: **waiting for the owner's "yes"**. Brief: `docs/UI_DESIGN_PROMPT.md`. Wording: `docs/GLOSSARY.md`. Stitch project `1613888672443770506`. Code read at commit `8c48a17a` (read only).

## 1. The idea

Every page answers two questions first: **Are my files safe?** and **What must I do?**

Dashboard, top to bottom:
1. Banner (only if needed): clock pause, email does not work.
2. Headline: "Your files are safe in 2 places" / "Your files are safe, but something needs your attention" / "Your files are not safe. Do the steps below."
3. **Needs your action** (only if something is open): one card per problem, with the first step and its button.
4. The **map**: source folder card with FY folder names, wires, the NAS card, the cloud card.
5. **This week** (Monday to Sunday).
6. Recent backups, and Reports.

Pages (6 in the top bar): **Dashboard, Backup history, Problems, Restore, Reports, Settings**. "Decisions" merges into Problems. Settings has the sub-pages Users and "Who did what" (admin only).

Kept from the Visual Map: colours, rounded cards, navy source card, wires, headline, weekly scoreboard, Recent backups, Reports box.

### Map rules
- Source card: "The main server", the source folder path, then one row per FY folder (name and state). A closed FY folder is grey, "Closed, kept safe", with no wire.
- January to March: 2 open FY folders × 2 destinations = 4 wires. Each wire ends at its destination card. Each destination card also lists each FY folder with icon and word.
- Wire states: green "Safe", amber "Needs attention", red "Failed", grey dashed "Off" or "Not backed up yet". Each wire label has a word and the schedule time. A manual-only destination has a blue dashed wire, "Manual only".
- Phone: wires are hidden. The destination cards carry the same words per FY folder.
- Scoreboard: one row per destination. A day shows the **worst** result of its FY folders. Each day is a link to the backup history (no click scripts). Cell words: Safe, Attention, Failed, Off, Not planned, Next.
- The NAS is listed and scheduled first (P253). Mock-ups use NAS 21:45 and cloud 21:46. The brief's example has the reverse order.

## 2. Screens and states

Each row is one Stitch screen. Existing screens stay.

| # | Screen | What it shows |
|---|---|---|
| D1 | Dashboard: all good | 1 FY folder. **Base design, approve first** |
| D2 | Dashboard: January to March | 2 FY folders, 4 wires |
| D3 | Dashboard: NAS did not start, 4 nights | "Needs your action" |
| D4 | Dashboard: cloud failed, then solved | amber note, "Solved" line |
| D5 | Dashboard: main server was off | missed night, backup caught up |
| D6 | Dashboard: clock wrong | banner: since when, next check, backups that wait |
| D7 | Dashboard: 1 April | last backup of the old FY folder runs |
| D8 | Dashboard: old year held | the 2 buttons; includes the "folder is empty" text variant |
| D9 | Dashboard: backup runs now | FY folder, destination, start time, phase |
| D10 | Dashboard: first copy | progress, no failure words |
| D11 | Dashboard: NAS off, cloud manual only | "Off since <date>", "Manual only", "Close these problems" |
| D12 | Dashboard: whole-folder mode | one folder |
| D13 | Dashboard: files skipped, and names that cannot be backed up | lists per FY folder (2 brief states in 1 screen) |
| D14 | Dashboard: email does not work | banner, unsent emails, watchdog health |
| D15 | Dashboard: first run | nothing backed up yet, no history |
| D16 | Dashboard: phone (390 px) | the D3 content in one column |
| P1 | Problems: open problems and decisions | one card per problem |
| P2 | Problems: none open | empty state, closed problems list |
| H1 | Backup history | list, filter by destination (links) |
| H2 | Backup detail | all facts of one backup |
| S1 | Settings | guided form, all sections, one field error shown. Source mode and weekly check nights are shown as facts (read only). Large-deletion email thresholds (UI.md 27) |
| S2 | Settings: folder picker, "Check now" result, restart | admin helper pages |
| R1 | Restore | steps for the NAS and the cloud |
| RP1 | Reports page | list, download, "Send report now" |
| RP2 | Weekly report (HTML) | monthly uses the same layout |
| RP3 | Report PDF (A4) | print layout |
| E1 | Email: problem (CRITICAL / ACTION / WARNING) | one layout |
| E2 | Email: RESOLVED and INFO | same layout |
| E3 | Email: REPORT | short summary, report attached |
| L1 | Log in | name and password |
| L2 | "AAM Backup is restarting" and a message page | also used for errors and "not allowed" |
| U1 | Users | add, remove, reset password, role |
| U2 | Who did what | filter by person and date |

33 screens.

## 3. Button and label renames

| Today / mock-up | Proposed | Why |
|---|---|---|
| nav "Status" | "Dashboard" | matches the brief and the email button |
| nav "Runs", "Run N" | "Backup history", "Backup N" | staff do not know "run" |
| nav "Decisions"; "Decisions for you", "Open problems" | page "Problems"; block "Needs your action" | one place |
| "Protected" | "Safe" | brief status words |
| "Last 30 nights" strip | "This week" scoreboard | owner's design; older nights are in Backup history |
| "Open files" | "Files skipped because they were open" | plain |
| "Cleanup", "Plan for deleted files" | removed | old rows only (UI.md 24) |
| "Healthcheck URL" | "Outside watch address (for the IT person)" | plain |
| audit trail | "Who did what" | glossary does not allow "audit" |
| "retired" (state) | "Closed, kept safe" | plain |
| "Check copy", "Back up now", "Retry now" (mock-up) | "Verify now", "Run backup now" | today's exact texts |
| "Sign out" (mock-up) | "Log out" | glossary |
| "Office Copy", "Online Copy" (mock-up) | "The NAS", "The cloud" | glossary |

All other button texts in the brief's section 6 stay exactly as today. The brief says "year folder"; screens use **"FY folder"** (glossary).

## 4. Not carried over from the mock-ups

"Tonight" (use "in the next backup"), 12-hour times, "encrypted", toasts, scenario tabs, "Auto-updates", "Email Weekly/Monthly Report" (one "Send report now"), the cleanup-approval and partner-approval scenarios (removed by P43), "Accept and retire", "Total files" and "Free space" on the source card. The card shows the files in the last backup per FY folder (stored per backup). I found no stored measure of free space on the source drive: the code measures NAS free space and the disk AAM Backup runs from.

The existing Stitch Settings screen has features that do not exist ("Type APPROVE", an Advanced lock, "Run FY rollover now"). I keep its look only and take the sections from the code. I read only its headings and buttons.

## 5. Where each button goes

| Button | Screen |
|---|---|
| Run backup now, Verify now | D1 to D15 (destination cards), P1 where useful |
| Download weekly report, Download monthly report, Send report now | D1 Reports box, RP1 |
| Log in, Log out | L1, top bar |
| Try for 7 more days; Accept and stop backing up this folder | D8, P1 |
| Stop backing up this folder (keep the backup) | P1 |
| Back up this FY folder for 7 more days | **Not designed**: nothing starts this prompt today (UI.md 26; migration 002 closes it) |
| Close these problems | D11, P1 |
| Use this destination | P1 (never on the "files but no backup marker" card, whose steps say not to press it) |
| Acknowledge a changed source drive (proposed text: "I changed the drive") | P1 |
| Confirm cloud bucket versioning (proposed text: "I turned on bucket versioning") | S1, P1 |
| Save settings, Check now, Send test email, Upload key, Save NAS password, Save app password, Use this folder, Change password, Clear the viewer password, Restart AAM Backup, Restart AAM Backup now | S1, S2 |
| Add user, Remove user, Reset password, role | U1 |

## 6. UI.md items

| Item | Screen, or why not |
|---|---|
| 1 | statuses: H1, H2, scoreboard |
| 2 | large-deletion notice: P1, H2, E1 (a notice, no approval) |
| 3 | "Backed up without a snapshot": H2, D1 card note, P1 |
| 4 | skipped paths with first and last night: D13, P1 |
| 5, 39, 40, 41, 42, 44 | clock: D6, H1 ("waits for the clock"), H2, S1 (Windows time sync). Per P166 only a wrong clock pauses |
| 6, 33, 34 | changed source drive, new problem classes: P1 |
| 7 | bucket versioning: S1, P1 |
| 8, 47 | FY folder states, empty old folder: D7, D8, source card |
| 9 | FY folder missing, renamed, doubled, look-alike: P1 (the first three only; v1 does not warn about look-alikes) |
| 10 | S1 |
| 11, 12, 36, 37, 38 | check and repair results: destination cards, H2, RP2 |
| 13 | NAS space and 80% warning: NAS card, RP2 |
| 14 | D10 |
| 15, 30 | email and watchdog health: D14 |
| 16 | setup check results: S2 "Check now" result. Full doctor results from the web: **not in 2.1.1** unless the build adds a route (wake and shutdown checks cannot start from the web) |
| 17 | L1, U1, U2 |
| 18, 45 | D11, RP2 |
| 19 | RP1 |
| 20 | S1: "This change is not in use yet. Restart AAM Backup." with the restart button |
| 21 | D12 (no false "Action needed", no extra row) |
| 22 | RP2: the report keeps its style inside the dashboard |
| 23 | files outside FY folders: a fixed sentence on the source card. A list only if the build can make it exact (P136) |
| 24, 25, 26 | remove: no design |
| 27 | S1 "Large deletions: send an email when ..." thresholds (the AAM-DEL-01 email exists). The old safety-limit fields left the page in wave 2, so the build must add the fields again |
| 28 | NAS full text: P1 |
| 29 | support list: S1 |
| 31 | H2 |
| 32 | D9, H1: other FY folders show as part of the same backup |
| 35 | S1 has no weekly check job; "Verify now" everywhere |
| 43 | lab banner: lab builds only, same banner style, not drawn |
| 46 | D13, P1, E1 |
| 48 | "Needs your action" also lists problems with no destination |

Wave 2 table: guided settings and new fields (S1); dead controls (not drawn); folder browser (S2); "Check now" and "Send test email" (S1, S2); certificate banner (D1 banner style); Restore folder name (R1). "Browse drops unsaved edits": S1 says "Save your changes before you browse."

## 7. Client scenarios

S1 D1. S2 D5. S3 D4. S4 D6. S5 D1 check line, RP2 "files copied or fixed". S6 D3, D11. S7 D11. S8 D13. S9 headline and age of the last good backup. S10 scoreboard "Not planned" days. S11 large headline, age in words, E1. S12 U1, U2, RP2.

**S10 gap:** Settings offers every day, every week, every month, or manual. It cannot do "twice a week". I design today's choices.

## 8. PROGRESS 2.1.1 list

| Item | Design answer |
|---|---|
| 1 mock-ups first | this plan |
| 2 emails | E1 to E3: most important line first, one layout |
| 3 dashboard | D screens; advanced settings closed inside `<details>` |
| 4 reports | RP2, RP3: one-line verdict, a section per destination, who did what |
| 5 users | U1, U2 |
| 6 setting key names | not a design item |
| 7 app password stops working | D14 banner. An email cannot report this. **Open for the build** |
| 8 "off" for early next-year folder | S1 check box |
| 9 leftover year row | plain reason in H2 |
| 10 server-off title | D5 and E1 say "The main server was off" |
| 11 `aam status` wording | command line, not designed |
| 12 two emails per event | one email per problem per destination, both FY folders listed (P279) |
| 13 files copied or fixed | RP2: count and folders |
| 14 NAS IP address stays; support command moves | E1 |
| 15 trial-box check | test, not design |

## 9. Needs new data or routes (for the build)

Not present in the code today:
- "Send report now" on the dashboard (only `aam run weekly_report` / `monthly_report`).
- Count of files the NAS backup copied or fixed, with folders.
- Personal users, and the real name on each action (today always `web:admin`).
- "Who did what" page and report section; keep the records longer than housekeeping does today.
- Buttons for the changed source drive and for bucket versioning.
- Fault code, button and numbered steps in emails; one email for both FY folders.
- PDF link on the Reports page; human sizes in the HTML report.
- Week scoreboard, and a problem list that is not tied to a row.
- Settings: source mode and weekly check nights have no field on the page today (check nights: NAS Saturday, cloud Sunday). Large-deletion thresholds need fields again.
- Today's pages allow no JavaScript, no inline styles and no web fonts. The build writes its own CSS; Stitch's Tailwind and Inter are for the pictures only.
- Today there is also a dark theme. These mock-ups are light only.

Seen while reading (for the build session, not design): the "files not backed up for 3 nights" prompt reads `path` while its writer passes `paths` (`web/prompts.go`, `notify/runfacts_io.go`). Read from code, not tested.

## 10. Questions for the owner

1. **Logins.** Do personal accounts replace the two shared logins (admin, viewer)? My proposal: yes. Each person gets a name, a password and a role.
2. **Visual Map.** I saved its HTML in `docs/ui/base/visual_map.html`. My proposal: keep the original screen unchanged and make "v2.1.1 Dashboard: all good" as a new copy. If Stitch can only edit in place, the saved file is the record. Is that acceptable?

## 11. Order of work

Step 0: make a Stitch design system from the Visual Map colours, Inter font and rounded corners, and use it on every new screen (the project has none today) → D1 (you approve the look) → D2 to D16 → P1, P2 → H1, H2 → S1, S2 → E1 to E3 → RP1 to RP3 → R1, L1, L2, U1, U2 → `docs/ui/SCREENS.md` (kept up to date after each screen) → `docs/ui/HANDOFF.md`.
