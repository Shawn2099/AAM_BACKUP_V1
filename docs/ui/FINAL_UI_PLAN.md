# Final UI plan for the 2.1.1 production release (2026-12-13)

Owner's instructions for this session:
- Finish the UI. No change to program logic. The UI must work fully, be easy to read and show only what a person needs.
- Dashboard (P285) and Settings are the fixed pages. Other pages may be removed, merged or added; nothing redundant.
- Subagents do all the work: Sonnet builds, Haiku does small work, Opus reviews. Work is done only as this plan says.
- Check the trial box nights on 2.1.1-rc1 and say if it is ready for production.

Rules for every step: no JavaScript; ASD-STE100 wording; Title Case for names, buttons and headings; normal text 17px,
nothing under 15px, buttons at least 44px; colour + icon + word for each status; never delete a test unless its code is
deleted; commit locally after the review; no change on the trial box.

## Steps

| # | Work | Who | Depends on | Done when |
|---|---|---|---|---|
| W1 | **Settings (P286).** Every customisable config key on the page; pick lists for every bounded value (dates without a year, times, hours, days, bandwidth, limits); a value in the file that is not in a list is kept; loose browser checks on free text; Send Test Email in the Email section; passwords and the cloud key in their own sections; readable check result page. Tests: every config key has a control; a round trip of odd values saves nothing. | Sonnet | - | `go test ./...` passes |
| W2 | Docs: P286 in `DECISIONS.md`, `CODE_NEEDS.md` states, `STATUS_AND_PLAN.md` marked as history. | Haiku | - | diff shown |
| R1 | **Human-eye page review** (owner 2026-12-13): every page seen in the demo as Admin and User, desktop and phone, with screenshots; what to remove, add, change and expect. Output `docs/ui/PAGE_REVIEW_2026-12-13.md`. | Opus | - (clean snapshot of HEAD) | review written |
| R2 | Discuss the review with the owner; if useful, show improved screens made in Stitch (default Stitch agent, no model named). The owner approves the final design. The list "W3: the other pages" below is then replaced by the approved list. | main session + owner | R1 | owner approves |
| R3 | **Stitch preview of every main screen except the Dashboard** (owner 2026-12-13: the Dashboard stays as it is). Built from the review's numbered list 1-31 in project `1613888672443770506`, default Stitch agent, no model named. Images saved for the owner. | Sonnet | R1 | owner sees each screen |
| R4 | **Zoho-style look** (owner 2026-12-13: "follow Zoho fully"; source `ZOHO_CASE_STUDY.md` sec. 6). Stitch preview in project `16664890458603723276` (made via MCP; the MCP cannot create projects and the remixed project refuses new screens), screens titled "Zoho – ...", own design system, default Stitch agent. Static preview of today's look: scratchpad `ui_preview/`. | Sonnet | R1 | owner approves the look |
| W3 | **The other pages** (the approved list). | Sonnet | W1, R2 | `go test ./...` passes |
| W4 | **Verify.** `go vet ./...`, livebox vet, `go test ./...`, `tools/ci.ps1`. Render every page for Admin and for User from the demo state, and save the HTML. A Haiku check of the HTML against the rules above (words, casing, no script, every page reachable from the menu or a button, no dead link). | Sonnet + Haiku | W3 | all pass, no finding open |
| W5 | **One combined review** of the full diff (W1 + W3): correctness, no logic change, no lost config value, wording. Fixes from it go through Sonnet, then W4 again. | Opus | W4 | review says merge |
| W6 | **Trial box check (read-only).** Nights 9 to 13 December on 2.1.1-rc1: every planned run recorded, results, open problems, emails sent, weekly checks (NAS Saturday 12, cloud Sunday 13), maintenance and database copies, errors in the logs. Verdict: ready for production or not, with evidence. | Sonnet | - (runs now) | report with evidence |
| W8 | **Random daily changes on the trial source** (owner 2026-12-13). Replace the fixed churn (`AAMTrialChurn`, always 2 adds, 2 edits, 1 rename) with a random one in the active FY folder: add, replace, edit, rename, move and delete files and folders, mixed types and sizes, several runs a day before 21:00. Deletions stay below the large-deletion limit. Size is capped at 100 MB for the FY folder (owner). Every action logged with its random seed. Before the backup, a manifest of the source (path, size, SHA-256). Each morning a compare of that manifest with the NAS copy; the result goes to a log. Scripts kept in `tools/trial/`, README for a cold pickup. | Sonnet | - | first random run and first compare logged |
| W7 | Commit locally; update `docs/PROGRESS.md`; ask the owner before push, before a new rc build and before any install on the trial box. | main session | W5, W6 | owner informed |

