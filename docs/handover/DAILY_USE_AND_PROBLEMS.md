# Daily Use And Problems

This page is for the person who looks after AAM Backup every day.

## 1. What to look at each day

Open the dashboard (`https://<server name>:8443/`) and read the **headline** at the top. It answers one question: "Am I protected?" (The command `aam status` prints this question in words, with the answer.)

| Headline | Meaning |
|---|---|
| Your files are safe in 2 places | The NAS and the cloud both have a good backup. Do nothing. |
| Your files are safe in 1 place | One destination is on and good. (Or only one is set up.) Do nothing. |
| Backup is running now / Weekly check is running now | Wait. Do not turn off the main server. |
| The first backup runs now / is not complete yet | The first backup is still going. It can take several nights. |
| Your backups work, but something needs your attention | Read the cards below. |
| A backup has a problem | One destination has a problem. Read the cards below. |
| AAM Backup does not copy your new files | A destination has a problem and gets no new files. The earlier backup stays safe. Do the steps. |
| Your files are not safe / Nothing is backed up yet | Do the steps on the cards now. Call support if you are not sure. |
| Backups are paused | AAM Backup could not trust the clock of the main server. See AAM-CLK-02 and AAM-CLK-03 in the emails. |
| All destinations (NAS and cloud) are turned off | Someone set both schedules to Off in Settings. |

Colour: green means good. Amber means look. Red means act. A destination that is red because of an open problem, while its last backup finished, says "Needs Action". A red from a failed backup says "Failed".

The cards on the Dashboard, from top to bottom:

- **Needs Your Action.** One card for each problem that needs a person. It shows what happened, what to do, the buttons, and the Fault Code. Read it first. When this section is empty, you have nothing to do.
- **The map: Main Server, NAS and Cloud.** One card for each destination. Each card shows "Last Good Backup" and "Next Backup". **Run Backup Now** starts a backup. **Verify Now** compares the backup with your files. **More Details** shows the rows and the Last Weekly Check.
- **Open Problems.** Problems that need no decision.
- **This Week.** One line for each destination, one cell for each day. Press a cell to open that backup.
- **Last Backups & Weekly Check.** The latest runs.
- **Reports.** Email Weekly Report, Email Monthly Report, Download Weekly Report, Download Monthly Report.

Every day, it is enough to check: (1) the headline is green, (2) "Needs Your Action" is empty. **No email means the night was fine.** AAM Backup sends mail only when something is wrong, and the weekly and monthly reports.

If the server was off at 23:00, that night has no backup. One missed night is caught up the next night. Two or more missed nights in a row give one critical email the next morning.

## 2. What the emails mean

The subject is `[AAM Backup <kind>] <firm name> - <title>`.

| Kind in the subject | Colour | Meaning | What you do |
|---|---|---|---|
| ACTION | Amber ("Needs Action") | A problem. A person must do something. The email has the answer first, then at most 2 steps and a button "Open The Dashboard". | Do the steps. |
| CRITICAL (an ACTION that is critical) | Red | A serious problem: for example backups stopped, many nights missed, the clock is wrong, many files deleted, the old year is not finished. AAM Backup sends it again every 7 days while the problem is open. | Do the steps now. Call support if you are not sure. |
| WARNING | Light amber | Please look at this. A backup was not complete, for example it reached the time limit or some files were not copied. The next backup often fixes it. | Look. Do nothing if the next backup works. |
| INFO | Blue | For your information only. | Read it. |
| Fixed (the subject starts "Fixed:") | Green | The problem is fixed. | Nothing. |
| REPORT | | The weekly report (Monday morning) and the monthly report. | Read it. |

One problem gives one email, and one more email when it is fixed. If a fault repeats, you get it again only when it is new or critical.

The text in each email has a fault code, such as `AAM-NAS-01`. Give this code to support.

A server that is off cannot send email. If the mail itself is broken, the dashboard shows a banner. See AAM-MAIL-01 and AAM-MAIL-02 below.

## 3. Problems that need a person

Each problem shows on the Dashboard in "Needs Your Action". This table has the ones that we tested end to end (the person acts, the next backup runs, and the card closes). Other problems say "contact support". Their text is on the card and in the email.

