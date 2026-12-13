# Page review, 2026-12-13 (R1 of FINAL_UI_PLAN)

Reviewer: Opus, acting as a UX reviewer. Method: a clean snapshot of HEAD `f58d1164` and the demo server
(`TestUIDemoServer`). Each page was fetched as Admin and as User, then rendered in headless Chrome at 1440 px and at
390 px (phone; a 390 px iframe, so that the media queries are real). I looked at the PNGs. States: d01_all_good,
d03_nas_failed, d09_backup_runs, d12_whole_folder, d13_files_skipped, d14_email_broken, d15_first_run,
d20_check_differences, d27_many_pending. No product code was changed. Send Test Email was not pressed.

Marks: **Must** = before the production release. **Should** = release if time allows. **Could** = later.
All items are template, CSS or display-text changes unless section 5 lists them as logic.

Things the demo cannot show, and that are **not** product bugs:
- Approve on the Confirm Decision page gives AAM-SYS-13 in the demo. The demo runner has no `ApplyDecision`. The
  "Saved. ..." banners were checked through `/status?done=...`.
- The report email page shows "AAM Backup did not send this report yet." after the button is pressed. The demo
  runner makes no run, so there is no `?run=`. The Waiting, Sending, Sent and Not Sent states were read from
  `reportmail.html` and `h_report_email.go`. They were not seen.
