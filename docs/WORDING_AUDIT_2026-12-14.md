# Wording audit, AAM Backup 2.1.1 (14 Dec 2026)

Branch `2.1.1-fixes`, read at HEAD `fc1cf00a`, working tree. Another agent was changing `v2/internal/web` and
`core/faults/catalog.go` at the same time, so check each line number again before you edit. Nothing in the code
was changed. This file is not committed.

Readers: the staff and partners of the firm (User), the Admin, and support. Rules: `docs/GLOSSARY.md`, P274, P277,
P280 to P287. Earlier review already applied: `docs/ui/USER_REVIEW_2026-12-14.md` (F1 to F25, D1 to D4).

Locked text (not proposed for change): fault codes, placeholders, config keys, form field names, CLI verbs,
restore "Done. N files restored to", `aam decide` "Saved", the `aam check` tab format, the iss `upgrade.go`
strings, and the P277 subject tags `[AAM Backup CRITICAL/RESOLVED/REPORT/ACTION/WARNING/INFO]`.

## Fix status (14 Dec 2026, branch 2.1.1-fixes)

Fixed in code and tests (areas): fault catalog and the two surfaces (`faults.RenderFor`, A-01 to A-21 except below); setting values passed by the caller (`minutes`, `retention_days`, `smtp_host`, `weekly_report`); dashboard, banners, chips, headlines, dates and units (B-xx); decisions and confirm pages (C-xx except C-02 and B-09/B-13); Backup History chips and run help (D-xx); Settings messages mapped in the web layer (E-01, E-02); restore page, Users page, trigger, folder browse, "Back To Dashboard" (F-01 to F-05); email subject, labels, resolved note, test mail (G-xx); reports: dates, badges, headings, destination names, footer, people text (H-01 to H-12, text only); CLI status words, restore tool name, GB (I-01, I-02). The W9 report buttons use one rule (commit 70e171d0).