Rule for all of them: do not press a button when you are not sure. Contact support.

| Code | What you see | What to do | What happens after |
|---|---|---|---|
| AAM-SRC-01 | Source folder not found. The backup did not run. | Make the source folder open in File Explorer on the main server: connect the drive, or give the folder its first name and place back. Press **Run Backup Now**, or wait. | The next backup is a success. The card closes. You get one Fixed email. |
| AAM-SRC-03 | The source folder is empty but the backup has files. The backup stopped (nothing is deleted from the backup). | Look for your files in the source folder. If a drive is not connected, connect it. Move the files back. Press **Stop Backing Up This Folder (Keep The Backup)** only if someone emptied or moved the folder on purpose. | Files back: the next backup is a success and the card closes. Stop: the year is no longer backed up, the backup copy stays, and you get one Fixed email. |
| AAM-DST-09 | New empty destination. The destination is empty, but the server saved to another place before. | If you expect a new NAS, disk or cloud storage, press **Use This Destination**, then confirm. | The next backup is the first full backup of that destination. It can take several nights. The card closes with one Fixed email. The headline can say "safe in 1 place" until the NAS or cloud is complete. |
| AAM-DST-08 | The destination is a different disk or cloud storage (its marker is different). | Press **Use This Destination** only if you or support changed the NAS, disk or cloud storage on purpose. | Same as DST-09. |
| AAM-DST-10 | The destination has files but no backup marker. | Do not change or delete files there. There is no button. Only support can approve it. Send the email to support. | The backup stays blocked until support acts. |
| AAM-DST-14 | The destination is turned off in Settings, and has open problems. | If you turned it off on purpose, press **Close These Problems**, then confirm. If not, turn the schedule on again in Settings. | The problems close after you approve. No Fixed email (nothing was fixed). |
| AAM-FY-01 | The final backup of the old financial year did not succeed before the deadline. The old year is held. | Fix the cause that the card shows. Press **Try For 7 More Days** to try again. Or press **Stop Backing Up This Folder (Keep The Backup)** if the missing changes do not matter. | Try again: the old year is active again, the next night makes its backup, and the card closes (no Fixed email). If it fails again after 7 days, the problem opens again with a new critical email. Stop: the year is retired and no alert comes after. |
| AAM-NAS-01, AAM-NAS-02 | The NAS did not answer, or did not start. | Turn on the NAS and check its network cable. Press **Run Backup Now**. | The backup is a success and the card closes with one Fixed email. |
| AAM-NAS-03 | The NAS did not accept the login (usually a new NAS password). | Open Settings. In "NAS Password" type the new password. Press **Save NAS Password**. A wrong password gives the same problem again, without a second email. | A correct password: the next backup is a success and you get one Fixed email. |
| AAM-MAIL-01, AAM-MAIL-02 | A banner: AAM Backup cannot send email (wrong password, or no connection). | Fix the cause: for Gmail, make a new app password and press **Save Password** in Settings, section Email. Then press **Send Test Email**. | When the test passes, the banner clears. |
| AAM-LCK-01 | Some files were not backed up for 3 nights or more (a program holds them open, for example Tally or Excel). | Close the programs that keep these files open before the backup time. | The next backup is a success, the card closes, and you get one Fixed email. |
| AAM-DEL-01 | Many files were deleted from the backup (more than the limit). | Ask your staff if they deleted or moved these files on purpose. If yes, do nothing. If not, call support now. There is no button. | The old files stay in the NAS `_versions` folder for 90 days. The next night closes the notice with one Fixed email. |
| AAM-SRC-02, AAM-DST-07, AAM-CLD-03 to AAM-CLD-06, and the others | The card says "Send this email to support" or "Contact support". | Do not press a button. Send the email (or the Fault Code) to support. | Support fixes the cause. The next backup closes the card. |

### The Close button

Every card in "Needs Your Action" has a **Close** button. **Close only hides the card.** It does not approve anything and it does not fix the problem. The problem stays open.

- The card comes back after the next backup of that destination that finds the problem again.
- The card comes back after 24 hours, if no backup ran.
- When the cause is gone, the problem closes by itself, and you get the Fixed email.