- Seeded data: "updated 25 days ago" on the d09 progress line, "Waiting Since" later than "Started", "Version test",
  "Boot ID", `0.0.0-dev`, "Test Firm", only `C:\` in the folder picker, and "Last Login: Never" for Priya although
  the Audit Trail shows her logins.
- No demo state has a weekly check run (`weekly_audit`), so the detail page of a weekly check was not seen. Add
  such a state to `dsStates` before W4 (Should).

---

## 1. Summary verdict and the top 10 changes

**Verdict.** The product is close to release. The Dashboard is clear, and its first 5 seconds work in every state
I opened. Users, Audit Trail, Account, Login and the error pages are plain and correct. The weak places are the
places a person goes *after* the Dashboard:
- **Backup details** is good for a failed backup. It gives no help for "some files skipped" or "check found
  differences", and it offers about 30 support fields to every reader.
- **Backup History** has two columns that say nothing ("Kind" is always "Backup", and "Problem" is mostly "-").
- **The flows after a button** (run a backup, approve a decision, email a report) end on short or generic text. The
  text does not name the destination or the action.
- **The words for the check are not the same everywhere.** The pages say "Verify Now", "weekly check", "daily
  check" and "Check Found Differences" for related things, and nothing tells the person what to do next.
- **On a phone, the Admin cannot see Audit Trail and Settings in the menu.** The menu scrolls sideways, and nothing
  shows that it scrolls.

No page needs to be removed, and no new page is needed. The menu is correct as it is (see section 2).

**Top 10 changes**

| # | Change | Where | Mark |
|---|---|---|---|
| 1 | The phone menu wraps to two lines, so all menu items are visible. No hidden sideways scroll. | `app.css` `.top nav` | Must |
| 2 | Backup details: put the "All Details" fold-out for the Admin only, with the title "For Support". Add a "What To Do" box for "Some Files Skipped" and for "Check Found Differences". Add **Run Backup Now** on a failed backup. | `run.html`, `h_runs.go` (data only) | Must |
| 3 | Use one set of words for the check: button **Verify Now**, result **Check Found Differences**, and in sentences "the daily check" or "the weekly check". Today a backup row says "Copied. The daily check failed" next to an amber chip, with no step. Give it a step. | `run.html`, `failtext.go`, catalog texts | Must |
| 4 | Backup History: use the columns Date And Time, Destination, FY Folder and Result. The problem text goes under the chip. A weekly check row reads "Weekly Check" under the destination. Remove the "-" cells, the "maximum of 200" line (show it only when the list is full) and the footer. | `runs.html` | Must |
| 5 | Confirm Decision: the heading names the decision. The button repeats the action ("Try For 7 More Days", not "Approve"). Say that AAM Backup can ask for the password again. | `confirm.html`, `h_confirm.go` (text) | Must |
| 6 | Messages after a button name what happened: "AAM Backup started the backup to the NAS." (not "started the run"). A decision banner names the folder and the destination. | `h_status.go` done texts | Must |
| 7 | Report email page: give the state chip colour, an icon and a word. Show the title "Weekly Report Email". While the state is Waiting or Sending, refresh the page every 10 s (meta refresh, no JavaScript). Show the plain empty-state text. | `reportmail.html` | Must |
| 8 | Forms show each error once, under its field (today Account, Add User and Reset Password show it twice). Show the password rule before the person types: "At least 10 characters." | `account.html`, `users.html`, `useraction.html` | Must |
| 9 | Settings: 7 sections instead of 13 links, in Dashboard order (NAS before Cloud). One "Advanced" section for the rare keys. The Save bar applies to all sections (the secret fields use the HTML `form` attribute). Warnings link to their field and end with a full stop. | `settings.html` (W1 is building it) | Must |
| 10 | Dashboard, real problems only: (a) when email does not work, the hero must not say "You do not need to do anything"; (b) a destination that waits for a decision shows **Waiting For You**, not **Failed**; (c) hide **Verify Now** until the first backup exists; (d) the disabled **Download Monthly Report** must not look like a button. | `status.html`, `dashboard.go` | (a)(b) Must, logic; (c)(d) Should |

---

## 2. Navigation and global

### Menu
- **Admin:** Dashboard · Backup History · Restore · Users · Audit Trail · Settings. **Keep all six.** Each has a
  different job and a different time of use. Merging Users with Audit Trail would make one long page that the Admin
  opens for two unrelated reasons. Restore inside Backup History would hide it on the day it is needed most.
- **User:** Dashboard · Backup History. **Keep.** Account is on the name link (see below).
- **Order (Should):** Dashboard · Backup History · Restore · Settings · Users · Audit Trail. The daily pages come
  first, then setup, then people.

### Header
- **Must: the phone menu.** At 390 px the menu shows "Dashboard, Backup History, Restore, Users". Audit Trail and
  Settings are off-screen, and the scroll bar is hidden (`overflow-x: auto; scrollbar-width: none`). Change
  `.top nav` below 1024 px to `flex-wrap: wrap; overflow-x: visible; justify-content: flex-start`. Six items fit
  in two lines of 44 px. A User has two items and one line.
- **Should: the name and role.** The header shows "Admin [Admin]" and Account shows "You are logged in as Admin
  (Admin)". When the name is the same as the role, show the name only. In the template: `{{if ne .Who .RoleName}}`.
  For other people keep "Priya [User]".
- **Should: the way to Account.** The underlined name is the only way to Account, and a User does not know this.
  Give the link `title="My Account"` and the same label for screen readers. Keep it in the header.
- The header shows "AAM Backup" and not the firm name. That is correct. Fix the Settings hint instead (W3 item 5).

### Footer
- "AAM Backup 2.1.1 · Last Updated 22:53:06 IST" shows on the Dashboard and Backup History. **Keep it on the
  Dashboard only** (support asks for the version; "Last Updated" matters on a page that refreshes itself). Remove it
  from Backup History (W3 item 1).

### Consistency
- **Must:** link texts are Title Case on every page: "Back To Dashboard". The program-error page (AAM-SYS-13) has
  "Back to the dashboard".
- **Should:** "Page Not Found" for an unknown address (`/nosuchpage`) shows a header with no menu and no Log Out.
  `/runs/999999` shows the full header. Use the full header whenever the person is logged in (logic: section 5).
- **Should:** every status chip has an icon. The report email chip has none. The phone "This Week" chips
  look like text only: check that the icon stays at 390 px.
- **Should:** use one icon for "waits": a clock. Today **Waits** uses the turning-arrows icon of **Runs Now**.
- Back links: Backup details uses "← Back To Backup History" at the top. Folder, Check and Report email use an
  outline button "Back To Settings" / "Back To Dashboard" at the bottom. **Keep both kinds**: a top link on a page
  that the person reads, a bottom button on a page that ends a task.

---

## 3. Pages

### 3.1 Login (`/login`)
- **Purpose:** every person, every time. Looks clean on desktop and on a phone.
- **Keep:** everything. Name, Password, Log In, "Ask the Admin if you need your password reset."
- **Change (Could):** "Ask the Admin if you need your password reset." → "Forgot your password? Ask the Admin."
- **Expected states:** wrong password → one red line "The name or the password is not correct."; too many tries →
  "Too many wrong tries from this computer. Wait 15 minutes. Then try again."; re-login for a decision → the note
  "Type your name and password again to confirm this change." (already there).
- **Phone:** good.

### 3.2 Dashboard (`/status`), light review only
- **Purpose:** "Are my files safe? Must I do something?" The hero answers this in 5 seconds in every state.
  Do not change the layout.
- **Real problems found:**
  - **Must (logic) - d14 email broken.** A red banner says "AAM Backup could not send email since 17 Nov...". Below
    it the hero says "Your files are safe in 2 places. You do not need to do anything." That is a contradiction. When
    email is broken, the hero says "Your files are safe, but something needs your attention" and the banner
    shows as an item in "Needs Your Action". For a User the step is "Ask the Admin to check the email settings."; for
    the Admin it is "Open Settings > Email. Press Send Test Email." Also give the banner an icon.
  - **Must (logic) - d27 decision.** The Cloud card and the line say **Failed**, and the last-backups row says
    "Stopped for safety: you must decide". A stop that waits for a person is not a failure. Show the chip
    **Waiting For You** (amber, clock icon). The line "Open problem: New empty destination (the cloud)" becomes
    "The cloud is empty. Decide in Needs Your Action."
  - **Should - d27 NAS FY25-26.** "The final backup of FY25-26 never worked. You must decide what to do." sits next
    to a grey chip **Not Backed Up Yet**. Remove that chip on this line: the red sentence is the status.
  - **Should - d15 first run.** "AAM Backup starts the first copy soon" → "AAM Backup makes the first copy in the
    next backup (14 Dec, 20:00)." Hide **Verify Now** until a backup exists (there is nothing to verify).
  - **Should - d09 running.** "Waiting: backup for the cloud, FY26-27 (queued 13 Dec 22:57)" → "Waits for the NAS
    backup to end. Starts after it." If the order is not known: "Waits. In the list since 22:57." Remove "queued".
  - **Should - Reports panel.** The disabled **Download Monthly Report** looks almost the same as the enabled
    buttons. Show it as muted text without a border: "Monthly Report: available after the first complete month."
    Remove the separate small line.
  - **Could - "Last Backups & Weekly Check".** When there is no weekly check in the list, the title promises one.
    Title: "Last Backups". Weekly check rows show "Weekly Check" in their text.
  - **Could - "This Week".** The column of today shows "—" before the night backup. Show "Later" (muted) in today's
    column when the backup is still planned for today.
- **Phone:** good, apart from the menu (section 2).

### 3.3 Backup History (`/runs`)
- **Purpose:** User and Admin. "Did last night's backup work? What happened on Tuesday?" Usually opened from
  "See All Backups" or a filter link on a destination card.
- **Keep:** newest first, All / NAS / Cloud filters, the colour+icon chips, the date as the link.
- **Remove (Must):** the "Kind" column (always "Backup"); the "Problem" column with "-" in most rows; "The list
  shows a maximum of 200 entries." (show only when 200 rows are shown: "Only the newest 200 backups are shown.");
  the footer.
- **Change (Must):** columns **Date And Time · Destination · FY Folder · Result**. Under the Result chip, one muted
  line with the problem title ("The NAS did not start", "2 files skipped"). A weekly check row: Destination cell
  "NAS" and a second line "Weekly Check". The page subtitle: "Newest first. Press a date to see the details."
- **Change (Should):** the link text for screen readers today reads "12 Dec 2026 20:00, Backup 8". Remove
  "Backup 8" (the number means nothing to the person).
- **Add (Could):** a fourth filter "Problems Only". This needs logic (section 5).
- **Expected states:** empty → "No backups yet. The first backup runs at 20:00 (NAS) and 18:00 (Cloud)." (the
  times come from the next-run data that the Dashboard already has; otherwise keep "No backups yet."); running →
  chip **Runs Now**; waiting → chip **Waits** (clock icon).
- **Phone:** the rows become cards. Good. After the column change each card has 4 lines instead of 6.

### 3.4 Backup details (`/runs/{id}`)
- **Purpose:** "What went wrong, and what must I do?" Opened from Backup History or from a Dashboard row.
- **Keep:** heading "Backup on 12 Dec 2026 20:00", the line "NAS · FY26-27", chip, Started / Ended cards, the fault
  card (What Happened / Is Data At Risk? / What To Do) for a failed backup. This card is very good.
- **Remove / move (Must):** the "All Details" fold-out has about 30 fields (Boot ID, Process ID, Order in the
  group, Status Reason "fault", Log Folder, rclone version...). Show it **to the Admin only**, with the title
  **For Support**. A User does not see it (W3 item 2).
- **Add (Must):**
  - **Failed backup:** a **Run Backup Now** button for that destination under "What To Do". This uses the
    existing `POST /trigger/backup` with `target`. Step 1 of the text already tells the person to press it.
  - **Some Files Skipped (d13):** today the page shows only "Number of files 2". Add under the list: "These files
    were open in a program during the backup. Close the files at the end of the day. AAM Backup copies them in the
    next backup. If the same files are skipped for 3 nights, Contact Support." Show the file names (the template
    already supports `LockedPaths`; the demo has none).
  - **Check Found Differences (d20):** today: the heading line "Copied. The daily check failed", an amber chip, no
    card, no step. Show a card like the fault card: "What Happened: After the copy, AAM Backup compared the backup
    with the files on the main server. N files are different." / "Is Data At Risk? The backup has the files of the
    last good backup. The different files are copied again in the next backup." / "What To Do: Nothing now. If
    the next backup also shows differences, Contact Support." The exact risk text must come from the catalog
    (section 5, if the catalog has no entry).
  - **Success:** one fact card "Files Copied: 12 · Files Deleted: 0" when the numbers exist. Today a successful
    backup shows only Started and Ended. This tells the person nothing about what was saved.
- **Change (Should):** "Ended 12 Dec 2026 21:00 (1 h 0 min)" → "Ended 12 Dec 2026 21:00 · Took 1 h". The Dashboard
  uses "Took 1 h".
- **Change (Should):** the notes "It is a catch-up backup." and "Backed up without a snapshot" are support words.
  "Catch-up": "This backup started late because the main server was off at the planned time." "Without a
  snapshot": move it into For Support.
- **Phone:** good.

### 3.5 Restore (`/restore`), Admin
- **Purpose:** "A file is lost or damaged. Where is the copy?" Rarely opened, and opened under stress.
- **Keep:** the two cards (NAS, Cloud), the paths in code boxes, the numbered steps, the red warning, "Contact
  Support" for one file from the cloud.
- **Change (Should):** subtitle "These are instructions. This page does not change any file." → "How to get your
  files back. This page changes no files."
- **Change (Should):** the order in the NAS card. First "How To Restore" (steps 1–2), then the folder path, then
  "Old versions" as a second smaller block. The person comes for the steps, not for the explanation of
  `_versions`.
- **Change (Must, STE):** "Do not copy over the live files before you check them." → "Do not replace the files on
  the main server before you check the copies."
- **Change (Should):** the `_versions` text → "Earlier copies of changed or deleted files. Each folder name has the
  date and time of one backup. AAM Backup keeps them for 90 days."
- **Expected states:** NAS turned off in settings → only the Cloud card; two FY folders active → one path for each
  FY folder; never backed up → no folder (P285 item 7).
- **Phone:** good. The long UNC path must wrap (check `overflow-wrap: anywhere` on the code box).

### 3.6 Users (`/users`) and its pages, Admin
- **Purpose:** add a person, reset a forgotten password, remove a person who left.
- **Keep:** the table, the buttons on each row, Add User at the end, the rule that the Admin row has Rename only.
- **Change (Should):** the subtitle "There is one Admin. Users cannot open Settings, Users, Audit Trail or Restore."
  → "Users can see the Dashboard and Backup History, start backups and make decisions. Only the Admin can open
  Restore, Settings, Users and Audit Trail."
- **Change (Must):** show the password rule under "First Password" before the person types: "At least 10
  characters." Today the rule is shown only in the error.
- **Change (Must):** an error shows once, under its field. Today "The password is too short. Type at least 10
  characters." shows at the top and again under the field (same on Reset Password).
- **Change (Should):** **Remove User** on the confirm page is the destructive button: red outline. The row button
  stays neutral.
- **Change (Could):** "Type The Password Again" → "Type It Again".
- **Expected states:** after add → green line "AAM Backup added the user. The user must change the password at the
  first login." (seen; good); remove of the Admin → "Page Not Found / There is no such user, or this change is not
  possible." (seen). Better: the Admin row has no Remove button, so that page is reached only by a typed address.
  Keep.
- **Phone:** good. The rows become cards.

### 3.7 Audit Trail (`/audit`), Admin
- **Purpose:** "Who approved that? Who pressed Run Backup Now?"
- **Keep:** person filter, period filter, newest first, plain-sentence actions ("Approved: Try for 7 more days on
  the NAS (FY25-26)"). The sentences are very good.
- **Remove (Should):** the "Role" column. The name already says who it is, and the column is empty for "Setup".
- **Change (Could):** with more than 6 people the person chips use 2 lines. Above 8 people use a dropdown with an
  "Show" button (form GET, no JavaScript).
- **Expected states:** no actions in the period → "No actions in the last 7 days." (check that this text exists).
- **Phone:** good.

### 3.8 Account (`/account`)
- **Purpose:** change own password, or the forced change after a reset.
- **Keep:** the form, "After the change, you log in again."
- **Change (Must):** an error shows once, under its field (today twice: at the top and under the field).
- **Change (Must):** the password rule under "New Password": "At least 10 characters."
- **Change (Should):** "You are logged in as Admin (Admin)." → "You are logged in as **Priya**. Role: User." For
  the Admin: "You are logged in as **Admin**."
- **Expected states:** must change → the note at the top "Change your password now. Then you can open the other
  pages." (exists); menu hidden or disabled in that state (check).
- **Phone:** good.

### 3.9 Confirm Decision (`/decisions/confirm`)
- **Purpose:** the last stop before a decision that changes what is backed up.
- **Seen:** heading "Confirm Decision", one sentence, "AAM Backup records your name with this decision.",
  **Approve** / **Cancel**.
- **Change (Must):** the heading names the decision, and the button repeats it:
  - extend_final: heading "Try The Final Backup Of FY25-26 For 7 More Days?", button **Try For 7 More Days**.
  - retire_folder: heading "Stop Backing Up FY25-26 On The NAS?", button **Stop Backing Up FY25-26**; the
    existing sentence "AAM Backup keeps the backup that exists." stays.
  - adopt_target: heading "Use The Empty Cloud As The Backup Destination?", button **Use This Destination**.
- **Add (Must):** a line under the buttons: "AAM Backup can ask for your password again before it saves this."
  (the 30-minute rule sends the person to the login page without warning).
- **Keep:** Cancel as the outline button; "records your name".
- **Note:** W3 item 8 says "confirm page words" are still open with the owner. This is my proposal for that
  decision.
- **Phone:** good.

### 3.10 Report email page (`/report-email/{kind}`)
- **Purpose:** "Did my email go?" after **Email Weekly Report** on the Dashboard.
- **Seen (demo only):** heading "Email Weekly Report", "AAM Backup did not send this report yet.", **Back To
  Dashboard**.
- **Change (Must):** heading "Weekly Report Email" / "Monthly Report Email" (the page shows a state, not a button).
- **Change (Must):** the state chip uses colour + icon + word: Waiting (clock, grey), Sending (arrows, blue), Sent
  (tick, green), Not Sent (cross, red). Today it is a bare `status-chip`.
- **Add (Must):** while Waiting or Sending: `<meta http-equiv="refresh" content="10">` and the line "This page
  updates every 10 seconds." (same as the Dashboard). No JavaScript.
- **Change (Should):** the empty state "AAM Backup did not send this report yet." → "There is no request for this
  report yet. Press Email Weekly Report on the Dashboard."
- **Expected states:** Sent → "AAM Backup sent the report to 2 email addresses." with "Asked for on 13 Dec 22:53 by
  Priya."; Not Sent → the reason and "Ask the Admin to check Settings > Email." (User) / "Open Settings > Email.
  Press Send Test Email." (Admin); no recipient → the refused page "There is no email address for reports. Ask the
  Admin to add one in Settings." (exists).
- **Phone:** good.

### 3.11 Settings (`/settings`), layout only (W1 is rebuilding the controls)
- **Purpose:** first install by support; later, rare changes by the Admin (a new email address, a NAS password).
- **Seen problems:**
  - 13 jump links in two rows (Firm, Files To Back Up, Financial Year, Cloud Backup, NAS Backup, Night Window,
    Weekly Check And Reports, Email, Network, Dashboard, Passwords And Key, Check The Connections, Restart).
  - Three sections (Financial Year, Network, Dashboard) show only a closed "Advanced Settings" bar. They are empty
    boxes.
  - **Save Settings** is in the middle of the page. Passwords, Check and Restart come after it. That gives three save
    buttons with different scopes.
  - Cloud comes before NAS. Everywhere else NAS is first.
  - The top warnings repeat the inline warnings, have no link to the field and no full stop ("...overlaps with NAS
    Backup > Backup Schedule").
  - The intro paragraph has 4 sentences about saving and restart.
  - The Firm Name hint says the name shows "at the top of the pages". It does not (W3 item 5).
- **Proposed layout (Must):** seven sections, with seven jump links:
  1. **Files To Back Up**: Firm Name ("AAM Backup uses this name in emails and reports."), Source Mode
     (read-only), Source Folder + Browse For A Folder.
  2. **NAS**: NAS Folder Path, NAS User Name, **NAS Password** (status chip + new password), Backup Schedule, Keep
     Old Versions, Wake-On-LAN (turn on, MAC, broadcast), Turn Off After Backup. Advanced: Time Limit, Bandwidth
     Limit.
  3. **Cloud**: Bucket Name, Folder In The Bucket, **Google Cloud Key** (status chip + upload), Backup Schedule.
     Advanced: Time Limit, Bandwidth Limit.
  4. **Email**: Server, Port, User Name, **Gmail App Password**, Sender, Alert Recipients, Report Recipients,
     **Send Test Email**. Advanced: Nights At The Time Limit Before An Email, Healthcheck URL.
  5. **Reports And Weekly Check**: the two report tick boxes, the weekly check nights (read-only). Advanced: the
     weekly check time limit.
  6. **Advanced**: one section, closed by default, with sub-headings: Financial Year (2 dates), Night Window (2
     times), Large Deletion Alert (3 limits), Network (Proxy), Dashboard (address, public address), Stall Time.
  7. **Check And Restart**: Check Now (with its text), Restart AAM Backup.
- **Save (Must):** one sticky bar at the bottom: **Save Settings** on the right, and on the left "Changes in fields
  marked 'Restart' work after you press Restart AAM Backup." The secret fields are separate forms. HTML cannot nest
  forms, so put each secret's own form outside the main form and connect its inputs and button with the
  `form="secret-nas"` attribute. This needs no JavaScript, and the field can stay inside its section. Each secret
  keeps its own **Save NAS Password** button, because a secret save must not save the other fields.
- **Warnings (Must):** one list at the top, titled "Look At These Settings". Each line is a link to its field
  (`#nas-schedule`) and is a full sentence: "The NAS backup starts at 20:00, before the night window (23:00). It
  can run only until the night window ends." Do not repeat them inline. Inline, show only a small amber
  marker on the field.
