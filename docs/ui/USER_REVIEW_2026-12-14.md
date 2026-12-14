# User review of the 2.1.1 web UI (2026-12-14)

Branch `2.1.1-fixes`, HEAD `30a759f3`. Review only: no code was changed.

**How it was tested.** The demo server (`TestUIDemoServer`, compiled test binary) ran with 9 states:
- d01_all_good
- d03_nas_failed
- d13_files_skipped
- d20_check_differences
- d27_many_pending
- x3_weekly_check
- d01 with report states sending, notsent and sent

Pages were opened as Admin and as User.
- Screenshots: headless Chrome (Playwright, real device emulation, so media queries apply), desktop 1440 and phone 390, light and dark.
- Forms were posted with the session cookie (curl and Playwright clicks). All 12 tasks were walked.
- Screenshots: `C:/Users/malliath/AppData/Local/Temp/claude/s/913658379626/scratchpad/user_review/`.

**Overall.** The product now looks like one product. The cards, the chips (colour + icon + word), the top menu, the dark theme and the phone layout are calm and consistent with the Dashboard. No page overflows sideways at 390 px. There were no 500 errors on real code paths. Most pages are close to ready. The blockers are two visible defects (a stray "!" on Settings, wrong "Role:" labels on the phone Audit Trail) and one odd value (an ISO date on a Confirm page).

## 1. Verdict per page

| Page | Verdict | Main reason |
|---|---|---|
| Log In (and wrong password) | Ready | Clear. "Wrong name or password." Nits only. |
| Dashboard `/status` | Ready (benchmark) | Separate small items D1–D4 only. |
| Backup History `/runs` (+ filters, Problems Only, empty) | Ready | Good table and phone cards. Nits only. |
| Backup details `/runs/{id}` (failed, skipped, check differences, OK, weekly check) | Fix | Weekly check heading in lowercase. The skipped files list comes after the help. |
| Confirm Decision `/decisions/confirm` | Fix | "until 2027-01-07" (ISO date) in the extend text. |
| Done messages (run now, verify, decision) | Ready | They name the destination. |
| Report email `/report-email/{kind}` (none, sending, sent, not sent) | Ready | Nits only. |
| Account `/account` (password, Appearance) | Ready | Nits only (theme done message placement). |
| Settings `/settings` | Fix | Stray "!" line above "Look At These Settings". "Advanced" section is only one fold-out. The config error text is raw. |
| Check result / Send Test Email result | Ready | Nit: Back To Settings goes to the top. |
| Choose A Folder `/settings/folder` | Ready | Nit: "(Fixed)". |
| Restore `/restore` | Ready | A User has no way to learn how to get a file back (see F12). |
| Users `/users` + Rename / Reset / Remove | Ready | Done messages do not name the person (Should). |
| Audit Trail `/audit` | Fix | Phone: every Action is labelled "Role:". Settings changes show raw config keys. |
| Page Not Found / An Admin Is Needed | Ready | Nit for logged-out case. |

## 2. Findings

Severity: **Must** = blocks release or looks broken. **Should** = fix before release if cheap. **Nit** = polish.

### Must

**F1. Settings: a lone "!" on its own line above "Look At These Settings"** (all widths, light and dark).
- What the user sees: an orphan exclamation mark in the amber box, above the heading. It looks like a rendering bug.
- Cause: `body.ui2 .note::before { content: "\0021\00a0" }` (app.css l.657). It is added to `<div class="note look-list">`, whose first child is a block `<h2>`, so the "!" gets its own line.
- Fix: in `static/app.css`, add `.settings-page .look-list::before { content: none; }`. If an icon is wanted, put it in the heading instead: `.settings-page .look-list h2::before { content: "\26A0\00a0"; }`. This is the same warning icon as the "See Look At These Settings." field flag.

**F2. Audit Trail on the phone: every action is labelled "Role:"** (screenshot `a_audit_pl.png`).
- What the user sees: "Role: Logged in", "Role: Added the user Priya" and so on.
- Cause: the Role column was removed from `audit.html` (W3 item 8), but the phone CSS still labels column 3 "Role: ". The line `table.users td:nth-child(2)::before, table.audit td:nth-child(3)::before { content: "Role: " }` (app.css l.550) applies to `table.audit` too.
- Fix: in that rule, remove `table.audit td:nth-child(3)::before`. Add `table.audit td:nth-child(3)::before { content: "Action: "; color: var(--muted); }`, or show no label (the action reads well without one). Also remove the now meaningless `table.audit td:nth-child(3):empty { display: none; }` (l.553), or keep it harmlessly.