## W3: the other pages (approved by the owner 2026-12-14)

Owner decisions on 2026-12-13 and 2026-12-14:
- "Keep the current dashboard; the rest all we can adapt from Zoho."
- "Follow Zoho fully."
- Confirm page: the heading and the button name the decision.
- Settings: 7 sections.

Sources:
- `PAGE_REVIEW_2026-12-13.md` (content of each page).
- `ZOHO_CASE_STUDY.md` sec. 6 (look).
- The previews: scratchpad `ui_preview/` (content) and `zoho_preview/` (look; Stitch project 16664890458603723276, screens "Zoho – ...").

**The Dashboard is not changed.** `/status` keeps its template, its words and its current colours exactly. The new
colour tokens apply to the other pages only (scoped, so the Dashboard renders pixel-identical). The Dashboard
review items (25-29, 17) are not done.

**Shell.** The top menu bar stays on every page, the same as on the Dashboard, so that the navigation does not
change between pages. The Zoho left rail is used inside Settings only, as the category list. The case study
(sec. 6.4) also says not to use a left sidebar as the main menu.
- The phone menu wraps onto two lines.
- Menu order: Dashboard, Backup History, Restore, Settings, Users, Audit Trail.
- The name only is shown when the name equals the role ("Admin", not "Admin [Admin]").

**Look (case study 6.2, 6.5), on every page except the Dashboard:**
- Colour tokens: accent #1b4f8f, muted #4a5a6e, warn #7a3b00 on #fff1cc, plus the dark tokens.
- Card radius 12px, light shadow; borders carry the structure.
- A fixed chip set: ok, warn, bad, run, neutral, and "Waiting For You" in amber.
- One banner per page, with a coloured left edge and an icon.
- Named spacing tokens.

**Theme choice (A7):** an Appearance card on Account with Same As This Computer / Light / Dark.
- It is stored in a cookie and set by the server as `data-theme`. There is no JS and no database change.
- It applies to all pages, the Dashboard included. The Dashboard already has light and dark tokens, so its
  design does not change.

**Pages: review items 1-16 and 18-24, and 30-31.**
1. Backup History:
   - Columns Date And Time, Destination, FY Folder, Result.
   - "Weekly Check" shows under the destination.
   - The problem line shows under the chip.
   - The 200 line shows only when the list is full.
   - There is no footer.
   - A Problems Only filter: web-side filter of the rows already loaded; no new SQL.
2. Backup details:
   - "For Support" is for the Admin only.
   - A failed backup gets Run Backup Now (the existing POST /trigger/backup).
   - Help text for Some Files Skipped and for Check Found Differences, written in the template. No new fault code.
   - Files Copied and Files Deleted on success.
   - "Took ..." and plain words.
3. Confirm Decision: the heading and the button name the decision, for each kind, plus a line that AAM Backup can ask for the password again.
4. Done messages name the destination and the FY folder. This is a web handler change only.
5. Report email page:
   - The title is "Weekly/Monthly Report Email".
   - The chip uses colour, icon and word.
   - The page refreshes every 10 s while waiting or sending.
   - Clearer empty text.
6. Account, Add User, Reset Password:
   - Each error shows once, under its field.
   - "At least 10 characters." shows before the person types.
   - "Type It Again".
   - "You are logged in as X. Role: Y."
   - The Remove User confirm button has a red outline.
7. Settings:
   - 7 sections: Files To Back Up, NAS, Cloud, Email, Reports And Weekly Check, Advanced, Check And Restart.
   - The Zoho left category list on desktop; it wraps on the phone.
   - One sticky Save bar.
   - Secrets stay in their sections (`form=`).
   - "Look At These Settings": full sentences, each linked to its field.
   - The intro is one sentence.
   - The firm name hint says emails and reports.
8. Restore: steps first, STE wording, paths wrap. Audit Trail: no Role column.
9. Check Result: Passed / Warning / Failed / Not Tested, with a summary line.
10. Logged-in "Page Not Found" uses the normal header.
11. A demo state with a weekly check run (test seed only).
12. Fault texts: "run details" and "latest runs" become "Backup History"; "year folders" becomes "FY folders".
    `core/faults/catalog.go`, text only.
13. Leftovers from the pages removed in P285 go.
14. Email and URL inputs use type=text with inputmode (finding from W1).

**Not done:** any change to backup logic, the scheduler, the guards, the store schema, mails or reports.