Not done, or not fully done (needs the owner or a logic change):
- A-17 (CLK-03 step for Windows Server 2016 "Sync now"): not verified on the box, text unchanged.
- L-3: the night backup does not copy the CHK-01 files again; the text says that the weekly check does it.
- L-5: the restored-database banner goes away only when a save changes a setting; the text now says that.
- RPT-01: no code that raises it was found; its text is unchanged.
- Fault truth table, "not verified" codes: not traced one by one.
- C-02 (decision button texts, one more pass), B-09/B-13 (gs:// address only in For Support), I-03 to I-08 (nits): not done.
- The button word "Close" stays (owner decision P285).

## 1. Verdict

Most of the text is good. It is in plain STE style, the sentences are short, it names the NAS and the cloud, and
it tells the reader what to do. Earlier reviews fixed most of the jargon.

But the text is **not yet fully true**. These are the problems:

- **Wrong numbers.** Some fault texts hard-code numbers that are really settings or that the code does not
  follow: 30 minutes, 90 days, "15 minutes" for every wake failure.
- **Wrong claims about the daily check.** Two sentences about the daily check do not match what the code does.
- **Buttons that do not exist.** Some texts name buttons that are not there: "Approve", "Restore from cloud", and
  "Stop Backing Up This Folder" for a current-year folder.
- **Machine formats.** Dates and periods show in a machine format in email and report text ("2026-12-07..2026-12-13",
  "2026-12-07T23:15:00+05:30", "2027-06-30").
- **Too many words for one thing.** The same state has 3 to 6 different words across the dashboard, Backup History,
  email and the PDF report ("Safe / Protected / PROTECTED / Completed / Verified"; "call support / tell support /
  Contact Support / call us").
- **Gmail only in text, any server in Settings.** The email-login fault, its banner and the Settings section
  name Gmail, but Settings accepts any email server.
- **Raw validation text.** The Admin still sees programmer validation text in Settings.

Counts: **Must 26, Should 47, Nit 18** (91 findings).

## 2. Consistency table: one concept, one word

| Concept | Words used now (where) | Use this |
|---|---|---|
| Good backup | "Safe" (week chip, Backup History chip), "Protected" (dashboard row, view.go), "PROTECTED" (report badge), "Completed"/"Verified" (status labels), "Your files are safe" (headline) | **Safe** for a backup. **Passed** for a check. Report badge "Safe". |
| Problem, no data loss | "Needs Attention" (dashboard chip), "Attention" (week chip), "ATTENTION NEEDED" (report badge), "ATTENTION:" (report subject) | **Needs Attention** everywhere. The subject keeps the P277 tag. |
| Red, user must act | "Needs Action" (D2), "Failed", "AT RISK" (report), "Your files are not safe" | **Needs Action** for an open problem, **Failed** for a run. Report badge "At Risk" (Title Case). |
| Some files skipped | "Safe, Some Files Skipped" (Backup History), "Attention" (week), "Partly done"/"Skipped files" (labels) | **Some Files Skipped** |
| Partial | "Not Complete" (chip), "Partly done" (status.Label), "Stopped Before The End" | **Not Complete** |
| Blocked | "Stopped To Protect Your Files" (chip), "Stopped for safety: you must decide" (label) | **Stopped To Protect Your Files** |
| Retired FY | "Closed, Kept Safe" (chip), "FY retired, backup kept" (label), "retire" (code) | **Closed, Backup Kept** |
| Waiting in queue | "Waits" (week chip, Backup History), "Next" | **Waiting** |
| Running | "Runs Now", "Running", "Running Now", "Backup runs now", "Check Runs Now" | **Running Now** (chip), "is running now" (sentence) |
| First backup | "first copy" (view.go), "first upload" (report, status), "first full backup" (RUN-07) | **first backup** |
| Check after the copy | "daily check", "check of the copy", "quick check" | **daily check** |
| Full check | "weekly check", "full check" (report), "Verify Now" (button) | **weekly check**. The button stays "Verify Now". |
| Getting help | "call support", "tell support", "send this email to support", "Contact Support", "call us", "Call support now" | **Contact Support** in steps. In email, also "Send this email to support." Never "us". |
| Close (hide) | "Close" (P285 hide), "Closed items", "Closed the notice" (audit) | **Hide** for the button that hides an item (owner to decide, see W-08) |
| Close (real) | "Close These Problems", "Close The Problems", "Close The Open Problems Of The NAS?" | **Close These Problems** (one form) |
| Extend final | "Try For 7 More Days" (P5, FY-01, FY-04), "Back Up This FY Folder For 7 More Days" (P6) | **Try For 7 More Days** |
| Run records | "Backup History", "Runs page" (view.go:204), "See All Backups", "Run 123" (email RunRef), "run" (h_trigger) | **Backup History**, and "backup" for one row |
| Fault labels | "What Happened:" / "What happened:" / "What happened"; "Is Data At Risk?" / "Is your data at risk?" / "Is data at risk?"; "What To Do" / "Steps:" / "Step 1" | **What Happened**, **Is Your Data At Risk?**, **What To Do** (Title Case as labels, the same on every surface) |
| Fault code label | "Fault Code", "Fault code" | **Fault Code** |
| Copy program | "copy tool (rclone)" (catalog), "copy program (rclone)" (restore.go) | **copy tool (rclone)** |
| Destination name | "nas"/"cloud" (email RunRef, CLI), "NAS backup"/"cloud backup" (TargetPhrase), "The cloud backup" (report heading), "NAS"/"Cloud" (web) | Sentence: "the NAS", "the cloud". Heading: "NAS", "Cloud". Never the raw key. |
| Sizes | KiB/MiB/GiB (faults.FormatBytes: email, dashboard), KB/MB/GB (report sizeText) | **KB/MB/GB** in user text (decide which base, then use one function) |
| Dates | "2 Jan 2006" (FormatDate), RFC 3339 (buildinfo.TS in email), ISO (report "last on", period label, FY-01 on the web, CLI) | **"7 Dec 2026"**, and **"7 Dec 2026 23:15"** with a time. ISO only in CLI and log text for support. |
| Problem | "problem", "incident" (CLI status), "notice" (audit trail) | **problem** |
| The program | "AAM Backup", "the program", "us" | **AAM Backup** |
| Sign-in | "log in" | **log in** (already consistent) |

## 3. Findings

Severity: **Must** = untrue, misleading or confusing. **Should** = breaks a glossary rule or is hard to read.
**Nit** = small. **[T]** = a test or golden quotes the current text, so update it in the same change.
**[L]** = the text is untrue because the logic differs, and the logic gap is listed in section 5.

### A. Fault catalog (`v2/internal/core/faults/catalog.go`)

The catalog text shows in three places: email, the dashboard card (`problemOf` → `faults.Render`) and the report.
So a sentence about "this email" also shows on the dashboard.

**A-01 Must [T][L]: AAM-DEL-01 Risk and Step 2, lines 251–252.**
Current: "No, not yet. AAM Backup keeps the removed files for 90 days in the old versions of the backup. You can
restore them." / "...Support can restore the files in the next 90 days."
Truth:
- On the NAS the number of days is `nas.versions_retention_days`. The default is 90 and the range is 7–3650
  (config/defaults.go:60, validate.go:111).
- On the cloud AAM Backup keeps no old versions. The cloud target is not `Versioned`, so it gets no backup-dir
  (core/target/target.go:101–104). Deleted files stay only if the bucket keeps them (soft delete or object
  versioning). The doctor only warns about this (doctor/checks_cloud.go:257).
Proposed:
- NAS. Risk: "No, not yet. The NAS keeps the removed files for {days} days in the old versions (_versions). Support
  can get them back." Step 2: "If they did not, contact support now. Support can get the files back in the next
  {days} days."
- Cloud. Risk: "Maybe. The cloud keeps removed files only if the cloud storage keeps old versions. Contact support
  now." Step 2: "If they did not, contact support now."
Reason: a fixed 90 is untrue when the setting is changed, and on the cloud nothing is promised at all.
Logic gap: the catalog needs a `{days}` variable and separate NAS and cloud text (L-1).

**Owner correction (14 Dec 2026): the cloud does keep old versions.** Bucket versioning is on, set up at
installation (P205, P206, `docs/gcs_lifecycle.json`). Google keeps the current file and up to 2 older versions; an
older version is deleted 92 days after it stopped being current (also for a file deleted on the server). The
"cloud keeps no old versions" claim above is wrong. The cloud text now says: "In the cloud, Google keeps up to 2
older versions of each file for 92 days." The NAS text uses `nas.versions_retention_days`.

**A-02 Must [T][L]: AAM-TOOL-02 What, line 576.**
Current: "The {target} of {fy} made no progress for 30 minutes (or used more than its time) and AAM Backup stopped it."
Truth: the stall limit is `rclone.no_output_minutes`. The default is 45 and the range is 10–240
(config/defaults.go:24, used at core/runner/pipeline_pass.go:69).
Proposed: "The {target} of {fy} made no progress for {minutes} minutes, or used all of its time. AAM Backup
stopped it."
Before a variable exists, use: "The {target} of {fy} made no progress for a long time, or used all of its time.
AAM Backup stopped it."
Reason: the number is wrong at the default setting (L-2).

**A-03 Must [T]: AAM-NAS-02 What, line 142.**
Current: "AAM Backup sent the wake-up signal (Wake-on-LAN) to the NAS ({nas_host}). The NAS did not start in 15 minutes."
Truth: the 15 minutes is right (nas/wake.go:24). But the same code is also raised when the MAC address is not valid
(wake.go:142) and when the signal could not be sent (wake.go:160). In those cases AAM Backup sent nothing and did
not wait.
Proposed: "AAM Backup tried to turn on the NAS ({nas_host}) with Wake-on-LAN. The NAS did not start."
Reason: the sentence is untrue for two of the three causes.

**A-04 Must [T][L]: AAM-CHK-01 Risk and Step 1, lines 271–272.**
Current: "These files can be wrong in the backup. AAM Backup checked all other files and they are correct." /
"...The next backup copies and checks the files again."
Truth:
- The daily check compares only the files that this backup copied (core/runner/pipeline_check.go:69–72), not all files.
- A night backup is a normal sync. It copies a file again only if its size or time changed. Only the weekly check
  repairs a file whose content differs, with `--ignore-times` (rclone/checkrepair.go:70, pipeline_check.go:198–262).
- The problem closes only after a clean weekly check (core/status/closes.go, FullCheckClean).
Proposed:
- Risk: "These files can be wrong in the backup. The other files that this backup copied are correct."
- Step 1: "Do nothing. The next weekly check compares every file and copies the different files again. You get an
  email only if it fails again."
Reason: two sentences promise more than the code does.
Logic gap L-3: if the owner wants "the next backup copies them again", the night backup must re-copy the listed
files.

**A-05 Must [T]: AAM-FY-01 What, line 312 (with web/prompts.go:312–313).**
Current: "...The deadline {deadline} is past."
Problems:
- On the web, prompts.go passes the stored ISO date, so the dashboard shows "The deadline 2027-06-30 is past". In
  email it is formatted (notify/failvars.go:48).
- When the date is missing, the fallback text gives "The deadline the deadline is past."
Proposed: "The deadline ({deadline}) is past." Also format the date on the web with `faults.FormatDate`, as
failvars does. Change the fallback for `deadline` to "for the final backup".
Reason: an ISO date on a User card, and a doubled word.

**A-06 Must [T]: AAM-SRC-03 Step 2, line 32 (email).**
Current: `Press "Stop Backing Up This Folder (Keep The Backup)" on the dashboard only if someone emptied or moved this folder on purpose.`
Truth: that button exists only for the previous FY (P4, prompts.go:233). For a current-year folder the dashboard
replaces the step (P4b and stepsForCard), but the email still names the button, and the User cannot find it.
Proposed for the current FY: "If someone emptied or moved this folder on purpose, contact support. Do not move the
files back."
Keep the current text for the previous FY.
Reason: the email names a button that is not there.

**A-07 Must [T]: AAM-RUN-07 Step, line 450. The same sentence is in the email and report footer.**
Current: "Do nothing. If you do not get the weekly report on Monday, call us."
Truth:
- "us" is not a name the reader knows.
- The weekly report can be turned off (`jobs.weekly_report`, core/sched/jobs.go:10). Then the sentence is untrue.
Proposed: "Do nothing. You get the weekly report each Monday morning. If it does not come, contact support."
Show the last sentence only when the weekly report is on.
Reason: "us" is unclear, and the promise is untrue when the report is off.

**A-08 Must [T]: AAM-DST-07 (line 59) and every step that says "this email".**
Current: "Do not press any button on the dashboard for this email." Also `phraseFwd` "Send this email to support."
and `phraseAgain` "If you get this email again, send it to support."
Truth: the same text shows on the dashboard card (`problemOf` → `faults.Render`), where "this email" makes no sense.
Proposed: render a surface-free form on the dashboard:
- DST-07: "Do not press any button for this problem."
- phraseFwd: "Contact support."
- phraseAgain: "If this problem comes back, contact support."
Keep the email form in email.
Reason: on the dashboard the reader is not reading an email (L-4: Render needs a surface flag, or two phrase sets).

**A-09 Should [T]: phraseNext, line 5.**
Current: "If the next backup works, do nothing. You get an email only if it fails again."
Proposed: "Do nothing if the next backup works. AAM Backup sends an email only if it fails again."
Reason: on the dashboard "You get an email" reads oddly. The new form reads well on both surfaces.

**A-10 Should [T]: AAM-LCK-01 Steps, line 381.**
Current: "...Or make sure that AAM Backup can read the files." / "If the programs must stay open, tell support."
Proposed: "Close the programs that keep these files open (for example Tally or Excel) before the backup time." /
"If a program must stay open, or no program has the files open, contact support."
Reason: "make sure AAM Backup can read" gives a User no action. The step should also say "contact support" (see A-30).

**A-11 Should [T]: AAM-RPT-01 Step, line 620.**
Current: "Call support now." Proposed: "Contact support now." Reason: one word for help.

**A-12 Should [T]: Mixed help phrases across the catalog.**
Current: "call support" (SRC-03, FY-04 and others), "tell support" (NAS-02, LCK-01), "call support immediately"
(DEL-01), "Call support now", "call us".
Proposed: "contact support" in every step. Keep "Send this email to support." only in email-only text.
Reason: the glossary asks for one word for each concept.

**A-13 Should [T]: AAM-WEB-01 Step, line 526.**
Current: "Stop the other program, or change the dashboard port with an answers file. Then restart the Windows service
of AAM Backup."
Proposed: "Ask your IT person to stop the other program that uses port {port}, or to change the dashboard port.
Then restart the AAM Backup service."
Reason: "answers file" is installer jargon. The step is for IT, so the port can stay, with a plain reason.

**A-14 Should [T]: AAM-SRC-05 What, line 47.**
Current: "...Its volume serial number is different..."
Proposed: "...Windows shows it as a different disk..."
Reason: jargon for a User. The serial number can go in the For Support block.

**A-15 Should: fallback values (faults.go:70–97).**
- `dest` → "the destination". Gives "The destination the destination is the main server" in DST-07 when it is
  empty. Use "the backup destination" and change DST-07 to "The backup destination ({dest}) is the main server."
- `count` → "an unknown number of" gives "has an unknown number of files". This is acceptable.
- `free` → "an unknown amount" is OK.
- `needed` → "more space" gives "needs at least more space free" (DST-11). Use "enough space" and change the
  sentence to "needs {needed} free".
- `folder` → "as it was" gives "with the name as it was" (FY-05). Use "with its old name".
- `faults`/`folders`/`paths` → "(the list is in Backup History)". This is untrue for DST-14 (switch-off), where
  the list is the open problems on the dashboard. Use "(see the dashboard)" for DST-14.
Reason: a fallback must read as a correct sentence.

**A-16 Should: AAM-NAM-01.**
Current: "on the NAS, in the cloud, or both". Proposed: name the one destination with {target}. Reason: vague.

**A-17 Should [T]: AAM-CLK-03 Step 1, line 304.**
Current: "...in Windows Settings choose Time and language, then press Sync now..."
This step was not verified on Windows Server 2016. Check it on the trial box.
Proposed: keep the text if the button is there. If the button is missing, use "Ask your IT person to
sync the clock with the internet time." Reason: the step must work on the target OS.

**A-18 Nit: AAM-DST-11.** "_versions" is needed for the IT person. Add "(the folder of old versions)" once.

**A-19 Must [T]: AAM-MAIL-01 title, What and Steps (lines 600–604), the MAIL-01 banner (web/banners.go) and the
Settings heading "Gmail App Password" (templates/settings.html:36).**
Current: "Gmail did not accept the app password." / "Make a new app password in the Google account of the sender
address..."
Truth: Settings accepts any email server (`notifications.smtp_host`, config/validate.go:152). The Gmail rules apply
only when the host is Gmail (`isGmailHost`, validate.go:159, 217, 430). MAIL-01 is raised for any login refusal
(SMTP 534 or 535, notify/banner.go:33).
Proposed:
- Title: "The email server did not accept the user name or password".
- What: "The email server ({smtp_host}) did not accept the user name or password. AAM Backup cannot send emails."
- Steps: "Ask your IT person for the correct password. For Gmail, make a new app password. Open Settings. In the
  section "Email Password", type it and press "Save Password"."
- The Settings heading becomes "Email Password (For Gmail: App Password)".
Keep the Gmail text if the owner decides that Gmail is the only supported server. In that case Settings must refuse
other hosts (logic gap L-9).
Reason: the text is untrue for any server that is not Gmail.

**A-20 Nit: AAM-SNP-01** uses "snapshot". This is support-only text, so it is OK.

**A-21 Nit: TOOL-02 "(or used more than its time)".** Use "or used all of its time" (in the A-02 text).

### B. Dashboard and status page (`web/dashboard.go`, `view.go`, `templates/status.html`, `banners.go`)

**B-01 Must [T]: view.go:204.** Current fallback: "see the Runs page". There is no Runs page now. Proposed:
"see Backup History". Reason: the page name is wrong.

**B-02 Must [T]: Headline, dashboard.go:144–160.**
Current: "Your files are safe, but something needs your attention".
Truth: this headline also shows when files were skipped for many nights or a destination has an open red problem.
In those cases some files are not in the backup.
Proposed:
- Amber: "Your backups work, but something needs your attention."
- Red: "Some files are not backed up. Read the steps below."
Reason: "safe" is a promise the dashboard cannot give in those states.

**B-03 Must [T]: Closed-items line in status.html, and subStepsClosed.**
Current: "Closed items: N. Each one comes back if the problem is still there after the next backup."
Truth: a hidden item also comes back after 24 hours (closeHides, h_close.go; P285).
Proposed: "Hidden items: N. Each one comes back after the next backup or after 24 hours if the problem is still
there."
Reason: half of the rule is missing.

**B-04 Should [T]: Week chip "Waits" (dashboard.go:763) and "Attention" (dashboard.go:700).**
Proposed: "Waiting" and "Needs Attention". Reason: "Waits" is not a state word, and see the consistency table.

**B-05 Should: Row text "Protected" (view.go).** Proposed: "Safe". Reason: one word with the chip.

**B-06 Should: "Not Backed Up Yet" used inside a sentence.** Title Case is only for the chip. In a sentence use
"not backed up yet".

**B-07 Should [T]: First-backup row texts (view.go).**
Current: "AAM Backup is making the first copy. X is left."
Proposed: "AAM Backup is making the first backup. X is left to copy."
Reason: one word (first backup).

**B-08 Should: Status labels.**
- "Running Now" / "Runs Now" / "Running" / "Backup runs now". Use "Running Now".
- "See All Backups" link: use "Backup History".
- "Last Weekly Check:" and "Last Weekly Check ·": use one form.

**B-09 Should [T]: Fault labels in status.html.** "What Happened:", "Is Data At Risk?", "Fault Code". The email uses
"Is your data at risk?". Proposed: "Is Your Data At Risk?" on every surface, with "What To Do" for the steps.

**B-10 Should [T]: Clock banner (banners.go), "by about %d s".**
Raw seconds are hard to read for a large error ("about 54000 s"). Proposed: use the `{skew}` text of CLK-03, for
example "15 hours fast".

**B-11 Should: Mail banner MAIL-02 (banners.go:76).** "Check the internet connection." uses the reserved word
"check". Proposed: "Make sure that the main server has internet."

**B-12 Should [T]: Restored-database banner (banners.go:41).**
Current: "...Save the settings once to hide this message."
Truth: only a save that really changes something clears it. A save with no change stops at "There is no change to
save." (h_settings.go:1047), and the banner stays.
Proposed: "...Open Settings, change a setting and save it to hide this message. Or ask support."
Better (logic gap L-5): let a save with no change also clear the flag, and keep the text.

**B-13 Should: decision.go:74 "(Backup marker %s)" shown to Users.** Jargon. Show it only in the For Support block.
decision.go:133 "gs://bucket/prefix": the same.

**B-14 Nit: ageText "min" / "h".** Use "minutes" and "hours" in sentences. Short forms are fine in chips.

**B-15 Nit: "Last backup %s ago (a backup runs every %s)".** Use "(AAM Backup backs up every %s)".

**B-16 Nit: Place texts "In the office" / "Away from the office".** These are good. No change.

### C. Decisions and confirm pages (`web/prompts.go`, `h_confirm.go`, `h_decisions.go`, `failtext.go`)

**C-01 Must [T]: h_decisions.go:309.**
Current: "Open the dashboard. Press the button of the decision. Then press Approve."
Truth: no button is called "Approve". The confirm button repeats the decision name ("Try For 7 More Days",
"Use This Destination", ...).
Proposed: "Open the dashboard. Press the button of the decision again. Then press the button on the Confirm page."
Reason: it names a button that does not exist.

**C-02 Must [T]: Two names for one decision (extend_final).**
"Try For 7 More Days" (P5, prompts.go:309; FY-01 and FY-04 steps) and "Back Up This FY Folder For 7 More Days"
(P6, prompts.go:249).
- P6's text is not in `decisionButtonTexts` (failtext.go:50).
- If the P6 fault's steps name "Try For 7 More Days", stepsForCard can print "The button for this step is not
  available now" next to a real button. The fault code that P6 shows was not traced, so check this.
Proposed: "Try For 7 More Days" in both places.
Reason: one action, one name, and the help text must not deny a visible button.

**C-03 Must [T]: P5 heading, prompts.go:298, and view.go:313.**
Current: "The final backup of FYxx never worked".
Truth: some passes may have worked, and FY-01 says "did not succeed".
Proposed: "The final backup of {fy} did not succeed. You must decide what to do."
Reason: informal and not exact.

**C-04 Must [T]: DoneMessage, prompts.go:329–383.**
Current: "AAM Backup started the backup to the NAS." / "...started the weekly check of the NAS."
Truth: the press only puts the job in the queue (Enqueue). It can wait for another backup to finish. The CLI says
this honestly (cmd_run.go:145).
Proposed: "AAM Backup put the backup to the NAS in the queue. It starts in about 1 minute, or after the backup that
runs now ends. Backup History shows the result." For Verify Now: "AAM Backup put the weekly check of the NAS in the
queue. It starts in about 1 minute, or after the backup that runs now ends."
Reason: "started" is untrue while it waits.

**C-05 Should (owner decides): "Close" has two meanings.**
"Close" on an item hides it (P285). "Close These Problems" / "Close The Problems" (h_confirm.go:64) really closes
problems. The audit text says "Closed the notice".
Proposed: the hide button becomes "Hide" ("Hidden items: N"), "Close These Problems" stays for the real action, and
the audit trail says "Hid the item".
Reason: two different actions with one word.

**C-06 Should [T]: Confirm headings (h_confirm.go).**
"Close The Open Problems Of The NAS?" and the button "Close The Problems". Use "Close These Problems" for both
(see C-02, one name).

**C-07 Should [T]: P8 step "approve the closing of these problems".** Proposed: "press Close These Problems".

**C-08 Should [T]: failtext.go "Call support. The button for this step is not available now."**
Proposed: "Contact support. This button is not on the dashboard now." Reason: one help word.

**C-09 Nit: P2b "AAM Backup uses this destination in the next backup."** Correct. No change.

### D. Backup History and run details (`web/h_runs.go`, `core/status`)

**D-01 Must [T]: CHECK_FAILED chip, h_runs.go:100–101.**
Current: "Check Found Differences".
Truth: AAM-CHK-02 ("the daily check did not run") has the same status, CHECK_FAILED. The chip then says the check
found differences when it did not run.
Proposed: choose the chip from the fault code. CHK-01: "Check Found Differences". CHK-02: "Check Did Not Run".
Until then use "Check Failed".
Reason: untrue for CHK-02.

**D-02 Must [T]: "Waits" for PENDING_BACKUP, h_runs.go.**
PENDING_BACKUP is a finished, verified check that waits for the next backup to copy changes. "Waits" reads as
"in the queue".
Proposed: "Passed, Waits For Backup" or "Passed". Reason: misleading.

**D-03 Must [T]: Chip "Safe, Some Files Skipped".**
Safe and skipped files contradict each other, and LCK-01 calls it a problem. Proposed: "Some Files Skipped".

**D-04 Must [T]: Run-details help for CHK-01, h_runs.go:557–570.** It has the same two untrue claims as A-04.
Use the A-04 text.

**D-05 Should [T]: status.Label strings that differ from the chips.**
- "Partly done" → "Not complete".
- "Stopped for safety: you must decide" → "Stopped to protect your files". It is also untrue for DST-10, which
  needs support, not a decision.
- "Copied. The daily check failed" → "Copied. The daily check found a problem".
- "FY retired, backup kept" → "FY folder closed, backup kept".
- "Checked, nothing to compare" (the report says "Correct, nothing to compare") → "Passed, nothing to compare".

**D-06 Should [T]: Skipped-files help, h_runs.go:538–544.**
Current: "These files were open in a program..." / "If the same files are skipped for 3 nights, Contact Support."
Truth: a skip can also be an unreadable file (LCK-01 What: "could not read"). After 3 nights the LCK-01 email tells
the reader to close the programs first.
Proposed: "AAM Backup could not read these files, often because a program had them open. Close the program before
the backup time. If the same files are skipped for 3 nights, AAM Backup sends an email with the steps."
Reason: two surfaces give two different instructions.

**D-07 Should [T]: Catch-up text "The main server was probably off at the planned time."**
Proposed: "The main server was off or busy at the planned time, so AAM Backup ran this backup later."
Reason: "probably" is a guess. Say what is known.

**D-08 Nit: Result chip "Closed, Kept Safe" (RETIRED).** Proposed: "Closed, Backup Kept".

**D-09 Nit: TriggerLabel "Try again after a network error".** Proposed: "Retry after a network error". It is a
label, not an instruction.

**D-10 Nit: For Support labels ("Exit Code", "Boot ID", "Old Record Of Deleted Files").** These are Admin and
support only. OK.

### E. Settings (`web/h_settings.go`, `config/validate.go` as the Admin sees it)

**E-01 Must [T]: Raw validation text reaches the Admin (h_settings.go:1213–1225, 1280–1350).**
Settings replaces only the config keys with labels. These sentences stay programmer text:

| Current (after key → label) | Proposed |
|---|---|
| "Gmail sends only as the logged-in account: sender must equal smtp_username" | "The Sender Address must be the same as the Email Server User Name. Gmail sends only from the account that logs in." |
| "...Alerts and ...Reports cannot both be empty" | "Type at least one email address in Alerts or Reports." |
| "NAS Folder Path host must not be this machine" | "The NAS Folder Path points to this server. Type the path of a folder on the NAS." |
| "in whole_drive mode nas.path must include at least one folder" | "Add a folder name to the NAS Folder Path, for example \\\\nas\\backup\\aam." |
| dashboard listen "host:port with port 1..65535" | "Type the dashboard address as name:port, for example 0.0.0.0:8443." |
| healthcheck_url "without userinfo or fragment" | "Type the address without a user name, password or # part." |
| bucket "3..63 lowercase GCS bucket characters" | "The bucket name must be 3 to 63 small letters, numbers, dots, dashes or underscores." |
| proxy, mac, broadcast, smtp_host, prefix messages | One plain sentence each: what is wrong, and an example of a correct value. |

Keep validate.go unchanged, because the CLI and tests use it. Do the mapping in the web layer.
Reason: the Admin cannot act on "userinfo", "fragment" or "whole_drive mode".

**E-02 Should [T]: "Restart AAM Backup Now" and "Restart AAM Backup".** Use one name.

**E-03 Nit: Night Window note.** "AAM Backup stops a backup when the window ends" is true. RunDeadline caps the
run at the window stop (core/schedule/window.go:129–135). No change.

### F. Other web pages

**F-01 Must [T]: Restore page, templates/restore.html:31.**
Current: "On the main server, open Start > AAM Backup > Restore from cloud."
Truth: the Start menu item is "Restore AAM Backup" (installer/aam.iss:70). The tool asks for NAS or cloud, then the
FY and the folder, and needs YES (cli/restore.go:361–364).
Proposed:
"On the main server, open Start > AAM Backup > Restore AAM Backup.
Choose the NAS or the cloud, the financial year and the folder for the files.
Type YES to start."
For the NAS, add the line: "Turn on the NAS first."
Reason: it names a menu item that does not exist.

**F-02 Should [T]: Users page.**
Current: "Users can see the Dashboard and Backup History, start backups and make decisions."
Truth (P282): Users can also use Verify Now and Reports.
Proposed: "Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and Verify Now,
and make decisions. Only the Admin can change settings, users and restore files."

**F-03 Should [T]: h_trigger.go "AAM Backup did not start the run".** Proposed: "AAM Backup did not start the backup."
Also "Reload the status page" → "Reload the dashboard".

**F-04 Should [T]: Folder browse error, "That folder cannot be browsed: <err>."** It shows a raw Go error. Proposed:
"AAM Backup cannot open that folder. Choose another folder or ask your IT person." Put the raw error in the log.

**F-05 Nit: "Back To Dashboard" and "Go To Dashboard".** Use "Back To Dashboard".

### G. Email (`notify/compose.go`, `notify.go`, `templates/*.tmpl`)

**G-01 Must [T]: "First reported" and the reminder line, notify/notify.go:1369, compose.go:262.**
Current: "First reported: 2026-12-07T23:15:00+05:30. Reminder number: 2." (buildinfo.TS).
Proposed: "First reported: 7 Dec 2026 23:15. This is reminder 2." Use `faults.FormatDateTime`.
Reason: machine time in a User email.

**G-02 Must [T]: RunRef, compose.go:212.**
Current: "Run 123, nas, FY26-27".
Proposed: "Backup 123, NAS, FY26-27" (or "NAS backup of FY26-27, number 123").
Reason: a raw key and the word "Run".

**G-03 Should [T]: Resolved email.**
The subject reuses the fault title, for example "[AAM Backup RESOLVED] Firm - NAS not reachable". A reader can take
it as a new problem.
Proposed: "[AAM Backup RESOLVED] Firm - Fixed: NAS not reachable". Begin the body with: "This problem is fixed. You
do not need to do anything."

**G-04 Should [T]: Test email, notify.go:1495–1514.**
Current body: "AAM Backup test email."
Proposed: "This is a test email from AAM Backup. Email works. You do not need to do anything."

**G-05 Should: Chip in layout.tmpl shows KindLabel in ALL CAPS.** Use Title Case (P280).

**G-06 Should: Email labels.** "What happened:", "Is your data at risk?", "Steps:". Align with B-09: "What
Happened", "Is Your Data At Risk?", "What To Do".

**G-07 Nit [T]: Button "Open the AAM Backup dashboard".** Use "Open The Dashboard".

### H. Reports (`report/model.go`, `view.go`, `period.go`, `html.go`, `pdf.go`, `people.go`)

**H-01 Must [T]: Report period in subject and title, report/period.go:100–105, html.go:88.**
Current: "[AAM Backup REPORT] Firm - ATTENTION: Weekly backup report 2026-12-07..2026-12-13".
Proposed: "...Weekly backup report, 7 Dec to 13 Dec 2026". The dashboard already writes ranges this way
(dashboard.go:724).
Reason: ".." is a machine range.

**H-02 Must [T]: Email-delivery line, report/model.go:200, 601–602.**
Current: "The alert email works. You are reading this report."
Truth:
- It shows when no email failed, including when no alert email was sent at all.
- It also shows in a downloaded report, which the reader is not reading as an email.
Proposed: "No email failed in this period."
Reason: it claims more than it knows.

**H-03 Should [T]: Badges in ALL CAPS, model.go:22–27.**
Current: "PROTECTED", "ATTENTION NEEDED", "AT RISK", "NOT INSTALLED YET".
Proposed: "Safe", "Needs Attention", "At Risk", "Not Set Up Yet".
Reason: P280 Title Case, and one word with the dashboard. The subject keeps the P277 tag.

**H-04 Should: Report title has three forms.**
"Weekly report, 7 Dec to 13 Dec", "AAM Backup Weekly Backup Report" (pdf.go:218), "Weekly backup report".
Use "AAM Backup Weekly Report, 7 Dec to 13 Dec 2026" everywhere.

**H-05 Should: Headings use mixed case.** "Backup summary", "Open problems", "Turned off", "Timeline", "Email
delivery" next to "Who Did What". Use Title Case for all headings.

**H-06 Should: "Runs and weekly checks that need attention".** Proposed: "Backups And Weekly Checks That Need
Attention".

**H-07 Should [T]: "last on 2006-01-02", model.go:461.** Use FormatDate.

**H-08 Should [T]: "did not make a full check for 14 days".** Proposed: "had no weekly check for 14 days".

**H-09 Should [T]: "(first upload not finished)".** Proposed: "(first backup not finished)".

**H-10 Should: Target heading "The cloud backup".** Use "Cloud" and "NAS" as headings.

**H-11 Should: Sizes.** sizeText prints KB/GB, while email and dashboard print KiB/GiB. Use one function.

**H-12 Should [T]: people.go (Who Did What).**
- "Changed the settings: <keys>" (people.go:110) uses raw keys. The web audit view already maps keys to names
  (h_audit.go). Use the same mapping.
- "Closed the notice:" → "Hid the item:" (see C-05).
- "Approved: Use the new destination" → "Chose: Use This Destination".
- "Saved a new secret" → "Saved a new password or key".
- "Command Line" → "Command line (support)".

### I. CLI, restore, setup, watchdog, installer (support and IT)

These texts are for support and the IT person, so technical words are allowed. Only untrue or clashing text is
listed.

**I-01 Should [T]: cmd_status.go:100.** "open incidents:" → "open problems:". Also "next due:" is misleading during the
startup grace (PROGRESS item 11). Use "next backup:".

**I-02 Should [T]: restore.go:56–70.** "The copy program (rclone)" → "The copy tool (rclone)". "call support" →
"contact support".

**I-03 Should: cmd_set_password.go:181 mentions a "User password".** This may be obsolete after P281 (per-person
accounts). Check it and remove it if the shared User password is gone.

**I-04 Nit: cmd_install "Done, WITH WARNINGS." and "WARN:".** Use "Done, with warnings." Keep "WARN:" if scripts
parse it (check before you change).

**I-05 Nit: set-secret "Enter secret value:" / "Secret %s updated."** This is IT text. "Type the value:" is
closer to the glossary.

**I-06 Nit: Installer (aam.iss) uses "Write".** The glossary says "Type". The iss upgrade strings are locked, so
change only the others.

**I-07 Nit: aam run output "passes", "rows".** This is support text. OK.

**I-08 Nit: Watchdog notes use ISO times.** They are log text for support. OK.

**Not reviewed in detail:** doctor check texts and setup step texts (support and IT only). Event Log strings were
read only through the catalog Status column ("Event Log 2100" and similar).

## 4. Fault truth table (catalog vs the code that raises it)

"Traced" means the raising code was read in this audit. "Not verified" means the text was only read, not traced.

| Code | Raised at | Verdict |
|---|---|---|
| SRC-03 | runner guard (g1) | True. Step 2 is wrong for the current FY (A-06). |
| SRC-05 | source volume check | True. Jargon (A-14). |
| DST-07 | target check | True. "this email" on dashboard (A-08). |
| DST-11 | guard.MinFreeNASBytes 5 GiB | True. Fallback wording (A-15). |
| DST-14 | switch-off | True. Fallback list text untrue (A-15). |
| NAS-02 | nas/wake.go:142, 160, timeout 900 s | **Untrue for 2 of 3 causes** (A-03). |
| DEL-01 | guard deletion | **Untrue (90 days; cloud)** (A-01). |
| CHK-01 | pipeline_check.go | **Two untrue claims** (A-04). |
| CHK-02 | pipeline_check.go | Text true. Chip untrue (D-01). |
| CLK-03 | clockcheck (storage.googleapis.com) | True. Server 2016 step not verified (A-17). |
| FY-01 | fy.OnDeadline | True. Date format and fallback (A-05). |
| FY-04 | final pass | True. Button names exist (P5). |
| LCK-01 | locked class | True. Steps vague (A-10). |
| RUN-07 | first good backup | Footer promise conditional (A-07). |
| SYS-05 | runner.go:160, housekeeping.go:43 | Traced. Text not checked word by word. |
| TOOL-02 | pipeline_pass.go:69 | **Untrue number** (A-02). |
| TOOL-04 | rclone/classify.go, pass.go | Traced. True ("unclear result"). |
| WEB-01 | app/web_wiring.go:203 | True. Jargon (A-13). |
| MAIL-01 | notify/banner.go:33 (SMTP 534/535) | **Untrue for a server that is not Gmail** (A-19). |
| MAIL-02 | notify/banner.go | True. |
| RPT-01 | no raising code found outside the catalog | Not verified. The code may be unused. |
| All others (SRC-01/02/04, DST-08..10/12/13/15, NAS-01/03..07, CLD-01..07, SNP-01, CLK-02, FY-03/05/06, AUD-01/02, NAM-01, RUN-01..06, SYS-03/10..15, SVC-01..04, TOOL-01/03) | — | Not verified. The text reads correctly, but the raising code was not traced. |

## 5. Logic gaps (the text can be made true only by a code change, or by the shorter text proposed)

- **L-1** DEL-01: no `{days}` variable, and no NAS/cloud split.
- **L-2** TOOL-02: no `{minutes}` variable for `rclone.no_output_minutes`.
- **L-3** CHK-01: the night backup does not re-copy the files that the daily check found different. Only the weekly
  check repairs them.
- **L-4** faults.Render has no surface (email or dashboard), so "this email" reaches the dashboard.
- **L-5** The restored-database banner clears only on a save that changes something.
- **L-6** FY-01 on the web: prompts.go passes the raw ISO deadline. failvars formats it only for email.
- **L-7** The CHECK_FAILED chip ignores the fault code (CHK-01 vs CHK-02).
- **L-8** The report footer and RUN-07 do not know whether the weekly report is on.
- **L-9** MAIL-01, the banner and the Settings section are written for Gmail, but Settings accepts any server.

## 6. Scenario walk

Each scenario lists the surfaces and the findings that touch them. Texts not listed read correctly.

1. **All good.**
   - Dashboard: "Safe" chips, row "Protected" (B-05).
   - Email: none.
   - Weekly report: badge "PROTECTED" (H-03), mail line (H-02), subject period (H-01).
2. **NAS off.**
   - Wake fails: NAS-02 (A-03).
   - Card steps say "this email" (A-08).
   - Run chip "Failed".
   - Email "First reported" ISO (G-01), RunRef "nas" (G-02).
   - Resolved email subject (G-03).
3. **Cloud login fails.**
   - CLD codes (not verified), phraseFwd on the dashboard (A-08).
   - Email G-01 and G-02.
4. **Files skipped, 1 night.**
   - Chip "Safe, Some Files Skipped" (D-03).
   - Week chip "Attention" (B-04).
   - Help text (D-06).
   - Headline "Your files are safe" (B-02).
5. **Files skipped, 3 nights.**
   - LCK-01 email: steps (A-10), "tell support" (A-12).
   - This contradicts the 1-night help (D-06).
6. **Check differences.**
   - CHK-01: untrue claims in email, card and run help (A-04, D-04).
   - Chip (D-01 when CHK-02).
7. **Large deletion.**
   - DEL-01 promises 90 days and a restore on the cloud (A-01).
8. **FY rollover.**
   - Final backup fails: P5 heading "never worked" (C-03).
   - FY-01 ISO deadline (A-05).
   - Extend has two names (C-02).
   - Confirm page "Approve" error (C-01).
   - Retire: chip "Closed, Kept Safe" (D-08), label "FY retired" (D-05).
   - Empty old year: FY-04 is true.
9. **Missed backup, server off.**
   - Catch-up text "probably" (D-07).
   - SYS-03 email (not verified).
   - `aam status` "next due" (I-01).
10. **Time limit.**
    - TOOL-02 "30 minutes" (A-02).
    - The Night Window note is true (E-03).
11. **Stalled copy.**
    - TOOL-02 (A-02).
12. **Email broken.**
    - Banner and fault MAIL-01 name Gmail for every server (A-19).
    - MAIL-02 "Check the internet connection" (B-11).
    - Report mail line (H-02).
    - Test email (G-04).
13. **NAS disk full.**
    - DST-11 fallback "at least more space free" (A-15).
    - "_versions" (A-18).
14. **Wrong settings.**
    - Raw validation text (E-01).
    - DST-07 "the destination the destination" fallback (A-15).
    - Folder browse raw error (F-04).
15. **Restore.**
    - The page names a missing menu item and omits the NAS (F-01).
    - CLI "copy program" (I-02).
    - Delete promise (A-01).
16. **User locked out.**
    - Login and account texts read correctly.
    - Decision confirm with an expired session goes back to the confirm page.
    - No finding.

## 7. Tests and goldens to update with the text

Grep of `*_test.go` and `testdata/` for the current text. Each count is files with a hit.

| Text | Tests | Goldens |
|---|---|---|
| "for 30 minutes" (A-02) | 1 | 0 |
| "for 90 days in the old versions" (A-01) | 2 | 1 |
| "did not start in 15 minutes" (A-03) | 3 | 2 |
| "AAM Backup checked all other files" (A-04) | 2 | 0 |
| "Restore from cloud" (F-01) | 2 | 0 |
| "Then press Approve" (C-01) | 1 | 0 |
| "call us" (A-07) | 8 | 3 |
| "never worked" (C-03) | 5 | 2 |
| "Back Up This FY Folder For 7 More Days" (C-02) | 3 | 0 |
| "Check Found Differences" (D-01) | 3 | 0 |
| "Safe, Some Files Skipped" (D-03) | 2 | 0 |
| "Closed, Kept Safe" (D-08) | 2 | 0 |
| "Waits" (B-04, D-02) | 8 | 1 |
| "First reported:" (G-01) | 3 | 0 |
| "AAM Backup test email" (G-04) | 2 | 0 |
| "The alert email works" (H-02) | 3 | 1 |
| "ATTENTION NEEDED" / "AT RISK" / "PROTECTED" (H-03) | 9 / 11 / 8 | 2 / 1 / 0 |
| "AAM Backup started the backup", "started the weekly check" (C-04) | 4 / 4 | 0 |
| "Closed items:" (B-03) | 2 | 0 |
| "see the Runs page" (B-01) | 1 | 0 |
| "Save the settings once" (B-12) | 2 | 0 |
| "Copied. The daily check failed" (D-05) | 3 | 1 |
| "FY retired, backup kept" (D-05) | 2 | 0 |
| "Gmail did not accept" (A-19) | 4 | 0 |
| SRC-03 button sentence (A-06) | 1 | 0 |
| "Your files are safe, but something needs your attention" (B-02) | 11 | 10 |
| "If you get this email again" / DST-07 "for this email" (A-08) | 1 / 1 | 0 |
| "make sure that AAM Backup can read" (A-10) | 1 | 0 |
| "Call support now" (A-11) | 5 | 1 |
| "answers file" (A-13) | 18 | 0 |
| "volume serial number" (A-14) | 2 | 0 |
| "first copy" / "first upload" (B-07, H-09) | 10 / 30 | 2 / 0 |
| "Is Data At Risk?" (B-09) | 13 | 10 |
| "by about %d s" (B-10) | 1 | 0 |
| "Close The Open Problems Of The NAS" / "approve the closing" (C-06, C-07) | 1 / 1 | 0 |
| "The button for this step is not available now" (C-08) | 1 | 0 |
| "Stopped for safety" / "Partly done" (D-05) | 4 / 3 | 2 / 1 |
| "These files were open in a program" (D-06) | 1 | 0 |
| "probably off" (D-07) | 1 | 0 |
| "userinfo or fragment" / "lowercase GCS bucket" (E-01) | 1 / 1 | 0 |
| "Restart AAM Backup Now" (E-02) | 1 | 0 |
| "Users can see the Dashboard" (F-02) | 1 | 0 |
| "did not start the run" (F-03) | 1 | 0 |
| "cannot be browsed" (F-04) | 1 | 0 |
| "Open the AAM Backup dashboard" (G-07) | 1 | 0 |
| "last on " (H-07) / "full check for" (H-08) | 3 / 5 | 0 |
| "Changed the settings" (H-12) | 2 | 0 |
| "open incidents" (I-01) / "The copy program" (I-02) | 22 / 2 | 0 |

Known test files: `web/prompt_wording_test.go`, `web/fault_quotes_test.go`, `web/clk03_wording_test.go`,
`web/review_20261214_test.go`, `notify/email_samples_test.go`, `report/email_samples_test.go`, and the goldens in
`web/testdata/dashboard/*.html` and `report/testdata/`.