**F3. Confirm Decision (Try For 7 More Days): the date is ISO "2027-01-07"** (screenshot `u_confirm_extend_dl.png`).
- What the user sees: "Back up FY25-26 for the NAS until 2027-01-07." Every other date in the product reads "31 Dec 2026", and the same dashboard item says "Deadline for the final backup: 31 Dec 2026".
- Fix: in `web/decision.go` l.97, format `ext.FinalDeadline` like the other dates ("7 Jan 2027"; use the same helper as the dashboard deadline line). Change "for %s" to "to %s" ("Back up FY25-26 to the NAS until 7 Jan 2027.").

### Should

**F4. Settings: the "Advanced" section is a card with only one closed "+ Advanced Settings" inside.**
- The section title and the fold-out say the same thing twice. Four other sections also have their own "+ Advanced Settings" fold-out. An Admin sees "Advanced Settings" six times.
- Fix (`templates/settings.html`, the `{{if $sec.Fold}}` block):
  - For the folded section, make the summary say what is inside, for example `<summary>Show Night Window And Limits</summary>`, or open it by default (`<details open>`), since the rail link "Advanced" already acts as the opt-in.
  - Keep "Advanced Settings" for the in-section fold-outs only.

**F5. Settings: errors that block the save look the same as warnings.**
- After a bad save, the red banner says "Correct the settings in the list below". The list then mixes the one error (Alert Recipients) with four amber warnings that do not block the save. All are amber links.
- Fix: in the `.Look` range, give error lines a class (the handler knows which entries come from `Errors`/`Problems`), for example `<li class="look-err">`. Add CSS `.look-list li.look-err a { color: var(--error); font-weight: 600 }` and `.look-list li.look-err::marker { content: "\2715  " }`. Errors already sort first. Keep it one list (P287).

**F6. Settings: the config error text is raw and is not STE.**
- What the user sees: "Alert Recipients (One Email Address On Each Line) contains invalid email address not-an-email". The field line under the input has no full stop.
- Fix: in `web/h_settings.go`, where config errors are mapped to field problems, map the code `format` for the email lists to "This is not an email address: not-an-email." Do not change `config/validate.go` (the CLI uses it). Add the full stop on the field line.

**F7. Audit Trail: settings changes show config keys.**
- What the user sees: "Changed the settings: nas.schedule, notifications.alerts".
- Fix: in `report/people.go` l.110, or in the web layer that renders the audit rows, map each key to its Settings label with section, the same as the Look list: "Changed the settings: NAS > Backup Schedule, Email > Alert Recipients". The labels are in `h_settings.go`. Text only.

**F8. Backup details of a weekly check: lowercase heading and subtitle, and the word "Safe".**
- What the user sees: the heading "Weekly check on 13 Dec 2026 23:00", the subtitle "NAS · FY26-27 · Weekly check", and the chip "Safe". Backup History says "Weekly Check".
- Fix: in `web/h_runs.go`:
  - `runHeading`: use `titleWords(jobWord(r.Job))` for the heading.
  - `runSubtitle`: drop the job from the subtitle when the heading already names it.
  - `resultOf`: for `r.Job == "weekly_audit"` with Success, return the chip "Passed" (ok) instead of "Safe". A check passes; a backup is safe.

**F9. Backup details, skipped files: the list of files comes after the help, and the count sits far from its label.**
- The help card says "These files were open…" before the reader sees which files. In the list card, "Number Of Files" and "2" are far apart on desktop.
- Fix in `templates/run.html`:
  - Render the `.Locked` section before the `.Help` card when `.Help` is the skipped-files help.
  - Or simpler: change the help sentence to "The files in the list below were open in a program…".
  - Change the list heading to "Files That Were Skipped (2)" and drop the kv "Number Of Files" when `LockedPaths` is not empty.
- Demo seed (test only): add `"locked_paths":["D:\\Accounts\\FY26-27\\books.dat","D:\\Accounts\\FY26-27\\tally.tsf"]` to the d13 run detail in `dashboard_test.go`. Today the demo cannot show the list, so task 3 ("which files were skipped?") cannot be reviewed in the demo.

