# Owner Rehearsal: Before Your First Client Visit

Do this once, at home or in the office, before the first client. It runs the whole site visit with a spare Google account and spare PCs, so that nothing on site is seen for the first time. It takes about 3 hours.

How to use this page: print it. Do the steps in order. Tick each box. Each step has a **PASS when you see** line with the exact text of the screen. If the screen shows something else, do the **If not** line, or find the text on the card "If something goes wrong on site" (SITE_PROBLEM_CARD.html in the kit's Docs folder), then do the step again. Do not take the kit to a client until every box is ticked. The texts of our programs on this page are copied from the code; texts of Google and Windows (for example "Windows protected your PC" or "Google hasn't verified this app") can change a little when Google or Microsoft change their pages.

You need:

- a spare Gmail (not a client's), with a card added for Google billing, and its phone nearby;
- a spare Gmail for sending alerts (optional; the spare Gmail above can send too);
- the dev PC (this repository, Go, Inno Setup);
- a spare Windows 10 or 11 PC, or a Windows Server 2016 or newer: it plays the **main server**. It needs Chrome or Edge;
- a second spare PC: it plays the **NAS**. An old Windows (7, 8 or Server 2008) is best, because client NAS PCs are often old;
- a pen drive;
- a test folder with a few files on the spare main server, for example `C:\RehearsalData`.

Write down here: kit version ________ , client ID ends ________ , date ________ .

## Step 1. Make our OAuth client and set it In production (once)

The full steps are in CLOUD_SETUP_TOOL.md, section 3.

- [ ] Open https://console.cloud.google.com signed in as OUR support Google account. Use or make the project "AAM Support Tools".
- [ ] APIs and Services, Library: enable Cloud Resource Manager API, Cloud Billing API, Service Usage API, Identity and Access Management (IAM) API, Cloud Storage JSON API.
- [ ] OAuth consent screen (Google Auth Platform): User type **External**, app name `AAM Cloud Setup`, our support and developer e-mail, scope `https://www.googleapis.com/auth/cloud-platform`.
- [ ] Audience: press **Publish app**.
- [ ] Clients: Create client, type **Desktop app**, name `AAM Cloud Setup`. Download the JSON.
- [ ] Save the JSON as `tools\cloudsetup\oauth_client.json` on the dev PC. It is not in git; never commit it.

**PASS when you see:** on the Audience page, Publishing status **In production**; the client ID in the JSON ends with `.apps.googleusercontent.com`. Write down the 4 characters before `.apps.googleusercontent.com`.

**If not:** Publishing status says Testing: press Publish app. No Desktop app client: make it again with type Desktop app (not Web application).

## Step 2. Build the kit, then run 0 - CHECK THIS KIT

- [ ] On the dev PC, in PowerShell in the repository folder: `.\tools\build.ps1 -Version 2.1.2 -Installer` (skip it if `dist\AAMBackupSetup-2.1.2.exe` is already built from the current commit).
- [ ] `.\tools\support_kit\build_kit.ps1 -Version 2.1.2` (never with `-AllowDummy` for a real kit).
- [ ] Put the zip on the spare main server the way you will take it to a client (pen drive, or a shared Google Drive and download).
- [ ] First a test of the Unblock check: right-click the zip, Extract All, WITHOUT Unblock. Double-click `0 - CHECK THIS KIT.cmd` in the extracted folder. If the zip came from the internet or Google Drive, it must say `[MARKED]` and the fix `Delete this kit folder. Right-click the zip file, Properties, tick Unblock at the bottom, OK.` (A zip copied only from a pen drive has no mark: then it says `[OK] The files are not marked as downloaded from the internet.`) Delete that folder.
- [ ] Right-click the zip, Properties, tick **Unblock**, OK. Extract All. Double-click `0 - CHECK THIS KIT.cmd`.

**PASS when you see:** in the build output `AAMCloudSetup.exe: Sign-in ID: built in (client id ends ...xxxx)` with the 4 characters of step 1, then `Zip:` and `Kit:`; in the check window `[OK] Sign-in ID: built in (client id ends ...xxxx)`, `[OK] Every file matches SHA256SUMS.txt` and at the end `KIT IS READY`.

**If not:** `Sign-in ID: DUMMY test ID`: the build used a test JSON; save the real one (step 1) and build again. `oauth_client.json not found`: step 1, last box. `SITE_PROBLEM_CARD.md is not what the sources make`: run `.\tools\support_kit\make_problem_card.ps1`, commit the card, build again. `NOT READY` in the check: do its numbered fixes.

## Step 3. AAM Cloud Setup with the spare Gmail, through to READY

On the spare main server, in the extracted kit folder.

- [ ] Double-click `1 - Run AAM Cloud Setup.cmd`. If Windows shows "Windows protected your PC", write it down, press More info, Run anyway.
- [ ] A private window (Chrome Incognito or Edge InPrivate) opens on the Google sign-in. Sign in with the spare Gmail. A code goes to its phone.
- [ ] Google shows "Google hasn't verified this app": press Advanced, Go to AAM Cloud Setup (unsafe), Continue, Allow (leave every box ticked).
- [ ] The tool says `Signed in.` If the account is new, it opens the Terms of Service or the billing page and says what to click: do it, press Enter.
- [ ] `Firm name (the client's firm)`: type `Rehearsal Test`. Press Enter for every other answer.
- [ ] The tool prints `Plan:`, then `Start now? (yes or no)`: press Enter. Every step says `Passed`; the key check says `list: Passed`, `write: Passed`, `read: Passed`, `delete: Passed`.
- [ ] `Set up the e-mail account now? (yes or no)`: Enter. Choose the sender. Turn on 2-Step Verification if asked. On the App passwords page name it `AAM Backup`, press Create, copy the 16 letters, paste them into the tool (nothing shows).
- [ ] `Send the test e-mail to which address?`: Enter (or type your own address).
- [ ] `Copy the app password to the clipboard, to paste it in the installer? (yes or no)`: Enter. Do not copy anything else until the installer has the app password (step 5). Leave the Cloud Setup window open.

**PASS when you see:** `READY. Type these values in the AAM Backup installer:`; `The installer fills its boxes from: <kit folder>\AAM Cloud values.txt (no secrets in it)`; in the e-mail step `Passed. Look in the inbox of ... for "AAM Cloud Setup test email".` AND that e-mail is in the inbox (look in Spam too); `Copied, with the marks that keep it out of the clipboard history and the cloud clipboard.` The kit folder now has `rehearsal-test-aam-key.json` (or similar), `AAM Cloud values.txt` and the setup summary. `AAM Cloud values.txt` starts with `AAM Cloud values (made <date> on <PC>)` and has no password.

**If not:** `NOT READY.`: read the Fix: line above it, then run the tool again with the same answers. "Access blocked": the app is still in Testing (step 1, Publish app). Other texts: card, section 1.

## Step 4. The NAS: the admin test on the dev PC, then the real NAS file on a spare PC

- [ ] On the dev PC: open PowerShell **as administrator** in the repository folder. Run `powershell -NoProfile -ExecutionPolicy Bypass -File tools\nas_prepare_test.ps1`.
- [ ] On the spare main server: `ipconfig`. Write down its IPv4 address: ________ .
- [ ] Copy the kit's `NAS` folder to the NAS PC's own disk (or run it from the pen drive). Press Windows key + R, type `winver`: choose the file for that Windows (`README - Which file do I run.txt`).
- [ ] Right-click that file, Run as administrator. Answers: `Login name of the backup user [aambackup]`: Enter; `Name of the shared folder [aam_backup]`: Enter; `Folder to share`: `C:\aam_backup` (or a folder on D:); `IP address of the main server [LocalSubnet]`: the address above; `Will AAM Backup turn this NAS on by itself?`: Y; `Will AAM Backup shut this NAS down after its backup?`: Y. Windows asks for the password twice: choose one, write it down.
- [ ] Copy `AAM NAS values.txt` from next to the NAS file into the `NAS` folder of the kit on the spare main server.

**PASS when you see:** on the dev PC `Result: <n> passed, 0 failed, 0 skipped.` (as administrator nothing is skipped); on the NAS PC only `[OK]` and `[NOTE]` lines, then `Done.`, then `=== Type these in the AAM Backup installer ===`, and `AAM NAS values.txt` next to the file with the first line `AAM NAS values (made <date> on <NAS PC>)`.

**If not:** a `[FAILED]` line: do its `Fix:` line (all of them are on the card, section 2) and run the same file again. `Not finished: <n> step(s) failed.`: the same.

## Step 5. The installer on the spare main server, auto-filled, all tests green

- [ ] Double-click `3 - Install AAM Backup.cmd`. Allow the administrator question. Write down if SmartScreen or another warning shows.
- [ ] First page: `Filled from (check each page):` names both values files, each with its title line (made date on PC).
- [ ] Source Folder: choose `C:\RehearsalData`. Every other box of Firm And Cloud, Cloud Key, Email Server, Email Account and NAS is already filled: check each one against the values files.
- [ ] Cloud Key: press **Test Cloud**.
- [ ] Email Account: App Password: press Ctrl+V. Email Recipients: press **Send Test Email**. Look in the inbox for "AAM Backup test email".
- [ ] Dashboard Logins: type an Admin name and a password (10 characters or more, twice). Write it down.
- [ ] NAS: type the NAS password of step 4. Press **Test NAS**.
- [ ] NAS Wake-Up: shut down the NAS PC (Start, Shut down), wait one minute, press **Test Wake-Up**.
- [ ] Still on NAS Wake-Up: tick `Shut Down The NAS Now To Do This Test (make sure that no one uses it)`, press **Test Shutdown**, answer Yes to the warning. Then turn on the NAS PC again (press its power button, or Test Wake-Up).
- [ ] Checks Before Install: wait for the result. Install.
- [ ] In the Cloud Setup window, press Enter: it says `The clipboard is cleared.`

**PASS when you see:** under Test Cloud `Passed. The key file is good. AAM Backup found the bucket. AAM Backup wrote and deleted a test file.`; under Send Test Email `Passed. SENT to 1 email address.` (or the number of addresses) and the e-mail arrived; under Test NAS `Passed. Login accepted. Test file written and removed.`; under Test Wake-Up `Passed. The NAS woke up after <n> seconds.`; under Test Shutdown `Passed. The NAS turned off after <n> seconds.`; on Checks Before Install `All checks passed. Press Next to continue.` (or `Nothing stops the install.` with warnings that say what to do); on the last page `AAM Backup is installed and runs.`

**If not:** every `Failed.` text with its fix is on the card, section 3. `Filled from` is missing a file: the file is not in the kit folder (cloud) or not in its `NAS` folder (NAS). Wake-Up fails: Wake-on-LAN in the BIOS and the network card of the NAS (the NAS file printed the steps). Shutdown fails: run the NAS file again and answer Y to the shutdown question.

## Step 6. The first backup and the dashboard

- [ ] The browser opens the dashboard. It warns about the certificate: press Advanced, then continue. Log in as Admin.
- [ ] On the Dashboard press **Run Backup Now** on the NAS card and on the Cloud card. Wait until both end.
- [ ] Open Backup History.
- [ ] On the Dashboard, Reports card: click **Open Cloud Storage In Google**. A new tab opens the Google Cloud console. Sign in with the spare Gmail if asked, open the cloud storage (Google lists it under Buckets) and its FY folder.
- [ ] On the NAS PC: open `C:\aam_backup` (the folder of step 4). If you ticked the shutdown, the NAS turns off after its backup: that is right.

**PASS when you see:** in Backup History each new backup row says `Safe`; the Dashboard says `Your files are safe in 2 places` and `You do not need to do anything.`; the Google console tab shows the files of `C:\RehearsalData`; the NAS folder has the same files.

**If not:** a red card on the Dashboard: do the steps on the card (DAILY_USE_AND_PROBLEMS.html). The link is missing: no cloud storage is set in Settings.

## Step 7. Uninstall, CLEAN UP, delete the Google test project

- [ ] On the spare main server: Settings, Apps (or Control Panel, Programs), AAM Backup, Uninstall. The uninstall keeps the data folder `C:\ProgramData\AAM` on purpose. For the rehearsal only, delete that folder by hand.
- [ ] In the kit folder: double-click `CLEAN UP.cmd`. At `Delete these files now? (Y/N):` type Y.
- [ ] Double-click `0 - CHECK THIS KIT.cmd` again.
- [ ] On the NAS PC (spare only), in a Command Prompt as administrator: `net share aam_backup /delete`, `net user aambackup /delete`, `netsh advfirewall firewall delete rule name="AAM Backup NAS SMB-In"`, and if you answered Y to the shutdown: `netsh advfirewall firewall delete rule name="AAM Backup NAS Shutdown RPC-EP-In"` and `netsh advfirewall firewall delete rule name="AAM Backup NAS Shutdown RPC-In"`. Delete `C:\aam_backup` and the NAS folder copy.
- [ ] Google (CLOUD_SETUP_TOOL.md, section 7): in the Google Cloud console of the spare Gmail open IAM and Admin, Settings, press **Shut down** for the project "AAM Backup Rehearsal Test". Remove the app access at https://myaccount.google.com/permissions. Delete the app password at https://myaccount.google.com/apppasswords.
- [ ] Delete the key file copy in `AAM Keys (keep safe)` on the pen drive, if you made one for the rehearsal.

**PASS when you see:** the service AAM Backup is gone from Services; CLEAN UP says `Deleted:` for each file, then `The clipboard is cleared.` and `Done.`; the check says `KIT IS READY` again; the Google project list shows no "AAM Backup Rehearsal Test" (Google keeps it 30 days as "pending deletion", then removes it).

**If not:** CLEAN UP says `NOT deleted:`: close the programs that use the file, run it again. The check says `LEFTOVER`: run CLEAN UP.cmd again.

## Done

- [ ] Every box above is ticked. Keep this page with the kit. Write down what was different from this page and tell development, so the page and the programs agree.

What only this rehearsal can prove: the real Google sign-in with our OAuth client In production, Google's pages and the unverified-app warning; the app password and the test e-mails; the NAS file as administrator on a real (old) Windows; Wake-on-LAN and remote shutdown on real hardware; SmartScreen and the "downloaded from the internet" mark on the real zip; certutil on the Windows you use.