- **Remove (Should):** the 4-sentence intro. Replace with one sentence: "AAM Backup saves the settings only when
  every field is correct."
- Already fixed by W1, so not proposed again: the browser's "06:00 PM" time display becomes 24-hour hour/minute
  lists; the check result shows words.
- **Phone:** the sections stack well. With 7 jump links the link block becomes 3 short rows instead of 7.

### 3.12 Choose A Folder (`/settings/folder`), Admin
- **Purpose:** pick the source folder without typing.
- **Keep:** the drive list, "Use This Folder", "Back To Settings".
- **Change (Should):** "(Fixed)" → "Local Drive". Map the other Windows drive types the same way, for example
  Removable → "USB Drive" and Remote → "Network Drive". Only "(Fixed)" was seen in the demo.
- **Change (Should):** the intro has 3 sentences. Keep one: "Choose a folder. Then press Use This Folder. AAM Backup
  saves it only when you press Save Settings."
- **Add (Should):** the current path as a breadcrumb at the top ("C:\ > Data > Accounts"), each part a link.
- **Phone:** good.

### 3.13 Check result (`POST /settings/check`), Admin
- **Seen:** "Check Now / This is the result of the test...", table Check · Result (PASS/WARN) · What Was Found · What
  To Do.
- W1 changes the words. **Layout additions (Should):** heading "Connection Check"; one summary line at the top
  ("2 of 2 tests passed" or "1 test failed. Read What To Do."); an empty "What To Do" cell shows "-" not blank;
  **Back To Settings** goes to `/settings#check`.

