# Install AAM Backup And The First Day

Use this page with the filled-in checklist from "Before You Install AAM Backup" (BEFORE_YOU_INSTALL.md).

The setup file is `AAMBackupSetup-<version>.exe` (in the kit folder; `3 - Install AAM Backup.cmd` starts it). Compare its SHA-256 with the value that you got with it. The file is not signed, so Windows can show a warning or can mark it as downloaded. If it does, open the file properties and choose Unblock. Run it as administrator (right-click, Run as administrator).

Setup does not download anything. Every answer can be changed later in Settings on the dashboard. A test button never blocks the Next button: after a failed test, Next asks "Do you want to continue?" (the default is No).

## 1. The install pages, in order

| # | Page | What you do |
|---|---|---|
| 1 | Welcome To AAM Backup Setup | Read it. Press Next. |
| 2 | Before You Start | The list of what to have ready. |
| 3 | Install Folder | Keep `C:\Program Files\AAM Backup`. It must be a local drive. |
| 4 | Firm And Cloud | Firm Name, Cloud Storage Name, Folder In The Cloud Storage (optional). Below them it says "Filled from (check each page):" and names the values files of the kit (`AAM Cloud values.txt`, `NAS\AAM NAS values.txt`), each with its "made <date> on <PC>" line: check that they are from THIS client. |
| 5 | Source Folder | Choose the folder or drive to back up. It must exist. |
| 6 | Source Layout | "Year folders only" or "The whole folder or drive". |
| 7 | Cloud Key | Choose the JSON key file. Press **Test Cloud**. |
| 8 | Internet | A proxy, if the office uses one (`http://host:port`). Most do not. |
| 9 | Email Server | Gmail, Microsoft 365 or Other email server. |
| 10 | Email Account | The account, the app password and (optional) the sender address. App Password: press Ctrl+V if AAM Cloud Setup put it on the clipboard. If Ctrl+V pastes something else, press C and Enter in the Cloud Setup window and paste again. Then press Enter in the Cloud Setup window: it clears the clipboard. |
| 11 | Email Recipients | Alerts Go To and Reports Go To. Press **Send Test Email**. |
| 12 | Dashboard Logins | Admin Name, Admin Password (two times). |
| 13 | Dashboard User (Optional) | Password for the login `User`. Leave empty for no User. |
| 14 | Dashboard Port | Default 8443. |
| 15 | Backup Times | Cloud and NAS start time and time limit (default 23:00; 7 and 3 hours). |
| 16 | Night Window And Reports | Night window (default 23:00 to 06:00). Weekly and monthly report on or off. |
| 17 | NAS (Optional) | NAS Path, NAS User, NAS Password, shutdown tick. Buttons: **Test NAS**, **How To Prepare The NAS**. If the NAS is a Windows PC, run the NAS file for its Windows (kit folder `NAS`) on it first (see BEFORE_YOU_INSTALL.md). Its `AAM NAS values.txt` (in the kit folder `NAS`) fills NAS Path, NAS User (`NAS-NAME\<user>`) and the tick. Type the NAS Password. |
| 18 | NAS Wake-Up (Optional) | MAC and broadcast address. Buttons: **Test Wake-Up**, **Test Shutdown**. Skipped when there is no NAS. |
| 19 | Checks Before Install | Setup tests the main server. Press **Check Again** after a fix. |
| 20 | Ready To Install | The list of all answers. Passwords show as "set (hidden)". |
| 21 | Install Report | The result. Saved as `%ProgramData%\AAM\install-report-<time>.txt`. |
| 22 | Finish | Keep "Open The Dashboard" ticked. |

If a backup time is outside the night window, setup asks one time. You can answer Yes for a test. For real use, keep the times inside the window.

## 2. What each test button proves

A test says "Passed", "Warning", "Failed" or "Not Tested", with a line that tells you what to do. If you change a value after a test, the result becomes "Not Tested".

| Button | What it proves | What it does not prove |
|---|---|---|
| **Test Cloud** | The key file is good. The cloud storage exists. AAM Backup could write a test file and delete it. | The cloud storage settings (versioning, lifecycle). Support checks these. |
| **Send Test Email** | The email server accepted the login. A test email went to the alert addresses and the report addresses. Look in the mailbox and in the spam folder. | That later alerts are not marked as spam. |
| **Test NAS** | The login is accepted. A test file was written to the share and removed. | Wake-on-LAN and shutdown. |
| **Test Wake-Up** | A wake-up message was sent, and the NAS answered on port 445 within 3 minutes. | That it works every night. |
| **Test Shutdown** | The NAS turned itself off. It really shuts the NAS down. You must tick two boxes and answer Yes. | |
| **Skip This Test** | Nothing. The report says "Not Tested (skipped)". | |

Wake-Up and Shutdown are not yet proven by us on real hardware. If you press Test Shutdown, make sure that nobody uses the NAS.

Page 19 ("Checks Before Install") tests the main server: Administrator Rights, Windows Version, Free Disk Space, Dashboard Port, Source Folder, Clock, Long Paths and Volume Shadow Copy. A Failed row blocks Next. A Warning does not.