## Status 2026-12-14: W1 to W5 done (local commits on `2.1.1-fixes`, not pushed)

- W1 and W2 (Settings, P286): `bfe3f936`.
- W3 (the other pages): `81c67c59` to `63556dd0` (look tokens, Backup History, Backup details, Confirm Decision, report email page, forms, Settings in 7 sections, Restore, Audit Trail, fault texts, inputmode).
- W4 and W5 (verify, combined review and fixes): `44af458a`, `b85214b8`, `095cb5e4`; review in `W5_REVIEW_2026-12-14.md`.
- Finish: Look At These Settings lines name their section, CHK-01 text, run page full stop (`07f7ddac`); decision P287 in `DECISIONS.md`.
- Not done: W6 and W8 run on the trial box and dev PC (see `PROGRESS.md`). No push, no rc build, no install without the owner's OK.

## W9: report buttons follow one rule (owner 2026-12-14)

"If download is not possible, email shall also not be possible."
- Email Weekly Report and Download Weekly Report are available under the same condition. The same holds for the
  two monthly buttons.
- The condition is the truthful one: a report exists for a complete week or month. Find what the report job needs
  and what makes the download link appear; both buttons use that rule.
- Before the first complete week or month, both buttons are greyed out with one line: "You can get this report
  after the first complete month."
- POST /report-email/{kind} refuses with the same text, because a typed address must not get around the rule.
- Web layer only. A test covers each state (no report, report ready) for both kinds.
- This touches the Dashboard reports panel. It is the owner's request: the layout and animation stay the same.

## W10: manual click-through test (owner 2026-12-14)

Runs after every UI fix round (wording, logs, W9) is done, on the final UI. One agent tests the program as a person
would, on the demo server, as Admin and as User, on desktop and phone width, in light and dark.
- It clicks every link and button and submits every form: Settings field by field (every dropdown value, odd
  values, empty values, wrong values, saving while a backup runs, every secret form, Send Test Email, Check Now,
  Restart), users (add, rename, reset, remove, lock-out), decisions, report email and download, Run Backup Now,
  Verify Now, the filters, the theme, log out and log in, the 404 pages and the expired session.
- After each action it checks the result page, the saved config file, the Audit Trail line and the log line.
- Anything that breaks (a 500, a wrong page, a lost value, a wrong word, a missing log line) is fixed at the root
  cause, gets a test, and is re-tested.
- Output: a test log (action, expected, seen, pass or fail) and the fixes as small local commits.

## W11: new report (owner 2026-12-14: "completely given to you")

The owner wants a professional, simple report with enough information, that a person reading it every day finds
good and easy. Design: docs/ui/REPORT_DESIGN.md and the mockups in docs/ui/report_design/. Choices made:
- One "Data protected" tile. Keep the monthly file-count trend. No page 3 text timeline.
- A first-upload or manual-only destination shows grey "No Night Due" cells and one line saying why.
- The verdict band and the open-problem box use one level (no amber band over a red box).
- Status words and dates follow docs/WORDING_AUDIT_2026-12-14.md.
- Built with gofpdf primitives; the report email in the same style. Every item the old report had stays.

## W12: daily-use pass (owner 2026-12-14)

"The person using it every day shall feel it is good, and it is easily usable also." After W9 to W11, an Opus
reviewer uses the program as the office person and as the Admin for a normal week (look in the morning, read the
report email, see a problem, act on it, change a setting) and lists anything slow, unclear or tiring. The fixes
follow before W10, the click-through test. The Dashboard layout and animation stay.

Owner note (2026-12-14): the client already uses Zoho every day. So W11 and W12 follow Zoho UX patterns where they
fit (docs/ui/ZOHO_CASE_STUDY.md): the left rail in Settings, list then detail, status chips, toast-style done lines,
filters above lists, a clear primary button on the right, and calm cards. The W12 reviewer checks each page against
"would a Zoho user know at once what to do here?". The Dashboard layout and animation stay as they are.

## W13: dependency update and trial-box upgrade (owner 2026-12-14)

- "Use latest versions of all lib and stuff we use": Go 1.27.5 pinned (toolchain), all Go modules to latest
  (x/crypto v0.61.0, x/sys v0.51.0, modernc sqlite v1.64.0, others already latest), rclone v1.76.1 checked against
  the published SHA256SUMS, pin changed everywhere, real-rclone proofs re-run. Stop and report if anything changes
  backup behaviour.
- Trial box: upgrade only after every fix is in, the full manual click-through (W10) passes and we are confident.
  Then install the final 2.1.1 on the trial box and restart the 14-night count on it.