### 3.14 Messages and errors (`message.html`)
- **Seen:** "Backup Not Found" (good: icon, one sentence, one button), "An Admin Is Needed" (good), "Page Not
  Found" (no menu, see section 2), "AAM Backup had an unexpected error (AAM-SYS-13) / AAM Backup keeps running. /
  Back to the dashboard".
- **Change (Must):** the SYS-13 link text "Back To Dashboard". Add the line "If this comes again, Contact Support.
  Tell them the code AAM-SYS-13."
- **Change (Should):** the icon is an "i" for every message. Use the red cross for errors (500, refused) and the
  "i" for "not found" and "not allowed".

---

## 4. Flows

**Run a backup now (User or Admin).** Dashboard card → **Run Backup Now** → back on the Dashboard with the green
line "AAM Backup started the run." and the card shows **Runs Now** or **Waits**.
- **Must:** the line names the destination and the real state: "AAM Backup started the backup to the NAS." or, when
  it waits, "The backup to the NAS waits for the cloud backup to end." Remove "run".
- **Should:** the green line goes away on the next automatic refresh (the URL keeps `?done=`; redirect the refresh to
  `/status`, or use the meta refresh URL `/status`).

**Approve a decision (User or Admin).** "Needs Your Action" row → **Show** → the open card with the two buttons →
Confirm Decision → **Approve** → (login again if older than 30 min) → Dashboard "Saved. AAM Backup backs up this
year for 7 more days."
- **Must:** the confirm page changes in 3.9.
- **Must:** the "Saved." line names the folder and destination: "Saved. AAM Backup backs up FY25-26 on the NAS for 7
  more days."