**F10. Demo: a decision cannot be completed. "Use This Destination" ends on "AAM Backup had an unexpected error (AAM-SYS-13)".**
- Cause: test only. `srvRunner` (server_test.go l.165) has no `ApplyDecision`, so `decisionsPostHandler` returns `programErrorMessage()`. The production `core/runner.Runner` has the method.
- Fix: add `func (r *srvRunner) ApplyDecision(context.Context, runner.DecisionRequest) (runner.ApplyResult, error) { return runner.ApplyResult{}, nil }`, or a demo-only wrapper in `ui_demo_test.go`. The owner can then click a decision end to end. (The done page itself was checked with `/status?done=adopt_target&target=cloud` and is good.)

**F11. Users: done messages do not name the person.**
- What the user sees: "AAM Backup added the user." / reset / removed. Decision done messages name the destination (W3 item 4).
- Fix: in `web/h_users.go`, redirect with `&name=<url-escaped name>` (or look the user up by id), and render "AAM Backup added Ravi. Ravi must change the password at the first login." The same applies to "Set a new password for User." and "Removed Priya.".

**F12. A User cannot find out how to get a deleted file back.**
- Restore is Admin-only (by design), but nothing tells a User what to do. Task 6 is a dead end for the most common real question.
- Fix: one muted sentence in the Backup History head (`templates/runs.html`, under "Newest first…"), shown only to a User: "To get a file back, ask the Admin." No new page, no Dashboard change.

**F13. Settings on the phone: the sticky Save bar takes about 130 px of an 844 px screen.**
- The hint "Changes in fields marked Restart work after you press Restart AAM Backup." wraps to two lines above the button. On every scroll position it hides the field the Admin is typing in.
- Fix: `@media (max-width: 639px) { .settings-page .save-bar p { display: none; } }`. The same sentence is already in each Restart field hint.

**F14. Account: the theme done message shows in the password card, far from Appearance.**
- After Save Appearance, "Saved. AAM Backup shows the pages in the colours you chose." appears under "You are logged in as User", above Change Password.
- Fix: in `templates/account.html`, render the `done=theme` notice inside the Appearance card, above the radio buttons.

### Nit

**F15. Backup History says "Safe" for a good backup; the Dashboard's Last Backups says "Completed".**
- It is the same row with two words. Keep "Safe" (SCENARIOS.md) but consider "Completed" on the run page sub-line. Owner choice; no change needed for release.

**F16. Failed-run steps say "press Run Backup Now on the dashboard" while the button is right below.**
- Fix (text only, `core/faults/catalog.go`, AAM-NAS-02 and similar): "Then press Run Backup Now." The dashboard text reads the same.

**F17. Backup details: Started and Ended are two big cards.**
- On the phone they take about 200 px for two lines.
- Fix: `.fact-cards` at max-width 639px: `grid-template-columns: 1fr 1fr`, or merge into one card "13 Dec 2026 20:00 to 21:00 · Took 1 h". CSS only for the first option.

**F18. Buttons: some primary buttons are full width, some are not.**
- Full width: Log In, Change Password, Add User, Go To Dashboard (message page).
- Content width: Reset Password, Save Appearance, Run Backup Now, Use This Destination.
- Fix: give `.auth-form button`, `.msg-action a` and the Account/Users form buttons one rule. Full width on phone only: `@media (min-width: 640px) { .auth-card button[type=submit] { width: auto } }`. Or accept as is.

**F19. Send Test Email and Connection Check results: "Back To Settings" returns to the top of Settings.**
- Fix: `href="/settings#s-mail"` for the test email page and `#check` for Check Now (`templates/check.html`, pass the anchor).

**F20. Report email: "Asked for on 14 Dec 2026 01:45." reads oddly, and the "Sending" chip uses a play triangle.**
- Fix the wording to "You asked for it at 14 Dec 2026 01:45." (`templates/reportmail.html`). The icon is acceptable (it is the fixed "run" chip).

**F21. Confirm "Use The Empty Cloud…" shows the bucket address "gs://test-bucket" to a User.**
- It is a support word. Acceptable because it identifies the destination; consider "the cloud bucket test-bucket".

**F22. Choose A Folder: "(Fixed)" after the drive is a Windows term.**
- Fix: drop it, or say "(Disk In This Server)", in `templates/folder.html`.

**F23. Logged-out Page Not Found offers "Go To Dashboard", which leads to Log In.**
- Fix: when `.Nav` is empty, the link text is "Go To Log In" (message builder for 404).