## 3. Check after the install

Do these checks in order. Do not wait for the night.

1. **Read the Install Report.** It starts with "AAM Backup is installed." Its Install part ends with "Done." Read each warning block. If it says "AAM Backup is NOT installed", read the step that failed and ask support.
2. **Open the dashboard.** Use `https://<server name>:8443/` (or the port that you chose). The browser warns about the certificate, because AAM Backup makes its own. Choose Advanced, then continue. Log in as Admin.
3. **Look at the headline.** On a new install it says "Nothing is backed up yet" or "The first backup runs now". After the first good backup of each destination it says "Your files are safe in 1 place" or "Your files are safe in 2 places". Green with "You do not need to do anything" is the goal.
4. **Run the first backup.** On the Dashboard, each destination (NAS, Cloud) has a card. Press **Run Backup Now** on each card. Watch "Running Now". Do not turn off the main server during the backup. For a big source, the first backup can take several nights. The headline says "The first backup is not complete yet" until it is done. The card shows "Last Good Backup" when it works.
5. **Look at Backup History** (top menu). Each new run must say Safe. Press a run to see how many files were copied and deleted.
6. **Check the email.** Open Settings, section Email, and press **Send Test Email**. The email must arrive in the alert mailbox. A normal backup sends no email. **No email means the night was fine.** The first scheduled email is the weekly report on Monday morning (08:00), if reports are on.
7. **Check the connections.** In Settings, go to "Check And Restart" and press **Check Now**. It tests the NAS and the cloud with the saved settings. It changes nothing.
8. **Check the next morning.** The dashboard must be green. Backup History must show the night runs of the NAS and the cloud, both finished before 06:00. There must be no new alert email and no card in "Needs Your Action".
9. **Clean up.** After the install, delete `AAM NAS values.txt`, `AAM Cloud values.txt`, the key file, the setup summary (`<firm>-aam-setup-summary.txt`), `NAS Prepare.log`, `AAM Cloud people.txt` and `AAM Cloud Setup.log` from the kit folder (on the server and on the pen drive), and clear the clipboard. `CLEAN UP.cmd` in the kit folder does this after a Y/N question. It also cancels a Google sign-in that a Cloud Setup window closed with X left on the PC, and removes the Google tools that AAM Cloud Setup unpacked. An old values file must not reach the next client. Keep the one backup copy of the key file in the folder `AAM Keys (keep safe)` on the support pen drive, OUTSIDE the kit folder: CLEAN UP.cmd never touches that folder. **Delete the key file** (the JSON file) from the main server. Keep a copy off the server. Keep the NAS password, the email app password and the Admin password off the server too.

If a card in "Needs Your Action" shows, read the next page: DAILY_USE_AND_PROBLEMS.md.

## 4. Change settings later

1. Log in as Admin. Open **Settings** in the top menu.
2. Settings has six sections: Files To Back Up, NAS, Cloud, Email, Reports And Weekly Check, Advanced. Advanced holds the financial-year dates, the night window, safety, network and dashboard settings.
3. Change a value. Press **Save Settings** (the bar at the bottom stays in view).
4. If the page lists "Look At These Settings", read each line. Each line names its section and links to the field.
5. A field marked Restart works only after you press **Restart AAM Backup**. Restart it when no backup is running. Press it one time, then wait for the dashboard to come back.
6. Passwords and the key have their own buttons. **Save Settings** does not save them: use **Save Password** (email), **Save NAS Password** and **Upload Key** (cloud key).
7. After a change to the email or the NAS, press **Send Test Email** or **Check Now**.

You can change in Settings: firm name, source folder, cloud storage, folder and key, proxy, email server and account, recipients, NAS, backup times, time limits, night window, the weekly and monthly report switches, the dashboard port, and the Admin password. Use the **Users** page for more users.

You cannot change these in Settings: the install folder (run the setup again) and the source layout (a fixed fact). The report day and time are fixed (Monday, 08:00).

## 5. Upgrade later

1. Get the new `AAMBackupSetup-<version>.exe`. Compare its SHA-256.
2. Pick a time when no backup runs: not in the night window. Look at the dashboard: no "Running Now". If a backup runs when you upgrade, AAM Backup stops it and starts it again later by itself.
3. Run the new setup as administrator. It finds the earlier install and does not ask the questions again. The pages are: Welcome, Checks Before Install, Ready To Install, Install Report, Finish.
4. The upgrade **keeps** the settings, the history, the Backup Times and the dashboard logins. The install folder and the port stay as they were.
5. After the upgrade, open the dashboard. Look at the version, press **Check Now**, and check the next morning.

If an upgrade goes wrong, call support. Support can put the earlier version back (`aam rollback`). Do not delete the folder `%ProgramData%\AAM`: it holds all settings and history.

If you run the setup on a server that has old data in `%ProgramData%\AAM`, setup shows "Earlier Settings Found". It then installs again on those settings.