- **Should:** in "Needs Your Action", when the open item is a problem and a decision is waiting, open the decision
  first. A decision stops a backup; a problem with a step does not (logic: sorting).

**Email or download a report.** Dashboard Reports → **Email Weekly Report** → the report email page (state). →
**Back To Dashboard**. Download → the PDF opens in the browser (checked: a valid PDF is returned).
- **Must:** the report email page changes in 3.10.
- **Should:** in the d14 state (email broken) the Email buttons stay active and lead to a page that will end in
  "Not Sent". Show under the buttons: "Email does not work now. Use Download." (logic: section 5).

**Add a user (Admin).** Users → Add User form → green line → the new person logs in → is sent to Account to change
the password.
- **Must:** the password rule is visible before typing; each error shows once.
- **Should:** the green line gives the next step: "Tell Ravi the name and the first password. Ravi must change the
  password at the first login."

**Change password (any person).** Name link → Account → form → log in again.
- **Must:** errors once; rule visible. **Should:** a visible "My Account" title on the name link.

**Restore a file (Admin).** Restore → NAS card → copy the path → File Explorer.
- **Should:** steps first, then paths (3.5). **Could:** a "Copy" hint is not possible without JavaScript; keep the
  path in a code box that selects easily (`user-select: all` in CSS).

