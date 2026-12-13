# Daily-use review (W12) of the 2.1.1 web app (2026-12-14)

Branch `2.1.1-fixes`, HEAD `2e0b094d`. Review only. No code was changed. Reports (PDF and email) are out of scope
because another agent is changing `v2/internal/report` now.

**How it was tested.**
- The demo server (`TestUIDemoServer`, a test binary compiled at HEAD) ran in these states: d01, d03, d11, d13, d14,
  d18, d20, d22, d23, d24, d27 and x3.
- Headless Chrome (Playwright) logged in as **User** and as **Admin**. It clicked through the pages at 1440 px and
  390 px, in light and dark.
- It did these actions: Run Backup Now, Close, Show, Use This Destination (confirm and done), More Details, the
  History filters, and the run details (skipped, failed, check differences, weekly check). As Admin it also changed
  the NAS backup time and the alert list, added a user, reset a password, saved a bad email address, used Send Test
  Email and Check Now, and opened the Audit Trail, Restore and Account pages.
- All servers and browsers were stopped by PID.
- Screenshots: `C:/Users/malliath/AppData/Local/Temp/claude/s/913658379626/scratchpad/daily_use/`. Page texts are in
  `texts.txt`, `texts2.txt` and `texts3.txt` in the same folder.

The question for each page was: "Would a person who uses Zoho every day know at once what to do here?"

## Verdict: not yet

The app is calm, consistent and quick to use. A Monday-morning look at d01 answers "are my files safe?" in under 3
seconds. Every action takes one or two clicks and ends with a done line that names the destination. The earlier
review findings (F1 to F14, D1, D3) are fixed. Some examples: the "!" is gone, the phone Audit Trail labels are
correct, the Confirm date reads "7 Jan 2027", users are named in the done lines, errors are red in "Look At These
Settings", and History has "To get a file back, ask the Admin".

Three things still stop "ready". All three are text-only fixes:
1. In most red states, the main headline says "Some files are not backed up". That is untrue when the other
   destination is safe (W-01).
2. When email has been broken for a month, the page shows a red banner above "You do not need to do anything."
   (W-02).
3. The most common real problem card (files open in a program for 3 nights) has a grammar error and says the same
   thing three times (W-03).

**Counts: Must 3, Should 12, Nit 12** (27 findings). Section 3 lists demo limits; they are not findings.

## 1. Findings

Severity: **Must** = untrue, contradictory, or looks broken. **Should** = makes daily use clearly better, and the fix
is cheap. **Nit** = polish.
All fixes are text, template or CSS. None changes logic or the Dashboard layout and animation.

### Dashboard (`/status`)

**W-01 Must: the headline "Some files are not backed up" is untrue when the other destination is safe.**
Screenshots: `u_dash_d18_new_destination.png`, `u_dash_d03_nas_failed.png`, `u_dash_d20_check_differences.png`,
`u_dash_d13_files_skipped.png`.
- `headlineFor` uses `headSomeNot` only when something is red **and a destination still gets new files**. In
  every case we saw, the cloud was "Safe" with a backup from last night. So every file *is* backed up, in one place.
- d18 (a new NAS waits for "Use This Destination"): the card itself says "AAM Backup did not copy or delete
  anything". The headline frightens the person about a normal event.
- d20 (the daily check found differences): the headline says files are not backed up. The run page says "Do
  nothing. The next weekly check … copies the different files again."