The card "The destination is turned off and has open problems" (AAM-DST-14) is different: use **Close These Problems** and confirm. That one approves.

### The Confirm page

A decision button (**Use This Destination**, **Stop Backing Up This Folder (Keep The Backup)**, **Try For 7 More Days**, **Close These Problems**) opens a Confirm page. It names the decision and the destination. Read it. Press the button on the Confirm page to save it. The decision goes into the Audit Trail with your name.

## 4. Restore files

Do not restore over the live files. Restore to a new folder, and check the copies.

**A whole financial year (Restore AAM Backup)**

1. On the main server, open Start, then AAM Backup, then **Restore AAM Backup**. Accept the administrator question.
2. If you have a NAS, type `1` for the cloud or `2` for the NAS.
3. Type the number of the year from the list (the newest is first).
4. Type the full path of a **new or empty** folder outside the source folder, for example `E:\Restore\FY26-27`. Use another drive if it has room. It needs the size of the year, plus 1 GiB free.
5. Type `YES` to start. Anything else stops. Type `q` at any question to cancel. Nothing is restored then.
6. At the end it says "Done. <n> files restored to <folder>." AAM Backup does not overwrite any file. The restore log is in `C:\Restored` and beside the destination folder.

**One file, or an older version of a file**

- **From the NAS:** the Admin opens **Restore** in the top menu of the dashboard. The page shows the folder paths. In File Explorer, open the path and copy the files. The latest copy is in the year folder. Earlier and deleted files are in the `_versions` folder: each folder name has the date and time of one backup. They stay 90 days by default.
- **From the cloud:** AAM Backup cannot restore one file or an older version. Contact support.

The full restore test on the trial box is still running (P294). Until it is done, ask support to be with you for your first restore.

## 5. Reports

- The weekly report comes by email every Monday morning (08:00). The monthly report comes on the 1st of each month at 08:00. They go to the "Reports Go To" list. You can turn them off in Settings, section "Reports And Weekly Check".
- On the Dashboard, section **Reports**, press **Download Weekly Report** or **Download Monthly Report** to get the PDF. Press **Email Weekly Report** or **Email Monthly Report** to send it again.
- Each report shows, for every destination and year, whether it is backed up. It also shows deletions, files not copied, open problems, and who did what (in the PDF).
- Backup History (top menu) shows every run. Each run has its own page with the files copied and deleted.
- The Audit Trail (Admin) shows who pressed which button.
- The install report is in `%ProgramData%\AAM\install-report-<time>.txt`. The program log is in `%ProgramData%\AAM\logs\aam-<date>.jsonl`.

## 6. Who to call, and what to tell them

Call support for: every CRITICAL email, any restore of one file or an old version, a problem that says "contact support", and before you move or rename a large folder.

Tell support:

1. The firm name, the name of the main server and the date and time.
2. The Fault Code (for example `AAM-NAS-01`) and the title of the problem.
3. What you saw (the headline and the card), and what you already did.
4. If you pressed a button: which one, and when.

Support can ask you for a **support bundle**. Do this on the main server, in a Command Prompt that you open with Run as administrator:

```
"C:\Program Files\AAM Backup\aam.exe" support-bundle
```

It writes a zip file with logs and settings, and it prints the path (the default folder is `%ProgramData%\AAM\support`). The bundle has no passwords. It has the email addresses from the settings and, unless you add `--no-filenames`, the names of your files and folders. Send it only to support.

`aam doctor` also checks the installation. Support can ask for its output.

Support contact: _______________________________ (write the name, email and phone here)

## 7. Rules for staff

- Save all work inside the year folders (if you use year folders). Do not rename, move or delete a year folder. Do not make a second folder for the same year.
- After 1 April, do not work in the old year folder. Changes there are not backed up.
- A file or folder name must not end in a dot or a space.
- Close Tally and other programs at night when you can. A file that is open can be skipped (AAM-LCK-01).
- Leave the server on at night.
- Do not change the NAS share or the cloud storage settings.
- After a password change on the email account, make a new app password and save it in Settings.