**Look at a problem from an email.** The alert email links to the Dashboard (or the backup details). Backup details
with the fault card is the strongest page today; the run-now button on it (3.4) closes the loop.

---

## 5. Items that need program logic (separate from the template work)

| # | Item | Why it is logic | Mark |
|---|---|---|---|
| L1 | Hero headline when email is broken (d14) must not say "You do not need to do anything"; the email problem becomes an item in "Needs Your Action" with a role-dependent step. | Headline selection in `dashboard.go`. | Must |
| L2 | A destination stopped for a decision shows **Waiting For You**, not **Failed** (card chip, wire chip, "This Week" cell, last-backups row). | Status-to-chip mapping. | Must |
| L3 | "Check Found Differences" needs a fault-card text (What Happened / Is Data At Risk? / What To Do). If the catalog has no entry for this result, add one. | Fault catalog and `h_runs.go`. | Must |
| L4 | Done messages name the destination, the FY folder and whether the backup started or waits. | `?done=` carries only a word now; the handler must pass target and FY. | Must |
| L5 | Confirm page heading and button text for each decision kind. | Text per kind in `h_confirm.go` (display only). | Must |
| L6 | Backup details: For Support fold-out only for the Admin; a "Files Copied / Deleted" card on success. | Role and fields passed to the template. | Must |
| L7 | "Page Not Found" for unknown addresses uses the full header when the person is logged in. | The not-found handler does not read the session. | Should |
| L8 | "Needs Your Action" opens a waiting decision before a problem. | Sort order. | Should |
| L9 | Report Email buttons show "Email does not work now. Use Download." when email is broken. | The panel must know the email state. | Should |
| L10 | Backup History filter "Problems Only". | New filter in the run query. | Could |
| L11 | Hide **Verify Now** before the first good backup of that destination. | Needs "has a good backup" in the card data (it has Last Good Backup; this may be template-only). | Should |
| L12 | A demo state with a weekly check run, so that W4 can render it. | Test seed in `dashboard_test.go`. | Should |