- The wording audit (B-02) was right to remove "safe". But the new sentence goes too far the other way.
- Fix (`web/dashboard.go`, constant only): `headSomeNot = "A backup has a problem"`. The sub stays ("Do the steps
  below." or "Look at the destinations below."). This is true in all four states: d13, d18, d20 and d03. It is
  calm, and the card below says which backup has the problem. Update the goldens and tests that quote the old text.
- Not proposed: naming the destination in the headline. That needs logic.

**W-02 Must: email broken (d14): a red banner sits above "You do not need to do anything."**
Screenshots: `u_dash_d14_email_broken_dd.png`, `u_dash_d14_email_broken_pl.png`.
- On a Monday glance the two messages contradict each other. The banner also asks the office person to "Make sure
  that the main server has internet", which they cannot do. It does not say why this matters: for a month, nobody
  got any alert email.
- Fix (`web/banners.go`, AAM-MAIL-02 text only): "AAM Backup could not send email since 17 Nov 2026 13:30. The
  backups still run, but nobody gets the alert and report emails. Tell the Admin: make sure that the main server has
  internet. This message goes away after AAM Backup sends an email."
- Optional, a small template change: when a red banner shows and the headline tone is "ok", use the sub "Your
  backups work. Read the message above." instead of `subNothingDo`.

**W-03 Must: the "files not backed up for 3 nights" card (AAM-LCK-01) has a grammar error and says the same thing
three times.** Screenshots: `u_dash_d13_files_skipped.png`, `u_dash_d13_files_skipped_pl.png`.
- Today it reads: "…could not read **1 files or folders** on 3 or more nights in a row **(the longest: 3 nights)**.
  The backup does not have their latest versions: D:\Accounts\FY26-27\books.dat". Then comes a line "Not backed up
  for 3 nights: D:\Accounts\FY26-27\books.dat", then "Step 1: Close the program…". On the phone this is 8 lines
  before the step.
- This is the card the client will see most often, because Tally and Excel files are left open at night.
- Fix (`core/faults/catalog.go` l.388, What text): "During the {target} of {fy}, AAM Backup could not read the files
  in the list below on 3 or more nights in a row. The backup does not have their latest versions." This drops
  `{count}`, `{days}` and `{paths}` from the sentence; the "Not backed up for N nights: …" line already lists them.
- Step text: "Close the program that has this file open (for example Tally or Excel) before you leave the office.
  AAM Backup copies the file in the next backup."
- Update the catalog goldens and tests.

**W-04 Should: one night with skipped files has three different words on one page.**
Screenshots: `u_dash_d13_files_skipped.png`, `u_dash_d27_many_pending.png`.
- In d13 the NAS card chip says "Needs Action" (red), the Last Backups row says "Needs Attention" (amber) and
  Backup History says "Some Files Skipped" (amber). The same LCK-01 item is headed "Needs Your Action" in d13 but
  carries the chip "Note" in the d27 list.
- Fix: the row icon in "Last Backups & Weekly Check" takes the History word for a SKIPPED_FILES run, "Some Files
  Skipped". This is a text-map change in the row builder (`view.go`/`dashboard.go`). Use one item label for LCK-01
  in both places: "Note" in the list and the same word above the open card.
- The red card versus the amber History row (earlier D2) is still an **owner question**. No change without the
  owner.

**W-05 Should: check differences (d20): the card is red "Failed" while its help says "Do nothing".**
Screenshots: `crop_u_dash_d20_check_differences.png`, `u_run_check_diff.png`.
- The card line says "Copied. The daily check found a problem". Under it, "Last backup 31 hours ago" is counted from
  the last *good* backup, but a backup ran 7 hours ago.
- Text fixes (`view.go`): the line "Copied. The daily check found differences. The weekly check corrects them."
  Under it, "Last good backup 31 hours ago (…)". Use "Last good backup" every time the age is counted from the last
  good backup.
- The red chip for a state that heals itself is an **owner question**: should CHECK_FAILED be amber "Check Found
  Differences", the same as History?

**W-06 Should: overdue (d23): the headline gives no step.**
Screenshot: `u_dash_d23_overdue.png`.
- It says "AAM Backup does not copy your new files … Look at the destinations below." The cards say only "Not
  backed up for 7 days". The office person does not know what to do.
- Fix (`view.go`, the overdue line of the card): add "Make sure that the main server stays on at night. Then press
  Run Backup Now." The text says nothing new about the cause.

**W-07 Should: after Close, the same sentence shows twice.**
Screenshot: `u_d03_after_close.png`.
- The headline sub is "The steps come back after the next backup or after 24 hours if the problem is still there."
  The line below it is "Closed items: 1. Each one comes back after the next backup or after 24 hours if the problem
  is still there."
- Fix (`templates/status.html`): shorten the line below to "Closed items: 1." (keep "Close", P285).

**W-08 Should: a decision card says "on the dashboard" while the person is on the dashboard (earlier F16/D4).**
Screenshot: `u_dash_d18_new_destination.png`.
- "Step 1: If you expect this new destination, press "Use This Destination" on the dashboard." The button is right
  below. The same card also uses "Contact support." (Step 2) and "Contact Support." (footer).
- Fix (`core/faults/catalog.go` AAM-DST-09, and the other steps that say "on the dashboard", such as NAS-02 and
  FY-01): drop "on the dashboard". Use "contact support" in a sentence and "Contact Support" only as a label.

**W-09 Nit: on Monday morning, "This Week" is 12 grey "Not Yet" chips and shows nothing from last night.**
Screenshot: `u_dash_d01_all_good.png`.
- It is the first thing below the cards after a weekend. The repeated chip is noise.
- Fix (CSS/template, the week cell of a future day): show a muted "–" instead of the "Not Yet" chip, and keep the
  chip only for "Next". The layout is unchanged.

**W-10 Nit: on the phone, the rows of "Last Backups & Weekly Check" start a line with "— Completed …".**
Screenshot: `u_dash_d13_files_skipped_pl.png`.
- Fix (CSS): at `max-width: 639px`, hide the "— " separator span and show the result text as its own line.

**W-11 Nit: the NAS-off card (d11) shows "Status: Off" under an "Off" chip, with no reason.**
Screenshot: `crop_u_dash_d11_nas_off.png`.
- Fix (`view.go`): replace the Status/Off pair with "The NAS backup is turned off in Settings."

**W-12 Nit: d27 cloud card: "Open problem: New empty destination (the cloud)" inside the Cloud card.**
- Also on the NAS card, the FY25-26 line runs on into a "Not Backed Up Yet" chip, and the FY26-27 line repeats
  "Failed" as text and as a chip.
- Fix (`view.go`): drop "(the cloud)" or "(the NAS)" inside its own card. Show the "Failed" chip or the "Failed:"
  prefix, not both.

### Backup details (`/runs/{id}`)

**W-13 Should: skipped files: two of the three "What To Do" steps are not actions.**
Screenshot: `u_run_skipped.png`.
- The steps are: "1. Close the program before the backup time. 2. AAM Backup copies the files in the next backup.
  3. If the same files are skipped for 3 nights, AAM Backup sends an email with the steps."
- Fix (run help text in `web/h_runs.go` or `failtext.go`): one step, "Close the program that has these files open
  before you leave the office." Then a plain line: "AAM Backup copies them in the next backup. After 3 nights it
  sends an email."

**W-14 Nit: check differences: the chip and the help heading both say "Check Found Differences".**
Screenshot: `u_run_check_diff.png`. Fix: make the help heading "What The Daily Check Found".

**W-15 Nit: the partial run text "Not complete (time limit)".**
Screenshot: `u_dash_d22_partial.png`. Fix (`view.go`): "Not complete: the backup ran out of time. It continues in
the next backup."

### Backup History (`/runs`)

**W-16 Should (owner, post-v1): you cannot find a file in Backup History.**
Screenshot: `u_runs_d13_files_skipped.png`.
- A person who asks "was tally.tsf backed up last night?" must open each row. The list has no search box. Zoho
  lists do.
- This is a new feature, so it is not for v1 (P217 freeze). Put it on the 2.1.2 list.
- The list stops at 200 rows (`RunsListLimit`, about 3 months). That is fine.

**W-17 Nit: the filters "All / NAS / Cloud / Problems Only" look like one group, but Problems Only cannot be
combined with NAS or Cloud.**
- Fix (template): put a small gap or a divider before "Problems Only", so that it reads as a separate filter.

**W-18 Nit: the Result column shows only "Safe" for a good night.**
- The Dashboard row says "47 files copied (8.2 MB) · Took 1 h". Fix (template): under the "Safe" chip, show the same
  muted sub-line that "2 files skipped" uses: "47 files copied".

### Settings (`/settings`)

**W-19 Should: "Restart: a change works only after you restart AAM Backup." is repeated under about 12 fields.**
Screenshots: `a_settings.png`, `a_settings_pl_mid.png`.
- On the phone, this sentence is half of every hint. It is tiring, and the Save bar already explains it.
- Fix (`web/h_settings.go` l.709–713): stop appending `hintRestart`. In `templates/settings.html`, after the label of
  a field with `.Restart`, render `<span class="chip chip-muted">Restart</span>`. The Save-bar sentence ("Changes in
  fields marked Restart…") then matches what the person sees.

**W-20 Should: the "(Read Only)" labels.**
- "Source Mode (Read Only)" and "Weekly Check Nights (Read Only)" are IT words.
- Fix (labels in `h_settings.go`): "Backup Mode" and "Weekly Check Nights". Show the value as plain text with the
  existing muted line "To change this, run the AAM Backup installer again." (the NAS section already says this).

**W-21 Nit: the page head is a whole card that holds only the word "Settings".**
- Fix (template): put "AAM Backup saves the settings only when every field is correct." inside that card as its
  sub-line, the same as Users and Audit Trail. This saves one band of space above the warnings.

**W-22 Nit: the Users page has its "Add User" form below the list.**
Screenshots: `a_users.png`, `a_users_pl.png`.
- A Zoho user looks for a primary "Add User" button at the top right of the list.
- Fix (`templates/users.html`): add `<a class="btn" href="#add-title">Add User</a>` on the right of the page head.
  Give "Remove User" in the list red text (`color: var(--error)`), the same as on its confirm page.

### Audit Trail (`/audit`)

**W-23 Should: a settings change shows the field hint inside the label.**
Screenshot: `a_audit_after.png`.
- It reads: "Changed the settings: NAS > Backup Schedule, Email > Alert Recipients (One Email Address On Each Line)".
- Fix (where the audit row maps keys to labels): cut the label at " (" when the text in brackets is a hint. Or keep
  a short label next to each Settings field: "Email > Alert Recipients".

**W-24 Nit: "Logged in" rows bury the real actions.**
Screenshot: `crop_audit_pd.png`. Owner choice: a filter "Hide Logins" in the filter bar. It is a small query
change, so it is not proposed for v1.

### Restore (`/restore`)

**W-25 Should: the "Restore From Cloud" card talks about the NAS.**
Screenshot: `a_restore.png`.
- Step 2 says "Choose the NAS or the cloud…", and the card also says "For the NAS, turn on the NAS first."
- Fix (`templates/restore.html` or `restore.go`): rename the card to "Restore A Whole Year (NAS Or Cloud)".
- Move "Turn on the NAS first." to step 1 of the NAS card ("If the NAS is off, turn it on. Then open File Explorer
  on any office computer.").

### Confirm and decision pages

**W-26 Should (wording B-13, still open): a User sees `gs://test-bucket` and the backup marker.**
Screenshots: `u_d27_confirm.png`, `u_d18_confirm.png`.
- The Confirm page says "Use the cloud (gs://test-bucket) as the destination…". The P2 card can also show "AAM
  Backup found this marker on the destination: …".
- Fix (`web/decision.go` `destAddress`): for the cloud, show "(the bucket test-bucket)". Keep `\\nas\backups` for the
  NAS, because the office knows that path. Move the marker line (`prompts.go` `adoptPrompts`) into the For Support
  block.

### Other open wording items

**W-27 Nit:**
- **C-02:** done for "Try For 7 More Days": `prompts.go` l.249 (P6) and l.309 (P7) use the same text. One open
  point remains for the owner. "Stop Backing Up This Folder" still has two names: "Stop Backing Up This Folder
  (Keep The Backup)" (P4, l.233) and "Accept And Stop Backing Up This Folder" (P7). They are different situations,
  so this is acceptable. The owner can choose one.
- **B-09:** done on the web. The labels are "What Happened", "Is Your Data At Risk?" and "What To Do"/"Step N".
- **SYS-05:** the free-space text falls back to "has only an unknown amount of free space" when the size could not
  be read. This can happen in production (`runner.go` l.160). Fix (catalog l.475): "The system disk (C:) of the
  main server is almost full. Free space: {free}." Set the fallback to "not known".
- **I-03:** still there: `cli/cmd_set_password.go` l.181 "…the Admin password and the User password must not be the
  same". It can be reached only on an upgraded install that still has a stored viewer hash. Fix: "…must not be the
  same as the old shared User password", or remove the check.
- **I-04:** done. "WITH WARNINGS" is gone, and "WARN:" stays for scripts.
- **I-05:** "Secret %s updated." is still there (`cmd_set_secret.go` l.89). It is IT text, so it is acceptable.
- **I-06:** the installer still says "Write it like …" (`aam.iss` l.429, 519, 552). These lines are not locked
  upgrade strings, so they can become "Type it like …".
- **I-07, I-08:** support text, OK as is.

## 2. Checked and good (no action)

- **Monday glance (d01):** one green line, "Your files are safe in 2 places / You do not need to do anything.", is
  clear in 3 seconds on desktop and phone, light and dark.
- **Act on a problem (d03):** Run Backup Now gives the done line "AAM Backup put the backup to the NAS in the queue…".
  Close hides the item and says when it comes back. Failed run page: the steps, then Run Backup Now on the same page.
- **Decision (d18, d27):** the confirm page says what happens and that the name is recorded. The done line names the
  destination.
- **Many pending (d27):** "Needs Your Action (4)", one open card, and the others as one-line rows with a chip and
  "Show". This is the Zoho list-then-detail pattern, and it works on the phone.
- **Admin:** the schedule pick lists save with "AAM Backup saved the settings.". A bad address is refused, with a red
  ✕ line and plain text ("This is not an email address: not-an-email."). Send Test Email and Check Now show a clear
  result table. Add User and Reset Password name the person. Audit Trail filters by person and period. Account and
  Appearance are simple.
- **User role:** Settings gives "An Admin Is Needed". History tells the User to ask the Admin for a file.
- **Phone (390 px):** no page scrolls sideways. The Admin menu wraps to two rows. The Users and Audit Trail tables
  become cards with correct labels.

## 3. Demo limits, not findings

These come from the test harness. They do not happen in the product. Fix them in the demo only if the W10
click-through needs them.

- After "Use This Destination", the same card and button stay. `demoRunner.ApplyDecision` opens no decision. In
  production, `adoptPrompts` shows P2b ("AAM Backup uses this destination in the next backup.").
- Pressing "Email Weekly Report" opens "There is no request for this report yet. Press Email Weekly Report…".
  `srvRunner.Enqueue` is a stub. Use `AAM_UI_DEMO_REPORT` to see the states.
- The four "Look At These Settings" warnings (the source folder is missing, 20:00 and 18:00 are outside the night
  window, both backups can run at the same time) come from the demo config. The real default is daily 23:00.
- In d24, SYS-05 shows on the NAS only, so the headline is "Some files are not backed up". In production the
  main-server disk stops both destinations.
- In d13, History shows the two earlier nights as "Safe" while the card says "3 nights". The seed adds only one
  SKIPPED_FILES row.

## 4. Must list

1. **W-01:** the headline `headSomeNot` becomes "A backup has a problem".
2. **W-02:** the MAIL-02 banner says that backups still run, that nobody gets the emails, and "Tell the Admin".
3. **W-03:** the LCK-01 text: no "1 files", no "(the longest: …)", the path only once, and a practical step.