**F24. Account: "You are logged in as User."**
- The plan (W3 item 6) said "You are logged in as X. Role: Y." The role is omitted when the name equals the role. This is fine; for "Priya" check that "Role: User." shows.

**F25. Header: the person name ("User", "Admin") is underlined black text next to "Log Out".**
- It looks like plain underlined text, not a menu item. Fix: style `.top .who` like the nav links (no underline, `--muted`, underline on hover) with a person icon. CSS only.

### Dashboard (separate; small and safe only, layout and animation untouched)

**D1. After Close, the headline still says "Do the steps below." but no steps are shown** (only "Closed items: 1…").
- Fix: in the headline view model (`web/dashboard.go`), when every open item is closed, use the second line "The steps come back after the next backup if the problem is still there." Text only.

**D2. d13 (files skipped 3 nights): the NAS card and the wire say "Failed" (red). The same backup in Backup History is "Safe, Some Files Skipped" (amber), and its row text says "Completed. AAM Backup skipped 2 files".**
- A User sees red and amber for the same night. This is a decision for the owner: either the 3-night incident (AAM-LCK-01) should make the card amber "Needs Attention", or History should say why it is red. Do not change without the owner.

**D3. "Download Monthly Report" looks like an active button while the note under it says it is not available yet.**
- Fix: render it with the disabled look (`aria-disabled="true"`, `--muted` text, dashed border) when there is no file. CSS + template class only.

**D4. Same as F16** (step text "on the dashboard" shown on the dashboard).

### Checked and found good (no action)

- **Task 1:** the headline answers it in one line.
- **Task 2:** the failed run → details → Run Backup Now path works. POST `/trigger/backup` → `/status?done=run_now&target=nas` → "AAM Backup started the backup to the NAS.". Verify Now works the same way.
- **Task 5:** the email weekly report flow → status page with Waiting/Sending (10 s refresh)/Sent/Not Sent. Colour, icon and word are correct, and the empty text is clear.
- **Task 7:**
  - A bad address is refused with 422 and nothing is saved. A good save shows "AAM Backup saved the settings.".
  - Send Test Email shows a result table.
  - The Audit Trail records both.
- **Task 8:** the NAS hour pick list saved and was audited.
- **Task 9:** users.
  - Add User: mismatched passwords show one error under the field. A duplicate name is refused. A good add works. After an error the page gets a fresh token, so the second try works.
  - Reset Password: a short password is refused.
  - Remove User: the red-outline confirm works. Reset logs the person out.
- **Task 11:** wrong current password → "The current password is wrong."; mismatch → "The two new passwords are not the same."; theme cookie set, `data-theme` applied, dark theme consistent on every page.
- **Task 12:** wrong password → 401 "Wrong name or password." (same for an unknown name). An unknown address gives Page Not Found with the normal header (logged in) or the brand bar only (logged out). A User opening `/settings` gets "An Admin Is Needed" (403).
- **Look:**
  - Text sizes: the smallest CSS size is 0.883rem = 15 px; the body is 17 px.
  - Buttons and filter links are at least 44 px.
  - No horizontal scroll at 390 px on any page.
  - Dark tokens give good contrast on all pages that were checked.

## 3. Top 15 fixes in order

1. F1: remove the stray "!" on Settings (`.settings-page .look-list::before { content: none }`).
2. F2: phone Audit Trail "Role:" → "Action:" or no label (app.css l.550).
3. F3: Confirm extend date "7 Jan 2027" and "to the NAS" (`decision.go` l.97).
4. F12: one line for Users on Backup History: "To get a file back, ask the Admin."
5. F5: mark blocking errors red in "Look At These Settings".
6. F6: plain STE text for a wrong email address in Settings.
7. F4: Advanced section: one clear fold-out, not "Advanced" + "Advanced Settings".
8. F8: weekly check heading "Weekly Check On …" and chip "Passed".
9. F9: skipped files list before (or referenced by) the help; heading with the count.
10. F7: Audit Trail shows Settings labels, not config keys.
11. F13: shorter sticky Save bar on the phone.
12. F11: Users done messages name the person.
13. F14: theme done message inside the Appearance card.
14. F10 + F9 demo seeds: `ApplyDecision` on the demo runner and `locked_paths` in d13, so that the owner can walk tasks 3 and 4 end to end.
15. D1 / D3 (Dashboard, text/class only): headline after Close, and a disabled look for the unavailable monthly download. D2 goes to the owner as a question.