---

## 6. Screenshot files I looked at

All files are in `C:\Users\malliath\AppData\Local\Temp\claude\s\913658379626\scratchpad\review\out\` (`_d` = 1440
px desktop, `_m` = 390 px phone). The HTML of every fetched page is next to the `png` folder.

- `d03\png\Admin_status_d.png`, `d03\png\Admin_status_m.png` (Dashboard, NAS failed)
- `d03\png\Admin_trigger_backup.post_d.png` (after Run Backup Now)
- `d03\png\Admin_runs_d.png`, `d03\png\Admin_runs_m.png` (Backup History)
- `d03\png\Admin_runs_6_d.png` (failed backup details)
- `d03\png\Admin_restore_d.png` (Restore)
- `d03\png\Admin_users_d.png`, `d03\png\Admin_users_m.png` (Users)
- `d03\png\Admin_audit_d.png` (Audit Trail)
- `d03\png\Admin_account_d.png`, `d03\png\User_account_password.post_d.png` (Account, with an error)
- `d03\png\Admin_settings_d.png` (Settings, full height), `d03\png\Admin_settings_m.png`
- `d03\png\Admin_settings_folder_d.png` (Choose A Folder)
- `d03\png\Admin_settings_check_d.png` (Check Now result)
- `d03\png\Admin_report-email_weekly_d.png` (report email page)
- `d03\png\Admin_runs_999999_d.png` (Backup Not Found)
- `d03\png\login_m.png` (Login, phone)
- `d27\png\Admin_status_d.png`, `d27\png\Admin_status_open-p5-nas-fy25-26_d.png` (many items, a decision open)
- `d27\png\User_confirm_retire_d.png` (Confirm Decision as User)
- `d09\png\Admin_status_d.png` (backup runs)
- `d13\png\Admin_runs_6_d.png` (some files skipped)
- `d14\png\Admin_status_d.png` (email broken)
- `d15\png\Admin_status_d.png` (first run)
- `d12\png\Admin_status_m.png` (whole folder, phone)
- `d20\png\Admin_runs_6_d.png` (check found differences)

Pages checked as HTML text only: User Dashboard d27 (no step names Settings, which is correct by P283), the `?done=`
banners, Add User (error and success), Remove / Rename / Reset pages, `/settings`, `/restore` and `/users` as User
(403 "An Admin Is Needed"), `/nosuchpage`, and the weekly PDF download (valid PDF).
